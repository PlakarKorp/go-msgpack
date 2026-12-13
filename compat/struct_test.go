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
	"io"
	"log"
	"reflect"
	"testing"
	"time"

	ours "github.com/PlakarKorp/go-msgpack"
)

type In struct {
	X int `msgpack:"x"`
	Y int `msgpack:"y,omitempty"`
}

type Plain struct{ Z int }

type in struct{ W int }

type Clash struct {
	In
	X string `msgpack:"x"`
}

type ClashFirst struct {
	X string `msgpack:"x"`
	In
}

type Forced struct {
	X  string `msgpack:"x"`
	In `msgpack:",inline"`
}

type NoInline struct {
	In `msgpack:"in,noinline"`
}

type PtrEmbed struct {
	*In
	N int `msgpack:"n"`
}

type PtrEmbedPlain struct {
	*Plain
	N int `msgpack:"n"`
}

type Unexported struct {
	*in
	In
	A int
}

type TimeEmbed struct{ time.Time }

type Zeroer struct{ V int }

func (z Zeroer) IsZero() bool { return z.V < 0 }

type OmitAll struct {
	_msgpack struct{} `msgpack:",omitempty"` //nolint:unused
	A        int
	B        string
	C        []int
	D        map[string]int
	E        *int
	F        bool
	G        float64
	I        any
	J        In
	K        time.Time
	L        [2]int
	Z        Zeroer
	PZ       *Zeroer
}

type Arr struct {
	_msgpack struct{} `msgpack:",asArray"` //nolint:unused
	A        int
	B        *In
}

type Aliased struct {
	New string `msgpack:"new,alias:old"`
}

func structValues() []any {
	one := 1
	return []any{
		Clash{In: In{X: 1}, X: "s"},
		ClashFirst{X: "s", In: In{X: 1, Y: 2}},
		Forced{X: "s", In: In{X: 1, Y: 2}},
		NoInline{In{X: 1}},
		PtrEmbed{N: 1}, PtrEmbed{In: &In{X: 2}},
		PtrEmbedPlain{N: 1}, PtrEmbedPlain{Plain: &Plain{Z: 3}},
		Unexported{in: &in{W: 1}, In: In{X: 2}, A: 3},
		TimeEmbed{time.Unix(5, 6)},
		OmitAll{}, OmitAll{A: 1, E: &one, I: 0, Z: Zeroer{V: -1}, PZ: &Zeroer{V: -1}},
		OmitAll{Z: Zeroer{V: 1}, PZ: &Zeroer{V: 1}, K: time.Unix(1, 0), C: []int{}},
		Arr{A: 1}, Arr{B: &In{X: 1}},
		Aliased{New: "x"},
		[]any{Arr{}, map[string]any{"k": In{}}},
	}
}

// TestStructShapes checks the corner cases of struct mapping against
// vmihailenco, byte for byte and on decode.
func TestStructShapes(t *testing.T) {
	log.SetOutput(io.Discard) // vmihailenco logs the clashes
	defer log.SetOutput(nil)
	for _, v := range structValues() {
		want := vmMarshal(t, v)
		got, err := ours.Marshal(v)
		if err != nil {
			t.Fatalf("%T: %v", v, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%T %+v:\n got % x\nwant % x", v, v, got, want)
			continue
		}
		typ := reflect.TypeOf(v)
		a, b := reflect.New(typ), reflect.New(typ)
		errA := vmDecode(want, a.Interface())
		errB := ours.Unmarshal(want, b.Interface())
		if errA != nil && errB == nil {
			t.Logf("%T: vmihailenco fails (%v), we decode %+v", v, errA, b.Elem())
			continue
		}
		if (errA == nil) != (errB == nil) {
			t.Errorf("%T: vm %v, ours %v", v, errA, errB)
			continue
		}
		if errA == nil && !reflect.DeepEqual(a.Interface(), b.Interface()) {
			t.Errorf("%T:\n ours %+v\n   vm %+v", v, b.Elem(), a.Elem())
		}
	}
}
