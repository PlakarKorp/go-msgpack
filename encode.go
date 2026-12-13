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

package msgpack

import (
	"encoding/binary"
	"io"
	"math"
	"reflect"
	"sync"
	"time"
)

// DefaultMaxDepth bounds the nesting of encoded and decoded values. It is
// what keeps a cyclic value or a hostile input from exhausting the stack.
const DefaultMaxDepth = 10000

const (
	flagSortKeys uint8 = 1 << iota
	flagOmitEmpty
	flagArrayStructs
	flagCompactInts
	flagCompactFloats
)

// Encoder writes MessagePack values to an io.Writer.
//
// Each top-level value is built in memory and written with a single Write
// call, so nothing reaches the writer when encoding fails. An Encoder is
// not safe for concurrent use.
type Encoder struct {
	w        io.Writer
	buf      []byte
	nest     int
	depth    int
	maxDepth int
	flags    uint8
	tag      string
	// err is the first error of the value being encoded, from a helper
	// that has no error result: only lengths beyond the format's 4GiB
	// limit get there.
	err error
}

// NewEncoder returns an Encoder writing to w, or discarding its output
// when w is nil. Map keys are sorted by default so that equal values always
// encode to equal bytes.
func NewEncoder(w io.Writer) *Encoder {
	e := &Encoder{}
	e.Reset(w)
	return e
}

// Reset discards any state and options, making e write to w.
func (e *Encoder) Reset(w io.Writer) {
	e.w = w
	e.buf = e.buf[:0]
	e.nest = 0
	e.depth = 0
	e.maxDepth = DefaultMaxDepth
	e.flags = flagSortKeys
	e.tag = ""
	e.err = nil
}

// Writer returns the writer e writes to.
func (e *Encoder) Writer() io.Writer {
	return e.w
}

func (e *Encoder) setFlag(f uint8, on bool) {
	if on {
		e.flags |= f
	} else {
		e.flags &^= f
	}
}

// SetSortMapKeys controls whether map entries are written in key order.
// It is on by default; turning it off is faster but makes the output of
// maps with more than one entry vary between runs.
func (e *Encoder) SetSortMapKeys(on bool) *Encoder {
	e.setFlag(flagSortKeys, on)
	return e
}

// SetOmitEmpty makes every struct field behave as if tagged omitempty.
func (e *Encoder) SetOmitEmpty(on bool) {
	e.setFlag(flagOmitEmpty, on)
}

// UseArrayEncodedStructs encodes structs as arrays of their field values
// instead of maps keyed by field name.
func (e *Encoder) UseArrayEncodedStructs(on bool) {
	e.setFlag(flagArrayStructs, on)
}

// UseCompactInts encodes every integer in its smallest format. By default
// only int and uint are; sized types use their own width.
func (e *Encoder) UseCompactInts(on bool) {
	e.setFlag(flagCompactInts, on)
}

// UseCompactFloats encodes floats holding an integral value as integers.
func (e *Encoder) UseCompactFloats(on bool) {
	e.setFlag(flagCompactFloats, on)
}

// SetCustomStructTag names a struct tag read when a field has no msgpack
// tag, "json" for instance.
func (e *Encoder) SetCustomStructTag(tag string) {
	e.tag = tag
}

// SetMaxDepth sets the nesting limit. A value below one restores
// DefaultMaxDepth.
func (e *Encoder) SetMaxDepth(n int) {
	if n < 1 {
		n = DefaultMaxDepth
	}
	e.maxDepth = n
}

var encoderPool = sync.Pool{New: func() any { return NewEncoder(nil) }}

// Marshal returns the MessagePack encoding of v.
func Marshal(v any) ([]byte, error) {
	e := encoderPool.Get().(*Encoder)
	e.Reset(nil)
	err := e.encodeTop(v)
	var out []byte
	if err == nil {
		out = make([]byte, len(e.buf))
		copy(out, e.buf)
	}
	// do not let one huge value pin memory in the pool
	if cap(e.buf) > 1<<20 {
		e.buf = nil
	}
	encoderPool.Put(e)
	return out, err
}

// Append appends the encoding of v to b with default options.
func Append(b []byte, v any) ([]byte, error) {
	e := &Encoder{buf: b, maxDepth: DefaultMaxDepth, flags: flagSortKeys}
	if err := e.encodeTop(v); err != nil {
		return b, err
	}
	return e.buf, nil
}

// encodeTop encodes v and returns the first error, sticky or not.
func (e *Encoder) encodeTop(v any) error {
	err := e.encode(v)
	if err == nil {
		err = e.err
	}
	e.err = nil
	return err
}

