import { memo, useState } from "react";
import {
  Check,
  Copy,
  FileCode,
  FilePen,
  FileSearch,
  GitBranch,
  Globe,
  RotateCcw,
  Sparkles,
  Terminal,
} from "lucide-react";
import type { AgentStep } from "@/chat/types";

type Undo = (step: AgentStep) => Promise<void>;

function toolIcon(name: string) {
  if (name === "read_file" || name === "read_files" || name === "view_file" || name === "list_files" || name === "list_dir" || name === "read_subtree" || name === "open_code" || name === "file_outline") return FileCode;
  if (name === "edit_file" || name === "write_file" || name === "multi_edit" || name === "patch_files" || name === "write_to_file" || name === "replace_file_content") return FilePen;
  if (name === "search_files" || name === "find_symbol" || name === "find_references" || name === "explore_codebase" || name === "glob_files" || name === "grep_search" || name === "find_by_name" || name === "security_scan" || name === "inspect_dependencies" || name === "map_attack_surface" || name === "compliance_assess" || name === "triage_logs" || name === "validate_detection_rule" || name === "crypto_inspect" || name === "recall_memory" || name === "remember_fact" || name === "check_staged_secrets") return FileSearch;
  if (name === "run_command") return Terminal;
  if (name === "web_search" || name === "fetch_url" || name === "search_web" || name === "open_web" || name === "inspect_http_posture" || name === "scan_cves") return Globe;
  if (name.startsWith("git_")) return GitBranch;
  return Sparkles;
}

function toolVerb(name: string): string {
  switch (name) {
    case "write_file":
    case "write_to_file":
      return "Wrote";
    case "edit_file":
    case "multi_edit":
    case "patch_files":
    case "replace_file_content":
    case "multi_replace_file_content":
      return "Edited";
    case "read_file":
    case "read_files":
    case "view_file":
      return "Read";
    case "open_code":
      return "Opened code";
    case "open_web":
      return "Opened web";
    case "list_files":
    case "list_dir":
      return "Listed";
    case "read_subtree":
      return "Mapped subtree";
    case "search_files":
    case "grep_search":
    case "find_by_name":
    case "find_symbol":
    case "find_references":
    case "explore_codebase":
    case "glob_files":
      return "Searched";
    case "record_finding":
      return "Recorded finding";
    case "update_finding":
      return "Updated finding";
    case "list_findings":
      return "Listed findings";
    case "security_scan":
      return "Security scan";
    case "inspect_dependencies":
      return "Audited SBOM";
    case "triage_logs":
      return "Triaged logs";
    case "validate_detection_rule":
      return "Validated rule";
    case "inspect_http_posture":
      return "Graded HTTP posture";
    case "map_attack_surface":
      return "Mapped surface";
    case "compliance_assess":
      return "Assessed compliance";
    case "scan_cves":
      return "Scanned CVEs";
    case "crypto_inspect":
      return "Crypto lab";
    case "remember_fact":
      return "Saved memory";
    case "recall_memory":
      return "Recalled memory";
    case "check_staged_secrets":
      return "Pre-commit check";
    case "load_skill":
      return "Loaded playbook";
    case "spawn_subagent":
      return "Delegated";
    case "run_command":
      return "Ran command";
    case "web_search":
    case "search_web":
      return "Searched web";
    default:
      return name.replaceAll("_", " ");
  }
}

function cleanStepTarget(step: AgentStep): string {
  const raw = (step.target || "").trim();
  if (raw && raw !== "null" && raw !== "undefined" && raw !== "{}") return raw;
  const args = (step.args || "").trim();
  if (!args || args === "null" || args === "undefined" || args === "{}" || args === "[]") return "";
  return args;
}

