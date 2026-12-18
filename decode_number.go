package msgpack

import (
	"fmt"
	"math"
	"reflect"

	"github.com/PlakarKorp/go-msgpack/msgpcode"
)

func (d *Decoder) skipN(n int) error {
	_, err := d.readN(n)
	return err
}

func (d *Decoder) uint8() (uint8, error) {
	c, err := d.readCode()
	if err != nil {
		return 0, err
	}
	return c, nil
}

func (d *Decoder) int8() (int8, error) {
	n, err := d.uint8()
	return int8(n), err
}

func (d *Decoder) uint16() (uint16, error) {
	b, err := d.readN(2)
	if err != nil {
		return 0, err
	}
	return (uint16(b[0]) << 8) | uint16(b[1]), nil
}

func (d *Decoder) int16() (int16, error) {
	n, err := d.uint16()
	return int16(n), err
}

func (d *Decoder) uint32() (uint32, error) {
	b, err := d.readN(4)
	if err != nil {
		return 0, err
	}
	n := (uint32(b[0]) << 24) |
		(uint32(b[1]) << 16) |
		(uint32(b[2]) << 8) |
		uint32(b[3])
	return n, nil
}

// uint32Len reads a 32-bit length, rejecting it if it would overflow an
// int, as it can on 32-bit platforms.
func (d *Decoder) uint32Len(what string) (int, error) {
	n, err := d.uint32()
	if err != nil {
		return 0, err
	}
	if int(n) < 0 {
		return 0, fmt.Errorf("msgpack: %s length %d overflows int", what, n)
	}
	return int(n), nil
}

func (d *Decoder) int32() (int32, error) {
	n, err := d.uint32()
	return int32(n), err
}

func (d *Decoder) uint64() (uint64, error) {
	b, err := d.readN(8)
	if err != nil {
		return 0, err
	}
	n := (uint64(b[0]) << 56) |
		(uint64(b[1]) << 48) |
		(uint64(b[2]) << 40) |
		(uint64(b[3]) << 32) |
		(uint64(b[4]) << 24) |
		(uint64(b[5]) << 16) |
		(uint64(b[6]) << 8) |
		uint64(b[7])
	return n, nil
}

func (d *Decoder) int64() (int64, error) {
	n, err := d.uint64()
	return int64(n), err
}

// DecodeUint64 decodes msgpack int8/16/32/64 and uint8/16/32/64
// into Go uint64.
func (d *Decoder) DecodeUint64() (uint64, error) {
	return d.decodeUint64("uint64")
}

// decodeUint64 is DecodeUint64 for a number decoded into typ, which names it
// in the error if the number is negative.
func (d *Decoder) decodeUint64(typ interface{}) (uint64, error) {
	c, err := d.readCode()
	if err != nil {
		return 0, err
	}
	return d.uint(c, typ)
}

func (d *Decoder) uint(c byte, typ interface{}) (uint64, error) {
	if c == msgpcode.Nil {
		return 0, nil
	}
	if msgpcode.IsFixedNum(c) {
		return nonNegative(int64(int8(c)), nil, typ)
	}
	switch c {
	case msgpcode.Uint8:
		n, err := d.uint8()
		return uint64(n), err
	case msgpcode.Int8:
		n, err := d.int8()
		return nonNegative(int64(n), err, typ)
	case msgpcode.Uint16:
		n, err := d.uint16()
		return uint64(n), err
	case msgpcode.Int16:
		n, err := d.int16()
		return nonNegative(int64(n), err, typ)
	case msgpcode.Uint32:
		n, err := d.uint32()
		return uint64(n), err
	case msgpcode.Int32:
		n, err := d.int32()
		return nonNegative(int64(n), err, typ)
	case msgpcode.Uint64:
		return d.uint64()
	case msgpcode.Int64:
		n, err := d.int64()
		return nonNegative(n, err, typ)
	}
	return 0, fmt.Errorf("msgpack: invalid code=%x decoding uint64", c)
}

// DecodeInt64 decodes msgpack int8/16/32/64 and uint8/16/32/64
// into Go int64.
func (d *Decoder) DecodeInt64() (int64, error) {
	c, err := d.readCode()
	if err != nil {
		return 0, err
	}
	return d.int(c)
}

func (d *Decoder) int(c byte) (int64, error) {
	if c == msgpcode.Nil {
		return 0, nil
	}
	if msgpcode.IsFixedNum(c) {
		return int64(int8(c)), nil
	}
	switch c {
	case msgpcode.Uint8:
		n, err := d.uint8()
		return int64(n), err
	case msgpcode.Int8:
		n, err := d.uint8()
		return int64(int8(n)), err
	case msgpcode.Uint16:
		n, err := d.uint16()
		return int64(n), err
	case msgpcode.Int16:
		n, err := d.uint16()
		return int64(int16(n)), err
	case msgpcode.Uint32:
		n, err := d.uint32()
		return int64(n), err
	case msgpcode.Int32:
		n, err := d.uint32()
		return int64(int32(n)), err
	case msgpcode.Uint64:
		n, err := d.uint64()
		if err == nil && n > math.MaxInt64 {
			return 0, overflowError(n, "int64")
		}
		return int64(n), err
	case msgpcode.Int64:
		return d.int64()
	}
	return 0, fmt.Errorf("msgpack: invalid code=%x decoding int64", c)
}

