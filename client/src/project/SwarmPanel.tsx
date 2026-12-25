import { useEffect, useState } from "react";
import {
  AlertTriangle,
  CalendarClock,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  FileCode2,
  Flame,
  GitBranch,
  GitFork,
  Layers,
  Play,
  Plus,
  RefreshCw,
  Scale,
  Send,
  ShieldAlert,
  Sparkles,
  Square,
  Trash2,
  Trophy,
  Workflow,
  Wrench,
  X,
  XCircle,
} from "lucide-react";
import LatticeLoader from "@/components/LatticeLoader";
import { SmoothDisclosure, SpringHighlight, TextShimmer } from "@/components/ui/MotionPrimitives";
import HunkReviewModal from "@/project/HunkReviewModal";
import { OpenBenchSection, PRWorkflowBar, SingularityHubSection, WorkflowsTab } from "@/project/ApexStudio";
import { cn } from "@/lib/utils";

export type SwarmModelSpec = {
  id?: string;
  label?: string;
  provider: string;
  model: string;
  role?: string;
};

export type SwarmWorker = {
  workerId: string;
  model: SwarmModelSpec;
  role: string;
  taskTitle: string;
  taskPrompt: string;
  status: "pending" | "running" | "done" | "failed" | "cancelled";
  output: string;
  error?: string;
  durationMs: number;
  toolCalls: number;
  worktreeName?: string;
  diffPatch?: string;
  diffSummary?: string;
  verifyCmd?: string;
  verifyPassed?: boolean;
  verifyOutput?: string;
  round?: number;
  failoverFrom?: string;
  winner?: boolean;
  applied?: boolean;
  score?: number;
  rewardScore?: number;
  rewardNotes?: string[];
  generation?: number;
  temperature?: number;
};

export type SwarmEvolution = {
  generations: number;
  candidatesRun: number;
  verifiedCount: number;
  bestScore: number;
  improvedByEvolution: boolean;
  escalated?: boolean;
  shortCircuited?: boolean;
};

type ReflexionLessonRow = {
  id: string;
  pattern: string;
  mistake: string;
  fixRule: string;
  verifyCmd?: string;
  model?: string;
  wins: number;
  updatedAt?: string;
};

type TrajectoryStats = {
  count: number;
  dpoPairs: number;
  verifiedCount: number;
};

export type SwarmConsensus = {
  agreementPct: number;
  scores: Record<string, number>;
  winnerId?: string;
  agreements?: string[];
  conflicts?: string[];
};

export type SwarmBoardMessage = {
  id: string;
  at: string;
  from: string;
  role: string;
  kind: string;
  content: string;
};

export type SwarmStageState = {
  index: number;
  mode: string;
  label: string;
  status: "pending" | "running" | "done" | "failed";
  durationMs: number;
  summary?: string;
};

export type SwarmHardening = {
  rounds: number;
  attacksCaught: number;
  hardened: boolean;
};

export type SwarmContract = {
  contract: string;
  ownership?: Record<string, string[]>;
  contractPassed: boolean;
  conflictCount: number;
};

export type SwarmRouting = {
  chosenMode: string;
  chosenStages?: { mode: string; label?: string }[];
  confidence: number;
  reason: string;
  signals?: string[];
};

type LeaderboardRow = {
  key: string;
  provider: string;
  model: string;
  label: string;
  runs: number;
  wins: number;
  avgCouncilScore: number;
  verifyPasses: number;
  verifyFails: number;
  avgDurationMs: number;
  winRatePct: number;
  reliabilityPct: number;
  compositeScore: number;
};

type ScheduledTaskRow = {
  id: string;
  name: string;
  workspacePath?: string;
  prompt: string;
  mode: string;
  everyMinutes: number;
  enabled: boolean;
  executeLive?: boolean;
  lastRunAt?: string;
  nextRunAt?: string;
  lastStatus?: string;
  lastSummary?: string;
  lastReportPath?: string;
  runCount?: number;
};

export type SwarmRun = {
  runId: string;
  mode: string;
  prompt: string;
  workspacePath?: string;
  status: "running" | "completed" | "failed" | "cancelled";
  startedAt: string;
  finishedAt?: string;
  durationMs: number;
  isolateWorktrees: boolean;
  autoVerify: boolean;
  coordinator: SwarmModelSpec;
  plan?: { id: string; title: string; role: string; prompt: string; workerId?: string }[];
  workers: SwarmWorker[];
  board: SwarmBoardMessage[];
  synthesis: string;
  winnerId?: string;
  appliedWorkerId?: string;
  consensus?: SwarmConsensus;
  stages?: SwarmStageState[];
  hardening?: SwarmHardening;
  contract?: SwarmContract;
  routing?: SwarmRouting;
  evolution?: SwarmEvolution;
  error?: string;
};

type CompareFile = {
  path: string;
  conflict: boolean;
  workers: { workerId: string; label: string; additions: number; deletions: number }[];
};

type Props = {
  workspacePath?: string;
  activeRun: SwarmRun | null;
  onSelectRun?: (run: SwarmRun) => void;
  onClose?: () => void;
  standalone?: boolean;
};

function statusTextClass(status: string) {
  switch (status) {
    case "running": return "text-sky-300";
    case "completed":
    case "done": return "text-emerald-300";
    case "failed": return "text-red-300";
    case "cancelled": return "text-amber-300";
    default: return "text-zinc-400";
  }
}

