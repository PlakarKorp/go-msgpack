package msgpack_test

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The golden files freeze the behaviour of the library: the bytes the
// encoder writes and what the decoder makes of a given input.  They were
// first generated from v5.4.1.  A change to either is a change of the
// wire format or of decoding semantics, and must show up in review as a
// diff of testdata/*.golden.  Regenerate them with:
//
//	go test -run Golden -update
var update = flag.Bool("update", false, "rewrite the golden files")

type golden struct {
	name  string
	order []string
	lines map[string]string
}

func newGolden(name string) *golden {
	return &golden{name: name, lines: make(map[string]string)}
}

func (g *golden) add(t *testing.T, name, result string) {
	t.Helper()
	require.False(t, strings.ContainsAny(name, " \t\n"), "case name %q contains blanks", name)
	require.NotContains(t, result, "\n", "%s: result spans lines", name)
	require.NotContains(t, g.lines, name, "duplicate case")
	g.order = append(g.order, name)
	g.lines[name] = result
}

func (g *golden) check(t *testing.T) {
	t.Helper()
	path := filepath.Join("testdata", g.name+".golden")

	if *update {
		var b strings.Builder
		for _, name := range g.order {
			fmt.Fprintf(&b, "%s\t%s\n", name, g.lines[name])
		}
		require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o644))
		return
	}

	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()

	want := make(map[string]string)
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		name, result, ok := strings.Cut(sc.Text(), "\t")
		require.True(t, ok, "%s: malformed line %q", path, sc.Text())
		want[name] = result
	}
	require.NoError(t, sc.Err())

	for _, name := range g.order {
		w, ok := want[name]
		if assert.True(t, ok, "%s: not in %s", name, path) {
			assert.Equal(t, w, g.lines[name], name)
		}
		delete(want, name)
	}
	stale := make([]string, 0, len(want))
	for name := range want {
		stale = append(stale, name)
	}
	sort.Strings(stale)
	assert.Empty(t, stale, "in %s but no longer tested", path)
}

// showBytes keeps long encodings readable in the golden files.
func showBytes(b []byte) string {
	if len(b) <= 256 {
		return hex.EncodeToString(b)
	}
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%s... len=%d sha256=%x", hex.EncodeToString(b[:16]), len(b), sum)
}

// showResult runs fn and describes its outcome.  A recovered panic is
// recorded without its message, which belongs to reflect and changes
// across Go releases.
func showResult(fn func() (string, error)) (s string) {
	defer func() {
		if r := recover(); r != nil {
			s = "panic"
		}
	}()
	out, err := fn()
	if err != nil {
		return "error: " + err.Error()
	}
	return out
}

// dump prints v deterministically: unlike %#v it never prints
// addresses, sorts map entries and shows times in UTC with the name of
// their location.  It reads values without Interface(), which panics on
// the fields promoted from an unexported embedded struct.
func dump(v reflect.Value) string {
	if !v.IsValid() {
		return "nil"
	}
	t := v.Type()

	if t == reflect.TypeOf(time.Time{}) && v.CanInterface() {
		tm := v.Interface().(time.Time)
		loc := tm.Location().String()
		if tm.Location() == time.Local {
			loc = "Local"
		}
		return fmt.Sprintf("time(%s %s)", tm.UTC().Format(time.RFC3339Nano), loc)
	}

	switch v.Kind() {
	case reflect.Ptr:
		if v.IsNil() {
			return t.String() + "(nil)"
		}
		return "&" + dump(v.Elem())
	case reflect.Interface:
		if v.IsNil() {
			return "nil"
		}
		return dump(v.Elem())
	case reflect.Struct:
		var fields []string
		for i := 0; i < t.NumField(); i++ {
			if f := t.Field(i); f.IsExported() || f.Anonymous {
				fields = append(fields, f.Name+":"+dump(v.Field(i)))
			}
		}
		return t.String() + "{" + strings.Join(fields, ", ") + "}"
	case reflect.Slice:
		if v.IsNil() {
			return t.String() + "(nil)"
		}
		fallthrough
	case reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			b := make([]byte, v.Len())
			for i := range b {
				b[i] = byte(v.Index(i).Uint())
			}
			return fmt.Sprintf("%s(%s)", t, hex.EncodeToString(b))
		}
		elems := make([]string, v.Len())
		for i := range elems {
			elems[i] = dump(v.Index(i))
		}
		return t.String() + "{" + strings.Join(elems, ", ") + "}"
	case reflect.Map:
		if v.IsNil() {
			return t.String() + "(nil)"
		}
		elems := make([]string, 0, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			elems = append(elems, dump(iter.Key())+": "+dump(iter.Value()))
		}
		sort.Strings(elems)
		return t.String() + "{" + strings.Join(elems, ", ") + "}"
	case reflect.Bool:
		return fmt.Sprintf("%s(%t)", t, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprintf("%s(%d)", t, v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return fmt.Sprintf("%s(%d)", t, v.Uint())
	case reflect.Float32, reflect.Float64:
		return fmt.Sprintf("%s(%s)", t, strconv.FormatFloat(v.Float(), 'g', -1, t.Bits()))
	case reflect.String:
		return fmt.Sprintf("%s(%q)", t, v.String())
	default:
		return fmt.Sprintf("%s(%s)", t, v.Kind())
	}
}
