package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

var (
	pdfStreamRe  = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	pdfLitStrRe  = regexp.MustCompile(`\((?:\\.|[^\\()])*\)`)
	pdfTextBlkRe = regexp.MustCompile(`(?s)BT\b(.*?)\bET`)
)

func unescapePDFString(s string) string {
	if len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		s = s[1 : len(s)-1]
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '(', ')', '\\':
				b.WriteByte(s[i])
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		if s[i] >= 32 || s[i] == '\n' || s[i] == '\t' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func extractTextFromPDFStream(raw []byte) string {
	var data []byte
	if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
		if dec, err := io.ReadAll(io.LimitReader(zr, 4*1024*1024)); err == nil && len(dec) > 0 {
			data = dec
		}
		zr.Close()
	}
	if len(data) == 0 {
		data = raw
	}
	blocks := pdfTextBlkRe.FindAll(data, -1)
	if len(blocks) == 0 {
		return ""
	}
	var out strings.Builder
	for _, blk := range blocks {
		strs := pdfLitStrRe.FindAllString(string(blk), -1)
		for _, lit := range strs {
			part := unescapePDFString(lit)
			if strings.TrimSpace(part) != "" {
				out.WriteString(part)
				out.WriteByte(' ')
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func extractPDFText(pdfBytes []byte) string {
	matches := pdfStreamRe.FindAllSubmatch(pdfBytes, -1)
	var b strings.Builder
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		chunk := extractTextFromPDFStream(m[1])
		if strings.TrimSpace(chunk) != "" {
			b.WriteString(chunk)
			b.WriteByte('\n')
		}
		if b.Len() > 60000 {
			break
		}
	}
	// Clean non-printable artifacts
	cleaned := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, b.String())
	cleaned = strings.TrimSpace(cleaned)
	if len(cleaned) > 48000 {
		cleaned = cleaned[:48000] + "\n... [PDF truncated]"
	}
	return cleaned
}

func (s *Server) handleExtractPDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var body struct {
		Base64 string `json:"base64"`
		Name   string `json:"name"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.Base64) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing PDF data"})
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(body.Base64))
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid base64 PDF"})
		return
	}
	text := extractPDFText(raw)
	if text == "" {
		text = "[Could not extract selectable text from this PDF; it may be a scanned image PDF.]"
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"text": text,
		"name": body.Name,
	})
}

func (s *Server) handleImportModel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	picked, err := pickGGUFFileOS(r.Context())
	if err != nil || strings.TrimSpace(picked) == "" {
		sendJSON(w, http.StatusOK, map[string]any{"cancelled": true})
		return
	}
	name, err := s.engine.ImportLocalGGUF(picked)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"name": name,
		"path": picked,
	})
}
