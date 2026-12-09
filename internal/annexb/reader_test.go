// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package annexb

import (
	"bytes"
	"io"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

func TestReaderDataAndEOF(t *testing.T) {
	data := []byte{0, 0, 0, 1, 0x65, 2, 0, 0, 1, 0x41, 3}
	r := New(iotest.DataErrReader(bytes.NewReader(data)), io.ErrUnexpectedEOF)
	for _, want := range [][]byte{{0x65, 2}, {0x41, 3}} {
		got, err := r.Next()
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	_, err := r.Next()
	require.ErrorIs(t, err, io.EOF)
}

func TestReaderPreservesReadError(t *testing.T) {
	boom := io.ErrClosedPipe
	r := New(io.MultiReader(bytes.NewReader([]byte{0, 0, 0, 1, 0x65}), iotest.ErrReader(boom)), io.ErrUnexpectedEOF)
	_, err := r.Next()
	require.ErrorIs(t, err, boom)
}

func TestReaderSplitsAcrossReads(t *testing.T) {
	var stream []byte
	var want [][]byte
	for i, size := range []int{1, 2, 15, 16, 17, 100, 4093, 4095, 4096, 4097, 9000} {
		nal := make([]byte, size)
		for j := range nal {
			nal[j] = byte(j*7 + i)
		}
		// Bytes that look like part of a start code, but are not one.
		copy(nal[size/2:], []byte{1, 0, 1, 0, 0, 3, 1})
		nal = nal[:size]
		nal[size-1] = 0x41
		extra := i % 3 // zero bytes in front of the start code, which the previous unit keeps
		if size == 100 {
			extra = 40 // longer than some reads
		}
		for range extra {
			stream = append(stream, 0)
		}
		kept := extra
		if i%2 == 0 {
			stream = append(stream, 0, 0, 1)
			kept = max(extra-1, 0)
		} else {
			stream = append(stream, 0, 0, 0, 1)
		}
		if len(want) > 0 {
			want[len(want)-1] = append(want[len(want)-1], make([]byte, kept)...)
		}
		stream = append(stream, nal...)
		want = append(want, nal)
	}
	for name, wrap := range map[string]func(io.Reader) io.Reader{
		"full":     func(r io.Reader) io.Reader { return r },
		"half":     iotest.HalfReader,
		"one byte": iotest.OneByteReader,
		"17 bytes": chunks(17),
		"31 bytes": chunks(31),
		"64 bytes": chunks(64),
	} {
		t.Run(name, func(t *testing.T) {
			r := New(wrap(bytes.NewReader(stream)), io.ErrUnexpectedEOF)
			for i, w := range want {
				got, err := r.Next()
				require.NoError(t, err, i)
				require.Equal(t, w, got, i)
			}
			_, err := r.Next()
			require.ErrorIs(t, err, io.EOF)
		})
	}
}

// chunks returns readers that return n bytes per Read, so start codes cross the ends of reads.
func chunks(n int) func(io.Reader) io.Reader {
	return func(r io.Reader) io.Reader { return &chunkReader{r: r, n: n} }
}

type chunkReader struct {
	r io.Reader
	n int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	return c.r.Read(p[:min(len(p), c.n)])
}
