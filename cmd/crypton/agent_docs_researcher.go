package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type libraryDocResult struct {
	Library     string `json:"library"`
	Ecosystem   string `json:"ecosystem,omitempty"`
	Version     string `json:"version,omitempty"`
	Source      string `json:"source"`
	Summary     string `json:"summary"`
	DocsExcerpt string `json:"docsExcerpt,omitempty"`
	URL         string `json:"url,omitempty"`
}

var reSafePkgName = regexp.MustCompile(`^[a-zA-Z0-9@/_.\-]{1,128}$`)

func readLocalManifestVersion(workspace, library string) (ecosystem, version, readme string) {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return "", "", ""
	}
	libLower := strings.ToLower(library)

	// 1. package.json (root or client/)
	for _, rel := range []string{"package.json", filepath.Join("client", "package.json")} {
		p := filepath.Join(ws, rel)
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var pkg struct {
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if json.Unmarshal(raw, &pkg) == nil {
			for k, v := range pkg.Dependencies {
				if strings.EqualFold(k, library) || strings.Contains(strings.ToLower(k), libLower) {
					ecosystem, version = "npm", v
					break
				}
			}
			if version == "" {
				for k, v := range pkg.DevDependencies {
					if strings.EqualFold(k, library) || strings.Contains(strings.ToLower(k), libLower) {
						ecosystem, version = "npm", v
						break
					}
				}
			}
		}
		// Check node_modules README
		nmReadme := filepath.Join(filepath.Dir(p), "node_modules", filepath.FromSlash(library), "README.md")
		if info, err := os.Lstat(nmReadme); err == nil && info.Mode().IsRegular() && info.Size() <= 256*1024 {
			if b, rerr := os.ReadFile(nmReadme); rerr == nil {
				readme = headTailTrim(string(b), 2000, 600)
			}
		}
		if version != "" {
			return ecosystem, version, readme
		}
	}

	// 2. go.mod
	if raw, err := os.ReadFile(filepath.Join(ws, "go.mod")); err == nil {
		for _, ln := range strings.Split(string(raw), "\n") {
			ln = strings.TrimSpace(ln)
			if strings.Contains(strings.ToLower(ln), libLower) {
				parts := strings.Fields(ln)
				if len(parts) >= 2 && strings.HasPrefix(parts[1], "v") {
					return "go", parts[1], ""
				}
			}
		}
	}

	// 3. pyproject.toml / requirements.txt
	for _, fn := range []string{"pyproject.toml", "requirements.txt"} {
		if raw, err := os.ReadFile(filepath.Join(ws, fn)); err == nil {
			for _, ln := range strings.Split(string(raw), "\n") {
				if strings.Contains(strings.ToLower(ln), libLower) {
					return "pypi", strings.TrimSpace(ln), ""
				}
			}
		}
	}
	return "", "", readme
}

func readLibraryDocs(ctx context.Context, workspace, library, topic, version string, offlineOnly bool) (libraryDocResult, error) {
	lib := strings.TrimSpace(library)
	if lib == "" || !reSafePkgName.MatchString(lib) {
		return libraryDocResult{}, fmt.Errorf("invalid library name")
	}
	eco, localVer, localReadme := readLocalManifestVersion(workspace, lib)
	if strings.TrimSpace(version) != "" {
		localVer = strings.TrimSpace(version)
	}
	res := libraryDocResult{
		Library:     lib,
		Ecosystem:   eco,
		Version:     localVer,
		Source:      "local-manifest",
		DocsExcerpt: localReadme,
	}
	if localReadme != "" {
		res.Summary = fmt.Sprintf("Resolved %s (%s %s) with local README from node_modules.", lib, eco, localVer)
		return res, nil
	}
	if offlineOnly {
		if localVer != "" {
			res.Summary = fmt.Sprintf("Local dependency %s detected (%s: %s). Online fetch skipped.", lib, eco, localVer)
		} else {
			res.Summary = fmt.Sprintf("No local manifest entry found for %s (offline mode).", lib)
		}
		return res, nil
	}

	// Safe online lookup against public package registries with short timeout.
	fetchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8 * time.Second}

	if eco == "npm" || (!strings.Contains(lib, ".") && eco != "pypi" && eco != "go") {
		endpoint := "https://registry.npmjs.org/" + url.PathEscape(lib)
		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, endpoint, nil)
		if err == nil {
			if resp, rerr := client.Do(req); rerr == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 200 {
					var meta struct {
						Description string            `json:"description"`
						Homepage    string            `json:"homepage"`
						DistTags    map[string]string `json:"dist-tags"`
						Readme      string            `json:"readme"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&meta) == nil {
						res.Ecosystem = "npm"
						res.Source = "npmjs"
						res.URL = meta.Homepage
						if res.Version == "" && meta.DistTags != nil {
							res.Version = meta.DistTags["latest"]
						}
						res.Summary = meta.Description
						if meta.Readme != "" {
							res.DocsExcerpt = headTailTrim(meta.Readme, 2000, 600)
						}
						return res, nil
					}
				}
			}
		}
	}

	if eco == "pypi" || eco == "" {
		endpoint := "https://pypi.org/pypi/" + url.PathEscape(lib) + "/json"
		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, endpoint, nil)
		if err == nil {
			if resp, rerr := client.Do(req); rerr == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 200 {
					var meta struct {
						Info struct {
							Version     string `json:"version"`
							Summary     string `json:"summary"`
							HomePage    string `json:"home_page"`
							Description string `json:"description"`
						} `json:"info"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&meta) == nil {
						res.Ecosystem = "pypi"
						res.Source = "pypi"
						res.Version = meta.Info.Version
						res.Summary = meta.Info.Summary
						res.URL = meta.Info.HomePage
						res.DocsExcerpt = headTailTrim(meta.Info.Description, 2000, 600)
						return res, nil
					}
				}
			}
		}
	}

	if res.Version != "" {
		res.Summary = fmt.Sprintf("Resolved %s (%s %s) locally; online docs unavailable.", lib, eco, res.Version)
		return res, nil
	}
	res.Summary = fmt.Sprintf("Could not find documentation for %s (offline or unknown package).", lib)
	if topic != "" {
		res.Summary += " Topic: " + topic
	}
	return res, nil
}

func readLibraryDocsToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "read_library_docs",
			"description": "Look up installed version and documentation for a package/library (checks local manifests and node_modules first, then public npm/PyPI registry metadata).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"library": map[string]any{"type": "string", "description": "Package or module name (e.g. motion, react, requests, gin)"},
					"topic":   map[string]any{"type": "string", "description": "Optional API or concept to focus on"},
					"version": map[string]any{"type": "string", "description": "Optional version hint"},
				},
				"required": []string{"library"},
			},
		},
	}
}

func (s *Server) handleAgentDocs(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
		Library   string `json:"library"`
		Topic     string `json:"topic"`
		Version   string `json:"version"`
		Offline   bool   `json:"offline"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Library) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing library"})
		return
	}
	res, err := readLibraryDocs(r.Context(), body.Workspace, body.Library, body.Topic, body.Version, body.Offline)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, res)
}
