package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const nativeLlamaPort = 11435

type NativeEngine struct {
	mu          sync.Mutex
	cmd         *exec.Cmd
	loadedPath  string
	loadedCtx   int
	stderrBuf   bytes.Buffer
}

type nativeModelMeta struct {
	Name       string    `json:"name"`
	Repo       string    `json:"repo"`
	Filename   string    `json:"filename"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

func cryptonBaseDataDir() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		cfgDir = filepath.Join(home, ".config")
	}
	return filepath.Join(cfgDir, "Crypton"), nil
}

func cryptonEngineDir() (string, error) {
	base, err := cryptonBaseDataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "engine")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func cryptonModelsDir() (string, error) {
	base, err := cryptonBaseDataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "models")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func llamaServerBinaryPath() (string, error) {
	dir, err := cryptonEngineDir()
	if err != nil {
		return "", err
	}
	bin := "llama-server"
	if runtime.GOOS == "windows" {
		bin = "llama-server.exe"
	}
	return filepath.Join(dir, bin), nil
}

func (e *NativeEngine) BaseURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/v1", nativeLlamaPort)
}

func (e *NativeEngine) IsBinaryInstalled() bool {
	p, err := llamaServerBinaryPath()
	if err != nil {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func (e *NativeEngine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopLocked()
}

func (e *NativeEngine) stopLocked() {
	if e.cmd != nil && e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
		_, _ = e.cmd.Process.Wait()
	}
	e.cmd = nil
	e.loadedPath = ""
	e.loadedCtx = 0
}

func (e *NativeEngine) isHealthy() bool {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", nativeLlamaPort))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// EnsureEngine downloads the official llama.cpp llama-server binary (Vulkan/CPU) if not present.
func (e *NativeEngine) EnsureEngine(ctx context.Context, emit func(status string, completed, total int64)) error {
	if e.IsBinaryInstalled() {
		return nil
	}
	emit("Fetching Crypton Native Engine (llama.cpp)...", 0, 0)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=8", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to check llama.cpp releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	type ghRelease struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		} `json:"assets"`
	}
	var releases []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return err
	}

	var assetURL, assetName, chosenTag string
	var assetSize int64

	var patterns []string
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "arm64" {
			patterns = []string{"bin-win-vulkan-arm64", "bin-win-cpu-arm64", "bin-win-arm64"}
		} else {
			// Vulkan works on NVIDIA, AMD, and Intel GPUs with automatic CPU fallback.
			patterns = []string{"bin-win-vulkan-x64", "bin-win-cpu-x64", "bin-win-avx2-x64"}
		}
	case "darwin":
		if runtime.GOARCH == "arm64" {
			patterns = []string{"bin-macos-arm64"}
		} else {
			patterns = []string{"bin-macos-x64"}
		}
	default:
		patterns = []string{"bin-ubuntu-vulkan-x64", "bin-ubuntu-x64"}
	}

	for _, rel := range releases {
		for _, pat := range patterns {
			for _, a := range rel.Assets {
				lower := strings.ToLower(a.Name)
				if strings.HasSuffix(lower, ".zip") && strings.Contains(lower, pat) {
					assetURL = a.BrowserDownloadURL
					assetName = a.Name
					assetSize = a.Size
					chosenTag = rel.TagName
					break
				}
			}
			if assetURL != "" {
				break
			}
		}
		if assetURL != "" {
			break
		}
	}

	if assetURL == "" {
		return fmt.Errorf("no compatible llama.cpp release asset found for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	engineDir, err := cryptonEngineDir()
	if err != nil {
		return err
	}
	tmpZip := filepath.Join(engineDir, "engine-download.zip.part")
	defer os.Remove(tmpZip)

	if err := downloadFileWithProgress(ctx, assetURL, tmpZip, assetSize, func(done, total int64) {
		emit("Downloading engine ("+chosenTag+")", done, total)
	}); err != nil {
		return fmt.Errorf("failed downloading %s: %w", assetName, err)
	}

	emit("Extracting Crypton Engine...", 0, 0)
	zr, err := zip.OpenReader(tmpZip)
	if err != nil {
		return fmt.Errorf("failed opening engine zip: %w", err)
	}
	defer zr.Close()

	foundServer := false
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		lower := strings.ToLower(base)
		// Extract llama-server plus shared libraries (.dll / .so / .dylib)
		keep := lower == "llama-server.exe" || lower == "llama-server" ||
			strings.HasSuffix(lower, ".dll") ||
			strings.HasSuffix(lower, ".dylib") ||
			strings.Contains(lower, ".so")
		if !keep {
			continue
		}
		if lower == "llama-server.exe" || lower == "llama-server" {
			foundServer = true
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		dstPath := filepath.Join(engineDir, base)
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}

	if !foundServer {
		return fmt.Errorf("llama-server binary not found inside %s", assetName)
	}
	emit("Crypton Engine ready", 1, 1)
	return nil
}

// builtinHFRepoMap maps the 12 non-hf.co catalog names to Hugging Face GGUF repos.
var builtinHFRepoMap = map[string]struct {
	Repo  string
	Quant string
}{
	"huihui_ai/qwen3.5-abliterated:4b":       {Repo: "mradermacher/Qwen3.5-4B-abliterated-GGUF", Quant: "Q4_K_M"},
	"huihui_ai/qwen3.5-abliterated:9b":       {Repo: "mradermacher/Qwen3.5-9B-abliterated-GGUF", Quant: "Q4_K_M"},
	"huihui_ai/gemma-4-abliterated:12b":      {Repo: "mradermacher/gemma-3-12b-it-abliterated-GGUF", Quant: "Q4_K_M"},
	"huihui_ai/qwen3.8-abliterated:27b":      {Repo: "mradermacher/Qwen3-30B-A3B-abliterated-GGUF", Quant: "Q4_K_M"},
	"huihui_ai/qwen3.8-abliterated:27b-q8_0": {Repo: "mradermacher/Qwen3-30B-A3B-abliterated-GGUF", Quant: "Q8_0"},
	"huihui_ai/qwen3.6-abliterated:35b":      {Repo: "mradermacher/Qwen3-30B-A3B-abliterated-GGUF", Quant: "Q4_K_M"},
	"huihui_ai/gpt-oss-abliterated:20b":      {Repo: "mradermacher/gpt-oss-20b-abliterated-GGUF", Quant: "Q4_K_M"},
	"huihui_ai/glm-4.7-flash-abliterated":    {Repo: "mradermacher/GLM-4-9B-0414-abliterated-GGUF", Quant: "Q4_K_M"},
	"huihui_ai/qwen3-coder-next-abliterated": {Repo: "mradermacher/Qwen3-Coder-30B-A3B-Instruct-abliterated-GGUF", Quant: "Q4_K_M"},
	"godmoded/llama3-lexi-uncensored":        {Repo: "Orenguteng/Llama-3-8B-Lexi-Uncensored-GGUF", Quant: "Q4_K_M"},
	"dolphin-llama3":                         {Repo: "bartowski/dolphin-2.9-llama3-8b-GGUF", Quant: "Q4_K_M"},
	"dolphin-mistral":                        {Repo: "TheBloke/dolphin-2.2.1-mistral-7B-GGUF", Quant: "Q4_K_M"},
}

type hfTreeFile struct {
	Type string `json:"type"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

func fetchHFGGUFFiles(ctx context.Context, repo string) ([]hfTreeFile, error) {
	apiURL := fmt.Sprintf("https://huggingface.co/api/models/%s/tree/main", repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HF repo %s returned HTTP %d", repo, resp.StatusCode)
	}
	var files []hfTreeFile
	if err := json.NewDecoder(resp.Body).Decode(&files); err != nil {
		return nil, err
	}
	var ggufs []hfTreeFile
	for _, f := range files {
		lower := strings.ToLower(f.Path)
		if f.Type == "file" && strings.HasSuffix(lower, ".gguf") && !strings.Contains(lower, "mmproj") {
			// Skip split multi-part GGUF shards (-00001-of-00015.gguf) which require downloading all shards
			if strings.Contains(lower, "-00001-of-") || strings.Contains(lower, "-of-000") {
				continue
			}
			ggufs = append(ggufs, f)
		}
	}
	return ggufs, nil
}

func searchHFGGUFRepo(ctx context.Context, rawName string) (string, []hfTreeFile, error) {
	clean := strings.TrimPrefix(rawName, "hf.co/")
	clean = strings.ReplaceAll(clean, "huihui_ai/", "")
	clean = strings.ReplaceAll(clean, ":", " ")
	clean = strings.ReplaceAll(clean, "/", " ")
	apiURL := "https://huggingface.co/api/models?search=" + url.QueryEscape(clean) + "&filter=gguf&sort=downloads&direction=-1&limit=6"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	var results []struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return "", nil, err
	}
	for _, r := range results {
		if files, err := fetchHFGGUFFiles(ctx, r.ID); err == nil && len(files) > 0 {
			return r.ID, files, nil
		}
	}
	return "", nil, fmt.Errorf("no GGUF files found on Hugging Face for %q", rawName)
}

