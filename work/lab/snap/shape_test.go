package snap

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

//go:embed testdata/doc_example.json
var docExample []byte

// kindsAt is the JSON types found at each path of v, an array's elements
// together under "[]".
func kindsAt(path string, v any, out map[string]map[string]bool) {
	add := func(k string) {
		if out[path] == nil {
			out[path] = map[string]bool{}
		}
		out[path][k] = true
	}
	switch x := v.(type) {
	case map[string]any:
		add("object")
		for k, e := range x {
			kindsAt(path+"."+k, e, out)
		}
	case []any:
		add("array")
		for _, e := range x {
			kindsAt(path+"[]", e, out)
		}
	case nil:
		add("null")
	default:
		add(fmt.Sprintf("%T", x))
	}
}

func shapeOf(t *testing.T, b []byte) map[string]map[string]bool {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]bool{}
	kindsAt("", v, out)
	return out
}

// Every field of docs/strategy-lab.md's example is in a built snapshot, as the
// same kind of JSON value, and it has nothing else but what the doc lists
// as added.
func TestSnapshotShapeMatchesTheDoc(t *testing.T) {
	in := tapeInput()
	in.Indicators = in.Indicators[:5]
	in.Drawings = []DrawingIn{{ID: 41, Kind: "hline", Pts: []Point{{T: t0 - 1_000_000, P: 96410}}}}
	in.Screenshot = "snapshots/snap_20261218_143220_btcusdtp.png"
	b, err := json.Marshal(mustBuild(t, in))
	if err != nil {
		t.Fatal(err)
	}
	got, want := shapeOf(t, b), shapeOf(t, docExample)
	for path, kinds := range want {
		for k := range kinds {
			if !got[path][k] && !got[path]["null"] {
				t.Errorf("%s: the doc has a %s, the snapshot has %v", path, k, got[path])
			}
		}
	}
	added := []string{".bars.count", ".context.levels", ".indicators[].last"}
	for path := range got {
		if _, ok := want[path]; !ok && !slices.ContainsFunc(added, func(a string) bool { return strings.HasPrefix(path, a) }) {
			t.Errorf("%s is in the snapshot and not in the doc", path)
		}
	}
}
