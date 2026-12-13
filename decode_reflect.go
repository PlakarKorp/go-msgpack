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
	"errors"
	"fmt"
	"reflect"
	"sync"
)

type decFunc func(d *Decoder, v reflect.Value) error

var decCache sync.Map // structKey -> decFunc

type decBuilder struct {
	building map[structKey]*decFunc
	built    map[structKey]decFunc
}

// decoderOf returns the decoder of t, building it on first use; see
// encoderOf.
func decoderOf(t reflect.Type, tag string) decFunc {
	if f, ok := decCache.Load(structKey{t, tag}); ok {
		return f.(decFunc)
	}
	buildMu.Lock()
	defer buildMu.Unlock()
	b := &decBuilder{building: map[structKey]*decFunc{}, built: map[structKey]decFunc{}}
	f := b.decoderOf(t, tag)
	for k, f := range b.built {
		decCache.Store(k, f)
	}
	return f
}

func (b *decBuilder) decoderOf(t reflect.Type, tag string) decFunc {
	key := structKey{t, tag}
	if f, ok := decCache.Load(key); ok {
		return f.(decFunc)
	}
	if f, ok := b.built[key]; ok {
		return f
	}
	if p, ok := b.building[key]; ok {
		return func(d *Decoder, v reflect.Value) error { return (*p)(d, v) }
	}
	p := new(decFunc)
	b.building[key] = p
	*p = b.newDecoder(t, tag)
	b.built[key] = *p
	return *p
}

// builtinCodec reports whether t has a codec of its own that its pointer
// type must reach through dereferencing rather than through the methods
// *t has, time.Time's MarshalBinary for instance.
func builtinCodec(t reflect.Type) bool {
	if t == timeType {
		return true
	}
	_, ok := extByType(t)
	return ok
}

func (b *decBuilder) newDecoder(t reflect.Type, tag string) decFunc {
	if t == timeType {
		return decodeTimeValue
	}
	if info, ok := extByType(t); ok {
		return extDecoder(info)
	}
	switch t.Kind() {
	case reflect.Interface:
		return interfaceDecoder(t, tag)
	case reflect.Pointer:
		if builtinCodec(t.Elem()) {
			return b.ptrDecoder(t, tag)
		}
	}
	if f := methodDecoder(t); f != nil {
		if t.Kind() == reflect.Pointer {
			return allocDecoder(t, f)
		}
		return nilDecoder(f)
	}
	if t.Kind() != reflect.Pointer {
		if f := methodDecoder(reflect.PointerTo(t)); f != nil {
			return nilDecoder(func(d *Decoder, v reflect.Value) error {
				return f(d, v.Addr())
			})
		}
	}

	switch t.Kind() {
	case reflect.Bool:
		return decodeBoolValue
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return decodeIntValue
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return decodeUintValue
	case reflect.Float32:
		return decodeFloat32Value
	case reflect.Float64:
		return decodeFloat64Value
	case reflect.String:
		return decodeStringValue
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return decodeByteSliceValue
		}
		return b.sliceDecoder(t, tag)
	case reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return decodeByteArrayValue
		}
		return b.arrayDecoder(t, tag)
	case reflect.Map:
		return b.mapDecoder(t, tag)
	case reflect.Struct:
		return b.structDecoder(t, tag)
	case reflect.Pointer:
		return b.ptrDecoder(t, tag)
	}
	err := &UnsupportedTypeError{Type: t}
	return func(*Decoder, reflect.Value) error { return err }
}

// methodDecoder returns the decoder of a type implementing one of the
// decoding interfaces, in the order vmihailenco/msgpack checks them.
func methodDecoder(t reflect.Type) decFunc {
	switch {
	case t.Implements(customDecoderType):
		return decodeCustomValue
	case t.Implements(unmarshalerType):
		return decodeUnmarshalerValue
	case t.Implements(binaryUnmarshalerType):
		return decodeBinaryUnmarshalerValue
	case t.Implements(textUnmarshalerType):
		return decodeTextUnmarshalerValue
	}
	return nil
}

// nilDecoder makes nil decode as the zero value without calling f.
func nilDecoder(f decFunc) decFunc {
	return func(d *Decoder, v reflect.Value) error {
		c, err := d.peek()
		if err != nil {
			return err
		}
		if c == CodeNil {
			d.pos++
			v.SetZero()
			return nil
		}
		return f(d, v)
	}
}

// allocDecoder is nilDecoder for a pointer type with the methods: the
// pointer is allocated before f is called.
func allocDecoder(t reflect.Type, f decFunc) decFunc {
	return nilDecoder(func(d *Decoder, v reflect.Value) error {
		if v.IsNil() {
			v.Set(reflect.New(t.Elem()))
		}
		return f(d, v)
	})
}

