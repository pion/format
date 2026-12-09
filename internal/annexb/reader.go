// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

// Package annexb reads start-code-delimited NAL units.
package annexb

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// Reader splits an Annex-B stream without interpreting codec headers.
type Reader struct {
	stream        *bufio.Reader
	invalidPrefix error
	started       bool
}

// New creates a reader that reports invalidPrefix for a missing start code.
func New(stream io.Reader, invalidPrefix error) *Reader {
	return &Reader{stream: bufio.NewReader(stream), invalidPrefix: invalidPrefix}
}

// Next returns the next NAL unit, or io.EOF after the final unit.
func (r *Reader) Next() ([]byte, error) { //nolint:cyclop // Keep delimiter and end-of-stream handling together.
	if !r.started {
		if err := r.readPrefix(); err != nil {
			return nil, err
		}
		r.started = true
	}
	var data []byte
	zeros := 0 // zero bytes at the end of data
	for {
		// A few bytes cost less one at a time, as with a source that returns one byte per Read.
		if r.stream.Buffered() < 16 { //nolint:nestif // Keep the per-byte path inline, as it runs for each byte.
			readByte, err := r.stream.ReadByte()
			if err != nil {
				return endOfStream(data, err)
			}
			if readByte == 1 && zeros >= 2 {
				data = data[:len(data)-min(zeros, 3)]
				zeros = 0
				if len(data) > 0 {
					return data, nil
				}

				continue
			}
			data = append(data, readByte)
			if readByte == 0 {
				zeros++
			} else {
				zeros = 0
			}

			continue
		}
		buf, _ := r.stream.Peek(r.stream.Buffered())
		start := 0 // buf[:start] is in data or was a start code
		for pos := 0; ; {
			n := bytes.IndexByte(buf[pos:], 1)
			if n < 0 {
				break
			}
			i := pos + n
			pos = i + 1
			// Only a 1 after two or more zero bytes ends a NAL unit.
			z := 0
			for z < 3 && i-z > start && buf[i-z-1] == 0 {
				z++
			}
			if i-z == start {
				z += zeros
			}
			if z < 2 {
				continue
			}
			data = append(data, buf[start:i]...)
			data = data[:len(data)-min(z, 3)]
			zeros = 0
			start = pos
			if len(data) > 0 {
				_, _ = r.stream.Discard(pos)

				return data, nil
			}
		}
		data = append(data, buf[start:]...)
		zeros = trailingZeros(buf[start:])
		_, _ = r.stream.Discard(len(buf))
	}
}

// endOfStream returns data as the final unit when the stream ends after it.
func endOfStream(data []byte, err error) ([]byte, error) {
	if errors.Is(err, io.EOF) && len(data) > 0 {
		return data, nil
	}

	return nil, err
}

// trailingZeros returns the number of zero bytes at the end of b.
func trailingZeros(b []byte) int {
	n := 0
	for n < len(b) && b[len(b)-1-n] == 0 {
		n++
	}

	return n
}

func (r *Reader) readPrefix() error {
	prefix, err := r.stream.Peek(4)
	if err != nil {
		return err
	}
	var size int
	switch {
	case prefix[0] == 0 && prefix[1] == 0 && prefix[2] == 1:
		size = 3
	case prefix[0] == 0 && prefix[1] == 0 && prefix[2] == 0 && prefix[3] == 1:
		size = 4
	default:
		return r.invalidPrefix
	}
	_, err = r.stream.Discard(size)

	return err
}
