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
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

// Point writes itself as a two-element array.
type Point struct{ X, Y int }

func (p Point) EncodeMsgpack(e *msgpack.Encoder) error {
	if err := e.EncodeArrayLen(2); err != nil {
		return err
	}
	return e.EncodeMulti(p.X, p.Y)
}

func (p *Point) DecodeMsgpack(d *msgpack.Decoder) error {
	n, err := d.DecodeArrayLen()
	if err != nil {
		return err
	}
	if n != 2 {
		return errors.New("want two coordinates")
	}
	return d.DecodeMulti(&p.X, &p.Y)
}

// Celsius marshals itself to raw MessagePack, with a pointer receiver.
type Celsius float64

func (c *Celsius) MarshalMsgpack() ([]byte, error) {
	return msgpack.Marshal(float64(*c) * 10)
}

func (c *Celsius) UnmarshalMsgpack(b []byte) error {
	var f float64
	if err := msgpack.Unmarshal(b, &f); err != nil {
		return err
	}
	*c = Celsius(f / 10)
	return nil
}

// Upper is a TextMarshaler.
type Upper string

func (u Upper) MarshalText() ([]byte, error) { return []byte(strings.ToUpper(string(u))), nil }

func (u *Upper) UnmarshalText(b []byte) error {
	*u = Upper(strings.ToLower(string(b)))
	return nil
}

// Broken writes what it is told to.
type Broken struct {
	raw []byte
	err error
}

func (b Broken) MarshalMsgpack() ([]byte, error) { return b.raw, b.err }

type BrokenCustom struct {
	n   int
	err error
}

func (b BrokenCustom) EncodeMsgpack(e *msgpack.Encoder) error {
	for i := 0; i < b.n; i++ {
		if err := e.EncodeInt(1); err != nil {
			return err
		}
	}
	return b.err
}

type Failing struct{}

func (Failing) MarshalBinary() ([]byte, error)   { return nil, errors.New("binary") }
func (*Failing) UnmarshalBinary([]byte) error    { return errors.New("binary") }
func (Failing) MarshalText() ([]byte, error)     { return nil, errors.New("text") }
func (*Failing) UnmarshalMsgpack(b []byte) error { return errors.New("unmarshal") }

type FailingText struct{}

func (FailingText) MarshalText() ([]byte, error) { return nil, errors.New("text") }

// Version is an extension type.
type Version struct{ Major, Minor uint8 }

func (v Version) MarshalMsgpack() ([]byte, error) { return []byte{v.Major, v.Minor}, nil }

func (v *Version) UnmarshalMsgpack(b []byte) error {
	if len(b) != 2 {
		return errors.New("bad version")
	}
	v.Major, v.Minor = b[0], b[1]
	return nil
}

// Tag is an extension registered through its pointer type, with a pointer
// receiver.
type Tag struct{ S string }

func (t *Tag) MarshalMsgpack() ([]byte, error) { return []byte(t.S), nil }
func (t *Tag) UnmarshalMsgpack(b []byte) error { t.S = string(b); return nil }

func TestCustomEncoder(t *testing.T) {
	encodes(t, Point{1, 2}, "92 01 02")
	encodes(t, &Point{1, 2}, "92 01 02")
	encodes(t, (*Point)(nil), "c0")
	if got := roundTrip(t, Point{3, 4}); got != (Point{3, 4}) {
		t.Fatal(got)
	}
	if got := roundTrip(t, []*Point{{1, 2}, nil}); got[0].Y != 2 || got[1] != nil {
		t.Fatal(got)
	}
	var p Point
	if err := msgpack.Unmarshal(h("91 01"), &p); err == nil {
		t.Fatal("bad point decoded")
	}
	p = Point{1, 1}
	if err := msgpack.Unmarshal(h("c0"), &p); err != nil || p != (Point{}) {
		t.Fatal("nil point", p, err)
	}
	if got := roundTrip(t, map[string]Point{"a": {5, 6}}); got["a"] != (Point{5, 6}) {
		t.Fatal(got)
	}
}

