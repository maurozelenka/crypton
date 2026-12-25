import { memo, useEffect, useMemo, useState } from "react";
import {
  Check,
  CheckCircle2,
  ChevronRight,
  Copy,
  FileCode,
  FilePen,
  FileSearch,
  FolderOpen,
  GitBranch,
  Globe,
  RotateCcw,
  Sparkles,
  Terminal,
  XCircle,
} from "lucide-react";
import type { AgentStep } from "@/chat/types";
import LatticeLoader from "@/components/LatticeLoader";
import { SmoothDisclosure, TextShimmer } from "@/components/ui/MotionPrimitives";

type Undo = (step: AgentStep) => Promise<void>;

const CMD_TOOLS = new Set(["run_command", "bash", "shell", "execute", "terminal_start", "terminal_send", "terminal_read"]);
const WRITE_TOOLS = new Set([
  "write_file",
  "write_to_file",
  "write",
  "edit_file",
  "edit",
  "multi_edit",
  "multiedit",
  "patch_files",
  "apply_patch",
  "replace_file_content",
  "multi_replace_file_content",
  "sed_file",
  "file_change",
]);
const READ_TOOLS = new Set([
  "read_file",
  "read_files",
  "view_file",
  "read",
  "list_files",
  "list_dir",
  "read_subtree",
  "open_code",
  "file_outline",
]);
const SEARCH_TOOLS = new Set([
  "search_files",
  "grep_search",
  "grep",
  "find_by_name",
  "find_symbol",
  "find_references",
  "explore_codebase",
  "glob_files",
  "glob",
  "search_web",
  "web_search",
  "websearch",
  "repo_map",
  "semantic_recall",
  "omni_search",
]);
const WEB_TOOLS = new Set([
  "web_search",
  "search_web",
  "websearch",
  "fetch_url",
  "webfetch",
  "read_url_content",
  "open_web",
  "open_browser_url",
  "browser_action",
  "inspect_http_posture",
  "scan_cves",
]);

function normTool(name: string): string {
  return (name || "").toLowerCase().trim();
}

function isCommandTool(name: string): boolean {
  const n = normTool(name);
  return CMD_TOOLS.has(n) || n.startsWith("terminal_");
}

function isFileWriteTool(name: string): boolean {
  return WRITE_TOOLS.has(normTool(name));
}

function isFileReadTool(name: string): boolean {
  return READ_TOOLS.has(normTool(name));
}

function toolIcon(name: string) {
  const n = normTool(name);
  if (isFileReadTool(n)) return FileCode;
  if (isFileWriteTool(n)) return FilePen;
  if (isCommandTool(n)) return Terminal;
  if (WEB_TOOLS.has(n)) return Globe;
  if (
    SEARCH_TOOLS.has(n) ||
    n === "security_scan" ||
    n === "inspect_dependencies" ||
    n === "map_attack_surface" ||
    n === "compliance_assess" ||
    n === "triage_logs" ||
    n === "validate_detection_rule" ||
    n === "crypto_inspect" ||
    n === "recall_memory" ||
    n === "remember_fact" ||
    n === "check_staged_secrets"
  ) {
    return FileSearch;
  }
  if (n.startsWith("git_") || n === "fetch_pr_comments") return GitBranch;
  return Sparkles;
}

function toolCategory(name: string): "cmd" | "write" | "read" | "search" | "other" {
  const n = normTool(name);
  if (isCommandTool(n)) return "cmd";
  if (isFileWriteTool(n)) return "write";
  if (isFileReadTool(n)) return "read";
  if (SEARCH_TOOLS.has(n)) return "search";
  return "other";
}

function toolVerb(name: string): string {
  const n = normTool(name);
  switch (n) {
    case "write_file":
    case "write_to_file":
    case "write":
      return "Wrote";
    case "edit_file":
    case "edit":
    case "multi_edit":
    case "multiedit":
    case "patch_files":
    case "apply_patch":
    case "replace_file_content":
    case "multi_replace_file_content":
    case "sed_file":
    case "file_change":
      return "Edited";
    case "read_file":
    case "read_files":
    case "view_file":
    case "read":
      return "Read";
    case "open_code":
      return "Opened code";
    case "open_web":
    case "open_browser_url":
      return "Opened web";
    case "list_files":
    case "list_dir":
      return "Listed";
    case "read_subtree":
      return "Mapped subtree";
    case "search_files":
    case "grep_search":
    case "grep":
    case "find_by_name":
    case "find_symbol":
    case "find_references":
    case "explore_codebase":
    case "glob_files":
    case "glob":
      return "Searched";
    case "repo_map":
      return "Repo map";
    case "preflight_verify":
      return "Preflight";
    case "lsp_diagnostics":
      return "LSP check";
    case "lsp_query":
      return "LSP query";
    case "semantic_recall":
      return "Recalled";
    case "browser_action":
      return "Browser";
    case "remember_fact":
      return "Saved memory";
    case "recall_memory":
      return "Recalled memory";
    case "load_skill":
      return "Loaded playbook";
    case "spawn_subagent":
      return "Delegated";
    case "run_command":
    case "bash":
    case "shell":
    case "execute":
      return "Ran";
    case "web_search":
    case "search_web":
    case "websearch":
      return "Searched web";
    case "webfetch":
    case "fetch_url":
    case "read_url_content":
      return "Fetched";
    default:
      return n.replaceAll("_", " ") || "tool";
  }
}

