import * as React from "react";
import { CaretRightIcon } from "@phosphor-icons/react";
import { cn } from "@/lib/utils";

type TraceStatus = "running" | "error" | "pending" | undefined;

const TraceLineContext = React.createContext<{ status?: TraceStatus }>({});
const TraceCollapsibleContext = React.createContext<{
  open: boolean;
  toggle: () => void;
}>({ open: false, toggle: () => {} });

export function Trace({
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      data-slot="trace"
      className={cn("flex w-full flex-col gap-1 text-xs", className)}
      {...props}
    >
      {children}
    </div>
  );
}

export function TraceLine({
  status,
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLSpanElement> & { status?: TraceStatus }) {
  return (
    <TraceLineContext.Provider value={{ status }}>
      <span
        data-slot="trace-line"
        data-status={status}
        className={cn(
          "inline-flex w-full items-center gap-2 py-1 text-left leading-5 transition-colors",
          status === "error"
            ? "text-negative"
            : status === "pending"
              ? "text-fg-muted/60"
              : "text-fg-secondary",
          className,
        )}
        {...props}
      >
        {children}
      </span>
    </TraceLineContext.Provider>
  );
}

export function TraceIcon({
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLSpanElement>) {
  return (
    <span
      data-slot="trace-icon"
      aria-hidden="true"
      className={cn(
        "inline-flex size-3.5 shrink-0 items-center justify-center text-red-400/80 [&_svg]:size-3.5",
        className,
      )}
      {...props}
    >
      {children}
    </span>
  );
}

export function TraceTitle({
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLSpanElement>) {
  const { status } = React.useContext(TraceLineContext);
  return (
    <span
      data-slot="trace-title"
      className={cn(
        "truncate font-medium",
        status === "running" && "animate-pulse text-fg",
        className,
      )}
      {...props}
    >
      {children}
    </span>
  );
}

export function TraceDescription({
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLSpanElement>) {
  return (
    <span
      data-slot="trace-description"
      className={cn("shrink-0 text-[11px] text-fg-muted tabular-nums", className)}
      {...props}
    >
      {children}
    </span>
  );
}

export function TraceCollapsible({
  open: controlledOpen,
  defaultOpen = false,
  onOpenChange,
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLDivElement> & {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const [uncontrolledOpen, setUncontrolledOpen] = React.useState(defaultOpen);
  const open = controlledOpen ?? uncontrolledOpen;

  const toggle = () => {
    const next = !open;
    if (controlledOpen === undefined) setUncontrolledOpen(next);
    onOpenChange?.(next);
  };

  return (
    <TraceCollapsibleContext.Provider value={{ open, toggle }}>
      <div
        data-slot="trace-collapsible"
        data-state={open ? "open" : "closed"}
        className={cn("flex flex-col", className)}
        {...props}
      >
        {children}
      </div>
    </TraceCollapsibleContext.Provider>
  );
}

export function TraceCollapsibleTrigger({
  className,
  children,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement>) {
  const { open, toggle } = React.useContext(TraceCollapsibleContext);
  return (
    <button
      type="button"
      data-slot="trace-collapsible-trigger"
      aria-expanded={open}
      onClick={toggle}
      className={cn(
        "group flex w-full items-center gap-1.5 rounded-md text-left hover:text-fg focus-visible:outline-none cursor-pointer",
        className,
      )}
      {...props}
    >
      <div className="min-w-0 flex-1">{children}</div>
      <CaretRightIcon
        className={cn(
          "size-3 shrink-0 text-fg-muted transition-transform duration-150 group-hover:text-fg",
          open && "rotate-90",
        )}
      />
    </button>
  );
}

export function TraceCollapsibleContent({
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) {
  const { open } = React.useContext(TraceCollapsibleContext);
  if (!open) return null;
  return (
    <div
      data-slot="trace-collapsible-content"
      className={cn(
        "ml-1.5 mt-1 border-l border-red-500/25 pl-3.5 pb-1.5 text-xs leading-relaxed text-fg-muted whitespace-pre-wrap",
        className,
      )}
      {...props}
    >
      {children}
    </div>
  );
}
