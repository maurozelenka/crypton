const KEY = "dot-ring-loader";
const DOTS = 8;
const CYCLE = 1000;

export function DotRingLoader({ label = "Generando respuesta..." }: { label?: string }) {
  return (
    <div className="relative flex items-center gap-3 py-2">
      <style>{`
        .${KEY}-dot {
          animation: ${KEY}-pulse ${CYCLE}ms linear infinite;
          will-change: transform, opacity;
          box-shadow: 0 0 6px rgba(239, 68, 68, 0.45);
        }
        @keyframes ${KEY}-pulse {
          0% { opacity: 1; transform: scale(1.35); }
          88% { opacity: 0.15; transform: scale(1); animation-timing-function: var(--ease-glide); }
          96% { opacity: 0.95; transform: scale(1.44); animation-timing-function: var(--ease-snap); }
          100% { opacity: 1; transform: scale(1.35); }
        }
        @media (prefers-reduced-motion: reduce) {
          .${KEY}-dot { animation: none; opacity: 0.26; transform: none; }
          .${KEY}-head { opacity: 1; transform: scale(1.3); }
        }
      `}</style>
      <div role="status" aria-label={label} className="relative size-5 shrink-0">
        {Array.from({ length: DOTS }, (_, i) => (
          <span
            key={i}
            aria-hidden
            className="absolute inset-0 flex items-start justify-center"
            style={{ transform: `rotate(${(i * 360) / DOTS}deg)` }}
          >
            <span
              className={`${KEY}-dot ${i === 0 ? `${KEY}-head` : ""} size-[3.5px] rounded-full bg-red-400`}
              style={{ animationDelay: `${(i * CYCLE) / DOTS - CYCLE}ms` }}
            />
          </span>
        ))}
      </div>
      <span className="text-xs text-fg-muted">{label}</span>
    </div>
  );
}
