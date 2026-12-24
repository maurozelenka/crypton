import {
  filters,
  useModelCatalog,
  type Filter,
  type CatalogModel,
  type ModelFamily,
} from "./useModelCatalog";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Virtuoso } from "react-virtuoso";
import {
  ArrowDownToLine,
  ArrowUpRight,
  ChartNoAxesCombined,
  Check,
  ChevronDown,
  ChevronRight,
  CircleStop,
  Cloud,
  Copy,
  Download,
  FolderOpen,
  Lock,
  LogOut,
  Plus,
  RefreshCw,
  Search,
  Shield,
  ShieldAlert,
  Sparkles,
  Star,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import "@/app/model-picker.css";
import ClaudeColor from "@lobehub/icons/es/Claude/components/Color";
import CodexColor from "@lobehub/icons/es/Codex/components/Color";
import DeepSeekColor from "@lobehub/icons/es/DeepSeek/components/Color";
import GeminiColor from "@lobehub/icons/es/Gemini/components/Color";
import GemmaColor from "@lobehub/icons/es/Gemma/components/Color";
import MetaColor from "@lobehub/icons/es/Meta/components/Color";
import MistralColor from "@lobehub/icons/es/Mistral/components/Color";
import OllamaMono from "@lobehub/icons/es/Ollama/components/Mono";
import OpenAIMono from "@lobehub/icons/es/OpenAI/components/Mono";
import QwenColor from "@lobehub/icons/es/Qwen/components/Color";
import type { CLIProviderInfo, ProviderKind, ProviderProfile, ThinkingLevel } from "@/chat/types";
import { ProviderBrandLogo } from "@/components/ConnectProviderModal";
import { cn } from "@/lib/utils";
import { FrontierChart } from "@/components/FrontierChart";
import KeyReveal from "@/components/KeyReveal";
import { AntigravityLogo } from "@/components/ConnectProviderModal";
import { Loading, Skeleton } from "@/components/ui/Skeleton";

export type PickerModel = {
  name: string;
  size?: number;
};

type RailTab =
  | "favorites"
  | "local"
  | "antigravity-cli"
  | "codex-cli"
  | "claude-cli"
  | "gemini-cli"
  | "opencode-cli"
  | "openai";

const THINKING_LEVELS: {
  id: ThinkingLevel;
  label: string;
  desc: string;
}[] = [
  { id: "off", label: "Off", desc: "Direct reply · no thinking" },
  { id: "low", label: "Low", desc: "Fast · 4K ctx · 4 steps" },
  { id: "medium", label: "Medium", desc: "Balanced · 8K ctx · 10 steps" },
  { id: "high", label: "High", desc: "Deep · 16K ctx · 18 steps" },
  { id: "extra", label: "Extra", desc: "Max reasoning · 16K ctx · 18 steps" },
];

const families: [ModelFamily, RegExp][] = [
  ["claude", /claude|anthropic|sonnet|opus|haiku/i],
  ["gemini", /gemini/i],
  ["codex", /codex/i],
  ["deepseek", /deepseek/i],
  ["gemma", /gemma/i],
  ["mistral", /mistral|nemo/i],
  ["qwen", /qwen/i],
  ["llama", /llama|muse/i],
  ["openai", /gpt-|openai|^o[134]-/i],
];

function getModelMeta(name: string) {
  const [base, tag] = name.slice(name.lastIndexOf("/") + 1).split(":");
  const label = base.replace(/[-.]gguf$/i, "").replace(/-/g, " ");
  const family = families.find(([, pattern]) => pattern.test(name))?.[0] ?? "generic";
  return { label: label || name, tag, family };
}

export function ModelBrandIcon({
  family,
  className = "size-4",
}: {
  family: ModelFamily;
  className?: string;
}) {
  if (family === "claude") return <ClaudeColor size={16} className={cn("shrink-0", className)} />;
  if (family === "gemini") return <GeminiColor size={16} className={cn("shrink-0", className)} />;
  if (family === "codex") return <CodexColor size={16} className={cn("shrink-0", className)} />;
  if (family === "openrouter") return <Cloud size={16} className={cn("shrink-0 text-zinc-300", className)} />;
  if (family === "mistral") return <MistralColor size={16} className={cn("shrink-0", className)} />;
  if (family === "gemma") return <GemmaColor size={16} className={cn("shrink-0", className)} />;
  if (family === "llama") return <MetaColor size={16} className={cn("shrink-0", className)} />;
  if (family === "deepseek") return <DeepSeekColor size={16} className={cn("shrink-0", className)} />;
  if (family === "qwen") return <QwenColor size={16} className={cn("shrink-0", className)} />;
  if (family === "openai") return <OpenAIMono size={16} className={cn("shrink-0 text-zinc-100", className)} />;
  return <OllamaMono size={16} className={cn("shrink-0 text-zinc-300", className)} />;
}

export type EffortLevel = "fast" | "balanced" | "deep";

function providerToRail(provider: ProviderKind): RailTab {
  if (
    provider === "antigravity-cli" ||
    provider === "claude-cli" ||
    provider === "codex-cli" ||
    provider === "gemini-cli" ||
    provider === "opencode-cli"
  ) {
    return provider;
  }
  if (provider === "openai") return "openai";
  return "local";
}

function getShortModelName(name: string, provider: ProviderKind, cliProviders?: CLIProviderInfo[]): string {
  if (
    provider === "antigravity-cli" ||
    provider === "claude-cli" ||
    provider === "codex-cli" ||
    provider === "gemini-cli" ||
    provider === "opencode-cli"
  ) {
    const cli = cliProviders?.find((p) => p.id === provider);
    const match = cli?.models.find((m) => m.id === name);
    if (match) return match.short;
  }
  const meta = getModelMeta(name);
  return meta.label.replace(/\s+(uncensored|instruct|abliterated)$/i, "");
}

export function ModelPicker({
  models,
  selectedModel,
  onAutomatic,
  ollamaOnline,
  provider = "native",
  onProviderChange,
  cliProviders = [],
  onRefreshCLI,
  detectedRamGb,
  detectedVramGb,
  detectedGpu,
  thinkingLevel = "medium",
  onThinkingLevelChange,
  approvalMode = "ask",
  onApprovalModeChange,
  onOpenSettings,
  onOpenConnectProvider,
  onRunInTerminal,
  savedProfiles = [],
  onSelectProfile,
  activeBaseUrl = "",
  openFrontierToken = 0,
  onSelect,
  onRefresh,
}: {
  models: PickerModel[];
  selectedModel: string;
  onAutomatic?: () => void;
  ollamaOnline: boolean | null;
  provider?: ProviderKind;
  onProviderChange?: (provider: ProviderKind, modelName?: string) => void;
  cliProviders?: CLIProviderInfo[];
  onRefreshCLI?: () => void;
  detectedRamGb?: number;
  detectedVramGb?: number;
  detectedGpu?: string;
  effort?: EffortLevel;
  onEffortChange?: (level: EffortLevel) => void;
  thinkingLevel?: ThinkingLevel;
  onThinkingLevelChange?: (level: ThinkingLevel) => void;
  approvalMode?: "ask" | "auto_edits" | "full";
  onApprovalModeChange?: (mode: "ask" | "auto_edits" | "full") => void;
  onOpenSettings?: () => void;
  onOpenConnectProvider?: () => void;
  onRunInTerminal?: (command: string) => void;
  savedProfiles?: ProviderProfile[];
  onSelectProfile?: (profile: ProviderProfile) => void;
  activeBaseUrl?: string;
  openFrontierToken?: number;
  onSelect: (modelName: string) => void;
  onRefresh: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [hubOpen, setHubOpen] = useState(false);
  const [railTab, setRailTab] = useState<RailTab>(() => providerToRail(provider));
  const [stagedModel, setStagedModel] = useState<{
    provider: ProviderKind;
    model: string;
    label: string;
  } | null>(null);
  useEffect(() => {
    if (!open) setStagedModel(null);
  }, [open]);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const [scrollEl, setScrollEl] = useState<HTMLDivElement | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);
  const [pullingModel, setPullingModel] = useState<string | null>(null);
  const [pullStatus, setPullStatus] = useState("");
  const [pullErrorMsg, setPullErrorMsg] = useState("");
  const pullAbortRef = useRef<AbortController | null>(null);
  const [deletingModel, setDeletingModel] = useState<string | null>(null);
  const [catalogFilter, setCatalogFilter] = useState<Filter>("pc");
  const [sortBy, setSortBy] = useState<"recommended" | "smallest" | "largest">("recommended");
  const [catalogQuery, setCatalogQuery] = useState("");
  const [expandedModel, setExpandedModel] = useState<string | null>(null);
  const [importingLocal, setImportingLocal] = useState(false);
  const [showFrontier, setShowFrontier] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const effectiveRam = detectedRamGb && detectedRamGb > 0 ? detectedRamGb : 16;

  // Open straight into Model Benchmarks (Pareto Frontier) when requested by Telemetry drawer
  const lastFrontierToken = useRef(openFrontierToken);
  useEffect(() => {
    if (openFrontierToken !== lastFrontierToken.current && openFrontierToken > 0) {
      lastFrontierToken.current = openFrontierToken;
      setCatalogQuery("");
      setCatalogFilter("all");
      setHubOpen(true);
      setShowFrontier(true);
      setOpen(true);
    }
  }, [openFrontierToken]);

  const handleImportLocalGGUF = async () => {
    if (importingLocal) return;
    setImportingLocal(true);
    setPullErrorMsg("");
    try {
      const resp = await fetch("/api/models/import", { method: "POST" });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        setPullErrorMsg(data.error || "Failed to import local .gguf");
        return;
      }
      if (data.ok && data.name) {
        onRefresh();
        onSelect(data.name);
        setOpen(false);
      }
    } catch {
      setPullErrorMsg("Failed to open file picker");
    } finally {
      setImportingLocal(false);
    }
  };

  const canDownload = provider === "native" || provider === "ollama";
  const query = catalogQuery.trim();
  const {
    catalogItems,
    installedNames,
    installed,
    availableToDownload,
    loading,
    liveError,
    favoriteModels,
    toggleFavorite,
  } = useModelCatalog({
    models: canDownload ? models : [],
    browsing: open,
    query,
    catalogFilter,
    sortBy,
    effectiveRam,
    detectedVramGb,
    reportError: setPullErrorMsg,
  });

  const handleDelete = async (name: string) => {
    if (deletingModel) return;
    setDeletingModel(name);
    setPullErrorMsg("");
    try {
      const response = await fetch("/api/models", {
        method: "DELETE",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name, provider: provider === "ollama" ? "ollama" : "native" }),
      });
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw Error(data.error || "Could not remove model");
      }
      onRefresh();
    } catch (error) {
      setPullErrorMsg((error as Error).message);
    } finally {
      setDeletingModel(null);
      setConfirmDelete(null);
    }
  };

  const getHuggingFaceUrl = (d: CatalogModel): string => {
    if (d.name.startsWith("hf.co/")) {
      const repo = d.name.slice("hf.co/".length).split(":")[0];
      return `https://huggingface.co/${repo}`;
    }
    return `https://huggingface.co/models?search=${encodeURIComponent(d.rawName || d.label)}&filter=gguf`;
  };

  const handlePull = async (modelName: string) => {
    if (pullingModel === modelName) {
      pullAbortRef.current?.abort();
      pullAbortRef.current = null;
      setPullingModel(null);
      setPullStatus("");
      return;
    }
    if (pullingModel) return;
    const ctrl = new AbortController();
    pullAbortRef.current = ctrl;
    setPullingModel(modelName);
    setPullStatus("Starting...");
    setPullErrorMsg("");
    try {
      const resp = await fetch("/api/pull", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ model: modelName, provider: provider === "ollama" ? "ollama" : "native" }),
        signal: ctrl.signal,
      });
      if (!resp.ok || !resp.body) throw new Error("Pull failed");
      const reader = resp.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";
      let pullError = "";
      let complete = false;
      while (true) {
        const { done, value } = await reader.read();
        buffer += decoder.decode(value, { stream: !done });
        if (done) buffer += "\n\n";
        const events = buffer.split(/\r?\n\r?\n/);
        buffer = events.pop() || "";
        for (const ev of events) {
          const line = ev.trim();
          if (!line.startsWith("data:")) continue;
          const payload = line.slice(5).trim();
          if (payload === "[DONE]") {
            complete = true;
            break;
          }
          try {
            const json = JSON.parse(payload);
            if (json.error) {
              pullError = String(json.error);
              setPullErrorMsg(pullError);
              setPullStatus("Error");
              break;
            }
            if (json.total && json.completed) {
              const pct = Math.round((json.completed / json.total) * 100);
              const prefix =
                typeof json.status === "string" && json.status.toLowerCase().includes("engine")
                  ? "Engine "
                  : "";
              setPullStatus(`${prefix}${pct}%`);
            } else if (json.status) {
              setPullStatus(json.status);
            }
          } catch {}
        }
        if (done || pullError || complete) break;
      }
      await reader.cancel().catch(() => {});
      if (!pullError && !ctrl.signal.aborted) {
        if (!complete) throw Error("Incomplete download");
        onRefresh();
        onSelect(modelName);
      }
    } catch (err) {
      if (!ctrl.signal.aborted && (err as Error)?.name !== "AbortError") {
        setPullErrorMsg("Installation failed. Check your connection and try again.");
      }
    } finally {
      if (pullAbortRef.current === ctrl) {
        pullAbortRef.current = null;
        setPullingModel(null);
      }
    }
  };

  const isCLI =
    provider === "antigravity-cli" ||
    provider === "claude-cli" ||
    provider === "codex-cli" ||
    provider === "gemini-cli" ||
    provider === "opencode-cli";
  const activeCLI = isCLI ? cliProviders.find((c) => c.id === provider) : undefined;
  const active = models.find((m) => m.name === selectedModel) ?? models[0];
  const automatic = Boolean(onAutomatic && selectedModel === "@auto" && provider === "native" && active);
  const selected = active && getModelMeta(active.name);
  const shortName = active
    ? getShortModelName(active.name, provider, cliProviders)
    : activeCLI?.name;
  const thinkingShort =
    thinkingLevel !== "off"
      ? THINKING_LEVELS.find((l) => l.id === thinkingLevel)?.label
      : undefined;
  const triggerLabel = automatic
    ? "Automatic"
    : shortName
      ? shortName
      : provider === "native"
        ? "Install a model"
        : "Select model";
  const triggerFamily: ModelFamily =
    provider === "claude-cli" || (provider === "antigravity-cli" && /^claude/i.test(active?.name || selectedModel))
      ? "claude"
      : provider === "gemini-cli" || provider === "antigravity-cli"
        ? "gemini"
        : provider === "codex-cli"
          ? "openai"
          : (selected?.family ?? "generic");

  const source =
    provider === "native"
      ? "Crypton Native"
      : provider === "ollama"
        ? "Ollama"
        : provider === "openai"
          ? "Cloud API"
          : activeCLI?.name || provider;

  function changeView(expanded: boolean) {
    setHubOpen(expanded);
    if (!expanded) {
      setCatalogFilter(detectedRamGb && (!open || !query) ? "pc" : "all");
      setSortBy("recommended");
    }
    setExpandedModel(null);
    setConfirmDelete(null);
    setShowFrontier(false);
  }

  function showPicker() {
    changeView(false);
    setCatalogQuery("");
    setRailTab(providerToRail(provider));
    setOpen(true);
  }

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    const trigger = rootRef.current;
    if (!open || !dialog || !trigger) return;
    function position() {
      if (!dialog || !trigger) return;
      const rect = trigger.getBoundingClientRect();
      const above = rect.top - 22;
      const below = window.innerHeight - rect.bottom - 22;
      const floating = !hubOpen && window.innerWidth > 640 && Math.max(above, below) >= 320;
      dialog.classList.toggle("is-floating", floating);
      dialog.classList.toggle("is-short", floating && Math.max(above, below) < 420);
      if (!floating) return;
      const down = below > above;
      dialog.style.setProperty("--picker-height", Math.max(above, below) + "px");
      const width = dialog.offsetWidth || 650;
      dialog.style.setProperty(
        "--picker-x",
        Math.max(12, Math.min(rect.left, window.innerWidth - width - 12)) + "px",
      );
      dialog.style.setProperty("--picker-top", down ? rect.bottom + 9 + "px" : "auto");
      dialog.style.setProperty("--picker-bottom", down ? "auto" : window.innerHeight - rect.top + 9 + "px");
    }
    if (!dialog.open) dialog.showModal();
    position();
    if (window.matchMedia("(pointer:fine)").matches) searchRef.current?.focus({ preventScroll: true });
    else dialog.focus({ preventScroll: true });
    window.addEventListener("resize", position);
    return () => {
      window.removeEventListener("resize", position);
      dialog.close();
    };
  }, [open, hubOpen]);

  useLayoutEffect(() => {
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
    setExpandedModel(null);
  }, [query, catalogFilter, sortBy, hubOpen, railTab]);

  function handleNavigation(event: React.KeyboardEvent<HTMLDialogElement>) {
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    if (!(event.target instanceof HTMLElement) || !event.target.matches("input,[data-model-action]")) return;
    const actions = Array.from(
      event.currentTarget.querySelectorAll<HTMLButtonElement>("[data-model-action]:enabled"),
    ).filter((button) => button.getClientRects().length > 0);
    if (!actions.length) return;
    event.preventDefault();
    const current = actions.findIndex((button) => button === event.target);
    if (current === 0 && event.key === "ArrowUp") searchRef.current?.focus();
    else if (current < 0 && event.key === "ArrowUp") actions.at(-1)?.focus();
    else actions[(current + (event.key === "ArrowDown" ? 1 : -1) + actions.length) % actions.length].focus();
  }

  const commitModelSelection = (
    target: { provider: ProviderKind; model: string },
    nextThinking?: ThinkingLevel,
  ) => {
    if (nextThinking) {
      onThinkingLevelChange?.(nextThinking);
    }
    if (target.provider !== provider && onProviderChange) {
      onProviderChange(target.provider, target.model);
    } else if (
      target.provider === "antigravity-cli" ||
      target.provider === "claude-cli" ||
      target.provider === "codex-cli" ||
      target.provider === "gemini-cli" ||
      target.provider === "opencode-cli"
    ) {
      onProviderChange?.(target.provider, target.model);
    } else {
      onSelect(target.model);
    }
    setStagedModel(null);
    setOpen(false);
  };

  function renderCompactInstalled(model: PickerModel, index: number, targetProvider?: ProviderKind) {
    const meta = getModelMeta(model.name);
    const effectiveProv = targetProvider ?? provider;
    const isStaged = stagedModel?.provider === effectiveProv && stagedModel?.model === model.name;
    const chosen =
      isStaged ||
      (!stagedModel &&
        !automatic &&
        (!targetProvider || targetProvider === provider) &&
        active?.name === model.name);
    const shortcut = index < 8 ? `Ctrl+${index + 1}` : undefined;
    return (
      <div key={`${effectiveProv}:${model.name}`} className="mp-row mp-row-compact">
        <button
          data-model-action
          aria-pressed={chosen}
          title={model.name}
          className="mp-choice"
          onClick={() => {
            if (isStaged) {
              commitModelSelection({ provider: effectiveProv, model: model.name });
              return;
            }
            setStagedModel({ provider: effectiveProv, model: model.name, label: meta.label });
          }}
          onDoubleClick={() => commitModelSelection({ provider: effectiveProv, model: model.name })}
        >
          <ModelBrandIcon family={meta.family} />
          <span className="mp-name-inline">
            <span className="truncate">{meta.label}</span>
            {chosen && <Check size={14} className="mp-check-inline" />}
          </span>
          {shortcut && <kbd className="mp-kbd">{shortcut}</kbd>}
        </button>
        {canDownload && (!targetProvider || targetProvider === provider) && (
          <button
            type="button"
            className="mp-icon mp-remove mp-hover-only"
            aria-label={"Remove " + meta.label}
            title="Remove model"
            onClick={() => setConfirmDelete(confirmDelete === model.name ? null : model.name)}
          >
            <Trash2 size={13} />
          </button>
        )}
        {confirmDelete === model.name && (
          <div className="mp-confirm">
            <span>Remove this model?</span>
            <button onClick={() => setConfirmDelete(null)}>Cancel</button>
            <button disabled={!!deletingModel} onClick={() => handleDelete(model.name)}>
              Remove
            </button>
          </div>
        )}
      </div>
    );
  }

  function renderDownload(model: CatalogModel) {
    const expanded = expandedModel === model.name;
    const saved = favoriteModels.includes(model.name);
    const tag = getModelMeta(model.name).tag;
    const label = model.label.replace(/\s*\(\d+\s*GB\)$/i, "");
    const specs = [
      tag,
      model.live && "Live",
      model.tools && "Tools",
      model.vision && "Vision",
      model.thinking && "Reasoning",
      model.context && model.context + " ctx",
    ].filter(Boolean);
    const gb = model.size > 0 ? model.size.toFixed(1) + " GB" : "—";
    const fitsGPU = detectedVramGb && model.size > 0 && model.size <= detectedVramGb - 0.5;
    const ram = model.ram > 0 ? model.ram + " GB" : "—";
    const busy = pullingModel === model.name;
    return (
      <div key={model.name} className="mp-row mp-download">
        <button
          data-model-action
          className="mp-choice"
          aria-expanded={expanded}
          title={model.name}
          onClick={() => setExpandedModel(expanded ? null : model.name)}
        >
          <ModelBrandIcon family={model.family} />
          <span className="mp-name">
            {label}
            <small>{specs.join(" · ") || model.params || "GGUF"}</small>
          </span>
          <ChevronRight className="mp-chevron" size={13} />
        </button>
        <span className="mp-value">{gb}</span>
        {hubOpen && (
          <>
            <span className="mp-value mp-ram" data-heavy={model.ram > effectiveRam}>
              {ram}
            </span>
            <button
              aria-pressed={saved}
              className="mp-icon mp-star"
              title={saved ? "Unsave" : "Save"}
              aria-label={(saved ? "Unsave " : "Save ") + label}
              onClick={() => toggleFavorite(model)}
            >
              <Star size={15} fill={saved ? "currentColor" : "none"} />
            </button>
          </>
        )}
        <button
          className="mp-icon mp-install"
          disabled={(!!pullingModel && !busy) || importingLocal}
          title={busy ? "Cancel download" : "Install " + model.name}
          aria-label={(busy ? "Cancel download " : "Install ") + model.name}
          onClick={() => handlePull(model.name)}
        >
          {busy ? <CircleStop size={17} /> : <ArrowDownToLine size={17} />}
        </button>
        {expanded && (
          <div className="mp-details">
            <span>{model.name}</span>
            <span>
              {[
                model.params,
                model.ram > 0 && "~" + ram + " RAM",
                fitsGPU && "Fits GPU",
                model.score > 0 && "Score " + model.score,
                model.ugi != null && "UGI " + model.ugi,
                model.answers,
                model.updatedAt,
              ]
                .filter(Boolean)
                .join(" · ")}
            </span>
            <a href={getHuggingFaceUrl(model)} target="_blank" rel="noreferrer">
              Hugging Face <ArrowUpRight size={13} />
            </a>
          </div>
        )}
      </div>
    );
  }

  const chooseFromChart = useCallback((value: string) => {
    setCatalogFilter("all");
    setCatalogQuery(value);
    setShowFrontier(false);
  }, []);

  const cyclePermissions = () => {
    if (!onApprovalModeChange) return;
    const next = approvalMode === "ask" ? "auto_edits" : approvalMode === "auto_edits" ? "full" : "ask";
    onApprovalModeChange(next);
  };

  const results = hubOpen || query ? availableToDownload : availableToDownload.slice(0, 3);
  const railCLI =
    railTab === "antigravity-cli" ||
    railTab === "claude-cli" ||
    railTab === "codex-cli" ||
    railTab === "gemini-cli" ||
    railTab === "opencode-cli"
      ? cliProviders.find((c) => c.id === railTab)
      : undefined;
  const activeThinkingMeta = THINKING_LEVELS.find((l) => l.id === thinkingLevel) ?? THINKING_LEVELS[2];

  const renderRailButton = (
    id: RailTab,
    title: string,
    icon: React.ReactNode,
    statusDot?: boolean,
  ) => (
    <button
      key={id}
      type="button"
      title={title}
      aria-label={title}
      aria-pressed={railTab === id}
      onClick={() => {
        setRailTab(id);
        setStagedModel(null);
        setCatalogQuery("");
      }}
      className={cn("mp-rail-btn", railTab === id && "is-active")}
    >
      {icon}
      {statusDot && <span className="mp-rail-dot" aria-hidden="true" />}
    </button>
  );

  const renderMiddleContent = () => {
    if (railCLI) {
      const q = query.toLowerCase();
      const cliModels = railCLI.models.filter(
        (m) => !q || `${m.label} ${m.id} ${m.desc || ""}`.toLowerCase().includes(q),
      );
      const cliFamily: ModelFamily =
        railCLI.id === "claude-cli"
          ? "claude"
          : railCLI.id === "gemini-cli" || railCLI.id === "antigravity-cli"
            ? "gemini"
            : "openai";
      const cleanedAuth = railCLI.authDetail
        ? railCLI.authDetail
            .replace(/^Signed in as\s+/i, "")
            .replace(/\s*\(Google OAuth\)\.?$/i, "")
            .replace(/\.$/, "")
            .trim()
        : "";
      const showKeyReveal = railCLI.installed && railCLI.authenticated && cleanedAuth.includes("@");
      const canSignOut =
        railCLI.installed &&
        railCLI.authenticated &&
        (railCLI.id === "antigravity-cli" || railCLI.id === "codex-cli" || railCLI.id === "claude-cli");
      return (
        <div className="mp-col-section">
          {showKeyReveal ? (
            <div className="mb-1.5 px-2.5">
              <KeyReveal
                value={cleanedAuth}
                label="Account"
                mode="toggle"
                hideAfter={5000}
                prefix={2}
                suffix={10}
                showIcon={true}
                copyable={false}
                width="100%"
                radius={10}
                background="#19191b"
                color="#fafafa"
                accent="#91dfbf"
                stagger={16}
                extraActions={
                  canSignOut ? (
                    <button
                      type="button"
                      onClick={() => {
                        void fetch("/api/cli-providers/logout", {
                          method: "POST",
                          headers: { "Content-Type": "application/json" },
                          body: JSON.stringify({ provider: railCLI.id }),
                        }).then(() => onRefreshCLI?.());
                      }}
                      className="key-reveal__button"
                      title={`Sign out of ${railCLI.name}`}
                      aria-label={`Sign out of ${railCLI.name}`}
                    >
                      <LogOut size={12} strokeWidth={1.85} />
                    </button>
                  ) : undefined
                }
              />
            </div>
          ) : (
          <div className={cn("mp-cli-status", railCLI.installed ? "is-ready" : "is-missing")}>
            <span
              className={cn(
                "mp-status-dot",
                railCLI.installed
                  ? railCLI.authenticated
                    ? "bg-emerald-400"
                    : "bg-amber-400"
                  : "bg-zinc-500",
              )}
            />
            <span className="truncate" title={railCLI.authDetail || railCLI.cli}>
              {railCLI.installed
                ? railCLI.authenticated
                  ? cleanedAuth || `Ready · ${railCLI.cli}`
                  : `Installed · sign in to ${railCLI.cli}`
                : `Install ${railCLI.cli} CLI`}
            </span>
            <div className="ml-auto flex shrink-0 items-center gap-1">
              {!railCLI.installed && onRunInTerminal && (
                <button
                  type="button"
                  onClick={() => {
                    onRunInTerminal(railCLI.installCmd);
                    setOpen(false);
                  }}
                  className="mp-mini-btn"
                  title={railCLI.installCmd}
                >
                  <Terminal size={11} />
                  Install
                </button>
              )}
              {railCLI.installed && !railCLI.authenticated && (
                <button
                  type="button"
                  onClick={() => {
                    if (
                      railCLI.id === "antigravity-cli" ||
                      railCLI.id === "codex-cli" ||
                      railCLI.id === "claude-cli"
                    ) {
                      void fetch("/api/cli-providers/login", {
                        method: "POST",
                        headers: { "Content-Type": "application/json" },
                        body: JSON.stringify({ provider: railCLI.id }),
                      }).then((r) => {
                        if (!r.ok && onRunInTerminal) {
                          onRunInTerminal(railCLI.loginHint);
                          setOpen(false);
                        }
                      });
                    } else if (onRunInTerminal) {
                      onRunInTerminal(railCLI.loginHint);
                      setOpen(false);
                    }
                  }}
                  className="mp-mini-btn"
                  title={`Sign in to ${railCLI.name}`}
                >
                  Sign in
                </button>
              )}
              {canSignOut && (
                  <button
                    type="button"
                    onClick={() => {
                      void fetch("/api/cli-providers/logout", {
                        method: "POST",
                        headers: { "Content-Type": "application/json" },
                        body: JSON.stringify({ provider: railCLI.id }),
                      }).then(() => onRefreshCLI?.());
                    }}
                    className="mp-mini-btn"
                    title={`Sign out of ${railCLI.name}`}
                  >
                    Sign out
                  </button>
              )}
              {!railCLI.installed && (
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard.writeText(railCLI.installCmd);
                    setCopiedCmd(railCLI.id);
                    setTimeout(() => setCopiedCmd((c) => (c === railCLI.id ? null : c)), 1500);
                  }}
                  className="mp-mini-btn"
                  title={railCLI.installCmd}
                >
                  {copiedCmd === railCLI.id ? <Check size={11} className="text-emerald-400" /> : <Copy size={11} />}
                  {copiedCmd === railCLI.id ? "Copied" : "Copy"}
                </button>
              )}
              {onRefreshCLI && (
                <button
                  type="button"
                  onClick={onRefreshCLI}
                  className="mp-icon mp-icon-sm"
                  title="Re-check CLI installation"
                  aria-label="Re-check CLI"
                >
                  <RefreshCw size={12} />
                </button>
              )}
            </div>
          </div>
          )}

          {cliModels.map((m, idx) => {
            const isStaged = stagedModel?.provider === railCLI.id && stagedModel?.model === m.id;
            const chosen = isStaged || (!stagedModel && provider === railCLI.id && selectedModel === m.id);
            return (
              <div key={m.id} className="mp-row mp-row-compact">
                <button
                  data-model-action
                  aria-pressed={chosen}
                  className="mp-choice"
                  title={railCLI.installed ? m.id : `Copy install command: ${railCLI.installCmd}`}
                  onClick={() => {
                    if (!railCLI.installed) {
                      void navigator.clipboard.writeText(railCLI.installCmd);
                      setCopiedCmd(railCLI.id);
                      setTimeout(() => setCopiedCmd((c) => (c === railCLI.id ? null : c)), 1800);
                      return;
                    }
                    if (isStaged) {
                      commitModelSelection({ provider: railCLI.id, model: m.id });
                      return;
                    }
                    setStagedModel({ provider: railCLI.id, model: m.id, label: m.short || m.label });
                  }}
                  onDoubleClick={() => {
                    if (railCLI.installed) commitModelSelection({ provider: railCLI.id, model: m.id });
                  }}
                >
                  <ModelBrandIcon family={/^claude/i.test(m.id) ? "claude" : cliFamily} />
                  <span className="mp-name-inline">
                    <span className={cn("truncate", !railCLI.installed && "text-zinc-400")}>{m.label}</span>
                    {chosen && <Check size={14} className="mp-check-inline" />}
                  </span>
                  {idx < 8 && <kbd className="mp-kbd">Ctrl+{idx + 1}</kbd>}
                </button>
              </div>
            );
          })}
        </div>
      );
    }

    if (railTab === "openai") {
      return (
        <div className="mp-col-section">
          {savedProfiles.length > 0 && (
            <div className="mb-1 border-b border-white/[0.06] pb-1.5">
              <div className="mp-subhead">
                <span>Saved connections</span>
                {onOpenConnectProvider && (
                  <button
                    type="button"
                    onClick={() => {
                      setOpen(false);
                      onOpenConnectProvider();
                    }}
                  >
                    + Add
                  </button>
                )}
              </div>
              {savedProfiles.map((prof) => {
                const isActive = provider === "openai" && activeBaseUrl === prof.baseUrl;
                return (
                  <div key={prof.id} className="mp-row mp-row-compact">
                    <button
                      type="button"
                      className="mp-choice"
                      aria-pressed={isActive}
                      onClick={() => onSelectProfile?.(prof)}
                    >
                      <ProviderBrandLogo family={prof.family} size={15} />
                      <span className="mp-name-inline">
                        <span className="truncate">{prof.label}</span>
                        {isActive && <Check size={13} className="mp-check-inline" />}
                      </span>
                      {prof.modelCount != null && (
                        <span className="text-[10.5px] text-zinc-500">{prof.modelCount}</span>
                      )}
                    </button>
                  </div>
                );
              })}
            </div>
          )}
          {provider === "openai" && models.length > 0 ? (
            <>
              {installed.map((m, idx) => renderCompactInstalled(m, idx, "openai"))}
              {!installed.length && <p className="mp-empty">No matching API models</p>}
            </>
          ) : savedProfiles.length === 0 ? (
            <div className="mp-api-empty">
              <Cloud size={22} className="text-zinc-400" />
              <p>Connect OpenRouter, OpenAI, DeepSeek, Groq, xAI, Gemini API, or LM Studio.</p>
              <button
                type="button"
                onClick={() => {
                  setOpen(false);
                  if (onOpenConnectProvider) onOpenConnectProvider();
                  else onOpenSettings?.();
                }}
                className="mp-mini-btn mp-mini-btn-accent"
              >
                Connect API provider →
              </button>
            </div>
          ) : (
            <p className="mp-empty">Select a saved connection above to load models.</p>
          )}
        </div>
      );
    }

    if (railTab === "favorites") {
      const savedLocal = favoriteModels
        .map((name) => catalogItems.find((c) => c.name === name))
        .filter((x): x is CatalogModel => Boolean(x));
      return (
        <div className="mp-col-section">
          {showAutomatic && (
            <div className="mp-row mp-row-compact">
              <button
                data-model-action
                className="mp-choice"
                aria-pressed={automatic}
                onClick={() => {
                  onAutomatic?.();
                  setOpen(false);
                }}
              >
                <Sparkles size={15} className="mp-spark" />
                <span className="mp-name-inline">
                  <span>Automatic</span>
                  {automatic && <Check size={14} className="mp-check-inline" />}
                </span>
              </button>
            </div>
          )}
          {installed.map((m, idx) => renderCompactInstalled(m, idx))}
          {!installed.length && !showAutomatic && (
            <p className="mp-empty">No installed models yet. Browse the catalog with +.</p>
          )}
          {savedLocal.length > 0 && (
            <div className="mp-divider-section">
              <div className="mp-subhead">Saved downloads</div>
              {savedLocal.slice(0, 5).map(renderDownload)}
            </div>
          )}
        </div>
      );
    }

    // "local" tab: Native / Ollama switch + installed + top 3 downloads
    return (
      <>
        <div className="mp-col-section">
          {onProviderChange && (
            <div className="mp-local-switch">
              <button
                type="button"
                aria-pressed={provider === "native"}
                onClick={() => onProviderChange("native")}
              >
                Native
              </button>
              <button
                type="button"
                aria-pressed={provider === "ollama"}
                onClick={() => onProviderChange("ollama")}
              >
                Ollama
              </button>
            </div>
          )}
          {showAutomatic && (
            <div className="mp-row mp-row-compact">
              <button
                data-model-action
                className="mp-choice"
                aria-pressed={automatic}
                onClick={() => {
                  onAutomatic?.();
                  setOpen(false);
                }}
              >
                <Sparkles size={15} className="mp-spark" />
                <span className="mp-name-inline">
                  <span>Automatic</span>
                  {automatic && <Check size={14} className="mp-check-inline" />}
                </span>
              </button>
            </div>
          )}
          {installed.map((m, idx) => renderCompactInstalled(m, idx))}
          {!models.length && (
            <p className="mp-empty">
              {ollamaOnline === false
                ? "Provider unavailable"
                : ollamaOnline === null
                  ? "Loading models…"
                  : "No models installed yet"}
            </p>
          )}
        </div>

        <div className="mp-divider-section">
          <div className="mp-subhead">
            <span>{query ? "Catalog" : "For your PC"}</span>
            <button
              type="button"
              onClick={() => {
                setCatalogFilter("all");
                changeView(true);
              }}
            >
              Browse catalog <ChevronRight size={12} />
            </button>
          </div>
          {results.map(renderDownload)}
          {loading && !results.length && (
            <Loading label="Loading models" className="mp-loader">
              <Skeleton height={12} width="68%" />
              <Skeleton height={10} width="42%" />
            </Loading>
          )}
          {!loading && !results.length && <p className="mp-empty">No matching downloads</p>}
        </div>
      </>
    );
  };

  const showAutomatic =
    onAutomatic &&
    provider === "native" &&
    models.length > 0 &&
    "automatic".includes(query.toLowerCase());

  const PermIcon = approvalMode === "full" ? ShieldAlert : approvalMode === "auto_edits" ? Shield : Lock;
  const permLabel =
    approvalMode === "full" ? "Full access" : approvalMode === "auto_edits" ? "Auto edits" : "Request review";

  return (
    <div ref={rootRef} className="relative shrink-0">
      <button
        type="button"
        className="model-trigger interactive flex h-8 items-center gap-2 rounded-pill border border-white/[0.08] px-3 text-xs text-fg hover:bg-white/[0.05]"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={"Select model, " + triggerLabel}
        title={automatic ? "Automatic model selection" : active?.name}
        onClick={showPicker}
      >
        {automatic ? <Sparkles size={15} /> : <ModelBrandIcon family={triggerFamily} />}
        <span className="max-w-[160px] truncate font-medium">
          {triggerLabel}
          {thinkingShort && thinkingLevel !== "medium" ? ` ${thinkingShort}` : ""}
        </span>
        <ChevronDown size={13} className="text-fg-muted" />
      </button>

      {open && (
        <dialog
          ref={dialogRef}
          aria-label={hubOpen ? "Model catalog" : "Select model"}
          className={"model-picker" + (hubOpen ? " mp-hub" : " mp-triple")}
          onKeyDown={handleNavigation}
          onCancel={(event) => {
            event.preventDefault();
            if (hubOpen) changeView(false);
            else setOpen(false);
          }}
          onClick={(event) => {
            if (event.target === event.currentTarget) setOpen(false);
          }}
        >
          {hubOpen ? (
            <div className="mp-layout">
              <header className="mp-heading">
                <button className="mp-back" aria-label="My models" onClick={() => changeView(false)}>
                  <ChevronRight size={15} />
                  <span>My models</span>
                </button>
                <h2>Model catalog</h2>
                <button className="mp-icon" aria-label="Close catalog" onClick={() => setOpen(false)}>
                  <X size={18} />
                </button>
              </header>
              <div className="mp-search">
                <Search size={17} />
                <input
                  ref={searchRef}
                  value={catalogQuery}
                  aria-label="Search models"
                  placeholder="Search models…"
                  onChange={(event) => setCatalogQuery(event.target.value)}
                />
                {query && (
                  <button
                    className="mp-icon"
                    aria-label="Clear search"
                    onClick={() => {
                      setCatalogQuery("");
                      searchRef.current?.focus();
                    }}
                  >
                    <X size={15} />
                  </button>
                )}
                <button
                  type="button"
                  className="mp-icon"
                  aria-label="Compare models"
                  title="Compare quality and size"
                  aria-pressed={showFrontier}
                  onClick={() => setShowFrontier((v) => !v)}
                >
                  <ChartNoAxesCombined size={17} />
                </button>
                <select
                  aria-label="Sort models"
                  value={sortBy}
                  onChange={(event) => setSortBy(event.target.value as typeof sortBy)}
                >
                  <option value="recommended">Recommended</option>
                  <option value="smallest">Smallest first</option>
                  <option value="largest">Largest first</option>
                </select>
              </div>
              <nav aria-label="Filter models" className="mp-tabs">
                {filters.map(([id, label]) =>
                  id === "gpu" && !detectedVramGb ? null : (
                    <button key={id} aria-pressed={catalogFilter === id} onClick={() => setCatalogFilter(id)}>
                      {label}
                    </button>
                  ),
                )}
              </nav>
              {pullingModel && (
                <div className="mp-progress" role="status">
                  <span>{getModelMeta(pullingModel).label}</span>
                  <strong>{pullStatus}</strong>
                  <button
                    className="mp-icon"
                    aria-label="Stop download"
                    onClick={() => handlePull(pullingModel)}
                  >
                    <CircleStop size={17} />
                  </button>
                </div>
              )}
              {pullErrorMsg && (
                <div className="mp-error" role="alert">
                  <span>{pullErrorMsg}</span>
                  <button className="mp-icon" aria-label="Dismiss error" onClick={() => setPullErrorMsg("")}>
                    <X size={15} />
                  </button>
                </div>
              )}
              <div
                className="mp-scroll"
                ref={(node) => {
                  scrollRef.current = node;
                  if (node !== scrollEl) setScrollEl(node);
                }}
              >
                {showFrontier && (
                  <FrontierChart
                    items={catalogItems}
                    installedNames={installedNames}
                    effectiveRam={effectiveRam}
                    onSelectModel={chooseFromChart}
                  />
                )}
                <section>
                  <div className="mp-columns">
                    <span>{availableToDownload.length} models</span>
                    <span>Size</span>
                    <span className="mp-ram">RAM</span>
                  </div>
                  {availableToDownload.length > 20 && scrollEl ? (
                    <Virtuoso
                      customScrollParent={scrollEl}
                      data={availableToDownload}
                      overscan={350}
                      defaultItemHeight={62}
                      computeItemKey={(_i, d) => d.name}
                      itemContent={(_i, d) => renderDownload(d)}
                    />
                  ) : (
                    availableToDownload.map(renderDownload)
                  )}
                  {loading && !availableToDownload.length && (
                    <Loading label="Loading models" className="mp-loader">
                      <Skeleton height={12} width="68%" />
                      <Skeleton height={10} width="42%" />
                    </Loading>
                  )}
                  {!loading && !availableToDownload.length && (
                    <p className="mp-empty">
                      {liveError
                        ? "Live catalog unavailable"
                        : catalogFilter === "favorites"
                          ? "Use the star to save models."
                          : "No matching downloads"}
                    </p>
                  )}
                </section>
              </div>
              <footer className="mp-footer">
                <span title={[source, detectedGpu].filter(Boolean).join(" · ")}>
                  {[source, canDownload && detectedGpu].filter(Boolean).join(" · ")}
                </span>
                {provider === "native" && (
                  <button disabled={importingLocal || !!pullingModel} onClick={handleImportLocalGGUF}>
                    <FolderOpen size={15} />
                    {importingLocal ? "Importing…" : "Import GGUF"}
                  </button>
                )}
              </footer>
            </div>
          ) : (
            <div className="mp-layout">
              <div className="mp-triple-grid">
                {/* Left provider rail */}
                <nav aria-label="Providers" className="mp-rail">
                  <div className="mp-rail-top">
                    {renderRailButton("favorites", "Favorites & Installed", <Star size={16} />)}
                    {renderRailButton("local", "Local Open-Source (Native / Ollama)", <OllamaMono size={16} />)}
                    {renderRailButton(
                      "antigravity-cli",
                      "Antigravity CLI subscription",
                      <AntigravityLogo size={16} />,
                      cliProviders.find((c) => c.id === "antigravity-cli")?.installed,
                    )}
                    {renderRailButton(
                      "codex-cli",
                      "Codex CLI subscription",
                      <OpenAIMono size={16} />,
                      cliProviders.find((c) => c.id === "codex-cli")?.installed,
                    )}
                    {renderRailButton(
                      "claude-cli",
                      "Claude Code CLI subscription",
                      <ClaudeColor size={16} />,
                      cliProviders.find((c) => c.id === "claude-cli")?.installed,
                    )}
                    {cliProviders.find((c) => c.id === "opencode-cli")?.installed &&
                      renderRailButton(
                        "opencode-cli",
                        "OpenCode CLI",
                        <Terminal size={15} strokeWidth={1.8} />,
                        true,
                      )}
                    {renderRailButton("openai", "Cloud APIs (OpenRouter, OpenAI, DeepSeek, Groq, xAI…)", <Cloud size={16} strokeWidth={1.75} />)}
                  </div>
                  <div className="flex w-full flex-col items-center gap-0.5">
                    <button
                      type="button"
                      className="mp-rail-add"
                      title="Browse GGUF model catalog"
                      aria-label="Open model catalog"
                      onClick={() => changeView(true)}
                    >
                      <Download size={15} />
                    </button>
                    <button
                      type="button"
                      className="mp-rail-add"
                      title="Connect provider"
                      aria-label="Connect provider"
                      onClick={() => {
                        if (onOpenConnectProvider) {
                          setOpen(false);
                          onOpenConnectProvider();
                        } else {
                          changeView(true);
                        }
                      }}
                    >
                      <Plus size={16} />
                    </button>
                  </div>
                </nav>

                {/* Middle models column */}
                <div className="mp-middle">
                  <div className="mp-search mp-search-compact">
                    <Search size={15} />
                    <input
                      ref={searchRef}
                      value={catalogQuery}
                      aria-label="Search models"
                      placeholder="Search models..."
                      onChange={(event) => {
                        setCatalogQuery(event.target.value);
                        if (!hubOpen) {
                          setCatalogFilter(event.target.value.trim() || !detectedRamGb ? "all" : "pc");
                        }
                      }}
                    />
                    {query && (
                      <button
                        className="mp-icon mp-icon-sm"
                        aria-label="Clear search"
                        onClick={() => {
                          setCatalogQuery("");
                          searchRef.current?.focus();
                        }}
                      >
                        <X size={13} />
                      </button>
                    )}
                    <button
                      className="mp-icon mp-icon-sm"
                      disabled={ollamaOnline === null && !railCLI}
                      title="Refresh models"
                      aria-label="Refresh models"
                      onClick={() => (railCLI && onRefreshCLI ? onRefreshCLI() : onRefresh())}
                    >
                      <RefreshCw size={13} />
                    </button>
                  </div>

                  {pullingModel && (
                    <div className="mp-progress" role="status">
                      <span>{getModelMeta(pullingModel).label}</span>
                      <strong>{pullStatus}</strong>
                      <button className="mp-icon mp-icon-sm" aria-label="Stop download" onClick={() => handlePull(pullingModel)}>
                        <CircleStop size={15} />
                      </button>
                    </div>
                  )}
                  {pullErrorMsg && (
                    <div className="mp-error" role="alert">
                      <span>{pullErrorMsg}</span>
                      <button className="mp-icon mp-icon-sm" aria-label="Dismiss error" onClick={() => setPullErrorMsg("")}>
                        <X size={13} />
                      </button>
                    </div>
                  )}

                  <div
                    className="mp-scroll"
                    ref={(node) => {
                      scrollRef.current = node;
                      if (node !== scrollEl) setScrollEl(node);
                    }}
                  >
                    {renderMiddleContent()}
                  </div>
                </div>

                {/* Right thinking level column */}
                <div className="mp-thinking">
                  <div className="mp-thinking-head">
                    <span>Thinking Level</span>
                    <span className="truncate text-zinc-300">{stagedModel?.label || shortName || "Auto"}</span>
                  </div>
                  <div className="mp-thinking-list">
                    {THINKING_LEVELS.map((lvl) => {
                      const activeLvl = thinkingLevel === lvl.id;
                      return (
                        <button
                          key={lvl.id}
                          type="button"
                          aria-pressed={activeLvl}
                          onClick={() => {
                            if (stagedModel) {
                              commitModelSelection(stagedModel, lvl.id);
                            } else {
                              onThinkingLevelChange?.(lvl.id);
                              setOpen(false);
                            }
                          }}
                          className={cn("mp-thinking-item", activeLvl && "is-active")}
                        >
                          <span>{lvl.label}</span>
                          {activeLvl && <Check size={13} className="text-zinc-200" />}
                        </button>
                      );
                    })}
                  </div>
                  <div className="mp-thinking-desc">
                    {stagedModel ? (
                      <button
                        type="button"
                        onClick={() => commitModelSelection(stagedModel)}
                        className="w-full rounded-md bg-[var(--accent)] px-2.5 py-1.5 text-center text-[11.5px] font-semibold text-black hover:opacity-90 cursor-pointer"
                      >
                        Use {stagedModel.label}
                      </button>
                    ) : (
                      activeThinkingMeta.desc
                    )}
                  </div>
                </div>
              </div>

              <footer className="mp-footer">
                <div className="flex min-w-0 items-center gap-3">
                  <span className="truncate" title={[source, detectedGpu].filter(Boolean).join(" · ")}>
                    {[source, canDownload && detectedGpu].filter(Boolean).join(" · ")}
                  </span>
                  {provider === "native" && (
                    <button disabled={importingLocal || !!pullingModel} onClick={handleImportLocalGGUF}>
                      <FolderOpen size={13} />
                      {importingLocal ? "Importing…" : "Import GGUF"}
                    </button>
                  )}
                </div>
                {onApprovalModeChange && (
                  <button
                    type="button"
                    onClick={cyclePermissions}
                    title="Cycle local permissions"
                    className={cn(
                      "mp-perm-btn",
                      approvalMode === "full" && "text-red-400",
                    )}
                  >
                    <PermIcon size={13} />
                    <span>{permLabel}</span>
                    <ChevronDown size={11} className="rotate-180 opacity-60" />
                  </button>
                )}
              </footer>
            </div>
          )}
        </dialog>
      )}
    </div>
  );
}
