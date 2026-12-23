package dag

import (
	"encoding/json"
	"os"
	"testing"
)

func fixture(t *testing.T) Workflow {
	t.Helper()
	b, e := os.ReadFile("../../workflows/ml.json")
	if e != nil {
		t.Fatal(e)
	}
	var w Workflow
	if e = json.Unmarshal(b, &w); e != nil {
		t.Fatal(e)
	}
	return w
}
func TestValidation(t *testing.T) {
	w := fixture(t)
	order, e := Validate(w)
	if e != nil || len(order) != 7 {
		t.Fatal(order, e)
	}
	w.Nodes[1].Inputs = []string{"evaluate"}
	if _, e = Validate(w); e == nil {
		t.Fatal("cycle accepted")
	}
	w = fixture(t)
	w.Nodes[1].Inputs = []string{"missing"}
	if _, e = Validate(w); e == nil {
		t.Fatal("unknown dependency accepted")
	}
	w = fixture(t)
	w.Nodes[0].Operation = "shell"
	if _, e = Validate(w); e == nil {
		t.Fatal("unapproved operation")
	}
}
func TestDeterministicKeysAndInvalidation(t *testing.T) {
	w := fixture(t)
	a, e := Plan(w)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := Plan(w)
	if a["evaluate"] != b["evaluate"] {
		t.Fatal("unstable key")
	}
	w.Nodes[5].Parameters["c"] = 2.
	b, _ = Plan(w)
	if a["pca"] != b["pca"] || a["train"] == b["train"] || a["evaluate"] == b["evaluate"] {
		t.Fatal("parameter invalidation")
	}
	w = fixture(t)
	w.Nodes[0].Parameters["seed"] = 43.
	b, _ = Plan(w)
	for k := range a {
		if a[k] == b[k] {
			t.Fatal("dependency not invalidated", k)
		}
	}
	w = fixture(t)
	w.Nodes[0].Environment = "changed"
	b, _ = Plan(w)
	if a["evaluate"] == b["evaluate"] {
		t.Fatal("environment not invalidated")
	}
}
func TestCanonicalMapOrder(t *testing.T) {
	n := fixture(t).Nodes[0]
	n.Parameters = map[string]any{"a": 1., "b": 2.}
	a, _ := Key(n, nil)
	n.Parameters = map[string]any{"b": 2., "a": 1.}
	b, _ := Key(n, nil)
	if a != b {
		t.Fatal("object order changes keys")
	}
}
