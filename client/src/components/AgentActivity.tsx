import { memo, useEffect, useState } from "react";
import {
  Check,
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
  if (name === "read_file" || name === "list_files") return FileCode;
  if (name === "edit_file" || name === "write_file") return FilePen;
  if (name === "search_files" || name === "find_symbol") return FileSearch;
  if (name === "run_command") return Terminal;
  if (name === "web_search" || name === "fetch_url") return Globe;
  if (name.startsWith("git_")) return GitBranch;
  return Sparkles;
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
        body: JSON.stringify({ id: step.id, approved }),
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
}: {
  step: AgentStep;
  live: boolean;
  undo?: Undo;
  onAutoApproveSession?: (tool: string) => void;
}) {
  const pending = step.status === "pending_approval" && live;
  const interrupted = !live && (step.status === "pending_approval" || step.status === "running");
  const status = interrupted
    ? "Interrupted"
    : pending
      ? "Review required"
      : step.status === "running"
        ? "Running…"
        : step.summary || step.status;
  const command = step.tool === "run_command";
  const external = step.tool.startsWith("mcp_");
  const label = step.target || (step.args === "{}" ? "" : step.args);
  const Icon = toolIcon(step.tool);

  return (
    <div
      className={`min-w-0 border-b border-white/[0.05] py-1.5 font-mono text-[11px] last:border-b-0 ${
        pending ? "pl-2 border-l-2 border-l-red-500/80" : ""
      }`}
    >
      <div className="flex items-center gap-2">
        <Icon size={12.5} className={pending ? "shrink-0 text-red-400" : "shrink-0 text-zinc-500"} />
        <span className="shrink-0 font-medium text-zinc-200">{step.tool.replaceAll("_", " ")}</span>
        <span className="min-w-0 flex-1 truncate text-zinc-400" title={label}>
          {label}
        </span>
        <span
          className={`shrink-0 text-[10.5px] ${
            step.status === "failed"
              ? "text-red-400"
              : step.status === "done"
                ? "text-emerald-400/90"
                : "text-amber-300"
          }`}
        >
          {status}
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
}: {
  steps: AgentStep[];
  live: boolean;
  undo?: Undo;
  workspace?: string;
  checkpointId?: string;
  onRestoreCheckpoint?: (id: string) => Promise<void>;
  onAutoApproveSession?: (tool: string) => void;
}) {
  const [elapsedSec, setElapsedSec] = useState(0);
  const [confirmRestore, setConfirmRestore] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [restoreErr, setRestoreErr] = useState("");

  useEffect(() => {
    if (!live) return;
    const start = Date.now();
    setElapsedSec(0);
    const id = window.setInterval(() => {
      setElapsedSec((Date.now() - start) / 1000);
    }, 200);
    return () => window.clearInterval(id);
  }, [live]);

  const files = new Set(
    steps
      .filter((s) => s.status === "done" && ["edit_file", "write_file"].includes(s.tool))
      .map((s) => s.target),
  );
  const failures = steps.filter((s) => s.status === "failed").length;
  const allSources = steps.flatMap(
    (s) => (s as { sources?: { title: string; url: string }[] }).sources || [],
  );
  const shownSources = allSources.slice(0, 4);
  const extraSources = Math.max(0, allSources.length - shownSources.length);

  return (
    <div className="flex w-full min-w-0 flex-col gap-1 py-0.5">
      {/* Header */}
      <div className="flex flex-wrap items-center gap-2 text-[12px] font-medium text-zinc-200" role="status">
        <span className="grid grid-cols-3 gap-[2px]" aria-hidden="true">
          {Array.from({ length: 9 }).map((_, idx) => (
            <span
              key={idx}
              className={`size-[2.5px] rounded-[0.5px] ${live ? "animate-pulse bg-red-400" : "bg-sky-400"}`}
            />
          ))}
        </span>
        <span>
          {live
            ? `Working… ${elapsedSec.toFixed(1)}s`
            : `Completed ${steps.length} ${steps.length === 1 ? "step" : "steps"}`}
        </span>
        {files.size > 0 && (
          <span className="text-[11px] text-emerald-400">
            · {files.size} {files.size === 1 ? "file" : "files"} changed
          </span>
        )}
        {failures > 0 && <span className="text-[11px] text-red-400">· {failures} failed</span>}
      </div>

      {/* Flat vertical timeline */}
      <div className="ml-[4px] flex flex-col border-l border-white/[0.08] pl-3.5 pt-0.5">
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
          />
        ))}
      </div>

      {/* Footer */}
      {!live && (
        <div className="mt-0.5 flex flex-wrap items-center gap-2 text-[11.5px] text-zinc-300">
          <span className="inline-flex items-center gap-1.5 font-medium">
            <span className="flex size-3.5 items-center justify-center rounded-full bg-sky-500/90 text-black">
              <Check size={9} strokeWidth={3} />
            </span>
            Finished thinking
          </span>

          {checkpointId && onRestoreCheckpoint && (
            <span className="ml-2 inline-flex items-center gap-1.5 text-[11px]">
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
