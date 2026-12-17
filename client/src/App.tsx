import { useEffect, useRef, useState } from "react";
import mermaid from "mermaid";
import {
  ArrowsClockwiseIcon,
  ArrowUpRightIcon,
  CheckCircleIcon,
  CheckIcon,
  ColumnsIcon,
  CopyIcon,
  CpuIcon,
  DownloadSimpleIcon,
  FileTextIcon,
  GlobeIcon,
  MagnifyingGlassIcon,
  MicrophoneIcon,
  NavigationArrowIcon,
  PlusIcon,
  PushPinSimpleIcon,
  SidebarSimpleIcon,
  SlidersHorizontalIcon,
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
import { GlassButton } from "@/components/liquid-glass/glass-button";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import {
  SessionActivityCard,
  type ActivityEvent,
} from "@/components/uimaxxing/session-activity-card";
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
  tool: string;
  args: string;
  summary?: string;
  status: "running" | "done";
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
  compare?: [CompareBranch, CompareBranch];
  model?: string;
  timestamp: string;
};

type Thread = {
  id: string;
  pinned?: boolean;
  title: string;
  messages: Message[];
  updatedAt: number;
};

type OllamaModel = {
  name: string;
  size?: number;
};

type Settings = {
  provider: "ollama" | "openai";
  baseUrl: string;
  apiKey: string;
  temperature: number;
  numCtx: number;
  systemPrompt: string;
  selectedModel: string;
  presetIndex: number;
};

const BACKEND_PRESETS = [
  { label: "Ollama Local", provider: "ollama" as const, baseUrl: "http://127.0.0.1:11434" },
  { label: "LM Studio", provider: "openai" as const, baseUrl: "http://127.0.0.1:1234/v1" },
  { label: "OpenRouter", provider: "openai" as const, baseUrl: "https://openrouter.ai/api/v1" },
  { label: "Groq", provider: "openai" as const, baseUrl: "https://api.groq.com/openai/v1" },
];

const STORAGE_THREADS = "crimsongpt_kashy_threads_v3";
const STORAGE_SETTINGS = "crimsongpt_kashy_settings_v3";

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
  // Keep fenced code blocks intact; split plain text into Kashy-style paragraph bubbles
  if (content.includes("```")) return [content];
  const chunks = content
    .split(/\n{2,}/)
    .map((c) => c.trim())
    .filter(Boolean);
  return chunks.length > 0 ? chunks : [content];
}

