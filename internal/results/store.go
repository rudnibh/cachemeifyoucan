// Package results retains completed workflow outputs independently of cache policy.
package results

import (
	"cachemeifyoucan/internal/cache"
	"cachemeifyoucan/internal/dag"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

const DefaultBudget int64 = 1 << 30
const artifactLimit int64 = 128 << 20

var ErrNotFound = errors.New("retained output not found")
var runID = regexp.MustCompile(`^[0-9a-f]{24}$`)
var nodeID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

type Entry struct {
	Checksum string `json:"checksum"`
	Size     int64  `json:"size"`
}
type Source struct {
	Path     string
	Checksum string
}
type Store struct {
	mu        sync.Mutex
	root      string
	budget    int64
	used      int64
	manifests map[string]map[string]Entry
}

func Open(root string, budget int64) (*Store, error) {
	if budget < 0 {
		return nil, fmt.Errorf("result budget must be nonnegative")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	s := &Store{root: root, budget: budget, manifests: map[string]map[string]Entry{}}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || !runID.MatchString(dir.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, dir.Name(), "manifest.json"))
		if err != nil {
			return nil, fmt.Errorf("result manifest: %w", err)
		}
		var entries map[string]Entry
		if err = json.Unmarshal(b, &entries); err != nil {
			return nil, err
		}
		for name, entry := range entries {
			if !nodeID.MatchString(name) || entry.Size < 0 || entry.Size > artifactLimit || len(entry.Checksum) != 64 {
				return nil, fmt.Errorf("invalid retained output manifest")
			}
		}
		s.manifests[dir.Name()] = entries
	}
	// Count unpublished leftovers too: a crash must not make occupied disk
	// space disappear from the quota simply because no manifest was published.
	s.used, err = diskBytes(root)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func diskBytes(root string) (int64, error) {
	var size int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() && entry.Name() != "manifest.json" {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			size += info.Size()
		}
		return nil
	})
	return size, err
}

// Save publishes all targets together. Exceeding the budget fails explicitly;
// completed outputs are never evicted implicitly to make room for another run.
func (s *Store) Save(id string, sources map[string]Source) (map[string]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !runID.MatchString(id) || len(sources) == 0 {
		return nil, fmt.Errorf("invalid result set")
	}
	if _, exists := s.manifests[id]; exists {
		return nil, fmt.Errorf("results already retained")
	}
	entries := map[string]Entry{}
	var total int64
	for name, source := range sources {
		if !nodeID.MatchString(name) {
			return nil, fmt.Errorf("invalid output name")
		}
		info, err := os.Stat(source.Path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > artifactLimit {
			return nil, fmt.Errorf("invalid result file")
		}
		total += info.Size()
		entries[name] = Entry{Checksum: source.Checksum, Size: info.Size()}
	}
	if total > s.budget-s.used {
		return nil, fmt.Errorf("result storage budget exhausted; delete retained outputs or raise RESULT_BUDGET_BYTES")
	}
	tmp, err := os.MkdirTemp(s.root, ".pending-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for name, source := range sources {
		b, err := os.ReadFile(source.Path)
		if err != nil {
			return nil, err
		}
		if int64(len(b)) != entries[name].Size || dag.Hash(b) != source.Checksum {
			return nil, fmt.Errorf("result integrity check failed")
		}
		if err = cache.Atomic(filepath.Join(tmp, name+".parquet"), b); err != nil {
			return nil, err
		}
	}
	b, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	if err = cache.Atomic(filepath.Join(tmp, "manifest.json"), b); err != nil {
		return nil, err
	}
	destination := filepath.Join(s.root, id)
	if err = os.Rename(tmp, destination); err != nil {
		return nil, err
	}
	// Account for the published directory even if the final durability sync fails.
	s.manifests[id] = entries
	s.used += total
	dir, err := os.Open(s.root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return nil, err
	}
	return clone(entries), nil
}

func clone(entries map[string]Entry) map[string]Entry {
	out := make(map[string]Entry, len(entries))
	for name, entry := range entries {
		out[name] = entry
	}
	return out
}

func (s *Store) List(id string) map[string]Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clone(s.manifests[id])
}

func (s *Store) Get(id, name string) ([]byte, Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.manifests[id][name]
	if !ok {
		return nil, Entry{}, ErrNotFound
	}
	path := filepath.Join(s.root, id, name+".parquet")
	info, err := os.Lstat(path)
	if err != nil {
		return nil, entry, err
	}
	if !info.Mode().IsRegular() || info.Size() != entry.Size {
		return nil, entry, fmt.Errorf("result integrity check failed")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, entry, err
	}
	if dag.Hash(b) != entry.Checksum {
		return nil, entry, fmt.Errorf("result integrity check failed")
	}
	return b, entry, nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.manifests[id]
	if !ok {
		return ErrNotFound
	}
	if err := os.RemoveAll(filepath.Join(s.root, id)); err != nil {
		return err
	}
	delete(s.manifests, id)
	// Reconcile accounting even if a damaged file had changed size on disk.
	var err error
	s.used, err = diskBytes(s.root)
	return err
}

func (s *Store) Snapshot() map[string]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]int64{"used_bytes": s.used, "budget_bytes": s.budget, "runs": int64(len(s.manifests))}
}
