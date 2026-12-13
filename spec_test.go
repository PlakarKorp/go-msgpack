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
	"encoding/hex"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

func h(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

// specCases are values with the bytes the specification gives them, at
// every boundary between formats.
var specCases = []struct {
	name string
	v    any
	enc  []byte
}{
	{"nil", nil, h("c0")},
	{"false", false, h("c2")},
	{"true", true, h("c3")},
	{"int 0", 0, h("00")},
	{"int 127", 127, h("7f")},
	{"int 128", 128, h("cc 80")},
	{"int 255", 255, h("cc ff")},
	{"int 256", 256, h("cd 0100")},
	{"int 65535", 65535, h("cd ffff")},
	{"int 65536", 65536, h("ce 00010000")},
	{"int max uint32", math.MaxUint32, h("ce ffffffff")},
	{"int max uint32+1", math.MaxUint32 + 1, h("cf 0000000100000000")},
	{"int -1", -1, h("ff")},
	{"int -32", -32, h("e0")},
	{"int -33", -33, h("d0 df")},
	{"int -128", -128, h("d0 80")},
	{"int -129", -129, h("d1 ff7f")},
	{"int -32768", -32768, h("d1 8000")},
	{"int -32769", -32769, h("d2 ffff7fff")},
	{"int min int32", math.MinInt32, h("d2 80000000")},
	{"int min int32-1", math.MinInt32 - 1, h("d3 ffffffff7fffffff")},
	{"int min int64", math.MinInt64, h("d3 8000000000000000")},
	{"uint max", uint(math.MaxUint64), h("cf ffffffffffffffff")},
	{"int8", int8(1), h("d0 01")},
	{"int16", int16(1), h("d1 0001")},
	{"int32", int32(1), h("d2 00000001")},
	{"int64", int64(1), h("d3 0000000000000001")},
	{"uint8", uint8(1), h("cc 01")},
	{"uint16", uint16(1), h("cd 0001")},
	{"uint32", uint32(1), h("ce 00000001")},
	{"uint64", uint64(1), h("cf 0000000000000001")},
	{"uintptr", uintptr(1), h("01")},
	{"float32", float32(1.5), h("ca 3fc00000")},
	{"float64", 1.5, h("cb 3ff8000000000000")},
	{"duration", time.Duration(1), h("d3 0000000000000001")},
	{"str 0", "", h("a0")},
	{"str 31", strings.Repeat("a", 31), append(h("bf"), strings.Repeat("a", 31)...)},
	{"str 32", strings.Repeat("a", 32), append(h("d9 20"), strings.Repeat("a", 32)...)},
	{"str 255", strings.Repeat("a", 255), append(h("d9 ff"), strings.Repeat("a", 255)...)},
	{"str 256", strings.Repeat("a", 256), append(h("da 0100"), strings.Repeat("a", 256)...)},
	{"str 65536", strings.Repeat("a", 65536), append(h("db 00010000"), strings.Repeat("a", 65536)...)},
	{"bin nil", []byte(nil), h("c0")},
	{"bin 0", []byte{}, h("c4 00")},
	{"bin 1", []byte{7}, h("c4 01 07")},
	{"bin 256", make([]byte, 256), append(h("c5 0100"), make([]byte, 256)...)},
	{"bin 65536", make([]byte, 65536), append(h("c6 00010000"), make([]byte, 65536)...)},
	{"byte array", [2]byte{1, 2}, h("c4 02 0102")},
	{"array 0", []int{}, h("90")},
	{"array nil", []int(nil), h("c0")},
	{"array 15", make([]int, 15), append(h("9f"), make([]byte, 15)...)},
	{"array 16", make([]int, 16), append(h("dc 0010"), make([]byte, 16)...)},
	{"array 65536", make([]int, 65536), append(h("dd 00010000"), make([]byte, 65536)...)},
	{"go array", [2]int{1, 2}, h("92 01 02")},
	{"map 0", map[string]int{}, h("80")},
	{"map nil", map[string]int(nil), h("c0")},
	{"map 1", map[string]int{"a": 1}, h("81 a161 01")},
	{"map sorted", map[string]int{"b": 2, "a": 1, "c": 3}, h("83 a161 01 a162 02 a163 03")},
	{"map sorted by string", map[string]int{"aa": 1, "b": 2}, h("82 a26161 01 a162 02")},
	{"map int keys sorted", map[int]bool{3: true, -1: false, 2: true}, h("83 02c3 03c3 ffc2")},
	{"time 32", time.Unix(1, 0), h("d6 ff 00000001")},
	{"time 64", time.Unix(1, 1), h("d7 ff 0000000400000001")},
	{"time 96", time.Unix(1<<34, 0), h("c7 0c ff 00000000 0000000400000000")},
	{"time negative", time.Unix(-1, 0), h("c7 0c ff 00000000 ffffffffffffffff")},
	{"ext", msgpack.RawExt{Type: 5, Data: []byte{1}}, h("d4 05 01")},
	{"ext 2", msgpack.RawExt{Type: 5, Data: []byte{1, 2}}, h("d5 05 0102")},
	{"ext 4", msgpack.RawExt{Type: 5, Data: make([]byte, 4)}, h("d6 05 00000000")},
	{"ext 8", msgpack.RawExt{Type: 5, Data: make([]byte, 8)}, h("d7 05 0000000000000000")},
	{"ext 16", msgpack.RawExt{Type: 5, Data: make([]byte, 16)}, append(h("d8 05"), make([]byte, 16)...)},
	{"ext 0", msgpack.RawExt{Type: -5, Data: []byte{}}, h("c7 00 fb")},
	{"ext 3", msgpack.RawExt{Type: 5, Data: make([]byte, 3)}, h("c7 03 05 000000")},
	{"ext 256", msgpack.RawExt{Type: 5, Data: make([]byte, 256)}, append(h("c8 0100 05"), make([]byte, 256)...)},
	{"ext 65536", msgpack.RawExt{Type: 5, Data: make([]byte, 65536)}, append(h("c9 00010000 05"), make([]byte, 65536)...)},
}

func TestSpecEncode(t *testing.T) {
	for _, tc := range specCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := msgpack.Marshal(tc.v)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, tc.enc) {
				t.Fatalf("got % x, want % x", head(got), head(tc.enc))
			}
			if !msgpack.Valid(got) {
				t.Fatal("output is not valid")
			}
		})
	}
}

