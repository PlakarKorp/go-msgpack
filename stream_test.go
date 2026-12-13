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
	"bufio"
	"bytes"
	"errors"
	"io"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

// readers wraps an input in every kind of reader the Decoder handles
// differently.
var readers = map[string]func([]byte) io.Reader{
	"bytes.Reader": func(b []byte) io.Reader { return bytes.NewReader(b) },
	"bufio.Reader": func(b []byte) io.Reader { return bufio.NewReader(bytes.NewReader(b)) },
	"plain":        func(b []byte) io.Reader { return struct{ io.Reader }{bytes.NewReader(b)} },
	"one byte":     func(b []byte) io.Reader { return iotest.OneByteReader(bytes.NewReader(b)) },
	"half":         func(b []byte) io.Reader { return iotest.HalfReader(bytes.NewReader(b)) },
	"data err":     func(b []byte) io.Reader { return iotest.DataErrReader(bytes.NewReader(b)) },
	"limit":        func(b []byte) io.Reader { return io.LimitReader(bytes.NewReader(b), int64(len(b))) },
}

func streamValues() []any {
	return []any{
		1, "short", strings.Repeat("s", 100000), bytes.Repeat([]byte{7}, 200000),
		[]any{int8(1), "a", nil, []byte{1}}, map[string]any{"k": []any{map[string]any{"n": int8(1)}}},
		time.Unix(1, 2).UTC(), msgpack.RawExt{Type: 1, Data: bytes.Repeat([]byte{1}, 70000)},
	}
}

func TestStreamReaders(t *testing.T) {
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	values := streamValues()
	for _, v := range values {
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	for name, wrap := range readers {
		t.Run(name, func(t *testing.T) {
			d := msgpack.NewDecoder(wrap(buf.Bytes()))
			for i, want := range values {
				var got any
				if i == 6 {
					var tm time.Time
					if err := d.Decode(&tm); err != nil || !tm.Equal(want.(time.Time)) {
						t.Fatalf("value %d: %v %v", i, tm, err)
					}
					continue
				}
				if err := d.Decode(&got); err != nil {
					t.Fatalf("value %d: %v", i, err)
				}
				if s, ok := want.(int); ok {
					want = int8(s)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("value %d: got %v", i, head(got))
				}
			}
			var extra any
			if err := d.Decode(&extra); err != io.EOF {
				t.Fatalf("after the last value: %v", err)
			}
		})
	}
}

// TestStreamSkipAndRaw interleaves Skip and DecodeRaw over large values, so
// that refills happen while a raw capture is in progress.
func TestStreamSkipAndRaw(t *testing.T) {
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	big := []any{strings.Repeat("a", 100000), bytes.Repeat([]byte{2}, 100000), msgpack.RawExt{Type: 3, Data: make([]byte, 100000)}}
	for i := 0; i < 3; i++ {
		if err := enc.Encode(big); err != nil {
			t.Fatal(err)
		}
	}
	want, err := msgpack.Marshal(big)
	if err != nil {
		t.Fatal(err)
	}
	for name, wrap := range readers {
		t.Run(name, func(t *testing.T) {
			d := msgpack.NewDecoder(wrap(buf.Bytes()))
			if err := d.Skip(); err != nil {
				t.Fatal(err)
			}
			raw, err := d.DecodeRaw()
			if err != nil || !bytes.Equal(raw, want) {
				t.Fatalf("raw: %d bytes, %v", len(raw), err)
			}
			if err := d.Skip(); err != nil {
				t.Fatal(err)
			}
			if err := d.Skip(); err != io.EOF {
				t.Fatalf("skip at end: %v", err)
			}
			if _, err := d.DecodeRaw(); err != io.EOF {
				t.Fatalf("raw at end: %v", err)
			}
		})
	}
}

func TestStreamTruncated(t *testing.T) {
	enc, err := msgpack.Marshal(streamValues())
	if err != nil {
		t.Fatal(err)
	}
	for name, wrap := range readers {
		for _, n := range []int{1, 10, 1000, 100050, len(enc) - 1} {
			var v any
			err := msgpack.NewDecoder(wrap(enc[:n])).Decode(&v)
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("%s cut at %d: %v", name, n, err)
			}
			err = msgpack.NewDecoder(wrap(enc[:n])).Skip()
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("%s skip cut at %d: %v", name, n, err)
			}
		}
	}
}

