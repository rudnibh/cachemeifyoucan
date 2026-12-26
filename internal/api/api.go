package api

import (
	"cachemeifyoucan/internal/cache"
	"cachemeifyoucan/internal/dag"
	"cachemeifyoucan/internal/engine"
	"cachemeifyoucan/internal/results"
	"cachemeifyoucan/internal/worker"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Server struct {
	Engine                       *engine.Engine
	Pool                         *worker.Pool
	Root, Token, Python, BaseURL string
	mu                           sync.Mutex
	// admission holds the reservation check through the entire control operation.
	// Keep it separate from mu, which protects benchmark lifecycle state.
	admission         sync.Mutex
	benchmarkKey      string
	benchCancel       context.CancelFunc
	benchDone         chan struct{}
	benchmarkFallback map[string]json.RawMessage
	closed            bool
	started           time.Time
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, e error) {
	reply(w, status, map[string]string{"error": e.Error()})
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return fmt.Errorf("expected one JSON object")
	}
	return nil
}
func (s *Server) Handler() http.Handler {
	s.started = time.Now()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		if storageErr := s.Engine.Cache.Snapshot()["storage_error"].(string); storageErr != "" {
			failure(w, 503, fmt.Errorf("cache storage: %s", storageErr))
			return
		}
		reply(w, 200, map[string]any{"status": "ok", "metadata": s.Engine.Repo.Mode(), "active_runs": s.Engine.Active()})
	})
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, s.Engine.List()) })
	mux.HandleFunc("GET /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		run, ok := s.Engine.Get(r.PathValue("id"))
		if !ok {
			failure(w, 404, fmt.Errorf("run not found"))
			return
		}
		reply(w, 200, run)
	})
	mux.HandleFunc("POST /api/runs", s.start)
	mux.HandleFunc("GET /api/runs/{id}/outputs/{node}", s.output)
	mux.HandleFunc("DELETE /api/runs/{id}/outputs", s.deleteOutputs)
	mux.HandleFunc("POST /api/runs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if !s.Engine.Cancel(r.PathValue("id")) {
			failure(w, 409, fmt.Errorf("run is not active"))
			return
		}
		reply(w, 202, map[string]string{"status": "cancelling"})
	})
	mux.HandleFunc("GET /api/cache", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, s.Engine.Cache.Snapshot()) })
	mux.HandleFunc("PUT /api/cache", s.configure)
	mux.HandleFunc("DELETE /api/cache", s.clear)
	mux.HandleFunc("GET /api/templates", s.templates)
	mux.HandleFunc("GET /api/benchmarks", s.benchmarks)
	mux.HandleFunc("POST /api/benchmarks", s.benchmark)
	mux.HandleFunc("POST /api/benchmarks/cancel", s.cancelBenchmark)
	mux.HandleFunc("GET /api/artifacts/{key}", s.artifact)
	mux.HandleFunc("GET /metrics", s.metrics)
	mux.Handle("/", http.FileServer(http.Dir("frontend/dist")))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if s.Token != "" && r.Header.Get("Authorization") != "Bearer "+s.Token {
				failure(w, 401, fmt.Errorf("API token required"))
				return
			}
			if r.Method != "GET" {
				origin := r.Header.Get("Origin")
				if origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
					failure(w, 403, fmt.Errorf("cross-origin mutation rejected"))
					return
				}
			}
			// Artifact reads update cache recency, predictor state and counters too.
			if r.Method != "GET" || strings.HasPrefix(r.URL.Path, "/api/artifacts/") {
				s.admission.Lock()
				defer s.admission.Unlock()
				s.mu.Lock()
				closed := s.closed
				key := r.Header.Get("X-Benchmark-Key")
				busy := key != s.benchmarkKey
				s.mu.Unlock()
				if closed {
					failure(w, 503, fmt.Errorf("server is shutting down"))
					return
				}
				if busy && r.URL.Path != "/api/benchmarks/cancel" {
					failure(w, 409, fmt.Errorf("isolated benchmark in progress"))
					return
				}
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	runs := s.Engine.List()
	hits, computed, skipped := 0, 0, 0
	saved, cpu := 0., 0.
	for _, run := range runs {
		for _, t := range run.Tasks {
			switch t.State {
			case "cache_hit":
				hits++
			case "computed":
				computed++
			case "skipped":
				skipped++
			}
			saved += t.EstimatedSavedSeconds
			cpu += t.CPUSeconds
		}
	}
	s.mu.Lock()
	busy := s.benchmarkKey != ""
	s.mu.Unlock()
	reply(w, 200, map[string]any{"runs": runs, "cache": s.Engine.Cache.Snapshot(), "results": s.Engine.Results.Snapshot(), "scratch": s.Engine.ScratchSnapshot(), "workers": s.Pool.Snapshot(), "policies": cache.Policies, "benchmark_running": busy, "metadata": s.Engine.Repo.Mode(), "metrics": map[string]any{"experiments": len(runs), "cache_hits": hits, "computed": computed, "skipped": skipped, "estimated_saved_seconds": saved, "cpu_seconds": cpu, "throughput_per_minute": float64(len(runs)) / max(1, time.Since(s.started).Minutes())}})
}

