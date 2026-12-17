import { useEffect, useId, useRef, useState } from "react";
import { CaretDownIcon, CheckIcon } from "@phosphor-icons/react";
import { cn } from "@/lib/utils";

export function SelectMenu({
  items,
  selectedIndex = 0,
  align = "start",
  icon,
  className,
  triggerClassName,
  panelClassName,
  onChange,
}: {
  items: string[];
  selectedIndex?: number;
  align?: "start" | "end";
  icon?: React.ReactNode;
  className?: string;
  triggerClassName?: string;
  panelClassName?: string;
  onChange?: (index: number) => void;
}) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const id = useId();
  const safeIndex = Math.max(0, Math.min(selectedIndex, Math.max(0, items.length - 1)));

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div ref={root} className={cn("relative", className)}>
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((v) => !v)}
        className={cn(
          "interactive flex items-center gap-2 rounded-xl border border-white/[0.08] bg-white/[0.03] px-3 py-1.5 text-[13px] text-fg-secondary hover:border-red-500/35 hover:bg-white/[0.06] hover:text-fg cursor-pointer",
          triggerClassName,
        )}
      >
        {icon}
        <span className="max-w-[230px] truncate font-medium">{items[safeIndex] || "No models"}</span>
        <CaretDownIcon
          className={cn("size-3.5 shrink-0 transition-transform ease-snap", open && "rotate-180")}
          style={{ transitionDuration: "220ms" }}
        />
      </button>

      <div
        id={id}
        role="listbox"
        className={cn(
          "absolute z-40 mt-1.5 min-w-[16rem] max-w-[24rem] rounded-xl border border-white/[0.1] bg-[#141418] p-1.5 shadow-2xl shadow-black/90 transition-[opacity,transform,filter] duration-200 ease-snap",
          align === "end" ? "right-0 origin-top-right" : "left-0 origin-top-left",
          open
            ? "pointer-events-auto translate-y-0 scale-100 opacity-100 blur-0"
            : "pointer-events-none -translate-y-1 scale-95 opacity-0 blur-[3px]",
          panelClassName,
        )}
      >
        {items.map((item, i) => (
          <button
            key={item + i}
            type="button"
            role="option"
            aria-selected={i === safeIndex}
            onClick={() => {
              setOpen(false);
              onChange?.(i);
            }}
            className={cn(
              "interactive flex w-full items-center justify-between gap-3 rounded-lg px-2.5 py-2 text-left text-[13px] cursor-pointer",
              i === safeIndex
                ? "bg-red-500/15 text-white"
                : "text-fg-secondary hover:bg-white/[0.07] hover:text-fg",
            )}
          >
            <span className="truncate">{item}</span>
            {i === safeIndex && <CheckIcon className="size-3.5 shrink-0 text-red-400" />}
          </button>
        ))}
      </div>
    </div>
  );
}
