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
	"fmt"
	"io"
	"math"
	"reflect"
)

// DecodeInterface reads the next value into the Go type that matches its
// format, as vmihailenco/msgpack does:
//
//   - nil, bool, string ([]byte for a bin) and float32 or float64;
//   - integers keep the width of their format: int8 to int64 for fixints
//     and the signed formats, uint8 to uint64 for the unsigned ones;
//   - arrays decode to []any, maps to map[string]any when every key is a
//     str, bin or nil, and to map[any]any otherwise;
//   - timestamps decode to time.Time, registered extensions to their type,
//     other extensions to RawExt.
func (d *Decoder) DecodeInterface() (any, error) {
	return d.interfaceValue(false)
}

// DecodeInterfaceLoose is DecodeInterface with integers decoded as int64,
// or uint64 for the unsigned formats, floats as float64 and bins as
// strings.
func (d *Decoder) DecodeInterfaceLoose() (any, error) {
	return d.interfaceValue(true)
}

func (d *Decoder) decodeInterface() (any, error) {
	return d.interfaceValue(d.flags&flagLooseInterface != 0)
}

func (d *Decoder) interfaceValue(loose bool) (any, error) {
	c, err := d.first()
	if err != nil {
		return nil, err
	}
	switch {
	case c <= CodePosFixIntMax:
		if loose {
			return int64(c), nil
		}
		return int8(c), nil
	case c >= CodeNegFixIntMin:
		if loose {
			return int64(int8(c)), nil
		}
		return int8(c), nil
	case c&0xe0 == CodeFixStr:
		b, err := d.readN(int(c & 0x1f))
		return string(b), err
	case c&0xf0 == CodeFixArray:
		return d.interfaceSlice(int(c&0x0f), loose)
	case c&0xf0 == CodeFixMap:
		return d.interfaceMap(int(c&0x0f), loose)
	}

	switch c {
	case CodeNil:
		return nil, nil
	case CodeFalse:
		return false, nil
	case CodeTrue:
		return true, nil
	case CodeFloat32:
		x, err := d.read4()
		if loose {
			return float64(math.Float32frombits(x)), err
		}
		return math.Float32frombits(x), err
	case CodeFloat64:
		x, err := d.read8()
		return math.Float64frombits(x), err
	case CodeUint8, CodeUint16, CodeUint32, CodeUint64, CodeInt8, CodeInt16, CodeInt32, CodeInt64:
		n, _, err := d.integer(c)
		if err != nil {
			return nil, err
		}
		return typedInt(c, n, loose), nil
	case CodeStr8, CodeStr16, CodeStr32:
		b, err := d.rawBytes(c, stringType)
		return string(b), err
	case CodeBin8, CodeBin16, CodeBin32:
		b, err := d.rawBytes(c, bytesType)
		if err != nil {
			return nil, err
		}
		if loose {
			return string(b), nil
		}
		return bytes.Clone(b), nil
	case CodeArray16, CodeArray32:
		n, err := d.arrayLen(c)
		if err != nil {
			return nil, err
		}
		return d.interfaceSlice(n, loose)
	case CodeMap16, CodeMap32:
		n, err := d.mapLen(c)
		if err != nil {
			return nil, err
		}
		return d.interfaceMap(n, loose)
	case CodeFixExt1, CodeFixExt2, CodeFixExt4, CodeFixExt8, CodeFixExt16, CodeExt8, CodeExt16, CodeExt32:
		return d.interfaceExt(c)
	}
	return nil, ErrInvalidCode
}

func typedInt(c byte, n uint64, loose bool) any {
	if loose {
		if c <= CodeUint64 {
			return n
		}
		return int64(n)
	}
	switch c {
	case CodeUint8:
		return uint8(n)
	case CodeUint16:
		return uint16(n)
	case CodeUint32:
		return uint32(n)
	case CodeUint64:
		return n
	case CodeInt8:
		return int8(n)
	case CodeInt16:
		return int16(n)
	case CodeInt32:
		return int32(n)
	}
	return int64(n)
}

