import "@fontsource-variable/geist";
import { Preferences, RuntimePanel } from "@/components/Preferences";
import { Welcome, accents } from "@/components/Welcome";
import "./app/studio.css";
import { Conversation } from "@/components/Conversation";
import FeedbackWidget from "@/components/FeedbackWidget";
import { Loading, Skeleton } from "@/components/ui/Skeleton";
import {
  BarChart2,
  CircleDot,
  FileText,
  GitBranch,
  GitPullRequest,
  Lock,
  MessageSquare,
  PanelBottom,
  PanelRight,
  Shield,
  ShieldAlert,
} from "lucide-react";
import { Tooltip } from "@/components/ui/Tooltip";
import { ContextMeter } from "@/components/ui/ContextMeter";
import { TelemetryDrawer } from "@/components/TelemetryDrawer";
import BottomTerminal from "@/project/BottomTerminal";
import { mergeThreads, openHistory } from "@/chat/history";
import { createFrameBatch } from "@/chat/frameBatch";
import { applyAgentEvent, patchResponse, readChatEvents } from "@/chat/stream";
import { splitReasoning } from "@/chat/reasoning";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { MermaidPreview } from "@/components/MermaidPreview";
import { createCheckpoint } from "@/chat/checkpoint";
import {
  ArchiveIcon,
  ArrowsClockwiseIcon,
  CheckCircleIcon,
  CheckIcon,
  ColumnsIcon,
  CopyIcon,
  CpuIcon,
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
import { MarkdownRenderer } from "@/components/MarkdownRenderer";
import { ModelPicker } from "@/components/ModelPicker";
import { ThreadRow } from "@/components/ThreadRow";
import { ChatExportMenu } from "@/components/ChatExportMenu";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassSlider, GlassSwitch, GlassTabs } from "@/components/ui/glass-controls";
import { AgentActivity } from "@/components/AgentActivity";
import type {
  AgentStep,
  CLIProviderInfo,
  Message,
  ProviderKind,
  ThinkingLevel,
} from "@/chat/types";
import { cn } from "@/lib/utils";

import { emptyOptions, getMemory } from "@/project/api";
const ProjectPanel = lazy(() => import("@/project/ProjectPanel"));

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

type Thread = {
  id: string;
  pinned?: boolean;
  archived?: boolean;
  unread?: boolean;
  workspaceName?: string;
  cliSessions?: Record<string, string>;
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
    desc: "Instant replies · 4K ctx · 4 agent steps",
    numCtx: 4096,
    temperature: 0.4,
    maxSteps: 4,
    stepIdx: 0,
  },
  balanced: {
    label: "Balanced",
    desc: "Speed & quality · 8K ctx · 10 agent steps",
    numCtx: 8192,
    temperature: 0.7,
    maxSteps: 10,
    stepIdx: 1,
  },
  deep: {
    label: "Deep",
    desc: "Max reasoning · 16K ctx · 18 agent steps",
    numCtx: 16384,
    temperature: 0.6,
    maxSteps: 18,
    stepIdx: 2,
  },
};

