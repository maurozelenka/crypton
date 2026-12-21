import { cn } from "@/lib/utils";

export function GlassSwitch({
  checked,
  onChange,
  label,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      onClick={() => onChange(!checked)}
      className="flex w-full items-center justify-between gap-2 text-[12px] text-zinc-200 hover:text-white cursor-pointer"
    >
      <span>{label}</span>
      <span
        className={cn(
          "relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border p-0.5 transition-all duration-200",
          checked
            ? "border-red-500/60 bg-gradient-to-r from-red-700/85 to-red-500/90 shadow-[0_0_14px_-2px_rgba(239,68,68,0.85)]"
            : "border-white/[0.14] bg-white/[0.08]",
        )}
      >
        <span
          className={cn(
            "size-3.5 rounded-full border border-white/50 bg-gradient-to-b from-white to-zinc-200 shadow-[0_2px_6px_rgba(0,0,0,0.5)] transition-transform duration-200",
            checked ? "translate-x-4 scale-105" : "translate-x-0",
          )}
        />
      </span>
    </button>
  );
}

export function GlassSlider({
  value,
  min,
  max,
  step = 0.05,
  onChange,
}: {
  value: number;
  min: number;
  max: number;
  step?: number;
  onChange: (val: number) => void;
}) {
  const pct = Math.max(0, Math.min(100, ((value - min) / (max - min)) * 100));
  return (
    <div className="relative flex h-7 w-full items-center">
      <div className="relative h-2 w-full overflow-hidden rounded-full border border-white/[0.1] bg-black/70">
        <div
          className="glass-track h-full rounded-full bg-gradient-to-r from-red-800 to-red-500 shadow-[0_0_14px_rgba(239,68,68,0.8)]"
          style={{ width: `${pct}%` }}
        />
      </div>
      <div
        className="pointer-events-none absolute top-1/2 size-5 -translate-x-1/2 -translate-y-1/2 rounded-full border border-white/45 bg-gradient-to-b from-white/35 to-white/10 shadow-[inset_0_1px_1px_rgba(255,255,255,0.7),0_4px_12px_rgba(0,0,0,0.8)] backdrop-blur-md"
        style={{ left: `${pct}%` }}
      />
      <input
        type="range" aria-label="Temperature"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(e) => onChange(parseFloat(e.target.value))}
        className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
      />
    </div>
  );
}

export function GlassTabs<T extends string | number>({
  options,
  value,
  onChange,
  className,
}: {
  options: { value: T; label: string }[];
  value: T;
  onChange: (val: T) => void;
  className?: string;
}) {
  const activeIdx = Math.max(
    0,
    options.findIndex((o) => o.value === value),
  );
  const count = Math.max(1, options.length);
  return (
    <div
      className={cn(
        "relative grid rounded-xl border border-white/[0.1] bg-black/60 p-1 backdrop-blur-md",
        className,
      )}
      style={{ gridTemplateColumns: `repeat(${count}, minmax(0, 1fr))` }}
    >
      {/* Sliding glass lens indicator */}
      <div
        className="glass-lens pointer-events-none absolute inset-y-1 rounded-lg border border-red-400/40 bg-gradient-to-b from-red-500/35 to-red-700/25 shadow-[inset_0_1px_1px_rgba(255,255,255,0.28),0_0_16px_-4px_rgba(239,68,68,0.75)] transition-all duration-200"
        style={{
          width: `calc(${100 / count}% - 4px)`,
          left: `calc(${(activeIdx * 100) / count}% + 2px)`,
        }}
      />
      {options.map((opt) => {
        const isActive = opt.value === value;
        return (
          <button
            key={String(opt.value)}
            type="button"
            aria-pressed={isActive} onClick={() => onChange(opt.value)}
            className={cn(
              "relative z-10 rounded-lg py-1.5 text-center text-[11.5px] font-medium transition-colors cursor-pointer",
              isActive ? "text-white" : "text-zinc-400 hover:text-zinc-200",
            )}
          >
            {opt.label}
          </button>
        );
      })}
    </div>
  );
}
