import type { ComponentPropsWithRef, CSSProperties } from "react";

type Length = number | string;

export type SkeletonProps = Omit<ComponentPropsWithRef<"span">, "children"> & {
  width?: Length;
  height?: Length;
  radius?: Length;
  line?: boolean | Length;
};

export function Skeleton({ width = "100%", height = 12, radius, line, className, style, ...rest }: SkeletonProps) {
  const bar = (
    <span
      {...(line ? {} : rest)}
      className={["ui-sklc", line ? null : className].filter(Boolean).join(" ")}
      style={{ width, height, borderRadius: radius, ...(line ? null : style) }}
      aria-hidden="true"
    />
  );
  return (
    <>
      <style href="ui-skeleton-clean" precedence="default">
        {css}
      </style>
      {line ? (
        <span
          {...rest}
          className={["ui-sklc__line", className].filter(Boolean).join(" ")}
          style={{ height: line === true ? "1lh" : line, ...style } as CSSProperties}
          aria-hidden="true"
        >
          {bar}
        </span>
      ) : (
        bar
      )}
    </>
  );
}

export type LoadingProps = Omit<ComponentPropsWithRef<"div">, "role"> & {
  label?: string;
};

export function Loading({ label = "Loading", className, children, ...rest }: LoadingProps) {
  return (
    <div {...rest} className={["ui-sklc-loading", className].filter(Boolean).join(" ")} role="status" aria-busy="true" aria-label={label}>
      <style href="ui-skeleton-clean" precedence="default">
        {css}
      </style>
      {children}
    </div>
  );
}

const css = /* css */ `
.ui-sklc {
  --ui-sklc-fill: rgba(255, 255, 255, 0.08);
  --ui-sklc-sheen: rgba(255, 255, 255, 0.07);
  --ui-sklc-speed: 1.6s;
  --ui-sklc-ease: cubic-bezier(0.22, 1, 0.36, 1);

  position: relative;
  display: block;
  flex: none;
  box-sizing: border-box;
  max-width: 100%;
  overflow: hidden;
  border-radius: 6px;
  background: var(--ui-sklc-fill);
}
.ui-sklc::after {
  content: "";
  position: absolute;
  inset: 0;
  background: linear-gradient(90deg, transparent, var(--ui-sklc-sheen), transparent);
  translate: -100% 0;
  animation: ui-sklc-sweep var(--ui-sklc-speed) var(--ui-sklc-ease) infinite;
}
@keyframes ui-sklc-sweep { 60%, 100% { translate: 100% 0; } }
.ui-sklc__line { display: flex; align-items: center; min-width: 0; max-width: 100%; }
.ui-sklc-loading { --ui-sklc-delay: 150ms; animation: ui-sklc-in 300ms ease var(--ui-sklc-delay) both; }
@keyframes ui-sklc-in { from { opacity: 0; } }
@media (prefers-reduced-motion: reduce) {
  .ui-sklc::after { display: none; }
}
`;
