package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"math"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

var serverStartedAt = time.Now()

type gzipStaticCache struct {
	mu      sync.Mutex
	entries map[string][]byte
	order   []string
	maxSize int
}

var defaultGzipCache = &gzipStaticCache{
	entries: make(map[string][]byte),
	maxSize: 64,
}

func (c *gzipStaticCache) getOrCompress(key string, raw []byte) ([]byte, bool) {
	c.mu.Lock()
	if cached, ok := c.entries[key]; ok {
		c.mu.Unlock()
		return cached, true
	}
	c.mu.Unlock()

	gz, ok := compressGzipBytes(raw)
	if !ok {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string][]byte)
	}
	if _, exists := c.entries[key]; !exists {
		c.entries[key] = gz
		c.order = append(c.order, key)
		maxSize := c.maxSize
		if maxSize <= 0 {
			maxSize = 64
		}
		for len(c.order) > maxSize {
			evict := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, evict)
		}
	}
	return gz, true
}

func compressGzipBytes(raw []byte) ([]byte, bool) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return nil, false
	}
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, false
	}
	if err := gw.Close(); err != nil {
		return nil, false
	}
	if buf.Len() >= len(raw) {
		return nil, false
	}
	return buf.Bytes(), true
}

func isImmutableAsset(slashPath string) bool {
	return strings.HasPrefix(slashPath, "assets/")
}

func isCompressibleExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".js", ".mjs", ".css", ".html", ".svg", ".json", ".map", ".txt", ".xml":
		return true
	default:
		return false
	}
}

func clientAcceptsGzip(r *http.Request) bool {
	ae := strings.ToLower(r.Header.Get("Accept-Encoding"))
	if !strings.Contains(ae, "gzip") {
		return false
	}
	for _, part := range strings.Split(ae, ",") {
		p := strings.TrimSpace(part)
		if strings.HasPrefix(p, "gzip") {
			if strings.Contains(p, "q=0") && !strings.Contains(p, "q=0.") {
				return false
			}
			return true
		}
	}
	return false
}

func writeStaticBytes(w http.ResponseWriter, r *http.Request, slashPath, ext, contentType string, content []byte, fromEmbedded bool) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if ext == ".html" {
		w.Header().Set("Cache-Control", "no-store")
	} else if isImmutableAsset(slashPath) {
		if fromEmbedded {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
	}

	payload := content
	if isCompressibleExt(ext) {
		w.Header().Add("Vary", "Accept-Encoding")
		if len(content) >= 1024 && clientAcceptsGzip(r) {
			var gz []byte
			var ok bool
			if fromEmbedded && isImmutableAsset(slashPath) {
				gz, ok = defaultGzipCache.getOrCompress(slashPath, content)
			} else {
				gz, ok = compressGzipBytes(content)
			}
			if ok {
				w.Header().Set("Content-Encoding", "gzip")
				payload = gz
			}
		}
	}

	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(payload)
	}
}

func currentExeModTime() int64 {
	exe, err := os.Executable()
	if err != nil {
		return 0
	}
	info, err := os.Stat(exe)
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	heapMB := math.Round((float64(ms.HeapAlloc)/(1024*1024))*100) / 100

	loadedModel := ""
	engineInstalled := false
	if s.engine != nil {
		loadedModel = s.engine.LoadedModel()
		engineInstalled = s.engine.IsBinaryInstalled()
	}

	sendJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"version":         appVersion,
		"pid":             os.Getpid(),
		"exeModTime":      currentExeModTime(),
		"uptimeSec":       int64(time.Since(serverStartedAt).Seconds()),
		"goroutines":      runtime.NumGoroutine(),
		"heapAllocMB":     heapMB,
		"activeRuns":      len(defaultRunRegistry.activeList()),
		"keepAwakeActive": defaultKeepAwake.isActive(),
		"spilledOutputs":  defaultToolOutputs.count(),
		"cachedSources":   defaultSourceCache.len(),
		"loadedModel":     loadedModel,
		"engineInstalled": engineInstalled,
	})
}

func gracefulShutdown(httpServer *http.Server, engine *NativeEngine) {
	defaultRunRegistry.cancelAll()
	defaultKeepAwake.reset()
	defaultToolOutputs.cleanup()
	defaultAgentTerminals.closeAll()
	defaultLSPPool.closeAll()
	defaultBrowserAgent.executeAction(context.Background(), browserActionRequest{Action: "close"})
	if httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(ctx)
	}
	if engine != nil {
		engine.Stop()
	}
}