function Preview({ text, command }: { text: string; command: boolean }) {
  return (
    <pre className="my-1.5 max-h-64 overflow-auto rounded-lg border border-white/[0.07] bg-[#070709] p-2 text-[11px] leading-5">
      {command
        ? text
        : text.split("\n").map((line, index) => (
            <span
              key={index}
              className={
                line.startsWith("+ ")
                  ? "block bg-emerald-500/10 text-emerald-300"
                  : line.startsWith("- ")
                    ? "block bg-red-500/10 text-red-300"
                    : line.startsWith("@@")
                      ? "block text-sky-300"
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
  const command = step.tool === "run_command";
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
  onOpenWeb,
}: {
  step: AgentStep;
  live: boolean;
  undo?: Undo;
  onAutoApproveSession?: (tool: string) => void;
  onOpenFile?: (path: string, line?: number) => void;
  onOpenWeb?: (url: string) => void;
}) {
  const [copied, setCopied] = useState(false);
  const pending = step.status === "pending_approval" && live;
  const interrupted = !live && (step.status === "pending_approval" || step.status === "running");
  const command = step.tool === "run_command";
  const external = step.tool.startsWith("mcp_");
  const label = cleanStepTarget(step);
  const Icon = toolIcon(step.tool);
  const verb = toolVerb(step.tool);
  const looksLikeUrl = Boolean(label) && /^https?:\/\//i.test(label);
  const looksLikePath = Boolean(label) && !command && !looksLikeUrl && (/[\\/]/.test(label) || /\.[a-z0-9]{1,6}(?::\d+)?$/i.test(label));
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
    else onOpenFile(label);
  };

  return (
    <div
      className={`group/step min-w-0 border-b border-white/[0.045] py-1.5 text-[12px] last:border-b-0 ${
        pending ? "border-l-2 border-l-[var(--accent)] pl-2.5" : ""
      }`}
    >
      <div className="flex items-center gap-2">
        <Icon
          size={13}
          className={
            pending
              ? "shrink-0 text-[var(--accent)]"
              : step.status === "failed"
                ? "shrink-0 text-red-400"
                : "shrink-0 text-zinc-500"
          }
        />
        <span className="shrink-0 font-medium text-zinc-300">{verb}</span>
        {label && looksLikeUrl && onOpenWeb ? (
          <button
            type="button"
            onClick={() => onOpenWeb(label)}
            className="min-w-0 flex-1 truncate text-left font-mono text-[11.5px] text-zinc-300 underline-offset-2 hover:text-white hover:underline cursor-pointer"
            title={`Open in side browser: ${label}`}
          >
            {label}
          </button>
        ) : label && looksLikePath && onOpenFile ? (
          <button
            type="button"
            onClick={openPathTarget}
            className="min-w-0 flex-1 truncate text-left font-mono text-[11.5px] text-zinc-300 underline-offset-2 hover:text-white hover:underline cursor-pointer"
            title={`Open in side editor: ${label}`}
          >
            {label}
          </button>
        ) : label ? (
          <span className="min-w-0 flex-1 truncate font-mono text-[11.5px] text-zinc-400" title={label}>
            {label}
          </span>
        ) : null}
        {!label && <span className="flex-1" />}
        {looksLikePath && (
          <button
            type="button"
            onClick={() => {
              void navigator.clipboard.writeText(label);
              setCopied(true);
              setTimeout(() => setCopied(false), 1200);
            }}
            title={`Copy path: ${label}`}
            className="inline-flex shrink-0 items-center rounded p-0.5 text-zinc-500 opacity-0 transition-opacity hover:bg-white/[0.06] hover:text-zinc-200 group-hover/step:opacity-100 cursor-pointer"
          >
            {copied ? <Check size={11} className="text-emerald-400" /> : <Copy size={11} />}
          </button>
        )}
        <span className="inline-flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] text-zinc-500">
          {durationText && <span>{durationText}</span>}
          {pending ? (
            <span className="text-[var(--accent)]">Approval needed</span>
          ) : interrupted ? (
            <span className="text-amber-400/90">Stopped</span>
          ) : step.status === "running" ? (
            <span className="size-1.5 animate-pulse rounded-full bg-[var(--accent)]" />
          ) : step.status === "failed" ? (
            <span className="text-red-400">Failed</span>
          ) : null}
        </span>
      </div>
      {pending && step.id && <Approval step={step} onAutoApproveSession={onAutoApproveSession} />}
      {!pending && step.preview && !command && !external && (
        <details className="mt-1">
          <summary className="cursor-pointer font-sans text-[11px] text-zinc-500 hover:text-zinc-200">
            Review diff
          </summary>
          <Preview text={step.preview} command={false} />
        </details>
      )}
      {step.canUndo && undo && step.status === "done" && <UndoEdit step={step} undo={undo} />}
      {step.output && (
        <details
          open={step.status === "failed" || (command && step.status === "running")}
          className="mt-1"
        >
          <summary className="cursor-pointer font-sans text-[11px] text-zinc-500 hover:text-zinc-200">
            {command ? "Terminal output" : "View output"}
          </summary>
          <pre className="mt-1 max-h-52 overflow-auto whitespace-pre-wrap break-words rounded-md bg-[#070709] p-2 text-zinc-300">
            {step.output}
          </pre>
        </details>
      )}
    </div>
  );
});

export const AgentActivity = memo(function AgentActivity({
  steps,
  live,
  undo,
  workspace,
  checkpointId,
  onRestoreCheckpoint,
  onAutoApproveSession,
  onViewDiff,
  onRunTests,
  onOpenFile,
  onOpenWeb,
}: {
  steps: AgentStep[];
  live: boolean;
  undo?: Undo;
  workspace?: string;
  checkpointId?: string;
  onRestoreCheckpoint?: (id: string) => Promise<void>;
  onAutoApproveSession?: (tool: string) => void;
  onViewDiff?: () => void;
  onRunTests?: () => void;
  onOpenFile?: (path: string, line?: number) => void;
  onOpenWeb?: (url: string) => void;
}) {
  const [confirmRestore, setConfirmRestore] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [restoreErr, setRestoreErr] = useState("");

  const files = new Set(
    steps
      .filter((s) => s.status === "done" && ["edit_file", "write_file", "write_to_file", "multi_edit", "replace_file_content"].includes(s.tool))
      .map((s) => cleanStepTarget(s))
      .filter(Boolean),
  );
  const allSources = steps.flatMap(
    (s) => (s as { sources?: { title: string; url: string }[] }).sources || [],
  );
  const shownSources = allSources.slice(0, 4);
  const extraSources = Math.max(0, allSources.length - shownSources.length);
  const hasFooterActions =
    !live && ((files.size > 0 && (onViewDiff || onRunTests)) || (checkpointId && onRestoreCheckpoint));

  return (
    <div className="flex w-full min-w-0 flex-col gap-1 py-0.5">
      {/* Clean hairline vertical timeline (no redundant inner header) */}
      <div className="ml-[3px] flex flex-col border-l border-white/[0.08] pl-3">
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
            onOpenWeb={onOpenWeb}
          />
        ))}
      </div>

      {/* Compact inline actions only when relevant */}
      {hasFooterActions && (
        <div className="mt-1 flex flex-wrap items-center gap-3 pl-3 text-[11px] text-zinc-400">
          {files.size > 0 && onViewDiff && (
            <button
              type="button"
              onClick={onViewDiff}
              className="hover:text-white underline underline-offset-2 cursor-pointer"
            >
              View diff
            </button>
          )}
          {files.size > 0 && onRunTests && (
            <button
              type="button"
              onClick={onRunTests}
              className="hover:text-white underline underline-offset-2 cursor-pointer"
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
    </div>
  );
});
