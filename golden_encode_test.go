package msgpack_test

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
)

type gText struct{ S string }

func (t gText) MarshalText() ([]byte, error) { return []byte("T:" + t.S), nil }

func (t *gText) UnmarshalText(b []byte) error {
	t.S = strings.TrimPrefix(string(b), "T:")
	return nil
}

// gUUID is shaped like github.com/google/uuid.UUID.
type gUUID [16]byte

func (u gUUID) MarshalBinary() ([]byte, error) { return u[:], nil }

func (u *gUUID) UnmarshalBinary(b []byte) error {
	if len(b) != len(u) {
		return fmt.Errorf("gUUID: %d bytes", len(b))
	}
	copy(u[:], b)
	return nil
}

type gCustom struct{ N int }

func (c gCustom) EncodeMsgpack(enc *msgpack.Encoder) error {
	return enc.EncodeString(fmt.Sprintf("custom:%d", c.N))
}

func (c *gCustom) DecodeMsgpack(dec *msgpack.Decoder) error {
	s, err := dec.DecodeString()
	if err != nil {
		return err
	}
	_, err = fmt.Sscanf(s, "custom:%d", &c.N)
	return err
}

type gMarshaler struct{ N int }

func (m gMarshaler) MarshalMsgpack() ([]byte, error) {
	return msgpack.Marshal([]int{m.N, m.N})
}

func (m *gMarshaler) UnmarshalMsgpack(b []byte) error {
	var v []int
	if err := msgpack.Unmarshal(b, &v); err != nil {
		return err
	}
	if len(v) != 2 {
		return fmt.Errorf("gMarshaler: %d ints", len(v))
	}
	m.N = v[0]
	return nil
}

// The gPtr* types implement their encoders on the pointer receiver only.
type gPtrText struct{ S string }

func (t *gPtrText) MarshalText() ([]byte, error) { return []byte("T:" + t.S), nil }

type gPtrBinary struct{ B [2]byte }

func (b *gPtrBinary) MarshalBinary() ([]byte, error) { return b.B[:], nil }

type gPtrCustom struct{ N int }

func (c *gPtrCustom) EncodeMsgpack(enc *msgpack.Encoder) error {
	return enc.EncodeString(fmt.Sprintf("custom:%d", c.N))
}

type gPtrMarshaler struct{ N int }

func (m *gPtrMarshaler) MarshalMsgpack() ([]byte, error) {
	return msgpack.Marshal([]int{m.N, m.N})
}

type gPtrRecv struct {
	T gPtrText
	B gPtrBinary
	C gPtrCustom
	M gPtrMarshaler
}

type gBasic struct {
	A int
	B string
	C bool
}

type GEmb struct {
	E1 int
	E2 string
}

type gTags struct {
	Renamed int `msgpack:"r"`
	Skipped int `msgpack:"-"`
	Aliased int `msgpack:"al,alias:other"`
	Plain   int
}

type gOmit struct {
	I     int            `msgpack:",omitempty"`
	U     uint8          `msgpack:",omitempty"`
	F     float64        `msgpack:",omitempty"`
	B     bool           `msgpack:",omitempty"`
	S     string         `msgpack:",omitempty"`
	P     *int           `msgpack:",omitempty"`
	Sl    []int          `msgpack:",omitempty"`
	Arr   [2]int         `msgpack:",omitempty"`
	M     map[string]int `msgpack:",omitempty"`
	T     time.Time      `msgpack:",omitempty"`
	St    gBasic         `msgpack:",omitempty"`
	StAll GEmbOmit       `msgpack:",omitempty"`
	Iface any            `msgpack:",omitempty"`
	Bytes []byte         `msgpack:",omitempty"`
}

type GEmbOmit struct {
	X int `msgpack:",omitempty"`
}

// gOmitEmbedded embeds an unexported non-struct with omitempty.
type gOmitEmbedded struct {
	gMyInt `msgpack:",omitempty"`
	X      int
}

type gEmbedded struct {
	gBasic
	X int
}

type gEmbeddedPtr struct {
	*GEmb
	X int
}

type gNoInline struct {
	GEmb `msgpack:",noinline"`
	X    int
}

type gInline struct {
	Inner GEmb `msgpack:",inline"`
	X     int
}

// gInlinePtr and gInlineInt force the inlining of an embedded pointer
// and of an embedded non-struct.
type gInlinePtr struct {
	*GEmb `msgpack:",inline"`
	X     int
}

