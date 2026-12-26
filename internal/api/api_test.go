package api

import (
	"cachemeifyoucan/internal/cache"
	"cachemeifyoucan/internal/dag"
	"cachemeifyoucan/internal/engine"
	"cachemeifyoucan/internal/metadata"
	"cachemeifyoucan/internal/worker"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAPIValidationAndAuth(t *testing.T) {
	root := t.TempDir()
	c, e := cache.Open(root+"/cache", 100, "lru")
	if e != nil {
		t.Fatal(e)
	}
	repo, e := metadata.Open(context.Background(), root, "")
	if e != nil {
		t.Fatal(e)
	}
	pool, e := worker.New(nil)
	if e != nil {
		t.Fatal(e)
	}
	eng, e := engine.New(root, c, repo, pool)
	if e != nil {
		t.Fatal(e)
	}
	defer eng.Shutdown()
	s := &Server{Engine: eng, Pool: pool, Root: root, Token: "test-only"}
	h := s.Handler()
	for _, tc := range []struct {
		method, path, body, token, origin string
		status                            int
	}{{"GET", "/api/state", "", "", "", 401}, {"GET", "/api/state", "", "test-only", "", 200}, {"POST", "/api/runs", `{"name":"bad","nodes":[]}`, "test-only", "", 422}, {"POST", "/api/runs", `{"unknown":1}`, "test-only", "", 400}, {"PUT", "/api/cache", `{"policy":"bad","budget_bytes":10}`, "test-only", "", 400}, {"PUT", "/api/cache", `{"policy":"lru","budget_bytes":-1}`, "test-only", "", 400}, {"PUT", "/api/cache", `{"policy":"lru","budget_bytes":10}`, "test-only", "https://evil.example", 403}, {"GET", "/api/runs/missing", "", "test-only", "", 404}} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		req.Header.Set("Origin", tc.origin)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != tc.status {
			t.Errorf("%s %s: got %d want %d: %s", tc.method, tc.path, out.Code, tc.status, out.Body.String())
		}
	}
}

type gatedWorker struct {
	entered chan struct{}
	release chan struct{}
}

func (g *gatedWorker) Environment() (string, error) {
	close(g.entered)
	<-g.release
	return "test-env", nil
}

func (g *gatedWorker) Execute(ctx context.Context, _ dag.Node, _ string, _ []string) (worker.Result, error) {
	<-ctx.Done()
	return worker.Result{}, ctx.Err()
}

func reservationServer(t *testing.T, executor engine.Executor) (*Server, http.Handler) {
	t.Helper()
	root := t.TempDir()
	c, err := cache.Open(filepath.Join(root, "cache"), 100, "lru")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := metadata.Open(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	eng, err := engine.New(root, c, repo, executor)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Engine: eng, Root: root}
	t.Cleanup(eng.Shutdown)
	t.Cleanup(s.Close)
	return s, s.Handler()
}

const benchmarkRequest = `{"policies":["lru"],"budget_bytes":100,"repeats":2,"count":2,"workload":"repeated","mode":"real"}`

type gatedBody struct {
	io.Reader
	once             sync.Once
	entered, release chan struct{}
}

func (b *gatedBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.entered); <-b.release })
	return b.Reader.Read(p)
}

func TestControlAdmissionWaitsForRunSubmission(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"PUT", "/api/cache", `{"policy":"fifo","budget_bytes":200}`},
		{"DELETE", "/api/cache", ""},
		{"POST", "/api/benchmarks", benchmarkRequest},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			g := &gatedWorker{entered: make(chan struct{}), release: make(chan struct{})}
			s, h := reservationServer(t, g)
			workflow, err := os.ReadFile("../../workflows/ml.json")
			if err != nil {
				t.Fatal(err)
			}
			started := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				out := httptest.NewRecorder()
				h.ServeHTTP(out, httptest.NewRequest("POST", "/api/runs", strings.NewReader(string(workflow))))
				started <- out
			}()
			<-g.entered
			finished := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				out := httptest.NewRecorder()
				h.ServeHTTP(out, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
				finished <- out
			}()
			select {
			case out := <-finished:
				close(g.release)
				<-started
				t.Fatalf("control operation passed an in-flight submission: %d %s", out.Code, out.Body.String())
			case <-time.After(50 * time.Millisecond):
			}
			close(g.release)
			if out := <-started; out.Code != 202 {
				t.Fatalf("start: %s", out.Body.String())
			}
			if out := <-finished; out.Code != 409 {
				t.Fatalf("control: %d %s", out.Code, out.Body.String())
			}
			if snap := s.Engine.Cache.Snapshot(); snap["policy"] != "lru" || snap["budget_bytes"] != int64(100) {
				t.Fatalf("cache changed: %v", snap)
			}
		})
	}
}

