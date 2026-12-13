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
	"bytes"
	"encoding"
	"fmt"
	"math/bits"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
)

type encFunc func(e *Encoder, v reflect.Value) error

var encCache sync.Map // structKey -> encFunc

var (
	timeType  = reflect.TypeFor[time.Time]()
	errorType = reflect.TypeFor[error]()
)

// buildMu serializes the building of codecs. They are published to the
// caches only once a whole build is done, so that no goroutine can call
// one that still refers to a type being built.
var buildMu sync.Mutex

type encBuilder struct {
	building map[structKey]*encFunc
	built    map[structKey]encFunc
	codecs   map[structKey]*structCodec
}

// encoderOf returns the encoder of t, building it on first use.
func encoderOf(t reflect.Type, tag string) encFunc {
	if f, ok := encCache.Load(structKey{t, tag}); ok {
		return f.(encFunc)
	}
	buildMu.Lock()
	defer buildMu.Unlock()
	b := newEncBuilder()
	f := b.encoderOf(t, tag)
	b.publish()
	return f
}

func newEncBuilder() *encBuilder {
	return &encBuilder{
		building: map[structKey]*encFunc{},
		built:    map[structKey]encFunc{},
		codecs:   map[structKey]*structCodec{},
	}
}

func (b *encBuilder) publish() {
	for k, f := range b.built {
		encCache.Store(k, f)
	}
	for k, sc := range b.codecs {
		structCodecCache.Store(k, sc)
	}
}

// encoderOf returns the encoder of t. A recursive type meets itself while
// it is being built: it gets an indirection to the encoder to come.
func (b *encBuilder) encoderOf(t reflect.Type, tag string) encFunc {
	key := structKey{t, tag}
	if f, ok := encCache.Load(key); ok {
		return f.(encFunc)
	}
	if f, ok := b.built[key]; ok {
		return f
	}
	if p, ok := b.building[key]; ok {
		return func(e *Encoder, v reflect.Value) error { return (*p)(e, v) }
	}
	p := new(encFunc)
	b.building[key] = p
	*p = b.newEncoder(t, tag)
	b.built[key] = *p
	return *p
}

func (b *encBuilder) newEncoder(t reflect.Type, tag string) encFunc {
	if t == timeType {
		return encodeTimeValue
	}
	if info, ok := extByType(t); ok {
		return extEncoder(info)
	}
	if t.Kind() == reflect.Interface {
		if t == errorType {
			return encodeErrorValue
		}
		return encodeInterfaceValue
	}
	if t.Kind() == reflect.Pointer && builtinCodec(t.Elem()) {
		return b.ptrEncoder(t, tag)
	}
	if f := methodEncoder(t); f != nil {
		return f
	}
	if t.Kind() != reflect.Pointer {
		if f := methodEncoder(reflect.PointerTo(t)); f != nil {
			return addrEncoder(f)
		}
	}

	switch t.Kind() {
	case reflect.Bool:
		return encodeBoolValue
	case reflect.Int:
		return encodeIntValue
	case reflect.Int8:
		return encodeInt8Value
	case reflect.Int16:
		return encodeInt16Value
	case reflect.Int32:
		return encodeInt32Value
	case reflect.Int64:
		return encodeInt64Value
	case reflect.Uint, reflect.Uintptr:
		return encodeUintValue
	case reflect.Uint8:
		return encodeUint8Value
	case reflect.Uint16:
		return encodeUint16Value
	case reflect.Uint32:
		return encodeUint32Value
	case reflect.Uint64:
		return encodeUint64Value
	case reflect.Float32:
		return encodeFloat32Value
	case reflect.Float64:
		return encodeFloat64Value
	case reflect.String:
		return encodeStringValue
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return encodeByteSliceValue
		}
		return b.sliceEncoder(t, tag)
	case reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return encodeByteArrayValue
		}
		return b.arrayEncoder(t, tag)
	case reflect.Map:
		return b.mapEncoder(t, tag)
	case reflect.Struct:
		return b.structEncoder(t, tag)
	case reflect.Pointer:
		return b.ptrEncoder(t, tag)
	}
	return unsupportedEncoder(t)
}

