package engine

import (
	"cachemeifyoucan/internal/cache"
	"cachemeifyoucan/internal/dag"
	"cachemeifyoucan/internal/metadata"
	"cachemeifyoucan/internal/worker"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeWorker struct {
	mu       sync.Mutex
	root     string
	calls    int
	failures int
	block    bool
}

func (f *fakeWorker) Environment() (string, error) { return "test-env", nil }
func (f *fakeWorker) Execute(ctx context.Context, n dag.Node, key string, inputs []string) (worker.Result, error) {
	f.mu.Lock()
	f.calls++
	fail := f.failures > 0
	if fail {
		f.failures--
	}
	block := f.block
	f.mu.Unlock()
	if block {
		<-ctx.Done()
		return worker.Result{}, ctx.Err()
	}
	if fail {
		return worker.Result{}, fmt.Errorf("transient worker failure")
	}
	select {
	case <-ctx.Done():
		return worker.Result{}, ctx.Err()
	case <-time.After(10 * time.Millisecond):
	}
	b := []byte(key)
	path := filepath.Join("staging", key+".parquet")
	if e := os.WriteFile(filepath.Join(f.root, path), b, 0600); e != nil {
		return worker.Result{}, e
	}
	return worker.Result{Path: path, Checksum: dag.Hash(b), ComputeSeconds: 1, CPUSeconds: .8}, nil
}
func fixture(t *testing.T) (*Engine, *fakeWorker, dag.Workflow) {
	t.Helper()
	root := t.TempDir()
	if e := os.MkdirAll(filepath.Join(root, "staging"), 0700); e != nil {
		t.Fatal(e)
	}
	store, e := cache.Open(filepath.Join(root, "cache"), 1<<20, "lru")
	if e != nil {
		t.Fatal(e)
	}
	repo, e := metadata.Open(context.Background(), root, "")
	if e != nil {
		t.Fatal(e)
	}
	f := &fakeWorker{root: root}
	eng, e := New(root, store, repo, f)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(eng.Shutdown)
	b, e := os.ReadFile("../../workflows/ml.json")
	if e != nil {
		t.Fatal(e)
	}
	var w dag.Workflow
	if e = json.Unmarshal(b, &w); e != nil {
		t.Fatal(e)
	}
	return eng, f, w
}
func await(t *testing.T, e *Engine, id string) Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := e.Get(id)
		if r.State != "queued" && r.State != "running" {
			return r
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("run timeout")
	return Run{}
}
func TestLazyReuseAndParameterInvalidation(t *testing.T) {
	e, f, w := fixture(t)
	a, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	if r := await(t, e, a); r.State != "completed" {
		t.Fatal(r.Error)
	}
	w.Nodes[5].Parameters["c"] = 2.
	b, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	r := await(t, e, b)
	if r.State != "completed" || r.Tasks["pca"].State != "cache_hit" || r.Tasks["dataset"].State != "skipped" || r.Tasks["train"].State != "computed" {
		t.Fatalf("reuse states: %+v", r)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls != 9 {
		t.Fatal("unexpected recomputation", f.calls)
	}
}
func TestConcurrentWorkflowDedup(t *testing.T) {
	e, f, w := fixture(t)
	a, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a, b} {
		if r := await(t, e, id); r.State != "completed" {
			t.Fatal(r.Error)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls != 7 {
		t.Fatal("duplicate work", f.calls)
	}
}
func TestRetryAndCancellation(t *testing.T) {
	e, f, w := fixture(t)
	f.failures = 2
	a, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	r := await(t, e, a)
	if r.State != "completed" || r.Tasks["dataset"].Attempts != 3 {
		t.Fatalf("retry failed: %+v", r)
	}
	if err = e.Cache.Clear(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.block = true
	f.mu.Unlock()
	b, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if !e.Cancel(b) {
		t.Fatal("cancel rejected")
	}
	if r = await(t, e, b); r.State != "cancelled" {
		t.Fatal(r.State, r.Error)
	}
}
func TestUncacheableAncestor(t *testing.T) {
	e, f, w := fixture(t)
	w.Nodes[0].Cache = false
	for i := 0; i < 2; i++ {
		id, err := e.Start(w)
		if err != nil {
			t.Fatal(err)
		}
		if r := await(t, e, id); r.State != "completed" {
			t.Fatal(r.Error)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls != 14 {
		t.Fatal("uncacheable branch reused", f.calls)
	}
}
func TestRecoveryMarksInterrupted(t *testing.T) {
	e, _, w := fixture(t)
	r := Run{ID: "interrupted", State: "running", Workflow: w, Tasks: map[string]*Task{"a": {State: "running"}}}
	if err := e.Repo.Save("run", r.ID, r); err != nil {
		t.Fatal(err)
	}
	fresh, err := New(e.Root, e.Cache, e.Repo, e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Shutdown()
	got, ok := fresh.Get(r.ID)
	if !ok || got.State != "interrupted" || got.Tasks["a"].State != "cancelled" {
		t.Fatal(got)
	}
}

func TestOutputsSurviveNoCacheAndRestart(t *testing.T) {
	e, _, w := fixture(t)
	if err := e.Cache.Configure("none", 0); err != nil {
		t.Fatal(err)
	}
	id, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	r := await(t, e, id)
	if r.State != "completed" || len(r.Outputs) != 1 {
		t.Fatal(r.State, r.Error, r.Outputs)
	}
	e.Shutdown()
	if _, err := os.Stat(filepath.Join(e.Root, "runs", id)); !os.IsNotExist(err) {
		t.Fatal("scratch was not removed", err)
	}
	fresh, err := New(e.Root, e.Cache, e.Repo, e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Shutdown()
	b, entry, err := fresh.Results.Get(id, "evaluate")
	if err != nil || dag.Hash(b) != r.Tasks["evaluate"].Checksum || entry != r.Outputs["evaluate"] {
		t.Fatal(entry, err)
	}
	if err = e.Cache.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = fresh.Results.Get(id, "evaluate"); err != nil {
		t.Fatal("cache clearing removed output", err)
	}
}
