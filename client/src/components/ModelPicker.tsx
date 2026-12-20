import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ArrowsClockwiseIcon, ArrowSquareOutIcon, CaretDownIcon, CheckIcon, DownloadSimpleIcon, MagnifyingGlassIcon, SquaresFourIcon, TrashIcon, XIcon } from "@phosphor-icons/react";
import DeepSeekColor from "@lobehub/icons/es/DeepSeek/components/Color";
import GemmaColor from "@lobehub/icons/es/Gemma/components/Color";
import MetaColor from "@lobehub/icons/es/Meta/components/Color";
import MistralColor from "@lobehub/icons/es/Mistral/components/Color";
import OllamaMono from "@lobehub/icons/es/Ollama/components/Mono";
import OpenAIMono from "@lobehub/icons/es/OpenAI/components/Mono";
import QwenColor from "@lobehub/icons/es/Qwen/components/Color";
import uncensoredCatalog from "@/data/uncensored-catalog.json";
import { cn } from "@/lib/utils";

type ModelFamily = "llama" | "deepseek" | "qwen" | "mistral" | "gemma" | "openai" | "generic";

type CatalogModel = {
  name: string;
  label: string;
  rawName: string;
  params: string;
  size: number;
  ram: number;
  ugi: number | null;
  score: number;
  answers: string;
  thinking: boolean;
  vision: boolean;
  tools?: boolean;
  bestPick?: boolean;
  context?: string;
  family: ModelFamily;
  live?: boolean;
  updatedAt?: string;
};

const CATALOG: CatalogModel[] = uncensoredCatalog as CatalogModel[];

export type PickerModel = {
  name: string;
  size?: number;
};

function getModelMeta(rawName: string): {
  label: string;
  sub: string;
  family: ModelFamily;
} {
  const lower = rawName.toLowerCase();
  if (lower.includes("llama3-lexi")) {
    return { label: "Llama 3 Lexi", sub: "Uncensored · 8B", family: "llama" };
  }
  if (lower.includes("gpt-oss")) {
    const tag = rawName.split(":")[1] || "";
    return { label: `gpt-oss ${tag.toUpperCase()}`.trim(), sub: "Uncensored · Tools", family: "openai" };
  }
  if (lower.includes("llama")) {
    return { label: rawName.split(":")[0], sub: rawName.split(":")[1] || "Llama", family: "llama" };
  }
  if (lower.includes("deepseek")) {
    return { label: "DeepSeek V4 Pro", sub: "Qwen3.5 4B · Q4_K_M", family: "deepseek" };
  }
  if (lower.includes("gemma")) {
    return { label: rawName.split("/").pop()?.split(":")[0] || "Gemma", sub: "Uncensored", family: "gemma" };
  }
  if (lower.includes("mistral") || lower.includes("nemo")) {
    return { label: rawName.split("/").pop()?.split(":")[0] || "Mistral", sub: "Uncensored", family: "mistral" };
  }
  if (lower.includes("qwen")) {
    const base = rawName.split("/").pop()?.split(":")[0] || "Qwen";
    const tag = rawName.split(":")[1] || "";
    if (lower.includes("huihui_ai")) {
      return { label: `${base.replace(/-abliterated/i, "")} ${tag.toUpperCase()}`.trim(), sub: "Abliterated · Tools", family: "qwen" };
    }
    return { label: `Qwen ${tag.toUpperCase()}`.trim(), sub: "Local", family: "qwen" };
  }
  const [base, tag] = rawName.split(":");
  return { label: base.split("/").pop() || base, sub: tag || "Local", family: "generic" };
}

export function ModelBrandIcon({
  family,
  className = "size-4",
}: {
  family: ModelFamily;
  className?: string;
}) {
  if (family === "mistral") {
    return <MistralColor size={16} className={cn("shrink-0", className)} />;
  }
  if (family === "gemma") {
    return <GemmaColor size={16} className={cn("shrink-0", className)} />;
  }
  if (family === "llama") {
    return <MetaColor size={16} className={cn("shrink-0", className)} />;
  }
  if (family === "deepseek") {
    return <DeepSeekColor size={16} className={cn("shrink-0", className)} />;
  }
  if (family === "qwen") {
    return <QwenColor size={16} className={cn("shrink-0", className)} />;
  }
  if (family === "openai") {
    return <OpenAIMono size={16} className={cn("shrink-0 text-zinc-100", className)} />;
  }
  return <OllamaMono size={16} className={cn("shrink-0 text-zinc-300", className)} />;
}

