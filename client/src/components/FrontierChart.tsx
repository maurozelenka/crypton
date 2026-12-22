import { useEffect, useMemo, useRef, useState } from "react";
import DeepSeekColor from "@lobehub/icons/es/DeepSeek/components/Color";
import GemmaColor from "@lobehub/icons/es/Gemma/components/Color";
import MetaColor from "@lobehub/icons/es/Meta/components/Color";
import MistralColor from "@lobehub/icons/es/Mistral/components/Color";
import OllamaMono from "@lobehub/icons/es/Ollama/components/Mono";
import OpenAIMono from "@lobehub/icons/es/OpenAI/components/Mono";
import QwenColor from "@lobehub/icons/es/Qwen/components/Color";

export type FrontierItem = {
  name: string;
  label?: string;
  rawName: string;
  size: number;
  ram: number;
  score: number;
  ugi?: number | null;
  family: string;
  tools?: boolean;
  vision?: boolean;
  thinking?: boolean;
};

function BrandLogo({ family }: { family: string }) {
  if (family === "deepseek") return <DeepSeekColor size={15} />;
  if (family === "gemma") return <GemmaColor size={15} />;
  if (family === "llama") return <MetaColor size={15} />;
  if (family === "mistral") return <MistralColor size={15} />;
  if (family === "qwen") return <QwenColor size={15} />;
  if (family === "openai") return <OpenAIMono size={15} className="text-white" />;
  return <OllamaMono size={15} className="text-zinc-200" />;
}

function shortModelLabel(raw: string): string {
  const cleaned = raw
    .replace(/\s*\(.*?\)\s*/g, " ")
    .replace(/\s*(Uncensored|abliterated|heretic|instruct|gguf)\s*/gi, " ")
    .replace(/\s+/g, " ")
    .trim();
  if (cleaned.length <= 24) return cleaned;
  const cut = cleaned.slice(0, 24);
  const lastSpace = cut.lastIndexOf(" ");
  const out = (lastSpace >= 10 ? cut.slice(0, lastSpace) : cut).replace(/[.\-_,;:]+$/, "").trim();
  return out || cleaned.slice(0, 22);
}

