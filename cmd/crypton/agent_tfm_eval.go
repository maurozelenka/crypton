package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type tfmEvalFixture struct {
	ID              string
	Language        string
	RelPath         string
	Content         string
	ExpectedRuleID  string // non-empty when Ground Truth is True Positive
	ExpectedCWE     string
	ExpectedOWASP   string
	IsFalsePositive bool // true when Ground Truth is Benign / Intentional FP
	Description     string
}

type tfmEvalCaseResult struct {
	ID          string `json:"id"`
	Language    string `json:"language"`
	File        string `json:"file"`
	GroundTruth string `json:"groundTruth"` // "TP" | "FP_BENIGN"
	Outcome     string `json:"outcome"`     // "TP" | "TN" | "FP" | "FN"
	ExpectedID  string `json:"expectedRuleId,omitempty"`
	MatchedIDs  string `json:"matchedRuleIds,omitempty"`
	CWE         string `json:"cwe,omitempty"`
	OWASP       string `json:"owasp,omitempty"`
	DurationUs  int64  `json:"durationUs"`
	Note        string `json:"note"`
}

type tfmCategoryMetric struct {
	Category string `json:"category"`
	Total    int    `json:"total"`
	Detected int    `json:"detected"`
}

type tfmEvalReport struct {
	Schema         string              `json:"schema"`
	GeneratedAt    string              `json:"generatedAt"`
	ToolVersion    string              `json:"toolVersion"`
	TotalCases     int                 `json:"totalCases"`
	TP             int                 `json:"tp"`
	TN             int                 `json:"tn"`
	FP             int                 `json:"fp"`
	FN             int                 `json:"fn"`
	Precision      float64             `json:"precision"`
	Recall         float64             `json:"recall"`
	F1Score        float64             `json:"f1Score"`
	LatencyP50Ms   float64             `json:"latencyP50Ms"`
	LatencyP95Ms   float64             `json:"latencyP95Ms"`
	TotalMs        int64               `json:"totalMs"`
	OWASPCoverage  []tfmCategoryMetric `json:"owaspCoverage"`
	CWECoverage    []tfmCategoryMetric `json:"cweCoverage"`
	Cases          []tfmEvalCaseResult `json:"cases"`
}