const TARGET_PRIORITY = [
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
];

const NESTED_ARG_KEYS = [
  "tool_info",
  "parameters",
  "arguments",
  "tool_input",
  "input",
  "args",
  "tool_args",
  "request",
  "payload",
  "metadata",
  "details",
];

function parseMaybeJsonObj(val: unknown): Record<string, unknown> | null {
  if (val && typeof val === "object" && !Array.isArray(val)) {
    return val as Record<string, unknown>;
  }
  if (typeof val === "string") {
    const trimmed = val.trim();
    if (trimmed.startsWith("{")) {
      try {
        const parsed = JSON.parse(trimmed) as unknown;
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
          return parsed as Record<string, unknown>;
        }
      } catch {
        return null;
      }
    }
  }
  return null;
}

function toLowerMap(obj: Record<string, unknown>): Record<string, unknown> {
  const lower: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(obj)) {
    lower[k.toLowerCase().trim()] = v;
  }
  return lower;
}

function resolveArgsObj(raw: Record<string, unknown> | null): Record<string, unknown> | null {
  if (!raw) return null;
  const lower = toLowerMap(raw);
  for (const k of ["tool_info", "parameters", "arguments", "tool_input", "input", "args", "tool_args"]) {
    const nested = parseMaybeJsonObj(lower[k]);
    if (nested && Object.keys(nested).length > 0) {
      return resolveArgsObj(nested) ?? nested;
    }
  }
  return raw;
}

function extractFromJsonObj(obj: Record<string, unknown>): string {
  const lower = toLowerMap(obj);
  for (const key of TARGET_PRIORITY) {
    const val = lower[key];
    if (typeof val === "string" && val.trim()) {
      return val.trim();
    }
  }
  for (const nested of NESTED_ARG_KEYS) {
    const sub = parseMaybeJsonObj(lower[nested]);
    if (sub) {
      const hit = extractFromJsonObj(sub);
      if (hit) return hit;
    }
  }
  return "";
}

function cleanStepTarget(step: AgentStep): string {
  const raw = (step.target || "").trim();
  if (raw && raw !== "null" && raw !== "undefined" && raw !== "{}" && raw !== "[]") {
    return raw;
  }
  const args = (step.args || "").trim();
  if (args && args !== "null" && args !== "undefined" && args !== "{}" && args !== "[]") {
    const parsed = parseMaybeJsonObj(args);
    if (parsed) {
      const extracted = extractFromJsonObj(parsed);
      if (extracted) return extracted;
      return "";
    }
    return args;
  }
  const sum = (step.summary || "").trim();
  if (sum && !/^(completed|done|ok|failed|running|updated)$/i.test(sum)) {
    return sum;
  }
  return "";
}

type DiffStats = { added: number; removed: number };

type StepMeta = {
  fullTarget: string;
  subtitle: string;
  cwd: string;
  lineRange: string;
  exitCode: number | null;
  diffText: string;
  diffStats: DiffStats | null;
};

const MAX_DIFF_PREVIEW_LINES = 120;

function countDiffFromPreview(preview: string): DiffStats | null {
  let added = 0;
  let removed = 0;
  for (const line of preview.split("\n")) {
    if (line.startsWith("+ ") || (line.startsWith("+") && !line.startsWith("+++"))) added++;
    else if (line.startsWith("- ") || (line.startsWith("-") && !line.startsWith("---"))) removed++;
  }
  if (added === 0 && removed === 0) return null;
  return { added, removed };
}

function buildSynthesizedDiff(
  pairs: Array<{ oldText?: string; newText?: string }>,
): { text: string; stats: DiffStats } | null {
  const lines: string[] = [];
  let added = 0;
  let removed = 0;
  for (let pIdx = 0; pIdx < pairs.length; pIdx++) {
    const { oldText, newText } = pairs[pIdx];
    if (pIdx > 0) lines.push("@@ next edit @@");
    if (typeof oldText === "string" && oldText.length > 0) {
      const oldLines = oldText.replace(/\r\n/g, "\n").split("\n");
      removed += oldLines.length;
      for (const l of oldLines) lines.push(`- ${l}`);
    }
    if (typeof newText === "string" && newText.length > 0) {
      const newLines = newText.replace(/\r\n/g, "\n").split("\n");
      added += newLines.length;
      for (const l of newLines) lines.push(`+ ${l}`);
    }
  }
  if (added === 0 && removed === 0) return null;
  const shown =
    lines.length > MAX_DIFF_PREVIEW_LINES
      ? `${lines.slice(0, MAX_DIFF_PREVIEW_LINES).join("\n")}\n@@ +${lines.length - MAX_DIFF_PREVIEW_LINES} more lines @@`
      : lines.join("\n");
  return { text: shown, stats: { added, removed } };
}

