package engine

import (
	"cachemeifyoucan/internal/cache"
	"cachemeifyoucan/internal/dag"
	"cachemeifyoucan/internal/metadata"
	resultstore "cachemeifyoucan/internal/results"
	"cachemeifyoucan/internal/worker"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Executor interface {
	Execute(context.Context, dag.Node, string, []string) (worker.Result, error)
	Environment() (string, error)
}
type Task struct {
	ID                    string     `json:"id"`
	Key                   string     `json:"key"`
	State                 string     `json:"state"`
	Attempts              int        `json:"attempts"`
	Started               *time.Time `json:"started,omitempty"`
	Finished              *time.Time `json:"finished,omitempty"`
	ComputeSeconds        float64    `json:"compute_seconds"`
	CPUSeconds            float64    `json:"cpu_seconds"`
	EstimatedSavedSeconds float64    `json:"estimated_saved_seconds"`
	ReadSeconds           float64    `json:"read_seconds"`
	Size                  int64      `json:"size"`
	Checksum              string     `json:"checksum"`
	Error                 string     `json:"error,omitempty"`
}
type Run struct {
	ID              string                       `json:"id"`
	Workflow        dag.Workflow                 `json:"workflow"`
	State           string                       `json:"state"`
	Created         time.Time                    `json:"created"`
	Finished        *time.Time                   `json:"finished,omitempty"`
	Tasks           map[string]*Task             `json:"tasks"`
	DurationSeconds float64                      `json:"duration_seconds"`
	Error           string                       `json:"error,omitempty"`
	Policy          string                       `json:"policy"`
	Kind            string                       `json:"kind"`
	Provenance      map[string]any               `json:"provenance"`
	Outputs         map[string]resultstore.Entry `json:"outputs,omitempty"`
}
type flight struct{ done chan struct{} }
type Engine struct {
	scratch scratchQuota
	mu      sync.Mutex
	Cache   *cache.Store
	Repo    *metadata.Repository
	Pool    Executor
	Root    string
	Results *resultstore.Store
	runs    map[string]*Run
	cancel  map[string]context.CancelFunc
	flights map[string]*flight
	wg      sync.WaitGroup
	stopped bool
	ctx     context.Context
	stop    context.CancelFunc
}

func New(root string, c *cache.Store, r *metadata.Repository, p Executor, resultBudgets ...int64) (*Engine, error) {
	budget := resultstore.DefaultBudget
	if len(resultBudgets) > 1 {
		return nil, fmt.Errorf("expected at most one result budget")
	}
	if len(resultBudgets) == 1 {
		budget = resultBudgets[0]
	}
	outputs, err := resultstore.Open(filepath.Join(root, "results"), budget)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	e := &Engine{Cache: c, Repo: r, Pool: p, Root: root, Results: outputs, runs: map[string]*Run{}, cancel: map[string]context.CancelFunc{}, flights: map[string]*flight{}, ctx: ctx, stop: stop}
	if err := e.ConfigureScratch(DefaultScratchBudget); err != nil {
		stop()
		return nil, err
	}
	rows, err := r.List("run")
	if err != nil {
		return nil, err
	}
	for _, b := range rows {
		var run Run
		if err = json.Unmarshal(b, &run); err != nil {
			return nil, err
		}
		if run.State == "running" || run.State == "queued" {
			run.State = "interrupted"
			run.Error = "orchestrator restarted; resubmit this version to recover verified cached stages"
			now := time.Now().UTC()
			run.Finished = &now
			for _, t := range run.Tasks {
				if t.State == "running" || t.State == "pending" {
					t.State = "cancelled"
				}
			}
			if err = r.Save("run", run.ID, run); err != nil {
				return nil, err
			}
		}
		e.runs[run.ID] = &run
	}
	return e, nil
}
func id() string {
	b := make([]byte, 12)
	_, err := rand.Read(b)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func (e *Engine) Start(w dag.Workflow) (string, error) {
	if _, err := dag.Validate(w); err != nil {
		return "", err
	}
	env, err := e.Pool.Environment()
	if err != nil {
		return "", err
	}
	for i := range w.Nodes {
		if w.Nodes[i].Environment == "auto" {
			w.Nodes[i].Environment = env
		}
		if w.Nodes[i].Environment != env {
			return "", fmt.Errorf("environment mismatch")
		}
	}
	keys, err := dag.Plan(w)
	if err != nil {
		return "", err
	}
	runID := id()
	order, _ := dag.Validate(w)
	nodeMap := map[string]dag.Node{}
	for _, n := range w.Nodes {
		nodeMap[n.ID] = n
	}
	volatile := map[string]bool{}
	for _, nid := range order {
		n := nodeMap[nid]
		v := !n.Cache
		deps := []string{}
		for _, d := range n.Inputs {
			v = v || volatile[d]
			deps = append(deps, keys[d])
		}
		volatile[nid] = v
		k, _ := dag.Key(n, deps)
		if v {
			k = dag.Hash([]byte(k + runID))
		}
		keys[nid] = k
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped {
		return "", fmt.Errorf("engine is shutting down")
	}
	if len(e.cancel) >= 16 {
		return "", fmt.Errorf("experiment concurrency limit reached")
	}
	if len(e.runs) >= 10000 {
		return "", fmt.Errorf("history limit reached; archive metadata before continuing")
	}
	r := &Run{ID: runID, Workflow: w, State: "queued", Created: time.Now().UTC(), Tasks: map[string]*Task{}, Policy: e.Cache.Snapshot()["policy"].(string), Kind: "measured", Provenance: map[string]any{"environment": env, "git_commit": os.Getenv("GIT_COMMIT"), "engine_version": "0.1.0", "recovery": "verified-cache-resubmission"}}
	for _, n := range w.Nodes {
		r.Tasks[n.ID] = &Task{ID: n.ID, Key: keys[n.ID], State: "pending"}
	}
	if err = e.Repo.Save("run", runID, r); err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(e.ctx)
	e.cancel[runID] = cancel
	e.runs[runID] = r
	e.wg.Add(1)
	go e.execute(ctx, r, volatile)
	return runID, nil
}
func (e *Engine) update(r *Run, f func()) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	f()
	return e.Repo.Save("run", r.ID, r)
}
func (e *Engine) execute(ctx context.Context, r *Run, volatile map[string]bool) {
	defer e.wg.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	started := time.Now()
	dir := filepath.Join(e.Root, "runs", r.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		e.finish(r, started, err)
		return
	}
	defer e.clearScratch(r.ID, dir)
	if err := e.update(r, func() { r.State = "running" }); err != nil {
		e.finish(r, started, err)
		return
	}
	nodes := map[string]dag.Node{}
	keys := []string{}
	for _, n := range r.Workflow.Nodes {
		nodes[n.ID] = n
		keys = append(keys, r.Tasks[n.ID].Key)
	}
	e.Cache.Queue(keys, 1)
	defer e.Cache.Queue(keys, -1)
	type output struct {
		path, hash string
		err        error
	}
	var localMu sync.Mutex
	done := map[string]chan struct{}{}
	results := map[string]output{}
	var resolve func(string) output
	resolve = func(nid string) output {
		localMu.Lock()
		if d, ok := done[nid]; ok {
			localMu.Unlock()
			select {
			case <-ctx.Done():
				return output{err: ctx.Err()}
			case <-d:
				localMu.Lock()
				v := results[nid]
				localMu.Unlock()
				return v
			}
		}
		d := make(chan struct{})
		done[nid] = d
		localMu.Unlock()
		out := func() output {
			if err := ctx.Err(); err != nil {
				return output{err: err}
			}
			n := nodes[nid]
			task := r.Tasks[nid]
			key := task.Key
			// A flight is held while resolving dependencies; acyclic graphs prevent circular waits.
			for {
				e.mu.Lock()
				f, exists := e.flights[key]
				if !exists {
					f = &flight{make(chan struct{})}
					e.flights[key] = f
					e.mu.Unlock()
					defer func() { e.mu.Lock(); delete(e.flights, key); close(f.done); e.mu.Unlock() }()
					break
				}
				e.mu.Unlock()
				select {
				case <-ctx.Done():
					return output{err: ctx.Err()}
				case <-f.done:
				}
			}
			if !volatile[nid] {
				before := time.Now()
				b, entry, hit := e.Cache.Get(key)
				read := time.Since(before).Seconds()
				if hit {
					path := filepath.Join(dir, nid+".parquet")
					if err := e.writeScratch(r.ID, path, b); err != nil {
						return output{err: err}
					}
					now := time.Now().UTC()
					err := e.update(r, func() {
						task.State = "cache_hit"
						task.Finished = &now
						task.Checksum = entry.Checksum
						task.Size = entry.Size
						task.ReadSeconds = read
						task.EstimatedSavedSeconds = entry.ComputeSeconds
					})
					return output{filepath.Join("runs", r.ID, nid+".parquet"), entry.Checksum, err}
				}
			}
			inputs := make([]string, len(n.Inputs))
			hashes := make([]string, len(n.Inputs))
			errs := make(chan error, len(n.Inputs))
			var deps sync.WaitGroup
			for i, d := range n.Inputs {
				deps.Add(1)
				go func(i int, d string) {
					defer deps.Done()
					o := resolve(d)
					inputs[i] = o.path
					hashes[i] = o.hash
					if o.err != nil {
						errs <- o.err
					}
				}(i, d)
			}
			deps.Wait()
			close(errs)
			for err := range errs {
				return output{err: err}
			}
			if err := ctx.Err(); err != nil {
				return output{err: err}
			}
			var result worker.Result
			var err error
			for attempt := 1; attempt <= 3; attempt++ {
				now := time.Now().UTC()
				if err = e.update(r, func() { task.State = "running"; task.Started = &now; task.Attempts = attempt }); err != nil {
					return output{err: err}
				}
				tc, stop := context.WithTimeout(ctx, time.Duration(n.Requirements.TimeoutSeconds)*time.Second)
				result, err = e.Pool.Execute(tc, n, key, inputs)
				stop()
				if err == nil || ctx.Err() != nil {
					break
				}
				if attempt < 3 {
					select {
					case <-ctx.Done():
						err = ctx.Err()
					case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
					}
				}
			}
			if err != nil {
				return output{err: err}
			}
			path := filepath.Join(e.Root, filepath.Clean(result.Path))
			staging := filepath.Join(e.Root, "staging") + string(os.PathSeparator)
			if !strings.HasPrefix(path, staging) {
				return output{err: fmt.Errorf("invalid worker artifact path")}
			}
			defer os.Remove(path)
			info, err := os.Stat(path)
			if err != nil {
				return output{err: err}
			}
			if info.Size() > 128<<20 {
				return output{err: fmt.Errorf("output exceeds artifact limit")}
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return output{err: err}
			}
			if dag.Hash(b) != result.Checksum {
				return output{err: fmt.Errorf("worker output checksum mismatch")}
			}
			if err = e.writeScratch(r.ID, filepath.Join(dir, nid+".parquet"), b); err != nil {
				return output{err: err}
			}
			depKeys := []string{}
			for _, d := range n.Inputs {
				depKeys = append(depKeys, r.Tasks[d].Key)
			}
			if !volatile[nid] {
				if err = e.Cache.Put(cache.Entry{Key: key, ComputeSeconds: result.ComputeSeconds, Dependencies: depKeys, InputHashes: hashes, Operation: n.Operation}, b); err != nil {
					return output{err: err}
				}
			}
			now := time.Now().UTC()
			err = e.update(r, func() {
				task.State = "computed"
				task.Finished = &now
				task.ComputeSeconds = result.ComputeSeconds
				task.CPUSeconds = result.CPUSeconds
				task.Size = int64(len(b))
				task.Checksum = result.Checksum
			})
			return output{filepath.Join("runs", r.ID, nid+".parquet"), result.Checksum, err}
		}()
		if out.err != nil {
			_ = e.update(r, func() {
				t := r.Tasks[nid]
				t.State = "failed"
				if errors.Is(out.err, context.Canceled) {
					t.State = "cancelled"
				}
				t.Error = out.err.Error()
				now := time.Now().UTC()
				t.Finished = &now
			})
		}
		localMu.Lock()
		results[nid] = out
		close(d)
		localMu.Unlock()
		return out
	}
	targets := r.Workflow.Targets
	if len(targets) == 0 {
		parents := map[string]bool{}
		for _, n := range r.Workflow.Nodes {
			for _, d := range n.Inputs {
				parents[d] = true
			}
		}
		for _, n := range r.Workflow.Nodes {
			if !parents[n.ID] {
				targets = append(targets, n.ID)
			}
		}
	}
	ch := make(chan error, len(targets))
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(t string) {
			defer wg.Done()
			o := resolve(t)
			if o.err != nil {
				ch <- o.err
				cancel()
			}
		}(t)
	}
	wg.Wait()
	close(ch)
	var runErr error
	for err := range ch {
		if runErr == nil {
			runErr = err
		}
	}
	if runErr == nil {
		runErr = ctx.Err()
	}
	if runErr == nil {
		sources := map[string]resultstore.Source{}
		for _, target := range targets {
			out := results[target]
			sources[target] = resultstore.Source{Path: filepath.Join(e.Root, out.path), Checksum: out.hash}
		}
		_, runErr = e.Results.Save(r.ID, sources)
		if runErr == nil {
			runErr = ctx.Err()
		}
	}
	e.finish(r, started, runErr)
}
func (e *Engine) finish(r *Run, started time.Time, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now().UTC()
	r.Finished = &now
	r.DurationSeconds = time.Since(started).Seconds()
	r.State = "completed"
	if err != nil {
		r.State = "failed"
		r.Error = err.Error()
		if errors.Is(err, context.Canceled) {
			r.State = "cancelled"
		}
	}
	for _, t := range r.Tasks {
		if t.State == "pending" {
			t.State = "skipped"
			if err != nil {
				t.State = "cancelled"
			}
		}
	}
	if saveErr := e.Repo.Save("run", r.ID, r); saveErr != nil {
		r.State = "failed"
		r.Error = "metadata persistence failed: " + saveErr.Error()
	}
	if c := e.cancel[r.ID]; c != nil {
		c()
	}
	delete(e.cancel, r.ID)
}
func (e *Engine) Cancel(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.cancel[id]; ok {
		c()
		return true
	}
	return false
}
func (e *Engine) List() []Run {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Run{}
	for _, r := range e.runs {
		b, _ := json.Marshal(r)
		var v Run
		_ = json.Unmarshal(b, &v)
		v.Outputs = e.Results.List(r.ID)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}
func (e *Engine) Get(id string) (Run, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.runs[id]
	if !ok {
		return Run{}, false
	}
	b, _ := json.Marshal(r)
	var out Run
	_ = json.Unmarshal(b, &out)
	out.Outputs = e.Results.List(id)
	return out, true
}
func (e *Engine) Active() int { e.mu.Lock(); defer e.mu.Unlock(); return len(e.cancel) }

// CancelActiveAndWait drains execution without stopping the engine. The caller
// must prevent new submissions until this returns (for example, API admission).
func (e *Engine) CancelActiveAndWait() {
	e.mu.Lock()
	for _, cancel := range e.cancel {
		cancel()
	}
	e.mu.Unlock()
	e.wg.Wait()
}
func (e *Engine) Shutdown() { e.mu.Lock(); e.stopped = true; e.stop(); e.mu.Unlock(); e.wg.Wait() }
