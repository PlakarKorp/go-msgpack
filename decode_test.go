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
	"errors"
	"io"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

type namedInt int16
type namedBytes []byte
type namedByte byte
type namedByteArray [2]namedByte

// decodeCases decode an input into a fresh value of the type of want.
var decodeCases = []struct {
	name string
	in   []byte
	want any
}{
	{"nil to int", h("c0"), 0},
	{"nil to bool", h("c0"), false},
	{"nil to string", h("c0"), ""},
	{"nil to float", h("c0"), 0.0},
	{"nil to slice", h("c0"), []int(nil)},
	{"nil to bytes", h("c0"), []byte(nil)},
	{"nil to byte array", h("c0"), [2]byte{}},
	{"nil to array", h("c0"), [2]int{}},
	{"nil to map", h("c0"), map[string]int(nil)},
	{"nil to pointer", h("c0"), (*int)(nil)},
	{"nil to struct", h("c0"), struct{ A int }{}},
	{"nil to time", h("c0"), time.Time{}},
	{"uint8 to int", h("cc ff"), 255},
	{"int64 to int8", h("d3 ffffffffffffff80"), int8(-128)},
	{"uint64 to int64", h("cf 7fffffffffffffff"), int64(math.MaxInt64)},
	{"int8 to uint", h("d0 05"), uint(5)},
	{"fixint to uint8", h("7f"), uint8(127)},
	{"int to named", h("d1 0102"), namedInt(0x102)},
	{"uint16", h("cd ffff"), uint16(math.MaxUint16)},
	{"uint32", h("ce ffffffff"), uint32(math.MaxUint32)},
	{"int16", h("d1 8000"), int16(math.MinInt16)},
	{"int32", h("d2 80000000"), int32(math.MinInt32)},
	{"uintptr", h("05"), uintptr(5)},
	{"int to float64", h("d0 fe"), -2.0},
	{"uint to float32", h("cc ff"), float32(255)},
	{"float32 to float64", h("ca 3fc00000"), 1.5},
	{"float64 to float32", h("cb 3ff8000000000000"), float32(1.5)},
	{"float64 inf to float32", h("cb 7ff0000000000000"), float32(math.Inf(1))},
	{"bin to string", h("c4 02 6869"), "hi"},
	{"str to bytes", h("a2 6869"), []byte("hi")},
	{"str to named bytes", h("a1 61"), namedBytes("a")},
	{"bin to named byte array", h("c4 02 0102"), namedByteArray{1, 2}},
	{"str8 to string", h("d9 01 61"), "a"},
	{"str16 to string", h("da 0001 61"), "a"},
	{"str32 to string", h("db 00000001 61"), "a"},
	{"bin16", h("c5 0001 61"), []byte("a")},
	{"bin32", h("c6 00000001 61"), []byte("a")},
	{"array16", h("dc 0001 01"), []int{1}},
	{"array32", h("dd 00000001 01"), []int{1}},
	{"map16", h("de 0001 a161 01"), map[string]int{"a": 1}},
	{"map32", h("df 00000001 a161 01"), map[string]int{"a": 1}},
	{"empty array to slice", h("90"), []int{}},
	{"array of pointers", h("92 c0 01"), []*int{nil, ptr(1)}},
	{"duplicate keys keep the last", h("82 a161 01 a161 02"), map[string]int{"a": 2}},
	{"map with int keys", h("82 01 a161 ff a162"), map[int8]string{1: "a", -1: "b"}},
	{"map with interface keys", h("82 01 a161 a162 c3"), map[any]any{int8(1): "a", "b": true}},
	{"time ext 13", h("d6 0d 00000001"), time.Unix(1, 0)},
	{"time array", h("92 01 02"), time.Unix(1, 2)},
	{"time string", h("b4 323030392d31312d31305432333a30303a30305a"), time.Date(2009, 11, 10, 23, 0, 0, 0, time.UTC)},
	{"zero time is utc", h("c7 0c ff 00000000 fffffff1886e0900"), time.Time{}},
	{"interface nested", h("82 a161 91 c0 a162 81 01 02"), map[string]any{"a": []any{nil}, "b": map[any]any{int8(1): int8(2)}}},
	{"raw ext", h("d4 05 01"), msgpack.RawExt{Type: 5, Data: []byte{1}}},
	{"raw message", h("92 01 02"), msgpack.RawMessage(h("92 01 02"))},
}

