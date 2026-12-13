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

// Regression tests for the findings of the security review: each test
// failed before its fix. The tests named in secFatal would kill the process
// on a regression, so they run their payload in a child process.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/PlakarKorp/go-msgpack"
)

// ---------------------------------------------------------------- helpers

// secNoPanic runs f and turns a panic into a test failure.
func secNoPanic(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("PANIC: %v", r)
		}
	}()
	f()
}

// secAllocated returns the bytes allocated by f.
func secAllocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// secSurvives runs harm in a child process and fails when it dies.
func secSurvives(t *testing.T, harm func() error) {
	t.Helper()
	if os.Getenv("SEC_CHILD") != "" {
		msg := "SURVIVED"
		if err := harm(); err != nil {
			msg += ": " + err.Error()
		}
		fmt.Println(msg)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "SEC_CHILD=1")
	out, _ := cmd.CombinedOutput()
	if i := bytes.Index(out, []byte("SURVIVED")); i >= 0 {
		t.Logf("%s", bytes.SplitN(out[i:], []byte("\n"), 2)[0])
		return
	}
	if len(out) > 300 {
		out = out[:300]
	}
	t.Fatalf("the process died:\n%s", out)
}

func secBE32(b []byte, n int) []byte {
	return append(b, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
}

// ------------------------------------------------------------------- F1
// Memory: preallocation is bounded per container, but nested containers
// are open at the same time and each one claims all that is left of the
// input (byte slice), or 1024 elements (reader).

// secNestedArrays is depth array32 headers, each claiming one element per
// byte left in the input, then pad zero bytes (fixint 0).
func secNestedArrays(depth, pad int) []byte {
	total := depth*5 + pad
	b := make([]byte, 0, total)
	for i := 0; i < depth; i++ {
		b = secBE32(append(b, 0xdd), total-len(b)-5)
	}
	return append(b, make([]byte, pad)...)
}

// secNestedMaps is depth map32 headers, each claiming one entry per two
// bytes left and followed by the empty key, then pad zero bytes.
func secNestedMaps(depth, pad int) []byte {
	total := depth*6 + pad
	b := make([]byte, 0, total)
	for i := 0; i < depth; i++ {
		b = append(secBE32(append(b, 0xdf), (total-len(b)-5)/2), 0xa0)
	}
	return append(b, make([]byte, pad)...)
}

// SecRec is a recursive type with nothing untyped in it.
type SecRec struct {
	Kids []SecRec `msgpack:"k"`
}

// secNestedRec nests SecRec values the same way, then pad nils.
func secNestedRec(depth, pad int) []byte {
	total := depth*8 + pad
	b := make([]byte, 0, total)
	for i := 0; i < depth; i++ {
		b = secBE32(append(b, 0x81, 0xa1, 'k', 0xdd), total-len(b)-8)
	}
	return append(b, bytes.Repeat([]byte{0xc0}, pad)...)
}

// secBudget is a generous reading of "bounded by the input": a []any costs
// 16 bytes per one-byte element, a map[string]any 40 to 80 per entry.
const secBudget = 256

func TestSecF1NestedPrealloc(t *testing.T) {
	cases := []struct {
		name   string
		in     []byte
		reader bool
		dst    func() any
	}{
		{"bytes/any/arrays 20KB", secNestedArrays(2000, 10000), false, func() any { return new(any) }},
		{"bytes/any/arrays 40KB", secNestedArrays(4000, 20000), false, func() any { return new(any) }},
		{"bytes/any/maps 12KB", secNestedMaps(1000, 6000), false, func() any { return new(any) }},
		{"bytes/any/maps 24KB", secNestedMaps(2000, 12000), false, func() any { return new(any) }},
		{"bytes/map[string]any 24KB", secNestedMaps(2000, 12000), false, func() any { return new(map[string]any) }},
		{"bytes/[]any 20KB", secNestedArrays(2000, 10000), false, func() any { return new([]any) }},
		{"bytes/SecRec 32KB", secNestedRec(2000, 16000), false, func() any { return new(SecRec) }},
		{"reader/any/arrays 45KB", bytes.Repeat([]byte{0xdd, 0, 0, 4, 0}, 9000), true, func() any { return new(any) }},
		{"reader/any/maps 54KB", bytes.Repeat([]byte{0xdf, 0, 0, 4, 0, 0xa0}, 9000), true, func() any { return new(any) }},
		{"reader/SecRec 32KB", bytes.Repeat([]byte{0x81, 0xa1, 'k', 0xdd, 0, 0, 4, 0}, 4000), true, func() any { return new(SecRec) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			n := secAllocated(func() {
				if tc.reader {
					err = msgpack.NewDecoder(bytes.NewReader(tc.in)).Decode(tc.dst())
				} else {
					err = msgpack.Unmarshal(tc.in, tc.dst())
				}
			})
			t.Logf("input %d bytes, allocated %d MiB (%d bytes per input byte), err=%v", len(tc.in), n>>20, n/uint64(len(tc.in)), err)
			if n > secBudget*uint64(len(tc.in)) {
				t.Errorf("allocated %d bytes for %d bytes of input", n, len(tc.in))
			}
		})
	}
}

// ------------------------------------------------------------------- F2
// Stack: SetMaxDepth does not see the nesting of custom codecs.

// secTree is a well-behaved recursive CustomDecoder: it reads exactly one
// value and allocates only for what it has read.
type secTree struct{ Kids []*secTree }

func (n *secTree) DecodeMsgpack(d *msgpack.Decoder) error {
	l, err := d.DecodeArrayLen()
	if err != nil || l < 0 {
		return err
	}
	for i := 0; i < l; i++ {
		k := new(secTree)
		if err := d.Decode(k); err != nil {
			return err
		}
		n.Kids = append(n.Kids, k)
	}
	return nil
}

func TestSecF2DeepCustomDecoder(t *testing.T) {
	secSurvives(t, func() error {
		return msgpack.Unmarshal(bytes.Repeat([]byte{0x91}, 1<<20), new(secTree))
	})
}

// secRing is a CustomEncoder on a cyclic value.
type secRing struct{ Next *secRing }

func (r *secRing) EncodeMsgpack(e *msgpack.Encoder) error { return e.Encode(r.Next) }

func TestSecF2CyclicCustomEncoder(t *testing.T) {
	secSurvives(t, func() error {
		r := &secRing{}
		r.Next = r
		_, err := msgpack.Marshal(r)
		return err
	})
}

// ------------------------------------------------------------------- F3
// Panic: a field shadowed by a later one of the same name has no decoder
// in the list an array-encoded struct is read with.

type SecBase struct {
	Name    string
	Version int
}

type SecShadow struct {
	SecBase
	Name string // shadows SecBase.Name, as Go allows
}

type SecDupTag struct {
	A int `msgpack:"x"`
	B int `msgpack:"x"`
}

type SecAliasClash struct {
	Old int
	New int `msgpack:",alias:Old"`
}

func TestSecF3ShadowedFieldArray(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		dst  any
	}{
		{"embedded then shadowed", []byte{0x93, 0xa1, 'a', 0x01, 0xa1, 'b'}, new(SecShadow)},
		{"duplicate tag", []byte{0x92, 0x01, 0x02}, new(SecDupTag)},
		{"alias of an earlier field", []byte{0x92, 0x01, 0x02}, new(SecAliasClash)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			secNoPanic(t, func() {
				err := msgpack.Unmarshal(tc.in, tc.dst)
				t.Logf("err=%v dst=%+v", err, tc.dst)
			})
		})
	}
	// the package cannot read back what it wrote
	t.Run("round trip", func(t *testing.T) {
		var buf bytes.Buffer
		enc := msgpack.NewEncoder(&buf)
		enc.UseArrayEncodedStructs(true)
		want := SecShadow{SecBase: SecBase{Name: "in", Version: 7}, Name: "out"}
		if err := enc.Encode(want); err != nil {
			t.Fatal(err)
		}
		secNoPanic(t, func() {
			var got SecShadow
			if err := msgpack.Unmarshal(buf.Bytes(), &got); err != nil || got != want {
				t.Fatalf("% x decoded as %+v, %v", buf.Bytes(), got, err)
			}
		})
	})
}