function parseExitCode(step: AgentStep): number | null {
  const sumMatch = (step.summary || "").match(/^Exit\s+(-?\d+)$/i);
  if (sumMatch) return Number(sumMatch[1]);
  const outMatch = (step.output || "").match(/Command exited with code\s+(-?\d+)/i);
  if (outMatch) return Number(outMatch[1]);
  return null;
}

function parseStepMeta(step: AgentStep): StepMeta {
  const fullTarget = cleanStepTarget(step);
  const rootObj = parseMaybeJsonObj(step.args);
  const argsObj = resolveArgsObj(rootObj);
  const lower = argsObj ? toLowerMap(argsObj) : {};
  const rootLower = rootObj ? toLowerMap(rootObj) : {};

  let subtitle = "";
  for (const key of ["toolsummary", "tool_summary", "description"]) {
    const v = lower[key] ?? rootLower[key];
    if (typeof v === "string" && v.trim() && v.trim() !== fullTarget) {
      subtitle = v.trim();
      break;
    }
  }

  let cwd = "";
  for (const key of ["cwd", "workdir", "working_directory"]) {
    const v = lower[key] ?? rootLower[key];
    if (typeof v === "string" && v.trim()) {
      cwd = v.trim();
      break;
    }
  }

  let lineRange = "";
  const startRaw = lower["startline"] ?? lower["start_line"];
  const endRaw = lower["endline"] ?? lower["end_line"];
  if (typeof startRaw === "number" && startRaw > 0) {
    lineRange = typeof endRaw === "number" && endRaw > startRaw ? `:${startRaw}-${endRaw}` : `:${startRaw}`;
  }

  let diffText = (step.preview || "").trim();
  let diffStats: DiffStats | null = diffText ? countDiffFromPreview(diffText) : null;

  if (!diffText && argsObj && isFileWriteTool(step.tool)) {
    const editsArr = lower["edits"];
    if (Array.isArray(editsArr) && editsArr.length > 0) {
      const pairs: Array<{ oldText?: string; newText?: string }> = [];
      for (const item of editsArr) {
        const em = parseMaybeJsonObj(item);
        if (!em) continue;
        const el = toLowerMap(em);
        pairs.push({
          oldText: typeof (el["target"] ?? el["target_content"] ?? el["old_string"] ?? el["old_str"] ?? el["targetcontent"]) === "string"
            ? String(el["target"] ?? el["target_content"] ?? el["old_string"] ?? el["old_str"] ?? el["targetcontent"])
            : undefined,
          newText: typeof (el["replacement"] ?? el["replacement_content"] ?? el["new_string"] ?? el["new_str"] ?? el["replacementcontent"]) === "string"
            ? String(el["replacement"] ?? el["replacement_content"] ?? el["new_string"] ?? el["new_str"] ?? el["replacementcontent"])
            : undefined,
        });
      }
      const synth = buildSynthesizedDiff(pairs);
      if (synth) {
        diffText = synth.text;
        diffStats = synth.stats;
      }
    } else {
      const oldVal = lower["target"] ?? lower["target_content"] ?? lower["old_string"] ?? lower["old_str"] ?? lower["targetcontent"];
      const newVal = lower["replacement"] ?? lower["replacement_content"] ?? lower["new_string"] ?? lower["new_str"] ?? lower["replacementcontent"];
      if (typeof oldVal === "string" || typeof newVal === "string") {
        const synth = buildSynthesizedDiff([
          {
            oldText: typeof oldVal === "string" ? oldVal : undefined,
            newText: typeof newVal === "string" ? newVal : undefined,
          },
        ]);
        if (synth) {
          diffText = synth.text;
          diffStats = synth.stats;
        }
      } else {
        const contentVal = lower["content"] ?? lower["codecontent"] ?? lower["code_content"];
        if (typeof contentVal === "string" && contentVal.length > 0) {
          const synth = buildSynthesizedDiff([{ newText: contentVal }]);
          if (synth) {
            diffText = synth.text;
            diffStats = synth.stats;
          }
        }
      }
    }
  }

  return {
    fullTarget,
    subtitle,
    cwd,
    lineRange,
    exitCode: isCommandTool(step.tool) ? parseExitCode(step) : null,
    diffText,
    diffStats,
  };
}

