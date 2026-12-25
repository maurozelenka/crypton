package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type cliAuthCacheEntry struct {
	authed  bool
	detail  string
	checked time.Time
}

var (
	cliAuthCacheMu sync.Mutex
	cliAuthCache   = map[string]cliAuthCacheEntry{}
)

type cliProviderModel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Short string `json:"short"`
	Desc  string `json:"desc,omitempty"`
}

type cliProviderInfo struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	CLI           string             `json:"cli"`
	Installed     bool               `json:"installed"`
	Path          string             `json:"path,omitempty"`
	Version       string             `json:"version,omitempty"`
	Authenticated bool               `json:"authenticated"`
	AuthDetail    string             `json:"authDetail,omitempty"`
	InstallCmd    string             `json:"installCmd"`
	LoginHint     string             `json:"loginHint"`
	Models        []cliProviderModel `json:"models"`
}

func isCLIProvider(provider string) bool {
	return provider == "antigravity-cli" || provider == "claude-cli" || provider == "codex-cli" || provider == "gemini-cli" || provider == "opencode-cli"
}

// resolveAntigravityModel maps Crypton's thinkingLevel onto Antigravity's
// effort-suffixed model IDs (e.g. gemini-4-neon-medium) so --model never
// conflicts with --effort.
func resolveAntigravityModel(model, thinkingLevel string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		return ""
	}
	base := m
	hasSuffix := false
	for _, suf := range []string{"-xhigh", "-high", "-medium", "-low"} {
		if strings.HasSuffix(m, suf) {
			base = strings.TrimSuffix(m, suf)
			hasSuffix = true
			break
		}
	}
	if !hasSuffix {
		return m
	}
	level := strings.ToLower(strings.TrimSpace(thinkingLevel))
	if level == "" {
		return m
	}
	var target string
	switch level {
	case "off", "low":
		target = "low"
	case "medium":
		target = "medium"
	case "high":
		target = "high"
	case "extra", "xhigh", "max":
		// Models that support xhigh per `agy models`: neon, helium, hydrogen.
		if strings.HasPrefix(base, "gemini-4-neon") ||
			strings.HasPrefix(base, "gemini-helium") ||
			strings.HasPrefix(base, "gemini-4-hydrogen") {
			target = "xhigh"
		} else {
			target = "high"
		}
	default:
		return m
	}
	return base + "-" + target
}

func resolveCLIBinary(customPath string, names ...string) string {
	trimmed := strings.TrimSpace(customPath)
	if trimmed != "" {
		if info, err := os.Stat(trimmed); err == nil && !info.IsDir() {
			return trimmed
		}
	}
	return findCLIBinary(names...)
}

func detectCLIAuth(id string) (bool, string) {
	home, _ := os.UserHomeDir()
	exists := func(parts ...string) bool {
		if home == "" {
			return false
		}
		p := filepath.Join(append([]string{home}, parts...)...)
		info, err := os.Stat(p)
		return err == nil && !info.IsDir()
	}
	dirExists := func(parts ...string) bool {
		if home == "" {
			return false
		}
		p := filepath.Join(append([]string{home}, parts...)...)
		info, err := os.Stat(p)
		return err == nil && info.IsDir()
	}
	switch id {
	case "claude-cli":
		if strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")) != "" {
			return true, "API key env"
		}
		if exists(".claude", ".credentials.json") {
			return true, "Local credentials"
		}
		if exists(".claude.json") {
			return true, "Local session"
		}
	case "codex-cli":
		if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) != "" {
			return true, "API key env"
		}
		if exists(".codex", "auth.json") {
			return true, "Local credentials"
		}
	case "gemini-cli":
		if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "" || strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")) != "" {
			return true, "API key env"
		}
		if exists(".gemini", "oauth_creds.json") {
			return true, "OAuth credentials"
		}
		if exists(".gemini", "settings.json") {
			return true, "Local settings"
		}
	case "antigravity-cli":
		if dirExists(".gemini", "antigravity-cli") && exists(".gemini", "antigravity-cli", "settings.json") {
			return true, "Local Antigravity session"
		}
	case "opencode-cli":
		if exists(".local", "share", "opencode", "auth.json") {
			return true, "Local credentials"
		}
		if dirExists(".config", "opencode") {
			return true, "Configured"
		}
	}
	return false, ""
}

func probeCLIAuthStatus(id, bin string, args ...string) (bool, string, bool) {
	if bin == "" {
		return false, "", false
	}
	cliAuthCacheMu.Lock()
	if cached, ok := cliAuthCache[id]; ok && time.Since(cached.checked) < 12*time.Second {
		cliAuthCacheMu.Unlock()
		return cached.authed, cached.detail, true
	}
	cliAuthCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	hideCmdWindow(cmd)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	detail := ""
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if l != "" {
			detail = l
			break
		}
	}
	authed := err == nil && detail != "" && !strings.Contains(strings.ToLower(detail), "not logged") && !strings.Contains(strings.ToLower(detail), "not signed")
	cliAuthCacheMu.Lock()
	cliAuthCache[id] = cliAuthCacheEntry{authed: authed, detail: detail, checked: time.Now()}
	cliAuthCacheMu.Unlock()
	return authed, detail, true
}

func invalidateCLIAuthCache(id string) {
	cliAuthCacheMu.Lock()
	defer cliAuthCacheMu.Unlock()
	if id == "" {
		cliAuthCache = map[string]cliAuthCacheEntry{}
		return
	}
	delete(cliAuthCache, id)
}

