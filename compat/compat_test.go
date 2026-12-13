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
	"errors"
	"io/fs"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	ours "github.com/PlakarKorp/go-msgpack"
	vm "github.com/vmihailenco/msgpack/v5"
)

// The types below mirror the shapes kloset serializes: tagged fields,
// omitempty, MACs, file modes, timestamps, embedded structs and nested
// pointers.

type MAC [32]byte

type UUID [16]byte

func (u UUID) MarshalBinary() ([]byte, error) { return u[:], nil }

func (u *UUID) UnmarshalBinary(b []byte) error {
	if len(b) != 16 {
		return errors.New("bad uuid")
	}
	copy(u[:], b)
	return nil
}

type FileInfo struct {
	Lname      string      `msgpack:"name"`
	Lsize      int64       `msgpack:"size"`
	Lmode      fs.FileMode `msgpack:"mode"`
	LmodTime   time.Time   `msgpack:"mod_time"`
	Ldev       uint64      `msgpack:"dev"`
	Lino       uint64      `msgpack:"ino"`
	Luid       uint64      `msgpack:"uid"`
	Lgid       uint64      `msgpack:"gid"`
	Lnlink     uint16      `msgpack:"nlink"`
	Lusername  string      `msgpack:"username"`
	Lgroupname string      `msgpack:"groupname"`
	Flags      uint32      `msgpack:"flags"`
}

type Chunk struct {
	Version uint32  `msgpack:"version"`
	MAC     MAC     `msgpack:"MAC"`
	Length  uint32  `msgpack:"length"`
	Entropy float64 `msgpack:"entropy"`
	Flags   uint32  `msgpack:"flags,omitempty"`
}

type Object struct {
	Version     uint32  `msgpack:"version"`
	ContentMAC  MAC     `msgpack:"contentMAC"`
	Chunks      []Chunk `msgpack:"chunks"`
	ContentType string  `msgpack:"content_type,omitempty"`
	Entropy     float64 `msgpack:"entropy,omitempty"`
	Flags       uint32  `msgpack:"flags,omitempty"`
}

type Base struct {
	ID      UUID      `msgpack:"id"`
	Created time.Time `msgpack:"created"`
}

type Header struct {
	Base
	Version    uint32            `msgpack:"version"`
	Name       string            `msgpack:"name,omitempty"`
	Tags       []string          `msgpack:"tags,omitempty"`
	Root       *MAC              `msgpack:"root,omitempty"`
	Duration   time.Duration     `msgpack:"duration"`
	Labels     map[string]string `msgpack:"labels,omitempty"`
	Importer   *Importer         `msgpack:"importer"`
	Errors     int8              `msgpack:"errors"`
	Small      int16             `msgpack:"small"`
	Medium     int32             `msgpack:"medium"`
	Ratio      float32           `msgpack:"ratio"`
	Any        any               `msgpack:"any,omitempty"`
	Data       []byte            `msgpack:"data"`
	Plain      int               `msgpack:"plain"`
	PlainUint  uint              `msgpack:"plain_uint"`
	Bool       bool              `msgpack:"bool"`
	Skipped    string            `msgpack:"-"`
	unexported int
}

type Importer struct {
	Type      string `msgpack:"type"`
	Origin    string `msgpack:"origin"`
	Directory string `msgpack:"directory"`
}

type Tuple struct {
	_msgpack struct{} `msgpack:",as_array"` //nolint:unused // read through reflection
	A        int
	B        string
	C        []uint8
}

type Entry struct {
	Version    uint32    `msgpack:"version"`
	ParentPath string    `msgpack:"parent_path"`
	FileInfo   FileInfo  `msgpack:"file_info"`
	Object     *MAC      `msgpack:"object,omitempty"`
	Xattrs     []MAC     `msgpack:"xattrs,omitempty"`
	Summary    *struct{} `msgpack:"summary,omitempty"`
	MAC        MAC       `msgpack:"-"`
}

func mac(b byte) MAC {
	var m MAC
	for i := range m {
		m[i] = b + byte(i)
	}
	return m
}