export default function SwarmPanel({ workspacePath, activeRun, onSelectRun, onClose, standalone }: Props) {
  const [recentRuns, setRecentRuns] = useState<SwarmRun[]>([]);
  const [expandedDiff, setExpandedDiff] = useState<Record<string, boolean>>({});
  const [expandedOutput, setExpandedOutput] = useState<Record<string, boolean>>({});
  const [applyingId, setApplyingId] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState("");
  const [stopping, setStopping] = useState(false);
  const [compareFiles, setCompareFiles] = useState<CompareFile[]>([]);
  const [conflictCount, setConflictCount] = useState(0);
  const [showCompare, setShowCompare] = useState(false);
  const [showContract, setShowContract] = useState(false);
  const [view, setView] = useState<"live" | "leaderboard" | "schedules" | "forge" | "workflows">("live");
  const [lbRows, setLbRows] = useState<LeaderboardRow[]>([]);
  const [schedules, setSchedules] = useState<ScheduledTaskRow[]>([]);
  const [lessons, setLessons] = useState<ReflexionLessonRow[]>([]);
  const [trajStats, setTrajStats] = useState<TrajectoryStats>({ count: 0, dpoPairs: 0, verifiedCount: 0 });
  const [newLessonRule, setNewLessonRule] = useState("");
  const [newLessonMistake, setNewLessonMistake] = useState("");
  const [lessonBusy, setLessonBusy] = useState(false);
  const [hunkReviewPatch, setHunkReviewPatch] = useState<string | null>(null);
  const [obsMetrics, setObsMetrics] = useState<Record<string, any> | null>(null);
  const [pairCode, setPairCode] = useState("");
  const [secretCount, setSecretCount] = useState(0);
  const [schedName, setSchedName] = useState("");
  const [schedPrompt, setSchedPrompt] = useState("");
  const [schedEvery, setSchedEvery] = useState(60);
  const [schedMode, setSchedMode] = useState("auto");
  const [schedLive, setSchedLive] = useState(false);
  const [schedReport, setSchedReport] = useState<{ id: string; content: string } | null>(null);
  const [schedBusy, setSchedBusy] = useState(false);
  const [apexProfilesCount, setApexProfilesCount] = useState(0);
  const [apexRemoteHosts, setApexRemoteHosts] = useState<{ id: string; label: string; host: string }[]>([]);
  const [apexBenchTasksCount, setApexBenchTasksCount] = useState(0);
  const [mcpCopied, setMcpCopied] = useState(false);
  const [steerInput, setSteerInput] = useState("");
  const [steering, setSteering] = useState(false);
  const [forkWorkerId, setForkWorkerId] = useState<string | null>(null);
  const [forkOptions, setForkOptions] = useState<SwarmModelSpec[]>([]);
  const [forking, setForking] = useState(false);

  const loadRuns = async () => {
    try {
      const qs = workspacePath ? `?workspace=${encodeURIComponent(workspacePath)}` : "";
      const resp = await fetch(`/api/agent/orchestrate/runs${qs}`);
      if (!resp.ok) return;
      const data = (await resp.json()) as { runs?: SwarmRun[] };
      if (Array.isArray(data.runs)) setRecentRuns(data.runs);
    } catch {
      /* ignore */
    }
  };

  const loadLeaderboard = async () => {
    try {
      const qs = workspacePath ? `?workspace=${encodeURIComponent(workspacePath)}` : "";
      const resp = await fetch(`/api/agent/orchestrate/leaderboard${qs}`);
      if (!resp.ok) return;
      const data = (await resp.json()) as { rows?: LeaderboardRow[] };
      if (Array.isArray(data.rows)) setLbRows(data.rows);
    } catch { /* ignore */ }
  };

  const loadSchedules = async () => {
    try {
      const resp = await fetch("/api/agent/schedules");
      if (!resp.ok) return;
      const data = (await resp.json()) as { schedules?: ScheduledTaskRow[] };
      if (Array.isArray(data.schedules)) setSchedules(data.schedules);
    } catch { /* ignore */ }
  };

  const createSchedule = async () => {
    if (!schedName.trim() || !schedPrompt.trim()) return;
    setSchedBusy(true);
    setActionMsg("");
    try {
      const resp = await fetch("/api/agent/schedules", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: schedName.trim(),
          prompt: schedPrompt.trim(),
          mode: schedMode,
          everyMinutes: Math.max(5, Number(schedEvery) || 60),
          workspacePath: workspacePath || "",
          executeLive: schedLive,
          enabled: true,
        }),
      });
      if (resp.ok) {
        setSchedName("");
        setSchedPrompt("");
        setActionMsg("Schedule saved.");
        await loadSchedules();
      } else {
        setActionMsg("Failed to save schedule.");
      }
    } finally {
      setSchedBusy(false);
    }
  };

  const runScheduleNow = async (id: string) => {
    setSchedBusy(true);
    try {
      const resp = await fetch("/api/agent/schedules/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ id }),
      });
      const data = await resp.json().catch(() => ({}));
      if (resp.ok) {
        setActionMsg(data.routing?.chosenMode ? `Routed to ${data.routing.chosenMode}.` : "Schedule triggered.");
        await loadSchedules();
      } else {
        setActionMsg(data.error || "Failed to trigger schedule.");
      }
    } finally {
      setSchedBusy(false);
    }
  };

  const toggleScheduleReport = async (id: string) => {
    if (schedReport?.id === id) {
      setSchedReport(null);
      return;
    }
    try {
      const resp = await fetch(`/api/agent/schedules/report?id=${encodeURIComponent(id)}`);
      if (!resp.ok) {
        setActionMsg("No report saved yet for this schedule.");
        return;
      }
      const d = await resp.json();
      setSchedReport({ id, content: String(d.content || "") });
    } catch { /* ignore */ }
  };

  const deleteSchedule = async (id: string) => {
    try {
      const resp = await fetch(`/api/agent/schedules?id=${encodeURIComponent(id)}`, { method: "DELETE" });
      if (resp.ok) await loadSchedules();
    } catch { /* ignore */ }
  };

  const copyMcpConfig = async () => {
    try {
      const resp = await fetch("/api/mcp/config");
      if (!resp.ok) {
        setActionMsg("Could not fetch MCP config.");
        return;
      }
      const data = await resp.json();
      await navigator.clipboard.writeText(JSON.stringify(data.config || data, null, 2));
      setMcpCopied(true);
      setActionMsg("Copied native Crypton MCP config to clipboard.");
      setTimeout(() => setMcpCopied(false), 1800);
    } catch {
      setActionMsg("Clipboard copy failed.");
    }
  };

  const loadForgeData = async () => {
    const qs = workspacePath ? `?workspace=${encodeURIComponent(workspacePath)}` : "";
    try {
      const [r1, r2, r3, r4, r5, r6, r7] = await Promise.all([
        fetch(`/api/agent/reflexion${qs}`),
        fetch(`/api/agent/trajectories${qs}`),
        fetch("/api/observability/metrics"),
        fetch("/api/secrets"),
        fetch("/api/agent/open-bench/profiles"),
        fetch("/api/remote/hosts"),
        fetch("/api/agent/open-bench/tasks"),
      ]);
      if (r1.ok) {
        const d1 = (await r1.json()) as { lessons?: ReflexionLessonRow[] };
        if (Array.isArray(d1.lessons)) setLessons(d1.lessons);
      }
      if (r2.ok) {
        const d2 = (await r2.json()) as Partial<TrajectoryStats>;
        setTrajStats({
          count: Number(d2.count) || 0,
          dpoPairs: Number(d2.dpoPairs) || 0,
          verifiedCount: Number(d2.verifiedCount) || 0,
        });
      }
      if (r3.ok) {
        setObsMetrics(await r3.json());
      }
      if (r4.ok) {
        const d4 = await r4.json();
        setSecretCount(Array.isArray(d4.secrets) ? d4.secrets.length : 0);
      }
      if (r5.ok) {
        const d5 = await r5.json();
        setApexProfilesCount(Array.isArray(d5.profiles) ? d5.profiles.length : 0);
      }
      if (r6.ok) {
        const d6 = await r6.json();
        setApexRemoteHosts(Array.isArray(d6.hosts) ? d6.hosts : []);
      }
      if (r7.ok) {
        const d7 = await r7.json();
        setApexBenchTasksCount(Array.isArray(d7.tasks) ? d7.tasks.length : 0);
      }
    } catch { /* ignore */ }
  };

  const generateMobilePair = async () => {
    try {
      const resp = await fetch("/api/mobile/pair", { method: "POST" });
      if (resp.ok) {
        const d = await resp.json();
        setPairCode(String(d.code || ""));
        setActionMsg(`Mobile pair code ready: ${d.code}`);
      }
    } catch { /* ignore */ }
  };

  const addLesson = async () => {
    if (!newLessonRule.trim()) return;
    setLessonBusy(true);
    try {
      const resp = await fetch("/api/agent/reflexion", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          workspace: workspacePath || "",
          pattern: newLessonMistake.trim() || newLessonRule.trim(),
          mistake: newLessonMistake.trim(),
          fixRule: newLessonRule.trim(),
        }),
      });
      if (resp.ok) {
        setNewLessonRule("");
        setNewLessonMistake("");
        setActionMsg("Reflexion lesson saved.");
        await loadForgeData();
      }
    } finally {
      setLessonBusy(false);
    }
  };

  const deleteLesson = async (id: string) => {
    const qs = new URLSearchParams({ id });
    if (workspacePath) qs.set("workspace", workspacePath);
    try {
      const resp = await fetch(`/api/agent/reflexion?${qs.toString()}`, { method: "DELETE" });
      if (resp.ok) await loadForgeData();
    } catch { /* ignore */ }
  };

  const exportTrajectories = (format: "dpo" | "sft") => {
    const qs = new URLSearchParams({ format });
    if (workspacePath) qs.set("workspace", workspacePath);
    const a = document.createElement("a");
    a.href = `/api/agent/trajectories/export?${qs.toString()}`;
    a.download = `crypton-${format}.jsonl`;
    document.body.appendChild(a);
    a.click();
    a.remove();
  };

  useEffect(() => {
    void loadRuns();
    if (view === "leaderboard") void loadLeaderboard();
    if (view === "schedules") void loadSchedules();
    if (view === "forge") void loadForgeData();
  }, [workspacePath, activeRun?.runId, activeRun?.status, view]);

  const sendSteer = async () => {
    const msg = steerInput.trim();
    if (!activeRun || activeRun.status !== "running" || !msg) return;
    setSteering(true);
    try {
      const resp = await fetch("/api/agent/orchestrate/steer", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ runId: activeRun.runId, message: msg }),
      });
      if (resp.ok) {
        setSteerInput("");
        setActionMsg("Steering directive sent.");
      } else {
        setActionMsg("Failed to steer swarm.");
      }
    } finally {
      setSteering(false);
    }
  };

  const openForkPicker = async (workerId: string) => {
    if (forkWorkerId === workerId) {
      setForkWorkerId(null);
      return;
    }
    setForkWorkerId(workerId);
    if (forkOptions.length === 0) {
      try {
        const resp = await fetch("/api/agent/orchestrate/presets");
        const data = await resp.json().catch(() => ({}));
        if (Array.isArray(data.ready)) setForkOptions(data.ready as SwarmModelSpec[]);
      } catch { /* ignore */ }
    }
  };

  const runFork = async (workerId: string, modelSpec: SwarmModelSpec) => {
    if (!run) return;
    setForking(true);
    setActionMsg("");
    try {
      const resp = await fetch("/api/agent/orchestrate/fork", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ runId: run.runId, workerId, model: modelSpec }),
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        setActionMsg(data.error || "Fork failed.");
        return;
      }
      setActionMsg(`Forked ${workerId} with ${modelSpec.label || modelSpec.model}.`);
      setForkWorkerId(null);
      if (data.run && onSelectRun) onSelectRun(data.run as SwarmRun);
      void loadRuns();
      if (view === "leaderboard") void loadLeaderboard();
    } finally {
      setForking(false);
    }
  };

  const run = activeRun || recentRuns[0] || null;
  const diffWorkersCount = run ? run.workers.filter((w) => Boolean(w.diffPatch?.trim())).length : 0;

  useEffect(() => {
    if (!run || diffWorkersCount < 2) {
      setCompareFiles([]);
      setConflictCount(0);
      return;
    }
    let cancelled = false;
    fetch("/api/agent/orchestrate/compare", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ runId: run.runId }),
    })
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (cancelled || !d) return;
        setCompareFiles(Array.isArray(d.files) ? d.files : []);
        setConflictCount(Number(d.conflictCount) || 0);
      })
      .catch(() => {});
    return () => { cancelled = true; };
  }, [run?.runId, run?.status, diffWorkersCount]);

  const stopSwarm = async () => {
    if (!activeRun || activeRun.status !== "running") return;
    setStopping(true);
    setActionMsg("");
    try {
      const resp = await fetch("/api/agent/orchestrate/cancel", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ runId: activeRun.runId }),
      });
      setActionMsg(resp.ok ? "Stop signal sent." : "Failed to stop swarm.");
    } finally {
      setStopping(false);
    }
  };

  const applyWorkerPatch = async (workerId: string) => {
    if (!run) return;
    setApplyingId(workerId);
    setActionMsg("");
    try {
      const resp = await fetch("/api/agent/orchestrate/apply", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ runId: run.runId, workerId, cleanup: true }),
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        setActionMsg(data.error || "Failed to apply patch.");
        return;
      }
      setActionMsg(`Applied ${workerId} patch and cleaned worktrees.`);
      if (data.run && onSelectRun) onSelectRun(data.run as SwarmRun);
      void loadRuns();
    } finally {
      setApplyingId(null);
    }
  };

  const maxDur = run ? Math.max(1, ...run.workers.map((w) => w.durationMs || 0)) : 1;

  return (
    <div className="flex h-full w-full min-h-0 min-w-0 flex-1 flex-col bg-[#0c0c0f] text-zinc-200">
      {/* Header strip */}
      <div className="flex items-center justify-between border-b border-white/[0.06] px-3.5 py-2.5">
        <div className="flex min-w-0 items-center gap-2">
          <Layers size={14} className="shrink-0 text-red-400" />
          <span className="truncate text-[12px] font-semibold text-white">Swarm Studio</span>
          {run && (
            <span className={cn("text-[10.5px] font-medium capitalize", statusTextClass(run.status))}>
              · {run.status}
            </span>
          )}
        </div>
        <div className="flex items-center gap-1">
          {run?.status === "running" && (
            <button
              type="button"
              onClick={() => void stopSwarm()}
              disabled={stopping}
              className="flex items-center gap-1 border-0 bg-transparent px-2 py-1 text-[10.5px] font-medium text-red-300 hover:text-red-200 cursor-pointer"
            >
              <Square size={9.5} />
              Stop
            </button>
          )}
          <button
            type="button"
            onClick={() => void copyMcpConfig()}
            title="Copy native Crypton MCP server JSON config"
            className="inline-flex items-center gap-1 border-0 bg-transparent px-1.5 py-1 text-[10.5px] font-medium text-zinc-400 hover:text-white cursor-pointer"
          >
            {mcpCopied ? <CheckCircle2 size={11.5} className="text-emerald-400" /> : <Copy size={11.5} />}
            <span className="hidden sm:inline">{mcpCopied ? "Copied" : "Copy MCP"}</span>
          </button>
          <button
            type="button"
            onClick={() => void loadRuns()}
            title="Refresh runs"
            className="border-0 bg-transparent p-1 text-zinc-400 hover:text-white cursor-pointer"
          >
            <RefreshCw size={12.5} />
          </button>
          {standalone && onClose && (
            <button
              type="button"
              onClick={onClose}
              aria-label="Close Swarm Studio"
              className="border-0 bg-transparent p-1 text-zinc-400 hover:text-white cursor-pointer"
            >
              <X size={13.5} />
            </button>
          )}
        </div>
      </div>

      {/* Borderless Live | Leaderboard | Schedules | Forge | Workflows switcher */}
      <div className="flex items-center gap-3.5 border-b border-white/[0.06] px-3.5 text-[11px] overflow-x-auto">
        {(["live", "leaderboard", "schedules", "forge", "workflows"] as const).map((tab) => (
          <button
            key={tab}
            type="button"
            onClick={() => setView(tab)}
            className={cn(
              "relative shrink-0 border-0 bg-transparent py-2 font-medium capitalize transition-colors cursor-pointer",
              view === tab ? "text-white" : "text-zinc-500 hover:text-zinc-200",
            )}
          >
            {tab === "leaderboard" ? "Leaderboard" : tab === "schedules" ? "Schedules" : tab === "forge" ? "Forge" : tab === "workflows" ? "Workflows" : "Live Swarm"}
            {view === tab && (
              <SpringHighlight
                layoutId="swarm-view-tab"
                className="absolute inset-x-0 bottom-0 h-[1.5px] bg-[var(--accent,#ff5b50)]"
              />
            )}
          </button>
        ))}
      </div>

      {/* Runs selector */}
      {view === "live" && recentRuns.length > 0 && (
        <div className="flex items-center gap-2 border-b border-white/[0.05] px-3.5 py-1.5">
          <span className="text-[9.5px] font-semibold uppercase tracking-wider text-zinc-500">Run</span>
          <select
            value={run?.runId || ""}
            onChange={(e) => {
              const found = recentRuns.find((r) => r.runId === e.target.value);
              if (found && onSelectRun) onSelectRun(found);
            }}
            className="min-w-0 flex-1 border-0 bg-transparent py-0.5 text-[11px] text-zinc-200 outline-none"
          >
            {recentRuns.map((r) => (
              <option key={r.runId} value={r.runId} className="bg-[#121216]">
                {r.mode} · {r.prompt.slice(0, 42)} ({r.status})
              </option>
            ))}
          </select>
        </div>
      )}

      {actionMsg && (
        <div className="border-b border-white/[0.06] px-3.5 py-1.5 text-[11px] text-emerald-300">
          {actionMsg}
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto">
        {view === "workflows" ? (
          <WorkflowsTab workspacePath={workspacePath} />
        ) : view === "forge" ? (
          <div className="flex flex-col text-[11px]">
            <OpenBenchSection />
            <SingularityHubSection workspacePath={workspacePath} />
            <div className="border-b border-white/[0.06] px-3.5 py-3">
              <div className="flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-orange-300">
                <Flame size={11.5} />
                Training Flywheel
              </div>
              <div className="mt-2 flex items-center justify-between gap-2 font-mono text-[10.5px] tabular-nums">
                <span className="text-zinc-400">Traces <strong className="text-zinc-100">{trajStats.count}</strong></span>
                <span className="text-zinc-400">Verified <strong className="text-emerald-300">{trajStats.verifiedCount}</strong></span>
                <span className="text-zinc-400">DPO <strong className="text-sky-300">{trajStats.dpoPairs}</strong></span>
              </div>
              <div className="mt-2.5 flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => exportTrajectories("dpo")}
                  disabled={trajStats.dpoPairs === 0}
                  className="inline-flex items-center gap-1 rounded-md bg-white/[0.07] px-2.5 py-1 text-[10.5px] font-medium text-zinc-100 hover:bg-white/[0.14] disabled:opacity-40 cursor-pointer"
                >
                  <Download size={11} /> Export DPO JSONL
                </button>
                <button
                  type="button"
                  onClick={() => exportTrajectories("sft")}
                  disabled={trajStats.count === 0}
                  className="inline-flex items-center gap-1 rounded-md bg-white/[0.07] px-2.5 py-1 text-[10.5px] font-medium text-zinc-100 hover:bg-white/[0.14] disabled:opacity-40 cursor-pointer"
                >
                  <Download size={11} /> Export SFT JSONL
                </button>
              </div>
              {obsMetrics && (
                <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 border-t border-white/[0.05] pt-2 font-mono text-[9.5px] text-zinc-400">
                  <span>RAM {obsMetrics.ramFreeGB}/{obsMetrics.ramTotalGB}G · Heap {obsMetrics.goHeapMB}M · {obsMetrics.goroutines}g</span>
                  <span>Vault {secretCount}</span>
                  <button
                    type="button"
                    onClick={() => void generateMobilePair()}
                    className="border-0 bg-transparent p-0 text-[9.5px] font-medium text-sky-300 hover:text-sky-200 cursor-pointer"
                  >
                    {pairCode ? `Pair: ${pairCode}` : "Pair mobile"}
                  </button>
                </div>
              )}
              <div className="mt-2 flex flex-wrap items-center justify-between gap-2 border-t border-white/[0.05] pt-2 font-mono text-[9.5px] text-zinc-400">
                <span>Apex: {apexProfilesCount} model profiles</span>
                <span>{apexBenchTasksCount} bench tasks</span>
                <span>{apexRemoteHosts.length} GPU host{apexRemoteHosts.length === 1 ? "" : "s"}</span>
              </div>
            </div>

            <div className="border-b border-white/[0.06] px-3.5 py-3 space-y-2">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-zinc-400">
                Reflexion Lessons · {lessons.length}
              </div>
              <input
                value={newLessonMistake}
                onChange={(e) => setNewLessonMistake(e.target.value)}
                placeholder="Mistake to avoid (optional)"
                className="w-full rounded-md border border-white/[0.08] bg-white/[0.03] px-2.5 py-1.5 text-[11px] text-zinc-100 placeholder:text-zinc-500 outline-none focus:border-white/[0.2]"
              />
              <div className="flex items-center gap-2">
                <input
                  value={newLessonRule}
                  onChange={(e) => setNewLessonRule(e.target.value)}
                  placeholder="Verified fix rule injected into open models…"
                  className="min-w-0 flex-1 rounded-md border border-white/[0.08] bg-white/[0.03] px-2.5 py-1.5 text-[11px] text-zinc-100 placeholder:text-zinc-500 outline-none focus:border-white/[0.2]"
                />
                <button
                  type="button"
                  disabled={lessonBusy || !newLessonRule.trim()}
                  onClick={() => void addLesson()}
                  className="inline-flex shrink-0 items-center gap-1 rounded-md bg-white/[0.1] px-2.5 py-1.5 text-[10.5px] font-medium text-white hover:bg-white/[0.18] disabled:opacity-40 cursor-pointer"
                >
                  <Plus size={11} /> Add
                </button>
              </div>
            </div>

            {lessons.length === 0 ? (
              <div className="px-6 py-10 text-center text-xs text-zinc-500">
                <div className="font-medium text-zinc-300">No Reflexion lessons yet</div>
                <p className="mt-1 text-[11px]">Run Best-of-N or Cascade recovery loops, or add a rule above.</p>
              </div>
            ) : (
              <div>
                {lessons.map((ls) => (
                  <div key={ls.id} className="border-b border-white/[0.045] px-3.5 py-2.5">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0 flex-1">
                        {ls.mistake && (
                          <div className="text-[10px] text-amber-300/90">Avoid: {ls.mistake}</div>
                        )}
                        <div className="mt-0.5 text-[11px] text-zinc-100">{ls.fixRule}</div>
                        <div className="mt-1 flex flex-wrap items-center gap-2 font-mono text-[9.5px] text-zinc-500">
                          <span>wins {ls.wins}</span>
                          {ls.verifyCmd && <span className="text-emerald-300/80">{ls.verifyCmd}</span>}
                        </div>
                      </div>
                      <button
                        type="button"
                        onClick={() => void deleteLesson(ls.id)}
                        title="Delete lesson"
                        className="border-0 bg-transparent p-0.5 text-zinc-500 hover:text-red-300 cursor-pointer"
                      >
                        <Trash2 size={11} />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : view === "schedules" ? (
          <div className="flex flex-col">
            <div className="border-b border-white/[0.06] px-3.5 py-3 space-y-2 text-[11px]">
              <div className="flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-400">
                <CalendarClock size={11.5} className="text-red-400" />
                New Recurring Task
              </div>
              <input
                value={schedName}
                onChange={(e) => setSchedName(e.target.value)}
                placeholder="Task name (e.g. Daily repo audit)"
                className="w-full rounded-md border border-white/[0.08] bg-white/[0.03] px-2.5 py-1.5 text-[11px] text-zinc-100 placeholder:text-zinc-500 outline-none focus:border-white/[0.2]"
              />
              <textarea
                value={schedPrompt}
                onChange={(e) => setSchedPrompt(e.target.value)}
                rows={2}
                placeholder="Prompt to route on schedule…"
                className="w-full resize-none rounded-md border border-white/[0.08] bg-white/[0.03] px-2.5 py-1.5 text-[11px] text-zinc-100 placeholder:text-zinc-500 outline-none focus:border-white/[0.2]"
              />
              <div className="flex items-center gap-2">
                <select
                  value={schedMode}
                  onChange={(e) => setSchedMode(e.target.value)}
                  className="rounded-md border border-white/[0.08] bg-[#141418] px-2 py-1 text-[10.5px] text-zinc-200 outline-none"
                >
                  <option value="auto">auto</option>
                  <option value="orchestrator">orchestrator</option>
                  <option value="cross_review">cross_review</option>
                  <option value="council">council</option>
                  <option value="red_blue">red_blue</option>
                  <option value="autopilot">autopilot</option>
                </select>
                <label className="flex items-center gap-1 text-[10.5px] text-zinc-400">
                  every
                  <input
                    type="number"
                    min={5}
                    max={10080}
                    value={schedEvery}
                    onChange={(e) => setSchedEvery(Number(e.target.value))}
                    className="w-14 rounded-md border border-white/[0.08] bg-white/[0.03] px-1.5 py-1 text-center font-mono text-[10.5px] text-zinc-100 outline-none"
                  />
                  min
                </label>
                <button
                  type="button"
                  disabled={schedBusy || !schedName.trim() || !schedPrompt.trim()}
                  onClick={() => void createSchedule()}
                  className="ml-auto inline-flex items-center gap-1 rounded-md bg-white/[0.1] px-2.5 py-1 text-[10.5px] font-medium text-white hover:bg-white/[0.18] disabled:opacity-40 cursor-pointer"
                >
                  <Plus size={11} /> Add
                </button>
              </div>
              <label className="flex items-center gap-1.5 text-[10.5px] text-zinc-400 cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={schedLive}
                  onChange={(e) => setSchedLive(e.target.checked)}
                  className="accent-red-400"
                />
                Autonomous live execution (save Markdown report on trigger)
              </label>
              <p className="text-[10px] leading-snug text-zinc-500">
                Persisted locally. On trigger, Crypton evaluates the optimal topology and logs the queued status.
              </p>
            </div>
            {schedules.length === 0 ? (
              <div className="px-6 py-10 text-center text-xs text-zinc-500">
                <CalendarClock size={18} className="mx-auto mb-2 opacity-60" />
                <div className="font-medium text-zinc-300">No scheduled tasks</div>
                <p className="mt-1 text-[11px]">Add one above or ask the agent to call <code>schedule_agent_task</code>.</p>
              </div>
            ) : (
              <div>
                {schedules.map((sc) => (
                  <div key={sc.id} className="border-b border-white/[0.045] px-3.5 py-2.5 text-[11px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium text-zinc-100">{sc.name}</span>
                      <div className="flex shrink-0 items-center gap-1.5">
                        <span className="rounded bg-white/[0.06] px-1.5 py-0.5 font-mono text-[9.5px] text-zinc-400">
                          {sc.mode} · {sc.everyMinutes}m
                        </span>
                        <button
                          type="button"
                          disabled={schedBusy}
                          onClick={() => void runScheduleNow(sc.id)}
                          title="Trigger routing now"
                          className="border-0 bg-transparent p-0.5 text-emerald-300 hover:text-emerald-200 disabled:opacity-40 cursor-pointer"
                        >
                          <Play size={11} />
                        </button>
                        <button
                          type="button"
                          onClick={() => void deleteSchedule(sc.id)}
                          title="Delete schedule"
                          className="border-0 bg-transparent p-0.5 text-zinc-500 hover:text-red-300 cursor-pointer"
                        >
                          <Trash2 size={11} />
                        </button>
                      </div>
                    </div>
                    <div className="mt-1 line-clamp-2 text-[10.5px] text-zinc-400">{sc.prompt}</div>
                    {(sc.lastSummary || sc.nextRunAt || sc.lastReportPath) && (
                      <div className="mt-1 flex flex-wrap items-center gap-2 font-mono text-[9.5px] text-zinc-500">
                        {sc.executeLive && <span className="text-emerald-300/90">live</span>}
                        {sc.lastSummary && <span className="text-sky-300/90">{sc.lastSummary}</span>}
                        {sc.nextRunAt && <span>next {new Date(sc.nextRunAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}</span>}
                        {sc.lastReportPath && (
                          <button
                            type="button"
                            onClick={() => void toggleScheduleReport(sc.id)}
                            className="border-0 bg-transparent p-0 font-mono text-[9.5px] text-amber-300 hover:text-amber-200 cursor-pointer"
                          >
                            {schedReport?.id === sc.id ? "Hide report" : "Report"}
                          </button>
                        )}
                      </div>
                    )}
                    {schedReport?.id === sc.id && (
                      <pre className="mt-2 max-h-40 overflow-auto rounded-md border border-white/[0.06] bg-black/40 p-2 font-mono text-[9.5px] leading-relaxed text-zinc-300 whitespace-pre-wrap">
                        {schedReport.content}
                      </pre>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : view === "leaderboard" ? (
          <div className="py-1">
            {lbRows.length === 0 ? (
              <div className="px-6 py-12 text-center text-xs text-zinc-500">
                <Trophy size={18} className="mx-auto mb-2 opacity-60" />
                <div className="font-medium text-zinc-300">No model metrics yet</div>
                <p className="mt-1 text-[11px]">Run a swarm (Race, Blind Council, Chain…) to build your local model leaderboard.</p>
              </div>
            ) : (
              <div>
                <div className="flex items-center justify-between border-b border-white/[0.06] px-3.5 py-2 text-[9.5px] font-semibold uppercase tracking-wider text-zinc-500">
                  <span>Model</span>
                  <div className="flex items-center gap-3 tabular-nums">
                    <span className="w-8 text-right">Runs</span>
                    <span className="w-9 text-right">Win</span>
                    <span className="w-9 text-right">Score</span>
                    <span className="w-10 text-right">Avg</span>
                  </div>
                </div>
                {lbRows.map((row, idx) => (
                  <div key={row.key} className="flex items-center justify-between border-b border-white/[0.045] px-3.5 py-2 text-[11px]">
                    <div className="min-w-0 pr-2">
                      <div className="flex items-center gap-1.5">
                        <span className={cn("w-3 font-mono text-[10px]", idx === 0 ? "text-amber-300" : "text-zinc-500")}>
                          {idx + 1}
                        </span>
                        <span className="truncate font-medium text-zinc-100">{row.label || row.model}</span>
                      </div>
                      <div className="pl-4 text-[10px] text-zinc-500">
                        {row.provider} · {row.reliabilityPct}% reliable
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-3 font-mono text-[10.5px] tabular-nums">
                      <span className="w-8 text-right text-zinc-400">{row.runs}</span>
                      <span className="w-9 text-right text-emerald-300">{row.winRatePct}%</span>
                      <span className="w-9 text-right text-sky-300">
                        {row.avgCouncilScore > 0 ? row.avgCouncilScore.toFixed(1) : "—"}
                      </span>
                      <span className="w-10 text-right text-zinc-400">{(row.avgDurationMs / 1000).toFixed(1)}s</span>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : !run ? (
          <div className="px-6 py-12 text-center text-xs text-zinc-500">
            <Play size={18} className="mx-auto mb-2 opacity-60" />
            <div className="font-medium text-zinc-300">No swarm run yet</div>
            <p className="mt-1 text-[11px]">
              Choose Orchestrator, Cross-Review, Race, Blind Council, or Autopilot next to the model picker and send a prompt.
            </p>
          </div>
        ) : (
          <>
            {/* Run summary hairline section */}
            <div className="border-b border-white/[0.06] px-3.5 py-3 text-[11px]">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[10px] font-semibold uppercase tracking-wider text-red-300">
                  {run.mode.replace("_", " ")}
                </span>
                <LatticeLoader
                  status={run.status === "running" ? "working" : run.status === "completed" ? "done" : "error"}
                  label="Running"
                  doneLabel="Done in"
                  errorLabel="Stopped after"
                  pattern="ripple"
                  grid={3}
                  shape="round"
                  cellSize={4}
                  gap={1.5}
                  fontSize={11}
                  color="#e4e4e7"
                  doneColor="#22c55e"
                  errorColor="#ef4444"
                  glow={run.status === "running"}
                  showTimer
                  elapsed={run.durationMs ? run.durationMs / 1000 : undefined}
                />
              </div>
              <div className="mt-1.5 text-[12px] leading-snug text-zinc-200">{run.prompt}</div>
              {run.isolateWorktrees && (
                <div className="mt-1.5 flex items-center gap-1 text-[10px] text-emerald-300/90">
                  <GitBranch size={11} /> Isolated Git worktrees
                </div>
              )}
            </div>

            {/* Auto-Topology Meta-Router decision strip */}
            {run.routing && (
              <div className="border-b border-white/[0.06] px-3.5 py-2 text-[10.5px]">
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1 font-medium text-red-300">
                    <Sparkles size={11} />
                    Auto → {run.routing.chosenMode.replace("_", " ")}
                  </span>
                  <span className="font-mono text-[10px] text-zinc-400 tabular-nums">{run.routing.confidence}%</span>
                </div>
                <div className="mt-0.5 text-zinc-400">{run.routing.reason}</div>
              </div>
            )}

            {/* Test-Time Compute / Evolution Strip */}
            {run.evolution && (
              <div className="flex items-center justify-between gap-2 border-b border-white/[0.06] px-3.5 py-2 text-[10.5px]">
                <span className="inline-flex items-center gap-1.5 font-medium text-orange-300">
                  <Flame size={11.5} />
                  {run.evolution.shortCircuited
                    ? "SHORT-CIRCUITED"
                    : run.evolution.improvedByEvolution
                      ? "EVOLVED"
                      : run.evolution.escalated
                        ? "ESCALATED"
                        : `GEN ${run.evolution.generations}`}
                </span>
                <span className="font-mono text-[10px] text-zinc-400 tabular-nums">
                  {run.evolution.candidatesRun} cand · {run.evolution.verifiedCount} verified · {run.evolution.bestScore}/100
                </span>
              </div>
            )}

            {/* Chained Pipeline Stage Stepper Timeline */}
            {run.stages && run.stages.length > 0 && (
              <div className="border-b border-white/[0.06] px-3.5 py-2.5 text-[11px]">
                <div className="mb-2 inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-400">
                  <Workflow size={11} className="text-red-400" />
                  Pipeline Stages
                </div>
                <div className="ml-1 flex flex-col gap-1.5 border-l border-white/[0.09] pl-3">
                  {run.stages.map((st) => (
                    <div key={`${st.index}-${st.mode}`} className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        {st.status === "running" && (
                          <LatticeLoader status="working" pattern="orbit" grid={3} shape="round" cellSize={3} gap={1.5} color="#fafafa" glow hideLabel showTimer={false} />
                        )}
                        {st.status === "done" && <CheckCircle2 size={12.5} className="shrink-0 text-emerald-400" />}
                        {st.status === "failed" && <XCircle size={12.5} className="shrink-0 text-red-400" />}
                        {st.status === "pending" && <span className="size-2 shrink-0 rounded-full bg-white/20" />}
                        <span className={cn("truncate", st.status === "done" ? "text-zinc-400" : "text-zinc-100 font-medium")}>
                          {st.status === "running" ? (
                            <TextShimmer>{`${st.index + 1}. ${st.label}`}</TextShimmer>
                          ) : (
                            `${st.index + 1}. ${st.label}`
                          )}
                        </span>
                      </div>
                      <span className="shrink-0 font-mono text-[10px] text-zinc-500 tabular-nums">
                        {st.durationMs > 0 ? `${(st.durationMs / 1000).toFixed(1)}s` : st.status}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Red/Blue Hardening Strip */}
            {run.hardening && (
              <div className="flex items-center justify-between border-b border-white/[0.06] px-3.5 py-2 text-[11px]">
                <span className={cn("inline-flex items-center gap-1.5 font-medium", run.hardening.hardened ? "text-emerald-300" : "text-amber-300")}>
                  <ShieldAlert size={12} />
                  {run.hardening.hardened ? "HARDENED" : "PARTIAL HARDENING"}
                </span>
                <span className="font-mono text-[10.5px] text-zinc-400 tabular-nums">
                  {run.hardening.attacksCaught} break{run.hardening.attacksCaught === 1 ? "" : "s"} · {run.hardening.rounds} rd{run.hardening.rounds === 1 ? "" : "s"}
                </span>
              </div>
            )}

            {/* Spec Swarm Contract Conformance Strip */}
            {run.contract && (
              <div className="border-b border-white/[0.06] px-3.5 py-2 text-[11px]">
                <button
                  type="button"
                  onClick={() => setShowContract((v) => !v)}
                  className="flex w-full items-center justify-between border-0 bg-transparent p-0 text-left cursor-pointer"
                >
                  <span className={cn("inline-flex items-center gap-1.5 font-medium", run.contract.contractPassed ? "text-emerald-300" : "text-amber-300")}>
                    <FileCode2 size={12} />
                    {run.contract.contractPassed ? "CONTRACT PASS" : "CONTRACT REVIEW"}
                  </span>
                  <span className="font-mono text-[10px] text-zinc-400">
                    {run.contract.conflictCount} conflict{run.contract.conflictCount === 1 ? "" : "s"}
                  </span>
                </button>
                <SmoothDisclosure open={showContract}>
                  <pre className="mt-2 max-h-32 overflow-auto whitespace-pre-wrap border-l border-violet-400/30 pl-2.5 font-mono text-[10px] text-zinc-300">
                    {run.contract.contract}
                  </pre>
                </SmoothDisclosure>
              </div>
            )}

            {/* Consensus Matrix (Blind Council) */}
            {run.consensus && (
              <div className="border-b border-white/[0.06] px-3.5 py-2.5 text-[11px]">
                <div className="flex items-center justify-between">
                  <span className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-sky-300">
                    <Scale size={11} /> Consensus Matrix
                  </span>
                  <span className="font-mono text-[11px] font-semibold text-white tabular-nums">
                    {run.consensus.agreementPct}% agreement
                  </span>
                </div>
                <div className="mt-1.5 h-1 w-full overflow-hidden rounded-full bg-white/[0.08]">
                  <div
                    className="h-full rounded-full bg-gradient-to-r from-sky-400 to-emerald-400 transition-all duration-300"
                    style={{ width: `${Math.max(4, Math.min(100, run.consensus.agreementPct))}%` }}
                  />
                </div>
                {run.consensus.agreements && run.consensus.agreements.length > 0 && (
                  <div className="mt-2 space-y-0.5 text-[10.5px] text-zinc-300">
                    {run.consensus.agreements.slice(0, 3).map((a, i) => (
                      <div key={i} className="flex items-start gap-1.5">
                        <span className="text-emerald-400">✓</span>
                        <span>{a}</span>
                      </div>
                    ))}
                  </div>
                )}
                {run.consensus.conflicts && run.consensus.conflicts.length > 0 && (
                  <div className="mt-1.5 space-y-0.5 text-[10.5px] text-amber-200/90">
                    {run.consensus.conflicts.slice(0, 3).map((c, i) => (
                      <div key={i} className="flex items-start gap-1.5">
                        <span className="text-amber-400">!</span>
                        <span>{c}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {/* Cross-Worker Diff Conflict Matrix */}
            {compareFiles.length > 0 && (
              <div className="border-b border-white/[0.06] px-3.5 py-2 text-[11px]">
                <button
                  type="button"
                  onClick={() => setShowCompare((v) => !v)}
                  className="flex w-full items-center justify-between border-0 bg-transparent p-0 text-left cursor-pointer"
                >
                  <span className="inline-flex items-center gap-1.5 text-[10.5px] font-medium text-zinc-200">
                    {showCompare ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                    Diff Overlap · {compareFiles.length} file{compareFiles.length === 1 ? "" : "s"}
                  </span>
                  {conflictCount > 0 ? (
                    <span className="inline-flex items-center gap-1 text-[10px] font-medium text-amber-300">
                      <AlertTriangle size={11} /> {conflictCount} conflict{conflictCount === 1 ? "" : "s"}
                    </span>
                  ) : (
                    <span className="text-[10px] text-emerald-300">clean merge</span>
                  )}
                </button>
                {showCompare && (
                  <div className="mt-2 space-y-1">
                    {compareFiles.map((f) => (
                      <div key={f.path} className="flex items-center justify-between gap-2 font-mono text-[10.5px]">
                        <span className={cn("min-w-0 truncate", f.conflict ? "text-amber-300" : "text-zinc-300")}>
                          {f.conflict ? "⚠ " : ""}{f.path}
                        </span>
                        <span className="shrink-0 text-[10px] text-zinc-500">
                          {f.workers.map((w) => w.label.split(" ")[0]).join(" · ")}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {/* Flat hairline workers list */}
            <div className="pt-2">
              <div className="px-3.5 pb-1 text-[9.5px] font-semibold uppercase tracking-wider text-zinc-500">
                Workers · {run.workers.length}
              </div>
              {run.workers.map((wk) => {
                const showDiff = Boolean(expandedDiff[wk.workerId]);
                const showOut = expandedOutput[wk.workerId] ?? Boolean(wk.winner || wk.error || wk.status === "running");
                const isWinner = wk.winner || run.winnerId === wk.workerId;
                const durPct = Math.max(4, Math.round(((wk.durationMs || 0) / maxDur) * 100));
                return (
                  <div key={wk.workerId} className="border-b border-white/[0.045] px-3.5 py-2.5 text-[11px]">
                    <div className="flex items-center justify-between gap-2">
                      <button
                        type="button"
                        onClick={() => setExpandedOutput((p) => ({ ...p, [wk.workerId]: !showOut }))}
                        className="flex min-w-0 flex-1 items-center gap-2 border-0 bg-transparent p-0 text-left cursor-pointer"
                      >
                        {wk.status === "running" && (
                          <LatticeLoader status="working" pattern="orbit" grid={3} shape="round" cellSize={3.5} gap={1.5} color="#38bdf8" glow hideLabel showTimer={false} />
                        )}
                        {wk.status === "done" && <CheckCircle2 size={12.5} className="shrink-0 text-emerald-400" />}
                        {(wk.status === "failed" || wk.status === "cancelled") && <XCircle size={12.5} className="shrink-0 text-red-400" />}
                        <span className="truncate font-medium text-white">{wk.model.label || wk.model.model}</span>
                        <span className="shrink-0 text-[10px] text-zinc-500">{wk.role}</span>
                        {isWinner && <Trophy size={11} className="shrink-0 text-amber-300" />}
                      </button>
                      <div className="flex shrink-0 items-center gap-2 text-[10px] text-zinc-400">
                        {typeof wk.generation === "number" && wk.generation > 0 && (
                          <span className="font-mono text-zinc-500">G{wk.generation}</span>
                        )}
                        {typeof wk.temperature === "number" && (
                          <span className="font-mono text-zinc-500">t={wk.temperature.toFixed(2)}</span>
                        )}
                        {typeof wk.rewardScore === "number" && wk.rewardScore > 0 && (
                          <span className={cn("font-mono font-semibold tabular-nums", wk.rewardScore >= 70 ? "text-emerald-300" : "text-amber-300")}>
                            {wk.rewardScore}/100
                          </span>
                        )}
                        {typeof wk.score === "number" && wk.score > 0 && (
                          <span className="font-mono font-semibold text-sky-300">{wk.score}/10</span>
                        )}
                        {wk.toolCalls > 0 && (
                          <span className="inline-flex items-center gap-0.5"><Wrench size={10} /> {wk.toolCalls}</span>
                        )}
                        <span className="font-mono tabular-nums">{(wk.durationMs / 1000).toFixed(1)}s</span>
                      </div>
                    </div>

                    {/* Relative duration hairline bar */}
                    <div className="mt-1.5 h-[2px] w-full overflow-hidden bg-white/[0.05]">
                      <div
                        className={cn(
                          "h-full transition-all duration-300",
                          isWinner ? "bg-amber-400/80" : wk.status === "failed" ? "bg-red-400/80" : "bg-white/25",
                        )}
                        style={{ width: `${durPct}%` }}
                      />
                    </div>

                    {(wk.failoverFrom || wk.verifyPassed !== undefined || wk.applied) && (
                      <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[10px]">
                        {wk.failoverFrom && <span className="text-amber-300">failover from {wk.failoverFrom}</span>}
                        {wk.verifyPassed !== undefined && (
                          <span className={wk.verifyPassed ? "text-emerald-300" : "text-red-300"}>
                            verify {wk.verifyPassed ? "PASS" : "FAIL"}
                          </span>
                        )}
                        {wk.applied && <span className="text-emerald-300">applied</span>}
                      </div>
                    )}

                    {wk.error && (
                      <div className="mt-1.5 text-[10.5px] text-red-300">{wk.error}</div>
                    )}

                    {showOut && wk.output && (
                      <pre className="mt-1.5 max-h-36 overflow-auto whitespace-pre-wrap border-l border-white/[0.1] pl-2.5 font-mono text-[10.5px] leading-relaxed text-zinc-300">
                        {wk.output}
                      </pre>
                    )}

                    {wk.diffPatch && (
                      <div className="mt-2 flex items-center gap-3">
                        <button
                          type="button"
                          onClick={() => setExpandedDiff((p) => ({ ...p, [wk.workerId]: !p[wk.workerId] }))}
                          className="inline-flex items-center gap-1 border-0 bg-transparent p-0 text-[10.5px] text-zinc-300 hover:text-white cursor-pointer"
                        >
                          {showDiff ? <ChevronDown size={11} /> : <ChevronRight size={11} />}
                          Diff patch
                        </button>
                        {!wk.applied && (
                          <>
                            <button
                              type="button"
                              onClick={() => setHunkReviewPatch(wk.diffPatch || "")}
                              className="border-0 bg-transparent p-0 text-[10.5px] font-medium text-sky-300 hover:text-sky-200 cursor-pointer"
                            >
                              Review hunks
                            </button>
                            <button
                              type="button"
                              disabled={applyingId === wk.workerId}
                              onClick={() => void applyWorkerPatch(wk.workerId)}
                              className="border-0 bg-transparent p-0 text-[10.5px] font-medium text-emerald-300 hover:text-emerald-200 disabled:opacity-50 cursor-pointer"
                            >
                              {applyingId === wk.workerId ? "Applying…" : "Apply patch"}
                            </button>
                            <PRWorkflowBar
                              workspacePath={workspacePath}
                              patch={wk.diffPatch || ""}
                              defaultTitle={wk.taskTitle || run?.prompt || "Swarm patch"}
                            />
                          </>
                        )}
                      </div>
                    )}

                    {/* Single-worker Fork / Re-run with another model */}
                    {(wk.status === "done" || wk.status === "failed") && (
                      <div className="mt-1.5">
                        <button
                          type="button"
                          onClick={() => void openForkPicker(wk.workerId)}
                          className="inline-flex items-center gap-1 border-0 bg-transparent p-0 text-[10px] text-zinc-500 hover:text-zinc-200 cursor-pointer"
                        >
                          <GitFork size={10} /> Re-run with another model
                        </button>
                        {forkWorkerId === wk.workerId && (
                          <div className="mt-1.5 flex flex-wrap gap-1.5">
                            {forkOptions.length === 0 ? (
                              <span className="text-[10px] text-zinc-500">Loading ready models…</span>
                            ) : (
                              forkOptions.slice(0, 6).map((opt) => (
                                <button
                                  key={`${opt.provider}-${opt.model}`}
                                  type="button"
                                  disabled={forking}
                                  onClick={() => void runFork(wk.workerId, opt)}
                                  className="rounded-md bg-white/[0.06] px-2 py-0.5 text-[10px] text-zinc-200 hover:bg-white/[0.14] disabled:opacity-50 cursor-pointer"
                                >
                                  {opt.label || opt.model}
                                </button>
                              ))
                            )}
                          </div>
                        )}
                      </div>
                    )}

                    {showDiff && wk.diffPatch && (
                      <pre className="mt-1.5 max-h-48 overflow-auto border-l border-emerald-500/25 pl-2.5 font-mono text-[10px] text-zinc-300">
                        {wk.diffPatch}
                      </pre>
                    )}
                  </div>
                );
              })}
            </div>

            {/* Flat Board */}
            {run.board.length > 0 && (
              <div className="border-b border-white/[0.06] px-3.5 py-2.5">
                <div className="mb-1.5 text-[9.5px] font-semibold uppercase tracking-wider text-zinc-500">
                  Board · {run.board.length}
                </div>
                <div className="space-y-1 text-[10.5px] leading-snug">
                  {run.board.map((m) => (
                    <div key={m.id}>
                      <span className="font-medium text-zinc-200">{m.from}</span>{" "}
                      <span className="text-zinc-600">{m.kind}</span>{" "}
                      <span className="text-zinc-400">{m.content}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Flat Synthesis */}
            {run.synthesis && (
              <div className="px-3.5 py-3">
                <div className="mb-1.5 text-[9.5px] font-semibold uppercase tracking-wider text-emerald-400/90">
                  Synthesis
                </div>
                <div className="whitespace-pre-wrap border-l-2 border-emerald-500/35 pl-2.5 text-[11.5px] leading-relaxed text-zinc-100">
                  {run.synthesis}
                </div>
              </div>
            )}
          </>
        )}
      </div>

      {/* Live Mid-Flight Steering Input */}
      {view === "live" && run?.status === "running" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void sendSteer();
          }}
          className="flex items-center gap-2 border-t border-white/[0.08] bg-[#09090c] px-3 py-2"
        >
          <input
            value={steerInput}
            onChange={(e) => setSteerInput(e.target.value)}
            placeholder="Steer swarm mid-flight… (Enter)"
            className="min-w-0 flex-1 border-0 bg-transparent text-[11.5px] text-zinc-100 placeholder:text-zinc-500 outline-none"
          />
          <button
            type="submit"
            disabled={steering || !steerInput.trim()}
            aria-label="Send steering directive"
            className="border-0 bg-transparent p-1 text-red-400 hover:text-red-300 disabled:opacity-35 cursor-pointer"
          >
            <Send size={13} />
          </button>
        </form>
      )}
      {hunkReviewPatch && (
        <HunkReviewModal
          workspacePath={workspacePath}
          patch={hunkReviewPatch}
          onClose={() => setHunkReviewPatch(null)}
          onApplied={(cnt) => {
            setActionMsg(`Applied ${cnt} selected hunk(s).`);
            void loadRuns();
          }}
        />
      )}
    </div>
  );
}
