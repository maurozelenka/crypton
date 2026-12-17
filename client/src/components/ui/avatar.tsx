import { cn } from "@/lib/utils";

/**
 * The design's avatar orb — every avatar in the Figma reference is the same
 * lit periwinkle sphere (`.bg-orb`). `seed` is kept for API stability and
 * applies a slight hue shift so adjacent avatars can still be told apart.
 */
export function Avatar({
  seed = 0,
  size = "md",
  className,
}: {
  seed?: number;
  size?: "sm" | "md" | "lg";
  className?: string;
}) {
  const dims = size === "sm" ? "size-5" : size === "lg" ? "size-10" : "size-7";
  const hue = (seed % 3) * 14;

  return (
    <span
      className={cn("bg-orb inline-block shrink-0 rounded-full", dims, className)}
      style={hue ? { filter: `hue-rotate(-${hue}deg)` } : undefined}
      aria-hidden
    />
  );
}
