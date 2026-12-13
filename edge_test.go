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
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

// richValues hold every kind of field the reflection decoders handle.
func richValues(t *testing.T) []any {
	c := Celsius(2)
	when := time.Unix(1700000000, 7)
	if err := msgpack.RegisterExt(40, Version{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { msgpack.UnregisterExt(40) })
	type withExt struct {
		V Version  `msgpack:"v"`
		P *Version `msgpack:"p"`
	}
	type asArray struct {
		_msgpack struct{} `msgpack:",as_array"` //nolint:unused
		A        int
		B        []string
		C        Point
	}
	return []any{
		fuzzStruct{
			A: 1, B: "b", C: []byte{1}, D: map[string]uint16{"x": 1}, E: &fuzzStruct{A: 2, H: when},
			F: []float32{1}, G: [4]byte{1, 2, 3, 4}, H: when, I: []any{1, "x", map[string]any{"k": []byte{1}}},
			J: map[int8][]bool{1: {true}}, K: [2]int64{1, 2}, L: Point{1, 2}, M: &c, N: "n",
			O: msgpack.RawExt{Type: 1, Data: []byte{1}}, P: msgpack.RawMessage{1}, Q: errors.New("q"), R: 1.5,
		},
		withExt{V: Version{1, 2}, P: &Version{3, 4}},
		asArray{A: 1, B: []string{"x"}, C: Point{3, 4}},
		map[string][]map[int]string{"a": {{1: "one"}}},
		[]*Node{{V: 1, Children: []*Node{{V: 2}}}},
		[2][]bool{{true}, {false}},
		netipAddrs(),
		struct {
			B bool        `msgpack:"b"`
			U uint8       `msgpack:"u"`
			S string      `msgpack:"s"`
			T *time.Time  `msgpack:"t"`
			I interface{} `msgpack:"i"`
			X *Point      `msgpack:"x"`
		}{true, 7, "s", &when, &c, &Point{}},
	}
}

// TestTruncatedTyped cuts rich values at every byte, through the byte
// slice and every reader: each must fail with io.ErrUnexpectedEOF.
func TestTruncatedTyped(t *testing.T) {
	for _, v := range richValues(t) {
		enc, err := msgpack.Marshal(v)
		if err != nil {
			t.Fatalf("%T: %v", v, err)
		}
		typ := reflect.TypeOf(v)
		full := reflect.New(typ)
		if err := msgpack.Unmarshal(enc, full.Interface()); err != nil {
			t.Fatalf("%T: %v", v, err)
		}
		for n := 0; n < len(enc); n++ {
			want := io.ErrUnexpectedEOF
			if n == 0 {
				want = io.EOF
			}
			if err := msgpack.Unmarshal(enc[:n], reflect.New(typ).Interface()); !errors.Is(err, want) {
				t.Fatalf("%T cut at %d: %v", v, n, err)
			}
			for name, wrap := range readers {
				err := msgpack.NewDecoder(wrap(enc[:n])).Decode(reflect.New(typ).Interface())
				if !errors.Is(err, want) {
					t.Fatalf("%s: %T cut at %d: %v", name, v, n, err)
				}
			}
		}
	}
}

type twoBinaries struct {
	time.Time
	Other
}

// Other marshals itself like time.Time: embedded beside it, none of the
// methods is promoted, so the struct encodes field by field.
type Other struct{ N int }

func (o Other) MarshalBinary() ([]byte, error) { return []byte{byte(o.N)}, nil }
func (o Other) MarshalText() ([]byte, error)   { return []byte{byte(o.N)}, nil }
func (o *Other) UnmarshalText(b []byte) error  { return o.UnmarshalBinary(b) }

func (o *Other) UnmarshalBinary(b []byte) error {
	if len(b) != 1 {
		return errors.New("bad other")
	}
	o.N = int(b[0])
	return nil
}

type twoExts struct {
	Version
	Tag2
}

type Tag2 struct{}

func (Tag2) MarshalMsgpack() ([]byte, error) { return []byte{0xc0}, nil }

func TestAmbiguousEmbedding(t *testing.T) {
	v := twoBinaries{time.Unix(1, 0), Other{5}}
	b, err := msgpack.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := msgpack.NewDecoderBytes(b).DecodeMapLen(); n != 2 || err != nil {
		t.Fatalf("% x", b)
	}
	got := roundTrip(t, v)
	if !got.Equal(v.Time) || got.Other != v.Other {
		t.Fatal(got)
	}
	var o Other
	if err := msgpack.Unmarshal(h("c4 02 0102"), &o); err == nil {
		t.Fatal("bad other decoded")
	}

	if err := msgpack.RegisterExt(41, Version{}); err != nil {
		t.Fatal(err)
	}
	defer msgpack.UnregisterExt(41)
	encodes(t, twoExts{Version: Version{1, 2}}, "82 a756657273696f6e d5 29 0102 a454616732 c0")
}

func TestLengthLimits(t *testing.T) {
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	for name, f := range map[string]func() error{
		"array":  func() error { return enc.EncodeArrayLen(1 << 32) },
		"map":    func() error { return enc.EncodeMapLen(1 << 32) },
		"str":    func() error { return enc.EncodeStringLen(1 << 32) },
		"bin":    func() error { return enc.EncodeBytesLen(1 << 32) },
		"ext":    func() error { return enc.EncodeExtHeader(1, 1<<32) },
		"ext <0": func() error { return enc.EncodeExtHeader(1, -1) },
		"slice":  func() error { return enc.Encode(make([]struct{}, 1<<32+1)) },
		"array type": func() error {
			return enc.EncodeValue(reflect.New(reflect.ArrayOf(1<<32+1, reflect.TypeFor[struct{}]())).Elem())
		},
	} {
		if err := f(); !errors.Is(err, msgpack.ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
		if buf.Len() != 0 {
			t.Errorf("%s: wrote % x", name, buf.Bytes())
		}
	}
	if err := enc.Encode(1); err != nil || !bytes.Equal(buf.Bytes(), h("01")) {
		t.Fatalf("after the errors: % x %v", buf.Bytes(), err)
	}
	if _, err := msgpack.Marshal(make([]struct{}, 1<<32+1)); !errors.Is(err, msgpack.ErrTooLarge) {
		t.Fatal(err)
	}

	// a custom encoder sees the error of its own calls, and the value
	// fails as a whole
	if _, err := msgpack.Marshal(lengthy{}); !errors.Is(err, msgpack.ErrTooLarge) {
		t.Fatal(err)
	}

	big := make(map[int]bool, 1<<16)
	for i := 0; i < 1<<16; i++ {
		big[i] = true
	}
	b, err := msgpack.Marshal(big)
	if err != nil || !bytes.Equal(b[:5], h("df 00010000")) {
		t.Fatalf("map32: % x %v", b[:5], err)
	}
	if got := roundTrip(t, big); len(got) != 1<<16 {
		t.Fatal(len(got))
	}
}

type lengthy struct{}

func (lengthy) EncodeMsgpack(e *msgpack.Encoder) error {
	if err := e.EncodeArrayLen(1 << 32); err != nil {
		return err
	}
	return nil
}

func TestEdgeDecoding(t *testing.T) {
	type boolField struct {
		B bool `msgpack:"b"`
	}
	var bf boolField
	if err := msgpack.Unmarshal(h("81 a162 01"), &bf); err == nil {
		t.Error("int decoded into a bool field")
	}
	if err := msgpack.Unmarshal(h("81 a162 c3"), &bf); err != nil || !bf.B {
		t.Error(bf, err)
	}

	type key struct{ A any }
	var mk map[key]int
	if err := msgpack.Unmarshal(h("81 81 a141 90 01"), &mk); err == nil {
		t.Error("unhashable struct key decoded")
	}
	if err := msgpack.Unmarshal(h("81 81 a141 01 02"), &mk); err != nil || mk[key{int8(1)}] != 2 {
		t.Error(mk, err)
	}

	// skips that fail inside structs
	var in Inner
	if err := msgpack.Unmarshal(h("81 a17a c1"), &in); !errors.Is(err, msgpack.ErrInvalidCode) {
		t.Error(err)
	}
	var o Outer
	if err := msgpack.Unmarshal(h("81 a15a c1"), &o); !errors.Is(err, msgpack.ErrInvalidCode) {
		t.Error(err)
	}
	if err := msgpack.Unmarshal(h("94 01 02 c1 a16e"), &o); !errors.Is(err, msgpack.ErrInvalidCode) {
		t.Error(err)
	}

	// map[any]any keys after the switch from string keys
	var m any
	for _, in := range []string{"82 a161 01 01 c1", "82 a161 01 c1 01", "83 a161 01 01 02 a162 c1"} {
		if err := msgpack.Unmarshal(h(in), &m); err == nil {
			t.Errorf("% x decoded", h(in))
		}
	}

	// a reader that fails before DecodeRaw starts
	boom := errors.New("boom")
	if _, err := msgpack.NewDecoder(iotest.ErrReader(boom)).DecodeRaw(); !errors.Is(err, boom) {
		t.Error(err)
	}

	// an extension in an interface whose payload its type refuses
	if err := msgpack.RegisterExt(42, Version{}); err != nil {
		t.Fatal(err)
	}
	defer msgpack.UnregisterExt(42)
	m = nil
	if err := msgpack.Unmarshal(h("d4 2a 01"), &m); err == nil {
		t.Error("bad extension payload decoded")
	}

	// slices longer than what is allocated ahead, from a reader
	long := make([]int, 5000)
	for i := range long {
		long[i] = i
	}
	enc, _ := msgpack.Marshal(long)
	var back []int
	if err := msgpack.NewDecoder(struct{ io.Reader }{bytes.NewReader(enc)}).Decode(&back); err != nil || !reflect.DeepEqual(back, long) {
		t.Error(len(back), err)
	}
}

func TestEdgeEncoding(t *testing.T) {
	type plain struct{ Z int }
	encodes(t, struct {
		P plain    `msgpack:"p,omitempty"`
		E struct{} `msgpack:"e,omitempty"`
	}{}, "81 a170 81 a15a 00")
	if _, err := msgpack.Marshal(struct {
		C chan int `msgpack:"c,omitempty"`
	}{make(chan int)}); err == nil {
		t.Error("channel encoded")
	}

	type arr struct {
		_msgpack struct{} `msgpack:",as_array"` //nolint:unused
		*Plain
		C chan int
	}
	if _, err := msgpack.Marshal(arr{C: make(chan int)}); err == nil {
		t.Error("channel encoded in an array struct")
	}
	encodes(t, struct {
		_msgpack struct{} `msgpack:",as_array"` //nolint:unused
		*Plain
		N int
	}{N: 1}, "92 c0 01")

	// nesting of struct values counts toward the depth
	type L3 struct{ A int }
	type L2 struct{ B L3 }
	type L1 struct{ C L2 }
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	enc.SetMaxDepth(2)
	if err := enc.Encode(L1{}); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Error(err)
	}
	d := msgpack.NewDecoderBytes(h("81 a143 81 a142 81 a141 01"))
	d.SetMaxDepth(2)
	var l L1
	if err := d.Decode(&l); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Error(err)
	}
	for _, target := range []any{new([][][]int), new(map[string]map[string]map[string]int), new([1][1][1]int)} {
		d := msgpack.NewDecoderBytes(h("81 a161 81 a161 81 a161 01"))
		if reflect.TypeOf(target).Elem().Kind() != reflect.Map {
			d = msgpack.NewDecoderBytes(h("91 91 91 01"))
		}
		d.SetMaxDepth(2)
		if err := d.Decode(target); !errors.Is(err, msgpack.ErrMaxDepth) {
			t.Errorf("%T: %v", target, err)
		}
	}

	if err := msgpack.RegisterExt(43, failingExt{}); err != nil {
		t.Fatal(err)
	}
	defer msgpack.UnregisterExt(43)
	if _, err := msgpack.Marshal(failingExt{}); err == nil {
		t.Error("failing extension encoded")
	}
	if _, err := msgpack.Marshal(strings.Repeat("x", 10)); err != nil {
		t.Error(err)
	}
}

