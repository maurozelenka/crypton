import { useEffect, useState } from "react";
import { GitPullRequest, Play, Plus, RefreshCw, Sparkles, Workflow } from "lucide-react";
import LatticeLoader from "@/components/LatticeLoader";

type BenchTaskResult = {
  taskId: string;
  title: string;
  language: string;
  oneShotPassed: boolean;
  bestOfNPassed: boolean;
  durationMs: number;
  detail?: string;
};

type BenchReport = {
  timestamp?: string;
  model: string;
  mode?: string;
  oneShotPassPct: number;
  bestOfNPassPct: number;
  liftPct: number;
  results?: BenchTaskResult[];
};

export function OpenBenchSection() {
  const [provider, setProvider] = useState("ollama");
  const [model, setModel] = useState("");
  const [language, setLanguage] = useState("all");
  const [compareBestOfN, setCompareBestOfN] = useState(true);
  const [running, setRunning] = useState(false);
  const [report, setReport] = useState<BenchReport | null>(null);
  const [history, setHistory] = useState<BenchReport[]>([]);
  const [msg, setMsg] = useState("");

  const loadHistory = async () => {
    try {
      const r = await fetch("/api/agent/open-bench/history");
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.history)) setHistory(d.history);
      }
    } catch { /* ignore */ }
  };

  useEffect(() => {
    void loadHistory();
  }, []);

  const runBench = async () => {
    if (!model.trim()) return;
    setRunning(true);
    setMsg("");
    try {
      const r = await fetch("/api/agent/open-bench/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          model: { provider, model: model.trim() },
          compareBestOfN,
          language,
        }),
      });
      const d = await r.json().catch(() => ({}));
      if (r.ok && d.report) {
        setReport(d.report as BenchReport);
        setMsg(`Completed ${d.report.oneShotPassPct}% -> ${d.report.bestOfNPassPct}%`);
        await loadHistory();
      } else {
        setMsg(String(d.error || "Benchmark failed"));
      }
    } finally {
      setRunning(false);
    }
  };

  return (
    <div className="border-b border-white/[0.06] px-3.5 py-3 space-y-2 text-[11px]">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-sky-300">
          <Sparkles size={11.5} />
          16-Task Open-Model Benchmark
        </div>
        {running && <LatticeLoader status="working" label="Running" grid={3} cellSize={4} fontSize={11} />}
      </div>
      <div className="flex items-center gap-1.5">
        <select
          value={provider}
          onChange={(e) => setProvider(e.target.value)}
          className="rounded-md border border-white/[0.08] bg-[#141418] px-1.5 py-1 text-[10.5px] text-zinc-200 outline-none"
        >
          <option value="ollama">ollama</option>
          <option value="native">native</option>
          <option value="openai">openai</option>
        </select>
        <input
          value={model}
          onChange={(e) => setModel(e.target.value)}
          placeholder="Model ID (e.g. qwen3-coder:32b)"
          className="min-w-0 flex-1 rounded-md border border-white/[0.08] bg-white/[0.03] px-2 py-1 text-[10.5px] text-zinc-100 placeholder:text-zinc-500 outline-none"
        />
        <select
          value={language}
          onChange={(e) => setLanguage(e.target.value)}
          className="rounded-md border border-white/[0.08] bg-[#141418] px-1.5 py-1 text-[10.5px] text-zinc-200 outline-none"
        >
          <option value="all">all (16)</option>
          <option value="go">go (8)</option>
          <option value="js">js (4)</option>
          <option value="python">py (4)</option>
        </select>
      </div>
      <div className="flex items-center justify-between gap-2">
        <label className="flex items-center gap-1.5 text-[10px] text-zinc-400 cursor-pointer">
          <input
            type="checkbox"
            checked={compareBestOfN}
            onChange={(e) => setCompareBestOfN(e.target.checked)}
            className="accent-sky-400"
          />
          Compare Best-of-N lift
        </label>
        <button
          type="button"
          disabled={running || !model.trim()}
          onClick={() => void runBench()}
          className="inline-flex items-center gap-1 rounded-md bg-white/[0.1] px-2.5 py-1 text-[10.5px] font-medium text-white hover:bg-white/[0.18] disabled:opacity-40 cursor-pointer"
        >
          <Play size={10.5} /> Run
        </button>
      </div>
      {msg && <div className="font-mono text-[10px] text-emerald-300">{msg}</div>}
      {report && (
        <div className="space-y-1 border-t border-white/[0.05] pt-2">
          <div className="flex items-center justify-between font-mono text-[10px] text-zinc-300 tabular-nums">
            <span>{report.model}</span>
            <span>1-shot <strong>{report.oneShotPassPct}%</strong> · Best-of-N <strong className="text-emerald-300">{report.bestOfNPassPct}%</strong> (+{report.liftPct}%)</span>
          </div>
          <div className="max-h-36 overflow-y-auto divide-y divide-white/[0.04]">
            {(report.results || []).map((res) => (
              <div key={res.taskId} className="flex items-center justify-between py-1 font-mono text-[9.5px]">
                <span className="truncate text-zinc-300">{res.language} · {res.taskId}</span>
                <span className={res.bestOfNPassed ? "text-emerald-300" : "text-red-300"}>
                  {res.oneShotPassed ? "1-shot OK" : res.bestOfNPassed ? "BoN OK" : "FAIL"} · {res.durationMs}ms
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
      {history.length > 0 && !report && (
        <div className="border-t border-white/[0.05] pt-2 space-y-1">
          <div className="text-[9.5px] uppercase tracking-wider text-zinc-500">Recent history</div>
          {history.slice(0, 4).map((h, i) => (
            <div key={`${h.timestamp || i}`} className="flex items-center justify-between font-mono text-[9.5px] text-zinc-400">
              <span className="truncate">{h.model}</span>
              <span>{h.oneShotPassPct}% → <strong className="text-emerald-300">{h.bestOfNPassPct}%</strong></span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

type WorkflowRow = {
  name: string;
  description?: string;
  steps: { name: string; kind: string; command?: string }[];
};

export function WorkflowsTab({ workspacePath }: { workspacePath?: string }) {
  const [workflows, setWorkflows] = useState<WorkflowRow[]>([]);
  const [name, setName] = useState("");
  const [cmd, setCmd] = useState("");
  const [runningName, setRunningName] = useState<string | null>(null);
  const [results, setResults] = useState<{ name: string; passed: boolean; output: string }[] | null>(null);

  const loadWorkflows = async () => {
    if (!workspacePath) return;
    try {
      const r = await fetch(`/api/agent/workflows?workspace=${encodeURIComponent(workspacePath)}`);
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.workflows)) setWorkflows(d.workflows);
      }
    } catch { /* ignore */ }
  };

  useEffect(() => {
    void loadWorkflows();
  }, [workspacePath]);

  const createWorkflow = async () => {
    if (!workspacePath || !name.trim()) return;
    const steps: WorkflowRow["steps"] = [{ name: "Verify workspace", kind: "verify" }];
    if (cmd.trim()) steps.push({ name: "Custom check", kind: "shell", command: cmd.trim() });
    const r = await fetch("/api/agent/workflows", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ workspace: workspacePath, workflow: { name: name.trim(), steps } }),
    });
    if (r.ok) {
      setName("");
      setCmd("");
      await loadWorkflows();
    }
  };

  const runWorkflow = async (wfName: string) => {
    if (!workspacePath) return;
    setRunningName(wfName);
    setResults(null);
    try {
      const r = await fetch("/api/agent/workflows/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: workspacePath, name: wfName }),
      });
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.results)) setResults(d.results);
      }
    } finally {
      setRunningName(null);
    }
  };

  return (
    <div className="flex flex-col text-[11px]">
      <div className="border-b border-white/[0.06] px-3.5 py-3 space-y-2">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-400">
            <Workflow size={11.5} className="text-sky-300" />
            Declarative Workflows
          </div>
          <button
            type="button"
            onClick={() => void loadWorkflows()}
            className="border-0 bg-transparent p-0.5 text-zinc-500 hover:text-zinc-200 cursor-pointer"
          >
            <RefreshCw size={11} />
          </button>
        </div>
        <div className="flex items-center gap-1.5">
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Workflow name"
            className="w-32 rounded-md border border-white/[0.08] bg-white/[0.03] px-2 py-1 text-[10.5px] text-zinc-100 placeholder:text-zinc-500 outline-none"
          />
          <input
            value={cmd}
            onChange={(e) => setCmd(e.target.value)}
            placeholder="Optional shell check"
            className="min-w-0 flex-1 rounded-md border border-white/[0.08] bg-white/[0.03] px-2 py-1 text-[10.5px] text-zinc-100 placeholder:text-zinc-500 outline-none"
          />
          <button
            type="button"
            disabled={!workspacePath || !name.trim()}
            onClick={() => void createWorkflow()}
            className="inline-flex items-center gap-1 rounded-md bg-white/[0.1] px-2 py-1 text-[10.5px] font-medium text-white hover:bg-white/[0.18] disabled:opacity-40 cursor-pointer"
          >
            <Plus size={10.5} /> Save
          </button>
        </div>
      </div>
      {runningName && (
        <div className="border-b border-white/[0.06] px-3.5 py-2">
          <LatticeLoader status="working" label={`Running ${runningName}`} grid={3} cellSize={4} fontSize={11} />
        </div>
      )}
      {workflows.length === 0 ? (
        <div className="px-6 py-10 text-center text-xs text-zinc-500">
          {workspacePath ? "No .crypton/workflows/*.json yet." : "Open a project folder to manage workflows."}
        </div>
      ) : (
        <div className="divide-y divide-white/[0.045]">
          {workflows.map((wf) => (
            <div key={wf.name} className="flex items-center justify-between px-3.5 py-2.5">
              <div>
                <div className="font-medium text-zinc-100">{wf.name}</div>
                <div className="font-mono text-[9.5px] text-zinc-500">{(wf.steps || []).length} step(s)</div>
              </div>
              <button
                type="button"
                disabled={Boolean(runningName)}
                onClick={() => void runWorkflow(wf.name)}
                className="inline-flex items-center gap-1 border-0 bg-transparent p-0 text-[10.5px] font-medium text-emerald-300 hover:text-emerald-200 cursor-pointer"
              >
                <Play size={11} /> Run
              </button>
            </div>
          ))}
        </div>
      )}
      {results && (
        <div className="border-t border-white/[0.06] px-3.5 py-2.5 space-y-1.5">
          {results.map((r, i) => (
            <div key={i} className="text-[10px]">
              <div className={r.passed ? "text-emerald-300 font-medium" : "text-red-300 font-medium"}>
                {r.passed ? "PASS" : "FAIL"} · {r.name}
              </div>
              {r.output && <pre className="mt-0.5 max-h-24 overflow-auto font-mono text-[9.5px] text-zinc-400 whitespace-pre-wrap">{r.output}</pre>}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function PRWorkflowBar({
  workspacePath,
  patch,
  defaultTitle,
}: {
  workspacePath?: string;
  patch: string;
  defaultTitle: string;
}) {
  const [open, setOpen] = useState(false);
  const [repo, setRepo] = useState("");
  const [provider, setProvider] = useState("github");
  const [branch, setBranch] = useState(`feat/swarm-${Date.now().toString().slice(-4)}`);
  const [title, setTitle] = useState(defaultTitle.slice(0, 64));
  const [status, setStatus] = useState("");

  useEffect(() => {
    if (!open || !workspacePath || repo) return;
    void fetch(`/api/agent/pr/detect?workspace=${encodeURIComponent(workspacePath)}`)
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.repo) setRepo(String(d.repo));
        if (d?.provider) setProvider(String(d.provider));
      })
      .catch(() => {});
  }, [open, workspacePath, repo]);

  const createPR = async () => {
    if (!workspacePath || !branch.trim()) return;
    setStatus("Creating branch/PR…");
    const r = await fetch("/api/agent/pr/create", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        workspacePath,
        branch: branch.trim(),
        base: "main",
        title: title.trim() || "Swarm update",
        body: "Generated by Crypton Swarm Studio.",
        patch,
        provider,
        repo: repo.trim(),
        push: Boolean(repo.trim()),
      }),
    });
    const d = await r.json().catch(() => ({}));
    if (r.ok) {
      setStatus(d.prUrl ? `PR opened: ${d.prUrl}` : `Committed on ${d.branch} (${d.commit})`);
    } else {
      setStatus(String(d.error || "Failed creating PR"));
    }
  };

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="inline-flex items-center gap-1 border-0 bg-transparent p-0 text-[10.5px] font-medium text-violet-300 hover:text-violet-200 cursor-pointer"
      >
        <GitPullRequest size={10.5} /> Create PR
      </button>
    );
  }

  return (
    <div className="mt-2 w-full space-y-1.5 border-t border-white/[0.06] pt-2 text-[10.5px]">
      <div className="flex items-center gap-1.5">
        <input
          value={branch}
          onChange={(e) => setBranch(e.target.value)}
          placeholder="Branch name"
          className="w-36 rounded border border-white/[0.08] bg-white/[0.03] px-1.5 py-0.5 text-[10px] text-zinc-100 outline-none"
        />
        <input
          value={repo}
          onChange={(e) => setRepo(e.target.value)}
          placeholder="owner/repo (optional push)"
          className="min-w-0 flex-1 rounded border border-white/[0.08] bg-white/[0.03] px-1.5 py-0.5 text-[10px] text-zinc-100 outline-none"
        />
      </div>
      <div className="flex items-center gap-1.5">
        <input
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="PR title"
          className="min-w-0 flex-1 rounded border border-white/[0.08] bg-white/[0.03] px-1.5 py-0.5 text-[10px] text-zinc-100 outline-none"
        />
        <button
          type="button"
          onClick={() => void createPR()}
          className="rounded bg-violet-500/20 px-2 py-0.5 text-[10px] font-medium text-violet-200 hover:bg-violet-500/30 cursor-pointer"
        >
          Commit / PR
        </button>
        <button
          type="button"
          onClick={() => setOpen(false)}
          className="border-0 bg-transparent px-1 text-[10px] text-zinc-500 hover:text-zinc-200 cursor-pointer"
        >
          Hide
        </button>
      </div>
      {status && <div className="font-mono text-[9.5px] text-emerald-300">{status}</div>}
    </div>
  );
}