func TestBenchmarkReservationAndPrivateKey(t *testing.T) {
	s, h := reservationServer(t, nil)
	// The child stays alive until cancellation, without running a scientific campaign.
	s.Python = filepath.Join(t.TempDir(), "benchmark-child")
	if err := os.WriteFile(s.Python, []byte("#!/bin/sh\nexec sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, key string) *httptest.ResponseRecorder {
		out := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Benchmark-Key", key)
		h.ServeHTTP(out, r)
		return out
	}
	body := &gatedBody{Reader: strings.NewReader(benchmarkRequest), entered: make(chan struct{}), release: make(chan struct{})}
	started := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("POST", "/api/benchmarks", body))
		started <- out
	}()
	<-body.entered
	cleared := make(chan *httptest.ResponseRecorder, 1)
	go func() { cleared <- request("DELETE", "/api/cache", "", "") }()
	select {
	case out := <-cleared:
		close(body.release)
		<-started
		t.Fatalf("cache clear passed in-flight reservation: %d", out.Code)
	case <-time.After(50 * time.Millisecond):
	}
	close(body.release)
	out := <-started
	if out := <-cleared; out.Code != 409 {
		t.Fatalf("cache clear bypassed reservation: %d", out.Code)
	}
	if out.Code != 202 {
		t.Fatalf("benchmark: %s", out.Body.String())
	}
	var response map[string]string
	if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	key := s.benchmarkKey
	s.mu.Unlock()
	if key == "" || key == response["id"] {
		t.Fatal("reservation key must differ from public ID")
	}
	for _, suppliedKey := range []string{"", response["id"]} {
		for _, tc := range []struct{ method, path, body string }{
			{"POST", "/api/runs", `{}`},
			{"PUT", "/api/cache", `{"policy":"fifo","budget_bytes":200}`},
			{"DELETE", "/api/cache", ""},
			{"GET", "/api/artifacts/" + strings.Repeat("a", 64), ""},
			{"POST", "/api/benchmarks", benchmarkRequest},
		} {
			if out := request(tc.method, tc.path, tc.body, suppliedKey); out.Code != 409 {
				t.Fatalf("reservation admitted %s %s: %d", tc.method, tc.path, out.Code)
			}
		}
	}
	if out := request("GET", "/api/cache", "", ""); out.Code != 200 {
		t.Fatal("snapshot should remain available")
	}
	if out := request("GET", "/api/benchmarks", "", ""); strings.Contains(out.Body.String(), key) {
		t.Fatal("private key exposed in history")
	}
	if out := request("PUT", "/api/cache", `{"policy":"fifo","budget_bytes":200}`, key); out.Code != 200 {
		t.Fatalf("owner blocked: %s", out.Body.String())
	}
	if out := request("POST", "/api/benchmarks/cancel", "", ""); out.Code != 202 {
		t.Fatal("cancel blocked")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		done := s.benchmarkKey == "" && s.benchCancel == nil
		s.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("reservation not released")
		}
		time.Sleep(time.Millisecond)
	}
	if out := request("DELETE", "/api/cache", "", ""); out.Code != 200 {
		t.Fatal("cache remained reserved")
	}
}

func TestFailedBenchmarkReleasesReservation(t *testing.T) {
	s, h := reservationServer(t, nil)
	s.Python = filepath.Join(t.TempDir(), "missing-python")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("POST", "/api/benchmarks", strings.NewReader(benchmarkRequest)))
	if out.Code != 202 {
		t.Fatalf("start: %s", out.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		done := s.benchmarkKey == "" && s.benchCancel == nil
		s.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("failed child retained reservation")
		}
		time.Sleep(time.Millisecond)
	}
	rows, err := s.Engine.Repo.List("benchmark")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected failure record: %d", len(rows))
	}
	var record map[string]any
	if err := json.Unmarshal(rows[0], &record); err != nil {
		t.Fatal(err)
	}
	if record["state"] != "failed" || record["error"] == nil {
		t.Fatalf("missing failure: %v", record)
	}
}