type Settings = {
  autoModel: boolean;
  accent: string;
  provider: ProviderKind;
  baseUrl: string;
  apiKey: string;
  temperature: number;
  numCtx: number;
  effort: EffortLevel;
  thinkingLevel: ThinkingLevel;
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
  { label: "OpenAI", provider: "openai" as const, baseUrl: "https://api.openai.com/v1" },
  { label: "DeepSeek", provider: "openai" as const, baseUrl: "https://api.deepseek.com/v1" },
  { label: "Gemini", provider: "openai" as const, baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai" },
];

function getSavedApiKey(baseUrl: string): string {
  if (!baseUrl) return "";
  try {
    const map = JSON.parse(localStorage.getItem("crypton.apiKeys") || "{}");
    return typeof map[baseUrl] === "string" ? map[baseUrl] : "";
  } catch {
    return "";
  }
}

function saveApiKeyForUrl(baseUrl: string, key: string) {
  if (!baseUrl) return;
  try {
    const map = JSON.parse(localStorage.getItem("crypton.apiKeys") || "{}");
    map[baseUrl] = key;
    localStorage.setItem("crypton.apiKeys", JSON.stringify(map));
  } catch {
    /* ignore */
  }
}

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

function splitParagraphBubbles(content: string): string[] {
  return [content];
}

export default function App() {
  const [threads, setThreads] = useState<Thread[]>([]);
  const [activeThreadId, setActiveThreadId] = useState<string | null>(null);
  const [hydrated, setHydrated] = useState(false);
  const [settings, setSettings] = useState<Settings>(() => {
    const saved = loadJson<Partial<Settings>>(STORAGE_SETTINGS, {});
    return {
      autoModel: saved.autoModel ?? !saved.selectedModel,
      accent: saved.accent && Object.hasOwn(accents,saved.accent) ? saved.accent : "Ember",
      provider: saved.provider ?? "native",
      baseUrl: saved.baseUrl ?? "",
      apiKey: saved.apiKey ?? "",
      temperature: saved.temperature ?? 0.7,
      numCtx: saved.numCtx ?? 8192,
      effort: saved.effort === "fast" || saved.effort === "deep" ? saved.effort : "balanced",
      thinkingLevel:
        saved.thinkingLevel === "off" ||
        saved.thinkingLevel === "low" ||
        saved.thinkingLevel === "medium" ||
        saved.thinkingLevel === "high" ||
        saved.thinkingLevel === "extra"
          ? saved.thinkingLevel
          : saved.effort === "fast"
            ? "low"
            : saved.effort === "deep"
              ? "high"
              : "medium",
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
  const [showSidebar, setShowSidebar] = useState(()=>window.innerWidth>760);
  useEffect(()=>{const screen=window.matchMedia("(max-width:760px)");const resize=()=>setShowSidebar(!screen.matches);screen.addEventListener("change",resize);return ()=>screen.removeEventListener("change",resize)},[]);
  const [showSearch, setShowSearch] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [input, setInput] = useState("");
  const [attachments, setAttachments] = useState<Attachment[]>([]);
  const [promptFocused, setPromptFocused] = useState(false);
  const [isListening, setIsListening] = useState(false);
  const [projectMode, setProjectMode] = useState<"agent" | "plan">("agent");
  const [streamingId, setStreamingId] = useState<string | null>(null);
  const isStreaming = streamingId !== null;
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
  const [panelOpen, setPanelOpen] = useState(false);
  const [panelLoaded, setPanelLoaded] = useState(false);
  const [panelTab, setPanelTab] = useState<string>("Code");
  const [bottomTerminalOpen, setBottomTerminalOpen] = useState(false);
  const [telemetryOpen, setTelemetryOpen] = useState(false);
  const [toolsMenuOpen, setToolsMenuOpen] = useState(false);
  const toolsMenuRef = useRef<HTMLDivElement | null>(null);
  const [openFrontierToken, setOpenFrontierToken] = useState(0);
  const [cliProviders, setCliProviders] = useState<CLIProviderInfo[]>([]);
  const [gitSummary, setGitSummary] = useState<{ branch: string; changes: number } | null>(null);
  const [workspaceFiles, setWorkspaceFiles] = useState<string[]>([]);
  const [mentionIdx, setMentionIdx] = useState(0);
  const [projectVersion, setProjectVersion] = useState(0);
  const [projectOptions, setProjectOptions] = useState(() => emptyOptions(""));
  const projectDirty = useRef(false);
  const options = projectOptions.root === activeWorkspace?.path ? projectOptions : emptyOptions(activeWorkspace?.path || "");
  const openProject = (item: WorkspaceItem, initialTab?: string) => {
    if (item.path !== activeWorkspace?.path) {
      if (projectDirty.current && !window.confirm("Discard unsaved project edits and notes?")) return;
      setProjectOptions(emptyOptions(item.path));
      setActiveWorkspace(item);
    }
    if (initialTab) setPanelTab(initialTab);
    setPanelLoaded(true);
    setPanelOpen(true);
  };
  const [pickingFolder, setPickingFolder] = useState(false);
  const [plusMenuOpen, setPlusMenuOpen] = useState(false);
  const [showCloneInput, setShowCloneInput] = useState(false);
  const [cloneRepoUrl, setCloneRepoUrl] = useState("");
  const [cloningRepo, setCloningRepo] = useState(false);
  const plusMenuRef = useRef<HTMLDivElement | null>(null);
  const [savedPrompts, setSavedPrompts] = useState<{ cmd: string; desc: string; prompt: string }[]>(() => {
    try {
      const raw = localStorage.getItem("crypton.savedPrompts");
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) return parsed;
      }
    } catch {
      /* ignore */
    }
    return [];
  });
  const [newPromptCmd, setNewPromptCmd] = useState("");
  const [newPromptText, setNewPromptText] = useState("");
  const [chatSearchOpen, setChatSearchOpen] = useState(false);
  const [chatSearchQuery, setChatSearchQuery] = useState("");
  const [fontSize, setFontSize] = useState<"compact" | "normal" | "large">(() => {
    const saved = localStorage.getItem("crypton.fontSize");
    return saved === "compact" || saved === "large" ? saved : "normal";
  });
  const [soundOnDone, setSoundOnDone] = useState<boolean>(() => localStorage.getItem("crypton.soundOnDone") === "1");
  const [wallpaper, setWallpaper] = useState<string>(() => localStorage.getItem("crypton.wallpaper") || "");
  const [wallpaperOpacity, setWallpaperOpacity] = useState<number>(() => {
    const v = Number(localStorage.getItem("crypton.wallpaperOpacity"));
    return Number.isFinite(v) && v >= 5 && v <= 80 ? v : 28;
  });
  const [wallpaperBlur, setWallpaperBlur] = useState<number>(() => {
    const v = Number(localStorage.getItem("crypton.wallpaperBlur"));
    return Number.isFinite(v) && v >= 0 && v <= 16 ? v : 0;
  });
  const [approvalMode, setApprovalMode] = useState<"ask" | "auto_edits" | "full">(() => {
    const v = localStorage.getItem("crypton.approvalMode");
    return v === "auto_edits" || v === "full" ? v : "ask";
  });
  const [approvalMenuOpen, setApprovalMenuOpen] = useState(false);

  useEffect(() => {
    try { localStorage.setItem("crypton.approvalMode", approvalMode); } catch { /* ignore */ }
  }, [approvalMode]);

  useEffect(() => {
    try {
      if (wallpaper) localStorage.setItem("crypton.wallpaper", wallpaper);
      else localStorage.removeItem("crypton.wallpaper");
    } catch { /* ignore quota */ }
  }, [wallpaper]);
  useEffect(() => {
    try { localStorage.setItem("crypton.wallpaperOpacity", String(wallpaperOpacity)); } catch { /* ignore */ }
  }, [wallpaperOpacity]);
  useEffect(() => {
    try { localStorage.setItem("crypton.wallpaperBlur", String(wallpaperBlur)); } catch { /* ignore */ }
  }, [wallpaperBlur]);

  useEffect(() => {
    try { localStorage.setItem("crypton.fontSize", fontSize); } catch { /* ignore */ }
  }, [fontSize]);
  useEffect(() => {
    try { localStorage.setItem("crypton.soundOnDone", soundOnDone ? "1" : "0"); } catch { /* ignore */ }
  }, [soundOnDone]);

  const wasStreamingRef = useRef(false);
  useEffect(() => {
    if (wasStreamingRef.current && !isStreaming && soundOnDone) {
      try {
        const AudioCtx = window.AudioContext || (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
        if (AudioCtx) {
          const ctx = new AudioCtx();
          const osc = ctx.createOscillator();
          const gain = ctx.createGain();
          osc.type = "sine";
          osc.frequency.setValueAtTime(587.33, ctx.currentTime);
          osc.frequency.exponentialRampToValueAtTime(880, ctx.currentTime + 0.14);
          gain.gain.setValueAtTime(0.06, ctx.currentTime);
          gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.28);
          osc.connect(gain);
          gain.connect(ctx.destination);
          osc.start();
          osc.stop(ctx.currentTime + 0.3);
        }
      } catch {
        /* ignore audio errors */
      }
    }
    wasStreamingRef.current = isStreaming;
  }, [isStreaming, soundOnDone]);

  const [queuedMessages, setQueuedMessages] = useState<string[]>([]);
  // Auto-send queued follow-up messages as soon as streaming finishes
  useEffect(() => {
    if (!isStreaming && queuedMessages.length > 0) {
      const [nextPrompt, ...rest] = queuedMessages;
      setQueuedMessages(rest);
      const timer = setTimeout(() => {
        void sendMessage(nextPrompt);
      }, 120);
      return () => clearTimeout(timer);
    }
  }, [isStreaming, queuedMessages]);

  const deleteMessage = (msgId: string) => {
    if (!activeThreadId) return;
    setThreads((prev) =>
      prev.map((t) =>
        t.id === activeThreadId
          ? { ...t, messages: t.messages.filter((m) => m.id !== msgId), updatedAt: Date.now() }
          : t,
      ),
    );
  };

  const [updateInfo, setUpdateInfo] = useState<{
    currentVersion?: string;
    latestVersion?: string;
    updateAvailable?: boolean;
    releaseUrl?: string;
  } | null>(null);


  useEffect(() => {
    try {
      localStorage.setItem("crypton.savedPrompts", JSON.stringify(savedPrompts));
    } catch {
      /* ignore */
    }
  }, [savedPrompts]);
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
  const [feedbackOpen, setFeedbackOpen]=useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [lanInfo, setLanInfo] = useState<{ lanEnabled?: boolean; lanIp?: string; lanUrl?: string } | null>(null);

  useEffect(() => {
    if (!settingsOpen) return;

    fetch("/api/update-check")
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d) setUpdateInfo(d);
      })
      .catch(() => {});
    fetch("/api/network")
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d) setLanInfo(d);
      })
      .catch(() => {});

  }, [settingsOpen]);
  const [setupOpen, setSetupOpen] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);
  const [previewHtml, setPreviewHtml] = useState<string | null>(null);
  const [mermaidCode, setMermaidCode] = useState<string | null>(null);

  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const backupInputRef = useRef<HTMLInputElement | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const recognitionRef = useRef<any>(null);
  const historyRef = useRef<Pick<Awaited<ReturnType<typeof openHistory>>, "save" | "close"> | null>(null);
  const diskLoaded = useRef(false);
  const latestPersistRef = useRef<(() => string) | null>(null);
  const [threadCheckpoint] = useState(() =>
    createCheckpoint<Thread[]>((snapshot) => {
      const fallback = () => {
        try {
          localStorage.setItem(STORAGE_THREADS, JSON.stringify(snapshot));
        } catch {
          console.warn("Browser storage unavailable. Relying on disk persistence.");
        }
      };
      const history = historyRef.current;
      if (!history) return fallback();
      history.save(snapshot).then(() => {
        try { localStorage.removeItem(STORAGE_THREADS); } catch {}
      }, fallback);
    }, 500),
  );

  const handleFileSelect = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files || []);
    if (!files.length) return;
    const loaded: Attachment[] = [];

    for (const file of files.slice(0, 6)) {
      const isImage = file.type.startsWith("image/");
      const isPDF =
        file.type === "application/pdf" || file.name.toLowerCase().endsWith(".pdf");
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
      } else if (isPDF) {
        const dataUrl = await new Promise<string>((resolve) => {
          const reader = new FileReader();
          reader.onload = () => resolve(String(reader.result || ""));
          reader.readAsDataURL(file);
        });
        const base64 = dataUrl.includes(",") ? dataUrl.split(",")[1] : dataUrl;
        let extracted = "";
        try {
          const resp = await fetch("/api/extract-pdf", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ base64, name: file.name }),
          });
          if (resp.ok) {
            const data = await resp.json();
            extracted = String(data.text || "");
          }
        } catch {}
        loaded.push({
          id: `att-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
          name: file.name,
          size: file.size,
          kind: "text",
          content: extracted || "[Could not extract text from PDF]",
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

  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 5000);
    const disk = fetch("/api/state", { cache: "no-store", signal: controller.signal })
      .then(response => response.ok ? response.json() : null)
      .catch(() => null);
    Promise.all([openHistory().catch(() => null), disk]).then(([history, state]) => {
      clearTimeout(timeout);
      if (cancelled) {
        void history?.close();
        return;
      }
      // Avoid retaining the startup snapshot after conversations change.
      historyRef.current = history ? { save: history.save, close: history.close } : null;
      diskLoaded.current = Boolean(state?.empty || Array.isArray(state?.threads));
      const legacy = loadJson<Thread[]>(STORAGE_THREADS, []);
      const restored = mergeThreads(
        Array.isArray(legacy) ? legacy : [],
        history?.threads ?? [],
        Array.isArray(state?.threads) ? state.threads : [],
      );
      setThreads(restored);
      let selected = state?.activeThreadId;
      try { selected ||= localStorage.getItem(STORAGE_ACTIVE_THREAD); } catch {}
      setActiveThreadId(restored.some(thread => thread.id === selected) ? selected : restored[0]?.id ?? null);
      if (Array.isArray(state?.workspaces) && state.workspaces.length) setWorkspaces(state.workspaces);
      setActiveWorkspace(null);
      setHydrated(true);
    });
    return () => {
      cancelled = true;
      controller.abort();
      clearTimeout(timeout);
      threadCheckpoint.flush();
      void historyRef.current?.close();
    };
  }, [threadCheckpoint]);

  useEffect(() => {
    if (hydrated) threadCheckpoint.update(threads, isStreaming);
  }, [threads, isStreaming, threadCheckpoint, hydrated]);

  useEffect(() => {
    window.addEventListener("pagehide", threadCheckpoint.flush);
    return () => {
      window.removeEventListener("pagehide", threadCheckpoint.flush);
      threadCheckpoint.flush();
    };
  }, [threadCheckpoint]);

  useEffect(() => {
    if (!hydrated) return;
    try {
      if (activeThreadId) localStorage.setItem(STORAGE_ACTIVE_THREAD, activeThreadId);
      else localStorage.removeItem(STORAGE_ACTIVE_THREAD);
    } catch {}
  }, [activeThreadId, hydrated]);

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
    if (!hydrated || !diskLoaded.current) return;
    const serialize = () => JSON.stringify({
      version: 1,
      threads,
      activeThreadId,
      workspaces,
      activeWorkspace,
    });
    latestPersistRef.current = serialize;

    const timer = window.setTimeout(() => {
      fetch("/api/state", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: serialize(),
      }).catch(() => {});
    }, 350);
    return () => window.clearTimeout(timer);
  }, [threads, activeThreadId, workspaces, activeWorkspace, hydrated]);

  useEffect(() => {
    const flushNow = () => {
      if (!latestPersistRef.current) return;
      try {
        const blob = new Blob([latestPersistRef.current()], { type: "application/json" });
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
      openProject(item);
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
    if (!filterOpen) return;
    const onDown = (e: MouseEvent) => {
      if (filterRef.current && !filterRef.current.contains(e.target as Node)) {
        setFilterOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [filterOpen]);

  const attachProjectText = (path: string, text: string) => {
    if (text.length > 120000) {
      showToast("Select a smaller section to attach");
      return;
    }
    setAttachments(previous => [
      ...previous.filter(a => a.name !== path),
      { id: "ws-" + Date.now(), name: path, kind: "text", content: text, size: text.length },
    ]);
    if (window.innerWidth <= 1150) setPanelOpen(false);
    showToast("Attached " + path);
    textareaRef.current?.focus();
  };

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
        openProject(item);
        setWorkspaces((prev) => [item, ...prev.filter((w) => w.path !== item.path)].slice(0, 8));
        showToast(`Workspace connected: ${item.name}`);
      }
    } catch {
      // ignore
    } finally {
      setPickingFolder(false);
    }
  };

  useEffect(() => {
    if (!toolsMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (toolsMenuRef.current && !toolsMenuRef.current.contains(e.target as Node)) {
        setToolsMenuOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [toolsMenuOpen]);

  const fetchCLIProviders = async () => {
    try {
      const res = await fetch("/api/cli-providers");
      if (!res.ok) return null;
      const data = (await res.json()) as { providers?: CLIProviderInfo[] };
      if (Array.isArray(data.providers)) {
        setCliProviders(data.providers);
        return data.providers;
      }
    } catch {
      /* ignore */
    }
    return null;
  };

  useEffect(() => {
    if (!activeWorkspace?.path) {
      setGitSummary(null);
      setWorkspaceFiles([]);
      return;
    }
    const ctrl = new AbortController();
    fetch("/api/project/git", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Crypton-Project": "1" },
      body: JSON.stringify({ root: activeWorkspace.path, action: "status" }),
      signal: ctrl.signal,
    })
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (!ctrl.signal.aborted && data && typeof data.branch === "string") {
          setGitSummary({
            branch: data.branch || "HEAD",
            changes: Array.isArray(data.changes) ? data.changes.length : 0,
          });
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setGitSummary(null);
      });
    fetch("/api/project/index", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Crypton-Project": "1" },
      body: JSON.stringify({ root: activeWorkspace.path }),
      signal: ctrl.signal,
    })
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (!ctrl.signal.aborted && Array.isArray(data?.files)) {
          setWorkspaceFiles(data.files as string[]);
        }
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setWorkspaceFiles([]);
      });
    return () => ctrl.abort();
  }, [activeWorkspace?.path, projectVersion]);

  const latestModelRequest = useRef(0);
  const fetchModels = async (overrideSettings?: Settings, overrideCLI?: CLIProviderInfo[]) => {
    const requestId=++latestModelRequest.current;
    const activeCfg = overrideSettings ?? settings;
    if (
      activeCfg.provider === "claude-cli" ||
      activeCfg.provider === "codex-cli" ||
      activeCfg.provider === "gemini-cli"
    ) {
      const cliList = overrideCLI ?? cliProviders;
      const info = cliList.find((p) => p.id === activeCfg.provider);
      const mapped = (info?.models || []).map((m) => ({ name: m.id }));
      setModels(mapped);
      setOllamaOnline(Boolean(info?.installed));
      if (mapped.length > 0 && !mapped.some((m) => m.name === activeCfg.selectedModel)) {
        setSettings((prev) => ({ ...prev, selectedModel: mapped[0].name }));
      }
      return;
    }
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
      if(requestId!==latestModelRequest.current)return;
      const list: OllamaModel[] = data.models || [];
      setModels(list);
      setOllamaOnline(true);
      if (list.length > 0) {
        setSettings((prev) => {
          if (prev.selectedModel && list.some((m) => m.name === prev.selectedModel)) {
            return prev;
          }
          return { ...prev, selectedModel: list[0].name };
        });
        setCompareModelB((prev) => {
          if (prev && list.some((m) => m.name === prev)) return prev;
          return list[1]?.name || list[0].name;
        });
      }
    } catch {
      if(requestId!==latestModelRequest.current)return;
      setOllamaOnline(false);
      setModels([]);
    }
  };

  useEffect(() => {
    void fetchCLIProviders().then((list) => {
      if (
        settings.provider === "claude-cli" ||
        settings.provider === "codex-cli" ||
        settings.provider === "gemini-cli"
      ) {
        void fetchModels(settings, list ?? undefined);
      }
    });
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
      body: JSON.stringify({ model: settings.autoModel ? "@auto" : settings.selectedModel, numCtx: settings.numCtx }),
    }).catch(() => {});
  }, [settings.provider, settings.autoModel, settings.selectedModel, settings.numCtx]);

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

  const exportThreadPDF = (thread: Thread) => {
    const esc = (s: string) =>
      s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
    const rows = thread.messages
      .map((m) => {
        const who = m.role === "user" ? "You" : "Crypton";
        return `<div class="msg ${m.role}"><div class="who">${who}</div><pre>${esc(m.content || "")}</pre></div>`;
      })
      .join("");
    const html = `<!doctype html><html><head><meta charset="utf-8"><title>${esc(thread.title || "Crypton Chat")}</title><style>body{font-family:Inter,system-ui,sans-serif;max-width:780px;margin:32px auto;color:#111;line-height:1.55}h1{font-size:20px;border-bottom:1px solid #ddd;padding-bottom:8px;margin-bottom:20px}.msg{margin-bottom:16px;padding:12px 14px;border-radius:10px;border:1px solid #e5e5e5}.msg.user{background:#f8f8fa}.who{font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:.05em;color:#666;margin-bottom:6px}pre{white-space:pre-wrap;word-wrap:break-word;font-family:inherit;margin:0;font-size:13.5px}</style></head><body><h1>${esc(thread.title || "Crypton Chat")}</h1>${rows}</body></html>`;
    const w = window.open("", "_blank");
    if (w) {
      w.document.write(html);
      w.document.close();
      setTimeout(() => w.print(), 250);
    }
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
    const useAgent = !isArena;
    const assistantPlaceholder: Message = {
      id: assistantId,
      role: "assistant",
      content: "",
      reasoning: "",
      searchingWeb: webSearch && Boolean(trimmed),
      agentSteps: useAgent ? [] : undefined,
      planWorkspace: useAgent && projectMode === "plan" ? activeWorkspace?.path : undefined,
      model: !isArena && settings.provider==="native" && settings.autoModel ? "Automatic" : model,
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
    setStreamingId(assistantId);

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

      const updateAssistant = (update: (message: Message) => Message) => {
        setThreads((threads) => threads.map((thread) =>
          thread.id !== threadId ? thread : {
            ...thread,
            messages: thread.messages.map((m) => m.id === assistantId ? update(m) : m),
          },
        ));
      };
      const applyPatch = (patch: Partial<CompareBranch>) =>
        updateAssistant(message => patchResponse(message, patch, branchIdx));

      let done = false;
      const batch = createFrameBatch(() => {
        const parsed = splitReasoning(rawAccum);
        applyPatch({
          content: parsed.content,
          reasoning: parsed.reasoning || undefined,
          thoughtTime: ((performance.now() - mStart) / 1000).toFixed(1) + "s",
          stats: finalStats,
          done,
        });
      });

      try {
        const endpoint = useAgent ? "/api/agent" : "/api/chat";
        const activeProfile = EFFORT_PROFILES[settings.effort || "balanced"];
        const resp = await fetch(endpoint, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            model: settings.provider==="native" && settings.autoModel && !isArena ? "@auto" : targetModel,
            messages: historyForApi,
            temperature: settings.temperature,
            numCtx: settings.numCtx,
            maxSteps: activeProfile.maxSteps,
            workspacePath: activeWorkspace?.path || "",
            approvalMode,
            mode: activeWorkspace ? projectMode : "agent",
            ...(useAgent && activeWorkspace ? {
              projectMemory: getMemory(activeWorkspace.path),
              specialists: options.specialists,
              mcpEndpoint: projectMode === "agent" ? options.endpoint : "",
              mcpTools: projectMode === "agent" ? options.tools : [],
            } : {}),
            system: combinedSystem,
            provider: settings.provider,
            baseUrl: settings.baseUrl,
            apiKey: settings.apiKey,
            thinkingLevel: settings.thinkingLevel,
            cliSessionId: targetThread.cliSessions?.[settings.provider] || "",
          }),
          signal: controller.signal,
        });

        if (!resp.ok) {
          const err = await resp.json().catch(() => ({ error: resp.statusText }));
          throw new Error(err.error || "Failed to connect to Ollama");
        }

        const actualModel = resp.headers.get("X-Crypton-Model");
        if(actualModel && settings.provider==="native" && !isArena) updateAssistant(message=>({...message,model:decodeURIComponent(actualModel),contextSize:Number(resp.headers.get("X-Crypton-Context")) || undefined}));
        for await (const json of readChatEvents(resp.body)) {
          if (json.cli_session_id && json.cli_provider) {
            const sid = json.cli_session_id;
            const prov = json.cli_provider;
            setThreads((prev) =>
              prev.map((t) =>
                t.id === threadId
                  ? { ...t, cliSessions: { ...(t.cliSessions || {}), [prov]: sid } }
                  : t,
              ),
            );
            continue;
          }
          if (json.agent_event) {
            batch.flush();
            if (json.agent_event === "tool_result" && (json.tool === "write_file" || json.tool === "edit_file" || json.tool === "run_command") &&
                !json.rejected && activeWorkspace?.path) {
              setProjectVersion(v => v + 1);
            }
            updateAssistant(message => applyAgentEvent(message, json));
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
            done = Boolean(json.done);
            batch.schedule();
          }
        }
        done = true;
        batch.schedule();
        batch.flush();
      } catch (err: any) {
        batch.flush();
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
      setStreamingId(null);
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

  const undoEdit = async (step: AgentStep) => {
    if (!step.id || !activeWorkspace || step.workspace !== activeWorkspace.path) {
      throw new Error("Open the original project to undo this edit.");
    }
    const response = await fetch("/api/agent/undo", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id: step.id, workspace: step.workspace }),
    });
    if (!response.ok) {
      const data = await response.json().catch(() => null);
      throw new Error(data?.error || "Could not undo this edit.");
    }
    setThreads(previous => previous.map(thread => {
      if (!thread.messages.some(m => m.agentSteps?.some(s => s.id === step.id))) return thread;
      return {
        ...thread,
        updatedAt: Date.now(),
        messages: thread.messages.map(m => !m.agentSteps ? m : {
          ...m,
          agentSteps: m.agentSteps.map(s => s.id === step.id
            ? { ...s, canUndo: false, status: "undone" as const, summary: "Restored", output: "Edit undone by user." }
            : s),
        }),
      };
    }));
    setProjectVersion(v => v + 1);
    showToast("Restored " + step.target);
  };

  const restoreCheckpoint = async (checkpointId: string) => {
    if (!activeWorkspace?.path) throw new Error("Open the project folder first.");
    const response = await fetch("/api/project/git", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Crypton-Project": "1" },
      body: JSON.stringify({
        root: activeWorkspace.path,
        action: "checkpoint_restore",
        value: checkpointId,
      }),
    });
    if (!response.ok) {
      const data = await response.json().catch(() => null);
      throw new Error(data?.error || "Could not restore checkpoint.");
    }
    setProjectVersion((v) => v + 1);
    showToast("Workspace restored to checkpoint");
  };

  const selectMentionFile = async (path: string) => {
    setInput((prev) => prev.replace(/@[^\s@]*$/, `@${path} `));
    setMentionIdx(0);
    textareaRef.current?.focus();
    if (!activeWorkspace?.path) return;
    try {
      const res = await fetch("/api/project/file", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Crypton-Project": "1" },
        body: JSON.stringify({ root: activeWorkspace.path, path }),
      });
      if (!res.ok) return;
      const data = (await res.json()) as { content?: string };
      if (typeof data.content === "string") {
        attachProjectText(path, data.content);
      }
    } catch {
      /* ignore */
    }
  };

  const applyEffort = (level: EffortLevel) => {
    const prof = EFFORT_PROFILES[level];
    const mappedThinking: ThinkingLevel = level === "fast" ? "low" : level === "deep" ? "high" : "medium";
    setSettings((prev) => ({
      ...prev,
      effort: level,
      thinkingLevel: mappedThinking,
      numCtx: prof.numCtx,
      temperature: prof.temperature,
    }));
    showToast(`Effort: ${prof.label} (${prof.numCtx / 1024}K ctx)`);
  };

  const applyThinkingLevel = (level: ThinkingLevel) => {
    const effort: EffortLevel =
      level === "off" || level === "low" ? "fast" : level === "medium" ? "balanced" : "deep";
    const prof = EFFORT_PROFILES[effort];
    setSettings((prev) => ({
      ...prev,
      thinkingLevel: level,
      effort,
      numCtx: prof.numCtx,
      temperature: prof.temperature,
    }));
    showToast(`Thinking: ${level.charAt(0).toUpperCase() + level.slice(1)}`);
  };

  const handleProviderChange = (nextProvider: ProviderKind, nextModel?: string) => {
    const next: Settings = {
      ...settings,
      provider: nextProvider,
      autoModel: nextProvider === "native" ? settings.autoModel : false,
      ...(nextModel ? { selectedModel: nextModel } : {}),
    };
    setSettings(next);
    void fetchModels(next);
  };

  // Global shortcuts: Ctrl+K, Ctrl+B, Ctrl+`, Ctrl+Shift+G, Ctrl+1..8
  useEffect(() => {
    const onGlobalKey = (e: KeyboardEvent) => {
      if (document.querySelector("dialog[open]")) return;
      if (e.key === "Escape" && window.innerWidth <= 760) setShowSidebar(false);
      if ((e.ctrlKey || e.metaKey) && e.key === ",") {
        e.preventDefault();
        setSettingsOpen(true);
        return;
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setCmdOpen((v) => !v);
        setCmdQuery("");
        setCmdIdx(0);
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "b") {
        e.preventDefault();
        setShowSidebar((v) => !v);
      } else if (e.shiftKey && e.key === "Tab" && !e.ctrlKey && !e.metaKey && !e.altKey) {
        e.preventDefault();
        setProjectMode((cur) => {
          const next = cur === "plan" ? "agent" : "plan";
          showToast(next === "plan" ? "Plan mode (read-only)" : "Build mode (agent edits)");
          return next;
        });
      } else if ((e.ctrlKey || e.metaKey) && e.key === "`") {
        e.preventDefault();
        setBottomTerminalOpen((v) => !v);
      } else if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === "g") {
        e.preventDefault();
        if (activeWorkspace) {
          if (panelOpen && panelTab === "Git") setPanelOpen(false);
          else openProject(activeWorkspace, "Git");
        } else {
          void pickLocalFolder();
        }
      } else if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key >= "1" && e.key <= "8") {
        const idx = Number(e.key) - 1;
        const target = models[idx];
        if (target) {
          e.preventDefault();
          setSettings((prev) => ({ ...prev, autoModel: false, selectedModel: target.name }));
          showToast(`Model: ${target.name.split("/").pop()?.split(":")[0] || target.name}`);
        }
      }
    };
    window.addEventListener("keydown", onGlobalKey);
    return () => window.removeEventListener("keydown", onGlobalKey);
  }, [models, activeWorkspace, panelOpen, panelTab]);

  // Remember selected model per conversation thread
  const lastThreadForModelRef = useRef<string | null>(null);
  useEffect(() => {
    if (!activeThreadId) return;
    const isThreadSwitch = lastThreadForModelRef.current !== activeThreadId;
    lastThreadForModelRef.current = activeThreadId;
    try {
      const map: Record<string, string> = JSON.parse(localStorage.getItem("crypton.threadModels") || "{}");
      if (isThreadSwitch) {
        const saved = map[activeThreadId];
        if (saved && saved !== settings.selectedModel && models.some((m) => m.name === saved)) {
          setSettings((prev) => ({ ...prev, selectedModel: saved }));
        }
      } else if (settings.selectedModel) {
        map[activeThreadId] = settings.selectedModel;
        localStorage.setItem("crypton.threadModels", JSON.stringify(map));
      }
    } catch {
      /* ignore */
    }
  }, [activeThreadId, settings.selectedModel, models]);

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
        setSettings((prev) => ({ ...prev, autoModel:false, selectedModel: m.name }));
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

  if (!hydrated) {
    return (
      <Loading label="Loading conversations" className="flex h-screen w-screen bg-black p-5 gap-6">
        <div className="hidden w-60 flex-col gap-3 md:flex">
          <Skeleton height={34} radius={10} />
          <Skeleton height={28} width="85%" />
          <Skeleton height={28} width="70%" />
          <Skeleton height={28} width="90%" />
        </div>
        <div className="mx-auto flex max-w-2xl flex-1 flex-col justify-center gap-4">
          <Skeleton height={32} width="55%" radius={8} className="mx-auto" />
          <Skeleton height={96} radius={20} />
        </div>
      </Loading>
    );
  }

  const qLower = searchQuery.trim().toLowerCase();
  const filteredThreads = threads
    .filter((t) => {
      if (!qLower) return true;
      if (t.title.toLowerCase().includes(qLower)) return true;
      return t.messages.some(
        (m) => Boolean(m.content && m.content.toLowerCase().includes(qLower)),
      );
    })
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

  return (
    <div
      className="studio flex h-full w-full overflow-hidden overscroll-none bg-black text-fg"
      style={
        {
          "--accent": accents[settings.accent],
          "--chat-size": fontSize === "compact" ? "13px" : fontSize === "large" ? "17px" : "14.5px",
          "--hue":
            ({ Ember: 0, Jade: 155, Iris: 252, Rose: 320, Ocean: 202 } as Record<string, number>)[
              settings.accent
            ] + "deg",
        } as React.CSSProperties
      }
    >
      {showSidebar && (
        <button className="nav-shade" aria-label="Dismiss sidebar" onClick={() => setShowSidebar(false)} />
      )}
      {showSidebar && (
        <aside className="studio-nav flex w-[248px] shrink-0 flex-col border-r border-white/[0.07] bg-black px-3 py-3">
          {/* Top bar: brand on left + icons on right */}
          <div className="mb-3 flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 px-1.5">
              <img
                src="/logo.png"
                alt="crypton"
                className="size-5 shrink-0 object-contain mix-blend-screen"
              />
              <span className="font-mono text-sm font-semibold tracking-tight text-white">Crypton</span>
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
                    filterOpen ||
                      archivedOnly ||
                      unreadOnly ||
                      sidebarGroupBy !== "date" ||
                      sidebarSortBy !== "updated"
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
                      <GlassSwitch checked={archivedOnly} onChange={setArchivedOnly} label="Archived Only" />
                      <GlassSwitch checked={unreadOnly} onChange={setUnreadOnly} label="Unread Only" />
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

          <div className="nav-actions">
            <button
              onClick={() => {
                createNewThread();
                if (innerWidth <= 760) setShowSidebar(false);
              }}
            >
              <PlusIcon />
              New chat
            </button>
            <button
              onClick={() => {
                setCmdQuery("");
                setCmdIdx(0);
                setCmdOpen(true);
                if (innerWidth <= 760) setShowSidebar(false);
              }}
            >
              <MagnifyingGlassIcon />
              Commands<kbd>Ctrl K</kbd>
            </button>
            <button
              onClick={() => {
                if (innerWidth <= 760) setShowSidebar(false);
                if (activeWorkspace) openProject(activeWorkspace);
                else pickLocalFolder();
              }}
            >
              <FolderOpenIcon />
              {activeWorkspace?.name || "Open project"}
            </button>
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
          <div className="thread-list flex-1 space-y-5 overflow-y-auto pr-0.5">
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
                        if (innerWidth <= 760) setShowSidebar(false);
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
                <p className="px-2 text-xs text-fg-muted/60">
                  {threads.length ? "No chats match" : "Your chats will appear here."}
                </p>
              </div>
            ) : (
              groupedRegular.map((grp) => (
                <div key={grp.label}>
                  <p className="px-2 pb-1.5 text-[11px] font-medium text-fg-muted">{grp.label}</p>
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
                          if (innerWidth <= 760) setShowSidebar(false);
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
                          if (innerWidth <= 760) setShowSidebar(false);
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

          {/* Minimal 4-icon sidebar utility dock */}
          <div className="mt-2 flex items-center justify-between border-t border-white/[0.06] pt-2.5 px-1">
            <Tooltip label="Settings" shortcut="Ctrl+," side="top" align="start">
              <button
                type="button"
                aria-label="Settings"
                onClick={() => {
                  setSettingsOpen(true);
                  if (innerWidth <= 760) setShowSidebar(false);
                }}
                className="flex size-[34px] items-center justify-center rounded-lg text-zinc-400 hover:bg-white/[0.08] hover:text-white cursor-pointer"
              >
                <GearSixIcon className="size-[17px]" />
              </button>
            </Tooltip>

            <Tooltip label="Pull requests" shortcut="Ctrl+Shift+G" side="top">
              <button
                type="button"
                aria-label="Pull requests"
                onClick={() => {
                  if (activeWorkspace) {
                    if (panelOpen && panelTab === "Git") setPanelOpen(false);
                    else openProject(activeWorkspace, "Git");
                  } else {
                    void pickLocalFolder();
                  }
                  if (innerWidth <= 760) setShowSidebar(false);
                }}
                className={cn(
                  "flex size-[34px] items-center justify-center rounded-lg cursor-pointer",
                  panelOpen && panelTab === "Git"
                    ? "bg-white/[0.1] text-white"
                    : "text-zinc-400 hover:bg-white/[0.08] hover:text-white",
                )}
              >
                <GitPullRequest size={17} strokeWidth={1.75} />
              </button>
            </Tooltip>

            <div ref={toolsMenuRef} className="relative">
              <Tooltip label="Tools & Feedback" side="top">
                <button
                  type="button"
                  aria-label="Tools and Feedback"
                  aria-expanded={toolsMenuOpen}
                  onClick={() => setToolsMenuOpen((v) => !v)}
                  className={cn(
                    "flex size-[34px] items-center justify-center rounded-lg cursor-pointer",
                    toolsMenuOpen
                      ? "bg-white/[0.1] text-white"
                      : "text-zinc-400 hover:bg-white/[0.08] hover:text-white",
                  )}
                >
                  <CircleDot size={17} strokeWidth={1.75} />
                </button>
              </Tooltip>

              {toolsMenuOpen && (
                <div className="absolute bottom-full left-1/2 z-50 mb-2 w-48 -translate-x-1/2 rounded-xl border border-white/[0.1] bg-[#121216] p-1 shadow-[0_20px_50px_-10px_rgba(0,0,0,0.95)]">
                  <button
                    type="button"
                    onClick={() => {
                      setToolsMenuOpen(false);
                      setFeedbackOpen(true);
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                  >
                    <MessageSquare size={14} className="text-zinc-400" />
                    Send Feedback
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setToolsMenuOpen(false);
                      setInput("/");
                      textareaRef.current?.focus();
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                  >
                    <FileText size={14} className="text-zinc-400" />
                    Saved Prompts (/)
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setToolsMenuOpen(false);
                      if (activeWorkspace) openProject(activeWorkspace, "Team");
                      else void pickLocalFolder();
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                  >
                    <CpuIcon className="size-3.5 text-zinc-400" />
                    Specialists
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setToolsMenuOpen(false);
                      if (activeWorkspace) openProject(activeWorkspace, "MCP");
                      else void pickLocalFolder();
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                  >
                    <GlobeIcon className="size-3.5 text-zinc-400" />
                    MCP Tools
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setToolsMenuOpen(false);
                      setSetupOpen(true);
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                  >
                    <DownloadSimpleIcon className="size-3.5 text-zinc-400" />
                    Local Setup
                  </button>
                </div>
              )}
            </div>

            <Tooltip label="Telemetry" side="top" align="end">
              <button
                type="button"
                aria-label="System and Telemetry"
                onClick={() => {
                  setTelemetryOpen(true);
                  if (innerWidth <= 760) setShowSidebar(false);
                }}
                className={cn(
                  "flex size-[34px] items-center justify-center rounded-lg cursor-pointer",
                  telemetryOpen
                    ? "bg-white/[0.1] text-white"
                    : "text-zinc-400 hover:bg-white/[0.08] hover:text-white",
                )}
              >
                <BarChart2 size={17} strokeWidth={1.75} />
              </button>
            </Tooltip>
          </div>
        </aside>
      )}

      {/* Main Canvas — clean dark obsidian background */}
      <main
        className={cn(
          "studio-canvas relative flex min-w-0 flex-1 flex-col overflow-hidden bg-black",
          fontSize === "compact" ? "text-[13px]" : fontSize === "large" ? "text-[16px]" : "",
        )}
      >
        {wallpaper && (
          <div className="pointer-events-none absolute inset-0 z-0 overflow-hidden" aria-hidden="true">
            <div
              className="absolute inset-0 bg-cover bg-center transition-opacity duration-300"
              style={{
                backgroundImage: `url(${wallpaper})`,
                opacity: wallpaperOpacity / 100,
                filter: wallpaperBlur > 0 ? `blur(${wallpaperBlur}px)` : undefined,
                transform: wallpaperBlur > 0 ? "scale(1.04)" : undefined,
              }}
            />
            <div className="absolute inset-0 bg-gradient-to-r from-black/70 via-black/40 to-black/20" />
            <div className="absolute inset-0 bg-gradient-to-t from-black/80 via-transparent to-black/50" />
          </div>
        )}

        {/* Minimal floating top controls with smooth top fade */}
        <div className="studio-top pointer-events-none absolute inset-x-0 top-0 z-20 flex h-14 items-center justify-between bg-gradient-to-b from-black via-black/85 to-transparent px-5">
          <div className="pointer-events-auto flex items-center gap-2">
            {showSidebar && !activeWorkspace ? (
              <div className="studio-title">
                <MessageSquare size={15} />
                <span>{activeThread?.title || "New chat"}</span>
              </div>
            ) : (
              <button
                type="button"
                className="interactive flex h-8 items-center gap-1.5 rounded-lg border border-white/10 bg-white/[0.04] px-2.5 text-xs text-zinc-200 hover:bg-white/10"
                onClick={() =>
                  activeWorkspace
                    ? panelOpen
                      ? setPanelOpen(false)
                      : openProject(activeWorkspace)
                    : pickLocalFolder()
                }
                aria-expanded={panelOpen}
                title={activeWorkspace?.path || "Choose project folder"}
              >
                <FolderOpenIcon className="size-4" />
                {activeWorkspace ? "Project" : "Open project"}
                {!!options.specialists.length && (
                  <span className="text-red-300">· {options.specialists.length} agents</span>
                )}
              </button>
            )}
            {activeWorkspace && gitSummary && (
              <button
                type="button"
                onClick={() => openProject(activeWorkspace, "Git")}
                title="Open Git & Diffs"
                className="inline-flex h-7 items-center gap-1 rounded-md px-2 font-mono text-[11px] text-zinc-400 hover:bg-white/[0.06] hover:text-zinc-100 cursor-pointer"
              >
                <GitBranch size={12} />
                <span className="max-w-[120px] truncate">{gitSummary.branch}</span>
                {gitSummary.changes > 0 && (
                  <span className="text-red-400">· {gitSummary.changes}</span>
                )}
              </button>
            )}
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
          </div>

          <div className="pointer-events-auto flex items-center gap-2">
            {activeThread && activeThread.messages.length > 0 && (
              <>
                {chatSearchOpen ? (
                  <div className="flex items-center gap-1.5 rounded-full border border-white/[0.12] bg-black/80 px-2.5 py-1 backdrop-blur-md">
                    <MagnifyingGlassIcon className="size-3.5 text-fg-muted" />
                    <input
                      type="text"
                      autoFocus
                      value={chatSearchQuery}
                      onChange={(e) => setChatSearchQuery(e.target.value)}
                      onPaste={(e) => {
                        const files = e.clipboardData?.files;
                        if (files && files.length > 0) {
                          e.preventDefault();
                          handleFileSelect({
                            target: { files, value: "" },
                          } as unknown as React.ChangeEvent<HTMLInputElement>);
                        }
                      }}
                      onKeyDown={(e) => {
                        if (e.key === "Escape") {
                          setChatSearchOpen(false);
                          setChatSearchQuery("");
                        }
                      }}
                      placeholder="Find in chat..."
                      className="w-32 bg-transparent text-xs text-white outline-none placeholder:text-fg-muted"
                    />
                    {chatSearchQuery && (
                      <span className="font-mono text-[10px] text-red-400">
                        {
                          activeThread.messages.filter((m) =>
                            (m.content || "").toLowerCase().includes(chatSearchQuery.toLowerCase()),
                          ).length
                        }
                      </span>
                    )}
                    <button
                      type="button"
                      onClick={() => {
                        setChatSearchOpen(false);
                        setChatSearchQuery("");
                      }}
                      className="text-fg-muted hover:text-white cursor-pointer"
                    >
                      <XIcon className="size-3" />
                    </button>
                  </div>
                ) : (
                  <button
                    type="button"
                    onClick={() => setChatSearchOpen(true)}
                    title="Find in this chat"
                    className="interactive flex size-8 items-center justify-center rounded-full border border-white/[0.08] bg-white/[0.03] text-fg-secondary hover:border-white/[0.18] hover:text-white cursor-pointer"
                  >
                    <MagnifyingGlassIcon className="size-3.5" />
                  </button>
                )}
                <ChatExportMenu onMarkdown={() => exportThreadMarkdown()} onPDF={() => exportThreadPDF(activeThread)} />
              </>
            )}

            {/* Top-right workspace layout toggles */}
            <div className="ml-1 flex items-center gap-0.5">
              <Tooltip label="Project files" side="bottom">
                <button
                  type="button"
                  aria-label="Toggle project files"
                  onClick={() => {
                    if (!activeWorkspace) return void pickLocalFolder();
                    if (panelOpen && panelTab === "Code") setPanelOpen(false);
                    else openProject(activeWorkspace, "Code");
                  }}
                  className={cn(
                    "flex size-8 items-center justify-center rounded-lg transition-colors cursor-pointer",
                    panelOpen && panelTab === "Code"
                      ? "bg-white/[0.1] text-white"
                      : "text-zinc-400 hover:bg-white/[0.06] hover:text-white",
                  )}
                >
                  <FileText size={16} strokeWidth={1.75} />
                </button>
              </Tooltip>
              <Tooltip label="Terminal" shortcut="Ctrl+`" side="bottom">
                <button
                  type="button"
                  aria-label="Toggle bottom terminal"
                  onClick={() => setBottomTerminalOpen((v) => !v)}
                  className={cn(
                    "flex size-8 items-center justify-center rounded-lg transition-colors cursor-pointer",
                    bottomTerminalOpen
                      ? "bg-white/[0.1] text-white"
                      : "text-zinc-400 hover:bg-white/[0.06] hover:text-white",
                  )}
                >
                  <PanelBottom size={16} strokeWidth={1.75} />
                </button>
              </Tooltip>
              <Tooltip label="Git & Diffs" shortcut="Ctrl+Shift+G" side="bottom" align="end">
                <button
                  type="button"
                  aria-label="Toggle Git and Diffs panel"
                  onClick={() => {
                    if (!activeWorkspace) return void pickLocalFolder();
                    if (panelOpen && panelTab === "Git") setPanelOpen(false);
                    else openProject(activeWorkspace, "Git");
                  }}
                  className={cn(
                    "flex size-8 items-center justify-center rounded-lg transition-colors cursor-pointer",
                    panelOpen && panelTab === "Git"
                      ? "bg-white/[0.1] text-white"
                      : "text-zinc-400 hover:bg-white/[0.06] hover:text-white",
                  )}
                >
                  <PanelRight size={16} strokeWidth={1.75} />
                </button>
              </Tooltip>
            </div>
            {!showSidebar && (
              <button className="mobile-new" onClick={() => createNewThread()}>
                <PlusIcon />
                New chat
              </button>
            )}
          </div>
        </div>

        {/* Main area: centered Gemini/Claude style when empty, split thread + bottom footer when chatting */}
        {(() => {
          const isEmpty = !activeThread || activeThread.messages.length === 0;
          const promptBar = (
            <div className="relative mx-auto w-full max-w-[740px]">
              {/* Animated crimson glow aura */}
              <div
                aria-hidden="true"
                className={cn(
                  "animate-drift pointer-events-none absolute inset-0 transition-opacity duration-300",
                  promptFocused || input.trim() ? "opacity-100" : "opacity-25",
                )}
              >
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
                  accept=".pdf,.txt,.md,.json,.js,.ts,.tsx,.jsx,.py,.sh,.ps1,.html,.css,.sql,.xml,.yaml,.yml,.log,.csv,.c,.cpp,.h,.java,.go,.rs,.php,.env,image/*"
                  className="hidden"
                />

                {queuedMessages.length > 0 && (
                  <div className="mb-2 flex flex-col gap-1 rounded-xl border border-white/[0.08] bg-white/[0.03] px-2.5 py-2">
                    <span className="text-[10px] font-medium uppercase tracking-wider text-fg-muted">
                      Queued ({queuedMessages.length}) · sends when current response finishes
                    </span>
                    {queuedMessages.map((q, qIdx) => (
                      <div key={qIdx} className="flex items-center justify-between gap-2 text-xs text-zinc-200">
                        <span className="min-w-0 flex-1 truncate">{q}</span>
                        <button
                          type="button"
                          onClick={() => {
                            setQueuedMessages((prev) => [q, ...prev.filter((_, i) => i !== qIdx)]);
                            abortRef.current?.abort();
                            showToast("Steering to queued message…");
                          }}
                          className="shrink-0 rounded px-1.5 py-0.5 text-[10.5px] font-medium text-red-300 hover:bg-red-500/15 hover:text-red-200 cursor-pointer"
                        >
                          Steer
                        </button>
                        <button
                          type="button"
                          onClick={() => setQueuedMessages((prev) => prev.filter((_, i) => i !== qIdx))}
                          aria-label="Remove queued message"
                          className="shrink-0 rounded p-0.5 text-fg-muted hover:bg-white/[0.08] hover:text-white cursor-pointer"
                        >
                          <XIcon className="size-3" />
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                {attachments.length > 0 && (
                  <div className="mb-2.5 flex flex-wrap gap-1.5">
                    {attachments.map((att) => (
                      <div
                        key={att.id}
                        className="inline-flex items-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.05] px-2.5 py-1 text-[11.5px] text-fg"
                      >
                        {att.kind === "image" && att.previewUrl ? (
                          <img src={att.previewUrl} alt={att.name} className="size-4 rounded object-cover" />
                        ) : (
                          <FileTextIcon className="size-3.5 text-red-400" />
                        )}
                        <span className="max-w-[150px] truncate">{att.name}</span>
                        <button
                          type="button"
                          onClick={() => setAttachments((prev) => prev.filter((item) => item.id !== att.id))}
                          aria-label={`Remove ${att.name}`}
                          className="ml-0.5 rounded p-0.5 text-fg-muted hover:bg-white/[0.08] hover:text-white cursor-pointer"
                        >
                          <XIcon className="size-3" />
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                {(() => {
                  const slashCommands = [
                    {
                      cmd: "/audit",
                      desc: "Security audit for vulnerabilities & fixes",
                      prompt:
                        "Perform a thorough security audit of the attached code or active project. List concrete vulnerabilities, severity, and exact fixes:\n",
                    },
                    {
                      cmd: "/review",
                      desc: "Code review for bugs & performance",
                      prompt:
                        "Review this code for bugs, edge cases, and performance bottlenecks, with concise fixes:\n",
                    },
                    {
                      cmd: "/fix",
                      desc: "Debug and fix an error",
                      prompt: "Diagnose and fix this issue step by step:\n",
                    },
                    {
                      cmd: "/explain",
                      desc: "Explain a file or concept clearly",
                      prompt: "Explain clearly and concisely how this works:\n",
                    },
                    {
                      cmd: "/summary",
                      desc: "Summarize a PDF, document or repo",
                      prompt: "Summarize the key points and structure of the attached document or project:\n",
                    },
                    ...savedPrompts,
                  ];
                  const isSlash = input.startsWith("/") && !input.includes(" ");
                  const matches = isSlash
                    ? slashCommands.filter((s) => s.cmd.startsWith(input.toLowerCase()))
                    : [];
                  if (matches.length === 0) return null;
                  return (
                    <div className="absolute bottom-full left-0 z-40 mb-2 w-80 overflow-hidden rounded-2xl border border-white/[0.1] bg-[#141418] p-1.5 shadow-2xl shadow-black/90">
                      <div className="px-2.5 py-1 text-[10px] font-medium uppercase tracking-wider text-fg-muted">
                        Quick commands
                      </div>
                      {matches.map((s) => (
                        <button
                          key={s.cmd}
                          type="button"
                          onMouseDown={(e) => {
                            e.preventDefault();
                            setInput(s.prompt);
                            textareaRef.current?.focus();
                          }}
                          className="flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-1.5 text-left text-xs hover:bg-white/[0.06] cursor-pointer"
                        >
                          <span className="font-mono font-medium text-red-400">{s.cmd}</span>
                          <span className="truncate text-[11px] text-fg-muted">{s.desc}</span>
                        </button>
                      ))}
                    </div>
                  );
                })()}

                {(() => {
                  if (!activeWorkspace || workspaceFiles.length === 0) return null;
                  const match = input.match(/(?:^|\s)@([^\s@]*)$/);
                  if (!match) return null;
                  const q = match[1].toLowerCase();
                  const hits = workspaceFiles
                    .filter((f) => !q || f.toLowerCase().includes(q))
                    .slice(0, 8);
                  if (hits.length === 0) return null;
                  const activeIdx = Math.min(mentionIdx, hits.length - 1);
                  return (
                    <div className="absolute bottom-full left-0 z-40 mb-2 w-96 max-w-full overflow-hidden rounded-xl border border-white/[0.1] bg-[#111115] p-1 shadow-2xl shadow-black/90">
                      <div className="px-2 py-1 text-[10px] font-medium uppercase tracking-wider text-zinc-500">
                        Attach file (@mention)
                      </div>
                      {hits.map((filePath, idx) => (
                        <button
                          key={filePath}
                          type="button"
                          onMouseEnter={() => setMentionIdx(idx)}
                          onMouseDown={(e) => {
                            e.preventDefault();
                            void selectMentionFile(filePath);
                          }}
                          className={cn(
                            "flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left font-mono text-[11.5px] cursor-pointer",
                            idx === activeIdx
                              ? "bg-white/[0.09] text-white"
                              : "text-zinc-300 hover:bg-white/[0.05]",
                          )}
                        >
                          <FileText size={12} className="shrink-0 text-zinc-500" />
                          <span className="truncate">{filePath}</span>
                        </button>
                      ))}
                    </div>
                  );
                })()}

                <textarea
                  ref={textareaRef}
                  rows={1}
                  value={input}
                  onFocus={() => setPromptFocused(true)}
                  onBlur={() => setPromptFocused(false)}
                  onChange={(e) => {
                    setInput(e.target.value);
                    setMentionIdx(0);
                    e.target.style.height = "auto";
                    e.target.style.height = `${Math.min(e.target.scrollHeight, 160)}px`;
                  }}
                  onPaste={(e) => {
                    const files = e.clipboardData?.files;
                    if (files && files.length > 0) {
                      e.preventDefault();
                      handleFileSelect({
                        target: { files, value: "" },
                      } as unknown as React.ChangeEvent<HTMLInputElement>);
                    }
                  }}
                  onKeyDown={(e) => {
                    const mentionMatch = activeWorkspace ? input.match(/(?:^|\s)@([^\s@]*)$/) : null;
                    if (mentionMatch) {
                      const q = mentionMatch[1].toLowerCase();
                      const hits = workspaceFiles
                        .filter((f) => !q || f.toLowerCase().includes(q))
                        .slice(0, 8);
                      if (hits.length > 0) {
                        if (e.key === "ArrowDown") {
                          e.preventDefault();
                          setMentionIdx((i) => (i + 1) % hits.length);
                          return;
                        }
                        if (e.key === "ArrowUp") {
                          e.preventDefault();
                          setMentionIdx((i) => (i - 1 + hits.length) % hits.length);
                          return;
                        }
                        if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
                          e.preventDefault();
                          void selectMentionFile(hits[Math.min(mentionIdx, hits.length - 1)]);
                          return;
                        }
                        if (e.key === "Escape") {
                          e.preventDefault();
                          setInput((prev) => prev.replace(/@[^\s@]*$/, ""));
                          return;
                        }
                      }
                    }
                    if (e.key === "Enter" && !e.shiftKey) {
                      e.preventDefault();
                      if (isStreaming) {
                        const text = input.trim();
                        if (text) {
                          setQueuedMessages((prev) => [...prev, text]);
                          setInput("");
                          if (textareaRef.current) textareaRef.current.style.height = "auto";
                          showToast("Queued — will send when ready");
                        }
                      } else {
                        sendMessage();
                      }
                    }
                  }}
                  placeholder={isStreaming ? "Type next message to queue…" : "Ask anything, or type / for shortcuts…"}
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
                              onPaste={(e) => {
                                const files = e.clipboardData?.files;
                                if (files && files.length > 0) {
                                  e.preventDefault();
                                  handleFileSelect({
                                    target: { files, value: "" },
                                  } as unknown as React.ChangeEvent<HTMLInputElement>);
                                }
                              }}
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

                        <button
                          type="button"
                          onClick={() => {
                            setCompareMode((v) => !v);
                            setPlusMenuOpen(false);
                          }}
                          className="flex w-full items-center justify-between gap-2.5 rounded-xl px-2.5 py-2 text-left text-[12.5px] font-medium text-zinc-100 hover:bg-white/[0.07] cursor-pointer"
                        >
                          <span className="flex items-center gap-2.5">
                            <ColumnsIcon
                              className={cn("size-4", compareMode ? "text-red-400" : "text-fg-muted")}
                            />
                            Arena (Compare 2 models)
                          </span>
                          {compareMode && <CheckIcon className="size-3.5 text-red-400" />}
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            setWebSearch((v) => !v);
                            setPlusMenuOpen(false);
                          }}
                          className="flex w-full items-center justify-between gap-2.5 rounded-xl px-2.5 py-2 text-left text-[12.5px] font-medium text-zinc-100 hover:bg-white/[0.07] cursor-pointer"
                        >
                          <span className="flex items-center gap-2.5">
                            <GlobeIcon
                              className={cn("size-4", webSearch ? "text-red-400" : "text-fg-muted")}
                            />
                            Web search
                          </span>
                          {webSearch && <CheckIcon className="size-3.5 text-red-400" />}
                        </button>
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
                                      openProject(w);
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
                    onAutomatic={
                      settings.provider === "native" && !compareMode
                        ? () => setSettings((prev) => ({ ...prev, autoModel: true }))
                        : undefined
                    }
                    selectedModel={
                      settings.provider === "native" && settings.autoModel && !compareMode
                        ? "@auto"
                        : settings.selectedModel
                    }
                    ollamaOnline={ollamaOnline}
                    provider={settings.provider}
                    onProviderChange={handleProviderChange}
                    cliProviders={cliProviders}
                    onRefreshCLI={() => void fetchCLIProviders().then((list) => void fetchModels(settings, list ?? undefined))}
                    detectedRamGb={hardware?.totalRamGb}
                    detectedVramGb={hardware?.vramGb}
                    detectedGpu={
                      hardware?.gpuName
                        ? `${hardware.gpuName.replace(/^NVIDIA GeForce /i, "").replace(/^AMD Radeon(\(TM\))? /i, "")}${hardware.vramGb ? ` ${hardware.vramGb}G` : ""}`
                        : undefined
                    }
                    effort={settings.effort}
                    onEffortChange={applyEffort}
                    thinkingLevel={settings.thinkingLevel}
                    onThinkingLevelChange={applyThinkingLevel}
                    approvalMode={approvalMode}
                    onApprovalModeChange={setApprovalMode}
                    onOpenSettings={() => setSettingsOpen(true)}
                    openFrontierToken={openFrontierToken}
                    onSelect={(name) =>
                      setSettings((prev) => ({ ...prev, autoModel: false, selectedModel: name }))
                    }
                    onRefresh={() => void fetchModels()}
                  />

                  <button
                    type="button"
                    onClick={() => {
                      const next = projectMode === "plan" ? "agent" : "plan";
                      setProjectMode(next);
                      showToast(next === "plan" ? "Plan mode (read-only)" : "Build mode (agent edits)");
                    }}
                    title="Toggle Build / Plan mode (Shift+Tab)"
                    className={cn(
                      "interactive flex h-7 shrink-0 items-center rounded-full border px-2.5 text-[11px] font-medium transition-colors cursor-pointer",
                      projectMode === "plan"
                        ? "border-amber-400/40 bg-amber-500/10 text-amber-200 hover:bg-amber-500/20"
                        : "border-white/[0.08] bg-transparent text-zinc-400 hover:border-white/[0.16] hover:text-zinc-200",
                    )}
                  >
                    {projectMode === "plan" ? "Plan" : "Build"}
                  </button>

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

                  <div className="min-w-2 flex-1" />

                  {/* Compact Local Permissions circular icon button */}
                  <div className="relative">
                    <button
                      type="button"
                      onClick={() => setApprovalMenuOpen((v) => !v)}
                      aria-label="Local Permissions"
                      title={
                        approvalMode === "full"
                          ? "Local Permissions: Turbo (unrestricted)"
                          : approvalMode === "auto_edits"
                            ? "Local Permissions: Auto"
                            : "Local Permissions: Request Review"
                      }
                      className={cn(
                        "interactive flex size-8 items-center justify-center bg-transparent transition-colors cursor-pointer",
                        approvalMode === "full"
                          ? "text-red-400 hover:text-red-300"
                          : approvalMenuOpen
                            ? "text-white"
                            : "text-fg-muted hover:text-white",
                      )}
                    >
                      {approvalMode === "full" ? (
                        <ShieldAlert className="size-4" strokeWidth={1.75} />
                      ) : approvalMode === "auto_edits" ? (
                        <Shield className="size-4" strokeWidth={1.75} />
                      ) : (
                        <Lock className="size-4" strokeWidth={1.75} />
                      )}
                    </button>

                    {approvalMenuOpen && (
                      <div className="absolute bottom-full right-0 z-50 mb-2 w-80 overflow-hidden rounded-2xl border border-white/[0.1] bg-[#16161b] p-2 shadow-2xl shadow-black/95">
                        <div className="px-2.5 py-1.5 text-[11px] font-medium text-fg-muted">
                          Local Permissions
                        </div>
                        {(
                          [
                            {
                              id: "ask",
                              Icon: Lock,
                              title: "Request Review",
                              desc: "Ask before editing files or running sensitive commands.",
                              danger: false,
                            },
                            {
                              id: "auto_edits",
                              Icon: Shield,
                              title: "Auto",
                              desc: "Auto-approve safe file edits; ask before shell commands.",
                              danger: false,
                            },
                            {
                              id: "full",
                              Icon: ShieldAlert,
                              title: "Turbo",
                              desc: "Run all edits and commands without restrictions.",
                              danger: true,
                            },
                          ] as const
                        ).map((opt) => {
                          const Icon = opt.Icon;
                          return (
                            <button
                              key={opt.id}
                              type="button"
                              onClick={() => {
                                setApprovalMode(opt.id);
                                setApprovalMenuOpen(false);
                              }}
                              className="flex w-full items-start gap-2.5 rounded-xl px-2.5 py-2 text-left transition-colors hover:bg-white/[0.06] cursor-pointer"
                            >
                              <Icon
                                className={cn(
                                  "mt-0.5 size-4 shrink-0",
                                  opt.danger ? "text-red-400" : "text-zinc-400",
                                )}
                                strokeWidth={1.75}
                              />
                              <div className="min-w-0 flex-1">
                                <div
                                  className={cn(
                                    "text-[12.5px] font-medium",
                                    opt.danger ? "text-red-400" : "text-white",
                                  )}
                                >
                                  {opt.title}
                                </div>
                                <div className="text-[11px] text-fg-muted">{opt.desc}</div>
                              </div>
                              {approvalMode === opt.id && (
                                <CheckIcon className="mt-1 size-3.5 shrink-0 text-white" />
                              )}
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>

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

                  {((activeThread && activeThread.messages.length > 0) || attachments.length > 0 || input.length > 0) &&
                    (() => {
                      const historyChars = (activeThread?.messages || []).reduce(
                        (acc, m) => acc + (m.apiContent || m.content || "").length + (m.reasoning || "").length,
                        0,
                      );
                      const draftChars =
                        input.length + attachments.reduce((acc, a) => acc + (a.content?.length || 0), 0);
                      const estTok = Math.max(0, Math.round((historyChars + draftChars) / 4));
                      return (
                        <ContextMeter
                          usedTokens={estTok}
                          limitTokens={settings.numCtx}
                          messageCount={activeThread?.messages.length || 0}
                          attachmentCount={attachments.length}
                          onCompact={() =>
                            void sendMessage(
                              "Summarize our conversation so far into a concise technical brief with all key decisions, file paths, and next steps.",
                            )
                          }
                        />
                      );
                    })()}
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
                      <NavigationArrowIcon className="size-4 rotate-[18deg] fill-current" weight="bold" />
                    </button>
                  )}
                </div>
              </div>
            </div>
          );

          if (isEmpty) {
            return (
              <Welcome
                prompt={promptBar}
                onPrompt={(value) => {
                  setInput(value);
                  textareaRef.current?.focus();
                }}
              />
            );
          }

          return (
            <>
              <Conversation key={activeThread.id} messages={activeThread.messages}>
                {(msg, idx) => {
                  const isLastAssistant =
                    msg.role === "assistant" && idx === activeThread.messages.length - 1;
                  const isGeneratingThis = isLastAssistant && msg.id === streamingId;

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
                            title="Edit & re-send from this message"
                            className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[10.5px] text-fg-muted hover:bg-white/[0.06] hover:text-white disabled:opacity-40 cursor-pointer"
                          >
                            <PencilSimpleIcon className="size-3" />
                            Edit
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
                          <button
                            type="button"
                            disabled={isStreaming}
                            onClick={() => deleteMessage(msg.id)}
                            title="Delete this message"
                            className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[10.5px] text-fg-muted hover:bg-red-500/15 hover:text-red-300 disabled:opacity-40 cursor-pointer"
                          >
                            <TrashIcon className="size-3" />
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
                                    onPreviewHtml={setPreviewHtml}
                                    onPreviewMermaid={setMermaidCode}
                                  />
                                </div>
                              )}

                              {(branch.stats?.ttft || branch.stats?.tokens) && (
                                <div className="mt-3 flex items-center gap-2 border-t border-white/[0.06] pt-2 font-mono text-[10.5px] text-fg-muted">
                                  {branch.stats.tokPerSec && <span>{branch.stats.tokPerSec} tok/s</span>}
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
                        {msg.reasoning && (
                          <TraceCollapsible defaultOpen={false}>
                            <TraceCollapsibleTrigger>
                              <TraceLine status={isGeneratingThis ? "running" : undefined}>
                                <TraceIcon>
                                  <CheckCircleIcon className="text-fg-muted" />
                                </TraceIcon>
                                <TraceTitle>{isGeneratingThis ? "Thinking…" : "Thought"}</TraceTitle>
                                {msg.thoughtTime && <TraceDescription>{msg.thoughtTime}</TraceDescription>}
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
                              <AgentActivity
                                steps={msg.agentSteps}
                                live={isGeneratingThis}
                                workspace={activeWorkspace?.path}
                                undo={!isStreaming && projectMode === "agent" ? undoEdit : undefined}
                                checkpointId={
                                  msg.checkpointWorkspace === activeWorkspace?.path
                                    ? msg.checkpointId
                                    : undefined
                                }
                                onRestoreCheckpoint={
                                  !isStreaming && activeWorkspace?.path
                                    ? restoreCheckpoint
                                    : undefined
                                }
                                onAutoApproveSession={(tool) => {
                                  if (tool === "run_command") setApprovalMode("full");
                                  else setApprovalMode("auto_edits");
                                  showToast(
                                    tool === "run_command"
                                      ? "Auto-approving all actions for session"
                                      : "Auto-approving file edits for session",
                                  );
                                }}
                              />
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
                                  Searched web · {msg.sources.length} source
                                  {msg.sources.length === 1 ? "" : "s"}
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
                                {msg.model?.split("/").pop() || "Local model"}
                                {msg.contextSize ? " · " + msg.contextSize / 1024 + "K context" : ""}
                              </TraceTitle>
                            </TraceLine>
                          </TraceCollapsibleTrigger>
                          <TraceCollapsibleContent>
                            {msg.sources && msg.sources.length > 0
                              ? `Grounded with ${msg.sources.length} live web source(s) via 127.0.0.1 proxy.`
                              : settings.provider === "native"
                                ? "Crypton Native · Local inference with llama.cpp"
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
                                  ? msg.agentSteps.some((step) => step.status === "pending_approval")
                                    ? "Waiting for your approval"
                                    : "Working on your request…"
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
                                  onPreviewHtml={setPreviewHtml}
                                  onPreviewMermaid={setMermaidCode}
                                />
                              </BubbleContent>
                            </Bubble>
                          ))}
                        </div>
                      )}

                      {isLastAssistant &&
                        !isStreaming &&
                        msg.planWorkspace &&
                        msg.planWorkspace === activeWorkspace?.path &&
                        msg.content &&
                        !msg.content.startsWith("Error:") &&
                        !msg.content.includes("*[Generation stopped]*") &&
                        !compareMode && (
                          <button
                            type="button"
                            disabled={Boolean(input.trim())}
                            onClick={() => {
                              setProjectMode("agent");
                              void sendMessage(
                                "Implement the plan above, then run the relevant checks and report the results.",
                              );
                            }}
                            className="mt-1 cursor-pointer self-start rounded-lg border border-white/15 bg-white/5 px-3 py-1.5 text-xs font-medium text-white hover:bg-white/10 disabled:opacity-40"
                          >
                            Approve &amp; Build →
                          </button>
                        )}

                      {/* Message actions */}
                      {!isGeneratingThis && msg.content && (
                        <div className="flex flex-wrap items-center gap-1 pt-0.5 text-fg-muted">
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
                            <ThumbsUpIcon
                              className="size-3.5"
                              weight={msg.rating === "up" ? "fill" : "regular"}
                            />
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
                            <ThumbsDownIcon
                              className="size-3.5"
                              weight={msg.rating === "down" ? "fill" : "regular"}
                            />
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
                          {models.length > 1 && !isStreaming && (
                            <select
                              aria-label="Try with another model"
                              value=""
                              onChange={(e) => {
                                const nextModel = e.target.value;
                                if (!nextModel) return;
                                const prevUser = activeThread.messages[idx - 1];
                                setSettings((prev) => ({
                                  ...prev,
                                  autoModel: false,
                                  selectedModel: nextModel,
                                }));
                                if (prevUser?.role === "user") {
                                  setTimeout(() => sendMessage(prevUser.content), 50);
                                }
                              }}
                              title="Re-run this prompt with another installed model"
                              className="rounded-md border border-white/[0.08] bg-white/[0.03] px-1.5 py-0.5 text-[11px] text-fg-secondary outline-none hover:border-white/[0.18] hover:text-white cursor-pointer"
                            >
                              <option value="" className="bg-[#141418] text-zinc-400">
                                Try model...
                              </option>
                              {models
                                .filter((m) => m.name !== settings.selectedModel)
                                .map((m) => (
                                  <option key={m.name} value={m.name} className="bg-[#141418] text-zinc-100">
                                    {m.name.split("/").pop()?.split(":")[0] || m.name}
                                  </option>
                                ))}
                            </select>
                          )}
                          {idx === activeThread.messages.length - 1 && !isStreaming && (
                            <button
                              type="button"
                              onClick={() =>
                                sendMessage("Continue exactly where you left off without repeating.")
                              }
                              title="Continue if the response was cut off"
                              className="interactive ml-0.5 rounded-md border border-white/[0.08] bg-white/[0.03] px-2 py-0.5 text-[11px] text-fg-secondary hover:border-white/[0.18] hover:bg-white/[0.07] hover:text-white cursor-pointer"
                            >
                              Continue
                            </button>
                          )}
                          {!isStreaming && (
                            <button
                              type="button"
                              onClick={() => deleteMessage(msg.id)}
                              title="Delete this message"
                              className="interactive rounded-md p-1.5 hover:bg-red-500/15 hover:text-red-300 cursor-pointer"
                            >
                              <TrashIcon className="size-3.5" />
                            </button>
                          )}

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
                }}
              </Conversation>

              <footer className="chat-footer relative z-20 shrink-0 px-5 pb-4 pt-2">
                <div
                  aria-hidden
                  className="pointer-events-none absolute inset-x-0 -top-8 h-8 bg-gradient-to-t from-black to-transparent"
                />
                {promptBar}
              </footer>
            </>
          );
        })()}
        {bottomTerminalOpen && (
          <BottomTerminal
            root={activeWorkspace?.path}
            workspaceName={activeWorkspace?.name}
            onPickFolder={() => void pickLocalFolder()}
            onClose={() => setBottomTerminalOpen(false)}
            onChanged={() => setProjectVersion((v) => v + 1)}
            onAttachOutput={(name, text) => {
              attachProjectText(name, text);
              showToast("Attached terminal output");
            }}
          />
        )}
      </main>

      {panelLoaded && activeWorkspace && (
        <Suspense fallback={<div className="p-4 text-xs text-zinc-400">Opening project…</div>}>
          <ProjectPanel
            key={activeWorkspace.path}
            root={activeWorkspace.path}
            name={activeWorkspace.name}
            open={panelOpen}
            close={() => setPanelOpen(false)}
            activeTab={panelTab}
            onTabChange={setPanelTab}
            onOpenWorkspace={(item) => {
              openProject(item, "Code");
              setWorkspaces((prev) => [item, ...prev.filter((w) => w.path !== item.path)].slice(0, 8));
              showToast(`Opened worktree: ${item.name}`);
            }}
            onPromptChat={(text) => {
              setInput(text);
              textareaRef.current?.focus();
            }}
            model={
              settings.provider === "native" && settings.autoModel
                ? { ...settings, selectedModel: "@auto" }
                : settings
            }
            version={projectVersion}
            options={options}
            configure={setProjectOptions}
            dirtyRef={projectDirty}
            attach={attachProjectText}
          />
        </Suspense>
      )}

      {settingsOpen && (
        <Preferences
          notice={toasts.at(-1)?.text}
          version={updateInfo?.currentVersion}
          onClose={() => {
            setSettingsOpen(false);
            if (settings.provider === "openai") void fetchModels(settings);
          }}
        >
          {{
            engine: (
              <>
                <div className="provider-block">
                  <span>Model provider</span>
                  <div className="provider-choices">
                    {BACKEND_PRESETS.map((preset) => {
                      const active =
                        settings.provider === preset.provider &&
                        (settings.provider !== "openai" || settings.baseUrl === preset.baseUrl);
                      return (
                        <button
                          key={preset.label}
                          aria-pressed={active}
                          onClick={() => {
                            const savedKey =
                              settings.baseUrl === preset.baseUrl
                                ? settings.apiKey
                                : getSavedApiKey(preset.baseUrl);
                            const next = {
                              ...settings,
                              provider: preset.provider,
                              baseUrl: preset.baseUrl,
                              apiKey: savedKey,
                            };
                            setSettings(next);
                            if (next.provider !== "openai" || savedKey || preset.baseUrl.includes("127.0.0.1")) {
                              void fetchModels(next);
                            }
                          }}
                        >
                          {preset.label}
                        </button>
                      );
                    })}
                  </div>
                  {settings.provider === "openai" && (
                    <div className="mt-2 space-y-2 rounded-xl border border-white/[0.07] bg-white/[0.02] p-3">
                      <label className="block space-y-1">
                        <span className="text-[11px] text-fg-muted">Base URL (/v1)</span>
                        <input
                          type="text"
                          value={settings.baseUrl}
                          onChange={(e) =>
                            setSettings((prev) => ({ ...prev, baseUrl: e.target.value, apiKey: "" }))
                          }
                          placeholder="https://openrouter.ai/api/v1"
                          className="w-full rounded-lg border border-white/[0.08] bg-black/40 px-2.5 py-1.5 font-mono text-xs text-fg outline-none focus:border-red-500/40"
                        />
                      </label>
                      <label className="block space-y-1">
                        <span className="text-[11px] text-fg-muted">
                          API key · Saved locally per provider
                        </span>
                        <div className="flex gap-2">
                          <input
                            type="password"
                            value={settings.apiKey}
                            onChange={(e) => {
                              const val = e.target.value;
                              saveApiKeyForUrl(settings.baseUrl, val);
                              setSettings((prev) => ({ ...prev, apiKey: val }));
                            }}
                            placeholder="sk-..."
                            className="min-w-0 flex-1 rounded-lg border border-white/[0.08] bg-black/40 px-2.5 py-1.5 font-mono text-xs text-fg outline-none focus:border-red-500/40"
                          />
                          <button
                            type="button"
                            onClick={() => {
                              void fetchModels(settings);
                              showToast("Fetching API models...");
                            }}
                            className="shrink-0 rounded-lg border border-white/[0.12] bg-white/[0.06] px-3 py-1.5 text-xs font-medium text-white hover:bg-white/[0.12] cursor-pointer"
                          >
                            Connect
                          </button>
                        </div>
                      </label>
                    </div>
                  )}
                </div>
                {/* CLI Subscriptions (Claude Code / Codex / Gemini CLI) */}
                <div className="space-y-2 text-xs">
                  <div className="flex items-center justify-between">
                    <span className="text-[12px] font-medium text-zinc-200">CLI Subscriptions</span>
                    <button
                      type="button"
                      onClick={() => {
                        void fetchCLIProviders().then((list) => {
                          if (list) showToast("CLI subscriptions scanned");
                        });
                      }}
                      className="text-[11px] text-zinc-400 hover:text-white cursor-pointer"
                    >
                      Re-scan
                    </button>
                  </div>
                  <div className="divide-y divide-white/[0.06]">
                    {cliProviders.map((cli) => (
                      <div key={cli.id} className="flex items-center justify-between gap-2 py-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span
                            className={cn(
                              "size-2 shrink-0 rounded-full",
                              cli.installed ? "bg-emerald-400" : "bg-zinc-600",
                            )}
                          />
                          <div className="min-w-0">
                            <div className="text-[12px] text-zinc-200">{cli.name}</div>
                            <div className="truncate font-mono text-[10.5px] text-zinc-500">
                              {cli.installed ? cli.path || cli.cli : cli.installCmd}
                            </div>
                          </div>
                        </div>
                        {cli.installed ? (
                          <button
                            type="button"
                            onClick={() => handleProviderChange(cli.id, cli.models[0]?.id)}
                            className="shrink-0 rounded-md border border-white/[0.1] px-2 py-0.5 text-[11px] text-emerald-300 hover:bg-white/[0.06] cursor-pointer"
                          >
                            Use
                          </button>
                        ) : (
                          <button
                            type="button"
                            onClick={() => {
                              void navigator.clipboard.writeText(cli.installCmd);
                              showToast(`Copied: ${cli.installCmd}`);
                            }}
                            className="shrink-0 rounded-md border border-white/[0.1] px-2 py-0.5 text-[11px] text-zinc-300 hover:bg-white/[0.06] hover:text-white cursor-pointer"
                          >
                            Copy cmd
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                </div>
                {lanInfo?.lanUrl && (
                  <div className="mt-3 space-y-1.5 rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="text-[11px] font-medium text-zinc-200">Phone / Local Wi-Fi Access</span>
                      <span
                        className={cn(
                          "rounded-full px-2 py-0.5 text-[10px]",
                          lanInfo.lanEnabled
                            ? "bg-emerald-500/15 text-emerald-300"
                            : "bg-white/[0.05] text-fg-muted",
                        )}
                      >
                        {lanInfo.lanEnabled ? "LAN Active" : "Loopback only"}
                      </span>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[11px] text-fg-muted">
                      <span className="truncate font-mono text-zinc-300">
                        {lanInfo.lanEnabled ? lanInfo.lanUrl : "crypton.exe --lan"}
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          void navigator.clipboard.writeText(
                            lanInfo.lanEnabled ? lanInfo.lanUrl! : "crypton.exe --lan",
                          );
                          showToast(lanInfo.lanEnabled ? "Wi-Fi URL copied" : "Launch command copied");
                        }}
                        className="shrink-0 rounded-md border border-white/[0.1] bg-white/[0.05] px-2 py-0.5 text-[10.5px] text-zinc-200 hover:bg-white/[0.1] hover:text-white cursor-pointer"
                      >
                        Copy
                      </button>
                    </div>
                  </div>
                )}
                {settings.provider === "native" && (
                  <>
                    <div className="auto-option">
                      <GlassSwitch
                        label="Automatic model selection"
                        checked={settings.autoModel}
                        onChange={(autoModel) => setSettings((prev) => ({ ...prev, autoModel }))}
                      />
                      <p>
                        Choose an installed model using available RAM and VRAM. Picking a model in chat
                        switches to manual selection.
                      </p>
                    </div>
                    <RuntimePanel />
                  </>
                )}
              </>
            ),
            generation: (
              <>
                <div>
                  <span>Agent effort</span>
                  <div className="provider-choices effort-choices">
                    {(["fast", "balanced", "deep"] as const).map((level) => (
                      <button
                        key={level}
                        aria-pressed={settings.effort === level}
                        onClick={() => applyEffort(level)}
                      >
                        {EFFORT_PROFILES[level].label}
                      </button>
                    ))}
                  </div>
                  <p>
                    Up to {EFFORT_PROFILES[settings.effort].maxSteps} steps per task. Changing effort resets
                    temperature and context.
                  </p>
                </div>{" "}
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
                    onChange={(val) => setSettings((prev) => ({ ...prev, temperature: val }))}
                  />
                </div>
                <div className="space-y-2 text-xs text-fg-secondary">
                  <div className="flex justify-between">
                    <span>Context window</span>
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
                    Larger windows remember more messages. The native engine can reduce this limit to fit
                    available memory.
                  </p>
                </div>
              </>
            ),
            appearance: (
              <>
                <div className="accent-picker">
                  <span>Accent color</span>
                  <div>
                    {Object.entries(accents).map(([name, value]) => (
                      <button
                        key={name}
                        title={name}
                        aria-label={name}
                        aria-pressed={settings.accent === name}
                        style={{ background: value }}
                        onClick={() => setSettings((prev) => ({ ...prev, accent: name }))}
                      >
                        {settings.accent === name && <CheckIcon weight="bold" />}
                      </button>
                    ))}
                  </div>
                </div>
                <div className="space-y-2.5 rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11px] font-medium text-zinc-200">Chat Text Size</span>
                    <div className="flex items-center gap-1 rounded-lg bg-black/50 p-0.5">
                      {(["compact", "normal", "large"] as const).map((sz) => (
                        <button
                          key={sz}
                          type="button"
                          aria-pressed={fontSize === sz}
                          onClick={() => setFontSize(sz)}
                          className={cn(
                            "rounded-md px-2 py-0.5 text-[11px] capitalize cursor-pointer",
                            fontSize === sz
                              ? "bg-red-600/30 text-red-200 ring-1 ring-red-500/40"
                              : "text-fg-muted hover:text-white",
                          )}
                        >
                          {sz}
                        </button>
                      ))}
                    </div>
                  </div>
                  <div className="flex items-center justify-between gap-2 border-t border-white/[0.06] pt-2.5">
                    <span className="text-[11px] font-medium text-zinc-200">
                      Chime when response finishes
                    </span>
                    <button
                      type="button"
                      onClick={() => setSoundOnDone((v) => !v)}
                      className={cn(
                        "rounded-full px-2.5 py-0.5 text-[11px] font-medium cursor-pointer",
                        soundOnDone
                          ? "bg-emerald-500/20 text-emerald-300 ring-1 ring-emerald-500/40"
                          : "bg-white/[0.06] text-fg-muted hover:text-white",
                      )}
                    >
                      {soundOnDone ? "On" : "Off"}
                    </button>
                  </div>
                </div>
                {/* Custom Chat Wallpaper */}
                <div className="space-y-2.5 rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11px] font-medium text-zinc-200">Chat Wallpaper</span>
                    <div className="flex items-center gap-1.5">
                      <label className="rounded-lg border border-white/[0.1] bg-white/[0.05] px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-white/[0.1] hover:text-white cursor-pointer">
                        {wallpaper ? "Change image" : "Choose image"}
                        <input
                          type="file"
                          accept="image/*"
                          className="hidden"
                          onChange={(e) => {
                            const file = e.target.files?.[0];
                            e.target.value = "";
                            if (!file) return;
                            const reader = new FileReader();
                            reader.onload = () => {
                              if (typeof reader.result === "string") {
                                setWallpaper(reader.result);
                                showToast("Wallpaper updated");
                              }
                            };
                            reader.readAsDataURL(file);
                          }}
                        />
                      </label>
                      {wallpaper && (
                        <button
                          type="button"
                          onClick={() => {
                            setWallpaper("");
                            showToast("Wallpaper removed");
                          }}
                          className="rounded-lg border border-red-500/30 bg-red-500/10 px-2 py-1 text-[11px] text-red-300 hover:bg-red-500/20 cursor-pointer"
                        >
                          Remove
                        </button>
                      )}
                    </div>
                  </div>
                  {wallpaper && (
                    <div className="space-y-2 border-t border-white/[0.06] pt-2">
                      <div className="flex items-center justify-between gap-3">
                        <span className="text-[11px] text-fg-muted">Visibility ({wallpaperOpacity}%)</span>
                        <input
                          type="range"
                          aria-label="Wallpaper visibility"
                          min={5}
                          max={75}
                          value={wallpaperOpacity}
                          onChange={(e) => setWallpaperOpacity(Number(e.target.value))}
                          className="w-36 accent-red-500 cursor-pointer"
                        />
                      </div>
                      <div className="flex items-center justify-between gap-3">
                        <span className="text-[11px] text-fg-muted">Blur ({wallpaperBlur}px)</span>
                        <input
                          type="range"
                          aria-label="Wallpaper blur"
                          min={0}
                          max={14}
                          value={wallpaperBlur}
                          onChange={(e) => setWallpaperBlur(Number(e.target.value))}
                          className="w-36 accent-red-500 cursor-pointer"
                        />
                      </div>
                    </div>
                  )}
                </div>
              </>
            ),
            prompts: (
              <>
                {" "}
                <label className="block space-y-2 text-xs text-fg-secondary">
                  <span>Custom System Prompt</span>
                  <textarea
                    rows={5}
                    value={settings.systemPrompt}
                    onChange={(e) => setSettings((prev) => ({ ...prev, systemPrompt: e.target.value }))}
                    placeholder="e.g. Always answer clearly and concisely."
                    className="w-full rounded-xl border border-white/[0.08] bg-white/[0.03] p-3 text-sm text-fg outline-none focus:border-white/[0.2]"
                  />
                </label>
                {/* Saved Custom Prompts (/) */}
                <div className="space-y-2 rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 text-xs">
                  <div className="flex items-center justify-between">
                    <span className="text-[11px] font-medium text-zinc-200">
                      Saved Prompts (type / in chat)
                    </span>
                    <span className="font-mono text-[10.5px] text-fg-muted">{savedPrompts.length}</span>
                  </div>
                  {savedPrompts.length > 0 && (
                    <div className="space-y-1">
                      {savedPrompts.map((p) => (
                        <div
                          key={p.cmd}
                          className="flex items-center justify-between gap-2 rounded-lg bg-black/40 px-2.5 py-1.5"
                        >
                          <div className="min-w-0 flex-1">
                            <span className="font-mono text-[11px] text-red-400">{p.cmd}</span>
                            <span className="ml-2 truncate text-[11px] text-fg-muted">{p.prompt}</span>
                          </div>
                          <button
                            type="button"
                            onClick={() => setSavedPrompts((prev) => prev.filter((x) => x.cmd !== p.cmd))}
                            className="rounded p-0.5 text-fg-muted hover:text-red-300 cursor-pointer"
                          >
                            <TrashIcon className="size-3.5" />
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                  <div className="flex gap-1.5">
                    <input
                      type="text"
                      value={newPromptCmd}
                      onChange={(e) => setNewPromptCmd(e.target.value)}
                      placeholder="/shortcut"
                      className="w-24 rounded-lg border border-white/[0.08] bg-black/50 px-2 py-1 font-mono text-[11.5px] text-white outline-none placeholder:text-fg-muted focus:border-red-500/40"
                    />
                    <input
                      type="text"
                      value={newPromptText}
                      onChange={(e) => setNewPromptText(e.target.value)}
                      placeholder="Instruction text..."
                      className="min-w-0 flex-1 rounded-lg border border-white/[0.08] bg-black/50 px-2 py-1 text-[11.5px] text-white outline-none placeholder:text-fg-muted focus:border-red-500/40"
                    />
                    <button
                      type="button"
                      onClick={() => {
                        const rawCmd = newPromptCmd.trim().toLowerCase().replace(/\s+/g, "");
                        const text = newPromptText.trim();
                        if (!rawCmd || !text) return;
                        const cmd = rawCmd.startsWith("/") ? rawCmd : `/${rawCmd}`;
                        setSavedPrompts((prev) => [
                          ...prev.filter((x) => x.cmd !== cmd),
                          { cmd, desc: text.slice(0, 48), prompt: `${text}\n` },
                        ]);
                        setNewPromptCmd("");
                        setNewPromptText("");
                      }}
                      className="rounded-lg bg-white/[0.08] px-2.5 py-1 text-[11.5px] font-medium text-white hover:bg-white/[0.14] cursor-pointer"
                    >
                      Save
                    </button>
                  </div>
                </div>
              </>
            ),
            storage: (
              <>
                {" "}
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
                {/* Backup & Restore Chats */}
                <div className="flex items-center justify-between gap-2 rounded-xl border border-white/[0.07] bg-white/[0.02] px-3.5 py-2.5 text-xs">
                  <span className="text-[11px] font-medium text-zinc-200">Chats & Prompts Backup</span>
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => {
                        const data = {
                          exportedAt: new Date().toISOString(),
                          threads,
                          savedPrompts,
                        };
                        const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
                        const url = URL.createObjectURL(blob);
                        const a = document.createElement("a");
                        a.href = url;
                        a.download = `crypton-backup-${new Date().toISOString().slice(0, 10)}.json`;
                        a.click();
                        setTimeout(() => URL.revokeObjectURL(url), 1000);
                        showToast("Backup downloaded");
                      }}
                      className="rounded-lg border border-white/[0.1] bg-white/[0.05] px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-white/[0.1] hover:text-white cursor-pointer"
                    >
                      Export backup
                    </button>
                    <label className="rounded-lg border border-white/[0.1] bg-white/[0.05] px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-white/[0.1] hover:text-white cursor-pointer">
                      Import backup
                      <input
                        type="file"
                        accept=".json,application/json"
                        className="hidden"
                        onChange={async (e) => {
                          const file = e.target.files?.[0];
                          e.target.value = "";
                          if (!file) return;
                          try {
                            const parsed = JSON.parse(await file.text());
                            if (Array.isArray(parsed.threads)) {
                              setThreads((prev) => mergeThreads(prev, parsed.threads));
                            }
                            if (Array.isArray(parsed.savedPrompts)) {
                              setSavedPrompts(parsed.savedPrompts);
                            }
                            showToast("Backup restored");
                          } catch {
                            showToast("Invalid backup file");
                          }
                        }}
                      />
                    </label>
                    {threads.some((t) => t.archived) && (
                      <button
                        type="button"
                        onClick={() => {
                          const count = threads.filter((t) => t.archived).length;
                          if (window.confirm(`Delete ${count} archived conversation(s) permanently?`)) {
                            setThreads((prev) => prev.filter((t) => !t.archived));
                            showToast(`Cleared ${count} archived chat(s)`);
                          }
                        }}
                        className="rounded-lg border border-red-500/30 bg-red-500/10 px-2.5 py-1 text-[11px] text-red-300 hover:bg-red-500/20 hover:text-white cursor-pointer"
                      >
                        Clear archived
                      </button>
                    )}
                  </div>
                </div>
              </>
            ),
            about: (
              <>
                {" "}
                {/* Version & Update Check */}
                <div className="flex items-center justify-between rounded-xl border border-white/[0.07] bg-white/[0.02] px-3.5 py-2.5 text-xs">
                  <span className="text-fg-secondary">
                    Crypton <span className="font-mono text-white">{updateInfo?.currentVersion || "—"}</span>
                  </span>
                  {updateInfo?.updateAvailable && updateInfo.releaseUrl ? (
                    <a
                      href={updateInfo.releaseUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="rounded-lg bg-red-600/25 px-2.5 py-1 text-[11px] font-medium text-red-200 ring-1 ring-red-500/40 hover:bg-red-600/35"
                    >
                      New version {updateInfo.latestVersion} →
                    </a>
                  ) : (
                    <span className="text-[11px] text-zinc-400">
                      {updateInfo?.latestVersion ? "Up to date" : "Update check unavailable"}
                    </span>
                  )}
                </div>
                <div className="space-y-1.5 rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 text-xs">
                  <div className="text-[11px] font-medium text-zinc-200">Keyboard Shortcuts</div>
                  <div className="grid grid-cols-2 gap-x-4 gap-y-3 text-[11px] text-fg-muted">
                    <div className="flex justify-between">
                      <span>Settings</span>
                      <kbd>Ctrl + ,</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Close settings</span>
                      <kbd>Esc</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Command palette</span>
                      <kbd className="font-mono text-zinc-300">Ctrl + K</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Toggle sidebar</span>
                      <kbd className="font-mono text-zinc-300">Ctrl + B</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Slash prompts</span>
                      <kbd className="font-mono text-zinc-300">/</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>New line</span>
                      <kbd className="font-mono text-zinc-300">Shift + Enter</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Switch model</span>
                      <kbd className="font-mono text-zinc-300">Ctrl + 1–8</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Bottom terminal</span>
                      <kbd className="font-mono text-zinc-300">Ctrl + `</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Git &amp; Diffs</span>
                      <kbd className="font-mono text-zinc-300">Ctrl + Shift + G</kbd>
                    </div>
                    <div className="flex justify-between">
                      <span>Build / Plan mode</span>
                      <kbd className="font-mono text-zinc-300">Shift + Tab</kbd>
                    </div>
                  </div>
                </div>
              </>
            ),
          }}
        </Preferences>
      )}

      {/* Setup & Recommended Uncensored Models Modal */}
      {setupOpen && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-black/80 p-4 backdrop-blur-sm">
          <div className="w-full max-w-xl overflow-hidden rounded-2xl border border-white/[0.1] bg-[#121216] shadow-2xl">
            <div className="flex items-center justify-between border-b border-white/[0.07] px-5 py-3.5">
              <div>
                <h2 className="text-sm font-semibold text-white">Local Setup & Uncensored Models</h2>
                <p className="text-[11px] text-fg-muted">Runs 100% locally via Ollama on 127.0.0.1:11434</p>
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
                    <div key={m.cmd} className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3">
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
      {mermaidCode !== null && <MermaidPreview code={mermaidCode} onClose={() => setMermaidCode(null)} />}

      {/* Right-click conversation context menu */}
      {contextMenu &&
        (() => {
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
              <button
                type="button"
                onClick={() => {
                  togglePin(target.id);
                  setContextMenu(null);
                }}
                className={itemCls}
              >
                <PushPinSimpleIcon
                  className="size-3.5 text-fg-muted"
                  weight={target.pinned ? "fill" : "regular"}
                />
                {target.pinned ? "Unpin" : "Pin"}
              </button>
              <button type="button" onClick={() => startRename(target)} className={itemCls}>
                <PencilSimpleIcon className="size-3.5 text-fg-muted" />
                Rename
              </button>
              <button
                type="button"
                onClick={() => {
                  toggleUnread(target.id);
                  setContextMenu(null);
                }}
                className={itemCls}
              >
                <EnvelopeSimpleIcon className="size-3.5 text-fg-muted" />
                {target.unread ? "Mark read" : "Mark unread"}
              </button>
              <div className="my-1 border-t border-white/[0.06]" />
              <button
                type="button"
                onClick={() => {
                  forkThread(target.id);
                  setContextMenu(null);
                }}
                className={itemCls}
              >
                <GitForkIcon className="size-3.5 text-fg-muted" />
                Duplicate chat
              </button>
              <button
                type="button"
                disabled={target.messages.length === 0}
                onClick={() => {
                  exportThreadMarkdown(target);
                  setContextMenu(null);
                }}
                className={cn(itemCls, "disabled:opacity-40")}
              >
                <DownloadSimpleIcon className="size-3.5 text-fg-muted" />
                Export .md
              </button>
              <button
                type="button"
                onClick={() => {
                  toggleArchive(target.id);
                  setContextMenu(null);
                }}
                className={itemCls}
              >
                <ArchiveIcon className="size-3.5 text-fg-muted" />
                {target.archived ? "Unarchive" : "Archive"}
              </button>
              <div className="my-1 border-t border-white/[0.06]" />
              <button
                type="button"
                onClick={() => {
                  deleteThread(target.id);
                  setContextMenu(null);
                }}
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
                      idx === cmdIdx ? "bg-red-600/20 text-white" : "text-zinc-300 hover:bg-white/[0.05]",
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
      <TelemetryDrawer
        open={telemetryOpen}
        onClose={() => setTelemetryOpen(false)}
        provider={settings.provider}
        selectedModel={settings.selectedModel}
        thinkingLevel={settings.thinkingLevel}
        messages={activeThread?.messages || []}
        usedTokens={Math.round(
          ((activeThread?.messages || []).reduce(
            (acc, m) => acc + (m.apiContent || m.content || "").length + (m.reasoning || "").length,
            0,
          ) +
            input.length +
            attachments.reduce((acc, a) => acc + (a.content?.length || 0), 0)) /
            4,
        )}
        numCtx={settings.numCtx}
        cliProviders={cliProviders}
        onRefreshCLI={() => void fetchCLIProviders()}
        onOpenBenchmarks={() => setOpenFrontierToken((v) => v + 1)}
      />
      {/* Floating Feedback Tab */}
      <FeedbackWidget
        className="feedback-rail"
        intro={false}
        requestedOpen={feedbackOpen}
        onOpenChange={setFeedbackOpen}
        side={panelOpen ? "left" : "right"}
        theme="dark"
        accent={accents[settings.accent]}
        askEmail={false}
        footerNote="Opens GitHub Issue."
        onSubmit={async (payload) => {
          const labelMap = { bug: "bug", idea: "enhancement", other: "feedback" } as const;
          const prefix = payload.kind === "bug" ? "[Bug]" : payload.kind === "idea" ? "[Idea]" : "[Feedback]";
          const firstLine = payload.message.split("\n")[0].slice(0, 72);
          const issueTitle = `${prefix} ${firstLine}`;
          const issueBody = [
            payload.message,
            "",
            "---",
            `- **Category:** ${payload.kind}`,
            `- **Viewport:** ${payload.viewport}`,
            `- **Sent:** ${payload.sentAt}`,
          ].join("\n");
          const url = `https://github.com/maurozelenka/crypton/issues/new?title=${encodeURIComponent(issueTitle)}&body=${encodeURIComponent(issueBody)}&labels=${encodeURIComponent(labelMap[payload.kind])}`;
          window.open(url, "_blank", "noopener,noreferrer");
        }}
      />
    </div>
  );
}