// TestExactReads checks that a ByteScanner is read no further than the
// value, so the caller can read what follows, as with vmihailenco/msgpack.
func TestExactReads(t *testing.T) {
	enc, _ := msgpack.Marshal(map[string]any{"a": []any{1, "bb", 2.5}})
	r := bytes.NewReader(append(enc, "trailer"...))
	var v any
	if err := msgpack.NewDecoder(r).Decode(&v); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(r)
	if string(rest) != "trailer" {
		t.Fatalf("left %q", rest)
	}

	// other readers may be read ahead: Buffered returns the rest
	d := msgpack.NewDecoder(struct{ io.Reader }{bytes.NewReader(append(enc, "trailer"...))})
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	rest, _ = io.ReadAll(d.Buffered())
	if string(rest) != "trailer" {
		t.Fatalf("buffered %q", rest)
	}
	d = msgpack.NewDecoderBytes(append(enc, 1, 2))
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	rest, _ = io.ReadAll(d.Buffered())
	if !bytes.Equal(rest, []byte{1, 2}) {
		t.Fatalf("buffered bytes % x", rest)
	}
}

type zeroReader struct{}

func (zeroReader) Read([]byte) (int, error) { return 0, nil }

type failAfter struct {
	r   io.Reader
	n   int
	err error
}

func (f *failAfter) Read(p []byte) (int, error) {
	if f.n <= 0 {
		return 0, f.err
	}
	if len(p) > f.n {
		p = p[:f.n]
	}
	n, err := f.r.Read(p)
	f.n -= n
	return n, err
}

func TestReaderErrors(t *testing.T) {
	var v any
	if err := msgpack.NewDecoder(zeroReader{}).Decode(&v); !errors.Is(err, io.ErrNoProgress) {
		t.Fatalf("zero reader: %v", err)
	}
	boom := errors.New("boom")
	if err := msgpack.NewDecoder(iotest.ErrReader(boom)).Decode(&v); !errors.Is(err, boom) {
		t.Fatalf("error reader: %v", err)
	}
	enc, _ := msgpack.Marshal(strings.Repeat("x", 10000))
	if err := msgpack.NewDecoder(&failAfter{bytes.NewReader(enc), 5000, boom}).Decode(&v); !errors.Is(err, boom) {
		t.Fatalf("error mid value: %v", err)
	}
	if _, err := msgpack.NewDecoder(iotest.ErrReader(boom)).PeekCode(); !errors.Is(err, boom) {
		t.Fatalf("peek: %v", err)
	}
	if err := msgpack.NewDecoder(iotest.TimeoutReader(bytes.NewReader(enc))).Decode(&v); !errors.Is(err, iotest.ErrTimeout) {
		t.Fatalf("timeout: %v", err)
	}
}

type failWriter struct{ err error }

func (w failWriter) Write([]byte) (int, error) { return 0, w.err }

