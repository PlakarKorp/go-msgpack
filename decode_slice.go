package msgpack

import (
	"fmt"
	"reflect"

	"github.com/PlakarKorp/go-msgpack/msgpcode"
)

var sliceStringPtrType = reflect.TypeOf((*[]string)(nil))

type lenReader interface {
	Len() int
}

func (d *Decoder) remainingLen() (int, bool) {
	if lr, ok := d.r.(lenReader); ok {
		return lr.Len(), true
	}
	return -1, false
}

// DecodeArrayLen decodes array length. Length is -1 when array is nil.
func (d *Decoder) DecodeArrayLen() (int, error) {
	c, err := d.readCode()
	if err != nil {
		return 0, err
	}
	return d.arrayLen(c)
}

func (d *Decoder) arrayLen(c byte) (int, error) {
	if c == msgpcode.Nil {
		return -1, nil
	} else if c >= msgpcode.FixedArrayLow && c <= msgpcode.FixedArrayHigh {
		return int(c & msgpcode.FixedArrayMask), nil
	}
	switch c {
	case msgpcode.Array16:
		n, err := d.uint16()
		return int(n), err
	case msgpcode.Array32:
		return d.uint32Len("array")
	}
	return 0, fmt.Errorf("msgpack: invalid code=%x decoding array length", c)
}

func decodeStringSliceValue(d *Decoder, v reflect.Value) error {
	ptr := v.Addr().Convert(sliceStringPtrType).Interface().(*[]string)
	return d.decodeStringSlicePtr(ptr)
}

func (d *Decoder) decodeStringSlicePtr(ptr *[]string) error {
	n, err := d.DecodeArrayLen()
	if err != nil {
		return err
	}
	if n == -1 {
		return nil
	}

	ss := (*ptr)[:0]
	if ss == nil {
		ss = make([]string, 0, min(n, sliceInitCap))
	}
	for i := 0; i < n; i++ {
		s, err := d.DecodeString()
		if err != nil {
			return err
		}
		ss = append(growSlice(ss, n), s)
	}
	*ptr = ss

	return nil
}

func decodeSliceValue(d *Decoder, v reflect.Value) error {
	n, err := d.DecodeArrayLen()
	if err != nil {
		return err
	}

	if n == -1 {
		v.Set(reflect.Zero(v.Type()))
		return nil
	}
	if n == 0 && v.IsNil() {
		v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		return nil
	}

	if v.Cap() >= n {
		v.Set(v.Slice(0, n))
	} else if v.Len() < v.Cap() {
		v.Set(v.Slice(0, v.Cap()))
	}

	for i := 0; i < n; i++ {
		if i >= v.Len() {
			if i == v.Cap() {
				v.Set(growSliceValue(v, n))
			}
			v.SetLen(i + 1)
		}

		elem := v.Index(i)
		if err := d.DecodeValue(elem); err != nil {
			return err
		}
	}

	return nil
}

func decodeArrayValue(d *Decoder, v reflect.Value) error {
	n, err := d.DecodeArrayLen()
	if err != nil {
		return err
	}

	if n == -1 {
		return nil
	}
	if n > v.Len() {
		return fmt.Errorf("%s len is %d, but msgpack has %d elements", v.Type(), v.Len(), n)
	}

	for i := 0; i < n; i++ {
		sv := v.Index(i)
		if err := d.DecodeValue(sv); err != nil {
			return err
		}
	}

	return nil
}

func (d *Decoder) DecodeSlice() ([]interface{}, error) {
	c, err := d.readCode()
	if err != nil {
		return nil, err
	}
	return d.decodeSlice(c)
}

func (d *Decoder) decodeSlice(c byte) ([]interface{}, error) {
	n, err := d.arrayLen(c)
	if err != nil {
		return nil, err
	}
	if n == -1 {
		return nil, nil
	}

	s := make([]interface{}, 0, min(n, sliceInitCap))
	for i := 0; i < n; i++ {
		v, err := d.decodeInterfaceCond()
		if err != nil {
			return nil, err
		}
		s = append(growSlice(s, n), v)
	}

	return s, nil
}

func (d *Decoder) skipSlice(c byte) error {
	if err := d.enter(); err != nil {
		return err
	}
	defer d.leave()
	n, err := d.arrayLen(c)
	if err != nil {
		return err
	}

	for i := 0; i < n; i++ {
		if err := d.Skip(); err != nil {
			return err
		}
	}

	return nil
}

// growSlice returns s with room for one more element, doubling its capacity
// up to n when it is full; see growSliceValue.
func growSlice[T any](s []T, n int) []T {
	if len(s) < cap(s) {
		return s
	}
	c := min(n, 2*cap(s))
	if c < sliceInitCap {
		c = min(n, sliceInitCap)
	}
	ns := make([]T, len(s), c)
	copy(ns, s)
	return ns
}

// growSliceValue returns a copy of v with twice its capacity, at most n: the
// slice grows only as elements arrive, but without the copies of append,
// which grows large slices by a quarter at a time.
func growSliceValue(v reflect.Value, n int) reflect.Value {
	c := min(n, 2*v.Cap())
	if c < sliceInitCap {
		c = min(n, sliceInitCap)
	}
	s := reflect.MakeSlice(v.Type(), v.Len(), c)
	reflect.Copy(s, v)
	return s
}
