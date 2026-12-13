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

package msgpack_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

func Example() {
	type Item struct {
		Name    string    `msgpack:"name"`
		Size    int64     `msgpack:"size"`
		Tags    []string  `msgpack:"tags,omitempty"`
		ModTime time.Time `msgpack:"mtime"`
	}

	in := Item{Name: "notes.txt", Size: 1234, ModTime: time.Unix(1700000000, 0).UTC()}
	b, err := msgpack.Marshal(in)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("% x\n", b[:6])

	var out Item
	if err := msgpack.Unmarshal(b, &out); err != nil {
		log.Fatal(err)
	}
	fmt.Println(out.Name, out.Size, out.ModTime.UTC())
	// Output:
	// 83 a4 6e 61 6d 65
	// notes.txt 1234 2023-11-14 22:13:20 +0000 UTC
}

// A stream of values is read back with a Decoder until io.EOF.
func ExampleDecoder_Decode() {
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	for _, v := range []any{1, "two", []int{3}} {
		if err := enc.Encode(v); err != nil {
			log.Fatal(err)
		}
	}

	dec := msgpack.NewDecoder(&buf)
	for {
		v, err := dec.DecodeInterface()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%T %v\n", v, v)
	}
	// Output:
	// int8 1
	// string two
	// []interface {} [3]
}

// Hostile input fails cleanly instead of allocating what it claims.
func ExampleUnmarshal_hostile() {
	// an array header claiming four billion elements
	var v []string
	err := msgpack.Unmarshal([]byte{0xdd, 0xff, 0xff, 0xff, 0xff}, &v)
	fmt.Println(err)
	// Output:
	// unexpected EOF
}

// Vec encodes itself as a two-element array.
type Vec struct{ X, Y float64 }

func (v Vec) EncodeMsgpack(e *msgpack.Encoder) error {
	if err := e.EncodeArrayLen(2); err != nil {
		return err
	}
	return e.EncodeMulti(v.X, v.Y)
}

func (v *Vec) DecodeMsgpack(d *msgpack.Decoder) error {
	n, err := d.DecodeArrayLen()
	if err != nil {
		return err
	}
	if n != 2 {
		return fmt.Errorf("vec: %d elements, want 2", n)
	}
	return d.DecodeMulti(&v.X, &v.Y)
}

func ExampleCustomEncoder() {
	b, err := msgpack.Marshal(Vec{1, 2})
	if err != nil {
		log.Fatal(err)
	}
	var v Vec
	if err := msgpack.Unmarshal(b, &v); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("% x %v\n", b, v)
	// Output:
	// 92 cb 3f f0 00 00 00 00 00 00 cb 40 00 00 00 00 00 00 00 {1 2}
}

// Skip and DecodeRaw walk values without decoding them.
func ExampleDecoder_Skip() {
	b, _ := msgpack.Marshal(map[string]any{"big": make([]int, 1000)})
	b, _ = msgpack.Append(b, "after")

	d := msgpack.NewDecoderBytes(b)
	if err := d.Skip(); err != nil {
		log.Fatal(err)
	}
	s, err := d.DecodeString()
	fmt.Println(s, err)
	// Output:
	// after <nil>
}