// done ends a public call. Within a value being encoded, by a
// CustomEncoder for instance, it only reports the error; at the top level
// it writes the value out, or drops it on failure.
func (e *Encoder) done(start int, err error) error {
	if err == nil {
		err = e.err
	}
	if e.nest > 0 {
		return err
	}
	e.err = nil
	e.depth = 0
	if err == nil && e.w != nil {
		// from start: user code that panicked may have left the
		// beginning of an earlier value before it
		_, err = e.w.Write(e.buf[start:])
	}
	e.buf = e.buf[:0]
	return err
}

// Encode writes the encoding of v.
func (e *Encoder) Encode(v any) error {
	start := len(e.buf)
	return e.done(start, e.encode(v))
}

// EncodeMulti encodes each value in turn.
func (e *Encoder) EncodeMulti(v ...any) error {
	for _, vv := range v {
		if err := e.Encode(vv); err != nil {
			return err
		}
	}
	return nil
}

// EncodeValue writes the encoding of v.
func (e *Encoder) EncodeValue(v reflect.Value) error {
	start := len(e.buf)
	var err error
	if !v.IsValid() {
		e.appendNil()
	} else {
		err = e.encodeValue(v)
	}
	return e.done(start, err)
}

func (e *Encoder) encode(v any) error {
	switch v := v.(type) {
	case nil:
		e.appendNil()
	case string:
		e.appendString(v)
	case []byte:
		e.appendBytes(v)
	case bool:
		e.appendBool(v)
	case int:
		e.appendInt(int64(v))
	case int64:
		e.appendInt64Cond(v)
	case uint:
		e.appendUint(uint64(v))
	case uint64:
		e.appendUint64Cond(v)
	case float64:
		e.appendFloat64(v)
	case time.Time:
		e.appendTime(v)
	default:
		return e.encodeValue(reflect.ValueOf(v))
	}
	return nil
}

func (e *Encoder) encodeValue(v reflect.Value) error {
	return encoderOf(v.Type(), e.tag)(e, v)
}

// enter and leave bound the nesting of the value being encoded.
func (e *Encoder) enter() error {
	e.depth++
	if e.depth > e.maxDepth {
		e.depth--
		return ErrMaxDepth
	}
	return nil
}

func (e *Encoder) leave() {
	e.depth--
}

// EncodeNil writes nil.
func (e *Encoder) EncodeNil() error {
	start := len(e.buf)
	e.appendNil()
	return e.done(start, nil)
}

// EncodeBool writes a boolean.
func (e *Encoder) EncodeBool(v bool) error {
	start := len(e.buf)
	e.appendBool(v)
	return e.done(start, nil)
}

// EncodeInt writes n in its smallest format.
func (e *Encoder) EncodeInt(n int64) error {
	start := len(e.buf)
	e.appendInt(n)
	return e.done(start, nil)
}

// EncodeUint writes n in its smallest format.
func (e *Encoder) EncodeUint(n uint64) error {
	start := len(e.buf)
	e.appendUint(n)
	return e.done(start, nil)
}

// EncodeInt8 writes n as an int8.
func (e *Encoder) EncodeInt8(n int8) error {
	start := len(e.buf)
	e.buf = append(e.buf, CodeInt8, byte(n))
	return e.done(start, nil)
}

// EncodeInt16 writes n as an int16.
func (e *Encoder) EncodeInt16(n int16) error {
	start := len(e.buf)
	e.append2(CodeInt16, uint16(n))
	return e.done(start, nil)
}

// EncodeInt32 writes n as an int32.
func (e *Encoder) EncodeInt32(n int32) error {
	start := len(e.buf)
	e.append4(CodeInt32, uint32(n))
	return e.done(start, nil)
}

// EncodeInt64 writes n as an int64.
func (e *Encoder) EncodeInt64(n int64) error {
	start := len(e.buf)
	e.append8(CodeInt64, uint64(n))
	return e.done(start, nil)
}

// EncodeUint8 writes n as a uint8.
func (e *Encoder) EncodeUint8(n uint8) error {
	start := len(e.buf)
	e.buf = append(e.buf, CodeUint8, n)
	return e.done(start, nil)
}

// EncodeUint16 writes n as a uint16.
func (e *Encoder) EncodeUint16(n uint16) error {
	start := len(e.buf)
	e.append2(CodeUint16, n)
	return e.done(start, nil)
}

// EncodeUint32 writes n as a uint32.
func (e *Encoder) EncodeUint32(n uint32) error {
	start := len(e.buf)
	e.append4(CodeUint32, n)
	return e.done(start, nil)
}

// EncodeUint64 writes n as a uint64.
func (e *Encoder) EncodeUint64(n uint64) error {
	start := len(e.buf)
	e.append8(CodeUint64, n)
	return e.done(start, nil)
}

