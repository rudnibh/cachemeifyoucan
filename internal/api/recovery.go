package api

import (
	"encoding/json"
	"fmt"
	"time"
)

// RecoverBenchmarks is called once before serving requests. The previous
// orchestrator's private ownership keys are never restored.
func (s *Server) RecoverBenchmarks() error {
	rows, err := s.Engine.Repo.List("benchmark")
	if err != nil {
		return err
	}
	var pending []map[string]any
	var newest map[string]any
	latest := time.Time{}
	for _, raw := range rows {
		var record map[string]any
		if err := json.Unmarshal(raw, &record); err != nil {
			return err
		}
		if record["state"] != "running" {
			continue
		}
		id, ok := record["id"].(string)
		if !ok || id == "" {
			return fmt.Errorf("benchmark recovery: missing ID")
		}
		created, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(record["created"]))
		if newest == nil || created.After(latest) {
			newest = record
			latest = created
		}
		pending = append(pending, record)
	}
	restored := false
	if newest != nil {
		policy, ok := newest["original_policy"].(string)
		budget, hasBudget := newest["original_budget_bytes"].(float64)
		if ok && hasBudget {
			if budget < 0 || budget > 10<<30 || budget != float64(int64(budget)) {
				return fmt.Errorf("invalid recovered cache budget")
			}
			if err := s.Engine.Cache.Configure(policy, int64(budget)); err != nil {
				return fmt.Errorf("restore interrupted benchmark: %w", err)
			}
			restored = true
		}
	}
	for _, record := range pending {
		record["state"] = "interrupted"
		record["finished"] = time.Now().UTC()
		record["error"] = "orchestrator restarted; resubmit campaign for complete evidence"
		record["recovered_configuration"] = restored
		if err := s.Engine.Repo.Save("benchmark", record["id"].(string), record); err != nil {
			return err
		}
	}
	return nil
}
