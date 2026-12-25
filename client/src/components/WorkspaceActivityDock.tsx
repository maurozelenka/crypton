import { useCallback, useEffect, useMemo, useState } from "react";
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FileDiff,
  Layers,
  RefreshCw,
  X,
  XCircle,
} from "lucide-react";
import type { AgentStep } from "@/chat/types";
import { project } from "@/project/api";
import type { SwarmRun } from "@/project/SwarmPanel";
import LatticeLoader from "@/components/LatticeLoader";
import { TextShimmer } from "@/components/ui/MotionPrimitives";
import { cn } from "@/lib/utils";

type GitChangeEntry = {
  path: string;
  status: string;
  additions?: number;
  deletions?: number;
};

type GitStatusResponse = {
  branch: string;
  changes: GitChangeEntry[];
};

type ActiveBackendRun = {
  turnId: string;
  workspace?: string;
  model?: string;
  status: string;
  startedAt?: string;
};

type TaskRow = {
  id: string;
  label: string;
  status: "done" | "working" | "error" | "pending";
  badge?: string;
};

export type LiveTodoItem = {
  id: string;
  title: string;
  status: string;
};

export type ActiveGoalItem = {
  id: string;
  title: string;
  status: "active" | "achieved" | "paused" | "failed";
  iteration: number;
  maxAutoContinues: number;
  verifyCommand?: string;
  criteria: { id: string; text: string; met: boolean; evidence?: string }[];
  lastVerdict?: { achieved: boolean; confidence: number; summary: string };
};

type Props = {
  workspacePath?: string;
  projectVersion: number;
  isStreaming: boolean;
  latestSteps?: AgentStep[];
  todos?: LiveTodoItem[];
  activeGoal?: ActiveGoalItem | null;
  activeSwarmRun?: SwarmRun | null;
  onOpenFile?: (path: string) => void;
  onReviewDiff?: () => void;
  onOpenSwarm?: () => void;
  onTogglePauseGoal?: (goal: ActiveGoalItem) => void;
  onEditGoal?: (goal: ActiveGoalItem) => void;
  onClearGoal?: (goal: ActiveGoalItem) => void;
};

function extractDockTargetFromObj(obj: Record<string, unknown>): string {
  const lower: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(obj)) lower[k.toLowerCase().trim()] = v;
  for (const key of [
    "commandline",
    "command",
    "cmd",
    "path",
    "file_path",
    "filepath",
    "targetfile",
    "absolutepath",
    "filename",
    "url",
    "query",
    "pattern",
    "toolsummary",
  ]) {
    const val = lower[key];
    if (typeof val === "string" && val.trim()) return val.trim();
  }
  for (const nested of ["tool_info", "parameters", "arguments", "tool_input", "input", "args", "tool_args"]) {
    const raw = lower[nested];
    let sub: Record<string, unknown> | null = null;
    if (raw && typeof raw === "object" && !Array.isArray(raw)) {
      sub = raw as Record<string, unknown>;
    } else if (typeof raw === "string" && raw.trim().startsWith("{")) {
      try {
        const parsed = JSON.parse(raw) as unknown;
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
          sub = parsed as Record<string, unknown>;
        }
      } catch {
        sub = null;
      }
    }
    if (sub) {
      const hit = extractDockTargetFromObj(sub);
      if (hit) return hit;
    }
  }
  return "";
}

