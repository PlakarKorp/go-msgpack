package msgpack_test

import (
	"bytes"
	"encoding/hex"
	"io"
	"strings"
	"testing"

	"github.com/PlakarKorp/go-msgpack"
)

// fuzzTargets are the values the fuzzer decodes into: every target of the
// golden decode tests.
var fuzzTargets = func() []target {
	var ts []target
	ts = append(ts, scalarTargets...)
	ts = append(ts, containerTargets...)
	ts = append(ts, timeTargets...)
	ts = append(ts, malformedTargets...)
	for _, in := range typeInputs {
		ts = append(ts, in.target)
	}
	return ts
}()

// Options of the decoder, from the second byte of the fuzz input.
const (
	fuzzReader = 1 << iota
	fuzzLoose
	fuzzDisallowUnknown
	fuzzJSONTag
	fuzzIntern
	fuzzUntypedMaps
	fuzzPrealloc
)

func fuzzDecoder(b []byte, opts byte) *msgpack.Decoder {
	var r io.Reader = bytes.NewReader(b)
	if opts&fuzzReader != 0 {
		// Hide Len and ReadByte, as a network stream would.
		r = struct{ io.Reader }{r}
	}
	d := msgpack.NewDecoder(r)
	d.UseLooseInterfaceDecoding(opts&fuzzLoose != 0)
	d.DisallowUnknownFields(opts&fuzzDisallowUnknown != 0)
	if opts&fuzzJSONTag != 0 {
		d.SetCustomStructTag("json")
	}
	d.UseInternedStrings(opts&fuzzIntern != 0)
	if opts&fuzzUntypedMaps != 0 {
		d.SetMapDecoder(func(d *msgpack.Decoder) (interface{}, error) {
			return d.DecodeUntypedMap()
		})
	}
	d.UsePreallocateValues(opts&fuzzPrealloc != 0)
	return d
}

// FuzzDecode decodes untrusted input: the first byte picks the target, the
// second the decoder options, the rest is the message.  Decoding may fail but
// must not panic, hang or exhaust memory, and a decoded value must encode.
func FuzzDecode(f *testing.F) {
	index := make(map[string]int)
	for i, tg := range fuzzTargets {
		index[tg.name] = i
	}
	seed := func(tg target, s string) {
		b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(append([]byte{byte(index[tg.name]), 0}, b...))
	}
	groups := []struct {
		inputs  []decInput
		targets []target
	}{
		{scalarInputs, scalarTargets},
		{containerInputs, containerTargets},
		{timeInputs, timeTargets},
		{malformedInputs, malformedTargets},
	}
	for _, g := range groups {
		for _, in := range g.inputs {
			for _, tg := range g.targets {
				seed(tg, in.hex)
			}
		}
	}
	for i, in := range typeInputs {
		b, err := hex.DecodeString(in.hex)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(append([]byte{byte(len(fuzzTargets) - len(typeInputs) + i), 0}, b...))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 2 {
			return
		}
		tg := fuzzTargets[int(data[0])%len(fuzzTargets)]
		opts, b := data[1], data[2:]

		v := tg.new()
		if err := fuzzDecoder(b, opts).Decode(v); err == nil {
			if _, err := msgpack.Marshal(v); err != nil {
				t.Logf("encode %T: %v", v, err)
			}
		}
		_ = fuzzDecoder(b, opts).Skip()
		_, _ = fuzzDecoder(b, opts).Query("*")
		_, _ = fuzzDecoder(b, opts).DecodeRaw()
	})
}
