import * as React from "react";
import { cn } from "@/lib/utils";

export function GradientIconButton({
  children,
  className,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      className={cn(
        "bg-orb flex size-9 items-center justify-center rounded-full text-white shadow-[0_0_24px_-4px_rgba(239,68,68,0.65)] transition-transform duration-150 hover:scale-105 disabled:opacity-40 disabled:hover:scale-100 cursor-pointer",
        className,
      )}
      {...props}
    >
      {children}
    </button>
  );
}