// overflowError reports a number that does not fit the Go type it is decoded
// into.  Truncating it would hand the caller a different number.
func overflowError(n interface{}, typ interface{}) error {
	return fmt.Errorf("msgpack: number %v overflows %v", n, typ)
}

// nonNegative returns n as a uint64, or an error if it is negative.
func nonNegative(n int64, err error, typ interface{}) (uint64, error) {
	if err == nil && n < 0 {
		return 0, overflowError(n, typ)
	}
	return uint64(n), err
}

// DecodeFloat32 decodes msgpack float32/64 into Go float32.
func (d *Decoder) DecodeFloat32() (float32, error) {
	c, err := d.readCode()
	if err != nil {
		return 0, err
	}
	return d.float32(c)
}

func (d *Decoder) float32(c byte) (float32, error) {
	switch c {
	case msgpcode.Float:
		n, err := d.uint32()
		if err != nil {
			return 0, err
		}
		return math.Float32frombits(n), nil
	case msgpcode.Double:
		n, err := d.uint64()
		if err != nil {
			return 0, err
		}
		f := math.Float64frombits(n)
		if math.Abs(f) > math.MaxFloat32 && !math.IsInf(f, 0) {
			return 0, overflowError(f, "float32")
		}
		return float32(f), nil
	}
	// A uint64 above MaxInt64 fits in a float. int64(n) would flip the sign.
	if c == msgpcode.Uint64 {
		n, err := d.uint64()
		if err != nil {
			return 0, err
		}
		return float32(n), nil
	}

	n, err := d.int(c)
	if err != nil {
		return 0, fmt.Errorf("msgpack: invalid code=%x decoding float32", c)
	}
	return float32(n), nil
}

// DecodeFloat64 decodes msgpack float32/64 into Go float64.
func (d *Decoder) DecodeFloat64() (float64, error) {
	c, err := d.readCode()
	if err != nil {
		return 0, err
	}
	return d.float64(c)
}

func (d *Decoder) float64(c byte) (float64, error) {
	switch c {
	case msgpcode.Float:
		n, err := d.float32(c)
		if err != nil {
			return 0, err
		}
		return float64(n), nil
	case msgpcode.Double:
		n, err := d.uint64()
		if err != nil {
			return 0, err
		}
		return math.Float64frombits(n), nil
	case msgpcode.Uint64:
		// A uint64 above MaxInt64 fits in a float. int64(n) would flip the sign.
		n, err := d.uint64()
		if err != nil {
			return 0, err
		}
		return float64(n), nil
	}

	n, err := d.int(c)
	if err != nil {
		return 0, fmt.Errorf("msgpack: invalid code=%x decoding float32", c)
	}
	return float64(n), nil
}

func (d *Decoder) DecodeUint() (uint, error) {
	n, err := d.decodeUint64("uint")
	if err == nil && n > math.MaxUint {
		return 0, overflowError(n, "uint")
	}
	return uint(n), err
}

func (d *Decoder) DecodeUint8() (uint8, error) {
	n, err := d.decodeUint64("uint8")
	if err == nil && n > math.MaxUint8 {
		return 0, overflowError(n, "uint8")
	}
	return uint8(n), err
}

func (d *Decoder) DecodeUint16() (uint16, error) {
	n, err := d.decodeUint64("uint16")
	if err == nil && n > math.MaxUint16 {
		return 0, overflowError(n, "uint16")
	}
	return uint16(n), err
}

func (d *Decoder) DecodeUint32() (uint32, error) {
	n, err := d.decodeUint64("uint32")
	if err == nil && n > math.MaxUint32 {
		return 0, overflowError(n, "uint32")
	}
	return uint32(n), err
}

func (d *Decoder) DecodeInt() (int, error) {
	n, err := d.DecodeInt64()
	if err == nil && (n < math.MinInt || n > math.MaxInt) {
		return 0, overflowError(n, "int")
	}
	return int(n), err
}

func (d *Decoder) DecodeInt8() (int8, error) {
	n, err := d.DecodeInt64()
	if err == nil && (n < math.MinInt8 || n > math.MaxInt8) {
		return 0, overflowError(n, "int8")
	}
	return int8(n), err
}

func (d *Decoder) DecodeInt16() (int16, error) {
	n, err := d.DecodeInt64()
	if err == nil && (n < math.MinInt16 || n > math.MaxInt16) {
		return 0, overflowError(n, "int16")
	}
	return int16(n), err
}

func (d *Decoder) DecodeInt32() (int32, error) {
	n, err := d.DecodeInt64()
	if err == nil && (n < math.MinInt32 || n > math.MaxInt32) {
		return 0, overflowError(n, "int32")
	}
	return int32(n), err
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

func decodeInt64Value(d *Decoder, v reflect.Value) error {
	n, err := d.DecodeInt64()
	if err != nil {
		return err
	}
	if v.OverflowInt(n) {
		return overflowError(n, v.Type())
	}
	v.SetInt(n)
	return nil
}

func decodeUint64Value(d *Decoder, v reflect.Value) error {
	n, err := d.decodeUint64(v.Type())
	if err != nil {
		return err
	}
	if v.OverflowUint(n) {
		return overflowError(n, v.Type())
	}
	v.SetUint(n)
	return nil
}