function splitPathParts(raw: string): { dir: string; base: string } {
  const clean = raw.replace(/[\\/]+$/, "");
  const sepIdx = Math.max(clean.lastIndexOf("/"), clean.lastIndexOf("\\"));
  if (sepIdx < 0) return { dir: "", base: clean };
  const dirPart = clean.slice(0, sepIdx + 1);
  const basePart = clean.slice(sepIdx + 1);
  if (dirPart.length <= 36) return { dir: dirPart, base: basePart };
  const segs = dirPart.split(/[\\/]/).filter(Boolean);
  if (segs.length >= 2) {
    return { dir: `…/${segs.slice(-2).join("/")}/`, base: basePart };
  }
  return { dir: `…${dirPart.slice(-32)}`, base: basePart };
}

function isAbsoluteOsPath(raw: string): boolean {
  return /^[a-zA-Z]:[\\/]/.test(raw) || raw.startsWith("/");
}

function Preview({ text, command }: { text: string; command: boolean }) {
  return (
    <pre className="my-1.5 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-md bg-[#070709]/90 p-2 font-mono text-[11px] leading-5 text-zinc-300">
      {command
        ? text
        : text.split("\n").map((line, index) => (
            <span
              key={index}
              className={
                line.startsWith("+ ") || (line.startsWith("+") && !line.startsWith("+++"))
                  ? "block bg-emerald-500/10 text-emerald-300"
                  : line.startsWith("- ") || (line.startsWith("-") && !line.startsWith("---"))
                    ? "block bg-red-500/10 text-red-300"
                    : line.startsWith("@@")
                      ? "block text-sky-300/90"
                      : "block text-zinc-400"
              }
            >
              {line}
            </span>
          ))}
    </pre>
  );
}

function Approval({
  step,
  onAutoApproveSession,
}: {
  step: AgentStep;
  onAutoApproveSession?: (tool: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const command = isCommandTool(step.tool);
  const external = step.tool.startsWith("mcp_");

  async function respond(approved: boolean, autoApprove = false) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      if (approved && autoApprove && onAutoApproveSession) {
        onAutoApproveSession(step.tool);
      }
      const response = await fetch("/api/agent/approve", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          id: step.id,
          approved,
          autoApprove: approved && autoApprove ? (command ? "all" : "edits") : "",
        }),
      });
      if (!response.ok) {
        throw new Error(
          response.status === 404
            ? "This request has expired."
            : "Could not send your decision. Try again.",
        );
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not reach Crypton.");
      setBusy(false);
    }
  }

  return (
    <div className="mt-1.5 border-t border-white/[0.08] pt-2">
      {step.workspace && (
        <div className="truncate font-mono text-[10.5px] text-zinc-500">{step.workspace}</div>
      )}
      {command && (
        <p className="mt-1 font-sans text-[11px] text-amber-300/90">
          Runs with your user permissions in this folder.
        </p>
      )}
      {external && (
        <p className="mt-1 font-sans text-[11px] text-amber-300/90">
          Arguments will be sent to the connected MCP server.
        </p>
      )}
      <Preview text={step.preview || step.target || ""} command={command || external} />
      {error && (
        <p role="alert" className="mb-1.5 text-[11px] text-red-400">
          {error}
        </p>
      )}
      {busy ? (
        <span role="status" className="text-[11px] text-zinc-400">
          Sending decision…
        </span>
      ) : (
        <div className="flex flex-wrap items-center gap-1.5 font-sans text-[11.5px]">
          <button
            type="button"
            onClick={() => void respond(true, false)}
            className="rounded-md bg-red-600 px-3 py-1 font-medium text-white hover:bg-red-500 cursor-pointer"
          >
            Approve
          </button>
          {!external && onAutoApproveSession && (
            <button
              type="button"
              onClick={() => void respond(true, true)}
              className="rounded-md border border-white/[0.12] px-2.5 py-1 text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
            >
              Auto-approve session
            </button>
          )}
          <button
            type="button"
            onClick={() => void respond(false, false)}
            className="rounded-md border border-white/[0.08] px-2.5 py-1 text-zinc-400 hover:bg-white/[0.06] hover:text-zinc-200 cursor-pointer"
          >
            Reject
          </button>
        </div>
      )}
    </div>
  );
}

function UndoEdit({ step, undo }: { step: AgentStep; undo: Undo }) {
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function restore() {
    setBusy(true);
    try {
      await undo(step);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Undo failed.");
      setBusy(false);
      setConfirm(false);
    }
  }
  return (
    <div className="mt-1 flex flex-wrap items-center gap-2 font-sans text-[11px]">
      {confirm ? (
        <>
          <span className="text-zinc-400">Restore this file?</span>
          <button
            type="button"
            disabled={busy}
            onClick={restore}
            className="text-red-300 underline underline-offset-2 hover:text-red-200 cursor-pointer"
          >
            Restore
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirm(false)}
            className="text-zinc-400 hover:text-white cursor-pointer"
          >
            Cancel
          </button>
        </>
      ) : (
        <button
          type="button"
          onClick={() => setConfirm(true)}
          className="text-zinc-400 underline underline-offset-2 hover:text-zinc-200 cursor-pointer"
        >
          Undo edit
        </button>
      )}
      {error && (
        <span role="alert" className="text-red-400">
          {error}
        </span>
      )}
    </div>
  );
}