export function FrontierChart({
  items,
  installedNames,
  effectiveRam,
  onSelectModel,
}: {
  items: FrontierItem[];
  installedNames: Set<string>;
  effectiveRam: number;
  onSelectModel: (query: string) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<import("echarts").ECharts | null>(null);
  const [onlyFitsPc, setOnlyFitsPc] = useState(true);
  const [isZoomed, setIsZoomed] = useState(false);
  const [nodeCoords, setNodeCoords] = useState<
    { model: FrontierItem & { yVal: number }; x: number; y: number; installed: boolean }[]
  >([]);

  const { backgroundPts, frontier } = useMemo(() => {
    const valid = items
      .filter((m) => m.size > 0 && m.size <= 140 && (m.score > 0 || (m.ugi ?? 0) > 0))
      .filter((m) => (!onlyFitsPc ? true : m.ram <= effectiveRam))
      .map((m) => {
        const raw = m.score > 0 ? m.score : m.ugi ?? 35;
        const yVal = raw <= 60 ? Math.min(96, Math.round(45 + (raw / 55) * 48)) : Math.min(99, Math.round(raw));
        return { ...m, yVal };
      });

    const bySize = [...valid].sort((a, b) => a.size - b.size || b.yVal - a.yVal);
    const front: typeof valid = [];
    let bestY = -1;
    for (const m of bySize) {
      if (m.yVal > bestY + 1) {
        front.push(m);
        bestY = m.yVal;
      }
    }
    const frontSet = new Set(front.map((m) => m.name));
    return {
      backgroundPts: valid.filter((m) => !frontSet.has(m.name)),
      frontier: front,
    };
  }, [items, onlyFitsPc, effectiveRam]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    let disposed = false;
    let chart: import("echarts").ECharts | null = null;
    let ro: ResizeObserver | null = null;

    const syncCoords = () => {
      if (!chart || disposed) return;
      const w = el.clientWidth;
      const h = el.clientHeight;
      const next: { model: FrontierItem & { yVal: number }; x: number; y: number; installed: boolean }[] = [];
      for (const m of frontier) {
        const pt = chart.convertToPixel({ seriesIndex: 1 }, [m.size, m.yVal]);
        if (Array.isArray(pt) && Number.isFinite(pt[0]) && Number.isFinite(pt[1])) {
          if (pt[0] >= 36 && pt[0] <= w - 18 && pt[1] >= 16 && pt[1] <= h - 24) {
            next.push({
              model: m,
              x: pt[0],
              y: pt[1],
              installed: installedNames.has(m.name.toLowerCase()),
            });
          }
        }
      }
      setNodeCoords(next);
    };

    import("echarts").then((echarts) => {
      if (disposed || !el) return;
      chart = echarts.init(el, undefined, { renderer: "canvas" });
      chartRef.current = chart;
      setIsZoomed(false);

      chart.setOption({
        backgroundColor: "transparent",
        animationDuration: 280,
        grid: { left: 44, right: 28, top: 44, bottom: 32 },
        tooltip: {
          trigger: "item",
          backgroundColor: "#141418",
          borderColor: "rgba(255,255,255,0.14)",
          padding: [8, 10],
          textStyle: { color: "#f4f4f5", fontSize: 12 },
          formatter: (params: unknown) => {
            const p = params as { data?: { model?: FrontierItem & { yVal: number } } };
            const m = p.data?.model;
            if (!m) return "";
            const tags = [
              m.tools ? "Tools" : "",
              m.vision ? "Vision" : "",
              m.thinking ? "Think" : "",
              installedNames.has(m.name.toLowerCase()) ? "Installed" : "",
            ]
              .filter(Boolean)
              .join(" · ");
            return `<div style="font-weight:600;margin-bottom:3px">${m.label || m.rawName}</div>
              <div style="font-family:monospace;font-size:11px;color:#a1a1aa">
                Score <b style="color:#f43f5e">${m.yVal}</b> · ${m.size} GB · ~${m.ram} GB RAM
              </div>
              ${tags ? `<div style="margin-top:3px;font-size:10.5px;color:#34d399">${tags}</div>` : ""}`;
          },
        },
        dataZoom: [
          { type: "inside", xAxisIndex: 0, filterMode: "none" },
          { type: "inside", yAxisIndex: 0, filterMode: "none" },
        ],
        xAxis: {
          type: "log",
          logBase: 2,
          axisLine: { lineStyle: { color: "rgba(255,255,255,0.12)" } },
          axisTick: { show: false },
          axisLabel: {
            color: "#a1a1aa",
            fontSize: 11,
            fontFamily: "monospace",
            margin: 10,
            formatter: (v: number) => `${v >= 1 ? Math.round(v) : v} GB`,
          },
          splitLine: { show: false },
        },
        yAxis: {
          type: "value",
          min: (val: { min: number }) => Math.max(40, Math.floor((val.min - 5) / 10) * 10),
          max: 102,
          axisLine: { lineStyle: { color: "rgba(255,255,255,0.12)" } },
          axisTick: { show: false },
          axisLabel: { color: "#a1a1aa", fontSize: 11, fontFamily: "monospace" },
          splitLine: { lineStyle: { color: "rgba(255,255,255,0.06)" } },
        },
        series: [
          {
            name: "Other models",
            type: "scatter",
            symbol: "rect",
            z: 2,
            data: backgroundPts.map((m) => {
              const isInstalled = installedNames.has(m.name.toLowerCase());
              return {
                value: [m.size, m.yVal],
                model: m,
                symbolSize: isInstalled ? 9 : 6,
                itemStyle: isInstalled
                  ? { color: "#10b981", borderColor: "#ffffff", borderWidth: 1 }
                  : { color: "#52525b", opacity: 0.65 },
              };
            }),
            emphasis: {
              scale: 1.6,
              itemStyle: { color: "#e4e4e7", opacity: 1 },
            },
          },
          {
            name: "Pareto Frontier",
            type: "line",
            smooth: false,
            symbol: "circle",
            symbolSize: 22,
            z: 10,
            lineStyle: { color: "#e11d48", width: 2.2 },
            itemStyle: { color: "transparent", borderWidth: 0 },
            labelLine: {
              show: true,
              length2: 10,
              lineStyle: { color: "rgba(225,29,72,0.75)", width: 1 },
            },
            labelLayout: { hideOverlap: true },
            data: frontier.map((m, idx) => {
              const short = shortModelLabel(m.label || m.rawName);
              const above = idx % 2 === 0;
              return {
                value: [m.size, m.yVal],
                model: m,
                label: {
                  show: true,
                  position: above ? "top" : "bottom",
                  distance: 16,
                  color: "#f4f4f5",
                  fontSize: 10.5,
                  fontWeight: 500,
                  backgroundColor: "#1c1c21",
                  borderColor: "rgba(255,255,255,0.12)",
                  borderWidth: 1,
                  borderRadius: 5,
                  padding: [4, 7],
                  formatter: short,
                },
              };
            }),
          },
        ],
      });

      syncCoords();
      chart.on("dataZoom", () => {
        setIsZoomed(true);
        syncCoords();
      });
      chart.on("finished", syncCoords);
      chart.on("click", (params: unknown) => {
        const p = params as { data?: { model?: FrontierItem } };
        const m = p.data?.model;
        if (m) onSelectModel(m.label || m.rawName);
      });

      ro = new ResizeObserver(() => {
        chart?.resize();
        syncCoords();
      });
      ro.observe(el);
    });

    return () => {
      disposed = true;
      ro?.disconnect();
      chart?.dispose();
      chartRef.current = null;
    };
  }, [backgroundPts, frontier, installedNames, onSelectModel]);

  return (
    <div className="shrink-0 border-b border-white/[0.08] px-5 py-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2 border-b border-white/[0.08] pb-3">
        <h3 className="text-sm font-semibold tracking-tight text-white">
          Quality and size
        </h3>
        <div className="flex flex-wrap items-center gap-3">
          {isZoomed && (
            <button
              type="button"
              onClick={() => {
                chartRef.current?.dispatchAction({ type: "restore" });
                setIsZoomed(false);
              }}
              className="rounded-md border border-white/[0.12] px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-white/[0.08] cursor-pointer"
            >
              Reset zoom
            </button>
          )}
          <span className="inline-flex items-center gap-1.5 text-[11px] text-zinc-400">
            <span className="size-2 rounded-full bg-emerald-400" />
            Installed
          </span>
          <span className="inline-flex items-center gap-1.5 text-[11px] text-zinc-400">
            <span className="size-2.5 rounded-sm bg-red-600" />
            Best score for the size
          </span>
          <div className="flex rounded-lg border border-white/[0.1] bg-black/40 p-0.5 text-[11px]">
            <button
              type="button"
              onClick={() => setOnlyFitsPc(true)}
              className={`rounded-md px-2.5 py-0.5 font-medium transition-colors cursor-pointer ${
                onlyFitsPc ? "bg-white/[0.12] text-white" : "text-fg-muted hover:text-white"
              }`}
            >
              PC ({effectiveRam}GB)
            </button>
            <button
              type="button"
              onClick={() => setOnlyFitsPc(false)}
              className={`rounded-md px-2.5 py-0.5 font-medium transition-colors cursor-pointer ${
                !onlyFitsPc ? "bg-white/[0.12] text-white" : "text-fg-muted hover:text-white"
              }`}
            >
              All
            </button>
          </div>
        </div>
      </div>
      <div className="relative h-[270px] w-full">
        <div ref={containerRef} className="h-full w-full" />
        {/* Crisp React overlay for real @lobehub/icons brand logos */}
        <div className="pointer-events-none absolute inset-0 overflow-hidden">
          {nodeCoords.map(({ model, x, y, installed }) => (
            <button
              key={model.name}
              type="button"
              onClick={() => onSelectModel(model.label || model.rawName)}
              title={`${model.label || model.rawName} · Score ${model.yVal} · ${model.size} GB`}
              style={{ left: x, top: y }}
              className={`pointer-events-auto absolute flex size-6 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-md bg-[#141418] shadow-md transition-colors hover:bg-white/15 cursor-pointer ${
                installed ? "ring-[1.5px] ring-emerald-400" : "ring-[1.5px] ring-red-500"
              }`}
            >
              <BrandLogo family={model.family} />
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}
