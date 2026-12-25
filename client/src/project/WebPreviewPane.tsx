import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  ExternalLink,
  Globe,
  Monitor,
  PenTool,
  Plus,
  RotateCw,
  ShieldCheck,
  Smartphone,
  Tablet,
  Trash2,
  Video,
  X,
} from "lucide-react";

export interface WebPreviewTarget {
  url: string;
  title?: string;
  nonce: number;
}

interface BrowserTab {
  id: string;
  title: string;
  history: string[];
  index: number;
  reloadSeq: number;
}

export function normalizeBrowserUrl(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  if (/^(javascript|data|vbscript|file):/i.test(trimmed)) return null;
  let candidate = trimmed;
  if (!/^https?:\/\//i.test(candidate)) {
    if (/^(localhost|127\.0\.0\.1|\[::1\])(?::\d+)?(\/|$)/i.test(candidate)) {
      candidate = "http://" + candidate;
    } else {
      candidate = "https://" + candidate;
    }
  }
  try {
    const parsed = new URL(candidate);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
    return parsed.toString();
  } catch {
    return null;
  }
}

function labelForUrl(url: string, explicitTitle?: string): string {
  if (explicitTitle?.trim()) return explicitTitle.trim();
  try {
    const u = new URL(url);
    return u.host + (u.pathname && u.pathname !== "/" ? u.pathname.slice(0, 18) : "");
  } catch {
    return url.slice(0, 28) || "New Tab";
  }
}

const QUICK_PRESETS = [
  { label: "localhost:5173", url: "http://127.0.0.1:5173" },
  { label: "localhost:3000", url: "http://127.0.0.1:3000" },
  { label: "localhost:8080", url: "http://127.0.0.1:8080" },
  { label: "ComfyUI :8188", url: "http://127.0.0.1:8188" },
  { label: "OWASP Top 10", url: "https://owasp.org/www-project-top-ten/" },
  { label: "MITRE ATT&CK", url: "https://attack.mitre.org/" },
];

