package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func needsApproval(name string) bool {
	return name == "edit_file" || name == "write_file" || name == "multi_edit" || name == "patch_files" || name == "run_command"
}

func toolsForProject(hasProject, plan bool) ([]map[string]any, map[string]bool) {
	tools := append([]map[string]any{}, cryptonAgentTools...)
	if hasProject {
		for _, t := range workspaceAgentTools {
			name := t["function"].(map[string]any)["name"].(string)
			if !plan || !needsApproval(name) {
				tools = append(tools, t)
			}
		}
	}
	allowed := make(map[string]bool, len(tools))
	for _, t := range tools {
		allowed[t["function"].(map[string]any)["name"].(string)] = true
	}
	return tools, allowed
}

type agentRun struct {
	index          projectIndex
	indexCache     *indexCache
	mcp            string
	external       map[string]string
	edits          *editHistory
	turnRollbacks  *turnRollbackStore
	ledger         *turnLedger
	fileTracker    *turnFileTracker
	subagents      *subagentDispatcher
	policy         EngagementPolicy
	root           string
	allowed        map[string]bool
	approvalMode   *string
	autoCheckpoint bool
	turnID         string
	stepIndex      int
	maxSteps       int
	checkpointed   *bool
	emitMu         *sync.Mutex
	writer         http.ResponseWriter
	flusher        http.Flusher
}

func (a agentRun) currentApprovalMode() string {
	if a.approvalMode == nil {
		return "ask"
	}
	if a.emitMu != nil {
		a.emitMu.Lock()
		defer a.emitMu.Unlock()
	}
	return *a.approvalMode
}

func (a agentRun) upgradeApprovalMode(level string) {
	if a.approvalMode == nil || level == "" {
		return
	}
	if a.emitMu != nil {
		a.emitMu.Lock()
		defer a.emitMu.Unlock()
	}
	if level == "all" {
		*a.approvalMode = "full"
	} else if level == "edits" && *a.approvalMode != "full" {
		*a.approvalMode = "auto_edits"
	}
}

func (a agentRun) emit(event map[string]any) {
	if a.turnID != "" {
		defaultRunRegistry.recordEvent(a.turnID, event)
		defaultTurnEventLog.append(a.turnID, event)
	}
	if a.emitMu != nil {
		a.emitMu.Lock()
		defer a.emitMu.Unlock()
	}
	emitSSE(a.writer, a.flusher, event)
}

