import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { BracketsCurlyIcon, CodeIcon, GitBranchIcon, PlugsIcon, NotebookIcon, TerminalWindowIcon, UsersThreeIcon, XIcon } from "@phosphor-icons/react";
import { FileCode, Folder, FolderOpen } from "lucide-react";
import { TreeView, type TreeNode } from "@/components/ui/TreeView";
import { getMemory, memoryKey, project, type Model, type Options, type ProjectIndex, type Tool } from "./api";
import GitPanel from "./GitPanel";
import { TerminalPane } from "./BottomTerminal";
import type { DocumentState } from "./Editor";
import "./project.css";

const Editor = lazy(() => import("./Editor"));
const tabs = [
  ["Code", CodeIcon], ["Git", GitBranchIcon], ["Terminal", TerminalWindowIcon],
  ["Memory", NotebookIcon], ["MCP", PlugsIcon], ["Team", UsersThreeIcon],
] as const;
const roles = [
  ["developer", "Developer", "Trace dependencies and propose focused implementation changes."],
  ["reviewer", "Reviewer", "Find regressions, edge cases and data-loss risks."],
  ["tester", "Tester", "Design reproducible tests and identify gaps in coverage."],
];
type Props = {
  root: string; name: string; open: boolean; close: () => void; version: number;
  options: Options; configure: (options: Options) => void; model: Model;
  attach: (path: string, value: string) => void; dirtyRef: { current: boolean };
  activeTab?: string; onTabChange?: (tab: string) => void;
  initialGitSubTab?: "changes" | "prs" | "history";
  defaultDiffLayout?: "unified" | "split";
  onDockTerminal?: () => void;
  onOpenWorkspace?: (item: { name: string; path: string }) => void;
  onPromptChat?: (text: string) => void;
};

