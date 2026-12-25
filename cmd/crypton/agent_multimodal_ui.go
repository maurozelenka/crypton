package main

import (
	"encoding/base64"
	"fmt"
	"strings"
)

const maxToolImageBytes = 2 << 20

// validateToolImageBase64 accepts raw base64 or data URLs for PNG/JPEG/WEBP up to 2 MiB.
func validateToolImageBase64(raw string) (cleanB64 string, mimeType string, err error) {
	s := strings.TrimSpace(raw)
	mimeType = "image/png"
	if strings.HasPrefix(s, "data:") {
		parts := strings.SplitN(s, ",", 2)
		if len(parts) != 2 {
			return "", "", fmt.Errorf("malformed data URL")
		}
		header := strings.ToLower(parts[0])
		switch {
		case strings.Contains(header, "image/jpeg"), strings.Contains(header, "image/jpg"):
			mimeType = "image/jpeg"
		case strings.Contains(header, "image/webp"):
			mimeType = "image/webp"
		case strings.Contains(header, "image/png"):
			mimeType = "image/png"
		default:
			return "", "", fmt.Errorf("unsupported image mime type")
		}
		s = strings.TrimSpace(parts[1])
	}
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", "", fmt.Errorf("invalid base64 image payload")
	}
	if len(decoded) == 0 || len(decoded) > maxToolImageBytes {
		return "", "", fmt.Errorf("image size out of range (max 2 MiB)")
	}
	return s, mimeType, nil
}

func validateRenderUIArgs(kind, title string, data any) error {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "table", "metrics", "checklist", "diff_summary", "bar_chart":
	default:
		return fmt.Errorf("unsupported widget kind %q (valid: table, metrics, checklist, diff_summary, bar_chart)", kind)
	}
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("render_ui requires a title")
	}
	if data == nil {
		return fmt.Errorf("render_ui requires data")
	}
	return nil
}

func renderUIToolDef() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "render_ui",
			"description": "Render a clean inline structured widget inside the chat message (table, metrics, checklist, diff_summary, or bar_chart).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind":  map[string]any{"type": "string", "enum": []string{"table", "metrics", "checklist", "diff_summary", "bar_chart"}},
					"title": map[string]string{"type": "string"},
					"data":  map[string]any{"type": "object", "description": "Structured payload matching the widget kind"},
				},
				"required": []string{"kind", "title", "data"},
			},
		},
	}
}