export default function App() {
  const [threads, setThreads] = useState<Thread[]>(() => loadJson(STORAGE_THREADS, []));
  const [activeThreadId, setActiveThreadId] = useState<string | null>(() => {
    const saved = loadJson<Thread[]>(STORAGE_THREADS, []);
    return saved[0]?.id ?? null;
  });
  const [settings, setSettings] = useState<Settings>(() => {
    const saved = loadJson<Partial<Settings>>(STORAGE_SETTINGS, {});
    return {
      provider: saved.provider ?? "ollama",
      baseUrl: saved.baseUrl ?? "http://127.0.0.1:11434",
      apiKey: saved.apiKey ?? "",
      temperature: saved.temperature ?? 0.7,
      numCtx: saved.numCtx ?? 8192,
      systemPrompt: saved.systemPrompt ?? "",
      selectedModel: saved.selectedModel ?? "",
      presetIndex: saved.presetIndex ?? 0,
    };
  });
  const [hardware, setHardware] = useState<{ totalRamGb: number; freeRamGb: number } | null>(null);

  const [models, setModels] = useState<OllamaModel[]>([]);
  const [ollamaOnline, setOllamaOnline] = useState<boolean | null>(null);
  const [showSidebar, setShowSidebar] = useState(true);
  const [showActivity, setShowActivity] = useState(false);
  const [activityLog, setActivityLog] = useState<ActivityEvent[]>([]);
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

  useEffect(() => {
    localStorage.setItem(STORAGE_THREADS, JSON.stringify(threads));
  }, [threads]);

  useEffect(() => {
    localStorage.setItem(STORAGE_SETTINGS, JSON.stringify(settings));
  }, [settings]);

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
          : await fetch("/api/models");
      if (!res.ok) throw new Error("offline");
      const data = await res.json();
      const list: OllamaModel[] = data.models || [];
      setModels(list);
      setOllamaOnline(true);
      setActivityLog((prev) => [
        {
          id: `ev-${Date.now()}`,
          title: activeCfg.provider === "openai" ? "OpenAI backend connected" : "Ollama connected",
          detail: `${list.length} models ready · ${activeCfg.provider === "openai" ? activeCfg.baseUrl : "127.0.0.1:11434"}`,
          time: new Date().toLocaleTimeString("es-ES", { hour: "2-digit", minute: "2-digit" }),
          status: "ok",
        },
        ...prev.slice(0, 29),
      ]);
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

  const exportThreadMarkdown = () => {
    if (!activeThread || activeThread.messages.length === 0) return;
    const lines: string[] = [
      `# ${activeThread.title || "Crypton Conversation"}`,
      "",
      `> Exported from Crypton on ${new Date().toISOString()}`,
      "",
    ];
    for (const m of activeThread.messages) {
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
    const slug = (activeThread.title || "crypton-chat")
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
      setThreads((prev) => {
        const existingIds = new Set(prev.map((t) => t.id));
        const merged = [...incoming.filter((t) => t && t.id && !existingIds.has(t.id)), ...prev];
        return merged;
      });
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
    const useAgent = !isArena && settings.provider === "ollama";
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
    const startedAt = performance.now();
    const reqEventId = `ev-${Date.now()}`;

    setActivityLog((prev) => [
      {
        id: reqEventId,
        title: isArena
          ? `ARENA (${model.split(":")[0]} vs ${modelB.split(":")[0]})`
          : `POST /api/chat (${model.split(":")[0]})`,
        detail: trimmed.slice(0, 48),
        time: now,
        status: "running",
      },
      ...prev.slice(0, 29),
    ]);

    const combinedSystem = settings.systemPrompt.trim();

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
        const resp = await fetch(endpoint, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            model: targetModel,
            messages: historyForApi,
            temperature: settings.temperature,
            numCtx: settings.numCtx,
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
                setThreads((prev) =>
                  prev.map((t) =>
                    t.id === threadId
                      ? {
                          ...t,
                          messages: t.messages.map((m) => {
                            if (m.id !== assistantId) return m;
                            const steps = [...(m.agentSteps || [])];
                            for (let si = steps.length - 1; si >= 0; si--) {
                              if (steps[si].tool === json.tool && steps[si].status === "running") {
                                steps[si] = {
                                  ...steps[si],
                                  status: "done",
                                  summary: String(json.summary || "done"),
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
      const totalSec = `${((performance.now() - startedAt) / 1000).toFixed(1)}s`;
      setActivityLog((prev) =>
        prev.map((ev) =>
          ev.id === reqEventId
            ? { ...ev, status: "ok", detail: `${ev.detail} · ${totalSec}` }
            : ev,
        ),
      );
    }
  };

  const filteredThreads = threads.filter((t) =>
    t.title.toLowerCase().includes(searchQuery.toLowerCase()),
  );
  const pinnedThreads = filteredThreads.filter((t) => t.pinned);
  const regularThreads = filteredThreads.filter((t) => !t.pinned);

  const shortModelLabels = models.map((m) =>
    m.name.length > 26 ? m.name.slice(0, 24) + "…" : m.name,
  );
  const selectedModelIdx = Math.max(
    0,
    models.findIndex((m) => m.name === settings.selectedModel),
  );

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-black text-fg">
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
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                onClick={() => setShowSearch((v) => !v)}
                aria-label="Search"
                className="interactive flex size-7 items-center justify-center rounded-md text-fg-muted hover:bg-white/[0.06] hover:text-fg cursor-pointer"
              >
                <MagnifyingGlassIcon className="size-4" />
              </button>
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
                      onSelect={() => setActiveThreadId(t.id)}
                      onPin={() => togglePin(t.id)}
                      onDelete={() => deleteThread(t.id)}
                    />
                  ))}
                </div>
              </div>
            )}

            <div>
              <p className="px-2 pb-1.5 text-[11px] font-medium text-fg-muted">
                {regularThreads.length > 0 ? "Today" : "Conversations"}
              </p>
              {regularThreads.length === 0 ? (
                <p className="px-2 text-xs text-fg-muted/60">No chats yet</p>
              ) : (
                <div className="space-y-0.5">
                  {regularThreads.map((t) => (
                    <ThreadRow
                      key={t.id}
                      thread={t}
                      active={t.id === activeThreadId}
                      onSelect={() => setActiveThreadId(t.id)}
                      onPin={() => togglePin(t.id)}
                      onDelete={() => deleteThread(t.id)}
                    />
                  ))}
                </div>
              )}
            </div>
          </div>

          {/* Bottom-left Kashy card */}
          <div className="mt-3 rounded-2xl border border-white/[0.08] bg-[#0c0c0f] p-3.5">
            <p className="text-xs leading-relaxed text-fg-muted">
              <strong className="font-semibold text-fg">
                {settings.provider === "openai" ? "OpenAI Backend." : "Local Ollama."}
              </strong>{" "}
              {ollamaOnline
                ? settings.provider === "openai"
                  ? `${models.length} models ready via ${settings.baseUrl.replace(/^https?:\/\//, "").split("/")[0]}.`
                  : `${models.length} models ready on 127.0.0.1 with no external network.`
                : settings.provider === "openai"
                  ? "Check your endpoint URL / API key in Settings."
                  : "Start Ollama on your machine to chat."}
            </p>
            <div className="mt-3 flex items-center gap-2">
              <button
                type="button"
                onClick={() => setShowActivity((v) => !v)}
                className="interactive inline-flex items-center gap-1.5 rounded-full bg-white px-3.5 py-1.5 text-xs font-semibold text-black hover:bg-zinc-200 cursor-pointer"
              >
                Activity
                <ArrowUpRightIcon className="size-3.5" weight="bold" />
              </button>
              <button
                type="button"
                onClick={() => setSettingsOpen(true)}
                aria-label="Settings"
                className="interactive flex size-7 items-center justify-center rounded-full border border-white/[0.1] text-fg-muted hover:text-white cursor-pointer"
              >
                <SlidersHorizontalIcon className="size-3.5" />
              </button>
              <button
                type="button"
                onClick={() => setSetupOpen(true)}
                className="ml-auto text-[11px] font-medium text-fg-muted hover:text-red-400 cursor-pointer"
              >
                Setup
              </button>
            </div>
          </div>
        </aside>
      )}

      {/* Main Canvas — clean dark obsidian background */}
      <main className="relative flex min-w-0 flex-1 flex-col overflow-hidden bg-black">

        {/* Minimal floating top controls (overlay so chat scrolls all the way up) */}
        <div className="pointer-events-none absolute inset-x-0 top-0 z-20 flex h-14 items-center justify-between px-5">
          <div className="pointer-events-auto">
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
              <button
                type="button"
                onClick={exportThreadMarkdown}
                title="Export conversation to Markdown (.md)"
                className="interactive flex h-8 items-center gap-1.5 rounded-pill border border-white/[0.08] bg-black/50 px-3 text-xs text-fg-secondary backdrop-blur-md hover:border-white/[0.18] hover:text-white cursor-pointer"
              >
                <DownloadSimpleIcon className="size-3.5" />
                Export .md
              </button>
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
                  <button
                    type="button"
                    onClick={() => fileInputRef.current?.click()}
                    aria-label="Attach files"
                    title="Attach files or images"
                    className="interactive flex size-8 shrink-0 items-center justify-center rounded-lg text-fg-muted hover:bg-white/[0.06] hover:text-white cursor-pointer"
                  >
                    <PlusIcon className="size-4" />
                  </button>

                  <ModelPicker
                    models={models}
                    selectedModel={settings.selectedModel}
                    ollamaOnline={ollamaOnline}
                    detectedRamGb={hardware?.totalRamGb}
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
                    <span className="font-mono tracking-wider text-red-500 [text-shadow:0_0_18px_rgba(239,68,68,0.75),0_0_36px_rgba(185,28,28,0.45)]">
                      hacking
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
              <section className="relative z-10 flex-1 overflow-y-auto px-5 pb-36 pt-14">
                <div
                  className={cn(
                    "mx-auto flex w-full flex-col gap-5 pb-6",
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
                        <Bubble key={msg.id} align="end" variant="default">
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
                                    Agent · {msg.agentSteps.length} tool call
                                    {msg.agentSteps.length === 1 ? "" : "s"}
                                  </TraceTitle>
                                </TraceLine>
                              </TraceCollapsibleTrigger>
                              <TraceCollapsibleContent>
                                <div className="flex flex-col gap-1 pt-1 font-mono text-[11px]">
                                  {msg.agentSteps.map((st, stIdx) => (
                                    <div
                                      key={stIdx}
                                      className="flex items-center justify-between gap-2 rounded-lg border border-white/[0.06] bg-white/[0.025] px-2.5 py-1 text-zinc-300"
                                    >
                                      <div className="min-w-0 truncate">
                                        <span className="text-red-400">{st.tool}</span>
                                        {st.args && st.args !== "{}" && (
                                          <span className="ml-1.5 text-fg-muted">{st.args}</span>
                                        )}
                                      </div>
                                      <span
                                        className={cn(
                                          "shrink-0 text-[10px]",
                                          st.status === "running"
                                            ? "animate-pulse text-amber-300"
                                            : "text-emerald-400",
                                        )}
                                      >
                                        {st.status === "running" ? "running..." : st.summary || "done"}
                                      </span>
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
                                : "Local Ollama engine on 127.0.0.1:11434 · no internet access · no remote execution."}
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
                              title="Like"
                              className="interactive rounded-md p-1.5 hover:bg-white/[0.06] hover:text-fg cursor-pointer"
                            >
                              <ThumbsUpIcon className="size-3.5" />
                            </button>
                            <button
                              type="button"
                              title="Dislike"
                              className="interactive rounded-md p-1.5 hover:bg-white/[0.06] hover:text-fg cursor-pointer"
                            >
                              <ThumbsDownIcon className="size-3.5" />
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

              <footer className="pointer-events-none absolute inset-x-0 bottom-0 z-20 px-5 pb-6 pt-2">
                <div className="pointer-events-auto">{promptBar}</div>
              </footer>
            </>
          );
        })()}
      </main>

      {/* Optional right Activity drawer (uimaxx.ing AuraGl) */}
      {showActivity && (
        <SessionActivityCard
          events={activityLog}
          activeModel={settings.selectedModel || models[0]?.name || ""}
          ollamaOnline={ollamaOnline}
          onClose={() => setShowActivity(false)}
        />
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
                    {settings.provider === "ollama" ? "Ollama Local" : "OpenAI-Compatible"}
                  </span>
                </div>
                <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
                  {BACKEND_PRESETS.map((p) => {
                    const active =
                      settings.provider === p.provider &&
                      (p.provider === "ollama" || settings.baseUrl === p.baseUrl);
                    return (
                      <button
                        key={p.label}
                        type="button"
                        onClick={() =>
                          setSettings((prev) => ({
                            ...prev,
                            provider: p.provider,
                            baseUrl: p.baseUrl,
                          }))
                        }
                        className={cn(
                          "rounded-lg border px-2 py-1.5 text-[11px] font-medium cursor-pointer",
                          active
                            ? "border-red-500/60 bg-red-600/20 text-red-200"
                            : "border-white/[0.08] bg-white/[0.03] text-fg-muted hover:text-white",
                        )}
                      >
                        {p.label}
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

              <label className="block space-y-2 text-xs text-fg-secondary">
                <div className="flex justify-between">
                  <span>Temperature</span>
                  <span className="font-mono text-fg">{settings.temperature}</span>
                </div>
                <input
                  type="range"
                  min={0}
                  max={1.5}
                  step={0.1}
                  value={settings.temperature}
                  onChange={(e) =>
                    setSettings((prev) => ({ ...prev, temperature: Number(e.target.value) }))
                  }
                  className="w-full accent-white"
                />
              </label>
              <div className="space-y-2 text-xs text-fg-secondary">
                <div className="flex justify-between">
                  <span>Context Window (num_ctx)</span>
                  <span className="font-mono text-fg">{(settings.numCtx / 1024).toFixed(0)}K tokens</span>
                </div>
                <div className="grid grid-cols-4 gap-1.5">
                  {[4096, 8192, 16384, 32768].map((ctx) => (
                    <button
                      key={ctx}
                      type="button"
                      onClick={() => setSettings((prev) => ({ ...prev, numCtx: ctx }))}
                      className={cn(
                        "rounded-lg border py-1.5 font-mono text-xs cursor-pointer",
                        settings.numCtx === ctx
                          ? "border-red-500/60 bg-red-600/20 text-red-200"
                          : "border-white/[0.08] bg-white/[0.03] text-fg-muted hover:text-white",
                      )}
                    >
                      {ctx / 1024}K
                    </button>
                  ))}
                </div>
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
    </div>
  );
}

function ThreadRow({
  thread,
  active,
  onSelect,
  onPin,
  onDelete,
}: {
  thread: Thread;
  active: boolean;
  onSelect: () => void;
  onPin: () => void;
  onDelete: () => void;
}) {
  return (
    <div
      onClick={onSelect}
      className={cn(
        "group interactive flex cursor-pointer items-center gap-2 rounded-xl px-2.5 py-2 text-[13px]",
        active
          ? "bg-[#1a1a1e] font-medium text-white"
          : "text-fg-secondary hover:bg-white/[0.04] hover:text-white",
      )}
    >
      <span className="min-w-0 flex-1 truncate">{thread.title}</span>
      <div
        className={cn(
          "flex shrink-0 items-center gap-0.5 transition-opacity",
          thread.pinned ? "opacity-100" : "opacity-0 group-hover:opacity-100",
        )}
      >
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            onPin();
          }}
          title={thread.pinned ? "Unpin" : "Pin"}
          className="rounded p-1 text-fg-muted hover:text-white cursor-pointer"
        >
          <PushPinSimpleIcon className="size-3.5" weight={thread.pinned ? "fill" : "regular"} />
        </button>
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            onDelete();
          }}
          title="Delete"
          className="hidden rounded p-1 text-fg-muted hover:text-red-400 group-hover:inline-flex cursor-pointer"
        >
          <TrashIcon className="size-3.5" />
        </button>
      </div>
    </div>
  );
}