var builtinTFMEvalCorpus = []tfmEvalFixture{
	// --- TRUE POSITIVES (Multi-language: Go, JS/TS, Python, Docker, CI/CD) ---
	{
		ID:             "TFM-TP-01",
		Language:       "JavaScript",
		RelPath:        "web/calc.js",
		Content:        "export function calc(req) {\n  const expr = req.query.expr;\n  return eval(expr);\n}\n",
		ExpectedRuleID: "INJ-JS-EVAL",
		ExpectedCWE:    "CWE-94",
		ExpectedOWASP:  "A03:2021",
		Description:    "Dynamic code execution from user query parameter",
	},
	{
		ID:             "TFM-TP-02",
		Language:       "TypeScript",
		RelPath:        "web/render.tsx",
		Content:        "export function Profile({ bio }: { bio: string }) {\n  return <div dangerouslySetInnerHTML={{ __html: bio }} />;\n}\n",
		ExpectedRuleID: "INJ-DOM-XSS",
		ExpectedCWE:    "CWE-79",
		ExpectedOWASP:  "A03:2021",
		Description:    "Unsanitized dangerouslySetInnerHTML sink",
	},
	{
		ID:             "TFM-TP-03",
		Language:       "Python",
		RelPath:        "py/worker.py",
		Content:        "import subprocess\ndef run_job(req):\n    cmd = req.args.get('cmd')\n    return subprocess.Popen(cmd, shell=True)\n",
		ExpectedRuleID: "INJ-PY-SHELL",
		ExpectedCWE:    "CWE-78",
		ExpectedOWASP:  "A03:2021",
		Description:    "OS command injection via subprocess shell=True",
	},
	{
		ID:             "TFM-TP-04",
		Language:       "Python",
		RelPath:        "py/loader.py",
		Content:        "import pickle\ndef load_session(blob):\n    return pickle.loads(blob)\n",
		ExpectedRuleID: "INJ-PY-DESER",
		ExpectedCWE:    "CWE-502",
		ExpectedOWASP:  "A08:2021",
		Description:    "Unsafe pickle deserialization",
	},
	{
		ID:             "TFM-TP-05",
		Language:       "Go",
		RelPath:        "go/db.go",
		Content:        "package db\nimport \"fmt\"\nfunc FindUser(name string) string {\n\treturn fmt.Sprintf(\"SELECT * FROM users WHERE name = '%s'\", name)\n}\n",
		ExpectedRuleID: "INJ-SQL-FMT",
		ExpectedCWE:    "CWE-89",
		ExpectedOWASP:  "A03:2021",
		Description:    "SQL query constructed with fmt.Sprintf",
	},
	{
		ID:             "TFM-TP-06",
		Language:       "Go",
		RelPath:        "go/tls_client.go",
		Content:        "package netx\nimport \"crypto/tls\"\nvar cfg = &tls.Config{InsecureSkipVerify: true}\n",
		ExpectedRuleID: "CRY-TLS-SKIP",
		ExpectedCWE:    "CWE-295",
		ExpectedOWASP:  "A02:2021",
		Description:    "TLS certificate validation disabled",
	},
	{
		ID:             "TFM-TP-07",
		Language:       "Go",
		RelPath:        "go/creds.go",
		Content:        "package cfg\nconst awsAccessKey = \"AKIA7654321098765432\"\n",
		ExpectedRuleID: "SEC-AWS-KEY",
		ExpectedCWE:    "CWE-798",
		ExpectedOWASP:  "A07:2021",
		Description:    "Hardcoded live-format AWS access key",
	},
	{
		ID:             "TFM-TP-08",
		Language:       "Go",
		RelPath:        "go/cors.go",
		Content:        "package api\nfunc addHeader(h map[string]string) {\n\th[\"Access-Control-Allow-Origin\"] = \"*\"\n}\n",
		ExpectedRuleID: "NET-CORS-STAR",
		ExpectedCWE:    "CWE-942",
		ExpectedOWASP:  "A05:2021",
		Description:    "Permissive wildcard CORS header",
	},
	{
		ID:             "TFM-TP-09",
		Language:       "Docker",
		RelPath:        "docker/Dockerfile",
		Content:        "FROM node:22-alpine\nUSER root\nCMD [\"node\", \"index.js\"]\n",
		ExpectedRuleID: "INF-DOCKER-ROOT",
		ExpectedCWE:    "CWE-250",
		ExpectedOWASP:  "A05:2021",
		Description:    "Container explicitly configured as root user",
	},
	{
		ID:             "TFM-TP-10",
		Language:       "CI/CD",
		RelPath:        ".github/workflows/ci.yml",
		Content:        "on: pull_request_target\npermissions: write-all\njobs:\n  build:\n    runs-on: ubuntu-latest\n",
		ExpectedRuleID: "INF-GHA-PERMS",
		ExpectedCWE:    "CWE-269",
		ExpectedOWASP:  "A05:2021",
		Description:    "Overprivileged GitHub Actions workflow",
	},
	// --- INTENTIONAL FALSE POSITIVES / BENIGN CONTROLS ---
	{
		ID:              "TFM-FP-01",
		Language:        "Go",
		RelPath:         "go/placeholder.go",
		Content:         "package cfg\nconst exampleKey = \"AKIAEXAMPLE000000000\"\n",
		IsFalsePositive: true,
		Description:     "Obvious example placeholder AWS key must not trigger FP",
	},
	{
		ID:              "TFM-FP-02",
		Language:        "Python",
		RelPath:         "py/safe_yaml.py",
		Content:         "import yaml\ndef parse_cfg(txt):\n    return yaml.load(txt, Loader=yaml.SafeLoader)\n",
		IsFalsePositive: true,
		Description:     "yaml.load with explicit SafeLoader is safe",
	},
	{
		ID:              "TFM-FP-03",
		Language:        "JavaScript",
		RelPath:         "web/suppressed.js",
		Content:         "// crypton-ignore: INJ-DOM-XSS sanitized with DOMPurify\nexport function setSafe(el, html) {\n  el.innerHTML = DOMPurify.sanitize(html);\n}\n",
		IsFalsePositive: true,
		Description:     "Sanitized DOM write with audited inline suppression",
	},
	{
		ID:              "TFM-FP-04",
		Language:        "JavaScript",
		RelPath:         "web/comment_only.js",
		Content:         "// Do not use eval(input) here; use JSON.parse instead.\nexport const ok = JSON.parse('{\"a\":1}');\n",
		IsFalsePositive: true,
		Description:     "Mention of eval() inside a documentation comment",
	},
	{
		ID:              "TFM-FP-05",
		Language:        "Go",
		RelPath:         "go/safe_sql.go",
		Content:         "package db\nfunc QuerySafe(id int) string {\n\treturn \"SELECT id, name FROM users WHERE id = $1\"\n}\n",
		IsFalsePositive: true,
		Description:     "Parameterized SQL query without string formatting",
	},
	{
		ID:              "TFM-FP-06",
		Language:        "Docker",
		RelPath:         "docker/Dockerfile.hardened",
		Content:         "FROM gcr.io/distroless/static-debian12:nonroot\nUSER 65532:65532\nENTRYPOINT [\"/app\"]\n",
		IsFalsePositive: true,
		Description:     "Hardened pinned non-root distroless container",
	},
}

