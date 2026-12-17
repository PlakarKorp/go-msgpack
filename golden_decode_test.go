package msgpack_test

import (
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/go-msgpack"
	"github.com/stretchr/testify/require"
)

type gDec struct {
	A int
	B any
}

type gTimeField struct{ T time.Time }

type gInner struct{ Y int }

type gEmbUnexportedPtr struct {
	*gInner
	B int
}

type gMyInt int

type gEmbUnexportedInt struct {
	gMyInt
	X int
}

type gEmbUnexportedIntPtr struct {
	*gMyInt
	X int
}

type gUintptr struct{ P uintptr }

type gStringer struct{ V fmt.Stringer }

type gInternStringer struct {
	V fmt.Stringer `msgpack:",intern"`
}

// The gValue* types decode on a value receiver.
type gValueMap map[string]int

func (gValueMap) DecodeMsgpack(d *msgpack.Decoder) error { return d.Skip() }

type gValueSlice []int

func (gValueSlice) DecodeMsgpack(d *msgpack.Decoder) error { return d.Skip() }

type gDecoderIface struct{ D msgpack.CustomDecoder }

// gValCustom decodes with a value receiver: its kind is not nilable.
type gValCustom struct{ N int }

func (gValCustom) DecodeMsgpack(*msgpack.Decoder) error { return nil }

type target struct {
	name string
	new  func() any
}

func targetOf[T any](name string) target {
	return target{name: name, new: func() any { return new(T) }}
}

// prefilled targets show how decoding merges into existing values.
// fill builds a fresh value for every case.
func prefilled[T any](name string, fill func() T) target {
	return target{name: name, new: func() any { p := new(T); *p = fill(); return p }}
}

type decInput struct {
	name string
	hex  string
}