func unsupportedEncoder(t reflect.Type) encFunc {
	err := &UnsupportedTypeError{Type: t}
	return func(*Encoder, reflect.Value) error { return err }
}

// methodEncoder returns the encoder of a type implementing one of the
// encoding interfaces, in the order vmihailenco/msgpack checks them.
func methodEncoder(t reflect.Type) encFunc {
	var f encFunc
	switch {
	case t.Implements(customEncoderType):
		f = encodeCustomValue
	case t.Implements(marshalerType):
		f = encodeMarshalerValue
	case t.Implements(binaryMarshalerType):
		f = encodeBinaryMarshalerValue
	case t.Implements(textMarshalerType):
		f = encodeTextMarshalerValue
	default:
		return nil
	}
	if !nilable(t.Kind()) {
		return f
	}
	return func(e *Encoder, v reflect.Value) error {
		if v.IsNil() {
			e.appendNil()
			return nil
		}
		return f(e, v)
	}
}

func nilable(k reflect.Kind) bool {
	switch k {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return true
	}
	return false
}

// addressOf returns a pointer to v, to a copy of it when v is not
// addressable. Every value the encoder reaches comes from an exported
// field, or from inside one, so it can be copied and handed to methods.
func addressOf(v reflect.Value) reflect.Value {
	if v.CanAddr() {
		return v.Addr()
	}
	p := reflect.New(v.Type())
	p.Elem().Set(v)
	return p
}

func addrEncoder(f encFunc) encFunc {
	return func(e *Encoder, v reflect.Value) error {
		return f(e, addressOf(v))
	}
}

// checkOne makes sure user code appended exactly one well-formed value
// from start, so that a buggy marshaler cannot corrupt the stream.
func (e *Encoder) checkOne(start int, what string) error {
	n, err := validate(e.buf[start:])
	if err == nil && n != len(e.buf)-start {
		err = fmt.Errorf("msgpack: %s wrote %d bytes after its value", what, len(e.buf)-start-n)
	} else if err != nil {
		err = fmt.Errorf("msgpack: %s wrote an invalid value: %w", what, err)
	}
	return err
}

func encodeCustomValue(e *Encoder, v reflect.Value) error {
	if err := e.enter(); err != nil {
		return err
	}
	defer e.leave()
	start := len(e.buf)
	if err := e.nested(v.Interface().(CustomEncoder)); err != nil {
		return err
	}
	return e.checkOne(start, fmt.Sprintf("%s.EncodeMsgpack", v.Type()))
}

// nested runs c in nested mode, which a panic in it must not leave on.
func (e *Encoder) nested(c CustomEncoder) error {
	e.nest++
	defer func() { e.nest-- }()
	return c.EncodeMsgpack(e)
}

func encodeMarshalerValue(e *Encoder, v reflect.Value) error {
	b, err := v.Interface().(Marshaler).MarshalMsgpack()
	if err != nil {
		return err
	}
	start := len(e.buf)
	e.buf = append(e.buf, b...)
	return e.checkOne(start, fmt.Sprintf("%s.MarshalMsgpack", v.Type()))
}

func encodeBinaryMarshalerValue(e *Encoder, v reflect.Value) error {
	b, err := v.Interface().(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return err
	}
	e.appendBytes(b)
	return nil
}

// encodeTextMarshalerValue writes the text as a bin, not a str, as
// vmihailenco/msgpack does.
func encodeTextMarshalerValue(e *Encoder, v reflect.Value) error {
	b, err := v.Interface().(encoding.TextMarshaler).MarshalText()
	if err != nil {
		return err
	}
	e.appendBytes(b)
	return nil
}

func extEncoder(info *extInfo) encFunc {
	direct := info.base.Implements(marshalerType)
	return func(e *Encoder, v reflect.Value) error {
		if !direct {
			v = addressOf(v)
		}
		b, err := v.Interface().(Marshaler).MarshalMsgpack()
		if err != nil {
			return err
		}
		e.appendExtHeader(info.id, len(b))
		e.buf = append(e.buf, b...)
		return nil
	}
}

