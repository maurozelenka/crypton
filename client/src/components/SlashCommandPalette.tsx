import { useEffect, useRef } from "react";
import { motion, useReducedMotion } from "motion/react";
import { Target, X, type LucideIcon } from "lucide-react";
import type { ActiveGoalItem } from "@/components/WorkspaceActivityDock";
import { SpringHighlight } from "@/components/ui/MotionPrimitives";
import { cn } from "@/lib/utils";

export type SlashCommandItem = {
  cmd: string;
  desc: string;
  group: "Autonomous & Modes" | "Session & Engine" | "Prompts" | "Saved";
  badge?: string;
  argHint?: string;
  keywords?: string;
  prompt?: string;
  insertText?: string;
  icon: LucideIcon;
  accent?: string;
};

type PaletteProps = {
  items: SlashCommandItem[];
  activeIndex: number;
  query: string;
  activeGoal?: ActiveGoalItem | null;
  onHover: (idx: number) => void;
  onSelect: (item: SlashCommandItem) => void;
};

export function SlashCommandPalette({
  items,
  activeIndex,
  query,
  activeGoal,
  onHover,
  onSelect,
}: PaletteProps) {
  const rowRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const reduce = useReducedMotion();

  useEffect(() => {
    const el = rowRefs.current[activeIndex];
    if (el) el.scrollIntoView({ block: "nearest" });
  }, [activeIndex, items.length]);

  if (items.length === 0) return null;

  const grouped: { group: string; entries: { item: SlashCommandItem; flatIdx: number }[] }[] = [];
  items.forEach((item, flatIdx) => {
    let bucket = grouped.find((g) => g.group === item.group);
    if (!bucket) {
      bucket = { group: item.group, entries: [] };
      grouped.push(bucket);
    }
    bucket.entries.push({ item, flatIdx });
  });

  const cleanQ = query.replace(/^\/+/, "").trim();

  return (
    <motion.div
      role="listbox"
      aria-label="Slash shortcuts"
      initial={reduce ? false : { opacity: 0, y: 6, scale: 0.985 }}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      transition={reduce ? { duration: 0 } : { type: "spring", stiffness: 520, damping: 36, mass: 0.7 }}
      className="absolute bottom-full left-0 z-50 mb-2 w-[480px] max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-white/[0.1] bg-[#0b0b0f]/97 backdrop-blur-xl shadow-[0_24px_64px_-16px_rgba(0,0,0,0.96)]"
    >
      <div className="flex items-center justify-between border-b border-white/[0.06] px-3 py-1.5 text-[10.5px]">
        <div className="flex items-center gap-2 text-zinc-400">
          <span className="font-medium uppercase tracking-wider text-zinc-500">Shortcuts</span>
          {cleanQ && (
            <span className="rounded bg-white/[0.06] px-1.5 py-0.5 font-mono text-[10px] text-zinc-200">
              /{cleanQ}
            </span>
          )}
        </div>
        <span className="font-mono text-[10px] text-zinc-500">{items.length}</span>
      </div>

      <div className="max-h-[340px] overflow-y-auto py-1">
        {grouped.map((g, gi) => (
          <div key={g.group} className={gi > 0 ? "mt-1 border-t border-white/[0.05] pt-1" : ""}>
            <div className="px-3 py-1 text-[9.5px] font-medium uppercase tracking-wider text-zinc-500">
              {g.group}
            </div>
            {g.entries.map(({ item, flatIdx }) => {
              const Icon = item.icon;
              const isActive = flatIdx === activeIndex;
              return (
                <button
                  key={`${item.group}:${item.cmd}`}
                  ref={(el) => {
                    rowRefs.current[flatIdx] = el;
                  }}
                  type="button"
                  role="option"
                  aria-selected={isActive}
                  onMouseEnter={() => onHover(flatIdx)}
                  onMouseDown={(e) => {
                    e.preventDefault();
                    onSelect(item);
                  }}
                  className={cn(
                    "relative flex w-full items-center gap-2.5 px-3 py-1.5 text-left transition-colors cursor-pointer",
                    isActive
                      ? "text-white"
                      : "text-zinc-300 hover:bg-white/[0.035]",
                  )}
                >
                  {isActive && (
                    <SpringHighlight
                      layoutId="slash-palette-active"
                      className="absolute inset-0 bg-white/[0.065]"
                    />
                  )}
                  {isActive && (
                    <span
                      aria-hidden="true"
                      className="absolute inset-y-1 left-0 z-10 w-[2px] rounded-full bg-[var(--accent,#ef4444)]"
                    />
                  )}
                  <span
                    className={cn(
                      "relative z-10 flex size-6 shrink-0 items-center justify-center rounded-md border border-white/[0.06] bg-white/[0.04]",
                      item.accent || (isActive ? "text-white" : "text-zinc-400"),
                    )}
                  >
                    <Icon size={13} strokeWidth={1.75} />
                  </span>
                  <div className="relative z-10 min-w-0 flex-1">
                    <div className="flex items-baseline gap-1.5">
                      <span className="font-mono text-[12px] font-medium text-zinc-100">
                        {item.cmd}
                      </span>
                      {item.argHint && (
                        <span className="truncate font-mono text-[10.5px] text-zinc-500">
                          {item.argHint}
                        </span>
                      )}
                    </div>
                    <div className="truncate text-[11px] text-zinc-400">{item.desc}</div>
                  </div>
                  {item.badge && (
                    <span className="relative z-10 shrink-0 rounded border border-white/[0.06] bg-white/[0.05] px-1.5 py-0.5 font-mono text-[9.5px] text-zinc-400">
                      {item.badge}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        ))}
      </div>

      <div className="flex items-center justify-between gap-2 border-t border-white/[0.06] bg-black/30 px-3 py-1.5 text-[10px] text-zinc-500">
        <span className="font-mono">↑↓ navigate · ↵ select · Tab complete · Esc close</span>
        {activeGoal?.status === "active" && (
          <span className="inline-flex items-center gap-1 truncate font-mono text-sky-300/90">
            <span className="size-1.5 rounded-full bg-sky-400" />
            Goal active
          </span>
        )}
      </div>
    </motion.div>
  );
}

type GoalSheetProps = {
  title: string;
  criteria: string;
  verifyCommand: string;
  maxLoops: number;
  activeGoal?: ActiveGoalItem | null;
  onChangeTitle: (v: string) => void;
  onChangeCriteria: (v: string) => void;
  onChangeVerify: (v: string) => void;
  onChangeMaxLoops: (v: number) => void;
  onStart: () => void;
  onArmOnly: () => void;
  onTogglePause?: () => void;
  onClear?: () => void;
  onClose: () => void;
};

export function GoalComposerSheet({
  title,
  criteria,
  verifyCommand,
  maxLoops,
  activeGoal,
  onChangeTitle,
  onChangeCriteria,
  onChangeVerify,
  onChangeMaxLoops,
  onStart,
  onArmOnly,
  onTogglePause,
  onClear,
  onClose,
}: GoalSheetProps) {
  const inputRef = useRef<HTMLInputElement>(null);
  const reduce = useReducedMotion();

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  return (
    <motion.div
      role="dialog"
      aria-label="Autonomous Goal & Judge"
      initial={reduce ? false : { opacity: 0, y: 6, scale: 0.985 }}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      transition={reduce ? { duration: 0 } : { type: "spring", stiffness: 520, damping: 36, mass: 0.7 }}
      className="absolute bottom-full left-0 right-0 z-50 mb-2 rounded-xl border border-white/[0.1] bg-[#0c0c11]/98 p-3 text-[12px] backdrop-blur-xl shadow-[0_24px_64px_-16px_rgba(0,0,0,0.96)]"
    >
      <div className="mb-2.5 flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <Target size={14} className="shrink-0 text-sky-300" />
          <span className="truncate font-medium text-zinc-100">Autonomous Goal &amp; Judge</span>
          {activeGoal && (
            <span
              className={cn(
                "rounded px-1.5 py-0.5 font-mono text-[9.5px] uppercase",
                activeGoal.status === "achieved"
                  ? "bg-emerald-500/15 text-emerald-300"
                  : activeGoal.status === "paused"
                    ? "bg-amber-500/15 text-amber-300"
                    : "bg-sky-500/15 text-sky-300",
              )}
            >
              {activeGoal.status}
            </span>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-2 text-[10.5px]">
          {activeGoal && activeGoal.status !== "achieved" && onTogglePause && (
            <button
              type="button"
              onClick={onTogglePause}
              className="text-zinc-400 hover:text-white cursor-pointer"
            >
              {activeGoal.status === "paused" ? "Resume" : "Pause"}
            </button>
          )}
          {activeGoal && onClear && (
            <button
              type="button"
              onClick={onClear}
              className="text-zinc-400 hover:text-red-300 cursor-pointer"
            >
              Clear
            </button>
          )}
          <button
            type="button"
            onClick={onClose}
            aria-label="Close goal editor"
            className="rounded p-0.5 text-zinc-500 hover:bg-white/[0.08] hover:text-white cursor-pointer"
          >
            <X size={13} />
          </button>
        </div>
      </div>

      <input
        ref={inputRef}
        value={title}
        onChange={(e) => onChangeTitle(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && title.trim()) {
            e.preventDefault();
            onStart();
          } else if (e.key === "Escape") {
            e.preventDefault();
            onClose();
          }
        }}
        placeholder="Objective (e.g. Fix failing tests and keep build green)"
        className="mb-2 w-full rounded-lg border border-white/[0.09] bg-black/45 px-2.5 py-1.5 text-[12px] text-zinc-100 outline-none placeholder:text-zinc-500 focus:border-white/25"
      />

      <textarea
        rows={2}
        value={criteria}
        onChange={(e) => onChangeCriteria(e.target.value)}
        placeholder="Optional acceptance criteria (one per line)"
        className="mb-2 w-full resize-none rounded-lg border border-white/[0.09] bg-black/45 px-2.5 py-1.5 text-[11.5px] text-zinc-100 outline-none placeholder:text-zinc-500 focus:border-white/25"
      />

      <div className="mb-2.5 flex flex-wrap items-center gap-2">
        <input
          value={verifyCommand}
          onChange={(e) => onChangeVerify(e.target.value)}
          placeholder="Optional verify command (e.g. go test ./...)"
          className="min-w-[180px] flex-1 rounded-lg border border-white/[0.09] bg-black/45 px-2.5 py-1.5 font-mono text-[11px] text-zinc-100 outline-none placeholder:text-zinc-500 focus:border-white/25"
        />
        <label className="flex shrink-0 items-center gap-1.5 text-[11px] text-zinc-400">
          <span>Max loops</span>
          <select
            value={maxLoops}
            onChange={(e) => onChangeMaxLoops(Number(e.target.value) || 4)}
            className="rounded-md border border-white/[0.09] bg-black/60 px-1.5 py-1 font-mono text-[11px] text-zinc-200 outline-none"
          >
            {[2, 4, 6, 8].map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </label>
      </div>

      <div className="flex items-center justify-between gap-2">
        <span className="font-mono text-[10px] text-zinc-500">Tip: /goal &lt;objective&gt; starts directly</span>
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={onClose}
            className="rounded-md px-2.5 py-1 text-[11px] text-zinc-400 hover:bg-white/[0.06] hover:text-white cursor-pointer"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={!title.trim()}
            onClick={onArmOnly}
            className="rounded-md border border-white/[0.1] bg-white/[0.04] px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-white/[0.1] disabled:opacity-40 cursor-pointer"
          >
            Arm only
          </button>
          <button
            type="button"
            disabled={!title.trim()}
            onClick={onStart}
            className="rounded-md bg-white/[0.14] px-2.5 py-1 text-[11px] font-medium text-white hover:bg-white/[0.22] disabled:opacity-40 cursor-pointer"
          >
            Start Goal
          </button>
        </div>
      </div>
    </motion.div>
  );
}