type gInlineInt struct {
	gMyInt `msgpack:",inline"`
	X      int
}

// GRec embeds a pointer to itself, GMutA and GMutB each other.
type GRec struct {
	*GRec
	A int
}

type GMutA struct {
	*GMutB
	A int
}

type GMutB struct {
	*GMutA
	B int
}

// gInternInt has an intern tag on a type that cannot be interned.
type gInternInt struct {
	N int `msgpack:",intern"`
}

// gShadow embeds a struct whose field is shadowed by the outer one,
// which disables automatic inlining.
type gShadow struct {
	GEmb
	E1 string
}

type gAsArray struct {
	_msgpack struct{} `msgpack:",as_array"`
	A        int
	B        string
}

type gStructOmit struct {
	_msgpack struct{} `msgpack:",omitempty"`
	A        int
	B        string
	C        []int
}

type gNested struct {
	P *gBasic
	S []gBasic
	M map[string]gBasic
	Q **int
}

type gUnexported struct {
	A int
	b int
}

type gJSON struct {
	A int    `json:"a"`
	B int    `json:"b,omitempty"`
	C string `json:"-"`
	D string
}

type gIface struct{ V any }

type gErr struct{ Err error }

type gTyped struct {
	I8   int8
	I16  int16
	I32  int32
	I64  int64
	U8   uint8
	U16  uint16
	U32  uint32
	U64  uint64
	I    int
	U    uint
	F32  float32
	F64  float64
	Dur  time.Duration
	Time time.Time
	TP   *time.Time
}

type gMAC [32]byte

// gByte is a named byte without methods.
type gByte byte

// Shapes of the kloset types stored in repositories.
type gChunk struct {
	Version    uint32  `msgpack:"version"`
	ContentMAC gMAC    `msgpack:"contentMAC"`
	Length     uint32  `msgpack:"length"`
	Entropy    float64 `msgpack:"entropy"`
	Flags      uint32  `msgpack:"flags"`
}

type gObject struct {
	Version     uint32   `msgpack:"version"`
	ContentMAC  gMAC     `msgpack:"contentMAC"`
	Chunks      []gChunk `msgpack:"chunks"`
	ContentType string   `msgpack:"content_type,omitempty"`
	Entropy     float64  `msgpack:"entropy,omitempty"`
	Flags       uint32   `msgpack:"flags"`
}

type gSource struct {
	Type       string `msgpack:"type"`
	Identifier gUUID  `msgpack:"identifier"`
}

type gHeader struct {
	Version    uint32        `msgpack:"version"`
	Identifier gMAC          `msgpack:"identifier"`
	Timestamp  time.Time     `msgpack:"timestamp"`
	Duration   time.Duration `msgpack:"duration"`
	Name       string        `msgpack:"name"`
	Replicas   uint32        `msgpack:"replicas"`
	Tags       []string      `msgpack:"tags"`
	Sources    []gSource     `msgpack:"sources"`
}

type gSummary struct {
	Files uint64 `msgpack:"files"`
	Size  int64  `msgpack:"size"`
}

type gEntry struct {
	Version            uint32    `msgpack:"version"`
	ParentPath         string    `msgpack:"parent_path"`
	Summary            *gSummary `msgpack:"summary"`
	SymlinkTarget      string    `msgpack:"symlink_target,omitempty"`
	Object             gMAC      `msgpack:"object,omitempty"`
	Resolved           *gObject  `msgpack:"-"`
	ContentType        string    `msgpack:"content_type,omitempty"`
	Entropy            float64   `msgpack:"entropy,omitempty"`
	Chunks             uint64    `msgpack:"chunks,omitempty"`
	SecurityDescriptor []byte    `msgpack:"security_descriptor,omitempty"`
	FileAttributes     uint32    `msgpack:"file_attributes,omitempty"`
	ExtendedAttributes []string  `msgpack:"extended_attributes,omitempty"`
	Tags               []string  `msgpack:"tags,omitempty"`
	MAC                gMAC      `msgpack:"-"`
}

