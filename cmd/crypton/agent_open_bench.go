package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type openModelFamilyProfile struct {
	Family      string  `json:"family"`
	Temperature float64 `json:"temperature"`
	TopP        float64 `json:"topP"`
	MaxTokens   int     `json:"maxTokens"`
	ToolFormat  string  `json:"toolFormat"`
	SystemTip   string  `json:"systemTip"`
}

func getOpenModelFamilyProfiles() []openModelFamilyProfile {
	return []openModelFamilyProfile{
		{
			Family:      "qwen",
			Temperature: 0.2,
			TopP:        0.85,
			MaxTokens:   4096,
			ToolFormat:  "xml-json",
			SystemTip:   "Model profile (Qwen): Emit compact, exact edits with edit_file or write_file. Avoid repeating full files verbatim in prose. Use valid JSON tool arguments and verify paths before editing.",
		},
		{
			Family:      "deepseek",
			Temperature: 0.15,
			TopP:        0.9,
			MaxTokens:   6144,
			ToolFormat:  "deepseek-block",
			SystemTip:   "Model profile (DeepSeek): Keep reasoning concise inside thinking blocks, do not loop on repeated file reads, and execute verification tools immediately after editing.",
		},
		{
			Family:      "llama",
			Temperature: 0.2,
			TopP:        0.9,
			MaxTokens:   4096,
			ToolFormat:  "python-tag-json",
			SystemTip:   "Model profile (Llama/Muse): Call clean JSON tool blocks with exact schema parameter names and rely strictly on returned file contents.",
		},
		{
			Family:      "glm",
			Temperature: 0.25,
			TopP:        0.85,
			MaxTokens:   4096,
			ToolFormat:  "xml-function",
			SystemTip:   "Model profile (GLM): Prefer minimal diffs, avoid inventing helper APIs, and run lsp_diagnostics or tests before reporting success.",
		},
		{
			Family:      "mistral",
			Temperature: 0.15,
			TopP:        0.9,
			MaxTokens:   4096,
			ToolFormat:  "mistral-array",
			SystemTip:   "Model profile (Mistral/Devstral): Batch independent read calls together and verify syntax/types after every edit.",
		},
		{
			Family:      "gemma",
			Temperature: 0.2,
			TopP:        0.9,
			MaxTokens:   4096,
			ToolFormat:  "fenced-json",
			SystemTip:   "Model profile (Gemma): Use precise parameter names matching the tool schema, confirm line numbers before patching, and stop once tests pass.",
		},
		{
			Family:      "generic",
			Temperature: 0.2,
			TopP:        0.9,
			MaxTokens:   4096,
			ToolFormat:  "auto",
			SystemTip:   "Model profile (Open-weight): Inspect files before editing, apply minimal patches, avoid read/edit loops, and verify with tests.",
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
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Language   string            `json:"language"` // go | js | python
	Prompt     string            `json:"prompt"`
	TargetFile string            `json:"targetFile"`
	StarterGo  string            `json:"starterGo,omitempty"`
	TestFile   string            `json:"testFile"`
	TestGo     string            `json:"testGo"`
	ExtraFiles map[string]string `json:"extraFiles,omitempty"`
}

func getOpenBenchTasks() []openBenchTask {
	return []openBenchTask{
		// --- 8 Go Tasks ---
		{
			ID:         "slice-dedupe",
			Title:      "Order-preserving string deduplication",
			Language:   "go",
			Prompt:     "Return the complete Go file solution.go implementing Dedupe(items []string) []string preserving first-seen order. Output only Go code inside a ```go fenced block.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\n\nfunc Dedupe(items []string) []string {\n\treturn items\n}\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench
import ("reflect"; "testing")
func TestDedupe(t *testing.T) {
	got := Dedupe([]string{"a", "b", "a", "c", "b", ""})
	want := []string{"a", "b", "c", ""}
	if !reflect.DeepEqual(got, want) { t.Fatalf("got %v want %v", got, want) }
	if len(Dedupe(nil)) != 0 { t.Fatalf("expected empty slice for nil") }
}
`,
		},
		{
			ID:         "rate-window",
			Title:      "Sliding-window event counter",
			Language:   "go",
			Prompt:     "Return the complete Go file solution.go implementing CountRecent(timestamps []int64, now, window int64) int counting timestamps in [now-window, now]. Output only Go code inside a ```go fenced block.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\n\nfunc CountRecent(timestamps []int64, now, window int64) int {\n\treturn 0\n}\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench
import "testing"
func TestCountRecent(t *testing.T) {
	ts := []int64{10, 50, 90, 100, 105}
	if got := CountRecent(ts, 100, 50); got != 3 { t.Fatalf("got %d want 3", got) }
	if got := CountRecent(ts, 100, -1); got != 0 { t.Fatalf("negative window got %d want 0", got) }
}
`,
		},
		{
			ID:         "safe-path-join",
			Title:      "Traversal-safe path join",
			Language:   "go",
			Prompt:     "Return the complete Go file solution.go implementing SafeJoin(root, rel string) (string, bool) using filepath.Clean and filepath.Rel so paths escaping root return (\"\", false). Output only Go code inside a ```go fenced block.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\n\nfunc SafeJoin(root, rel string) (string, bool) {\n\treturn \"\", false\n}\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench
import ("path/filepath"; "testing")
func TestSafeJoin(t *testing.T) {
	root := t.TempDir()
	got, ok := SafeJoin(root, "sub/file.txt")
	if !ok || got != filepath.Join(root, "sub", "file.txt") { t.Fatalf("valid path failed: %q %v", got, ok) }
	if _, ok := SafeJoin(root, "../escape.txt"); ok { t.Fatalf("expected traversal rejection") }
}
`,
		},
		{
			ID:         "lru-cache",
			Title:      "Fixed-capacity LRU cache",
			Language:   "go",
			Prompt:     "Return solution.go implementing type LRU with NewLRU(cap int) *LRU, Get(key string) (string, bool), Put(key, val string) evicting least-recently-used key when full. Output only Go code inside ```go.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\ntype LRU struct{}\nfunc NewLRU(cap int) *LRU { return &LRU{} }\nfunc (l *LRU) Get(k string) (string, bool) { return \"\", false }\nfunc (l *LRU) Put(k, v string) {}\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench
import "testing"
func TestLRU(t *testing.T) {
	c := NewLRU(2)
	c.Put("a", "1"); c.Put("b", "2")
	if v, ok := c.Get("a"); !ok || v != "1" { t.Fatalf("missing a") }
	c.Put("c", "3")
	if _, ok := c.Get("b"); ok { t.Fatalf("expected b to be evicted") }
	if v, ok := c.Get("c"); !ok || v != "3" { t.Fatalf("missing c") }
}
`,
		},
		{
			ID:         "concurrent-map-sum",
			Title:      "Mutex-safe concurrent counter sum",
			Language:   "go",
			Prompt:     "Return solution.go implementing type SafeCounter with NewSafeCounter() *SafeCounter, Add(key string, delta int), Total() int safe for concurrent goroutines. Output only Go code inside ```go.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\ntype SafeCounter struct{}\nfunc NewSafeCounter() *SafeCounter { return &SafeCounter{} }\nfunc (c *SafeCounter) Add(k string, d int) {}\nfunc (c *SafeCounter) Total() int { return 0 }\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench
import ("sync"; "testing")
func TestSafeCounter(t *testing.T) {
	c := NewSafeCounter()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 100; j++ { c.Add("k", 1) }
		}(i)
	}
	wg.Wait()
	if got := c.Total(); got != 1000 { t.Fatalf("got %d want 1000", got) }
}
`,
		},
		{
			ID:         "http-etag-middleware",
			Title:      "Deterministic ETag 304 HTTP handler",
			Language:   "go",
			Prompt:     "Return solution.go implementing ETagHandler(body []byte) http.HandlerFunc that sets quoted SHA-256 ETag header and returns 304 Not Modified when If-None-Match equals ETag. Output only Go code inside ```go.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\nimport \"net/http\"\nfunc ETagHandler(body []byte) http.HandlerFunc { return func(w http.ResponseWriter, r *http.Request) {} }\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench
import ("net/http"; "net/http/httptest"; "testing")
func TestETagHandler(t *testing.T) {
	h := ETagHandler([]byte("hello"))
	rec1 := httptest.NewRecorder()
	h(rec1, httptest.NewRequest(http.MethodGet, "/", nil))
	etag := rec1.Header().Get("ETag")
	if etag == "" || rec1.Code != 200 { t.Fatalf("bad initial resp: %d %q", rec1.Code, etag) }
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	h(rec2, req2)
	if rec2.Code != 304 { t.Fatalf("expected 304 got %d", rec2.Code) }
}
`,
		},
		{
			ID:         "json-merge-patch",
			Title:      "Recursive JSON map merge patch",
			Language:   "go",
			Prompt:     "Return solution.go implementing MergePatch(base, patch map[string]any) map[string]any following RFC 7396 semantics (nil deletes key, nested maps merge recursively). Output only Go code inside ```go.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\nfunc MergePatch(base, patch map[string]any) map[string]any { return base }\n",
			TestFile:   "solution_test.go",
			TestGo: `package bench
import ("reflect"; "testing")
func TestMergePatch(t *testing.T) {
	base := map[string]any{"a": 1, "b": map[string]any{"x": 10, "y": 20}, "drop": "bye"}
	patch := map[string]any{"b": map[string]any{"y": 99}, "drop": nil, "c": true}
	got := MergePatch(base, patch)
	want := map[string]any{"a": 1, "b": map[string]any{"x": 10, "y": 99}, "c": true}
	if !reflect.DeepEqual(got, want) { t.Fatalf("got %#v want %#v", got, want) }
}
`,
		},
		{
			ID:         "bugfix-multi-file-retry",
			Title:      "Multi-file retry helper bugfix",
			Language:   "go",
			Prompt:     "Fix solution.go calling shouldRetry from policy.go so Retry(maxAttempts int, fn func() error) error retries only retryable errors up to maxAttempts and returns nil on success. Output only solution.go inside ```go.",
			TargetFile: "solution.go",
			StarterGo:  "package bench\nfunc Retry(maxAttempts int, fn func() error) error { return fn() }\n",
			ExtraFiles: map[string]string{
				"policy.go": "package bench\nimport \"errors\"\nvar ErrPermanent = errors.New(\"permanent\")\nfunc shouldRetry(err error) bool { return err != nil && !errors.Is(err, ErrPermanent) }\n",
			},
			TestFile: "solution_test.go",
			TestGo: `package bench
import ("errors"; "testing")
func TestRetry(t *testing.T) {
	n := 0
	err := Retry(3, func() error { n++; if n < 3 { return errors.New("temp") }; return nil })
	if err != nil || n != 3 { t.Fatalf("temp retry failed: n=%d err=%v", n, err) }
	n = 0
	err = Retry(3, func() error { n++; return ErrPermanent })
	if !errors.Is(err, ErrPermanent) || n != 1 { t.Fatalf("permanent should stop immediately: n=%d err=%v", n, err) }
}
`,
		},

		// --- 4 Node/JS Tasks ---
		{
			ID:         "js-deep-clone",
			Title:      "JS deepClone with nested arrays/objects",
			Language:   "js",
			Prompt:     "Return solution.mjs exporting function deepClone(val) handling primitives, arrays, Dates, and plain objects without mutating the source. Output only JS inside ```js.",
			TargetFile: "solution.mjs",
			StarterGo:  "export function deepClone(val) { return val; }\n",
			TestFile:   "solution.test.mjs",
			TestGo: `import test from 'node:test';
import assert from 'node:assert/strict';
import { deepClone } from './solution.mjs';
test('deepClone isolates nested structures', () => {
  const src = { a: 1, b: [2, { c: 3 }], d: new Date('2025-01-01T00:00:00Z') };
  const copy = deepClone(src);
  copy.b[1].c = 99;
  assert.equal(src.b[1].c, 3);
  assert.equal(copy.d.toISOString(), src.d.toISOString());
  assert.notEqual(copy.d, src.d);
});
`,
		},
		{
			ID:         "js-debounce-queue",
			Title:      "JS batching chunk helper",
			Language:   "js",
			Prompt:     "Return solution.mjs exporting function chunk(arr, size) splitting arr into subarrays of length size (throwing RangeError if size <= 0). Output only JS inside ```js.",
			TargetFile: "solution.mjs",
			StarterGo:  "export function chunk(arr, size) { return [arr]; }\n",
			TestFile:   "solution.test.mjs",
			TestGo: `import test from 'node:test';
import assert from 'node:assert/strict';
import { chunk } from './solution.mjs';
test('chunk splits arrays evenly and handles tail', () => {
  assert.deepEqual(chunk([1,2,3,4,5], 2), [[1,2],[3,4],[5]]);
  assert.deepEqual(chunk([], 3), []);
  assert.throws(() => chunk([1], 0), RangeError);
});
`,
		},
		{
			ID:         "js-semver-sort",
			Title:      "JS semantic version comparator",
			Language:   "js",
			Prompt:     "Return solution.mjs exporting function sortSemver(versions) returning a new array sorted ascending by major.minor.patch numeric tuples. Output only JS inside ```js.",
			TargetFile: "solution.mjs",
			StarterGo:  "export function sortSemver(versions) { return [...versions].sort(); }\n",
			TestFile:   "solution.test.mjs",
			TestGo: `import test from 'node:test';
import assert from 'node:assert/strict';
import { sortSemver } from './solution.mjs';
test('sortSemver compares numerically', () => {
  assert.deepEqual(sortSemver(['1.10.0','1.2.1','1.2.0','0.9.5']), ['0.9.5','1.2.0','1.2.1','1.10.0']);
});
`,
		},
		{
			ID:         "js-bugfix-parser",
			Title:      "JS key=value parser bugfix",
			Language:   "js",
			Prompt:     "Return solution.mjs exporting function parseEnv(text) parsing lines KEY=VALUE (ignoring comments #, blank lines, and preserving '=' inside values). Output only JS inside ```js.",
			TargetFile: "solution.mjs",
			StarterGo:  "export function parseEnv(text) { return {}; }\n",
			TestFile:   "solution.test.mjs",
			TestGo: `import test from 'node:test';
import assert from 'node:assert/strict';
import { parseEnv } from './solution.mjs';
test('parseEnv ignores comments and keeps = in values', () => {
  const out = parseEnv('# comment\n\nTOKEN=abc=def==\nPORT=3005\n');
  assert.deepEqual(out, { TOKEN: 'abc=def==', PORT: '3005' });
});
`,
		},

		// --- 4 Python Tasks ---
		{
			ID:         "py-lru-ttl",
			Title:      "Python TTL key store",
			Language:   "python",
			Prompt:     "Return solution.py implementing class TTLStore with set(key, value, ttl_sec, now) and get(key, now) returning None if missing or expired. Output only Python inside ```python.",
			TargetFile: "solution.py",
			StarterGo:  "class TTLStore:\n    def set(self, k, v, ttl, now): pass\n    def get(self, k, now): return None\n",
			TestFile:   "test_solution.py",
			TestGo: `import unittest
from solution import TTLStore
class TestTTLStore(unittest.TestCase):
    def test_ttl(self):
        s = TTLStore()
        s.set("a", 42, 10, 100)
        self.assertEqual(s.get("a", 109), 42)
        self.assertIsNone(s.get("a", 111))
if __name__ == "__main__":
    unittest.main()
`,
		},
		{
			ID:         "py-interval-merge",
			Title:      "Python interval merger",
			Language:   "python",
			Prompt:     "Return solution.py implementing def merge_intervals(intervals) merging overlapping [start, end] pairs sorted ascending. Output only Python inside ```python.",
			TargetFile: "solution.py",
			StarterGo:  "def merge_intervals(intervals):\n    return intervals\n",
			TestFile:   "test_solution.py",
			TestGo: `import unittest
from solution import merge_intervals
class TestMerge(unittest.TestCase):
    def test_merge(self):
        self.assertEqual(merge_intervals([[1,3],[8,10],[2,6],[15,18]]), [[1,6],[8,10],[15,18]])
        self.assertEqual(merge_intervals([]), [])
if __name__ == "__main__":
    unittest.main()
`,
		},
		{
			ID:         "py-topo-sort",
			Title:      "Python topological sort with cycle error",
			Language:   "python",
			Prompt:     "Return solution.py implementing def topo_sort(deps) where deps maps node -> list of prerequisites, returning a valid execution order or raising ValueError on cycles. Output only Python inside ```python.",
			TargetFile: "solution.py",
			StarterGo:  "def topo_sort(deps):\n    return []\n",
			TestFile:   "test_solution.py",
			TestGo: `import unittest
from solution import topo_sort
class TestTopo(unittest.TestCase):
    def test_order_and_cycle(self):
        order = topo_sort({"app": ["lib"], "lib": ["core"], "core": []})
        self.assertLess(order.index("core"), order.index("lib"))
        self.assertLess(order.index("lib"), order.index("app"))
        with self.assertRaises(ValueError):
            topo_sort({"a": ["b"], "b": ["a"]})
if __name__ == "__main__":
    unittest.main()
`,
		},
		{
			ID:         "py-bugfix-tokenizer",
			Title:      "Python word frequency bugfix",
			Language:   "python",
			Prompt:     "Return solution.py implementing def top_words(text, k) lowercasing words, stripping punctuation, and returning the top k (word, count) tuples sorted by (-count, word). Output only Python inside ```python.",
			TargetFile: "solution.py",
			StarterGo:  "def top_words(text, k):\n    return []\n",
			TestFile:   "test_solution.py",
			TestGo: `import unittest
from solution import top_words
class TestTopWords(unittest.TestCase):
    def test_top(self):
        res = top_words("Go, go! Python python GO rust.", 2)
        self.assertEqual(res, [("go", 3), ("python", 2)])
if __name__ == "__main__":
    unittest.main()
`,
		},
	}
}

var reCodeFencedBlock = regexp.MustCompile("(?is)```(?:go|golang|js|javascript|mjs|python|py)?\\s*([\\s\\S]*?)```")

func extractGoSource(output string) string {
	if m := reCodeFencedBlock.FindStringSubmatch(output); len(m) > 1 {
		return strings.TrimSpace(m[1]) + "\n"
	}
	return strings.TrimSpace(output) + "\n"
}

func runGoBenchTaskCheck(ctx context.Context, task openBenchTask, candidateCode string) (bool, string) {
	return runBenchTaskCheck(ctx, task, candidateCode)
}

func runBenchTaskCheck(ctx context.Context, task openBenchTask, candidateCode string) (bool, string) {
	dir, err := os.MkdirTemp("", "crypton-bench-*")
	if err != nil {
		return false, err.Error()
	}
	defer os.RemoveAll(dir)
	for rel, content := range task.ExtraFiles {
		fp := filepath.Join(dir, rel)
		_ = os.MkdirAll(filepath.Dir(fp), 0o700)
		_ = os.WriteFile(fp, []byte(content), 0o600)
	}
	if err := os.WriteFile(filepath.Join(dir, task.TargetFile), []byte(candidateCode), 0o600); err != nil {
		return false, err.Error()
	}
	if err := os.WriteFile(filepath.Join(dir, task.TestFile), []byte(task.TestGo), 0o600); err != nil {
		return false, err.Error()
	}
	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch strings.ToLower(strings.TrimSpace(task.Language)) {
	case "js":
		cmd = exec.CommandContext(c, "node", "--test", task.TestFile)
	case "python":
		pyBin := "python"
		if p, perr := exec.LookPath("python3"); perr == nil {
			pyBin = p
		}
		cmd = exec.CommandContext(c, pyBin, "-m", "unittest", task.TestFile)
	default:
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module bench\n\ngo 1.22\n"), 0o600); err != nil {
			return false, err.Error()
		}
		cmd = exec.CommandContext(c, "go", "test", "-count=1", "./...")
	}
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
	TaskID        string `json:"taskId"`
	Title         string `json:"title"`
	Language      string `json:"language"`
	OneShotPassed bool   `json:"oneShotPassed"`
	BestOfNPassed bool   `json:"bestOfNPassed"`
	DurationMs    int64  `json:"durationMs"`
	Detail        string `json:"detail,omitempty"`
}

type openBenchReport struct {
	SchemaVersion  int                    `json:"schemaVersion"`
	Timestamp      string                 `json:"timestamp"`
	Model          string                 `json:"model"`
	Mode           string                 `json:"mode"`
	Profile        openModelFamilyProfile `json:"profile"`
	CompareBestOfN bool                   `json:"compareBestOfN"`
	OneShotPassPct int                    `json:"oneShotPassPct"`
	BestOfNPassPct int                    `json:"bestOfNPassPct"`
	LiftPct        int                    `json:"liftPct"`
	Results        []openBenchTaskResult  `json:"results"`
}

type openBenchHistoryStore struct {
	mu   sync.Mutex
	path string
}

var defaultOpenBenchHistory = &openBenchHistoryStore{}

func (h *openBenchHistoryStore) filePath() string {
	if h.path != "" {
		return h.path
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return ""
	}
	return filepath.Join(cfgDir, "crypton", "open_bench_history.json")
}

func (h *openBenchHistoryStore) list() []openBenchReport {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.filePath()
	if p == "" {
		return nil
	}
	raw, _, err := readJSONWithBackupFallback(p)
	if err != nil {
		return nil
	}
	var out []openBenchReport
	_ = json.Unmarshal(raw, &out)
	return out
}

func (h *openBenchHistoryStore) append(rep openBenchReport) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.filePath()
	if p == "" {
		return
	}
	var existing []openBenchReport
	if raw, _, err := readJSONWithBackupFallback(p); err == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	existing = append([]openBenchReport{rep}, existing...)
	if len(existing) > 40 {
		existing = existing[:40]
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if b, err := json.MarshalIndent(existing, "", "  "); err == nil {
		_ = atomicWriteJSONDurable(p, b)
	}
}

func runOpenModelCodingBenchmark(ctx context.Context, srv *Server, baseReq *http.Request, spec orchestratorModelSpec, compareBestOfN bool, langFilter string) openBenchReport {
	profile := getOpenModelFamilyProfile(spec.Model)
	allTasks := getOpenBenchTasks()
	lf := strings.ToLower(strings.TrimSpace(langFilter))
	tasks := make([]openBenchTask, 0, len(allTasks))
	for _, tk := range allTasks {
		if lf == "" || lf == "all" || strings.EqualFold(tk.Language, lf) {
			tasks = append(tasks, tk)
		}
	}
	mode := "one_shot"
	if compareBestOfN {
		mode = "best_of_n"
	}
	rep := openBenchReport{
		SchemaVersion:  1,
		Timestamp:      time.Now().UTC().Format(time.RFC3339),
		Model:          spec.displayName(),
		Mode:           mode,
		Profile:        profile,
		CompareBestOfN: compareBestOfN,
		Results:        make([]openBenchTaskResult, 0, len(tasks)),
	}
	oneShotWins := 0
	bestOfNWins := 0
	for _, tk := range tasks {
		started := time.Now()
		res := openBenchTaskResult{TaskID: tk.ID, Title: tk.Title, Language: tk.Language}
		temp1 := profile.Temperature
		s1 := spec
		s1.Temperature = &temp1
		out1, _, err1 := srv.runOrchestratorAgentStep(ctx, baseReq, s1, "plan", "", profile.SystemTip, tk.Prompt, orchestratorRequest{TimeoutSecs: 45}, nil, nil)
		if err1 == nil {
			passed, detail := runBenchTaskCheck(ctx, tk, extractGoSource(out1))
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
				passed2, detail2 := runBenchTaskCheck(ctx, tk, extractGoSource(out2))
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
	defaultOpenBenchHistory.append(rep)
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
		ID       string `json:"id"`
		Title    string `json:"title"`
		Language string `json:"language"`
	}
	meta := make([]taskMeta, 0, len(tasks))
	for _, t := range tasks {
		meta = append(meta, taskMeta{ID: t.ID, Title: t.Title, Language: t.Language})
	}
	sendJSON(w, http.StatusOK, map[string]any{"tasks": meta})
}

func (s *Server) handleOpenBenchHistory(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"history": defaultOpenBenchHistory.list()})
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
		Language       string                `json:"language"`
	}
	if err := readJSONBody(r, &body); err != nil || body.Model.effectiveModel() == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing model spec"})
		return
	}
	rep := runOpenModelCodingBenchmark(r.Context(), s, r, body.Model, body.CompareBestOfN, body.Language)
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "report": rep})
}