var (
	scalarInputs = []decInput{
		{"nil", "c0"},
		{"true", "c3"},
		{"false", "c2"},
		{"fixint/5", "05"},
		{"negfixint/-1", "ff"},
		{"negfixint/-32", "e0"},
		{"uint8/200", "ccc8"},
		{"uint16/65535", "cdffff"},
		{"uint32/max", "ceffffffff"},
		{"uint64/2^63", "cf8000000000000000"},
		{"uint64/max", "cfffffffffffffffff"},
		{"int8/-128", "d080"},
		{"int16/-32768", "d18000"},
		{"int32/min", "d280000000"},
		{"int64/min", "d38000000000000000"},
		{"int64/1", "d30000000000000001"},
		{"float32/1.5", "ca3fc00000"},
		{"float64/1.5", "cb3ff8000000000000"},
		{"float64/2", "cb4000000000000000"},
		{"float64/1e300", "cb7e37e43c8800759c"},
		{"float64/nan", "cb7ff8000000000001"},
		{"fixstr/abc", "a3616263"},
		{"str8/abc", "d903616263"},
		{"str/empty", "a0"},
		{"bin8/abc", "c403616263"},
		{"bin8/empty", "c400"},
	}
	scalarTargets = []target{
		targetOf[any]("any"),
		targetOf[bool]("bool"),
		targetOf[int32]("int32"),
		targetOf[int8]("int8"),
		targetOf[int64]("int64"),
		targetOf[uint8]("uint8"),
		targetOf[uint64]("uint64"),
		targetOf[float32]("float32"),
		targetOf[float64]("float64"),
		targetOf[string]("string"),
		targetOf[[]byte]("bytes"),
		targetOf[time.Duration]("duration"),
		targetOf[*int64]("ptr-int64"),
	}

	containerInputs = []decInput{
		{"nil", "c0"},
		{"array/empty", "90"},
		{"array/1-2-3", "93010203"},
		{"array16/1-2", "dc00020102"},
		{"array/nil-1", "92c001"},
		{"array/strings", "92a161a162"},
		{"array/nested", "92910191 02"},
		{"map/empty", "80"},
		{"map/a1", "81a16101"},
		{"map/a1-b2", "82a16101a16202"},
		{"map/a-nil", "81a161c0"},
		{"map/int-key", "810102"},
		{"map/bin-key", "81c4016101"},
		{"map/dup-key", "82a16101a16102"},
		{"map/nested", "81a16181a16201"},
		{"map/A1-Bx", "82a14101a142a178"},
		{"map/unknown-field", "82a15a920102a14101"},
		{"map/A-str", "81a141a178"},
		{"array/as-struct", "9201a178"},
		{"str", "a161"},
	}
	containerTargets = []target{
		targetOf[any]("any"),
		targetOf[[]int]("ints"),
		targetOf[[2]int]("array2"),
		targetOf[[3]int]("array3"),
		targetOf[[4]int]("array4"),
		targetOf[[]string]("strings"),
		targetOf[[]any]("anys"),
		targetOf[[3]byte]("bytes3"),
		targetOf[map[string]int]("map-string-int"),
		targetOf[map[string]any]("map-string-any"),
		targetOf[map[int]int]("map-int-int"),
		targetOf[map[any]any]("map-any-any"),
		targetOf[gDec]("struct"),
		targetOf[*gDec]("struct-ptr"),
		prefilled("prefilled-ints", func() []int { return []int{7, 8, 9} }),
		prefilled("prefilled-array2", func() [2]int { return [2]int{7, 8} }),
		prefilled("prefilled-map", func() map[string]int { return map[string]int{"z": 9} }),
		prefilled("prefilled-struct", func() gDec { return gDec{A: 5, B: "x"} }),
		prefilled("prefilled-iface-int", func() gIface { return gIface{V: 5} }),
		prefilled("prefilled-iface-ptr", func() gIface { return gIface{V: new(int)} }),
	}

	timeInputs = []decInput{
		{"nil", "c0"},
		{"ts32/1", "d6ff00000001"},
		{"ts64/1s1ns", "d7ff0000000400000001"},
		{"ts64/nsec-overflow", "d7fffffffffc00000000"},
		{"ts96/-1", "c70cff00000000ffffffffffffffff"},
		{"ts96/short", "c708ff0000000000000001"},
		{"ext/unknown-fixext1", "d40501"},
		{"ext/unknown-ext8", "c702050102"},
		{"ext/before-map", "c70105 81a16101"},
		{"map/T-nil", "81a154c0"},
		{"map/T-ts32", "81a154d6ff00000001"},
		{"int", "01"},
	}
	timeTargets = []target{
		targetOf[any]("any"),
		targetOf[time.Time]("time"),
		targetOf[*time.Time]("time-ptr"),
		targetOf[int64]("int64"),
		targetOf[gTimeField]("struct-time"),
		targetOf[map[string]int]("map-string-int"),
	}

	malformedInputs = []decInput{
		{"empty", ""},
		{"invalid-code", "c1"},
		{"trailing", "0102"},
		{"str/truncated", "a561"},
		{"str16/overclaim", "daffff61"},
		{"bin8/truncated", "c40a01"},
		{"bin16/overclaim", "c5ffff01"},
		{"array/truncated", "9301"},
		{"array16/overclaim", "dcffff01"},
		{"array16/short-header", "dc00"},
		{"map/truncated", "82a16101"},
		{"map16/overclaim", "deffffa16101"},
		{"map16/short-header", "de00"},
		{"int16/truncated", "d100"},
		{"float64/truncated", "cb00"},
		{"ext8/truncated", "c70a0501"},
		{"nested/depth100", strings.Repeat("91", 100) + "01"},
	}
	malformedTargets = []target{
		targetOf[any]("any"),
		targetOf[int32]("int32"),
		targetOf[string]("string"),
		targetOf[[]byte]("bytes"),
		targetOf[[]int]("ints"),
		targetOf[map[string]int]("map-string-int"),
		targetOf[gDec]("struct"),
		targetOf[msgpack.RawMessage]("raw"),
	}
)