var (
	signedBounds = []int64{
		0, 1, -1, 31, -32, -33, 127, -128, 128, -129, 255, 256,
		32767, -32768, 32768, -32769, 65535, 65536,
		math.MaxInt32, math.MinInt32, math.MaxInt32 + 1, math.MinInt32 - 1,
		math.MaxUint32, math.MaxUint32 + 1,
		math.MaxInt64, math.MinInt64,
	}
	unsignedBounds = []uint64{
		0, 1, 127, 128, 255, 256, 65535, 65536,
		math.MaxUint32, math.MaxUint32 + 1, math.MaxInt64, math.MaxInt64 + 1,
		math.MaxUint64,
	}
	lengths = []int{0, 1, 15, 16, 31, 32, 255, 256, 65535, 65536}
)

type encCase struct {
	name string
	v    any
	opts func(*msgpack.Encoder)
}

func intCases() []encCase {
	var cases []encCase
	for _, typ := range []reflect.Type{
		reflect.TypeOf(int(0)), reflect.TypeOf(int8(0)), reflect.TypeOf(int16(0)),
		reflect.TypeOf(int32(0)), reflect.TypeOf(int64(0)),
	} {
		for _, n := range signedBounds {
			v := reflect.New(typ).Elem()
			// int and uint stay within 32 bits, so that the
			// golden file is the same on every GOARCH.
			if v.OverflowInt(n) || (typ.Kind() == reflect.Int && int64(int32(n)) != n) {
				continue
			}
			v.SetInt(n)
			cases = append(cases, encCase{name: fmt.Sprintf("%s/%d", typ, n), v: v.Interface()})
		}
	}
	for _, typ := range []reflect.Type{
		reflect.TypeOf(uint(0)), reflect.TypeOf(uint8(0)), reflect.TypeOf(uint16(0)),
		reflect.TypeOf(uint32(0)), reflect.TypeOf(uint64(0)),
	} {
		for _, n := range unsignedBounds {
			v := reflect.New(typ).Elem()
			if v.OverflowUint(n) || (typ.Kind() == reflect.Uint && uint64(uint32(n)) != n) {
				continue
			}
			v.SetUint(n)
			cases = append(cases, encCase{name: fmt.Sprintf("%s/%d", typ, n), v: v.Interface()})
		}
	}
	compact := func(e *msgpack.Encoder) { e.UseCompactInts(true) }
	for _, n := range signedBounds {
		cases = append(cases, encCase{name: fmt.Sprintf("compact/int64/%d", n), v: n, opts: compact})
	}
	for _, n := range unsignedBounds {
		cases = append(cases, encCase{name: fmt.Sprintf("compact/uint64/%d", n), v: n, opts: compact})
	}
	return cases
}

func floatCases() []encCase {
	f64 := []float64{
		0, math.Copysign(0, -1), 1, -1, 1.5, 0.1, math.MaxFloat64, math.SmallestNonzeroFloat64,
		math.Inf(1), math.Inf(-1), math.NaN(), math.MaxInt64, 1 << 53,
	}
	var cases []encCase
	for _, f := range f64 {
		name := fmt.Sprintf("%g/%x", f, math.Float64bits(f))
		cases = append(cases,
			encCase{name: "float64/" + name, v: f},
			encCase{name: "float32/" + name, v: float32(f)},
			encCase{name: "compact/float64/" + name, v: f,
				opts: func(e *msgpack.Encoder) { e.UseCompactFloats(true) }},
			encCase{name: "compact/float32/" + name, v: float32(f),
				opts: func(e *msgpack.Encoder) { e.UseCompactFloats(true) }},
		)
	}
	return cases
}

func lengthCases() []encCase {
	var cases []encCase
	for _, n := range lengths {
		s := strings.Repeat("x", n)
		cases = append(cases,
			encCase{name: fmt.Sprintf("string/len%d", n), v: s},
			encCase{name: fmt.Sprintf("bytes/len%d", n), v: []byte(s)},
			encCase{name: fmt.Sprintf("int16s/len%d", n), v: make([]int16, n)},
			encCase{name: fmt.Sprintf("strings/len%d", n), v: make([]string, n)},
			encCase{name: fmt.Sprintf("anys/len%d", n), v: make([]any, n)},
		)
		m := make(map[string]bool, n)
		for i := 0; i < n; i++ {
			m[fmt.Sprintf("k%05d", i)] = i%2 == 0
		}
		cases = append(cases, encCase{name: fmt.Sprintf("sortedmap/len%d", n), v: m,
			opts: func(e *msgpack.Encoder) { e.SetSortMapKeys(true) }})
	}
	return cases
}