// ------------------------------------------------------------------- F4
// Panic: the name of an unexported embedded struct is a key the decoder
// knows, for a value reflect refuses to set.

type secInner struct{ X int }

type SecOuter struct {
	secInner
	Y int
}

type SecOuterPtr struct {
	*secInner
	Y int
}

func TestSecF4UnexportedEmbeddedByName(t *testing.T) {
	key := append([]byte{0x81, 0xa8}, "secInner"...)
	cases := []struct {
		name string
		in   []byte
		dst  func() any
	}{
		{"struct, nil", append(bytes.Clone(key), 0xc0), func() any { return new(SecOuter) }},
		{"struct, empty array", append(bytes.Clone(key), 0x90), func() any { return new(SecOuter) }},
		{"pointer, nil", append(bytes.Clone(key), 0xc0), func() any { return new(SecOuterPtr) }},
		{"pointer, map", append(bytes.Clone(key), 0x80), func() any { return new(SecOuterPtr) }},
		{"pointer already set, nil", append(bytes.Clone(key), 0xc0), func() any { return &SecOuterPtr{secInner: &secInner{X: 1}} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			secNoPanic(t, func() {
				t.Logf("in=% x err=%v", tc.in, msgpack.Unmarshal(tc.in, tc.dst()))
			})
		})
	}
}