export default function WebPreviewPane({
  incoming,
  standalone = false,
  onClose,
}: {
  incoming?: WebPreviewTarget | null;
  standalone?: boolean;
  onClose?: () => void;
}) {
  const [tabs, setTabs] = useState<BrowserTab[]>(() => [
    { id: "tab-1", title: "Preview", history: [], index: -1, reloadSeq: 0 },
  ]);
  const [activeId, setActiveId] = useState("tab-1");
  const activeTab = tabs.find((t) => t.id === activeId) ?? tabs[0];
  const currentUrl = activeTab && activeTab.index >= 0 ? activeTab.history[activeTab.index] : "";
  const [address, setAddress] = useState(currentUrl);
  const [urlError, setUrlError] = useState("");
  const [viewport, setViewport] = useState<"full" | "desktop" | "tablet" | "mobile">("full");
  const [annotating, setAnnotating] = useState(false);
  const [recording, setRecording] = useState(false);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const drawingRef = useRef(false);
  const recorderRef = useRef<MediaRecorder | null>(null);
  const lastNonceRef = useRef(0);

  const clearAnnotations = () => {
    const cv = canvasRef.current;
    if (!cv) return;
    const ctx = cv.getContext("2d");
    ctx?.clearRect(0, 0, cv.width, cv.height);
  };

  const toggleRecording = async () => {
    if (recording && recorderRef.current) {
      recorderRef.current.stop();
      setRecording(false);
      return;
    }
    try {
      const stream = await navigator.mediaDevices.getDisplayMedia({ video: true });
      const rec = new MediaRecorder(stream, { mimeType: "video/webm" });
      const chunks: BlobPart[] = [];
      rec.ondataavailable = (e) => { if (e.data.size > 0) chunks.push(e.data); };
      rec.onstop = () => {
        stream.getTracks().forEach((t) => t.stop());
        const blob = new Blob(chunks, { type: "video/webm" });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = `crypton-preview-${Date.now()}.webm`;
        a.click();
        URL.revokeObjectURL(url);
        setRecording(false);
      };
      recorderRef.current = rec;
      rec.start();
      setRecording(true);
    } catch {
      setUrlError("Screen recording was cancelled or unavailable.");
    }
  };

  useEffect(() => {
    setAddress(currentUrl);
    setUrlError("");
  }, [activeId, currentUrl]);

  useEffect(() => {
    if (!incoming || incoming.nonce === lastNonceRef.current) return;
    const clean = normalizeBrowserUrl(incoming.url);
    if (!clean) return;
    lastNonceRef.current = incoming.nonce;
    const title = labelForUrl(clean, incoming.title);
    setTabs((prev) => {
      const existing = prev.find((t) => t.index >= 0 && t.history[t.index] === clean);
      if (existing) {
        setActiveId(existing.id);
        return prev.map((t) =>
          t.id === existing.id ? { ...t, title, reloadSeq: t.reloadSeq + 1 } : t,
        );
      }
      // Reuse empty first tab if nothing loaded yet
      if (prev.length === 1 && prev[0].history.length === 0) {
        const reused = { ...prev[0], title, history: [clean], index: 0, reloadSeq: prev[0].reloadSeq + 1 };
        setActiveId(reused.id);
        return [reused];
      }
      const nextId = `tab-${Date.now()}-${Math.random().toString(36).slice(2, 5)}`;
      setActiveId(nextId);
      return [...prev.slice(-7), { id: nextId, title, history: [clean], index: 0, reloadSeq: 1 }];
    });
  }, [incoming]);

  const navigate = (raw: string, explicitTitle?: string) => {
    const clean = normalizeBrowserUrl(raw);
    if (!clean) {
      setUrlError("Enter a valid http:// or https:// URL");
      return;
    }
    setUrlError("");
    const title = labelForUrl(clean, explicitTitle);
    setTabs((prev) =>
      prev.map((t) => {
        if (t.id !== activeTab.id) return t;
        const base = t.index >= 0 ? t.history.slice(0, t.index + 1) : [];
        const nextHistory = base[base.length - 1] === clean ? base : [...base, clean];
        return {
          ...t,
          title,
          history: nextHistory,
          index: nextHistory.length - 1,
          reloadSeq: t.reloadSeq + 1,
        };
      }),
    );
  };

  const goBack = () => {
    if (!activeTab || activeTab.index <= 0) return;
    setTabs((prev) =>
      prev.map((t) =>
        t.id === activeTab.id
          ? { ...t, index: t.index - 1, title: labelForUrl(t.history[t.index - 1]) }
          : t,
      ),
    );
  };

  const goForward = () => {
    if (!activeTab || activeTab.index >= activeTab.history.length - 1) return;
    setTabs((prev) =>
      prev.map((t) =>
        t.id === activeTab.id
          ? { ...t, index: t.index + 1, title: labelForUrl(t.history[t.index + 1]) }
          : t,
      ),
    );
  };

  const reload = () => {
    if (!activeTab || !currentUrl) return;
    setTabs((prev) =>
      prev.map((t) => (t.id === activeTab.id ? { ...t, reloadSeq: t.reloadSeq + 1 } : t)),
    );
  };

  const addTab = () => {
    const id = `tab-${Date.now()}-${Math.random().toString(36).slice(2, 5)}`;
    setTabs((prev) => [...prev.slice(-7), { id, title: "New Tab", history: [], index: -1, reloadSeq: 0 }]);
    setActiveId(id);
  };

  const closeTab = (id: string) => {
    setTabs((prev) => {
      if (prev.length <= 1) {
        const fresh = { id: "tab-1", title: "Preview", history: [], index: -1, reloadSeq: 0 };
        setActiveId(fresh.id);
        return [fresh];
      }
      const next = prev.filter((t) => t.id !== id);
      if (activeId === id) setActiveId(next[next.length - 1].id);
      return next;
    });
  };

  const canBack = Boolean(activeTab && activeTab.index > 0);
  const canForward = Boolean(activeTab && activeTab.index < activeTab.history.length - 1);

  return (
    <div className="flex h-full min-h-0 flex-col bg-[#0a0a0d] text-zinc-200">
      {/* Browser tabs strip */}
      <div className="flex items-center gap-1 border-b border-white/[0.08] bg-[#101014] px-2 py-1.5">
        <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
          {tabs.map((t) => {
            const active = t.id === activeTab?.id;
            return (
              <div
                key={t.id}
                onClick={() => setActiveId(t.id)}
                className={`group flex max-w-[175px] shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border px-2 py-1 text-[11.5px] transition-colors ${
                  active
                    ? "border-white/[0.14] bg-white/[0.08] text-white"
                    : "border-transparent text-zinc-400 hover:bg-white/[0.04] hover:text-zinc-200"
                }`}
              >
                <Globe size={12} className="shrink-0 opacity-75" />
                <span className="truncate">{t.title}</span>
                <button
                  type="button"
                  aria-label="Close tab"
                  onClick={(e) => {
                    e.stopPropagation();
                    closeTab(t.id);
                  }}
                  className="ml-0.5 rounded p-0.5 text-zinc-500 hover:bg-white/[0.1] hover:text-white"
                  style={{ border: 0, padding: 2, background: "transparent" }}
                >
                  <X size={11} />
                </button>
              </div>
            );
          })}
          <button
            type="button"
            onClick={addTab}
            title="New browser tab"
            className="flex size-6 shrink-0 items-center justify-center rounded-md text-zinc-400 hover:bg-white/[0.08] hover:text-white"
            style={{ border: 0, padding: 0, background: "transparent" }}
          >
            <Plus size={13} />
          </button>
        </div>
        {standalone && onClose && (
          <button
            type="button"
            onClick={onClose}
            aria-label="Close preview"
            className="flex size-7 shrink-0 items-center justify-center rounded-md text-zinc-400 hover:bg-white/[0.08] hover:text-white"
            style={{ border: 0, padding: 0, background: "transparent" }}
          >
            <X size={15} />
          </button>
        )}
      </div>

      {/* Navigation + pill URL bar */}
      <div className="flex items-center gap-1.5 border-b border-white/[0.08] bg-[#121216] px-2.5 py-2">
        <button
          type="button"
          onClick={goBack}
          disabled={!canBack}
          title="Back"
          className="flex size-7 shrink-0 items-center justify-center rounded-lg text-zinc-300 hover:bg-white/[0.08] disabled:opacity-35"
          style={{ border: 0, padding: 0, background: "transparent" }}
        >
          <ArrowLeft size={14} />
        </button>
        <button
          type="button"
          onClick={goForward}
          disabled={!canForward}
          title="Forward"
          className="flex size-7 shrink-0 items-center justify-center rounded-lg text-zinc-300 hover:bg-white/[0.08] disabled:opacity-35"
          style={{ border: 0, padding: 0, background: "transparent" }}
        >
          <ArrowRight size={14} />
        </button>
        <button
          type="button"
          onClick={reload}
          disabled={!currentUrl}
          title="Reload"
          className="flex size-7 shrink-0 items-center justify-center rounded-lg text-zinc-300 hover:bg-white/[0.08] disabled:opacity-35"
          style={{ border: 0, padding: 0, background: "transparent" }}
        >
          <RotateCw size={13} />
        </button>

        <form
          className="flex min-w-0 flex-1 items-center"
          onSubmit={(e) => {
            e.preventDefault();
            navigate(address);
          }}
        >
          <input
            type="text"
            value={address}
            onChange={(e) => {
              setAddress(e.target.value);
              if (urlError) setUrlError("");
            }}
            placeholder="http://127.0.0.1:5173 or https://..."
            className="h-7 w-full rounded-full border border-white/[0.12] bg-black/55 px-3 font-mono text-[11.5px] text-zinc-100 outline-none placeholder:text-zinc-500 focus:border-white/30"
          />
        </form>

        <button
          type="button"
          onClick={() => setViewport(viewport === "full" ? "desktop" : viewport === "desktop" ? "tablet" : viewport === "tablet" ? "mobile" : "full")}
          title={`Viewport: ${viewport} (click to cycle)`}
          className="flex size-7 shrink-0 items-center justify-center rounded-lg text-zinc-300 hover:bg-white/[0.08]"
          style={{ border: 0, padding: 0, background: "transparent" }}
        >
          {viewport === "mobile" ? <Smartphone size={13.5} /> : viewport === "tablet" ? <Tablet size={13.5} /> : <Monitor size={13.5} />}
        </button>
        <button
          type="button"
          onClick={() => setAnnotating((v) => !v)}
          title="Toggle visual annotation pen"
          className={`flex size-7 shrink-0 items-center justify-center rounded-lg ${annotating ? "bg-red-500/25 text-red-200" : "text-zinc-300 hover:bg-white/[0.08]"}`}
          style={{ border: 0, padding: 0, background: annotating ? undefined : "transparent" }}
        >
          <PenTool size={13} />
        </button>
        {annotating && (
          <button
            type="button"
            onClick={clearAnnotations}
            title="Clear annotations"
            className="flex size-7 shrink-0 items-center justify-center rounded-lg text-zinc-400 hover:bg-white/[0.08] hover:text-white"
            style={{ border: 0, padding: 0, background: "transparent" }}
          >
            <Trash2 size={12.5} />
          </button>
        )}
        <button
          type="button"
          onClick={() => void toggleRecording()}
          title={recording ? "Stop & download recording" : "Record preview clip"}
          className={`flex size-7 shrink-0 items-center justify-center rounded-lg ${recording ? "bg-red-500/30 text-red-200" : "text-zinc-300 hover:bg-white/[0.08]"}`}
          style={{ border: 0, padding: 0, background: recording ? undefined : "transparent" }}
        >
          <Video size={13.5} />
        </button>
        <button
          type="button"
          disabled={!currentUrl}
          onClick={() => currentUrl && window.open(currentUrl, "_blank", "noopener,noreferrer")}
          title="Open in external browser"
          className="flex size-7 shrink-0 items-center justify-center rounded-lg text-zinc-300 hover:bg-white/[0.08] disabled:opacity-35"
          style={{ border: 0, padding: 0, background: "transparent" }}
        >
          <ExternalLink size={14} />
        </button>
      </div>

      {urlError && (
        <div className="border-b border-red-500/30 bg-red-500/10 px-3 py-1 text-[11px] text-red-300">
          {urlError}
        </div>
      )}

      {/* Embedded page or quick launch */}
      <div className="relative flex min-h-0 flex-1 items-stretch justify-center overflow-auto bg-[#08080b]">
        {currentUrl ? (
          <div
            className="relative h-full transition-all duration-200"
            style={{
              width:
                viewport === "mobile"
                  ? "390px"
                  : viewport === "tablet"
                    ? "768px"
                    : viewport === "desktop"
                      ? "1280px"
                      : "100%",
              maxWidth: "100%",
            }}
          >
            <iframe
              key={`${activeTab.id}:${activeTab.reloadSeq}`}
              src={currentUrl}
              title={activeTab.title}
              sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-downloads"
              referrerPolicy="no-referrer"
              className="h-full w-full border-0 bg-white"
            />
            <canvas
              ref={canvasRef}
              width={1280}
              height={800}
              onPointerDown={(e) => {
                if (!annotating || !canvasRef.current) return;
                drawingRef.current = true;
                const rect = canvasRef.current.getBoundingClientRect();
                const ctx = canvasRef.current.getContext("2d");
                if (!ctx) return;
                ctx.strokeStyle = "#ff5b50";
                ctx.lineWidth = 3;
                ctx.lineCap = "round";
                ctx.beginPath();
                ctx.moveTo(((e.clientX - rect.left) / rect.width) * canvasRef.current.width, ((e.clientY - rect.top) / rect.height) * canvasRef.current.height);
              }}
              onPointerMove={(e) => {
                if (!drawingRef.current || !annotating || !canvasRef.current) return;
                const rect = canvasRef.current.getBoundingClientRect();
                const ctx = canvasRef.current.getContext("2d");
                if (!ctx) return;
                ctx.lineTo(((e.clientX - rect.left) / rect.width) * canvasRef.current.width, ((e.clientY - rect.top) / rect.height) * canvasRef.current.height);
                ctx.stroke();
              }}
              onPointerUp={() => { drawingRef.current = false; }}
              onPointerLeave={() => { drawingRef.current = false; }}
              className={`absolute inset-0 h-full w-full ${annotating ? "cursor-crosshair pointer-events-auto" : "pointer-events-none"}`}
            />
          </div>
        ) : (
          <div className="flex h-full flex-col items-center justify-center gap-4 p-6 text-center">
            <div className="flex size-11 items-center justify-center rounded-2xl border border-white/[0.1] bg-white/[0.04]">
              <Globe size={20} className="text-zinc-300" />
            </div>
            <div>
              <h3 className="text-sm font-semibold text-white">Live Side Browser</h3>
              <p className="mt-1 max-w-[300px] text-xs text-zinc-400">
                Inspect local apps, authorized lab targets, or docs right alongside Crypton. The AI can also open URLs here automatically via <code className="text-zinc-200">open_web</code>.
              </p>
            </div>
            <div className="flex max-w-[360px] flex-wrap justify-center gap-1.5">
              {QUICK_PRESETS.map((p) => (
                <button
                  key={p.url}
                  type="button"
                  onClick={() => navigate(p.url, p.label)}
                  className="rounded-full border border-white/[0.1] bg-white/[0.03] px-3 py-1 text-[11.5px] text-zinc-300 transition-colors hover:border-white/25 hover:bg-white/[0.08] hover:text-white"
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>

      {/* Subtle status / X-Frame-Options helper footer */}
      {currentUrl && (
        <div className="flex items-center justify-between gap-2 border-t border-white/[0.08] bg-[#101014] px-3 py-1 text-[10.5px] text-zinc-500">
          <span className="flex min-w-0 items-center gap-1.5 truncate">
            <ShieldCheck size={11} className="shrink-0 text-emerald-400/80" />
            <span className="truncate font-mono">{currentUrl}</span>
          </span>
          <button
            type="button"
            onClick={() => window.open(currentUrl, "_blank", "noopener,noreferrer")}
            className="shrink-0 text-[10.5px] text-zinc-400 underline-offset-2 hover:text-white hover:underline"
            style={{ border: 0, padding: 0, background: "transparent" }}
          >
            Blocked by site? Open externally
          </button>
        </div>
      )}
    </div>
  );
}