func timeCases() []encCase {
	times := []struct {
		name string
		t    time.Time
	}{
		{"zero", time.Time{}},
		{"epoch", time.Unix(0, 0)},
		{"ts32max", time.Unix(math.MaxUint32, 0)},
		{"ts64/nsec", time.Unix(1, 1)},
		{"ts64/2^32", time.Unix(math.MaxUint32+1, 0)},
		{"ts64/max", time.Unix(1<<34-1, 999999999)},
		{"ts96/2^34", time.Unix(1<<34, 0)},
		{"ts96/negative", time.Unix(-1, 0)},
		{"ts96/negative-nsec", time.Unix(-1, 500)},
		{"ts96/year1", time.Date(1, 1, 1, 0, 0, 0, 1, time.UTC)},
		{"zone", time.Date(2026, 12, 14, 12, 0, 0, 0, time.FixedZone("X", 3600))},
	}
	var cases []encCase
	for _, tc := range times {
		cases = append(cases, encCase{name: "time/" + tc.name, v: tc.t})
	}
	tm := time.Unix(1700000000, 0)
	return append(cases,
		encCase{name: "time/ptr", v: &tm},
		encCase{name: "time/nilptr", v: (*time.Time)(nil)},
		encCase{name: "duration", v: 1500 * time.Millisecond},
		encCase{name: "duration/negative", v: -time.Nanosecond},
	)
}