func encodeTimeValue(e *Encoder, v reflect.Value) error {
	e.appendTime(v.Interface().(time.Time))
	return nil
}

func encodeErrorValue(e *Encoder, v reflect.Value) error {
	if v.IsNil() {
		e.appendNil()
		return nil
	}
	e.appendString(v.Interface().(error).Error())
	return nil
}

func encodeInterfaceValue(e *Encoder, v reflect.Value) error {
	if v.IsNil() {
		e.appendNil()
		return nil
	}
	if err := e.enter(); err != nil {
		return err
	}
	err := e.encodeValue(v.Elem())
	e.leave()
	return err
}

func (b *encBuilder) ptrEncoder(t reflect.Type, tag string) encFunc {
	elem := b.encoderOf(t.Elem(), tag)
	return func(e *Encoder, v reflect.Value) error {
		if v.IsNil() {
			e.appendNil()
			return nil
		}
		if err := e.enter(); err != nil {
			return err
		}
		err := elem(e, v.Elem())
		e.leave()
		return err
	}
}

func encodeBoolValue(e *Encoder, v reflect.Value) error {
	e.appendBool(v.Bool())
	return nil
}

func encodeIntValue(e *Encoder, v reflect.Value) error {
	e.appendInt(v.Int())
	return nil
}

func encodeInt8Value(e *Encoder, v reflect.Value) error {
	if e.flags&flagCompactInts != 0 {
		e.appendInt(v.Int())
		return nil
	}
	e.buf = append(e.buf, CodeInt8, byte(v.Int()))
	return nil
}

func encodeInt16Value(e *Encoder, v reflect.Value) error {
	if e.flags&flagCompactInts != 0 {
		e.appendInt(v.Int())
		return nil
	}
	e.append2(CodeInt16, uint16(v.Int()))
	return nil
}

func encodeInt32Value(e *Encoder, v reflect.Value) error {
	if e.flags&flagCompactInts != 0 {
		e.appendInt(v.Int())
		return nil
	}
	e.append4(CodeInt32, uint32(v.Int()))
	return nil
}

func encodeInt64Value(e *Encoder, v reflect.Value) error {
	e.appendInt64Cond(v.Int())
	return nil
}

func encodeUintValue(e *Encoder, v reflect.Value) error {
	e.appendUint(v.Uint())
	return nil
}

func encodeUint8Value(e *Encoder, v reflect.Value) error {
	if e.flags&flagCompactInts != 0 {
		e.appendUint(v.Uint())
		return nil
	}
	e.buf = append(e.buf, CodeUint8, byte(v.Uint()))
	return nil
}

func encodeUint16Value(e *Encoder, v reflect.Value) error {
	if e.flags&flagCompactInts != 0 {
		e.appendUint(v.Uint())
		return nil
	}
	e.append2(CodeUint16, uint16(v.Uint()))
	return nil
}

func encodeUint32Value(e *Encoder, v reflect.Value) error {
	if e.flags&flagCompactInts != 0 {
		e.appendUint(v.Uint())
		return nil
	}
	e.append4(CodeUint32, uint32(v.Uint()))
	return nil
}

func encodeUint64Value(e *Encoder, v reflect.Value) error {
	e.appendUint64Cond(v.Uint())
	return nil
}

func encodeFloat32Value(e *Encoder, v reflect.Value) error {
	e.appendFloat32(float32(v.Float()))
	return nil
}

func encodeFloat64Value(e *Encoder, v reflect.Value) error {
	e.appendFloat64(v.Float())
	return nil
}

func encodeStringValue(e *Encoder, v reflect.Value) error {
	e.appendString(v.String())
	return nil
}

func encodeByteSliceValue(e *Encoder, v reflect.Value) error {
	if v.IsNil() {
		e.appendNil()
		return nil
	}
	e.appendBytes(v.Bytes())
	return nil
}