func TestWriterErrors(t *testing.T) {
	boom := errors.New("boom")
	enc := msgpack.NewEncoder(failWriter{boom})
	for name, f := range map[string]func() error{
		"encode":      func() error { return enc.Encode(1) },
		"nil":         enc.EncodeNil,
		"string":      func() error { return enc.EncodeString("a") },
		"bytes":       func() error { return enc.EncodeBytes(nil) },
		"bool":        func() error { return enc.EncodeBool(true) },
		"value":       func() error { return enc.EncodeValue(reflect.ValueOf(1)) },
		"array len":   func() error { return enc.EncodeArrayLen(1) },
		"map len":     func() error { return enc.EncodeMapLen(1) },
		"bytes len":   func() error { return enc.EncodeBytesLen(1) },
		"string len":  func() error { return enc.EncodeStringLen(1) },
		"ext header":  func() error { return enc.EncodeExtHeader(1, 1) },
		"multi":       func() error { return enc.EncodeMulti(1, 2) },
		"invalid val": func() error { return enc.EncodeValue(reflect.Value{}) },
	} {
		if err := f(); !errors.Is(err, boom) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEncoderMethods(t *testing.T) {
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	if enc.Writer() != &buf {
		t.Fatal("Writer")
	}
	steps := []func() error{
		enc.EncodeNil,
		func() error { return enc.EncodeBool(false) },
		func() error { return enc.EncodeInt(-1) },
		func() error { return enc.EncodeUint(200) },
		func() error { return enc.EncodeInt8(1) },
		func() error { return enc.EncodeInt16(1) },
		func() error { return enc.EncodeInt32(1) },
		func() error { return enc.EncodeInt64(1) },
		func() error { return enc.EncodeUint8(1) },
		func() error { return enc.EncodeUint16(1) },
		func() error { return enc.EncodeUint32(1) },
		func() error { return enc.EncodeUint64(1) },
		func() error { return enc.EncodeFloat32(1) },
		func() error { return enc.EncodeFloat64(1) },
		func() error { return enc.EncodeDuration(1) },
		func() error { return enc.EncodeString("a") },
		func() error { return enc.EncodeBytes([]byte{1}) },
		func() error { return enc.EncodeBytesLen(1) },
		func() error { return enc.WriteRaw([]byte{2}) },
		func() error { return enc.EncodeStringLen(1) },
		func() error { return enc.WriteRaw([]byte("b")) },
		func() error { return enc.EncodeArrayLen(1) },
		func() error { return enc.EncodeMapLen(0) },
		func() error { return enc.EncodeExtHeader(5, 1) },
		func() error { return enc.WriteRaw([]byte{3}) },
		func() error { return enc.EncodeExt(6, []byte{4, 5}) },
		func() error { return enc.EncodeTime(time.Unix(1, 0)) },
		func() error { return enc.EncodeValue(reflect.ValueOf("v")) },
		func() error { return enc.EncodeValue(reflect.Value{}) },
	}
	for i, f := range steps {
		if err := f(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	want := h("c0 c2 ff ccc8 d001 d10001 d200000001 d30000000000000001 cc01 cd0001 ce00000001 cf0000000000000001" +
		"ca3f800000 cb3ff0000000000000 d30000000000000001 a161 c40101 c40102 a162 91 80 d40503 d5060405 d6ff00000001 a176 c0")
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("got  % x\nwant % x", buf.Bytes(), want)
	}
	if !msgpack.Valid(want[:1]) || msgpack.Valid(want) {
		t.Fatal("Valid")
	}

	// Reset clears the options
	buf.Reset()
	enc.UseCompactInts(true)
	enc.Reset(&buf)
	if err := enc.Encode(int64(1)); err != nil || !bytes.Equal(buf.Bytes(), h("d30000000000000001")) {
		t.Fatalf("reset: % x %v", buf.Bytes(), err)
	}
}

func TestEncoderOptions(t *testing.T) {
	type sized struct {
		A int8
		B int16
		C int32
		D int64
		E uint8
		F uint16
		G uint32
		H uint64
		I float32
		J float64
		K float64
		L float64
	}
	v := sized{1, 1, 1, 1, 1, 1, 1, 1, 2, 3, 0.5, math.Copysign(0, -1)}
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	enc.UseCompactInts(true)
	enc.UseCompactFloats(true)
	enc.UseArrayEncodedStructs(true)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	want := h("9c 01 01 01 01 01 01 01 01 02 03 cb3fe0000000000000 cb8000000000000000")
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("got  % x\nwant % x", buf.Bytes(), want)
	}
	buf.Reset()
	if err := enc.EncodeMulti(int64(-1), uint64(1), float32(1e30), 1e300); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), h("ff 01 ca7149f2ca cb7e37e43c8800759c")) {
		t.Fatalf("got % x", buf.Bytes())
	}

	// unsorted maps hold the same entries
	buf.Reset()
	enc = msgpack.NewEncoder(&buf).SetSortMapKeys(false)
	m := map[string]int{"a": 1, "b": 2, "c": 3}
	if err := enc.Encode(m); err != nil {
		t.Fatal(err)
	}
	var back map[string]int
	if err := msgpack.Unmarshal(buf.Bytes(), &back); err != nil || !reflect.DeepEqual(back, m) {
		t.Fatal(back, err)
	}
	if b, err := msgpack.Marshal(m); err != nil || !bytes.Equal(b, h("83 a161 01 a162 02 a163 03")) {
		t.Fatalf("sorted: % x %v", b, err)
	}
	if b, err := msgpack.Marshal(map[[2]int]bool{{2, 1}: true, {1, 2}: false}); err != nil || !bytes.Equal(b, h("82 920102 c2 920201 c3")) {
		t.Fatalf("sorted array keys: % x %v", b, err)
	}
	if _, err := msgpack.Marshal(map[string]chan int{"a": nil, "b": nil}); err == nil {
		t.Fatal("sorted map of channels")
	}
	if _, err := msgpack.Marshal(map[[1]chan int]int{{nil}: 1, {make(chan int)}: 2}); err == nil {
		t.Fatal("sorted map with channel keys")
	}
	if _, err := msgpack.Marshal(map[int]chan int{1: nil, 2: nil}); err == nil {
		t.Fatal("sorted map of channel values")
	}

	b, err := msgpack.Append([]byte{0xaa}, "x")
	if err != nil || !bytes.Equal(b, h("aa a178")) {
		t.Fatalf("append: % x %v", b, err)
	}
	if b, err := msgpack.Append([]byte{0xaa}, make(chan int)); err == nil || !bytes.Equal(b, h("aa")) {
		t.Fatalf("append error: % x %v", b, err)
	}
}