type failingExt struct{}

func (failingExt) MarshalMsgpack() ([]byte, error) { return nil, errors.New("ext") }
func (*failingExt) UnmarshalMsgpack([]byte) error  { return errors.New("ext") }

type recursive struct {
	A    int
	Kids []recursive
}

func TestEdgeCoverage(t *testing.T) {
	// the omitempty test of a struct met through an interface builds its
	// codec before its encoder
	encodes(t, struct {
		I any `msgpack:"i,omitempty"`
	}{recursive{A: 1}}, "81 a169 82 a141 01 a44b696473 c0")
	type flat struct{ A int }
	encodes(t, struct {
		I any `msgpack:"i,omitempty"`
	}{flat{A: 1}}, "81 a169 81 a141 01")

	if err := msgpack.NewEncoder(nil).Encode(1); err != nil {
		t.Error(err)
	}

	var when time.Time
	if err := msgpack.Unmarshal(h("92 01 a178"), &when); err == nil {
		t.Error("string nanoseconds decoded")
	}
	if err := msgpack.Unmarshal(h("a5 3230"), &when); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Error(err)
	}
	var nested struct{ S struct{ A int } }
	if err := msgpack.Unmarshal(h("81 a153"), &nested); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Error(err)
	}

	x := 1
	in := struct{ I any }{&x}
	if err := msgpack.Unmarshal(h("81 a149"), &in); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Error(err)
	}

	for _, c := range []struct {
		in     string
		target any
	}{
		{"dc 00", new([2]int)},
		{"de 00", new(map[string]int)},
		{"de 00", new(Inner)},
		{"dc 00", new(Inner)},
	} {
		if err := msgpack.Unmarshal(h(c.in), c.target); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s into %T: %v", c.in, c.target, err)
		}
	}
}

