package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type openModelFamilyProfile struct {
	Family      string  `json:"family"`
	Temperature float64 `json:"temperature"`
	TopP        float64 `json:"topP"`
	ToolFormat  string  `json:"toolFormat"`
	SystemTip   string  `json:"systemTip"`
}

func getOpenModelFamilyProfiles() []openModelFamilyProfile {
	return []openModelFamilyProfile{
		{
			Family:      "qwen",
			Temperature: 0.2,
			TopP:        0.85,
			ToolFormat:  "xml-json",
			SystemTip:   "Model profile (Qwen): Emit compact, exact edits with edit_file or write_file. Avoid repeating full files verbatim in prose.",
		},
		{
			Family:      "deepseek",
			Temperature: 0.15,
			TopP:        0.9,
			ToolFormat:  "deepseek-block",
			SystemTip:   "Model profile (DeepSeek): Keep reasoning concise inside thinking blocks and execute verification tools immediately after editing.",
		},
		{
			Family:      "llama",
			Temperature: 0.2,
			TopP:        0.9,
			ToolFormat:  "python-tag-json",
			SystemTip:   "Model profile (Llama/Muse): Call one clean JSON tool block per action and rely strictly on returned file contents.",
		},
		{
			Family:      "glm",
			Temperature: 0.25,
			TopP:        0.85,
			ToolFormat:  "xml-function",
			SystemTip:   "Model profile (GLM): Prefer minimal diffs and run lsp_diagnostics or tests before reporting success.",
		},
		{
			Family:      "mistral",
			Temperature: 0.15,
			TopP:        0.9,
			ToolFormat:  "mistral-array",
			SystemTip:   "Model profile (Mistral/Devstral): Batch independent read calls together and verify syntax/types after every edit.",
		},
		{
			Family:      "gemma",
			Temperature: 0.2,
			TopP:        0.9,
			ToolFormat:  "fenced-json",
			SystemTip:   "Model profile (Gemma): Use precise parameter names matching the tool schema and confirm line numbers before patching.",
		},
		{
			Family:      "generic",
			Temperature: 0.2,
			TopP:        0.9,
			ToolFormat:  "auto",
			SystemTip:   "Model profile (Open-weight): Inspect files before editing, apply minimal patches, and verify with tests.",
		},
	}
}

func getOpenModelFamilyProfile(model string) openModelFamilyProfile {
	m := strings.ToLower(strings.TrimSpace(model))
	profiles := getOpenModelFamilyProfiles()
	for _, p := range profiles {
		switch p.Family {
		case "qwen":
			if strings.Contains(m, "qwen") {
				return p
			}
		case "deepseek":
			if strings.Contains(m, "deepseek") {
				return p
			}
		case "llama":
			if strings.Contains(m, "llama") || strings.Contains(m, "muse") {
				return p
			}
		case "glm":
			if strings.Contains(m, "glm") {
				return p
			}
		case "mistral":
			if strings.Contains(m, "mistral") || strings.Contains(m, "devstral") || strings.Contains(m, "codestral") {
				return p
			}
		case "gemma":
			if strings.Contains(m, "gemma") {
				return p
			}
		}
	}
	return profiles[len(profiles)-1]
}

type openBenchTask struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Prompt     string `json:"prompt"`
	TargetFile string `json:"targetFile"`
	StarterGo  string `json:"starterGo"`
	TestFile   string `json:"testFile"`
	TestGo     string `json:"testGo"`
}