const Step = memo(function Step({
  step,
  live,
  undo,
  onAutoApproveSession,
  onOpenFile,
  onRevealPath,
  onOpenWeb,
}: {
  step: AgentStep;
  live: boolean;
  undo?: Undo;
  onAutoApproveSession?: (tool: string) => void;
  onOpenFile?: (path: string, line?: number) => void;
  onRevealPath?: (path: string) => void;
  onOpenWeb?: (url: string) => void;
}) {
  const [copiedTarget, setCopiedTarget] = useState(false);
  const [copiedOut, setCopiedOut] = useState(false);

  const pending = step.status === "pending_approval" && live;
  const interrupted = !live && (step.status === "pending_approval" || step.status === "running");
  const isRunning = live && step.status === "running";
  const command = isCommandTool(step.tool);
  const external = step.tool.startsWith("mcp_");

  const meta = useMemo(() => parseStepMeta(step), [step]);
  const label = meta.fullTarget;
  const Icon = toolIcon(step.tool);
  const verb = toolVerb(step.tool);

  const looksLikeUrl = Boolean(label) && /^https?:\/\//i.test(label);
  const looksLikePath =
    Boolean(label) &&
    !command &&
    !looksLikeUrl &&
    !label.includes(", ") &&
    (/[\\/]/.test(label) || /\.[a-z0-9]{1,8}(?::\d+)?$/i.test(label));
  const isLongCommand = command && Boolean(label) && (label.length > 78 || label.includes("\n"));
  const canReveal = Boolean(onRevealPath && looksLikePath && isAbsoluteOsPath(label.replace(/:\d+$/, "")));

  const hasDetails =
    !pending &&
    Boolean(
      meta.diffText ||
        step.output ||
        meta.cwd ||
        (looksLikePath && label.length > 48),
    );
  const defaultExpanded = !pending && (step.status === "failed" || (command && isRunning && Boolean(step.output)));
  const [expanded, setExpanded] = useState(defaultExpanded);

  useEffect(() => {
    if (defaultExpanded) setExpanded(true);
  }, [defaultExpanded]);

  const durationText =
    !pending && step.status === "done" && typeof step.durationMs === "number" && step.durationMs > 0
      ? step.durationMs >= 1000
        ? `${(step.durationMs / 1000).toFixed(1)}s`
        : `${step.durationMs}ms`
      : "";

  const openPathTarget = () => {
    if (!onOpenFile || !looksLikePath) return;
    const match = label.match(/^(.+?):(\d+)$/);
    if (match) onOpenFile(match[1], Number(match[2]));
    else {
      const lineMatch = meta.lineRange.match(/^:(\d+)/);
      onOpenFile(label, lineMatch ? Number(lineMatch[1]) : undefined);
    }
  };

  const pathParts = looksLikePath ? splitPathParts(label) : null;

  return (
    <div
      className={`group/step min-w-0 py-1.5 text-[12px] ${
        pending ? "border-l-2 border-l-[var(--accent)] pl-2.5" : ""
      }`}
    >
      <div className="flex items-center gap-2">
        <span className="flex size-3.5 shrink-0 items-center justify-center">
          {isRunning ? (
            <LatticeLoader
              status="working"
              pattern="orbit"
              grid={3}
              shape="round"
              cellSize={2.6}
              gap={1}
              color="var(--accent, #ff5b50)"
              idleOpacity={0.22}
              hideLabel
              showTimer={false}
            />
          ) : (
            <Icon
              size={12.5}
              className={
                pending
                  ? "shrink-0 text-[var(--accent)]"
                  : step.status === "failed"
                    ? "shrink-0 text-red-400"
                    : "shrink-0 text-zinc-500"
              }
            />
          )}
        </span>

        {hasDetails ? (
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            aria-expanded={expanded}
            className="inline-flex shrink-0 items-center gap-1 font-medium text-zinc-300 transition-colors hover:text-white cursor-pointer"
          >
            <span>{verb}</span>
            <ChevronRight
              size={11}
              className={`text-zinc-500 transition-transform duration-150 ${expanded ? "rotate-90" : ""}`}
            />
          </button>
        ) : (
          <span className="shrink-0 font-medium text-zinc-300">{verb}</span>
        )}

        {command && label && !isLongCommand ? (
          <code
            className="min-w-0 truncate rounded bg-white/[0.04] px-1.5 py-0.5 font-mono text-[11px] text-zinc-200"
            title={label}
          >
            <span className="text-zinc-500">$ </span>
            {label}
          </code>
        ) : command && isLongCommand && meta.subtitle ? (
          <span className="min-w-0 truncate text-[11px] text-zinc-400">{meta.subtitle}</span>
        ) : label && looksLikeUrl && onOpenWeb ? (
          <button
            type="button"
            onClick={() => onOpenWeb(label)}
            className="min-w-0 truncate rounded bg-white/[0.04] px-1.5 py-0.5 text-left font-mono text-[11px] text-zinc-200 transition-colors hover:bg-white/[0.09] hover:text-white cursor-pointer"
            title={`Open in side browser: ${label}`}
          >
            {label}
          </button>
        ) : pathParts && onOpenFile ? (
          <button
            type="button"
            onClick={openPathTarget}
            className="min-w-0 truncate rounded bg-white/[0.04] px-1.5 py-0.5 text-left font-mono text-[11px] transition-colors hover:bg-white/[0.09] cursor-pointer"
            title={`Open: ${label}${meta.lineRange}`}
          >
            {pathParts.dir && <span className="text-zinc-500">{pathParts.dir}</span>}
            <span className="text-zinc-100">{pathParts.base}</span>
            {meta.lineRange && <span className="text-zinc-500">{meta.lineRange}</span>}
          </button>
        ) : pathParts ? (
          <span className="min-w-0 truncate font-mono text-[11px]" title={`${label}${meta.lineRange}`}>
            {pathParts.dir && <span className="text-zinc-500">{pathParts.dir}</span>}
            <span className="text-zinc-200">{pathParts.base}</span>
            {meta.lineRange && <span className="text-zinc-500">{meta.lineRange}</span>}
          </span>
        ) : !command && label ? (
          <span className="min-w-0 truncate font-mono text-[11px] text-zinc-300" title={label}>
            {label}
          </span>
        ) : null}

        {meta.diffStats && (
          <span className="inline-flex shrink-0 items-center gap-1 font-mono text-[10.5px] tabular-nums">
            {meta.diffStats.added > 0 && <span className="text-emerald-400">+{meta.diffStats.added}</span>}
            {meta.diffStats.removed > 0 && <span className="text-red-400">-{meta.diffStats.removed}</span>}
          </span>
        )}

        {hasDetails && (meta.diffText || step.output) && (
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            className="shrink-0 rounded bg-white/[0.045] px-1.5 py-0.5 font-mono text-[9.5px] text-zinc-400 transition-colors hover:bg-white/[0.09] hover:text-zinc-100 cursor-pointer"
          >
            {expanded ? "Hide" : meta.diffText && !command ? "Diff" : "Output"}
          </button>
        )}

        <span className="flex-1" />

        {label && (
          <span className="inline-flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover/step:opacity-100">
            {canReveal && onRevealPath && (
              <button
                type="button"
                onClick={() => onRevealPath(label.replace(/:\d+$/, ""))}
                title={`Reveal in folder: ${label}`}
                className="inline-flex items-center rounded p-0.5 text-zinc-500 hover:bg-white/[0.06] hover:text-zinc-200 cursor-pointer"
              >
                <FolderOpen size={11} />
              </button>
            )}
            <button
              type="button"
              onClick={() => {
                void navigator.clipboard.writeText(label);
                setCopiedTarget(true);
                setTimeout(() => setCopiedTarget(false), 1200);
              }}
              title={command ? "Copy full command" : `Copy: ${label}`}
              className="inline-flex items-center rounded p-0.5 text-zinc-500 hover:bg-white/[0.06] hover:text-zinc-200 cursor-pointer"
            >
              {copiedTarget ? <Check size={11} className="text-emerald-400" /> : <Copy size={11} />}
            </button>
          </span>
        )}

        <span className="inline-flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] tabular-nums text-zinc-500">
          {meta.exitCode !== null && !pending && !isRunning && (
            <span className={meta.exitCode === 0 ? "text-emerald-400/90" : "text-red-400"}>
              exit {meta.exitCode}
            </span>
          )}
          {durationText && <span>{durationText}</span>}
          {pending ? (
            <span className="text-[var(--accent)]">Approval needed</span>
          ) : interrupted ? (
            <span className="text-amber-400/90">Stopped</span>
          ) : step.status === "failed" && meta.exitCode === null ? (
            <span className="text-red-400">Failed</span>
          ) : null}
        </span>
      </div>

      {isLongCommand && label && (
        <div className="mt-1 pl-5">
          <pre className="whitespace-pre-wrap break-all rounded-md bg-white/[0.03] px-2 py-1.5 font-mono text-[11px] leading-[1.45] text-zinc-200">
            <span className="select-none text-zinc-500">$ </span>
            {label}
          </pre>
        </div>
      )}

      {pending && step.id && <Approval step={step} onAutoApproveSession={onAutoApproveSession} />}

      {hasDetails && (
        <SmoothDisclosure open={expanded}>
          <div className="mt-1 space-y-1.5 pl-5">
            {((looksLikePath && label.length > 48) || meta.cwd) && (
              <div className="space-y-0.5 font-mono text-[10.5px] text-zinc-500">
                {looksLikePath && label.length > 48 && (
                  <div className="break-all">
                    <span className="text-zinc-600">path </span>
                    <span className="text-zinc-300">
                      {label}
                      {meta.lineRange}
                    </span>
                  </div>
                )}
                {meta.cwd && (
                  <div className="break-all">
                    <span className="text-zinc-600">cwd </span>
                    <span className="text-zinc-400">{meta.cwd}</span>
                  </div>
                )}
              </div>
            )}

            {meta.diffText && !command && !external && (
              <Preview text={meta.diffText} command={false} />
            )}

            {step.output && (
              <div className="relative">
                <div className="mb-0.5 flex items-center justify-between text-[10.5px] text-zinc-500">
                  <span>{command ? "Terminal output" : "Output"}</span>
                  <button
                    type="button"
                    onClick={() => {
                      void navigator.clipboard.writeText(step.output || "");
                      setCopiedOut(true);
                      setTimeout(() => setCopiedOut(false), 1200);
                    }}
                    className="inline-flex items-center gap-1 rounded px-1 py-0.5 text-zinc-500 hover:bg-white/[0.06] hover:text-zinc-200 cursor-pointer"
                  >
                    {copiedOut ? <Check size={10} className="text-emerald-400" /> : <Copy size={10} />}
                    <span>{copiedOut ? "Copied" : "Copy"}</span>
                  </button>
                </div>
                <pre className="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-md bg-[#070709]/90 p-2 font-mono text-[11px] leading-[1.45] text-zinc-300">
                  {step.output}
                </pre>
              </div>
            )}
          </div>
        </SmoothDisclosure>
      )}

      {step.canUndo && undo && step.status === "done" && (
        <div className="pl-5">
          <UndoEdit step={step} undo={undo} />
        </div>
      )}
    </div>
  );
});

