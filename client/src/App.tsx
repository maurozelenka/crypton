import { useEffect, useRef, useState } from "react";
import mermaid from "mermaid";
import {
  ArchiveIcon,
  ArrowsClockwiseIcon,
  CaretDownIcon,
  CheckCircleIcon,
  CheckIcon,
  ColumnsIcon,
  CopyIcon,
  CpuIcon,
  DotsThreeIcon,
  DownloadSimpleIcon,
  EnvelopeSimpleIcon,
  FileTextIcon,
  FolderIcon,
  FolderOpenIcon,
  GearSixIcon,
  GitForkIcon,
  GlobeIcon,
  MagnifyingGlassIcon,
  MicrophoneIcon,
  NavigationArrowIcon,
  PencilSimpleIcon,
  PlusIcon,
  PushPinSimpleIcon,
  SidebarSimpleIcon,
  SlidersHorizontalIcon,
  SpeakerHighIcon,
  StopIcon,
  ThumbsDownIcon,
  ThumbsUpIcon,
  TrashIcon,
  UploadSimpleIcon,
  XIcon,
} from "@phosphor-icons/react";
import { Bubble, BubbleContent, BubbleGroup } from "@/components/kashy/bubble";
import { DotRingLoader } from "@/components/kashy/dot-ring-loader";
import {
  Trace,
  TraceCollapsible,
  TraceCollapsibleContent,
  TraceCollapsibleTrigger,
  TraceDescription,
  TraceIcon,
  TraceLine,
  TraceTitle,
} from "@/components/kashy/trace";
import { highlightCode, MarkdownRenderer } from "@/components/MarkdownRenderer";
import { ModelPicker } from "@/components/ModelPicker";
import { GlassButton } from "@/components/liquid-glass/glass-button";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassSlider, GlassSwitch, GlassTabs } from "@/components/ui/glass-controls";
import { SlideToConfirm } from "@/components/ui/slide-to-confirm";
import { cn } from "@/lib/utils";

type Attachment = {
  id: string;
  name: string;
  size: number;
  kind: "image" | "text";
  content: string;
  previewUrl?: string;
};

type InferenceStats = {
  tokPerSec?: string;
  ttft?: string;
  tokens?: number;
};

type CompareBranch = {
  model: string;
  content: string;
  reasoning?: string;
  thoughtTime?: string;
  stats?: InferenceStats;
  done?: boolean;
};

type WebSource = {
  title: string;
  url: string;
  snippet: string;
};

type AgentStep = {
  id?: string;
  tool: string;
  target?: string;
  args: string;
  preview?: string;
  output?: string;
  summary?: string;
  status: "running" | "pending_approval" | "done" | "rejected";
};

type Message = {
  id: string;
  role: "user" | "assistant";
  content: string;
  apiContent?: string;
  images?: string[];
  attachments?: { name: string; kind: "image" | "text"; previewUrl?: string }[];
  sources?: WebSource[];
  agentSteps?: AgentStep[];
  searchingWeb?: boolean;
  reasoning?: string;
  thoughtTime?: string;
  stats?: InferenceStats;
  rating?: "up" | "down";
  compare?: [CompareBranch, CompareBranch];
  model?: string;
  timestamp: string;
};

type Thread = {
  id: string;
  pinned?: boolean;
  archived?: boolean;
  unread?: boolean;
  workspaceName?: string;
  title: string;
  messages: Message[];
  updatedAt: number;
};

type OllamaModel = {
  name: string;
  size?: number;
};

type EffortLevel = "fast" | "balanced" | "deep";

const EFFORT_PROFILES: Record<
  EffortLevel,
  {
    label: string;
    desc: string;
    numCtx: number;
    temperature: number;
    maxSteps: number;
    stepIdx: number;
  }
> = {
  fast: {
    label: "Fast",
    desc: "Instant replies · 4K ctx · 2 agent steps",
    numCtx: 4096,
    temperature: 0.4,
    maxSteps: 2,
    stepIdx: 0,
  },
  balanced: {
    label: "Balanced",
    desc: "Speed & quality · 8K ctx · 5 agent steps",
    numCtx: 8192,
    temperature: 0.7,
    maxSteps: 5,
    stepIdx: 1,
  },
  deep: {
    label: "Deep",
    desc: "Max reasoning · 16K ctx · 8 agent steps",
    numCtx: 16384,
    temperature: 0.6,
    maxSteps: 8,
    stepIdx: 2,
  },
};

type Settings = {
  provider: "native" | "ollama" | "openai";
  baseUrl: string;
  apiKey: string;
  temperature: number;
  numCtx: number;
  effort: EffortLevel;
  systemPrompt: string;
  selectedModel: string;
  presetIndex: number;
};

const BACKEND_PRESETS = [
  { label: "Crypton Native", provider: "native" as const, baseUrl: "" },
  { label: "Ollama", provider: "ollama" as const, baseUrl: "http://127.0.0.1:11434" },
  { label: "LM Studio", provider: "openai" as const, baseUrl: "http://127.0.0.1:1234/v1" },
  { label: "OpenUncensored", provider: "openai" as const, baseUrl: "https://api.openuncensored.com/v1" },
  { label: "OpenRouter", provider: "openai" as const, baseUrl: "https://openrouter.ai/api/v1" },
  { label: "Groq", provider: "openai" as const, baseUrl: "https://api.groq.com/openai/v1" },
];

const STORAGE_THREADS = "crimsongpt_kashy_threads_v3";
const STORAGE_ACTIVE_THREAD = "crimsongpt_active_thread_v1";
const STORAGE_SETTINGS = "crimsongpt_kashy_settings_v3";
const STORAGE_WORKSPACES = "crimsongpt_workspaces_v1";

type WorkspaceItem = {
  name: string;
  path: string;
};

const RECOMMENDED_MODELS = [
  {
    name: "DeepSeek V4 Pro 4B",
    tag: "Uncensored · Light",
    disk: "3.2 GB",
    ram: "6 GB RAM",
    cmd: "ollama pull hf.co/mradermacher/DeepSeek-V4-Pro-Qwen3.5-4B-UNCENSORED-heretic-GGUF:Q4_K_M",
  },
  {
    name: "Llama 3 Lexi 8B",
    tag: "Uncensored · Balanced",
    disk: "4.9 GB",
    ram: "8–10 GB RAM",
    cmd: "ollama pull godmoded/llama3-lexi-uncensored:latest",
  },
  {
    name: "Dolphin Mistral 7B",
    tag: "Uncensored · Fast",
    disk: "4.1 GB",
    ram: "8 GB RAM",
    cmd: "ollama pull dolphin-mistral:latest",
  },
  {
    name: "Dolphin Llama 3 8B",
    tag: "Uncensored · Coding",
    disk: "4.7 GB",
    ram: "8–10 GB RAM",
    cmd: "ollama pull dolphin-llama3:8b",
  },
];

function loadJson<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key);
    return raw ? (JSON.parse(raw) as T) : fallback;
  } catch {
    return fallback;
  }
}

function splitReasoning(raw: string): { reasoning: string; content: string } {
  const openTag = "<think>";
  const closeTag = "</think>";
  const start = raw.indexOf(openTag);
  if (start === -1) return { reasoning: "", content: raw };
  const end = raw.indexOf(closeTag, start + openTag.length);
  if (end === -1) {
    return {
      reasoning: raw.slice(start + openTag.length).trim(),
      content: raw.slice(0, start).trim(),
    };
  }
  const reasoning = raw.slice(start + openTag.length, end).trim();
  const content = (raw.slice(0, start) + raw.slice(end + closeTag.length)).trim();
  return { reasoning, content };
}

function splitParagraphBubbles(content: string): string[] {
  return [content];
}

