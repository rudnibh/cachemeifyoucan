package cache

import (
	"cachemeifyoucan/internal/dag"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestPoliciesAndBudget(t *testing.T) {
	for _, name := range Policies {
		t.Run(name, func(t *testing.T) {
			s, e := Open(t.TempDir(), 10, name)
			if e != nil {
				t.Fatal(e)
			}
			for i, k := range []string{"a", "b", "c"} {
				if e = s.Put(Entry{Key: k, ComputeSeconds: float64(i + 1)}, []byte(k+"12345")); e != nil {
					t.Fatal(e)
				}
			}
			snap := s.Snapshot()
			if snap["used_bytes"].(int64) > 10 {
				t.Fatal("budget exceeded")
			}
			entries := snap["entries"].([]Entry)
			if name == "none" {
				if len(entries) != 0 {
					t.Fatal("no-cache retained")
				}
			} else if len(entries) != 1 {
				t.Fatal("wrong retained count", len(entries))
			}
			if e = s.Configure(name, 0); e != nil {
				t.Fatal(e)
			}
			if s.Snapshot()["used_bytes"].(int64) != 0 {
				t.Fatal("zero budget violated")
			}
		})
	}
}
func TestPolicyRanking(t *testing.T) {
	now := time.Now()
	c := Context{Now: now, Queued: map[string]int{"b": 2}, Model: &Predictor{}}
	a := Entry{Key: "a", Size: 100, Created: now.Add(-time.Hour), LastAccess: now.Add(-time.Hour), Frequency: 1, ComputeSeconds: 1, Priority: .01}
	b := Entry{Key: "b", Size: 100, Created: now, LastAccess: now, Frequency: 5, ComputeSeconds: 3, Priority: .03}
	for _, name := range Policies {
		if name == "none" {
			continue
		}
		p, _ := NewPolicy(name)
		if p.Score(&a, c) >= p.Score(&b, c) {
			t.Fatal("expected b retention priority", name)
		}
	}
}
func TestConcurrentDedupIntegrityAndRestart(t *testing.T) {
	root := t.TempDir()
	s, e := Open(root, 100, "lru")
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := s.Put(Entry{Key: "same", ComputeSeconds: 1}, []byte("hello")); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if len(s.Snapshot()["entries"].([]Entry)) != 1 {
		t.Fatal("duplicate insert")
	}
	b, entry, ok := s.Get("same")
	if !ok || string(b) != "hello" {
		t.Fatal("read failed")
	}
	s, e = Open(root, 100, "lru")
	if e != nil {
		t.Fatal(e)
	}
	if _, _, ok = s.Get("same"); !ok {
		t.Fatal("restart lost entry")
	}
	if e = os.WriteFile(filepath.Join(root, "objects", entry.Checksum), []byte("wrong"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, ok = s.Get("same"); ok {
		t.Fatal("corruption reused")
	}
	if e = s.Put(Entry{Key: "same", ComputeSeconds: 1}, []byte("hello")); e != nil {
		t.Fatal(e)
	}
	if _, _, ok = s.Get("same"); !ok {
		t.Fatal("recompute failed")
	}
}
func TestContentDedup(t *testing.T) {
	s, _ := Open(t.TempDir(), 5, "lru")
	for _, k := range []string{"a", "b"} {
		if e := s.Put(Entry{Key: k, ComputeSeconds: 1}, []byte("hello")); e != nil {
			t.Fatal(e)
		}
	}
	if len(s.Snapshot()["entries"].([]Entry)) != 2 || s.Snapshot()["used_bytes"].(int64) != 5 {
		t.Fatal("content not deduplicated")
	}
}
func TestPredictionUsesMatureLabels(t *testing.T) {
	p := Predictor{Horizon: 4}
	c := Context{Now: time.Now(), Queued: map[string]int{}, Model: &p}
	e := Entry{Key: "a", LastAccess: c.Now}
	for i := 0; i < 4; i++ {
		p.Observe("a", &e, c)
	}
	if p.Samples != 0 {
		t.Fatal("trained before horizon")
	}
	p.Observe("a", &e, c)
	if p.Samples != 1 || p.Weights[0] <= 0 {
		t.Fatal("mature positive label not trained")
	}
}

func TestFailedPublicationPreservesObjectsAndRequiresRecovery(t *testing.T) {
	for _, action := range []string{"put", "clear", "configure", "get"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			s, err := Open(root, 5, "lru")
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Put(Entry{Key: "old", ComputeSeconds: 1}, []byte("hello")); err != nil {
				t.Fatal(err)
			}
			_, old, _ := s.Get("old")
			index := filepath.Join(root, "index.json")
			if err = os.Rename(index, index+".backup"); err != nil {
				t.Fatal(err)
			}
			if err = os.Mkdir(index, 0700); err != nil {
				t.Fatal(err)
			}
			switch action {
			case "put":
				err = s.Put(Entry{Key: "new", ComputeSeconds: 1}, []byte("world"))
			case "clear":
				err = s.Clear()
			case "configure":
				err = s.Configure("none", 0)
			case "get":
				if _, _, ok := s.Get("old"); ok {
					t.Fatal("read hid failed index persistence")
				}
				err = s.storageErr
			}
			if err == nil || s.Snapshot()["storage_error"] == "" {
				t.Fatal("storage failure not reported")
			}
			if _, err = os.Stat(filepath.Join(root, "objects", old.Checksum)); err != nil {
				t.Fatal("old published object was deleted", err)
			}
			if err = s.Put(Entry{Key: "other"}, []byte("x")); err == nil {
				t.Fatal("write accepted while faulted")
			}
			if err = os.Remove(index); err != nil {
				t.Fatal(err)
			}
			if err = os.Rename(index+".backup", index); err != nil {
				t.Fatal(err)
			}
			// Restart must recover the old published index and collect orphan writes.
			restarted, err := Open(root, 5, "lru")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, ok := restarted.Get("old"); !ok {
				t.Fatal("published object lost after restart")
			}
			if err = restarted.Clear(); err != nil {
				t.Fatal(err)
			}
			objects, _ := os.ReadDir(filepath.Join(root, "objects"))
			if len(objects) != 0 {
				t.Fatal("orphan objects survived clear")
			}
		})
	}
}

func TestRejectMalformedIndex(t *testing.T) {
	for _, data := range []string{`null`, `{"x":null}`, `{"x":{"key":"x","checksum":"../../outside","size":1}}`} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "index.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(root, 100, "lru"); err == nil {
			t.Fatalf("accepted invalid index: %s", data)
		}
	}
}

