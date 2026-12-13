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
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"sync"
)

// Marshaler is implemented by types that produce their own MessagePack
// encoding. The bytes must hold exactly one valid value; the encoder
// checks it. A type registered with RegisterExt produces the payload of
// its extension instead.
type Marshaler interface {
	MarshalMsgpack() ([]byte, error)
}

// Unmarshaler is implemented by types that decode their own MessagePack
// encoding. The slice is only valid during the call.
type Unmarshaler interface {
	UnmarshalMsgpack([]byte) error
}

// CustomEncoder is implemented by types that write themselves through an
// Encoder. They must write exactly one value; the encoder checks it.
type CustomEncoder interface {
	EncodeMsgpack(*Encoder) error
}

// CustomDecoder is implemented by types that read themselves through a
// Decoder. They must consume exactly one value.
type CustomDecoder interface {
	DecodeMsgpack(*Decoder) error
}

var (
	customEncoderType     = reflect.TypeFor[CustomEncoder]()
	customDecoderType     = reflect.TypeFor[CustomDecoder]()
	marshalerType         = reflect.TypeFor[Marshaler]()
	unmarshalerType       = reflect.TypeFor[Unmarshaler]()
	binaryMarshalerType   = reflect.TypeFor[encoding.BinaryMarshaler]()
	binaryUnmarshalerType = reflect.TypeFor[encoding.BinaryUnmarshaler]()
	textMarshalerType     = reflect.TypeFor[encoding.TextMarshaler]()
	textUnmarshalerType   = reflect.TypeFor[encoding.TextUnmarshaler]()

	codecInterfaces = []reflect.Type{
		customEncoderType, customDecoderType,
		marshalerType, unmarshalerType,
		binaryMarshalerType, binaryUnmarshalerType,
		textMarshalerType, textUnmarshalerType,
	}
)

// RawMessage is an encoded value, kept as is.
type RawMessage []byte

// EncodeMsgpack writes m, or nil when m is empty.
func (m RawMessage) EncodeMsgpack(e *Encoder) error {
	if len(m) == 0 {
		return e.EncodeNil()
	}
	return e.WriteRaw(m)
}

// DecodeMsgpack stores a copy of the next value.
func (m *RawMessage) DecodeMsgpack(d *Decoder) error {
	raw, err := d.DecodeRaw()
	if err != nil {
		return err
	}
	*m = raw
	return nil
}

// RawExt is an extension value. Decoding into an interface yields one for
// extension types that are not registered.
type RawExt struct {
	Type int8
	Data []byte
}

// EncodeMsgpack writes x as an extension.
func (x RawExt) EncodeMsgpack(e *Encoder) error {
	return e.EncodeExt(x.Type, x.Data)
}

// DecodeMsgpack reads an extension of any type.
func (x *RawExt) DecodeMsgpack(d *Decoder) error {
	typ, data, err := d.DecodeExt()
	if err != nil {
		return err
	}
	x.Type, x.Data = typ, data
	return nil
}

type extInfo struct {
	id int8
	// typ is the type passed to RegisterExt, base the type it points to
	// when it is a pointer type.
	typ  reflect.Type
	base reflect.Type
}

var extRegistry struct {
	sync.RWMutex
	byID   map[int8]*extInfo
	byType map[reflect.Type]*extInfo
}

// RegisterExt makes values of value's type encode as extensions of type
// id, with MarshalMsgpack producing the payload and UnmarshalMsgpack
// reading it back. Decoding extension id into an interface yields a value
// of that type. Registering an id again replaces the previous type; id -1
// is the timestamp and cannot be registered.
//
// Register types before encoding or decoding them: registering resets the
// caches of every Encoder and Decoder.
func RegisterExt(id int8, value any) error {
	if id == TimeExtType {
		return errors.New("msgpack: extension type -1 is reserved for timestamps")
	}
	typ := reflect.TypeOf(value)
	if typ == nil {
		return errors.New("msgpack: RegisterExt(nil)")
	}
	base := typ
	if base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	ptr := reflect.PointerTo(base)
	if !base.Implements(marshalerType) && !ptr.Implements(marshalerType) {
		return fmt.Errorf("msgpack: %s does not implement Marshaler", typ)
	}
	if !ptr.Implements(unmarshalerType) {
		return fmt.Errorf("msgpack: %s does not implement Unmarshaler", ptr)
	}

	extRegistry.Lock()
	if extRegistry.byID == nil {
		extRegistry.byID = map[int8]*extInfo{}
		extRegistry.byType = map[reflect.Type]*extInfo{}
	}
	unregisterLocked(id)
	info := &extInfo{id: id, typ: typ, base: base}
	if old, ok := extRegistry.byType[base]; ok {
		delete(extRegistry.byID, old.id)
	}
	extRegistry.byID[id] = info
	extRegistry.byType[base] = info
	extRegistry.Unlock()
	resetCaches()
	return nil
}

// UnregisterExt forgets the type registered for extension id.
func UnregisterExt(id int8) {
	extRegistry.Lock()
	unregisterLocked(id)
	extRegistry.Unlock()
	resetCaches()
}

func unregisterLocked(id int8) {
	if old, ok := extRegistry.byID[id]; ok {
		delete(extRegistry.byType, old.base)
		delete(extRegistry.byID, id)
	}
}

func extByType(t reflect.Type) (*extInfo, bool) {
	extRegistry.RLock()
	defer extRegistry.RUnlock()
	info, ok := extRegistry.byType[t]
	return info, ok
}

func extByID(id int8) (*extInfo, bool) {
	extRegistry.RLock()
	defer extRegistry.RUnlock()
	info, ok := extRegistry.byID[id]
	return info, ok
}

func resetCaches() {
	buildMu.Lock()
	defer buildMu.Unlock()
	encCache.Clear()
	decCache.Clear()
	structCache.Clear()
	structCodecCache.Clear()
}
