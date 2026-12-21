import { useRef, useState } from "react";
import { CaretRightIcon, CheckIcon } from "@phosphor-icons/react";
import { cn } from "@/lib/utils";

export function SlideToConfirm({
  label = "Slide to approve",
  onConfirm,
  className,
}: {
  label?: string;
  onConfirm: () => void;
  className?: string;
}) {
  const trackRef = useRef<HTMLDivElement>(null);
  const [progress, setProgress] = useState(0);
  const [dragging, setDragging] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [armed, setArmed] = useState(false);

  const updateFromClientX = (clientX: number) => {
    const track = trackRef.current;
    if (!track) return 0;
    const rect = track.getBoundingClientRect();
    const thumbW = 36;
    const maxTravel = Math.max(1, rect.width - thumbW - 8);
    const raw = (clientX - rect.left - thumbW / 2 - 4) / maxTravel;
    const clamped = Math.max(0, Math.min(1, raw));
    setProgress(clamped);
    return clamped;
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (confirmed || !e.isPrimary || e.button !== 0) return;
    // A click at the end of the track must never authorize an action.
    if (e.clientX - e.currentTarget.getBoundingClientRect().left > 40) return;
    setArmed(false);
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging(true);
    updateFromClientX(e.clientX);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!dragging || confirmed) return;
    updateFromClientX(e.clientX);
  };

  const handlePointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!dragging || confirmed) return;
    setDragging(false);
    const finalP = updateFromClientX(e.clientX);
    if (finalP >= 0.82) {
      setProgress(1);
      setConfirmed(true);
      onConfirm();
    } else {
      setProgress(0);
    }
  };

  return (
    <div
      ref={trackRef}
      role="button"
      tabIndex={confirmed ? -1 : 0}
      aria-label={armed ? "Press Enter again to approve" : label}
      onBlur={() => setArmed(false)}
      onKeyDown={(e) => {
        if (e.key === "Escape") setArmed(false);
        if (e.key !== "Enter" || e.repeat || confirmed || dragging) return;
        e.preventDefault();
        if (!armed) return setArmed(true);
        setConfirmed(true);
        onConfirm();
      }}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={handlePointerUp}
      onPointerCancel={() => {
        if (!confirmed) {
          setDragging(false);
          setProgress(0);
        }
      }}
      className={cn(
        "relative flex h-9 select-none items-center overflow-hidden rounded-full border border-white/[0.14] bg-black/75 p-1 backdrop-blur-md touch-none cursor-grab active:cursor-grabbing",
        confirmed && "border-emerald-500/50 bg-emerald-950/30 cursor-default",
        className,
      )}
    >
      {/* Glowing crimson fill trail */}
      <div
        className={cn(
          "pointer-events-none absolute inset-y-0 left-0 rounded-full",
          !dragging && "transition-all duration-200",
          confirmed
            ? "bg-gradient-to-r from-emerald-700/60 to-emerald-500/70"
            : "bg-gradient-to-r from-red-800/70 via-red-600/80 to-red-500/90 shadow-[0_0_20px_-2px_rgba(239,68,68,0.8)]",
        )}
        style={{ width: `calc(${Math.round(progress * 100)}% + ${progress > 0.02 ? 28 : 0}px)` }}
      />

      {/* Centered glass label */}
      <span
        className="pointer-events-none relative z-10 w-full text-center font-sans text-[11.5px] font-medium tracking-wide text-zinc-200"
        style={{ opacity: confirmed ? 1 : Math.max(0.25, 1 - progress * 1.1) }}
      >
        {confirmed ? "Approved" : armed ? "Enter again to approve" : label}
      </span>

      {/* Liquid glass draggable thumb */}
      <div
        className={cn(
          "pointer-events-none absolute left-1 top-1 z-20 flex size-7 items-center justify-center rounded-full border border-white/35 bg-gradient-to-b from-white/30 to-white/10 text-white shadow-[inset_0_1px_1px_rgba(255,255,255,0.6),0_4px_14px_rgba(0,0,0,0.65)] backdrop-blur-md",
          dragging ? "scale-110" : "transition-all duration-200",
        )}
        style={{
          left: `calc(4px + ${progress} * (100% - 36px))`,
        }}
      >
        {confirmed ? (
          <CheckIcon className="size-3.5 text-emerald-300" weight="bold" />
        ) : (
          <CaretRightIcon className="size-3.5" weight="bold" />
        )}
      </div>
    </div>
  );
}
