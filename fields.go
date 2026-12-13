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
	"fmt"
	"reflect"
	"strings"
	"sync"
)

const defaultTag = "msgpack"

// field is one key of a struct's map encoding. Its rules follow
// vmihailenco/msgpack, whose output existing repositories hold:
//
//   - the key is the tag name, or the Go field name when the tag has none;
//   - "-" skips the field, so do unexported fields;
//   - omitempty skips an empty value, an IsZero() method deciding when the
//     type has one;
//   - an embedded struct, or pointer to one, has its fields inlined unless
//     one of them clashes with a field seen before, or it is tagged
//     noinline, or its type has its own encoding; "inline" forces it and
//     drops the clashing fields instead;
//   - alias:name gives the field a second name on decode;
//   - a field named _msgpack carries struct-wide options: as_array
//     (asArray) and omitempty, which applies to the fields after it.
type field struct {
	name      string
	index     []int
	typ       reflect.Type
	omitEmpty bool
}

type structInfo struct {
	list    []*field
	byName  map[string]*field
	asArray bool
	err     error
}

type structKey struct {
	typ reflect.Type
	tag string
}

var structCache sync.Map // structKey -> *structInfo

func structInfoOf(t reflect.Type, tag string) *structInfo {
	key := structKey{t, tag}
	if si, ok := structCache.Load(key); ok {
		return si.(*structInfo)
	}
	si := buildStructInfo(t, tag, map[reflect.Type]bool{})
	actual, _ := structCache.LoadOrStore(key, si)
	return actual.(*structInfo)
}

type tagOptions struct {
	name string
	opts map[string]string
}

func parseTag(s string) tagOptions {
	name, rest, _ := strings.Cut(s, ",")
	t := tagOptions{name: name}
	if rest == "" {
		return t
	}
	t.opts = map[string]string{}
	for _, o := range strings.Split(rest, ",") {
		k, v, _ := strings.Cut(o, ":")
		t.opts[k] = v
	}
	return t
}

func (t tagOptions) has(o string) bool {
	_, ok := t.opts[o]
	return ok
}

func (si *structInfo) add(f *field) {
	si.byName[f.name] = f
	si.list = append(si.list, f)
}

func buildStructInfo(t reflect.Type, tag string, visiting map[reflect.Type]bool) *structInfo {
	visiting[t] = true
	defer delete(visiting, t)

	si := &structInfo{byName: map[string]*field{}}
	structOmit := false
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		ts := sf.Tag.Get(defaultTag)
		if ts == "" && tag != "" {
			ts = sf.Tag.Get(tag)
		}
		opts := parseTag(ts)
		if opts.name == "-" {
			continue
		}
		if sf.Name == "_msgpack" {
			si.asArray = opts.has("as_array") || opts.has("asArray")
			if opts.has("omitempty") {
				structOmit = true
			}
		}
		if !sf.IsExported() && !sf.Anonymous {
			continue
		}
		if opts.has("intern") {
			si.err = fmt.Errorf("msgpack: %s.%s: the intern option is not supported", t, sf.Name)
			continue
		}

		f := &field{
			name:      opts.name,
			index:     sf.Index,
			typ:       sf.Type,
			omitEmpty: structOmit || opts.has("omitempty"),
		}
		if f.name == "" {
			f.name = sf.Name
		}

		if sf.Anonymous && !opts.has("noinline") {
			if inlined := si.inline(f, tag, visiting, opts.has("inline")); inlined {
				si.byName[f.name] = f
				continue
			}
		}
		if !sf.IsExported() {
			// an embedded unexported type that could not be inlined
			continue
		}
		si.add(f)
		if alias, ok := opts.opts["alias"]; ok {
			si.byName[alias] = f
		}
	}
	return si
}

// inline adds the fields of the embedded struct f to si. Unless forced, it
// adds nothing when one of them clashes with a field already there.
func (si *structInfo) inline(f *field, tag string, visiting map[reflect.Type]bool, force bool) bool {
	t := f.typ
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || visiting[t] || hasOwnCodec(t) {
		return false
	}
	sub := buildStructInfo(t, tag, visiting)
	if sub.err != nil && si.err == nil {
		si.err = sub.err
	}
	if !force {
		for _, sf := range sub.list {
			if _, ok := si.byName[sf.name]; ok {
				return false
			}
		}
	}
	for _, sf := range sub.list {
		if _, ok := si.byName[sf.name]; ok {
			continue
		}
		cp := *sf
		cp.index = append(append(make([]int, 0, len(f.index)+len(sf.index)), f.index...), sf.index...)
		si.add(&cp)
	}
	return true
}

// hasOwnCodec reports whether t, or *t, encodes itself rather than as a
// plain struct.
func hasOwnCodec(t reflect.Type) bool {
	if _, ok := extByType(t); ok {
		return true
	}
	for _, it := range codecInterfaces {
		if t.Implements(it) || reflect.PointerTo(t).Implements(it) {
			return true
		}
	}
	return false
}

// fieldByIndex walks the path of an inlined field. It reports false when an
// embedded pointer on the way is nil.
func fieldByIndex(v reflect.Value, index []int) (reflect.Value, bool) {
	if len(index) == 1 {
		return v.Field(index[0]), true
	}
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return v, false
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, true
}

// fieldByIndexAlloc walks the path of an inlined field, allocating the nil
// embedded pointers it meets. It reports false when one cannot be set,
// being unexported.
func fieldByIndexAlloc(v reflect.Value, index []int) (reflect.Value, bool) {
	if len(index) == 1 {
		// an unexported embedded struct is known by its name, but
		// reflect cannot set it as a whole
		f := v.Field(index[0])
		return f, f.CanSet()
	}
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !v.CanSet() {
					return v, false
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, true
}