func (a agentRun) call(ctx context.Context, tc ollamaToolReq) agentMessage {
	stepStart := time.Now()
	name, args := tc.Function.Name, tc.Function.Arguments
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return agentMessage{Role: "tool", ToolCallID: tc.ID, Content: "Unable to create request ID"}
	}
	id := fmt.Sprintf("%x", nonce)
	target, _ := args["path"].(string)
	if name == "run_command" {
		target, _ = args["command"].(string)
	} else if name == "read_tool_output" {
		target, _ = args["id"].(string)
	} else if name == "glob_files" {
		target, _ = args["pattern"].(string)
	} else if name == "spawn_subagent" {
		role, _ := args["role"].(string)
		target = strings.TrimSpace(role)
	} else if name == "load_skill" {
		skillName, _ := args["name"].(string)
		target = strings.TrimSpace(skillName)
	} else if name == "open_web" {
		rawURL, _ := args["url"].(string)
		target = strings.TrimSpace(rawURL)
	} else if name == "list_findings" {
		st, _ := args["status"].(string)
		st = strings.TrimSpace(st)
		if st == "" {
			st = "all"
		}
		target = st
	} else if name == "security_scan" {
		sc, _ := args["scope"].(string)
		sc = strings.TrimSpace(sc)
		if sc == "" {
			sc = "all"
		}
		target = sc
	} else if name == "inspect_dependencies" {
		pkg, _ := args["check_package"].(string)
		pkg = strings.TrimSpace(pkg)
		if pkg == "" {
			pkg = "sbom"
		}
		target = pkg
	} else if name == "inspect_http_posture" {
		rawURL, _ := args["url"].(string)
		target = strings.TrimSpace(rawURL)
	} else if name == "triage_logs" {
		p, _ := args["path"].(string)
		if strings.TrimSpace(p) != "" {
			target = strings.TrimSpace(p)
		} else {
			target = "pasted-logs"
		}
	} else if name == "validate_detection_rule" {
		f, _ := args["format"].(string)
		target = strings.TrimSpace(f)
	} else if name == "map_attack_surface" {
		sub, _ := args["subdir"].(string)
		if strings.TrimSpace(sub) != "" {
			target = strings.TrimSpace(sub)
		} else {
			target = "workspace"
		}
	} else if name == "compliance_assess" {
		target = "ISO27001/ENS/NIS2/ASVS"
	} else if name == "scan_cves" {
		target = "OSV.dev batch"
	} else if name == "crypto_inspect" {
		m, _ := args["mode"].(string)
		if strings.TrimSpace(m) != "" {
			target = strings.TrimSpace(m)
		} else {
			target = "auto"
		}
	} else if name == "read_subtree" {
		sub, _ := args["subdir"].(string)
		if strings.TrimSpace(sub) != "" {
			target = strings.TrimSpace(sub)
		} else {
			target = "."
		}
	} else if name == "remember_fact" {
		k, _ := args["key"].(string)
		target = strings.TrimSpace(k)
	} else if name == "recall_memory" {
		q, _ := args["query"].(string)
		if strings.TrimSpace(q) != "" {
			target = strings.TrimSpace(q)
		} else {
			target = "all"
		}
	} else if name == "check_staged_secrets" {
		target = "git staged"
	} else if name == "audit_git_diff" {
		br, _ := args["base_ref"].(string)
		if strings.TrimSpace(br) != "" {
			target = strings.TrimSpace(br) + "...HEAD"
		} else {
			target = "working tree diff"
		}
	} else if name == "run_cyber_pipeline" {
		m, _ := args["mode"].(string)
		if strings.TrimSpace(m) != "" {
			target = strings.TrimSpace(m)
		} else {
			target = "full_audit"
		}
	} else if name == "analyze_impact" {
		if p, _ := args["path"].(string); strings.TrimSpace(p) != "" {
			target = strings.TrimSpace(p)
		} else {
			target = "multi-file"
		}
	} else if name == "manage_worktree" {
		act, _ := args["action"].(string)
		wtName, _ := args["name"].(string)
		target = strings.TrimSpace(act + " " + wtName)
	} else if name == "generate_ci_gate" {
		target = ".github/workflows/crypton-security-gate.yml"
	} else if name == "triage_findings" {
		sc, _ := args["scope"].(string)
		if strings.TrimSpace(sc) != "" {
			target = strings.TrimSpace(sc)
		} else {
			target = "all"
		}
	} else if name == "compare_audit_history" {
		b, _ := args["baseline_id"].(string)
		if strings.TrimSpace(b) != "" {
			target = strings.TrimSpace(b)
		} else {
			target = "latest vs previous"
		}
	} else if name == "verify_finding_fix" {
		fid, _ := args["finding_id"].(string)
		target = strings.TrimSpace(fid)
	} else if name == "import_security_report" {
		p, _ := args["path"].(string)
		target = strings.TrimSpace(p)
	} else if name == "audit_supply_chain" {
		target = "typosquat/scripts/lockfiles/licenses"
	} else if name == "scan_git_history" {
		target = "recent git commits"
	} else if name == "omni_search" {
		q, _ := args["query"].(string)
		target = strings.TrimSpace(q)
	}
	canUndo := false
	finish := func(text, summary string, failed, rejected bool, sources []WebSource) agentMessage {
		text = defaultSavedLogins.redactText(text)
		output := text
		spillID := ""
		spillNote := ""
		if name != "read_tool_output" && len(text) > toolOutputSpillThresholdSSE {
			if sid, totalBytes, totalLines, err := defaultToolOutputs.store(name, text); err == nil {
				spillID = sid
				spillNote = fmt.Sprintf(
					"\n[Full output (%d bytes, %d lines) saved as %s. Call read_tool_output(id=%q, query=\"...\") or read_tool_output(id=%q, offset=1, limit=120) to inspect omitted sections without re-running.]",
					totalBytes, totalLines, sid, sid, sid,
				)
			}
		}
		if len(output) > toolOutputSpillThresholdSSE {
			output = headTailTrim(output, 4000, 8500) + spillNote
		}
		if !failed && !rejected && a.root != "" && a.indexCache != nil &&
			(name == "write_file" || name == "edit_file" || name == "multi_edit" || name == "patch_files" || name == "run_command") {
			a.indexCache.invalidate(a.root)
		}
		ev := map[string]any{
			"agent_event": "tool_result",
			"canUndo":     canUndo,
			"id":          id,
			"tool":        name,
			"target":      target,
			"summary":     summary,
			"output":      output,
			"failed":      failed,
			"rejected":    rejected,
			"sources":     sources,
			"durationMs":  time.Since(stepStart).Milliseconds(),
		}
		if spillID != "" {
			ev["outputId"] = spillID
		}
		a.emit(ev)
		modelContent := text
		if len(modelContent) > toolOutputSpillThresholdModel {
			modelContent = headTailTrim(modelContent, 8000, 15500) + spillNote
		}
		return agentMessage{Role: "tool", ToolCallID: tc.ID, Content: modelContent}
	}
	start := func(label string) {
		ev := map[string]any{"agent_event": "tool_call", "id": id, "tool": name, "target": target, "args": label}
		if a.stepIndex > 0 {
			ev["stepIndex"] = a.stepIndex
			ev["maxSteps"] = a.maxSteps
		}
		a.emit(ev)
	}
	fail := func(err error) agentMessage {
		start(target)
		return finish("Error: "+err.Error(), "Blocked", true, false, nil)
	}
	if !a.allowed[name] {
		return fail(fmt.Errorf("%s is unavailable in this mode. Do not retry", name))
	}
	if a.policy.Enabled {
		if ok, reason := a.policy.evaluateTool(name, args); !ok {
			defaultPolicyAudit.record(auditLogEntry{
				TurnID:    a.turnID,
				Workspace: a.root,
				Tool:      name,
				Target:    target,
				Decision:  "blocked",
				Reason:    reason,
			})
			return fail(fmt.Errorf("policy guard blocked %s: %s", name, reason))
		}
		defaultPolicyAudit.record(auditLogEntry{
			TurnID:    a.turnID,
			Workspace: a.root,
			Tool:      name,
			Target:    target,
			Decision:  "allowed",
		})
	}
	if name == "update_plan" {
		steps, err := parsePlanSteps(args)
		if err != nil {
			return fail(err)
		}
		if a.ledger != nil {
			a.ledger.setPlan(steps)
		}
		a.emit(map[string]any{
			"agent_event": "plan_updated",
			"turnId":      a.turnID,
			"steps":       steps,
		})
		return finish(formatPlanDigest(steps), fmt.Sprintf("Plan (%d steps)", len(steps)), false, false, nil)
	}
	if name == "record_finding" {
		title, _ := args["title"].(string)
		sev, _ := args["severity"].(string)
		cwe, _ := args["cwe"].(string)
		owasp, _ := args["owasp"].(string)
		filePath, _ := args["file"].(string)
		lines, _ := args["lines"].(string)
		evidence, _ := args["evidence"].(string)
		remediation, _ := args["remediation"].(string)
		start(title)
		saved, err := defaultFindings.add(securityFinding{
			Workspace:   a.root,
			TurnID:      a.turnID,
			Title:       title,
			Severity:    sev,
			CWE:         cwe,
			OWASP:       owasp,
			File:        filePath,
			Lines:       lines,
			Evidence:    evidence,
			Remediation: remediation,
		})
		if err != nil {
			return fail(err)
		}
		a.emit(map[string]any{"agent_event": "finding_recorded", "finding": saved})
		return finish(fmt.Sprintf("Recorded finding %s (%s): %s", saved.ID, strings.ToUpper(saved.Severity), saved.Title), saved.ID, false, false, nil)
	}
	if name == "update_finding" {
		fid, _ := args["id"].(string)
		status, _ := args["status"].(string)
		note, _ := args["note"].(string)
		start(fid + " -> " + status)
		updated, err := defaultFindings.updateStatus(fid, status, note)
		if err != nil {
			return fail(err)
		}
		a.emit(map[string]any{"agent_event": "finding_updated", "finding": updated})
		return finish(fmt.Sprintf("Updated finding %s status to %s.", updated.ID, updated.Status), updated.ID+" "+updated.Status, false, false, nil)
	}
	if name == "list_findings" {
		statusFilter := strings.ToLower(strings.TrimSpace(fmt.Sprint(args["status"])))
		if args["status"] == nil || statusFilter == "" || statusFilter == "all" {
			statusFilter = ""
		}
		sevFilter := strings.ToLower(strings.TrimSpace(fmt.Sprint(args["severity"])))
		if args["severity"] == nil || sevFilter == "" || sevFilter == "all" {
			sevFilter = ""
		}
		start(target)
		all := defaultFindings.list(a.root)
		filtered := make([]securityFinding, 0, len(all))
		for _, f := range all {
			if statusFilter != "" && !strings.EqualFold(f.Status, statusFilter) {
				continue
			}
			if sevFilter != "" && !strings.EqualFold(f.Severity, sevFilter) {
				continue
			}
			filtered = append(filtered, f)
		}
		if len(filtered) == 0 {
			return finish("No recorded findings match the current filter.", "0 findings", false, false, nil)
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Recorded findings (%d):\n", len(filtered))
		for _, f := range filtered {
			loc := f.File
			if f.Lines != "" {
				loc += ":" + f.Lines
			}
			fmt.Fprintf(&sb, "- %s [%s | %s] %s", f.ID, strings.ToUpper(f.Severity), f.Status, f.Title)
			if f.CWE != "" || f.OWASP != "" {
				fmt.Fprintf(&sb, " (%s %s)", f.CWE, f.OWASP)
			}
			if loc != "" {
				fmt.Fprintf(&sb, " @ %s", loc)
			}
			sb.WriteByte('\n')
			if f.Evidence != "" {
				fmt.Fprintf(&sb, "  Evidence: %s\n", f.Evidence)
			}
			if f.Remediation != "" {
				fmt.Fprintf(&sb, "  Remediation: %s\n", f.Remediation)
			}
			if f.Note != "" {
				fmt.Fprintf(&sb, "  Note: %s\n", f.Note)
			}
		}
		return finish(strings.TrimRight(sb.String(), "\n"), fmt.Sprintf("%d finding(s)", len(filtered)), false, false, nil)
	}
	if name == "open_code" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		rel, _ := args["path"].(string)
		rel = filepath.ToSlash(strings.TrimSpace(rel))
		abs, err := safeWorkspacePath(a.root, rel)
		if err != nil {
			return fail(err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return fail(fmt.Errorf("file not found: %s", rel))
		}
		if info.IsDir() {
			return fail(fmt.Errorf("%s is a directory, not a file", rel))
		}
		line := anyToInt(args["line"])
		endLine := anyToInt(args["end_line"])
		if line < 0 {
			line = 0
		}
		if endLine < line {
			endLine = line
		}
		label := rel
		if line > 0 {
			label = fmt.Sprintf("%s:%d", rel, line)
		}
		start(label)
		a.emit(map[string]any{
			"agent_event": "ui_open",
			"kind":        "code",
			"path":        rel,
			"line":        line,
			"endLine":     endLine,
		})
		return finish(fmt.Sprintf("Opened %s in Crypton's side Code editor.", label), "Opened "+label, false, false, nil)
	}
	if name == "open_web" {
		rawURL, _ := args["url"].(string)
		rawURL = strings.TrimSpace(rawURL)
		title, _ := args["title"].(string)
		title = strings.TrimSpace(title)
		if !isValidHTTPURL(rawURL) {
			return fail(fmt.Errorf("open_web requires a valid http:// or https:// URL"))
		}
		start(rawURL)
		a.emit(map[string]any{
			"agent_event": "ui_open",
			"kind":        "web",
			"url":         rawURL,
			"title":       title,
		})
		return finish(fmt.Sprintf("Opened %s in Crypton's side Browser preview.", rawURL), "Opened preview", false, false, nil)
	}
	if name == "security_scan" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		scope, _ := args["scope"].(string)
		subdir, _ := args["subdir"].(string)
		autoRecord, _ := args["auto_record"].(bool)
		start(target)
		rep, err := runSecurityScan(ctx, a.root, scope, subdir, 100)
		if err != nil {
			return fail(err)
		}
		recorded := 0
		if autoRecord {
			recorded = importScanHitsAsFindings(a.root, rep.Hits, 25)
		}
		summary := fmt.Sprintf("%d hits (%d crit, %d high)", len(rep.Hits), rep.Counts["critical"], rep.Counts["high"])
		return finish(formatSecurityScanReportText(rep, recorded), summary, false, false, nil)
	}
	if name == "inspect_dependencies" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		checkPkg, _ := args["check_package"].(string)
		start(target)
		rep, err := buildWorkspaceSBOM(ctx, a.root)
		if err != nil {
			return fail(err)
		}
		summary := fmt.Sprintf("%d deps (%d flagged)", rep.Total, rep.RiskyCount)
		return finish(formatDependencyAuditText(ctx, rep, checkPkg), summary, false, false, nil)
	}
	if name == "triage_logs" {
		relPath, _ := args["path"].(string)
		rawText, _ := args["text"].(string)
		maxLines := anyToInt(args["max_lines"])
		start(target)
		var rep dfirTriageReport
		if strings.TrimSpace(relPath) != "" {
			if strings.TrimSpace(a.root) == "" {
				return fail(fmt.Errorf("no local project folder selected to read %s", relPath))
			}
			abs, err := safeWorkspacePath(a.root, relPath)
			if err != nil {
				return fail(err)
			}
			f, err := os.Open(abs)
			if err != nil {
				return fail(err)
			}
			rep = analyzeLogsReader(relPath, f, maxLines)
			f.Close()
		} else if strings.TrimSpace(rawText) != "" {
			rep = analyzeLogsReader("pasted-logs", strings.NewReader(rawText), maxLines)
		} else {
			return fail(fmt.Errorf("triage_logs requires either path or text"))
		}
		summary := fmt.Sprintf("%d lines · %d alert(s)", rep.LinesAnalyzed, len(rep.Alerts))
		return finish(formatDFIRTriageText(rep), summary, false, false, nil)
	}
	if name == "validate_detection_rule" {
		format, _ := args["format"].(string)
		ruleText, _ := args["rule_text"].(string)
		sampleLogs, _ := args["sample_logs"].(string)
		start(target)
		res := validateAndTestDetectionRule(format, ruleText, sampleLogs)
		sum := strings.ToUpper(res.Format) + " valid"
		if !res.Valid {
			sum = strings.ToUpper(res.Format) + " invalid"
		} else if res.SampleTested {
			sum = fmt.Sprintf("%s valid (%d matches)", strings.ToUpper(res.Format), len(res.MatchedLines))
		}
		return finish(formatRuleValidationText(res), sum, !res.Valid, false, nil)
	}
	if name == "inspect_http_posture" {
		rawURL, _ := args["url"].(string)
		start(target)
		rep, err := inspectHTTPPosture(ctx, rawURL)
		if err != nil {
			return fail(err)
		}
		summary := fmt.Sprintf("Grade %s (%d/100)", rep.Grade, rep.Score)
		return finish(formatHTTPPostureText(rep), summary, false, false, nil)
	}
	if name == "map_attack_surface" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		subdir, _ := args["subdir"].(string)
		start(target)
		rep, err := mapWorkspaceAttackSurface(ctx, a.root, subdir)
		if err != nil {
			return fail(err)
		}
		summary := fmt.Sprintf("%d routes (%d flagged)", rep.TotalRoutes, rep.FlaggedCount)
		return finish(formatAttackSurfaceText(rep), summary, false, false, nil)
	}
	if name == "compliance_assess" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		start(target)
		rep, err := runComplianceAssessment(ctx, a.root)
		if err != nil {
			return fail(err)
		}
		summary := fmt.Sprintf("Score %d%% (%d/%d pass)", rep.ScorePercent, rep.PassCount, len(rep.Controls))
		return finish(formatComplianceText(rep), summary, false, false, nil)
	}
	if name == "scan_cves" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		start(target)
		rep, err := scanWorkspaceCVEs(ctx, a.root, osvBatchEndpoint)
		if err != nil {
			return fail(err)
		}
		summary := fmt.Sprintf("%d CVE(s) in %d pkg(s)", rep.TotalMatches, rep.VulnPackages)
		return finish(formatCVEScanText(rep), summary, false, false, nil)
	}
	if name == "crypto_inspect" {
		mode, _ := args["mode"].(string)
		input, _ := args["input"].(string)
		start(target)
		out, sum, err := runCryptoInspect(mode, input)
		if err != nil {
			return fail(err)
		}
		return finish(out, sum, false, false, nil)
	}
	if name == "read_subtree" {
		subdir, _ := args["subdir"].(string)
		depth := anyToInt(args["max_depth"])
		start(target)
		out, sum, err := readSubtreeWithSymbols(ctx, a.root, subdir, depth, 10000)
		if err != nil {
			return fail(err)
		}
		return finish(out, sum, false, false, nil)
	}
	if name == "remember_fact" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		cat, _ := args["category"].(string)
		key, _ := args["key"].(string)
		val, _ := args["value"].(string)
		ev, _ := args["evidence"].(string)
		start(key)
		saved, err := upsertWorkspaceMemoryFact(a.root, memoryFact{
			Category: cat,
			Key:      key,
			Value:    val,
			Evidence: ev,
		})
		if err != nil {
			return fail(err)
		}
		return finish(fmt.Sprintf("Saved persistent workspace memory %s [%s] %s = %s", saved.ID, saved.Category, saved.Key, saved.Value), saved.ID, false, false, nil)
	}
	if name == "recall_memory" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		q, _ := args["query"].(string)
		cat, _ := args["category"].(string)
		start(target)
		out, sum := recallWorkspaceMemoryText(a.root, q, cat)
		return finish(out, sum, false, false, nil)
	}
	if name == "check_staged_secrets" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		start(target)
		rep, err := runStagedPreCommitGuard(ctx, a.root)
		if err != nil {
			return fail(err)
		}
		sum := "Safe to commit"
		if !rep.SafeToCommit {
			sum = fmt.Sprintf("Blocked: %d issue(s)", len(rep.Hits))
		}
		return finish(formatPreCommitGuardText(rep), sum, !rep.SafeToCommit, false, nil)
	}
	if name == "audit_git_diff" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		baseRef, _ := args["base_ref"].(string)
		stagedOnly, _ := args["staged_only"].(bool)
		start(target)
		rep, err := runGitDiffSecurityAudit(ctx, a.root, baseRef, stagedOnly)
		if err != nil {
			return fail(err)
		}
		sum := fmt.Sprintf("%s (%d hit(s), +%dL)", rep.Verdict, len(rep.Hits), rep.AddedLines)
		return finish(rep.PRReviewMarkdown, sum, rep.Verdict == "BLOCK", false, nil)
	}
	if name == "run_cyber_pipeline" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		mode, _ := args["mode"].(string)
		autoRec, _ := args["auto_record"].(bool)
		incCVE, _ := args["include_cves"].(bool)
		start(target)
		rep, err := runCyberAuditPipeline(ctx, a.root, mode, autoRec, incCVE)
		if err != nil {
			return fail(err)
		}
		sum := fmt.Sprintf("Grade %s (%d/100 · %dms)", rep.Grade, rep.RiskScore, rep.TotalMs)
		return finish(rep.ExecutiveBrief, sum, false, false, nil)
	}
	if name == "analyze_impact" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		var paths []string
		if p, _ := args["path"].(string); strings.TrimSpace(p) != "" {
			paths = append(paths, p)
		}
		if rawList, ok := args["paths"].([]any); ok {
			for _, item := range rawList {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					paths = append(paths, s)
				}
			}
		}
		depth := anyToInt(args["max_depth"])
		start(target)
		rep, err := analyzeWorkspaceImpact(ctx, a.root, paths, depth)
		if err != nil {
			return fail(err)
		}
		sum := fmt.Sprintf("%s (%d impacted, %d tests)", rep.BlastRadiusScore, len(rep.Impacted), len(rep.RecommendedTests))
		return finish(formatImpactAnalysisText(rep)+"\n\n```mermaid\n"+rep.MermaidGraph+"\n```", sum, false, false, nil)
	}
	if name == "manage_worktree" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		act := strings.ToLower(strings.TrimSpace(fmt.Sprint(args["action"])))
		wtName, _ := args["name"].(string)
		baseRef, _ := args["base_ref"].(string)
		force, _ := args["force"].(bool)
		if (act == "create" || act == "remove") && (!a.allowed["write_file"] || (a.policy.Enabled && a.policy.ReadOnly)) {
			return fail(fmt.Errorf("worktree %s is disabled in read-only mode", act))
		}
		start(target)
		switch act {
		case "list":
			entries, err := listGitWorktrees(ctx, a.root)
			if err != nil {
				return fail(err)
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "Git Worktrees (%d):\n", len(entries))
			for _, e := range entries {
				tag := "user"
				if e.IsPrimary {
					tag = "primary"
				} else if e.IsCrypton {
					tag = "crypton:" + e.Name
				}
				fmt.Fprintf(&sb, "- [%s] branch=%s head=%s path=%s\n", tag, e.Branch, e.Head, e.Path)
			}
			return finish(strings.TrimSpace(sb.String()), fmt.Sprintf("%d worktree(s)", len(entries)), false, false, nil)
		case "create":
			entry, err := createIsolatedWorktree(ctx, a.root, wtName, baseRef)
			if err != nil {
				return fail(err)
			}
			return finish(fmt.Sprintf("Created isolated Git worktree %q on branch %s at %s (HEAD %s)", entry.Name, entry.Branch, entry.Path, entry.Head), "Created "+entry.Name, false, false, nil)
		case "diff":
			st, patch, err := diffIsolatedWorktree(ctx, a.root, wtName)
			if err != nil {
				return fail(err)
			}
			if patch == "" {
				patch = "(clean worktree, no diff against HEAD)"
			}
			return finish("Status:\n"+st+"\n\nDiff:\n"+patch, "Diff "+wtName, false, false, nil)
		case "remove":
			if err := removeIsolatedWorktree(ctx, a.root, wtName, force); err != nil {
				return fail(err)
			}
			return finish(fmt.Sprintf("Removed isolated Git worktree %q cleanly.", wtName), "Removed "+wtName, false, false, nil)
		default:
			return fail(fmt.Errorf("unknown worktree action %q", act))
		}
	}
	if name == "generate_ci_gate" {
		start(target)
		yamlText, stacks := generateHardenedCISecurityGate(a.root)
		out := fmt.Sprintf("Generated least-privilege GitHub Actions security gate for stack [%s] (.github/workflows/crypton-security-gate.yml):\n\n```yaml\n%s```", strings.Join(stacks, ", "), yamlText)
		return finish(out, "CI gate ("+strings.Join(stacks, "/")+")", false, false, nil)
	}
	if name == "triage_findings" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		sc, _ := args["scope"].(string)
		start(target)
		scanRep, err := runSecurityScan(ctx, a.root, sc, "", 100)
		if err != nil {
			return fail(err)
		}
		tRep := triageSecurityHits(a.root, scanRep.Hits)
		sum := fmt.Sprintf("%d high / %d med / %d sup", tRep.HighConfidence, tRep.MediumConfidence, tRep.SuppressedCount)
		return finish(formatTriageReportText(tRep), sum, false, false, nil)
	}
	if name == "compare_audit_history" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		baseID, _ := args["baseline_id"].(string)
		start(target)
		hist := loadAuditHistory(a.root)
		delta := computeAuditHistoryDelta(hist, baseID)
		sum := fmt.Sprintf("%s (%+d pts, +%d/-%d)", strings.ToUpper(delta.Trend), delta.ScoreDelta, len(delta.NewFindings), len(delta.FixedFindings))
		return finish(formatAuditHistoryText(hist, delta), sum, false, false, nil)
	}
	if name == "verify_finding_fix" {
		fid, _ := args["finding_id"].(string)
		runTests, _ := args["run_tests"].(bool)
		if runTests && !a.allowed["run_command"] {
			runTests = false
		}
		start(target)
		res, err := verifyFindingFix(ctx, a.root, fid, runTests)
		if err != nil {
			return fail(err)
		}
		sum := "Still open"
		if res.Verified {
			sum = "Verified clear"
		}
		return finish(formatFindingVerificationText(res), sum, !res.Verified, false, nil)
	}
	if name == "import_security_report" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		rel, _ := args["path"].(string)
		fmtArg, _ := args["format"].(string)
		abs, err := safeWorkspacePath(a.root, rel)
		if err != nil {
			return fail(err)
		}
		info, serr := os.Stat(abs)
		if serr != nil {
			return fail(serr)
		}
		if info.Size() > maxIngestReportBytes {
			return fail(fmt.Errorf("report file exceeds 4 MiB safety limit"))
		}
		raw, rerr := os.ReadFile(abs)
		if rerr != nil {
			return fail(rerr)
		}
		start(target)
		rep, ierr := ingestExternalSecurityReport(a.root, fmtArg, raw)
		if ierr != nil {
			return fail(ierr)
		}
		out := fmt.Sprintf("Imported %d new finding(s) from %s (%s format; %d total parsed, %d duplicates skipped, %dms).",
			rep.Imported, rel, rep.Format, rep.TotalFound, rep.SkippedDup, rep.DurationMs)
		return finish(out, fmt.Sprintf("%d imported (%s)", rep.Imported, rep.Format), false, false, nil)
	}
	if name == "audit_supply_chain" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		start(target)
		rep, err := auditWorkspaceSupplyChain(ctx, a.root)
		if err != nil {
			return fail(err)
		}
		sum := fmt.Sprintf("%d pkg(s), %d alert(s)", rep.TotalPackages, rep.AlertCount)
		return finish(formatSupplyChainAuditText(rep), sum, false, false, nil)
	}
	if name == "scan_git_history" {
		if strings.TrimSpace(a.root) == "" {
			return fail(fmt.Errorf("no local project folder is currently selected"))
		}
		commits := anyToInt(args["commits"])
		start(target)
		rep, err := scanGitHistorySecrets(ctx, a.root, commits)
		if err != nil {
			return fail(err)
		}
		sum := fmt.Sprintf("%d hit(s) in %d commits", rep.TotalHits, rep.CommitsScanned)
		return finish(formatGitHistorySecretsText(rep), sum, rep.TotalHits > 0, false, nil)
	}
	if name == "omni_search" {
		q, _ := args["query"].(string)
		limit := anyToInt(args["limit"])
		start(target)
		rep := omniSearchWithCache(ctx, a.indexCache, a.root, q, limit)
		sum := fmt.Sprintf("%d hit(s) (%dms)", rep.TotalHits, rep.DurationMs)
		return finish(formatOmniSearchText(rep), sum, false, false, nil)
	}
	if name == "spawn_subagent" {
		role, _ := args["role"].(string)
		taskText, _ := args["task"].(string)
		start(role + ": " + taskText)
		txt, sum := a.subagents.run(ctx, role, taskText)
		return finish(txt, sum, strings.HasPrefix(txt, "Error:"), false, nil)
	}
	if name == "find_symbol" {
		q, _ := args["query"].(string)
		start(q)
		idx := a.index
		if a.indexCache != nil && a.root != "" {
			if refreshed, err := a.indexCache.scan(ctx, a.root, false); err == nil {
				idx = refreshed
			}
		}
		matches := idx.relevant(q, 30)
		if matches == "" {
			matches = "No matching declarations. Try search_files."
		}
		return finish(matches, "Index searched", false, false, nil)
	}
	external := a.external[name]
	if !needsApproval(name) && external == "" {
		encoded, _ := json.Marshal(args)
		start(string(encoded))
		text, summary, sources := executeAgentTool(ctx, a.root, name, args)
		failed := strings.HasPrefix(text, "Error:")
		if !failed && a.fileTracker != nil && a.root != "" {
			switch name {
			case "read_file", "file_outline":
				a.fileTracker.recordPath(a.root, target)
			case "read_files":
				if rawPaths, ok := args["paths"].([]any); ok {
					for _, item := range rawPaths {
						if p, ok := item.(string); ok {
							a.fileTracker.recordPath(a.root, p)
						}
					}
				}
			}
		}
		return finish(text, summary, failed, false, sources)
	}
	var proposal *fileProposal
	var bundle *patchBundle
	preview := target
	if external != "" {
		target = external + " @ " + a.mcp
		data, _ := json.MarshalIndent(args, "", "  ")
		preview = target + "\n" + string(data)
		if len(preview) > 65536 {
			return fail(fmt.Errorf("MCP arguments too large to review"))
		}
	} else if name == "patch_files" {
		var err error
		bundle, err = proposePatchFiles(a.root, args)
		if err != nil {
			return fail(err)
		}
		if a.fileTracker != nil {
			for _, p := range bundle.proposals {
				if err := a.fileTracker.checkBeforeMutate(p.absolute, p.path); err != nil {
					return fail(err)
				}
			}
		}
		target = bundle.pathsSummary()
		preview, err = bundle.preview()
		if err != nil {
			return fail(err)
		}
	} else if name != "run_command" {
		var err error
		proposal, err = proposeFile(a.root, name, args)
		if err != nil {
			return fail(err)
		}
		if proposal.exists && a.fileTracker != nil {
			if err := a.fileTracker.checkBeforeMutate(proposal.absolute, proposal.path); err != nil {
				return fail(err)
			}
		}
		preview, err = proposal.preview()
		if err != nil {
			return fail(err)
		}
	} else if strings.TrimSpace(target) == "" {
		return fail(fmt.Errorf("empty command"))
	}
	modeNow := a.currentApprovalMode()
	autoApproved := modeNow == "full" ||
		(modeNow == "auto_edits" && (name == "edit_file" || name == "write_file" || name == "multi_edit" || name == "patch_files"))
	if !autoApproved {
		ch := make(chan approvalDecision, 1)
		pendingApprovals.Store(id, ch)
		defer pendingApprovals.Delete(id)
		ev := map[string]any{
			"agent_event": "approval_request",
			"id":          id,
			"tool":        name,
			"target":      target,
			"workspace":   a.root,
			"args":        target,
			"preview":     preview,
		}
		if a.stepIndex > 0 {
			ev["stepIndex"] = a.stepIndex
			ev["maxSteps"] = a.maxSteps
		}
		a.emit(ev)
		timer := time.NewTimer(5 * time.Minute)
		defer timer.Stop()
		select {
		case decision := <-ch:
			if !decision.Approved {
				return finish("Rejected by user. Do not retry unless asked.", "Rejected", false, true, nil)
			}
			if decision.AutoApprove != "" && external == "" {
				a.upgradeApprovalMode(decision.AutoApprove)
			}
		case <-ctx.Done():
			return agentMessage{Role: "tool", ToolCallID: tc.ID, Content: "Cancelled"}
		case <-timer.C:
			return finish("Approval expired. Do not retry unless asked.", "Expired", false, true, nil)
		}
	}
	a.emit(map[string]any{"agent_event": "tool_approved", "id": id, "tool": name})
	if a.autoCheckpoint && external == "" && a.root != "" && a.checkpointed != nil && a.turnID != "" {
		a.emitMu.Lock()
		alreadyCP := *a.checkpointed
		if !alreadyCP {
			*a.checkpointed = true
		}
		a.emitMu.Unlock()
		if !alreadyCP {
			if cpID, cpErr := captureGitCheckpoint(ctx, a.root, a.turnID); cpErr == nil && cpID != "" {
				a.emit(map[string]any{"agent_event": "checkpoint", "id": cpID, "workspace": a.root})
			}
		}
	}
	if external != "" {
		text, err := callMCP(ctx, a.mcp, external, args)
		if err != nil {
			return finish(err.Error(), "MCP failed", true, false, nil)
		}
		return finish(text, "MCP completed", false, false, nil)
	}
	if bundle != nil {
		if err := bundle.commit(ctx); err != nil {
			return finish("Error: "+err.Error(), "Patch not applied", true, false, nil)
		}
		var syntaxErrors []string
		editedPaths := make([]string, 0, len(bundle.proposals))
		for _, p := range bundle.proposals {
			editedPaths = append(editedPaths, p.path)
			if a.fileTracker != nil {
				a.fileTracker.recordAbs(p.absolute)
			}
			if a.turnRollbacks != nil && a.turnID != "" {
				a.turnRollbacks.record(a.turnID, *p)
			}
			if a.ledger != nil {
				a.ledger.recordModifiedPath(p.path)
			}
			if errMsg := quickVerifyEditedContent(p.path, []byte(p.after)); errMsg != "" {
				syntaxErrors = append(syntaxErrors, errMsg)
			}
		}
		msg := fmt.Sprintf("Applied patch_files to %d file(s): %s.", len(bundle.proposals), bundle.pathsSummary())
		if secNote, secHits := scanEditedFilesSecurityHook(a.root, editedPaths); secNote != "" {
			msg += secNote
			a.emit(map[string]any{"agent_event": "security_hook_alert", "hits": secHits})
		}
		if len(syntaxErrors) > 0 {
			msg += "\n[Post-edit check FAILED: " + strings.Join(syntaxErrors, "; ") + ". Fix these syntax errors immediately.]"
			return finish(msg, "Patched (syntax error)", true, false, nil)
		}
		return finish(msg, fmt.Sprintf("Patched %d files", len(bundle.proposals)), false, false, nil)
	}
	if proposal != nil {
		if err := proposal.commit(ctx); err != nil {
			return finish("Error: "+err.Error(), "Not applied", true, false, nil)
		}
		if a.fileTracker != nil {
			a.fileTracker.recordAbs(proposal.absolute)
		}
		if a.turnRollbacks != nil && a.turnID != "" {
			a.turnRollbacks.record(a.turnID, *proposal)
		}
		if proposal.exists && a.edits != nil {
			a.edits.remember(id, *proposal)
			canUndo = true
		}
		msg := fmt.Sprintf("Applied %s to %s (%d bytes).", name, target, len(proposal.after))
		if secNote, secHits := scanEditedFilesSecurityHook(a.root, []string{target}); secNote != "" {
			msg += secNote
			a.emit(map[string]any{"agent_event": "security_hook_alert", "hits": secHits})
		}
		if syntaxErr := quickVerifyEditedContent(target, []byte(proposal.after)); syntaxErr != "" {
			msg += fmt.Sprintf("\n[Post-edit check FAILED: %s. Fix this syntax error immediately.]", syntaxErr)
			return finish(msg, "Applied (syntax error)", true, false, nil)
		}
		return finish(msg, "Applied", false, false, nil)
	}
	sbxCfg := loadWorkspaceSandboxConfig(a.root)
	var text, summary string
	if sbxCfg.Mode != "" && sbxCfg.Mode != "local" {
		text, summary = executeInSandbox(ctx, a.root, sbxCfg, target, func(chunk string) {
			a.emit(map[string]any{"agent_event": "tool_output", "id": id, "tool": name, "output": defaultSavedLogins.redactText(chunk)})
		})
	} else {
		text, summary = runLiveCommand(ctx, a.root, target, func(chunk string) {
			a.emit(map[string]any{"agent_event": "tool_output", "id": id, "tool": name, "output": defaultSavedLogins.redactText(chunk)})
		})
	}
	return finish(text, summary, summary != "Exit 0", false, nil)
}
