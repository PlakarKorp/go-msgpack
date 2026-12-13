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
	"fmt"
	"math"
	"reflect"
	"testing"

	ours "github.com/PlakarKorp/go-msgpack"
	vm "github.com/vmihailenco/msgpack/v5"
)

func vmDecode(data []byte, v any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("vmihailenco panicked: %v", r)
		}
	}()
	return vm.Unmarshal(data, v)
}

// stricter lists what this library refuses on purpose where vmihailenco
// accepts the input.
func stricter(err error) bool {
	var de *ours.DecodeError
	if errors.As(err, &de) {
		switch de.Reason {
		case "overflow", "negative value", "invalid timestamp", "unhashable key":
			return true
		}
		if de.Type != nil && de.Type.Kind() == reflect.Array {
			return true // a byte array of the wrong length
		}
		if ours.TypeOf(de.Code) == ours.ExtType {
			return true // vmihailenco skips an extension header before a map
		}
	}
	return errors.Is(err, ours.ErrMaxDepth)
}

// hasHugeUint reports whether data holds a uint64 above math.MaxInt64,
// which vmihailenco decodes into a float as a negative number.
func hasHugeUint(data []byte) bool {
	v, err := ours.NewDecoderBytes(data).DecodeInterface()
	if err != nil {
		return false
	}
	var walk func(any) bool
	walk = func(v any) bool {
		switch v := v.(type) {
		case uint64:
			return v > math.MaxInt64
		case []any:
			for _, x := range v {
				if walk(x) {
					return true
				}
			}
		case map[string]any:
			for _, x := range v {
				if walk(x) {
					return true
				}
			}
		case map[any]any:
			for k, x := range v {
				if walk(k) || walk(x) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

// hasDuplicateKeys reports whether a map in data repeats a key: decoding
// nil over a []string set by the first occurrence, vmihailenco keeps it.
func hasDuplicateKeys(data []byte) bool {
	d := ours.NewDecoderBytes(data)
	var walk func() (bool, error)
	walk = func() (bool, error) {
		c, err := d.PeekCode()
		if err != nil {
			return false, err
		}
		switch ours.TypeOf(c) {
		case ours.MapType:
			n, err := d.DecodeMapLen()
			if err != nil {
				return false, err
			}
			seen := map[string]bool{}
			for i := 0; i < n; i++ {
				k, err := d.DecodeRaw()
				if err != nil {
					return false, err
				}
				if seen[string(k)] {
					return true, nil
				}
				seen[string(k)] = true
				if dup, err := walk(); dup || err != nil {
					return dup, err
				}
			}
		case ours.ArrayType:
			n, err := d.DecodeArrayLen()
			if err != nil {
				return false, err
			}
			for i := 0; i < n; i++ {
				if dup, err := walk(); dup || err != nil {
					return dup, err
				}
			}
		default:
			return false, d.Skip()
		}
		return false, nil
	}
	dup, _ := walk()
	return dup
}

func checkSame[T any](t *testing.T, data []byte) {
	var a, b T
	errB := ours.Unmarshal(data, &b)
	if ours.NewDecoderBytes(data).Skip() != nil {
		// the first value is truncated: a declared length exceeds the
		// input, which can make vmihailenco allocate gigabytes
		if errB == nil {
			t.Fatalf("%T: decoded the malformed % x", b, data)
		}
		return
	}
	errA := vmDecode(data, &a)
	if errA != nil {
		return
	}
	if errB != nil {
		if stricter(errB) {
			return
		}
		t.Fatalf("%T: vmihailenco decodes % x, we fail: %v", a, data, errB)
	}
	ea, err1 := ours.Marshal(a)
	eb, err2 := ours.Marshal(b)
	if err1 != nil || err2 != nil {
		t.Fatalf("re-encode: %v %v", err1, err2)
	}
	if !bytes.Equal(ea, eb) && !hasHugeUint(data) && !hasDuplicateKeys(data) {
		t.Fatalf("%T from % x:\n ours %#v\n   vm %#v", a, data, b, a)
	}
}

// FuzzDifferential decodes the same input with both libraries: whatever
// vmihailenco reads, this library must read the same way, or refuse it for
// one of the reasons in stricter.
func FuzzDifferential(f *testing.F) {
	for _, v := range sampleValues() {
		b, err := ours.Marshal(v)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		checkSame[any](t, data)
		checkSame[Header](t, data)
		checkSame[Entry](t, data)
		checkSame[Object](t, data)
		checkSame[map[string]string](t, data)
		checkSame[[]int64](t, data)
		checkSame[Tuple](t, data)
	})
}
