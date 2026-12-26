package main

import (
	"cachemeifyoucan/internal/api"
	"cachemeifyoucan/internal/cache"
	"cachemeifyoucan/internal/engine"
	"cachemeifyoucan/internal/metadata"
	"cachemeifyoucan/internal/worker"
	"context"
	"encoding/json"
	"github.com/redis/go-redis/v9"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root, err := filepath.Abs(env("DATA_DIR", "var"))
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		log.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(root, "engine.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Fatal("one orchestrator per artifact volume is supported: ", err)
	}
	budget, err := strconv.ParseInt(env("CACHE_BUDGET_BYTES", "67108864"), 10, 64)
	if err != nil {
		log.Fatal(err)
	}
	store, err := cache.Open(filepath.Join(root, "cache"), budget, env("CACHE_POLICY", "adaptive"))
	if err != nil {
		log.Fatal(err)
	}
	repo, err := metadata.Open(ctx, root, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer repo.Close()
	pool, err := worker.New(strings.Split(env("WORKERS", "127.0.0.1:50051"), ","))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	pool.Refresh(ctx)
	resultBudget, err := strconv.ParseInt(env("RESULT_BUDGET_BYTES", "1073741824"), 10, 64)
	if err != nil {
		log.Fatal(err)
	}
	eng, err := engine.New(root, store, repo, pool, resultBudget)
	if err != nil {
		log.Fatal(err)
	}
	scratchBudget, err := strconv.ParseInt(env("SCRATCH_BUDGET_BYTES", "2147483648"), 10, 64)
	if err != nil {
		log.Fatal(err)
	}
	if err = eng.ConfigureScratch(scratchBudget); err != nil {
		log.Fatal(err)
	}
	var hot *redis.Client
	if url := os.Getenv("REDIS_URL"); url != "" {
		options, err := redis.ParseURL(url)
		if err != nil {
			log.Fatal(err)
		}
		hot = redis.NewClient(options)
		if err = hot.Ping(ctx).Err(); err != nil {
			log.Fatal(err)
		}
		defer hot.Close()
	}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pool.Refresh(ctx)
				snapshot := store.Snapshot()
				if err := repo.Save("cache", "current", snapshot); err != nil {
					log.Printf("cache metadata: %v", err)
				}
				if hot != nil {
					b, _ := json.Marshal(pool.Snapshot())
					c, cancel := context.WithTimeout(ctx, time.Second)
					if err := hot.Set(c, "cachemeifyoucan:workers", b, 6*time.Second).Err(); err != nil {
						log.Printf("hot metadata: %v", err)
					}
					cancel()
				}
			}
		}
	}()
	listen := env("LISTEN", "127.0.0.1:8080")
	app := &api.Server{Engine: eng, Pool: pool, Root: root, Token: os.Getenv("API_TOKEN"), Python: env("PYTHON", "python3"), BaseURL: env("API_INTERNAL_URL", "http://127.0.0.1:8080")}
	if err := app.RecoverBenchmarks(); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: listen, Handler: app.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		log.Printf("cachemeifyoucan listening on %s", listen)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Print(err)
			stop()
		}
	}()
	<-ctx.Done()
	app.Close()
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(c)
	eng.Shutdown()
}
