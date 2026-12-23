// Package dag validates approved scientific workflows and builds content fingerprints.
package dag

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
)

type Requirements struct {
	CPU            int `json:"cpu"`
	MemoryMB       int `json:"memory_mb"`
	TimeoutSeconds int `json:"timeout_seconds"`
}
type Node struct {
	ID           string         `json:"id"`
	Operation    string         `json:"operation"`
	Version      string         `json:"version"`
	Inputs       []string       `json:"inputs"`
	Parameters   map[string]any `json:"parameters"`
	Environment  string         `json:"environment"`
	Requirements Requirements   `json:"requirements"`
	Output       string         `json:"output"`
	Cache        bool           `json:"cache"`
}
type Workflow struct {
	Name    string   `json:"name"`
	Version int      `json:"version"`
	Nodes   []Node   `json:"nodes"`
	Targets []string `json:"targets"`
}

var Operations = map[string]int{"dataset": 0, "clean": 1, "preprocess": 1, "features": 1, "pca": 1, "train": 1, "evaluate": 1, "matrix": 0, "eigen": 1, "signal": 0, "fft": 1, "filter": 1, "integrate": 1, "heat": 0, "events": 0, "select": 1, "particle_features": 1, "histogram": 1}
var identifier = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

func Validate(w Workflow) ([]string, error) {
	if len(w.Nodes) == 0 || len(w.Nodes) > 100 || len(w.Name) > 128 || w.Name == "" || w.Version < 1 {
		return nil, fmt.Errorf("workflow needs a name, positive version, and 1–100 nodes")
	}
	nodes := map[string]Node{}
	states := map[string]int{}
	order := []string{}
	for _, n := range w.Nodes {
		arity, ok := Operations[n.Operation]
		if !ok || !identifier.MatchString(n.ID) || n.Version != "1" || n.Environment == "" || n.Output != "parquet" {
			return nil, fmt.Errorf("invalid node %q: approved operation, version 1, environment and parquet output required", n.ID)
		}
		if _, ok := nodes[n.ID]; ok {
			return nil, fmt.Errorf("duplicate node %s", n.ID)
		}
		if len(n.Inputs) != arity {
			return nil, fmt.Errorf("%s expects %d inputs", n.Operation, arity)
		}
		if n.Requirements.CPU < 1 || n.Requirements.CPU > 1 || n.Requirements.MemoryMB < 64 || n.Requirements.MemoryMB > 2048 || n.Requirements.TimeoutSeconds < 1 || n.Requirements.TimeoutSeconds > 300 {
			return nil, fmt.Errorf("node %s exceeds laptop resource limits", n.ID)
		}
		if _, e := json.Marshal(n.Parameters); e != nil {
			return nil, e
		}
		nodes[n.ID] = n
	}
	var visit func(string) error
	visit = func(id string) error {
		n, ok := nodes[id]
		if !ok {
			return fmt.Errorf("unknown dependency %s", id)
		}
		if states[id] == 1 {
			return fmt.Errorf("cycle at %s", id)
		}
		if states[id] == 2 {
			return nil
		}
		states[id] = 1
		for _, d := range n.Inputs {
			if e := visit(d); e != nil {
				return e
			}
		}
		states[id] = 2
		order = append(order, id)
		return nil
	}
	for _, n := range w.Nodes {
		if e := visit(n.ID); e != nil {
			return nil, e
		}
	}
	for _, t := range w.Targets {
		if _, ok := nodes[t]; !ok {
			return nil, fmt.Errorf("unknown target %s", t)
		}
	}
	return order, nil
}
func Hash(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// JSON's sorted object keys and decoded float64 numbers form the API canonical form.
// Dependencies are ordered because input position is semantically meaningful.
func Key(n Node, upstream []string) (string, error) {
	v := struct {
		Operation, Version, Environment, Output string
		Parameters                              map[string]any
		Inputs                                  []string
	}{n.Operation, n.Version, n.Environment, n.Output, n.Parameters, upstream}
	b, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	return Hash(b), nil
}
func Plan(w Workflow) (map[string]string, error) {
	order, e := Validate(w)
	if e != nil {
		return nil, e
	}
	nodes := map[string]Node{}
	for _, n := range w.Nodes {
		nodes[n.ID] = n
	}
	keys := map[string]string{}
	for _, id := range order {
		n := nodes[id]
		deps := []string{}
		for _, d := range n.Inputs {
			deps = append(deps, keys[d])
		}
		k, e := Key(n, deps)
		if e != nil {
			return nil, e
		}
		keys[id] = k
	}
	return keys, nil
}