// ------------------------------------------------------------------- F5
// Corruption: after ResetBytes, Reset keeps the caller's slice as the
// buffer it reads into.

func TestSecF5ResetOverwritesCallerSlice(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
		r    func(s string) io.Reader
	}{
		{"ByteScanner, 16-byte slice", 16, func(s string) io.Reader { return strings.NewReader(s) }},
		{"plain reader, 8KiB slice", 8192, func(s string) io.Reader { return io.MultiReader(strings.NewReader(s)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := bytes.Repeat([]byte{0xc0}, tc.size) // the caller's: nils
			orig := bytes.Clone(data)

			d := msgpack.NewDecoderBytes(data)
			var v any
			if err := d.Decode(&v); err != nil {
				t.Fatal(err)
			}
			d.Reset(tc.r("\xa5hello"))
			var s string
			if err := d.Decode(&s); err != nil || s != "hello" {
				t.Fatalf("got %q, %v", s, err)
			}
			if !bytes.Equal(data, orig) {
				t.Fatalf("the caller's slice was overwritten: % x ...", data[:8])
			}
		})
	}
}

// ------------------------------------------------------------------- F6
// CPU and memory: while a raw capture holds the buffer, it grows by 4096
// bytes at a time and is copied whole each time.

func TestSecF6RawCaptureQuadratic(t *testing.T) {
	for _, size := range []int{1 << 20, 2 << 20, 4 << 20} {
		in := append(secBE32([]byte{0xdd}, size), make([]byte, size)...) // size fixints
		for _, r := range []struct {
			name string
			open func() io.Reader
		}{
			{"plain reader", func() io.Reader { return io.MultiReader(bytes.NewReader(in)) }},
			{"ByteScanner", func() io.Reader { return bufio.NewReader(bytes.NewReader(in)) }},
		} {
			var err error
			var raw msgpack.RawMessage
			n := secAllocated(func() { err = msgpack.NewDecoder(r.open()).Decode(&raw) })
			t.Logf("%s: a value of %d MiB allocated %d MiB, err=%v", r.name, len(in)>>20, n>>20, err)
			if err != nil {
				t.Fatal(err)
			}
			if n > 16*uint64(len(in)) {
				t.Errorf("%s: allocated %d bytes to capture %d", r.name, n, len(in))
			}
		}
	}
}

// ------------------------------------------------------------------- F7
// Data loss: user code that panics during Encode, the application
// recovering, leaves the Encoder writing nothing, or the start of the
// failed value in front of the next one.

type secPanicky struct{}

func (secPanicky) EncodeMsgpack(*msgpack.Encoder) error { panic("boom") }

type secBoom struct{}

func (secBoom) MarshalText() ([]byte, error) { panic("boom") }

type SecMsg struct {
	A string
	B secBoom
}

func TestSecF7EncoderAfterRecoveredPanic(t *testing.T) {
	for name, bad := range map[string]any{"CustomEncoder": secPanicky{}, "TextMarshaler in a struct": SecMsg{A: "partial"}} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			enc := msgpack.NewEncoder(&buf)
			func() {
				defer func() { _ = recover() }()
				_ = enc.Encode(bad)
			}()
			if err := enc.Encode("next"); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			if want := []byte{0xa4, 'n', 'e', 'x', 't'}; !bytes.Equal(buf.Bytes(), want) {
				t.Fatalf("Encode returned nil and the writer got [% x], want [% x]", buf.Bytes(), want)
			}
		})
	}
}

// ------------------------------------------------------------------- F9
// Stack: recursion that consumes no input and is not counted either.

type secPtr *secPtr

func TestSecF9RecursivePointerType(t *testing.T) {
	secSurvives(t, func() error {
		var p secPtr
		return msgpack.Unmarshal([]byte{0x01}, &p)
	})
}

func TestSecF9SelfReferentialInterface(t *testing.T) {
	secSurvives(t, func() error {
		var x any
		x = &x
		return msgpack.Unmarshal([]byte{0x01}, &x)
	})
}

type secWrap struct {
	I any `msgpack:"i,omitempty"`
}

func TestSecF9DeepOmitEmpty(t *testing.T) {
	secSurvives(t, func() error {
		var v any = secWrap{}
		for i := 0; i < 4<<20; i++ {
			v = secWrap{I: v}
		}
		_, err := msgpack.Marshal(v)
		return err
	})
}