func decodeCustomValue(d *Decoder, v reflect.Value) error {
	if err := d.enter(); err != nil {
		return err
	}
	defer d.leave()
	d.nest++
	defer func() { d.nest-- }()
	return v.Interface().(CustomDecoder).DecodeMsgpack(d)
}

func decodeUnmarshalerValue(d *Decoder, v reflect.Value) error {
	b, err := d.raw()
	if err != nil {
		return err
	}
	return v.Interface().(Unmarshaler).UnmarshalMsgpack(bytes.Clone(b))
}

func decodeBinaryUnmarshalerValue(d *Decoder, v reflect.Value) error {
	b, err := d.DecodeBytes()
	if err != nil {
		return err
	}
	return v.Interface().(encoding.BinaryUnmarshaler).UnmarshalBinary(b)
}

func decodeTextUnmarshalerValue(d *Decoder, v reflect.Value) error {
	b, err := d.DecodeBytes()
	if err != nil {
		return err
	}
	return v.Interface().(encoding.TextUnmarshaler).UnmarshalText(b)
}

func decodeTimeValue(d *Decoder, v reflect.Value) error {
	t, err := d.DecodeTime()
	if err != nil {
		return err
	}
	v.Set(reflect.ValueOf(t))
	return nil
}

func extDecoder(info *extInfo) decFunc {
	return nilDecoder(func(d *Decoder, v reflect.Value) error {
		// nilDecoder peeked the code
		c := d.buf[d.pos]
		d.pos++
		typ, n, err := d.extHeader(c)
		if err != nil {
			return err
		}
		if typ != info.id {
			return &DecodeError{Code: c, Type: v.Type(), Reason: fmt.Sprintf("extension type %d, want %d", typ, info.id)}
		}
		b, err := d.readN(n)
		if err != nil {
			return err
		}
		return v.Addr().Interface().(Unmarshaler).UnmarshalMsgpack(bytes.Clone(b))
	})
}

func interfaceDecoder(t reflect.Type, tag string) decFunc {
	return func(d *Decoder, v reflect.Value) error {
		// a pointer already in the interface is decoded into, as with
		// encoding/json
		if !v.IsNil() {
			if e := v.Elem(); e.Kind() == reflect.Pointer && !e.IsNil() {
				c, err := d.peek()
				if err != nil {
					return err
				}
				if c == CodeNil {
					d.pos++
					v.SetZero()
					return nil
				}
				if err := d.enter(); err != nil {
					return err
				}
				defer d.leave()
				return decoderOf(e.Type().Elem(), tag)(d, e.Elem())
			}
		}
		c, err := d.peek()
		if err != nil {
			return err
		}
		x, err := d.decodeInterface()
		if err != nil {
			return err
		}
		if x == nil {
			v.SetZero()
			return nil
		}
		if t == errorType {
			if s, ok := x.(string); ok {
				x = errors.New(s)
			}
		}
		xv := reflect.ValueOf(x)
		if !xv.Type().AssignableTo(t) {
			return &DecodeError{Code: c, Type: t, Reason: fmt.Sprintf("%s does not implement it", xv.Type())}
		}
		v.Set(xv)
		return nil
	}
}

func (b *decBuilder) ptrDecoder(t reflect.Type, tag string) decFunc {
	elem := b.decoderOf(t.Elem(), tag)
	// a pointer to a pointer reads nothing before it recurses: type P *P
	// would never stop
	chained := t.Elem().Kind() == reflect.Pointer
	return func(d *Decoder, v reflect.Value) error {
		c, err := d.peek()
		if err != nil {
			return err
		}
		if c == CodeNil {
			d.pos++
			v.SetZero()
			return nil
		}
		if v.IsNil() {
			v.Set(reflect.New(t.Elem()))
		}
		if chained {
			if err := d.enter(); err != nil {
				return err
			}
			defer d.leave()
		}
		return elem(d, v.Elem())
	}
}

func decodeBoolValue(d *Decoder, v reflect.Value) error {
	c, err := d.readCode()
	if err != nil {
		return err
	}
	switch c {
	case CodeTrue:
		v.SetBool(true)
	case CodeFalse, CodeNil:
		v.SetBool(false)
	default:
		return &DecodeError{Code: c, Type: v.Type()}
	}
	return nil
}

func decodeIntValue(d *Decoder, v reflect.Value) error {
	n, err := d.decodeInt(v.Type().Bits(), v.Type())
	if err != nil {
		return err
	}
	v.SetInt(n)
	return nil
}

