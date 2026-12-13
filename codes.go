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

// Format bytes of the MessagePack specification, for use with
// Decoder.PeekCode.
const (
	CodePosFixIntMax byte = 0x7f
	CodeFixMap       byte = 0x80
	CodeFixArray     byte = 0x90
	CodeFixStr       byte = 0xa0
	CodeNil          byte = 0xc0
	CodeNeverUsed    byte = 0xc1
	CodeFalse        byte = 0xc2
	CodeTrue         byte = 0xc3
	CodeBin8         byte = 0xc4
	CodeBin16        byte = 0xc5
	CodeBin32        byte = 0xc6
	CodeExt8         byte = 0xc7
	CodeExt16        byte = 0xc8
	CodeExt32        byte = 0xc9
	CodeFloat32      byte = 0xca
	CodeFloat64      byte = 0xcb
	CodeUint8        byte = 0xcc
	CodeUint16       byte = 0xcd
	CodeUint32       byte = 0xce
	CodeUint64       byte = 0xcf
	CodeInt8         byte = 0xd0
	CodeInt16        byte = 0xd1
	CodeInt32        byte = 0xd2
	CodeInt64        byte = 0xd3
	CodeFixExt1      byte = 0xd4
	CodeFixExt2      byte = 0xd5
	CodeFixExt4      byte = 0xd6
	CodeFixExt8      byte = 0xd7
	CodeFixExt16     byte = 0xd8
	CodeStr8         byte = 0xd9
	CodeStr16        byte = 0xda
	CodeStr32        byte = 0xdb
	CodeArray16      byte = 0xdc
	CodeArray32      byte = 0xdd
	CodeMap16        byte = 0xde
	CodeMap32        byte = 0xdf
	CodeNegFixIntMin byte = 0xe0
)

// Type is the family a format byte belongs to.
type Type uint8

// The families of MessagePack values.
const (
	InvalidType Type = iota
	NilType
	BoolType
	IntType
	UintType
	FloatType
	StrType
	BinType
	ArrayType
	MapType
	ExtType
)

var typeNames = [...]string{"invalid", "nil", "bool", "int", "uint", "float", "str", "bin", "array", "map", "ext"}

func (t Type) String() string {
	if int(t) < len(typeNames) {
		return typeNames[t]
	}
	return "invalid"
}

// TypeOf returns the family of the value starting with format byte c.
// Positive fixints are reported as UintType, like the uint formats.
func TypeOf(c byte) Type {
	switch {
	case c <= CodePosFixIntMax:
		return UintType
	case c >= CodeNegFixIntMin:
		return IntType
	case c < CodeFixArray:
		return MapType
	case c < CodeFixStr:
		return ArrayType
	case c < CodeNil:
		return StrType
	}
	return codeTypes[c-CodeNil]
}

var codeTypes = [...]Type{
	NilType, InvalidType, BoolType, BoolType,
	BinType, BinType, BinType,
	ExtType, ExtType, ExtType,
	FloatType, FloatType,
	UintType, UintType, UintType, UintType,
	IntType, IntType, IntType, IntType,
	ExtType, ExtType, ExtType, ExtType, ExtType,
	StrType, StrType, StrType,
	ArrayType, ArrayType,
	MapType, MapType,
}
