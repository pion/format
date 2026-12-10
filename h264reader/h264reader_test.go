// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package h264reader

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func CreateReader(h264 []byte, require *require.Assertions) *H264Reader {
	reader, err := NewReader(bytes.NewReader(h264))

	require.Nil(err)
	require.NotNil(reader)

	return reader
}

func TestDataDoesNotStartWithH264Header(t *testing.T) {
	require := require.New(t)

	testFunction := func(input []byte, expectedErr error) {
		reader := CreateReader(input, require)
		nal, err := reader.NextNAL()
		require.ErrorIs(err, expectedErr)
		require.Nil(nal)
	}

	h264Bytes1 := []byte{2}
	testFunction(h264Bytes1, io.EOF)

	h264Bytes2 := []byte{0, 2}
	testFunction(h264Bytes2, io.EOF)

	h264Bytes3 := []byte{0, 0, 2}
	testFunction(h264Bytes3, io.EOF)

	h264Bytes4 := []byte{0, 0, 2, 0}
	testFunction(h264Bytes4, errDataIsNotH264Stream)

	h264Bytes5 := []byte{0, 0, 0, 2}
	testFunction(h264Bytes5, errDataIsNotH264Stream)
}

func TestParseHeader(t *testing.T) {
	require := require.New(t)
	h264Bytes := []byte{0x0, 0x0, 0x1, 0xAB}

	reader := CreateReader(h264Bytes, require)

	nal, err := reader.NextNAL()
	require.Nil(err)

	require.Equal(1, len(nal.Data))
	require.True(nal.ForbiddenZeroBit)
	require.Equal(uint32(0), nal.PictureOrderCount)
	require.Equal(uint8(1), nal.RefIdc)
	require.Equal(NalUnitTypeEndOfStream, nal.UnitType)
}

func TestEOF(t *testing.T) {
	require := require.New(t)

	testFunction := func(input []byte) {
		reader := CreateReader(input, require)

		nal, err := reader.NextNAL()
		require.Equal(io.EOF, err)
		require.Nil(nal)
	}

	h264Bytes1 := []byte{0, 0, 0, 1}
	testFunction(h264Bytes1)

	h264Bytes2 := []byte{0, 0, 1}
	testFunction(h264Bytes2)

	h264Bytes3 := []byte{}
	testFunction(h264Bytes3)
}

func TestSkipSEI(t *testing.T) {
	require := require.New(t)
	h264Bytes := []byte{
		0x0, 0x0, 0x0, 0x1, 0xAA,
		0x0, 0x0, 0x0, 0x1, 0x6, // SEI
		0x0, 0x0, 0x0, 0x1, 0xAB,
		0x0, 0x0, 0x0, 0x1, 0x6, // Final SEI
	}

	reader := CreateReader(h264Bytes, require)

	nal, err := reader.NextNAL()
	require.Nil(err)
	require.Equal(byte(0xAA), nal.Data[0])

	nal, err = reader.NextNAL()
	require.Nil(err)
	require.Equal(byte(0xAB), nal.Data[0])

	nal, err = reader.NextNAL()
	require.ErrorIs(err, io.EOF)
	require.Nil(nal)
}

func TestIncludeSEI(t *testing.T) {
	require := require.New(t)
	h264Bytes := []byte{
		0x0, 0x0, 0x0, 0x1, 0xAA,
		0x0, 0x0, 0x0, 0x1, 0x6, // SEI
		0x0, 0x0, 0x0, 0x1, 0xAB,
	}

	reader, err := NewReaderWithOptions(bytes.NewReader(h264Bytes), WithIncludeSEI(true))
	require.NoError(err)
	require.NotNil(reader)

	nal, err := reader.NextNAL()
	require.NoError(err)
	require.Equal(byte(0xAA), nal.Data[0])

	nal, err = reader.NextNAL()
	require.NoError(err)
	require.Equal(NalUnitTypeSEI, nal.UnitType)
	require.Equal(byte(0x6), nal.Data[0])

	nal, err = reader.NextNAL()
	require.NoError(err)
	require.Equal(byte(0xAB), nal.Data[0])
}

func TestIssue1734_NextNal(t *testing.T) {
	tt := [...][]byte{
		[]byte("\x00\x00\x010\x00\x00\x01\x00\x00\x01"),
		[]byte("\x00\x00\x00\x01\x00\x00\x01"),
	}

	for _, cur := range tt {
		r, err := NewReader(bytes.NewReader(cur))
		require.NoError(t, err)

		// Just make sure it doesn't crash
		for {
			nal, err := r.NextNAL()

			if err != nil || nal == nil {
				break
			}
		}
	}
}

func TestTrailing01AfterStartCode(t *testing.T) {
	reader, err := NewReader(bytes.NewReader([]byte{
		0x0, 0x0, 0x0, 0x1, 0x01,
		0x0, 0x0, 0x0, 0x1, 0x01,
	}))
	require.NoError(t, err)

	for i := 0; i <= 1; i++ {
		nal, err := reader.NextNAL()
		require.NoError(t, err)
		require.NotNil(t, nal)
	}
}

func TestNextAccessUnit(t *testing.T) {
	sps := []byte{0x67, 0x42}
	pps := []byte{0x68, 0xce}
	idrFirst := []byte{0x65, 0x88} // first_mb_in_slice == 0
	idrRest := []byte{0x65, 0x40}  // first_mb_in_slice == 1
	pFirst := []byte{0x41, 0x9a}
	pRest := []byte{0x41, 0x40}
	aud := []byte{0x09, 0xf0}
	partitionA := []byte{0x42, 0x80}
	partitionB := []byte{0x43, 0x80}

	annexB := func(nals ...[]byte) []byte {
		var out []byte
		for _, nal := range nals {
			out = append(out, 0x00, 0x00, 0x00, 0x01)
			out = append(out, nal...)
		}

		return out
	}

	for _, test := range []struct {
		name     string
		stream   [][]byte
		expected [][][]byte
	}{
		{
			name:     "Slices",
			stream:   [][]byte{sps, pps, idrFirst, idrRest, pFirst, pRest, pFirst},
			expected: [][][]byte{{sps, pps, idrFirst, idrRest}, {pFirst, pRest}, {pFirst}},
		},
		{
			name:     "AUD",
			stream:   [][]byte{aud, idrFirst, aud, pRest, aud, sps, pps, idrFirst},
			expected: [][][]byte{{aud, idrFirst}, {aud, pRest}, {aud, sps, pps, idrFirst}},
		},
		{
			name:     "SPS",
			stream:   [][]byte{sps, pps, idrFirst, sps, pps, idrRest},
			expected: [][][]byte{{sps, pps, idrFirst}, {sps, pps, idrRest}},
		},
		{
			name:     "DataPartitions",
			stream:   [][]byte{partitionA, partitionB, partitionA, partitionB},
			expected: [][][]byte{{partitionA, partitionB}, {partitionA, partitionB}},
		},
		{
			name:     "TrailingHeaders",
			stream:   [][]byte{idrFirst, aud, sps, pps},
			expected: [][][]byte{{idrFirst}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			require := require.New(t)
			reader := CreateReader(annexB(test.stream...), require)
			for _, nals := range test.expected {
				accessUnit, err := reader.NextAccessUnit()
				require.NoError(err)
				require.Equal(annexB(nals...), accessUnit)
			}

			_, err := reader.NextAccessUnit()
			require.ErrorIs(err, io.EOF)
		})
	}
}
