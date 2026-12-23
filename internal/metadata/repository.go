package metadata

import (
	"cachemeifyoucan/internal/cache"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Repository struct {
	mu   sync.Mutex
	root string
	db   *pgxpool.Pool
}

func Open(ctx context.Context, root, dsn string) (*Repository, error) {
	r := &Repository{root: filepath.Join(root, "metadata")}
	if e := os.MkdirAll(r.root, 0700); e != nil {
		return nil, e
	}
	if dsn != "" {
		db, e := pgxpool.New(ctx, dsn)
		if e != nil {
			return nil, e
		}
		r.db = db
		_, e = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS records (kind text NOT NULL, id text NOT NULL, body jsonb NOT NULL, updated_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(kind,id)); CREATE INDEX IF NOT EXISTS records_updated ON records(updated_at DESC)`)
		if e != nil {
			db.Close()
			return nil, e
		}
	}
	return r, nil
}
func (r *Repository) Save(kind, id string, value any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, e := json.Marshal(value)
	if e != nil {
		return e
	}
	if r.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, e = r.db.Exec(ctx, `INSERT INTO records(kind,id,body) VALUES($1,$2,$3) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body,updated_at=now()`, kind, id, b)
		return e
	}
	return cache.Atomic(filepath.Join(r.root, fmt.Sprintf("%s-%s.json", kind, id)), b)
}
func (r *Repository) List(kind string) ([]json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []json.RawMessage{}
	if r.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rows, e := r.db.Query(ctx, `SELECT body FROM records WHERE kind=$1 ORDER BY updated_at DESC`, kind)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		for rows.Next() {
			var b []byte
			if e = rows.Scan(&b); e != nil {
				return nil, e
			}
			out = append(out, json.RawMessage(b))
		}
		return out, rows.Err()
	}
	paths, e := filepath.Glob(filepath.Join(r.root, kind+"-*.json"))
	if e != nil {
		return nil, e
	}
	for _, p := range paths {
		b, e := os.ReadFile(p)
		if e != nil {
			return nil, e
		}
		if !json.Valid(b) {
			return nil, fmt.Errorf("corrupt metadata: %s", p)
		}
		out = append(out, json.RawMessage(b))
	}
	return out, nil
}
func (r *Repository) Close() {
	if r.db != nil {
		r.db.Close()
	}
}
func (r *Repository) Mode() string {
	if r.db != nil {
		return "postgresql"
	}
	return "local-journal"
}
