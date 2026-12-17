import { CheckCircleIcon, ClockIcon, ShieldCheckIcon, SparkleIcon, XIcon } from "@phosphor-icons/react";
import { AuraGl } from "@/components/ui/aura-gl";

export type ActivityEvent = {
  id: string;
  title: string;
  detail: string;
  time: string;
  status: "ok" | "running" | "error";
};

export function SessionActivityCard({
  events,
  activeModel,
  ollamaOnline,
  onClose,
}: {
  events: ActivityEvent[];
  activeModel: string;
  ollamaOnline: boolean | null;
  onClose: () => void;
}) {
  return (
    <aside className="fixed inset-y-0 right-0 z-40 flex w-[310px] shrink-0 flex-col border-l border-white/[0.07] bg-[#0d0d11]/95 p-3.5 shadow-2xl backdrop-blur-md xl:static xl:z-auto xl:bg-[#0d0d11] xl:shadow-none">
      <div className="stroke-lit relative flex flex-1 flex-col overflow-hidden rounded-xl bg-surface shadow-2xl shadow-black/50">
        {/* AuraGL ambient header band */}
        <div className="relative flex h-12 items-center justify-between overflow-hidden border-b border-white/[0.07] px-4">
          <div className="pointer-events-none absolute inset-0 opacity-30">
            <AuraGl />
          </div>
          <div className="relative flex items-center gap-2">
            <SparkleIcon className="size-4 text-red-400" weight="fill" />
            <span className="text-[13px] font-semibold text-white">Local Activity</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close activity panel"
            className="relative interactive rounded-md p-1 text-fg-muted hover:bg-white/[0.08] hover:text-white cursor-pointer"
          >
            <XIcon className="size-4" />
          </button>
        </div>

        {/* Security & Runtime summary */}
        <div className="space-y-2 border-b border-white/[0.06] bg-white/[0.015] px-4 py-3 text-xs">
          <div className="flex items-center justify-between">
            <span className="text-fg-muted">Target</span>
            <span className="font-mono text-zinc-200">127.0.0.1:11434</span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-fg-muted">Model</span>
            <span className="truncate font-mono text-red-300">{activeModel || "—"}</span>
          </div>
          <div className="flex items-center justify-between">
            <span className="text-fg-muted">Isolation</span>
            <span className="inline-flex items-center gap-1 text-emerald-400">
              <ShieldCheckIcon className="size-3.5" />
              No shell / RCE
            </span>
          </div>
        </div>

        {/* Live Timeline */}
        <div className="flex-1 overflow-y-auto px-4 py-3">
          <p className="mb-3 text-[11px] font-medium text-fg-muted">
            Session events ({events.length})
          </p>
          {events.length === 0 ? (
            <p className="text-xs text-fg-muted">
              {ollamaOnline
                ? "Send a message to inspect local requests in real time."
                : "Waiting for local Ollama connection..."}
            </p>
          ) : (
            <ol className="relative space-y-3 border-l border-white/[0.08] pl-4">
              {events.map((ev) => (
                <li key={ev.id} className="relative text-xs">
                  <span className="absolute -left-[21px] top-0.5 flex size-4 items-center justify-center rounded-full bg-[#121216]">
                    {ev.status === "ok" ? (
                      <CheckCircleIcon className="size-3.5 text-emerald-400" weight="fill" />
                    ) : ev.status === "running" ? (
                      <ClockIcon className="size-3.5 animate-pulse text-red-400" />
                    ) : (
                      <XIcon className="size-3.5 text-red-400" />
                    )}
                  </span>
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-medium text-fg">{ev.title}</span>
                    <span className="shrink-0 font-mono text-[10px] text-fg-muted tabular-nums">
                      {ev.time}
                    </span>
                  </div>
                  <p className="mt-0.5 text-[11px] text-fg-muted">{ev.detail}</p>
                </li>
              ))}
            </ol>
          )}
        </div>
      </div>
    </aside>
  );
}
