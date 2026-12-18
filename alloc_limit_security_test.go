package msgpack

// Security regression tests for the unbounded-allocation DoS (CWE-789/CWE-770).
//
// A MessagePack array/map header declares an element count in as few as 5 bytes
// (e.g. array32 = 0xdd + 4-byte big-endian count, up to ~4.29 billion). The
// decoder must NOT size an allocation directly from that untrusted count.
//
// Before the fix, decodeSliceValue used `d.flags&disableAllocLimitFlag != 1`.
// disableAllocLimitFlag == 8, so `flags & 8` is only ever 0 or 8 and never 1,
// making the expression always true: the sliceAllocLimit cap was dead and a
// 5-byte header pre-allocated the full declared slice. The interface{} path
// (decodeSlice) and DecodeMap/DecodeUntypedMap had no cap at all.
//
// Run:  go test -run 'TestSecAlloc' -v ./
// To watch these fail on the unpatched code, revert the edits in
// decode_slice.go / decode_map.go and re-run.

import (
	"bytes"
	"io"
	"runtime"
	"testing"
)

// secHeader32 builds a 5-byte header with a 32-bit length, such as array32
// (0xdd) declaring n elements, with NO body following it.
func secHeader32(code byte, n uint32) []byte {
	return []byte{code, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
}

func secMeasureAlloc(fn func()) uint64 {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A correctly-bounded decoder allocates far below the declared 10M elements.
const secAllocCeiling = 32 << 20 // 32 MiB

const secDeclared = 10_000_000 // declared by a 5-byte header

// secNested and secNestedMap contain themselves, so that typed values can nest.
type (
	secNested    []secNested
	secNestedMap map[string]secNestedMap
)

// A slice or a map grows with the elements that arrive, not with the length
// its header claims, even when headers nest and the reader hides its length.
func TestSecAllocBounded_Collections(t *testing.T) {
	array := secHeader32(0xdd, secDeclared)
	nested := bytes.Repeat(array, 10)
	map32 := secHeader32(0xdf, secDeclared)
	// The final nil completes the first entry of each map, which DecodeTypedMap
	// reads before it makes the map.
	nestedMap := append(bytes.Repeat(append(secHeader32(0xdf, secDeclared), 0xa1, 'k'), 10), 0xc0)
	untypedMaps := func(d *Decoder) {
		d.SetMapDecoder(func(d *Decoder) (interface{}, error) { return d.DecodeUntypedMap() })
	}
	typedMaps := func(d *Decoder) {
		d.SetMapDecoder(func(d *Decoder) (interface{}, error) { return d.DecodeTypedMap() })
	}
	tests := []struct {
		name string
		data []byte
		dst  func() interface{}
		opt  func(*Decoder)
	}{
		{"[]int64", array, func() interface{} { return new([]int64) }, nil},
		{"[]string", array, func() interface{} { return new([]string) }, nil},
		{"[]interface{}", array, func() interface{} { return new(interface{}) }, nil},
		{"nested []interface{}", nested, func() interface{} { return new(interface{}) }, nil},
		{"nested typed", nested, func() interface{} { return new(secNested) }, nil},
		{"map[string]interface{}", map32, func() interface{} { return new(map[string]interface{}) }, nil},
		{"map[string]string", map32, func() interface{} { return new(map[string]string) }, nil},
		{"untyped map", map32, func() interface{} { return new(interface{}) }, untypedMaps},
		{"nested map", nestedMap, func() interface{} { return new(interface{}) }, nil},
		{"nested untyped map", nestedMap, func() interface{} { return new(interface{}) }, untypedMaps},
		{"nested typed map", nestedMap, func() interface{} { return new(secNestedMap) }, nil},
		{"nested DecodeTypedMap", nestedMap, func() interface{} { return new(interface{}) }, typedMaps},
	}
	for _, tt := range tests {
		for _, src := range []struct {
			name string
			dec  func([]byte) *Decoder
		}{
			{"bytes", func(b []byte) *Decoder { return NewDecoder(bytes.NewReader(b)) }},
			{"reader", func(b []byte) *Decoder { return NewDecoder(secPlainReader(b)) }},
		} {
			t.Run(tt.name+"/"+src.name, func(t *testing.T) {
				var err error
				d := src.dec(tt.data)
				if tt.opt != nil {
					tt.opt(d)
				}
				got := secMeasureAlloc(func() { err = d.Decode(tt.dst()) })
				if err == nil {
					t.Fatal("decoded a value missing its data")
				}
				if got > 1<<20 {
					t.Fatalf("a claimed length allocated %d bytes", got)
				}
			})
		}
	}
}

// An honest large slice still decodes whole.
func TestSecHonestLargeSliceRoundTrips(t *testing.T) {
	const n = 1_500_000

	in := make([]int64, n)
	for i := range in {
		in[i] = int64(i)
	}

	b, err := Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var out []int64
	if err := Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if len(out) != n {
		t.Fatalf("length mismatch: got %d, want %d", len(out), n)
	}
	if out[0] != 0 || out[n-1] != int64(n-1) {
		t.Fatalf("value mismatch: out[0]=%d out[%d]=%d", out[0], n-1, out[n-1])
	}
}

type secBinary struct{ b []byte }

func (s *secBinary) UnmarshalBinary(b []byte) error {
	s.b = b
	return nil
}

// secPlainReader hides every method of r but Read, as a network stream would.
func secPlainReader(b []byte) io.Reader {
	return struct{ io.Reader }{bytes.NewReader(b)}
}

// A bin32 or str32 header claims up to 4 GiB in 5 bytes. Decoding it into a
// []byte must not allocate the claimed length before the data arrives.
func TestSecAllocBounded_Bytes(t *testing.T) {
	bin := secHeader32(0xc6, 64<<20)
	tests := []struct {
		name   string
		decode func() error
	}{
		{"bin32 into []byte", func() error { var b []byte; return Unmarshal(bin, &b) }},
		{"str32 into []byte", func() error { var b []byte; return Unmarshal(secHeader32(0xdb, 64<<20), &b) }},
		{"bin32 into []byte field", func() error {
			var s struct{ B []byte }
			return Unmarshal(append([]byte{0x81, 0xa1, 'B'}, bin...), &s)
		}},
		{"bin32 into interface{}", func() error { var v interface{}; return Unmarshal(bin, &v) }},
		{"bin32 into BinaryUnmarshaler", func() error { var u secBinary; return Unmarshal(bin, &u) }},
		{"bin32 from a reader", func() error { var b []byte; return NewDecoder(secPlainReader(bin)).Decode(&b) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var err error
			got := secMeasureAlloc(func() { err = tt.decode() })
			if err == nil {
				t.Fatal("decoded a value missing its data")
			}
			if got > secAllocCeiling {
				t.Fatalf("a 64 MiB claim allocated %d bytes (> %d)", got, secAllocCeiling)
			}
		})
	}
}

// An honest []byte of a few MiB still decodes whole, from a byte slice and
// from a reader that does not tell its length.
func TestSecHonestLargeBytesRoundTrips(t *testing.T) {
	in := bytes.Repeat([]byte("0123456789abcdef"), 3<<20/16)
	b, err := Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var out []byte
	if err := Unmarshal(b, &out); err != nil || !bytes.Equal(out, in) {
		t.Fatalf("Unmarshal: err=%v, equal=%t", err, bytes.Equal(out, in))
	}
	out = nil
	if err := NewDecoder(secPlainReader(b)).Decode(&out); err != nil || !bytes.Equal(out, in) {
		t.Fatalf("reader: err=%v, equal=%t", err, bytes.Equal(out, in))
	}
}