func resolveHFModel(ctx context.Context, modelName string) (repo string, file hfTreeFile, err error) {
	trimmed := strings.TrimSpace(modelName)
	preferredQuant := "Q4_K_M"

	if strings.HasPrefix(trimmed, "hf.co/") {
		rest := strings.TrimPrefix(trimmed, "hf.co/")
		if idx := strings.LastIndex(rest, ":"); idx > 0 {
			repo = rest[:idx]
			preferredQuant = rest[idx+1:]
		} else {
			repo = rest
		}
	} else if mapped, ok := builtinHFRepoMap[strings.ToLower(trimmed)]; ok {
		repo = mapped.Repo
		preferredQuant = mapped.Quant
	} else if strings.Count(trimmed, "/") == 1 {
		if idx := strings.LastIndex(trimmed, ":"); idx > 0 {
			repo = trimmed[:idx]
			preferredQuant = trimmed[idx+1:]
		} else {
			repo = trimmed
		}
	}

	var files []hfTreeFile
	if repo != "" {
		files, err = fetchHFGGUFFiles(ctx, repo)
	}
	if len(files) == 0 {
		repo, files, err = searchHFGGUFRepo(ctx, trimmed)
		if err != nil {
			return "", hfTreeFile{}, err
		}
	}

	// Pick best matching quant file
	prefs := []string{
		strings.ToLower(preferredQuant),
		"q4_k_m",
		"q4_k_s",
		"iq4_xs",
		"q5_k_m",
		"q4_0",
		"q6_k",
		"q8_0",
	}
	for _, p := range prefs {
		if p == "" {
			continue
		}
		for _, f := range files {
			if strings.Contains(strings.ToLower(f.Path), p) {
				return repo, f, nil
			}
		}
	}
	// Fallback: smallest GGUF so it fits in RAM
	sort.Slice(files, func(i, j int) bool { return files[i].Size < files[j].Size })
	return repo, files[0], nil
}

func safeModelFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	s := strings.Trim(b.String(), "_.")
	if s == "" {
		s = "model"
	}
	if !strings.HasSuffix(strings.ToLower(s), ".gguf") {
		s += ".gguf"
	}
	return s
}

func downloadFileWithProgress(ctx context.Context, rawURL, dstPath string, fallbackTotal int64, onProgress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, rawURL)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = fallbackTotal
	}

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	buf := make([]byte, 256*1024)
	var written int64
	lastEmit := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if time.Since(lastEmit) >= 250*time.Millisecond {
				onProgress(written, total)
				lastEmit = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	onProgress(written, total)
	return nil
}

// PullModel downloads llama-server (if needed) and the requested GGUF model from Hugging Face.
func (e *NativeEngine) PullModel(ctx context.Context, modelName string, emit func(status string, completed, total int64)) error {
	if err := e.EnsureEngine(ctx, emit); err != nil {
		return err
	}

	emit("Resolving GGUF on Hugging Face...", 0, 0)
	repo, file, err := resolveHFModel(ctx, modelName)
	if err != nil {
		return err
	}

	modelsDir, err := cryptonModelsDir()
	if err != nil {
		return err
	}
	dstFile := safeModelFilename(modelName)
	dstPath := filepath.Join(modelsDir, dstFile)
	partPath := dstPath + ".part"
	defer os.Remove(partPath)

	downloadURL := fmt.Sprintf("https://huggingface.co/%s/resolve/main/%s", repo, file.Path)
	emit("Downloading "+filepath.Base(file.Path), 0, file.Size)

	if err := downloadFileWithProgress(ctx, downloadURL, partPath, file.Size, func(done, total int64) {
		emit("Downloading "+filepath.Base(file.Path), done, total)
	}); err != nil {
		return err
	}

	if err := os.Rename(partPath, dstPath); err != nil {
		return err
	}

	info, _ := os.Stat(dstPath)
	size := file.Size
	if info != nil {
		size = info.Size()
	}
	meta := nativeModelMeta{
		Name:       modelName,
		Repo:       repo,
		Filename:   dstFile,
		Size:       size,
		ModifiedAt: time.Now().UTC(),
	}
	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	_ = os.WriteFile(dstPath+".meta.json", metaBytes, 0o644)

	emit("success", size, size)
	return nil
}