func TestMarshaler(t *testing.T) {
	c := Celsius(2.5)
	encodes(t, &c, "cb 4039000000000000")
	// the pointer receiver is reached from a non-addressable value too
	encodes(t, c, "cb 4039000000000000")
	encodes(t, []Celsius{1}, "91 cb 4024000000000000")
	if got := roundTrip(t, c); got != c {
		t.Fatal(got)
	}
	var cp *Celsius
	if err := msgpack.Unmarshal(h("cb 4024000000000000"), &cp); err != nil || *cp != 1 {
		t.Fatal(cp, err)
	}
	if err := msgpack.Unmarshal(h("c0"), &cp); err != nil || cp != nil {
		t.Fatal(cp, err)
	}
	if err := msgpack.Unmarshal(h("c1"), &c); err == nil {
		t.Fatal("decoded c1")
	}

	encodes(t, Upper("abc"), "c4 03 414243")
	if got := roundTrip(t, Upper("abc")); got != "abc" {
		t.Fatal(got)
	}
	encodes(t, map[string]Upper{"k": "v"}, "81 a16b c4 01 56")

	addr := netip.MustParseAddr("192.0.2.1")
	if got := roundTrip(t, addr); got != addr {
		t.Fatal(got)
	}
	if got := roundTrip(t, struct{ A *netip.Addr }{&addr}); *got.A != addr {
		t.Fatal(got)
	}
	encodes(t, struct{ A *netip.Addr }{}, "81 a141 c0")
}

func TestMisbehavingEncoders(t *testing.T) {
	for name, v := range map[string]any{
		"marshal error":   Broken{err: errors.New("boom")},
		"empty":           Broken{raw: []byte{}},
		"invalid":         Broken{raw: h("c1")},
		"truncated":       Broken{raw: h("92 01")},
		"two values":      Broken{raw: h("01 02")},
		"custom error":    BrokenCustom{n: 1, err: errors.New("boom")},
		"custom nothing":  BrokenCustom{},
		"custom too much": BrokenCustom{n: 2},
		"binary error":    Failing{},
		"text error":      FailingText{},
		"nested":          []any{1, Broken{raw: h("c1")}},
	} {
		var buf bytes.Buffer
		enc := msgpack.NewEncoder(&buf)
		if err := enc.Encode(v); err == nil {
			t.Errorf("%s: encoded % x", name, buf.Bytes())
		}
		if buf.Len() != 0 {
			t.Errorf("%s: wrote % x on failure", name, buf.Bytes())
		}
		// the encoder is still usable
		if err := enc.Encode(1); err != nil || !bytes.Equal(buf.Bytes(), h("01")) {
			t.Errorf("%s: after failure: % x %v", name, buf.Bytes(), err)
		}
	}
	encodes(t, Broken{raw: h("92 01 02")}, "92 01 02")
	encodes(t, BrokenCustom{n: 1}, "01")

	var f Failing
	for _, in := range []string{"c4 00", "01"} {
		if err := msgpack.Unmarshal(h(in), &f); err == nil {
			t.Errorf("decoded % x into Failing", h(in))
		}
	}
	var fp *Failing
	if err := msgpack.Unmarshal(h("c4 00"), &fp); err == nil {
		t.Error("decoded into *Failing")
	}
	var up Upper
	if err := msgpack.Unmarshal(h("01"), &up); err == nil {
		t.Error("decoded an int into Upper")
	}
}

func TestRawMessage(t *testing.T) {
	type Envelope struct {
		Kind string             `msgpack:"kind"`
		Body msgpack.RawMessage `msgpack:"body"`
	}
	b, err := msgpack.Marshal(Envelope{Kind: "k", Body: msgpack.RawMessage(h("92 01 02"))})
	if err != nil {
		t.Fatal(err)
	}
	var env Envelope
	if err := msgpack.Unmarshal(b, &env); err != nil || !bytes.Equal(env.Body, h("92 01 02")) {
		t.Fatalf("got %+v %v", env, err)
	}
	encodes(t, Envelope{}, "82 a46b696e64 a0 a4626f6479 c0")
	if _, err := msgpack.Marshal(msgpack.RawMessage(h("c1"))); err == nil {
		t.Fatal("invalid raw message encoded")
	}
	raw, err := msgpack.NewDecoderBytes(h("81 a161 92 c3 c2 05")).DecodeRaw()
	if err != nil || !bytes.Equal(raw, h("81 a161 92 c3 c2")) {
		t.Fatalf("got % x %v", raw, err)
	}
}