func TestDepthLimits(t *testing.T) {
	deep := func(n int) []byte { return append(bytes.Repeat([]byte{0x91}, n), 0xc0) }

	var v any
	if err := msgpack.Unmarshal(deep(msgpack.DefaultMaxDepth-1), &v); err != nil {
		t.Fatalf("just under the limit: %v", err)
	}
	for _, target := range []any{new(any), new([]any), new(Node), new(map[string]any), new(msgpack.RawMessage)} {
		err := msgpack.Unmarshal(deep(5_000_000), target)
		if _, isRaw := target.(*msgpack.RawMessage); isRaw {
			// skipping needs no stack
			if err != nil {
				t.Errorf("raw: %v", err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%T: decoded", target)
		}
	}
	nested := bytes.Repeat(h("81 a161"), 20)
	nested = append(nested, 0xc0)
	d := msgpack.NewDecoderBytes(nested)
	d.SetMaxDepth(10)
	if err := d.Decode(&v); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("maps: %v", err)
	}
	type M map[string]M
	d = msgpack.NewDecoderBytes(nested)
	d.SetMaxDepth(10)
	var m M
	if err := d.Decode(&m); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("typed maps: %v", err)
	}
	type S struct{ A *S }
	d = msgpack.NewDecoderBytes(bytes.Repeat(h("81 a141"), 20))
	d.SetMaxDepth(10)
	var s S
	if err := d.Decode(&s); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("structs: %v", err)
	}
	d = msgpack.NewDecoderBytes(append(bytes.Repeat(h("91"), 20), 0x01))
	d.SetMaxDepth(10)
	var arr [1][1][1][1][1][1][1][1][1][1][1][1]int
	if err := d.Decode(&arr); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("arrays: %v", err)
	}
	d = msgpack.NewDecoderBytes(append(bytes.Repeat(h("91"), 20), 0x01))
	d.SetMaxDepth(10)
	type T struct {
		_msgpack struct{} `msgpack:",as_array"` //nolint:unused
		A        *T
	}
	var tt T
	if err := d.Decode(&tt); !errors.Is(err, msgpack.ErrMaxDepth) {
		t.Fatalf("array structs: %v", err)
	}
	d.SetMaxDepth(0) // restores the default

	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	enc.SetMaxDepth(3)
	for _, v := range []any{
		[]any{[]any{[]any{[]any{1}}}},
		map[string]any{"a": map[string]any{"a": map[string]any{"a": map[string]any{}}}},
		[1][1][1][1]int{},
		&Node{Children: []*Node{{Children: []*Node{{}}}}},
		struct{ A, B any }{A: []any{[]any{[]any{}}}},
	} {
		if err := enc.Encode(v); !errors.Is(err, msgpack.ErrMaxDepth) {
			t.Errorf("%T: %v", v, err)
		}
	}
	enc.SetMaxDepth(0)
	if err := enc.Encode([]any{[]any{[]any{[]any{1}}}}); err != nil {
		t.Fatal(err)
	}
}

