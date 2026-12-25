import { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  Globe,
  Loader2,
  Monitor,
  PenTool,
  Plus,
  RotateCw,
  ShieldCheck,
  Smartphone,
  Tablet,
  Terminal,
  Trash2,
  Video,
  X,
} from "lucide-react";

export interface WebPreviewTarget {
  url: string;
  title?: string;
  nonce: number;
  preferredEngine?: "cdp" | "iframe";
}

interface BrowserTab {
  id: string;
  title: string;
  history: string[];
  index: number;
  reloadSeq: number;
}

interface ConsoleEntry {
  level: string;
  text: string;
  at: string;
}

interface CDPResponse {
  ok: boolean;
  action: string;
  url?: string;
  title?: string;
  screenshot?: string;
  format?: string;
  consoleLogs?: ConsoleEntry[];
  seq?: number;
  running?: boolean;
  browserName?: string;
  viewportW?: number;
  viewportH?: number;
  error?: string;
}

export function normalizeBrowserUrl(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  if (/^(javascript|data|vbscript|file):/i.test(trimmed)) return null;
  let candidate = trimmed;
  if (!/^https?:\/\//i.test(candidate)) {
    if (/^(localhost|127\.0\.0\.1|\[::1\])(?::\d+)?(\/|$)/i.test(candidate)) {
      candidate = "http://" + candidate;
    } else if (!/\s/.test(candidate) && (/^[a-z0-9-]+(?:\.[a-z0-9-]+)+(?:[:/]|$)/i.test(candidate) || /^[a-z0-9-]+:\d+(?:\/|$)/i.test(candidate))) {
      candidate = "https://" + candidate;
    } else {
      return `https://duckduckgo.com/?q=${encodeURIComponent(trimmed)}`;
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

function isLocalhostUrl(url: string): boolean {
  try {
    const u = new URL(url);
    return u.hostname === "localhost" || u.hostname === "127.0.0.1" || u.hostname === "::1" || u.hostname === "[::1]";
  } catch {
    return false;
  }
}

function labelForUrl(url: string, explicitTitle?: string): string {
  if (explicitTitle?.trim()) return explicitTitle.trim();
  try {
    const u = new URL(url);
    if (u.hostname.endsWith("duckduckgo.com") && u.searchParams.get("q")) {
      return `Search: ${u.searchParams.get("q")}`.slice(0, 28);
    }
    return u.host + (u.pathname && u.pathname !== "/" ? u.pathname.slice(0, 18) : "");
  } catch {
    return url.slice(0, 28) || "New Tab";
  }
}

const DEFAULT_PRESETS = [
  { label: "localhost:5173", url: "http://127.0.0.1:5173" },
  { label: "localhost:3000", url: "http://127.0.0.1:3000" },
  { label: "localhost:8080", url: "http://127.0.0.1:8080" },
  { label: "GitHub", url: "https://github.com" },
  { label: "React Bits", url: "https://reactbits.dev" },
  { label: "MDN Docs", url: "https://developer.mozilla.org" },
];

const CYBER_PRESETS = [
  { label: "OWASP Top 10", url: "https://owasp.org/www-project-top-ten/" },
  { label: "MITRE ATT&CK", url: "https://attack.mitre.org/" },
];

const FORWARD_SPECIAL_KEYS = new Set([
  "Enter",
  "Backspace",
  "Tab",
  "Escape",
  "Delete",
  "ArrowUp",
  "ArrowDown",
  "ArrowLeft",
  "ArrowRight",
  "Home",
  "End",
  "PageUp",
  "PageDown",
]);

function viewportDims(vp: "full" | "desktop" | "tablet" | "mobile"): { w: number; h: number } {
  if (vp === "mobile") return { w: 390, h: 844 };
  if (vp === "tablet") return { w: 768, h: 1024 };
  return { w: 1280, h: 800 };
}

export default function WebPreviewPane({
  incoming,
  standalone = false,
  showCyberSuite = false,
  cdpSyncSeq = 0,
  onClose,
}: {
  incoming?: WebPreviewTarget | null;
  standalone?: boolean;
  showCyberSuite?: boolean;
  cdpSyncSeq?: number;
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
  const [engine, setEngine] = useState<"cdp" | "iframe">("cdp");
  const [annotating, setAnnotating] = useState(false);
  const [recording, setRecording] = useState(false);
  const [consoleOpen, setConsoleOpen] = useState(false);

  // Live CDP state
  const [cdpRunning, setCdpRunning] = useState(false);
  const [cdpBrowserName, setCdpBrowserName] = useState("");
  const [cdpFrameUrl, setCdpFrameUrl] = useState("");
  const [cdpTitle, setCdpTitle] = useState("");
  const [cdpBusy, setCdpBusy] = useState(false);
  const [cdpError, setCdpError] = useState("");
  const [cdpLogs, setCdpLogs] = useState<ConsoleEntry[]>([]);
  const [cdpViewport, setCdpViewport] = useState<{ w: number; h: number }>({ w: 1280, h: 800 });

  const canvasRef = useRef<HTMLCanvasElement>(null);
  const cdpViewportRef = useRef<HTMLDivElement>(null);
  const cdpImgRef = useRef<HTMLImageElement>(null);
  const drawingRef = useRef(false);
  const recorderRef = useRef<MediaRecorder | null>(null);
  const lastNonceRef = useRef(0);
  const lastSeenSeqRef = useRef(0);
  const scrollTimerRef = useRef<number | null>(null);
  const pendingScrollRef = useRef<{ x: number; y: number; dx: number; dy: number }>({
    x: 0,
    y: 0,
    dx: 0,
    dy: 0,
  });

  const applyCDPResponse = useCallback((res: CDPResponse, syncTabUrl = false) => {
    if (typeof res.running === "boolean") setCdpRunning(res.running);
    if (res.browserName) setCdpBrowserName(res.browserName);
    if (typeof res.seq === "number" && res.seq > lastSeenSeqRef.current) {
      lastSeenSeqRef.current = res.seq;
    }
    if (typeof res.viewportW === "number" && res.viewportW > 0 && typeof res.viewportH === "number" && res.viewportH > 0) {
      setCdpViewport({ w: res.viewportW, h: res.viewportH });
    }
    if (Array.isArray(res.consoleLogs)) setCdpLogs(res.consoleLogs);
    if (res.title) setCdpTitle(res.title);
    if (res.screenshot) {
      const mime = res.format === "png" ? "image/png" : "image/jpeg";
      setCdpFrameUrl(`data:${mime};base64,${res.screenshot}`);
    }
    if (syncTabUrl && res.url && res.url !== "about:blank") {
      const clean = normalizeBrowserUrl(res.url);
      if (clean) {
        setAddress(clean);
        setTabs((prev) =>
          prev.map((t) => {
            if (t.id !== activeId) return t;
            const title = labelForUrl(clean, res.title);
            const cur = t.index >= 0 ? t.history[t.index] : "";
            if (cur === clean) return t.title === title ? t : { ...t, title };
            const base = t.index >= 0 ? t.history.slice(0, t.index + 1) : [];
            const nextHistory = [...base, clean];
            return { ...t, title, history: nextHistory, index: nextHistory.length - 1 };
          }),
        );
      }
    }
  }, [activeId]);

  const callCDP = useCallback(
    async (payload: Record<string, unknown>, opts?: { quiet?: boolean; syncTabUrl?: boolean }): Promise<CDPResponse | null> => {
      if (!opts?.quiet) {
        setCdpBusy(true);
        setCdpError("");
      }
      try {
        const resp = await fetch("/api/agent/browser", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        if (resp.status === 404 || resp.status === 405) {
          if (!opts?.quiet) {
            setCdpError("Old Crypton backend process is still running — close old crypton.exe and reopen Crypton.");
          }
          return null;
        }
        const data = (await resp.json().catch(() => null)) as CDPResponse | null;
        if (!data) {
          if (!opts?.quiet) setCdpError("Invalid browser response.");
          return null;
        }
        if (!resp.ok || !data.ok) {
          if (!opts?.quiet) setCdpError(data.error || "Browser action failed.");
          if (typeof data.running === "boolean") setCdpRunning(data.running);
          return data;
        }
        applyCDPResponse(data, opts?.syncTabUrl);
        return data;
      } catch (err: any) {
        if (!opts?.quiet) setCdpError(err?.message || "Could not reach browser engine.");
        return null;
      } finally {
        if (!opts?.quiet) setCdpBusy(false);
      }
    },
    [applyCDPResponse],
  );

  // Probe CDP status on mount (never spawns a browser)
  useEffect(() => {
    void callCDP({ action: "status" }, { quiet: true });
  }, [callCDP]);

  // Sync live frame whenever AI agent emits browser_cdp_updated
  useEffect(() => {
    if (cdpSyncSeq <= 0) return;
    void callCDP({ action: "frame", format: "jpeg", quality: 72 }, { quiet: true, syncTabUrl: true });
  }, [cdpSyncSeq, callCDP]);

  // Lightweight background status poll while CDP engine is visible and running
  useEffect(() => {
    if (engine !== "cdp" || !cdpRunning) return;
    const id = window.setInterval(() => {
      void (async () => {
        const st = await callCDP({ action: "status" }, { quiet: true });
        if (st?.ok && st.running && typeof st.seq === "number" && st.seq > lastSeenSeqRef.current) {
          await callCDP({ action: "frame", format: "jpeg", quality: 72 }, { quiet: true, syncTabUrl: true });
        }
      })();
    }, 2500);
    return () => window.clearInterval(id);
  }, [engine, cdpRunning, callCDP]);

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

  const navigateWithEngine = useCallback(
    (clean: string, explicitTitle: string | undefined, targetEngine: "cdp" | "iframe") => {
      setUrlError("");
      setCdpError("");
      setEngine(targetEngine);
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
      if (targetEngine === "cdp") {
        void callCDP({ action: "navigate", url: clean, format: "jpeg", quality: 72 }, { syncTabUrl: true });
      }
    },
    [activeTab.id, callCDP],
  );

  useEffect(() => {
    if (!incoming || incoming.nonce === lastNonceRef.current) return;
    const clean = normalizeBrowserUrl(incoming.url);
    if (!clean) return;
    lastNonceRef.current = incoming.nonce;
    const targetEngine = incoming.preferredEngine ?? (isLocalhostUrl(clean) ? "iframe" : "cdp");
    setEngine(targetEngine);
    const title = labelForUrl(clean, incoming.title);
    setTabs((prev) => {
      const existing = prev.find((t) => t.index >= 0 && t.history[t.index] === clean);
      if (existing) {
        setActiveId(existing.id);
        return prev.map((t) =>
          t.id === existing.id ? { ...t, title, reloadSeq: t.reloadSeq + 1 } : t,
        );
      }
      if (prev.length === 1 && prev[0].history.length === 0) {
        const reused = { ...prev[0], title, history: [clean], index: 0, reloadSeq: prev[0].reloadSeq + 1 };
        setActiveId(reused.id);
        return [reused];
      }
      const nextId = `tab-${Date.now()}-${Math.random().toString(36).slice(2, 5)}`;
      setActiveId(nextId);
      return [...prev.slice(-7), { id: nextId, title, history: [clean], index: 0, reloadSeq: 1 }];
    });
    if (targetEngine === "cdp") {
      if (incoming.preferredEngine === "cdp") {
        void callCDP({ action: "frame", format: "jpeg", quality: 72 }, { quiet: true, syncTabUrl: false }).then((res) => {
          if (!res?.ok || !res.running) {
            void callCDP({ action: "navigate", url: clean, format: "jpeg", quality: 72 }, { syncTabUrl: true });
          }
        });
      } else {
        void callCDP({ action: "navigate", url: clean, format: "jpeg", quality: 72 }, { syncTabUrl: true });
      }
    }
  }, [incoming, callCDP]);

  const navigate = (raw: string, explicitTitle?: string, forceEngine?: "cdp" | "iframe") => {
    const clean = normalizeBrowserUrl(raw);
    if (!clean) {
      setUrlError("Enter a valid http:// or https:// URL");
      return;
    }
    const targetEngine = forceEngine ?? (isLocalhostUrl(clean) ? engine : "cdp");
    navigateWithEngine(clean, explicitTitle, targetEngine);
  };

  const goBack = () => {
    if (engine === "cdp" && cdpRunning) {
      void callCDP({ action: "back", format: "jpeg", quality: 72 }, { syncTabUrl: true });
      return;
    }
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
    if (engine === "cdp" && cdpRunning) {
      void callCDP({ action: "forward", format: "jpeg", quality: 72 }, { syncTabUrl: true });
      return;
    }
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
    if (engine === "cdp" && (cdpRunning || currentUrl)) {
      if (cdpRunning) {
        void callCDP({ action: "reload", format: "jpeg", quality: 72 }, { syncTabUrl: true });
      } else if (currentUrl) {
        void callCDP({ action: "navigate", url: currentUrl, format: "jpeg", quality: 72 }, { syncTabUrl: true });
      }
      return;
    }
    if (!activeTab || !currentUrl) return;
    setTabs((prev) =>
      prev.map((t) => (t.id === activeTab.id ? { ...t, reloadSeq: t.reloadSeq + 1 } : t)),
    );
  };

  const cycleViewport = () => {
    const next =
      viewport === "full"
        ? "desktop"
        : viewport === "desktop"
          ? "tablet"
          : viewport === "tablet"
            ? "mobile"
            : "full";
    setViewport(next);
    if (engine === "cdp" && cdpRunning) {
      const dims = viewportDims(next);
      void callCDP({ action: "resize", width: dims.w, height: dims.h, format: "jpeg", quality: 72 });
    }
  };

  const switchEngine = (next: "cdp" | "iframe") => {
    if (next === engine) return;
    setEngine(next);
    setCdpError("");
    if (next === "cdp" && currentUrl) {
      void callCDP({ action: "navigate", url: currentUrl, format: "jpeg", quality: 72 }, { syncTabUrl: true });
    }
  };

  const handleCDPClick = (e: React.MouseEvent<HTMLImageElement>) => {
    if (annotating || !cdpImgRef.current || !cdpRunning) return;
    cdpViewportRef.current?.focus();
    const rect = cdpImgRef.current.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const x = Math.round(((e.clientX - rect.left) / rect.width) * cdpViewport.w);
    const y = Math.round(((e.clientY - rect.top) / rect.height) * cdpViewport.h);
    void callCDP({ action: "mouse_click", x, y, format: "jpeg", quality: 72 }, { syncTabUrl: true });
  };

  const handleCDPWheel = (e: React.WheelEvent<HTMLDivElement>) => {
    if (annotating || !cdpImgRef.current || !cdpRunning) return;
    const rect = cdpImgRef.current.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const x = Math.round(((e.clientX - rect.left) / rect.width) * cdpViewport.w);
    const y = Math.round(((e.clientY - rect.top) / rect.height) * cdpViewport.h);
    pendingScrollRef.current.x = x;
    pendingScrollRef.current.y = y;
    pendingScrollRef.current.dx += e.deltaX;
    pendingScrollRef.current.dy += e.deltaY;
    if (scrollTimerRef.current !== null) return;
    scrollTimerRef.current = window.setTimeout(() => {
      scrollTimerRef.current = null;
      const p = pendingScrollRef.current;
      pendingScrollRef.current = { x: 0, y: 0, dx: 0, dy: 0 };
      if (p.dx === 0 && p.dy === 0) return;
      void callCDP(
        {
          action: "scroll",
          x: p.x,
          y: p.y,
          deltaX: Math.round(p.dx),
          deltaY: Math.round(p.dy),
          format: "jpeg",
          quality: 72,
        },
        { quiet: true, syncTabUrl: true },
      );
    }, 180);
  };

  const handleCDPKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (!cdpRunning || annotating) return;
    if (e.target !== cdpViewportRef.current) return;
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (FORWARD_SPECIAL_KEYS.has(e.key)) {
      e.preventDefault();
      void callCDP({ action: "key", key: e.key, format: "jpeg", quality: 72 }, { quiet: true, syncTabUrl: true });
      return;
    }
    if (e.key.length === 1) {
      e.preventDefault();
      void callCDP({ action: "key", text: e.key, format: "jpeg", quality: 72 }, { quiet: true, syncTabUrl: true });
    }
  };

  const resetCDPSession = async () => {
    await callCDP({ action: "close" }, { quiet: true });
    setCdpFrameUrl("");
    setCdpTitle("");
    setCdpLogs([]);
    setCdpError("");
    setCdpRunning(false);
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

  const canBack = engine === "cdp" && cdpRunning ? true : Boolean(activeTab && activeTab.index > 0);
  const canForward =
    engine === "cdp" && cdpRunning
      ? true
      : Boolean(activeTab && activeTab.index < activeTab.history.length - 1);
  const presets = showCyberSuite ? [...DEFAULT_PRESETS, ...CYBER_PRESETS] : DEFAULT_PRESETS;
  const errorCount = cdpLogs.filter((l) => l.level === "error").length;

  return (
    <div className="flex h-full w-full min-h-0 min-w-0 flex-1 flex-col bg-[#0a0a0d] text-zinc-200">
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

        {/* Engine switcher pill */}
        <div className="flex shrink-0 items-center rounded-full border border-white/[0.08] bg-black/40 p-0.5 text-[10.5px]">
          <button
            type="button"
            onClick={() => switchEngine("cdp")}
            title="Real headless Chromium/Edge browser shared live with the AI agent"
            className={`flex items-center gap-1 rounded-full px-2 py-0.5 transition-colors cursor-pointer ${
              engine === "cdp"
                ? "bg-white/[0.12] text-white"
                : "text-zinc-400 hover:text-zinc-200"
            }`}
            style={{ border: 0 }}
          >
            <span
              className={`size-1.5 rounded-full ${
                cdpRunning ? "bg-emerald-400" : "bg-zinc-500"
              }`}
            />
            AI Chromium
          </button>
          <button
            type="button"
            onClick={() => switchEngine("iframe")}
            title="Fast local iframe preview for localhost dev servers"
            className={`rounded-full px-2 py-0.5 transition-colors cursor-pointer ${
              engine === "iframe"
                ? "bg-white/[0.12] text-white"
                : "text-zinc-400 hover:text-zinc-200"
            }`}
            style={{ border: 0 }}
          >
            Iframe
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
          disabled={!currentUrl && !cdpRunning}
          title="Reload"
          className="flex size-7 shrink-0 items-center justify-center rounded-lg text-zinc-300 hover:bg-white/[0.08] disabled:opacity-35"
          style={{ border: 0, padding: 0, background: "transparent" }}
        >
          {cdpBusy ? <Loader2 size={13} className="animate-spin" /> : <RotateCw size={13} />}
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
            placeholder="Search the web or enter URL (e.g. github.com, localhost:5173)"
            className="h-7 w-full rounded-full border border-white/[0.12] bg-black/55 px-3 font-mono text-[11.5px] text-zinc-100 outline-none placeholder:text-zinc-500 focus:border-white/30"
          />
        </form>

        <button
          type="button"
          onClick={cycleViewport}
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

      {(urlError || cdpError) && (
        <div className="border-b border-red-500/30 bg-red-500/10 px-3 py-1 text-[11px] text-red-300">
          {urlError || cdpError}
        </div>
      )}

      {/* Embedded page or live CDP canvas or quick launch */}
      <div className="relative flex min-h-0 flex-1 items-stretch justify-center overflow-auto bg-[#08080b]">
        {currentUrl || (engine === "cdp" && cdpFrameUrl) ? (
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
            {engine === "cdp" ? (
              <div
                ref={cdpViewportRef}
                tabIndex={0}
                onWheel={handleCDPWheel}
                onKeyDown={handleCDPKeyDown}
                className="relative flex h-full w-full items-start justify-center overflow-auto bg-[#0c0c10] outline-none focus:ring-1 focus:ring-white/20"
              >
                {cdpFrameUrl ? (
                  <img
                    ref={cdpImgRef}
                    src={cdpFrameUrl}
                    alt={cdpTitle || currentUrl || "Live AI Browser"}
                    onClick={handleCDPClick}
                    draggable={false}
                    className="block h-auto w-full select-none object-contain cursor-pointer"
                  />
                ) : (
                  <div className="flex h-full w-full flex-col items-center justify-center gap-3 p-6 text-center text-xs text-zinc-400">
                    {cdpBusy ? (
                      <>
                        <Loader2 size={18} className="animate-spin text-zinc-300" />
                        <span>Launching {cdpBrowserName || "Chromium"} and loading page…</span>
                      </>
                    ) : (
                      <>
                        <span>Press Reload or Enter to open in {cdpBrowserName || "AI Chromium"}.</span>
                        <button
                          type="button"
                          onClick={() =>
                            currentUrl &&
                            void callCDP({ action: "navigate", url: currentUrl, format: "jpeg", quality: 72 }, { syncTabUrl: true })
                          }
                          className="rounded-lg border border-white/[0.12] bg-white/[0.06] px-3 py-1 text-[11.5px] text-zinc-100 hover:bg-white/[0.12] cursor-pointer"
                        >
                          Load in AI Chromium
                        </button>
                      </>
                    )}
                  </div>
                )}
              </div>
            ) : (
              <iframe
                key={`${activeTab.id}:${activeTab.reloadSeq}`}
                src={currentUrl}
                title={activeTab.title}
                sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-downloads"
                referrerPolicy="no-referrer"
                className="h-full w-full border-0 bg-white"
              />
            )}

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
                ctx.moveTo(
                  ((e.clientX - rect.left) / rect.width) * canvasRef.current.width,
                  ((e.clientY - rect.top) / rect.height) * canvasRef.current.height,
                );
              }}
              onPointerMove={(e) => {
                if (!drawingRef.current || !annotating || !canvasRef.current) return;
                const rect = canvasRef.current.getBoundingClientRect();
                const ctx = canvasRef.current.getContext("2d");
                if (!ctx) return;
                ctx.lineTo(
                  ((e.clientX - rect.left) / rect.width) * canvasRef.current.width,
                  ((e.clientY - rect.top) / rect.height) * canvasRef.current.height,
                );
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
              <p className="mt-1 max-w-[330px] text-xs leading-relaxed text-zinc-400">
                Real headless{" "}
                <span className="text-zinc-200">{cdpBrowserName || "Chromium / Edge"}</span>{" "}
                shared live with the AI agent via <code className="text-zinc-200">browser_action</code>{" "}
                (click, type, scroll, console &amp; screenshots). Switch to{" "}
                <span className="text-zinc-200">Iframe</span> for instant localhost previews.
              </p>
            </div>
            <div className="flex max-w-[380px] flex-wrap justify-center gap-1.5">
              {presets.map((p) => (
                <button
                  key={p.url}
                  type="button"
                  onClick={() => navigate(p.url, p.label, isLocalhostUrl(p.url) ? "iframe" : "cdp")}
                  className="rounded-full border border-white/[0.1] bg-white/[0.03] px-3 py-1 text-[11.5px] text-zinc-300 transition-colors hover:border-white/25 hover:bg-white/[0.08] hover:text-white cursor-pointer"
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>

      {/* Collapsible CDP Console Strip */}
      {engine === "cdp" && consoleOpen && (
        <div className="max-h-36 overflow-auto border-t border-white/[0.08] bg-[#09090c] px-3 py-1.5 font-mono text-[10.5px]">
          {cdpLogs.length === 0 ? (
            <div className="text-zinc-500">No console messages captured yet.</div>
          ) : (
            cdpLogs.slice(-30).map((entry, idx) => (
              <div
                key={`${entry.at}-${idx}`}
                className={`truncate py-0.5 ${
                  entry.level === "error"
                    ? "text-red-300"
                    : entry.level === "warn" || entry.level === "warning"
                      ? "text-amber-300"
                      : "text-zinc-300"
                }`}
              >
                <span className="mr-1.5 uppercase text-zinc-500">[{entry.level}]</span>
                {entry.text}
              </div>
            ))
          )}
        </div>
      )}

      {/* Status strip */}
      {(currentUrl || cdpRunning) && (
        <div className="flex items-center justify-between gap-2 border-t border-white/[0.08] bg-[#101014] px-3 py-1 text-[10.5px] text-zinc-500">
          <span className="flex min-w-0 items-center gap-1.5 truncate">
            <ShieldCheck
              size={11}
              className={`shrink-0 ${
                engine === "cdp" && cdpRunning ? "text-emerald-400" : "text-zinc-400"
              }`}
            />
            <span className="truncate font-mono">
              {engine === "cdp"
                ? `${cdpBrowserName || "Chromium"}${cdpTitle ? ` · ${cdpTitle}` : ""}`
                : currentUrl}
            </span>
          </span>
          <div className="flex shrink-0 items-center gap-2.5">
            {engine === "cdp" && (
              <>
                <button
                  type="button"
                  onClick={() => setConsoleOpen((v) => !v)}
                  className="inline-flex items-center gap-1 text-[10.5px] text-zinc-400 hover:text-white cursor-pointer"
                  style={{ border: 0, padding: 0, background: "transparent" }}
                >
                  <Terminal size={11} />
                  <span>Console ({cdpLogs.length})</span>
                  {errorCount > 0 && (
                    <span className="text-red-400">· {errorCount} err</span>
                  )}
                  {consoleOpen ? <ChevronDown size={10} /> : <ChevronUp size={10} />}
                </button>
                {cdpRunning && (
                  <button
                    type="button"
                    onClick={() => void resetCDPSession()}
                    className="text-[10.5px] text-zinc-400 hover:text-red-300 cursor-pointer"
                    style={{ border: 0, padding: 0, background: "transparent" }}
                  >
                    Reset
                  </button>
                )}
              </>
            )}
            {engine === "iframe" && currentUrl && (
              <button
                type="button"
                onClick={() => switchEngine("cdp")}
                className="text-[10.5px] text-zinc-300 underline-offset-2 hover:text-white hover:underline cursor-pointer"
                style={{ border: 0, padding: 0, background: "transparent" }}
              >
                Switch to AI Chromium
              </button>
            )}
            {currentUrl && (
              <button
                type="button"
                onClick={() => window.open(currentUrl, "_blank", "noopener,noreferrer")}
                className="text-[10.5px] text-zinc-400 underline-offset-2 hover:text-white hover:underline cursor-pointer"
                style={{ border: 0, padding: 0, background: "transparent" }}
              >
                External
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
