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
	"reflect"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

type Inner struct {
	X int `msgpack:"x"`
	Y int `msgpack:"y,omitempty"`
}

type inner struct {
	Z int
}

type Outer struct {
	Inner
	*inner
	Name string `msgpack:"name"`
}

type Clash struct {
	Inner
	X string `msgpack:"x"`
}

type ForcedInline struct {
	X     string `msgpack:"x"`
	Inner `msgpack:",inline"`
}

type NoInline struct {
	Inner `msgpack:"in,noinline"`
}

type PtrEmbed struct {
	*Inner
	N int `msgpack:"n"`
}

type PtrEmbedPlain struct {
	*Plain
	N int `msgpack:"n"`
}

type Plain struct {
	Z int
}

type TimeEmbed struct {
	time.Time
}

type Aliased struct {
	New string `msgpack:"new,alias:old"`
}

type OmitAll struct {
	_msgpack struct{} `msgpack:",omitempty"` //nolint:unused
	A        int
	B        string
	C        []int
	D        map[string]int
	E        *int
	F        bool
	G        float64
	H        uint
	I        any
	J        Inner
	K        time.Time
	L        [2]int
	M        chan int `msgpack:"-"`
}

type Fallback struct {
	A int `json:"a"`
	B int `json:"b" msgpack:"bee"`
}

type Interned struct {
	S string `msgpack:"s,intern"`
}

type Node struct {
	V        int     `msgpack:"v"`
	Children []*Node `msgpack:"c,omitempty"`
}

type Ring struct {
	Next *Ring
}

type unexportedEmbedded struct {
	myInt
	A int
}

type myInt int

type Zeroer struct {
	V int
}

func (z Zeroer) IsZero() bool { return z.V < 0 }

type ZeroerPtr struct {
	V int
}

func (z *ZeroerPtr) IsZero() bool { return z.V < 0 }

type WithZeroers struct {
	A Zeroer     `msgpack:"a,omitempty"`
	B *ZeroerPtr `msgpack:"b,omitempty"`
	C any        `msgpack:"c,omitempty"`
	D *Zeroer    `msgpack:"d,omitempty"`
}

func roundTrip[T any](t *testing.T, v T) T {
	t.Helper()
	b, err := msgpack.Marshal(v)
	if err != nil {
		t.Fatalf("encode %T: %v", v, err)
	}
	var out T
	if err := msgpack.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode %T from % x: %v", v, b, err)
	}
	return out
}

func encodes(t *testing.T, v any, want string) {
	t.Helper()
	b, err := msgpack.Marshal(v)
	if err != nil {
		t.Fatalf("encode %T: %v", v, err)
	}
	if !bytes.Equal(b, h(want)) {
		t.Fatalf("%T: got % x, want % x", v, b, h(want))
	}
}

func TestStructInline(t *testing.T) {
	// fields of embedded structs move up, pointers included
	encodes(t, Outer{Inner: Inner{X: 1}, inner: &inner{Z: 2}, Name: "n"}, "83 a178 01 a15a 02 a46e616d65 a16e")
	if got := roundTrip(t, Outer{Inner: Inner{X: 1}, inner: nil, Name: "n"}); got.X != 1 || got.Name != "n" {
		t.Fatalf("got %+v", got)
	}

	// a later field clashing with an inlined one is written too, as
	// vmihailenco/msgpack does; it wins on decode
	encodes(t, Clash{Inner: Inner{X: 1}, X: "s"}, "82 a178 01 a178 a173")
	// an earlier one keeps the embedded struct whole, under its type name
	encodes(t, struct {
		X string `msgpack:"x"`
		Inner
	}{"s", Inner{X: 1}}, "82 a178 a173 a5496e6e6572 81 a178 01")

	// inline forces it, the clashing field staying out
	encodes(t, ForcedInline{X: "s", Inner: Inner{X: 1, Y: 2}}, "82 a178 a173 a179 02")

	encodes(t, NoInline{Inner{X: 1}}, "81 a2696e 81 a178 01")
	// embedding time.Time promotes its MarshalBinary: the struct is that
	if b, err := msgpack.Marshal(TimeEmbed{time.Unix(1, 0)}); err != nil || b[0] != msgpack.CodeBin8 {
		t.Fatalf("time embed: % x %v", b, err)
	}

	// a nil embedded pointer is written as nil, or left out when the
	// struct has omitempty fields
	encodes(t, PtrEmbedPlain{N: 1}, "82 a15a c0 a16e 01")
	encodes(t, PtrEmbed{N: 1}, "81 a16e 01")
	encodes(t, PtrEmbed{Inner: &Inner{X: 3}}, "82 a178 03 a16e 00")

	// decoding allocates the embedded pointer
	var p PtrEmbed
	if err := msgpack.Unmarshal(h("82 a178 05 a179 06"), &p); err != nil || p.Inner == nil || p.X != 5 || p.Y != 6 {
		t.Fatalf("got %+v %v", p, err)
	}
	// the embedded struct also decodes under its type name
	if err := msgpack.Unmarshal(h("81 a5496e6e6572 81 a178 07"), &p); err != nil || p.X != 7 {
		t.Fatalf("got %+v %v", p, err)
	}
	if err := msgpack.Unmarshal(h("93 c0 c0 01"), &p); err != nil || p.N != 1 {
		t.Fatalf("array: %+v %v", p, err)
	}

	// the unexported embedded pointer cannot be allocated: its fields are
	// skipped
	var o Outer
	if err := msgpack.Unmarshal(h("82 a15a 02 a46e616d65 a16e"), &o); err != nil || o.inner != nil || o.Name != "n" {
		t.Fatalf("got %+v %v", o, err)
	}
	if err := msgpack.Unmarshal(h("94 01 02 03 a16e"), &o); err != nil || o.X != 1 || o.inner != nil {
		t.Fatalf("array: %+v %v", o, err)
	}

	encodes(t, unexportedEmbedded{myInt: 1, A: 2}, "81 a141 02")
}