func decodeUintValue(d *Decoder, v reflect.Value) error {
	n, err := d.decodeUint(v.Type().Bits(), v.Type())
	if err != nil {
		return err
	}
	v.SetUint(n)
	return nil
}

func decodeFloat32Value(d *Decoder, v reflect.Value) error {
	f, err := d.DecodeFloat32()
	if err != nil {
		return err
	}
	v.SetFloat(float64(f))
	return nil
}

func decodeFloat64Value(d *Decoder, v reflect.Value) error {
	f, err := d.DecodeFloat64()
	if err != nil {
		return err
	}
	v.SetFloat(f)
	return nil
}

func decodeStringValue(d *Decoder, v reflect.Value) error {
	c, err := d.readCode()
	if err != nil {
		return err
	}
	b, err := d.rawBytes(c, v.Type())
	if err != nil {
		return err
	}
	v.SetString(string(b))
	return nil
}

func decodeByteSliceValue(d *Decoder, v reflect.Value) error {
	c, err := d.readCode()
	if err != nil {
		return err
	}
	b, err := d.rawBytes(c, v.Type())
	if err != nil {
		return err
	}
	if b == nil {
		v.SetZero()
		return nil
	}
	v.SetBytes(bytes.Clone(b))
	return nil
}

// decodeByteArrayValue wants exactly as many bytes as the array holds: a
// shorter MAC is a corrupt one, not a MAC to pad.
func decodeByteArrayValue(d *Decoder, v reflect.Value) error {
	c, err := d.readCode()
	if err != nil {
		return err
	}
	b, err := d.rawBytes(c, v.Type())
	if err != nil {
		return err
	}
	if b == nil {
		v.SetZero()
		return nil
	}
	if len(b) != v.Len() {
		return &DecodeError{Code: c, Type: v.Type(), Reason: fmt.Sprintf("%d bytes", len(b))}
	}
	copy(v.Slice(0, v.Len()).Bytes(), b)
	return nil
}

func (b *decBuilder) sliceDecoder(t reflect.Type, tag string) decFunc {
	elem := b.decoderOf(t.Elem(), tag)
	return func(d *Decoder, v reflect.Value) error {
		c, err := d.readCode()
		if err != nil {
			return err
		}
		n, err := d.arrayLen(c)
		if err == errNotArray {
			return &DecodeError{Code: c, Type: t}
		}
		if err != nil {
			return err
		}
		if n < 0 {
			v.SetZero()
			return nil
		}
		hint, err := d.capHint(n, 1)
		if err != nil {
			return err
		}
		if err := d.enter(); err != nil {
			return err
		}
		defer d.leave()
		s := reflect.New(t).Elem()
		s.Set(reflect.MakeSlice(t, 0, hint))
		for i := 0; i < n; i++ {
			if i == s.Cap() {
				s.Grow(min(n-i, max(i, 1)))
			}
			s.SetLen(i + 1)
			if err := elem(d, s.Index(i)); err != nil {
				return err
			}
		}
		v.Set(s)
		return nil
	}
}

// arrayDecoder wants exactly as many elements as the array holds.
func (b *decBuilder) arrayDecoder(t reflect.Type, tag string) decFunc {
	elem := b.decoderOf(t.Elem(), tag)
	return func(d *Decoder, v reflect.Value) error {
		c, err := d.readCode()
		if err != nil {
			return err
		}
		n, err := d.arrayLen(c)
		if err == errNotArray {
			return &DecodeError{Code: c, Type: t}
		}
		if err != nil {
			return err
		}
		if n < 0 {
			v.SetZero()
			return nil
		}
		if n != t.Len() {
			return &DecodeError{Code: c, Type: t, Reason: fmt.Sprintf("%d elements", n)}
		}
		if err := d.enter(); err != nil {
			return err
		}
		defer d.leave()
		for i := 0; i < n; i++ {
			if err := elem(d, v.Index(i)); err != nil {
				return err
			}
		}
		return nil
	}
}

// mayPanicAsKey reports whether a value of t can hold something
// unhashable, which reflect only finds out by panicking.
func mayPanicAsKey(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Interface:
		return true
	case reflect.Array:
		return mayPanicAsKey(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if mayPanicAsKey(t.Field(i).Type) {
				return true
			}
		}
	}
	return false
}

