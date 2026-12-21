import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

type Side = "top" | "bottom" | "left" | "right";
type Align = "center" | "start" | "end";

const SIDE_CLASSES: Record<Side, string> = {
  top: "bottom-full mb-2",
  bottom: "top-full mt-2",
  left: "right-full top-1/2 -translate-y-1/2 mr-2",
  right: "left-full top-1/2 -translate-y-1/2 ml-2",
};

const ALIGN_CLASSES: Record<Align, string> = {
  center: "left-1/2 -translate-x-1/2",
  start: "left-0",
  end: "right-0",
};

export function Tooltip({
  label,
  shortcut,
  side = "top",
  align = "center",
  className,
  children,
}: {
  label: string;
  shortcut?: string;
  side?: Side;
  align?: Align;
  className?: string;
  children: ReactNode;
}) {
  const horiz = side === "top" || side === "bottom";
  return (
    <span className={cn("group/tip relative inline-flex shrink-0", className)}>
      {children}
      <span
        role="tooltip"
        className={cn(
          "pointer-events-none absolute z-50 flex items-center gap-1.5 whitespace-nowrap rounded-lg border border-white/[0.12] bg-[#141418] px-2.5 py-1 text-[11.5px] font-medium text-zinc-100 opacity-0 shadow-[0_10px_28px_-6px_rgba(0,0,0,0.95)] transition-opacity duration-75 group-hover/tip:opacity-100 group-focus-within/tip:opacity-100",
          SIDE_CLASSES[side],
          horiz && ALIGN_CLASSES[align],
        )}
      >
        <span>{label}</span>
        {shortcut && (
          <kbd className="rounded border border-white/[0.12] bg-white/[0.06] px-1 py-0.2 font-mono text-[10px] font-normal text-zinc-400">
            {shortcut}
          </kbd>
        )}
      </span>
    </span>
  );
}