func (d *Decoder) interfaceSlice(n int, loose bool) ([]any, error) {
	hint, err := d.capHint(n, 1)
	if err != nil {
		return nil, err
	}
	if err := d.enter(); err != nil {
		return nil, err
	}
	defer d.leave()
	s := make([]any, 0, hint)
	for i := 0; i < n; i++ {
		v, err := d.interfaceValue(loose)
		if err != nil {
			return nil, err
		}
		s = append(s, v)
	}
	return s, nil
}

// interfaceMap builds a map[string]any, switching to map[any]any at the
// first key that is not a str, bin or nil.
func (d *Decoder) interfaceMap(n int, loose bool) (any, error) {
	hint, err := d.capHint(n, 2)
	if err != nil {
		return nil, err
	}
	if err := d.enter(); err != nil {
		return nil, err
	}
	defer d.leave()
	m := make(map[string]any, hint)
	var um map[any]any
	for i := 0; i < n; i++ {
		c, err := d.peek()
		if err != nil {
			return nil, err
		}
		if um == nil && (c == CodeNil || TypeOf(c) == StrType || TypeOf(c) == BinType) {
			d.pos++
			k, err := d.rawBytes(c, stringType)
			if err != nil {
				return nil, err
			}
			ks := string(k)
			v, err := d.interfaceValue(loose)
			if err != nil {
				return nil, err
			}
			m[ks] = v
			continue
		}
		if um == nil {
			um = make(map[any]any, len(m)+min(n-i, hint))
			for k, v := range m {
				um[k] = v
			}
		}
		k, err := d.interfaceValue(loose)
		if err != nil {
			return nil, err
		}
		if !reflect.ValueOf(k).Comparable() {
			return nil, fmt.Errorf("msgpack: map key of type %T is not hashable", k)
		}
		v, err := d.interfaceValue(loose)
		if err != nil {
			return nil, err
		}
		um[k] = v
	}
	if um != nil {
		return um, nil
	}
	return m, nil
}

func (d *Decoder) interfaceExt(c byte) (any, error) {
	typ, n, err := d.extHeader(c)
	if err != nil {
		return nil, err
	}
	data, err := d.readN(n)
	if err != nil {
		return nil, err
	}
	if typ == TimeExtType {
		t, ok := parseTime(data)
		if !ok {
			return nil, &DecodeError{Code: c, Type: timeType, Reason: "invalid timestamp"}
		}
		return t, nil
	}
	info, ok := extByID(typ)
	if !ok {
		return RawExt{Type: typ, Data: bytes.Clone(data)}, nil
	}
	p := reflect.New(info.base)
	if err := p.Interface().(Unmarshaler).UnmarshalMsgpack(bytes.Clone(data)); err != nil {
		return nil, err
	}
	if info.typ.Kind() == reflect.Pointer {
		return p.Interface(), nil
	}
	return p.Elem().Interface(), nil
}

// DecodeMap reads a map with str keys; nil reads as a nil map.
func (d *Decoder) DecodeMap() (map[string]any, error) {
	var m map[string]any
	err := d.Decode(&m)
	return m, err
}

// DecodeUntypedMap reads a map with keys of any hashable type.
func (d *Decoder) DecodeUntypedMap() (map[any]any, error) {
	var m map[any]any
	err := d.Decode(&m)
	return m, err
}

// DecodeSlice reads an array; nil reads as a nil slice.
func (d *Decoder) DecodeSlice() ([]any, error) {
	var s []any
	err := d.Decode(&s)
	return s, err
}

// Skip consumes the next value.
func (d *Decoder) Skip() error {
	if err := d.start(); err != nil {
		return err
	}
	return d.skip()
}