func ptr[T any](v T) *T { return &v }

func TestDecodeKinds(t *testing.T) {
	for _, tc := range decodeCases {
		t.Run(tc.name, func(t *testing.T) {
			p := reflect.New(reflect.TypeOf(tc.want))
			if err := msgpack.Unmarshal(tc.in, p.Interface()); err != nil {
				t.Fatal(err)
			}
			got := p.Elem().Interface()
			if tm, ok := tc.want.(time.Time); ok {
				if !got.(time.Time).Equal(tm) || got.(time.Time).IsZero() != tm.IsZero() {
					t.Fatalf("got %v, want %v", got, tm)
				}
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

// errorCases must fail with an error matching want, or any error when want
// is nil.
var errorCases = []struct {
	name   string
	in     []byte
	target any
	want   error
}{
	{"int8 overflow", h("cc 80"), new(int8), nil},
	{"int8 underflow", h("d1 ff7f"), new(int8), nil},
	{"int64 overflow", h("cf 8000000000000000"), new(int64), nil},
	{"uint8 overflow", h("cd 0100"), new(uint8), nil},
	{"negative to uint", h("ff"), new(uint), nil},
	{"negative int64 to uint64", h("d3 ffffffffffffffff"), new(uint64), nil},
	{"float to int", h("ca 3fc00000"), new(int), nil},
	{"str to int", h("a0"), new(int), nil},
	{"str to uint", h("a0"), new(uint), nil},
	{"str to float", h("a0"), new(float64), nil},
	{"float64 overflows float32", h("cb 47f0000000000000"), new(float32), nil},
	{"int to bool", h("01"), new(bool), nil},
	{"int to string", h("01"), new(string), nil},
	{"int to bytes", h("01"), new([]byte), nil},
	{"int to byte array", h("01"), new([2]byte), nil},
	{"short byte array", h("c4 01 01"), new([2]byte), nil},
	{"long byte array", h("c4 03 010203"), new([2]byte), nil},
	{"int to slice", h("01"), new([]int), nil},
	{"int to array", h("01"), new([2]int), nil},
	{"short array", h("91 01"), new([2]int), nil},
	{"bad array element", h("92 01 a0"), new([2]int), nil},
	{"bad slice element", h("92 01 a0"), new([]int), nil},
	{"int to map", h("01"), new(map[string]int), nil},
	{"bad map key", h("81 01 01"), new(map[string]int), nil},
	{"bad map value", h("81 a0 a0"), new(map[string]int), nil},
	{"unhashable key", h("81 90 01"), new(map[any]int), nil},
	{"unhashable nested key", h("81 91 90 01"), new(map[[1]any]int), nil},
	{"unhashable interface key", h("81 90 01"), new(any), nil},
	{"int to struct", h("01"), new(struct{ A int }), nil},
	{"bad struct key", h("81 01 01"), new(struct{ A int }), nil},
	{"bad struct value", h("81 a141 a0"), new(struct{ A int }), nil},
	{"bad struct skip", h("81 a142 c1"), new(struct{ A int }), msgpack.ErrInvalidCode},
	{"int to time", h("01"), new(time.Time), nil},
	{"bad time ext type", h("d6 05 00000001"), new(time.Time), nil},
	{"bad time ext length", h("d5 ff 0000"), new(time.Time), nil},
	{"bad time nanoseconds", h("d7 ff ffffffff00000000"), new(time.Time), nil},
	{"bad time nanoseconds 96", h("c7 0c ff 3b9aca00 0000000000000000"), new(time.Time), nil},
	{"bad time in interface", h("d5 ff 0000"), new(any), nil},
	{"bad time array", h("92 a0 01"), new(time.Time), nil},
	{"bad time array nsec", h("92 01 a0"), new(time.Time), nil},
	{"bad time string", h("a1 78"), new(time.Time), nil},
	{"reserved code", h("c1"), new(any), msgpack.ErrInvalidCode},
	{"reserved code skipped", h("91 c1"), new(msgpack.RawMessage), msgpack.ErrInvalidCode},
	{"not an ext", h("01"), new(msgpack.RawExt), nil},
	{"interface does not fit", h("01"), new(error), nil},
	{"str to non-empty interface", h("a0"), new(interface{ M() }), nil},
	{"bool to nil", h("c3"), nil, nil},
	{"unsupported chan", h("c0"), new(chan int), nil},
	{"unsupported in struct", h("81 a141 01"), new(struct{ A func() }), nil},
	{"truncated", h("cd 01"), new(int), io.ErrUnexpectedEOF},
	{"empty", nil, new(int), io.EOF},
}

func TestDecodeErrors(t *testing.T) {
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			err := msgpack.Unmarshal(tc.in, tc.target)
			if err == nil {
				t.Fatalf("decoded into %v", reflect.ValueOf(tc.target).Elem())
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err.Error() == "" {
				t.Fatal("empty error message")
			}
		})
	}
}

// TestTruncated cuts valid encodings at every byte: each prefix must fail
// with io.ErrUnexpectedEOF, never decode or panic.
func TestTruncated(t *testing.T) {
	for _, tc := range specCases {
		if len(tc.enc) > 300 || tc.v == nil {
			continue
		}
		for n := 1; n < len(tc.enc); n++ {
			for _, target := range []any{reflect.New(reflect.TypeOf(tc.v)).Interface(), new(any), new(msgpack.RawMessage)} {
				err := msgpack.Unmarshal(tc.enc[:n], target)
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("%s cut at %d into %T: %v", tc.name, n, target, err)
				}
			}
			if msgpack.Valid(tc.enc[:n]) {
				t.Fatalf("%s cut at %d is valid", tc.name, n)
			}
		}
	}
}

func TestDecodeInterfaceTypes(t *testing.T) {
	cases := []struct {
		in          []byte
		exact, lose any
	}{
		{h("05"), int8(5), int64(5)},
		{h("ff"), int8(-1), int64(-1)},
		{h("cc 05"), uint8(5), uint64(5)},
		{h("cd 0005"), uint16(5), uint64(5)},
		{h("ce 00000005"), uint32(5), uint64(5)},
		{h("cf 0000000000000005"), uint64(5), uint64(5)},
		{h("d0 fb"), int8(-5), int64(-5)},
		{h("d1 fffb"), int16(-5), int64(-5)},
		{h("d2 fffffffb"), int32(-5), int64(-5)},
		{h("d3 fffffffffffffffb"), int64(-5), int64(-5)},
		{h("ca 3fc00000"), float32(1.5), 1.5},
		{h("cb 3ff8000000000000"), 1.5, 1.5},
		{h("c2"), false, false},
		{h("c3"), true, true},
		{h("c4 01 61"), []byte("a"), "a"},
		{h("d9 01 61"), "a", "a"},
		{h("a1 61"), "a", "a"},
		{h("91 05"), []any{int8(5)}, []any{int64(5)}},
		{h("dc 0001 05"), []any{int8(5)}, []any{int64(5)}},
		{h("de 0001 c4 0161 05"), map[string]any{"a": int8(5)}, map[string]any{"a": int64(5)}},
		{h("81 c0 05"), map[string]any{"": int8(5)}, map[string]any{"": int64(5)}},
		{h("82 a161 01 02 03"), map[any]any{"a": int8(1), int8(2): int8(3)}, map[any]any{"a": int64(1), int64(2): int64(3)}},
		{h("d4 05 01"), msgpack.RawExt{Type: 5, Data: []byte{1}}, msgpack.RawExt{Type: 5, Data: []byte{1}}},
	}
	for _, tc := range cases {
		exact, err := msgpack.NewDecoderBytes(tc.in).DecodeInterface()
		if err != nil || !reflect.DeepEqual(exact, tc.exact) {
			t.Errorf("% x: got %#v, %v, want %#v", tc.in, exact, err, tc.exact)
		}
		loose, err := msgpack.NewDecoderBytes(tc.in).DecodeInterfaceLoose()
		if err != nil || !reflect.DeepEqual(loose, tc.lose) {
			t.Errorf("% x loose: got %#v, %v, want %#v", tc.in, loose, err, tc.lose)
		}
		d := msgpack.NewDecoderBytes(tc.in)
		d.UseLooseInterfaceDecoding(true)
		var v any
		if err := d.Decode(&v); err != nil || !reflect.DeepEqual(v, tc.lose) {
			t.Errorf("% x Decode loose: got %#v, %v", tc.in, v, err)
		}
	}
}

func TestDecodeInterfaceErrors(t *testing.T) {
	for _, in := range [][]byte{
		h("cd 01"), h("a2 61"), h("c4 02 61"), h("dc 01"), h("dc 0001"), h("de 0001"), h("de 01"), h("81 a161"),
		h("81 a2"), h("82 a161 01 01"), h("82 a161 01 90"), h("82 a161 01 01 a2"), h("d4 05"), h("c7 05"), h("ca 01"),
		h("cb 01"),
	} {
		if _, err := msgpack.NewDecoderBytes(in).DecodeInterface(); err == nil {
			t.Errorf("% x: decoded", in)
		}
	}
}

func TestDecodeIntoExisting(t *testing.T) {
	// maps merge, pointers are reused, struct fields absent from the input
	// keep their value
	m := map[string]int{"keep": 1}
	if err := msgpack.Unmarshal(h("81 a161 02"), &m); err != nil || !reflect.DeepEqual(m, map[string]int{"keep": 1, "a": 2}) {
		t.Fatalf("map: %v %v", m, err)
	}
	n := 5
	p := &n
	if err := msgpack.Unmarshal(h("07"), &p); err != nil || p != &n || n != 7 {
		t.Fatalf("pointer: %v %v", n, err)
	}
	type S struct{ A, B int }
	s := S{A: 1, B: 2}
	if err := msgpack.Unmarshal(h("81 a141 09"), &s); err != nil || s != (S{9, 2}) {
		t.Fatalf("struct: %v %v", s, err)
	}
	if err := msgpack.Unmarshal(h("c0"), &p); err != nil || p != nil {
		t.Fatalf("nil pointer: %v %v", p, err)
	}

	// an interface holding a pointer decodes into it
	var target int
	var i any = &target
	if err := msgpack.Unmarshal(h("09"), &i); err != nil || target != 9 || i != any(&target) {
		t.Fatalf("interface pointer: %v %v", target, err)
	}
	if err := msgpack.Unmarshal(h("c0"), &i); err != nil || i != nil {
		t.Fatalf("interface nil: %v %v", i, err)
	}
	// one holding a value is replaced
	i = 5
	if err := msgpack.Unmarshal(h("a161"), &i); err != nil || i != "a" {
		t.Fatalf("interface value: %v %v", i, err)
	}
	// errors decode from their message
	var e error
	if err := msgpack.Unmarshal(h("a3 626164"), &e); err != nil || e == nil || e.Error() != "bad" {
		t.Fatalf("error: %v %v", e, err)
	}
}

func TestDecodeArgument(t *testing.T) {
	var n int
	for _, v := range []any{nil, n, (*int)(nil)} {
		if err := msgpack.Unmarshal(h("01"), v); err == nil {
			t.Errorf("decoded into %#v", v)
		}
	}
	if err := msgpack.NewDecoderBytes(h("01")).DecodeValue(reflect.ValueOf(n)); err == nil {
		t.Error("DecodeValue into an unsettable value")
	}
	v := reflect.New(reflect.TypeFor[int]()).Elem()
	if err := msgpack.NewDecoderBytes(h("01")).DecodeValue(v); err != nil || v.Int() != 1 {
		t.Errorf("DecodeValue: %v %v", v, err)
	}
}

// TestDecodeTypedFastPaths covers the pointer types Decode handles without
// reflection, with nil pointers of the same types falling back to it.
func TestDecodeTypedFastPaths(t *testing.T) {
	in := h("a1 61")
	var s string
	var b []byte
	var tm time.Time
	if err := msgpack.Unmarshal(in, &s); err != nil || s != "a" {
		t.Fatal(s, err)
	}
	if err := msgpack.Unmarshal(in, &b); err != nil || string(b) != "a" {
		t.Fatal(b, err)
	}
	var i int
	var i64 int64
	var u64 uint64
	var bo bool
	if err := msgpack.Unmarshal(h("05"), &i); err != nil || i != 5 {
		t.Fatal(i, err)
	}
	if err := msgpack.Unmarshal(h("05"), &i64); err != nil || i64 != 5 {
		t.Fatal(i64, err)
	}
	if err := msgpack.Unmarshal(h("05"), &u64); err != nil || u64 != 5 {
		t.Fatal(u64, err)
	}
	if err := msgpack.Unmarshal(h("c3"), &bo); err != nil || !bo {
		t.Fatal(bo, err)
	}
	if err := msgpack.Unmarshal(h("d6 ff 00000001"), &tm); err != nil || tm.Unix() != 1 {
		t.Fatal(tm, err)
	}
	for _, p := range []any{(*string)(nil), (*[]byte)(nil), (*int)(nil), (*int64)(nil), (*uint64)(nil), (*bool)(nil), (*any)(nil), (*time.Time)(nil)} {
		if err := msgpack.Unmarshal(h("c0"), p); err == nil {
			t.Errorf("decoded into %T(nil)", p)
		}
	}
}

func TestDecodeMethods(t *testing.T) {
	d := msgpack.NewDecoderBytes(h(
		"c0 c3 c2 c0 d0ff d1fffe d2fffffffd d3fffffffffffffffc 01 cc02 cd0003 ce00000004 cf0000000000000005" +
			"ca3fc00000 cb3ff8000000000000 05 a161 c401ff 92 01 02 81 a161 01 d6ff00000001 d40501 c4 02 0102 d6 05 00000000" +
			"c0 93 01 02 03 d3 0000000000000001",
	))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(d.DecodeNil())
	b, err := d.DecodeBool()
	must(err)
	if !b {
		t.Fatal("bool")
	}
	if b, _ := d.DecodeBool(); b {
		t.Fatal("false")
	}
	if b, _ := d.DecodeBool(); b {
		t.Fatal("nil bool")
	}
	if n, err := d.DecodeInt8(); n != -1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeInt16(); n != -2 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeInt32(); n != -3 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeInt64(); n != -4 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeUint(); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeUint8(); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeUint16(); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeUint32(); n != 4 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := d.DecodeUint64(); n != 5 || err != nil {
		t.Fatal(n, err)
	}
	if f, err := d.DecodeFloat32(); f != 1.5 || err != nil {
		t.Fatal(f, err)
	}
	if f, err := d.DecodeFloat64(); f != 1.5 || err != nil {
		t.Fatal(f, err)
	}
	if n, err := d.DecodeInt(); n != 5 || err != nil {
		t.Fatal(n, err)
	}
	if s, err := d.DecodeString(); s != "a" || err != nil {
		t.Fatal(s, err)
	}
	if b, err := d.DecodeBytes(); len(b) != 1 || b[0] != 0xff || err != nil {
		t.Fatal(b, err)
	}
	if s, err := d.DecodeSlice(); len(s) != 2 || err != nil {
		t.Fatal(s, err)
	}
	if m, err := d.DecodeMap(); m["a"] != int8(1) || err != nil {
		t.Fatal(m, err)
	}
	if tm, err := d.DecodeTime(); tm.Unix() != 1 || err != nil {
		t.Fatal(tm, err)
	}
	if typ, data, err := d.DecodeExt(); typ != 5 || len(data) != 1 || err != nil {
		t.Fatal(typ, data, err)
	}
	if n, err := d.DecodeBytesLen(); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	buf := make([]byte, 2)
	must(d.ReadFull(buf))
	if typ, n, err := d.DecodeExtHeader(); typ != 5 || n != 4 || err != nil {
		t.Fatal(typ, n, err)
	}
	must(d.ReadFull(make([]byte, 4)))
	if m, err := d.DecodeUntypedMap(); m != nil || err != nil {
		t.Fatal(m, err)
	}
	if n, err := d.DecodeArrayLen(); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	var x, y, z int
	must(d.DecodeMulti(&x, &y, &z))
	if x+y+z != 6 {
		t.Fatal(x, y, z)
	}
	if dur, err := d.DecodeDuration(); dur != 1 || err != nil {
		t.Fatal(dur, err)
	}
	if _, err := d.PeekCode(); err != io.EOF {
		t.Fatal(err)
	}
	if err := d.DecodeMulti(&x); err != io.EOF {
		t.Fatal(err)
	}
}

func TestDecodeMethodErrors(t *testing.T) {
	str := func() *msgpack.Decoder { return msgpack.NewDecoderBytes(h("a0")) }
	empty := func() *msgpack.Decoder { return msgpack.NewDecoderBytes(nil) }
	for name, f := range map[string]func(*msgpack.Decoder) error{
		"nil":        func(d *msgpack.Decoder) error { return d.DecodeNil() },
		"bool":       func(d *msgpack.Decoder) error { _, err := d.DecodeBool(); return err },
		"int":        func(d *msgpack.Decoder) error { _, err := d.DecodeInt(); return err },
		"uint":       func(d *msgpack.Decoder) error { _, err := d.DecodeUint(); return err },
		"float32":    func(d *msgpack.Decoder) error { _, err := d.DecodeFloat32(); return err },
		"array len":  func(d *msgpack.Decoder) error { _, err := d.DecodeArrayLen(); return err },
		"map len":    func(d *msgpack.Decoder) error { _, err := d.DecodeMapLen(); return err },
		"ext header": func(d *msgpack.Decoder) error { _, _, err := d.DecodeExtHeader(); return err },
		"ext":        func(d *msgpack.Decoder) error { _, _, err := d.DecodeExt(); return err },
		"time":       func(d *msgpack.Decoder) error { _, err := d.DecodeTime(); return err },
	} {
		if err := f(str()); err == nil {
			t.Errorf("%s decoded a str", name)
		}
		if err := f(empty()); err == nil {
			t.Errorf("%s decoded nothing", name)
		}
	}
	for name, f := range map[string]func(*msgpack.Decoder) error{
		"string":    func(d *msgpack.Decoder) error { _, err := d.DecodeString(); return err },
		"bytes":     func(d *msgpack.Decoder) error { _, err := d.DecodeBytes(); return err },
		"bytes len": func(d *msgpack.Decoder) error { _, err := d.DecodeBytesLen(); return err },
		"read full": func(d *msgpack.Decoder) error { return d.ReadFull(make([]byte, 1)) },
		"float64":   func(d *msgpack.Decoder) error { _, err := d.DecodeFloat64(); return err },
		"raw":       func(d *msgpack.Decoder) error { _, err := d.DecodeRaw(); return err },
		"skip":      func(d *msgpack.Decoder) error { return d.Skip() },
		"interface": func(d *msgpack.Decoder) error { _, err := d.DecodeInterface(); return err },
	} {
		if err := f(empty()); err == nil {
			t.Errorf("%s decoded nothing", name)
		}
	}
	if _, err := msgpack.NewDecoderBytes(h("01")).DecodeBytesLen(); err == nil {
		t.Error("bytes len of an int")
	}
	if _, _, err := msgpack.NewDecoderBytes(h("d4 05")).DecodeExt(); err == nil {
		t.Error("truncated ext")
	}
	if _, _, err := msgpack.NewDecoderBytes(h("c7")).DecodeExtHeader(); err == nil {
		t.Error("truncated ext header")
	}
	if _, _, err := msgpack.NewDecoderBytes(h("c7 01")).DecodeExtHeader(); err == nil {
		t.Error("ext header without type")
	}
	for _, in := range [][]byte{h("d6"), h("d6 ff"), h("d6 ff 01"), h("91"), h("92 01")} {
		if _, err := msgpack.NewDecoderBytes(in).DecodeTime(); err == nil {
			t.Errorf("% x: decoded a time", in)
		}
	}
}