// EncodeFloat32 writes a float32.
func (e *Encoder) EncodeFloat32(n float32) error {
	start := len(e.buf)
	e.appendFloat32(n)
	return e.done(start, nil)
}

// EncodeFloat64 writes a float64.
func (e *Encoder) EncodeFloat64(n float64) error {
	start := len(e.buf)
	e.appendFloat64(n)
	return e.done(start, nil)
}

// EncodeDuration writes d as an int64.
func (e *Encoder) EncodeDuration(d time.Duration) error {
	start := len(e.buf)
	e.appendInt64Cond(int64(d))
	return e.done(start, nil)
}

// EncodeString writes a str.
func (e *Encoder) EncodeString(s string) error {
	start := len(e.buf)
	e.appendString(s)
	return e.done(start, nil)
}

// EncodeBytes writes a bin, or nil for a nil slice.
func (e *Encoder) EncodeBytes(b []byte) error {
	start := len(e.buf)
	e.appendBytes(b)
	return e.done(start, nil)
}

// EncodeBytesLen writes the header of a bin of l bytes; the caller writes
// the bytes with WriteRaw.
func (e *Encoder) EncodeBytesLen(l int) error {
	start := len(e.buf)
	e.appendBinHeader(l)
	return e.done(start, nil)
}

// EncodeStringLen writes the header of a str of l bytes.
func (e *Encoder) EncodeStringLen(l int) error {
	start := len(e.buf)
	e.appendStrHeader(l)
	return e.done(start, nil)
}

// EncodeArrayLen writes the header of an array of l elements, which the
// caller encodes next.
func (e *Encoder) EncodeArrayLen(l int) error {
	start := len(e.buf)
	e.appendArrayHeader(l)
	return e.done(start, nil)
}

// EncodeMapLen writes the header of a map of l entries, whose keys and
// values the caller encodes next.
func (e *Encoder) EncodeMapLen(l int) error {
	start := len(e.buf)
	e.appendMapHeader(l)
	return e.done(start, nil)
}

// EncodeExtHeader writes the header of an extension of type typ and l
// bytes of payload.
func (e *Encoder) EncodeExtHeader(typ int8, l int) error {
	start := len(e.buf)
	e.appendExtHeader(typ, l)
	return e.done(start, nil)
}

// EncodeExt writes an extension value.
func (e *Encoder) EncodeExt(typ int8, data []byte) error {
	start := len(e.buf)
	e.appendExtHeader(typ, len(data))
	e.buf = append(e.buf, data...)
	return e.done(start, nil)
}

// EncodeTime writes t as a timestamp extension.
func (e *Encoder) EncodeTime(t time.Time) error {
	start := len(e.buf)
	e.appendTime(t)
	return e.done(start, nil)
}

// WriteRaw writes b as is. It is the caller's job to make it valid
// MessagePack, the payload of a header written before for instance.
func (e *Encoder) WriteRaw(b []byte) error {
	start := len(e.buf)
	e.buf = append(e.buf, b...)
	return e.done(start, nil)
}

func (e *Encoder) appendNil() {
	e.buf = append(e.buf, CodeNil)
}

func (e *Encoder) appendBool(v bool) {
	if v {
		e.buf = append(e.buf, CodeTrue)
	} else {
		e.buf = append(e.buf, CodeFalse)
	}
}

func (e *Encoder) append2(c byte, n uint16) {
	e.buf = append(e.buf, c, byte(n>>8), byte(n))
}

func (e *Encoder) append4(c byte, n uint32) {
	e.buf = binary.BigEndian.AppendUint32(append(e.buf, c), n)
}

func (e *Encoder) append8(c byte, n uint64) {
	e.buf = binary.BigEndian.AppendUint64(append(e.buf, c), n)
}

func (e *Encoder) appendUint(n uint64) {
	switch {
	case n <= uint64(CodePosFixIntMax):
		e.buf = append(e.buf, byte(n))
	case n <= math.MaxUint8:
		e.buf = append(e.buf, CodeUint8, byte(n))
	case n <= math.MaxUint16:
		e.append2(CodeUint16, uint16(n))
	case n <= math.MaxUint32:
		e.append4(CodeUint32, uint32(n))
	default:
		e.append8(CodeUint64, n)
	}
}

func (e *Encoder) appendInt(n int64) {
	switch {
	case n >= 0:
		e.appendUint(uint64(n))
	case n >= -32:
		e.buf = append(e.buf, byte(n))
	case n >= math.MinInt8:
		e.buf = append(e.buf, CodeInt8, byte(n))
	case n >= math.MinInt16:
		e.append2(CodeInt16, uint16(n))
	case n >= math.MinInt32:
		e.append4(CodeInt32, uint32(n))
	default:
		e.append8(CodeInt64, uint64(n))
	}
}