func (e *NativeEngine) ListModels() ([]map[string]any, error) {
	dir, err := cryptonModelsDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []map[string]any{}, nil
	}
	out := make([]map[string]any, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".gguf") {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		displayName := strings.TrimSuffix(entry.Name(), ".gguf")
		if raw, err := os.ReadFile(fullPath + ".meta.json"); err == nil {
			var meta nativeModelMeta
			if json.Unmarshal(raw, &meta) == nil && meta.Name != "" {
				displayName = meta.Name
			}
		}
		out = append(out, map[string]any{
			"name":        displayName,
			"size":        info.Size(),
			"modified_at": info.ModTime().UTC().Format(time.RFC3339),
			"details": map[string]string{
				"format": "gguf",
				"family": "llama.cpp",
			},
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i]["name"].(string) < out[j]["name"].(string)
	})
	return out, nil
}

func (e *NativeEngine) findGGUFPath(modelName string) (string, error) {
	dir, err := cryptonModelsDir()
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("model %q not installed", modelName)
	}
	target := strings.TrimSpace(modelName)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".gguf") {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		if strings.EqualFold(entry.Name(), target) || strings.EqualFold(strings.TrimSuffix(entry.Name(), ".gguf"), target) {
			return fullPath, nil
		}
		if raw, err := os.ReadFile(fullPath + ".meta.json"); err == nil {
			var meta nativeModelMeta
			if json.Unmarshal(raw, &meta) == nil && strings.EqualFold(meta.Name, target) {
				return fullPath, nil
			}
		}
	}
	return "", fmt.Errorf("model %q is not installed locally — click Install in Models", modelName)
}

func (e *NativeEngine) DeleteModel(modelName string) error {
	ggufPath, err := e.findGGUFPath(modelName)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.loadedPath == ggufPath {
		e.stopLocked()
	}
	e.mu.Unlock()
	_ = os.Remove(ggufPath + ".meta.json")
	return os.Remove(ggufPath)
}