func codexAccountEmail() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil || len(raw) == 0 {
		return ""
	}
	var doc struct {
		Tokens struct {
			IDToken string `json:"id_token"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Tokens.IDToken == "" {
		return ""
	}
	parts := strings.Split(doc.Tokens.IDToken, ".")
	if len(parts) < 2 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return ""
	}
	return strings.TrimSpace(claims.Email)
}

func detectCLIAuthWithBin(id, bin string) (bool, string) {
	switch id {
	case "antigravity-cli":
		if ok, detail, ran := probeCLIAuthStatus(id, bin, "login", "--status"); ran {
			if ok {
				return true, detail
			}
			return false, ""
		}
	case "codex-cli":
		if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) != "" {
			return true, "API key env"
		}
		if ok, detail, ran := probeCLIAuthStatus(id, bin, "login", "status"); ran && ok {
			if email := codexAccountEmail(); email != "" {
				return true, email
			}
			return true, detail
		}
	}
	return detectCLIAuth(id)
}

func extractJSONMap(v any) map[string]any {
	if v == nil {
		return nil
	}
	if m, ok := v.(map[string]any); ok && len(m) > 0 {
		return m
	}
	if s, ok := v.(string); ok {
		trimmed := strings.TrimSpace(s)
		if strings.HasPrefix(trimmed, "{") {
			var m map[string]any
			if err := json.Unmarshal([]byte(trimmed), &m); err == nil && len(m) > 0 {
				return m
			}
		}
	}
	return nil
}

func extractCLIToolTarget(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	lowerMap := make(map[string]any, len(args))
	for k, v := range args {
		lowerMap[strings.ToLower(strings.TrimSpace(k))] = v
	}
	priority := []string{
		"commandline",
		"command_line",
		"command",
		"cmd",
		"path",
		"file_path",
		"filepath",
		"targetfile",
		"target_file",
		"absolutepath",
		"absolute_path",
		"filename",
		"file_name",
		"notebook_path",
		"url",
		"query",
		"pattern",
		"searchpath",
		"search_path",
		"directorypath",
		"directory_path",
		"searchdirectory",
		"search_directory",
		"cwd",
		"role",
		"toolsummary",
		"tool_summary",
	}
	for _, key := range priority {
		if v, ok := lowerMap[key].(string); ok {
			t := strings.TrimSpace(v)
			if t != "" {
				if len(t) > 2000 {
					return t[:1997] + "..."
				}
				return t
			}
		}
	}
	for _, nested := range []string{"tool_info", "parameters", "arguments", "tool_input", "input", "args", "tool_args", "request", "payload", "metadata", "details"} {
		if m := extractJSONMap(lowerMap[nested]); len(m) > 0 {
			if t := extractCLIToolTarget(m); t != "" {
				return t
			}
		}
	}
	return ""
}

func findCLIBinary(names ...string) string {
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		userProfile := os.Getenv("USERPROFILE")
		localAppData := os.Getenv("LOCALAPPDATA")
		for _, name := range names {
			candidates := []string{}
			if appData != "" {
				candidates = append(candidates,
					filepath.Join(appData, "npm", name+".cmd"),
					filepath.Join(appData, "npm", name+".exe"),
				)
			}
			if userProfile != "" {
				candidates = append(candidates,
					filepath.Join(userProfile, ".local", "bin", name+".exe"),
				)
			}
			if localAppData != "" {
				candidates = append(candidates,
					filepath.Join(localAppData, name, "bin", name+".exe"),
					filepath.Join(localAppData, "Programs", name, name+".exe"),
				)
			}
			for _, c := range candidates {
				if info, err := os.Stat(c); err == nil && !info.IsDir() {
					return c
				}
			}
		}
	}
	return ""
}

func loadCodexCachedModels() []cliProviderModel {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json"))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var payload struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Description string `json:"description"`
			Visibility  string `json:"visibility"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	var out []cliProviderModel
	for _, m := range payload.Models {
		if m.Visibility != "" && m.Visibility != "list" {
			continue
		}
		slug := strings.TrimSpace(m.Slug)
		if slug == "" {
			continue
		}
		label := strings.TrimSpace(m.DisplayName)
		if label == "" {
			label = slug
		}
		short := strings.TrimPrefix(label, "GPT-")
		short = strings.TrimPrefix(short, "gpt-")
		if short == "" {
			short = label
		}
		out = append(out, cliProviderModel{
			ID:    slug,
			Label: label,
			Short: short,
			Desc:  strings.TrimSpace(m.Description),
		})
	}
	return out
}

func cliProviderCatalog(overrides ...map[string]string) []cliProviderInfo {
	var custom map[string]string
	if len(overrides) > 0 {
		custom = overrides[0]
	}
	agyPath := resolveCLIBinary(custom["antigravity-cli"], "agy")
	claudePath := resolveCLIBinary(custom["claude-cli"], "claude")
	codexPath := resolveCLIBinary(custom["codex-cli"], "codex")
	geminiPath := resolveCLIBinary(custom["gemini-cli"], "gemini")
	opencodePath := resolveCLIBinary(custom["opencode-cli"], "opencode")

	agyAuth, agyAuthDetail := detectCLIAuthWithBin("antigravity-cli", agyPath)
	claudeAuth, claudeAuthDetail := detectCLIAuthWithBin("claude-cli", claudePath)
	codexAuth, codexAuthDetail := detectCLIAuthWithBin("codex-cli", codexPath)
	geminiAuth, geminiAuthDetail := detectCLIAuthWithBin("gemini-cli", geminiPath)
	opencodeAuth, opencodeAuthDetail := detectCLIAuthWithBin("opencode-cli", opencodePath)

	codexModels := loadCodexCachedModels()
	if len(codexModels) == 0 {
		codexModels = []cliProviderModel{
			{ID: "default", Label: "Codex (Account Default)", Short: "Codex", Desc: "Uses your ChatGPT / Codex default model"},
			{ID: "gpt-5.3-codex", Label: "GPT-5.3 Codex", Short: "5.3 Codex", Desc: "Agentic software engineering"},
			{ID: "gpt-5.2-codex", Label: "GPT-5.2 Codex", Short: "5.2 Codex", Desc: "Fast Codex generation"},
			{ID: "o4-mini", Label: "o4-mini", Short: "o4-mini", Desc: "Fast reasoning model"},
		}
	}

	return []cliProviderInfo{
		{
			ID:            "antigravity-cli",
			Name:          "Antigravity",
			CLI:           "agy",
			Installed:     agyPath != "",
			Path:          agyPath,
			Authenticated: agyAuth,
			AuthDetail:    agyAuthDetail,
			InstallCmd:    "irm https://antigravity.google/install.ps1 | iex",
			LoginHint:     "agy login",
			Models: []cliProviderModel{
				{ID: "gemini-4-neon-high", Label: "Gemini Neon", Short: "Neon", Desc: "Flagship Antigravity reasoning & coding"},
				{ID: "gemini-4-carbon-high", Label: "Gemini Carbon", Short: "Carbon", Desc: "Frontier Gemini coding & analysis"},
				{ID: "gemini-helium-high", Label: "Gemini Helium", Short: "Helium", Desc: "Fast balanced Gemini model"},
				{ID: "gemini-4-hydrogen-high", Label: "Gemini Hydrogen", Short: "Hydrogen", Desc: "Ultra-fast everyday tasks"},
				{ID: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)", Short: "Orchestrator", Desc: "Planner + fast executor workflow"},
				{ID: "claude-opus-5-5-high", Label: "Claude Opus 5.5", Short: "Opus 5.5", Desc: "Claude Opus via Antigravity"},
				{ID: "claude-sonnet-5-5-high", Label: "Claude Sonnet 5.5", Short: "Sonnet 5.5", Desc: "Claude Sonnet via Antigravity"},
			},
		},
		{
			ID:            "claude-cli",
			Name:          "Claude Code",
			CLI:           "claude",
			Installed:     claudePath != "",
			Path:          claudePath,
			Authenticated: claudeAuth,
			AuthDetail:    claudeAuthDetail,
			InstallCmd:    "npm install -g @anthropic-ai/claude-code",
			LoginHint:     "claude login",
			Models: []cliProviderModel{
				{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Short: "Sonnet", Desc: "Balanced coding & reasoning"},
				{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Short: "Opus", Desc: "Deep architecture & complex tasks"},
				{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Short: "Haiku", Desc: "Fast edits & quick lookups"},
			},
		},
		{
			ID:            "codex-cli",
			Name:          "Codex",
			CLI:           "codex",
			Installed:     codexPath != "",
			Path:          codexPath,
			Authenticated: codexAuth,
			AuthDetail:    codexAuthDetail,
			InstallCmd:    "npm install -g @openai/codex",
			LoginHint:     "codex login",
			Models:        codexModels,
		},
		{
			ID:            "gemini-cli",
			Name:          "Gemini CLI",
			CLI:           "gemini",
			Installed:     geminiPath != "",
			Path:          geminiPath,
			Authenticated: geminiAuth,
			AuthDetail:    geminiAuthDetail,
			InstallCmd:    "npm install -g @google/gemini-cli",
			LoginHint:     "gemini",
			Models: []cliProviderModel{
				{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro", Short: "2.5 Pro", Desc: "Deep reasoning & large context"},
				{ID: "gemini-2.5-flash", Label: "Gemini 2.5 Flash", Short: "2.5 Flash", Desc: "Low-latency coding & chat"},
				{ID: "gemini-3-pro", Label: "Gemini 3 Pro", Short: "3 Pro", Desc: "Next-gen flagship model"},
			},
		},
		{
			ID:            "opencode-cli",
			Name:          "OpenCode",
			CLI:           "opencode",
			Installed:     opencodePath != "",
			Path:          opencodePath,
			Authenticated: opencodeAuth,
			AuthDetail:    opencodeAuthDetail,
			InstallCmd:    "npm install -g opencode-ai",
			LoginHint:     "opencode auth login",
			Models: []cliProviderModel{
				{ID: "opencode/default", Label: "OpenCode Default", Short: "OpenCode", Desc: "Use your configured OpenCode model"},
				{ID: "anthropic/claude-sonnet-4-5", Label: "Claude Sonnet 4.5", Short: "Sonnet", Desc: "Anthropic via OpenCode"},
				{ID: "openai/gpt-5", Label: "GPT-5", Short: "GPT-5", Desc: "OpenAI via OpenCode"},
			},
		},
	}
}

func (s *Server) handleCLIProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var overrides map[string]string
	if r.Method == http.MethodPost {
		var body struct {
			CLIPaths map[string]string `json:"cliPaths"`
		}
		_ = readJSONBody(r, &body)
		overrides = body.CLIPaths
	}
	if r.URL.Query().Get("fresh") == "1" {
		invalidateCLIAuthCache("")
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"providers": cliProviderCatalog(overrides),
	})
}

