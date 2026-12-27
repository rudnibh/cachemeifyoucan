package cache

import (
	"cachemeifyoucan/internal/dag"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Decision struct {
	At      time.Time `json:"at"`
	Key     string    `json:"key"`
	Action  string    `json:"action"`
	Reason  string    `json:"reason"`
	Utility float64   `json:"utility"`
}
type Stats struct {
	Hits                int64   `json:"hits"`
	Misses              int64   `json:"misses"`
	HitBytes            int64   `json:"hit_bytes"`
	Evictions           int64   `json:"evictions"`
	Corruptions         int64   `json:"corruptions"`
	ReadSeconds         float64 `json:"read_seconds"`
	WriteSeconds        float64 `json:"write_seconds"`
	PredictionSeconds   float64 `json:"prediction_seconds"`
	PersistenceFailures int64   `json:"persistence_failures"`
}
type Store struct {
	mu         sync.Mutex
	Root       string
	Budget     int64
	Entries    map[string]*Entry
	Policy     Policy
	Decisions  []Decision
	Stats      Stats
	model      Predictor
	queued     map[string]int
	inflation  float64
	storageErr error
}

func Open(root string, budget int64, name string) (*Store, error) {
	p, ok := NewPolicy(name)
	if !ok || budget < 0 {
		return nil, fmt.Errorf("invalid policy or budget")
	}
	if e := os.MkdirAll(filepath.Join(root, "objects"), 0700); e != nil {
		return nil, e
	}
	s := &Store{Root: root, Budget: budget, Entries: map[string]*Entry{}, Policy: p, queued: map[string]int{}, Decisions: []Decision{}}
	b, e := os.ReadFile(filepath.Join(root, "index.json"))
	if e == nil {
		if e = json.Unmarshal(b, &s.Entries); e != nil {
			return nil, fmt.Errorf("cache index: %w", e)
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if s.Entries == nil {
		return nil, fmt.Errorf("cache index must be an object")
	}
	sizes := map[string]int64{}
	for key, entry := range s.Entries {
		if entry == nil || entry.Key != key || entry.Size < 0 || !validChecksum(entry.Checksum) {
			return nil, fmt.Errorf("invalid cache index entry %q", key)
		}
		if size, exists := sizes[entry.Checksum]; exists && size != entry.Size {
			return nil, fmt.Errorf("inconsistent cache object size")
		}
		sizes[entry.Checksum] = entry.Size
	}
	s.enforce()
	return s, s.persist()
}
func (s *Store) used() int64 {
	var n int64
	seen := map[string]bool{}
	for _, e := range s.Entries {
		if !seen[e.Checksum] {
			n += e.Size
			seen[e.Checksum] = true
		}
	}
	return n
}
func (s *Store) context() Context {
	p := 0.
	if s.Budget > 0 {
		p = float64(s.used()) / float64(s.Budget)
	}
	return Context{time.Now().UTC(), s.queued, p, s.inflation, &s.model}
}
func (s *Store) record(k, a, r string, u float64) {
	s.Decisions = append(s.Decisions, Decision{time.Now().UTC(), k, a, r, u})
	if len(s.Decisions) > 1000 {
		s.Decisions = s.Decisions[len(s.Decisions)-1000:]
	}
}
func Atomic(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".write-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	d, e := os.Open(filepath.Dir(path))
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func (s *Store) persist() error {
	b, e := json.Marshal(s.Entries)
	if e == nil {
		e = Atomic(filepath.Join(s.Root, "index.json"), b)
	}
	// Only reclaim objects after publishing the index that no longer references
	// them. A failed publication leaves the previous index's objects intact.
	if e == nil {
		e = s.collectObjects()
	}
	s.storageErr = e
	if e != nil {
		s.Stats.PersistenceFailures++
	}
	return e
}
func validChecksum(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 64 && err == nil
}
func (s *Store) collectObjects() error {
	keep := map[string]bool{}
	for _, entry := range s.Entries {
		keep[entry.Checksum] = true
	}
	objects, err := os.ReadDir(filepath.Join(s.Root, "objects"))
	if err != nil {
		return err
	}
	for _, object := range objects {
		name := object.Name()
		if !keep[name] && (validChecksum(name) || strings.HasPrefix(name, ".write-")) {
			if err := os.Remove(filepath.Join(s.Root, "objects", name)); err != nil {
				return err
			}
		}
	}
	return nil
}
func (s *Store) Get(key string) ([]byte, Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := time.Now()
	if s.storageErr != nil {
		s.Stats.Misses++
		return nil, Entry{}, false
	}
	e, ok := s.Entries[key]
	if !ok || s.Policy.Name() == "none" {
		s.Stats.Misses++
		s.model.Observe(key, &Entry{Key: key, LastAccess: time.Now()}, s.context())
		return nil, Entry{}, false
	}
	b, err := os.ReadFile(filepath.Join(s.Root, "objects", e.Checksum))
	elapsed := time.Since(start).Seconds()
	s.Stats.ReadSeconds += elapsed
	if err != nil || int64(len(b)) != e.Size || dag.Hash(b) != e.Checksum {
		s.Stats.Corruptions++
		s.Stats.Misses++
		s.remove(key)
		s.record(key, "invalidated", "missing or corrupt artifact", 0)
		_ = s.persist()
		return nil, Entry{}, false
	}
	s.model.Observe(key, e, s.context())
	e.LastAccess = time.Now().UTC()
	e.Frequency++
	e.ReadSeconds = .8*e.ReadSeconds + .2*elapsed
	e.Priority = s.inflation + e.ComputeSeconds/float64(max(1, e.Size))
	s.record(key, "retained", "verified cache hit", e.Utility)
	if err := s.persist(); err != nil {
		s.Stats.Misses++
		return nil, Entry{}, false
	}
	s.Stats.Hits++
	s.Stats.HitBytes += e.Size
	return b, *e, true
}
func (s *Store) Put(e Entry, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageErr != nil {
		return fmt.Errorf("cache storage unavailable: %w", s.storageErr)
	}
	if _, ok := s.Entries[e.Key]; ok {
		return nil
	}
	e.Size = int64(len(b))
	e.Checksum = dag.Hash(b)
	e.Created = time.Now().UTC()
	e.LastAccess = e.Created
	e.Frequency = 1
	e.Priority = s.inflation + e.ComputeSeconds/float64(max(1, e.Size))
	e.WriteSeconds = float64(len(b)) / 250e6
	c := s.context()
	start := time.Now()
	e.Utility = s.Policy.Score(&e, c)
	admit := s.Policy.Admit(&e, c) && e.Size <= s.Budget
	s.Stats.PredictionSeconds += time.Since(start).Seconds()
	if !admit {
		s.record(e.Key, "bypassed", "policy admission or byte budget", e.Utility)
		return nil
	}
	if s.Policy.Name() == "adaptive" && s.used()+e.Size > s.Budget {
		var minScore float64
		first := true
		for _, old := range s.Entries {
			v := s.Policy.Score(old, c)
			if first || v < minScore {
				minScore = v
				first = false
			}
		}
		if !first && e.Utility < minScore {
			s.record(e.Key, "bypassed", "lower utility than resident candidates", e.Utility)
			return nil
		}
	}
	start = time.Now()
	path := filepath.Join(s.Root, "objects", e.Checksum)
	if old, err := os.ReadFile(path); err != nil || dag.Hash(old) != e.Checksum {
		if err = Atomic(path, b); err != nil {
			s.storageErr = fmt.Errorf("publish cache object: %w", err)
			s.Stats.PersistenceFailures++
			return s.storageErr
		}
	}
	e.WriteSeconds = time.Since(start).Seconds()
	s.Stats.WriteSeconds += e.WriteSeconds
	s.Entries[e.Key] = &e
	s.record(e.Key, "admitted", "eligible deterministic output within byte budget", e.Utility)
	s.enforce()
	return s.persist()
}
func (s *Store) remove(key string) {
	delete(s.Entries, key)
}
func (s *Store) enforce() {
	for s.used() > s.Budget || s.Policy.Name() == "none" && len(s.Entries) > 0 {
		keys := make([]string, 0, len(s.Entries))
		for k := range s.Entries {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		victim := ""
		value := 0.
		c := s.context()
		start := time.Now()
		for _, k := range keys {
			v := s.Policy.Score(s.Entries[k], c)
			if victim == "" || v < value {
				victim = k
				value = v
			}
		}
		s.Stats.PredictionSeconds += time.Since(start).Seconds()
		if victim == "" {
			break
		}
		if s.Policy.Name() == "greedydual-size" {
			s.inflation = value
		}
		s.record(victim, "evicted", "lowest retention score under byte pressure", value)
		s.remove(victim)
		s.Stats.Evictions++
	}
}
func (s *Store) Configure(name string, budget int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := NewPolicy(name)
	if !ok || budget < 0 || budget > 10<<30 {
		return fmt.Errorf("invalid policy or budget (0–10 GiB)")
	}
	s.Policy = p
	s.Budget = budget
	s.enforce()
	return s.persist()
}
func (s *Store) Queue(keys []string, delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		s.queued[k] += delta
		if s.queued[k] <= 0 {
			delete(s.queued, k)
		}
	}
}
func (s *Store) Snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := []Entry{}
	for _, e := range s.Entries {
		v := *e
		v.ReuseProbability = s.model.Predict(e, s.context())
		v.Utility = s.Policy.Score(e, s.context())
		entries = append(entries, v)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Created.After(entries[j].Created) })
	decisions := append([]Decision{}, s.Decisions...)
	storageError := ""
	if s.storageErr != nil {
		storageError = s.storageErr.Error()
	}
	return map[string]any{"entries": entries, "decisions": decisions, "stats": s.Stats, "used_bytes": s.used(), "budget_bytes": s.Budget, "policy": s.Policy.Name(), "predictor_samples": s.model.Samples, "storage_error": storageError}
}
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.Entries {
		s.remove(k)
	}
	s.Stats = Stats{}
	s.model = Predictor{}
	s.inflation = 0
	s.Decisions = []Decision{}
	return s.persist()
}