// The *Cond helpers write sized integers in their own width, unless
// compact integers were asked for. This is what vmihailenco/msgpack does,
// and what keeps the bytes of existing repositories stable.

func (e *Encoder) appendInt64Cond(n int64) {
	if e.flags&flagCompactInts != 0 {
		e.appendInt(n)
		return
	}
	e.append8(CodeInt64, uint64(n))
}

func (e *Encoder) appendUint64Cond(n uint64) {
	if e.flags&flagCompactInts != 0 {
		e.appendUint(n)
		return
	}
	e.append8(CodeUint64, n)
}

func (e *Encoder) appendFloat32(n float32) {
	if e.flags&flagCompactFloats != 0 && isIntegral(float64(n)) {
		e.appendInt(int64(n))
		return
	}
	e.append4(CodeFloat32, math.Float32bits(n))
}

func (e *Encoder) appendFloat64(n float64) {
	if e.flags&flagCompactFloats != 0 && isIntegral(n) {
		e.appendInt(int64(n))
		return
	}
	e.append8(CodeFloat64, math.Float64bits(n))
}

// isIntegral reports whether n converts to an int64 and back unchanged.
// Negative zero is not integral: it would come back as zero.
func isIntegral(n float64) bool {
	if n < -(1<<63) || n >= 1<<63 || n != math.Trunc(n) {
		return false
	}
	return n != 0 || !math.Signbit(n)
}

// tooLarge records a length beyond the 4GiB the format allows.
func (e *Encoder) tooLarge() {
	if e.err == nil {
		e.err = ErrTooLarge
	}
}

func (e *Encoder) appendStrHeader(l int) {
	switch {
	case l < 0:
		e.tooLarge()
	case l < 32:
		e.buf = append(e.buf, CodeFixStr|byte(l))
	case l <= math.MaxUint8:
		e.buf = append(e.buf, CodeStr8, byte(l))
	case l <= math.MaxUint16:
		e.append2(CodeStr16, uint16(l))
	case uint64(l) <= math.MaxUint32:
		e.append4(CodeStr32, uint32(l))
	default:
		e.tooLarge()
	}
}

func (e *Encoder) appendString(s string) {
	e.appendStrHeader(len(s))
	e.buf = append(e.buf, s...)
}

func (e *Encoder) appendBinHeader(l int) {
	switch {
	case l < 0:
		e.tooLarge()
	case l <= math.MaxUint8:
		e.buf = append(e.buf, CodeBin8, byte(l))
	case l <= math.MaxUint16:
		e.append2(CodeBin16, uint16(l))
	case uint64(l) <= math.MaxUint32:
		e.append4(CodeBin32, uint32(l))
	default:
		e.tooLarge()
	}
}

func (e *Encoder) appendBytes(b []byte) {
	if b == nil {
		e.appendNil()
		return
	}
	e.appendBinHeader(len(b))
	e.buf = append(e.buf, b...)
}

func (e *Encoder) appendArrayHeader(l int) {
	switch {
	case l < 0:
		e.tooLarge()
	case l < 16:
		e.buf = append(e.buf, CodeFixArray|byte(l))
	case l <= math.MaxUint16:
		e.append2(CodeArray16, uint16(l))
	case uint64(l) <= math.MaxUint32:
		e.append4(CodeArray32, uint32(l))
	default:
		e.tooLarge()
	}
}

func (e *Encoder) appendMapHeader(l int) {
	switch {
	case l < 0:
		e.tooLarge()
	case l < 16:
		e.buf = append(e.buf, CodeFixMap|byte(l))
	case l <= math.MaxUint16:
		e.append2(CodeMap16, uint16(l))
	case uint64(l) <= math.MaxUint32:
		e.append4(CodeMap32, uint32(l))
	default:
		e.tooLarge()
	}
}

var fixExtCodes = [17]byte{1: CodeFixExt1, 2: CodeFixExt2, 4: CodeFixExt4, 8: CodeFixExt8, 16: CodeFixExt16}

func (e *Encoder) appendExtHeader(typ int8, l int) {
	switch {
	case l >= 0 && l < len(fixExtCodes) && fixExtCodes[l] != 0:
		e.buf = append(e.buf, fixExtCodes[l], byte(typ))
		return
	case l < 0:
		e.tooLarge()
		return
	case l <= math.MaxUint8:
		e.buf = append(e.buf, CodeExt8, byte(l))
	case l <= math.MaxUint16:
		e.append2(CodeExt16, uint16(l))
	case uint64(l) <= math.MaxUint32:
		e.append4(CodeExt32, uint32(l))
	default:
		e.tooLarge()
		return
	}
	e.buf = append(e.buf, byte(typ))
}