func (s *Server) handleCLIProviderLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Provider string            `json:"provider"`
		CLIPaths map[string]string `json:"cliPaths"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	var bin string
	var args []string
	var hint string
	switch body.Provider {
	case "antigravity-cli":
		bin = resolveCLIBinary(body.CLIPaths["antigravity-cli"], "agy")
		args = []string{"login"}
		hint = "agy login"
	case "codex-cli":
		bin = resolveCLIBinary(body.CLIPaths["codex-cli"], "codex")
		args = []string{"login"}
		hint = "codex login"
	case "claude-cli":
		bin = resolveCLIBinary(body.CLIPaths["claude-cli"], "claude")
		args = []string{"login"}
		hint = "claude login"
	default:
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Browser login is not supported for this provider; use the terminal instead."})
		return
	}
	if bin == "" {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "CLI binary not found. Install it first."})
		return
	}
	invalidateCLIAuthCache(body.Provider)
	cmd := exec.Command(bin, args...)
	hideCmdWindow(cmd)
	if err := cmd.Start(); err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to launch login: " + err.Error()})
		return
	}
	go func() {
		_ = cmd.Wait()
		invalidateCLIAuthCache(body.Provider)
	}()
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"started": true,
		"command": hint,
	})
}

func (s *Server) handleCLIProviderLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Provider string            `json:"provider"`
		CLIPaths map[string]string `json:"cliPaths"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	var bin string
	var args []string
	switch body.Provider {
	case "antigravity-cli":
		bin = resolveCLIBinary(body.CLIPaths["antigravity-cli"], "agy")
		args = []string{"logout"}
	case "codex-cli":
		bin = resolveCLIBinary(body.CLIPaths["codex-cli"], "codex")
		args = []string{"logout"}
	case "claude-cli":
		bin = resolveCLIBinary(body.CLIPaths["claude-cli"], "claude")
		args = []string{"auth", "logout"}
	default:
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Sign out is not supported for this provider."})
		return
	}
	if bin == "" {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "CLI binary not found."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	hideCmdWindow(cmd)
	out, err := cmd.CombinedOutput()
	invalidateCLIAuthCache(body.Provider)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{
			"error": strings.TrimSpace(string(out)),
		})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"providers": cliProviderCatalog(body.CLIPaths),
	})
}

