package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type comfyJobProgress struct {
	Progress int    `json:"progress"`
	Step     int    `json:"step"`
	MaxSteps int    `json:"maxSteps"`
	Stage    string `json:"stage"`
}

var (
	comfyProgressMu sync.Mutex
	comfyProgress   = map[string]comfyJobProgress{}
	comfyWatcherOn  = map[string]bool{}
	comfyHTTPClient = &http.Client{Timeout: 4 * time.Second}
	comfyWSDialer   = &websocket.Dialer{HandshakeTimeout: 3 * time.Second}
)

func setComfyProgressLocked(promptID string, p comfyJobProgress) {
	if len(comfyProgress) >= 64 {
		if _, exists := comfyProgress[promptID]; !exists {
			clear(comfyProgress)
		}
	}
	comfyProgress[promptID] = p
}

func ensureComfyProgressWatcher(base string) {
	comfyProgressMu.Lock()
	if comfyWatcherOn[base] {
		comfyProgressMu.Unlock()
		return
	}
	comfyWatcherOn[base] = true
	comfyProgressMu.Unlock()

	go func() {
		defer func() {
			comfyProgressMu.Lock()
			delete(comfyWatcherOn, base)
			comfyProgressMu.Unlock()
		}()
		wsURL := strings.Replace(base, "https://", "wss://", 1)
		wsURL = strings.Replace(wsURL, "http://", "ws://", 1) + "/ws?clientId=crypton-video"
		conn, _, err := comfyWSDialer.Dial(wsURL, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(1 << 20)
		defer conn.Close()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "executing":
				var d struct {
					Node     *string `json:"node"`
					PromptID string  `json:"prompt_id"`
				}
				if json.Unmarshal(msg.Data, &d) == nil && d.PromptID != "" {
					stage := "Working…"
					if d.Node != nil {
						switch *d.Node {
						case "37", "38", "39":
							stage = "Loading models…"
						case "6", "7":
							stage = "Encoding prompt…"
						case "3":
							stage = "Sampling frames…"
						case "8":
							stage = "Decoding video…"
						case "57", "58":
							stage = "Encoding MP4…"
						}
					}
					comfyProgressMu.Lock()
					p := comfyProgress[d.PromptID]
					p.Stage = stage
					setComfyProgressLocked(d.PromptID, p)
					comfyProgressMu.Unlock()
				}
			case "progress":
				var d struct {
					Value    int    `json:"value"`
					Max      int    `json:"max"`
					PromptID string `json:"prompt_id"`
				}
				if json.Unmarshal(msg.Data, &d) == nil && d.Max > 0 && d.PromptID != "" {
					pct := int(float64(d.Value) / float64(d.Max) * 100.0)
					if pct > 100 {
						pct = 100
					}
					comfyProgressMu.Lock()
					p := comfyProgress[d.PromptID]
					p.Step = d.Value
					p.MaxSteps = d.Max
					p.Progress = pct
					if p.Stage == "" {
						p.Stage = "Sampling frames…"
					}
					setComfyProgressLocked(d.PromptID, p)
					comfyProgressMu.Unlock()
				}
			}
		}
	}()
}

const (
	defaultComfyBaseURL = "http://127.0.0.1:8188"
	wan22UNETFile       = "wan2.2_ti2v_5B_fp16.safetensors"
	wan22CLIPFile       = "umt5_xxl_fp8_e4m3fn_scaled.safetensors"
	wan22VAEFile        = "wan2.2_vae.safetensors"
)

func comfyBaseURL(custom string) string {
	b := strings.TrimRight(strings.TrimSpace(custom), "/")
	if b == "" {
		return defaultComfyBaseURL
	}
	return b
}