func TestObjectWriteFailureRequiresExplicitRecovery(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root, 100, "lru")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(Entry{Key: "old"}, []byte("existing")); err != nil {
		t.Fatal(err)
	}
	// A directory at the destination deterministically prevents atomic publication.
	blocked := filepath.Join(root, "objects", dag.Hash([]byte("new")))
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(Entry{Key: "new"}, []byte("new")); err == nil {
		t.Fatal("object publication unexpectedly succeeded")
	}
	if s.Snapshot()["storage_error"] == "" || s.Stats.PersistenceFailures != 1 {
		t.Fatal("object write failure was not exposed")
	}
	if _, _, ok := s.Get("old"); ok {
		t.Fatal("cache hit served while storage faulted")
	}
	if err := s.Put(Entry{Key: "other"}, []byte("other")); err == nil {
		t.Fatal("write accepted while storage faulted")
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := s.Configure("lru", 100); err != nil {
		t.Fatal(err)
	}
	if s.Snapshot()["storage_error"] != "" {
		t.Fatal("explicit recovery did not clear fault")
	}
	if b, _, ok := s.Get("old"); !ok || string(b) != "existing" {
		t.Fatal("previously published object lost")
	}
	if err := s.Put(Entry{Key: "new"}, []byte("new")); err != nil {
		t.Fatal(err)
	}
}