func encodeByteArrayValue(e *Encoder, v reflect.Value) error {
	n := v.Len()
	e.appendBinHeader(n)
	if v.CanAddr() {
		e.buf = append(e.buf, v.Bytes()...)
		return nil
	}
	start := len(e.buf)
	e.buf = slices.Grow(e.buf, n)[:start+n]
	if v.Type().Elem() != uint8Type {
		// reflect.Copy wants the same element type on both sides
		for i := 0; i < n; i++ {
			e.buf[start+i] = byte(v.Index(i).Uint())
		}
		return nil
	}
	reflect.Copy(reflect.ValueOf(e.buf[start:]), v)
	return nil
}

func (b *encBuilder) sliceEncoder(t reflect.Type, tag string) encFunc {
	arr := b.arrayEncoder(t, tag)
	return func(e *Encoder, v reflect.Value) error {
		if v.IsNil() {
			e.appendNil()
			return nil
		}
		return arr(e, v)
	}
}

func (b *encBuilder) arrayEncoder(t reflect.Type, tag string) encFunc {
	elem := b.encoderOf(t.Elem(), tag)
	return func(e *Encoder, v reflect.Value) error {
		n := v.Len()
		e.appendArrayHeader(n)
		if e.err != nil {
			return e.err
		}
		if err := e.enter(); err != nil {
			return err
		}
		defer e.leave()
		for i := 0; i < n; i++ {
			if err := elem(e, v.Index(i)); err != nil {
				return err
			}
		}
		return nil
	}
}

// stringKeyed tells how sorted maps order their keys. Plain string keys sort
// as strings, which is what vmihailenco/msgpack's SetSortMapKeys does;
// any other key sorts by its encoded bytes.
func stringKeyed(t reflect.Type) bool {
	return t.Kind() == reflect.String && !hasOwnCodec(t) && t != timeType
}

func (b *encBuilder) mapEncoder(t reflect.Type, tag string) encFunc {
	keyEnc := b.encoderOf(t.Key(), tag)
	valEnc := b.encoderOf(t.Elem(), tag)
	byString := stringKeyed(t.Key())
	stringAny := t == mapStringAnyType
	return func(e *Encoder, v reflect.Value) error {
		if v.IsNil() {
			e.appendNil()
			return nil
		}
		n := v.Len()
		e.appendMapHeader(n)
		if err := e.enter(); err != nil {
			return err
		}
		defer e.leave()
		if stringAny {
			return e.encodeStringAnyMap(v.Interface().(map[string]any))
		}
		if e.flags&flagSortKeys == 0 || n < 2 {
			it := v.MapRange()
			for it.Next() {
				if err := keyEnc(e, it.Key()); err != nil {
					return err
				}
				if err := valEnc(e, it.Value()); err != nil {
					return err
				}
			}
			return nil
		}
		if byString {
			return e.encodeStringKeyedMap(v, n, valEnc)
		}
		return e.encodeSortedMap(v, n, keyEnc, valEnc)
	}
}

// encodeStringAnyMap is the map encoder of map[string]any, without
// reflection.
func (e *Encoder) encodeStringAnyMap(m map[string]any) error {
	if e.flags&flagSortKeys == 0 {
		for k, x := range m {
			e.appendString(k)
			if err := e.encodeElem(x); err != nil {
				return err
			}
		}
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		e.appendString(k)
		if err := e.encodeElem(m[k]); err != nil {
			return err
		}
	}
	return nil
}

// encodeElem is encodeInterfaceValue for a value already out of its
// interface.
func (e *Encoder) encodeElem(x any) error {
	if x == nil {
		e.appendNil()
		return nil
	}
	if err := e.enter(); err != nil {
		return err
	}
	err := e.encode(x)
	e.leave()
	return err
}

// encodeStringKeyedMap writes a map whose keys are plain strings, which
// encode as themselves.
func (e *Encoder) encodeStringKeyedMap(v reflect.Value, n int, valEnc encFunc) error {
	keys := make([]reflect.Value, 0, n)
	it := v.MapRange()
	for it.Next() {
		keys = append(keys, it.Key())
	}
	slices.SortFunc(keys, func(a, b reflect.Value) int {
		return strings.Compare(a.String(), b.String())
	})
	for _, k := range keys {
		e.appendString(k.String())
		if err := valEnc(e, v.MapIndex(k)); err != nil {
			return err
		}
	}
	return nil
}

