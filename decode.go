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
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sync"
	"time"
)

const (
	flagLooseInterface uint8 = 1 << iota
	flagDisallowUnknown
)

const (
	// readChunk is the smallest read from an io.Reader that is not a
	// ByteScanner.
	readChunk = 4096
	// firstChunk is the first read of a fresh Decoder.
	firstChunk = 512
	// maxGrowth bounds how much the input buffer grows ahead of the bytes
	// actually received, so that a length claimed by the input costs
	// memory only once the input delivers it.
	maxGrowth = 64 << 10
	// maxPrealloc bounds the elements allocated ahead of a container
	// read from an io.Reader.
	maxPrealloc = 1024
)

// Decoder reads MessagePack values from an io.Reader or a byte slice.
//
// Memory use is bounded by the input actually read, whatever lengths it
// claims, and nesting by SetMaxDepth. Decoding never panics on malformed
// input.
//
// Reading from an io.ByteScanner, a bufio.Reader or bytes.Reader for
// instance, consumes exactly the bytes of each value. Reading from any
// other io.Reader may consume more, which the next Decode uses: read the
// rest of the stream through Buffered. A Decoder is not safe for
// concurrent use.
type Decoder struct {
	r        io.Reader
	br       io.ByteReader // r when it is an io.ByteScanner, read exactly
	buf      []byte
	pos      int
	mark     int
	nest     int
	depth    int
	maxDepth int
	flags    uint8
	tag      string
}

// NewDecoder returns a Decoder reading from r.
func NewDecoder(r io.Reader) *Decoder {
	d := &Decoder{}
	d.Reset(r)
	return d
}

// NewDecoderBytes returns a Decoder reading the values in b.
func NewDecoderBytes(b []byte) *Decoder {
	d := &Decoder{}
	d.ResetBytes(b)
	return d
}

func (d *Decoder) resetOptions() {
	d.pos = 0
	d.mark = -1
	d.nest = 0
	d.depth = 0
	d.maxDepth = DefaultMaxDepth
	d.flags = 0
	d.tag = ""
}

// Reset discards any state and options, making d read from r.
func (d *Decoder) Reset(r io.Reader) {
	if d.r == nil {
		// the buffer is the slice given to ResetBytes: the caller's, not
		// one to read into
		d.buf = nil
	}
	d.resetOptions()
	d.r = r
	d.br = nil
	if bs, ok := r.(io.ByteScanner); ok {
		d.br = bs
	}
	if d.buf != nil && cap(d.buf) <= maxGrowth {
		d.buf = d.buf[:0]
	} else {
		d.buf = nil
	}
}

// ResetBytes discards any state and options, making d read the values in
// b. The Decoder does not modify b, and decoded values do not share its
// memory.
func (d *Decoder) ResetBytes(b []byte) {
	d.resetOptions()
	d.r = nil
	d.br = nil
	d.buf = b
}

// UseLooseInterfaceDecoding makes values decoded into an interface use
// int64, uint64, float64 and string rather than the exact type of the
// encoded value.
func (d *Decoder) UseLooseInterfaceDecoding(on bool) {
	d.setFlag(flagLooseInterface, on)
}

// DisallowUnknownFields makes decoding into a struct fail on a key that
// names none of its fields.
func (d *Decoder) DisallowUnknownFields(on bool) {
	d.setFlag(flagDisallowUnknown, on)
}

// SetCustomStructTag names a struct tag read when a field has no msgpack
// tag.
func (d *Decoder) SetCustomStructTag(tag string) {
	d.tag = tag
}

// SetMaxDepth sets the nesting limit. A value below one restores
// DefaultMaxDepth.
func (d *Decoder) SetMaxDepth(n int) {
	if n < 1 {
		n = DefaultMaxDepth
	}
	d.maxDepth = n
}

func (d *Decoder) setFlag(f uint8, on bool) {
	if on {
		d.flags |= f
	} else {
		d.flags &^= f
	}
}

