package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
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
	done        chan struct{}
	plan        inferencePlan
	loadedPath  string
	loadedCtx   int
	idle        *time.Timer
	users       int
	available   chan struct{}
	pullMu      sync.Mutex
	activePulls map[string]struct{}
}

func (e *NativeEngine) acquirePullLock(key string) (func(), bool) {
	e.pullMu.Lock()
	defer e.pullMu.Unlock()
	if e.activePulls == nil {
		e.activePulls = make(map[string]struct{})
	}
	if _, busy := e.activePulls[key]; busy {
		return nil, false
	}
	e.activePulls[key] = struct{}{}
	return func() {
		e.pullMu.Lock()
		delete(e.activePulls, key)
		e.pullMu.Unlock()
	}, true
}

type nativeModelMeta struct {
	Name         string    `json:"name"`
	Repo         string    `json:"repo"`
	Filename     string    `json:"filename"`
	ExternalPath string    `json:"external_path,omitempty"`
	Size         int64     `json:"size"`
	ModifiedAt   time.Time `json:"modified_at"`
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
	e.cancelIdleLocked()
	if e.cmd != nil && e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
		if e.done != nil {
			<-e.done
		} else {
			_ = e.cmd.Wait()
		}
	}
	e.cmd = nil
	e.done = nil
	e.plan = inferencePlan{}
	e.loadedPath = ""
	e.loadedCtx = 0
}

var engineHealthClient = &http.Client{Timeout: 800 * time.Millisecond}

func (e *NativeEngine) isHealthy() bool {
	resp, err := engineHealthClient.Get(fmt.Sprintf("http://127.0.0.1:%d/health", nativeLlamaPort))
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

func verifyGGUFMagic(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("downloaded file is truncated or empty")
	}
	if string(magic[:]) != "GGUF" {
		return fmt.Errorf("downloaded file is not a valid GGUF model (header %q)", string(magic[:]))
	}
	return nil
}

// downloadFileWithProgress supports HTTP Range resume if dstPath already contains partial bytes,
// enforces a per-read stall timeout so dead connections fail cleanly instead of hanging forever,
// and preserves partial bytes on transient disconnects so retries resume where they left off.
func downloadFileWithProgress(ctx context.Context, rawURL, dstPath string, fallbackTotal int64, onProgress func(done, total int64)) error {
	var existingSize int64
	if info, err := os.Stat(dstPath); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		existingSize = info.Size()
		if fallbackTotal > 0 && existingSize == fallbackTotal {
			onProgress(existingSize, fallbackTotal)
			return nil
		}
		if fallbackTotal > 0 && existingSize > fallbackTotal {
			_ = os.Remove(dstPath)
			existingSize = 0
		}
	}

	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Crypton-Desktop/1.2")
	if existingSize > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingSize))
	}

	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 0}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Server says range is already satisfied (file already complete).
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && existingSize > 0 {
		onProgress(existingSize, existingSize)
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, rawURL)
	}

	resuming := resp.StatusCode == http.StatusPartialContent && existingSize > 0
	var startOffset int64
	openFlags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if resuming {
		startOffset = existingSize
		openFlags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}

	total := resp.ContentLength
	if total > 0 && resuming {
		total += startOffset
	}
	if total <= 0 {
		total = fallbackTotal
	}

	out, err := os.OpenFile(dstPath, openFlags, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	// Stall watchdog: cancel request if no bytes arrive for 45 seconds.
	const stallTimeout = 45 * time.Second
	stallTimer := time.AfterFunc(stallTimeout, cancel)
	defer stallTimer.Stop()

	buf := make([]byte, 256*1024)
	written := startOffset
	lastEmit := time.Now()
	if startOffset > 0 {
		onProgress(written, total)
	}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			stallTimer.Reset(stallTimeout)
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
			if ctx.Err() == nil && reqCtx.Err() != nil {
				return fmt.Errorf("download stalled for %s (partial file preserved for resume)", stallTimeout)
			}
			return rerr
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	onProgress(written, total)
	return nil
}