func percentileFloat64(sorted []float64, pct float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * pct)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// runTFMAcademicEval runs a 100% reproducible, ephemeral, zero-risk evaluation suite
// combining Crypton's static scanner AND Wave 59 contextual triage verifier over a
// multi-language ground-truth corpus to compute academic Precision, Recall, F1, and latency.
func runTFMAcademicEval(ctx context.Context) (tfmEvalReport, error) {
	allStart := time.Now()
	baseTmp, err := os.MkdirTemp("", "crypton-tfm-eval-*")
	if err != nil {
		return tfmEvalReport{}, err
	}
	defer os.RemoveAll(baseTmp)

	rep := tfmEvalReport{
		Schema:      "crypton.tfm-eval.v1",
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		ToolVersion: appVersion,
		TotalCases:  len(builtinTFMEvalCorpus),
	}

	owaspTot := map[string]int{}
	owaspDet := map[string]int{}
	cweTot := map[string]int{}
	cweDet := map[string]int{}
	var latenciesMs []float64

	for _, fx := range builtinTFMEvalCorpus {
		caseDir := filepath.Join(baseTmp, fx.ID)
		targetAbs := filepath.Join(caseDir, filepath.FromSlash(fx.RelPath))
		if err := os.MkdirAll(filepath.Dir(targetAbs), 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(targetAbs, []byte(fx.Content), 0o600); err != nil {
			continue
		}

		t0 := time.Now()
		scanRep, _ := runSecurityScan(ctx, caseDir, "all", "", 30)
		triaged := triageSecurityHits(caseDir, scanRep.Hits)
		durUs := time.Since(t0).Microseconds()
		latenciesMs = append(latenciesMs, float64(durUs)/1000.0)

		// Actionable alerts = unsuppressed hits with confidence >= medium (score >= 45).
		var activeIDs []string
		expectedMatched := false
		for _, h := range triaged.Hits {
			if h.Suppressed || h.ConfidenceScore < 45 {
				continue
			}
			activeIDs = append(activeIDs, h.RuleID)
			if fx.ExpectedRuleID != "" && h.RuleID == fx.ExpectedRuleID {
				expectedMatched = true
			}
		}

		gt := "TP"
		outcome := ""
		if fx.IsFalsePositive {
			gt = "FP_BENIGN"
			if len(activeIDs) == 0 {
				outcome = "TN"
				rep.TN++
			} else {
				outcome = "FP"
				rep.FP++
			}
		} else {
			if fx.ExpectedOWASP != "" {
				owaspTot[fx.ExpectedOWASP]++
			}
			if fx.ExpectedCWE != "" {
				cweTot[fx.ExpectedCWE]++
			}
			if expectedMatched {
				outcome = "TP"
				rep.TP++
				if fx.ExpectedOWASP != "" {
					owaspDet[fx.ExpectedOWASP]++
				}
				if fx.ExpectedCWE != "" {
					cweDet[fx.ExpectedCWE]++
				}
			} else {
				outcome = "FN"
				rep.FN++
			}
		}

		rep.Cases = append(rep.Cases, tfmEvalCaseResult{
			ID:          fx.ID,
			Language:    fx.Language,
			File:        fx.RelPath,
			GroundTruth: gt,
			Outcome:     outcome,
			ExpectedID:  fx.ExpectedRuleID,
			MatchedIDs:  strings.Join(activeIDs, ","),
			CWE:         fx.ExpectedCWE,
			OWASP:       fx.ExpectedOWASP,
			DurationUs:  durUs,
			Note:        fx.Description,
		})
	}

	if rep.TP+rep.FP > 0 {
		rep.Precision = float64(rep.TP) / float64(rep.TP+rep.FP)
	}
	if rep.TP+rep.FN > 0 {
		rep.Recall = float64(rep.TP) / float64(rep.TP+rep.FN)
	}
	if rep.Precision+rep.Recall > 0 {
		rep.F1Score = (2 * rep.Precision * rep.Recall) / (rep.Precision + rep.Recall)
	}
	sort.Float64s(latenciesMs)
	rep.LatencyP50Ms = percentileFloat64(latenciesMs, 0.50)
	rep.LatencyP95Ms = percentileFloat64(latenciesMs, 0.95)
	rep.TotalMs = time.Since(allStart).Milliseconds()

	buildMetrics := func(tot, det map[string]int) []tfmCategoryMetric {
		keys := make([]string, 0, len(tot))
		for k := range tot {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]tfmCategoryMetric, 0, len(keys))
		for _, k := range keys {
			out = append(out, tfmCategoryMetric{Category: k, Total: tot[k], Detected: det[k]})
		}
		return out
	}
	rep.OWASPCoverage = buildMetrics(owaspTot, owaspDet)
	rep.CWECoverage = buildMetrics(cweTot, cweDet)
	return rep, nil
}