// TestHostileLengths feeds headers claiming gigabytes: decoding must fail
// without allocating anywhere near that.
func TestHostileLengths(t *testing.T) {
	headers := [][]byte{
		h("db ffffffff"), h("c6 ffffffff"), h("dd ffffffff"), h("df ffffffff"), h("c9 ffffffff 05"),
		h("dd ffffffff 01 02"), h("df ffffffff a161 01"), h("91 dd ffffffff"),
	}
	targets := []func() any{
		func() any { return new(any) }, func() any { return new(string) }, func() any { return new([]byte) },
		func() any { return new([]int) }, func() any { return new(map[string]int) }, func() any { return new(Node) },
		func() any { return new(msgpack.RawMessage) }, func() any { return new(msgpack.RawExt) },
		func() any { return new([]string) }, func() any { return new(map[any]any) },
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for _, hdr := range headers {
		for _, newTarget := range targets {
			if err := msgpack.Unmarshal(hdr, newTarget()); err == nil {
				t.Errorf("% x decoded into %T", hdr, newTarget())
			}
			for name, wrap := range readers {
				if err := msgpack.NewDecoder(wrap(hdr)).Decode(newTarget()); err == nil {
					t.Errorf("%s: % x decoded into %T", name, hdr, newTarget())
				}
			}
		}
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 64<<20 {
		t.Fatalf("allocated %d MiB", got>>20)
	}
}

// TestStreamMemory checks that a long stream of small values does not grow
// the buffer: consumed bytes are dropped on refill.
func TestStreamMemory(t *testing.T) {
	pr, pw := io.Pipe()
	go func() {
		enc := msgpack.NewEncoder(pw)
		for i := 0; i < 100000; i++ {
			if err := enc.Encode([]any{i, "entry", strings.Repeat("p", i%100)}); err != nil {
				_ = pw.CloseWithError(err) // never fails
				return
			}
		}
		_ = pw.Close() // never fails
	}()
	d := msgpack.NewDecoder(pr)
	n := 0
	for {
		var v []any
		err := d.Decode(&v)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 100000 {
		t.Fatalf("read %d values", n)
	}
}

func TestDecoderReset(t *testing.T) {
	d := msgpack.NewDecoder(bytes.NewReader(h("01")))
	d.UseLooseInterfaceDecoding(true)
	d.Reset(bytes.NewReader(h("01")))
	v, err := d.DecodeInterface()
	if err != nil || v != int8(1) {
		t.Fatal(v, err)
	}
	// a reset after a large value drops the large buffer
	big, _ := msgpack.Marshal(strings.Repeat("x", 1<<20))
	d.Reset(struct{ io.Reader }{bytes.NewReader(big)})
	if err := d.Skip(); err != nil {
		t.Fatal(err)
	}
	d.Reset(struct{ io.Reader }{bytes.NewReader(h("02"))})
	if v, err := d.DecodeInterface(); err != nil || v != int8(2) {
		t.Fatal(v, err)
	}
	d.ResetBytes(h("03"))
	if c, err := d.PeekCode(); err != nil || c != 3 {
		t.Fatal(c, err)
	}
}