function stepLabel(step: AgentStep): string {
  const tool = (step.tool || "").toLowerCase().trim();
  let target = (step.target || "").trim();
  if (!target || target === "null" || target === "undefined" || target === "{}" || target === "[]") {
    target = "";
    const args = (step.args || "").trim();
    if (args.startsWith("{")) {
      try {
        const parsed = JSON.parse(args) as Record<string, unknown>;
        target = extractDockTargetFromObj(parsed);
      } catch {
        target = "";
      }
    }
  }
  const isCmd = tool === "run_command" || tool === "bash" || tool === "shell" || tool === "execute";
  let shortTarget = "";
  if (target) {
    if (isCmd) {
      const firstLine = target.split("\n")[0].trim();
      shortTarget = `$ ${firstLine.length > 64 ? `${firstLine.slice(0, 61)}…` : firstLine}`;
    } else if (/[\\/]/.test(target)) {
      const parts = target.split(/[\\/]/).filter(Boolean);
      shortTarget = parts.length >= 2 ? `${parts[parts.length - 2]}/${parts[parts.length - 1]}` : target;
    } else {
      shortTarget = target.length > 56 ? `…${target.slice(-53)}` : target;
    }
  }
  const verb = (() => {
    switch (tool) {
      case "write_file":
      case "write_to_file":
      case "write":
        return "Write";
      case "edit_file":
      case "edit":
      case "multi_edit":
      case "patch_files":
      case "replace_file_content":
      case "file_change":
        return "Edit";
      case "read_file":
      case "read_files":
      case "view_file":
      case "read":
        return "Read";
      case "run_command":
      case "bash":
      case "shell":
      case "execute":
        return "Run";
      case "search_files":
      case "grep_search":
      case "grep":
      case "find_symbol":
      case "explore_codebase":
      case "glob_files":
      case "glob":
        return "Search";
      case "list_files":
      case "list_dir":
        return "List";
      case "web_search":
      case "search_web":
      case "fetch_url":
      case "webfetch":
        return "Web";
      case "spawn_subagent":
        return "Delegate";
      default:
        return tool.replaceAll("_", " ") || "Tool";
    }
  })();
  return shortTarget ? `${verb} ${shortTarget}` : verb;
}

function statusMeta(raw: string): { code: string; cls: string } {
  const trimmed = raw.trim();
  if (trimmed === "??" || trimmed.includes("A")) {
    return { code: trimmed === "??" ? "U" : "A", cls: "text-emerald-400" };
  }
  if (trimmed.includes("D")) {
    return { code: "D", cls: "text-red-400" };
  }
  return { code: "M", cls: "text-amber-300" };
}