func TestExtensions(t *testing.T) {
	if err := msgpack.RegisterExt(10, Version{}); err != nil {
		t.Fatal(err)
	}
	defer msgpack.UnregisterExt(10)
	if err := msgpack.RegisterExt(11, &Tag{}); err != nil {
		t.Fatal(err)
	}
	defer msgpack.UnregisterExt(11)

	encodes(t, Version{1, 2}, "d5 0a 0102")
	encodes(t, &Version{1, 2}, "d5 0a 0102")
	encodes(t, (*Version)(nil), "c0")
	encodes(t, Tag{"abc"}, "c7 03 0b 616263")
	if got := roundTrip(t, Version{3, 4}); got != (Version{3, 4}) {
		t.Fatal(got)
	}
	if got := roundTrip(t, &Version{3, 4}); *got != (Version{3, 4}) {
		t.Fatal(got)
	}
	if got := roundTrip(t, []Tag{{"x"}}); got[0].S != "x" {
		t.Fatal(got)
	}

	var v any
	if err := msgpack.Unmarshal(h("d5 0a 0506"), &v); err != nil || v != (Version{5, 6}) {
		t.Fatalf("interface: %#v %v", v, err)
	}
	if err := msgpack.Unmarshal(h("c7 01 0b 61"), &v); err != nil || v.(*Tag).S != "a" {
		t.Fatalf("pointer interface: %#v %v", v, err)
	}
	if err := msgpack.Unmarshal(h("d4 0a 05"), &v); err == nil {
		t.Fatal("bad payload in interface")
	}
	var ver Version
	for _, in := range []string{"d5 0b 0102", "d4 0a 01", "01", "d5 0a 01", "d5"} {
		if err := msgpack.Unmarshal(h(in), &ver); err == nil {
			t.Errorf("decoded % x into Version", h(in))
		}
	}
	ver = Version{1, 1}
	if err := msgpack.Unmarshal(h("c0"), &ver); err != nil || ver != (Version{}) {
		t.Fatal(ver, err)
	}

	// re-registering moves the type to the new id, the old id is free
	if err := msgpack.RegisterExt(12, Version{}); err != nil {
		t.Fatal(err)
	}
	defer msgpack.UnregisterExt(12)
	encodes(t, Version{1, 2}, "d5 0c 0102")
	v = nil
	if err := msgpack.Unmarshal(h("d5 0a 0102"), &v); err != nil || !reflect.DeepEqual(v, msgpack.RawExt{Type: 10, Data: []byte{1, 2}}) {
		t.Fatalf("freed id: %#v %v", v, err)
	}
	// and the id moves to the new type
	if err := msgpack.RegisterExt(12, &Tag{}); err != nil {
		t.Fatal(err)
	}
	// Version is a plain Marshaler again, and its two bytes are two
	// values: the encoder refuses them
	if _, err := msgpack.Marshal(Version{1, 2}); err == nil {
		t.Fatal("unregistered Version encoded")
	}
	encodes(t, Tag{"a"}, "d4 0c 61")

	for name, v := range map[string]any{"nil": nil, "time": time.Time{}, "no marshaler": 1, "no unmarshaler": Broken{}} {
		id := int8(20)
		if name == "time" {
			id = -1
		}
		if err := msgpack.RegisterExt(id, v); err == nil {
			t.Errorf("registered %s", name)
		}
	}
	msgpack.UnregisterExt(99)
}

func TestTimeVariants(t *testing.T) {
	type T struct {
		A time.Time  `msgpack:"a"`
		B *time.Time `msgpack:"b"`
	}
	when := time.Unix(1700000000, 5)
	got := roundTrip(t, T{A: when, B: &when})
	if !got.A.Equal(when) || !got.B.Equal(when) {
		t.Fatal(got)
	}
	if got := roundTrip(t, T{}); !got.A.IsZero() || got.B != nil {
		t.Fatal(got)
	}
	var v any
	if err := msgpack.Unmarshal(h("d6 ff 00000001"), &v); err != nil || !v.(time.Time).Equal(time.Unix(1, 0)) {
		t.Fatal(v, err)
	}
}

type valueReceiver struct{ V int }

func (v valueReceiver) MarshalMsgpack() ([]byte, error) { return msgpack.Marshal(v.V) }

type mapMarshaler map[string]int

func (m mapMarshaler) MarshalBinary() ([]byte, error) { return []byte{byte(len(m))}, nil }
func (m mapMarshaler) UnmarshalBinary(b []byte) error {
	m["n"] = int(b[0])
	return nil
}

func TestNilableMarshalers(t *testing.T) {
	encodes(t, mapMarshaler(nil), "c0")
	encodes(t, mapMarshaler{"a": 1}, "c4 01 01")
	encodes(t, struct{ M Marshalers }{}, "81 a14d c0")
	encodes(t, struct{ M Marshalers }{valueReceiver{3}}, "81 a14d 03")
	m := mapMarshaler{}
	if err := msgpack.Unmarshal(h("c4 01 07"), &m); err != nil || m["n"] != 7 {
		t.Fatal(m, err)
	}
	ifaceErr := errors.New("x")
	encodes(t, struct{ E error }{ifaceErr}, "81 a145 a178")
	encodes(t, struct{ E error }{}, "81 a145 c0")
}

// Marshalers is an interface type with the method: values go through it.
type Marshalers interface {
	MarshalMsgpack() ([]byte, error)
}

func netipAddrs() []netip.Addr {
	return []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")}
}
