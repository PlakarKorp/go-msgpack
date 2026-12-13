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
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

type fuzzStruct struct {
	A int                `msgpack:"a"`
	B string             `msgpack:"b,omitempty"`
	C []byte             `msgpack:"c"`
	D map[string]uint16  `msgpack:"d"`
	E *fuzzStruct        `msgpack:"e"`
	F []float32          `msgpack:"f"`
	G [4]byte            `msgpack:"g"`
	H time.Time          `msgpack:"h"`
	I any                `msgpack:"i"`
	J map[int8][]bool    `msgpack:"j"`
	K [2]int64           `msgpack:"k"`
	L Point              `msgpack:"l"`
	M *Celsius           `msgpack:"m"`
	N Upper              `msgpack:"n"`
	O msgpack.RawExt     `msgpack:"o"`
	P msgpack.RawMessage `msgpack:"p"`
	Q error              `msgpack:"q"`
	R float64            `msgpack:"r"`
}

func fuzzSeeds(f *testing.F) {
	for _, tc := range specCases {
		if len(tc.enc) < 1024 {
			f.Add(tc.enc)
		}
	}
	for _, tc := range decodeCases {
		f.Add(tc.in)
	}
	for _, tc := range errorCases {
		f.Add(tc.in)
	}
	c := Celsius(1)
	seed, err := msgpack.Marshal(fuzzStruct{
		A: 1, B: "b", C: []byte{1}, D: map[string]uint16{"x": 1}, E: &fuzzStruct{A: 2},
		F: []float32{1}, H: time.Unix(1, 1), I: []any{1, "x"}, J: map[int8][]bool{1: {true}},
		L: Point{1, 2}, M: &c, N: "n", O: msgpack.RawExt{Type: 1, Data: []byte{1}}, P: msgpack.RawMessage{1},
		Q: errors.New("q"), R: 1.5,
	})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(seed)
}

// decodeAll decodes data into each kind of target, through both the byte
// slice and the reader paths, which must agree.
func decodeAll(t *testing.T, data []byte) {
	targets := []func() any{
		func() any { return new(any) },
		func() any { return new(fuzzStruct) },
		func() any { return new(map[string]any) },
		func() any { return new([]any) },
		func() any { return new(map[any]any) },
		func() any { return new(msgpack.RawMessage) },
	}
	for _, newTarget := range targets {
		a, b := newTarget(), newTarget()
		errA := msgpack.Unmarshal(data, a)
		errB := msgpack.NewDecoder(io.MultiReader(bytes.NewReader(data))).Decode(b)
		if (errA == nil) != (errB == nil) {
			t.Fatalf("%T: bytes %v, reader %v", a, errA, errB)
		}
		if errA != nil {
			continue
		}
		ea, err1 := msgpack.Marshal(a)
		eb, err2 := msgpack.Marshal(b)
		if err1 != nil || err2 != nil || !bytes.Equal(ea, eb) {
			t.Fatalf("%T: bytes and reader disagree: %v %v", a, err1, err2)
		}
		// what was decoded encodes to something that decodes the same
		c := newTarget()
		if err := msgpack.Unmarshal(ea, c); err != nil {
			t.Fatalf("%T: re-decode of % x: %v", a, ea, err)
		}
		ec, err := msgpack.Marshal(c)
		if err != nil || !bytes.Equal(ea, ec) {
			t.Fatalf("%T: not stable:\n % x\n % x", a, ea, ec)
		}
	}
}

// FuzzDecode feeds arbitrary input to every decoding path. Nothing may
// panic, both input paths must agree, and decoded values must survive a
// round trip.
func FuzzDecode(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		decodeAll(t, data)

		// Valid, Skip and DecodeRaw agree on where the value ends
		d := msgpack.NewDecoderBytes(data)
		raw, rawErr := d.DecodeRaw()
		skipErr := msgpack.NewDecoderBytes(data).Skip()
		if (rawErr == nil) != (skipErr == nil) {
			t.Fatalf("raw %v, skip %v", rawErr, skipErr)
		}
		if rawErr == nil {
			if !msgpack.Valid(raw) || !bytes.Equal(raw, data[:len(raw)]) {
				t.Fatalf("raw % x is not the prefix", raw)
			}
			if msgpack.Valid(data) != (len(raw) == len(data)) {
				t.Fatal("Valid disagrees with DecodeRaw")
			}
		}
		var v any
		if err := msgpack.Unmarshal(data, &v); err == nil && rawErr != nil {
			t.Fatalf("decoded what DecodeRaw refuses: %v", rawErr)
		}
	})
}

// FuzzRoundTrip builds values from the fuzzer's input and checks they come
// back unchanged.
func FuzzRoundTrip(f *testing.F) {
	f.Add(int64(1), uint64(2), "s", []byte("b"), 1.5, true, int64(3))
	f.Add(int64(-1<<63), uint64(1<<63), "", []byte(nil), math.Copysign(0, -1), false, int64(-1))
	f.Fuzz(func(t *testing.T, i int64, u uint64, s string, b []byte, fl float64, bo bool, sec int64) {
		v := fuzzStruct{
			A: int(i), B: s, C: b, D: map[string]uint16{s: uint16(u)}, F: []float32{float32(fl)},
			H: time.Unix(sec%(1<<40), i%1e9).UTC(), I: map[string]any{s: []any{i, u, s, b, bo}},
			J: map[int8][]bool{int8(i): {bo}}, K: [2]int64{i, -i}, R: fl,
		}
		if v.H.IsZero() {
			v.H = time.Time{}
		}
		enc, err := msgpack.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var got fuzzStruct
		if err := msgpack.Unmarshal(enc, &got); err != nil {
			t.Fatal(err)
		}
		got.H = got.H.UTC()
		if got.H.IsZero() {
			got.H = time.Time{}
		}
		again, err := msgpack.Marshal(got)
		if err != nil || !bytes.Equal(enc, again) {
			t.Fatalf("round trip changed the encoding: %v", err)
		}
		if fl == fl && !reflect.DeepEqual(got.K, v.K) {
			t.Fatalf("got %v", got.K)
		}
	})
}
