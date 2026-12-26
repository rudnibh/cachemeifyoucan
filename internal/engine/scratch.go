package engine

import (
	"cachemeifyoucan/internal/cache"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
)

const DefaultScratchBudget int64 = 2 << 30

type scratchQuota struct {
	mu           sync.Mutex
	budget, used int64
	runs         map[string]int64
}

// ConfigureScratch runs before serving submissions. Existing scratch files count
// toward the quota; restart never silently deletes an operator's crash evidence.
func (e *Engine) ConfigureScratch(budget int64) error {
	if budget < 0 {
		return fmt.Errorf("scratch budget must be nonnegative")
	}
	root := filepath.Join(e.Root, "runs")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	var used int64
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		used += info.Size()
		return nil
	}); err != nil {
		return err
	}
	e.scratch = scratchQuota{budget: budget, used: used, runs: map[string]int64{}}
	return nil
}
func (e *Engine) writeScratch(runID, path string, b []byte) error {
	n := int64(len(b))
	e.scratch.mu.Lock()
	if n > e.scratch.budget-e.scratch.used {
		e.scratch.mu.Unlock()
		return fmt.Errorf("scratch byte quota exceeded")
	}
	e.scratch.used += n
	e.scratch.runs[runID] += n
	e.scratch.mu.Unlock()
	if err := cache.Atomic(path, b); err != nil {
		// Atomic may have published before a directory fsync error. Keep the
		// reservation until run cleanup, rather than undercount a surviving file.
		return err
	}
	return nil
}
func (e *Engine) clearScratch(runID, dir string) {
	if err := os.RemoveAll(dir); err != nil {
		log.Printf("scratch cleanup %s: %v", runID, err)
		return
	}
	e.scratch.mu.Lock()
	e.scratch.used -= e.scratch.runs[runID]
	delete(e.scratch.runs, runID)
	e.scratch.mu.Unlock()
}
func (e *Engine) ScratchSnapshot() map[string]int64 {
	e.scratch.mu.Lock()
	defer e.scratch.mu.Unlock()
	return map[string]int64{"used_bytes": e.scratch.used, "budget_bytes": e.scratch.budget}
}