func miscCases() []encCase {
	five := 5
	pfive := &five
	sorted := func(e *msgpack.Encoder) { e.SetSortMapKeys(true) }
	mac := gMAC{1, 2, 3, 31: 0xff}
	id := gUUID{0xde, 0xad, 15: 0xef}
	ts := time.Unix(1765700000, 123456789)

	return []encCase{
		{name: "nil", v: nil},
		{name: "true", v: true},
		{name: "false", v: false},
		{name: "ptr/nil", v: (*int)(nil)},
		{name: "ptr/int", v: &five},
		{name: "ptr/ptr", v: &pfive},
		{name: "bytes/nil", v: []byte(nil)},
		{name: "bytes/empty", v: []byte{}},
		{name: "bytes/array4", v: [4]byte{1, 2, 3, 4}},
		{name: "bytes/array0", v: [0]byte{}},
		{name: "bytes/named-slice", v: []gByte{1, 2, 3}},
		{name: "bytes/named-array", v: [3]gByte{1, 2, 3}},
		{name: "ints/nil", v: []int(nil)},
		{name: "ints/empty", v: []int{}},
		{name: "ints/values", v: []int{1, -1, 300}},
		{name: "ints/array", v: [3]int{1, 2, 3}},
		{name: "strings/nil", v: []string(nil)},
		{name: "strings/values", v: []string{"a", "", "c"}},
		{name: "anys/values", v: []any{nil, true, 1, int8(-1), uint16(2), "s", 1.5, float32(2.5), []byte{1}, []any{}, map[string]any{"k": 1}}},
		{name: "map/nil", v: map[string]int(nil)},
		{name: "map/empty", v: map[string]int{}},
		{name: "map/string-int", v: map[string]int{"a": 1}},
		{name: "map/int-string", v: map[int]string{-1: "a"}},
		{name: "map/string-any", v: map[string]any{"k": []any{"v", nil}}},
		{name: "map/struct-value", v: map[string]gBasic{"k": {A: 1}}},
		{name: "map/sorted/string-string", v: map[string]string{"b": "2", "a": "1", "c": "3"}, opts: sorted},
		{name: "map/sorted/string-any", v: map[string]any{"b": 2, "a": map[string]any{"y": 1, "x": 2}}, opts: sorted},
		{name: "text", v: gText{S: "hello"}},
		{name: "text/ptr", v: &gText{S: "hello"}},
		{name: "binary/uuid", v: id},
		{name: "binary/uuid-ptr", v: &id},
		{name: "custom", v: gCustom{N: 7}},
		{name: "custom/ptr", v: &gCustom{N: 7}},
		{name: "marshaler", v: gMarshaler{N: 3}},
		{name: "marshaler/ptr", v: &gMarshaler{N: 3}},
		{name: "ptr-recv/text", v: gPtrText{S: "a"}},
		{name: "ptr-recv/text-ptr", v: &gPtrText{S: "a"}},
		{name: "ptr-recv/binary", v: gPtrBinary{B: [2]byte{1, 2}}},
		{name: "ptr-recv/binary-ptr", v: &gPtrBinary{B: [2]byte{1, 2}}},
		{name: "ptr-recv/custom", v: gPtrCustom{N: 7}},
		{name: "ptr-recv/custom-ptr", v: &gPtrCustom{N: 7}},
		{name: "ptr-recv/marshaler", v: gPtrMarshaler{N: 3}},
		{name: "ptr-recv/marshaler-ptr", v: &gPtrMarshaler{N: 3}},
		{name: "ptr-recv/struct", v: gPtrRecv{T: gPtrText{S: "a"}, C: gPtrCustom{N: 7}}},
		{name: "ptr-recv/struct-ptr", v: &gPtrRecv{T: gPtrText{S: "a"}, C: gPtrCustom{N: 7}}},
		{name: "ptr-recv/map-value", v: map[string]gPtrText{"k": {S: "a"}}},
		{name: "rawmessage", v: msgpack.RawMessage{0x93, 0x01, 0x02, 0x03}},
		{name: "rawmessage/nil", v: msgpack.RawMessage(nil)},
		{name: "error", v: errors.New("boom")},
		{name: "error/field", v: gErr{Err: errors.New("boom")}},
		{name: "error/field-nil", v: gErr{}},
		{name: "struct/basic", v: gBasic{A: 1, B: "b", C: true}},
		{name: "struct/basic-ptr", v: &gBasic{A: 1}},
		{name: "struct/basic-zero", v: gBasic{}},
		{name: "struct/tags", v: gTags{Renamed: 1, Skipped: 2, Aliased: 3, Plain: 4}},
		{name: "struct/omit-empty", v: gOmit{}},
		{name: "struct/omit-full", v: gOmit{I: 1, U: 2, F: 0.5, B: true, S: "s", P: &five, Sl: []int{1}, Arr: [2]int{1, 2},
			M: map[string]int{"k": 1}, T: time.Unix(1, 0), St: gBasic{A: 1}, StAll: GEmbOmit{X: 1}, Iface: 0, Bytes: []byte{}}},
		{name: "struct/omit-zero-values", v: gOmit{P: new(int), Sl: []int{}, M: map[string]int{}, Iface: ""}},
		{name: "struct/omit-embedded-unexported-zero", v: gOmitEmbedded{X: 1}},
		{name: "struct/omit-embedded-unexported", v: gOmitEmbedded{gMyInt: 3, X: 1}},
		{name: "struct/embedded", v: gEmbedded{gBasic: gBasic{A: 1, B: "b"}, X: 2}},
		{name: "struct/embedded-ptr", v: gEmbeddedPtr{GEmb: &GEmb{E1: 1, E2: "e"}, X: 2}},
		{name: "struct/embedded-ptr-nil", v: gEmbeddedPtr{X: 2}},
		{name: "struct/embedded-unexported-ptr", v: gEmbUnexportedPtr{gInner: &gInner{Y: 1}, B: 2}},
		{name: "struct/embedded-unexported-ptr-nil", v: gEmbUnexportedPtr{B: 2}},
		{name: "struct/embedded-unexported-int", v: gEmbUnexportedInt{gMyInt: 3, X: 1}},
		{name: "struct/noinline", v: gNoInline{GEmb: GEmb{E1: 1}, X: 2}},
		{name: "struct/inline", v: gInline{Inner: GEmb{E1: 1}, X: 2}},
		{name: "struct/inline-ptr", v: gInlinePtr{GEmb: &GEmb{E1: 1}, X: 2}},
		{name: "struct/inline-ptr-nil", v: gInlinePtr{X: 2}},
		{name: "struct/inline-int", v: gInlineInt{gMyInt: 3, X: 1}},
		{name: "struct/intern-int", v: gInternInt{N: 1}},
		{name: "struct/self-embedded", v: GRec{A: 1}},
		{name: "struct/self-embedded-nested", v: GRec{GRec: &GRec{A: 2}, A: 1}},
		{name: "struct/mutual-embedded", v: GMutA{GMutB: &GMutB{B: 2}, A: 1}},
		{name: "struct/shadow", v: gShadow{GEmb: GEmb{E1: 1, E2: "e"}, E1: "outer"}},
		{name: "struct/as-array", v: gAsArray{A: 1, B: "b"}},
		{name: "struct/omit-struct-tag", v: gStructOmit{B: "b"}},
		{name: "struct/nested", v: gNested{P: &gBasic{A: 1}, S: []gBasic{{B: "x"}}, M: map[string]gBasic{"k": {C: true}}, Q: &pfive}},
		{name: "struct/nested-nil", v: gNested{}},
		{name: "struct/unexported", v: gUnexported{A: 1, b: 2}},
		{name: "struct/uintptr", v: gUintptr{P: 300}},
		{name: "struct/iface", v: gIface{V: gBasic{A: 1}}},
		{name: "struct/iface-nil", v: gIface{}},
		{name: "struct/iface-ptr", v: gIface{V: &five}},
		{name: "struct/typed-zero", v: gTyped{}},
		{name: "struct/typed", v: gTyped{I8: -1, I16: -300, I32: 70000, I64: -1, U8: 200, U16: 60000, U32: 1 << 31, U64: 1 << 63,
			I: -5, U: 5, F32: 1.5, F64: -2.5, Dur: time.Second, Time: ts, TP: &ts}},
		{name: "opt/compact-ints/typed", v: gTyped{I64: 1, U64: 2, I8: 3}, opts: func(e *msgpack.Encoder) { e.UseCompactInts(true) }},
		{name: "opt/array-structs/basic", v: gBasic{A: 1, B: "b"}, opts: func(e *msgpack.Encoder) { e.UseArrayEncodedStructs(true) }},
		{name: "opt/array-structs/nested", v: gNested{S: []gBasic{{A: 1}}}, opts: func(e *msgpack.Encoder) { e.UseArrayEncodedStructs(true) }},
		{name: "opt/omit-empty/basic", v: gBasic{B: "b"}, opts: func(e *msgpack.Encoder) { e.SetOmitEmpty(true) }},
		{name: "opt/omit-empty/embedded-unexported", v: gEmbUnexportedInt{X: 1}, opts: func(e *msgpack.Encoder) { e.SetOmitEmpty(true) }},
		{name: "opt/json-tag", v: gJSON{A: 1, C: "c", D: "d"}, opts: func(e *msgpack.Encoder) { e.SetCustomStructTag("json") }},
		{name: "opt/json-tag/msgpack-default", v: gJSON{A: 1, C: "c", D: "d"}},
		{name: "kloset/chunk", v: gChunk{Version: 0x10000, ContentMAC: mac, Length: 65536, Entropy: 7.5, Flags: 0}},
		{name: "kloset/object", v: gObject{Version: 0x10000, ContentMAC: mac, Chunks: []gChunk{{ContentMAC: mac, Length: 1}}, ContentType: "text/plain", Flags: 1}},
		{name: "kloset/object-empty", v: gObject{}},
		{name: "kloset/header", v: gHeader{Version: 0x10000, Identifier: mac, Timestamp: ts, Duration: 90 * time.Second,
			Name: "snap", Replicas: 1, Tags: []string{"a"}, Sources: []gSource{{Type: "fs", Identifier: id}}}},
		{name: "kloset/header-empty", v: gHeader{}},
		{name: "kloset/entry-dir", v: gEntry{Version: 1, ParentPath: "/a", Summary: &gSummary{Files: 3, Size: -1}, MAC: mac}},
		{name: "kloset/entry-file", v: gEntry{Version: 1, ParentPath: "/a", Object: mac, ContentType: "text/plain", Entropy: 4.2,
			Chunks: 2, SecurityDescriptor: []byte{1}, FileAttributes: 32, ExtendedAttributes: []string{"user.x"}, Tags: []string{"t"},
			Resolved: &gObject{Flags: 1}}},
	}
}

func TestGoldenEncode(t *testing.T) {
	g := newGolden("encode")
	var cases []encCase
	cases = append(cases, intCases()...)
	cases = append(cases, floatCases()...)
	cases = append(cases, lengthCases()...)
	cases = append(cases, timeCases()...)
	cases = append(cases, miscCases()...)

	for _, c := range cases {
		g.add(t, c.name, showResult(func() (string, error) {
			if c.opts == nil {
				b, err := msgpack.Marshal(c.v)
				return showBytes(b), err
			}
			var buf bytes.Buffer
			enc := msgpack.NewEncoder(&buf)
			c.opts(enc)
			err := enc.Encode(c.v)
			return showBytes(buf.Bytes()), err
		}))
	}
	g.check(t)
}