func (b *decBuilder) mapDecoder(t reflect.Type, tag string) decFunc {
	keyDec := b.decoderOf(t.Key(), tag)
	valDec := b.decoderOf(t.Elem(), tag)
	checkKey := mayPanicAsKey(t.Key())
	stringAny := t == mapStringAnyType
	return func(d *Decoder, v reflect.Value) error {
		c, err := d.readCode()
		if err != nil {
			return err
		}
		n, err := d.mapLen(c)
		if err == errNotMap {
			return &DecodeError{Code: c, Type: t}
		}
		if err != nil {
			return err
		}
		if n < 0 {
			v.SetZero()
			return nil
		}
		hint, err := d.capHint(n, 2)
		if err != nil {
			return err
		}
		if err := d.enter(); err != nil {
			return err
		}
		defer d.leave()
		if v.IsNil() {
			v.Set(reflect.MakeMapWithSize(t, hint))
		}
		if stringAny {
			return d.fillStringAnyMap(v.Interface().(map[string]any), n)
		}
		key := reflect.New(t.Key()).Elem()
		val := reflect.New(t.Elem()).Elem()
		for i := 0; i < n; i++ {
			key.SetZero()
			if err := keyDec(d, key); err != nil {
				return err
			}
			if checkKey && !key.Comparable() {
				return &DecodeError{Code: c, Type: t, Reason: "unhashable key"}
			}
			val.SetZero()
			if err := valDec(d, val); err != nil {
				return err
			}
			v.SetMapIndex(key, val)
		}
		return nil
	}
}

// fillStringAnyMap is the map decoder of map[string]any, without
// reflection.
func (d *Decoder) fillStringAnyMap(m map[string]any, n int) error {
	for i := 0; i < n; i++ {
		c, err := d.readCode()
		if err != nil {
			return err
		}
		b, err := d.rawBytes(c, stringType)
		if err != nil {
			return err
		}
		k := string(b)
		x, err := d.decodeInterface()
		if err != nil {
			return err
		}
		m[k] = x
	}
	return nil
}

type decField struct {
	index []int
	dec   decFunc
}

func (b *decBuilder) structDecoder(t reflect.Type, tag string) decFunc {
	si := structInfoOf(t, tag)
	if si.err != nil {
		err := si.err
		return func(*Decoder, reflect.Value) error { return err }
	}
	byName := make(map[string]*decField, len(si.byName))
	byField := map[*field]*decField{}
	decFieldOf := func(f *field) *decField {
		df, ok := byField[f]
		if !ok {
			df = &decField{index: f.index, dec: b.decoderOf(f.typ, tag)}
			byField[f] = df
		}
		return df
	}
	for name, f := range si.byName {
		byName[name] = decFieldOf(f)
	}
	// a field shadowed by a later one of the same name is only in the list
	list := make([]*decField, len(si.list))
	for i, f := range si.list {
		list[i] = decFieldOf(f)
	}

	return func(d *Decoder, v reflect.Value) error {
		c, err := d.readCode()
		if err != nil {
			return err
		}
		n, err := d.mapLen(c)
		if err == errNotMap {
			n, err = d.arrayLen(c)
			if err == errNotArray {
				return &DecodeError{Code: c, Type: t}
			}
			if err != nil {
				return err
			}
			return d.decodeStructArray(v, n, list)
		}
		if err != nil {
			return err
		}
		if n < 0 {
			v.SetZero()
			return nil
		}
		if _, err := d.capHint(n, 2); err != nil {
			return err
		}
		if err := d.enter(); err != nil {
			return err
		}
		defer d.leave()
		for i := 0; i < n; i++ {
			kc, err := d.readCode()
			if err != nil {
				return err
			}
			name, err := d.rawBytes(kc, stringType)
			if err != nil {
				return err
			}
			f := byName[string(name)]
			if f == nil {
				if d.flags&flagDisallowUnknown != 0 {
					return fmt.Errorf("%w %q in %s", ErrUnknownField, name, t)
				}
				if err := d.skip(); err != nil {
					return err
				}
				continue
			}
			fv, ok := fieldByIndexAlloc(v, f.index)
			if !ok {
				if err := d.skip(); err != nil {
					return err
				}
				continue
			}
			if err := f.dec(d, fv); err != nil {
				return err
			}
		}
		return nil
	}
}

// decodeStructArray reads an array-encoded struct. An empty array is the
// zero struct, as vmihailenco/msgpack has it.
func (d *Decoder) decodeStructArray(v reflect.Value, n int, list []*decField) error {
	if n == 0 {
		v.SetZero()
		return nil
	}
	if n != len(list) {
		return ErrArrayStruct
	}
	if err := d.enter(); err != nil {
		return err
	}
	defer d.leave()
	for _, f := range list {
		fv, ok := fieldByIndexAlloc(v, f.index)
		if !ok {
			if err := d.skip(); err != nil {
				return err
			}
			continue
		}
		if err := f.dec(d, fv); err != nil {
			return err
		}
	}
	return nil
}