func TestStringAnyMap(t *testing.T) {
	m := map[string]any{"b": 1, "a": []any{"x"}, "c": nil}
	encodes(t, m, "83 a161 91 a178 a162 01 a163 c0")
	for _, sorted := range []bool{true, false} {
		var buf bytes.Buffer
		if err := msgpack.NewEncoder(&buf).SetSortMapKeys(sorted).Encode(map[string]any{"c": make(chan int)}); err == nil {
			t.Error("channel encoded")
		}
		buf.Reset()
		if err := msgpack.NewEncoder(&buf).SetSortMapKeys(sorted).Encode(m); err != nil {
			t.Fatal(err)
		}
		var back map[string]any
		if err := msgpack.Unmarshal(buf.Bytes(), &back); err != nil || len(back) != 3 || back["b"] != int8(1) {
			t.Fatal(back, err)
		}
	}

	into := map[string]any{"kept": true}
	if err := msgpack.Unmarshal(h("81 a161 01"), &into); err != nil || len(into) != 2 {
		t.Fatal(into, err)
	}
	for _, in := range []string{"81 01 01", "81 a161 c1", "81"} {
		var m map[string]any
		if err := msgpack.Unmarshal(h(in), &m); err == nil {
			t.Errorf("% x decoded", h(in))
		}
		if err := msgpack.NewDecoder(bytes.NewReader(h(in))).Decode(&m); err == nil {
			t.Errorf("% x decoded from a reader", h(in))
		}
	}
}

