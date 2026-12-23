package api

import (
	"cachemeifyoucan/internal/cache"
	"cachemeifyoucan/internal/engine"
	"cachemeifyoucan/internal/metadata"
	"cachemeifyoucan/internal/worker"
	"context"
	"net/http/httptest"
	"strings"
	"testing"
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