export const AgentActivity = memo(function AgentActivity({
  steps,
  live,
  thoughtTime,
  defaultOpen,
  undo,
  workspace,
  checkpointId,
  onRestoreCheckpoint,
  onAutoApproveSession,
  onViewDiff,
  onRunTests,
  onOpenFile,
  onRevealPath,
  onOpenWeb,
}: {
  steps: AgentStep[];
  live: boolean;
  thoughtTime?: string;
  defaultOpen?: boolean;
  undo?: Undo;
  workspace?: string;
  checkpointId?: string;
  onRestoreCheckpoint?: (id: string) => Promise<void>;
  onAutoApproveSession?: (tool: string) => void;
  onViewDiff?: () => void;
  onRunTests?: () => void;
  onOpenFile?: (path: string, line?: number) => void;
  onRevealPath?: (path: string) => void;
  onOpenWeb?: (url: string) => void;
}) {
  const anyPending = steps.some((s) => s.status === "pending_approval");
  const anyFailed = steps.some((s) => s.status === "failed");
  const [open, setOpen] = useState(defaultOpen ?? (live || anyPending || anyFailed));
  const [confirmRestore, setConfirmRestore] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [restoreErr, setRestoreErr] = useState("");

  useEffect(() => {
    if (live || anyPending || anyFailed) setOpen(true);
  }, [live, anyPending, anyFailed]);

  const files = useMemo(
    () =>
      new Set(
        steps
          .filter((s) => s.status === "done" && isFileWriteTool(s.tool))
          .map((s) => cleanStepTarget(s))
          .filter(Boolean),
      ),
    [steps],
  );

  const summaryChips = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const s of steps) {
      const cat = toolCategory(s.tool);
      counts[cat] = (counts[cat] || 0) + 1;
    }
    const items: string[] = [];
    if (counts.cmd) items.push(`${counts.cmd} cmd`);
    if (files.size > 0) items.push(`${files.size} file${files.size === 1 ? "" : "s"}`);
    else if (counts.write) items.push(`${counts.write} write`);
    if (counts.read) items.push(`${counts.read} read`);
    if (counts.search) items.push(`${counts.search} search`);
    return items.slice(0, 4);
  }, [steps, files.size]);

  const allSources = steps.flatMap(
    (s) => (s as { sources?: { title: string; url: string }[] }).sources || [],
  );
  const shownSources = allSources.slice(0, 4);
  const extraSources = Math.max(0, allSources.length - shownSources.length);
  const hasFooterActions =
    !live && ((files.size > 0 && (onViewDiff || onRunTests)) || (checkpointId && onRestoreCheckpoint));

  const headerTitle =
    anyPending && live
      ? "Waiting for approval…"
      : live
        ? `Working · ${steps.length} step${steps.length === 1 ? "" : "s"}`
        : `Worked${thoughtTime ? ` for ${thoughtTime}` : ""} · ${steps.length} step${steps.length === 1 ? "" : "s"}`;

  return (
    <div className="flex w-full min-w-0 flex-col py-0.5">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="group/hdr flex w-full items-center gap-2 rounded-md py-1 text-left text-[12px] text-zinc-300 transition-colors hover:text-white cursor-pointer"
      >
        <span className="flex w-3.5 shrink-0 items-center justify-center">
          {live ? (
            <LatticeLoader
              status="working"
              pattern="orbit"
              grid={3}
              shape="round"
              cellSize={3}
              gap={1.2}
              color="#e4e4e7"
              idleOpacity={0.22}
              glow
              hideLabel
              showTimer={false}
            />
          ) : anyFailed ? (
            <XCircle size={14} className="text-red-400" strokeWidth={2} />
          ) : (
            <CheckCircle2 size={14} className="text-emerald-400" strokeWidth={2} />
          )}
        </span>
        <span className="min-w-0 truncate font-medium">
          {live ? <TextShimmer>{headerTitle}</TextShimmer> : headerTitle}
        </span>
        {summaryChips.length > 0 && (
          <span className="hidden items-center gap-1.5 font-mono text-[10px] text-zinc-500 sm:inline-flex">
            {summaryChips.map((chip) => (
              <span key={chip} className="rounded bg-white/[0.045] px-1.5 py-0.5">
                {chip}
              </span>
            ))}
          </span>
        )}
        <ChevronRight
          size={13}
          className={`ml-auto shrink-0 text-zinc-500 transition-transform duration-150 group-hover/hdr:text-zinc-200 ${
            open ? "rotate-90" : ""
          }`}
        />
      </button>

      <SmoothDisclosure open={open}>
        <div className="ml-[6px] mt-1 flex flex-col border-l border-white/[0.09] pl-3.5">
          {shownSources.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 pb-1.5">
              {shownSources.map((src, i) => {
                let host = "";
                try {
                  host = new URL(src.url).hostname.replace(/^www\./, "");
                } catch {
                  /* ignore */
                }
                return (
                  <a
                    key={i}
                    href={src.url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex max-w-[200px] items-center gap-1.5 rounded-md border border-white/[0.08] px-2 py-0.5 text-[11px] text-zinc-300 hover:border-white/[0.18] hover:text-white"
                  >
                    {host && (
                      <img
                        src={`https://www.google.com/s2/favicons?sz=32&domain=${encodeURIComponent(host)}`}
                        alt=""
                        className="size-3 shrink-0 rounded-sm"
                      />
                    )}
                    <span className="truncate">{src.title || host}</span>
                  </a>
                );
              })}
              {extraSources > 0 && (
                <span className="inline-flex items-center px-1.5 py-0.5 text-[11px] text-zinc-500">
                  +{extraSources} more
                </span>
              )}
            </div>
          )}

          {steps.map((step, i) => (
            <Step
              key={step.id || i}
              step={step}
              live={live}
              undo={step.workspace === workspace ? undo : undefined}
              onAutoApproveSession={onAutoApproveSession}
              onOpenFile={onOpenFile}
              onRevealPath={onRevealPath}
              onOpenWeb={onOpenWeb}
            />
          ))}
        </div>

        {hasFooterActions && (
          <div className="mt-1.5 flex flex-wrap items-center gap-3 pl-4 text-[11px] text-zinc-400">
            {files.size > 0 && onViewDiff && (
              <button
                type="button"
                onClick={onViewDiff}
                className="underline underline-offset-2 hover:text-white cursor-pointer"
              >
                View diff
              </button>
            )}
            {files.size > 0 && onRunTests && (
              <button
                type="button"
                onClick={onRunTests}
                className="underline underline-offset-2 hover:text-white cursor-pointer"
              >
                Run tests
              </button>
            )}
            {checkpointId && onRestoreCheckpoint && (
              <span className="inline-flex items-center gap-1.5">
                {confirmRestore ? (
                  <>
                    <span className="text-zinc-400">Restore files to before this turn?</span>
                    <button
                      type="button"
                      disabled={restoring}
                      onClick={async () => {
                        setRestoring(true);
                        setRestoreErr("");
                        try {
                          await onRestoreCheckpoint(checkpointId);
                          setConfirmRestore(false);
                        } catch (e) {
                          setRestoreErr(e instanceof Error ? e.message : "Restore failed");
                        } finally {
                          setRestoring(false);
                        }
                      }}
                      className="text-red-300 underline underline-offset-2 hover:text-red-200 cursor-pointer"
                    >
                      {restoring ? "Restoring…" : "Restore"}
                    </button>
                    <button
                      type="button"
                      disabled={restoring}
                      onClick={() => setConfirmRestore(false)}
                      className="text-zinc-400 hover:text-white cursor-pointer"
                    >
                      Cancel
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    onClick={() => setConfirmRestore(true)}
                    className="inline-flex items-center gap-1 text-zinc-500 hover:text-zinc-200 cursor-pointer"
                  >
                    <RotateCcw size={11} />
                    Restore checkpoint
                  </button>
                )}
                {restoreErr && <span className="text-red-400">{restoreErr}</span>}
              </span>
            )}
          </div>
        )}
      </SmoothDisclosure>
    </div>
  );
});