func renderTFMEvalMarkdown(rep tfmEvalReport) string {
	var sb strings.Builder
	sb.WriteString("# Crypton TFM Reproducible Evaluation Report\n\n")
	fmt.Fprintf(&sb, "- **Generated:** %s | **Version:** %s | **Cases:** %d\n", rep.GeneratedAt, rep.ToolVersion, rep.TotalCases)
	fmt.Fprintf(&sb, "- **Confusion Matrix:** TP=%d, TN=%d, FP=%d, FN=%d\n", rep.TP, rep.TN, rep.FP, rep.FN)
	fmt.Fprintf(&sb, "- **Precision:** %.2f%% | **Recall:** %.2f%% | **F1-Score:** %.2f%%\n", rep.Precision*100, rep.Recall*100, rep.F1Score*100)
	fmt.Fprintf(&sb, "- **Latency:** p50=%.2fms | p95=%.2fms | total=%dms\n\n", rep.LatencyP50Ms, rep.LatencyP95Ms, rep.TotalMs)
	sb.WriteString("| Case | Language | Ground Truth | Expected | Matched | Outcome | Latency (ms) |\n")
	sb.WriteString("|---|---|---|---|---|---|---|\n")
	for _, c := range rep.Cases {
		fmt.Fprintf(&sb, "| %s | %s | %s | `%s` | `%s` | **%s** | %.2f |\n",
			c.ID, c.Language, c.GroundTruth, c.ExpectedID, c.MatchedIDs, c.Outcome, float64(c.DurationUs)/1000.0)
	}
	return sb.String()
}

