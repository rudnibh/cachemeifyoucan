package worker

import (
	"cachemeifyoucan/internal/dag"
	"context"
	"fmt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/structpb"
	"sync"
	"time"
)

type Endpoint struct {
	Address     string         `json:"address"`
	Available   bool           `json:"available"`
	Busy        bool           `json:"busy"`
	Environment string         `json:"environment"`
	Health      map[string]any `json:"health"`
	conn        *grpc.ClientConn
	gate        chan struct{}
}
type Pool struct {
	mu    sync.Mutex
	nodes []*Endpoint
}
type Result struct {
	Path           string
	Checksum       string
	ComputeSeconds float64
	CPUSeconds     float64
}

func New(addresses []string) (*Pool, error) {
	p := &Pool{}
	for _, a := range addresses {
		c, e := grpc.NewClient(a, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(4<<20)))
		if e != nil {
			return nil, e
		}
		p.nodes = append(p.nodes, &Endpoint{Address: a, conn: c, gate: make(chan struct{}, 1)})
	}
	return p, nil
}
func call(ctx context.Context, n *Endpoint, method string, in map[string]any) (map[string]any, error) {
	req, e := structpb.NewStruct(in)
	if e != nil {
		return nil, e
	}
	out := &structpb.Struct{}
	e = n.conn.Invoke(ctx, "/cachemeifyoucan.Worker/"+method, req, out)
	// gRPC status errors do not wrap context.Canceled/DeadlineExceeded.
	// Preserve local context semantics for the scheduler's terminal states.
	if e != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out.AsMap(), e
}
func (p *Pool) Refresh(ctx context.Context) {
	var wg sync.WaitGroup
	for _, n := range p.nodes {
		wg.Add(1)
		go func(n *Endpoint) {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			h, e := call(c, n, "Health", map[string]any{})
			p.mu.Lock()
			defer p.mu.Unlock()
			n.Available = e == nil
			if e == nil {
				n.Health = h
				n.Environment, _ = h["environment"].(string)
			}
		}(n)
	}
	wg.Wait()
}
func (p *Pool) Environment() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range p.nodes {
		if n.Available {
			return n.Environment, nil
		}
	}
	return "", fmt.Errorf("no healthy workers")
}
func (p *Pool) Execute(ctx context.Context, n dag.Node, key string, inputs []string) (Result, error) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		p.mu.Lock()
		var chosen *Endpoint
		for _, w := range p.nodes {
			if w.Available && w.Environment == n.Environment {
				select {
				case w.gate <- struct{}{}:
					chosen = w
					w.Busy = true
				default:
				}
				if chosen != nil {
					break
				}
			}
		}
		p.mu.Unlock()
		if chosen != nil {
			defer func() { <-chosen.gate; p.mu.Lock(); chosen.Busy = false; p.mu.Unlock() }()
			list := []any{}
			for _, s := range inputs {
				list = append(list, s)
			}
			out, e := call(ctx, chosen, "Execute", map[string]any{"operation": n.Operation, "version": n.Version, "parameters": n.Parameters, "environment": n.Environment, "key": key, "inputs": list})
			if e != nil {
				return Result{}, e
			}
			r := Result{}
			r.Path, _ = out["path"].(string)
			r.Checksum, _ = out["checksum"].(string)
			r.ComputeSeconds, _ = out["compute_seconds"].(float64)
			r.CPUSeconds, _ = out["cpu_seconds"].(float64)
			if r.Path == "" || r.Checksum == "" {
				return r, fmt.Errorf("invalid worker result")
			}
			return r, nil
		}
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-ticker.C:
		}
	}
}
func (p *Pool) Snapshot() []Endpoint {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []Endpoint{}
	for _, n := range p.nodes {
		out = append(out, Endpoint{Address: n.Address, Available: n.Available, Busy: n.Busy, Environment: n.Environment, Health: n.Health})
	}
	return out
}
func (p *Pool) Close() {
	for _, n := range p.nodes {
		_ = n.conn.Close()
	}
}
