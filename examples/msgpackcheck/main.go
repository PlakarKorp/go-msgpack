/*
 * Copyright (c) 2026 Gilles Chehade <gilles@poolp.org>
 *
 * Permission to use, copy, modify, and distribute this software for any
 * purpose with or without fee is hereby granted, provided that the above
 * copyright notice and this permission notice appear in all copies.
 *
 * THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
 * WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
 * MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
 * ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
 * WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
 * ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
 * OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
 */

// Command msgpackcheck walks the MessagePack values of its input without
// decoding them and reports how many it found, or the offset of the first
// malformed one.
//
//	msgpackcheck [file]
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/PlakarKorp/go-msgpack"
)

func main() {
	in := io.Reader(os.Stdin)
	if len(os.Args) > 1 {
		f, err := os.Open(os.Args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close() //nolint:errcheck // read only
		in = f
	}
	n, off, err := check(in)
	if err != nil {
		fmt.Fprintf(os.Stderr, "msgpackcheck: value %d at offset %d: %v\n", n, off, err)
		os.Exit(1)
	}
	fmt.Printf("%d values, %d bytes\n", n, off)
}

// check skips values until the end of r. The decoder reads a ByteScanner
// exactly, so the counter knows where each value starts.
func check(r io.Reader) (n int, off int64, err error) {
	c := &counter{r: bufio.NewReader(r)}
	dec := msgpack.NewDecoder(c)
	for ; ; n++ {
		off = c.n
		if err := dec.Skip(); err != nil {
			if errors.Is(err, io.EOF) {
				return n, off, nil
			}
			return n, off, err
		}
	}
}

type counter struct {
	r *bufio.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	m, err := c.r.Read(p)
	c.n += int64(m)
	return m, err
}

func (c *counter) ReadByte() (byte, error) {
	b, err := c.r.ReadByte()
	if err == nil {
		c.n++
	}
	return b, err
}

func (c *counter) UnreadByte() error {
	err := c.r.UnreadByte()
	if err == nil {
		c.n--
	}
	return err
}