func (s *Server) output(w http.ResponseWriter, r *http.Request) {
	b, entry, err := s.Engine.Results.Get(r.PathValue("id"), r.PathValue("node"))
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, results.ErrNotFound) {
			code = http.StatusNotFound
		}
		failure(w, code, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apache.parquet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+r.PathValue("node")+`.parquet"`)
	w.Header().Set("ETag", `"`+entry.Checksum+`"`)
	_, _ = w.Write(b)
}

func (s *Server) deleteOutputs(w http.ResponseWriter, r *http.Request) {
	run, ok := s.Engine.Get(r.PathValue("id"))
	if !ok {
		failure(w, 404, fmt.Errorf("run not found"))
		return
	}
	if run.State == "queued" || run.State == "running" {
		failure(w, 409, fmt.Errorf("wait for the run to finish before deleting outputs"))
		return
	}
	if err := s.Engine.Results.Delete(run.ID); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, results.ErrNotFound) {
			code = http.StatusNotFound
		}
		failure(w, code, err)
		return
	}
	reply(w, 200, map[string]string{"status": "outputs deleted; run history preserved"})
}
func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	var workflow dag.Workflow
	if e := decode(w, r, &workflow); e != nil {
		failure(w, 400, e)
		return
	}
	id, e := s.Engine.Start(workflow)
	if e != nil {
		failure(w, 422, e)
		return
	}
	reply(w, 202, map[string]string{"id": id})
}
func (s *Server) configure(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Policy string `json:"policy"`
		Budget int64  `json:"budget_bytes"`
	}
	if e := decode(w, r, &in); e != nil {
		failure(w, 400, e)
		return
	}
	if s.Engine.Active() != 0 {
		failure(w, 409, fmt.Errorf("wait for active runs before changing cache policy"))
		return
	}
	if e := s.Engine.Cache.Configure(in.Policy, in.Budget); e != nil {
		failure(w, 400, e)
		return
	}
	reply(w, 200, s.Engine.Cache.Snapshot())
}
func (s *Server) clear(w http.ResponseWriter, r *http.Request) {
	if s.Engine.Active() != 0 {
		failure(w, 409, fmt.Errorf("cannot clear cache during execution"))
		return
	}
	if e := s.Engine.Cache.Clear(); e != nil {
		failure(w, 500, e)
		return
	}
	reply(w, 200, map[string]string{"status": "cleared"})
}
func (s *Server) templates(w http.ResponseWriter, r *http.Request) {
	paths, e := filepath.Glob("workflows/*.json")
	if e != nil {
		failure(w, 500, e)
		return
	}
	out := []json.RawMessage{}
	for _, p := range paths {
		b, e := os.ReadFile(p)
		if e != nil {
			failure(w, 500, e)
			return
		}
		out = append(out, json.RawMessage(b))
	}
	reply(w, 200, out)
}
func (s *Server) artifact(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if len(key) != 64 {
		failure(w, 400, fmt.Errorf("invalid key"))
		return
	}
	b, entry, ok := s.Engine.Cache.Get(key)
	if !ok {
		failure(w, 404, fmt.Errorf("artifact unavailable or integrity verification failed"))
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apache.parquet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+entry.Key+`.parquet"`)
	w.Header().Set("ETag", entry.Checksum)
	_, _ = w.Write(b)
}
func (s *Server) benchmarks(w http.ResponseWriter, r *http.Request) {
	records, e := s.Engine.Repo.List("benchmark")
	if e != nil {
		failure(w, 500, e)
		return
	}
	s.mu.Lock()
	seen := map[string]bool{}
	for i, raw := range records {
		var record struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &record) == nil {
			seen[record.ID] = true
			if fallback, ok := s.benchmarkFallback[record.ID]; ok {
				records[i] = fallback
			}
		}
	}
	for id, raw := range s.benchmarkFallback {
		if !seen[id] {
			records = append(records, raw)
		}
	}
	s.mu.Unlock()
	reply(w, 200, records)
}
func (s *Server) benchmark(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Policies []string `json:"policies"`
		Budget   int64    `json:"budget_bytes"`
		Repeats  int      `json:"repeats"`
		Count    int      `json:"count"`
		Seed     int      `json:"seed"`
		Workload string   `json:"workload"`
		Mode     string   `json:"mode"`
	}
	if e := decode(w, r, &in); e != nil {
		failure(w, 400, e)
		return
	}
	if in.Repeats < 2 || in.Repeats > 10 || in.Count < 2 || in.Count > 100 || in.Budget < 0 || in.Budget > 1<<30 || len(in.Policies) == 0 || len(in.Policies) > 10 {
		failure(w, 400, fmt.Errorf("invalid benchmark limits"))
		return
	}
	for _, p := range in.Policies {
		if _, ok := cache.NewPolicy(p); !ok {
			failure(w, 400, fmt.Errorf("unknown policy"))
			return
		}
	}
	if !strings.Contains("|repeated|sweep|random|bursty|shift|large-cheap|small-expensive|concurrent|", "|"+in.Workload+"|") || in.Workload == "" || (in.Mode != "real" && in.Mode != "simulation") {
		failure(w, 400, fmt.Errorf("unknown workload or mode"))
		return
	}
	s.mu.Lock()
	if s.benchmarkKey != "" || s.Engine.Active() > 0 {
		s.mu.Unlock()
		failure(w, 409, fmt.Errorf("engine must be idle"))
		return
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	_, _ = rand.Read(b)
	key := hex.EncodeToString(b)
	s.benchmarkKey = key
	ctx, cancel := context.WithCancel(context.Background())
	s.benchCancel = cancel
	done := make(chan struct{})
	s.benchDone = done
	s.mu.Unlock()
	original := s.Engine.Cache.Snapshot()
	record := map[string]any{"id": id, "state": "running", "kind": in.Mode, "config": in, "created": time.Now().UTC(), "original_policy": original["policy"], "original_budget_bytes": original["budget_bytes"]}
	if e := s.Engine.Repo.Save("benchmark", id, record); e != nil {
		cancel()
		s.mu.Lock()
		s.benchmarkKey = ""
		s.benchCancel = nil
		close(done)
		s.mu.Unlock()
		failure(w, 500, e)
		return
	}
	go func() {
		defer cancel()
		out := filepath.Join(s.Root, "benchmark-"+id+".json")
		python := s.Python
		if python == "" {
			python = "python3"
		}
		cmd := exec.CommandContext(ctx, python, "-m", "benchmarks.run", "--url", s.BaseURL, "--policies", strings.Join(in.Policies, ","), "--budget", strconv.FormatInt(in.Budget, 10), "--repeats", strconv.Itoa(in.Repeats), "--count", strconv.Itoa(in.Count), "--seed", strconv.Itoa(in.Seed), "--workload", in.Workload, "--mode", in.Mode, "--output", out)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
				if errors.Is(err, syscall.ESRCH) {
					return os.ErrProcessDone
				}
				return err
			}
			return nil
		}
		cmd.WaitDelay = 5 * time.Second
		cmd.Env = append(os.Environ(), "BENCHMARK_KEY="+key, "CACHEMEIFYOUCAN_TOKEN="+s.Token)
		output, e := cmd.CombinedOutput()
		// The child has exited. Block late owner requests before cancelling and
		// draining its runs; the reservation began with an idle engine.
		s.admission.Lock()
		defer func() {
			s.mu.Lock()
			s.benchmarkKey = ""
			s.benchCancel = nil
			close(done)
			s.mu.Unlock()
			s.admission.Unlock()
		}()
		s.Engine.CancelActiveAndWait()
		record["state"] = "completed"
		if ctx.Err() != nil {
			record["state"] = "cancelled"
		} else if e != nil {
			record["state"] = "failed"
			record["error"] = e.Error() + ": " + string(output)
		} else {
			data, err := os.ReadFile(out)
			if err != nil {
				record["state"] = "failed"
				record["error"] = err.Error()
			} else {
				var result any
				if err = json.Unmarshal(data, &result); err != nil {
					record["state"] = "failed"
					record["error"] = err.Error()
				} else {
					record["result"] = result
				}
			}
		}
		if err := s.Engine.Cache.Configure(original["policy"].(string), original["budget_bytes"].(int64)); err != nil {
			record["state"] = "failed"
			record["cleanup_error"] = "cache restoration failed: " + err.Error()
			record["error"] = record["cleanup_error"]
			log.Printf("benchmark %s cleanup: %v", id, err)
		}
		record["finished"] = time.Now().UTC()
		var saveErr error
		for attempt := 0; attempt < 3; attempt++ {
			saveErr = s.Engine.Repo.Save("benchmark", id, record)
			if saveErr == nil {
				break
			}
			time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
		}
		if saveErr != nil {
			log.Printf("benchmark %s terminal metadata persistence failed: %v", id, saveErr)
			record["execution_state"] = record["state"]
			record["state"] = "failed"
			record["error"] = "terminal metadata persistence failed: " + saveErr.Error()
			raw, _ := json.Marshal(record)
			s.mu.Lock()
			if s.benchmarkFallback == nil {
				s.benchmarkFallback = map[string]json.RawMessage{}
			}
			s.benchmarkFallback[id] = raw
			s.mu.Unlock()
		}
	}()
	reply(w, 202, map[string]string{"id": id})
}
func (s *Server) cancelBenchmark(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.benchmarkKey == "" {
		failure(w, 409, fmt.Errorf("no active benchmark"))
		return
	}
	s.benchCancel()
	reply(w, 202, map[string]string{"status": "cancelling"})
}
func (s *Server) Close() {
	s.admission.Lock()
	s.mu.Lock()
	s.closed = true
	done := s.benchDone
	if s.benchCancel != nil {
		s.benchCancel()
	}
	s.mu.Unlock()
	s.admission.Unlock()
	if done != nil {
		<-done
	}
}
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	snap := s.Engine.Cache.Snapshot()
	stats := snap["stats"].(cache.Stats)
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "# TYPE cachemeifyoucan_persistence_failures_total counter\ncachemeifyoucan_persistence_failures_total %d\n", stats.PersistenceFailures)
	fmt.Fprintf(w, "# TYPE cachemeifyoucan_cache_hits_total counter\ncachemeifyoucan_cache_hits_total %d\n# TYPE cachemeifyoucan_cache_misses_total counter\ncachemeifyoucan_cache_misses_total %d\n# TYPE cachemeifyoucan_cache_bytes gauge\ncachemeifyoucan_cache_bytes %d\n# TYPE cachemeifyoucan_active_runs gauge\ncachemeifyoucan_active_runs %d\n# TYPE cachemeifyoucan_evictions_total counter\ncachemeifyoucan_evictions_total %d\n# TYPE cachemeifyoucan_prediction_seconds_total counter\ncachemeifyoucan_prediction_seconds_total %f\n", stats.Hits, stats.Misses, snap["used_bytes"], s.Engine.Active(), stats.Evictions, stats.PredictionSeconds)
}
