import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";

function formatCompactTokens(n: number): string {
  if (n >= 1000) return `${(n / 1000).toFixed(n >= 10000 ? 0 : 1)}K`;
  return String(n);
}

export function ContextMeter({
  usedTokens,
  limitTokens,
  messageCount,
  attachmentCount,
  onCompact,
}: {
  usedTokens: number;
  limitTokens: number;
  messageCount: number;
  attachmentCount: number;
  onCompact?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [open]);

  const safeLimit = Math.max(1024, limitTokens || 8192);
  const ratio = Math.max(0, Math.min(1, usedTokens / safeLimit));
  const pct = Math.round(ratio * 100);
  const radius = 6.9;
  const circ = 2 * Math.PI * radius;
  const dashOffset = circ * (1 - ratio);

  const strokeColor =
    ratio >= 0.85 ? "#f87171" : ratio >= 0.65 ? "#fbbf24" : "#a1a1aa";
  const barColor =
    ratio >= 0.85 ? "bg-red-400" : ratio >= 0.65 ? "bg-amber-400" : "bg-zinc-300";

  return (
    <div ref={rootRef} className="relative flex shrink-0 items-center">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-label={`Context usage ${pct}%`}
        title={`Context: ~${formatCompactTokens(usedTokens)} / ${formatCompactTokens(safeLimit)} (${pct}%)`}
        className="interactive flex size-7 items-center justify-center rounded-md text-fg-muted hover:text-white cursor-pointer"
      >
        <svg width={18} height={18} viewBox="0 0 18 18" className="-rotate-90" aria-hidden="true">
          <circle
            cx={9}
            cy={9}
            r={radius}
            fill="none"
            stroke="rgba(255,255,255,0.12)"
            strokeWidth={2.2}
          />
          <circle
            cx={9}
            cy={9}
            r={radius}
            fill="none"
            stroke={strokeColor}
            strokeWidth={2.2}
            strokeLinecap="round"
            strokeDasharray={circ}
            strokeDashoffset={dashOffset}
          />
        </svg>
      </button>

      {open && (
        <div className="absolute bottom-full right-0 z-50 mb-2 w-56 rounded-xl border border-white/[0.1] bg-[#121216] p-3 text-[11.5px] shadow-[0_20px_50px_-10px_rgba(0,0,0,0.95)]">
          <div className="flex items-center justify-between font-medium text-zinc-100">
            <span>Context usage</span>
            <span className="font-mono tabular-nums text-zinc-300">{pct}%</span>
          </div>
          <div className="mt-2 h-[2px] w-full overflow-hidden rounded-full bg-white/[0.1]">
            <div
              className={cn("h-full transition-all duration-200", barColor)}
              style={{ width: `${Math.max(ratio > 0 ? 3 : 0, pct)}%` }}
            />
          </div>
          <div className="mt-3 space-y-1.5 text-zinc-400">
            <div className="flex items-center justify-between">
              <span>Estimated tokens</span>
              <span className="font-mono tabular-nums text-zinc-200">~{formatCompactTokens(usedTokens)}</span>
            </div>
            <div className="flex items-center justify-between">
              <span>Window limit</span>
              <span className="font-mono tabular-nums text-zinc-200">{formatCompactTokens(safeLimit)}</span>
            </div>
            <div className="flex items-center justify-between">
              <span>Messages</span>
              <span className="font-mono tabular-nums text-zinc-200">{messageCount}</span>
            </div>
            <div className="flex items-center justify-between">
              <span>Attachments</span>
              <span className="font-mono tabular-nums text-zinc-200">{attachmentCount}</span>
            </div>
          </div>
          {messageCount >= 4 && onCompact && (
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                onCompact();
              }}
              className={cn(
                "mt-3 w-full border-t border-white/[0.08] pt-2 text-left text-[11.5px] font-medium cursor-pointer",
                ratio >= 0.65 ? "text-red-300 hover:text-red-200" : "text-zinc-300 hover:text-white",
              )}
            >
              Compact context →
            </button>
          )}
        </div>
      )}
    </div>
  );
}