func (s *Server) handleOpenLocalPath(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Path   string `json:"path"`
		Reveal bool   `json:"reveal"`
	}
	if err := readJSONBody(r, &body); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	p := strings.TrimSpace(body.Path)
	p = strings.TrimPrefix(p, "file:///")
	p = strings.TrimPrefix(p, "file://")
	if idx := strings.IndexAny(p, "#?"); idx > 0 {
		p = p[:idx]
	}
	p = filepath.Clean(filepath.FromSlash(p))
	if p == "" || !filepath.IsAbs(p) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Absolute file path required"})
		return
	}
	info, err := os.Stat(p)
	if err != nil {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "Path does not exist on this PC"})
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		if body.Reveal && !info.IsDir() {
			cmd = exec.Command("explorer.exe", "/select,"+p)
		} else {
			cmd = exec.Command("explorer.exe", p)
		}
	case "darwin":
		if body.Reveal && !info.IsDir() {
			cmd = exec.Command("open", "-R", p)
		} else {
			cmd = exec.Command("open", p)
		}
	default:
		target := p
		if body.Reveal && !info.IsDir() {
			target = filepath.Dir(p)
		}
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to open path: " + err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "path": p})
}

func buildCLIConversationPrompt(system string, messages []incomingMessage) string {
	const maxHistoryBytes = 24 * 1024
	if len(messages) == 0 {
		return strings.TrimSpace(system)
	}

	latest := messages[len(messages)-1]
	prior := messages[:len(messages)-1]

	// Keep the most recent history turns within maxHistoryBytes while keeping the latest message intact.
	var selectedPrior []string
	used := 0
	for i := len(prior) - 1; i >= 0; i-- {
		m := prior[i]
		roleLabel := "User"
		if m.Role == "assistant" {
			roleLabel = "Assistant"
		} else if m.Role == "system" {
			roleLabel = "System"
		}
		entry := roleLabel + ":\n" + strings.TrimSpace(m.Content)
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		if used+len(entry) > maxHistoryBytes {
			break
		}
		selectedPrior = append(selectedPrior, entry)
		used += len(entry)
	}
	// Reverse selectedPrior to chronological order.
	for i, j := 0, len(selectedPrior)-1; i < j; i, j = i+1, j-1 {
		selectedPrior[i], selectedPrior[j] = selectedPrior[j], selectedPrior[i]
	}

	var b strings.Builder
	sys := strings.TrimSpace(system)
	if sys != "" {
		b.WriteString("Instructions:\n")
		b.WriteString(sys)
		b.WriteString("\n\n")
	}
	if len(selectedPrior) > 0 {
		b.WriteString("Conversation context:\n")
		b.WriteString(strings.Join(selectedPrior, "\n\n"))
		b.WriteString("\n\nLatest user request:\n")
		b.WriteString(strings.TrimSpace(latest.Content))
		out := b.String()
		const maxCLICmdPrompt = 26000
		if runtime.GOOS == "windows" && len(out) > maxCLICmdPrompt {
			out = headTailTrim(out, 6000, maxCLICmdPrompt-6200)
		}
		return out
	}
	b.WriteString(strings.TrimSpace(latest.Content))
	out := b.String()
	// Stay safely under Windows CreateProcessW 32,767-char command line limit.
	const maxCLICmdPrompt = 26000
	if runtime.GOOS == "windows" && len(out) > maxCLICmdPrompt {
		out = headTailTrim(out, 6000, maxCLICmdPrompt-6200)
	}
	return out
}

func extractCLISessionID(provider, line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return ""
	}
	switch provider {
	case "antigravity-cli":
		if cid, ok := obj["conversation_id"].(string); ok && strings.TrimSpace(cid) != "" {
			return strings.TrimSpace(cid)
		}
		if res, ok := obj["result"].(map[string]any); ok {
			if cid, ok := res["conversation_id"].(string); ok && strings.TrimSpace(cid) != "" {
				return strings.TrimSpace(cid)
			}
		}
	case "claude-cli":
		if sid, ok := obj["session_id"].(string); ok && strings.TrimSpace(sid) != "" {
			return strings.TrimSpace(sid)
		}
	case "codex-cli":
		if typ, _ := obj["type"].(string); typ == "thread.started" {
			if tid, ok := obj["thread_id"].(string); ok && strings.TrimSpace(tid) != "" {
				return strings.TrimSpace(tid)
			}
		}
	}
	return ""
}

