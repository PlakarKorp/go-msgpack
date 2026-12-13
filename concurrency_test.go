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
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

// TestConcurrent encodes and decodes from many goroutines at once, over
// types whose codecs are built on first use, recursive ones included. Run
// it with -race.
func TestConcurrent(t *testing.T) {
	type fresh struct {
		N    *Node             `msgpack:"n"`
		M    map[string][]int  `msgpack:"m"`
		T    time.Time         `msgpack:"t"`
		P    Point             `msgpack:"p"`
		Self *fresh            `msgpack:"self,omitempty"`
		Any  any               `msgpack:"any"`
		Arr  [3]map[int]string `msgpack:"arr"`
	}
	v := fresh{
		N: &Node{V: 1, Children: []*Node{{V: 2}}}, M: map[string][]int{"a": {1}, "b": nil},
		T: time.Unix(5, 0), P: Point{1, 2}, Self: &fresh{Any: "x"}, Any: []any{1, map[string]any{"k": 2.5}},
	}
	want, err := msgpack.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for g := 0; g < 64; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf bytes.Buffer
			enc := msgpack.NewEncoder(&buf)
			for i := 0; i < 200; i++ {
				buf.Reset()
				if err := enc.Encode(v); err != nil {
					errs <- err
					return
				}
				if !bytes.Equal(buf.Bytes(), want) {
					errs <- &msgpack.DecodeError{Reason: "encodings differ"}
					return
				}
				var got fresh
				if err := msgpack.Unmarshal(buf.Bytes(), &got); err != nil {
					errs <- err
					return
				}
				if !reflect.DeepEqual(got.N, v.N) || got.P != v.P {
					errs <- &msgpack.DecodeError{Reason: "decoded values differ"}
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

// TestConcurrentRegister registers extensions while other goroutines
// encode: the caches reset under them without a race.
func TestConcurrentRegister(t *testing.T) {
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				b, err := msgpack.Marshal(Version{1, 2})
				if err != nil && b != nil {
					t.Error("bytes returned with an error")
				}
				var v any
				_ = msgpack.Unmarshal(h("d5 1e 0102"), &v)
			}
		}()
	}
	for i := 0; i < 200; i++ {
		if err := msgpack.RegisterExt(30, Version{}); err != nil {
			t.Error(err)
		}
		msgpack.UnregisterExt(30)
	}
	close(stop)
	wg.Wait()
}
