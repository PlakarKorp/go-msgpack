package msgpack_test

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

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
