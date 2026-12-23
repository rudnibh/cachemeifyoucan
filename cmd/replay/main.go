// replay evaluates the same policy implementations against causal, synthetic traces.
package main

import (
	"cachemeifyoucan/internal/cache"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"
)

type Event struct {
	Key        string  `json:"key"`
	Size       int64   `json:"size"`
	Compute    float64 `json:"compute_seconds"`
	Read       float64 `json:"read_seconds"`
	Write      float64 `json:"write_seconds"`
	References int     `json:"queued_references"`
}
type Request struct {
	Policy string  `json:"policy"`
	Budget int64   `json:"budget"`
	Events []Event `json:"events"`
}

func main() {
	var req Request
	if e := json.NewDecoder(os.Stdin).Decode(&req); e != nil {
		panic(e)
	}
	p, ok := cache.NewPolicy(req.Policy)
	if !ok || req.Budget < 0 {
		panic("invalid policy or budget")
	}
	entries := map[string]*cache.Entry{}
	model := &cache.Predictor{}
	var used, hitBytes, requested int64
	hits, misses, evictions := 0, 0, 0
	elapsed, recompute, reads, writes, inflation, prediction := 0., 0., 0., 0., 0., 0.
	latencies := []float64{}
	for i, event := range req.Events {
		if event.Size < 1 || event.Compute < 0 || event.Read < 0 || event.Write < 0 {
			panic("invalid event")
		}
		requested += event.Size
		now := time.Unix(int64(i), 0)
		c := cache.Context{Now: now, Queued: map[string]int{event.Key: event.References}, Pressure: float64(used) / float64(max(1, req.Budget)), Inflation: inflation, Model: model}
		start := time.Now()
		if e, hit := entries[event.Key]; hit && p.Name() != "none" {
			model.Observe(event.Key, e, c)
			hits++
			hitBytes += event.Size
			e.Frequency++
			e.LastAccess = now
			e.ReadSeconds = .8*e.ReadSeconds + .2*event.Read
			e.Priority = inflation + e.ComputeSeconds/float64(e.Size)
			reads += event.Read
			elapsed += event.Read
			latencies = append(latencies, event.Read)
		} else {
			misses++
			e := &cache.Entry{Key: event.Key, Size: event.Size, Created: now, LastAccess: now, Frequency: 1, ComputeSeconds: event.Compute, ReadSeconds: event.Read, WriteSeconds: event.Write, Priority: inflation + event.Compute/float64(event.Size)}
			model.Observe(event.Key, e, c)
			e.Utility = p.Score(e, c)
			admit := p.Admit(e, c) && event.Size <= req.Budget
			if admit && p.Name() == "adaptive" && used+event.Size > req.Budget {
				minimum := 1e300
				for _, old := range entries {
					minimum = min(minimum, p.Score(old, c))
				}
				if e.Utility < minimum {
					admit = false
				}
			}
			cost := event.Compute
			recompute += cost
			if admit {
				cost += event.Write
				writes += event.Write
				entries[event.Key] = e
				used += event.Size
				for used > req.Budget {
					keys := []string{}
					for k := range entries {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					victim := ""
					lowest := 0.
					for _, k := range keys {
						score := p.Score(entries[k], c)
						if victim == "" || score < lowest {
							victim = k
							lowest = score
						}
					}
					if p.Name() == "greedydual-size" {
						inflation = lowest
					}
					used -= entries[victim].Size
					delete(entries, victim)
					evictions++
				}
			}
			elapsed += cost
			latencies = append(latencies, cost)
		}
		prediction += time.Since(start).Seconds()
	}
	sort.Float64s(latencies)
	median, p95 := 0., 0.
	if len(latencies) > 0 {
		median = latencies[len(latencies)/2]
		p95 = latencies[min(len(latencies)-1, int(.95*float64(len(latencies))))]
	}
	result := map[string]any{"kind": "simulation", "policy": req.Policy, "budget_bytes": req.Budget, "duration_seconds": elapsed, "recomputation_seconds": recompute, "cache_read_seconds": reads, "cache_write_seconds": writes, "prediction_seconds": prediction, "cache_hits": hits, "cache_misses": misses, "hit_rate": float64(hits) / float64(max(1, hits+misses)), "byte_hit_rate": float64(hitBytes) / float64(max(int64(1), requested)), "storage_bytes": used, "evictions": evictions, "median_seconds": median, "p95_seconds": p95, "throughput_per_second": float64(len(req.Events)) / max(1e-12, elapsed)}
	b, _ := json.Marshal(result)
	fmt.Println(string(b))
}