func comfyListOptions(ctx context.Context, base, node, field string) []string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/object_info/"+node, nil)
	if err != nil {
		return nil
	}
	resp, err := comfyHTTPClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil
	}
	var doc map[string]struct {
		Input struct {
			Required map[string][]json.RawMessage `json:"required"`
		} `json:"input"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil
	}
	n, ok := doc[node]
	if !ok {
		return nil
	}
	arr := n.Input.Required[field]
	if len(arr) == 0 {
		return nil
	}
	var names []string
	_ = json.Unmarshal(arr[0], &names)
	return names
}

func findFirstMatch(items []string, preferred string, substr string) string {
	for _, it := range items {
		if strings.EqualFold(it, preferred) {
			return it
		}
	}
	sub := strings.ToLower(substr)
	for _, it := range items {
		if strings.Contains(strings.ToLower(it), sub) {
			return it
		}
	}
	return ""
}

func detectWan22Models(ctx context.Context, base string) (unet, clip, vae string, missing []string) {
	var unets, clips, vaes []string
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); unets = comfyListOptions(ctx, base, "UNETLoader", "unet_name") }()
	go func() { defer wg.Done(); clips = comfyListOptions(ctx, base, "CLIPLoader", "clip_name") }()
	go func() { defer wg.Done(); vaes = comfyListOptions(ctx, base, "VAELoader", "vae_name") }()
	wg.Wait()

	unet = findFirstMatch(unets, wan22UNETFile, "wan2.2")
	clip = findFirstMatch(clips, wan22CLIPFile, "umt5")
	vae = findFirstMatch(vaes, wan22VAEFile, "wan2.2_vae")
	if vae == "" {
		vae = findFirstMatch(vaes, "wan_2.1_vae.safetensors", "wan")
	}

	if unet == "" {
		missing = append(missing, "diffusion_models/"+wan22UNETFile)
	}
	if clip == "" {
		missing = append(missing, "text_encoders/"+wan22CLIPFile)
	}
	if vae == "" {
		missing = append(missing, "vae/"+wan22VAEFile)
	}
	return unet, clip, vae, missing
}

func (s *Server) handleVideoStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	base := comfyBaseURL(r.URL.Query().Get("comfyUrl"))
	if !isValidHTTPURL(base) {
		sendJSON(w, http.StatusBadRequest, map[string]any{"online": false, "error": "Invalid comfyUrl"})
		return
	}
	ensureComfyProgressWatcher(base)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/system_stats", nil)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"online": false, "comfyUrl": base})
		return
	}
	resp, err := comfyHTTPClient.Do(req)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"online": false, "comfyUrl": base})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		sendJSON(w, http.StatusOK, map[string]any{"online": false, "comfyUrl": base})
		return
	}

	unet, clip, vae, missing := detectWan22Models(ctx, base)
	sendJSON(w, http.StatusOK, map[string]any{
		"online":   true,
		"ready":    len(missing) == 0,
		"comfyUrl": base,
		"models": map[string]string{
			"unet": unet,
			"clip": clip,
			"vae":  vae,
		},
		"missing": missing,
	})
}

type videoGenRequest struct {
	Prompt         string `json:"prompt"`
	NegativePrompt string `json:"negativePrompt"`
	ComfyURL       string `json:"comfyUrl"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	Length         int    `json:"length"`
	Steps          int    `json:"steps"`
	FPS            int    `json:"fps"`
}

func buildWan22T2VWorkflow(prompt, negative, unet, clip, vae string, width, height, length, steps, fps int, seed int64) map[string]any {
	return map[string]any{
		"37": map[string]any{
			"class_type": "UNETLoader",
			"inputs": map[string]any{
				"unet_name":    unet,
				"weight_dtype": "default",
			},
		},
		"38": map[string]any{
			"class_type": "CLIPLoader",
			"inputs": map[string]any{
				"clip_name": clip,
				"type":      "wan",
				"device":    "default",
			},
		},
		"39": map[string]any{
			"class_type": "VAELoader",
			"inputs": map[string]any{
				"vae_name": vae,
			},
		},
		"48": map[string]any{
			"class_type": "ModelSamplingSD3",
			"inputs": map[string]any{
				"shift": 8.0,
				"model": []any{"37", 0},
			},
		},
		"6": map[string]any{
			"class_type": "CLIPTextEncode",
			"inputs": map[string]any{
				"text": prompt,
				"clip": []any{"38", 0},
			},
		},
		"7": map[string]any{
			"class_type": "CLIPTextEncode",
			"inputs": map[string]any{
				"text": negative,
				"clip": []any{"38", 0},
			},
		},
		"55": map[string]any{
			"class_type": "Wan22ImageToVideoLatent",
			"inputs": map[string]any{
				"width":      width,
				"height":     height,
				"length":     length,
				"batch_size": 1,
				"vae":        []any{"39", 0},
			},
		},
		"3": map[string]any{
			"class_type": "KSampler",
			"inputs": map[string]any{
				"seed":         seed,
				"steps":        steps,
				"cfg":          5.0,
				"sampler_name": "uni_pc",
				"scheduler":    "simple",
				"denoise":      1.0,
				"model":        []any{"48", 0},
				"positive":     []any{"6", 0},
				"negative":     []any{"7", 0},
				"latent_image": []any{"55", 0},
			},
		},
		"8": map[string]any{
			"class_type": "VAEDecode",
			"inputs": map[string]any{
				"samples": []any{"3", 0},
				"vae":     []any{"39", 0},
			},
		},
		"57": map[string]any{
			"class_type": "CreateVideo",
			"inputs": map[string]any{
				"fps":    float64(fps),
				"images": []any{"8", 0},
			},
		},
		"58": map[string]any{
			"class_type": "SaveVideo",
			"inputs": map[string]any{
				"filename_prefix": "video/Crypton_Wan22",
				"format":          "mp4",
				"codec":           "h264",
				"video":           []any{"57", 0},
			},
		},
	}
}