func TestStructOmitEmpty(t *testing.T) {
	// a struct is empty only when all its fields are omitted, an array
	// only when it has no element
	encodes(t, OmitAll{}, "82 a14a 81 a178 00 a14c 92 00 00")
	encodes(t, struct {
		_msgpack struct{} `msgpack:",omitempty"` //nolint:unused
		A        int
		E        [0]int
		O        struct {
			_msgpack struct{} `msgpack:",omitempty"` //nolint:unused
			B        int
		}
	}{A: 1}, "81 a141 01")
	zero := 0
	full := OmitAll{A: 1, B: "b", C: []int{1}, D: map[string]int{"a": 1}, E: &zero, F: true, G: 1, H: 1, I: 0, J: Inner{X: 1}, K: time.Unix(1, 0)}
	b, err := msgpack.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := msgpack.NewDecoderBytes(b).DecodeMapLen(); n != 11 {
		t.Fatalf("%d fields in % x", n, b)
	}
	// an all-empty interface value is omitted too
	var e any = struct {
		A int `msgpack:",omitempty"`
	}{}
	encodes(t, struct {
		I any `msgpack:"i,omitempty"`
	}{e}, "80")

	// IsZero decides when there is one, also through pointers
	encodes(t, WithZeroers{A: Zeroer{V: -1}}, "80")
	encodes(t, WithZeroers{A: Zeroer{V: 0}}, "81 a161 81 a156 00")
	empty := Zeroer{V: -1}
	encodes(t, WithZeroers{A: empty, B: &ZeroerPtr{V: -1}}, "80")
	encodes(t, WithZeroers{A: empty, C: Zeroer{V: -1}}, "80")
	encodes(t, WithZeroers{A: empty, D: &Zeroer{V: -1}}, "80")
	encodes(t, WithZeroers{A: empty, D: &Zeroer{V: 1}}, "81 a164 81 a156 01")

	// the encoder can force it on every field
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	enc.SetOmitEmpty(true)
	if err := enc.Encode(Inner{}); err != nil || !bytes.Equal(buf.Bytes(), h("80")) {
		t.Fatalf("got % x %v", buf.Bytes(), err)
	}
	buf.Reset()
	if err := enc.Encode(struct{ In Inner }{}); err != nil || !bytes.Equal(buf.Bytes(), h("80")) {
		t.Fatalf("got % x %v", buf.Bytes(), err)
	}
	enc.SetOmitEmpty(false)
	buf.Reset()
	if err := enc.Encode(struct{}{}); err != nil || !bytes.Equal(buf.Bytes(), h("80")) {
		t.Fatalf("got % x %v", buf.Bytes(), err)
	}

	// more than 64 fields take the slow bitmap
	wide := reflect.StructOf(wideFields(70))
	v := reflect.New(wide).Elem()
	v.Field(69).SetInt(1)
	b, err = msgpack.Marshal(v.Interface())
	if err != nil || !bytes.Equal(b, h("81 a3463639 01")) {
		t.Fatalf("got % x %v", b, err)
	}
}

func wideFields(n int) []reflect.StructField {
	fields := make([]reflect.StructField, n)
	for i := range fields {
		fields[i] = reflect.StructField{
			Name: "F" + string(rune('0'+i/10)) + string(rune('0'+i%10)),
			Type: reflect.TypeFor[int](),
			Tag:  `msgpack:",omitempty"`,
		}
	}
	return fields
}