func getOpenBenchTasks() []openBenchTask {
	return []openBenchTask{
		{
			ID:         "slice-dedupe",
			Title:      "Order-preserving string deduplication",
			Prompt:     "Return the complete Go file solution.go implementing Dedupe(items []string) []string preserving first-seen order. Output only Go code inside a ```go fenced block.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\n\nfunc Dedupe(items []string) []string {\n\treturn items\n}\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench

import (
	"reflect"
	"testing"
)

func TestDedupe(t *testing.T) {
	got := Dedupe([]string{"a", "b", "a", "c", "b", ""})
	want := []string{"a", "b", "c", ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if len(Dedupe(nil)) != 0 {
		t.Fatalf("expected empty slice for nil")
	}
}
`,
		},
		{
			ID:         "rate-window",
			Title:      "Sliding-window event counter",
			Prompt:     "Return the complete Go file solution.go implementing CountRecent(timestamps []int64, now, window int64) int counting timestamps in [now-window, now]. Output only Go code inside a ```go fenced block.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\n\nfunc CountRecent(timestamps []int64, now, window int64) int {\n\treturn 0\n}\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench

import "testing"

func TestCountRecent(t *testing.T) {
	ts := []int64{10, 50, 90, 100, 105}
	if got := CountRecent(ts, 100, 50); got != 3 {
		t.Fatalf("got %d want 3", got)
	}
	if got := CountRecent(ts, 100, -1); got != 0 {
		t.Fatalf("negative window got %d want 0", got)
	}
}
`,
		},
		{
			ID:         "safe-path-join",
			Title:      "Traversal-safe path join",
			Prompt:     "Return the complete Go file solution.go implementing SafeJoin(root, rel string) (string, bool) using filepath.Clean and filepath.Rel so paths escaping root return (\"\", false). Output only Go code inside a ```go fenced block.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\n\nfunc SafeJoin(root, rel string) (string, bool) {\n\treturn \"\", false\n}\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench

import (
	"path/filepath"
	"testing"
)

func TestSafeJoin(t *testing.T) {
	root := t.TempDir()
	got, ok := SafeJoin(root, "sub/file.txt")
	if !ok || got != filepath.Join(root, "sub", "file.txt") {
		t.Fatalf("valid path failed: %q %v", got, ok)
	}
	if _, ok := SafeJoin(root, "../escape.txt"); ok {
		t.Fatalf("expected traversal rejection")
	}
}
`,
		},
	}
}

var reGoFencedBlock = regexp.MustCompile("(?is)```(?:go|golang)?\\s*([\\s\\S]*?)```")

func extractGoSource(output string) string {
	if m := reGoFencedBlock.FindStringSubmatch(output); len(m) > 1 {
		return strings.TrimSpace(m[1]) + "\n"
	}
	return strings.TrimSpace(output) + "\n"
}

func runGoBenchTaskCheck(ctx context.Context, task openBenchTask, candidateGo string) (bool, string) {
	dir, err := os.MkdirTemp("", "crypton-bench-*")
	if err != nil {
		return false, err.Error()
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module bench\n\ngo 1.22\n"), 0o600); err != nil {
		return false, err.Error()
	}
	if err := os.WriteFile(filepath.Join(dir, task.TargetFile), []byte(candidateGo), 0o600); err != nil {
		return false, err.Error()
	}
	if err := os.WriteFile(filepath.Join(dir, task.TestFile), []byte(task.TestGo), 0o600); err != nil {
		return false, err.Error()
	}
	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "go", "test", "-count=1", "./...")
	cmd.Dir = dir
	hideCmdWindow(cmd)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return false, strings.TrimSpace(buf.String())
	}
	return true, strings.TrimSpace(buf.String())
}

type openBenchTaskResult struct {
	TaskID         string `json:"taskId"`
	Title          string `json:"title"`
	OneShotPassed  bool   `json:"oneShotPassed"`
	BestOfNPassed  bool   `json:"bestOfNPassed"`
	DurationMs     int64  `json:"durationMs"`
	Detail         string `json:"detail,omitempty"`
}

type openBenchReport struct {
	Model          string                `json:"model"`
	Profile        openModelFamilyProfile `json:"profile"`
	CompareBestOfN bool                  `json:"compareBestOfN"`
	OneShotPassPct int                   `json:"oneShotPassPct"`
	BestOfNPassPct int                   `json:"bestOfNPassPct"`
	LiftPct        int                   `json:"liftPct"`
	Results        []openBenchTaskResult `json:"results"`
}

func runOpenModelCodingBenchmark(ctx context.Context, srv *Server, baseReq *http.Request, spec orchestratorModelSpec, compareBestOfN bool) openBenchReport {
	profile := getOpenModelFamilyProfile(spec.Model)
	tasks := getOpenBenchTasks()
	rep := openBenchReport{
		Model:          spec.displayName(),
		Profile:        profile,
		CompareBestOfN: compareBestOfN,
		Results:        make([]openBenchTaskResult, 0, len(tasks)),
	}
	oneShotWins := 0
	bestOfNWins := 0
	for _, tk := range tasks {
		started := time.Now()
		res := openBenchTaskResult{TaskID: tk.ID, Title: tk.Title}
		temp1 := profile.Temperature
		s1 := spec
		s1.Temperature = &temp1
		out1, _, err1 := srv.runOrchestratorAgentStep(ctx, baseReq, s1, "plan", "", profile.SystemTip, tk.Prompt, orchestratorRequest{TimeoutSecs: 45}, nil, nil)
		if err1 == nil {
			passed, detail := runGoBenchTaskCheck(ctx, tk, extractGoSource(out1))
			res.OneShotPassed = passed
			res.Detail = headTailTrim(detail, 140, 80)
		} else {
			res.Detail = err1.Error()
		}
		if res.OneShotPassed {
			oneShotWins++
			res.BestOfNPassed = true
			bestOfNWins++
		} else if compareBestOfN {
			temp2 := 0.55
			s2 := spec
			s2.Temperature = &temp2
			repairPrompt := tk.Prompt + "\n\nPrevious attempt failed tests with:\n" + res.Detail
			out2, _, err2 := srv.runOrchestratorAgentStep(ctx, baseReq, s2, "plan", "", profile.SystemTip, repairPrompt, orchestratorRequest{TimeoutSecs: 45}, nil, nil)
			if err2 == nil {
				passed2, detail2 := runGoBenchTaskCheck(ctx, tk, extractGoSource(out2))
				res.BestOfNPassed = passed2
				res.Detail = headTailTrim(detail2, 140, 80)
			}
			if res.BestOfNPassed {
				bestOfNWins++
			}
		}
		res.DurationMs = time.Since(started).Milliseconds()
		rep.Results = append(rep.Results, res)
	}
	if len(tasks) > 0 {
		rep.OneShotPassPct = (oneShotWins * 100) / len(tasks)
		rep.BestOfNPassPct = (bestOfNWins * 100) / len(tasks)
		rep.LiftPct = rep.BestOfNPassPct - rep.OneShotPassPct
	}
	return rep
}

func (s *Server) handleOpenBenchProfiles(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"profiles": getOpenModelFamilyProfiles()})
}

func (s *Server) handleOpenBenchTasks(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	tasks := getOpenBenchTasks()
	type taskMeta struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	meta := make([]taskMeta, 0, len(tasks))
	for _, t := range tasks {
		meta = append(meta, taskMeta{ID: t.ID, Title: t.Title})
	}
	sendJSON(w, http.StatusOK, map[string]any{"tasks": meta})
}

func (s *Server) handleOpenBenchRun(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Model          orchestratorModelSpec `json:"model"`
		CompareBestOfN bool                  `json:"compareBestOfN"`
	}
	if err := readJSONBody(r, &body); err != nil || body.Model.effectiveModel() == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model spec"})
		return
	}
	rep := runOpenModelCodingBenchmark(r.Context(), s, r, body.Model, body.CompareBestOfN)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}
