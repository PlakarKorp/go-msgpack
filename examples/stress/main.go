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

// Command stress round-trips random values from many goroutines at once,
// while others decode random bytes and register and unregister an
// extension. Build it with -race to check the package for data races.
//
//	go run -race ./examples/stress -workers 32 -duration 30s
package main

import (
	"bytes"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

type Record struct {
	ID      uint64            `msgpack:"id"`
	Name    string            `msgpack:"name"`
	Blob    []byte            `msgpack:"blob,omitempty"`
	When    time.Time         `msgpack:"when"`
	Labels  map[string]string `msgpack:"labels,omitempty"`
	Child   *Record           `msgpack:"child,omitempty"`
	Payload any               `msgpack:"payload"`
	Ext     *Version          `msgpack:"ext,omitempty"`
}

// Version is an extension.
type Version struct{ Major, Minor uint8 }

func (v Version) MarshalMsgpack() ([]byte, error) {
	return msgpack.Marshal([2]uint8{v.Major, v.Minor})
}

func (v *Version) UnmarshalMsgpack(b []byte) error {
	var a [2]uint8
	if err := msgpack.Unmarshal(b, &a); err != nil {
		return fmt.Errorf("version: %w", err)
	}
	v.Major, v.Minor = a[0], a[1]
	return nil
}

// Other is registered and unregistered while the workers run, which
// drops the codec caches under their feet.
type Other struct{}

func (Other) MarshalMsgpack() ([]byte, error) { return nil, nil }
func (*Other) UnmarshalMsgpack([]byte) error  { return nil }

func randomRecord(r *rand.Rand, depth int) *Record {
	rec := &Record{
		ID:      r.Uint64(),
		Name:    fmt.Sprintf("record-%d", r.IntN(1000)),
		When:    time.Unix(r.Int64N(1<<33), r.Int64N(1e9)).UTC(),
		Payload: []any{int8(r.IntN(100)), "x", map[string]any{"k": true}},
	}
	if r.IntN(2) == 0 {
		rec.Blob = make([]byte, 1+r.IntN(300))
		for i := range rec.Blob {
			rec.Blob[i] = byte(r.Uint32())
		}
	}
	if r.IntN(2) == 0 {
		rec.Labels = map[string]string{"a": "1", "b": "2"}
	}
	if r.IntN(3) == 0 {
		rec.Ext = &Version{uint8(r.Uint32()), uint8(r.Uint32())}
	}
	if depth > 0 && r.IntN(2) == 0 {
		rec.Child = randomRecord(r, depth-1)
	}
	return rec
}

func main() {
	workers := flag.Int("workers", 16, "round-tripping goroutines")
	duration := flag.Duration("duration", 10*time.Second, "how long to run")
	flag.Parse()
	if err := msgpack.RegisterExt(10, Version{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	var (
		wg       sync.WaitGroup
		stop     atomic.Bool
		rounds   atomic.Int64
		failures atomic.Int64
	)
	fail := func(format string, args ...any) {
		failures.Add(1)
		fmt.Fprintf(os.Stderr, format+"\n", args...)
		stop.Store(true)
	}

	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func(seed uint64) {
			defer wg.Done()
			r := rand.New(rand.NewPCG(seed, seed))
			var buf bytes.Buffer
			enc := msgpack.NewEncoder(&buf)
			for !stop.Load() {
				in := randomRecord(r, 3)
				buf.Reset()
				if err := enc.Encode(in); err != nil {
					fail("encode: %v", err)
					return
				}
				want := bytes.Clone(buf.Bytes())
				var out Record
				if err := msgpack.NewDecoder(&buf).Decode(&out); err != nil {
					fail("decode: %v", err)
					return
				}
				// decoded times are local: compare the encodings
				got, err := msgpack.Marshal(&out)
				if err != nil {
					fail("re-encode: %v", err)
					return
				}
				if !bytes.Equal(got, want) {
					fail("round trip:\n% x\n% x", want, got)
					return
				}
				rounds.Add(1)
			}
		}(uint64(w))
	}

	// hostile input from a few more goroutines: it must fail, not crash
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(seed uint64) {
			defer wg.Done()
			r := rand.New(rand.NewPCG(seed, 1))
			b := make([]byte, 64)
			for !stop.Load() {
				for i := range b {
					b[i] = byte(r.Uint32())
				}
				var rec Record
				_ = msgpack.Unmarshal(b, &rec)
				var v any
				_ = msgpack.Unmarshal(b, &v)
			}
		}(uint64(1000 + w))
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			if err := msgpack.RegisterExt(11, Other{}); err != nil {
				fail("register: %v", err)
				return
			}
			time.Sleep(time.Millisecond)
			msgpack.UnregisterExt(11)
		}
	}()

	time.Sleep(*duration)
	stop.Store(true)
	wg.Wait()

	fmt.Printf("%d round trips, %d failures\n", rounds.Load(), failures.Load())
	if failures.Load() > 0 {
		os.Exit(1)
	}
}