// ------------------------------------------------------------------ F10
// Panic on encode of plain values.

type secByte byte

type SecPixel struct {
	RGB [3]secByte
}

func TestSecF10NamedByteArray(t *testing.T) {
	secNoPanic(t, func() {
		b, err := msgpack.Marshal(SecPixel{RGB: [3]secByte{1, 2, 3}})
		if err != nil || !bytes.Equal(b, []byte{0x81, 0xa3, 'R', 'G', 'B', 0xc4, 3, 1, 2, 3}) {
			t.Fatalf("% x %v", b, err)
		}
	})
	secNoPanic(t, func() {
		if _, err := msgpack.Marshal(map[string][2]secByte{"k": {1, 2}}); err != nil {
			t.Fatal(err)
		}
	})
}

type secZeroer interface{ IsZero() bool }

type secZ struct{}

func (secZ) IsZero() bool { return false }

type SecOmit struct {
	F secZeroer `msgpack:"f,omitempty"`
}

func TestSecF10IsZeroThroughInterface(t *testing.T) {
	secNoPanic(t, func() {
		b, err := msgpack.Marshal(SecOmit{F: (*secZ)(nil)})
		t.Logf("% x %v", b, err)
	})
}

// ------------------------------------------------------------------ F11
// A negative length is written as some other value, without an error.

func TestSecF11NegativeLengths(t *testing.T) {
	for name, f := range map[string]func(*msgpack.Encoder) error{
		"EncodeArrayLen(-1)":  func(e *msgpack.Encoder) error { return e.EncodeArrayLen(-1) },
		"EncodeMapLen(-1)":    func(e *msgpack.Encoder) error { return e.EncodeMapLen(-1) },
		"EncodeStringLen(-1)": func(e *msgpack.Encoder) error { return e.EncodeStringLen(-1) },
		"EncodeBytesLen(-1)":  func(e *msgpack.Encoder) error { return e.EncodeBytesLen(-1) },
	} {
		var buf bytes.Buffer
		if err := f(msgpack.NewEncoder(&buf)); err == nil {
			t.Errorf("%s: no error, wrote [% x]", name, buf.Bytes())
		}
	}
}

// ------------------------------------------------------------------ F12
// A reader that breaks the io.Reader contract.

type secLiar int

func (n secLiar) Read(p []byte) (int, error) { return len(p) + int(n), nil }

func TestSecF12LyingReader(t *testing.T) {
	for _, n := range []secLiar{1, 1 << 20, -5000} {
		secNoPanic(t, func() {
			var v any
			t.Logf("err=%v", msgpack.NewDecoder(n).Decode(&v))
		})
	}
}

// ------------------------------------------------------------------ F13
// The array form of a timestamp takes any nanoseconds and overflows.

func TestSecF13ArrayTimestamp(t *testing.T) {
	for _, in := range [][]byte{
		{0x92, 0xd3, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xd3, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		{0x92, 0x00, 0xce, 0x3b, 0x9a, 0xca, 0x00}, // nsec = 1000000000
		{0x92, 0x00, 0xff},                         // nsec = -1
	} {
		tm, err := msgpack.NewDecoderBytes(in).DecodeTime()
		if err == nil {
			t.Errorf("[% x] accepted as %v", in, tm.UTC())
		}
	}
}

// The depth checks of the fixes, in process: custom codecs, chained
// pointers, pointers held in interfaces and omitempty through interfaces
// all count toward SetMaxDepth.
func TestSecDepthInProcess(t *testing.T) {
	shallow := func(in string) *msgpack.Decoder {
		d := msgpack.NewDecoderBytes(h(in))
		d.SetMaxDepth(1)
		return d
	}
	if err := shallow("91 92 01 02").Decode(new([]Point)); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Errorf("custom decoder: %v", err)
	}
	if err := shallow("91 01").Decode(new([]**int)); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Errorf("chained pointer: %v", err)
	}
	var pp []**int
	if err := msgpack.Unmarshal(h("91 07"), &pp); err != nil || **pp[0] != 7 {
		t.Errorf("chained pointer within the limit: %v", err)
	}
	x := 1
	held := [1]any{&x}
	if err := shallow("91 05").Decode(&held); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Errorf("pointer in interface: %v", err)
	}

	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	enc.SetMaxDepth(1)
	if err := enc.Encode([]Point{{1, 2}}); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Errorf("custom encoder: %v", err)
	}
	if err := enc.Encode(struct {
		I any `msgpack:"i,omitempty"`
	}{&x}); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Errorf("omitempty through an interface: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("wrote % x", buf.Bytes())
	}
}