func TestStructOptions(t *testing.T) {
	var a Aliased
	if err := msgpack.Unmarshal(h("81 a36f6c64 a178"), &a); err != nil || a.New != "x" {
		t.Fatalf("alias: %+v %v", a, err)
	}
	encodes(t, a, "81 a36e6577 a178")

	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	enc.SetCustomStructTag("json")
	if err := enc.Encode(Fallback{A: 1, B: 2}); err != nil || !bytes.Equal(buf.Bytes(), h("82 a161 01 a3626565 02")) {
		t.Fatalf("custom tag: % x %v", buf.Bytes(), err)
	}
	d := msgpack.NewDecoderBytes(buf.Bytes())
	d.SetCustomStructTag("json")
	var f Fallback
	if err := d.Decode(&f); err != nil || f != (Fallback{1, 2}) {
		t.Fatalf("custom tag decode: %+v %v", f, err)
	}

	buf.Reset()
	enc = msgpack.NewEncoder(&buf)
	enc.UseArrayEncodedStructs(true)
	if err := enc.Encode(Inner{X: 1}); err != nil || !bytes.Equal(buf.Bytes(), h("92 01 00")) {
		t.Fatalf("array structs: % x %v", buf.Bytes(), err)
	}
	var in Inner
	if err := msgpack.Unmarshal(buf.Bytes(), &in); err != nil || in.X != 1 {
		t.Fatalf("array decode: %+v %v", in, err)
	}
	in = Inner{X: 9}
	if err := msgpack.Unmarshal(h("90"), &in); err != nil || in != (Inner{}) {
		t.Fatalf("empty array is the zero struct: %+v %v", in, err)
	}
	if err := msgpack.Unmarshal(h("91 01"), &in); !errors.Is(err, msgpack.ErrArrayStruct) {
		t.Fatalf("wrong field count: %v", err)
	}
	if err := msgpack.Unmarshal(h("92 01 a0"), &in); err == nil {
		t.Fatal("bad array field")
	}

	if _, err := msgpack.Marshal(Interned{}); err == nil {
		t.Fatal("intern encoded")
	}
	var it Interned
	if err := msgpack.Unmarshal(h("80"), &it); err == nil {
		t.Fatal("intern decoded")
	}
	if _, err := msgpack.Marshal(struct{ Interned }{}); err == nil {
		t.Fatal("embedded intern encoded")
	}
	if _, err := msgpack.Marshal(struct {
		I Interned `msgpack:"i,omitempty"`
	}{}); err == nil {
		t.Fatal("omitempty intern encoded")
	}

	d = msgpack.NewDecoderBytes(h("82 a178 01 a17a 02"))
	d.DisallowUnknownFields(true)
	if err := d.Decode(&in); !errors.Is(err, msgpack.ErrUnknownField) {
		t.Fatalf("unknown field: %v", err)
	}
	d.DisallowUnknownFields(false)
	if err := msgpack.Unmarshal(h("82 a178 01 a17a 92 01 02"), &in); err != nil || in.X != 1 {
		t.Fatalf("skipped unknown field: %+v %v", in, err)
	}
	if err := msgpack.Unmarshal(h("81 c4 0178 03"), &in); err != nil || in.X != 3 {
		t.Fatalf("bin key: %+v %v", in, err)
	}
}

func TestRecursiveTypes(t *testing.T) {
	n := &Node{V: 1, Children: []*Node{{V: 2}, {V: 3, Children: []*Node{{V: 4}}}}}
	if got := roundTrip(t, n); !reflect.DeepEqual(got, n) {
		t.Fatalf("got %+v", got)
	}

	// a cycle stops at the depth limit instead of overflowing the stack
	r := &Ring{}
	r.Next = r
	if _, err := msgpack.Marshal(r); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("cycle: %v", err)
	}
	m := map[string]any{}
	m["m"] = m
	if _, err := msgpack.Marshal(m); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("map cycle: %v", err)
	}
	s := []any{nil}
	s[0] = s
	if _, err := msgpack.Marshal(s); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("slice cycle: %v", err)
	}
}

func TestUnsupportedTypes(t *testing.T) {
	for _, v := range []any{
		make(chan int), func() {}, complex(1, 2), struct{ C chan int }{make(chan int)},
		[]chan int{nil}, [1]chan int{}, map[string]chan int{"a": nil}, map[chan int]int{nil: 1},
	} {
		_, err := msgpack.Marshal(v)
		var ute *msgpack.UnsupportedTypeError
		if !errors.As(err, &ute) || ute.Error() == "" {
			t.Errorf("%T: %v", v, err)
		}
	}
}