// Every method that reads a value reports a clean end of input as io.EOF,
// and an end inside a value as io.ErrUnexpectedEOF.
func TestCleanEOF(t *testing.T) {
	calls := map[string]func(d *msgpack.Decoder) error{
		"Nil":       func(d *msgpack.Decoder) error { return d.DecodeNil() },
		"Bool":      func(d *msgpack.Decoder) error { _, err := d.DecodeBool(); return err },
		"Int":       func(d *msgpack.Decoder) error { _, err := d.DecodeInt64(); return err },
		"Uint":      func(d *msgpack.Decoder) error { _, err := d.DecodeUint64(); return err },
		"Float":     func(d *msgpack.Decoder) error { _, err := d.DecodeFloat64(); return err },
		"String":    func(d *msgpack.Decoder) error { _, err := d.DecodeString(); return err },
		"Bytes":     func(d *msgpack.Decoder) error { _, err := d.DecodeBytes(); return err },
		"BytesLen":  func(d *msgpack.Decoder) error { _, err := d.DecodeBytesLen(); return err },
		"ArrayLen":  func(d *msgpack.Decoder) error { _, err := d.DecodeArrayLen(); return err },
		"MapLen":    func(d *msgpack.Decoder) error { _, err := d.DecodeMapLen(); return err },
		"ExtHeader": func(d *msgpack.Decoder) error { _, _, err := d.DecodeExtHeader(); return err },
		"Time":      func(d *msgpack.Decoder) error { _, err := d.DecodeTime(); return err },
		"Interface": func(d *msgpack.Decoder) error { _, err := d.DecodeInterface(); return err },
		"Raw":       func(d *msgpack.Decoder) error { _, err := d.DecodeRaw(); return err },
		"Skip":      func(d *msgpack.Decoder) error { return d.Skip() },
		"Decode":    func(d *msgpack.Decoder) error { var v any; return d.Decode(&v) },
	}
	for name, call := range calls {
		if err := call(msgpack.NewDecoderBytes(nil)); err != io.EOF {
			t.Errorf("%s on empty bytes: %v", name, err)
		}
		for rname, wrap := range readers {
			if err := call(msgpack.NewDecoder(wrap(nil))); err != io.EOF {
				t.Errorf("%s on empty %s: %v", name, rname, err)
			}
		}
	}

	var when time.Time
	if err := msgpack.Unmarshal(h("92 01"), &when); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Error(err)
	}
	if err := msgpack.Unmarshal(h("92"), &when); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Error(err)
	}
	d := msgpack.NewDecoderBytes(h("91 91 92 01 02"))
	d.SetMaxDepth(2)
	var nested [][]time.Time
	if err := d.Decode(&nested); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Error(err)
	}
}