// typeInputs exercise custom codecs and struct features one target at
// a time.
var typeInputs = []struct {
	name   string
	hex    string
	target target
}{
	{"text/bin", "c407543a68656c6c6f", targetOf[gText]("")},
	{"text/str", "a7543a68656c6c6f", targetOf[gText]("")},
	{"uuid/bin16", "c410dead00000000000000000000000000ef", targetOf[gUUID]("")},
	{"uuid/bin3", "c403010203", targetOf[gUUID]("")},
	{"uuid/nil", "c0", targetOf[gUUID]("")},
	{"uuid/str16", "d91030313233343536373839616263646566", targetOf[gUUID]("")},
	{"custom/str", "a8637573746f6d3a37", targetOf[gCustom]("")},
	{"custom/ptr", "a8637573746f6d3a37", targetOf[*gCustom]("")},
	{"custom/nil", "c0", targetOf[gCustom]("")},
	{"marshaler/array", "920303", targetOf[gMarshaler]("")},
	{"marshaler/nil", "c0", targetOf[gMarshaler]("")},
	{"raw/array", "93010203", targetOf[msgpack.RawMessage]("")},
	{"raw/nil", "c0", targetOf[msgpack.RawMessage]("")},
	{"tags/renamed", "83a17201a56f7468657202a5506c61696e03", targetOf[gTags]("")},
	{"tags/skipped", "81a7536b697070656401", targetOf[gTags]("")},
	{"embedded/flat", "84a14101a142a162a143c3a15802", targetOf[gEmbedded]("")},
	{"embedded-ptr/flat", "83a2453101a24532a165a15802", targetOf[gEmbeddedPtr]("")},
	{"embedded-ptr/nils", "83a24531c0a24532c0a15802", targetOf[gEmbeddedPtr]("")},
	{"noinline/nested", "82a447456d6282a2453101a24532a0a15802", targetOf[gNoInline]("")},
	{"inline-ptr", "83a2453101a24532a0a15802", targetOf[gInlinePtr]("")},
	{"inline-int", "82a6674d79496e7403a15801", targetOf[gInlineInt]("")},
	{"self-embedded", "82a447526563c0a14101", targetOf[GRec]("")},
	{"self-embedded/nested", "82a44752656382a447526563c0a14102a14101", targetOf[GRec]("")},
	{"mutual-embedded", "83a5474d757441c0a14202a14101", targetOf[GMutA]("")},
	{"intern-int", "81a14e01", targetOf[gInternInt]("")},
	{"as-array/array", "9201a162", targetOf[gAsArray]("")},
	{"as-array/map", "82a14101a142a162", targetOf[gAsArray]("")},
	{"as-array/short", "9101", targetOf[gAsArray]("")},
	{"unexported/b", "82a14101a16202", targetOf[gUnexported]("")},
	{"embedded-unexported-ptr", "81a15901", targetOf[gEmbUnexportedPtr]("")},
	{"embedded-unexported-ptr/encoded-nil", "82a159c0a14202", targetOf[gEmbUnexportedPtr]("")},
	{"embedded-unexported-ptr/by-name", "81a667496e6e657281a15901", targetOf[gEmbUnexportedPtr]("")},
	{"embedded-unexported-ptr/prefilled", "82a15901a14202", prefilled("", func() gEmbUnexportedPtr { return gEmbUnexportedPtr{gInner: &gInner{}} })},
	{"embedded-unexported-int", "81a6674d79496e7403", targetOf[gEmbUnexportedInt]("")},
	{"embedded-unexported-int/encoded", "82a6674d79496e7403a15801", targetOf[gEmbUnexportedInt]("")},
	{"embedded-unexported-int/ptr", "82a6674d79496e7403a15801", targetOf[gEmbUnexportedIntPtr]("")},
	{"embedded/by-name", "81a667426173696381a14101", targetOf[gEmbedded]("")},
	{"embedded/by-name-nil", "81a6674261736963c0", prefilled("", func() gEmbedded { return gEmbedded{gBasic: gBasic{A: 1}, X: 2} })},
	{"embedded/by-name-empty-array", "81a667426173696390", targetOf[gEmbedded]("")},
	{"uintptr", "81a15001", targetOf[gUintptr]("")},
	{"named-bytes/slice", "c403010203", targetOf[[]gByte]("")},
	{"named-bytes/array", "c403010203", targetOf[[3]gByte]("")},
	{"typed/overflow", "82a24938cd012ca3553634ff", targetOf[gTyped]("")},
	{"iface/nil-over-int", "c0", prefilled("", func() any { return 5 })},
	{"iface/nil-over-ptr", "c0", prefilled("", func() any { return new(int) })},
	{"iface/field-nil-over-int", "81a156c0", prefilled("", func() gIface { return gIface{V: 5} })},
	{"iface/field-nil-over-ptr", "81a156c0", prefilled("", func() gIface { return gIface{V: new(int)} })},
	{"iface/field-int-over-int", "81a15607", prefilled("", func() gIface { return gIface{V: 5} })},
	{"iface/field-int-over-nil-ptr", "81a15607", prefilled("", func() gIface { return gIface{V: (*int)(nil)} })},
	{"iface/field-int-over-ptr", "81a15607", prefilled("", func() gIface { return gIface{V: new(int)} })},
	{"iface/field-map-over-map", "81a15681a16101", prefilled("", func() gIface { return gIface{V: map[string]any{"z": 9}} })},
	{"iface/field-time-over-time", "81a156d6ff00000001", prefilled("", func() gIface { return gIface{V: time.Time{}} })},
	{"iface/stringer-from-str", "81a156a178", targetOf[gStringer]("")},
	{"iface/error-from-int", "81a345727201", targetOf[gErr]("")},
	{"iface/error-from-str", "81a3457272a3626f6f", targetOf[gErr]("")},
	{"intern/stringer-from-str", "81a156a178", targetOf[gInternStringer]("")},
	{"custom/value-receiver-nil", "c0", prefilled("", func() gValCustom { return gValCustom{N: 1} })},
	{"time/slice-elem-nil", "91c0", targetOf[[]time.Time]("")},
	{"time/map-key-nil", "81c001", targetOf[map[time.Time]int]("")},
	{"map/array-key", "81910101", targetOf[map[any]any]("")},
	{"map/map-key", "8181a1610101", targetOf[map[any]any]("")},
	{"value-recv/map", "81a16101", targetOf[gValueMap]("")},
	{"value-recv/slice", "9101", targetOf[gValueSlice]("")},
	{"decoder-iface/nil", "81a14401", targetOf[gDecoderIface]("")},
	{"decoder-iface/set", "81a144a8637573746f6d3a37", prefilled("", func() gDecoderIface { return gDecoderIface{D: &gCustom{}} })},
}

func decodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	require.NoError(t, err)
	return b
}

func showDecode(b []byte, tg target) string {
	return showResult(func() (string, error) {
		p := tg.new()
		err := msgpack.Unmarshal(b, p)
		return dump(reflect.ValueOf(p).Elem()), err
	})
}

func TestGoldenDecode(t *testing.T) {
	g := newGolden("decode")
	matrix := []struct {
		group   string
		inputs  []decInput
		targets []target
	}{
		{"scalar", scalarInputs, scalarTargets},
		{"container", containerInputs, containerTargets},
		{"time", timeInputs, timeTargets},
		{"malformed", malformedInputs, malformedTargets},
	}
	for _, m := range matrix {
		for _, in := range m.inputs {
			b := decodeHex(t, in.hex)
			for _, tg := range m.targets {
				g.add(t, m.group+"/"+in.name+"/"+tg.name, hex.EncodeToString(b)+" => "+showDecode(b, tg))
			}
		}
	}
	for _, in := range typeInputs {
		b := decodeHex(t, in.hex)
		g.add(t, "type/"+in.name, hex.EncodeToString(b)+" => "+showDecode(b, in.target))
	}
	g.check(t)
}
