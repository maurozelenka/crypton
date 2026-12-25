import type { ReactNode } from "react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { cn } from "@/lib/utils";

/**
 * Motion Primitives & Prompt Kit inspired lightweight UI primitives.
 * Uses `motion/react` with reduced-motion respect and zero boxy card borders.
 */

export function TextShimmer({
  children,
  className,
  duration = 1.8,
}: {
  children: ReactNode;
  className?: string;
  duration?: number;
}) {
  const reduce = useReducedMotion();
  if (reduce) {
    return <span className={className}>{children}</span>;
  }
  return (
    <motion.span
      className={cn("inline-block bg-clip-text text-transparent", className)}
      style={{
        backgroundImage:
          "linear-gradient(100deg, rgba(228,228,231,0.52) 28%, rgba(255,255,255,0.98) 50%, rgba(228,228,231,0.52) 72%)",
        backgroundSize: "240% 100%",
      }}
      initial={{ backgroundPosition: "120% 0%" }}
      animate={{ backgroundPosition: "-120% 0%" }}
      transition={{ duration, ease: "linear", repeat: Infinity }}
    >
      {children}
    </motion.span>
  );
}

export function SpringHighlight({
  layoutId,
  className,
}: {
  layoutId: string;
  className?: string;
}) {
  const reduce = useReducedMotion();
  return (
    <motion.span
      layoutId={layoutId}
      aria-hidden="true"
      className={cn("pointer-events-none", className)}
      transition={
        reduce
          ? { duration: 0 }
          : { type: "spring", stiffness: 440, damping: 34, mass: 0.8 }
      }
    />
  );
}

export function SmoothDisclosure({
  open,
  children,
  className,
}: {
  open: boolean;
  children: ReactNode;
  className?: string;
}) {
  const reduce = useReducedMotion();
  return (
    <AnimatePresence initial={false}>
      {open && (
        <motion.div
          key="disclosure-body"
          initial={reduce ? false : { opacity: 0, height: 0 }}
          animate={{ opacity: 1, height: "auto" }}
          exit={reduce ? undefined : { opacity: 0, height: 0 }}
          transition={{ duration: reduce ? 0 : 0.2, ease: [0.23, 1, 0.32, 1] }}
          className={cn("overflow-hidden", className)}
        >
          {children}
        </motion.div>
      )}
    </AnimatePresence>
  );
}
