import { memo, useEffect, useState } from "react";
import { Download, ExternalLink, Film } from "lucide-react";

export const VideoGenCard = memo(function VideoGenCard({
  prompt,
  url,
  filename,
  status,
  progress,
  step,
  maxSteps,
  stage,
  error,
}: {
  prompt: string;
  url?: string;
  filename?: string;
  status?: "queued" | "running" | "done" | "error";
  progress?: number;
  step?: number;
  maxSteps?: number;
  stage?: string;
  error?: string;
}) {
  const busy = status === "queued" || status === "running";
  const [elapsed, setElapsed] = useState(0);

  useEffect(() => {
    if (!busy) return;
    const start = Date.now();
    setElapsed(0);
    const id = window.setInterval(() => {
      setElapsed(Math.floor((Date.now() - start) / 1000));
    }, 500);
    return () => window.clearInterval(id);
  }, [busy]);

  const handleDownload = () => {
    if (!url) return;
    const a = document.createElement("a");
    a.href = url;
    a.download = filename || `crypton-wan22-${Date.now()}.mp4`;
    a.click();
  };

  return (
    <div className="my-2 w-full max-w-[480px]">
      <div className="mb-2 flex items-center gap-2 px-0.5 text-[13px] text-zinc-200">
        <Film size={14} className={busy ? "shrink-0 animate-pulse text-[var(--accent)]" : "shrink-0 text-zinc-400"} />
        <span className="truncate font-medium">{prompt}</span>
      </div>

      <div className="group relative aspect-[16/10] w-full overflow-hidden rounded-[20px] bg-[#070709] ring-1 ring-white/[0.08]">
        {url && status === "done" ? (
          <>
            <video
              src={url}
              controls
              autoPlay
              loop
              muted
              playsInline
              className="block h-full w-full object-cover"
            />
            <div className="absolute right-3 top-3 flex items-center gap-1.5 opacity-0 transition-opacity group-hover:opacity-100">
              <button
                type="button"
                onClick={() => window.open(url, "_blank", "noopener,noreferrer")}
                title="Open video in new window"
                className="inline-flex items-center gap-1 rounded-lg border border-white/[0.15] bg-black/75 px-2.5 py-1 text-[11.5px] font-medium text-zinc-100 backdrop-blur-sm hover:bg-black/90 cursor-pointer"
              >
                <ExternalLink size={12} />
                Open
              </button>
              <button
                type="button"
                onClick={handleDownload}
                title="Download MP4"
                className="inline-flex items-center gap-1 rounded-lg border border-white/[0.15] bg-black/75 px-2.5 py-1 text-[11.5px] font-medium text-zinc-100 backdrop-blur-sm hover:bg-black/90 cursor-pointer"
              >
                <Download size={12} />
                Save
              </button>
            </div>
          </>
        ) : status === "error" || error ? (
          <div className="flex h-full w-full flex-col items-center justify-center gap-2 p-5 text-center text-[12.5px] text-red-300">
            <p className="max-w-[380px] leading-relaxed">{error || "Video generation failed."}</p>
            <span className="font-mono text-[10.5px] text-zinc-500">
              Wan 2.2 5B · ComfyUI (127.0.0.1:8188)
            </span>
          </div>
        ) : (
          <div className="flex h-full w-full flex-col items-center justify-center gap-3 bg-[radial-gradient(circle_at_50%_40%,rgba(255,77,66,0.14),transparent_65%)] p-6 text-center">
            <span className="size-8 animate-spin rounded-full border-2 border-white/10 border-t-[var(--accent)]" />
            <div className="text-[12.5px] font-medium text-zinc-200">
              {status === "running"
                ? `${stage || "Rendering with Wan 2.2 5B…"}${typeof progress === "number" && maxSteps ? ` ${progress}%` : ""} · ${elapsed}s`
                : `Queued in ComfyUI… ${elapsed}s`}
            </div>
            {status === "running" && typeof maxSteps === "number" && maxSteps > 0 && (
              <div className="w-full max-w-[260px] space-y-1">
                <div className="h-1 w-full overflow-hidden rounded-full bg-white/10">
                  <div
                    className="h-full rounded-full bg-[var(--accent)] transition-all duration-500"
                    style={{ width: `${Math.min(100, Math.max(0, progress ?? 0))}%` }}
                  />
                </div>
                <div className="font-mono text-[10.5px] text-zinc-400">
                  step {step ?? 0}/{maxSteps}
                </div>
              </div>
            )}
            <div className="font-mono text-[10.5px] text-zinc-500">
              640×384 · 49 frames · local GPU (no limits)
            </div>
          </div>
        )}
      </div>
    </div>
  );
});
