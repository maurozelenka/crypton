import { useEffect, useRef, useState } from "react";
import { Check, Copy, RefreshCw, X } from "lucide-react";
import type { CLIProviderInfo, Message, ProviderKind, ThinkingLevel } from "@/chat/types";
import type { LiveHardware } from "@/components/Preferences";

function HairlineMeter({
  label,
  total,
  free,
  color = "var(--accent)",
}: {
  label: string;
  total?: number;
  free?: number;
  color?: string;
}) {
  if (!total) return null;
  const known = typeof free === "number" && free >= 0;
  const used = known ? Math.max(0, total - free) : 0;
  const pct = known ? Math.min(100, (used / total) * 100) : 0;
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between text-[12px]">
        <span className="text-zinc-400">{label}</span>
        <span className="font-mono tabular-nums text-zinc-200">
          {known ? `${used.toFixed(1)} / ` : ""}
          {total} GB
        </span>
      </div>
      {known && (
        <div className="h-[3px] w-full overflow-hidden rounded-full bg-white/[0.1]">
          <div className="h-full rounded-full transition-all duration-300" style={{ width: `${pct}%`, background: color }} />
        </div>
      )}
    </div>
  );
}

export function TelemetryDrawer({
  open,
  onClose,
  provider,
  selectedModel,
  thinkingLevel,
  messages,
  usedTokens,
  numCtx,
  cliProviders,
  onRefreshCLI,
  onOpenBenchmarks,
}: {
  open: boolean;
  onClose: () => void;
  provider: ProviderKind;
  selectedModel: string;
  thinkingLevel: ThinkingLevel;
  messages: Message[];
  usedTokens: number;
  numCtx: number;
  cliProviders: CLIProviderInfo[];
  onRefreshCLI: () => void;
  onOpenBenchmarks: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const [hw, setHw] = useState<LiveHardware | null>(null);
  const [busyUnload, setBusyUnload] = useState(false);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    if (open && !dialog.open) dialog.showModal();
    if (!open && dialog.open) dialog.close();
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const ctrl = new AbortController();
    let timer = 0;
    const poll = async () => {
      try {
        const res = await fetch("/api/hardware", { signal: ctrl.signal });
        if (res.ok) {
          setHw(await res.json());
          setError("");
        }
      } catch {
        if (!ctrl.signal.aborted) setError("Hardware telemetry unavailable.");
      } finally {
        if (!ctrl.signal.aborted) timer = window.setTimeout(poll, 4000);
      }
    };
    void poll();
    return () => {
      ctrl.abort();
      window.clearTimeout(timer);
    };
  }, [open, tick]);

  if (!open) return null;

  const tpsValues = messages
    .map((m) => Number(m.stats?.tokPerSec))
    .filter((v) => Number.isFinite(v) && v > 0);
  const ttftValues = messages
    .map((m) => Number(String(m.stats?.ttft || "").replace(/s$/i, "")))
    .filter((v) => Number.isFinite(v) && v > 0);
  const avgTps = tpsValues.length ? (tpsValues.reduce((a, b) => a + b, 0) / tpsValues.length).toFixed(1) : "—";
  const avgTtft = ttftValues.length ? `${(ttftValues.reduce((a, b) => a + b, 0) / ttftValues.length).toFixed(2)}s` : "—";

  const unload = async () => {
    setBusyUnload(true);
    setError("");
    try {
      const res = await fetch("/api/engine/unload", { method: "POST" });
      if (!res.ok) {
        setError(res.status === 409 ? "Finish the current generation first." : "Could not unload model.");
      } else {
        setTick((v) => v + 1);
      }
    } catch {
      setError("Could not reach Crypton.");
    } finally {
      setBusyUnload(false);
    }
  };

  const plan = hw?.inference;

  return (
    <dialog
      ref={ref}
      aria-label="System and Telemetry"
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === ref.current) onClose();
      }}
      className="fixed inset-0 m-auto w-[min(520px,calc(100vw-24px))] max-h-[86dvh] overflow-hidden rounded-2xl border border-white/[0.12] bg-[#0e0e11] p-0 text-zinc-100 shadow-[0_32px_90px_-16px_rgba(0,0,0,0.95)] backdrop:bg-black/70 backdrop:backdrop-blur-sm"
    >
      <div className="flex max-h-[86dvh] flex-col">
        <header className="flex items-center justify-between border-b border-white/[0.08] px-5 py-3.5">
          <h2 className="text-[14px] font-semibold tracking-tight text-white">System &amp; Telemetry</h2>
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => {
                setTick((v) => v + 1);
                onRefreshCLI();
              }}
              aria-label="Refresh telemetry"
              title="Refresh"
              className="flex size-7 items-center justify-center rounded-md text-zinc-400 hover:bg-white/[0.07] hover:text-white cursor-pointer"
            >
              <RefreshCw size={14} />
            </button>
            <button
              type="button"
              onClick={onClose}
              aria-label="Close telemetry"
              className="flex size-7 items-center justify-center rounded-md text-zinc-400 hover:bg-white/[0.07] hover:text-white cursor-pointer"
            >
              <X size={16} />
            </button>
          </div>
        </header>

        <div className="flex-1 overflow-y-auto px-5 py-4 divide-y divide-white/[0.07]">
          {/* Hardware */}
          <section className="pb-4 space-y-3">
            <div className="flex items-center justify-between">
              <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-400">Hardware</span>
              {hw && (
                <span className="text-[11.5px] text-zinc-400 truncate max-w-[300px]">
                  {[plan?.gpu || hw.gpuName, hw.cpus && `${hw.cpus} CPUs`].filter(Boolean).join(" · ")}
                </span>
              )}
            </div>
            {hw ? (
              <div className="space-y-3">
                <HairlineMeter label="RAM" total={hw.totalRamGb} free={hw.freeRamGb || undefined} />
                <HairlineMeter label="VRAM" total={hw.vramGb} free={hw.freeVramGb || undefined} color="#9e8cff" />
                {plan?.model ? (
                  <div className="flex items-center justify-between gap-3 pt-1 text-[12px]">
                    <div className="min-w-0">
                      <div className="truncate font-mono text-zinc-200">{plan.model.split("/").pop()}</div>
                      <div className="text-[11px] text-zinc-400">
                        {plan.device === "none" ? "CPU" : `${plan.device} · layers ${plan.layers}`} · {plan.context} ctx · {plan.threads} threads
                      </div>
                    </div>
                    <button
                      type="button"
                      disabled={busyUnload}
                      onClick={unload}
                      className="shrink-0 rounded-md border border-white/[0.1] px-2.5 py-1 text-[11.5px] text-zinc-200 hover:bg-white/[0.08] disabled:opacity-40 cursor-pointer"
                    >
                      {busyUnload ? "Unloading…" : "Unload"}
                    </button>
                  </div>
                ) : (
                  <div className="text-[11.5px] text-zinc-500">Native engine idle</div>
                )}
              </div>
            ) : (
              <p className="text-[12px] text-zinc-500">Reading hardware…</p>
            )}
            {error && <p role="alert" className="text-[11.5px] text-red-400">{error}</p>}
          </section>

          {/* Session telemetry */}
          <section className="py-4 space-y-2.5">
            <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-400">Session</span>
            <div className="grid grid-cols-2 gap-x-6 gap-y-2 text-[12px]">
              <div className="flex items-center justify-between">
                <span className="text-zinc-400">Provider</span>
                <span className="font-mono text-zinc-200">{provider}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-zinc-400">Thinking</span>
                <span className="font-mono capitalize text-zinc-200">{thinkingLevel}</span>
              </div>
              <div className="flex items-center justify-between col-span-2 gap-3">
                <span className="text-zinc-400 shrink-0">Active model</span>
                <span className="truncate font-mono text-zinc-200">{selectedModel || "—"}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-zinc-400">Avg speed</span>
                <span className="font-mono tabular-nums text-zinc-200">
                  {avgTps === "—" ? "—" : `${avgTps} tok/s`}
                </span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-zinc-400">Avg TTFT</span>
                <span className="font-mono tabular-nums text-zinc-200">{avgTtft}</span>
              </div>
              <div className="flex items-center justify-between col-span-2">
                <span className="text-zinc-400">Thread context</span>
                <span className="font-mono tabular-nums text-zinc-200">
                  ~{usedTokens.toLocaleString()} / {numCtx.toLocaleString()} tok
                </span>
              </div>
            </div>
          </section>

          {/* CLI subscriptions */}
          <section className="pt-4 space-y-2.5">
            <span className="text-[11px] font-medium uppercase tracking-wider text-zinc-400">
              CLI Subscriptions
            </span>
            <div className="divide-y divide-white/[0.06]">
              {cliProviders.map((cli) => (
                <div key={cli.id} className="flex items-center justify-between gap-3 py-2 text-[12px]">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span
                      className={`size-2 shrink-0 rounded-full ${cli.installed ? "bg-emerald-400" : "bg-zinc-600"}`}
                      aria-hidden="true"
                    />
                    <div className="min-w-0">
                      <div className="font-medium text-zinc-200">{cli.name}</div>
                      <div className="truncate font-mono text-[10.5px] text-zinc-500">
                        {cli.installed ? cli.path || cli.cli : cli.installCmd}
                      </div>
                    </div>
                  </div>
                  {cli.installed ? (
                    <span className="shrink-0 text-[11px] font-medium text-emerald-400">Ready</span>
                  ) : (
                    <button
                      type="button"
                      onClick={() => {
                        void navigator.clipboard.writeText(cli.installCmd);
                        setCopiedId(cli.id);
                        setTimeout(() => setCopiedId((c) => (c === cli.id ? null : c)), 1400);
                      }}
                      className="inline-flex shrink-0 items-center gap-1 rounded-md border border-white/[0.1] px-2 py-0.5 text-[11px] text-zinc-300 hover:bg-white/[0.07] hover:text-white cursor-pointer"
                    >
                      {copiedId === cli.id ? <Check size={12} className="text-emerald-400" /> : <Copy size={12} />}
                      {copiedId === cli.id ? "Copied" : "Copy install"}
                    </button>
                  )}
                </div>
              ))}
            </div>
          </section>
        </div>

        <footer className="flex items-center justify-between border-t border-white/[0.08] px-5 py-3">
          <button
            type="button"
            onClick={() => {
              onClose();
              onOpenBenchmarks();
            }}
            className="text-[12px] font-medium text-red-300 hover:text-red-200 cursor-pointer"
          >
            Open Model Benchmarks →
          </button>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg bg-white px-3.5 py-1.5 text-[12px] font-semibold text-zinc-950 hover:bg-zinc-200 cursor-pointer"
          >
            Done
          </button>
        </footer>
      </div>
    </dialog>
  );
}