func sampleValues() []any {
	when := time.Date(2026, 12, 13, 10, 11, 12, 123456789, time.UTC)
	root := mac(7)
	big := strings.Repeat("x", 70000)
	return []any{
		nil, true, false, 0, 1, -1, 127, 128, -32, -33, 255, 256, 65535, 65536,
		math.MaxInt64, math.MinInt64, uint64(math.MaxUint64), int8(-5), int16(300), int32(-70000),
		uint8(200), uint16(60000), uint32(4000000000), float32(1.5), 3.25, math.Inf(-1),
		"", "short", strings.Repeat("y", 31), strings.Repeat("y", 32), strings.Repeat("z", 256), big,
		[]byte(nil), []byte{}, []byte{1, 2, 3}, bytes.Repeat([]byte{9}, 70000),
		[]string{"a", "b"}, []int{1, -2, 300}, []any{1, "x", nil, 2.5}, [3]int{1, 2, 3},
		time.Time{}, when, time.Unix(1<<34, 1), time.Unix(-1, 0), time.Unix(100, 0), 5 * time.Second,
		map[string]string{"k": "v"}, map[string]any{"k": []any{"v"}}, map[int]string{7: "seven"},
		mac(1), UUID{1, 2, 3},
		FileInfo{Lname: "file.txt", Lsize: 1234, Lmode: 0o644 | fs.ModeDir, LmodTime: when, Lnlink: 1, Lusername: "gilles"},
		&Object{Version: 1, ContentMAC: mac(2), Chunks: []Chunk{{Version: 1, MAC: mac(3), Length: 10, Entropy: 7.5}}},
		Object{},
		Header{
			Base:    Base{ID: UUID{9}, Created: when},
			Version: 2, Name: "snap", Tags: []string{"a"}, Root: &root, Duration: time.Minute,
			Labels: map[string]string{"one": "1"}, Importer: &Importer{Type: "fs", Origin: "host", Directory: "/"},
			Errors: -3, Small: -300, Medium: 1 << 20, Ratio: 0.5, Any: "x", Data: []byte("d"),
			Plain: -100000, PlainUint: 100000, Bool: true, Skipped: "no", unexported: 3,
		},
		Header{},
		Tuple{A: 1, B: "b", C: []uint8{1}},
		Entry{Version: 1, ParentPath: "/", FileInfo: FileInfo{Lname: "x"}, Object: &root, Xattrs: []MAC{mac(4)}},
		&Entry{},
		[]*Entry{nil, {Version: 3}},
	}
}

func vmMarshal(t *testing.T, v any) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := vm.NewEncoder(&buf)
	enc.SetSortMapKeys(true)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("vmihailenco encode %T: %v", v, err)
	}
	return buf.Bytes()
}

// TestSameBytes checks that both libraries produce the same bytes, which
// is what keeps the MACs of existing repositories stable.
func TestSameBytes(t *testing.T) {
	for _, v := range sampleValues() {
		want := vmMarshal(t, v)
		got, err := ours.Marshal(v)
		if err != nil {
			t.Fatalf("encode %T: %v", v, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%T %v:\n got % x\nwant % x", v, v, trunc(got), trunc(want))
		}
	}
}

func trunc(b []byte) []byte {
	if len(b) > 64 {
		return b[:64]
	}
	return b
}

// TestCrossDecode decodes what each library wrote with the other one, into
// the original type, and checks both read the same thing.
func TestCrossDecode(t *testing.T) {
	for _, v := range sampleValues() {
		if v == nil {
			continue
		}
		typ := reflect.TypeOf(v)
		enc := vmMarshal(t, v)

		fromVM := reflect.New(typ)
		if err := vm.Unmarshal(enc, fromVM.Interface()); err != nil {
			t.Fatalf("vmihailenco decode %T: %v", v, err)
		}
		fromOurs := reflect.New(typ)
		if err := ours.Unmarshal(enc, fromOurs.Interface()); err != nil {
			t.Fatalf("decode %T: %v", v, err)
		}
		if !reflect.DeepEqual(fromVM.Elem().Interface(), fromOurs.Elem().Interface()) {
			t.Errorf("%T:\n ours %#v\n   vm %#v", v, fromOurs.Elem().Interface(), fromVM.Elem().Interface())
		}

		ourEnc, err := ours.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		back := reflect.New(typ)
		if err := vm.Unmarshal(ourEnc, back.Interface()); err != nil {
			t.Fatalf("vmihailenco decode of ours %T: %v", v, err)
		}
		if !reflect.DeepEqual(fromVM.Elem().Interface(), back.Elem().Interface()) {
			t.Errorf("%T read back by vmihailenco:\n %#v\n %#v", v, back.Elem().Interface(), fromVM.Elem().Interface())
		}
	}
}

// TestInterfaceDecode checks that decoding into an interface yields the
// same Go types as vmihailenco/msgpack.
func TestInterfaceDecode(t *testing.T) {
	for _, v := range sampleValues() {
		enc := vmMarshal(t, v)
		var a, b any
		errA := vm.Unmarshal(enc, &a)
		errB := ours.Unmarshal(enc, &b)
		if _, ok := b.(map[any]any); ok && errA != nil && errB == nil {
			// vmihailenco cannot decode keys other than strings
			continue
		}
		if errA != nil || errB != nil {
			t.Fatalf("%T: vm %v, ours %v", v, errA, errB)
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%T:\n ours %#v\n   vm %#v", v, b, a)
		}
	}
}
