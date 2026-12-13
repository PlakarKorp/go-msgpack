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

// Package msgpack implements the MessagePack format
// (https://github.com/msgpack/msgpack/blob/master/spec.md).
//
// The encoding of Go values is byte for byte the one of
// github.com/vmihailenco/msgpack/v5 with its default options, so that data
// written by one decodes with the other and content-addressed objects keep
// their address: sized integers keep their width, int and uint take the
// smallest form, []byte and [N]byte are bin, time.Time is extension -1,
// structs are maps in field order and the msgpack struct tag takes the
// same options (omitempty, inline, noinline, alias, as_array). One
// deliberate difference: Encoder sorts map keys by default, so equal
// values always encode to equal bytes; SetSortMapKeys(false) turns it off.
//
// Decoding accepts what vmihailenco/msgpack accepts, with the following
// stricter rules: an integer that does not fit its target, a negative
// integer into an unsigned target, a float64 that overflows a float32, a
// timestamp with more than 999999999 nanoseconds, an array whose length
// differs from a Go array's, and an unhashable map key are errors rather
// than silently truncated or panicking.
//
// Decoding is safe on hostile input: it never panics, the memory it
// allocates is bounded by the input actually supplied whatever lengths
// the input claims, nesting is bounded by SetMaxDepth (DefaultMaxDepth by
// default) and Skip is iterative. Encoding a cyclic value fails with
// ErrMaxDepth.
//
// Types control their encoding by implementing, in order of precedence,
// CustomEncoder/CustomDecoder, Marshaler/Unmarshaler,
// encoding.BinaryMarshaler/BinaryUnmarshaler or
// encoding.TextMarshaler/TextUnmarshaler, or by being registered as an
// extension with RegisterExt.
package msgpack
