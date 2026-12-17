import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowsClockwiseIcon, CaretDownIcon, CheckIcon, DownloadSimpleIcon, TrashIcon } from "@phosphor-icons/react";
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
};

const CATALOG: CatalogModel[] = uncensoredCatalog as CatalogModel[];
const RAM_TIERS = [
  { label: "8 GB", maxRam: 8 },
  { label: "16 GB", maxRam: 16 },
  { label: "32 GB", maxRam: 32 },
  { label: "All", maxRam: 999 },
];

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

export function ModelPicker({
  models,
  selectedModel,
  ollamaOnline,
  detectedRamGb,
  onSelect,
  onRefresh,
}: {
  models: PickerModel[];
  selectedModel: string;
  ollamaOnline: boolean | null;
  detectedRamGb?: number;
  onSelect: (modelName: string) => void;
  onRefresh: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [openDown, setOpenDown] = useState(false);
  const [listMaxHeight, setListMaxHeight] = useState(260);
  const [pullingModel, setPullingModel] = useState<string | null>(null);
  const [pullStatus, setPullStatus] = useState("");
  const [deletingModel, setDeletingModel] = useState<string | null>(null);
  const [maxRam, setMaxRam] = useState(16);
  const [ramInitialized, setRamInitialized] = useState(false);
  const [catalogQuery, setCatalogQuery] = useState("");
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (detectedRamGb && !ramInitialized) {
      if (detectedRamGb <= 10) setMaxRam(8);
      else if (detectedRamGb <= 20) setMaxRam(16);
      else if (detectedRamGb <= 40) setMaxRam(32);
      else setMaxRam(999);
      setRamInitialized(true);
    }
  }, [detectedRamGb, ramInitialized]);

  const handleDelete = async (modelName: string) => {
    if (deletingModel) return;
    setDeletingModel(modelName);
    try {
      const resp = await fetch("/api/models", {
        method: "DELETE",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: modelName }),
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
    return CATALOG.filter((d) => {
      if (installedNames.has(d.name)) return false;
      if (!q && d.ram > maxRam) return false;
      if (q && !`${d.name} ${d.label} ${d.rawName} ${d.params} ${d.family}`.toLowerCase().includes(q)) return false;
      return true;
    }).slice(0, q ? 60 : 30);
  }, [installedNames, maxRam, catalogQuery]);

  const handlePull = async (modelName: string) => {
    if (pullingModel) return;
    setPullingModel(modelName);
    setPullStatus("Starting...");
    try {
      const resp = await fetch("/api/pull", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ model: modelName }),
      });
      if (!resp.ok || !resp.body) throw new Error("Pull failed");
      const reader = resp.body.getReader();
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
            if (json.total && json.completed) {
              const pct = Math.round((json.completed / json.total) * 100);
              setPullStatus(`${pct}%`);
            } else if (json.status) {
              setPullStatus(json.status);
            }
          } catch {}
        }
      }
      onRefresh();
      onSelect(modelName);
    } catch {
      setPullStatus("Error");
    } finally {
      setPullingModel(null);
    }
  };

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const active = models.find((m) => m.name === selectedModel) || models[0];
  const activeMeta = active
    ? getModelMeta(active.name)
    : { label: "Ollama offline", sub: "", family: "generic" as const };

  return (
    <div ref={rootRef} className="relative shrink-0">
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => {
          if (!open && rootRef.current) {
            const rect = rootRef.current.getBoundingClientRect();
            const spaceAbove = rect.top - 16;
            const spaceBelow = window.innerHeight - rect.bottom - 16;
            const shouldOpenDown = spaceBelow > spaceAbove;
            setOpenDown(shouldOpenDown);
            const avail = shouldOpenDown ? spaceBelow : spaceAbove;
            setListMaxHeight(Math.max(140, Math.min(300, Math.floor(avail - 86))));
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
          "absolute left-0 z-50 w-[370px] max-w-[90vw] overflow-hidden rounded-2xl border border-white/[0.1] bg-[#141418] shadow-2xl shadow-black/90 transition-[opacity,transform,filter] duration-200 ease-snap",
          openDown ? "top-full mt-2.5 origin-top-left" : "bottom-full mb-2.5 origin-bottom-left",
          open
            ? "pointer-events-auto translate-y-0 scale-100 opacity-100 blur-0"
            : openDown
              ? "pointer-events-none -translate-y-1.5 scale-95 opacity-0 blur-[3px]"
              : "pointer-events-none translate-y-1.5 scale-95 opacity-0 blur-[3px]",
        )}
      >
        {/* Header */}
        <div className="flex items-center justify-between border-b border-white/[0.06] px-3.5 py-2.5">
          <span className="text-xs font-medium text-fg-muted">Models</span>
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onRefresh();
            }}
            title="Refresh Ollama models"
            className="interactive rounded-md p-1 text-fg-muted hover:bg-white/[0.07] hover:text-fg cursor-pointer"
          >
            <ArrowsClockwiseIcon className="size-3.5" />
          </button>
        </div>

        {/* Model list */}
        <div
          style={{ maxHeight: `${listMaxHeight}px` }}
          className="space-y-0.5 overflow-y-auto p-1.5"
        >
          {models.length === 0 ? (
            <p className="px-3 py-4 text-center text-xs text-fg-muted">
              No local Ollama models found.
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

          <div className="mx-2 my-1.5 border-t border-white/[0.06] pt-2">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[10.5px] font-medium uppercase tracking-wider text-fg-muted">
                UGI Leaderboard ({availableToDownload.length})
              </span>
              <div className="flex items-center gap-1">
                {RAM_TIERS.map((tier) => (
                  <button
                    key={tier.label}
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      setMaxRam(tier.maxRam);
                    }}
                    className={cn(
                      "rounded-md px-1.5 py-0.5 font-mono text-[10px] cursor-pointer",
                      maxRam === tier.maxRam
                        ? "bg-red-600/25 text-red-300 border border-red-500/40"
                        : "text-fg-muted hover:bg-white/[0.06] hover:text-white",
                    )}
                  >
                    {tier.label}
                  </button>
                ))}
              </div>
            </div>
            <input
              type="text"
              value={catalogQuery}
              onClick={(e) => e.stopPropagation()}
              onChange={(e) => setCatalogQuery(e.target.value)}
              placeholder={`Filter ${CATALOG.length} uncensored models (qwen, gemma, deepseek...)`}
              className="mt-2 w-full rounded-lg border border-white/[0.08] bg-black/40 px-2.5 py-1 text-[11.5px] text-fg outline-none placeholder:text-fg-muted/70 focus:border-red-500/40"
            />
          </div>
          {availableToDownload.map((d) => {
            const isPulling = pullingModel === d.name;
            return (
              <div
                key={d.name}
                className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-left text-fg-secondary hover:bg-white/[0.04]"
              >
                <ModelBrandIcon family={d.family} className="size-4" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate text-[12.5px] font-medium text-zinc-200">
                      {d.rawName}
                    </span>
                    <span className="shrink-0 font-mono text-[10.5px] text-fg-muted">
                      {d.size} GB
                    </span>
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[10.5px] text-fg-muted">
                    {d.bestPick && (
                      <span className="rounded bg-red-600/20 px-1 font-mono text-[9.5px] text-red-300 border border-red-500/30">
                        Best Pick
                      </span>
                    )}
                    {d.ugi && (
                      <span className="font-mono text-red-300/90">UGI {d.ugi}</span>
                    )}
                    {d.answers && <span>· {d.answers}</span>}
                    <span>{d.ugi || d.answers ? "· " : ""}~{d.ram}GB RAM</span>
                    {d.context && (
                      <span className="font-mono text-[9.5px] text-zinc-400">· {d.context}</span>
                    )}
                    {d.tools && (
                      <span className="rounded bg-emerald-500/15 px-1 text-[9.5px] text-emerald-300">
                        Tools
                      </span>
                    )}
                    {d.thinking && (
                      <span className="rounded bg-white/[0.06] px-1 text-[9.5px] text-zinc-300">
                        Think
                      </span>
                    )}
                    {d.vision && (
                      <span className="rounded bg-white/[0.06] px-1 text-[9.5px] text-zinc-300">
                        Vision
                      </span>
                    )}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={Boolean(pullingModel) || !ollamaOnline}
                  onClick={(e) => {
                    e.stopPropagation();
                    handlePull(d.name);
                  }}
                  className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-white/[0.1] bg-white/[0.05] px-2 py-1 text-[11px] font-medium text-white hover:border-red-500/40 hover:bg-red-500/15 disabled:opacity-50 cursor-pointer"
                >
                  <DownloadSimpleIcon className="size-3.5" />
                  {isPulling ? pullStatus : "Install"}
                </button>
              </div>
            );
          })}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between border-t border-white/[0.06] bg-white/[0.015] px-3.5 py-2 text-[11px] text-fg-muted">
          <span className="inline-flex items-center gap-1.5">
            <span
              className={cn(
                "size-1.5 rounded-full",
                ollamaOnline ? "bg-emerald-400" : "bg-red-500",
              )}
            />
            Ollama · 127.0.0.1
          </span>
          <span className="font-mono text-[10px]">
            {detectedRamGb ? `${detectedRamGb} GB RAM · ` : ""}
            {models.length} installed
          </span>
        </div>
      </div>
    </div>
  );
}