func formatCLIToolOutput(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case map[string]any:
		var parts []string
		if s, ok := val["stdout"].(string); ok && strings.TrimSpace(s) != "" {
			parts = append(parts, strings.TrimRight(s, "\r\n"))
		}
		if s, ok := val["stderr"].(string); ok && strings.TrimSpace(s) != "" {
			parts = append(parts, "stderr:\n"+strings.TrimRight(s, "\r\n"))
		}
		if len(parts) == 0 {
			for _, k := range []string{"output", "content", "result"} {
				if s, ok := val[k].(string); ok && strings.TrimSpace(s) != "" {
					parts = append(parts, strings.TrimRight(s, "\r\n"))
					break
				}
			}
		}
		if ec, ok := val["exit_code"].(float64); ok {
			parts = append(parts, fmt.Sprintf("Command exited with code %d", int(ec)))
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
		if rawOut, err := json.Marshal(val); err == nil {
			return string(rawOut)
		}
		return ""
	default:
		if rawOut, err := json.Marshal(val); err == nil {
			return string(rawOut)
		}
		return ""
	}
}

func parseCLIStreamLine(provider, line string) (content, thinking string, agentEvent map[string]any, isDone bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", "", nil, false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return line + "\n", "", nil, false
	}

	switch provider {
	case "antigravity-cli":
		evt, _ := obj["event"].(string)
		switch evt {
		case "step_update":
			su, _ := obj["step_update"].(map[string]any)
			if su == nil {
				return "", "", nil, false
			}
			stepType, _ := su["step_type"].(string)
			state, _ := su["state"].(string)
			textDelta, _ := su["text_delta"].(string)
			thoughtDelta, _ := su["thinking_delta"].(string)
			if thoughtDelta == "" {
				thoughtDelta, _ = su["thought_delta"].(string)
			}
			if stepType == "agent_response" || textDelta != "" || thoughtDelta != "" {
				return textDelta, thoughtDelta, nil, false
			}
			if toolName, ok := su["tool_name"].(string); ok && toolName != "" {
				id := fmt.Sprintf("agy-%v", su["step_index"])
				toolInfo := extractJSONMap(su["tool_info"])
				var argsMap map[string]any
				if toolInfo != nil {
					for _, k := range []string{"parameters", "args", "arguments", "input", "tool_args"} {
						if m := extractJSONMap(toolInfo[k]); len(m) > 0 {
							argsMap = m
							break
						}
					}
				}
				if len(argsMap) == 0 {
					for _, k := range []string{"tool_args", "args", "arguments", "tool_input", "input", "parameters"} {
						if m := extractJSONMap(su[k]); len(m) > 0 {
							argsMap = m
							break
						}
					}
				}
				target := extractCLIToolTarget(argsMap)
				if target == "" {
					target = extractCLIToolTarget(toolInfo)
				}
				if target == "" {
					target = extractCLIToolTarget(su)
				}
				if target == "" {
					for _, k := range []string{"summary", "title", "description", "detail"} {
						if s, ok := su[k].(string); ok && strings.TrimSpace(s) != "" {
							target = strings.TrimSpace(s)
							break
						}
					}
				}
				argsStr := ""
				if len(argsMap) > 0 {
					if raw, err := json.Marshal(argsMap); err == nil {
						argsStr = string(raw)
					}
				}
				var outVal any
				for _, candidate := range []any{
					su["output"],
					toolInfo["output"],
					toolInfo["stdout"],
					toolInfo["stderr"],
					toolInfo["response"],
					toolInfo["content"],
					toolInfo["result"],
					su["stdout"],
					su["stderr"],
					su["response"],
					su["result"],
				} {
					if candidate != nil {
						if s, ok := candidate.(string); ok {
							if s != "" {
								outVal = s
								break
							}
						} else {
							outVal = candidate
							break
						}
					}
				}
				out := formatCLIToolOutput(outVal)
				if len(out) > 16000 {
					out = out[:16000] + "\n... [truncated]"
				}
				var durMs int64
				if sec, ok := su["duration_seconds"].(float64); ok && sec > 0 {
					durMs = int64(sec * 1000)
				}
				if state == "DONE" || state == "FAILED" {
					failed := state == "FAILED"
					sum := "Completed"
					if failed {
						sum = "Failed"
					}
					evtMap := map[string]any{
						"agent_event": "tool_result",
						"id":          id,
						"tool":        toolName,
						"target":      target,
						"args":        argsStr,
						"summary":     sum,
						"output":      out,
						"failed":      failed,
					}
					if durMs > 0 {
						evtMap["durationMs"] = durMs
					}
					return "", "", evtMap, false
				}
				evtMap := map[string]any{
					"agent_event": "tool_call",
					"id":          id,
					"tool":        toolName,
					"target":      target,
					"args":        argsStr,
				}
				if out != "" {
					evtMap["output"] = out
				}
				return "", "", evtMap, false
			}
			return "", "", nil, false
		case "result":
			return "", "", nil, true
		default:
			return "", "", nil, false
		}
	case "claude-cli":
		typ, _ := obj["type"].(string)
		switch typ {
		case "assistant":
			msg, _ := obj["message"].(map[string]any)
			items, _ := msg["content"].([]any)
			var cBuf, tBuf strings.Builder
			for _, raw := range items {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				it, _ := item["type"].(string)
				switch it {
				case "text":
					if s, ok := item["text"].(string); ok {
						cBuf.WriteString(s)
					}
				case "thinking":
					if s, ok := item["thinking"].(string); ok {
						tBuf.WriteString(s)
					}
				case "tool_use":
					id, _ := item["id"].(string)
					name, _ := item["name"].(string)
					inputMap, _ := item["input"].(map[string]any)
					argsBytes, _ := json.Marshal(item["input"])
					agentEvent = map[string]any{
						"agent_event": "tool_call",
						"id":          id,
						"tool":        name,
						"target":      extractCLIToolTarget(inputMap),
						"args":        string(argsBytes),
					}
				}
			}
			return cBuf.String(), tBuf.String(), agentEvent, false
		case "stream_event":
			evt, _ := obj["event"].(map[string]any)
			et, _ := evt["type"].(string)
			if et == "content_block_delta" {
				delta, _ := evt["delta"].(map[string]any)
				dt, _ := delta["type"].(string)
				if dt == "text_delta" {
					if s, ok := delta["text"].(string); ok {
						return s, "", nil, false
					}
				} else if dt == "thinking_delta" {
					if s, ok := delta["thinking"].(string); ok {
						return "", s, nil, false
					}
				}
			}
			return "", "", nil, false
		case "content_block_delta":
			delta, _ := obj["delta"].(map[string]any)
			dt, _ := delta["type"].(string)
			if dt == "text_delta" {
				if s, ok := delta["text"].(string); ok {
					return s, "", nil, false
				}
			} else if dt == "thinking_delta" {
				if s, ok := delta["thinking"].(string); ok {
					return "", s, nil, false
				}
			}
			return "", "", nil, false
		case "user":
			msg, _ := obj["message"].(map[string]any)
			items, _ := msg["content"].([]any)
			for _, raw := range items {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if it, _ := item["type"].(string); it == "tool_result" {
					id, _ := item["tool_use_id"].(string)
					isErr, _ := item["is_error"].(bool)
					out := ""
					switch v := item["content"].(type) {
					case string:
						out = v
					default:
						rawOut, _ := json.Marshal(v)
						out = string(rawOut)
					}
					if len(out) > 4000 {
						out = out[:4000] + "\n... [truncated]"
					}
					sum := "Completed"
					if isErr {
						sum = "Failed"
					}
					return "", "", map[string]any{
						"agent_event": "tool_result",
						"id":          id,
						"tool":        "tool",
						"summary":     sum,
						"output":      out,
						"failed":      isErr,
					}, false
				}
			}
			return "", "", nil, false
		case "result":
			return "", "", nil, true
		default:
			return "", "", nil, false
		}

	case "codex-cli":
		typ, _ := obj["type"].(string)
		switch typ {
		case "item.completed", "item.updated":
			item, _ := obj["item"].(map[string]any)
			it, _ := item["type"].(string)
			id, _ := item["id"].(string)
			switch it {
			case "agent_message":
				text, _ := item["text"].(string)
				if text != "" && typ == "item.completed" {
					return text, "", nil, false
				}
			case "reasoning":
				text, _ := item["text"].(string)
				if text != "" {
					return "", text, nil, false
				}
			case "command_execution":
				command, _ := item["command"].(string)
				output, _ := item["aggregated_output"].(string)
				exitCode := 0
				if ec, ok := item["exit_code"].(float64); ok {
					exitCode = int(ec)
				}
				if typ == "item.updated" {
					return "", "", map[string]any{
						"agent_event": "tool_call",
						"id":          id,
						"tool":        "run_command",
						"target":      command,
						"args":        command,
					}, false
				}
				sum := fmt.Sprintf("Exit %d", exitCode)
				return "", "", map[string]any{
					"agent_event": "tool_result",
					"id":          id,
					"tool":        "run_command",
					"target":      command,
					"args":        command,
					"summary":     sum,
					"output":      output,
					"failed":      exitCode != 0,
				}, false
			case "file_change":
				var paths []string
				seen := map[string]bool{}
				if changes, ok := item["changes"].([]any); ok {
					for _, raw := range changes {
						if cm, ok := raw.(map[string]any); ok {
							if p, ok := cm["path"].(string); ok {
								pt := strings.TrimSpace(p)
								if pt != "" && !seen[pt] {
									seen[pt] = true
									paths = append(paths, pt)
								}
							}
						}
					}
				}
				target := strings.Join(paths, ", ")
				argsBytes, _ := json.Marshal(item)
				if typ == "item.updated" {
					return "", "", map[string]any{
						"agent_event": "tool_call",
						"id":          id,
						"tool":        "edit_file",
						"target":      target,
						"args":        string(argsBytes),
					}, false
				}
				return "", "", map[string]any{
					"agent_event": "tool_result",
					"id":          id,
					"tool":        "edit_file",
					"target":      target,
					"args":        string(argsBytes),
					"summary":     "Updated",
					"failed":      false,
				}, false
			}
			return "", "", nil, false
		case "error":
			if msg, ok := obj["message"].(string); ok && strings.TrimSpace(msg) != "" {
				return "Codex error: " + strings.TrimSpace(msg) + "\n", "", nil, false
			}
			return "", "", nil, false
		case "turn.failed":
			if errObj, ok := obj["error"].(map[string]any); ok {
				if msg, ok := errObj["message"].(string); ok && strings.TrimSpace(msg) != "" {
					return "Codex error: " + strings.TrimSpace(msg) + "\n", "", nil, true
				}
			}
			return "", "", nil, true
		case "turn.completed":
			return "", "", nil, true
		default:
			return "", "", nil, false
		}

	case "gemini-cli":
		typ, _ := obj["type"].(string)
		switch typ {
		case "message", "delta":
			role, _ := obj["role"].(string)
			if role == "user" {
				return "", "", nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["text"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["delta"].(string); ok {
				return s, "", nil, false
			}
			return "", "", nil, false
		case "text":
			if s, ok := obj["text"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return s, "", nil, false
			}
			return "", "", nil, false
		case "thought":
			if s, ok := obj["thought"].(string); ok {
				return "", s, nil, false
			}
			if s, ok := obj["text"].(string); ok {
				return "", s, nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return "", s, nil, false
			}
			return "", "", nil, false
		case "tool_use":
			id, _ := obj["tool_id"].(string)
			if id == "" {
				id, _ = obj["id"].(string)
			}
			name, _ := obj["tool_name"].(string)
			if name == "" {
				name, _ = obj["name"].(string)
			}
			paramMap, _ := obj["parameters"].(map[string]any)
			argsBytes, _ := json.Marshal(obj["parameters"])
			return "", "", map[string]any{
				"agent_event": "tool_call",
				"id":          id,
				"tool":        name,
				"target":      extractCLIToolTarget(paramMap),
				"args":        string(argsBytes),
			}, false
		case "tool_result":
			id, _ := obj["tool_id"].(string)
			if id == "" {
				id, _ = obj["id"].(string)
			}
			status, _ := obj["status"].(string)
			out, _ := obj["output"].(string)
			failed := strings.EqualFold(status, "error") || strings.EqualFold(status, "failed")
			sum := "Completed"
			if failed {
				sum = "Failed"
			}
			return "", "", map[string]any{
				"agent_event": "tool_result",
				"id":          id,
				"tool":        "tool",
				"summary":     sum,
				"output":      out,
				"failed":      failed,
			}, false
		case "result":
			return "", "", nil, true
		default:
			if s, ok := obj["text"].(string); ok {
				return s, "", nil, false
			}
			if s, ok := obj["content"].(string); ok {
				return s, "", nil, false
			}
			return "", "", nil, false
		}

	case "opencode-cli":
		typ, _ := obj["type"].(string)
		part, _ := obj["part"].(map[string]any)
		switch typ {
		case "text":
			if s, ok := part["text"].(string); ok && s != "" {
				return s, "", nil, false
			}
			if s, ok := obj["text"].(string); ok && s != "" {
				return s, "", nil, false
			}
		case "tool_use":
			id, _ := part["callID"].(string)
			if id == "" {
				id, _ = obj["id"].(string)
			}
			name, _ := part["tool"].(string)
			if name == "" {
				name, _ = obj["tool"].(string)
			}
			state, _ := part["state"].(map[string]any)
			inputMap, _ := state["input"].(map[string]any)
			argsBytes, _ := json.Marshal(inputMap)
			return "", "", map[string]any{
				"agent_event": "tool_call",
				"id":          id,
				"tool":        name,
				"target":      extractCLIToolTarget(inputMap),
				"args":        string(argsBytes),
			}, false
		case "tool_result":
			id, _ := part["callID"].(string)
			if id == "" {
				id, _ = obj["id"].(string)
			}
			out, _ := part["output"].(string)
			if out == "" {
				out, _ = obj["output"].(string)
			}
			return "", "", map[string]any{
				"agent_event": "tool_result",
				"id":          id,
				"tool":        "tool",
				"summary":     "Completed",
				"output":      out,
				"failed":      false,
			}, false
		case "step_finish":
			return "", "", nil, true
		}
		return "", "", nil, false
	}

	return "", "", nil, false
}

type tailBuffer struct {
	buf bytes.Buffer
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	if t.max <= 0 {
		t.max = 4096
	}
	t.buf.Write(p)
	if t.buf.Len() > t.max {
		excess := t.buf.Len() - t.max
		t.buf.Next(excess)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	return strings.TrimSpace(t.buf.String())
}

func (s *Server) streamCLIProvider(
	w http.ResponseWriter,
	r *http.Request,
	provider, model, system, thinkingLevel, approvalMode, mode, workspacePath, cliSessionID, threadID string,
	messages []incomingMessage,
	cliPaths ...map[string]string,
) {
	var custom map[string]string
	if len(cliPaths) > 0 {
		custom = cliPaths[0]
	}
	var bin, installCmd, loginHint string
	switch provider {
	case "antigravity-cli":
		bin = resolveCLIBinary(custom["antigravity-cli"], "agy")
		installCmd = "irm https://antigravity.google/install.ps1 | iex"
		loginHint = "agy login"
	case "claude-cli":
		bin = resolveCLIBinary(custom["claude-cli"], "claude")
		installCmd = "npm install -g @anthropic-ai/claude-code"
		loginHint = "claude login"
	case "codex-cli":
		bin = resolveCLIBinary(custom["codex-cli"], "codex")
		installCmd = "npm install -g @openai/codex"
		loginHint = "codex login"
	case "gemini-cli":
		bin = resolveCLIBinary(custom["gemini-cli"], "gemini")
		installCmd = "npm install -g @google/gemini-cli"
		loginHint = "gemini"
	case "opencode-cli":
		bin = resolveCLIBinary(custom["opencode-cli"], "opencode")
		installCmd = "npm install -g opencode-ai"
		loginHint = "opencode auth login"
	default:
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported CLI provider"})
		return
	}

	if bin == "" {
		sendJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": fmt.Sprintf("%s CLI is not installed. Run `%s`, then `%s`.", provider, installCmd, loginHint),
		})
		return
	}

	if strings.TrimSpace(cliSessionID) == "" && strings.TrimSpace(threadID) != "" {
		cliSessionID = defaultCLISessions.get(provider, threadID)
	}
	resuming := strings.TrimSpace(cliSessionID) != "" && (provider == "antigravity-cli" || provider == "claude-cli" || provider == "codex-cli")
	prompt := buildCLIConversationPrompt(system, messages)
	if resuming && len(messages) > 0 {
		// Native resume already holds prior conversation history server-side.
		prompt = strings.TrimSpace(messages[len(messages)-1].Content)
	}
	model = strings.TrimSpace(model)
	var args []string
	switch provider {
	case "antigravity-cli":
		args = []string{"--output-format", "stream-json"}
		if resuming {
			args = append(args, "--conversation", strings.TrimSpace(cliSessionID))
		}
		if resolved := resolveAntigravityModel(model, thinkingLevel); resolved != "" {
			args = append(args, "--model", resolved)
		}
		if mode == "plan" {
			args = append(args, "--mode", "plan")
		} else if approvalMode == "full" {
			args = append(args, "--dangerously-skip-permissions")
		} else if approvalMode == "auto_edits" {
			args = append(args, "--mode", "accept-edits")
		}
		args = append(args, "--print="+prompt)
	case "claude-cli":
		args = []string{"-p", prompt, "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
		if resuming {
			args = append(args, "--resume", strings.TrimSpace(cliSessionID))
		}
		if model != "" && model != "default" {
			args = append(args, "--model", model)
		}
		if thinkingLevel != "" && thinkingLevel != "off" {
			effort := thinkingLevel
			if effort == "extra" {
				effort = "max"
			}
			args = append(args, "--effort", effort)
		}
		if mode == "plan" {
			args = append(args, "--permission-mode", "plan")
		} else if approvalMode == "full" {
			args = append(args, "--permission-mode", "bypassPermissions")
		} else if approvalMode == "auto_edits" {
			args = append(args, "--permission-mode", "acceptEdits")
		}
	case "codex-cli":
		if resuming {
			args = []string{"exec", "resume", strings.TrimSpace(cliSessionID), "--skip-git-repo-check", "--json"}
		} else {
			args = []string{"exec", "--skip-git-repo-check", "--json"}
		}
		if model != "" && model != "default" {
			args = append(args, "--model", model)
		}
		if thinkingLevel != "" && thinkingLevel != "off" {
			effort := thinkingLevel
			if effort == "extra" {
				effort = "xhigh"
			}
			args = append(args, "-c", "model_reasoning_effort="+effort)
		}
		if approvalMode != "" && approvalMode != "ask" {
			args = append(args, "--full-auto")
		}
		args = append(args, prompt)
	case "gemini-cli":
		args = []string{"-p", prompt, "--output-format", "stream-json"}
		if model != "" && model != "default" {
			args = append(args, "--model", model)
		}
		if approvalMode == "full" {
			args = append(args, "--yolo")
		}
	case "opencode-cli":
		args = []string{"run", "--format", "json"}
		if model != "" && model != "opencode/default" {
			args = append(args, "-m", model)
		}
		args = append(args, prompt)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	var cliNonce [6]byte
	_, _ = rand.Read(cliNonce[:])
	cliTurnID := fmt.Sprintf("cli-%x", cliNonce)
	defaultRunRegistry.register(cliTurnID, threadID, workspacePath, model, provider, cancel)
	defer defaultRunRegistry.finish(cliTurnID)

	cmd := exec.CommandContext(ctx, bin, args...)
	if strings.TrimSpace(workspacePath) != "" {
		if absRoot, err := safeWorkspacePath(workspacePath, ""); err == nil {
			cmd.Dir = absRoot
		}
	}
	hideCmdWindow(cmd)
	configureTerminal(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to capture CLI output: " + err.Error()})
		return
	}
	stderrBuf := &tailBuffer{max: 4096}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to start CLI: " + err.Error()})
		return
	}
	if closeJob, jerr := supervise(cmd); jerr == nil {
		defer closeJob()
	}

	flusher, _ := w.(http.Flusher)
	if provider == "antigravity-cli" {
		if resolved := resolveAntigravityModel(model, thinkingLevel); resolved != "" {
			w.Header().Set("X-Crypton-Model", resolved)
		}
	}
	setSSEHeaders(w)

	var cliEmitMu sync.Mutex
	stopKeepalive := startSSEKeepalive(ctx, w, flusher, &cliEmitMu, 15*time.Second)
	defer stopKeepalive()
	cliEmit := func(payload map[string]any) {
		defaultRunRegistry.recordEvent(cliTurnID, payload)
		cliEmitMu.Lock()
		emitSSE(w, flusher, payload)
		cliEmitMu.Unlock()
	}

	start := time.Now()
	chunkCount := 0
	sawOutput := false
	emittedSessionID := ""
	streamedPartialText := false

	scanner := jsonLinesScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		if emittedSessionID == "" {
			if sid := extractCLISessionID(provider, line); sid != "" {
				emittedSessionID = sid
				if strings.TrimSpace(threadID) != "" {
					defaultCLISessions.put(provider, threadID, workspacePath, sid)
				}
				cliEmit(map[string]any{
					"cli_session_id": sid,
					"cli_provider":   provider,
				})
			}
		}
		content, thinking, agentEvt, _ := parseCLIStreamLine(provider, line)
		if provider == "claude-cli" {
			trimmed := strings.TrimSpace(line)
			if strings.Contains(trimmed, `"type":"stream_event"`) || strings.Contains(trimmed, `"type": "stream_event"`) {
				if content != "" || thinking != "" {
					streamedPartialText = true
				}
			} else if strings.Contains(trimmed, `"type":"assistant"`) || strings.Contains(trimmed, `"type": "assistant"`) {
				// Avoid duplicating text/thinking that was already streamed via partial stream_event deltas.
				if streamedPartialText {
					content = ""
					thinking = ""
				}
			} else if strings.Contains(trimmed, `"type":"result"`) || strings.Contains(trimmed, `"type": "result"`) {
				streamedPartialText = false
			}
		}
		if agentEvt != nil {
			sawOutput = true
			cliEmit(agentEvt)
		}
		if content != "" || thinking != "" {
			sawOutput = true
			chunkCount++
			cliEmit(map[string]any{
				"message": map[string]string{
					"content":  content,
					"thinking": thinking,
				},
				"done": false,
			})
		}
	}

	waitErr := cmd.Wait()
	if waitErr != nil && !sawOutput && ctx.Err() == nil {
		if resuming && strings.TrimSpace(threadID) != "" {
			defaultCLISessions.delete(provider, threadID)
			cliEmit(map[string]any{
				"cli_session_reset": true,
				"cli_provider":      provider,
			})
		}
		errText := stderrBuf.String()
		if errText == "" {
			errText = waitErr.Error()
		}
		cliEmit(map[string]any{
			"message": map[string]string{
				"content": fmt.Sprintf("CLI error (%s): %s\n\nMake sure you ran `%s` first.", provider, errText, loginHint),
			},
			"done": false,
		})
	}

	cliEmit(map[string]any{
		"done":          true,
		"eval_count":    chunkCount,
		"eval_duration": time.Since(start).Nanoseconds(),
	})
	stopKeepalive()
	cliEmitMu.Lock()
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
	cliEmitMu.Unlock()
}