func TestSpecDecode(t *testing.T) {
	for _, tc := range specCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.v == nil {
				var v any = 1
				if err := msgpack.Unmarshal(tc.enc, &v); err != nil || v != nil {
					t.Fatalf("got %v, %v", v, err)
				}
				return
			}
			p := reflect.New(reflect.TypeOf(tc.v))
			if err := msgpack.Unmarshal(tc.enc, p.Interface()); err != nil {
				t.Fatal(err)
			}
			got := p.Elem().Interface()
			if tm, ok := tc.v.(time.Time); ok {
				if !got.(time.Time).Equal(tm) {
					t.Fatalf("got %v, want %v", got, tm)
				}
				return
			}
			if !reflect.DeepEqual(got, tc.v) {
				t.Fatalf("got %#v, want %#v", head(got), head(tc.v))
			}
		})
	}
}

func head(v any) any {
	switch b := v.(type) {
	case []byte:
		if len(b) > 32 {
			return b[:32]
		}
	case string:
		if len(b) > 32 {
			return b[:32]
		}
	}
	return v
}

func TestTypeOf(t *testing.T) {
	want := map[byte]msgpack.Type{
		0x00: msgpack.UintType, 0x7f: msgpack.UintType, 0x80: msgpack.MapType, 0x8f: msgpack.MapType,
		0x90: msgpack.ArrayType, 0x9f: msgpack.ArrayType, 0xa0: msgpack.StrType, 0xbf: msgpack.StrType,
		0xc0: msgpack.NilType, 0xc1: msgpack.InvalidType, 0xc2: msgpack.BoolType, 0xc3: msgpack.BoolType,
		0xc4: msgpack.BinType, 0xc6: msgpack.BinType, 0xc7: msgpack.ExtType, 0xc9: msgpack.ExtType,
		0xca: msgpack.FloatType, 0xcb: msgpack.FloatType, 0xcc: msgpack.UintType, 0xcf: msgpack.UintType,
		0xd0: msgpack.IntType, 0xd3: msgpack.IntType, 0xd4: msgpack.ExtType, 0xd8: msgpack.ExtType,
		0xd9: msgpack.StrType, 0xdb: msgpack.StrType, 0xdc: msgpack.ArrayType, 0xdd: msgpack.ArrayType,
		0xde: msgpack.MapType, 0xdf: msgpack.MapType, 0xe0: msgpack.IntType, 0xff: msgpack.IntType,
	}
	for c, typ := range want {
		if got := msgpack.TypeOf(c); got != typ {
			t.Errorf("TypeOf(%#x) = %v, want %v", c, got, typ)
		}
	}
	names := map[msgpack.Type]string{
		msgpack.InvalidType: "invalid", msgpack.NilType: "nil", msgpack.BoolType: "bool",
		msgpack.IntType: "int", msgpack.UintType: "uint", msgpack.FloatType: "float",
		msgpack.StrType: "str", msgpack.BinType: "bin", msgpack.ArrayType: "array",
		msgpack.MapType: "map", msgpack.ExtType: "ext", msgpack.Type(200): "invalid",
	}
	for typ, name := range names {
		if typ.String() != name {
			t.Errorf("%d.String() = %q, want %q", typ, typ.String(), name)
		}
	}
}
