package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func swarmRunsFilePath(workspace string) string {
	ws := strings.TrimSpace(workspace)
	if ws != "" {
		return filepath.Join(ws, ".crypton", "swarm_runs.json")
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "crypton", "swarm_runs.json")
}

func (st *orchestratorStore) persist(rec orchestratorRunRecord) {
	path := swarmRunsFilePath(rec.WorkspacePath)
	if path == "" {
		return
	}
	snapshot := st.list(rec.WorkspacePath, st.maxRuns)
	if len(snapshot) == 0 {
		snapshot = []orchestratorRunRecord{cloneOrchestratorRecord(rec)}
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = atomicWriteJSONDurable(path, data)
}

func (st *orchestratorStore) loadFromDisk(workspace string) int {
	path := swarmRunsFilePath(workspace)
	if path == "" {
		return 0
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return 0
	}
	var saved []orchestratorRunRecord
	if err := json.Unmarshal(raw, &saved); err != nil {
		return 0
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	loaded := 0
	for _, rec := range saved {
		if strings.TrimSpace(rec.RunID) == "" {
			continue
		}
		if _, exists := st.runs[rec.RunID]; exists {
			continue
		}
		// Previously running records from a crashed process are marked interrupted.
		if rec.Status == "running" {
			rec.Status = "cancelled"
			if rec.Error == "" {
				rec.Error = "Interrupted before completion"
			}
		}
		st.runs[rec.RunID] = &orchestratorActiveRun{record: cloneOrchestratorRecord(rec)}
		st.order = append(st.order, rec.RunID)
		loaded++
	}
	return loaded
}
