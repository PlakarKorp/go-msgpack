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
	"errors"
	"fmt"
	"reflect"
)

var (
	// ErrMaxDepth is returned when a value nests deeper than the
	// configured limit, on encode (a cycle, most likely) or decode.
	ErrMaxDepth = errors.New("msgpack: maximum nesting depth exceeded")

	// ErrInvalidCode is returned when the input holds the reserved
	// format byte 0xc1.
	ErrInvalidCode = errors.New("msgpack: invalid format byte")

	// ErrTooLarge is returned when a length does not fit the wire format.
	ErrTooLarge = errors.New("msgpack: length exceeds the format limit")

	// ErrUnknownField is returned by a Decoder that disallows unknown
	// fields when the input names a field the struct lacks.
	ErrUnknownField = errors.New("msgpack: unknown field")

	// ErrArrayStruct is returned when an array-encoded struct does not
	// have one element per field.
	ErrArrayStruct = errors.New("msgpack: array-encoded struct has the wrong number of fields")
)

// UnsupportedTypeError is returned when a Go type cannot be encoded or
// decoded.
type UnsupportedTypeError struct {
	Type reflect.Type
}

func (e *UnsupportedTypeError) Error() string {
	return "msgpack: unsupported type " + e.Type.String()
}

// DecodeError reports a value of the input that cannot be stored in the
// Go value it is decoded into.
type DecodeError struct {
	// Code is the format byte of the offending value.
	Code byte
	// Type is the Go type being decoded into.
	Type reflect.Type
	// Reason says what is wrong, when the format byte is not enough.
	Reason string
}

func (e *DecodeError) Error() string {
	s := fmt.Sprintf("msgpack: cannot decode %s (0x%02x) into %s", TypeOf(e.Code), e.Code, e.Type)
	if e.Reason != "" {
		s += ": " + e.Reason
	}
	return s
}
