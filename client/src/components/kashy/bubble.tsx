import * as React from "react";
import { cn } from "@/lib/utils";

type BubbleVariant =
  | "default"
  | "secondary"
  | "muted"
  | "tinted"
  | "outline"
  | "ghost"
  | "destructive";

type BubbleAlign = "start" | "end";

const BubbleContext = React.createContext<{
  variant: BubbleVariant;
  align: BubbleAlign;
}>({
  variant: "default",
  align: "start",
});

const VARIANT_CLASSES: Record<BubbleVariant, string> = {
  default:
    "bg-gradient-to-br from-[#dc2626] via-[#b91c1c] to-[#7f1d1d] text-white border border-red-400/35 shadow-[0_0_26px_-6px_rgba(239,68,68,0.6)]",
  secondary:
    "bg-[#1e1215] text-[#f4f4f5] border border-red-500/25",
  muted:
    "bg-[#140e10]/75 backdrop-blur-md text-[#f4f4f5] border border-red-500/18 shadow-[0_6px_24px_-12px_rgba(239,68,68,0.28)]",
  tinted:
    "bg-red-600/15 text-red-100 border border-red-500/30",
  outline:
    "bg-transparent text-fg border border-red-500/35",
  ghost:
    "bg-transparent text-fg px-0 py-0 max-w-full rounded-none",
  destructive:
    "bg-red-950/80 text-red-200 border border-red-500/50 shadow-[0_0_20px_-6px_rgba(239,68,68,0.5)]",
};

export interface BubbleProps extends React.HTMLAttributes<HTMLDivElement> {
  variant?: BubbleVariant;
  align?: BubbleAlign;
}

export function Bubble({
  variant = "default",
  align = "start",
  className,
  children,
  ...props
}: BubbleProps) {
  return (
    <BubbleContext.Provider value={{ variant, align }}>
      <div
        data-slot="bubble"
        data-variant={variant}
        data-align={align}
        className={cn(
          "relative flex w-full flex-col",
          align === "end" ? "items-end" : "items-start",
          className,
        )}
        {...props}
      >
        {children}
      </div>
    </BubbleContext.Provider>
  );
}

export interface BubbleContentProps extends React.HTMLAttributes<HTMLDivElement> {
  render?: React.ReactElement;
}

export function BubbleContent({
  render,
  className,
  children,
  ...props
}: BubbleContentProps) {
  const { variant } = React.useContext(BubbleContext);

  const classes = cn(
    "relative text-[13.5px] leading-relaxed transition-colors",
    variant === "ghost"
      ? "w-full"
      : "w-fit max-w-[82%] rounded-[22px] px-4 py-2.5",
    VARIANT_CLASSES[variant],
    render &&
      "cursor-pointer hover:bg-red-500/15 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-red-500/40 text-left",
    className,
  );

  if (render) {
    return React.cloneElement(
      render as React.ReactElement<{ className?: string; children?: React.ReactNode }>,
      {
        ...props,
        className: cn(classes, (render.props as { className?: string })?.className),
        children,
      },
    );
  }

  return (
    <div data-slot="bubble-content" className={classes} {...props}>
      {children}
    </div>
  );
}

export function BubbleGroup({
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      data-slot="bubble-group"
      className={cn("flex w-full flex-col gap-1.5", className)}
      {...props}
    >
      {children}
    </div>
  );
}

export interface BubbleReactionsProps extends React.HTMLAttributes<HTMLDivElement> {
  side?: "top" | "bottom";
  align?: "start" | "end";
}

export function BubbleReactions({
  side = "bottom",
  align = "end",
  className,
  children,
  ...props
}: BubbleReactionsProps) {
  return (
    <div
      data-slot="bubble-reactions"
      className={cn(
        "inline-flex items-center gap-1 rounded-full border border-red-500/25 bg-[#120b0d] px-2 py-0.5 text-xs shadow-lg",
        side === "top" ? "-mb-2.5 z-10" : "-mt-2.5 z-10",
        align === "end" ? "self-end mr-2" : "self-start ml-2",
        className,
      )}
      {...props}
    >
      {children}
    </div>
  );
}