// Buffered returns a reader of the rest of the input: the bytes d read
// ahead, then the underlying reader.
func (d *Decoder) Buffered() io.Reader {
	rest := bytes.NewReader(d.buf[d.pos:])
	if d.r == nil {
		return rest
	}
	return io.MultiReader(rest, d.r)
}

var decoderPool = sync.Pool{New: func() any { return &Decoder{} }}

// Unmarshal decodes the first value in data into v, which must be a
// non-nil pointer. Bytes after that value are ignored, as
// vmihailenco/msgpack does.
func Unmarshal(data []byte, v any) error {
	d := decoderPool.Get().(*Decoder)
	d.ResetBytes(data)
	err := d.Decode(v)
	d.buf = nil
	decoderPool.Put(d)
	return err
}

// fill makes n bytes available from d.pos. It returns io.EOF when the
// reader ends before any byte, io.ErrUnexpectedEOF when it ends later.
func (d *Decoder) fill(n int) error {
	if d.r == nil {
		if d.pos == len(d.buf) {
			return io.EOF
		}
		return io.ErrUnexpectedEOF
	}
	// drop what was consumed, unless a raw capture still needs it
	keep := d.pos
	if d.mark >= 0 && d.mark < keep {
		keep = d.mark
	}
	if keep > 0 {
		m := copy(d.buf, d.buf[keep:])
		d.buf = d.buf[:m]
		d.pos -= keep
		if d.mark >= 0 {
			d.mark -= keep
		}
	}
	got := len(d.buf) - d.pos
	empty := 0
	for {
		// small values from a fresh Decoder should not pay for a whole
		// chunk: start small and double
		chunk := min(readChunk, max(firstChunk, 2*cap(d.buf)))
		missing := n - got
		want := missing
		if d.br == nil && want < chunk {
			want = chunk
		}
		if room := cap(d.buf) - len(d.buf); room < want && room < chunk {
			grow := min(max(want, chunk), len(d.buf)+maxGrowth)
			if d.mark >= 0 {
				// a capture is held whole and its length is not known:
				// a chunk at a time would copy it over and over
				grow = max(grow, len(d.buf))
			}
			nb := make([]byte, len(d.buf), len(d.buf)+grow)
			copy(nb, d.buf)
			d.buf = nb
		}
		end := len(d.buf) + min(want, cap(d.buf)-len(d.buf))
		m, err := d.r.Read(d.buf[len(d.buf):end])
		if m < 0 || m > end-len(d.buf) {
			return errBadRead
		}
		d.buf = d.buf[:len(d.buf)+m]
		got += m
		if got >= n {
			return nil
		}
		if err != nil {
			if err == io.EOF && got > 0 {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if m == 0 {
			if empty++; empty >= 100 {
				return io.ErrNoProgress
			}
		}
	}
}

var errBadRead = errors.New("msgpack: reader returned an invalid count")

// need is fill for the middle of a value, where any end is unexpected.
func (d *Decoder) need(n int) error {
	if len(d.buf)-d.pos >= n {
		return nil
	}
	if err := d.fill(n); err != nil {
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	return nil
}

func (d *Decoder) readCode() (byte, error) {
	if d.pos < len(d.buf) {
		c := d.buf[d.pos]
		d.pos++
		return c, nil
	}
	// unless a raw capture needs the byte in d.buf, skip the buffering
	if d.br != nil && d.mark < 0 {
		c, err := d.br.ReadByte()
		if err == io.EOF {
			return 0, io.ErrUnexpectedEOF
		}
		return c, err
	}
	if err := d.need(1); err != nil {
		return 0, err
	}
	c := d.buf[d.pos]
	d.pos++
	return c, nil
}

// readN returns the next n bytes. They stay valid until the next read.
func (d *Decoder) readN(n int) ([]byte, error) {
	if err := d.need(n); err != nil {
		return nil, err
	}
	b := d.buf[d.pos : d.pos+n]
	d.pos += n
	return b, nil
}

func (d *Decoder) read1() (uint8, error) {
	return d.readCode()
}

func (d *Decoder) read2() (uint16, error) {
	b, err := d.readN(2)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(b), nil
}

func (d *Decoder) read4() (uint32, error) {
	b, err := d.readN(4)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b), nil
}

// len32 reads a 32-bit length.
func (d *Decoder) len32() (int, error) {
	n, err := d.read4()
	if err != nil {
		return 0, err
	}
	return lengthOf(n)
}

func (d *Decoder) read8() (uint64, error) {
	b, err := d.readN(8)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(b), nil
}

// start makes the first byte of a value available. The input may end
// cleanly, with io.EOF, only before a top-level value: not inside a
// container or a CustomDecoder.
func (d *Decoder) start() error {
	if d.pos < len(d.buf) {
		return nil
	}
	if d.nest > 0 || d.depth > 0 {
		return d.need(1)
	}
	return d.fill(1)
}

// first reads the code of a value, with the io.EOF of start.
func (d *Decoder) first() (byte, error) {
	if err := d.start(); err != nil {
		return 0, err
	}
	return d.readCode()
}

// PeekCode returns the format byte of the next value without consuming it.
func (d *Decoder) PeekCode() (byte, error) {
	if err := d.start(); err != nil {
		return 0, err
	}
	return d.buf[d.pos], nil
}

func (d *Decoder) peek() (byte, error) {
	if err := d.need(1); err != nil {
		return 0, err
	}
	return d.buf[d.pos], nil
}

func (d *Decoder) enter() error {
	d.depth++
	if d.depth > d.maxDepth {
		d.depth--
		return ErrMaxDepth
	}
	return nil
}

func (d *Decoder) leave() {
	d.depth--
}

// capHint bounds the elements to allocate ahead for a container of n
// elements each at least size bytes long. From a byte slice it also
// rejects a length the remaining input cannot hold.
//
// Nested containers are open at the same time, and each may claim all
// that is left of the input: the allowance halves at each level, so that
// together they allocate ahead less than twice what the outermost may.
func (d *Decoder) capHint(n, size int) (int, error) {
	limit := maxPrealloc
	if d.r == nil {
		limit = (len(d.buf) - d.pos) / size
		if n > limit {
			return 0, io.ErrUnexpectedEOF
		}
	}
	return min(n, limit>>d.depth), nil
}

// Decode decodes the next value into v, which must be a non-nil pointer.
// It returns io.EOF when the input ends before the value starts.
func (d *Decoder) Decode(v any) error {
	if err := d.start(); err != nil {
		return err
	}
	var err error
	switch v := v.(type) {
	case *string:
		if v != nil {
			*v, err = d.DecodeString()
			return err
		}
	case *[]byte:
		if v != nil {
			*v, err = d.DecodeBytes()
			return err
		}
	case *int:
		if v != nil {
			*v, err = d.DecodeInt()
			return err
		}
	case *int64:
		if v != nil {
			*v, err = d.DecodeInt64()
			return err
		}
	case *uint64:
		if v != nil {
			*v, err = d.DecodeUint64()
			return err
		}
	case *bool:
		if v != nil {
			*v, err = d.DecodeBool()
			return err
		}
	case *any:
		// a pointer already in *v is decoded into, by the reflect path
		if v != nil && *v == nil {
			*v, err = d.decodeInterface()
			return err
		}
	case *time.Time:
		if v != nil {
			*v, err = d.DecodeTime()
			return err
		}
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("msgpack: Decode needs a non-nil pointer, got %T", v)
	}
	return d.decodeValue(rv.Elem())
}

// DecodeMulti decodes the next values into each of v in turn.
func (d *Decoder) DecodeMulti(v ...any) error {
	for _, vv := range v {
		if err := d.Decode(vv); err != nil {
			return err
		}
	}
	return nil
}

// DecodeValue decodes the next value into v, which must be settable.
func (d *Decoder) DecodeValue(v reflect.Value) error {
	if !v.CanSet() {
		return errors.New("msgpack: DecodeValue needs a settable value")
	}
	return d.decodeValue(v)
}

func (d *Decoder) decodeValue(v reflect.Value) error {
	return decoderOf(v.Type(), d.tag)(d, v)
}

// DecodeNil reads a nil.
func (d *Decoder) DecodeNil() error {
	c, err := d.first()
	if err != nil {
		return err
	}
	if c != CodeNil {
		return &DecodeError{Code: c, Type: nil, Reason: "expected nil"}
	}
	return nil
}

// DecodeBool reads a boolean; nil reads as false.
func (d *Decoder) DecodeBool() (bool, error) {
	c, err := d.first()
	if err != nil {
		return false, err
	}
	switch c {
	case CodeTrue:
		return true, nil
	case CodeFalse, CodeNil:
		return false, nil
	}
	return false, &DecodeError{Code: c, Type: boolType}
}

var (
	boolType         = reflect.TypeFor[bool]()
	int64Type        = reflect.TypeFor[int64]()
	uint64Type       = reflect.TypeFor[uint64]()
	float64Type      = reflect.TypeFor[float64]()
	stringType       = reflect.TypeFor[string]()
	bytesType        = reflect.TypeFor[[]byte]()
	mapStringAnyType = reflect.TypeFor[map[string]any]()
)

// integer reads the integer starting with c. Signed formats return the
// bits of an int64, the others an unsigned value. Nil reads as zero, as
// vmihailenco/msgpack does.
func (d *Decoder) integer(c byte) (n uint64, signed bool, err error) {
	switch {
	case c <= CodePosFixIntMax:
		return uint64(c), false, nil
	case c >= CodeNegFixIntMin:
		return uint64(int64(int8(c))), true, nil
	}
	switch c {
	case CodeNil:
		return 0, false, nil
	case CodeUint8:
		x, err := d.read1()
		return uint64(x), false, err
	case CodeUint16:
		x, err := d.read2()
		return uint64(x), false, err
	case CodeUint32:
		x, err := d.read4()
		return uint64(x), false, err
	case CodeUint64:
		x, err := d.read8()
		return x, false, err
	case CodeInt8:
		x, err := d.read1()
		return uint64(int64(int8(x))), true, err
	case CodeInt16:
		x, err := d.read2()
		return uint64(int64(int16(x))), true, err
	case CodeInt32:
		x, err := d.read4()
		return uint64(int64(int32(x))), true, err
	case CodeInt64:
		x, err := d.read8()
		return x, true, err
	}
	return 0, false, errNotInteger
}

var errNotInteger = errors.New("not an integer")

// decodeInt reads an integer that must fit in bits bits, signed.
func (d *Decoder) decodeInt(bits int, t reflect.Type) (int64, error) {
	c, err := d.first()
	if err != nil {
		return 0, err
	}
	n, signed, err := d.integer(c)
	if err == errNotInteger {
		return 0, &DecodeError{Code: c, Type: t}
	}
	if err != nil {
		return 0, err
	}
	x := int64(n)
	if !signed && n > math.MaxInt64 {
		return 0, &DecodeError{Code: c, Type: t, Reason: "overflow"}
	}
	if bits < 64 && (x < -1<<(bits-1) || x > 1<<(bits-1)-1) {
		return 0, &DecodeError{Code: c, Type: t, Reason: "overflow"}
	}
	return x, nil
}

// decodeUint reads an integer that must fit in bits bits, unsigned.
func (d *Decoder) decodeUint(bits int, t reflect.Type) (uint64, error) {
	c, err := d.first()
	if err != nil {
		return 0, err
	}
	n, signed, err := d.integer(c)
	if err == errNotInteger {
		return 0, &DecodeError{Code: c, Type: t}
	}
	if err != nil {
		return 0, err
	}
	if signed && int64(n) < 0 {
		return 0, &DecodeError{Code: c, Type: t, Reason: "negative value"}
	}
	if bits < 64 && n > 1<<bits-1 {
		return 0, &DecodeError{Code: c, Type: t, Reason: "overflow"}
	}
	return n, nil
}

// DecodeInt reads an integer that fits an int.
func (d *Decoder) DecodeInt() (int, error) {
	n, err := d.decodeInt(strconvIntSize, intType)
	return int(n), err
}

// DecodeInt8 reads an integer that fits an int8.
func (d *Decoder) DecodeInt8() (int8, error) {
	n, err := d.decodeInt(8, int8Type)
	return int8(n), err
}

// DecodeInt16 reads an integer that fits an int16.
func (d *Decoder) DecodeInt16() (int16, error) {
	n, err := d.decodeInt(16, int16Type)
	return int16(n), err
}

// DecodeInt32 reads an integer that fits an int32.
func (d *Decoder) DecodeInt32() (int32, error) {
	n, err := d.decodeInt(32, int32Type)
	return int32(n), err
}

// DecodeInt64 reads an integer that fits an int64.
func (d *Decoder) DecodeInt64() (int64, error) {
	return d.decodeInt(64, int64Type)
}

// DecodeUint reads an integer that fits a uint.
func (d *Decoder) DecodeUint() (uint, error) {
	n, err := d.decodeUint(strconvIntSize, uintType)
	return uint(n), err
}

// DecodeUint8 reads an integer that fits a uint8.
func (d *Decoder) DecodeUint8() (uint8, error) {
	n, err := d.decodeUint(8, uint8Type)
	return uint8(n), err
}

// DecodeUint16 reads an integer that fits a uint16.
func (d *Decoder) DecodeUint16() (uint16, error) {
	n, err := d.decodeUint(16, uint16Type)
	return uint16(n), err
}

// DecodeUint32 reads an integer that fits a uint32.
func (d *Decoder) DecodeUint32() (uint32, error) {
	n, err := d.decodeUint(32, uint32Type)
	return uint32(n), err
}

// DecodeUint64 reads a non-negative integer.
func (d *Decoder) DecodeUint64() (uint64, error) {
	return d.decodeUint(64, uint64Type)
}

// DecodeDuration reads an integer as a time.Duration.
func (d *Decoder) DecodeDuration() (time.Duration, error) {
	n, err := d.DecodeInt64()
	return time.Duration(n), err
}

const strconvIntSize = 32 << (^uint(0) >> 63)

var (
	intType    = reflect.TypeFor[int]()
	int8Type   = reflect.TypeFor[int8]()
	int16Type  = reflect.TypeFor[int16]()
	int32Type  = reflect.TypeFor[int32]()
	uintType   = reflect.TypeFor[uint]()
	uint8Type  = reflect.TypeFor[uint8]()
	uint16Type = reflect.TypeFor[uint16]()
	uint32Type = reflect.TypeFor[uint32]()
)

// float reads a float or an integer as a float64.
func (d *Decoder) float(t reflect.Type) (float64, byte, error) {
	c, err := d.first()
	if err != nil {
		return 0, c, err
	}
	switch c {
	case CodeFloat32:
		x, err := d.read4()
		return float64(math.Float32frombits(x)), c, err
	case CodeFloat64:
		x, err := d.read8()
		return math.Float64frombits(x), c, err
	}
	n, signed, err := d.integer(c)
	if err == errNotInteger {
		return 0, c, &DecodeError{Code: c, Type: t}
	}
	if signed {
		return float64(int64(n)), c, err
	}
	return float64(n), c, err
}

// DecodeFloat64 reads a float or an integer.
func (d *Decoder) DecodeFloat64() (float64, error) {
	f, _, err := d.float(float64Type)
	return f, err
}

// DecodeFloat32 reads a float or an integer. A float64 out of the float32
// range is an error.
func (d *Decoder) DecodeFloat32() (float32, error) {
	f, c, err := d.float(float32Type)
	if err != nil {
		return 0, err
	}
	if math.Abs(f) > math.MaxFloat32 && !math.IsInf(f, 0) {
		return 0, &DecodeError{Code: c, Type: float32Type, Reason: "overflow"}
	}
	return float32(f), nil
}

var float32Type = reflect.TypeFor[float32]()

// bytesLen reads the length of a str or bin, which decode into each
// other's Go types. Nil has length -1.
func (d *Decoder) bytesLen(c byte) (int, error) {
	if c&0xe0 == CodeFixStr {
		return int(c & 0x1f), nil
	}
	switch c {
	case CodeNil:
		return -1, nil
	case CodeStr8, CodeBin8:
		n, err := d.read1()
		return int(n), err
	case CodeStr16, CodeBin16:
		n, err := d.read2()
		return int(n), err
	case CodeStr32, CodeBin32:
		return d.len32()
	}
	return 0, errNotBytes
}

var errNotBytes = errors.New("not a str or bin")

// rawBytes reads the payload of a str or bin starting with c, without
// copying it. Nil returns a nil slice.
func (d *Decoder) rawBytes(c byte, t reflect.Type) ([]byte, error) {
	n, err := d.bytesLen(c)
	if err == errNotBytes {
		return nil, &DecodeError{Code: c, Type: t}
	}
	if err != nil || n < 0 {
		return nil, err
	}
	return d.readN(n)
}

// DecodeString reads a str or bin; nil reads as "".
func (d *Decoder) DecodeString() (string, error) {
	c, err := d.first()
	if err != nil {
		return "", err
	}
	b, err := d.rawBytes(c, stringType)
	return string(b), err
}

// DecodeBytes reads a bin or str into a new slice; nil reads as nil.
func (d *Decoder) DecodeBytes() ([]byte, error) {
	c, err := d.first()
	if err != nil {
		return nil, err
	}
	b, err := d.rawBytes(c, bytesType)
	if err != nil || b == nil {
		return nil, err
	}
	return bytes.Clone(b), nil
}

// DecodeBytesLen reads the header of a bin or str; nil has length -1. Read
// the payload with ReadFull.
func (d *Decoder) DecodeBytesLen() (int, error) {
	c, err := d.first()
	if err != nil {
		return 0, err
	}
	n, err := d.bytesLen(c)
	if err == errNotBytes {
		return 0, &DecodeError{Code: c, Type: bytesType}
	}
	return n, err
}

// ReadFull reads len(b) bytes of payload, after a header read with
// DecodeBytesLen or DecodeExtHeader.
func (d *Decoder) ReadFull(b []byte) error {
	src, err := d.readN(len(b))
	if err != nil {
		return err
	}
	copy(b, src)
	return nil
}

// arrayLen reads the length of an array starting with c; nil has length
// -1.
func (d *Decoder) arrayLen(c byte) (int, error) {
	if c&0xf0 == CodeFixArray {
		return int(c & 0x0f), nil
	}
	switch c {
	case CodeNil:
		return -1, nil
	case CodeArray16:
		n, err := d.read2()
		return int(n), err
	case CodeArray32:
		return d.len32()
	}
	return 0, errNotArray
}

var errNotArray = errors.New("not an array")

// mapLen reads the length of a map starting with c; nil has length -1.
func (d *Decoder) mapLen(c byte) (int, error) {
	if c&0xf0 == CodeFixMap {
		return int(c & 0x0f), nil
	}
	switch c {
	case CodeNil:
		return -1, nil
	case CodeMap16:
		n, err := d.read2()
		return int(n), err
	case CodeMap32:
		return d.len32()
	}
	return 0, errNotMap
}

var errNotMap = errors.New("not a map")

// DecodeArrayLen reads the header of an array; nil has length -1.
func (d *Decoder) DecodeArrayLen() (int, error) {
	c, err := d.first()
	if err != nil {
		return 0, err
	}
	n, err := d.arrayLen(c)
	if err == errNotArray {
		return 0, &DecodeError{Code: c, Type: sliceOfAnyType}
	}
	return n, err
}

// DecodeMapLen reads the header of a map; nil has length -1.
func (d *Decoder) DecodeMapLen() (int, error) {
	c, err := d.first()
	if err != nil {
		return 0, err
	}
	n, err := d.mapLen(c)
	if err == errNotMap {
		return 0, &DecodeError{Code: c, Type: mapOfAnyType}
	}
	return n, err
}

var (
	sliceOfAnyType = reflect.TypeFor[[]any]()
	mapOfAnyType   = reflect.TypeFor[map[string]any]()
	rawExtType     = reflect.TypeFor[RawExt]()
)

// extLen reads the length of an extension starting with c.
func (d *Decoder) extLen(c byte) (int, error) {
	switch c {
	case CodeFixExt1:
		return 1, nil
	case CodeFixExt2:
		return 2, nil
	case CodeFixExt4:
		return 4, nil
	case CodeFixExt8:
		return 8, nil
	case CodeFixExt16:
		return 16, nil
	case CodeExt8:
		n, err := d.read1()
		return int(n), err
	case CodeExt16:
		n, err := d.read2()
		return int(n), err
	case CodeExt32:
		return d.len32()
	}
	return 0, errNotExt
}

var errNotExt = errors.New("not an extension")

func (d *Decoder) extHeader(c byte) (int8, int, error) {
	n, err := d.extLen(c)
	if err == errNotExt {
		return 0, 0, &DecodeError{Code: c, Type: rawExtType}
	}
	if err != nil {
		return 0, 0, err
	}
	typ, err := d.read1()
	return int8(typ), n, err
}

// DecodeExtHeader reads the header of an extension. Read the payload with
// ReadFull.
func (d *Decoder) DecodeExtHeader() (typ int8, length int, err error) {
	c, err := d.first()
	if err != nil {
		return 0, 0, err
	}
	return d.extHeader(c)
}

// DecodeExt reads an extension.
func (d *Decoder) DecodeExt() (int8, []byte, error) {
	typ, n, err := d.DecodeExtHeader()
	if err != nil {
		return 0, nil, err
	}
	b, err := d.readN(n)
	if err != nil {
		return 0, nil, err
	}
	return typ, bytes.Clone(b), nil
}

// DecodeTime reads a timestamp. It also reads what vmihailenco/msgpack
// accepts: extension type 13, an array of seconds and nanoseconds, and an
// RFC 3339 string. Nil reads as the zero time.
func (d *Decoder) DecodeTime() (time.Time, error) {
	c, err := d.first()
	if err != nil {
		return time.Time{}, err
	}
	return d.time(c)
}

func (d *Decoder) time(c byte) (time.Time, error) {
	switch {
	case c == CodeNil:
		return time.Time{}, nil
	case c == CodeFixArray|2:
		if err := d.enter(); err != nil {
			return time.Time{}, err
		}
		defer d.leave()
		sec, err := d.DecodeInt64()
		if err != nil {
			return time.Time{}, err
		}
		nsec, err := d.DecodeInt64()
		if err != nil {
			return time.Time{}, err
		}
		if nsec < 0 || nsec > 999999999 {
			return time.Time{}, &DecodeError{Code: c, Type: timeType, Reason: "invalid timestamp"}
		}
		return time.Unix(sec, nsec), nil
	case TypeOf(c) == StrType:
		b, err := d.rawBytes(c, timeType)
		if err != nil {
			return time.Time{}, err
		}
		return time.Parse(time.RFC3339Nano, string(b))
	}
	n, err := d.extLen(c)
	if err == errNotExt {
		return time.Time{}, &DecodeError{Code: c, Type: timeType}
	}
	if err != nil {
		return time.Time{}, err
	}
	typ, err := d.read1()
	if err != nil {
		return time.Time{}, err
	}
	if int8(typ) != TimeExtType && typ != 13 {
		return time.Time{}, &DecodeError{Code: c, Type: timeType, Reason: fmt.Sprintf("extension type %d", int8(typ))}
	}
	b, err := d.readN(n)
	if err != nil {
		return time.Time{}, err
	}
	t, ok := parseTime(b)
	if !ok {
		return time.Time{}, &DecodeError{Code: c, Type: timeType, Reason: "invalid timestamp"}
	}
	return t, nil
}
