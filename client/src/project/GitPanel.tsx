import { useEffect, useState } from "react";
import {
  ArrowUpFromLine,
  Check,
  Copy,
  ExternalLink,
  GitBranch,
  GitPullRequest,
  Plus,
  RefreshCw,
  RotateCcw,
  Sparkles,
} from "lucide-react";
import { readChatEvents } from "@/chat/stream";
import { splitReasoning } from "@/chat/reasoning";
import { project, type Model } from "./api";

type ChangeEntry = {
  path: string;
  status: string;
  additions?: number;
  deletions?: number;
};

type Status = {
  branch: string;
  branches: string[];
  changes: ChangeEntry[];
  staged: string;
  revision: string;
  ahead?: number;
  behind?: number;
};

type CommitEntry = {
  hash: string;
  shortHash: string;
  subject: string;
  date: string;
  author: string;
};

type PREntry = {
  number: number;
  title: string;
  state: string;
  headRefName: string;
  url: string;
  author?: { login?: string };
  updatedAt?: string;
};

type SubTab = "changes" | "prs" | "history";

function DiffViewer({
  text,
  path,
  defaultSplit = false,
  onReview,
}: {
  text: string;
  path?: string;
  defaultSplit?: boolean;
  onReview?: () => void;
}) {
  const [split, setSplit] = useState(defaultSplit);
  const [copied, setCopied] = useState(false);
  const lines = text.split("\n");

  const splitRows: { left: string; right: string; kind: "ctx" | "add" | "del" | "hunk" }[] = [];
  if (split) {
    let i = 0;
    while (i < lines.length) {
      const l = lines[i];
      if (l.startsWith("@@") || l.startsWith("diff ") || l.startsWith("index ") || l.startsWith("---") || l.startsWith("+++")) {
        splitRows.push({ left: l, right: "", kind: "hunk" });
        i++;
      } else if (l.startsWith("-")) {
        const next = lines[i + 1];
        if (next && next.startsWith("+")) {
          splitRows.push({ left: l.slice(1), right: next.slice(1), kind: "del" });
          i += 2;
        } else {
          splitRows.push({ left: l.slice(1), right: "", kind: "del" });
          i++;
        }
      } else if (l.startsWith("+")) {
        splitRows.push({ left: "", right: l.slice(1), kind: "add" });
        i++;
      } else {
        splitRows.push({ left: l.replace(/^ /, ""), right: l.replace(/^ /, ""), kind: "ctx" });
        i++;
      }
    }
  }

  return (
    <div className="space-y-1.5 border-t border-white/[0.08] pt-2.5">
      <div className="flex items-center justify-between gap-2 text-[11px]">
        <span className="truncate font-mono text-zinc-300">{path || "Diff"}</span>
        <div className="flex shrink-0 items-center gap-1">
          <button
            type="button"
            onClick={() => setSplit((v) => !v)}
            className="git-ghost-btn"
          >
            {split ? "Unified" : "Split"}
          </button>
          <button
            type="button"
            onClick={() => {
              void navigator.clipboard.writeText(text);
              setCopied(true);
              setTimeout(() => setCopied(false), 1200);
            }}
            className="git-ghost-btn"
            title="Copy diff"
          >
            {copied ? <Check size={11} className="text-emerald-400" /> : <Copy size={11} />}
            {copied ? "Copied" : "Copy"}
          </button>
          {onReview && (
            <button type="button" onClick={onReview} className="git-ghost-btn text-red-300">
              Review in chat
            </button>
          )}
        </div>
      </div>

      {split ? (
        <div className="max-h-72 overflow-auto rounded-lg border border-white/[0.07] bg-[#070709] font-mono text-[11px] leading-5">
          {splitRows.map((row, idx) =>
            row.kind === "hunk" ? (
              <div key={idx} className="bg-white/[0.03] px-2.5 py-0.5 text-sky-300/90">
                {row.left}
              </div>
            ) : (
              <div key={idx} className="grid grid-cols-2 divide-x divide-white/[0.06]">
                <div className={`px-2 whitespace-pre overflow-x-auto ${row.kind === "del" && row.left ? "bg-red-500/12 text-red-200" : "text-zinc-400"}`}>
                  {row.left || " "}
                </div>
                <div className={`px-2 whitespace-pre overflow-x-auto ${row.right && (row.kind === "add" || row.kind === "del") ? "bg-emerald-500/12 text-emerald-200" : "text-zinc-400"}`}>
                  {row.right || " "}
                </div>
              </div>
            ),
          )}
        </div>
      ) : (
        <pre className="work-log max-h-72 text-[11px] leading-5">
          {lines.map((line, i) => (
            <span
              key={i}
              className={
                line.startsWith("+") && !line.startsWith("+++")
                  ? "block bg-emerald-500/10 text-emerald-300"
                  : line.startsWith("-") && !line.startsWith("---")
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
      )}
    </div>
  );
}

export default function GitPanel({
  root,
  dirty,
  changed,
  model,
  initialSubTab,
  defaultDiffLayout = "unified",
  onOpenWorkspace,
  onPromptChat,
}: {
  root: string;
  dirty: boolean;
  changed: () => void;
  model?: Model;
  initialSubTab?: SubTab;
  defaultDiffLayout?: "unified" | "split";
  onOpenWorkspace?: (item: { name: string; path: string }) => void;
  onPromptChat?: (text: string) => void;
}) {
  const [subTab, setSubTab] = useState<SubTab>(initialSubTab || "changes");
  useEffect(() => {
    if (initialSubTab) setSubTab(initialSubTab);
  }, [initialSubTab]);
  const [status, setStatus] = useState<Status>();
  const [commits, setCommits] = useState<CommitEntry[]>([]);
  const [prState, setPrState] = useState<{ available: boolean; reason?: string; prs: PREntry[] } | null>(null);
  const [showBranchInput, setShowBranchInput] = useState(false);
  const [showWorktreeInput, setShowWorktreeInput] = useState(false);
  const [createdWorktree, setCreatedWorktree] = useState<{ name: string; path: string } | null>(null);
  const [branch, setBranch] = useState("");
  const [wtBranch, setWtBranch] = useState("");
  const [message, setMessage] = useState("");
  const [drafting, setDrafting] = useState(false);
  const [diff, setDiff] = useState("");
  const [diffPath, setDiffPath] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [showCreatePR, setShowCreatePR] = useState(false);
  const [prTitle, setPrTitle] = useState("");
  const [prBody, setPrBody] = useState("");

  async function run(action: string, value = "", path = "", body = "") {
    if (busy) return;
    if (action === "commit" && !window.confirm("Commit all staged changes to " + (status?.branch || "detached HEAD") + "?")) return;
    if (action === "discard" && !window.confirm("Discard unstaged changes to " + path + "?")) return;
    if (action === "switch" && !window.confirm("Switch to " + value + "? Local changes may carry over.")) return;
    setBusy(true);
    setNotice("");
    try {
      if (action === "diff") {
        const data = await project<{ diff: string }>(root, "git", { action, path });
        setDiffPath(path);
        setDiff(data.diff || "No unstaged changes");
        return;
      }
      if (action === "log") {
        const data = await project<{ commits: CommitEntry[] }>(root, "git", { action: "log" });
        setCommits(data.commits || []);
        return;
      }
      if (action === "pr_list") {
        const data = await project<{ available: boolean; reason?: string; prs: PREntry[] }>(root, "git", { action: "pr_list" });
        setPrState(data);
        return;
      }
      if (action === "worktree_add") {
        const data = await project<{ ok: boolean; path: string; name: string; branch: string }>(root, "git", { action, value });
        setWtBranch("");
        setShowWorktreeInput(false);
        setCreatedWorktree({ name: data.name, path: data.path });
        setNotice(`Created worktree ${data.name} (${data.branch})`);
        return;
      }
      if (action === "pr_create") {
        const data = await project<{ ok: boolean; url: string }>(root, "git", { action, value, body });
        setShowCreatePR(false);
        setPrTitle("");
        setPrBody("");
        setNotice(data.url ? `PR created: ${data.url}` : "Pull request created.");
        const refreshed = await project<{ available: boolean; reason?: string; prs: PREntry[] }>(root, "git", { action: "pr_list" });
        setPrState(refreshed);
        return;
      }
      if (action !== "status") {
        await project(root, "git", { action, path, value, revision: status?.revision });
        if (action === "commit") {
          setMessage("");
          setNotice("Committed locally.");
        }
        if (action === "push") setNotice("Pushed to origin.");
        if (action === "branch") {
          setBranch("");
          setShowBranchInput(false);
        }
        if (action === "branch" || action === "switch") changed();
      }
      setDiff("");
      setDiffPath("");
      setStatus(await project<Status>(root, "git", { action: "status" }));
    } catch (e) {
      setNotice((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function draftCommitMessage() {
    if (!status?.staged || !model?.selectedModel || drafting) return;
    setDrafting(true);
    setNotice("");
    try {
      const res = await fetch("/api/chat", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          provider: model.provider,
          model: model.selectedModel,
          numCtx: model.numCtx,
          baseUrl: model.baseUrl,
          apiKey: model.apiKey,
          thinkingLevel: "off",
          temperature: 0.2,
          system: "Write one concise conventional commit message (max 72 chars) describing this staged diff. Output only the commit message, nothing else.",
          messages: [{ role: "user", content: status.staged.slice(0, 8000) }],
        }),
      });
      if (!res.ok) throw new Error("Could not draft commit message");
      let out = "";
      for await (const ev of readChatEvents(res.body)) out += ev.message?.content || "";
      const cleaned = splitReasoning(out).content.trim().replace(/^["'`]+|["'`]+$/g, "").split("\n")[0];
      if (cleaned) setMessage(cleaned);
    } catch (e) {
      setNotice((e as Error).message);
    } finally {
      setDrafting(false);
    }
  }

  useEffect(() => {
    void run("status");
  }, [root]);

  useEffect(() => {
    if (subTab === "history") void run("log");
    if (subTab === "prs") void run("pr_list");
  }, [subTab, root]);

  return (
    <fieldset disabled={busy} className="flex flex-col gap-3 min-w-0">
      {/* Top branch & action bar */}
      <div className="flex items-center gap-1.5 min-w-0">
        <GitBranch size={14} className="shrink-0 text-zinc-400" />
        <select
          aria-label="Switch branch"
          value={status?.branch || ""}
          disabled={dirty || !status}
          onChange={(e) => run("switch", e.target.value)}
          className="h-7 min-w-0 flex-1 rounded-md border border-white/[0.08] bg-transparent px-2 text-[12px] text-zinc-100"
        >
          {status
            ? [...new Set([status.branch, ...status.branches])].map((b) => (
                <option key={b} value={b} className="bg-[#141418]">
                  {b || "Detached HEAD"}
                </option>
              ))
            : <option className="bg-[#141418]">Git</option>}
        </select>
        {status && (status.ahead || 0) > 0 && (
          <span className="shrink-0 font-mono text-[10.5px] text-emerald-400">↑{status.ahead}</span>
        )}
        <button
          type="button"
          onClick={() => {
            setShowBranchInput((v) => !v);
            setShowWorktreeInput(false);
          }}
          title="New branch"
          className="git-ghost-btn"
        >
          <Plus size={12} />
          Branch
        </button>
        <button
          type="button"
          onClick={() => {
            setShowWorktreeInput((v) => !v);
            setShowBranchInput(false);
          }}
          title="Create isolated Git worktree"
          className="git-ghost-btn"
        >
          Worktree
        </button>
        <button
          type="button"
          onClick={() => run("push")}
          title="Push branch to origin"
          className="git-ghost-btn"
        >
          <ArrowUpFromLine size={12} />
        </button>
        <button
          type="button"
          onClick={() => run(subTab === "history" ? "log" : subTab === "prs" ? "pr_list" : "status")}
          title="Refresh"
          aria-label="Refresh Git"
          className="git-ghost-btn"
        >
          <RefreshCw size={12} />
        </button>
      </div>

      {showBranchInput && (
        <div className="flex items-center gap-1.5">
          <input
            aria-label="New branch"
            placeholder="feat/new-branch"
            value={branch}
            onChange={(e) => setBranch(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && branch.trim() && run("branch", branch.trim())}
            className="h-7 min-w-0 flex-1 rounded-md border border-white/[0.1] bg-black/50 px-2 font-mono text-[11.5px]"
          />
          <button
            type="button"
            disabled={dirty || !branch.trim()}
            onClick={() => run("branch", branch.trim())}
            className="primary !py-1 !text-[11.5px]"
          >
            Create
          </button>
        </div>
      )}

      {showWorktreeInput && (
        <div className="flex items-center gap-1.5">
          <input
            aria-label="New worktree branch"
            placeholder="worktree branch name"
            value={wtBranch}
            onChange={(e) => setWtBranch(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && wtBranch.trim() && run("worktree_add", wtBranch.trim())}
            className="h-7 min-w-0 flex-1 rounded-md border border-white/[0.1] bg-black/50 px-2 font-mono text-[11.5px]"
          />
          <button
            type="button"
            disabled={!wtBranch.trim()}
            onClick={() => run("worktree_add", wtBranch.trim())}
            className="primary !py-1 !text-[11.5px]"
          >
            Add
          </button>
        </div>
      )}

      {createdWorktree && onOpenWorkspace && (
        <div className="flex items-center justify-between gap-2 border-y border-emerald-500/20 bg-emerald-500/5 px-2 py-1.5 text-[11.5px] text-emerald-300">
          <span className="truncate font-mono">{createdWorktree.name}</span>
          <button
            type="button"
            onClick={() => onOpenWorkspace(createdWorktree)}
            className="shrink-0 font-medium text-emerald-200 underline underline-offset-2 cursor-pointer"
          >
            Open worktree →
          </button>
        </div>
      )}

      {dirty && <p className="text-[11px] text-amber-300">Save the open file before switching branches.</p>}
      {notice && <p role="status" className="text-[11.5px] text-zinc-300 break-words">{notice}</p>}

      {/* Clean underline sub-tabs */}
      <div className="flex items-center gap-4 border-b border-white/[0.08] text-[12px]">
        {(
          [
            ["changes", `Changes (${status?.changes.length ?? 0})`],
            ["prs", "Pull requests"],
            ["history", "History"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            aria-pressed={subTab === id}
            onClick={() => setSubTab(id)}
            className={`!rounded-none !border-0 !border-b-2 !bg-transparent !px-0 !py-1.5 text-[12px] font-medium transition-colors ${
              subTab === id
                ? "!border-red-400 text-white"
                : "!border-transparent text-zinc-500 hover:text-zinc-200"
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {/* Changes sub-tab */}
      {subTab === "changes" && status && (
        <div className="flex flex-col gap-2">
          {!status.changes.length ? (
            <p className="py-4 text-[12px] text-zinc-500">Working tree clean.</p>
          ) : (
            <div className="divide-y divide-white/[0.05]">
              {status.changes.map(({ path, status: code, additions = 0, deletions = 0 }) => {
                const badge = code.includes("?") ? "?" : code.trim()[0] || "M";
                const isStaged = code[0] !== " " && code[0] !== "?";
                const isUnstaged = code[1] !== " ";
                const isTracked = !code.includes("?");
                return (
                  <div
                    key={path}
                    className="group flex items-center gap-2 py-1.5 text-[12px] hover:bg-white/[0.03] px-1 rounded"
                  >
                    <span
                      className={`w-4 shrink-0 font-mono text-[10.5px] font-semibold ${
                        badge === "?" || badge === "A"
                          ? "text-emerald-400"
                          : badge === "D"
                            ? "text-red-400"
                            : "text-amber-300"
                      }`}
                    >
                      {badge}
                    </span>
                    <button
                      type="button"
                      title={path}
                      onClick={() => run("diff", "", path)}
                      className="min-w-0 flex-1 truncate !border-0 !bg-transparent !p-0 text-left font-mono text-[11.5px] text-zinc-200 hover:text-white"
                    >
                      {path}
                    </button>
                    {(additions > 0 || deletions > 0) && (
                      <span className="shrink-0 font-mono text-[10.5px] tabular-nums">
                        {additions > 0 && <span className="text-emerald-400">+{additions}</span>}
                        {deletions > 0 && <span className="ml-1 text-red-400">-{deletions}</span>}
                      </span>
                    )}
                    <div className="flex shrink-0 items-center gap-0.5 opacity-60 group-hover:opacity-100">
                      {isUnstaged && (
                        <button type="button" onClick={() => run("stage", "", path)} className="git-ghost-btn" title="Stage">
                          +
                        </button>
                      )}
                      {isStaged && (
                        <button type="button" onClick={() => run("unstage", "", path)} className="git-ghost-btn" title="Unstage">
                          −
                        </button>
                      )}
                      {isTracked && isUnstaged && (
                        <button type="button" onClick={() => run("discard", "", path)} className="git-ghost-btn text-red-300" title="Discard changes">
                          <RotateCcw size={11} />
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}

          {diff && (
            <DiffViewer
              text={diff}
              path={diffPath}
              defaultSplit={defaultDiffLayout === "split"}
              onReview={
                onPromptChat
                  ? () =>
                      onPromptChat(
                        `Review this Git diff for \`${diffPath}\` for bugs, edge cases, and cleaner improvements:\n\`\`\`diff\n${diff.slice(0, 12000)}\n\`\`\``,
                      )
                  : undefined
              }
            />
          )}

          {/* Commit strip */}
          <div className="space-y-2 border-t border-white/[0.08] pt-3">
            <div className="flex items-center justify-between gap-2 text-[11px] text-zinc-400">
              <span>{status.staged ? "Staged ready to commit" : "Stage files to commit"}</span>
              <div className="flex items-center gap-1.5">
                {status.changes.length > 0 && (
                  <button type="button" onClick={() => run("stage_all")} className="git-ghost-btn">
                    Stage all
                  </button>
                )}
                {status.staged && model?.selectedModel && (
                  <button
                    type="button"
                    disabled={drafting}
                    onClick={() => void draftCommitMessage()}
                    className="git-ghost-btn text-red-300"
                    title="Draft commit message with active model"
                  >
                    <Sparkles size={11} />
                    {drafting ? "Drafting…" : "Draft"}
                  </button>
                )}
              </div>
            </div>
            <textarea
              rows={2}
              placeholder="Commit message…"
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              className="text-[12px]"
            />
            <div className="flex items-center gap-2">
              <button
                type="button"
                className="primary flex-1"
                disabled={!status.staged || !message.trim()}
                onClick={() => run("commit", message)}
              >
                Commit
              </button>
              <button
                type="button"
                onClick={() => run("push")}
                className="!px-3"
              >
                Push
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Pull requests sub-tab */}
      {subTab === "prs" && (
        <div className="flex flex-col gap-2.5">
          {!prState ? (
            <p className="py-4 text-[12px] text-zinc-500">Checking GitHub CLI…</p>
          ) : !prState.available ? (
            <div className="space-y-1.5 py-3 text-[12px] text-zinc-400">
              <div className="flex items-center gap-2 text-zinc-300">
                <GitPullRequest size={14} />
                <span>{prState.reason || "GitHub CLI unavailable"}</span>
              </div>
              <p className="text-[11px] text-zinc-500">
                Install GitHub CLI (<code className="text-zinc-300">gh</code>) and run{" "}
                <code className="text-zinc-300">gh auth login</code> to list and create PRs here.
              </p>
            </div>
          ) : (
            <>
              <div className="flex items-center justify-between">
                <span className="text-[11.5px] text-zinc-400">{prState.prs.length} open PR(s)</span>
                <button
                  type="button"
                  onClick={() => setShowCreatePR((v) => !v)}
                  className="git-ghost-btn text-red-300"
                >
                  <Plus size={12} />
                  Create PR
                </button>
              </div>
              {showCreatePR && (
                <div className="space-y-2 border-y border-white/[0.08] py-2.5">
                  <input
                    placeholder="PR title"
                    value={prTitle}
                    onChange={(e) => setPrTitle(e.target.value)}
                  />
                  <textarea
                    rows={3}
                    placeholder="PR description (optional)"
                    value={prBody}
                    onChange={(e) => setPrBody(e.target.value)}
                  />
                  <button
                    type="button"
                    className="primary"
                    disabled={!prTitle.trim()}
                    onClick={() => run("pr_create", prTitle.trim(), "", prBody.trim())}
                  >
                    Publish PR
                  </button>
                </div>
              )}
              {prState.prs.length === 0 ? (
                <p className="py-3 text-[12px] text-zinc-500">No open pull requests.</p>
              ) : (
                <div className="divide-y divide-white/[0.06]">
                  {prState.prs.map((pr) => (
                    <a
                      key={pr.number}
                      href={pr.url}
                      target="_blank"
                      rel="noreferrer"
                      className="flex items-start justify-between gap-2 py-2 text-[12px] hover:bg-white/[0.03] px-1 rounded"
                    >
                      <div className="min-w-0">
                        <div className="truncate font-medium text-zinc-200">
                          <span className="mr-1.5 font-mono text-zinc-500">#{pr.number}</span>
                          {pr.title}
                        </div>
                        <div className="truncate text-[10.5px] text-zinc-500">
                          {pr.headRefName}
                          {pr.author?.login ? ` · ${pr.author.login}` : ""}
                        </div>
                      </div>
                      <ExternalLink size={12} className="mt-1 shrink-0 text-zinc-500" />
                    </a>
                  ))}
                </div>
              )}
            </>
          )}
        </div>
      )}

      {/* History sub-tab */}
      {subTab === "history" && (
        <div className="divide-y divide-white/[0.06]">
          {commits.length === 0 ? (
            <p className="py-4 text-[12px] text-zinc-500">No commits yet.</p>
          ) : (
            commits.map((c) => (
              <div key={c.hash} className="py-2 text-[12px]">
                <div className="flex items-baseline justify-between gap-2">
                  <span className="truncate font-medium text-zinc-200">{c.subject}</span>
                  <span className="shrink-0 font-mono text-[10.5px] text-zinc-500">{c.shortHash}</span>
                </div>
                <div className="text-[10.5px] text-zinc-500">
                  {c.author} · {c.date}
                </div>
              </div>
            ))
          )}
        </div>
      )}
    </fieldset>
  );
}
