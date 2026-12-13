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

package compat

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"testing"
	"time"

	ours "github.com/PlakarKorp/go-msgpack"
	vm "github.com/vmihailenco/msgpack/v5"
)

type codec struct {
	name      string
	marshal   func(any) ([]byte, error)
	unmarshal func([]byte, any) error
}

var codecs = []codec{
	{"ours", ours.Marshal, ours.Unmarshal},
	{"vmihailenco", vm.Marshal, vm.Unmarshal},
}

func benchEntry() *Entry {
	when := time.Date(2026, 12, 13, 10, 11, 12, 123456789, time.UTC)
	obj := mac(4)
	return &Entry{
		Version:    1,
		ParentPath: "/home/gilles/Wip/github.com/PlakarKorp",
		FileInfo: FileInfo{
			Lname: "go-msgpack", Lsize: 4096, Lmode: 0o755 | fs.ModeDir, LmodTime: when,
			Ldev: 16777232, Lino: 123456789, Luid: 501, Lgid: 20, Lnlink: 12,
			Lusername: "gilles", Lgroupname: "staff",
		},
		Object: &obj,
	}
}

func benchObject() *Object {
	o := &Object{Version: 1, ContentMAC: mac(1), ContentType: "text/plain", Entropy: 4.2}
	for i := 0; i < 64; i++ {
		o.Chunks = append(o.Chunks, Chunk{Version: 1, MAC: mac(byte(i)), Length: 65536, Entropy: 7.9})
	}
	return o
}

func benchMap() map[string]any {
	return map[string]any{
		"name": "snapshot", "size": 123456789, "tags": []any{"daily", "home"},
		"nested": map[string]any{"a": 1.5, "b": true, "c": nil}, "data": []byte("payload"),
	}
}

var benchCases = []struct {
	name string
	v    func() any
	new  func() any
}{
	{"Entry", func() any { return benchEntry() }, func() any { return new(Entry) }},
	{"Object64", func() any { return benchObject() }, func() any { return new(Object) }},
	{"MapAny", func() any { return benchMap() }, func() any { return new(map[string]any) }},
	{"Strings", func() any { return []string{"a", "bb", "ccc", "dddd", "eeeee", "ffffff", "ggggggg", "hhhhhhhh"} }, func() any { return new([]string) }},
	{"Ints", func() any {
		s := make([]int64, 256)
		for i := range s {
			s[i] = int64(i * i * i)
		}
		return s
	}, func() any { return new([]int64) }},
}

func BenchmarkMarshal(b *testing.B) {
	for _, bc := range benchCases {
		v := bc.v()
		for _, c := range codecs {
			b.Run(fmt.Sprintf("%s/%s", bc.name, c.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := c.marshal(v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkUnmarshal(b *testing.B) {
	for _, bc := range benchCases {
		enc, err := vm.Marshal(bc.v())
		if err != nil {
			b.Fatal(err)
		}
		for _, c := range codecs {
			b.Run(fmt.Sprintf("%s/%s", bc.name, c.name), func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(enc)))
				for b.Loop() {
					if err := c.unmarshal(enc, bc.new()); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// BenchmarkStream encodes and decodes a run of entries through an
// Encoder and a Decoder, the way kloset streams them.
func BenchmarkStream(b *testing.B) {
	e := benchEntry()
	b.Run("ours", func(b *testing.B) {
		b.ReportAllocs()
		var buf bytes.Buffer
		for b.Loop() {
			buf.Reset()
			enc := ours.NewEncoder(&buf)
			for i := 0; i < 100; i++ {
				if err := enc.Encode(e); err != nil {
					b.Fatal(err)
				}
			}
			dec := ours.NewDecoder(&buf)
			for i := 0; i < 100; i++ {
				var out Entry
				if err := dec.Decode(&out); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("vmihailenco", func(b *testing.B) {
		b.ReportAllocs()
		var buf bytes.Buffer
		for b.Loop() {
			buf.Reset()
			enc := vm.NewEncoder(&buf)
			for i := 0; i < 100; i++ {
				if err := enc.Encode(e); err != nil {
					b.Fatal(err)
				}
			}
			dec := vm.NewDecoder(&buf)
			for i := 0; i < 100; i++ {
				var out Entry
				if err := dec.Decode(&out); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}

// BenchmarkKlosetEntries decodes entries the way kloset's vfs reads a
// dirpack: a new Decoder per entry, over an io.LimitReader.
func BenchmarkKlosetEntries(b *testing.B) {
	one, err := vm.Marshal(benchEntry())
	if err != nil {
		b.Fatal(err)
	}
	data := bytes.Repeat(one, 100)
	run := func(b *testing.B, decode func(io.Reader, *Entry) error) {
		b.ReportAllocs()
		for b.Loop() {
			rd := bytes.NewReader(data)
			for i := 0; i < 100; i++ {
				var e Entry
				if err := decode(io.LimitReader(rd, int64(len(one))), &e); err != nil {
					b.Fatal(err)
				}
			}
		}
	}
	b.Run("ours", func(b *testing.B) {
		run(b, func(r io.Reader, e *Entry) error { return ours.NewDecoder(r).Decode(e) })
	})
	b.Run("vmihailenco", func(b *testing.B) {
		run(b, func(r io.Reader, e *Entry) error { return vm.NewDecoder(r).Decode(e) })
	})
}