export type EffortLevel = "fast" | "balanced" | "deep";

export function ModelPicker({
  models,
  selectedModel,
  ollamaOnline,
  provider = "native",
  detectedRamGb,
  detectedVramGb,
  detectedGpu,
  onSelect,
  onRefresh,
}: {
  models: PickerModel[];
  selectedModel: string;
  ollamaOnline: boolean | null;
  provider?: "native" | "ollama" | "openai";
  detectedRamGb?: number;
  detectedVramGb?: number;
  detectedGpu?: string;
  effort?: EffortLevel;
  onEffortChange?: (level: EffortLevel) => void;
  onSelect: (modelName: string) => void;
  onRefresh: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [hubOpen, setHubOpen] = useState(false);
  const [openDown, setOpenDown] = useState(false);
  const [listMaxHeight, setListMaxHeight] = useState(260);
  const [pullingModel, setPullingModel] = useState<string | null>(null);
  const [pullStatus, setPullStatus] = useState("");
  const [pullErrorMsg, setPullErrorMsg] = useState("");
  const pullAbortRef = useRef<AbortController | null>(null);
  const [deletingModel, setDeletingModel] = useState<string | null>(null);
  const [catalogFilter, setCatalogFilter] = useState<"pc" | "gpu" | "tools" | "vision" | "all" | "new">("pc");
  const [sortBy, setSortBy] = useState<"score" | "smallest" | "largest">("score");
  const [catalogQuery, setCatalogQuery] = useState("");
  const [expandedModel, setExpandedModel] = useState<string | null>(null);
  const [catalogItems, setCatalogItems] = useState<CatalogModel[]>(CATALOG);
  const [liveModels, setLiveModels] = useState<CatalogModel[]>([]);
  const [loadingLive, setLoadingLive] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const liveMode = catalogFilter === "new";
  const effectiveRam = detectedRamGb && detectedRamGb > 0 ? detectedRamGb : 16;

  // Sync latest daily catalog in background (falls back silently to embedded offline catalog)
  useEffect(() => {
    let active = true;
    fetch("/api/catalog/synced")
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (!active || !data || !Array.isArray(data.models) || data.models.length <= CATALOG.length) return;
        setCatalogItems(data.models as CatalogModel[]);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);

  // Fetch day-0 Hugging Face releases when Live HF mode is active or user types a search query
  useEffect(() => {
    if (!open && !hubOpen) return;
    const q = catalogQuery.trim();
    if (!liveMode && q.length < 3) {
      setLiveModels([]);
      return;
    }
    let cancelled = false;
    const timer = setTimeout(async () => {
      setLoadingLive(true);
      try {
        const url = q ? `/api/catalog/live?q=${encodeURIComponent(q)}` : "/api/catalog/live";
        const resp = await fetch(url);
        if (!resp.ok || cancelled) return;
        const data = await resp.json();
        if (!cancelled && Array.isArray(data.models)) {
          setLiveModels(data.models as CatalogModel[]);
        }
      } catch {
        // Offline — ignore silently
      } finally {
        if (!cancelled) setLoadingLive(false);
      }
    }, liveMode && !q ? 0 : 350);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [open, liveMode, catalogQuery]);

  const handleDelete = async (modelName: string) => {
    if (deletingModel) return;
    setDeletingModel(modelName);
    try {
      const resp = await fetch("/api/models", {
        method: "DELETE",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: modelName, provider }),
      });
      if (resp.ok) {
        onRefresh();
      }
    } finally {
      setDeletingModel(null);
    }
  };

  const installedNames = useMemo(() => new Set(models.map((m) => m.name)), [models]);
  const availableToDownload = useMemo(() => {
    const q = catalogQuery.trim().toLowerCase();
    const applySort = (arr: CatalogModel[]) => {
      if (sortBy === "smallest") {
        return [...arr].sort((a, b) => (a.size || 999) - (b.size || 999));
      }
      if (sortBy === "largest") {
        return [...arr].sort((a, b) => (b.size || 0) - (a.size || 0));
      }
      return arr;
    };
    if (liveMode) {
      return applySort(liveModels.filter((d) => !installedNames.has(d.name)));
    }
    const localMatches = catalogItems.filter((d) => {
      if (installedNames.has(d.name)) return false;
      if (q) {
        return `${d.name} ${d.label} ${d.rawName} ${d.params} ${d.family}`.toLowerCase().includes(q);
      }
      if (catalogFilter === "pc") return d.ram <= effectiveRam;
      if (catalogFilter === "gpu") return Boolean(detectedVramGb && d.size > 0 && d.size <= detectedVramGb - 0.5);
      if (catalogFilter === "tools") return Boolean(d.tools) && d.ram <= effectiveRam;
      if (catalogFilter === "vision") return Boolean(d.vision) && d.ram <= effectiveRam;
      return true;
    });
    if (!q) return applySort(localMatches);
    const seen = new Set(localMatches.map((m) => m.name.toLowerCase()));
    const extra = liveModels.filter(
      (m) => !installedNames.has(m.name) && !seen.has(m.name.toLowerCase()),
    );
    return applySort([...localMatches, ...extra]);
  }, [installedNames, catalogFilter, sortBy, effectiveRam, detectedVramGb, catalogQuery, catalogItems, liveMode, liveModels]);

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
        body: JSON.stringify({ model: modelName, provider }),
        signal: ctrl.signal,
      });
      if (!resp.ok || !resp.body) throw new Error("Pull failed");
      const reader = resp.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";
      let pullError = "";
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
      }
      if (!pullError) {
        onRefresh();
        onSelect(modelName);
      }
    } catch (err) {
      if ((err as Error)?.name !== "AbortError") {
        setPullStatus("Error");
      }
    } finally {
      pullAbortRef.current = null;
      setPullingModel(null);
    }
  };

  useEffect(() => {
    if (!open && !hubOpen) return;
    const onPointer = (e: MouseEvent) => {
      if (open && !rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
        setHubOpen(false);
      }
    };
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, hubOpen]);

  const active = models.find((m) => m.name === selectedModel) || models[0];
  const activeMeta = active
    ? getModelMeta(active.name)
    : {
        label:
          provider === "native"
            ? "Install a model"
            : provider === "openai"
              ? "Select API model"
              : "Ollama offline",
        sub: "",
        family: "generic" as const,
      };

  return (
    <div ref={rootRef} className="relative shrink-0">
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => {
          if (!open && rootRef.current) {
            const rect = rootRef.current.getBoundingClientRect();
            const spaceAbove = rect.top - 72;
            const spaceBelow = window.innerHeight - rect.bottom - 20;
            const shouldOpenDown = spaceBelow > spaceAbove;
            setOpenDown(shouldOpenDown);
            const avail = shouldOpenDown ? spaceBelow : spaceAbove;
            setListMaxHeight(Math.max(120, Math.min(280, Math.floor(avail - 92))));
          }
          setOpen((v) => !v);
        }}
        className="interactive flex h-8 items-center gap-2 rounded-pill border border-white/[0.08] bg-surface px-3 text-xs text-fg hover:border-white/[0.18] hover:bg-white/[0.05] cursor-pointer"
      >
        <ModelBrandIcon family={activeMeta.family} className="size-4" />
        <span className="max-w-[170px] truncate font-medium">{activeMeta.label}</span>
        <CaretDownIcon
          className={cn(
            "size-3.5 shrink-0 text-fg-muted transition-transform duration-200",
            open && "rotate-180",
          )}
        />
      </button>

      <div
        role="listbox"
        className={cn(
          "absolute left-0 z-50 w-[420px] max-w-[92vw] overflow-hidden rounded-2xl border border-white/[0.1] bg-[#141418] shadow-2xl shadow-black/90 transition-[opacity,transform,filter] duration-200 ease-snap",
          openDown ? "top-full mt-2.5 origin-top-left" : "bottom-full mb-2.5 origin-bottom-left",
          open
            ? "pointer-events-auto translate-y-0 scale-100 opacity-100 blur-0"
            : openDown
              ? "pointer-events-none -translate-y-1.5 scale-95 opacity-0 blur-[3px]"
              : "pointer-events-none translate-y-1.5 scale-95 opacity-0 blur-[3px]",
        )}
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-2 border-b border-white/[0.06] px-3.5 py-2.5">
          <span className="text-xs font-medium text-fg-muted">Models</span>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                setOpen(false);
                setHubOpen(true);
              }}
              className="interactive inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] bg-white/[0.05] px-2 py-1 text-[11px] font-medium text-zinc-100 hover:border-red-500/40 hover:bg-red-500/15 hover:text-white cursor-pointer"
            >
              <SquaresFourIcon className="size-3.5 text-red-400" />
              Browse {catalogItems.length} models
            </button>
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onRefresh();
              }}
              title="Refresh models"
              className="interactive rounded-md p-1 text-fg-muted hover:bg-white/[0.07] hover:text-fg cursor-pointer"
            >
              <ArrowsClockwiseIcon className="size-3.5" />
            </button>
          </div>
        </div>

        {/* Model list */}
        <div
          style={{ maxHeight: `${listMaxHeight}px` }}
          className="space-y-0.5 overflow-y-auto p-1.5"
        >
          {pullErrorMsg && (
            <div className="mx-1.5 mb-2 rounded-lg border border-red-500/35 bg-red-950/40 px-2.5 py-1.5 text-[11px] text-red-300">
              {pullErrorMsg}
            </div>
          )}
          {models.length === 0 ? (
            <p className="px-3 py-4 text-center text-xs text-fg-muted">
              {provider === "native"
                ? "No local models installed yet — click Install below."
                : "No local Ollama models found."}
            </p>
          ) : (
            models.map((m) => {
              const meta = getModelMeta(m.name);
              const isSelected = m.name === active?.name;
              const sizeLabel = m.size ? `${(m.size / 1e9).toFixed(1)} GB` : "";
              return (
                <div
                  key={m.name}
                  className={cn(
                    "group interactive flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left",
                    isSelected
                      ? "bg-white/[0.08] text-white"
                      : "text-fg-secondary hover:bg-white/[0.05] hover:text-white",
                  )}
                >
                  <button
                    type="button"
                    role="option"
                    aria-selected={isSelected}
                    onClick={() => {
                      onSelect(m.name);
                      setOpen(false);
                    }}
                    className="flex min-w-0 flex-1 items-center gap-2.5 text-left cursor-pointer"
                  >
                    <ModelBrandIcon family={meta.family} className="size-4" />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-[13px] font-medium">{meta.label}</span>
                        {sizeLabel && (
                          <span className="shrink-0 text-[11px] text-fg-muted">{sizeLabel}</span>
                        )}
                      </div>
                      <p className="truncate text-[11px] text-fg-muted">{meta.sub}</p>
                    </div>
                  </button>
                  <div className="flex shrink-0 items-center gap-1">
                    {isSelected && <CheckIcon className="size-4 text-white" />}
                    <button
                      type="button"
                      disabled={deletingModel === m.name}
                      onClick={(e) => {
                        e.stopPropagation();
                        handleDelete(m.name);
                      }}
                      title={`Uninstall ${meta.label}`}
                      aria-label={`Uninstall ${meta.label}`}
                      className="rounded-md p-1 text-fg-muted opacity-0 transition-opacity hover:bg-red-500/15 hover:text-red-400 group-hover:opacity-100 disabled:opacity-50 cursor-pointer"
                    >
                      <TrashIcon className="size-3.5" />
                    </button>
                  </div>
                </div>
              );
            })
          )}

          <div className="mx-1.5 my-2 border-t border-white/[0.06] pt-2.5">
            <div className="flex items-center justify-between gap-2 px-1">
              <span className="text-[10.5px] font-medium uppercase tracking-wider text-fg-muted">
                {liveMode
                  ? loadingLive
                    ? "Loading new releases..."
                    : `New on HF (${availableToDownload.length})`
                  : `Download (${availableToDownload.length})`}
              </span>
              <div className="flex items-center gap-1">
                {(
                  [
                    { id: "pc", label: "For your PC", title: `Models that fit your ${effectiveRam} GB RAM` },
                    { id: "tools", label: "Agent", title: "Models that support Tools & coding" },
                    { id: "vision", label: "Vision", title: "Models that can read images" },
                    { id: "all", label: "All", title: "Browse full catalog" },
                    { id: "new", label: "New", title: "Latest verified releases from Hugging Face" },
                  ] as const
                ).map((tab) => (
                  <button
                    key={tab.id}
                    type="button"
                    title={tab.title}
                    onClick={(e) => {
                      e.stopPropagation();
                      setCatalogFilter(tab.id);
                    }}
                    className={cn(
                      "rounded-md px-1.5 py-0.5 text-[10.5px] font-medium transition-colors cursor-pointer",
                      catalogFilter === tab.id
                        ? tab.id === "new"
                          ? "bg-emerald-600/25 text-emerald-300 border border-emerald-500/40"
                          : "bg-red-600/25 text-red-200 border border-red-500/40"
                        : "text-fg-muted hover:bg-white/[0.06] hover:text-white",
                    )}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>
            </div>
            <input
              type="text"
              value={catalogQuery}
              onClick={(e) => e.stopPropagation()}
              onChange={(e) => setCatalogQuery(e.target.value)}
              placeholder={`Search ${catalogItems.length} models (qwen, gemma, deepseek, llama...)`}
              className="mt-2 w-full rounded-xl border border-white/[0.08] bg-black/45 px-3 py-1.5 text-[12px] text-fg outline-none placeholder:text-fg-muted/70 focus:border-red-500/40"
            />
          </div>
          {availableToDownload.map((d) => {
            const isPulling = pullingModel === d.name;
            const isExpanded = expandedModel === d.name;
            const fitsGpu = Boolean(detectedVramGb && d.size > 0 && d.size <= detectedVramGb - 0.5);
            const fitsRam = d.ram > 0 && d.ram <= effectiveRam;
            const tooBig = d.ram > effectiveRam;
            const hfUrl = getHuggingFaceUrl(d);
            const sourceRepo = d.name.startsWith("hf.co/")
              ? d.name.slice("hf.co/".length).split(":")[0]
              : d.name;
            return (
              <div
                key={d.name}
                className={cn(
                  "rounded-xl px-2.5 py-2 text-left text-fg-secondary transition-colors",
                  isExpanded ? "bg-white/[0.05] border border-white/[0.08]" : "hover:bg-white/[0.04]",
                )}
              >
                <div className="flex w-full items-center gap-2.5">
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      setExpandedModel((cur) => (cur === d.name ? null : d.name));
                    }}
                    className="flex min-w-0 flex-1 items-center gap-2.5 text-left cursor-pointer"
                  >
                    <ModelBrandIcon family={d.family} className="size-4" />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-[12.5px] font-medium text-zinc-100">
                          {d.label || d.rawName}
                        </span>
                        {d.size > 0 && (
                          <span className="shrink-0 font-mono text-[10.5px] text-fg-muted">
                            {d.size} GB
                          </span>
                        )}
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[10px]">
                        {fitsGpu ? (
                          <span
                            title={`Fits inside your ${detectedVramGb} GB GPU VRAM for maximum speed`}
                            className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-300"
                          >
                            GPU Fast
                          </span>
                        ) : fitsRam ? (
                          <span className="rounded bg-white/[0.06] px-1.5 py-0.5 text-zinc-300">
                            Fits PC
                          </span>
                        ) : tooBig ? (
                          <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-amber-300">
                            Needs {d.ram} GB RAM
                          </span>
                        ) : null}
                        {d.tools && (
                          <span
                            title="Supports Agent tools (files, terminal, web)"
                            className="rounded bg-sky-500/15 px-1.5 py-0.5 text-sky-300"
                          >
                            Tools
                          </span>
                        )}
                        {d.vision && (
                          <span
                            title="Can analyze images & screenshots"
                            className="rounded bg-purple-500/15 px-1.5 py-0.5 text-purple-300"
                          >
                            Vision
                          </span>
                        )}
                        {d.thinking && (
                          <span
                            title="Step-by-step reasoning"
                            className="rounded bg-white/[0.06] px-1.5 py-0.5 text-zinc-400"
                          >
                            Think
                          </span>
                        )}
                        {d.live && (
                          <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-300">
                            HF Live
                          </span>
                        )}
                      </div>
                    </div>
                  </button>
                  <button
                    type="button"
                    disabled={(Boolean(pullingModel) && !isPulling) || (provider !== "native" && !ollamaOnline)}
                    onClick={(e) => {
                      e.stopPropagation();
                      handlePull(d.name);
                    }}
                    title={isPulling ? "Click to cancel download" : `Install ${d.label}`}
                    className={cn(
                      "inline-flex shrink-0 items-center gap-1 rounded-lg border px-2 py-1 text-[11px] font-medium disabled:opacity-50 cursor-pointer",
                      isPulling
                        ? "border-red-500/50 bg-red-600/20 text-red-200 hover:bg-red-600/35"
                        : "border-white/[0.1] bg-white/[0.05] text-white hover:border-red-500/40 hover:bg-red-500/15",
                    )}
                  >
                    <DownloadSimpleIcon className="size-3.5" />
                    {isPulling ? `${pullStatus} ×` : "Install"}
                  </button>
                </div>

                {isExpanded && (
                  <div
                    onClick={(e) => e.stopPropagation()}
                    className="mt-2 space-y-1.5 border-t border-white/[0.07] pt-2 text-[11px] text-zinc-300"
                  >
                    <div className="grid grid-cols-2 gap-x-3 gap-y-1 font-mono text-[10.5px]">
                      <div>
                        <span className="text-fg-muted">Params: </span>
                        <span className="text-zinc-100">{d.params || "GGUF"}</span>
                      </div>
                      <div>
                        <span className="text-fg-muted">RAM req: </span>
                        <span className="text-zinc-100">{d.ram > 0 ? `~${d.ram} GB` : "Auto"}</span>
                      </div>
                      {d.context && (
                        <div>
                          <span className="text-fg-muted">Context: </span>
                          <span className="text-zinc-100">{d.context}</span>
                        </div>
                      )}
                      {d.ugi != null && (
                        <div>
                          <span className="text-fg-muted">UGI Score: </span>
                          <span className="text-red-300">
                            {d.ugi}
                            {d.answers ? ` (${d.answers})` : ""}
                          </span>
                        </div>
                      )}
                    </div>
                    <div className="flex items-center justify-between gap-2 pt-1">
                      <span className="truncate font-mono text-[10px] text-fg-muted" title={sourceRepo}>
                        {sourceRepo}
                      </span>
                      <a
                        href={hfUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex shrink-0 items-center gap-1 rounded-md border border-white/[0.1] bg-white/[0.04] px-2 py-0.5 text-[10.5px] font-medium text-zinc-200 hover:border-red-500/40 hover:text-white"
                      >
                        Hugging Face
                        <ArrowSquareOutIcon className="size-3" />
                      </a>
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between gap-2 border-t border-white/[0.06] bg-white/[0.015] px-3.5 py-2 text-[11px] text-fg-muted">
          <span className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap">
            <span
              className={cn(
                "size-1.5 rounded-full",
                provider === "native" || ollamaOnline ? "bg-emerald-400" : "bg-red-500",
              )}
            />
            {provider === "native"
              ? "Crypton Native"
              : provider === "openai"
                ? "OpenAI API"
                : "Ollama"}
          </span>
          <span className="truncate font-mono text-[10px]" title={detectedGpu || undefined}>
            {detectedGpu ? `${detectedGpu.replace(/\s*Laptop GPU/i, "")} · ` : detectedRamGb ? `${detectedRamGb}GB · ` : ""}
            {models.length} installed
          </span>
        </div>
      </div>

      {/* Full-Screen Model Hub Modal */}
      {hubOpen &&
        createPortal(
          <div
            onClick={() => setHubOpen(false)}
            className="fixed inset-0 z-[100] flex items-center justify-center bg-black/80 p-4 backdrop-blur-md"
          >
            <div
              onClick={(e) => e.stopPropagation()}
              className="flex h-[82vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-white/[0.12] bg-[#0e0e12] shadow-[0_32px_90px_-12px_rgba(0,0,0,0.98)]"
            >
              {/* Modal Header */}
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-white/[0.08] px-5 py-4">
                <div>
                  <div className="flex items-center gap-2.5">
                    <h2 className="text-base font-semibold tracking-tight text-white">
                      Model Hub
                    </h2>
                    <span className="rounded-full border border-white/[0.1] bg-white/[0.04] px-2.5 py-0.5 font-mono text-[11px] text-zinc-300">
                      {catalogItems.length} models
                    </span>
                  </div>
                  <p className="mt-0.5 text-xs text-fg-muted">
                    {detectedGpu
                      ? `${detectedGpu.replace(/\s*Laptop GPU/i, "")} · ${effectiveRam} GB RAM · `
                      : `${effectiveRam} GB RAM · `}
                    {models.length} installed locally
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setHubOpen(false)}
                  aria-label="Close Model Hub"
                  className="interactive rounded-lg p-1.5 text-fg-muted hover:bg-white/[0.08] hover:text-white cursor-pointer"
                >
                  <XIcon className="size-4" />
                </button>
              </div>

              {/* Search & Filter Bar */}
              <div className="space-y-2.5 border-b border-white/[0.06] bg-white/[0.015] px-5 py-3">
                <div className="relative">
                  <MagnifyingGlassIcon className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-fg-muted" />
                  <input
                    type="text"
                    autoFocus
                    value={catalogQuery}
                    onChange={(e) => setCatalogQuery(e.target.value)}
                    placeholder="Search by name, family or size (qwen, gemma, deepseek, llama, mistral, 4b, 9b...)"
                    className="w-full rounded-xl border border-white/[0.1] bg-black/60 py-2 pl-9 pr-3 text-sm text-white outline-none placeholder:text-fg-muted/70 focus:border-red-500/50"
                  />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-1.5">
                    {(
                      [
                        { id: "pc", label: `For your PC (${effectiveRam} GB)` },
                        ...(detectedVramGb
                          ? [{ id: "gpu" as const, label: `GPU Fast (${detectedVramGb} GB)` }]
                          : []),
                        { id: "tools", label: "Agent (Tools)" },
                        { id: "vision", label: "Vision" },
                        { id: "all", label: `All (${catalogItems.length})` },
                        { id: "new", label: "New on Hugging Face" },
                      ] as const
                    ).map((tab) => (
                      <button
                        key={tab.id}
                        type="button"
                        onClick={() => setCatalogFilter(tab.id)}
                        className={cn(
                          "rounded-lg px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer",
                          catalogFilter === tab.id
                            ? tab.id === "new"
                              ? "border border-emerald-500/45 bg-emerald-600/20 text-emerald-200"
                              : "border border-red-500/45 bg-red-600/20 text-red-200"
                            : "border border-white/[0.07] bg-white/[0.03] text-fg-muted hover:bg-white/[0.07] hover:text-white",
                        )}
                      >
                        {tab.label}
                      </button>
                    ))}
                  </div>
                  <div className="flex items-center gap-2">
                    <div className="flex items-center gap-1 rounded-lg border border-white/[0.08] bg-black/40 p-0.5 text-[11px]">
                      {(
                        [
                          { id: "score", label: liveMode ? "Newest" : "Best Score" },
                          { id: "smallest", label: "Smallest" },
                          { id: "largest", label: "Largest" },
                        ] as const
                      ).map((opt) => (
                        <button
                          key={opt.id}
                          type="button"
                          onClick={() => setSortBy(opt.id)}
                          className={cn(
                            "rounded-md px-2 py-0.5 font-medium transition-colors cursor-pointer",
                            sortBy === opt.id
                              ? "bg-white/[0.12] text-white"
                              : "text-fg-muted hover:text-zinc-200",
                          )}
                        >
                          {opt.label}
                        </button>
                      ))}
                    </div>
                    <span className="font-mono text-[11px] text-fg-muted">
                      {loadingLive ? "Loading..." : `${availableToDownload.length}`}
                    </span>
                  </div>
                </div>
              </div>

              {/* Error banner if any */}
              {pullErrorMsg && (
                <div className="mx-5 mt-3 rounded-xl border border-red-500/35 bg-red-950/40 px-3 py-2 text-xs text-red-300">
                  {pullErrorMsg}
                </div>
              )}

              {/* Spacious 2-Column Card Grid */}
              <div className="flex-1 overflow-y-auto p-5">
                {availableToDownload.length === 0 ? (
                  <div className="flex h-40 items-center justify-center text-sm text-fg-muted">
                    {loadingLive
                      ? "Fetching latest verified models from Hugging Face..."
                      : "No models match this filter."}
                  </div>
                ) : (
                  <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                    {availableToDownload.map((d) => {
                      const isPulling = pullingModel === d.name;
                      const fitsGpu = Boolean(detectedVramGb && d.size > 0 && d.size <= detectedVramGb - 0.5);
                      const fitsRam = d.ram > 0 && d.ram <= effectiveRam;
                      const tooBig = d.ram > effectiveRam;
                      const hfUrl = getHuggingFaceUrl(d);
                      const sourceRepo = d.name.startsWith("hf.co/")
                        ? d.name.slice("hf.co/".length).split(":")[0]
                        : d.name;

                      return (
                        <div
                          key={d.name}
                          onMouseMove={(e) => {
                            const r = e.currentTarget.getBoundingClientRect();
                            e.currentTarget.style.setProperty("--spot-x", `${e.clientX - r.left}px`);
                            e.currentTarget.style.setProperty("--spot-y", `${e.clientY - r.top}px`);
                          }}
                          className="crypton-spotlight-card flex flex-col justify-between gap-3 rounded-2xl border border-white/[0.08] bg-[#141419] p-3.5 transition-colors hover:border-red-500/35"
                        >
                          <div className="space-y-2">
                            <div className="flex items-start justify-between gap-2">
                              <div className="flex min-w-0 items-center gap-2.5">
                                <ModelBrandIcon family={d.family} className="size-5" />
                                <div className="min-w-0">
                                  <h3 className="truncate text-[13.5px] font-semibold text-white">
                                    {d.label || d.rawName}
                                  </h3>
                                  <p className="truncate font-mono text-[10.5px] text-fg-muted" title={sourceRepo}>
                                    {sourceRepo}
                                  </p>
                                </div>
                              </div>
                              {d.size > 0 && (
                                <span className="shrink-0 rounded-md bg-white/[0.05] px-2 py-0.5 font-mono text-[11px] text-zinc-200">
                                  {d.size} GB
                                </span>
                              )}
                            </div>

                            {/* Badges */}
                            <div className="flex flex-wrap items-center gap-1.5 text-[10.5px]">
                              {fitsGpu ? (
                                <span className="rounded-md bg-emerald-500/15 px-2 py-0.5 text-emerald-300">
                                  GPU Fast
                                </span>
                              ) : fitsRam ? (
                                <span className="rounded-md bg-white/[0.06] px-2 py-0.5 text-zinc-300">
                                  Fits PC
                                </span>
                              ) : tooBig ? (
                                <span className="rounded-md bg-amber-500/15 px-2 py-0.5 text-amber-300">
                                  Needs {d.ram} GB RAM
                                </span>
                              ) : null}
                              {d.tools && (
                                <span className="rounded-md bg-sky-500/15 px-2 py-0.5 text-sky-300">
                                  Tools
                                </span>
                              )}
                              {d.vision && (
                                <span className="rounded-md bg-purple-500/15 px-2 py-0.5 text-purple-300">
                                  Vision
                                </span>
                              )}
                              {d.thinking && (
                                <span className="rounded-md bg-white/[0.06] px-2 py-0.5 text-zinc-400">
                                  Think
                                </span>
                              )}
                              {d.live && (
                                <span className="rounded-md bg-emerald-500/15 px-2 py-0.5 text-emerald-300">
                                  HF Live
                                </span>
                              )}
                            </div>

                            {/* Deep Specs */}
                            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[10.5px] text-fg-muted">
                              <span>Params: <strong className="text-zinc-200">{d.params || "GGUF"}</strong></span>
                              {d.ram > 0 && (
                                <span>RAM: <strong className="text-zinc-200">~{d.ram} GB</strong></span>
                              )}
                              {d.context && (
                                <span>Ctx: <strong className="text-zinc-200">{d.context}</strong></span>
                              )}
                              {d.ugi != null && (
                                <span>UGI: <strong className="text-red-300">{d.ugi}</strong></span>
                              )}
                              {d.updatedAt && (
                                <span>Date: <strong className="text-zinc-200">{d.updatedAt}</strong></span>
                              )}
                            </div>
                          </div>

                          {/* Footer Actions */}
                          <div className="flex items-center justify-between gap-2 border-t border-white/[0.06] pt-2.5">
                            <a
                              href={hfUrl}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex items-center gap-1 text-[11.5px] text-fg-muted hover:text-white"
                            >
                              Hugging Face
                              <ArrowSquareOutIcon className="size-3.5" />
                            </a>
                            <button
                              type="button"
                              disabled={(Boolean(pullingModel) && !isPulling) || (provider !== "native" && !ollamaOnline)}
                              onClick={() => handlePull(d.name)}
                              className={cn(
                                "inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium disabled:opacity-50 cursor-pointer",
                                isPulling
                                  ? "border-red-500/50 bg-red-600/25 text-red-200 hover:bg-red-600/40"
                                  : "border-white/[0.12] bg-white/[0.06] text-white hover:border-red-500/50 hover:bg-red-600/20",
                              )}
                            >
                              <DownloadSimpleIcon className="size-3.5" />
                              {isPulling ? `${pullStatus} ×` : "Install"}
                            </button>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>
          </div>,
          document.body,
        )}
    </div>
  );
}