// encodeSortedMap writes the entries in map order, then reorders them by
// the bytes of their encoded keys.
func (e *Encoder) encodeSortedMap(v reflect.Value, n int, keyEnc, valEnc encFunc) error {
	type entry struct{ start, keyEnd, end int }
	ents := make([]entry, 0, n)
	base := len(e.buf)
	it := v.MapRange()
	for it.Next() {
		ent := entry{start: len(e.buf)}
		if err := keyEnc(e, it.Key()); err != nil {
			return err
		}
		ent.keyEnd = len(e.buf)
		if err := valEnc(e, it.Value()); err != nil {
			return err
		}
		ent.end = len(e.buf)
		ents = append(ents, ent)
	}
	buf := e.buf
	slices.SortFunc(ents, func(a, b entry) int {
		return bytes.Compare(buf[a.start:a.keyEnd], buf[b.start:b.keyEnd])
	})
	tmp := make([]byte, len(e.buf)-base)
	off := 0
	for _, ent := range ents {
		off += copy(tmp[off:], e.buf[ent.start:ent.end])
	}
	copy(e.buf[base:], tmp)
	return nil
}

type encField struct {
	name      []byte
	index     []int
	omitEmpty bool
	enc       encFunc
	empty     emptyFunc
}

type structCodec struct {
	fields  []encField
	asArray bool
	hasOmit bool
}

var structCodecCache sync.Map // structKey -> *structCodec

// structCodecOf returns the codec of struct t, building it on first use.
func structCodecOf(t reflect.Type, tag string) (*structCodec, error) {
	if sc, ok := structCodecCache.Load(structKey{t, tag}); ok {
		return sc.(*structCodec), nil
	}
	buildMu.Lock()
	defer buildMu.Unlock()
	b := newEncBuilder()
	sc, err := b.structCodecOf(t, tag)
	b.publish()
	return sc, err
}

func (b *encBuilder) structCodecOf(t reflect.Type, tag string) (*structCodec, error) {
	si := structInfoOf(t, tag)
	if si.err != nil {
		return nil, si.err
	}
	key := structKey{t, tag}
	if sc, ok := structCodecCache.Load(key); ok {
		return sc.(*structCodec), nil
	}
	if sc, ok := b.codecs[key]; ok {
		return sc, nil
	}
	sc := &structCodec{asArray: si.asArray, fields: make([]encField, len(si.list))}
	b.codecs[key] = sc
	for i, f := range si.list {
		e := Encoder{buf: make([]byte, 0, len(f.name)+5)}
		e.appendString(f.name)
		sc.fields[i] = encField{
			name:      e.buf,
			index:     f.index,
			omitEmpty: f.omitEmpty,
			enc:       b.encoderOf(f.typ, tag),
			empty:     emptyOf(f.typ, tag),
		}
		sc.hasOmit = sc.hasOmit || f.omitEmpty
	}
	return sc, nil
}

func (b *encBuilder) structEncoder(t reflect.Type, tag string) encFunc {
	sc, err := b.structCodecOf(t, tag)
	if err != nil {
		return func(*Encoder, reflect.Value) error { return err }
	}
	return func(e *Encoder, v reflect.Value) error {
		if err := e.enter(); err != nil {
			return err
		}
		defer e.leave()
		if sc.asArray || e.flags&flagArrayStructs != 0 {
			return e.encodeStructArray(sc, v)
		}
		if !sc.hasOmit && e.flags&flagOmitEmpty == 0 {
			e.appendMapHeader(len(sc.fields))
			for i := range sc.fields {
				if err := e.encodeField(&sc.fields[i], v); err != nil {
					return err
				}
			}
			return nil
		}
		return e.encodeStructOmitEmpty(sc, v)
	}
}

func (e *Encoder) encodeField(f *encField, v reflect.Value) error {
	e.buf = append(e.buf, f.name...)
	fv, ok := fieldByIndex(v, f.index)
	if !ok {
		e.appendNil()
		return nil
	}
	return f.enc(e, fv)
}