// PullModel downloads llama-server (if needed) and the requested GGUF model from Hugging Face.
func (e *NativeEngine) PullModel(ctx context.Context, modelName string, emit func(status string, completed, total int64)) error {
	dstFile := safeModelFilename(modelName)
	releasePull, ok := e.acquirePullLock(dstFile)
	if !ok {
		return fmt.Errorf("download already in progress for %s", modelName)
	}
	defer releasePull()
	releaseAwake := defaultKeepAwake.acquire()
	defer releaseAwake()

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
	dstPath := filepath.Join(modelsDir, dstFile)
	partPath := dstPath + ".part"

	downloadURL := fmt.Sprintf("https://huggingface.co/%s/resolve/main/%s", repo, file.Path)
	emit("Downloading "+filepath.Base(file.Path), 0, file.Size)

	if err := downloadFileWithProgress(ctx, downloadURL, partPath, file.Size, func(done, total int64) {
		emit("Downloading "+filepath.Base(file.Path), done, total)
	}); err != nil {
		// Preserve partPath on transient network disconnect so retrying resumes from existing bytes!
		return err
	}

	if err := verifyGGUFMagic(partPath); err != nil {
		_ = os.Remove(partPath)
		return err
	}
	if err := scanGGUFChatTemplate(partPath); err != nil {
		_ = os.Remove(partPath)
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

func (e *NativeEngine) ImportLocalGGUF(ggufPath string) (string, error) {
	clean := filepath.Clean(strings.TrimSpace(ggufPath))
	if !strings.HasSuffix(strings.ToLower(clean), ".gguf") {
		return "", fmt.Errorf("selected file must be a .gguf model")
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("model file not found")
	}
	if err := scanGGUFChatTemplate(clean); err != nil {
		return "", err
	}
	dir, err := cryptonModelsDir()
	if err != nil {
		return "", err
	}
	base := filepath.Base(clean)
	displayName := strings.TrimSuffix(base, filepath.Ext(base))
	metaFile := filepath.Join(dir, safeModelFilename(displayName)+".link.json")
	meta := nativeModelMeta{
		Name:         displayName,
		Repo:         "local-file",
		Filename:     base,
		ExternalPath: clean,
		Size:         info.Size(),
		ModifiedAt:   info.ModTime().UTC(),
	}
	b, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(metaFile, b, 0o644); err != nil {
		return "", err
	}
	return displayName, nil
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
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		lower := strings.ToLower(entry.Name())
		fullPath := filepath.Join(dir, entry.Name())
		if strings.HasSuffix(lower, ".link.json") {
			if raw, err := os.ReadFile(fullPath); err == nil {
				var meta nativeModelMeta
				if json.Unmarshal(raw, &meta) == nil && meta.Name != "" && meta.ExternalPath != "" {
					if info, err := os.Stat(meta.ExternalPath); err == nil && !info.IsDir() {
						if !seen[strings.ToLower(meta.Name)] {
							seen[strings.ToLower(meta.Name)] = true
							out = append(out, map[string]any{
								"name":        meta.Name,
								"size":        info.Size(),
								"modified_at": info.ModTime().UTC().Format(time.RFC3339),
								"details": map[string]string{
									"format": "gguf",
									"family": "llama.cpp",
								},
							})
						}
					}
				}
			}
			continue
		}
		if !strings.HasSuffix(lower, ".gguf") {
			continue
		}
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
		if seen[strings.ToLower(displayName)] {
			continue
		}
		seen[strings.ToLower(displayName)] = true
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
		if entry.IsDir() {
			continue
		}
		lower := strings.ToLower(entry.Name())
		fullPath := filepath.Join(dir, entry.Name())
		if strings.HasSuffix(lower, ".link.json") {
			if raw, err := os.ReadFile(fullPath); err == nil {
				var meta nativeModelMeta
				if json.Unmarshal(raw, &meta) == nil && strings.EqualFold(meta.Name, target) && meta.ExternalPath != "" {
					if _, err := os.Stat(meta.ExternalPath); err == nil {
						return meta.ExternalPath, nil
					}
				}
			}
			continue
		}
		if !strings.HasSuffix(lower, ".gguf") {
			continue
		}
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

func deleteModelInDir(dir, modelName string, unloadIfLoaded func(path string) error) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("model %q not installed", modelName)
	}
	target := strings.TrimSpace(modelName)

	// 1. Check imported external model links first: remove ONLY the .link.json metadata,
	// never deleting the user's external .gguf file stored outside Crypton's models folder.
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".link.json") {
			continue
		}
		linkPath := filepath.Join(dir, entry.Name())
		raw, rerr := os.ReadFile(linkPath)
		if rerr != nil {
			continue
		}
		var meta nativeModelMeta
		if json.Unmarshal(raw, &meta) != nil {
			continue
		}
		if strings.EqualFold(meta.Name, target) {
			if meta.ExternalPath != "" && unloadIfLoaded != nil {
				if err := unloadIfLoaded(meta.ExternalPath); err != nil {
					return err
				}
			}
			return os.Remove(linkPath)
		}
	}

	// 2. Crypton-managed GGUF inside models dir: unload if active and delete model + sidecars.
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".gguf") {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		matched := strings.EqualFold(entry.Name(), target) || strings.EqualFold(strings.TrimSuffix(entry.Name(), ".gguf"), target)
		if !matched {
			if raw, rerr := os.ReadFile(fullPath + ".meta.json"); rerr == nil {
				var meta nativeModelMeta
				if json.Unmarshal(raw, &meta) == nil && strings.EqualFold(meta.Name, target) {
					matched = true
				}
			}
		}
		if matched {
			if unloadIfLoaded != nil {
				if err := unloadIfLoaded(fullPath); err != nil {
					return err
				}
			}
			_ = os.Remove(fullPath + ".meta.json")
			_ = os.Remove(fullPath + ".part")
			return os.Remove(fullPath)
		}
	}
	return fmt.Errorf("model %q is not installed locally", modelName)
}