export default function App() {
  const [threads, setThreads] = useState<Thread[]>(() => loadJson(STORAGE_THREADS, []));
  const [activeThreadId, setActiveThreadId] = useState<string | null>(() => {
    const saved = loadJson<Thread[]>(STORAGE_THREADS, []);
    const lastId = localStorage.getItem(STORAGE_ACTIVE_THREAD);
    if (lastId && saved.some((t) => t.id === lastId)) return lastId;
    return saved[0]?.id ?? null;
  });
  const [settings, setSettings] = useState<Settings>(() => {
    const saved = loadJson<Partial<Settings>>(STORAGE_SETTINGS, {});
    return {
      provider: saved.provider ?? "native",
      baseUrl: saved.baseUrl ?? "",
      apiKey: saved.apiKey ?? "",
      temperature: saved.temperature ?? 0.7,
      numCtx: saved.numCtx ?? 8192,
      effort: saved.effort === "fast" || saved.effort === "deep" ? saved.effort : "balanced",
      systemPrompt: saved.systemPrompt ?? "",
      selectedModel: saved.selectedModel ?? "",
      presetIndex: saved.presetIndex ?? 0,
    };
  });
  const [hardware, setHardware] = useState<{
    totalRamGb: number;
    freeRamGb: number;
    gpuName?: string;
    vramGb?: number;
  } | null>(null);
  const [speakingId, setSpeakingId] = useState<string | null>(null);

  const toggleSpeak = (msgId: string, rawText: string) => {
    if (typeof window === "undefined" || !("speechSynthesis" in window)) return;
    window.speechSynthesis.cancel();
    if (speakingId === msgId) {
      setSpeakingId(null);
      return;
    }
    const clean = rawText
      .replace(/```[\s\S]*?```/g, " code block ")
      .replace(/[#*_`>|]/g, " ")
      .replace(/\s+/g, " ")
      .trim();
    if (!clean) return;
    const utter = new SpeechSynthesisUtterance(clean);
    utter.onend = () => setSpeakingId((cur) => (cur === msgId ? null : cur));
    utter.onerror = () => setSpeakingId((cur) => (cur === msgId ? null : cur));
    setSpeakingId(msgId);
    window.speechSynthesis.speak(utter);
  };

  const [models, setModels] = useState<OllamaModel[]>([]);
  const [ollamaOnline, setOllamaOnline] = useState<boolean | null>(null);
  const [showSidebar, setShowSidebar] = useState(true);
  const [showSearch, setShowSearch] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [input, setInput] = useState("");
  const [attachments, setAttachments] = useState<Attachment[]>([]);
  const [promptFocused, setPromptFocused] = useState(false);
  const [isListening, setIsListening] = useState(false);
  const [isStreaming, setIsStreaming] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [compareMode, setCompareMode] = useState(false);
  const [compareModelB, setCompareModelB] = useState("");
  const [webSearch, setWebSearch] = useState(false);
  const [workspaces, setWorkspaces] = useState<WorkspaceItem[]>(() =>
    loadJson<WorkspaceItem[]>(STORAGE_WORKSPACES, []),
  );
  const [activeWorkspace, setActiveWorkspace] = useState<WorkspaceItem | null>(() => {
    const saved = loadJson<WorkspaceItem[]>(STORAGE_WORKSPACES, []);
    return saved[0] ?? null;
  });
  const [workspaceOpen, setWorkspaceOpen] = useState(false);
  const [pickingFolder, setPickingFolder] = useState(false);
  const [plusMenuOpen, setPlusMenuOpen] = useState(false);
  const [showCloneInput, setShowCloneInput] = useState(false);
  const [cloneRepoUrl, setCloneRepoUrl] = useState("");
  const [cloningRepo, setCloningRepo] = useState(false);
  const plusMenuRef = useRef<HTMLDivElement | null>(null);
  const workspaceRef = useRef<HTMLDivElement | null>(null);
  const [fileTreeOpen, setFileTreeOpen] = useState(false);
  const [workspaceFiles, setWorkspaceFiles] = useState<string[]>([]);
  const [fileTreeQuery, setFileTreeQuery] = useState("");
  const [loadingTree, setLoadingTree] = useState(false);
  const fileTreeRef = useRef<HTMLDivElement | null>(null);
  const [viewerFile, setViewerFile] = useState<{
    path: string;
    name: string;
    content: string;
  } | null>(null);
  const [viewerWidth, setViewerWidth] = useState(500);
  const resizingViewerRef = useRef(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [cmdQuery, setCmdQuery] = useState("");
  const [cmdIdx, setCmdIdx] = useState(0);
  const [toasts, setToasts] = useState<{ id: number; text: string }[]>([]);

  const showToast = (text: string) => {
    const id = Date.now() + Math.random();
    setToasts((prev) => [...prev.slice(-2), { id, text }]);
    window.setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 2600);
  };
  const [showArchived, setShowArchived] = useState(false);
  const [sidebarGroupBy, setSidebarGroupBy] = useState<"date" | "model" | "folder" | "none">("date");
  const [sidebarSortBy, setSidebarSortBy] = useState<"updated" | "oldest" | "title">("updated");
  const [archivedOnly, setArchivedOnly] = useState(false);
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [filterOpen, setFilterOpen] = useState(false);
  const filterRef = useRef<HTMLDivElement | null>(null);
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameDraft, setRenameDraft] = useState("");
  const [contextMenu, setContextMenu] = useState<{
    threadId: string;
    x: number;
    y: number;
  } | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [setupOpen, setSetupOpen] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);
  const [previewHtml, setPreviewHtml] = useState<string | null>(null);
  const [mermaidCode, setMermaidCode] = useState<string | null>(null);
  const [mermaidSvg, setMermaidSvg] = useState("");
  const [mermaidError, setMermaidError] = useState("");

  const messagesEndRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const backupInputRef = useRef<HTMLInputElement | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const recognitionRef = useRef<any>(null);
  const stateHydratedRef = useRef(false);
  const latestPersistRef = useRef<string>("");

  const handleFileSelect = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files || []);
    if (!files.length) return;
    const loaded: Attachment[] = [];

    for (const file of files.slice(0, 6)) {
      const isImage = file.type.startsWith("image/");
      if (isImage) {
        const dataUrl = await new Promise<string>((resolve) => {
          const reader = new FileReader();
          reader.onload = () => resolve(String(reader.result || ""));
          reader.readAsDataURL(file);
        });
        const base64 = dataUrl.includes(",") ? dataUrl.split(",")[1] : dataUrl;
        loaded.push({
          id: `att-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
          name: file.name,
          size: file.size,
          kind: "image",
          content: base64,
          previewUrl: dataUrl,
        });
      } else {
        const rawText = await file.text().catch(() => "");
        const clipped =
          rawText.length > 120_000
            ? rawText.slice(0, 120_000) + "\n... [truncated to 120 KB]"
            : rawText;
        loaded.push({
          id: `att-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
          name: file.name,
          size: file.size,
          kind: "text",
          content: clipped,
        });
      }
    }

    setAttachments((prev) => [...prev, ...loaded].slice(0, 8));
    e.target.value = "";
  };

  const toggleVoice = () => {
    if (isListening) {
      recognitionRef.current?.stop();
      setIsListening(false);
      return;
    }
    const SpeechRec = (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition;
    if (!SpeechRec) {
      alert("Your browser does not support voice dictation (SpeechRecognition).");
      return;
    }
    const rec = new SpeechRec();
    rec.lang = "en-US";
    rec.interimResults = true;
    rec.continuous = false;
    const baseText = input;
    rec.onresult = (event: any) => {
      let transcript = "";
      for (let i = 0; i < event.results.length; i++) {
        transcript += event.results[i][0].transcript;
      }
      setInput((baseText ? baseText + " " : "") + transcript.trim());
    };
    rec.onerror = () => setIsListening(false);
    rec.onend = () => setIsListening(false);
    recognitionRef.current = rec;
    setIsListening(true);
    rec.start();
  };

  const activeThread = threads.find((t) => t.id === activeThreadId) ?? null;

  // Hydrate persistent local state from disk (%APPDATA%/Crypton/state.json) on startup
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const resp = await fetch("/api/state", { cache: "no-store" });
        if (!resp.ok || cancelled) return;
        const data = (await resp.json()) as {
          empty?: boolean;
          threads?: Thread[];
          activeThreadId?: string | null;
          workspaces?: WorkspaceItem[];
          activeWorkspace?: WorkspaceItem | null;
        };
        if (!data.empty) {
          if (Array.isArray(data.threads) && data.threads.length > 0) {
            setThreads((localPrev) => {
              const byId = new Map<string, Thread>();
              for (const t of localPrev) {
                if (t && t.id) byId.set(t.id, t);
              }
              for (const t of data.threads!) {
                if (!t || !t.id) continue;
                const existing = byId.get(t.id);
                if (
                  !existing ||
                  (t.updatedAt || 0) > (existing.updatedAt || 0) ||
                  (t.messages?.length || 0) > (existing.messages?.length || 0)
                ) {
                  byId.set(t.id, t);
                }
              }
              return Array.from(byId.values()).sort(
                (a, b) => (b.updatedAt || 0) - (a.updatedAt || 0),
              );
            });
          }
          if (data.activeThreadId) {
            setActiveThreadId(data.activeThreadId);
          }
          if (Array.isArray(data.workspaces) && data.workspaces.length > 0) {
            setWorkspaces(data.workspaces);
          }
          if (data.activeWorkspace) {
            setActiveWorkspace(data.activeWorkspace);
          }
        }
      } catch {
        // Fallback to localStorage seamlessly when running without /api/state
      } finally {
        stateHydratedRef.current = true;
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_THREADS, JSON.stringify(threads));
    } catch {}
  }, [threads]);

  useEffect(() => {
    try {
      if (activeThreadId) localStorage.setItem(STORAGE_ACTIVE_THREAD, activeThreadId);
      else localStorage.removeItem(STORAGE_ACTIVE_THREAD);
    } catch {}
  }, [activeThreadId]);

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_SETTINGS, JSON.stringify(settings));
    } catch {}
  }, [settings]);

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_WORKSPACES, JSON.stringify(workspaces));
    } catch {}
  }, [workspaces]);

  // Auto-save full state to disk (%APPDATA%/Crypton/state.json) + flush on window close
  useEffect(() => {
    const serialized = JSON.stringify({
      version: 1,
      threads,
      activeThreadId,
      workspaces,
      activeWorkspace,
    });
    latestPersistRef.current = serialized;
    if (!stateHydratedRef.current) return;

    const timer = window.setTimeout(() => {
      fetch("/api/state", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: serialized,
      }).catch(() => {});
    }, 350);
    return () => window.clearTimeout(timer);
  }, [threads, activeThreadId, workspaces, activeWorkspace]);

  useEffect(() => {
    const flushNow = () => {
      if (!stateHydratedRef.current || !latestPersistRef.current) return;
      try {
        const blob = new Blob([latestPersistRef.current], { type: "application/json" });
        navigator.sendBeacon("/api/state", blob);
      } catch {}
    };
    window.addEventListener("beforeunload", flushNow);
    return () => window.removeEventListener("beforeunload", flushNow);
  }, []);

  useEffect(() => {
    if (!plusMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (plusMenuRef.current && !plusMenuRef.current.contains(e.target as Node)) {
        setPlusMenuOpen(false);
        setShowCloneInput(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [plusMenuOpen]);

  const cloneGitHubRepo = async () => {
    const repo = cloneRepoUrl.trim();
    if (!repo || cloningRepo) return;
    setCloningRepo(true);
    try {
      const resp = await fetch("/api/workspace/clone", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ repo }),
      });
      const data = (await resp.json()) as { path?: string; name?: string; error?: string };
      if (!resp.ok || !data.path) {
        showToast(data.error || "Could not clone repository");
        return;
      }
      const item: WorkspaceItem = { name: data.name || repo, path: data.path };
      setActiveWorkspace(item);
      setWorkspaces((prev) => [item, ...prev.filter((w) => w.path !== item.path)].slice(0, 8));
      setCloneRepoUrl("");
      setShowCloneInput(false);
      setPlusMenuOpen(false);
      showToast(`Opened repo: ${item.name}`);
    } catch {
      showToast("Failed to clone repository");
    } finally {
      setCloningRepo(false);
    }
  };

  useEffect(() => {
    if (!workspaceOpen) return;
    const onDown = (e: MouseEvent) => {
      if (workspaceRef.current && !workspaceRef.current.contains(e.target as Node)) {
        setWorkspaceOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [workspaceOpen]);

  useEffect(() => {
    if (!fileTreeOpen) return;
    const onDown = (e: MouseEvent) => {
      if (fileTreeRef.current && !fileTreeRef.current.contains(e.target as Node)) {
        setFileTreeOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [fileTreeOpen]);

  useEffect(() => {
    if (!filterOpen) return;
    const onDown = (e: MouseEvent) => {
      if (filterRef.current && !filterRef.current.contains(e.target as Node)) {
        setFilterOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [filterOpen]);

  const loadWorkspaceTree = async (folderPath: string) => {
    setLoadingTree(true);
    try {
      const resp = await fetch("/api/workspace/tree", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: folderPath }),
      });
      if (resp.ok) {
        const data = (await resp.json()) as { files?: string[] };
        setWorkspaceFiles(Array.isArray(data.files) ? data.files : []);
      }
    } finally {
      setLoadingTree(false);
    }
  };

  useEffect(() => {
    if (activeWorkspace?.path) {
      loadWorkspaceTree(activeWorkspace.path);
    } else {
      setWorkspaceFiles([]);
      setFileTreeOpen(false);
    }
  }, [activeWorkspace?.path]);

  const attachWorkspaceFile = async (relPath: string) => {
    if (!activeWorkspace?.path) return;
    try {
      const resp = await fetch("/api/workspace/read", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ root: activeWorkspace.path, path: relPath }),
      });
      if (!resp.ok) {
        const err = await resp.json().catch(() => ({ error: "Cannot read file" }));
        showToast(err.error || "Cannot attach binary file");
        return;
      }
      const data = (await resp.json()) as { name: string; path: string; content: string };
      setAttachments((prev) => [
        ...prev.filter((a) => a.name !== data.path),
        { id: `ws-${Date.now()}-${Math.random()}`, name: data.path, kind: "text", content: data.content, size: data.content.length },
      ]);
      showToast(`Attached ${data.path}`);
      setFileTreeOpen(false);
      textareaRef.current?.focus();
    } catch {
      showToast("Failed to read file");
    }
  };

  const openFileInViewer = async (relPath: string) => {
    if (!activeWorkspace?.path) return;
    try {
      const resp = await fetch("/api/workspace/read", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ root: activeWorkspace.path, path: relPath }),
      });
      if (!resp.ok) {
        const err = await resp.json().catch(() => ({ error: "Cannot read file" }));
        showToast(err.error || "Cannot open binary file");
        return;
      }
      const data = (await resp.json()) as { name: string; path: string; content: string };
      setViewerFile({ path: data.path, name: data.name, content: data.content });
      setFileTreeOpen(false);
    } catch {
      showToast("Failed to open file");
    }
  };

  useEffect(() => {
    const onMove = (e: MouseEvent) => {
      if (!resizingViewerRef.current) return;
      const next = Math.min(Math.max(window.innerWidth - e.clientX, 320), Math.round(window.innerWidth * 0.65));
      setViewerWidth(next);
    };
    const onUp = () => {
      resizingViewerRef.current = false;
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
    return () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
  }, []);

  const rewindToMessage = (msgIndex: number) => {
    if (!activeThread || isStreaming) return;
    const target = activeThread.messages[msgIndex];
    if (!target || target.role !== "user") return;
    setInput(target.content);
    setThreads((prev) =>
      prev.map((t) =>
        t.id === activeThread.id
          ? { ...t, messages: t.messages.slice(0, msgIndex), updatedAt: Date.now() }
          : t,
      ),
    );
    showToast("Rewound to checkpoint — edit & resend");
    setTimeout(() => textareaRef.current?.focus(), 30);
  };

  const forkAtMessage = (msgIndex: number) => {
    if (!activeThread) return;
    const sliced = activeThread.messages.slice(0, msgIndex + 1);
    const branched: Thread = {
      ...activeThread,
      id: `t-${Date.now()}`,
      title: `${activeThread.title} (branch)`,
      pinned: false,
      archived: false,
      unread: false,
      updatedAt: Date.now(),
      messages: sliced.map((m, i) => ({ ...m, id: `${m.id}-b${i}` })),
    };
    setThreads((prev) => [branched, ...prev]);
    setActiveThreadId(branched.id);
    showToast("Branched conversation from checkpoint");
  };

  const pickLocalFolder = async () => {
    if (pickingFolder) return;
    setPickingFolder(true);
    try {
      const resp = await fetch("/api/pick-folder", { method: "POST" });
      if (!resp.ok) return;
      const data = (await resp.json()) as { cancelled?: boolean; path?: string; name?: string };
      if (!data.cancelled && data.path) {
        const item: WorkspaceItem = { name: data.name || data.path, path: data.path };
        setActiveWorkspace(item);
        setWorkspaces((prev) => [item, ...prev.filter((w) => w.path !== item.path)].slice(0, 8));
        setWorkspaceOpen(false);
        showToast(`Workspace connected: ${item.name}`);
      }
    } catch {
      // ignore
    } finally {
      setPickingFolder(false);
    }
  };

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [activeThread?.messages.length, isStreaming]);

  const fetchModels = async (overrideSettings?: Settings) => {
    const activeCfg = overrideSettings ?? settings;
    setOllamaOnline(null);
    try {
      const res =
        activeCfg.provider === "openai"
          ? await fetch("/api/openai/models", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({
                baseUrl: activeCfg.baseUrl,
                apiKey: activeCfg.apiKey,
              }),
            })
          : activeCfg.provider === "native"
            ? await fetch("/api/models?provider=native")
            : await fetch("/api/models");
      if (!res.ok) throw new Error("offline");
      const data = await res.json();
      const list: OllamaModel[] = data.models || [];
      setModels(list);
      setOllamaOnline(true);
      if (list.length > 0) {
        setSettings((prev) => {
          if (prev.selectedModel && list.some((m) => m.name === prev.selectedModel)) {
            return prev;
          }
          const preferred = list.find((m) => m.name.includes("llama3-lexi-uncensored"));
          return { ...prev, selectedModel: preferred ? preferred.name : list[0].name };
        });
        setCompareModelB((prev) => {
          if (prev && list.some((m) => m.name === prev)) return prev;
          return list[1]?.name || list[0].name;
        });
      }
    } catch {
      setOllamaOnline(false);
      setModels([]);
    }
  };

  useEffect(() => {
    fetchModels();
    fetch("/api/hardware")
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (data?.totalRamGb) setHardware(data);
      })
      .catch(() => {});
  }, []);

  // Pre-warm selected Crypton Native model in GPU VRAM in the background for instant first token
  useEffect(() => {
    if (settings.provider !== "native" || !settings.selectedModel) return;
    fetch("/api/engine/warmup", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ model: settings.selectedModel, numCtx: settings.numCtx }),
    }).catch(() => {});
  }, [settings.provider, settings.selectedModel, settings.numCtx]);

  useEffect(() => {
    if (!mermaidCode) return;
    let cancelled = false;
    setMermaidSvg("");
    setMermaidError("");
    mermaid.initialize({ startOnLoad: false, theme: "dark" });
    mermaid
      .render(`mmd_${Date.now()}`, mermaidCode)
      .then(({ svg }) => {
        if (!cancelled) setMermaidSvg(svg);
      })
      .catch((err) => {
        if (!cancelled) setMermaidError(err?.message || String(err));
      });
    return () => {
      cancelled = true;
    };
  }, [mermaidCode]);

  const createNewThread = (initialTitle = "New chat") => {
    const t: Thread = {
      id: `t-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
      title: initialTitle,
      messages: [],
      updatedAt: Date.now(),
    };
    setThreads((prev) => [t, ...prev]);
    setActiveThreadId(t.id);
    return t;
  };

  const togglePin = (id: string) => {
    setThreads((prev) => prev.map((t) => (t.id === id ? { ...t, pinned: !t.pinned } : t)));
  };

  const deleteThread = (id: string) => {
    setThreads((prev) => {
      const next = prev.filter((t) => t.id !== id);
      if (activeThreadId === id) setActiveThreadId(next[0]?.id ?? null);
      return next;
    });
  };

  const startRename = (thread: Thread) => {
    setRenamingId(thread.id);
    setRenameDraft(thread.title);
    setContextMenu(null);
  };

  const commitRename = () => {
    if (!renamingId) return;
    const cleaned = renameDraft.trim();
    if (cleaned) {
      setThreads((prev) =>
        prev.map((t) => (t.id === renamingId ? { ...t, title: cleaned } : t)),
      );
    }
    setRenamingId(null);
    setRenameDraft("");
  };

  const forkThread = (id: string) => {
    const src = threads.find((t) => t.id === id);
    if (!src) return;
    const forked: Thread = {
      ...src,
      id: `t-${Date.now()}`,
      title: src.title.endsWith("(fork)") ? src.title : `${src.title} (fork)`,
      pinned: false,
      archived: false,
      unread: false,
      updatedAt: Date.now(),
      messages: src.messages.map((m, idx) => ({ ...m, id: `${m.id}-f${idx}` })),
    };
    setThreads((prev) => [forked, ...prev]);
    setActiveThreadId(forked.id);
    showToast("Forked conversation");
  };

  const toggleArchive = (id: string) => {
    const target = threads.find((t) => t.id === id);
    setThreads((prev) =>
      prev.map((t) =>
        t.id === id ? { ...t, archived: !t.archived, pinned: t.archived ? t.pinned : false } : t,
      ),
    );
    if (target) showToast(target.archived ? "Conversation restored" : "Conversation archived");
  };

  const toggleUnread = (id: string) => {
    setThreads((prev) =>
      prev.map((t) => (t.id === id ? { ...t, unread: !t.unread } : t)),
    );
  };

  const openThreadMenu = (e: React.MouseEvent, threadId: string) => {
    e.preventDefault();
    e.stopPropagation();
    const menuW = 220;
    const menuH = 290;
    const x = Math.min(e.clientX, window.innerWidth - menuW - 12);
    const y = Math.min(e.clientY, window.innerHeight - menuH - 12);
    setContextMenu({ threadId, x: Math.max(8, x), y: Math.max(8, y) });
  };

  const exportThreadMarkdown = (threadOverride?: Thread) => {
    const target = threadOverride ?? activeThread;
    if (!target || target.messages.length === 0) return;
    const lines: string[] = [
      `# ${target.title || "Crypton Conversation"}`,
      "",
      `> Exported from Crypton on ${new Date().toISOString()}`,
      "",
    ];
    for (const m of target.messages) {
      if (m.role === "user") {
        lines.push(`## User (${m.timestamp})`, "", m.content, "");
      } else if (m.compare) {
        lines.push(`## Arena Comparison (${m.timestamp})`, "");
        for (const br of m.compare) {
          lines.push(`### ${br.model}`, "", br.content || "_No output_", "");
        }
      } else {
        const tag = m.model ? ` · \`${m.model}\`` : "";
        lines.push(`## Assistant${tag} (${m.timestamp})`, "", m.content, "");
      }
    }
    const slug = (target.title || "crypton-chat")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "")
      .slice(0, 48);
    const blob = new Blob([lines.join("\n")], { type: "text/markdown;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${slug || "crypton-chat"}.md`;
    a.click();
    URL.revokeObjectURL(url);
    showToast("Exported conversation (.md)");
  };

  const exportAllBackupJson = () => {
    const payload = {
      app: "Crypton",
      version: 1,
      exportedAt: new Date().toISOString(),
      threads,
    };
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `crypton-backup-${new Date().toISOString().slice(0, 10)}.json`;
    a.click();
    URL.revokeObjectURL(url);
    showToast(`Exported ${threads.length} conversation(s)`);
  };

  const importBackupJson = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    try {
      const parsed = JSON.parse(await file.text());
      const incoming: Thread[] = Array.isArray(parsed?.threads)
        ? parsed.threads
        : Array.isArray(parsed)
          ? parsed
          : [];
      if (!incoming.length) return;
      let added = 0;
      setThreads((prev) => {
        const existingIds = new Set(prev.map((t) => t.id));
        const fresh = incoming.filter((t) => t && t.id && !existingIds.has(t.id));
        added = fresh.length;
        return [...fresh, ...prev];
      });
      showToast(added > 0 ? `Imported ${added} conversation(s)` : "No new conversations in backup");
    } catch {}
  };

  const sendMessage = async (overrideText?: string) => {
    const trimmed = (overrideText ?? input).trim();
    const pendingAttachments = overrideText ? [] : attachments;
    if ((!trimmed && pendingAttachments.length === 0) || isStreaming) return;
    const model = settings.selectedModel || models[0]?.name;
    if (!model) return;

    const textParts: string[] = [];
    const imagePayloads: string[] = [];
    for (const att of pendingAttachments) {
      if (att.kind === "image") {
        imagePayloads.push(att.content);
      } else {
        const ext = att.name.includes(".") ? att.name.split(".").pop() || "" : "";
        textParts.push(`Attached file: ${att.name}\n\`\`\`${ext}\n${att.content}\n\`\`\``);
      }
    }

    const displayContent = trimmed || `Attached ${pendingAttachments.map((a) => a.name).join(", ")}`;
    const fullApiContent = [trimmed, ...textParts].filter(Boolean).join("\n\n");

    const now = new Date().toLocaleTimeString("es-ES", { hour: "2-digit", minute: "2-digit" });
    let targetThread = activeThread;
    if (!targetThread) {
      targetThread = createNewThread(displayContent.slice(0, 42));
    }
    const threadId = targetThread.id;

    const userMsg: Message = {
      id: `u-${Date.now()}`,
      role: "user",
      content: displayContent,
      apiContent: fullApiContent,
      images: imagePayloads.length ? imagePayloads : undefined,
      attachments: pendingAttachments.length
        ? pendingAttachments.map((a) => ({
            name: a.name,
            kind: a.kind,
            previewUrl: a.previewUrl,
          }))
        : undefined,
      timestamp: now,
    };
    const isArena = compareMode && models.length >= 2;
    const modelB = compareModelB || models.find((m) => m.name !== model)?.name || model;
    const assistantId = `a-${Date.now() + 1}`;
    const useAgent = !isArena && (settings.provider === "ollama" || settings.provider === "native");
    const assistantPlaceholder: Message = {
      id: assistantId,
      role: "assistant",
      content: "",
      reasoning: "",
      searchingWeb: webSearch && Boolean(trimmed),
      agentSteps: useAgent ? [] : undefined,
      model,
      compare: isArena
        ? [
            { model, content: "", reasoning: "", done: false },
            { model: modelB, content: "", reasoning: "", done: false },
          ]
        : undefined,
      timestamp: now,
    };

    const historyForApi = [...targetThread.messages, userMsg].map((m) => ({
      role: m.role,
      content: m.apiContent ?? m.content,
      ...(m.images?.length ? { images: m.images } : {}),
    }));

    setThreads((prev) =>
      prev.map((t) =>
        t.id === threadId
          ? {
              ...t,
              title: t.messages.length === 0 ? displayContent.slice(0, 42) : t.title,
              workspaceName: activeWorkspace?.name || t.workspaceName,
              updatedAt: Date.now(),
              messages: [...t.messages, userMsg, assistantPlaceholder],
            }
          : t,
      ),
    );

    setInput("");
    if (!overrideText) setAttachments([]);
    if (textareaRef.current) textareaRef.current.style.height = "auto";

    const controller = new AbortController();
    abortRef.current = controller;
    setIsStreaming(true);

    const defaultStyleGuide =
      "Respond clearly, directly, and concisely in clean Markdown. Never use emojis.";
    const combinedSystem = settings.systemPrompt.trim()
      ? `${defaultStyleGuide}\n\n${settings.systemPrompt.trim()}`
      : defaultStyleGuide;

    if (webSearch && trimmed) {
      try {
        const wsResp = await fetch("/api/web-search", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ query: trimmed, maxResults: 5 }),
          signal: controller.signal,
        });
        if (wsResp.ok) {
          const wsData = (await wsResp.json()) as { results?: WebSource[]; context?: string };
          const foundSources = Array.isArray(wsData.results) ? wsData.results : [];
          if (wsData.context && historyForApi.length > 0) {
            const last = historyForApi[historyForApi.length - 1];
            last.content = `${wsData.context}\n\nUser question:\n${last.content}`;
          }
          setThreads((prev) =>
            prev.map((t) =>
              t.id === threadId
                ? {
                    ...t,
                    messages: t.messages.map((m) =>
                      m.id === assistantId
                        ? { ...m, searchingWeb: false, sources: foundSources }
                        : m,
                    ),
                  }
                : t,
            ),
          );
        }
      } catch {
        setThreads((prev) =>
          prev.map((t) =>
            t.id === threadId
              ? {
                  ...t,
                  messages: t.messages.map((m) =>
                    m.id === assistantId ? { ...m, searchingWeb: false } : m,
                  ),
                }
              : t,
          ),
        );
      }
    }

    const streamOneModel = async (targetModel: string, branchIdx?: 0 | 1) => {
      const mStart = performance.now();
      let firstTokenAt: number | null = null;
      let rawAccum = "";
      let finalStats: InferenceStats = {};

      const applyPatch = (patch: Partial<CompareBranch>) => {
        setThreads((prev) =>
          prev.map((t) =>
            t.id === threadId
              ? {
                  ...t,
                  messages: t.messages.map((m) => {
                    if (m.id !== assistantId) return m;
                    if (branchIdx !== undefined && m.compare) {
                      const nextCompare: [CompareBranch, CompareBranch] = [
                        { ...m.compare[0] },
                        { ...m.compare[1] },
                      ];
                      nextCompare[branchIdx] = { ...nextCompare[branchIdx], ...patch };
                      return {
                        ...m,
                        content: nextCompare[0].content || nextCompare[1].content,
                        compare: nextCompare,
                      };
                    }
                    return {
                      ...m,
                      content: patch.content ?? m.content,
                      reasoning: patch.reasoning !== undefined ? patch.reasoning : m.reasoning,
                      thoughtTime: patch.thoughtTime ?? m.thoughtTime,
                      stats: patch.stats ?? m.stats,
                    };
                  }),
                }
              : t,
          ),
        );
      };

      try {
        const endpoint = useAgent ? "/api/agent" : "/api/chat";
        const activeProfile = EFFORT_PROFILES[settings.effort || "balanced"];
        const resp = await fetch(endpoint, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            model: targetModel,
            messages: historyForApi,
            temperature: settings.temperature,
            numCtx: settings.numCtx,
            maxSteps: activeProfile.maxSteps,
            workspacePath: activeWorkspace?.path || "",
            system: combinedSystem,
            provider: settings.provider,
            baseUrl: settings.baseUrl,
            apiKey: settings.apiKey,
          }),
          signal: controller.signal,
        });

        if (!resp.ok) {
          const err = await resp.json().catch(() => ({ error: resp.statusText }));
          throw new Error(err.error || "Failed to connect to Ollama");
        }

        const reader = resp.body!.getReader();
        const decoder = new TextDecoder();
        let buffer = "";

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const events = buffer.split("\n\n");
          buffer = events.pop() || "";

          for (const ev of events) {
            const line = ev.trim();
            if (!line.startsWith("data:")) continue;
            const payload = line.slice(5).trim();
            if (payload === "[DONE]") break;
            try {
              const json = JSON.parse(payload);
              if (json.agent_event === "approval_request") {
                setThreads((prev) =>
                  prev.map((t) =>
                    t.id === threadId
                      ? {
                          ...t,
                          messages: t.messages.map((m) =>
                            m.id === assistantId
                              ? {
                                  ...m,
                                  agentSteps: [
                                    ...(m.agentSteps || []),
                                    {
                                      id: String(json.id || ""),
                                      tool: String(json.tool || "tool"),
                                      target: String(json.target || ""),
                                      args: String(json.args || ""),
                                      preview: String(json.preview || ""),
                                      status: "pending_approval",
                                    },
                                  ],
                                }
                              : m,
                          ),
                        }
                      : t,
                  ),
                );
                continue;
              }
              if (json.agent_event === "tool_approved") {
                setThreads((prev) =>
                  prev.map((t) =>
                    t.id === threadId
                      ? {
                          ...t,
                          messages: t.messages.map((m) => {
                            if (m.id !== assistantId) return m;
                            const steps = (m.agentSteps || []).map((st) =>
                              st.id && st.id === json.id
                                ? { ...st, status: "running" as const }
                                : st,
                            );
                            return { ...m, agentSteps: steps };
                          }),
                        }
                      : t,
                  ),
                );
                continue;
              }
              if (json.agent_event === "tool_call") {
                setThreads((prev) =>
                  prev.map((t) =>
                    t.id === threadId
                      ? {
                          ...t,
                          messages: t.messages.map((m) =>
                            m.id === assistantId
                              ? {
                                  ...m,
                                  agentSteps: [
                                    ...(m.agentSteps || []),
                                    {
                                      tool: String(json.tool || "tool"),
                                      args: String(json.args || ""),
                                      status: "running",
                                    },
                                  ],
                                }
                              : m,
                          ),
                        }
                      : t,
                  ),
                );
                continue;
              }
              if (json.agent_event === "tool_result") {
                const newSources: WebSource[] = Array.isArray(json.sources) ? json.sources : [];
                const isRejected = Boolean(json.rejected);
                const outText = typeof json.output === "string" ? json.output : undefined;
                if (json.tool === "write_file" && !isRejected && activeWorkspace?.path) {
                  loadWorkspaceTree(activeWorkspace.path);
                  if (viewerFile && json.target && viewerFile.path === json.target) {
                    openFileInViewer(viewerFile.path);
                  }
                }
                setThreads((prev) =>
                  prev.map((t) =>
                    t.id === threadId
                      ? {
                          ...t,
                          messages: t.messages.map((m) => {
                            if (m.id !== assistantId) return m;
                            const steps = [...(m.agentSteps || [])];
                            for (let si = steps.length - 1; si >= 0; si--) {
                              const matchById = json.id && steps[si].id === json.id;
                              const matchRunning =
                                !json.id &&
                                steps[si].tool === json.tool &&
                                (steps[si].status === "running" || steps[si].status === "pending_approval");
                              if (matchById || matchRunning) {
                                steps[si] = {
                                  ...steps[si],
                                  status: isRejected ? "rejected" : "done",
                                  summary: String(json.summary || (isRejected ? "Rejected" : "done")),
                                  output: outText,
                                };
                                break;
                              }
                            }
                            const existingUrls = new Set((m.sources || []).map((s) => s.url));
                            const mergedSources = [
                              ...(m.sources || []),
                              ...newSources.filter((s) => s.url && !existingUrls.has(s.url)),
                            ];
                            return {
                              ...m,
                              agentSteps: steps,
                              sources: mergedSources.length ? mergedSources : m.sources,
                            };
                          }),
                        }
                      : t,
                  ),
                );
                continue;
              }
              const token = json.message?.content || "";
              const thinkingToken = json.message?.thinking || "";
              if ((token || thinkingToken) && firstTokenAt === null) {
                firstTokenAt = performance.now();
                finalStats = {
                  ...finalStats,
                  ttft: `${((firstTokenAt - mStart) / 1000).toFixed(2)}s`,
                };
              }
              if (thinkingToken) {
                rawAccum = rawAccum.includes("<think>")
                  ? rawAccum.replace("</think>", "") + thinkingToken + "</think>"
                  : `<think>${thinkingToken}</think>${rawAccum}`;
              }
              if (token) rawAccum += token;
              if (json.done && json.eval_count && json.eval_duration) {
                const tps = json.eval_count / (json.eval_duration / 1e9);
                finalStats = {
                  ...finalStats,
                  tokPerSec: tps.toFixed(1),
                  tokens: json.eval_count,
                };
              }
              if (token || thinkingToken || json.done) {
                const parsed = splitReasoning(rawAccum);
                const elapsed = `${((performance.now() - mStart) / 1000).toFixed(1)}s`;
                applyPatch({
                  content: parsed.content,
                  reasoning: parsed.reasoning || undefined,
                  thoughtTime: elapsed,
                  stats: finalStats,
                  done: Boolean(json.done),
                });
              }
            } catch {}
          }
        }
        applyPatch({ done: true, stats: finalStats });
      } catch (err: any) {
        const errMsg =
          err?.name === "AbortError"
            ? (splitReasoning(rawAccum).content || "") + "\n\n*[Generation stopped]*"
            : `Error: ${err?.message || "Could not connect to Ollama"}`;
        applyPatch({ content: errMsg, done: true });
      }
    };

    try {
      if (isArena) {
        await Promise.all([streamOneModel(model, 0), streamOneModel(modelB, 1)]);
      } else {
        await streamOneModel(model);
      }
    } finally {
      abortRef.current = null;
      setIsStreaming(false);
    }
  };

  const rateMessage = (msgId: string, vote: "up" | "down") => {
    if (!activeThread) return;
    setThreads((prev) =>
      prev.map((t) =>
        t.id === activeThread.id
          ? {
              ...t,
              messages: t.messages.map((m) =>
                m.id === msgId ? { ...m, rating: m.rating === vote ? undefined : vote } : m,
              ),
            }
          : t,
      ),
    );
  };

  const respondApproval = async (approvalId: string, approved: boolean) => {
    try {
      await fetch("/api/agent/approve", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ id: approvalId, approved }),
      });
    } catch {}
  };

  const applyEffort = (level: EffortLevel) => {
    const prof = EFFORT_PROFILES[level];
    setSettings((prev) => ({
      ...prev,
      effort: level,
      numCtx: prof.numCtx,
      temperature: prof.temperature,
    }));
    showToast(`Effort: ${prof.label} (${prof.numCtx / 1024}K ctx)`);
  };

  // Global Ctrl+K / Cmd+K command palette shortcut
  useEffect(() => {
    const onGlobalKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setCmdOpen((v) => !v);
        setCmdQuery("");
        setCmdIdx(0);
      }
    };
    window.addEventListener("keydown", onGlobalKey);
    return () => window.removeEventListener("keydown", onGlobalKey);
  }, []);

  const commandItems = (() => {
    const actions: { id: string; group: string; label: string; hint?: string; run: () => void }[] = [
      { id: "new-chat", group: "Actions", label: "New chat", hint: "Thread", run: () => createNewThread() },
      { id: "toggle-arena", group: "Actions", label: compareMode ? "Disable Arena Mode" : "Enable Arena Mode (Side-by-side)", hint: "Arena", run: () => { setCompareMode((v) => !v); showToast(compareMode ? "Arena mode off" : "Arena mode on"); } },
      { id: "toggle-web", group: "Actions", label: webSearch ? "Disable Live Web Search" : "Enable Live Web Search", hint: "Web", run: () => { setWebSearch((v) => !v); showToast(webSearch ? "Web search off" : "Web search on"); } },
      { id: "pick-folder", group: "Actions", label: "Open local project folder...", hint: "Workspace", run: () => pickLocalFolder() },
      { id: "effort-fast", group: "Effort", label: "Set Effort: Fast (4K ctx · 2 steps)", run: () => applyEffort("fast") },
      { id: "effort-balanced", group: "Effort", label: "Set Effort: Balanced (8K ctx · 5 steps)", run: () => applyEffort("balanced") },
      { id: "effort-deep", group: "Effort", label: "Set Effort: Deep (16K ctx · 8 steps)", run: () => applyEffort("deep") },
      { id: "export-md", group: "Actions", label: "Export current chat to Markdown (.md)", run: () => exportThreadMarkdown() },
      { id: "export-json", group: "Actions", label: "Export all conversations backup (.json)", run: () => exportAllBackupJson() },
      { id: "open-settings", group: "Actions", label: "Open Settings", run: () => setSettingsOpen(true) },
    ];
    const modelItems = models.map((m) => ({
      id: `model-${m.name}`,
      group: "Switch Model",
      label: m.name,
      hint: m.name === settings.selectedModel ? "Active" : undefined,
      run: () => {
        setSettings((prev) => ({ ...prev, selectedModel: m.name }));
        showToast(`Model: ${m.name.split(":")[0]}`);
      },
    }));
    const chatItems = threads.slice(0, 12).map((t) => ({
      id: `chat-${t.id}`,
      group: "Conversations",
      label: t.title,
      hint: t.archived ? "Archived" : t.pinned ? "Pinned" : undefined,
      run: () => setActiveThreadId(t.id),
    }));
    const all = [...actions, ...modelItems, ...chatItems];
    const q = cmdQuery.trim().toLowerCase();
    if (!q) return all.slice(0, 14);
    return all.filter((it) => `${it.label} ${it.group} ${it.hint || ""}`.toLowerCase().includes(q)).slice(0, 14);
  })();

  useEffect(() => {
    if (!contextMenu) return;
    const close = () => setContextMenu(null);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") return close();
      const target = threads.find((t) => t.id === contextMenu.threadId);
      if (!target) return close();
      const k = e.key.toLowerCase();
      if (k === "p") { togglePin(target.id); close(); }
      else if (k === "r") { startRename(target); }
      else if (k === "x") { toggleUnread(target.id); close(); }
      else if (k === "f") { forkThread(target.id); close(); }
      else if (k === "e") { exportThreadMarkdown(target); close(); }
      else if (k === "a") { toggleArchive(target.id); close(); }
    };
    window.addEventListener("click", close);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("click", close);
      window.removeEventListener("keydown", onKey);
    };
  }, [contextMenu, threads]);

  const filteredThreads = threads
    .filter((t) => t.title.toLowerCase().includes(searchQuery.toLowerCase()))
    .filter((t) => (archivedOnly ? Boolean(t.archived) : true))
    .filter((t) => (unreadOnly ? Boolean(t.unread) : true))
    .sort((a, b) => {
      if (sidebarSortBy === "title") return a.title.localeCompare(b.title);
      if (sidebarSortBy === "oldest") return (a.updatedAt || 0) - (b.updatedAt || 0);
      return (b.updatedAt || 0) - (a.updatedAt || 0);
    });
  const pinnedThreads = archivedOnly ? [] : filteredThreads.filter((t) => t.pinned && !t.archived);
  const regularThreads = archivedOnly
    ? filteredThreads
    : filteredThreads.filter((t) => !t.pinned && !t.archived);
  const archivedThreads = archivedOnly ? [] : filteredThreads.filter((t) => t.archived);

  const groupedRegular = (() => {
    if (sidebarGroupBy === "none") {
      return regularThreads.length ? [{ label: archivedOnly ? "Archived" : "Conversations", items: regularThreads }] : [];
    }
    const groups = new Map<string, Thread[]>();
    const today = new Date();
    for (const t of regularThreads) {
      let key = "Conversations";
      if (sidebarGroupBy === "date") {
        const d = new Date(t.updatedAt || Date.now());
        const sameDay =
          d.getFullYear() === today.getFullYear() &&
          d.getMonth() === today.getMonth() &&
          d.getDate() === today.getDate();
        const diffDays = Math.floor((Date.now() - (t.updatedAt || Date.now())) / 86_400_000);
        key = sameDay ? "Today" : diffDays <= 1 ? "Yesterday" : "Earlier";
      } else if (sidebarGroupBy === "model") {
        const lastAssistant = [...t.messages].reverse().find((m) => m.role === "assistant" && m.model);
        key = lastAssistant?.model ? lastAssistant.model.split(":")[0].split("/").pop() || "Local" : "No model";
      } else if (sidebarGroupBy === "folder") {
        key = t.workspaceName || "General";
      }
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key)!.push(t);
    }
    return Array.from(groups.entries()).map(([label, items]) => ({ label, items }));
  })();

  const shortModelLabels = models.map((m) =>
    m.name.length > 26 ? m.name.slice(0, 24) + "…" : m.name,
  );
  const selectedModelIdx = Math.max(
    0,
    models.findIndex((m) => m.name === settings.selectedModel),
  );

  return (
    <div className="flex h-full w-full overflow-hidden overscroll-none bg-black text-fg">
      {/* Left Sidebar — Kashy AI exact minimal style */}
      {showSidebar && (
        <aside className="flex w-[248px] shrink-0 flex-col border-r border-white/[0.07] bg-black px-3 py-3">
          {/* Top bar: brand on left + icons on right */}
          <div className="mb-3 flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 px-1.5">
              <img
                src="/logo.png"
                alt="crypton"
                className="size-5 shrink-0 object-contain mix-blend-screen"
              />
              <span className="font-mono text-sm font-semibold tracking-tight text-white">
                Crypton
              </span>
            </div>
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => setShowSearch((v) => !v)}
                aria-label="Search"
                title="Search conversations"
                className="interactive flex size-7 items-center justify-center rounded-md text-fg-muted hover:bg-white/[0.06] hover:text-fg cursor-pointer"
              >
                <MagnifyingGlassIcon className="size-4" />
              </button>

              <div ref={filterRef} className="relative">
                <button
                  type="button"
                  onClick={() => setFilterOpen((v) => !v)}
                  aria-label="Filter and sort conversations"
                  title="Group & sort conversations"
                  className={cn(
                    "interactive flex size-7 items-center justify-center rounded-md cursor-pointer",
                    filterOpen || archivedOnly || unreadOnly || sidebarGroupBy !== "date" || sidebarSortBy !== "updated"
                      ? "bg-red-600/20 text-red-300"
                      : "text-fg-muted hover:bg-white/[0.06] hover:text-fg",
                  )}
                >
                  <SlidersHorizontalIcon className="size-4" />
                </button>

                {filterOpen && (
                  <div className="absolute left-0 top-full z-50 mt-2 w-[236px] rounded-2xl border border-white/[0.1] bg-[#141418] p-2 shadow-[0_24px_60px_-12px_rgba(0,0,0,0.95)]">
                    <div className="px-2 py-1">
                      <p className="text-[10.5px] font-medium text-fg-muted">Group By</p>
                      <div className="mt-1.5 grid grid-cols-2 gap-1">
                        {(
                          [
                            ["date", "Date"],
                            ["model", "Model"],
                            ["folder", "Folder"],
                            ["none", "None"],
                          ] as const
                        ).map(([val, label]) => (
                          <button
                            key={val}
                            type="button"
                            onClick={() => setSidebarGroupBy(val)}
                            className={cn(
                              "flex items-center justify-between rounded-lg px-2 py-1 text-[11.5px] cursor-pointer",
                              sidebarGroupBy === val
                                ? "bg-red-600/20 text-red-200 border border-red-500/40"
                                : "text-zinc-300 hover:bg-white/[0.06]",
                            )}
                          >
                            <span>{label}</span>
                            {sidebarGroupBy === val && <CheckIcon className="size-3" />}
                          </button>
                        ))}
                      </div>
                    </div>

                    <div className="my-1.5 border-t border-white/[0.06] px-2 pt-1.5">
                      <p className="text-[10.5px] font-medium text-fg-muted">Sort By</p>
                      <div className="mt-1.5 flex flex-col gap-0.5">
                        {(
                          [
                            ["updated", "Last Updated"],
                            ["oldest", "Oldest First"],
                            ["title", "Title (A-Z)"],
                          ] as const
                        ).map(([val, label]) => (
                          <button
                            key={val}
                            type="button"
                            onClick={() => setSidebarSortBy(val)}
                            className={cn(
                              "flex items-center justify-between rounded-lg px-2 py-1 text-[11.5px] cursor-pointer",
                              sidebarSortBy === val
                                ? "bg-white/[0.08] text-white"
                                : "text-zinc-300 hover:bg-white/[0.05]",
                            )}
                          >
                            <span>{label}</span>
                            {sidebarSortBy === val && <CheckIcon className="size-3 text-red-400" />}
                          </button>
                        ))}
                      </div>
                    </div>

                    <div className="mt-1.5 space-y-2 border-t border-white/[0.06] px-2 pt-2">
                      <GlassSwitch
                        checked={archivedOnly}
                        onChange={setArchivedOnly}
                        label="Archived Only"
                      />
                      <GlassSwitch
                        checked={unreadOnly}
                        onChange={setUnreadOnly}
                        label="Unread Only"
                      />
                    </div>
                  </div>
                )}
              </div>

              <button
                type="button"
                onClick={() => setShowSidebar(false)}
                aria-label="Hide sidebar"
                className="interactive flex size-7 items-center justify-center rounded-md text-fg-muted hover:bg-white/[0.06] hover:text-fg cursor-pointer"
              >
                <SidebarSimpleIcon className="size-4" />
              </button>
            </div>
          </div>

          {showSearch && (
            <div className="mb-3">
              <GlassInput
                size="sm"
                value={searchQuery}
                onValueChange={(val) => setSearchQuery(val)}
                placeholder="Search conversations..."
                className="w-full"
              />
            </div>
          )}

          {/* Thread groups */}
          <div className="flex-1 space-y-5 overflow-y-auto pr-0.5">
            {pinnedThreads.length > 0 && (
              <div>
                <p className="px-2 pb-1.5 text-[11px] font-medium text-fg-muted">Pinned</p>
                <div className="space-y-0.5">
                  {pinnedThreads.map((t) => (
                    <ThreadRow
                      key={t.id}
                      thread={t}
                      active={t.id === activeThreadId}
                      isRenaming={renamingId === t.id}
                      renameDraft={renameDraft}
                      onRenameChange={setRenameDraft}
                      onRenameCommit={commitRename}
                      onRenameCancel={() => setRenamingId(null)}
                      onSelect={() => {
                        setActiveThreadId(t.id);
                        if (t.unread) toggleUnread(t.id);
                      }}
                      onContextMenu={(e) => openThreadMenu(e, t.id)}
                    />
                  ))}
                </div>
              </div>
            )}

            {groupedRegular.length === 0 ? (
              <div>
                <p className="px-2 pb-1.5 text-[11px] font-medium text-fg-muted">
                  {archivedOnly ? "Archived" : "Conversations"}
                </p>
                <p className="px-2 text-xs text-fg-muted/60">No chats match</p>
              </div>
            ) : (
              groupedRegular.map((grp) => (
                <div key={grp.label}>
                  <p className="px-2 pb-1.5 text-[11px] font-medium text-fg-muted">
                    {grp.label}
                  </p>
                  <div className="space-y-0.5">
                    {grp.items.map((t) => (
                      <ThreadRow
                        key={t.id}
                        thread={t}
                        active={t.id === activeThreadId}
                        isRenaming={renamingId === t.id}
                        renameDraft={renameDraft}
                        onRenameChange={setRenameDraft}
                        onRenameCommit={commitRename}
                        onRenameCancel={() => setRenamingId(null)}
                        onSelect={() => {
                          setActiveThreadId(t.id);
                          if (t.unread) toggleUnread(t.id);
                        }}
                        onContextMenu={(e) => openThreadMenu(e, t.id)}
                      />
                    ))}
                  </div>
                </div>
              ))
            )}

            {archivedThreads.length > 0 && (
              <div>
                <button
                  type="button"
                  onClick={() => setShowArchived((v) => !v)}
                  className="flex w-full items-center justify-between px-2 pb-1.5 text-[11px] font-medium text-fg-muted hover:text-zinc-300 cursor-pointer"
                >
                  <span>Archived ({archivedThreads.length})</span>
                  <span className="font-mono text-[10px]">{showArchived ? "−" : "+"}</span>
                </button>
                {showArchived && (
                  <div className="space-y-0.5 opacity-80">
                    {archivedThreads.map((t) => (
                      <ThreadRow
                        key={t.id}
                        thread={t}
                        active={t.id === activeThreadId}
                        isRenaming={renamingId === t.id}
                        renameDraft={renameDraft}
                        onRenameChange={setRenameDraft}
                        onRenameCommit={commitRename}
                        onRenameCancel={() => setRenamingId(null)}
                        onSelect={() => {
                          setActiveThreadId(t.id);
                          if (t.unread) toggleUnread(t.id);
                        }}
                        onContextMenu={(e) => openThreadMenu(e, t.id)}
                      />
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Clean Settings row */}
          <div className="mt-2 border-t border-white/[0.06] pt-2">
            <button
              type="button"
              onClick={() => setSettingsOpen(true)}
              className="interactive flex w-full items-center justify-between gap-2.5 rounded-xl px-2.5 py-2 text-[13px] font-medium text-zinc-200 hover:bg-white/[0.05] hover:text-white cursor-pointer"
            >
              <span className="flex items-center gap-2.5">
                <GearSixIcon className="size-4 text-fg-muted" />
                Settings
              </span>
              <span
                title={ollamaOnline ? "Backend connected" : "Backend offline"}
                className={cn(
                  "size-2 rounded-full",
                  ollamaOnline ? "bg-emerald-400" : "bg-red-500/80",
                )}
              />
            </button>
          </div>
        </aside>
      )}

      {/* Main Canvas — clean dark obsidian background */}
      <main className="relative flex min-w-0 flex-1 flex-col overflow-hidden bg-black">

        {/* Minimal floating top controls with smooth top fade */}
        <div className="pointer-events-none absolute inset-x-0 top-0 z-20 flex h-14 items-center justify-between bg-gradient-to-b from-black via-black/85 to-transparent px-5">
          <div className="pointer-events-auto flex items-center gap-2">
            {!showSidebar && (
              <button
                type="button"
                onClick={() => setShowSidebar(true)}
                aria-label="Show sidebar"
                className="interactive flex size-8 items-center justify-center rounded-lg border border-white/[0.08] bg-white/[0.03] text-fg-secondary hover:text-white cursor-pointer"
              >
                <SidebarSimpleIcon className="size-4" />
              </button>
            )}

            {/* Active Workspace pill + File Tree (only shown when a folder or repo is open) */}
            {activeWorkspace && (
              <div ref={workspaceRef} className="relative">
                <button
                  type="button"
                  onClick={() => setWorkspaceOpen((v) => !v)}
                  title={`Active workspace: ${activeWorkspace.path}`}
                  className="interactive flex h-8 max-w-[240px] items-center gap-1.5 rounded-pill border border-red-500/40 bg-black/70 px-3 text-xs text-zinc-100 backdrop-blur-md hover:border-red-500/70 cursor-pointer"
                >
                  <FolderIcon className="size-3.5 shrink-0 text-red-400" />
                  <span className="truncate">{activeWorkspace.name}</span>
                  <CaretDownIcon className="size-3 shrink-0 text-fg-muted" />
                </button>

                {workspaceOpen && (
                  <div className="absolute left-0 top-full z-50 mt-2 w-[264px] rounded-2xl border border-white/[0.1] bg-[#141418] p-1.5 shadow-[0_24px_60px_-12px_rgba(0,0,0,0.95)]">
                    <button
                      type="button"
                      disabled={pickingFolder}
                      onClick={() => { setWorkspaceOpen(false); pickLocalFolder(); }}
                      className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-[12.5px] font-medium text-white hover:bg-white/[0.07] disabled:opacity-50 cursor-pointer"
                    >
                      <FolderOpenIcon className="size-4 text-red-400" />
                      Switch local folder...
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setActiveWorkspace(null);
                        setViewerFile(null);
                        setWorkspaceOpen(false);
                      }}
                      className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-1.5 text-[12px] text-fg-muted hover:bg-white/[0.05] hover:text-zinc-200 cursor-pointer"
                    >
                      <XIcon className="size-3.5" />
                      Disconnect workspace
                    </button>
                    {workspaces.length > 1 && (
                      <>
                        <div className="mx-2 my-1.5 border-t border-white/[0.06] pt-1.5">
                          <span className="text-[10.5px] font-medium text-fg-muted">Recent</span>
                        </div>
                        <div className="max-h-44 space-y-0.5 overflow-y-auto">
                          {workspaces.map((w) => {
                            const isCurrent = activeWorkspace.path === w.path;
                            return (
                              <button
                                key={w.path}
                                type="button"
                                title={w.path}
                                onClick={() => {
                                  setActiveWorkspace(w);
                                  setWorkspaceOpen(false);
                                }}
                                className={cn(
                                  "flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-1.5 text-left text-[12.5px] cursor-pointer",
                                  isCurrent
                                    ? "bg-white/[0.07] text-white"
                                    : "text-fg-secondary hover:bg-white/[0.05] hover:text-white",
                                )}
                              >
                                <span className="flex min-w-0 items-center gap-2">
                                  <FolderIcon className="size-3.5 shrink-0 text-fg-muted" />
                                  <span className="truncate">{w.name}</span>
                                </span>
                                {isCurrent && <CheckIcon className="size-3.5 shrink-0 text-red-400" />}
                              </button>
                            );
                          })}
                        </div>
                      </>
                    )}
                  </div>
                )}
              </div>
            )}

            {/* Interactive File Tree popover (when a folder is open) */}
            {activeWorkspace && (
              <div ref={fileTreeRef} className="relative">
                <button
                  type="button"
                  onClick={() => setFileTreeOpen((v) => !v)}
                  title="Browse project files & click to attach"
                  className={cn(
                    "interactive flex h-8 items-center gap-1.5 rounded-pill border px-2.5 text-xs backdrop-blur-md cursor-pointer",
                    fileTreeOpen
                      ? "border-red-500/50 bg-red-600/20 text-red-200"
                      : "border-white/[0.08] bg-black/50 text-fg-secondary hover:border-white/[0.18] hover:text-white",
                  )}
                >
                  <FileTextIcon className="size-3.5" />
                  <span>Files</span>
                  <span className="font-mono text-[10px] text-fg-muted">
                    {workspaceFiles.length}
                  </span>
                </button>

                {fileTreeOpen && (() => {
                  const q = fileTreeQuery.trim().toLowerCase();
                  const visible = workspaceFiles
                    .filter((f) => !q || f.toLowerCase().includes(q))
                    .slice(0, 80);
                  return (
                    <div className="absolute left-0 top-full z-50 mt-2 w-[320px] overflow-hidden rounded-2xl border border-white/[0.1] bg-[#141418] shadow-[0_24px_60px_-12px_rgba(0,0,0,0.95)]">
                      <div className="flex items-center justify-between border-b border-white/[0.06] px-3 py-2">
                        <span className="truncate text-[11.5px] font-medium text-zinc-200">
                          {activeWorkspace.name} · File Tree
                        </span>
                        <button
                          type="button"
                          onClick={() => loadWorkspaceTree(activeWorkspace.path)}
                          title="Refresh file tree"
                          className="rounded p-1 text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
                        >
                          <ArrowsClockwiseIcon className="size-3.5" />
                        </button>
                      </div>
                      <div className="p-2 pb-1">
                        <input
                          type="text"
                          value={fileTreeQuery}
                          onChange={(e) => setFileTreeQuery(e.target.value)}
                          placeholder="Filter files (click to attach)..."
                          className="w-full rounded-lg border border-white/[0.08] bg-black/50 px-2.5 py-1 text-[11.5px] text-white outline-none placeholder:text-fg-muted focus:border-red-500/40"
                        />
                      </div>
                      <div className="max-h-64 space-y-0.5 overflow-y-auto p-1.5">
                        {loadingTree ? (
                          <p className="px-2 py-4 text-center text-xs text-fg-muted">Scanning files...</p>
                        ) : visible.length === 0 ? (
                          <p className="px-2 py-4 text-center text-xs text-fg-muted">No matching files.</p>
                        ) : (
                          visible.map((relPath) => {
                            const parts = relPath.split("/");
                            const fileName = parts.pop() || relPath;
                            const dirPath = parts.join("/");
                            return (
                              <div
                                key={relPath}
                                className="group flex w-full items-center gap-1 rounded-lg px-2 py-1 text-[12px] text-zinc-200 hover:bg-white/[0.06]"
                              >
                                <button
                                  type="button"
                                  onClick={() => openFileInViewer(relPath)}
                                  title={`Open ${relPath} in Split Code Viewer`}
                                  className="flex min-w-0 flex-1 items-center gap-2 py-0.5 text-left hover:text-white cursor-pointer"
                                >
                                  <FileTextIcon className="size-3.5 shrink-0 text-red-400/80" />
                                  <span className="truncate font-mono text-[11.5px]">{fileName}</span>
                                  {dirPath && (
                                    <span className="ml-auto truncate font-mono text-[10px] text-fg-muted">
                                      {dirPath}
                                    </span>
                                  )}
                                </button>
                                <button
                                  type="button"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    attachWorkspaceFile(relPath);
                                  }}
                                  title={`Attach ${relPath} to prompt`}
                                  className="rounded p-1 text-fg-muted opacity-0 transition-opacity hover:bg-white/[0.08] hover:text-white group-hover:opacity-100 cursor-pointer"
                                >
                                  <PlusIcon className="size-3" />
                                </button>
                              </div>
                            );
                          })
                        )}
                      </div>
                    </div>
                  );
                })()}
              </div>
            )}
          </div>

          <div className="pointer-events-auto flex items-center gap-2">
            {activeThread && activeThread.messages.length > 0 && (
              <GlassButton
                size="sm"
                material="clear"
                icon={<DownloadSimpleIcon className="size-3.5" />}
                iconPosition="start"
                onClick={() => exportThreadMarkdown()}
                title="Export conversation to Markdown (.md)"
                className="px-3 text-xs font-medium"
              >
                Export .md
              </GlassButton>
            )}
            <GlassButton
              size="sm"
              material="clear"
              icon={<PlusIcon className="size-3.5" />}
              iconPosition="start"
              onClick={() => createNewThread()}
            >
              New chat
            </GlassButton>
          </div>
        </div>

        {/* Main area: centered Gemini/Claude style when empty, split thread + bottom footer when chatting */}
        {(() => {
          const isEmpty = !activeThread || activeThread.messages.length === 0;
          const promptBar = (
            <div className="relative mx-auto w-full max-w-[680px]">
              <div
                aria-hidden
                className={cn(
                  "animate-drift pointer-events-none absolute inset-0 transition-opacity duration-300",
                  promptFocused || input.trim() ? "opacity-100" : "opacity-25",
                )}
              >
                <div className="absolute -top-4 left-2 h-16 w-[60%] rounded-full bg-[#ef4444] opacity-40 blur-2xl" />
                <div className="absolute -bottom-4 left-[12%] h-14 w-[52%] rounded-full bg-[#ff2e4c] opacity-30 blur-2xl" />
                <div className="absolute -bottom-5 right-2 h-16 w-[50%] rounded-full bg-[#dc2626] opacity-45 blur-2xl" />
                <div className="absolute -inset-[2px] rounded-[25px] bg-[linear-gradient(115deg,rgba(239,68,68,0.75),rgba(255,46,76,0.5)_38%,rgba(220,38,38,0.7)_72%,rgba(185,28,28,0.45)_98%)] blur-[9px]" />
              </div>

              <div
                className={cn(
                  "relative rounded-[22px] border bg-[linear-gradient(180deg,var(--color-frame)_0%,var(--color-stage-2)_45%,var(--color-well)_100%)] px-4 pb-3 pt-3.5 transition-[border-color,box-shadow] duration-250",
                  promptFocused || input.trim() || attachments.length > 0
                    ? "border-red-500/70 shadow-[0_0_32px_-6px_rgba(239,68,68,0.6),0_24px_60px_-24px_rgba(0,0,0,0.95)]"
                    : "border-white/[0.1] shadow-[0_24px_60px_-24px_rgba(0,0,0,0.95)]",
                )}
              >
                <input
                  ref={fileInputRef}
                  type="file"
                  multiple
                  onChange={handleFileSelect}
                  accept=".txt,.md,.json,.js,.ts,.tsx,.jsx,.py,.sh,.ps1,.html,.css,.sql,.xml,.yaml,.yml,.log,.csv,.c,.cpp,.h,.java,.go,.rs,.php,.env,image/*"
                  className="hidden"
                />

                {attachments.length > 0 && (
                  <div className="mb-2.5 flex flex-wrap gap-1.5">
                    {attachments.map((att) => (
                      <div
                        key={att.id}
                        className="inline-flex items-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.05] px-2.5 py-1 text-[11.5px] text-fg"
                      >
                        {att.kind === "image" && att.previewUrl ? (
                          <img
                            src={att.previewUrl}
                            alt={att.name}
                            className="size-4 rounded object-cover"
                          />
                        ) : (
                          <FileTextIcon className="size-3.5 text-red-400" />
                        )}
                        <span className="max-w-[150px] truncate">{att.name}</span>
                        <button
                          type="button"
                          onClick={() =>
                            setAttachments((prev) => prev.filter((item) => item.id !== att.id))
                          }
                          aria-label={`Remove ${att.name}`}
                          className="ml-0.5 rounded p-0.5 text-fg-muted hover:bg-white/[0.08] hover:text-white cursor-pointer"
                        >
                          <XIcon className="size-3" />
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                <textarea
                  ref={textareaRef}
                  rows={1}
                  value={input}
                  onFocus={() => setPromptFocused(true)}
                  onBlur={() => setPromptFocused(false)}
                  onChange={(e) => {
                    setInput(e.target.value);
                    e.target.style.height = "auto";
                    e.target.style.height = `${Math.min(e.target.scrollHeight, 160)}px`;
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey) {
                      e.preventDefault();
                      sendMessage();
                    }
                  }}
                  placeholder="Ask your uncensored model…"
                  className="max-h-[160px] w-full resize-none bg-transparent px-1 text-[14px] leading-relaxed text-fg outline-none placeholder:text-fg-muted"
                />

                <div className="mt-3 flex flex-wrap items-center gap-2">
                  <div ref={plusMenuRef} className="relative shrink-0">
                    <button
                      type="button"
                      onClick={() => setPlusMenuOpen((v) => !v)}
                      aria-label="Add files, folder, or GitHub repo"
                      title="Attach files, open local folder, or clone public GitHub repo"
                      className={cn(
                        "interactive flex size-8 items-center justify-center rounded-lg cursor-pointer",
                        plusMenuOpen
                          ? "bg-white/[0.1] text-white"
                          : "text-fg-muted hover:bg-white/[0.06] hover:text-white",
                      )}
                    >
                      <PlusIcon className="size-4" />
                    </button>

                    {plusMenuOpen && (
                      <div className="absolute bottom-full left-0 z-50 mb-2 w-[276px] rounded-2xl border border-white/[0.1] bg-[#141418] p-1.5 shadow-[0_24px_60px_-12px_rgba(0,0,0,0.95)]">
                        <button
                          type="button"
                          onClick={() => {
                            setPlusMenuOpen(false);
                            fileInputRef.current?.click();
                          }}
                          className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-[12.5px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                        >
                          <FileTextIcon className="size-4 text-fg-muted" />
                          Attach files or images...
                        </button>
                        <button
                          type="button"
                          disabled={pickingFolder}
                          onClick={() => {
                            setPlusMenuOpen(false);
                            pickLocalFolder();
                          }}
                          className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-[12.5px] text-zinc-200 hover:bg-white/[0.07] hover:text-white disabled:opacity-50 cursor-pointer"
                        >
                          <FolderOpenIcon className="size-4 text-red-400" />
                          {pickingFolder ? "Opening folder dialog..." : "Open local folder..."}
                        </button>
                        <button
                          type="button"
                          onClick={() => setShowCloneInput((v) => !v)}
                          className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-[12.5px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                        >
                          <GitForkIcon className="size-4 text-fg-muted" />
                          GitHub repository...
                        </button>

                        {showCloneInput && (
                          <div className="mt-1 space-y-1.5 rounded-xl border border-white/[0.08] bg-black/50 p-2">
                            <input
                              type="text"
                              autoFocus
                              value={cloneRepoUrl}
                              onChange={(e) => setCloneRepoUrl(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === "Enter") cloneGitHubRepo();
                              }}
                              placeholder="owner/repo or github.com/..."
                              className="w-full rounded-lg border border-white/[0.08] bg-black/60 px-2.5 py-1.5 font-mono text-[11.5px] text-white outline-none placeholder:text-fg-muted focus:border-red-500/50"
                            />
                            <button
                              type="button"
                              disabled={cloningRepo || !cloneRepoUrl.trim()}
                              onClick={cloneGitHubRepo}
                              className="w-full rounded-lg bg-red-600 py-1.5 text-[11.5px] font-medium text-white hover:bg-red-500 disabled:opacity-40 cursor-pointer"
                            >
                              {cloningRepo ? "Cloning repo..." : "Clone & Open"}
                            </button>
                          </div>
                        )}

                        {workspaces.length > 0 && (
                          <>
                            <div className="mx-2 my-1.5 border-t border-white/[0.06] pt-1.5">
                              <span className="text-[10.5px] font-medium text-fg-muted">Recent</span>
                            </div>
                            <div className="max-h-36 space-y-0.5 overflow-y-auto">
                              {workspaces.map((w) => {
                                const isCurrent = activeWorkspace?.path === w.path;
                                return (
                                  <button
                                    key={w.path}
                                    type="button"
                                    title={w.path}
                                    onClick={() => {
                                      setActiveWorkspace(w);
                                      setPlusMenuOpen(false);
                                    }}
                                    className={cn(
                                      "flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-1.5 text-left text-[12px] cursor-pointer",
                                      isCurrent
                                        ? "bg-white/[0.07] text-white"
                                        : "text-fg-secondary hover:bg-white/[0.05] hover:text-white",
                                    )}
                                  >
                                    <span className="flex min-w-0 items-center gap-2">
                                      <FolderIcon className="size-3.5 shrink-0 text-fg-muted" />
                                      <span className="truncate">{w.name}</span>
                                    </span>
                                    {isCurrent && <CheckIcon className="size-3.5 shrink-0 text-red-400" />}
                                  </button>
                                );
                              })}
                            </div>
                          </>
                        )}
                      </div>
                    )}
                  </div>

                  <ModelPicker
                    models={models}
                    selectedModel={settings.selectedModel}
                    ollamaOnline={ollamaOnline}
                    provider={settings.provider}
                    detectedRamGb={hardware?.totalRamGb}
                    detectedVramGb={hardware?.vramGb}
                    detectedGpu={
                      hardware?.gpuName
                        ? `${hardware.gpuName.replace(/^NVIDIA GeForce /i, "").replace(/^AMD Radeon(\(TM\))? /i, "")}${hardware.vramGb ? ` ${hardware.vramGb}G` : ""}`
                        : undefined
                    }
                    effort={settings.effort}
                    onEffortChange={applyEffort}
                    onSelect={(name) => setSettings((prev) => ({ ...prev, selectedModel: name }))}
                    onRefresh={fetchModels}
                  />

                  {compareMode && (
                    <>
                      <span className="font-mono text-[11px] text-red-400/90">vs</span>
                      <ModelPicker
                        models={models}
                        selectedModel={compareModelB}
                        ollamaOnline={ollamaOnline}
                        provider={settings.provider}
                        detectedRamGb={hardware?.totalRamGb}
                        onSelect={(name) => setCompareModelB(name)}
                        onRefresh={fetchModels}
                      />
                    </>
                  )}

                  <button
                    type="button"
                    onClick={() => setCompareMode((v) => !v)}
                    title="Arena: compare 2 local models side-by-side"
                    className={cn(
                      "interactive flex h-8 shrink-0 items-center gap-1.5 rounded-pill border px-3 text-xs cursor-pointer",
                      compareMode
                        ? "border-red-500/60 bg-red-600/20 text-red-200 shadow-[0_0_16px_-4px_rgba(239,68,68,0.65)]"
                        : "border-white/[0.08] bg-surface text-fg-secondary hover:border-white/[0.18] hover:bg-white/[0.05] hover:text-fg",
                    )}
                  >
                    <ColumnsIcon className="size-3.5" />
                    Arena
                  </button>

                  <button
                    type="button"
                    onClick={() => setWebSearch((v) => !v)}
                    title="Web: search live internet & read URLs before answering"
                    className={cn(
                      "interactive flex h-8 shrink-0 items-center gap-1.5 rounded-pill border px-3 text-xs cursor-pointer",
                      webSearch
                        ? "border-red-500/60 bg-red-600/20 text-red-200 shadow-[0_0_16px_-4px_rgba(239,68,68,0.65)]"
                        : "border-white/[0.08] bg-surface text-fg-secondary hover:border-white/[0.18] hover:bg-white/[0.05] hover:text-fg",
                    )}
                  >
                    <GlobeIcon className="size-3.5" />
                    Web
                  </button>

                  <div className="min-w-2 flex-1" />

                  <button
                    type="button"
                    onClick={toggleVoice}
                    aria-label={isListening ? "Stop dictation" : "Voice input"}
                    title={isListening ? "Listening... (click to stop)" : "Voice input"}
                    className={cn(
                      "interactive flex size-9 items-center justify-center rounded-full border cursor-pointer",
                      isListening
                        ? "animate-pulse border-red-500/70 bg-red-600/25 text-red-300 shadow-[0_0_16px_-2px_rgba(239,68,68,0.8)]"
                        : "border-transparent bg-transparent text-fg-muted hover:bg-white/[0.07] hover:text-fg",
                    )}
                  >
                    <MicrophoneIcon className="size-4" weight={isListening ? "fill" : "regular"} />
                  </button>

                  {isStreaming ? (
                    <button
                      type="button"
                      onClick={() => abortRef.current?.abort()}
                      aria-label="Stop"
                      className="interactive flex size-9 items-center justify-center rounded-full border border-white/[0.15] bg-white/[0.1] text-white hover:bg-white/[0.2] cursor-pointer"
                    >
                      <StopIcon className="size-4" weight="fill" />
                    </button>
                  ) : (
                    <button
                      type="button"
                      aria-label="Send"
                      disabled={(!input.trim() && attachments.length === 0) || !ollamaOnline}
                      onClick={() => sendMessage()}
                      className={cn(
                        "interactive flex size-9 items-center justify-center rounded-full transition-transform duration-150 cursor-pointer",
                        (input.trim() || attachments.length > 0) && ollamaOnline
                          ? "bg-red-600 text-white shadow-[0_0_20px_-3px_rgba(239,68,68,0.85)] hover:scale-105 hover:bg-red-500"
                          : promptFocused
                            ? "bg-red-600/40 text-red-200 disabled:cursor-not-allowed"
                            : "bg-white/[0.14] text-black/70 disabled:cursor-not-allowed",
                      )}
                    >
                      <NavigationArrowIcon
                        className="size-4 rotate-[18deg] fill-current"
                        weight="bold"
                      />
                    </button>
                  )}
                </div>
              </div>
            </div>
          );

          if (isEmpty) {
            return (
              <div className="relative z-10 flex flex-1 flex-col items-center justify-center px-5 pb-16">
                <div className="flex items-center justify-center gap-3.5">
                  <img
                    src="/logo.png"
                    alt="crypton"
                    className="size-10 shrink-0 object-contain mix-blend-screen"
                  />
                  <h1 className="text-center text-4xl font-bold tracking-tight text-white">
                    What are we{" "}
                    <span className="crypton-shiny-text font-mono tracking-wider">
                      running
                    </span>{" "}
                    today?
                    <span
                      aria-hidden
                      className="ml-1.5 inline-block h-7 w-[3px] translate-y-[3px] animate-blink rounded-sm bg-red-500 shadow-[0_0_12px_rgba(239,68,68,0.95)]"
                    />
                  </h1>
                </div>

                <div className="mt-8 w-full">{promptBar}</div>
              </div>
            );
          }

          return (
            <>
              <section className="relative z-10 min-h-0 flex-1 overflow-y-auto px-5 pb-6 pt-16">
                <div
                  className={cn(
                    "mx-auto flex w-full flex-col gap-5 pb-4",
                    activeThread.messages.some((m) => m.compare)
                      ? "max-w-[960px]"
                      : "max-w-[680px]",
                  )}
                >
                  {activeThread.messages.map((msg, idx) => {
                    const isLastAssistant =
                      msg.role === "assistant" && idx === activeThread.messages.length - 1;
                    const isGeneratingThis = isLastAssistant && isStreaming;

                    if (msg.role === "user") {
                      return (
                        <div key={msg.id} className="group/user flex flex-col items-end gap-1">
                          <Bubble align="end" variant="default">
                            <BubbleContent>
                              {msg.attachments && msg.attachments.length > 0 && (
                                <div className="mb-2 flex flex-wrap gap-1.5">
                                  {msg.attachments.map((att, aIdx) => (
                                    <span
                                      key={aIdx}
                                      className="inline-flex items-center gap-1.5 rounded-lg bg-black/25 px-2 py-0.5 text-[11px] text-white/90"
                                    >
                                      {att.kind === "image" && att.previewUrl ? (
                                        <img
                                          src={att.previewUrl}
                                          alt={att.name}
                                          className="size-4 rounded object-cover"
                                        />
                                      ) : (
                                        <FileTextIcon className="size-3" />
                                      )}
                                      <span className="max-w-[140px] truncate">{att.name}</span>
                                    </span>
                                  ))}
                                </div>
                              )}
                              {msg.content}
                            </BubbleContent>
                          </Bubble>
                          <div className="flex items-center gap-1 pr-1 opacity-0 transition-opacity group-hover/user:opacity-100">
                            <button
                              type="button"
                              disabled={isStreaming}
                              onClick={() => rewindToMessage(idx)}
                              title="Checkpoint: rewind & edit from this message"
                              className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[10.5px] text-fg-muted hover:bg-white/[0.06] hover:text-white disabled:opacity-40 cursor-pointer"
                            >
                              <PencilSimpleIcon className="size-3" />
                              Rewind
                            </button>
                            <button
                              type="button"
                              onClick={() => forkAtMessage(idx)}
                              title="Checkpoint: fork a new branch from here"
                              className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[10.5px] text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
                            >
                              <GitForkIcon className="size-3" />
                              Branch
                            </button>
                          </div>
                        </div>
                      );
                    }

                    if (msg.compare) {
                      return (
                        <div key={msg.id} className="grid grid-cols-1 gap-3 md:grid-cols-2">
                          {msg.compare.map((branch, bIdx) => {
                            const branchGenerating = isGeneratingThis && !branch.done;
                            return (
                              <div
                                key={bIdx}
                                className="flex flex-col rounded-2xl border border-red-500/20 bg-[#110c0e]/90 p-4 shadow-lg"
                              >
                                <div className="mb-3 flex items-center justify-between gap-2 border-b border-white/[0.06] pb-2">
                                  <span className="truncate font-mono text-xs font-semibold text-white">
                                    {branch.model.split(":")[0]}
                                  </span>
                                  {branch.stats?.tokPerSec && (
                                    <span className="shrink-0 rounded-md bg-red-500/15 px-1.5 py-0.5 font-mono text-[10.5px] text-red-300">
                                      {branch.stats.tokPerSec} tok/s
                                    </span>
                                  )}
                                </div>

                                {branchGenerating && !branch.content ? (
                                  <div className="py-2">
                                    <DotRingLoader label="Generating..." />
                                  </div>
                                ) : (
                                  <div className="flex-1">
                                    <MarkdownRenderer
                                      content={branch.content}
                                      sources={msg.sources}
                                      onPreviewHtml={(code) => setPreviewHtml(code)}
                                      onPreviewMermaid={(code) => setMermaidCode(code)}
                                    />
                                  </div>
                                )}

                                {(branch.stats?.ttft || branch.stats?.tokens) && (
                                  <div className="mt-3 flex items-center gap-2 border-t border-white/[0.06] pt-2 font-mono text-[10.5px] text-fg-muted">
                                    {branch.stats.tokPerSec && (
                                      <span>{branch.stats.tokPerSec} tok/s</span>
                                    )}
                                    {branch.stats.ttft && (
                                      <>
                                        <span>·</span>
                                        <span>{branch.stats.ttft} TTFT</span>
                                      </>
                                    )}
                                    {branch.stats.tokens && (
                                      <>
                                        <span>·</span>
                                        <span>{branch.stats.tokens} tok</span>
                                      </>
                                    )}
                                  </div>
                                )}
                              </div>
                            );
                          })}
                        </div>
                      );
                    }

                    const paraChunks = splitParagraphBubbles(msg.content || "");

                    return (
                      <BubbleGroup key={msg.id} className="gap-2">
                        {/* Borderless Kashy-style Trace lines above bubbles */}
                        <Trace className="max-w-[82%]">
                          {(msg.reasoning || isGeneratingThis || msg.thoughtTime) && (
                            <TraceCollapsible defaultOpen={false}>
                              <TraceCollapsibleTrigger>
                                <TraceLine status={isGeneratingThis ? "running" : undefined}>
                                  <TraceIcon>
                                    <CheckCircleIcon className="text-fg-muted" />
                                  </TraceIcon>
                                  <TraceTitle>
                                    {isGeneratingThis ? "Thinking…" : "Thought"}
                                  </TraceTitle>
                                  {msg.thoughtTime && (
                                    <TraceDescription>{msg.thoughtTime}</TraceDescription>
                                  )}
                                </TraceLine>
                              </TraceCollapsibleTrigger>
                              {msg.reasoning && (
                                <TraceCollapsibleContent>{msg.reasoning}</TraceCollapsibleContent>
                              )}
                            </TraceCollapsible>
                          )}

                          {msg.agentSteps && msg.agentSteps.length > 0 && (
                            <TraceCollapsible defaultOpen={true}>
                              <TraceCollapsibleTrigger>
                                <TraceLine>
                                  <TraceIcon>
                                    <CpuIcon className="text-red-400" />
                                  </TraceIcon>
                                  <TraceTitle>
                                    {isGeneratingThis
                                      ? `Working · ${msg.agentSteps.length} step${msg.agentSteps.length === 1 ? "" : "s"}`
                                      : `Worked${msg.thoughtTime ? ` for ${msg.thoughtTime}` : ""} · ${msg.agentSteps.length} step${msg.agentSteps.length === 1 ? "" : "s"}`}
                                  </TraceTitle>
                                </TraceLine>
                              </TraceCollapsibleTrigger>
                              <TraceCollapsibleContent>
                                <div className="flex flex-col gap-1.5 pt-1 font-mono text-[11px]">
                                  {msg.agentSteps.map((st, stIdx) => (
                                    <div
                                      key={st.id || stIdx}
                                      className={cn(
                                        "rounded-xl border bg-white/[0.025] px-2.5 py-1.5 text-zinc-300",
                                        st.status === "pending_approval"
                                          ? "border-red-500/50 bg-red-950/20"
                                          : "border-white/[0.06]",
                                      )}
                                    >
                                      <div className="flex items-center justify-between gap-2">
                                        <div className="min-w-0 truncate">
                                          <span className="font-semibold text-red-400">{st.tool}</span>
                                          {(st.target || (st.args && st.args !== "{}")) && (
                                            <span className="ml-1.5 text-fg-muted">
                                              {st.target || st.args}
                                            </span>
                                          )}
                                        </div>
                                        <span
                                          className={cn(
                                            "shrink-0 text-[10px]",
                                            st.status === "running"
                                              ? "animate-pulse text-amber-300"
                                              : st.status === "pending_approval"
                                                ? "text-red-300"
                                                : st.status === "rejected"
                                                  ? "text-zinc-500"
                                                  : "text-emerald-400",
                                          )}
                                        >
                                          {st.status === "running"
                                            ? "running..."
                                            : st.status === "pending_approval"
                                              ? "needs approval"
                                              : st.summary || "done"}
                                        </span>
                                      </div>

                                      {/* Human-in-the-Loop Confirmation Card */}
                                      {st.status === "pending_approval" && st.id && (
                                        <div className="mt-2 space-y-2 border-t border-white/[0.07] pt-2">
                                          {st.preview && (
                                            <div className="max-h-44 overflow-auto rounded-lg border border-white/[0.07] bg-black/75 p-2 font-mono text-[11px] leading-relaxed">
                                              {st.preview.split("\n").map((line, li) => (
                                                <div
                                                  key={li}
                                                  className={cn(
                                                    "whitespace-pre-wrap break-all px-1 rounded-sm",
                                                    line.startsWith("+ ")
                                                      ? "bg-emerald-500/12 text-emerald-300"
                                                      : line.startsWith("- ")
                                                        ? "bg-red-500/15 text-red-300"
                                                        : "text-zinc-200",
                                                  )}
                                                >
                                                  {line || " "}
                                                </div>
                                              ))}
                                            </div>
                                          )}
                                          <div className="flex items-center gap-2">
                                            <button
                                              type="button"
                                              onClick={() => respondApproval(st.id!, false)}
                                              className="interactive h-9 shrink-0 rounded-full border border-white/[0.12] bg-white/[0.04] px-3.5 font-sans text-[11.5px] text-zinc-300 hover:bg-white/[0.1] hover:text-white cursor-pointer"
                                            >
                                              Reject
                                            </button>
                                            <SlideToConfirm
                                              label={
                                                st.tool === "run_command"
                                                  ? "Slide to run command"
                                                  : "Slide to write file"
                                              }
                                              onConfirm={() => respondApproval(st.id!, true)}
                                              className="flex-1"
                                            />
                                          </div>
                                        </div>
                                      )}

                                      {/* Expandable tool output */}
                                      {st.output && st.status === "done" && (
                                        <details className="mt-1.5">
                                          <summary className="cursor-pointer select-none text-[10px] text-fg-muted hover:text-zinc-200">
                                            View output
                                          </summary>
                                          <pre className="mt-1 max-h-44 overflow-auto rounded-lg bg-black/60 p-2 text-[10.5px] leading-relaxed text-zinc-300">
                                            {st.output}
                                          </pre>
                                        </details>
                                      )}
                                    </div>
                                  ))}
                                </div>
                              </TraceCollapsibleContent>
                            </TraceCollapsible>
                          )}

                          {msg.sources && msg.sources.length > 0 && (
                            <TraceCollapsible defaultOpen={false}>
                              <TraceCollapsibleTrigger>
                                <TraceLine>
                                  <TraceIcon>
                                    <GlobeIcon className="text-red-400" />
                                  </TraceIcon>
                                  <TraceTitle>
                                    Searched web · {msg.sources.length} source{msg.sources.length === 1 ? "" : "s"}
                                  </TraceTitle>
                                </TraceLine>
                              </TraceCollapsibleTrigger>
                              <TraceCollapsibleContent>
                                <div className="flex flex-wrap gap-1.5 pt-1">
                                  {msg.sources.map((src, sIdx) => {
                                    let host = src.url;
                                    try {
                                      host = new URL(src.url).hostname.replace(/^www\./, "");
                                    } catch {}
                                    return (
                                      <a
                                        key={sIdx}
                                        href={src.url}
                                        target="_blank"
                                        rel="noreferrer"
                                        title={src.snippet || src.title}
                                        className="inline-flex max-w-[240px] items-center gap-1.5 rounded-lg border border-white/[0.08] bg-white/[0.03] px-2 py-1 text-[11px] text-zinc-300 hover:border-red-500/40 hover:bg-red-500/10 hover:text-white"
                                      >
                                        <span className="font-mono text-[10px] text-red-400">[{sIdx + 1}]</span>
                                        <span className="truncate">{src.title || host}</span>
                                      </a>
                                    );
                                  })}
                                </div>
                              </TraceCollapsibleContent>
                            </TraceCollapsible>
                          )}

                          <TraceCollapsible defaultOpen={false}>
                            <TraceCollapsibleTrigger>
                              <TraceLine>
                                <TraceIcon>
                                  <GlobeIcon className="text-fg-muted" />
                                </TraceIcon>
                                <TraceTitle>
                                  Used {msg.model ? msg.model.split(":")[0] : "Local Ollama"}
                                </TraceTitle>
                              </TraceLine>
                            </TraceCollapsibleTrigger>
                            <TraceCollapsibleContent>
                              {msg.sources && msg.sources.length > 0
                                ? `Grounded with ${msg.sources.length} live web source(s) via 127.0.0.1 proxy.`
                                : settings.provider === "native"
                                  ? "Crypton Native (llama.cpp Vulkan) on 127.0.0.1:11435 · GGUF scanner active · loopback only."
                                  : settings.provider === "openai"
                                    ? `OpenAI-compatible endpoint: ${settings.baseUrl}`
                                    : "Local Ollama engine on 127.0.0.1:11434 · loopback only."}
                            </TraceCollapsibleContent>
                          </TraceCollapsible>
                        </Trace>

                        {/* Assistant message bubbles — each paragraph in a #1e1e21 rounded bubble like Kashy */}
                        {isGeneratingThis && !msg.content ? (
                          <div className="py-1">
                            <DotRingLoader
                              label={
                                msg.searchingWeb
                                  ? "Searching the web..."
                                  : msg.agentSteps && msg.agentSteps.length > 0
                                    ? "Agent reasoning & running tools..."
                                    : "Generating local response..."
                              }
                            />
                          </div>
                        ) : (
                          <div className="flex flex-col gap-1.5">
                            {paraChunks.map((chunk, cIdx) => (
                              <Bubble key={cIdx} align="start" variant="muted">
                                <BubbleContent>
                                  <MarkdownRenderer
                                    content={chunk}
                                    sources={msg.sources}
                                    onPreviewHtml={(code) => setPreviewHtml(code)}
                                    onPreviewMermaid={(code) => setMermaidCode(code)}
                                  />
                                </BubbleContent>
                              </Bubble>
                            ))}
                          </div>
                        )}

                        {/* Minimal action icons below bubble like Kashy */}
                        {!isGeneratingThis && msg.content && (
                          <div className="flex items-center gap-1 pt-0.5 text-fg-muted">
                            <button
                              type="button"
                              onClick={async () => {
                                await navigator.clipboard.writeText(msg.content);
                                setCopiedId(msg.id);
                                setTimeout(() => setCopiedId(null), 1500);
                              }}
                              title="Copy"
                              className="interactive rounded-md p-1.5 hover:bg-white/[0.06] hover:text-fg cursor-pointer"
                            >
                              {copiedId === msg.id ? (
                                <CheckIcon className="size-3.5 text-emerald-400" />
                              ) : (
                                <CopyIcon className="size-3.5" />
                              )}
                            </button>
                            <button
                              type="button"
                              onClick={() => toggleSpeak(msg.id, msg.content)}
                              title={speakingId === msg.id ? "Stop reading" : "Read aloud (offline)"}
                              className={cn(
                                "interactive rounded-md p-1.5 hover:bg-white/[0.06] cursor-pointer",
                                speakingId === msg.id ? "text-red-400" : "hover:text-fg",
                              )}
                            >
                              <SpeakerHighIcon
                                className="size-3.5"
                                weight={speakingId === msg.id ? "fill" : "regular"}
                              />
                            </button>
                            <button
                              type="button"
                              onClick={() => rateMessage(msg.id, "up")}
                              title="Like"
                              className={cn(
                                "interactive rounded-md p-1.5 hover:bg-white/[0.06] cursor-pointer",
                                msg.rating === "up" ? "text-emerald-400" : "hover:text-fg",
                              )}
                            >
                              <ThumbsUpIcon className="size-3.5" weight={msg.rating === "up" ? "fill" : "regular"} />
                            </button>
                            <button
                              type="button"
                              onClick={() => rateMessage(msg.id, "down")}
                              title="Dislike"
                              className={cn(
                                "interactive rounded-md p-1.5 hover:bg-white/[0.06] cursor-pointer",
                                msg.rating === "down" ? "text-red-400" : "hover:text-fg",
                              )}
                            >
                              <ThumbsDownIcon className="size-3.5" weight={msg.rating === "down" ? "fill" : "regular"} />
                            </button>
                            <button
                              type="button"
                              onClick={() => {
                                const prevUser = activeThread.messages[idx - 1];
                                if (prevUser?.role === "user") sendMessage(prevUser.content);
                              }}
                              title="Regenerate"
                              className="interactive rounded-md p-1.5 hover:bg-white/[0.06] hover:text-fg cursor-pointer"
                            >
                              <ArrowsClockwiseIcon className="size-3.5" />
                            </button>

                            {(msg.stats?.tokPerSec || msg.stats?.ttft) && (
                              <span className="ml-2 inline-flex items-center gap-1.5 font-mono text-[11px] text-fg-muted/80">
                                <span className="size-1.5 rounded-full bg-red-500/80" />
                                {msg.stats.tokPerSec && <span>{msg.stats.tokPerSec} tok/s</span>}
                                {msg.stats.ttft && <span>· {msg.stats.ttft} TTFT</span>}
                                {msg.stats.tokens && <span>· {msg.stats.tokens} tok</span>}
                              </span>
                            )}
                          </div>
                        )}
                      </BubbleGroup>
                    );
                  })}
                  <div ref={messagesEndRef} />
                </div>
              </section>

              <footer className="relative z-20 shrink-0 bg-black px-5 pb-4 pt-2">
                <div
                  aria-hidden
                  className="pointer-events-none absolute inset-x-0 -top-8 h-8 bg-gradient-to-t from-black to-transparent"
                />
                {promptBar}
              </footer>
            </>
          );
        })()}
      </main>

      {/* Resizable Split Code Viewer Pane (Antigravity / Codex style) */}
      {viewerFile && (
        <>
          <div
            role="separator"
            aria-orientation="vertical"
            onMouseDown={() => {
              resizingViewerRef.current = true;
              document.body.style.cursor = "col-resize";
              document.body.style.userSelect = "none";
            }}
            title="Drag to resize code viewer"
            className="w-1 shrink-0 cursor-col-resize bg-white/[0.06] transition-colors hover:bg-red-500/60"
          />
          <aside
            style={{ width: `${viewerWidth}px` }}
            className="flex h-full shrink-0 flex-col bg-[#070709]"
          >
            {/* Breadcrumb Header */}
            <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-white/[0.07] bg-[#0b0b0e] px-3.5">
              <div className="flex min-w-0 items-center gap-1 overflow-hidden text-[12px] text-fg-muted">
                {activeWorkspace && (
                  <>
                    <span className="truncate text-zinc-400">{activeWorkspace.name}</span>
                    <span className="text-zinc-600">›</span>
                  </>
                )}
                {viewerFile.path.split("/").map((seg, sIdx, arr) => {
                  const isLast = sIdx === arr.length - 1;
                  return (
                    <span key={sIdx} className="flex min-w-0 items-center gap-1">
                      <span
                        className={cn(
                          "truncate",
                          isLast ? "font-mono font-medium text-white" : "text-zinc-400",
                        )}
                      >
                        {seg}
                      </span>
                      {!isLast && <span className="text-zinc-600">›</span>}
                    </span>
                  );
                })}
              </div>
              <div className="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  onClick={() => attachWorkspaceFile(viewerFile.path)}
                  title="Attach file to prompt"
                  className="interactive rounded-md p-1.5 text-fg-muted hover:bg-white/[0.07] hover:text-white cursor-pointer"
                >
                  <PlusIcon className="size-3.5" />
                </button>
                <button
                  type="button"
                  onClick={async () => {
                    await navigator.clipboard.writeText(viewerFile.content);
                    showToast(`Copied ${viewerFile.name}`);
                  }}
                  title="Copy file content"
                  className="interactive rounded-md p-1.5 text-fg-muted hover:bg-white/[0.07] hover:text-white cursor-pointer"
                >
                  <CopyIcon className="size-3.5" />
                </button>
                <button
                  type="button"
                  onClick={() => openFileInViewer(viewerFile.path)}
                  title="Reload from disk"
                  className="interactive rounded-md p-1.5 text-fg-muted hover:bg-white/[0.07] hover:text-white cursor-pointer"
                >
                  <ArrowsClockwiseIcon className="size-3.5" />
                </button>
                <button
                  type="button"
                  onClick={() => setViewerFile(null)}
                  title="Close code viewer"
                  className="interactive rounded-md p-1.5 text-fg-muted hover:bg-white/[0.07] hover:text-white cursor-pointer"
                >
                  <XIcon className="size-3.5" />
                </button>
              </div>
            </div>

            {/* Line-numbered Syntax-Highlighted Code */}
            <div className="min-h-0 flex-1 overflow-auto py-3 font-mono text-[12.5px] leading-[1.65]">
              <table className="w-full border-collapse">
                <tbody>
                  {viewerFile.content.split("\n").map((line, lIdx) => (
                    <tr key={lIdx} className="hover:bg-white/[0.025]">
                      <td className="w-12 select-none pr-4 text-right align-top text-[11.5px] text-zinc-600">
                        {lIdx + 1}
                      </td>
                      <td
                        className="whitespace-pre pr-4 text-zinc-200"
                        dangerouslySetInnerHTML={{ __html: highlightCode(line) || "&nbsp;" }}
                      />
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </aside>
        </>
      )}

      {/* Settings Modal */}
      {settingsOpen && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-black/80 p-4 backdrop-blur-sm">
          <div className="w-full max-w-lg overflow-hidden rounded-2xl border border-white/[0.1] bg-[#121216] shadow-2xl">
            <div className="flex items-center justify-between border-b border-white/[0.07] px-5 py-3.5">
              <h2 className="text-sm font-semibold text-white">Local Model Settings</h2>
              <button
                type="button"
                onClick={() => setSettingsOpen(false)}
                className="interactive rounded-lg p-1 text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
              >
                <XIcon className="size-4" />
              </button>
            </div>
            <div className="max-h-[75vh] space-y-4 overflow-y-auto p-5">
              {/* Multi-Backend Provider Selector */}
              <div className="space-y-2 text-xs text-fg-secondary">
                <div className="flex justify-between">
                  <span>Inference Backend</span>
                  <span className="font-mono text-fg">
                    {settings.provider === "native"
                      ? "Crypton Native (llama.cpp)"
                      : settings.provider === "ollama"
                        ? "Ollama Local"
                        : "OpenAI-Compatible"}
                  </span>
                </div>
                <GlassTabs
                  value={
                    BACKEND_PRESETS.find(
                      (p) =>
                        settings.provider === p.provider &&
                        (p.provider !== "openai" || settings.baseUrl === p.baseUrl),
                    )?.label ?? BACKEND_PRESETS[0].label
                  }
                  options={BACKEND_PRESETS.map((p) => ({ value: p.label, label: p.label }))}
                  onChange={(label) => {
                    const preset = BACKEND_PRESETS.find((p) => p.label === label);
                    if (preset) {
                      const next: Settings = {
                        ...settings,
                        provider: preset.provider,
                        baseUrl: preset.baseUrl,
                      };
                      setSettings(next);
                      fetchModels(next);
                    }
                  }}
                />

                {settings.provider === "openai" && (
                  <div className="mt-2 space-y-2 rounded-xl border border-white/[0.07] bg-white/[0.02] p-3">
                    <label className="block space-y-1">
                      <span className="text-[11px] text-fg-muted">Base URL (/v1)</span>
                      <input
                        type="text"
                        value={settings.baseUrl}
                        onChange={(e) =>
                          setSettings((prev) => ({ ...prev, baseUrl: e.target.value }))
                        }
                        placeholder="https://openrouter.ai/api/v1"
                        className="w-full rounded-lg border border-white/[0.08] bg-black/40 px-2.5 py-1.5 font-mono text-xs text-fg outline-none focus:border-red-500/40"
                      />
                    </label>
                    <label className="block space-y-1">
                      <span className="text-[11px] text-fg-muted">
                        API Key (optional for LM Studio, stored locally)
                      </span>
                      <input
                        type="password"
                        value={settings.apiKey}
                        onChange={(e) =>
                          setSettings((prev) => ({ ...prev, apiKey: e.target.value }))
                        }
                        placeholder="sk-..."
                        className="w-full rounded-lg border border-white/[0.08] bg-black/40 px-2.5 py-1.5 font-mono text-xs text-fg outline-none focus:border-red-500/40"
                      />
                    </label>
                  </div>
                )}
              </div>

              <div className="space-y-2 text-xs text-fg-secondary">
                <div className="flex justify-between">
                  <span>Temperature</span>
                  <span className="font-mono text-fg">{settings.temperature.toFixed(1)}</span>
                </div>
                <GlassSlider
                  value={settings.temperature}
                  min={0}
                  max={1.5}
                  step={0.1}
                  onChange={(val) =>
                    setSettings((prev) => ({ ...prev, temperature: val }))
                  }
                />
              </div>
              <div className="space-y-2 text-xs text-fg-secondary">
                <div className="flex justify-between">
                  <span>Context Window (num_ctx)</span>
                  <span className="font-mono text-fg">{(settings.numCtx / 1024).toFixed(0)}K tokens</span>
                </div>
                <GlassTabs
                  value={settings.numCtx}
                  options={[
                    { value: 4096, label: "4K" },
                    { value: 8192, label: "8K" },
                    { value: 16384, label: "16K" },
                    { value: 32768, label: "32K" },
                  ]}
                  onChange={(ctx) => setSettings((prev) => ({ ...prev, numCtx: ctx }))}
                />
                <p className="text-[11px] text-fg-muted">
                  Ollama defaults to 4K under 24 GB VRAM. Higher context remembers longer chats at the cost of extra RAM.
                </p>
              </div>
              <label className="block space-y-2 text-xs text-fg-secondary">
                <span>Custom System Prompt</span>
                <textarea
                  rows={5}
                  value={settings.systemPrompt}
                  onChange={(e) =>
                    setSettings((prev) => ({ ...prev, systemPrompt: e.target.value }))
                  }
                  placeholder="e.g. Always answer clearly and concisely."
                  className="w-full rounded-xl border border-white/[0.08] bg-white/[0.03] p-3 text-sm text-fg outline-none focus:border-white/[0.2]"
                />
              </label>

              <div className="space-y-2 rounded-xl border border-white/[0.08] bg-white/[0.02] p-3">
                <div className="flex items-center justify-between text-xs text-fg-secondary">
                  <span>Local Conversations Backup</span>
                  <span className="font-mono text-[10.5px] text-fg-muted">
                    {threads.length} thread{threads.length === 1 ? "" : "s"}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={exportAllBackupJson}
                    className="interactive flex flex-1 items-center justify-center gap-1.5 rounded-lg border border-white/[0.1] bg-white/[0.04] px-3 py-1.5 text-xs text-white hover:border-red-500/40 hover:bg-red-500/10 cursor-pointer"
                  >
                    <DownloadSimpleIcon className="size-3.5" />
                    Export JSON
                  </button>
                  <button
                    type="button"
                    onClick={() => backupInputRef.current?.click()}
                    className="interactive flex flex-1 items-center justify-center gap-1.5 rounded-lg border border-white/[0.1] bg-white/[0.04] px-3 py-1.5 text-xs text-white hover:border-white/[0.25] hover:bg-white/[0.08] cursor-pointer"
                  >
                    <UploadSimpleIcon className="size-3.5" />
                    Import JSON
                  </button>
                  <input
                    ref={backupInputRef}
                    type="file"
                    accept="application/json,.json"
                    onChange={importBackupJson}
                    className="hidden"
                  />
                </div>
              </div>
            </div>
            <div className="flex justify-end border-t border-white/[0.07] px-5 py-3">
              <button
                type="button"
                onClick={() => {
                  setSettingsOpen(false);
                  fetchModels(settings);
                }}
                className="interactive rounded-full bg-white px-4 py-1.5 text-xs font-semibold text-black hover:bg-zinc-200 cursor-pointer"
              >
                Save & Connect
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Setup & Recommended Uncensored Models Modal */}
      {setupOpen && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-black/80 p-4 backdrop-blur-sm">
          <div className="w-full max-w-xl overflow-hidden rounded-2xl border border-white/[0.1] bg-[#121216] shadow-2xl">
            <div className="flex items-center justify-between border-b border-white/[0.07] px-5 py-3.5">
              <div>
                <h2 className="text-sm font-semibold text-white">Local Setup & Uncensored Models</h2>
                <p className="text-[11px] text-fg-muted">
                  Runs 100% locally via Ollama on 127.0.0.1:11434
                </p>
              </div>
              <button
                type="button"
                onClick={() => setSetupOpen(false)}
                className="interactive rounded-lg p-1 text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
              >
                <XIcon className="size-4" />
              </button>
            </div>

            <div className="max-h-[70vh] space-y-4 overflow-y-auto p-5">
              <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5 text-xs text-fg-secondary">
                <p className="font-medium text-white">1. Install Ollama</p>
                <p className="mt-1 text-fg-muted">
                  Download the official runtime from{" "}
                  <a
                    href="https://ollama.com/download"
                    target="_blank"
                    rel="noreferrer"
                    className="text-red-400 underline hover:text-red-300"
                  >
                    ollama.com/download
                  </a>{" "}
                  and keep it running in the background.
                </p>
              </div>

              <div className="space-y-2">
                <p className="text-xs font-medium text-white">
                  2. Pull an uncensored model (disk & RAM required)
                </p>
                <div className="space-y-2">
                  {RECOMMENDED_MODELS.map((m) => (
                    <div
                      key={m.cmd}
                      className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <span className="text-[13px] font-medium text-white">{m.name}</span>
                          <span className="ml-2 text-[11px] text-red-400">{m.tag}</span>
                        </div>
                        <div className="flex items-center gap-2 font-mono text-[11px] text-fg-muted">
                          <span>{m.disk}</span>
                          <span>·</span>
                          <span>{m.ram}</span>
                        </div>
                      </div>
                      <div className="mt-2 flex items-center gap-2 rounded-lg bg-black/50 px-2.5 py-1.5">
                        <code className="min-w-0 flex-1 truncate font-mono text-[11px] text-zinc-300">
                          {m.cmd}
                        </code>
                        <button
                          type="button"
                          onClick={async () => {
                            await navigator.clipboard.writeText(m.cmd);
                            setCopiedCmd(m.cmd);
                            setTimeout(() => setCopiedCmd(null), 1500);
                          }}
                          className="shrink-0 rounded-md border border-white/[0.1] bg-white/[0.05] px-2 py-0.5 text-[11px] text-fg-secondary hover:text-white cursor-pointer"
                        >
                          {copiedCmd === m.cmd ? "Copied" : "Copy"}
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            </div>

            <div className="flex justify-end border-t border-white/[0.07] px-5 py-3">
              <button
                type="button"
                onClick={() => setSetupOpen(false)}
                className="interactive rounded-full bg-white px-4 py-1.5 text-xs font-semibold text-black hover:bg-zinc-200 cursor-pointer"
              >
                Done
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Sandboxed HTML Preview Modal */}
      {previewHtml !== null && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-black/80 p-4 backdrop-blur-sm">
          <div className="flex h-[82vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-white/[0.1] bg-[#121216] shadow-2xl">
            <div className="flex items-center justify-between border-b border-white/[0.07] px-5 py-3">
              <h2 className="text-sm font-semibold text-white">HTML Preview (Sandboxed)</h2>
              <button
                type="button"
                onClick={() => setPreviewHtml(null)}
                className="interactive rounded-lg p-1 text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
              >
                <XIcon className="size-4" />
              </button>
            </div>
            <iframe
              sandbox="allow-scripts"
              srcDoc={previewHtml}
              title="HTML Preview"
              className="flex-1 bg-white"
            />
          </div>
        </div>
      )}

      {/* Mermaid Modal */}
      {mermaidCode !== null && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-black/80 p-4 backdrop-blur-sm">
          <div className="flex h-[82vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-white/[0.1] bg-[#121216] shadow-2xl">
            <div className="flex items-center justify-between border-b border-white/[0.07] px-5 py-3">
              <h2 className="text-sm font-semibold text-white">Mermaid Diagram</h2>
              <button
                type="button"
                onClick={() => setMermaidCode(null)}
                className="interactive rounded-lg p-1 text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
              >
                <XIcon className="size-4" />
              </button>
            </div>
            <div className="flex flex-1 items-center justify-center overflow-auto bg-[#0b0b0f] p-6">
              {mermaidError ? (
                <pre className="text-xs text-red-400">{mermaidError}</pre>
              ) : mermaidSvg ? (
                <div dangerouslySetInnerHTML={{ __html: mermaidSvg }} />
              ) : (
                <DotRingLoader label="Rendering diagram..." />
              )}
            </div>
          </div>
        </div>
      )}

      {/* Right-click conversation context menu */}
      {contextMenu && (() => {
        const target = threads.find((t) => t.id === contextMenu.threadId);
        if (!target) return null;
        const itemCls =
          "flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[12.5px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer";
        return (
          <div
            style={{ left: contextMenu.x, top: contextMenu.y }}
            onClick={(e) => e.stopPropagation()}
            className="fixed z-50 w-[184px] rounded-2xl border border-white/[0.1] bg-[#141418] p-1.5 shadow-[0_24px_60px_-12px_rgba(0,0,0,0.95)]"
          >
            <button type="button" onClick={() => { togglePin(target.id); setContextMenu(null); }} className={itemCls}>
              <PushPinSimpleIcon className="size-3.5 text-fg-muted" weight={target.pinned ? "fill" : "regular"} />
              {target.pinned ? "Unpin" : "Pin"}
            </button>
            <button type="button" onClick={() => startRename(target)} className={itemCls}>
              <PencilSimpleIcon className="size-3.5 text-fg-muted" />
              Rename
            </button>
            <button type="button" onClick={() => { toggleUnread(target.id); setContextMenu(null); }} className={itemCls}>
              <EnvelopeSimpleIcon className="size-3.5 text-fg-muted" />
              {target.unread ? "Mark read" : "Mark unread"}
            </button>
            <div className="my-1 border-t border-white/[0.06]" />
            <button type="button" onClick={() => { forkThread(target.id); setContextMenu(null); }} className={itemCls}>
              <GitForkIcon className="size-3.5 text-fg-muted" />
              Fork chat
            </button>
            <button
              type="button"
              disabled={target.messages.length === 0}
              onClick={() => { exportThreadMarkdown(target); setContextMenu(null); }}
              className={cn(itemCls, "disabled:opacity-40")}
            >
              <DownloadSimpleIcon className="size-3.5 text-fg-muted" />
              Export .md
            </button>
            <button type="button" onClick={() => { toggleArchive(target.id); setContextMenu(null); }} className={itemCls}>
              <ArchiveIcon className="size-3.5 text-fg-muted" />
              {target.archived ? "Unarchive" : "Archive"}
            </button>
            <div className="my-1 border-t border-white/[0.06]" />
            <button
              type="button"
              onClick={() => { deleteThread(target.id); setContextMenu(null); }}
              className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[12.5px] text-red-400 hover:bg-red-500/15 hover:text-red-300 cursor-pointer"
            >
              <TrashIcon className="size-3.5" />
              Delete
            </button>
          </div>
        );
      })()}

      {/* Ctrl+K Command Palette */}
      {cmdOpen && (
        <div
          onClick={() => setCmdOpen(false)}
          className="fixed inset-0 z-50 flex items-start justify-center bg-black/75 pt-[14vh] p-4 backdrop-blur-sm"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-[520px] overflow-hidden rounded-2xl border border-white/[0.12] bg-[#141418] shadow-[0_32px_90px_-16px_rgba(0,0,0,0.95)]"
          >
            <div className="flex items-center gap-2.5 border-b border-white/[0.07] px-4 py-3">
              <MagnifyingGlassIcon className="size-4 text-fg-muted" />
              <input
                type="text"
                autoFocus
                value={cmdQuery}
                onChange={(e) => {
                  setCmdQuery(e.target.value);
                  setCmdIdx(0);
                }}
                onKeyDown={(e) => {
                  if (e.key === "Escape") {
                    setCmdOpen(false);
                  } else if (e.key === "ArrowDown") {
                    e.preventDefault();
                    setCmdIdx((i) => Math.min(i + 1, Math.max(0, commandItems.length - 1)));
                  } else if (e.key === "ArrowUp") {
                    e.preventDefault();
                    setCmdIdx((i) => Math.max(0, i - 1));
                  } else if (e.key === "Enter" && commandItems[cmdIdx]) {
                    e.preventDefault();
                    commandItems[cmdIdx].run();
                    setCmdOpen(false);
                  }
                }}
                placeholder="Type a command, model, or conversation..."
                className="min-w-0 flex-1 bg-transparent text-[13.5px] text-white outline-none placeholder:text-fg-muted"
              />
              <kbd className="rounded border border-white/[0.12] bg-white/[0.04] px-1.5 py-0.5 font-mono text-[10px] text-fg-muted">
                ESC
              </kbd>
            </div>
            <div className="max-h-[340px] overflow-y-auto p-1.5">
              {commandItems.length === 0 ? (
                <p className="px-3 py-6 text-center text-xs text-fg-muted">No matching commands.</p>
              ) : (
                commandItems.map((it, idx) => (
                  <button
                    key={it.id}
                    type="button"
                    onMouseEnter={() => setCmdIdx(idx)}
                    onClick={() => {
                      it.run();
                      setCmdOpen(false);
                    }}
                    className={cn(
                      "flex w-full items-center justify-between gap-3 rounded-xl px-3 py-2 text-left text-[13px] cursor-pointer",
                      idx === cmdIdx
                        ? "bg-red-600/20 text-white"
                        : "text-zinc-300 hover:bg-white/[0.05]",
                    )}
                  >
                    <span className="truncate">{it.label}</span>
                    <span className="shrink-0 font-mono text-[10px] text-fg-muted">
                      {it.hint || it.group}
                    </span>
                  </button>
                ))
              )}
            </div>
            <div className="flex items-center justify-between border-t border-white/[0.06] bg-white/[0.015] px-4 py-2 text-[10.5px] text-fg-muted">
              <span>↑↓ navigate · ↵ select</span>
              <span className="font-mono">Ctrl + K</span>
            </div>
          </div>
        </div>
      )}

      {/* Toast Notifications Stack */}
      {toasts.length > 0 && (
        <div className="pointer-events-none fixed bottom-5 right-5 z-50 flex flex-col items-end gap-2">
          {toasts.map((t) => (
            <div
              key={t.id}
              className="rounded-xl border border-white/[0.1] bg-[#141418]/95 px-3.5 py-2 text-xs text-zinc-100 shadow-[0_12px_32px_-8px_rgba(0,0,0,0.9)] backdrop-blur-md"
            >
              <span className="mr-2 inline-block size-1.5 rounded-full bg-red-500 shadow-[0_0_8px_rgba(239,68,68,0.9)]" />
              {t.text}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function formatThreadTime(ts?: number): string {
  if (!ts) return "";
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return "now";
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins}m`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}d`;
  const months = Math.floor(days / 30);
  return `${months}mo`;
}

function ThreadRow({
  thread,
  active,
  isRenaming,
  renameDraft,
  onRenameChange,
  onRenameCommit,
  onRenameCancel,
  onSelect,
  onContextMenu,
}: {
  thread: Thread;
  active: boolean;
  isRenaming: boolean;
  renameDraft: string;
  onRenameChange: (v: string) => void;
  onRenameCommit: () => void;
  onRenameCancel: () => void;
  onSelect: () => void;
  onContextMenu: (e: React.MouseEvent) => void;
}) {
  const timeLabel = formatThreadTime(thread.updatedAt);
  return (
    <div
      onClick={onSelect}
      onContextMenu={onContextMenu}
      className={cn(
        "group interactive flex cursor-pointer items-center gap-2 rounded-xl px-2.5 py-2 text-[13px]",
        active
          ? "bg-[#1a1a1e] font-medium text-white"
          : "text-fg-secondary hover:bg-white/[0.04] hover:text-white",
      )}
    >
      {thread.unread && (
        <span className="size-1.5 shrink-0 rounded-full bg-red-500 shadow-[0_0_8px_rgba(239,68,68,0.9)]" />
      )}
      {isRenaming ? (
        <input
          type="text"
          autoFocus
          value={renameDraft}
          onClick={(e) => e.stopPropagation()}
          onChange={(e) => onRenameChange(e.target.value)}
          onBlur={onRenameCommit}
          onKeyDown={(e) => {
            if (e.key === "Enter") onRenameCommit();
            if (e.key === "Escape") onRenameCancel();
          }}
          className="min-w-0 flex-1 rounded bg-black/70 px-1.5 py-0.5 text-[12.5px] text-white outline-none ring-1 ring-red-500/50"
        />
      ) : (
        <span className="min-w-0 flex-1 truncate">{thread.title}</span>
      )}
      <div className="flex shrink-0 items-center gap-1">
        {thread.pinned && (
          <PushPinSimpleIcon className="size-3 text-fg-muted group-hover:hidden" weight="fill" />
        )}
        {timeLabel && !isRenaming && (
          <span className="font-mono text-[10.5px] text-fg-muted/75 group-hover:hidden">
            {timeLabel}
          </span>
        )}
        <button
          type="button"
          onClick={onContextMenu}
          title="Options (or right-click)"
          className="hidden rounded p-1 text-fg-muted hover:bg-white/[0.08] hover:text-white group-hover:inline-flex cursor-pointer"
        >
          <DotsThreeIcon className="size-4" weight="bold" />
        </button>
      </div>
    </div>
  );
}
