package engine

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestScratchQuotaConcurrentAndRestart(t *testing.T) {
	e, _, _ := fixture(t)
	if err := e.ConfigureScratch(10); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	successes := make(chan string, 2)
	for _, id := range []string{"one", "two"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			dir := filepath.Join(e.Root, "runs", id)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Error(err)
				return
			}
			if err := e.writeScratch(id, filepath.Join(dir, "out"), []byte("123456")); err == nil {
				successes <- id
			}
		}(id)
	}
	wg.Wait()
	close(successes)
	if len(successes) != 1 || e.ScratchSnapshot()["used_bytes"] != 6 {
		t.Fatal("quota overcommitted")
	}
	for id := range successes {
		e.clearScratch(id, filepath.Join(e.Root, "runs", id))
	}
	if e.ScratchSnapshot()["used_bytes"] != 0 {
		t.Fatal("reservation not released")
	}
	if err := os.WriteFile(filepath.Join(e.Root, "runs", "leftover"), []byte("12345678"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfigureScratch(10); err != nil {
		t.Fatal(err)
	}
	if e.ScratchSnapshot()["used_bytes"] != 8 {
		t.Fatal("restart leftovers not counted")
	}
	if err := e.writeScratch("three", filepath.Join(e.Root, "runs", "new"), []byte("123")); err == nil {
		t.Fatal("quota ignored restart leftovers")
	}
}

func TestRunFailsAtScratchQuotaAndCanRetry(t *testing.T) {
	e, _, w := fixture(t)
	if err := e.ConfigureScratch(0); err != nil {
		t.Fatal(err)
	}
	id, err := e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, e, id)
	if run.State != "failed" {
		t.Fatalf("expected quota failure: %+v", run)
	}
	e.CancelActiveAndWait()
	if e.ScratchSnapshot()["used_bytes"] != 0 {
		t.Fatal("failed run leaked reservation")
	}
	if err := e.ConfigureScratch(1 << 20); err != nil {
		t.Fatal(err)
	}
	id, err = e.Start(w)
	if err != nil {
		t.Fatal(err)
	}
	if run = await(t, e, id); run.State != "completed" {
		t.Fatalf("retry failed: %+v", run)
	}
}
