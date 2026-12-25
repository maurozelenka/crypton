import "@fontsource-variable/geist";
import { Preferences, type SettingsPageId } from "@/components/Preferences";
import { buildSettingsPages } from "@/components/SettingsPages";
import { ConnectProviderModal } from "@/components/ConnectProviderModal";
import { cyberGuide } from "@/project/cyber";
import { useScopedDraft } from "@/project/useScopedDraft";
import { Welcome, accents } from "@/components/Welcome";
import {
  BUILTIN_CYBER_DOMAINS,
  isStudioProfile,
  mergeServerDomains,
  resolveDomainAndSpec,
  type CyberDomain,
  type StudioProfile,
} from "@/components/cyberRoles";
import WebPreviewPane, { type WebPreviewTarget } from "@/project/WebPreviewPane";
import SwarmPanel, { type SwarmRun } from "@/project/SwarmPanel";
import OrchestratorSelector, { type ExecutionMode, type OrchestratorConfig } from "@/components/OrchestratorSelector";
import type { CodeRevealTarget } from "@/project/ProjectPanel";
import "./project/project.css";
import "./app/studio.css";
import { Conversation } from "@/components/Conversation";
import FeedbackWidget from "@/components/FeedbackWidget";
import { Loading, Skeleton } from "@/components/ui/Skeleton";
import {
  Activity,
  BarChart2,
  Bookmark,
  BookOpen,
  Bug,
  CircleDot,
  Compass,
  FileCode2,
  FileText,
  Film,
  FlaskConical,
  GitBranch,
  GitPullRequest,
  Globe,
  Layers,
  ListChecks,
  Lock,
  MessageSquare,
  Minimize2,
  PanelBottom,
  PanelRight,
  Plus,
  Radar,
  RefreshCw,
  Search,
  Shield,
  ShieldAlert,
  Sparkles,
  Target,
  Wrench,
  Zap,
} from "lucide-react";
import { Tooltip } from "@/components/ui/Tooltip";
import { ContextMeter } from "@/components/ui/ContextMeter";
import { TelemetryDrawer } from "@/components/TelemetryDrawer";
import BottomTerminal, { type PendingTerminalCommand } from "@/project/BottomTerminal";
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
  PencilSimpleIcon,
  PlusIcon,
  PushPinSimpleIcon,
  SidebarSimpleIcon,
  SlidersHorizontalIcon,
  SpeakerHighIcon,
  ThumbsDownIcon,
  ThumbsUpIcon,
  TrashIcon,
  XIcon,
} from "@phosphor-icons/react";
import { Bubble, BubbleContent, BubbleGroup } from "@/components/kashy/bubble";
import { DotRingLoader } from "@/components/kashy/dot-ring-loader";
import { ImageGenLoader } from "@/components/uimaxxing/image-gen-loader";
import { VideoGenCard } from "@/components/VideoGenCard";
import SnowCap from "@/components/SnowCap";
import ThoughtLine from "@/components/ThoughtLine";
import LatticeLoader from "@/components/LatticeLoader";
import WorkspaceActivityDock, { type ActiveGoalItem } from "@/components/WorkspaceActivityDock";
import {
  GoalComposerSheet,
  SlashCommandPalette,
  type SlashCommandItem,
} from "@/components/SlashCommandPalette";
import InlineAgentWidget, { type InlineWidgetPayload } from "@/components/InlineAgentWidget";
import VoicePill from "@/components/VoicePill";
import { PromptBarEffort, PromptBarSpark, SendGlyph } from "@/components/PromptBarEnhancements";
import {
  Trace,
  TraceCollapsible,
  TraceCollapsibleContent,
  TraceCollapsibleTrigger,
  TraceIcon,
  TraceLine,
  TraceTitle,
} from "@/components/kashy/trace";
import { MarkdownRenderer } from "@/components/MarkdownRenderer";
import { ModelPicker } from "@/components/ModelPicker";
import { ThreadRow } from "@/components/ThreadRow";
import { ChatExportMenu } from "@/components/ChatExportMenu";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassSwitch } from "@/components/ui/glass-controls";
import { AgentActivity } from "@/components/AgentActivity";
import type {
  AgentStep,
  CLIProviderInfo,
  Message,
  ProviderKind,
  ProviderProfile,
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
  cyberRoot?: string;
  id: string;
  pinned?: boolean;
  archived?: boolean;
  unread?: boolean;
  attention?: "approval" | "question" | "handoff" | "done" | "error";
  parentThreadId?: string;
  branchedFromMessageId?: string;
  branchIndex?: number;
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
  const activeThread = threads.find((t) => t.id === activeThreadId) ?? null;
  const cyber = Boolean(activeThread?.cyberRoot);
  const draftKey = cyber ? activeThread.id : "chat";
  const [input, setInput, drafts] = useScopedDraft(draftKey, "");
  const [attachments, setAttachments] = useScopedDraft<Attachment[]>(draftKey, []);
  const [promptFocused, setPromptFocused] = useState(false);
  const [isListening, setIsListening] = useState(false);
  const [projectMode, setProjectMode] = useState<"agent" | "plan">("agent");
  const [cyberDomains, setCyberDomains] = useState<CyberDomain[]>(BUILTIN_CYBER_DOMAINS);
  const [studioProfile, setStudioProfile] = useState<StudioProfile>(() => {
    try {
      const saved = localStorage.getItem("crypton.profile");
      if (isStudioProfile(saved)) return saved;
    } catch {
      /* ignore */
    }
    return "code";
  });
  const [studioSpec, setStudioSpec] = useState<string>(() => {
    try {
      return localStorage.getItem("crypton.spec") || "";
    } catch {
      return "";
    }
  });
  useEffect(() => {
    try {
      localStorage.setItem("crypton.profile", studioProfile);
    } catch {
      /* ignore */
    }
  }, [studioProfile]);
  useEffect(() => {
    try {
      localStorage.setItem("crypton.spec", studioSpec);
    } catch {
      /* ignore */
    }
  }, [studioSpec]);
  const { domain: activeCyberDomain, spec: activeCyberSpec } = resolveDomainAndSpec(
    cyberDomains,
    studioProfile,
    studioSpec,
  );
  const handleProfileChange = (next: StudioProfile) => {
    setStudioProfile(next);
    const nextDom = cyberDomains.find((d) => d.id === next) ?? BUILTIN_CYBER_DOMAINS[0];
    setStudioSpec(nextDom.defaultSpecialization);
  };
  const [streamingId, setStreamingId] = useState<string | null>(null);
  const isStreaming = streamingId !== null;
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [arenaEnabled, setCompareMode] = useState(false);
  const compareMode = !cyber && arenaEnabled;
  const [compareModelB, setCompareModelB] = useState("");
  const [webEnabled, setWebSearch] = useState(false);
  const webSearch = !cyber && webEnabled;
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
  const [roleMenuOpen, setRoleMenuOpen] = useState(false);
  const roleMenuRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!roleMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (roleMenuRef.current && !roleMenuRef.current.contains(e.target as Node)) {
        setRoleMenuOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [roleMenuOpen]);
  const [revealCode, setRevealCode] = useState<CodeRevealTarget | null>(null);
  const [webTarget, setWebTarget] = useState<WebPreviewTarget | null>(null);
  const [webDrawerOpen, setWebDrawerOpen] = useState(false);
  const [webDrawerWidth, setWebDrawerWidth] = useState(520);
  const [swarmDrawerOpen, setSwarmDrawerOpen] = useState(false);
  const [activeSwarmRun, setActiveSwarmRun] = useState<SwarmRun | null>(null);
  const [liveTodos, setLiveTodos] = useState<{ id: string; title: string; status: string }[]>([]);
  const [activeTurnId, setActiveTurnId] = useState<string>("");
  const [pendingBrowserHandoff, setPendingBrowserHandoff] = useState<{
    id: string;
    url: string;
    reason: string;
    instructions?: string;
  } | null>(null);
  const [handoffNoteDraft, setHandoffNoteDraft] = useState("");
  const [activeGoal, setActiveGoal] = useState<ActiveGoalItem | null>(null);
  const activeGoalRef = useRef<ActiveGoalItem | null>(null);
  useEffect(() => {
    activeGoalRef.current = activeGoal;
  }, [activeGoal]);
  const [goalPopoverOpen, setGoalPopoverOpen] = useState(false);
  const [goalTitleDraft, setGoalTitleDraft] = useState("");
  const [goalCriteriaDraft, setGoalCriteriaDraft] = useState("");
  const [goalVerifyDraft, setGoalVerifyDraft] = useState("");
  const [goalMaxLoopsDraft, setGoalMaxLoopsDraft] = useState(4);
  const [slashIdx, setSlashIdx] = useState(0);
  const [slashDismissed, setSlashDismissed] = useState(false);
  const [cdpSyncSeq, setCdpSyncSeq] = useState(0);
  const goalAutoStopRef = useRef(false);
  const streamStartedAtRef = useRef(0);
  const [pendingAskUser, setPendingAskUser] = useState<{
    questionId: string;
    question: string;
    options?: string[];
    allowFreeText?: boolean;
  } | null>(null);
  const [askUserDraft, setAskUserDraft] = useState("");
  const [liveWidgets, setLiveWidgets] = useState<InlineWidgetPayload[]>([]);
  const [orchConfig, setOrchConfig] = useState<OrchestratorConfig>(() => {
    try {
      const raw = localStorage.getItem("crypton.orchestrator");
      if (raw) {
        const parsed = JSON.parse(raw) as Partial<OrchestratorConfig>;
        return {
          mode: parsed.mode || "single",
          coordinator: parsed.coordinator,
          workers: Array.isArray(parsed.workers) ? parsed.workers : [],
          reviewer: parsed.reviewer,
          fallbacks: Array.isArray(parsed.fallbacks) ? parsed.fallbacks : [],
          isolateWorktrees: parsed.isolateWorktrees ?? true,
          autoVerify: parsed.autoVerify ?? true,
          maxRounds: typeof parsed.maxRounds === "number" ? parsed.maxRounds : 3,
          timeoutSecs: typeof parsed.timeoutSecs === "number" ? parsed.timeoutSecs : 0,
          stages: Array.isArray(parsed.stages) ? parsed.stages : undefined,
        };
      }
    } catch { /* ignore */ }
    return {
      mode: "single",
      workers: [],
      fallbacks: [],
      isolateWorktrees: true,
      autoVerify: true,
      maxRounds: 3,
    };
  });
  useEffect(() => {
    try { localStorage.setItem("crypton.orchestrator", JSON.stringify(orchConfig)); } catch { /* ignore */ }
  }, [orchConfig]);
  const uiOpenSeqRef = useRef(1);

  const openSwarmPane = () => {
    if (activeWorkspace) {
      setPanelTab("Swarm");
      setPanelLoaded(true);
      setPanelOpen(true);
      setWebDrawerOpen(false);
      setSwarmDrawerOpen(false);
    } else {
      setWebDrawerOpen(false);
      setSwarmDrawerOpen(true);
    }
  };

  const openCodeInPane = (path: string, line?: number, endLine?: number) => {
    if (!activeWorkspace) return;
    setPanelTab("Code");
    setPanelLoaded(true);
    setPanelOpen(true);
    setWebDrawerOpen(false);
    setRevealCode({ path, line, endLine, nonce: uiOpenSeqRef.current++ });
  };

  const openWebInPane = (url: string, title?: string, preferredEngine?: "cdp" | "iframe") => {
    setWebTarget({ url, title, nonce: uiOpenSeqRef.current++, preferredEngine });
    if (activeWorkspace) {
      setPanelTab("Browser");
      setPanelLoaded(true);
      setPanelOpen(true);
      setWebDrawerOpen(false);
    } else {
      setWebDrawerOpen(true);
    }
  };

  useEffect(() => {
    const qs = activeWorkspace?.path ? `?workspace=${encodeURIComponent(activeWorkspace.path)}` : "";
    fetch(`/api/agent/profiles${qs}`)
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.domains) setCyberDomains(mergeServerDomains(d.domains));
      })
      .catch(() => {});
  }, [activeWorkspace?.path]);
  const [gitSubTab, setGitSubTab] = useState<"changes" | "prs" | "history">("changes");
  const [bottomTerminalOpen, setBottomTerminalOpen] = useState(false);
  const [pendingTermCmd, setPendingTermCmd] = useState<PendingTerminalCommand | null>(null);
  const termCmdSeqRef = useRef(1);
  const runInTerminal = (command: string) => {
    const clean = command.trim();
    if (!clean) return;
    setBottomTerminalOpen(true);
    setPendingTermCmd({ id: termCmdSeqRef.current++, command: clean });
  };
  const [telemetryOpen, setTelemetryOpen] = useState(false);
  const [toolsMenuOpen, setToolsMenuOpen] = useState(false);
  const toolsMenuRef = useRef<HTMLDivElement | null>(null);
  const approvalMenuRef = useRef<HTMLDivElement | null>(null);
  const [openFrontierToken, setOpenFrontierToken] = useState(0);
  const [cliProviders, setCliProviders] = useState<CLIProviderInfo[]>([]);
  const [cliPaths, setCliPaths] = useState<Record<string, string>>(() =>
    loadJson<Record<string, string>>("crypton.cliPaths", {}),
  );
  const [savedProfiles, setSavedProfiles] = useState<ProviderProfile[]>(() =>
    loadJson<ProviderProfile[]>("crypton.providerProfiles", []),
  );
  const [connectModal, setConnectModal] = useState<{
    open: boolean;
    providerId?: string;
    profile?: ProviderProfile | null;
    step?: 1 | 2 | 3;
  }>({ open: false });
  const [settingsInitialPage, setSettingsInitialPage] = useState<SettingsPageId>("general");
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
  const [chatSearchOpen, setChatSearchOpen] = useState(false);
  const [chatSearchQuery, setChatSearchQuery] = useState("");
  const [chatSearchCursor, setChatSearchCursor] = useState(0);
  const [fontSize, setFontSize] = useState<"compact" | "normal" | "large">(() => {
    const saved = localStorage.getItem("crypton.fontSize");
    return saved === "compact" || saved === "large" ? saved : "normal";
  });
  const [soundOnDone, setSoundOnDone] = useState<boolean>(() => localStorage.getItem("crypton.soundOnDone") === "1");
  const [desktopNotifications, setDesktopNotifications] = useState<boolean>(
    () => localStorage.getItem("crypton.desktopNotifs") === "1",
  );
  const [inAppToasts, setInAppToasts] = useState<boolean>(
    () => localStorage.getItem("crypton.inAppToasts") !== "0",
  );
  const [confirmDeleteThread, setConfirmDeleteThread] = useState<boolean>(
    () => localStorage.getItem("crypton.confirmDelete") !== "0",
  );
  const [ambientMotion, setAmbientMotion] = useState<boolean>(
    () => localStorage.getItem("crypton.ambientMotion") !== "0",
  );
  const [showSnowCap, setShowSnowCap] = useState<boolean>(
    () => localStorage.getItem("crypton.showSnowCap") !== "0",
  );
  useEffect(() => {
    try { localStorage.setItem("crypton.showSnowCap", showSnowCap ? "1" : "0"); } catch { /* ignore */ }
  }, [showSnowCap]);
  const [voiceLang, setVoiceLang] = useState<string>(
    () => localStorage.getItem("crypton.voiceLang") || "",
  );
  const [autoSpeak, setAutoSpeak] = useState<boolean>(
    () => localStorage.getItem("crypton.autoSpeak") === "1",
  );
  const [maxAgentSteps, setMaxAgentSteps] = useState<number>(() => {
    const v = Number(localStorage.getItem("crypton.maxAgentSteps"));
    return Number.isFinite(v) && v >= 4 && v <= 20 ? v : EFFORT_PROFILES[settings.effort || "balanced"].maxSteps;
  });
  const [autoVerify, setAutoVerify] = useState<boolean>(
    () => localStorage.getItem("crypton.autoVerify") === "1",
  );
  const [showCyberSuite, setShowCyberSuite] = useState<boolean>(
    () => localStorage.getItem("crypton.showCyberSuite") === "1",
  );
  const [autoCompact, setAutoCompact] = useState<boolean>(
    () => localStorage.getItem("crypton.autoCompact") !== "0",
  );
  const [autoCheckpoint, setAutoCheckpoint] = useState<boolean>(
    () => localStorage.getItem("crypton.autoCheckpoint") !== "0",
  );
  const [diffLayout, setDiffLayout] = useState<"unified" | "split">(() =>
    localStorage.getItem("crypton.diffLayout") === "split" ? "split" : "unified",
  );
  const [setupPulling, setSetupPulling] = useState<string | null>(null);
  const [setupPullStatus, setSetupPullStatus] = useState("");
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
  useEffect(() => {
    try { localStorage.setItem("crypton.desktopNotifs", desktopNotifications ? "1" : "0"); } catch { /* ignore */ }
  }, [desktopNotifications]);
  useEffect(() => {
    try { localStorage.setItem("crypton.inAppToasts", inAppToasts ? "1" : "0"); } catch { /* ignore */ }
  }, [inAppToasts]);
  useEffect(() => {
    try { localStorage.setItem("crypton.confirmDelete", confirmDeleteThread ? "1" : "0"); } catch { /* ignore */ }
  }, [confirmDeleteThread]);
  useEffect(() => {
    try { localStorage.setItem("crypton.ambientMotion", ambientMotion ? "1" : "0"); } catch { /* ignore */ }
  }, [ambientMotion]);
  useEffect(() => {
    try { localStorage.setItem("crypton.voiceLang", voiceLang); } catch { /* ignore */ }
  }, [voiceLang]);
  useEffect(() => {
    try { localStorage.setItem("crypton.autoSpeak", autoSpeak ? "1" : "0"); } catch { /* ignore */ }
  }, [autoSpeak]);
  useEffect(() => {
    try { localStorage.setItem("crypton.maxAgentSteps", String(maxAgentSteps)); } catch { /* ignore */ }
  }, [maxAgentSteps]);
  useEffect(() => {
    try { localStorage.setItem("crypton.autoVerify", autoVerify ? "1" : "0"); } catch { /* ignore */ }
  }, [autoVerify]);
  useEffect(() => {
    try { localStorage.setItem("crypton.showCyberSuite", showCyberSuite ? "1" : "0"); } catch { /* ignore */ }
    if (!showCyberSuite && studioProfile !== "code") {
      setStudioProfile("code");
      setStudioSpec("code-general");
    }
  }, [showCyberSuite, studioProfile]);
  useEffect(() => {
    try { localStorage.setItem("crypton.autoCompact", autoCompact ? "1" : "0"); } catch { /* ignore */ }
  }, [autoCompact]);
  useEffect(() => {
    try { localStorage.setItem("crypton.autoCheckpoint", autoCheckpoint ? "1" : "0"); } catch { /* ignore */ }
  }, [autoCheckpoint]);
  useEffect(() => {
    try { localStorage.setItem("crypton.diffLayout", diffLayout); } catch { /* ignore */ }
  }, [diffLayout]);
  useEffect(() => {
    try { localStorage.setItem("crypton.cliPaths", JSON.stringify(cliPaths)); } catch { /* ignore */ }
  }, [cliPaths]);
  useEffect(() => {
    try { localStorage.setItem("crypton.providerProfiles", JSON.stringify(savedProfiles)); } catch { /* ignore */ }
  }, [savedProfiles]);

  const notifyDesktop = (
    title: string,
    body: string,
    attentionKind?: Thread["attention"],
    targetThreadId?: string,
  ) => {
    const tid = targetThreadId || activeThreadId;
    const isUnfocused = typeof document !== "undefined" && (document.visibilityState !== "visible" || !document.hasFocus());
    if (attentionKind && tid && (isUnfocused || (targetThreadId && targetThreadId !== activeThreadId))) {
      setThreads((prev) =>
        prev.map((t) => (t.id === tid ? { ...t, attention: attentionKind, unread: true } : t)),
      );
    }
    if (!desktopNotifications || typeof window === "undefined") return;
    if (!isUnfocused) return;
    if ("Notification" in window && Notification.permission === "granted") {
      try {
        new Notification(title, { body });
      } catch {
        /* ignore */
      }
    }
    void fetch("/api/system/notify", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title, body }),
    }).catch(() => {});
  };

  const wasStreamingRef = useRef(false);
  useEffect(() => {
    if (!wasStreamingRef.current && isStreaming) {
      streamStartedAtRef.current = Date.now();
    }
    if (wasStreamingRef.current && !isStreaming) {
      const elapsedMs = Date.now() - (streamStartedAtRef.current || Date.now());
      if (elapsedMs >= 10000) {
        notifyDesktop("Crypton", "Long-running task finished.", "done", activeThreadId || undefined);
      } else {
        notifyDesktop("Crypton", "Response finished.");
      }
      if (autoSpeak && activeThread?.messages.length) {
        const last = [...activeThread.messages].reverse().find((m) => m.role === "assistant" && m.content);
        if (last) toggleSpeak(last.id, last.content);
      }
    }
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

  const [queuedMessages, setQueuedMessages] = useScopedDraft<string[]>(draftKey, []);
  // Auto-send queued follow-up messages as soon as streaming finishes
  useEffect(() => {
    if (!isStreaming && queuedMessages.length > 0) {
      const [nextPrompt, ...rest] = queuedMessages;
      const timer = setTimeout(() => {
        setQueuedMessages(rest);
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
  const [cmdRemoteHits, setCmdRemoteHits] = useState<{ threadId: string; title: string; snippet: string }[]>([]);
  const [cmdIdx, setCmdIdx] = useState(0);
  const [toasts, setToasts] = useState<{ id: number; text: string }[]>([]);

  const showToast = (text: string) => {
    if (!inAppToasts) return;
    const id = Date.now() + Math.random();
    setToasts((prev) => [...prev.slice(-2), { id, text }]);
    window.setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 2600);
  };
  const [showArchived, setShowArchived] = useState(false);
  const [sidebarGroupBy, setSidebarGroupBy] = useState<"date" | "model" | "folder" | "none">(() => {
    const v = localStorage.getItem("crypton.sidebarGroupBy");
    return v === "model" || v === "folder" || v === "none" ? v : "date";
  });
  const [sidebarSortBy, setSidebarSortBy] = useState<"updated" | "oldest" | "title">(() => {
    const v = localStorage.getItem("crypton.sidebarSortBy");
    return v === "oldest" || v === "title" ? v : "updated";
  });
  useEffect(() => {
    try { localStorage.setItem("crypton.sidebarGroupBy", sidebarGroupBy); } catch { /* ignore */ }
  }, [sidebarGroupBy]);
  useEffect(() => {
    try { localStorage.setItem("crypton.sidebarSortBy", sidebarSortBy); } catch { /* ignore */ }
  }, [sidebarSortBy]);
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
  const [lanInfo, setLanInfo] = useState<{ lanEnabled?: boolean; lanIp?: string; lanUrl?: string; hostname?: string } | null>(null);

  const refreshUpdateAndNet = () => {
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
  };

  useEffect(() => {
    refreshUpdateAndNet();
  }, []);

  useEffect(() => {
    if (!settingsOpen) return;
    refreshUpdateAndNet();
  }, [settingsOpen]);
  const [setupOpen, setSetupOpen] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);
  const [previewHtml, setPreviewHtml] = useState<string | null>(null);
  const [mermaidCode, setMermaidCode] = useState<string | null>(null);

  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const sparkChargeRef = useRef(0);
  const [sendPressed, setSendPressed] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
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
    if (voiceLang) rec.lang = voiceLang;
    rec.interimResults = true;
    rec.continuous = false;
    const baseText = input;
    let latestTranscript = "";
    rec.onresult = (event: any) => {
      let transcript = "";
      for (let i = 0; i < event.results.length; i++) {
        transcript += event.results[i][0].transcript;
      }
      latestTranscript = transcript.trim();
      setInput((baseText ? baseText + " " : "") + latestTranscript);
    };
    rec.onerror = () => setIsListening(false);
    rec.onend = () => {
      setIsListening(false);
      if (latestTranscript) {
        fetch("/api/voice/cleanup", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ text: latestTranscript, workspace: activeWorkspace?.path || "" }),
        })
          .then((r) => (r.ok ? r.json() : null))
          .then((d) => {
            if (d && typeof d.cleaned === "string" && d.cleaned.trim()) {
              setInput((baseText ? baseText + " " : "") + d.cleaned.trim());
            }
          })
          .catch(() => {});
      }
    };
    recognitionRef.current = rec;
    setIsListening(true);
    rec.start();
  };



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
    const parentId = activeThread.parentThreadId || activeThread.id;
    const siblingCount = threads.filter((t) => t.parentThreadId === parentId).length;
    const branched: Thread = {
      ...activeThread,
      id: `t-${Date.now()}`,
      title: `${activeThread.title.replace(/\s*\(branch(?:\s+\d+)?\)$/i, "")} (branch ${siblingCount + 1})`,
      pinned: false,
      archived: false,
      unread: false,
      attention: undefined,
      parentThreadId: parentId,
      branchedFromMessageId: activeThread.messages[msgIndex]?.id,
      branchIndex: siblingCount + 1,
      cliSessions: undefined,
      updatedAt: Date.now(),
      messages: sliced.map((m, i) => ({ ...m, id: `${m.id}-b${i}` })),
    };
    setThreads((prev) => [branched, ...prev]);
    setActiveThreadId(branched.id);
    showToast("Branched conversation from checkpoint");
  };

  const sendLiveSteer = async (textOverride?: string) => {
    const text = (textOverride ?? input).trim();
    if (!text) return;
    try {
      const r = await fetch("/api/agent/steer", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          threadId: activeThreadId || "",
          turnId: activeTurnId || "",
          message: text,
        }),
      });
      if (r.ok) {
        if (!textOverride) {
          setInput("");
          if (textareaRef.current) textareaRef.current.style.height = "auto";
        }
        showToast("Steer sent to running agent");
      }
    } catch {
      showToast("Failed to send live steer");
    }
  };

  useEffect(() => {
    if (!approvalMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (approvalMenuRef.current && !approvalMenuRef.current.contains(e.target as Node)) {
        setApprovalMenuOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setApprovalMenuOpen(false);
    };
    window.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, [approvalMenuOpen]);

  const pickLocalFolder = async (targetTab?: string, nextGitSubTab?: "changes" | "prs" | "history") => {
    if (pickingFolder) return;
    setPickingFolder(true);
    try {
      const resp = await fetch("/api/pick-folder", { method: "POST" });
      if (!resp.ok) return;
      const data = (await resp.json()) as { cancelled?: boolean; path?: string; name?: string };
      if (!data.cancelled && data.path) {
        const item: WorkspaceItem = { name: data.name || data.path, path: data.path };
        if (nextGitSubTab) setGitSubTab(nextGitSubTab);
        if (targetTab === "Security" && !activeWorkspace) startCyber(item);
        else openProject(item, targetTab);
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

  const fetchCLIProviders = async (pathsOverride?: Record<string, string>) => {
    try {
      const paths = pathsOverride ?? cliPaths;
      const hasPaths = Object.values(paths).some((v) => v && v.trim());
      const res = hasPaths
        ? await fetch("/api/cli-providers?fresh=1", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ cliPaths: paths }),
          })
        : await fetch("/api/cli-providers?fresh=1");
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
      activeCfg.provider === "antigravity-cli" ||
      activeCfg.provider === "gemini-cli" ||
      activeCfg.provider === "opencode-cli"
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
        settings.provider === "antigravity-cli" ||
        settings.provider === "gemini-cli" ||
        settings.provider === "opencode-cli"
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

  const createNewThread = (initialTitle = "New chat", cyberRoot?: string) => {
    const t: Thread = {
      id: `t-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
      title: initialTitle, cyberRoot,
      messages: [],
      updatedAt: Date.now(),
    };
    setThreads((prev) => [t, ...prev]);
    setActiveThreadId(t.id);
    return t;
  };

  function startCyber(item: WorkspaceItem, prompt?: string) {
    const current = cyber && activeThread.cyberRoot === item.path ? activeThread : threads.find(t => !t.archived && t.cyberRoot === item.path);
    const thread = current ?? createNewThread("Cyber · " + item.name, item.path);
    if (prompt && drafts.get(thread.id)?.trim()) {
      showToast("Finish or clear the existing Cyber draft first");
    } else if (prompt) {
      setInput(prompt, thread.id);
      requestAnimationFrame(() => textareaRef.current?.focus());
    }
    setActiveThreadId(thread.id);
    setCompareMode(false);
    setWebSearch(false);
    openProject(item, "Security");
  }

  function toggleCyber() {
    setPlusMenuOpen(false);
    if (cyber) {
      if (panelTab === "Security") setPanelOpen(false);
      createNewThread();
      return;
    }
    if (activeWorkspace) startCyber(activeWorkspace);
    else void pickLocalFolder("Security");
  }

  const togglePin = (id: string) => {
    setThreads((prev) => prev.map((t) => (t.id === id ? { ...t, pinned: !t.pinned } : t)));
  };

  const deleteThread = (id: string) => {
    if (confirmDeleteThread && !window.confirm("Delete this conversation permanently?")) return;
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
      version: 2,
      exportedAt: new Date().toISOString(),
      threads,
      savedPrompts,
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

  const importBackupFile = async (file: File) => {
    try {
      const parsed = JSON.parse(await file.text());
      const incoming: Thread[] = Array.isArray(parsed?.threads)
        ? parsed.threads
        : Array.isArray(parsed)
          ? parsed
          : [];
      if (Array.isArray(parsed?.savedPrompts)) {
        setSavedPrompts(parsed.savedPrompts);
      }
      if (!incoming.length) {
        showToast(Array.isArray(parsed?.savedPrompts) ? "Imported saved prompts" : "No conversations in backup");
        return;
      }
      let added = 0;
      setThreads((prev) => {
        const existingIds = new Set(prev.map((t) => t.id));
        const fresh = incoming.filter((t) => t && t.id && !existingIds.has(t.id));
        added = fresh.length;
        return [...fresh, ...prev];
      });
      showToast(added > 0 ? `Imported ${added} conversation(s)` : "No new conversations in backup");
    } catch {
      showToast("Invalid backup file");
    }
  };

  const compactActiveThread = async () => {
    if (!activeThread || activeThread.messages.length < 4 || isStreaming) return;
    const model = settings.selectedModel || models[0]?.name;
    if (!model) return;
    const older = activeThread.messages.slice(0, -2);
    const recent = activeThread.messages.slice(-2);
    const beforeChars = older.reduce((a, m) => a + (m.apiContent || m.content || "").length, 0);
    showToast("Compacting conversation context…");
    try {
      const res = await fetch("/api/chat", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          provider: settings.provider,
          baseUrl: settings.baseUrl,
          apiKey: settings.apiKey,
          model: settings.provider === "native" && settings.autoModel ? "@auto" : model,
          numCtx: settings.numCtx,
          temperature: 0.2,
          thinkingLevel: "off",
          cliPaths,
          system: "Summarize the earlier conversation into a concise technical brief (under 250 words) keeping all decisions, file paths, errors, and next steps.",
          messages: older.map((m) => ({ role: m.role, content: (m.apiContent || m.content || "").slice(0, 4000) })),
        }),
      });
      if (!res.ok) throw new Error("Compaction failed");
      let out = "";
      for await (const ev of readChatEvents(res.body)) out += ev.message?.content || "";
      const summary = splitReasoning(out).content.trim();
      if (!summary) throw new Error("Empty summary");
      const savedTok = Math.max(0, Math.round((beforeChars - summary.length) / 4));
      const summaryMsg: Message = {
        id: `compact-${Date.now()}`,
        role: "assistant",
        content: `**Context compacted** (${older.length} earlier messages summarized):\n\n${summary}`,
        model: "Compacted",
        timestamp: new Date().toLocaleTimeString("es-ES", { hour: "2-digit", minute: "2-digit" }),
      };
      setThreads((prev) =>
        prev.map((t) =>
          t.id === activeThread.id
            ? { ...t, cliSessions: undefined, messages: [summaryMsg, ...recent], updatedAt: Date.now() }
            : t,
        ),
      );
      showToast(`Compacted · saved ~${savedTok.toLocaleString()} tokens`);
    } catch {
      showToast("Could not compact context right now");
    }
  };

  const installRecommendedModel = async (cmd: string) => {
    const modelName = cmd.replace(/^ollama pull\s+/i, "").trim();
    if (!modelName || setupPulling) return;
    setSetupPulling(modelName);
    setSetupPullStatus("Starting…");
    try {
      const resp = await fetch("/api/pull", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ model: modelName, provider: settings.provider === "ollama" ? "ollama" : "native" }),
      });
      if (!resp.ok || !resp.body) throw new Error("Download failed");
      for await (const ev of readChatEvents(resp.body)) {
        const obj = ev as unknown as { status?: string; total?: number; completed?: number; error?: string };
        if (obj.error) {
          setSetupPullStatus(`Error: ${obj.error}`);
          return;
        }
        if (obj.total && obj.completed) {
          setSetupPullStatus(`${Math.round((obj.completed / obj.total) * 100)}%`);
        } else if (obj.status) {
          setSetupPullStatus(obj.status);
        }
      }
      setSetupPullStatus("Installed");
      showToast(`Installed ${modelName}`);
      void fetchModels();
    } catch {
      setSetupPullStatus("Failed — check connection or run in terminal");
    } finally {
      setTimeout(() => setSetupPulling(null), 1500);
    }
  };

  const sendMessage = async (
    overrideTextOrOpts?:
      | string
      | {
          overrideText?: string;
          overrideModel?: string;
          replaceFromIndex?: number;
          overrideGoal?: ActiveGoalItem;
          overrideMode?: ExecutionMode;
        },
  ) => {
    const opts =
      typeof overrideTextOrOpts === "string"
        ? { overrideText: overrideTextOrOpts }
        : (overrideTextOrOpts ?? {});
    const overrideText = opts.overrideText;
    const trimmed = (overrideText ?? input).trim();
    const pendingAttachments = overrideText ? [] : attachments;
    if ((!trimmed && pendingAttachments.length === 0) || isStreaming) return;

    // Direct inline slash command execution (when user presses Enter directly)
    if (!opts.replaceFromIndex && !overrideText && trimmed.startsWith("/")) {
      const cmdLower = trimmed.toLowerCase();
      if (cmdLower === "/goal") {
        setInput("");
        if (activeGoal) {
          setGoalTitleDraft(activeGoal.title);
          setGoalCriteriaDraft(activeGoal.criteria.map((c) => c.text).join("\n"));
          setGoalVerifyDraft(activeGoal.verifyCommand || "");
          setGoalMaxLoopsDraft(activeGoal.maxAutoContinues || 4);
        } else {
          setGoalTitleDraft("");
          setGoalCriteriaDraft("");
          setGoalVerifyDraft("");
          setGoalMaxLoopsDraft(4);
        }
        setGoalPopoverOpen(true);
        return;
      }
      const goalArgMatch = trimmed.match(/^\/goal\s+([\s\S]+)$/i);
      if (goalArgMatch) {
        const objective = goalArgMatch[1].trim();
        if (objective) {
          setInput("");
          if (textareaRef.current) textareaRef.current.style.height = "auto";
          goalAutoStopRef.current = false;
          try {
            const r = await fetch("/api/agent/goals", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({
                workspace: activeWorkspace?.path || "",
                threadId: activeThreadId || "",
                title: objective,
                criteria: [],
                verifyCommand: "",
                maxAutoContinues: 4,
              }),
            });
            if (r.ok) {
              const d = await r.json();
              const created = d.goal as ActiveGoalItem | undefined;
              if (created) {
                setActiveGoal(created);
                activeGoalRef.current = created;
                showToast("Autonomous goal started");
                void sendMessage({ overrideText: objective, overrideGoal: created });
                return;
              }
            }
          } catch {
            /* fall through */
          }
          showToast("Could not create goal — sending prompt");
          void sendMessage({ overrideText: objective });
          return;
        }
      }
      if (cmdLower === "/compact") {
        setInput("");
        void compactActiveThread();
        return;
      }
      if (cmdLower === "/new") {
        setInput("");
        createNewThread();
        return;
      }
      if (cmdLower === "/branch") {
        setInput("");
        if (activeThread && activeThread.messages.length > 0) {
          forkAtMessage(activeThread.messages.length - 1);
        } else {
          showToast("No messages to branch yet");
        }
        return;
      }
      if (cmdLower === "/selftest") {
        setInput("");
        showToast("Running 12-point engine self-test…");
        void fetch("/api/agent/engine/selftest")
          .then((r) => (r.ok ? r.json() : null))
          .then((d) => {
            const rep = d?.report;
            if (rep) {
              const passed = Array.isArray(rep.checks) ? rep.checks.filter((c: any) => c.passed).length : 0;
              const total = Array.isArray(rep.checks) ? rep.checks.length : 12;
              showToast(`Self-test: ${passed}/${total} passed · ${rep.durationMs ?? 0}ms`);
            } else {
              showToast("Self-test failed to respond");
            }
          })
          .catch(() => showToast("Self-test failed"));
        return;
      }
      if (cmdLower === "/swarm") {
        setInput("");
        openSwarmPane();
        return;
      }
      const modeCmdMatch = trimmed.match(/^\/(swarm|mcts|tdd|autopilot)(?:\s+([\s\S]+))?$/i);
      if (modeCmdMatch) {
        const kw = modeCmdMatch[1].toLowerCase();
        const task = (modeCmdMatch[2] || "").trim();
        const targetMode: ExecutionMode = kw === "swarm" ? "orchestrator" : (kw as ExecutionMode);
        setOrchConfig((prev) => ({ ...prev, mode: targetMode }));
        setInput("");
        if (textareaRef.current) textareaRef.current.style.height = "auto";
        if (task) {
          showToast(`Running in ${kw.toUpperCase()} mode`);
          void sendMessage({ overrideText: task, overrideMode: targetMode });
        } else {
          showToast(`Mode switched to ${kw.toUpperCase()}`);
        }
        return;
      }
      const browserMatch = trimmed.match(/^\/browser(?:\s+([\s\S]+))?$/i);
      if (browserMatch) {
        const urlArg = (browserMatch[1] || "").trim();
        setInput("");
        if (urlArg) {
          openWebInPane(urlArg, undefined, "cdp");
        } else if (activeWorkspace) {
          openProject(activeWorkspace, "Browser");
        } else {
          setWebDrawerOpen(true);
        }
        return;
      }
      const planMatch = trimmed.match(/^\/plan\s+([\s\S]+)$/i);
      if (planMatch) {
        setInput("");
        void sendMessage({
          overrideText: `Design a clear, concrete step-by-step architecture and implementation plan before editing any files:\n\n${planMatch[1].trim()}`,
        });
        return;
      }
      const ragMatch = trimmed.match(/^\/rag\s+([\s\S]+)$/i);
      if (ragMatch) {
        const q = ragMatch[1].trim();
        if (!activeWorkspace?.path) {
          showToast("Open a workspace folder first to run /rag");
          return;
        }
        setInput("");
        try {
          const r = await fetch("/api/agent/rag/search", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              workspace: activeWorkspace.path,
              query: q,
              topK: 8,
              maxTokens: 900,
              includeCallers: true,
            }),
          });
          if (r.ok) {
            const d = await r.json();
            const hits = Array.isArray(d?.result?.hits) ? d.result.hits : [];
            const contextBlock =
              hits.length > 0
                ? hits
                    .map(
                      (h: any, i: number) =>
                        `[${i + 1}] ${h.path}:${h.startLine}-${h.endLine} (${h.symbol || h.kind || "chunk"})\n\`\`\`\n${String(h.snippet || "").slice(0, 1200)}\n\`\`\``,
                    )
                    .join("\n\n")
                : "";
            showToast(`Hybrid RAG: ${hits.length} hit(s)`);
            void sendMessage({
              overrideText: contextBlock
                ? `Hybrid Code RAG results for "${q}":\n\n${contextBlock}\n\nQuestion: ${q}`
                : q,
            });
            return;
          }
        } catch {
          /* fall through */
        }
        void sendMessage({ overrideText: q });
        return;
      }
    }

    const turnGoal = opts.overrideGoal ?? activeGoalRef.current;
    const effectiveMode: ExecutionMode = opts.overrideMode ?? orchConfig.mode;
    let lastAssistantOutput = "";
    if (cyber && !["native", "ollama", "openai"].includes(settings.provider)) {
      showToast("Cyber requires Native, Ollama or an API model. Switch providers first.");
      return;
    }
    if (cyber && activeThread.cyberRoot !== activeWorkspace?.path) {
      showToast("Reopen the original Cyber project before sending");
      return;
    }
    const model = opts.overrideModel || settings.selectedModel || models[0]?.name;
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

    // Built-in /video <prompt> command (local unlimited Wan 2.2 5B via ComfyUI)
    const vidMatch = trimmed.match(/^\/(?:video|vid)\s+([\s\S]+)$/i);
    if (!cyber && vidMatch && !opts.replaceFromIndex) {
      const vidPrompt = vidMatch[1].trim();
      const nowVid = Date.now();
      const nowIso = new Date(nowVid).toISOString();
      const userId = `u-${nowVid}`;
      const assistantId = `a-${nowVid + 1}`;
      const uMsg: Message = { id: userId, role: "user", content: trimmed, timestamp: nowIso };
      const aMsg: Message = {
        id: assistantId,
        role: "assistant",
        content: "",
        model: "Wan 2.2 5B (ComfyUI)",
        generatedVideo: { prompt: vidPrompt, status: "queued" },
        timestamp: nowIso,
      };
      setInput("");
      setThreads((prev) =>
        prev.map((t) =>
          t.id === threadId
            ? {
                ...t,
                title: t.messages.length === 0 ? vidPrompt.slice(0, 42) : t.title,
                messages: [...t.messages, uMsg, aMsg],
                updatedAt: nowVid,
              }
            : t,
        ),
      );
      const patchVideo = (patch: Partial<NonNullable<Message["generatedVideo"]>>, nextContent?: string) => {
        setThreads((prev) =>
          prev.map((t) =>
            t.id === threadId
              ? {
                  ...t,
                  messages: t.messages.map((m) =>
                    m.id === assistantId
                      ? {
                          ...m,
                          ...(nextContent !== undefined ? { content: nextContent } : {}),
                          generatedVideo: { prompt: vidPrompt, ...(m.generatedVideo || {}), ...patch },
                        }
                      : m,
                  ),
                }
              : t,
          ),
        );
      };
      try {
        const res = await fetch("/api/generate-video", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ prompt: vidPrompt }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok || !data.promptId) {
          patchVideo({ status: "error", error: String(data.error || "Could not queue video in ComfyUI.") });
          return;
        }
        const promptId = String(data.promptId);
        patchVideo({ promptId, status: "queued" });
        const maxPolls = 360; // up to 15 min
        for (let i = 0; i < maxPolls; i++) {
          await new Promise((r) => window.setTimeout(r, 2500));
          const jr = await fetch(`/api/video/job?id=${encodeURIComponent(promptId)}`);
          const jd = await jr.json().catch(() => ({}));
          if (jd.status === "done" && jd.videoUrl) {
            patchVideo(
              { status: "done", url: String(jd.videoUrl), filename: String(jd.filename || "") },
              `Generated video for: ${vidPrompt}`,
            );
            notifyDesktop("Crypton · Video ready", vidPrompt.slice(0, 60));
            return;
          }
          if (jd.status === "error") {
            patchVideo({ status: "error", error: String(jd.error || "Video rendering failed.") });
            return;
          }
          if (jd.status === "running") {
            patchVideo({
              status: "running",
              progress: typeof jd.progress === "number" ? jd.progress : undefined,
              step: typeof jd.step === "number" ? jd.step : undefined,
              maxSteps: typeof jd.maxSteps === "number" ? jd.maxSteps : undefined,
              stage: typeof jd.stage === "string" && jd.stage ? jd.stage : undefined,
            });
          }
        }
        patchVideo({ status: "error", error: "Timed out waiting for ComfyUI to finish rendering." });
      } catch {
        patchVideo({ status: "error", error: "Could not reach ComfyUI video endpoint." });
      }
      return;
    }

    // Built-in /image <prompt> command with Dot Field ImageGenLoader
    const imgMatch = trimmed.match(/^\/(?:image|img)\s+([\s\S]+)$/i);
    if (!cyber && imgMatch && !opts.replaceFromIndex) {
      const imgPrompt = imgMatch[1].trim();
      const nowImg = Date.now();
      const nowIso = new Date(nowImg).toISOString();
      const userId = `u-${nowImg}`;
      const assistantId = `a-${nowImg + 1}`;
      const uMsg: Message = { id: userId, role: "user", content: trimmed, timestamp: nowIso };
      const aMsg: Message = {
        id: assistantId,
        role: "assistant",
        content: "",
        model: "Image Generator",
        generatedImage: { prompt: imgPrompt, loading: true },
        timestamp: nowIso,
      };
      setInput("");
      setThreads((prev) =>
        prev.map((t) =>
          t.id === threadId
            ? {
                ...t,
                title: t.messages.length === 0 ? imgPrompt.slice(0, 42) : t.title,
                messages: [...t.messages, uMsg, aMsg],
                updatedAt: nowImg,
              }
            : t,
        ),
      );
      const apiBase =
        settings.provider === "openai"
          ? settings.baseUrl
          : savedProfiles[0]?.baseUrl || "";
      const apiKey =
        settings.provider === "openai"
          ? settings.apiKey
          : savedProfiles[0]?.apiKey || "";
      try {
        const res = await fetch("/api/generate-image", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ prompt: imgPrompt, baseUrl: apiBase, apiKey }),
        });
        const data = await res.json().catch(() => ({}));
        setThreads((prev) =>
          prev.map((t) =>
            t.id === threadId
              ? {
                  ...t,
                  messages: t.messages.map((m) =>
                    m.id === assistantId
                      ? {
                          ...m,
                          content: res.ok ? `Generated image for: ${imgPrompt}` : "",
                          generatedImage: res.ok
                            ? { prompt: imgPrompt, url: String(data.imageUrl || ""), loading: false }
                            : { prompt: imgPrompt, loading: false, error: String(data.error || "Image generation failed") },
                        }
                      : m,
                  ),
                }
              : t,
          ),
        );
      } catch {
        setThreads((prev) =>
          prev.map((t) =>
            t.id === threadId
              ? {
                  ...t,
                  messages: t.messages.map((m) =>
                    m.id === assistantId
                      ? {
                          ...m,
                          generatedImage: { prompt: imgPrompt, loading: false, error: "Could not reach image server." },
                        }
                      : m,
                  ),
                }
              : t,
          ),
        );
      }
      return;
    }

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
    const useAgent = !isArena && !cyber;
    const resolveRuntimeModelName = (m: string) => {
      if (settings.provider !== "antigravity-cli") return m;
      const base = m.replace(/-(xhigh|high|medium|low)$/, "");
      if (base === m) return m;
      const lvl = settings.thinkingLevel;
      if (lvl === "off" || lvl === "low") return `${base}-low`;
      if (lvl === "medium") return `${base}-medium`;
      if (lvl === "high") return `${base}-high`;
      if (lvl === "extra") {
        const supportsXHigh =
          base.startsWith("gemini-4-neon") ||
          base.startsWith("gemini-helium") ||
          base.startsWith("gemini-4-hydrogen");
        return `${base}-${supportsXHigh ? "xhigh" : "high"}`;
      }
      return m;
    };
    const resolvedModel = resolveRuntimeModelName(model);
    const assistantPlaceholder: Message = {
      id: assistantId,
      role: "assistant",
      content: "",
      reasoning: "",
      searchingWeb: webSearch && Boolean(trimmed),
      agentSteps: useAgent ? [] : undefined,
      planWorkspace: useAgent && projectMode === "plan" ? activeWorkspace?.path : undefined,
      model: !isArena && settings.provider==="native" && settings.autoModel ? "Automatic" : resolvedModel,
      compare: isArena
        ? [
            { model, content: "", reasoning: "", done: false },
            { model: modelB, content: "", reasoning: "", done: false },
          ]
        : undefined,
      timestamp: now,
    };

    const isReplacing = typeof opts.replaceFromIndex === "number" && opts.replaceFromIndex >= 0;
    const baseMessages = isReplacing
      ? targetThread.messages.slice(0, opts.replaceFromIndex)
      : targetThread.messages;
    const historyForApi = [...baseMessages, ...(isReplacing ? [] : [userMsg])].map((m) => ({
      role: m.role,
      content: m.apiContent ?? m.content,
      ...(m.images?.length ? { images: m.images } : {}),
    }));

    setThreads((prev) =>
      prev.map((t) =>
        t.id === threadId
          ? {
              ...t,
              title: !cyber && baseMessages.length === 0 ? displayContent.slice(0, 42) : t.title,
              workspaceName: activeWorkspace?.name || t.workspaceName,
              updatedAt: Date.now(),
              messages: isReplacing
                ? [...baseMessages, assistantPlaceholder]
                : [...baseMessages, userMsg, assistantPlaceholder],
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
        const resp = await fetch(endpoint, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            model: settings.provider==="native" && settings.autoModel && !isArena && !opts.overrideModel ? "@auto" : targetModel,
            messages: historyForApi,
            ...(studioProfile === "code" || settings.temperature !== 0.7 ? { temperature: settings.temperature } : {}),
            numCtx: settings.numCtx,
            ...(!cyber && {
              maxSteps: maxAgentSteps,
              threadId,
              workspacePath: activeWorkspace?.path || "",
              approvalMode, autoVerify, autoCheckpoint, autoCompact, cliPaths,
              mode: activeWorkspace ? projectMode : "agent",
              profile: studioProfile,
              specialization: activeCyberSpec.id,
              cliSessionId: targetThread.cliSessions?.[settings.provider] || "",
            }),
            ...(useAgent && activeWorkspace ? {
              projectMemory: getMemory(activeWorkspace.path),
              specialists: options.specialists,
              mcpEndpoint: projectMode === "agent" ? options.endpoint : "",
              mcpTools: projectMode === "agent" ? options.tools : [],
            } : {}),
            system: cyber ? cyberGuide : combinedSystem,
            provider: settings.provider,
            baseUrl: settings.baseUrl,
            apiKey: settings.apiKey,
            thinkingLevel: settings.thinkingLevel,
          }),
          signal: controller.signal,
        });

        if (!resp.ok) {
          const err = await resp.json().catch(() => ({ error: resp.statusText }));
          throw new Error(err.error || "Failed to connect to Ollama");
        }

        const actualModel = resp.headers.get("X-Crypton-Model");
        if(actualModel && (settings.provider==="native" || settings.provider==="antigravity-cli") && !isArena) updateAssistant(message=>({...message,model:decodeURIComponent(actualModel),contextSize:Number(resp.headers.get("X-Crypton-Context")) || undefined}));
        for await (const json of readChatEvents(resp.body)) {
          if (cyber && (json.agent_event || json.cli_session_id)) continue;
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
            if (json.agent_event === "ui_open") {
              if (json.kind === "code" && json.path && activeWorkspace) {
                openCodeInPane(json.path, json.line, json.endLine);
                showToast(`Opened ${json.path}${json.line ? `:${json.line}` : ""}`);
              } else if (json.kind === "web" && json.url) {
                openWebInPane(json.url, json.title);
                showToast(`Opened preview: ${json.title || json.url}`);
              }
              continue;
            }
            if (json.agent_event === "todos_updated") {
              if (Array.isArray(json.todos)) {
                setLiveTodos(
                  json.todos
                    .filter((t: any) => t && typeof t.title === "string")
                    .map((t: any, idx: number) => ({
                      id: String(t.id || `t${idx + 1}`),
                      title: String(t.title),
                      status: String(t.status || "pending"),
                    })),
                );
              }
              continue;
            }
            if (json.agent_event === "claim_verification" && typeof json.score === "number") {
              updateAssistant((m) => ({
                ...m,
                claimVerification: {
                  score: json.score!,
                  verified: Boolean(json.verified),
                  summary: json.summary,
                  issues: Array.isArray(json.issues) ? json.issues : undefined,
                },
              }));
              continue;
            }
            if (json.agent_event === "turn_started" && json.turnId) {
              setActiveTurnId(String(json.turnId));
              continue;
            }
            if (json.agent_event === "steer_applied") {
              const count = Array.isArray(json.messages) ? json.messages.length : 1;
              showToast(`Live steer applied (${count})`);
              continue;
            }
            if (json.agent_event === "doom_loop_warning") {
              showToast(`Loop guard intervened: ${json.pattern || "repeated pattern"}`);
              continue;
            }
            if (json.agent_event === "goal_updated" && json.data) {
              setActiveGoal(json.data as ActiveGoalItem);
              continue;
            }
            if (json.agent_event === "browser_cdp_updated") {
              setCdpSyncSeq((n) => n + 1);
              if (json.url) {
                openWebInPane(String(json.url), json.title ? String(json.title) : undefined, "cdp");
              } else if (activeWorkspace) {
                setPanelTab("Browser");
                setPanelLoaded(true);
                setPanelOpen(true);
                setWebDrawerOpen(false);
              } else {
                setWebDrawerOpen(true);
              }
              continue;
            }
            if (json.agent_event === "browser_handoff" && json.id && json.url) {
              setPendingBrowserHandoff({
                id: String(json.id),
                url: String(json.url),
                reason: String(json.reason || "Human action required"),
                instructions: json.instructions ? String(json.instructions) : undefined,
              });
              setHandoffNoteDraft("");
              notifyDesktop("Crypton · Browser Handoff", `${json.reason || "Manual step required"}: ${json.url}`, "handoff", threadId);
              continue;
            }
            if (json.agent_event === "ask_user" && json.questionId && json.question) {
              setPendingAskUser({
                questionId: json.questionId,
                question: json.question,
                options: Array.isArray(json.options) ? json.options : undefined,
                allowFreeText: json.allowFreeText !== false,
              });
              setAskUserDraft("");
              notifyDesktop("Crypton · Input needed", json.question, "question", threadId);
              continue;
            }
            if (json.agent_event === "render_ui" && json.kind && json.title && json.data) {
              setLiveWidgets((prev) => [...prev.slice(-4), { kind: json.kind!, title: json.title!, data: json.data as Record<string, any> }]);
              continue;
            }
            if (json.agent_event === "file_hook") {
              showToast(`File hooks ran on ${json.path || "edited file"}`);
              continue;
            }
            if (json.agent_event === "role_active") {
              continue;
            }
            if (json.agent_event === "security_hook_alert") {
              const count = Array.isArray(json.hits) ? json.hits.length : 1;
              showToast(`Security Hook flagged ${count} issue(s) in edited file`);
              continue;
            }
            if (json.agent_event === "approval_request") {
              notifyDesktop("Crypton · Approval needed", `${json.tool || "Action"}: ${json.target || ""}`, "approval", threadId);
            }
            if (json.agent_event === "tool_result" && (json.tool === "write_file" || json.tool === "edit_file" || json.tool === "multi_edit" || json.tool === "run_command") &&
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
          if (token) {
            rawAccum += token;
            lastAssistantOutput = splitReasoning(rawAccum).content;
          }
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

    const streamOrchestrator = async () => {
      const updateAssistant = (update: (message: Message) => Message) => {
        setThreads((threads) => threads.map((thread) =>
          thread.id !== threadId ? thread : {
            ...thread,
            messages: thread.messages.map((m) => m.id === assistantId ? update(m) : m),
          },
        ));
      };
      openSwarmPane();
      let synthAccum = "";
      const fallbackMember = {
        id: "cur",
        label: resolvedModel,
        provider: settings.provider,
        model: resolvedModel,
        baseUrl: settings.provider === "openai" ? settings.baseUrl : undefined,
        apiKey: settings.provider === "openai" ? settings.apiKey : undefined,
        thinkingLevel: settings.thinkingLevel,
      };
      const coord = orchConfig.coordinator || fallbackMember;
      const workers = orchConfig.workers.length > 0 ? orchConfig.workers : [coord];
      try {
        const resp = await fetch("/api/agent/orchestrate", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            mode: effectiveMode,
            prompt: displayContent,
            messages: historyForApi,
            workspacePath: activeWorkspace?.path || "",
            coordinator: coord,
            workers,
            reviewer: orchConfig.reviewer,
            fallbacks: orchConfig.fallbacks,
            isolateWorktrees: orchConfig.isolateWorktrees,
            autoVerify: orchConfig.autoVerify,
            maxRounds: orchConfig.maxRounds,
            timeoutSecs: orchConfig.timeoutSecs || 0,
            ...(effectiveMode === "pipeline" && orchConfig.stages?.length ? { stages: orchConfig.stages } : {}),
            approvalMode,
            numCtx: settings.numCtx,
            system: combinedSystem,
            projectMemory: activeWorkspace ? getMemory(activeWorkspace.path) : "",
            cliPaths,
          }),
          signal: controller.signal,
        });
        if (!resp.ok) {
          const err = await resp.json().catch(() => ({ error: resp.statusText }));
          throw new Error(err.error || "Orchestrator failed");
        }
        for await (const rawEv of readChatEvents(resp.body)) {
          const ev = rawEv as Record<string, any>;
          const kind = ev.orchestrator_event;
          if (!kind) continue;
          if (kind === "started" && ev.run) {
            setActiveSwarmRun(ev.run as SwarmRun);
          } else if (kind === "board" && ev.message) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId
                ? { ...prev, board: [...prev.board, ev.message] }
                : prev,
            );
          } else if (kind === "plan" && Array.isArray(ev.plan)) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId ? { ...prev, plan: ev.plan } : prev,
            );
          } else if (kind === "worker_state" && ev.worker) {
            setActiveSwarmRun((prev) => {
              if (!prev || prev.runId !== ev.runId) return prev;
              const nextWorkers = [...prev.workers];
              const idx = nextWorkers.findIndex((w) => w.workerId === ev.worker.workerId);
              if (idx >= 0) nextWorkers[idx] = ev.worker;
              else nextWorkers.push(ev.worker);
              return { ...prev, workers: nextWorkers };
            });
          } else if (kind === "worker_delta" && ev.workerId && ev.delta) {
            setActiveSwarmRun((prev) => {
              if (!prev || prev.runId !== ev.runId) return prev;
              const nextWorkers = prev.workers.map((w) =>
                w.workerId === ev.workerId ? { ...w, output: (w.output || "") + ev.delta } : w,
              );
              return { ...prev, workers: nextWorkers };
            });
          } else if (kind === "routing_decision" && ev.routing) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId ? { ...prev, routing: ev.routing } : prev,
            );
          } else if (kind === "consensus" && ev.consensus) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId ? { ...prev, consensus: ev.consensus } : prev,
            );
          } else if (kind === "stages" && Array.isArray(ev.stages)) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId ? { ...prev, stages: ev.stages } : prev,
            );
          } else if (kind === "stage_state" && ev.stage) {
            setActiveSwarmRun((prev) => {
              if (!prev || prev.runId !== ev.runId) return prev;
              const next = [...(prev.stages || [])];
              const idx = next.findIndex((s) => s.index === ev.stage.index);
              if (idx >= 0) next[idx] = ev.stage;
              else next.push(ev.stage);
              return { ...prev, stages: next };
            });
          } else if (kind === "hardening" && ev.hardening) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId ? { ...prev, hardening: ev.hardening } : prev,
            );
          } else if (kind === "contract" && ev.contract) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId ? { ...prev, contract: ev.contract } : prev,
            );
          } else if (kind === "evolution" && ev.evolution) {
            setActiveSwarmRun((prev) =>
              prev && prev.runId === ev.runId ? { ...prev, evolution: ev.evolution } : prev,
            );
          } else if (kind === "synthesis_delta" && ev.delta) {
            synthAccum += ev.delta;
            lastAssistantOutput = synthAccum;
            updateAssistant((m) => ({ ...m, content: synthAccum, model: `${effectiveMode} · ${workers.length} models` }));
          } else if (kind === "completed" && ev.run) {
            const doneRun = ev.run as SwarmRun;
            setActiveSwarmRun(doneRun);
            const finalText = doneRun.synthesis || synthAccum || (doneRun.error ? `Error: ${doneRun.error}` : "Swarm completed.");
            lastAssistantOutput = finalText;
            updateAssistant((m) => ({
              ...m,
              content: finalText,
              model: `${doneRun.mode} · ${doneRun.workers.length} models`,
            }));
          }
        }
      } catch (err: any) {
        const msg = err?.name === "AbortError" ? (synthAccum || "") + "\n\n*[Swarm stopped]*" : `Error: ${err?.message || "Orchestrator failed"}`;
        updateAssistant((m) => ({ ...m, content: msg }));
      }
    };

    try {
      if (isArena) {
        await Promise.all([streamOneModel(model, 0), streamOneModel(modelB, 1)]);
      } else if (!cyber && effectiveMode !== "single") {
        await streamOrchestrator();
      } else {
        await streamOneModel(model);
      }
    } finally {
      const wasAborted = controller.signal.aborted;
      abortRef.current = null;
      setStreamingId(null);
      setActiveTurnId("");
      // Autonomous Goal Judge & Auto-Continue (manual queued messages take priority)
      const evalGoal = turnGoal ?? activeGoalRef.current;
      if (!wasAborted && !goalAutoStopRef.current && evalGoal && evalGoal.status === "active" && queuedMessages.length === 0) {
        try {
          const evalResp = await fetch("/api/agent/goals/evaluate", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              id: evalGoal.id,
              workspace: activeWorkspace?.path || "",
              threadId,
              latestOutput: lastAssistantOutput || displayContent,
            }),
          });
          if (evalResp.ok) {
            const evalData = await evalResp.json();
            if (evalData.goal) {
              setActiveGoal(evalData.goal as ActiveGoalItem);
              activeGoalRef.current = evalData.goal as ActiveGoalItem;
            }
            if (evalData.goal?.status === "achieved") {
              notifyDesktop("Crypton · Goal achieved", evalGoal.title, "done", threadId);
              showToast(`Goal achieved: ${evalGoal.title}`);
            } else if (evalData.shouldContinue && evalData.nextPrompt && !goalAutoStopRef.current) {
              setTimeout(() => {
                if (!goalAutoStopRef.current) {
                  void sendMessage({
                    overrideText: String(evalData.nextPrompt),
                    overrideGoal: (evalData.goal as ActiveGoalItem) || evalGoal,
                  });
                }
              }, 350);
            }
          }
        } catch {
          /* ignore eval errors */
        }
      }
      goalAutoStopRef.current = false;
    }
  };

  const rateMessage = (msgId: string, vote: "up" | "down") => {
    if (!activeThread) return;
    const msgIdx = activeThread.messages.findIndex((m) => m.id === msgId);
    const targetMsg = msgIdx >= 0 ? activeThread.messages[msgIdx] : undefined;
    const prevPrompt = msgIdx > 0 ? activeThread.messages[msgIdx - 1]?.content || "" : "";
    if (targetMsg?.model) {
      void fetch("/api/agent/bandit/feedback", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          provider: settings.provider,
          model: targetMsg.model,
          prompt: prevPrompt,
          up: vote === "up",
        }),
      }).catch(() => {});
    }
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
    setMaxAgentSteps(prof.maxSteps);
    showToast(`Effort: ${prof.label} (${prof.numCtx / 1024}K ctx · ${prof.maxSteps} steps)`);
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
    setMaxAgentSteps(prof.maxSteps);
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
      ...(showCyberSuite
        ? [{ id: "toggle-cyber", group: "Actions", label: cyber ? "Leave Crypton Cyber" : "Open Crypton Cyber", hint: "Security", run: toggleCyber }]
        : []),
      { id: "toggle-arena", group: "Actions", label: compareMode ? "Disable Arena Mode" : "Enable Arena Mode (Side-by-side)", hint: "Arena", run: () => { if (cyber) createNewThread(); setCompareMode(cyber || !compareMode); showToast(compareMode ? "Arena mode off" : "Arena mode on"); } },
      { id: "toggle-web", group: "Actions", label: webSearch ? "Disable Live Web Search" : "Enable Live Web Search", hint: "Web", run: () => { if (cyber) return showToast("Web search is off in Cyber"); setWebSearch((v) => !v); showToast(webSearch ? "Web search off" : "Web search on"); } },
      { id: "pick-folder", group: "Actions", label: "Open local project folder...", hint: "Workspace", run: () => pickLocalFolder() },
      { id: "effort-fast", group: "Effort", label: "Set Effort: Fast (4K ctx · 4 steps)", run: () => applyEffort("fast") },
      { id: "effort-balanced", group: "Effort", label: "Set Effort: Balanced (8K ctx · 10 steps)", run: () => applyEffort("balanced") },
      { id: "effort-deep", group: "Effort", label: "Set Effort: Deep (16K ctx · 18 steps)", run: () => applyEffort("deep") },
      { id: "connect-provider", group: "Actions", label: "Connect provider (CLI / Cloud API)...", hint: "Provider", run: () => setConnectModal({ open: true, step: 1 }) },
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
    const remoteItems = cmdRemoteHits
      .filter((h) => !chatItems.some((c) => c.id === `chat-${h.threadId}`))
      .slice(0, 6)
      .map((h) => ({
        id: `search-${h.threadId}`,
        group: "Search Hits",
        label: h.title || h.threadId,
        hint: h.snippet?.slice(0, 48) || "Match",
        run: () => setActiveThreadId(h.threadId),
      }));
    const all = [...actions, ...modelItems, ...chatItems, ...remoteItems];
    const q = cmdQuery.trim().toLowerCase();
    if (!q) return all.slice(0, 14);
    return all.filter((it) => `${it.label} ${it.group} ${it.hint || ""}`.toLowerCase().includes(q)).slice(0, 14);
  })();

  useEffect(() => {
    if (!cmdOpen || cmdQuery.trim().length < 2) {
      setCmdRemoteHits([]);
      return;
    }
    const timer = setTimeout(() => {
      void fetch(`/api/threads/search?q=${encodeURIComponent(cmdQuery.trim())}`)
        .then((r) => (r.ok ? r.json() : null))
        .then((d) => {
          if (Array.isArray(d?.hits)) setCmdRemoteHits(d.hits);
        })
        .catch(() => {});
    }, 180);
    return () => clearTimeout(timer);
  }, [cmdOpen, cmdQuery]);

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
      className={cn(
        "studio flex h-full w-full overflow-hidden overscroll-none bg-black text-fg",
        !ambientMotion && "reduce-ambient",
      )}
      style={
        {
          "--accent":
            studioProfile === "code"
              ? accents[settings.accent]
              : activeCyberDomain.accent,
          "--chat-size": fontSize === "compact" ? "13px" : fontSize === "large" ? "17px" : "14.5px",
          "--hue":
            (studioProfile === "code"
              ? ({ Ember: 0, Jade: 155, Iris: 252, Rose: 320, Ocean: 202 } as Record<string, number>)[
                  settings.accent
                ]
              : activeCyberDomain.hue) + "deg",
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
                        if (t.unread || t.attention) setThreads((prev) => prev.map((x) => (x.id === t.id ? { ...x, unread: false, attention: undefined } : x)));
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
                          if (t.unread || t.attention) setThreads((prev) => prev.map((x) => (x.id === t.id ? { ...x, unread: false, attention: undefined } : x)));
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
                          if (t.unread || t.attention) setThreads((prev) => prev.map((x) => (x.id === t.id ? { ...x, unread: false, attention: undefined } : x)));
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
                  setSettingsInitialPage("general");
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
                    if (panelOpen && panelTab === "Git" && gitSubTab === "prs") setPanelOpen(false);
                    else {
                      setGitSubTab("prs");
                      openProject(activeWorkspace, "Git");
                    }
                  } else {
                    void pickLocalFolder("Git", "prs");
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
                      else void pickLocalFolder("Team");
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
                      else void pickLocalFolder("MCP");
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
            {showCyberSuite && !cyber && activeThread && activeThread.messages.length > 0 && (
              <div ref={roleMenuRef} className="relative">
                <button
                  type="button"
                  onClick={() => setRoleMenuOpen((v) => !v)}
                  title={`${activeCyberDomain.label} · ${activeCyberSpec.label} (${activeCyberSpec.frameworkRef})`}
                  className="inline-flex h-7 items-center gap-1.5 rounded-full border border-white/[0.1] bg-white/[0.04] px-2.5 text-[11px] text-zinc-200 hover:border-white/25 hover:bg-white/[0.08] cursor-pointer"
                >
                  <span
                    className="size-1.5 rounded-full"
                    style={{ background: "var(--accent, #ff5b50)" }}
                  />
                  <span className="font-semibold text-white">{activeCyberDomain.label}</span>
                  <span className="hidden text-zinc-400 sm:inline">· {activeCyberSpec.label}</span>
                  {activeCyberSpec.readOnly && <Lock size={10} className="text-zinc-400" />}
                </button>
                {roleMenuOpen && (
                  <div className="absolute left-0 top-full z-50 mt-2 w-[310px] rounded-2xl border border-white/[0.1] bg-[#141418] p-2 shadow-[0_24px_60px_-12px_rgba(0,0,0,0.95)]">
                    <div className="mb-1.5 flex flex-wrap gap-1 px-1">
                      {cyberDomains.map((d) => (
                        <button
                          key={d.id}
                          type="button"
                          onClick={() => handleProfileChange(d.id)}
                          className={cn(
                            "rounded-full border px-2 py-0.5 text-[11px] font-medium cursor-pointer",
                            studioProfile === d.id
                              ? "border-white/25 bg-white/[0.12] text-white"
                              : "border-transparent text-zinc-400 hover:bg-white/[0.06] hover:text-zinc-200",
                          )}
                        >
                          {d.label}
                        </button>
                      ))}
                    </div>
                    <div className="flex flex-col gap-0.5 border-t border-white/[0.07] pt-1.5">
                      {activeCyberDomain.specializations.map((sp) => (
                        <button
                          key={sp.id}
                          type="button"
                          onClick={() => {
                            setStudioSpec(sp.id);
                            setRoleMenuOpen(false);
                            showToast(`Switched to ${activeCyberDomain.label} · ${sp.label}`);
                          }}
                          className={cn(
                            "flex w-full items-start justify-between gap-2 rounded-xl px-2.5 py-1.5 text-left transition-colors cursor-pointer",
                            activeCyberSpec.id === sp.id
                              ? "bg-white/[0.09] text-white"
                              : "text-zinc-300 hover:bg-white/[0.05]",
                          )}
                        >
                          <div className="min-w-0">
                            <div className="text-[12px] font-medium">{sp.label}</div>
                            <div className="truncate text-[10.5px] text-zinc-400">{sp.shortDesc}</div>
                          </div>
                          {sp.readOnly && (
                            <span className="mt-0.5 shrink-0 rounded bg-white/[0.06] px-1.5 py-0.5 font-mono text-[9.5px] text-zinc-400">
                              RO
                            </span>
                          )}
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>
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
                  (() => {
                    const qSearch = chatSearchQuery.trim().toLowerCase();
                    const matchIds = qSearch
                      ? activeThread.messages
                          .filter((m) => (m.content || "").toLowerCase().includes(qSearch))
                          .map((m) => m.id)
                      : [];
                    const safeCur = matchIds.length ? chatSearchCursor % matchIds.length : 0;
                    const jumpTo = (nextIdx: number) => {
                      if (!matchIds.length) return;
                      const wrapped = (nextIdx + matchIds.length) % matchIds.length;
                      setChatSearchCursor(wrapped);
                      const el = document.querySelector(`[data-msg-id="${matchIds[wrapped]}"]`);
                      el?.scrollIntoView({ behavior: "smooth", block: "center" });
                    };
                    return (
                      <div className="flex items-center gap-1 rounded-full border border-white/[0.12] bg-black/80 px-2.5 py-1 backdrop-blur-md">
                        <MagnifyingGlassIcon className="size-3.5 text-fg-muted" />
                        <input
                          type="text"
                          autoFocus
                          value={chatSearchQuery}
                          onChange={(e) => {
                            setChatSearchQuery(e.target.value);
                            setChatSearchCursor(0);
                          }}
                          onKeyDown={(e) => {
                            if (e.key === "Escape") {
                              setChatSearchOpen(false);
                              setChatSearchQuery("");
                              setChatSearchCursor(0);
                            } else if (e.key === "Enter") {
                              e.preventDefault();
                              jumpTo(e.shiftKey ? safeCur - 1 : safeCur + 1);
                            }
                          }}
                          placeholder="Find in chat..."
                          className="w-28 bg-transparent text-xs text-white outline-none placeholder:text-fg-muted"
                        />
                        {qSearch && (
                          <span className="font-mono text-[10px] text-red-400">
                            {matchIds.length ? `${safeCur + 1}/${matchIds.length}` : "0"}
                          </span>
                        )}
                        {matchIds.length > 0 && (
                          <>
                            <button
                              type="button"
                              aria-label="Previous match"
                              onClick={() => jumpTo(safeCur - 1)}
                              className="px-1 text-[10px] text-zinc-400 hover:text-white cursor-pointer"
                            >
                              ↑
                            </button>
                            <button
                              type="button"
                              aria-label="Next match"
                              onClick={() => jumpTo(safeCur + 1)}
                              className="px-1 text-[10px] text-zinc-400 hover:text-white cursor-pointer"
                            >
                              ↓
                            </button>
                          </>
                        )}
                        <button
                          type="button"
                          aria-label="Close find in chat"
                          onClick={() => {
                            setChatSearchOpen(false);
                            setChatSearchQuery("");
                            setChatSearchCursor(0);
                          }}
                          className="text-fg-muted hover:text-white cursor-pointer"
                        >
                          <XIcon className="size-3" />
                        </button>
                      </div>
                    );
                  })()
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
              <Tooltip label="Live browser preview" side="bottom">
                <button
                  type="button"
                  aria-label="Toggle live browser preview"
                  onClick={() => {
                    if (activeWorkspace) {
                      if (panelOpen && panelTab === "Browser") setPanelOpen(false);
                      else openProject(activeWorkspace, "Browser");
                    } else {
                      setWebDrawerOpen((v) => !v);
                    }
                  }}
                  className={cn(
                    "flex size-8 items-center justify-center rounded-lg transition-colors cursor-pointer",
                    (activeWorkspace ? panelOpen && panelTab === "Browser" : webDrawerOpen)
                      ? "bg-white/[0.1] text-white"
                      : "text-zinc-400 hover:bg-white/[0.06] hover:text-white",
                  )}
                >
                  <Globe size={16} strokeWidth={1.75} />
                </button>
              </Tooltip>
              <Tooltip label="Swarm Studio (multi-model orchestrator)" side="bottom">
                <button
                  type="button"
                  aria-label="Toggle Swarm Studio"
                  onClick={() => {
                    if (activeWorkspace) {
                      if (panelOpen && panelTab === "Swarm") setPanelOpen(false);
                      else openProject(activeWorkspace, "Swarm");
                    } else {
                      setWebDrawerOpen(false);
                      setSwarmDrawerOpen((v) => !v);
                    }
                  }}
                  className={cn(
                    "flex size-8 items-center justify-center rounded-lg transition-colors cursor-pointer",
                    (activeWorkspace ? panelOpen && panelTab === "Swarm" : swarmDrawerOpen) || orchConfig.mode !== "single"
                      ? "bg-white/[0.1] text-white"
                      : "text-zinc-400 hover:bg-white/[0.06] hover:text-white",
                  )}
                >
                  <Layers size={16} strokeWidth={1.75} className={orchConfig.mode !== "single" ? "text-red-400" : undefined} />
                </button>
              </Tooltip>
              {showCyberSuite && (
                <Tooltip label="Cyber Ops (SAST, SBOM, RoE & Audit)" side="bottom">
                  <button
                    type="button"
                    aria-label="Toggle Cyber Ops panel"
                    onClick={() => {
                      if (!activeWorkspace) return void pickLocalFolder("Ops");
                      if (panelOpen && panelTab === "Ops") setPanelOpen(false);
                      else openProject(activeWorkspace, "Ops");
                    }}
                    className={cn(
                      "flex size-8 items-center justify-center rounded-lg transition-colors cursor-pointer",
                      panelOpen && panelTab === "Ops"
                        ? "bg-white/[0.1] text-white"
                        : "text-zinc-400 hover:bg-white/[0.06] hover:text-white",
                    )}
                  >
                    <Radar size={16} strokeWidth={1.75} />
                  </button>
                </Tooltip>
              )}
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
              {activeWorkspace && (
                <Tooltip label="Security findings" side="bottom" align="end">
                  <button
                    type="button"
                    aria-label="Security findings"
                    aria-pressed={panelOpen && panelTab === "Security"}
                    onClick={() => {
                      if (panelOpen && panelTab === "Security") setPanelOpen(false);
                      else openProject(activeWorkspace, "Security");
                    }}
                    className="rounded-lg p-2 text-zinc-400 hover:bg-white/[0.06] aria-pressed:text-white"
                  >
                    <Shield size={16} strokeWidth={1.75} />
                  </button>
                </Tooltip>
              )}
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
          const latestAssistantMsg = activeThread
            ? [...activeThread.messages].reverse().find((m) => m.role === "assistant")
            : undefined;
          const showDock = !isEmpty || Boolean(activeWorkspace);
          const promptBar = (
            <div className="relative mx-auto w-full max-w-[740px]">
              <div className="relative z-20">
              {liveWidgets.length > 0 && (
                <div className="mb-2 space-y-1.5">
                  {liveWidgets.map((w, i) => (
                    <InlineAgentWidget key={`${w.title}-${i}`} widget={w} />
                  ))}
                </div>
              )}
              {pendingBrowserHandoff && (
                <div className="mb-2 border-l-2 border-sky-400/80 bg-white/[0.03] px-3.5 py-2.5 text-[12px] backdrop-blur-md">
                  <div className="flex items-center justify-between gap-2">
                    <div className="text-[11px] font-medium text-sky-200">
                      Browser Handoff · {pendingBrowserHandoff.reason}
                    </div>
                    <button
                      type="button"
                      onClick={() => openWebInPane(pendingBrowserHandoff.url, pendingBrowserHandoff.reason)}
                      className="rounded-md bg-sky-500/20 px-2 py-0.5 text-[10.5px] text-sky-200 hover:bg-sky-500/30 cursor-pointer"
                    >
                      Open in Browser
                    </button>
                  </div>
                  <div className="mt-0.5 truncate font-mono text-[10.5px] text-zinc-400">{pendingBrowserHandoff.url}</div>
                  {pendingBrowserHandoff.instructions && (
                    <div className="mt-1 text-[11px] text-zinc-300">{pendingBrowserHandoff.instructions}</div>
                  )}
                  <div className="mt-2 flex flex-wrap items-center gap-2">
                    <input
                      value={handoffNoteDraft}
                      onChange={(e) => setHandoffNoteDraft(e.target.value)}
                      placeholder="Optional note (e.g. Logged in as admin)…"
                      className="min-w-[160px] flex-1 rounded-md border border-white/[0.1] bg-black/30 px-2.5 py-1 text-[11.5px] text-zinc-100 placeholder:text-zinc-500 outline-none"
                    />
                    <button
                      type="button"
                      onClick={async () => {
                        const hid = pendingBrowserHandoff.id;
                        const note = handoffNoteDraft.trim();
                        setPendingBrowserHandoff(null);
                        setHandoffNoteDraft("");
                        await fetch("/api/agent/browser-handoff/resolve", {
                          method: "POST",
                          headers: { "Content-Type": "application/json" },
                          body: JSON.stringify({ id: hid, action: "resume", note }),
                        }).catch(() => {});
                      }}
                      className="rounded-md bg-emerald-500/20 px-2.5 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-500/30 cursor-pointer"
                    >
                      Resume Agent
                    </button>
                    <button
                      type="button"
                      onClick={async () => {
                        const hid = pendingBrowserHandoff.id;
                        setPendingBrowserHandoff(null);
                        setHandoffNoteDraft("");
                        await fetch("/api/agent/browser-handoff/resolve", {
                          method: "POST",
                          headers: { "Content-Type": "application/json" },
                          body: JSON.stringify({ id: hid, action: "cancel" }),
                        }).catch(() => {});
                      }}
                      className="rounded-md bg-white/[0.06] px-2.5 py-1 text-[11px] text-zinc-300 hover:bg-white/[0.12] cursor-pointer"
                    >
                      Cancel
                    </button>
                  </div>
                </div>
              )}
              {pendingAskUser && (
                <div className="mb-2 border-l-2 border-amber-400/70 bg-white/[0.03] px-3.5 py-2.5 text-[12px] backdrop-blur-md">
                  <div className="text-[11px] font-medium text-amber-200">{pendingAskUser.question}</div>
                  {pendingAskUser.options && pendingAskUser.options.length > 0 && (
                    <div className="mt-2 flex flex-wrap gap-1.5">
                      {pendingAskUser.options.map((opt) => (
                        <button
                          key={opt}
                          type="button"
                          onClick={async () => {
                            const qid = pendingAskUser.questionId;
                            setPendingAskUser(null);
                            await fetch("/api/agent/ask-user/answer", {
                              method: "POST",
                              headers: { "Content-Type": "application/json" },
                              body: JSON.stringify({ questionId: qid, answer: opt }),
                            }).catch(() => {});
                          }}
                          className="rounded-md border border-white/[0.12] bg-white/[0.06] px-2.5 py-1 text-[11px] text-zinc-100 hover:bg-white/[0.14] cursor-pointer"
                        >
                          {opt}
                        </button>
                      ))}
                    </div>
                  )}
                  {pendingAskUser.allowFreeText !== false && (
                    <form
                      onSubmit={async (e) => {
                        e.preventDefault();
                        const ans = askUserDraft.trim();
                        if (!ans) return;
                        const qid = pendingAskUser.questionId;
                        setPendingAskUser(null);
                        setAskUserDraft("");
                        await fetch("/api/agent/ask-user/answer", {
                          method: "POST",
                          headers: { "Content-Type": "application/json" },
                          body: JSON.stringify({ questionId: qid, answer: ans }),
                        }).catch(() => {});
                      }}
                      className="mt-2 flex items-center gap-2"
                    >
                      <input
                        value={askUserDraft}
                        onChange={(e) => setAskUserDraft(e.target.value)}
                        placeholder="Type your answer…"
                        className="min-w-0 flex-1 rounded-md border border-white/[0.1] bg-black/30 px-2.5 py-1 text-[11.5px] text-zinc-100 placeholder:text-zinc-500 outline-none"
                      />
                      <button
                        type="submit"
                        className="rounded-md bg-white/[0.1] px-2.5 py-1 text-[11px] font-medium text-white hover:bg-white/[0.18] cursor-pointer"
                      >
                        Reply
                      </button>
                    </form>
                  )}
                </div>
              )}
              {showDock && (
                <WorkspaceActivityDock
                  workspacePath={activeWorkspace?.path}
                  projectVersion={projectVersion}
                  isStreaming={isStreaming}
                  latestSteps={latestAssistantMsg?.agentSteps}
                  todos={liveTodos}
                  activeGoal={activeGoal}
                  onTogglePauseGoal={async (g) => {
                    const action = g.status === "paused" ? "resume" : "pause";
                    const r = await fetch("/api/agent/goals", {
                      method: "POST",
                      headers: { "Content-Type": "application/json" },
                      body: JSON.stringify({ id: g.id, action, workspace: activeWorkspace?.path || "" }),
                    }).catch(() => null);
                    if (r?.ok) {
                      const d = await r.json();
                      if (d.goal) setActiveGoal(d.goal as ActiveGoalItem);
                    }
                  }}
                  onEditGoal={(g) => {
                    setGoalTitleDraft(g.title);
                    setGoalCriteriaDraft(g.criteria.map((c) => c.text).join("\n"));
                    setGoalVerifyDraft(g.verifyCommand || "");
                    setGoalMaxLoopsDraft(g.maxAutoContinues || 4);
                    setGoalPopoverOpen(true);
                  }}
                  onClearGoal={async (g) => {
                    setActiveGoal(null);
                    await fetch(`/api/agent/goals?workspace=${encodeURIComponent(activeWorkspace?.path || "")}&id=${encodeURIComponent(g.id)}`, { method: "DELETE" }).catch(() => {});
                  }}
                  activeSwarmRun={activeSwarmRun}
                  onOpenFile={(p) => openCodeInPane(p)}
                  onReviewDiff={() => {
                    if (activeWorkspace) {
                      setGitSubTab("changes");
                      openProject(activeWorkspace, "Git");
                    }
                  }}
                  onOpenSwarm={openSwarmPane}
                />
              )}
              </div>
              <div className="relative z-30 w-full">
              {/* Animated crimson glow aura */}
              <div
                aria-hidden="true"
                className={cn(
                  "animate-drift pointer-events-none absolute inset-0 transition-opacity duration-300",
                  promptFocused || input.trim() ? "opacity-100" : "opacity-25",
                )}
              >
                <div
                  className="absolute -bottom-4 left-[12%] h-14 w-[52%] rounded-full opacity-30 blur-2xl"
                  style={{ background: "var(--accent, #ff4545)" }}
                />
                <div
                  className="absolute -bottom-5 right-2 h-16 w-[50%] rounded-full opacity-40 blur-2xl"
                  style={{ background: "color-mix(in srgb, var(--accent, #dc2626) 85%, #000)" }}
                />
                <div
                  className="absolute -inset-[2px] rounded-[25px] blur-[9px]"
                  style={{
                    background:
                      "linear-gradient(115deg, color-mix(in srgb, var(--accent, #ef4444) 75%, transparent), color-mix(in srgb, var(--accent, #ff2e4c) 48%, transparent) 38%, color-mix(in srgb, var(--accent, #dc2626) 68%, transparent) 72%, color-mix(in srgb, var(--accent, #b91c1c) 42%, transparent) 98%)",
                  }}
                />
              </div>

              {(() => {
                const composerBox = (
                <div
                  className={cn(
                    "relative w-full rounded-[22px] border bg-[linear-gradient(180deg,var(--color-frame)_0%,var(--color-stage-2)_45%,var(--color-well)_100%)] px-4 pb-3 pt-3.5 transition-[border-color,box-shadow] duration-250",
                    promptFocused || input.trim() || attachments.length > 0
                      ? "shadow-[0_24px_60px_-24px_rgba(0,0,0,0.95)]"
                      : "border-white/[0.1] shadow-[0_24px_60px_-24px_rgba(0,0,0,0.95)]",
                  )}
                  style={
                    promptFocused || input.trim() || attachments.length > 0
                      ? {
                          borderColor: "color-mix(in srgb, var(--accent, #ef4444) 70%, transparent)",
                          boxShadow:
                            "0 0 32px -6px color-mix(in srgb, var(--accent, #ef4444) 55%, transparent), 0 24px 60px -24px rgba(0,0,0,0.95)",
                        }
                      : undefined
                  }
                >
                <div className="pointer-events-none absolute inset-0 -z-10 overflow-hidden rounded-[22px]" aria-hidden="true">
                  <PromptBarSpark
                    active={settings.effort === "deep"}
                    chargeRef={sparkChargeRef}
                    sparkColor="#905bff"
                    sparkBoost={1}
                  />
                </div>
                <input
                  ref={fileInputRef}
                  type="file"
                  multiple
                  onChange={handleFileSelect}
                  accept=".pdf,.txt,.md,.json,.js,.ts,.tsx,.jsx,.py,.sh,.ps1,.html,.css,.sql,.xml,.yaml,.yml,.log,.csv,.c,.cpp,.h,.java,.go,.rs,.php,.env,image/*"
                  className="hidden"
                />

                {cyber && (
                  <div className="mb-2 flex items-center gap-2 text-xs text-zinc-400">
                    <button type="button" className="flex items-center gap-1 text-red-400" onClick={() => activeWorkspace?.path === activeThread.cyberRoot ? openProject(activeWorkspace, "Security") : void pickLocalFolder("Security")}>
                      <Shield size={14}/> Cyber
                    </button>
                    <span className="truncate">{activeThread.cyberRoot !== activeWorkspace?.path ? "Reopen original project" : settings.provider === "openai" ? "External API · Check for secrets" : ["native","ollama"].includes(settings.provider) ? "Text review · Tools off" : "Switch to Native, Ollama or API"}</span>
                    <button type="button" className="ml-auto" onClick={toggleCyber} aria-label="Leave Cyber"><XIcon className="size-4"/></button>
                  </div>
                )}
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

                {goalPopoverOpen && (
                  <GoalComposerSheet
                    title={goalTitleDraft}
                    criteria={goalCriteriaDraft}
                    verifyCommand={goalVerifyDraft}
                    maxLoops={goalMaxLoopsDraft}
                    activeGoal={activeGoal}
                    onChangeTitle={setGoalTitleDraft}
                    onChangeCriteria={setGoalCriteriaDraft}
                    onChangeVerify={setGoalVerifyDraft}
                    onChangeMaxLoops={setGoalMaxLoopsDraft}
                    onClose={() => setGoalPopoverOpen(false)}
                    onTogglePause={
                      activeGoal
                        ? async () => {
                            const action = activeGoal.status === "paused" ? "resume" : "pause";
                            const r = await fetch("/api/agent/goals", {
                              method: "POST",
                              headers: { "Content-Type": "application/json" },
                              body: JSON.stringify({
                                id: activeGoal.id,
                                action,
                                workspace: activeWorkspace?.path || "",
                              }),
                            }).catch(() => null);
                            if (r?.ok) {
                              const d = await r.json();
                              if (d.goal) setActiveGoal(d.goal as ActiveGoalItem);
                            }
                          }
                        : undefined
                    }
                    onClear={
                      activeGoal
                        ? async () => {
                            const id = activeGoal.id;
                            setActiveGoal(null);
                            activeGoalRef.current = null;
                            await fetch(
                              `/api/agent/goals?workspace=${encodeURIComponent(activeWorkspace?.path || "")}&id=${encodeURIComponent(id)}`,
                              { method: "DELETE" },
                            ).catch(() => {});
                            setGoalPopoverOpen(false);
                          }
                        : undefined
                    }
                    onArmOnly={async () => {
                      const title = goalTitleDraft.trim();
                      if (!title) return;
                      const criteria = goalCriteriaDraft.split("\n").map((s) => s.trim()).filter(Boolean);
                      const r = await fetch("/api/agent/goals", {
                        method: "POST",
                        headers: { "Content-Type": "application/json" },
                        body: JSON.stringify({
                          workspace: activeWorkspace?.path || "",
                          threadId: activeThreadId || "",
                          title,
                          criteria,
                          verifyCommand: goalVerifyDraft.trim(),
                          maxAutoContinues: goalMaxLoopsDraft || 4,
                        }),
                      }).catch(() => null);
                      if (r?.ok) {
                        const d = await r.json();
                        if (d.goal) {
                          setActiveGoal(d.goal as ActiveGoalItem);
                          activeGoalRef.current = d.goal as ActiveGoalItem;
                        }
                        setGoalPopoverOpen(false);
                        showToast("Autonomous goal armed");
                      }
                    }}
                    onStart={async () => {
                      const title = goalTitleDraft.trim();
                      if (!title) return;
                      const criteria = goalCriteriaDraft.split("\n").map((s) => s.trim()).filter(Boolean);
                      const r = await fetch("/api/agent/goals", {
                        method: "POST",
                        headers: { "Content-Type": "application/json" },
                        body: JSON.stringify({
                          workspace: activeWorkspace?.path || "",
                          threadId: activeThreadId || "",
                          title,
                          criteria,
                          verifyCommand: goalVerifyDraft.trim(),
                          maxAutoContinues: goalMaxLoopsDraft || 4,
                        }),
                      }).catch(() => null);
                      if (r?.ok) {
                        const d = await r.json();
                        const created = d.goal as ActiveGoalItem | undefined;
                        if (created) {
                          setActiveGoal(created);
                          activeGoalRef.current = created;
                        }
                        setGoalPopoverOpen(false);
                        goalAutoStopRef.current = false;
                        showToast("Autonomous goal started");
                        void sendMessage({ overrideText: title, overrideGoal: created });
                      }
                    }}
                  />
                )}

                {(() => {
                  if (goalPopoverOpen || slashDismissed) return null;
                  const isSlash = input.startsWith("/") && !input.includes(" ");
                  if (!isSlash) return null;
                  const catalog: SlashCommandItem[] = [
                    {
                      cmd: "/goal",
                      argHint: "<objective>",
                      desc: "Run autonomously with judge & auto-continue",
                      group: "Autonomous & Modes",
                      badge: activeGoal?.status === "active" ? "Active" : "Auto-Judge",
                      keywords: "objetivo meta target autonomous loop",
                      insertText: "/goal ",
                      icon: Target,
                      accent: "text-sky-300",
                    },
                    {
                      cmd: "/plan",
                      argHint: "<task>",
                      desc: "Design a step-by-step plan before editing",
                      group: "Autonomous & Modes",
                      badge: "Plan",
                      keywords: "architecture design steps",
                      insertText: "/plan ",
                      icon: ListChecks,
                      accent: "text-amber-300",
                    },
                    {
                      cmd: "/mcts",
                      argHint: "<task>",
                      desc: "MCTS Tree Search topology (best reasoning path)",
                      group: "Autonomous & Modes",
                      badge: "Topology",
                      keywords: "tree search ucb1 reasoning",
                      insertText: "/mcts ",
                      icon: GitBranch,
                      accent: "text-violet-300",
                    },
                    {
                      cmd: "/tdd",
                      argHint: "<task>",
                      desc: "Red-Green-Refactor test-driven topology",
                      group: "Autonomous & Modes",
                      badge: "Topology",
                      keywords: "tests verify red green refactor",
                      insertText: "/tdd ",
                      icon: FlaskConical,
                      accent: "text-emerald-300",
                    },
                    {
                      cmd: "/swarm",
                      argHint: "[task]",
                      desc: "Open Swarm Studio or run multi-model orchestrator",
                      group: "Autonomous & Modes",
                      badge: "Swarm",
                      keywords: "orchestrator parallel multi model agents",
                      insertText: "/swarm ",
                      icon: Layers,
                      accent: "text-red-300",
                    },
                    {
                      cmd: "/autopilot",
                      argHint: "<task>",
                      desc: "Edit, verify, self-heal loop with failover",
                      group: "Autonomous & Modes",
                      badge: "Topology",
                      keywords: "auto heal verify failover",
                      insertText: "/autopilot ",
                      icon: Zap,
                      accent: "text-orange-300",
                    },
                    {
                      cmd: "/compact",
                      desc: "Compact conversation context to save tokens",
                      group: "Session & Engine",
                      badge: "Action",
                      keywords: "summarize compress memory tokens",
                      icon: Minimize2,
                    },
                    {
                      cmd: "/branch",
                      desc: "Fork conversation from latest checkpoint",
                      group: "Session & Engine",
                      badge: "Action",
                      keywords: "fork split checkpoint",
                      icon: GitPullRequest,
                    },
                    {
                      cmd: "/rag",
                      argHint: "<query>",
                      desc: "Hybrid Code RAG search (BM25 + dense + callers)",
                      group: "Session & Engine",
                      badge: "Code RAG",
                      keywords: "search index context semantic",
                      insertText: "/rag ",
                      icon: Search,
                      accent: "text-cyan-300",
                    },
                    {
                      cmd: "/browser",
                      argHint: "[url]",
                      desc: "Open live AI Chromium browser side panel",
                      group: "Session & Engine",
                      badge: "CDP",
                      keywords: "web chrome edge preview navigate",
                      insertText: "/browser ",
                      icon: Globe,
                      accent: "text-emerald-300",
                    },
                    {
                      cmd: "/selftest",
                      desc: "Run 12-point engine diagnostic self-test",
                      group: "Session & Engine",
                      badge: "Action",
                      keywords: "health check diagnostic benchmark",
                      icon: Activity,
                    },
                    {
                      cmd: "/new",
                      desc: "Start a fresh conversation thread",
                      group: "Session & Engine",
                      badge: "Action",
                      keywords: "chat reset clear thread",
                      icon: Plus,
                    },
                    {
                      cmd: "/fix",
                      desc: "Diagnose and fix an error step by step",
                      group: "Prompts",
                      badge: "Template",
                      prompt: "Diagnose and fix this issue step by step:\n",
                      icon: Bug,
                    },
                    {
                      cmd: "/review",
                      desc: "Code review for bugs, edge cases & perf",
                      group: "Prompts",
                      badge: "Template",
                      prompt: "Review this code for bugs, edge cases, and performance bottlenecks, with concise fixes:\n",
                      icon: FileCode2,
                    },
                    {
                      cmd: "/refactor",
                      desc: "Cleanly simplify structure without changing behavior",
                      group: "Prompts",
                      badge: "Template",
                      prompt: "Refactor this code to be cleaner and more maintainable while preserving exact behavior:\n",
                      icon: RefreshCw,
                    },
                    {
                      cmd: "/test",
                      desc: "Write focused unit tests & edge cases",
                      group: "Prompts",
                      badge: "Template",
                      prompt: "Write concise, high-signal unit tests covering the main paths and edge cases for:\n",
                      icon: Wrench,
                    },
                    {
                      cmd: "/explain",
                      desc: "Explain a file or concept clearly",
                      group: "Prompts",
                      badge: "Template",
                      prompt: "Explain clearly and concisely how this works:\n",
                      icon: BookOpen,
                    },
                    {
                      cmd: "/summary",
                      desc: "Summarize a document, PDF or repository",
                      group: "Prompts",
                      badge: "Template",
                      prompt: "Summarize the key points and structure of the attached document or project:\n",
                      icon: Sparkles,
                    },
                    {
                      cmd: "/video",
                      argHint: "<prompt>",
                      desc: "Generate local video via Wan 2.2 5B (ComfyUI)",
                      group: "Prompts",
                      badge: "Media",
                      insertText: "/video ",
                      icon: Film,
                    },
                    ...(showCyberSuite
                      ? [
                          {
                            cmd: "/audit",
                            desc: "Security audit for vulnerabilities & fixes",
                            group: "Prompts" as const,
                            badge: "Security",
                            prompt:
                              "Perform a thorough security audit of the attached code or active project. List concrete vulnerabilities, severity, and exact fixes:\n",
                            icon: ShieldAlert,
                            accent: "text-red-400",
                          },
                        ]
                      : []),
                    ...savedPrompts.map((sp) => ({
                      cmd: sp.cmd,
                      desc: sp.desc,
                      group: "Saved" as const,
                      badge: "Saved",
                      prompt: sp.prompt,
                      icon: Bookmark,
                    })),
                  ];
                  const q = input.toLowerCase().replace(/^\/+/, "");
                  const matches = !q
                    ? catalog
                    : catalog.filter((s) =>
                        `${s.cmd} ${s.desc} ${s.keywords || ""} ${s.group}`
                          .toLowerCase()
                          .includes(q),
                      );
                  if (matches.length === 0) return null;
                  const safeIdx = Math.min(slashIdx, matches.length - 1);
                  const executeSlashItem = (item: SlashCommandItem) => {
                    if (item.cmd === "/goal") {
                      setInput("");
                      if (activeGoal) {
                        setGoalTitleDraft(activeGoal.title);
                        setGoalCriteriaDraft(activeGoal.criteria.map((c) => c.text).join("\n"));
                        setGoalVerifyDraft(activeGoal.verifyCommand || "");
                        setGoalMaxLoopsDraft(activeGoal.maxAutoContinues || 4);
                      } else {
                        setGoalTitleDraft("");
                        setGoalCriteriaDraft("");
                        setGoalVerifyDraft("");
                        setGoalMaxLoopsDraft(4);
                      }
                      setGoalPopoverOpen(true);
                      return;
                    }
                    if (item.cmd === "/compact") {
                      setInput("");
                      void compactActiveThread();
                      return;
                    }
                    if (item.cmd === "/branch") {
                      setInput("");
                      if (activeThread && activeThread.messages.length > 0) {
                        forkAtMessage(activeThread.messages.length - 1);
                      } else {
                        showToast("No messages to branch yet");
                      }
                      return;
                    }
                    if (item.cmd === "/selftest") {
                      setInput("");
                      showToast("Running 12-point engine self-test…");
                      void fetch("/api/agent/engine/selftest")
                        .then((r) => (r.ok ? r.json() : null))
                        .then((d) => {
                          const rep = d?.report;
                          if (rep) {
                            const passed = Array.isArray(rep.checks)
                              ? rep.checks.filter((c: any) => c.passed).length
                              : 0;
                            const total = Array.isArray(rep.checks) ? rep.checks.length : 12;
                            showToast(`Self-test: ${passed}/${total} passed · ${rep.durationMs ?? 0}ms`);
                          } else {
                            showToast("Self-test failed to respond");
                          }
                        })
                        .catch(() => showToast("Self-test failed"));
                      return;
                    }
                    if (item.cmd === "/new") {
                      setInput("");
                      createNewThread();
                      return;
                    }
                    if (item.cmd === "/swarm") {
                      setInput("");
                      openSwarmPane();
                      return;
                    }
                    if (item.cmd === "/browser") {
                      setInput("");
                      if (activeWorkspace) openProject(activeWorkspace, "Browser");
                      else setWebDrawerOpen(true);
                      return;
                    }
                    if (item.cmd === "/mcts" || item.cmd === "/tdd" || item.cmd === "/autopilot") {
                      const nextMode = item.cmd.slice(1) as ExecutionMode;
                      setOrchConfig((prev) => ({ ...prev, mode: nextMode }));
                      setInput("");
                      showToast(`Mode: ${nextMode.toUpperCase()}`);
                      textareaRef.current?.focus();
                      return;
                    }
                    if (item.prompt) {
                      setInput(item.prompt);
                      textareaRef.current?.focus();
                      return;
                    }
                    setInput(item.insertText || `${item.cmd} `);
                    textareaRef.current?.focus();
                  };
                  return (
                    <SlashCommandPalette
                      items={matches}
                      activeIndex={safeIdx}
                      query={input}
                      activeGoal={activeGoal}
                      onHover={setSlashIdx}
                      onSelect={executeSlashItem}
                    />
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
                    if (settings.effort === "deep") {
                      sparkChargeRef.current = Math.min(1, sparkChargeRef.current + 0.38);
                    }
                    setMentionIdx(0);
                    setSlashIdx(0);
                    setSlashDismissed(false);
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
                    if (!goalPopoverOpen && !slashDismissed && input.startsWith("/") && !input.includes(" ")) {
                      const slashCatalog = [
                        { cmd: "/goal", arg: true, desc: "Run autonomously with judge & auto-continue", keywords: "objetivo meta target autonomous loop", group: "Autonomous & Modes" },
                        { cmd: "/plan", arg: true, desc: "Design a step-by-step plan before editing", keywords: "architecture design steps", group: "Autonomous & Modes" },
                        { cmd: "/mcts", arg: true, desc: "MCTS Tree Search topology", keywords: "tree search ucb1 reasoning", group: "Autonomous & Modes" },
                        { cmd: "/tdd", arg: true, desc: "Red-Green-Refactor test-driven topology", keywords: "tests verify red green refactor", group: "Autonomous & Modes" },
                        { cmd: "/swarm", arg: true, desc: "Open Swarm Studio or run multi-model orchestrator", keywords: "orchestrator parallel multi model agents", group: "Autonomous & Modes" },
                        { cmd: "/autopilot", arg: true, desc: "Edit, verify, self-heal loop", keywords: "auto heal verify failover", group: "Autonomous & Modes" },
                        { cmd: "/compact", arg: false, desc: "Compact conversation context", keywords: "summarize compress memory tokens", group: "Session & Engine" },
                        { cmd: "/branch", arg: false, desc: "Fork conversation from latest checkpoint", keywords: "fork split checkpoint", group: "Session & Engine" },
                        { cmd: "/rag", arg: true, desc: "Hybrid Code RAG search", keywords: "search index context semantic", group: "Session & Engine" },
                        { cmd: "/browser", arg: true, desc: "Open live AI Chromium browser", keywords: "web chrome edge preview navigate", group: "Session & Engine" },
                        { cmd: "/selftest", arg: false, desc: "Run 12-point engine self-test", keywords: "health check diagnostic benchmark", group: "Session & Engine" },
                        { cmd: "/new", arg: false, desc: "Start a fresh conversation", keywords: "chat reset clear thread", group: "Session & Engine" },
                        { cmd: "/fix", arg: false, prompt: "Diagnose and fix this issue step by step:\n", desc: "Debug and fix", keywords: "", group: "Prompts" },
                        { cmd: "/review", arg: false, prompt: "Review this code for bugs, edge cases, and performance bottlenecks, with concise fixes:\n", desc: "Code review", keywords: "", group: "Prompts" },
                        { cmd: "/refactor", arg: false, prompt: "Refactor this code to be cleaner and more maintainable while preserving exact behavior:\n", desc: "Refactor", keywords: "", group: "Prompts" },
                        { cmd: "/test", arg: false, prompt: "Write concise, high-signal unit tests covering the main paths and edge cases for:\n", desc: "Unit tests", keywords: "", group: "Prompts" },
                        { cmd: "/explain", arg: false, prompt: "Explain clearly and concisely how this works:\n", desc: "Explain", keywords: "", group: "Prompts" },
                        { cmd: "/summary", arg: false, prompt: "Summarize the key points and structure of the attached document or project:\n", desc: "Summarize", keywords: "", group: "Prompts" },
                        { cmd: "/video", arg: true, desc: "Generate video", keywords: "comfyui wan", group: "Prompts" },
                        ...(showCyberSuite
                          ? [{ cmd: "/audit", arg: false, prompt: "Perform a thorough security audit of the attached code or active project. List concrete vulnerabilities, severity, and exact fixes:\n", desc: "Security audit", keywords: "", group: "Prompts" }]
                          : []),
                        ...savedPrompts.map((sp) => ({ cmd: sp.cmd, arg: false, prompt: sp.prompt, desc: sp.desc, keywords: "", group: "Saved" })),
                      ];
                      const q = input.toLowerCase().replace(/^\/+/, "");
                      const hits = !q
                        ? slashCatalog
                        : slashCatalog.filter((s) => `${s.cmd} ${s.desc} ${s.keywords} ${s.group}`.toLowerCase().includes(q));
                      if (hits.length > 0) {
                        const active = hits[Math.min(slashIdx, hits.length - 1)];
                        if (e.key === "ArrowDown") {
                          e.preventDefault();
                          setSlashIdx((i) => (i + 1) % hits.length);
                          return;
                        }
                        if (e.key === "ArrowUp") {
                          e.preventDefault();
                          setSlashIdx((i) => (i - 1 + hits.length) % hits.length);
                          return;
                        }
                        if (e.key === "Escape") {
                          e.preventDefault();
                          setSlashDismissed(true);
                          return;
                        }
                        if (e.key === "Tab") {
                          e.preventDefault();
                          setInput("prompt" in active && active.prompt ? active.prompt : `${active.cmd} `);
                          return;
                        }
                        if (e.key === "Enter" && !e.shiftKey) {
                          e.preventDefault();
                          if (active.cmd === "/goal") {
                            setInput("");
                            if (activeGoal) {
                              setGoalTitleDraft(activeGoal.title);
                              setGoalCriteriaDraft(activeGoal.criteria.map((c) => c.text).join("\n"));
                              setGoalVerifyDraft(activeGoal.verifyCommand || "");
                              setGoalMaxLoopsDraft(activeGoal.maxAutoContinues || 4);
                            } else {
                              setGoalTitleDraft("");
                              setGoalCriteriaDraft("");
                              setGoalVerifyDraft("");
                              setGoalMaxLoopsDraft(4);
                            }
                            setGoalPopoverOpen(true);
                          } else if (active.cmd === "/compact" || active.cmd === "/new" || active.cmd === "/branch" || active.cmd === "/selftest" || active.cmd === "/swarm" || active.cmd === "/browser") {
                            if (active.cmd === "/compact") { setInput(""); void compactActiveThread(); }
                            else if (active.cmd === "/new") { setInput(""); createNewThread(); }
                            else if (active.cmd === "/branch") {
                              setInput("");
                              if (activeThread && activeThread.messages.length > 0) forkAtMessage(activeThread.messages.length - 1);
                              else showToast("No messages to branch yet");
                            } else if (active.cmd === "/selftest") {
                              setInput("");
                              showToast("Running 12-point engine self-test…");
                              void fetch("/api/agent/engine/selftest")
                                .then((r) => (r.ok ? r.json() : null))
                                .then((d) => {
                                  const rep = d?.report;
                                  if (rep) {
                                    const passed = Array.isArray(rep.checks) ? rep.checks.filter((c: any) => c.passed).length : 0;
                                    const total = Array.isArray(rep.checks) ? rep.checks.length : 12;
                                    showToast(`Self-test: ${passed}/${total} passed · ${rep.durationMs ?? 0}ms`);
                                  } else showToast("Self-test failed to respond");
                                })
                                .catch(() => showToast("Self-test failed"));
                            } else if (active.cmd === "/swarm") { setInput(""); openSwarmPane(); }
                            else if (active.cmd === "/browser") {
                              setInput("");
                              if (activeWorkspace) openProject(activeWorkspace, "Browser");
                              else setWebDrawerOpen(true);
                            }
                          } else if (active.cmd === "/mcts" || active.cmd === "/tdd" || active.cmd === "/autopilot") {
                            const nextMode = active.cmd.slice(1) as ExecutionMode;
                            setOrchConfig((prev) => ({ ...prev, mode: nextMode }));
                            setInput("");
                            showToast(`Mode: ${nextMode.toUpperCase()}`);
                          } else if ("prompt" in active && active.prompt) {
                            setInput(active.prompt);
                          } else {
                            setInput(`${active.cmd} `);
                          }
                          return;
                        }
                      }
                    }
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
                          if (["native", "ollama", "openai"].includes(settings.provider) && !cyber) {
                            void sendLiveSteer(text);
                          } else {
                            setQueuedMessages((prev) => [...prev, text]);
                            setInput("");
                            if (textareaRef.current) textareaRef.current.style.height = "auto";
                            showToast("Queued — will send when ready");
                          }
                        }
                      } else {
                        goalAutoStopRef.current = false;
                        sendMessage();
                      }
                    }
                  }}
                  placeholder={isStreaming ? (["native", "ollama", "openai"].includes(settings.provider) && !cyber ? "Steer agent live (Enter) or use Queue…" : "Type next message to queue…") : cyber ? "Review evidence or plan remediation…" : "Ask anything, or type / for shortcuts…"}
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
                      <PlusIcon className="pb-plus-rot size-4" data-on={plusMenuOpen ? "" : undefined} />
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

                        {showCyberSuite && (
                          <button type="button" onClick={toggleCyber} aria-pressed={cyber}
                            className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-left text-[12.5px] font-medium text-zinc-100 hover:bg-white/[0.07] cursor-pointer">
                            <Shield className="size-4 text-red-400" /> {cyber ? "Leave Crypton Cyber" : "Crypton Cyber"}
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => {
                            if (!compareMode && models.length < 2) {
                              showToast("Install or connect at least 2 models to use Arena comparison");
                              setPlusMenuOpen(false);
                              return;
                            }
                            if (cyber) createNewThread(); setCompareMode(cyber || !compareMode);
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
                            if (cyber) return showToast("Web search is off in Cyber"); setWebSearch((v) => !v);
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
                    onOpenSettings={() => {
                      setSettingsInitialPage("providers");
                      setSettingsOpen(true);
                    }}
                    onOpenConnectProvider={() => setConnectModal({ open: true, step: 1 })}
                    onRunInTerminal={runInTerminal}
                    savedProfiles={savedProfiles}
                    activeBaseUrl={settings.baseUrl}
                    onSelectProfile={(prof) => {
                      const next: Settings = {
                        ...settings,
                        provider: "openai",
                        autoModel: false,
                        baseUrl: prof.baseUrl,
                        apiKey: prof.apiKey,
                      };
                      setSettings(next);
                      void fetchModels(next);
                      showToast(`Switched to ${prof.label}`);
                    }}
                    openFrontierToken={openFrontierToken}
                    onSelect={(name) =>
                      setSettings((prev) => ({ ...prev, autoModel: false, selectedModel: name }))
                    }
                    onRefresh={() => void fetchModels()}
                  />

                  {!cyber && !compareMode && (
                    <OrchestratorSelector
                      config={orchConfig}
                      onChange={setOrchConfig}
                      cliProviders={cliProviders}
                      savedProfiles={savedProfiles}
                      localModels={models}
                      currentProvider={settings.provider}
                      currentModel={settings.selectedModel}
                      currentBaseUrl={settings.baseUrl}
                      currentApiKey={settings.apiKey}
                      onOpenSwarm={openSwarmPane}
                    />
                  )}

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

                  <PromptBarEffort
                    options={[
                      { key: "fast", label: "Fast" },
                      { key: "balanced", label: "Balanced" },
                      { key: "deep", label: "Deep" },
                    ]}
                    value={settings.effort || "balanced"}
                    onChange={(k) => applyEffort(k as EffortLevel)}
                    sparkColor="#905bff"
                  />

                  <div className="min-w-2 flex-1" />

                  {/* Compact Local Permissions icon button */}
                  <div ref={approvalMenuRef} className="relative">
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

                  <VoicePill
                    accentColor="var(--accent, #ff4d42)"
                    iconColor="#a1a1aa"
                    background="#1c1c1e"
                    size={32}
                    shape="pill"
                    mode="auto"
                    reactive="mic"
                    showTime
                    waveform
                    slideToCancel
                    ariaLabel={isListening ? "Stop dictation" : "Voice input"}
                    onStart={() => {
                      if (!isListening) toggleVoice();
                    }}
                    onStop={() => {
                      if (recognitionRef.current) {
                        recognitionRef.current.stop();
                      }
                      setIsListening(false);
                    }}
                  />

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
                          onCompact={() => void compactActiveThread()}
                        />
                      );
                    })()}

                  {isStreaming && input.trim().length > 0 && !cyber && (
                    <div className="flex shrink-0 items-center gap-1">
                      {["native", "ollama", "openai"].includes(settings.provider) && (
                        <button
                          type="button"
                          onClick={() => void sendLiveSteer()}
                          title="Inject correction into running turn immediately"
                          className="inline-flex items-center gap-1 rounded-md bg-amber-500/20 px-2 py-1 text-[11px] font-medium text-amber-200 hover:bg-amber-500/30 cursor-pointer"
                        >
                          <Compass className="size-3" />
                          Steer
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => {
                          const text = input.trim();
                          if (text) {
                            setQueuedMessages((prev) => [...prev, text]);
                            setInput("");
                            if (textareaRef.current) textareaRef.current.style.height = "auto";
                            showToast("Queued — will send when ready");
                          }
                        }}
                        title="Queue as next turn"
                        className="rounded-md bg-white/[0.08] px-2 py-1 text-[11px] text-zinc-200 hover:bg-white/[0.14] cursor-pointer"
                      >
                        Queue
                      </button>
                    </div>
                  )}

                  {(() => {
                    const canSend = (input.trim().length > 0 || attachments.length > 0) && ollamaOnline;
                    const armed = isStreaming || canSend;
                    return (
                      <button
                        type="button"
                        disabled={!armed}
                        aria-label={isStreaming ? "Stop" : "Send"}
                        data-armed={armed ? "" : undefined}
                        data-busy={isStreaming ? "" : undefined}
                        data-pressed={sendPressed ? "" : undefined}
                        className="pb-send-tile"
                        onMouseDown={(e) => e.preventDefault()}
                        onPointerDown={(e) => {
                          if (e.button === 0 && armed) setSendPressed(true);
                        }}
                        onPointerUp={() => setSendPressed(false)}
                        onPointerCancel={() => setSendPressed(false)}
                        onPointerLeave={() => setSendPressed(false)}
                        onClick={() => {
                          if (isStreaming) {
                            goalAutoStopRef.current = true;
                            abortRef.current?.abort();
                          } else {
                            goalAutoStopRef.current = false;
                            sendMessage();
                          }
                        }}
                      >
                        <SendGlyph busy={isStreaming} morphDuration={240} squash={0.12} tilt={8} />
                      </button>
                    );
                  })()}
                </div>
              </div>
                );
                return showSnowCap ? (
                  <div className="group/snow relative w-full">
                    <SnowCap block theme="dark" radius={22} className="w-full">
                      {composerBox}
                    </SnowCap>
                    <button
                      type="button"
                      onClick={() => setShowSnowCap(false)}
                      aria-label="Hide snow effect"
                      title="Hide snow effect"
                      className="absolute -top-2.5 right-3 z-20 flex size-5 items-center justify-center rounded-full border border-white/[0.15] bg-[#141418]/90 text-zinc-400 opacity-70 shadow-md transition-all hover:border-white/30 hover:bg-[#1e1e24] hover:text-white group-hover/snow:opacity-100 cursor-pointer"
                    >
                      <XIcon className="size-3" />
                    </button>
                  </div>
                ) : (
                  composerBox
                );
              })()}
              </div>
            </div>
          );

          if (isEmpty) {
            return (
              <Welcome
                cyber={cyber}
                showCyberSuite={showCyberSuite}
                domains={cyberDomains}
                profile={showCyberSuite ? studioProfile : "code"}
                specialization={showCyberSuite ? activeCyberSpec.id : "code-general"}
                onChangeProfile={handleProfileChange}
                onChangeSpecialization={setStudioSpec}
                prompt={promptBar}
                onPrompt={(value) => {
                  setInput(value);
                  textareaRef.current?.focus();
                }}
              />
            );
          }

          const branchRootId = activeThread.parentThreadId || activeThread.id;
          const siblingBranches = threads.filter((t) => t.parentThreadId === branchRootId && t.id !== activeThread.id);
          const parentThread = activeThread.parentThreadId ? threads.find((t) => t.id === activeThread.parentThreadId) : undefined;
          const showBranchBar = Boolean(parentThread || siblingBranches.length > 0);
          return (
            <>
              {showBranchBar && (
                <div className="mx-auto flex w-full max-w-[740px] flex-wrap items-center gap-2 px-4 pb-1 pt-2 text-[11px] text-zinc-400">
                  <GitForkIcon className="size-3.5 text-zinc-500" />
                  {parentThread && (
                    <button
                      type="button"
                      onClick={() => setActiveThreadId(parentThread.id)}
                      className="rounded-md bg-white/[0.04] px-2 py-0.5 text-zinc-300 hover:bg-white/[0.09] hover:text-white cursor-pointer"
                    >
                      ← Parent: {parentThread.title.slice(0, 26)}
                    </button>
                  )}
                  {siblingBranches.slice(0, 4).map((b) => (
                    <button
                      key={b.id}
                      type="button"
                      onClick={() => setActiveThreadId(b.id)}
                      className="rounded-md bg-white/[0.04] px-2 py-0.5 text-zinc-400 hover:bg-white/[0.09] hover:text-white cursor-pointer"
                    >
                      Branch {b.branchIndex || ""}: {b.title.slice(0, 20)}
                    </button>
                  ))}
                </div>
              )}
              <Conversation key={activeThread.id} messages={activeThread.messages}>
                {(msg, idx) => {
                  const isLastAssistant =
                    msg.role === "assistant" && idx === activeThread.messages.length - 1;
                  const isGeneratingThis = isLastAssistant && msg.id === streamingId;

                  if (msg.role === "user") {
                    return (
                      <div key={msg.id} data-msg-id={msg.id} className="group/user flex flex-col items-end gap-1">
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
                                    onRunCommand={runInTerminal}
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
                    <BubbleGroup key={msg.id} data-msg-id={msg.id} className="gap-2">
                      {/* Borderless Kashy-style Trace lines above bubbles */}
                      <Trace className="max-w-[82%]">
                        {msg.reasoning && (
                          <ThoughtLine
                            working={isGeneratingThis && !msg.content}
                            steps={msg.reasoning
                              .split(/\n{2,}|\n(?=[-*•]|\d+\.)/)
                              .map((s) => s.trim())
                              .filter(Boolean)}
                            label="Thinking…"
                            doneLabel="Thought for"
                            glyph="sparkle"
                            color="rgba(228, 228, 231, 0.88)"
                            glyphColor="var(--accent, #ff4d42)"
                            fontSize={13}
                            elapsed={
                              !isGeneratingThis && msg.thoughtTime
                                ? parseFloat(msg.thoughtTime)
                                : undefined
                            }
                            collapsible
                            collapseOnSettle
                            showTimer
                          />
                        )}

                        {msg.agentSteps && msg.agentSteps.length > 0 && (
                          <AgentActivity
                            steps={msg.agentSteps}
                            live={isGeneratingThis}
                            thoughtTime={msg.thoughtTime}
                            defaultOpen={isGeneratingThis}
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
                            onViewDiff={
                              activeWorkspace
                                ? () => {
                                    setGitSubTab("changes");
                                    openProject(activeWorkspace, "Git");
                                  }
                                : undefined
                            }
                            onRunTests={
                              !isStreaming && activeWorkspace
                                ? () =>
                                    void sendMessage(
                                      "Run the relevant tests or build check for the files changed above and report the results.",
                                    )
                                : undefined
                            }
                            onOpenFile={(path, line) => {
                              const normPath = path.replace(/\\/g, "/");
                              const wsPath = activeWorkspace?.path?.replace(/\\/g, "/").replace(/\/+$/, "");
                              const isAbs = /^[a-zA-Z]:\//.test(normPath) || normPath.startsWith("/");
                              if (wsPath && !isAbs) {
                                openCodeInPane(path, line);
                                return;
                              }
                              if (wsPath && normPath.toLowerCase().startsWith(`${wsPath.toLowerCase()}/`)) {
                                const rel = normPath.slice(wsPath.length + 1);
                                openCodeInPane(rel, line);
                                return;
                              }
                              if (isAbs) {
                                void fetch("/api/open-path", {
                                  method: "POST",
                                  headers: { "Content-Type": "application/json" },
                                  body: JSON.stringify({ path, reveal: false }),
                                });
                              } else if (activeWorkspace) {
                                openCodeInPane(path, line);
                              }
                            }}
                            onRevealPath={(path) => {
                              void fetch("/api/open-path", {
                                method: "POST",
                                headers: { "Content-Type": "application/json" },
                                body: JSON.stringify({ path, reveal: true }),
                              });
                            }}
                            onOpenWeb={(url) => openWebInPane(url)}
                          />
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

                      </Trace>

                      {/* Assistant message bubbles */}
                      {msg.generatedVideo ? (
                        <VideoGenCard
                          prompt={msg.generatedVideo.prompt}
                          url={msg.generatedVideo.url}
                          filename={msg.generatedVideo.filename}
                          status={msg.generatedVideo.status}
                          progress={msg.generatedVideo.progress}
                          step={msg.generatedVideo.step}
                          maxSteps={msg.generatedVideo.maxSteps}
                          stage={msg.generatedVideo.stage}
                          error={msg.generatedVideo.error}
                        />
                      ) : msg.generatedImage ? (
                        <ImageGenLoader
                          prompt={msg.generatedImage.prompt}
                          imageUrl={msg.generatedImage.url}
                          loading={msg.generatedImage.loading}
                          error={msg.generatedImage.error}
                        />
                      ) : (
                        <>
                          {isGeneratingThis &&
                            !(/\.(?:png|jpe?g|webp|gif)\b/i.test(msg.content)) &&
                            (msg.agentSteps?.some((s) =>
                              s.tool === "generate_image" || s.tool === "invoke_subagent",
                            ) ||
                              /\b(?:genera(?:me)?|crea(?:me)?|dibuja(?:me)?|haz(?:me)?|generate|draw|create)\b.*\b(?:imagen|foto|ilustraci|dibujo|image|picture|photo|logo)\b/i.test(
                                activeThread.messages[idx - 1]?.content || "",
                              )) && (
                              <ImageGenLoader
                                prompt={activeThread.messages[idx - 1]?.content || "Generating image…"}
                                loading
                              />
                            )}
                          {isGeneratingThis && !msg.content ? (
                        <div className="py-1">
                          <LatticeLoader
                            status="working"
                            pattern="orbit"
                            grid={3}
                            shape="round"
                            cellSize={5}
                            gap={2}
                            fontSize={13}
                            color="rgba(244, 244, 245, 0.9)"
                            doneColor="#22c55e"
                            errorColor="#ef4444"
                            glow
                            showTimer
                            label={
                              msg.searchingWeb
                                ? "Searching the web"
                                : msg.agentSteps && msg.agentSteps.length > 0
                                  ? msg.agentSteps.some((step) => step.status === "pending_approval")
                                    ? "Waiting for approval"
                                    : "Working on your request"
                                  : "Generating response"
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
                                  onRunCommand={runInTerminal}
                                />
                              </BubbleContent>
                            </Bubble>
                          ))}
                        </div>
                      )}
                        </>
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

                      {isLastAssistant &&
                        !isStreaming &&
                        msg.followups &&
                        msg.followups.length > 0 && (
                          <div className="mt-1.5 flex flex-wrap gap-1.5">
                            {msg.followups.map((fu) => (
                              <button
                                key={fu.label}
                                type="button"
                                onClick={() => void sendMessage(fu.prompt)}
                                className="inline-flex items-center gap-1.5 rounded-full border border-white/[0.1] bg-white/[0.03] px-3 py-1 text-[11.5px] text-zinc-300 transition-colors hover:border-white/25 hover:bg-white/[0.08] hover:text-white cursor-pointer"
                              >
                                <span
                                  className="size-1.5 rounded-full"
                                  style={{ background: "var(--accent, #ff5b50)" }}
                                />
                                {fu.label}
                              </button>
                            ))}
                          </div>
                        )}

                      {/* Clean T3-inspired message action bar */}
                      {!isGeneratingThis && msg.content && (
                        <div className="mt-1 flex flex-wrap items-center gap-0.5 border-t border-white/[0.045] pt-1.5 text-zinc-500">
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
                            onClick={() => forkAtMessage(idx)}
                            title="Branch conversation from this response"
                            className="interactive rounded-md p-1.5 hover:bg-white/[0.06] hover:text-fg cursor-pointer"
                          >
                            <GitForkIcon className="size-3.5" />
                          </button>
                          <button
                            type="button"
                            disabled={isStreaming}
                            onClick={() => {
                              const prevUser = activeThread.messages[idx - 1];
                              if (prevUser?.role === "user") {
                                void sendMessage({ overrideText: prevUser.content, replaceFromIndex: idx });
                              }
                            }}
                            title="Regenerate"
                            className="interactive rounded-md p-1.5 hover:bg-white/[0.06] hover:text-fg disabled:opacity-40 cursor-pointer"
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
                                  void sendMessage({
                                    overrideText: prevUser.content,
                                    overrideModel: nextModel,
                                    replaceFromIndex: idx,
                                  });
                                }
                              }}
                              title="Re-run this prompt with another model"
                              className="w-[112px] max-w-[116px] truncate rounded-md bg-transparent px-1.5 py-1 text-[11px] text-zinc-500 outline-none transition-colors hover:bg-white/[0.05] hover:text-zinc-200 cursor-pointer"
                            >
                              <option value="" className="bg-[#141418] text-zinc-400">
                                Switch model…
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
                              className="interactive rounded-md px-2 py-1 text-[11px] text-zinc-500 hover:bg-white/[0.05] hover:text-zinc-200 cursor-pointer"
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

                          <span className="ml-auto inline-flex items-center gap-1.5 font-mono text-[10.5px] text-zinc-500">
                            {msg.model && (
                              <span className="text-zinc-400">
                                {msg.model.split("/").pop()}
                              </span>
                            )}
                            {msg.contextSize ? (
                              <span>· {msg.contextSize / 1024}K</span>
                            ) : null}
                            {msg.stats?.tokPerSec && <span>· {msg.stats.tokPerSec} tok/s</span>}
                            {msg.stats?.ttft && <span>· {msg.stats.ttft}</span>}
                            {msg.claimVerification && (
                              <span
                                title={
                                  msg.claimVerification.issues?.length
                                    ? msg.claimVerification.issues.map((i) => `${i.kind}: ${i.detail}`).join("\n")
                                    : msg.claimVerification.summary || "Claims verified"
                                }
                                className={cn(
                                  "ml-1 rounded px-1 py-0.5 font-mono text-[10px]",
                                  msg.claimVerification.verified
                                    ? "text-emerald-400/90"
                                    : "text-amber-300/90",
                                )}
                              >
                                · {msg.claimVerification.verified ? `Verified ${msg.claimVerification.score}%` : `Verify ${msg.claimVerification.score}%`}
                              </span>
                            )}
                          </span>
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
            pendingCommand={pendingTermCmd}
            onCommandSent={(id) => setPendingTermCmd((cur) => (cur?.id === id ? null : cur))}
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
            showCyberSuite={showCyberSuite}
            initialGitSubTab={gitSubTab}
            defaultDiffLayout={diffLayout}
            onDockTerminal={() => {
              setPanelOpen(false);
              setBottomTerminalOpen(true);
            }}
            onOpenWorkspace={(item) => {
              openProject(item, "Code");
              setWorkspaces((prev) => [item, ...prev.filter((w) => w.path !== item.path)].slice(0, 8));
              showToast(`Opened worktree: ${item.name}`);
            }}
            onCyberDraft={(text) => startCyber(activeWorkspace, text)}
            onPromptChat={(text) => {
              setInput(text);
              textareaRef.current?.focus();
            }}
            onOpenWeb={(url, title) => openWebInPane(url, title)}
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
            revealCode={revealCode}
            webTarget={webTarget}
            cdpSyncSeq={cdpSyncSeq}
            activeSwarmRun={activeSwarmRun}
            onSelectSwarmRun={setActiveSwarmRun}
          />
        </Suspense>
      )}

      {!activeWorkspace && webDrawerOpen && (
        <aside
          aria-label="Live browser preview"
          className="work-panel relative flex h-full shrink-0 flex-col border-l border-white/[0.08] bg-[#0a0a0d]"
          style={{ width: webDrawerWidth }}
        >
          <div
            role="separator"
            aria-label="Resize preview panel"
            className="work-grip"
            onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
            onPointerMove={(e) => {
              if (e.currentTarget.hasPointerCapture(e.pointerId)) {
                setWebDrawerWidth(
                  Math.max(360, Math.min(window.innerWidth * 0.65, window.innerWidth - e.clientX)),
                );
              }
            }}
          />
          <WebPreviewPane
            standalone
            incoming={webTarget}
            showCyberSuite={showCyberSuite}
            cdpSyncSeq={cdpSyncSeq}
            onClose={() => setWebDrawerOpen(false)}
          />
        </aside>
      )}

      {!activeWorkspace && swarmDrawerOpen && (
        <aside
          aria-label="Swarm Studio"
          className="work-panel relative flex h-full shrink-0 flex-col border-l border-white/[0.08] bg-[#0a0a0d]"
          style={{ width: webDrawerWidth }}
        >
          <div
            role="separator"
            aria-label="Resize swarm panel"
            className="work-grip"
            onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
            onPointerMove={(e) => {
              if (e.currentTarget.hasPointerCapture(e.pointerId)) {
                setWebDrawerWidth(
                  Math.max(360, Math.min(window.innerWidth * 0.65, window.innerWidth - e.clientX)),
                );
              }
            }}
          />
          <SwarmPanel
            standalone
            activeRun={activeSwarmRun}
            onSelectRun={setActiveSwarmRun}
            onClose={() => setSwarmDrawerOpen(false)}
          />
        </aside>
      )}

      {settingsOpen && (
        <Preferences
          initialPage={settingsInitialPage}
          notice={toasts.at(-1)?.text}
          version={updateInfo?.currentVersion}
          onResetDefaults={() => {
            setFontSize("normal");
            setAmbientMotion(true);
            setShowSnowCap(true);
            setSoundOnDone(false);
            setDesktopNotifications(false);
            setInAppToasts(true);
            setConfirmDeleteThread(true);
            setVoiceLang("");
            setAutoSpeak(false);
            setDiffLayout("unified");
            setAutoVerify(false);
            setAutoCompact(true);
            setAutoCheckpoint(true);
            setApprovalMode("ask");
            setMaxAgentSteps(10);
            setSettings((prev) => ({ ...prev, accent: "Ember", effort: "balanced", numCtx: 8192, temperature: 0.7 }));
            showToast("Restored default preferences");
          }}
          onClose={() => {
            setSettingsOpen(false);
            if (settings.provider === "openai") void fetchModels(settings);
          }}
        >
          {buildSettingsPages({
            desktopNotifications,
            onToggleDesktopNotifications: (next) => {
              if (next && typeof window !== "undefined" && "Notification" in window && Notification.permission === "default") {
                void Notification.requestPermission().then((perm) => {
                  setDesktopNotifications(perm === "granted");
                  showToast(perm === "granted" ? "Desktop alerts enabled" : "Notification permission denied");
                });
              } else {
                setDesktopNotifications(next);
              }
            },
            inAppToasts,
            onToggleInAppToasts: setInAppToasts,
            soundOnDone,
            onToggleSoundOnDone: setSoundOnDone,
            sidebarGroupBy,
            onChangeSidebarGroupBy: setSidebarGroupBy,
            sidebarSortBy,
            onChangeSidebarSortBy: setSidebarSortBy,
            confirmDeleteThread,
            onToggleConfirmDeleteThread: setConfirmDeleteThread,
            accent: settings.accent,
            onChangeAccent: (accent) => setSettings((prev) => ({ ...prev, accent })),
            fontSize,
            onChangeFontSize: setFontSize,
            ambientMotion,
            onToggleAmbientMotion: setAmbientMotion,
            showSnowCap,
            onToggleSnowCap: setShowSnowCap,
            wallpaper,
            onChangeWallpaper: setWallpaper,
            wallpaperOpacity,
            onChangeWallpaperOpacity: setWallpaperOpacity,
            wallpaperBlur,
            onChangeWallpaperBlur: setWallpaperBlur,
            voiceLang,
            onChangeVoiceLang: setVoiceLang,
            autoSpeak,
            onToggleAutoSpeak: setAutoSpeak,
            provider: settings.provider,
            baseUrl: settings.baseUrl,
            apiKey: settings.apiKey,
            onChangeBaseUrl: (url) =>
              setSettings((prev) => ({
                ...prev,
                baseUrl: url,
                apiKey: getSavedApiKey(url) || prev.apiKey,
              })),
            onChangeApiKey: (val) => {
              saveApiKeyForUrl(settings.baseUrl, val);
              setSettings((prev) => ({ ...prev, apiKey: val }));
            },
            onConnectManualApi: () => {
              void fetchModels(settings);
              showToast("Fetching API models...");
            },
            onSwitchProvider: handleProviderChange,
            cliProviders,
            cliPaths,
            onSaveCLIPath: (id, path) => {
              const next = { ...cliPaths };
              if (path) next[id] = path;
              else delete next[id];
              setCliPaths(next);
              void fetchCLIProviders(next);
            },
            onRefreshCLI: () => fetchCLIProviders(),
            onRunInTerminal: (cmd) => {
              setSettingsOpen(false);
              runInTerminal(cmd);
            },
            savedProfiles,
            onOpenConnectModal: (opts) => {
              setSettingsOpen(false);
              setConnectModal({
                open: true,
                providerId: opts?.providerId,
                profile: opts?.profile ?? null,
                step: opts?.step ?? 1,
              });
            },
            onSelectProfile: (prof) => {
              const next: Settings = {
                ...settings,
                provider: "openai",
                autoModel: false,
                baseUrl: prof.baseUrl,
                apiKey: prof.apiKey,
              };
              setSettings(next);
              void fetchModels(next);
              showToast(`Switched to ${prof.label}`);
            },
            onDeleteProfile: (id) => {
              setSavedProfiles((prev) => prev.filter((p) => p.id !== id));
              showToast("Removed saved provider");
            },
            autoModel: settings.autoModel,
            onToggleAutoModel: (autoModel) => setSettings((prev) => ({ ...prev, autoModel })),
            effort: settings.effort,
            onApplyEffort: applyEffort,
            thinkingLevel: settings.thinkingLevel,
            onApplyThinkingLevel: applyThinkingLevel,
            temperature: settings.temperature,
            onChangeTemperature: (temperature) => setSettings((prev) => ({ ...prev, temperature })),
            numCtx: settings.numCtx,
            onChangeNumCtx: (numCtx) => setSettings((prev) => ({ ...prev, numCtx })),
            approvalMode,
            onChangeApprovalMode: setApprovalMode,
            maxAgentSteps,
            onChangeMaxAgentSteps: setMaxAgentSteps,
            autoVerify,
            onToggleAutoVerify: setAutoVerify,
            autoCompact,
            onToggleAutoCompact: setAutoCompact,
            showCyberSuite,
            onToggleCyberSuite: setShowCyberSuite,
            onOpenProjectTab: (tab) => {
              setSettingsOpen(false);
              if (activeWorkspace) openProject(activeWorkspace, tab);
              else void pickLocalFolder(tab);
            },
            systemPrompt: settings.systemPrompt,
            onChangeSystemPrompt: (systemPrompt) => setSettings((prev) => ({ ...prev, systemPrompt })),
            savedPrompts,
            onAddSavedPrompt: (raw, text) => {
              const cleanCmd = raw.trim().toLowerCase().replace(/\s+/g, "");
              const cmd = cleanCmd.startsWith("/") ? cleanCmd : `/${cleanCmd}`;
              setSavedPrompts((prev) => [
                ...prev.filter((x) => x.cmd !== cmd),
                { cmd, desc: text.trim().slice(0, 48), prompt: `${text.trim()}\n` },
              ]);
              showToast(`Saved ${cmd}`);
            },
            onDeleteSavedPrompt: (cmd) => setSavedPrompts((prev) => prev.filter((x) => x.cmd !== cmd)),
            diffLayout,
            onChangeDiffLayout: setDiffLayout,
            autoCheckpoint,
            onToggleAutoCheckpoint: setAutoCheckpoint,
            workspaces,
            onOpenWorkspace: (item) => {
              setSettingsOpen(false);
              openProject(item);
            },
            onRemoveWorkspace: (path) => {
              setWorkspaces((prev) => prev.filter((w) => w.path !== path));
              if (activeWorkspace?.path === path) setActiveWorkspace(null);
            },
            onPickFolder: () => {
              setSettingsOpen(false);
              void pickLocalFolder();
            },
            lanInfo,
            threadCount: threads.length,
            archivedCount: threads.filter((t) => t.archived).length,
            onExportBackup: exportAllBackupJson,
            onImportBackup: (file) => void importBackupFile(file),
            onClearArchived: () => {
              const count = threads.filter((t) => t.archived).length;
              if (count && window.confirm(`Delete ${count} archived conversation(s) permanently?`)) {
                setThreads((prev) => prev.filter((t) => !t.archived));
                showToast(`Cleared ${count} archived chat(s)`);
              }
            },
            updateInfo,
            onCheckUpdates: () => {
              refreshUpdateAndNet();
              showToast("Checking for updates…");
            },
            onToast: showToast,
          })}
        </Preferences>
      )}

      <ConnectProviderModal
        open={connectModal.open}
        hostname={lanInfo?.hostname}
        cliProviders={cliProviders}
        cliPaths={cliPaths}
        initialProviderId={connectModal.providerId}
        initialProfile={connectModal.profile}
        initialStep={connectModal.step}
        onClose={() => setConnectModal({ open: false })}
        onRefreshCLI={() => fetchCLIProviders()}
        onSaveCLIPath={(id, path) => {
          const next = { ...cliPaths };
          if (path) next[id] = path;
          else delete next[id];
          setCliPaths(next);
          void fetchCLIProviders(next);
        }}
        onRunInTerminal={runInTerminal}
        onSaveProfile={(profile) => {
          saveApiKeyForUrl(profile.baseUrl, profile.apiKey);
          setSavedProfiles((prev) => [
            profile,
            ...prev.filter((p) => p.id !== profile.id && p.baseUrl !== profile.baseUrl),
          ]);
          showToast(`Saved ${profile.label}`);
        }}
        onActivateProvider={(opts) => {
          const next: Settings = {
            ...settings,
            provider: opts.provider,
            autoModel: false,
            ...(opts.baseUrl !== undefined ? { baseUrl: opts.baseUrl } : {}),
            ...(opts.apiKey !== undefined ? { apiKey: opts.apiKey } : {}),
            ...(opts.model ? { selectedModel: opts.model } : {}),
          };
          setSettings(next);
          void fetchModels(next);
          showToast(`Activated ${opts.provider}`);
        }}
        onOpenCatalog={() => setOpenFrontierToken((v) => v + 1)}
      />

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
                          disabled={Boolean(setupPulling)}
                          onClick={() => void installRecommendedModel(m.cmd)}
                          className="shrink-0 rounded-md bg-red-600/80 px-2 py-0.5 text-[11px] font-medium text-white hover:bg-red-500 disabled:opacity-40 cursor-pointer"
                        >
                          {setupPulling === m.cmd.replace(/^ollama pull\s+/i, "").trim()
                            ? setupPullStatus || "Installing…"
                            : "Install"}
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            setSetupOpen(false);
                            runInTerminal(m.cmd);
                          }}
                          className="shrink-0 rounded-md border border-white/[0.1] bg-white/[0.05] px-2 py-0.5 text-[11px] text-fg-secondary hover:text-white cursor-pointer"
                        >
                          Terminal
                        </button>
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

            <div className="flex items-center justify-between border-t border-white/[0.07] px-5 py-3">
              <button
                type="button"
                onClick={() => {
                  setSetupOpen(false);
                  setOpenFrontierToken((v) => v + 1);
                }}
                className="text-xs font-medium text-red-300 hover:text-red-200 cursor-pointer"
              >
                Browse full catalog (274 models) →
              </button>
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
        side={panelOpen || webDrawerOpen ? "left" : "right"}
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