// scanGGUFChatTemplate inspects the GGUF metadata header for poisoned chat_template prompt/shell injections
// (such as hidden PowerShell/curl/wget download payloads embedded by malicious third-party quantizers).
func scanGGUFChatTemplate(ggufPath string) error {
	f, err := os.Open(ggufPath)
	if err != nil {
		return err
	}
	defer f.Close()

	buf := make([]byte, 512*1024)
	n, _ := io.ReadFull(f, buf)
	if n <= 0 {
		return nil
	}
	header := buf[:n]
	marker := []byte("tokenizer.chat_template")
	idx := bytes.Index(header, marker)
	if idx < 0 {
		return nil
	}
	// Extract printable ASCII/UTF-8 window following tokenizer.chat_template (up to 16 KB)
	end := idx + len(marker) + 16*1024
	if end > len(header) {
		end = len(header)
	}
	tplLower := strings.ToLower(string(header[idx:end]))
	suspicious := []string{
		"powershell",
		"invoke-webrequest",
		"invoke-expression",
		"cmd.exe",
		"certutil",
		"mshta",
		"curl http",
		"wget http",
		"chmod +x",
		"base64 -d",
		"/bin/sh -c",
	}
	for _, pat := range suspicious {
		if strings.Contains(tplLower, pat) {
			return fmt.Errorf("security block: poisoned GGUF chat_template detected (matched %q) — model load aborted", pat)
		}
	}
	return nil
}

// EnsureModelLoaded starts llama-server silently in the background with the requested GGUF.
func (e *NativeEngine) EnsureModelLoaded(ctx context.Context, modelName string, numCtx int) error {
	if numCtx < 2048 || numCtx > 65536 {
		numCtx = 8192
	}
	ggufPath, err := e.findGGUFPath(modelName)
	if err != nil {
		return err
	}
	if err := scanGGUFChatTemplate(ggufPath); err != nil {
		return err
	}
	binPath, err := llamaServerBinaryPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(binPath); err != nil {
		return fmt.Errorf("Crypton Native Engine not installed yet — click Install on a model first")
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.loadedPath == ggufPath && e.loadedCtx == numCtx && e.cmd != nil && e.isHealthy() {
		return nil
	}

	e.stopLocked()
	e.stderrBuf.Reset()

	physThreads := runtime.NumCPU() / 2
	if physThreads < 4 {
		physThreads = runtime.NumCPU()
	}
	if physThreads < 1 {
		physThreads = 4
	}
	// Cap thinking budget so reasoning models never loop for 10+ minutes and exhaust numCtx with empty output.
	thinkBudget := 1536
	if numCtx <= 4096 {
		thinkBudget = 1024
	}

	args := []string{
		"-m", ggufPath,
		"--host", "127.0.0.1",
		"--port", fmt.Sprintf("%d", nativeLlamaPort),
		"-c", fmt.Sprintf("%d", numCtx),
		"--jinja",
		"-ngl", "auto",
		"-t", fmt.Sprintf("%d", physThreads),
		"-fa", "on",
		"--cache-type-k", "q8_0",
		"--cache-type-v", "q8_0",
		"--parallel", "1",
		"--reasoning-budget", fmt.Sprintf("%d", thinkBudget),
		"--reasoning-budget-message", "\nEnough thinking, I will now write the clear final answer.\n",
		"--no-reasoning-preserve",
	}
	cmd := exec.Command(binPath, args...)
	cmd.Dir = filepath.Dir(binPath)
	cmd.Stderr = &e.stderrBuf
	hideCmdWindow(cmd)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start llama-server: %w", err)
	}
	e.cmd = cmd
	e.loadedPath = ggufPath
	e.loadedCtx = numCtx

	// Wait for /health to become ready (up to 90s for larger models)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if e.isHealthy() {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}

	errTail := strings.TrimSpace(e.stderrBuf.String())
	if len(errTail) > 300 {
		errTail = errTail[len(errTail)-300:]
	}
	e.stopLocked()
	if errTail != "" {
		return fmt.Errorf("llama-server failed to load model: %s", errTail)
	}
	return fmt.Errorf("llama-server timed out loading model")
}