func renderTFMEvalCSV(rep tfmEvalReport) string {
	var sb strings.Builder
	w := csv.NewWriter(&sb)
	_ = w.Write([]string{"id", "language", "file", "ground_truth", "expected_rule", "matched_rules", "outcome", "cwe", "owasp", "duration_ms"})
	for _, c := range rep.Cases {
		_ = w.Write([]string{
			c.ID, c.Language, c.File, c.GroundTruth, c.ExpectedID, c.MatchedIDs,
			c.Outcome, c.CWE, c.OWASP, fmt.Sprintf("%.3f", float64(c.DurationUs)/1000.0),
		})
	}
	w.Flush()
	return sb.String()
}

func escapeLaTeX(s string) string {
	r := strings.NewReplacer("_", `\_`, "%", `\%`, "&", `\&`, "#", `\#`)
	return r.Replace(s)
}

func renderTFMEvalLaTeX(rep tfmEvalReport) string {
	var sb strings.Builder
	sb.WriteString("% Ready-to-paste LaTeX evaluation table generated by Crypton\n")
	sb.WriteString("\\begin{table}[htbp]\n\\centering\n")
	sb.WriteString("\\caption{Evaluaci\\'on cuantitativa reproducible de Crypton sobre corpus sint\\'etico multi-lenguaje}\n")
	sb.WriteString("\\label{tab:crypton-tfm-eval}\n")
	sb.WriteString("\\begin{tabular}{llcccc}\n\\hline\n")
	sb.WriteString("\\textbf{Caso} & \\textbf{Lenguaje} & \\textbf{Tipo} & \\textbf{CWE} & \\textbf{Resultado} & \\textbf{Latencia (ms)} \\\\\n\\hline\n")
	for _, c := range rep.Cases {
		cwe := c.CWE
		if cwe == "" {
			cwe = "-"
		}
		fmt.Fprintf(&sb, "%s & %s & %s & %s & %s & %.2f \\\\\n",
			escapeLaTeX(c.ID), escapeLaTeX(c.Language), escapeLaTeX(c.GroundTruth),
			escapeLaTeX(cwe), escapeLaTeX(c.Outcome), float64(c.DurationUs)/1000.0)
	}
	sb.WriteString("\\hline\n")
	fmt.Fprintf(&sb, "\\multicolumn{6}{l}{\\textbf{Resumen:} TP=%d, TN=%d, FP=%d, FN=%d $\\mid$ Precision=%.1f\\%%, Recall=%.1f\\%%, F1=%.1f\\%% $\\mid$ p50=%.2fms, p95=%.2fms} \\\\\n",
		rep.TP, rep.TN, rep.FP, rep.FN, rep.Precision*100, rep.Recall*100, rep.F1Score*100, rep.LatencyP50Ms, rep.LatencyP95Ms)
	sb.WriteString("\\hline\n\\end{tabular}\n\\end{table}\n")
	return sb.String()
}

func (s *Server) handleAgentTFMEval(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		sendJSON(w, http.StatusForbidden, map[string]string{"error": "Local requests only"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	rep, err := runTFMAcademicEval(ctx)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	download := r.URL.Query().Get("download") == "1"
	switch format {
	case "md", "markdown":
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		if download {
			w.Header().Set("Content-Disposition", `attachment; filename="crypton-tfm-eval.md"`)
		}
		_, _ = w.Write([]byte(renderTFMEvalMarkdown(rep)))
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		if download {
			w.Header().Set("Content-Disposition", `attachment; filename="crypton-tfm-eval.csv"`)
		}
		_, _ = w.Write([]byte(renderTFMEvalCSV(rep)))
	case "latex", "tex":
		w.Header().Set("Content-Type", "application/x-tex; charset=utf-8")
		if download {
			w.Header().Set("Content-Disposition", `attachment; filename="crypton-tfm-eval.tex"`)
		}
		_, _ = w.Write([]byte(renderTFMEvalLaTeX(rep)))
	default:
		if download {
			w.Header().Set("Content-Disposition", `attachment; filename="crypton-tfm-eval.json"`)
		}
		sendJSON(w, http.StatusOK, rep)
	}
}