// skip walks values without recursion: pending counts the values still to
// consume, so no input can exhaust the stack.
func (d *Decoder) skip() error {
	pending := uint64(1)
	for pending > 0 {
		pending--
		c, err := d.readCode()
		if err != nil {
			return err
		}
		var n uint64
		switch {
		case c <= CodePosFixIntMax, c >= CodeNegFixIntMin:
			continue
		case c&0xe0 == CodeFixStr:
			n = uint64(c & 0x1f)
		case c&0xf0 == CodeFixArray:
			pending += uint64(c & 0x0f)
			continue
		case c&0xf0 == CodeFixMap:
			pending += 2 * uint64(c&0x0f)
			continue
		default:
			n, pending, err = d.skipSized(c, pending)
			if err != nil {
				return err
			}
		}
		if err := d.discard(n); err != nil {
			return err
		}
		if d.r == nil && pending > uint64(len(d.buf)-d.pos) {
			return io.ErrUnexpectedEOF
		}
		// no input holds that many values; saturate rather than wrap
		pending = min(pending, 1<<62)
	}
	return nil
}

// skipSized handles the formats from 0xc0 to 0xdf: it returns the payload
// bytes to discard and the new count of pending values.
func (d *Decoder) skipSized(c byte, pending uint64) (uint64, uint64, error) {
	switch c {
	case CodeNil, CodeFalse, CodeTrue:
		return 0, pending, nil
	case CodeUint8, CodeInt8:
		return 1, pending, nil
	case CodeUint16, CodeInt16:
		return 2, pending, nil
	case CodeUint32, CodeInt32, CodeFloat32:
		return 4, pending, nil
	case CodeUint64, CodeInt64, CodeFloat64:
		return 8, pending, nil
	case CodeFixExt1, CodeFixExt2, CodeFixExt4, CodeFixExt8, CodeFixExt16, CodeExt8, CodeExt16, CodeExt32:
		n, err := d.extLen(c)
		return uint64(n) + 1, pending, err
	case CodeArray16, CodeArray32:
		n, err := d.arrayLen(c)
		return 0, pending + uint64(n), err
	case CodeMap16, CodeMap32:
		n, err := d.mapLen(c)
		return 0, pending + 2*uint64(n), err
	}
	n, err := d.bytesLen(c)
	if err == errNotBytes {
		return 0, pending, ErrInvalidCode
	}
	return uint64(n), pending, err
}

// discard consumes n bytes, without holding them all in memory when they
// come from a reader and no raw capture is in progress.
func (d *Decoder) discard(n uint64) error {
	for n > 0 {
		step := n
		if avail := uint64(len(d.buf) - d.pos); step > avail {
			if d.r == nil {
				return io.ErrUnexpectedEOF
			}
			if d.mark < 0 {
				step = max(min(step, maxGrowth), 1)
			}
			if step > math.MaxInt32 {
				step = math.MaxInt32
			}
			if err := d.need(int(step)); err != nil {
				return err
			}
		}
		d.pos += int(step)
		n -= step
	}
	return nil
}

// DecodeRaw returns a copy of the bytes of the next value.
func (d *Decoder) DecodeRaw() (RawMessage, error) {
	b, err := d.raw()
	if err != nil {
		return nil, err
	}
	return bytes.Clone(b), nil
}

// raw consumes the next value and returns its bytes, valid until the next
// read.
func (d *Decoder) raw() ([]byte, error) {
	if err := d.start(); err != nil {
		return nil, err
	}
	saved := d.mark
	d.mark = d.pos
	err := d.skip()
	start := d.mark
	d.mark = saved
	if err != nil {
		return nil, err
	}
	return d.buf[start:d.pos], nil
}

// validate returns the length of the value at the start of b, or why it
// is not one.
func validate(b []byte) (int, error) {
	d := Decoder{buf: b, mark: -1}
	if err := d.skip(); err != nil {
		return 0, err
	}
	return d.pos, nil
}

// Valid reports whether b holds exactly one well-formed value.
func Valid(b []byte) bool {
	n, err := validate(b)
	return err == nil && n == len(b)
}
