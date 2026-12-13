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
	"encoding/binary"
	"time"
)

// TimeExtType is the extension type the specification reserves for
// timestamps.
const TimeExtType int8 = -1

const timeExtByte byte = 0xff

// appendTime writes the smallest of the three timestamp formats that holds
// t, as the specification and vmihailenco/msgpack do.
func (e *Encoder) appendTime(t time.Time) {
	secs := uint64(t.Unix())
	nsec := uint64(t.Nanosecond())
	if secs>>34 == 0 {
		data := nsec<<34 | secs
		if data>>32 == 0 {
			e.buf = binary.BigEndian.AppendUint32(append(e.buf, CodeFixExt4, timeExtByte), uint32(data))
			return
		}
		e.buf = binary.BigEndian.AppendUint64(append(e.buf, CodeFixExt8, timeExtByte), data)
		return
	}
	e.buf = append(e.buf, CodeExt8, 12, timeExtByte)
	e.buf = binary.BigEndian.AppendUint32(e.buf, uint32(nsec))
	e.buf = binary.BigEndian.AppendUint64(e.buf, secs)
}

// parseTime decodes a timestamp payload. The result is in the local time
// zone, except for the zero time which is UTC so that it reports IsZero,
// as vmihailenco/msgpack does.
func parseTime(b []byte) (time.Time, bool) {
	var sec int64
	var nsec uint32
	switch len(b) {
	case 4:
		sec = int64(binary.BigEndian.Uint32(b))
	case 8:
		data := binary.BigEndian.Uint64(b)
		nsec = uint32(data >> 34)
		sec = int64(data & (1<<34 - 1))
	case 12:
		nsec = binary.BigEndian.Uint32(b)
		sec = int64(binary.BigEndian.Uint64(b[4:]))
	default:
		return time.Time{}, false
	}
	if nsec > 999999999 {
		return time.Time{}, false
	}
	t := time.Unix(sec, int64(nsec))
	if t.IsZero() {
		t = t.UTC()
	}
	return t, true
}