func (s *Server) handleGenerateVideo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req videoGenRequest
	if err := readJSONBody(r, &req); err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Prompt is required"})
		return
	}
	base := comfyBaseURL(req.ComfyURL)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	pingReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/system_stats", nil)
	pingResp, pingErr := (&http.Client{Timeout: 3 * time.Second}).Do(pingReq)
	if pingErr != nil {
		sendJSON(w, http.StatusBadGateway, map[string]any{
			"error": "ComfyUI Desktop is not running at " + base + ". Open ComfyUI Desktop and wait a few seconds, then try /video again.",
		})
		return
	}
	_ = pingResp.Body.Close()

	ensureComfyProgressWatcher(base)
	unet, clip, vae, missing := detectWan22Models(ctx, base)
	if len(missing) > 0 {
		sendJSON(w, http.StatusPreconditionFailed, map[string]any{
			"error":   "ComfyUI is running, but the Wan 2.2 5B model files are not downloaded yet: " + strings.Join(missing, ", "),
			"missing": missing,
		})
		return
	}

	// Defaults tuned safely for 6-8 GB GPUs (RTX 3060 Laptop friendly).
	width := req.Width
	if width <= 0 {
		width = 640
	}
	height := req.Height
	if height <= 0 {
		height = 384
	}
	length := req.Length
	if length <= 0 {
		length = 49
	}
	steps := req.Steps
	if steps <= 0 {
		steps = 20
	}
	fps := req.FPS
	if fps <= 0 {
		fps = 24
	}
	negative := strings.TrimSpace(req.NegativePrompt)
	if negative == "" {
		negative = "blurry, low quality, distorted, watermark, text, static, artifacts"
	}

	seed := rand.New(rand.NewSource(time.Now().UnixNano())).Int63n(1<<50) + 1
	workflow := buildWan22T2VWorkflow(prompt, negative, unet, clip, vae, width, height, length, steps, fps, seed)
	payload, _ := json.Marshal(map[string]any{
		"prompt":    workflow,
		"client_id": "crypton-video",
	})

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/prompt", bytes.NewReader(payload))
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(httpReq)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not reach ComfyUI at " + base + ". Make sure ComfyUI Desktop is open."})
		return
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 400 {
			msg = msg[:400]
		}
		sendJSON(w, resp.StatusCode, map[string]string{"error": fmt.Sprintf("ComfyUI rejected workflow (%d): %s", resp.StatusCode, msg)})
		return
	}

	var out struct {
		PromptID string `json:"prompt_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.PromptID == "" {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "ComfyUI did not return a prompt_id"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"promptId": out.PromptID,
		"status":   "queued",
		"width":    width,
		"height":   height,
		"length":   length,
		"fps":      fps,
	})
}

func (s *Server) handleVideoJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing job id"})
		return
	}
	base := comfyBaseURL(r.URL.Query().Get("comfyUrl"))
	ensureComfyProgressWatcher(base)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// Check /history/{id} first for finished or failed jobs.
	hReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/history/"+url.PathEscape(id), nil)
	hResp, err := (&http.Client{Timeout: 4 * time.Second}).Do(hReq)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]any{"status": "error", "error": "Lost connection to ComfyUI."})
		return
	}
	defer hResp.Body.Close()

	var hist map[string]struct {
		Status struct {
			StatusStr string `json:"status_str"`
			Completed bool   `json:"completed"`
		} `json:"status"`
		Outputs map[string]struct {
			Images []struct {
				Filename  string `json:"filename"`
				Subfolder string `json:"subfolder"`
				Type      string `json:"type"`
			} `json:"images"`
			Videos []struct {
				Filename  string `json:"filename"`
				Subfolder string `json:"subfolder"`
				Type      string `json:"type"`
			} `json:"videos"`
		} `json:"outputs"`
	}
	if err := json.NewDecoder(hResp.Body).Decode(&hist); err == nil {
		if entry, ok := hist[id]; ok {
			if strings.EqualFold(entry.Status.StatusStr, "error") {
				sendJSON(w, http.StatusOK, map[string]any{"status": "error", "error": "ComfyUI encountered an error while rendering this video. Check the ComfyUI log."})
				return
			}
			for _, o := range entry.Outputs {
				for _, v := range o.Videos {
					if v.Filename != "" {
						q := url.Values{}
						q.Set("filename", v.Filename)
						if v.Subfolder != "" {
							q.Set("subfolder", v.Subfolder)
						}
						if v.Type != "" {
							q.Set("type", v.Type)
						}
						sendJSON(w, http.StatusOK, map[string]any{
							"status":   "done",
							"filename": v.Filename,
							"videoUrl": "/api/video/file?" + q.Encode(),
						})
						return
					}
				}
				// SaveVideo may also report mp4/webm/webp under "images" in some ComfyUI builds.
				for _, img := range o.Images {
					if strings.HasSuffix(strings.ToLower(img.Filename), ".mp4") ||
						strings.HasSuffix(strings.ToLower(img.Filename), ".webm") {
						q := url.Values{}
						q.Set("filename", img.Filename)
						if img.Subfolder != "" {
							q.Set("subfolder", img.Subfolder)
						}
						if img.Type != "" {
							q.Set("type", img.Type)
						}
						sendJSON(w, http.StatusOK, map[string]any{
							"status":   "done",
							"filename": img.Filename,
							"videoUrl": "/api/video/file?" + q.Encode(),
						})
						return
					}
				}
			}
		}
	}

	// Still queued or running — check /queue quickly.
	qReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/queue", nil)
	if qResp, err := (&http.Client{Timeout: 3 * time.Second}).Do(qReq); err == nil {
		defer qResp.Body.Close()
		var q struct {
			Running [][]json.RawMessage `json:"queue_running"`
		}
		if err := json.NewDecoder(qResp.Body).Decode(&q); err == nil {
			for _, item := range q.Running {
				if len(item) > 1 {
					var pid string
					if json.Unmarshal(item[1], &pid) == nil && pid == id {
						comfyProgressMu.Lock()
						prog := comfyProgress[id]
						comfyProgressMu.Unlock()
						sendJSON(w, http.StatusOK, map[string]any{
							"status":   "running",
							"progress": prog.Progress,
							"step":     prog.Step,
							"maxSteps": prog.MaxSteps,
							"stage":    prog.Stage,
						})
						return
					}
				}
			}
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{"status": "queued"})
}

func (s *Server) handleVideoFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	filename := strings.TrimSpace(r.URL.Query().Get("filename"))
	if filename == "" {
		http.Error(w, "Missing filename", http.StatusBadRequest)
		return
	}
	base := comfyBaseURL(r.URL.Query().Get("comfyUrl"))
	q := url.Values{}
	q.Set("filename", filename)
	if sub := r.URL.Query().Get("subfolder"); sub != "" {
		q.Set("subfolder", sub)
	}
	typ := r.URL.Query().Get("type")
	if typ == "" {
		typ = "output"
	}
	q.Set("type", typ)

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/view?"+q.Encode(), nil)
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		http.Error(w, "ComfyUI unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "video/mp4")
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func buildWan22SingleImageWorkflow(prompt, negative, unet, clip, vae string, width, height, steps int, seed int64) map[string]any {
	return map[string]any{
		"37": map[string]any{
			"class_type": "UNETLoader",
			"inputs": map[string]any{
				"unet_name":    unet,
				"weight_dtype": "default",
			},
		},
		"38": map[string]any{
			"class_type": "CLIPLoader",
			"inputs": map[string]any{
				"clip_name": clip,
				"type":      "wan",
				"device":    "default",
			},
		},
		"39": map[string]any{
			"class_type": "VAELoader",
			"inputs": map[string]any{
				"vae_name": vae,
			},
		},
		"48": map[string]any{
			"class_type": "ModelSamplingSD3",
			"inputs": map[string]any{
				"shift": 8.0,
				"model": []any{"37", 0},
			},
		},
		"6": map[string]any{
			"class_type": "CLIPTextEncode",
			"inputs": map[string]any{
				"text": prompt,
				"clip": []any{"38", 0},
			},
		},
		"7": map[string]any{
			"class_type": "CLIPTextEncode",
			"inputs": map[string]any{
				"text": negative,
				"clip": []any{"38", 0},
			},
		},
		"55": map[string]any{
			"class_type": "Wan22ImageToVideoLatent",
			"inputs": map[string]any{
				"width":      width,
				"height":     height,
				"length":     1,
				"batch_size": 1,
				"vae":        []any{"39", 0},
			},
		},
		"3": map[string]any{
			"class_type": "KSampler",
			"inputs": map[string]any{
				"seed":         seed,
				"steps":        steps,
				"cfg":          5.0,
				"sampler_name": "uni_pc",
				"scheduler":    "simple",
				"denoise":      1.0,
				"model":        []any{"48", 0},
				"positive":     []any{"6", 0},
				"negative":     []any{"7", 0},
				"latent_image": []any{"55", 0},
			},
		},
		"8": map[string]any{
			"class_type": "VAEDecode",
			"inputs": map[string]any{
				"samples": []any{"3", 0},
				"vae":     []any{"39", 0},
			},
		},
		"9": map[string]any{
			"class_type": "SaveImage",
			"inputs": map[string]any{
				"filename_prefix": "Crypton_Image",
				"images":          []any{"8", 0},
			},
		},
	}
}

func (s *Server) handleGenerateLocalImage(w http.ResponseWriter, r *http.Request, prompt string) {
	base := defaultComfyBaseURL
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	pingReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/system_stats", nil)
	pingResp, pingErr := (&http.Client{Timeout: 3 * time.Second}).Do(pingReq)
	if pingErr != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{
			"error": "No Cloud API configured and ComfyUI Desktop is not running at " + base + ". Open ComfyUI Desktop (for free local images) or connect an API key in Connect Provider.",
		})
		return
	}
	_ = pingResp.Body.Close()

	unet, clip, vae, missing := detectWan22Models(ctx, base)
	if len(missing) > 0 {
		sendJSON(w, http.StatusPreconditionFailed, map[string]string{
			"error": "ComfyUI is running, but Wan 2.2 5B models are missing: " + strings.Join(missing, ", "),
		})
		return
	}

	seed := rand.New(rand.NewSource(time.Now().UnixNano())).Int63n(1<<50) + 1
	workflow := buildWan22SingleImageWorkflow(
		prompt,
		"blurry, low quality, distorted, watermark, text, artifacts",
		unet, clip, vae,
		768, 768, 16,
		seed,
	)
	payload, _ := json.Marshal(map[string]any{
		"prompt":    workflow,
		"client_id": "crypton-image",
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/prompt", bytes.NewReader(payload))
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(httpReq)
	if err != nil {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not reach ComfyUI: " + err.Error()})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		sendJSON(w, resp.StatusCode, map[string]string{"error": "ComfyUI rejected image workflow: " + strings.TrimSpace(string(raw))})
		return
	}
	var queued struct {
		PromptID string `json:"prompt_id"`
	}
	if err := json.Unmarshal(raw, &queued); err != nil || queued.PromptID == "" {
		sendJSON(w, http.StatusBadGateway, map[string]string{"error": "ComfyUI did not return a prompt_id"})
		return
	}

	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			sendJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "Timed out waiting for local image render."})
			return
		case <-ticker.C:
			hReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/history/"+url.PathEscape(queued.PromptID), nil)
			hResp, hErr := (&http.Client{Timeout: 4 * time.Second}).Do(hReq)
			if hErr != nil {
				continue
			}
			var hist map[string]struct {
				Status struct {
					StatusStr string `json:"status_str"`
				} `json:"status"`
				Outputs map[string]struct {
					Images []struct {
						Filename  string `json:"filename"`
						Subfolder string `json:"subfolder"`
						Type      string `json:"type"`
					} `json:"images"`
				} `json:"outputs"`
			}
			decErr := json.NewDecoder(hResp.Body).Decode(&hist)
			_ = hResp.Body.Close()
			if decErr != nil {
				continue
			}
			entry, ok := hist[queued.PromptID]
			if !ok {
				continue
			}
			if strings.EqualFold(entry.Status.StatusStr, "error") {
				sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "ComfyUI failed to render image."})
				return
			}
			for _, o := range entry.Outputs {
				if len(o.Images) > 0 && o.Images[0].Filename != "" {
					img := o.Images[0]
					q := url.Values{}
					q.Set("filename", img.Filename)
					if img.Subfolder != "" {
						q.Set("subfolder", img.Subfolder)
					}
					if img.Type != "" {
						q.Set("type", img.Type)
					}
					sendJSON(w, http.StatusOK, map[string]any{
						"imageUrl": "/api/video/file?" + q.Encode(),
						"model":    "Wan 2.2 5B (ComfyUI local)",
					})
					return
				}
			}
		}
	}
}