func (e *Encoder) encodeStructArray(sc *structCodec, v reflect.Value) error {
	e.appendArrayHeader(len(sc.fields))
	for i := range sc.fields {
		fv, ok := fieldByIndex(v, sc.fields[i].index)
		if !ok {
			e.appendNil()
			continue
		}
		if err := sc.fields[i].enc(e, fv); err != nil {
			return err
		}
	}
	return nil
}

// omit reports whether field f of v is left out of its struct's map. A
// field behind a nil embedded pointer is always left out here, but written
// as nil when the struct has no omitempty field at all, as
// vmihailenco/msgpack does.
func (e *Encoder) omit(f *encField, v reflect.Value) bool {
	fv, ok := fieldByIndex(v, f.index)
	if !ok {
		return true
	}
	return (f.omitEmpty || e.flags&flagOmitEmpty != 0) && f.empty(e, fv)
}

func (e *Encoder) encodeStructOmitEmpty(sc *structCodec, v reflect.Value) error {
	// remember which fields to write so that each emptiness test, which
	// may call IsZero, runs once
	var small [1]uint64
	keep := small[:]
	if len(sc.fields) > 64 {
		keep = make([]uint64, (len(sc.fields)+63)/64)
	}
	n := 0
	for i := range sc.fields {
		if !e.omit(&sc.fields[i], v) {
			keep[i/64] |= 1 << (i % 64)
			n++
		}
	}
	e.appendMapHeader(n)
	for w, word := range keep {
		for word != 0 {
			i := w*64 + bits.TrailingZeros64(word)
			word &= word - 1
			if err := e.encodeField(&sc.fields[i], v); err != nil {
				return err
			}
		}
	}
	return nil
}

type emptyFunc func(e *Encoder, v reflect.Value) bool

type isZeroer interface {
	IsZero() bool
}

var isZeroerType = reflect.TypeFor[isZeroer]()

// emptyOf returns the omitempty test of t, after vmihailenco/msgpack: an
// IsZero method decides when there is one, a struct is empty when all its
// fields would be omitted, an array only when it has no element.
func emptyOf(t reflect.Type, tag string) emptyFunc {
	if t.Implements(isZeroerType) {
		return func(_ *Encoder, v reflect.Value) bool {
			if v.Kind() == reflect.Interface && !v.IsNil() {
				v = v.Elem()
			}
			if nilable(v.Kind()) && v.IsNil() {
				return true
			}
			return v.Interface().(isZeroer).IsZero()
		}
	}
	switch t.Kind() {
	case reflect.Interface:
		return func(e *Encoder, v reflect.Value) bool {
			if v.IsNil() {
				return true
			}
			// too deep to tell: not empty, and encoding it fails
			if e.enter() != nil {
				return false
			}
			defer e.leave()
			v = v.Elem()
			return emptyOf(v.Type(), tag)(e, v)
		}
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return func(_ *Encoder, v reflect.Value) bool { return v.Len() == 0 }
	case reflect.Bool:
		return func(_ *Encoder, v reflect.Value) bool { return !v.Bool() }
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return func(_ *Encoder, v reflect.Value) bool { return v.Int() == 0 }
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return func(_ *Encoder, v reflect.Value) bool { return v.Uint() == 0 }
	case reflect.Float32, reflect.Float64:
		return func(_ *Encoder, v reflect.Value) bool { return v.Float() == 0 }
	case reflect.Pointer:
		return func(_ *Encoder, v reflect.Value) bool { return v.IsNil() }
	case reflect.Struct:
		return func(e *Encoder, v reflect.Value) bool {
			sc, err := structCodecOf(t, tag)
			if err != nil {
				return false
			}
			if !sc.hasOmit && e.flags&flagOmitEmpty == 0 {
				return len(sc.fields) == 0
			}
			for i := range sc.fields {
				if !e.omit(&sc.fields[i], v) {
					return false
				}
			}
			return true
		}
	}
	return func(*Encoder, reflect.Value) bool { return false }
}