func (e *NativeEngine) DeleteModel(modelName string) error {
	dir, err := cryptonModelsDir()
	if err != nil {
		return err
	}
	return deleteModelInDir(dir, modelName, func(ggufPath string) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.loadedPath == ggufPath {
			if e.users > 0 {
				return fmt.Errorf("model is currently in use")
			}
			e.stopLocked()
		}
		return nil
	})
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

func (e *NativeEngine) exitedLocked() bool {
	select {
	case <-e.done:
		return true
	default:
		return false
	}
}

func (e *NativeEngine) currentPlan() inferencePlan {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.exitedLocked() {
		return inferencePlan{}
	}
	return e.plan
}

func (e *NativeEngine) acquireModel(ctx context.Context, model string, requested int) error {
	return e.acquire(ctx, model, requested, false)
}

// A single llama.cpp slot serves one conversation at a time. Specialists
// borrow their parent's lease. Background loads never evict a running model.
func (e *NativeEngine) acquire(ctx context.Context, model string, requested int, warm bool) error {
	if requested < 2048 || requested > 65536 {
		requested = 8192
	}
	if warm {
		if !e.mu.TryLock() {
			return nil
		}
	} else {
		e.mu.Lock()
	}
	defer e.mu.Unlock()
	for e.users > 0 {
		if warm {
			return nil
		}
		ready := e.available
		e.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-ready:
		}
		e.mu.Lock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if warm && e.cmd != nil && !e.exitedLocked() {
		return nil
	}
	if e.exitedLocked() {
		e.stopLocked()
	}
	reuse := e.cmd != nil && (model == e.plan.Model || model == autoModel && e.plan.automatic) && requested == e.plan.requested && e.isHealthy()
	if !reuse {
		bin, err := llamaServerBinaryPath()
		if err != nil {
			return err
		}
		if !e.IsBinaryInstalled() {
			return fmt.Errorf("install the native engine first")
		}
		automatic := model == autoModel
		if !automatic {
			if _, err = e.findGGUFPath(model); err != nil {
				return err
			}
		}
		e.stopLocked()
		h := inspectResources(ctx, bin)
		if automatic {
			models, err := e.ListModels()
			if err != nil {
				return err
			}
			model, err = chooseModel(models, h.budget())
			if err != nil {
				return err
			}
		}
		path, err := e.findGGUFPath(model)
		if err != nil {
			return err
		}
		if err = scanGGUFChatTemplate(path); err != nil {
			return err
		}
		size, blocks, err := modelShape(path)
		if err != nil {
			return err
		}
		p := planInference(h, size, blocks, requested)
		p.Model = model
		p.automatic = automatic
		if warm && p.Tight {
			return nil
		}
		if err = e.startLocked(ctx, bin, path, p); err != nil {
			if ctx.Err() != nil || p.Device == "none" || err == errEngineBusy {
				return err
			}
			first := err
			p.Recovery = true
			p.Context = min(4096, p.Context)
			p.Batch = 128
			p.Device = "none"
			p.Layers = "0"
			p.GPU = ""
			p.Tight = true
			if err = e.startLocked(ctx, bin, path, p); err != nil {
				return fmt.Errorf("%v; CPU retry: %w", first, err)
			}
		}
	}
	e.cancelIdleLocked()
	e.plan.ShortIdle = false
	e.users = 1
	e.available = make(chan struct{})
	if warm {
		e.releaseLocked()
	}
	return nil
}

var errEngineBusy = fmt.Errorf("port %d is in use, close the other llama-server or Crypton instance", nativeLlamaPort)

func (e *NativeEngine) startLocked(ctx context.Context, bin, path string, p inferencePlan) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	addr := fmt.Sprintf("127.0.0.1:%d", nativeLlamaPort)
	if conn, err := net.DialTimeout("tcp4", addr, 150*time.Millisecond); err == nil {
		conn.Close()
		return errEngineBusy
	}
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return errEngineBusy
	}
	ln.Close()
	var diagnostics logTail
	cmd := exec.Command(bin, p.args(path)...)
	cmd.Dir = filepath.Dir(bin)
	cmd.Stderr = &diagnostics
	hideCmdWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	cleanup, err := supervise(cmd)
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	done := make(chan struct{})
	e.done = done
	e.cmd = cmd
	e.loadedPath = path
	e.loadedCtx = p.Context
	e.plan = p
	go func() { cmd.Wait(); cleanup(); close(done) }()
	deadline := time.NewTimer(150 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			e.stopLocked()
			return ctx.Err()
		case <-deadline.C:
			e.stopLocked()
			return fmt.Errorf("llama-server timed out loading %s", p.Model)
		case <-done:
			e.stopLocked()
			return fmt.Errorf("llama-server exited while loading %s: %s", p.Model, strings.TrimSpace(string(diagnostics)))
		case <-tick.C:
			if e.isHealthy() && !e.exitedLocked() {
				return nil
			}
		}
	}
}