export default function WorkspaceActivityDock({
  workspacePath,
  projectVersion,
  isStreaming,
  latestSteps,
  todos,
  activeGoal,
  activeSwarmRun,
  onOpenFile,
  onReviewDiff,
  onOpenSwarm,
  onTogglePauseGoal,
  onEditGoal,
  onClearGoal,
}: Props) {
  const [gitChanges, setGitChanges] = useState<GitChangeEntry[]>([]);
  const [gitExpanded, setGitExpanded] = useState(false);
  const [gitRefreshing, setGitRefreshing] = useState(false);
  const [activeRuns, setActiveRuns] = useState<ActiveBackendRun[]>([]);
  const [tasksCollapsed, setTasksCollapsed] = useState(false);
  const [goalExpanded, setGoalExpanded] = useState(false);
  const [dismissedKey, setDismissedKey] = useState<string>("");

  const fetchGitChanges = useCallback(async () => {
    if (!workspacePath) {
      setGitChanges([]);
      return;
    }
    setGitRefreshing(true);
    try {
      const data = await project<GitStatusResponse>(workspacePath, "git", { action: "status" });
      setGitChanges(Array.isArray(data?.changes) ? data.changes : []);
    } catch {
      setGitChanges([]);
    } finally {
      setGitRefreshing(false);
    }
  }, [workspacePath]);

  useEffect(() => {
    void fetchGitChanges();
  }, [fetchGitChanges, projectVersion, isStreaming, activeSwarmRun?.status]);

  useEffect(() => {
    if (!workspacePath || !isStreaming) return;
    const id = setInterval(() => void fetchGitChanges(), 6000);
    return () => clearInterval(id);
  }, [workspacePath, isStreaming, fetchGitChanges]);

  const pollActiveRuns = useCallback(async () => {
    try {
      const resp = await fetch("/api/agent/active");
      if (!resp.ok) return;
      const data = (await resp.json()) as { runs?: ActiveBackendRun[] };
      setActiveRuns(Array.isArray(data?.runs) ? data.runs : []);
    } catch {
      /* ignore */
    }
  }, []);

  const swarmRunning = activeSwarmRun?.status === "running";
  useEffect(() => {
    if (!isStreaming && !swarmRunning) {
      setActiveRuns([]);
      return;
    }
    void pollActiveRuns();
    const id = setInterval(() => void pollActiveRuns(), 4000);
    return () => clearInterval(id);
  }, [isStreaming, swarmRunning, pollActiveRuns]);

  const { taskRows, taskSourceKey, hasRunningTasks, isSwarmSource } = useMemo<{
    taskRows: TaskRow[];
    taskSourceKey: string;
    hasRunningTasks: boolean;
    isSwarmSource: boolean;
  }>(() => {
    if (activeSwarmRun && (activeSwarmRun.stages?.length || activeSwarmRun.workers.length > 0 || (activeSwarmRun.plan?.length ?? 0) > 0)) {
      const rows: TaskRow[] = [];
      if (activeSwarmRun.stages && activeSwarmRun.stages.length > 0) {
        for (const st of activeSwarmRun.stages) {
          rows.push({
            id: `stg-${st.index}`,
            label: `Stage ${st.index + 1} · ${st.label}`,
            status:
              st.status === "done"
                ? "done"
                : st.status === "failed"
                  ? "error"
                  : st.status === "running"
                    ? "working"
                    : "pending",
            badge: st.durationMs > 0 ? `${(st.durationMs / 1000).toFixed(1)}s` : st.mode.replace("_", " "),
          });
        }
      } else if (activeSwarmRun.workers.length > 0) {
        for (const w of activeSwarmRun.workers) {
          rows.push({
            id: `sw-${w.workerId}`,
            label: w.taskTitle || w.role || w.model.model,
            status:
              w.status === "done"
                ? "done"
                : w.status === "failed" || w.status === "cancelled"
                  ? "error"
                  : w.status === "running"
                    ? "working"
                    : "pending",
            badge: w.model.label || w.model.model,
          });
        }
      } else if (activeSwarmRun.plan) {
        for (const st of activeSwarmRun.plan) {
          rows.push({
            id: `pl-${st.id}`,
            label: st.title,
            status: activeSwarmRun.status === "completed" ? "done" : "working",
            badge: st.role,
          });
        }
      }
      const running =
        activeSwarmRun.status === "running" || rows.some((r) => r.status === "working");
      return {
        taskRows: rows,
        taskSourceKey: `swarm:${activeSwarmRun.runId}`,
        hasRunningTasks: running,
        isSwarmSource: true,
      };
    }

    if (todos && todos.length > 0) {
      const rows: TaskRow[] = todos.map((td, idx) => ({
        id: td.id || `todo-${idx}`,
        label: td.title,
        status:
          td.status === "done" || td.status === "completed"
            ? "done"
            : td.status === "in_progress"
              ? "working"
              : td.status === "blocked" || td.status === "failed"
                ? "error"
                : "pending",
      }));
      const running = isStreaming || rows.some((r) => r.status === "working");
      return {
        taskRows: rows,
        taskSourceKey: `todos:${todos.map((t) => `${t.id}:${t.status}`).join(",")}`,
        hasRunningTasks: running,
        isSwarmSource: false,
      };
    }

    if (latestSteps && latestSteps.length > 0) {
      const deduped: TaskRow[] = [];
      for (let i = 0; i < latestSteps.length; i++) {
        const s = latestSteps[i];
        const status: TaskRow["status"] =
          s.status === "done"
            ? "done"
            : s.status === "failed" || s.status === "rejected" || s.status === "undone"
              ? "error"
              : "working";
        const label = stepLabel(s);
        const prev = deduped[deduped.length - 1];
        if (prev && prev.label === label && prev.status === status) continue;
        deduped.push({
          id: s.id || `st-${i}`,
          label,
          status,
          badge: s.status === "pending_approval" ? "approval" : undefined,
        });
      }
      const visible = deduped.slice(-8);
      const running = isStreaming || visible.some((r) => r.status === "working");
      return {
        taskRows: visible,
        taskSourceKey: `steps:${latestSteps[0]?.id || ""}:${latestSteps.length}`,
        hasRunningTasks: running,
        isSwarmSource: false,
      };
    }

    if (activeRuns.length > 0) {
      const rows: TaskRow[] = activeRuns.map((r) => ({
        id: r.turnId,
        label: r.model ? `Running ${r.model}` : `Running turn ${r.turnId.slice(0, 8)}`,
        status: "working",
      }));
      return {
        taskRows: rows,
        taskSourceKey: `active:${activeRuns.map((r) => r.turnId).join(",")}`,
        hasRunningTasks: true,
        isSwarmSource: false,
      };
    }

    return { taskRows: [], taskSourceKey: "", hasRunningTasks: false, isSwarmSource: false };
  }, [activeSwarmRun, todos, latestSteps, isStreaming, activeRuns]);

  useEffect(() => {
    if (hasRunningTasks) {
      setTasksCollapsed(false);
    }
  }, [hasRunningTasks, taskSourceKey]);

  const hasIncompleteTodos = Boolean(todos?.some((t) => t.status !== "completed" && t.status !== "done"));
  const showTasks = taskRows.length > 0 && (hasRunningTasks || hasIncompleteTodos) && dismissedKey !== taskSourceKey;
  const { totalAdd, totalDel } = useMemo(() => {
    let add = 0;
    let del = 0;
    for (const c of gitChanges) {
      add += c.additions || 0;
      del += c.deletions || 0;
    }
    return { totalAdd: add, totalDel: del };
  }, [gitChanges]);
  const showGit = Boolean(workspacePath) && gitChanges.length > 0;
  const showGoal = Boolean(activeGoal);

  if (!showTasks && !showGit && !showGoal) return null;

  return (
    <div className="relative z-10 mb-3 flex flex-col gap-1.5">
      {showGoal && activeGoal && (
        <div className="rounded-xl border border-white/[0.08] bg-[#0d0d11]/95 px-3.5 py-2 text-[12px] shadow-[0_8px_24px_-12px_rgba(0,0,0,0.9)]">
          <div className="flex items-center justify-between gap-2">
            <button
              type="button"
              onClick={() => setGoalExpanded((v) => !v)}
              className="flex min-w-0 items-center gap-2 text-left text-zinc-200 hover:text-white cursor-pointer"
            >
              {goalExpanded ? <ChevronDown size={12} className="text-zinc-500" /> : <ChevronRight size={12} className="text-zinc-500" />}
              <span
                className={cn(
                  "size-2 shrink-0 rounded-full",
                  activeGoal.status === "achieved"
                    ? "bg-emerald-400"
                    : activeGoal.status === "paused"
                      ? "bg-amber-400"
                      : "animate-pulse bg-sky-400",
                )}
              />
              <span className="truncate font-medium">Goal: {activeGoal.title}</span>
              <span className="shrink-0 font-mono text-[10px] text-zinc-500">
                iter {activeGoal.iteration}/{activeGoal.maxAutoContinues}
              </span>
            </button>
            <div className="flex shrink-0 items-center gap-2 text-[10.5px]">
              {onEditGoal && (
                <button
                  type="button"
                  onClick={() => onEditGoal(activeGoal)}
                  className="text-zinc-400 hover:text-white cursor-pointer"
                >
                  Edit
                </button>
              )}
              {activeGoal.status !== "achieved" && onTogglePauseGoal && (
                <button
                  type="button"
                  onClick={() => onTogglePauseGoal(activeGoal)}
                  className="text-zinc-400 hover:text-white cursor-pointer"
                >
                  {activeGoal.status === "paused" ? "Resume" : "Pause"}
                </button>
              )}
              {onClearGoal && (
                <button
                  type="button"
                  aria-label="Clear goal"
                  onClick={() => onClearGoal(activeGoal)}
                  className="rounded p-0.5 text-zinc-500 hover:bg-white/[0.08] hover:text-zinc-200 cursor-pointer"
                >
                  <X size={12} />
                </button>
              )}
            </div>
          </div>
          {goalExpanded && (
            <div className="mt-2 space-y-1 border-t border-white/[0.06] pt-2 text-[11px]">
              {activeGoal.criteria.map((c) => (
                <div key={c.id} className="flex items-start gap-1.5 text-zinc-400">
                  <span className={c.met ? "text-emerald-400" : "text-zinc-600"}>{c.met ? "✓" : "○"}</span>
                  <span className={c.met ? "text-zinc-300" : "text-zinc-400"}>{c.text}</span>
                </div>
              ))}
              {activeGoal.verifyCommand && (
                <div className="font-mono text-[10px] text-zinc-500">
                  verify: <span className="text-zinc-300">{activeGoal.verifyCommand}</span>
                </div>
              )}
              {activeGoal.lastVerdict && (
                <div className="text-[10.5px] text-zinc-400">
                  {activeGoal.lastVerdict.summary} ({activeGoal.lastVerdict.confidence}% confidence)
                </div>
              )}
            </div>
          )}
        </div>
      )}
      {showTasks && (
        taskRows.length === 1 && !isSwarmSource && hasRunningTasks ? (
          <div className="flex items-center justify-between gap-3 rounded-xl border border-white/[0.08] bg-[#0d0d11]/95 px-3.5 py-2 text-[12px] shadow-[0_8px_24px_-12px_rgba(0,0,0,0.9)]">
            <div className="flex min-w-0 items-center gap-2.5">
              <span className="flex w-4 shrink-0 items-center justify-center">
                <LatticeLoader
                  status="working"
                  pattern="orbit"
                  grid={3}
                  shape="round"
                  cellSize={3.5}
                  gap={1.5}
                  color="#fafafa"
                  idleOpacity={0.22}
                  glow
                  hideLabel
                  showTimer={false}
                />
              </span>
              <span className="min-w-0 flex-1 truncate font-medium text-zinc-100">
                <TextShimmer>{taskRows[0].label}</TextShimmer>
              </span>
            </div>
            <span className="shrink-0 font-mono text-[10px] text-zinc-400">1 task</span>
          </div>
        ) : (
        <div className="rounded-xl border border-white/[0.08] bg-[#0d0d11]/95 px-3.5 py-2.5 text-[12px] shadow-[0_8px_24px_-12px_rgba(0,0,0,0.9)]">
          <div className="flex items-center justify-between gap-2">
            <button
              type="button"
              onClick={() => setTasksCollapsed((v) => !v)}
              className="flex min-w-0 items-center gap-1.5 text-left text-[11px] font-medium text-zinc-400 hover:text-zinc-200 cursor-pointer"
            >
              {tasksCollapsed ? <ChevronRight size={12} /> : <ChevronDown size={12} />}
              <span className="truncate">
                {hasRunningTasks ? "Tasks running" : "Tasks completed"} ·{" "}
                {taskRows.filter((r) => r.status === "done").length}/{taskRows.length}
              </span>
            </button>
            <div className="flex shrink-0 items-center gap-1.5">
              {isSwarmSource && activeSwarmRun?.routing && (
                <span className="rounded-md bg-red-500/12 px-1.5 py-0.5 font-mono text-[9.5px] text-red-200">
                  auto → {activeSwarmRun.routing.chosenMode.replace("_", " ")}
                </span>
              )}
              {isSwarmSource && onOpenSwarm && (
                <button
                  type="button"
                  onClick={onOpenSwarm}
                  className="inline-flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-1.5 py-0.5 text-[10px] text-zinc-300 hover:bg-white/[0.1] hover:text-white cursor-pointer"
                >
                  <Layers size={10} className="text-red-400" />
                  Swarm
                </button>
              )}
              {!hasRunningTasks && (
                <button
                  type="button"
                  aria-label="Dismiss completed tasks"
                  onClick={() => setDismissedKey(taskSourceKey)}
                  className="rounded p-0.5 text-zinc-500 hover:bg-white/[0.08] hover:text-zinc-200 cursor-pointer"
                >
                  <X size={12} />
                </button>
              )}
            </div>
          </div>

          {!tasksCollapsed && (
            <div className="mt-2 flex flex-col gap-1.5">
              {taskRows.map((row) => (
                <div key={row.id} className="flex items-center gap-2.5 leading-snug">
                  <span className="flex w-4 shrink-0 items-center justify-center">
                    {row.status === "done" && (
                      <CheckCircle2 size={14} className="text-zinc-400" strokeWidth={1.8} />
                    )}
                    {row.status === "working" && (
                      <LatticeLoader
                        status="working"
                        pattern="orbit"
                        grid={3}
                        shape="round"
                        cellSize={3.5}
                        gap={1.5}
                        color="#fafafa"
                        idleOpacity={0.22}
                        glow
                        hideLabel
                        showTimer={false}
                      />
                    )}
                    {row.status === "error" && (
                      <XCircle size={14} className="text-red-400/90" strokeWidth={1.8} />
                    )}
                    {row.status === "pending" && (
                      <span className="size-2 rounded-full border border-white/25" />
                    )}
                  </span>
                  <span
                    className={cn(
                      "min-w-0 flex-1 truncate",
                      row.status === "working"
                        ? "font-medium text-zinc-100"
                        : row.status === "error"
                          ? "text-red-300/80"
                          : "text-zinc-400",
                    )}
                  >
                    {row.status === "working" ? (
                      <TextShimmer>{row.label}</TextShimmer>
                    ) : (
                      row.label
                    )}
                  </span>
                  {row.badge && (
                    <span className="shrink-0 rounded bg-white/[0.06] px-1.5 py-0.5 font-mono text-[9.5px] text-zinc-400">
                      {row.badge}
                    </span>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
        )
      )}

      {showGit && (
        <div className="rounded-xl border border-white/[0.08] bg-[#0d0d11]/95 shadow-[0_8px_24px_-12px_rgba(0,0,0,0.9)]">
          {gitExpanded && (
            <div className="max-h-48 overflow-y-auto border-b border-white/[0.08] px-2.5 py-2">
              <div className="mb-1 flex items-center justify-between px-1 text-[10px] uppercase tracking-wider text-zinc-500">
                <span>Modified files</span>
                <button
                  type="button"
                  onClick={() => void fetchGitChanges()}
                  title="Refresh git status"
                  className="rounded p-0.5 text-zinc-400 hover:bg-white/[0.08] hover:text-white cursor-pointer"
                >
                  <RefreshCw size={11} className={gitRefreshing ? "animate-spin" : ""} />
                </button>
              </div>
              <div className="flex flex-col gap-0.5">
                {gitChanges.map((entry) => {
                  const meta = statusMeta(entry.status);
                  return (
                    <button
                      key={entry.path}
                      type="button"
                      onClick={() => onOpenFile?.(entry.path)}
                      className="flex w-full items-center gap-2 rounded-lg px-1.5 py-1 text-left font-mono text-[11px] hover:bg-white/[0.06] cursor-pointer"
                    >
                      <span className={cn("w-3 shrink-0 text-center font-semibold", meta.cls)}>
                        {meta.code}
                      </span>
                      <span className="min-w-0 flex-1 truncate text-zinc-200">{entry.path}</span>
                      <span className="shrink-0 tabular-nums text-[10.5px]">
                        <span className="text-emerald-400">+{entry.additions || 0}</span>{" "}
                        <span className="text-red-400">-{entry.deletions || 0}</span>
                      </span>
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          <div className="flex items-center justify-between gap-2 px-3.5 py-2">
            <button
              type="button"
              onClick={() => setGitExpanded((v) => !v)}
              className="flex min-w-0 items-center gap-2 text-left text-[12.5px] text-zinc-200 hover:text-white cursor-pointer"
            >
              <span className="font-medium">
                {gitChanges.length} file{gitChanges.length === 1 ? "" : "s"} changed
              </span>
              <span className="font-mono text-[12px] tabular-nums">
                <span className="text-emerald-400">+{totalAdd}</span>{" "}
                <span className="text-red-400">-{totalDel}</span>
              </span>
              <ChevronRight
                size={13}
                className={cn(
                  "shrink-0 text-zinc-400 transition-transform duration-150",
                  gitExpanded && "rotate-90",
                )}
              />
            </button>

            {onReviewDiff && (
              <button
                type="button"
                onClick={onReviewDiff}
                className="flex shrink-0 items-center gap-1.5 rounded-xl border border-white/[0.12] bg-white/[0.04] px-3 py-1 text-[12px] font-medium text-zinc-200 transition-colors hover:border-white/[0.22] hover:bg-white/[0.1] hover:text-white cursor-pointer"
              >
                <FileDiff size={13} strokeWidth={1.8} />
                Review
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
