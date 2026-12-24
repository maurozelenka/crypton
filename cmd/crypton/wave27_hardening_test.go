package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleLocalImageRejectsNonLocalRequests(t *testing.T) {
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3005/api/local-image?path=C:/secret.png", nil)
	req.Host = "192.168.1.50:3005"
	rec := httptest.NewRecorder()
	srv.handleLocalImage(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-local host on /api/local-image, got %d", rec.Code)
	}
}

func TestHandleGenerateImageRejectsInvalidBaseURL(t *testing.T) {
	srv := &Server{}
	body, _ := json.Marshal(imageGenRequest{Prompt: "cat", BaseURL: "file:///etc/passwd"})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3005/api/generate-image", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.handleGenerateImage(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-HTTP baseUrl, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDetectWan22ModelsParallelAndBoundedComfyProgress(t *testing.T) {
	mockComfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/object_info/UNETLoader":
			_, _ = w.Write([]byte(`{"UNETLoader":{"input":{"required":{"unet_name":[["wan2.2_ti2v_5B_fp16.safetensors"]]}}}}`))
		case "/object_info/CLIPLoader":
			_, _ = w.Write([]byte(`{"CLIPLoader":{"input":{"required":{"clip_name":[["umt5_xxl_fp8_e4m3fn_scaled.safetensors"]]}}}}`))
		case "/object_info/VAELoader":
			_, _ = w.Write([]byte(`{"VAELoader":{"input":{"required":{"vae_name":[["wan2.2_vae.safetensors"]]}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockComfy.Close()

	unet, clip, vae, missing := detectWan22Models(context.Background(), mockComfy.URL)
	if len(missing) != 0 || unet != wan22UNETFile || clip != wan22CLIPFile || vae != wan22VAEFile {
		t.Fatalf("unexpected model detection: unet=%q clip=%q vae=%q missing=%v", unet, clip, vae, missing)
	}

	comfyProgressMu.Lock()
	clear(comfyProgress)
	for i := 0; i < 80; i++ {
		setComfyProgressLocked(fmt.Sprintf("job-%d", i), comfyJobProgress{Progress: i})
	}
	count := len(comfyProgress)
	clear(comfyProgress)
	comfyProgressMu.Unlock()
	if count > 64 {
		t.Fatalf("expected comfyProgress bounded <= 64, got %d", count)
	}
}