export default function ProjectPanel({
  root, name, open, close, version, options, configure, model, attach, dirtyRef,
  activeTab, onTabChange, initialGitSubTab, defaultDiffLayout, onDockTerminal, onOpenWorkspace, onPromptChat,
}: Props) {
  const [tab, setTab] = useState<string>(activeTab || "Code");
  useEffect(() => {
    if (activeTab && activeTab !== tab) setTab(activeTab);
  }, [activeTab]);
  const selectTab = (next: string) => {
    setTab(next);
    setError("");
    onTabChange?.(next);
  };
  const [width, setWidth] = useState(510);
  const [index, setIndex] = useState<ProjectIndex>({ files: [], symbols: [], partial: false });
  const [query, setQuery] = useState("");
  const [file, setFile] = useState<DocumentState>();
  const [draft, setDraft] = useState(() => getMemory(root));
  const [notesSaved, setNotesSaved] = useState(false);
  const [endpoint, setEndpoint] = useState(options.endpoint || "http://127.0.0.1:8000/mcp");
  const [catalog, setCatalog] = useState<Tool[]>(options.tools);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  const refresh = () => setTick(t => t + 1);
  const loading = useRef(0);
  const noopReg = useRef(() => {}).current;
  const dirty = Boolean(file && (file.content !== file.original || !file.revision));
  const currentFile = useRef(file);
  currentFile.current = file;
  useEffect(() => {
    dirtyRef.current = dirty || draft !== getMemory(root);
    const warn = (e: BeforeUnloadEvent) => { if (dirtyRef.current) { e.preventDefault(); e.returnValue = true; } };
    window.addEventListener("beforeunload", warn);
    return () => { dirtyRef.current = false; window.removeEventListener("beforeunload", warn); };
  }, [dirty, draft, notesSaved, root, dirtyRef]);
  useEffect(() => {
    if (!open) return;
    const job = new AbortController();
    project<ProjectIndex>(root, "index", { refresh: true }, job.signal)
      .then(setIndex).catch(e => { if (!job.signal.aborted) setError(e.message); });
    return () => job.abort();
  }, [open, version, tick, root]);

  // Reconcile Git switches, terminal writes and approved agent edits without
  // replacing a draft typed while the filesystem request was in flight.
  useEffect(() => {
    const snapshot = currentFile.current;
    if (!open || !snapshot?.revision) return;
    const job = new AbortController();
    project<{ content: string; revision: string }>(root, "file", { path: snapshot.path }, job.signal)
      .then(data => {
        if (job.signal.aborted || snapshot.revision === data.revision) return;
        const latest = currentFile.current;
        if (latest?.path !== snapshot.path || latest.revision !== snapshot.revision) return;
        if (latest.original !== latest.content) {
          setError("File changed on disk. Your draft is intact. Copy it before reloading.");
        } else {
          setFile(previous => previous === latest ? { ...latest, ...data, original: data.content } : previous);
        }
      })
      .catch(e => {
        if (!job.signal.aborted && currentFile.current?.path === snapshot.path) setError(e.message);
      });
    return () => job.abort();
  }, [open, version, tick, root]);

  async function load(path: string, line = 0, reload = false) {
    if (path === file?.path && !reload) { setFile({ ...file, line }); setQuery(""); return; }
    if (dirty && !window.confirm("Discard unsaved edits to " + file.path + "?")) return;
    const id = ++loading.current;
    setError("");
    try {
      const result = await project<{ content: string; revision: string }>(root, "file", { path });
      if (id !== loading.current) return;
      setFile({ ...result, path, original: result.content, line });
      setQuery("");
    } catch (e) { setError(e.message); }
  }
  async function connect() {
    setBusy(true);
    setError("");
    try {
      const list = await project<Tool[]>(root, "mcp", { value: endpoint.trim() });
      setCatalog(list);
      configure({ ...options, endpoint: endpoint.trim(), tools: [] });
    } catch (e) { setError(e.message); }
    finally { setBusy(false); }
  }
  const q = query.toLowerCase().trim();
  const matches = q ? index.symbols.filter(s => s.name.toLowerCase().includes(q)).slice(0, 60) : [];
  const paths = index.files.filter(path => path.toLowerCase().includes(q)).slice(0, 150);
  const treeItems = useMemo<TreeNode[]>(() => {
    const rootNodes: TreeNode[] = [];
    const dirMap = new Map<string, TreeNode>();
    for (const fullPath of paths) {
      const parts = fullPath.split("/").filter(Boolean);
      let parentChildren = rootNodes;
      let acc = "";
      for (let i = 0; i < parts.length; i++) {
        const part = parts[i];
        acc = acc ? `${acc}/${part}` : part;
        const isFile = i === parts.length - 1;
        if (isFile) {
          parentChildren.push({
            id: fullPath,
            label: part,
            icon: <FileCode size={14} />,
          });
        } else {
          let dirNode = dirMap.get(acc);
          if (!dirNode) {
            dirNode = {
              id: `dir:${acc}`,
              label: part,
              icon: <Folder size={14} />,
              openIcon: <FolderOpen size={14} />,
              children: [],
            };
            dirMap.set(acc, dirNode);
            parentChildren.push(dirNode);
          }
          parentChildren = dirNode.children!;
        }
      }
    }
    return rootNodes;
  }, [paths]);
  return <aside aria-label="Project tools" className="work-panel" style={{ width, display: open ? "flex" : "none" }}>
    <div role="separator" aria-label="Resize panel" className="work-grip" onPointerDown={e => e.currentTarget.setPointerCapture(e.pointerId)}
      onPointerMove={e => { if (e.currentTarget.hasPointerCapture(e.pointerId)) setWidth(Math.max(390, Math.min(window.innerWidth * .65, window.innerWidth - e.clientX))); }} />
    <header className="work-row">
      <BracketsCurlyIcon size={20} className="text-red-400" />
      <div className="min-w-0 grow"><strong>{name}</strong><div title={root} className="truncate text-[11px] text-zinc-500">{root}</div></div>
      <button aria-label="Hide project tools" onClick={close}><XIcon size={16} /></button>
    </header>
    <nav>{tabs.map(([label, Icon]) => <button key={label} aria-pressed={tab === label} onClick={() => selectTab(label)}>
      <Icon size={16}/>{label}{label === "Code" && dirty ? " •" : ""}
    </button>)}</nav>
    <div className="work-body">
      {error && <div role="alert" className="mb-3 break-words text-red-300">{error}</div>}
      <div hidden={tab !== "Code"}>
        <div className="work-stack">
          <div className="work-row"><input placeholder="Find file or symbol" value={query} onChange={e => setQuery(e.target.value)} />
            <button onClick={refresh}>Refresh</button>
            <button onClick={() => {
              const path = window.prompt("New file path, relative to project")?.trim();
              if (!path || (dirty && !window.confirm("Discard unsaved edits?"))) return;
              loading.current++;
              setFile({ path, content: "", original: "", revision: "", line: 0 });
              setQuery("");
            }}>New file</button>
          </div>
          <div className="work-caption">{index.files.length} {index.files.length === 1 ? "file" : "files"} · {index.symbols.length} {index.symbols.length === 1 ? "symbol" : "symbols"}{index.partial ? " · Partial index" : ""}</div>
          <div className={file ? "work-files max-h-44" : "work-files"}>
            {matches.map(s => <button key={s.path + ":" + s.line} onClick={() => load(s.path, s.line)}>
              <b className="text-red-300">{s.name}</b> <span>{s.path}:{s.line}</span></button>)}
            {q ? (
              paths.map(path => <button key={path} aria-pressed={file?.path === path} title={path} onClick={() => load(path)}>{path}</button>)
            ) : (
              <TreeView
                items={treeItems}
                selected={file?.path ?? null}
                onSelect={(id, node) => {
                  if (!node.children) load(id);
                }}
                aria-label="Project files"
              />
            )}
            {paths.length === 150 && <p>Type to narrow the file list.</p>}
            {q && !paths.length && !matches.length && <p>No matches</p>}
          </div>
          {file && <Suspense fallback={<p>Loading editor…</p>}>
            <Editor key={file.path} file={file} root={root} model={model} symbols={index.symbols}
              update={next => setFile(current => current?.path === next.path ? next : current)}
              refresh={refresh} reload={() => load(file.path, 0, true)} attach={attach} />
          </Suspense>}
        </div>
      </div>
      {tab === "Git" && (
        <GitPanel
          root={root}
          dirty={dirty}
          changed={refresh}
          model={model}
          initialSubTab={initialGitSubTab}
          defaultDiffLayout={defaultDiffLayout}
          onOpenWorkspace={onOpenWorkspace}
          onPromptChat={onPromptChat}
        />
      )}
      {tab === "Terminal" && (
        <div className="work-stack h-[68vh]">
          <div className="work-row">
            <strong>Interactive shell</strong>
            {onDockTerminal && (
              <button type="button" onClick={onDockTerminal}>
                Dock bottom
              </button>
            )}
          </div>
          <div className="min-h-0 flex-1 overflow-hidden rounded-lg border border-white/[0.08] bg-[#08080b]">
            <TerminalPane
              tab={{ id: "side-" + root, title: "PowerShell", shell: "powershell", cwd: root }}
              active={true}
              onRegisterBuffer={noopReg}
              onChanged={refresh}
            />
          </div>
        </div>
      )}
      {tab === "Memory" && <div className="work-stack">
        <h3>Project memory</h3>
        <p>Keep conventions, build commands and decisions for this folder. Saved locally in this browser and included in native and Ollama agent requests. Avoid secrets.</p>
        <textarea rows={14} maxLength={1500} placeholder="Project notes" value={draft} onChange={e => { setDraft(e.target.value); setNotesSaved(false); }} />
        <div className="work-row">
          <span>{draft.length} / 1500</span>
          <button className="primary" onClick={() => {
            try { localStorage.setItem(memoryKey(root), draft); setNotesSaved(true); }
            catch { setError("Local storage unavailable"); }
          }}>Save memory</button>
          {notesSaved && <span role="status">Saved</span>}
        </div>
      </div>}
      {tab === "Team" && <div className="work-stack">
        <h3>Specialists</h3><p>Selected specialists inspect the project independently before each local agent answer. They run in sequence using the selected model and cannot write files or run commands.</p>
        {roles.map(([id, label, about]) => <label key={id}>
          <input type="checkbox" checked={options.specialists.includes(id)} onChange={e => configure({ ...options,
            specialists: e.target.checked ? [...options.specialists, id] : options.specialists.filter(s => s !== id) })} />
          <span><strong>{label}</strong><p>{about}</p></span>
        </label>)}
      </div>}
      {tab === "MCP" && <div className="work-stack">
        <h3>MCP tools</h3>
        <p>Connect a trusted Streamable HTTP server. Enable up to 12 tools for this session. Each call requires approval before arguments are sent. Plan mode disables external tools.</p>
        <input aria-label="MCP endpoint" value={endpoint} disabled={busy || !!options.endpoint} onChange={e => setEndpoint(e.target.value)} />
        {options.endpoint ? <button onClick={() => { setCatalog([]); configure({ ...options, endpoint: "", tools: [] }); }}>Disconnect</button>
          : <button disabled={busy || !endpoint.trim()} onClick={connect}>{busy ? "Connecting…" : "Connect"}</button>}
        {options.endpoint && <p>{options.tools.length} enabled · {catalog.length} available</p>}
        {catalog.map(tool => {
          const selected = options.tools.some(t => t.name === tool.name);
          return <label key={tool.name}><input type="checkbox" checked={selected} disabled={!selected && options.tools.length >= 12}
            onChange={() => configure({ ...options, tools: selected ? options.tools.filter(t => t.name !== tool.name) : [...options.tools, tool] })} />
            <span><strong>{tool.name}</strong><p>{tool.description}</p></span>
          </label>;
        })}
      </div>}
    </div>
  </aside>;
}
