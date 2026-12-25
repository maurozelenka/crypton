import { useCallback, useEffect, useRef, useState } from "react";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebLinksAddon } from "@xterm/addon-web-links";
import "@xterm/xterm/css/xterm.css";
import { FolderOpen, Plus, SendHorizontal, Terminal as TerminalIcon, Trash2, X } from "lucide-react";

type ShellOption = {
  id: string;
  label: string;
  path?: string;
};

export type TermTab = {
  id: string;
  title: string;
  shell: string;
  cwd: string;
};

export type PendingTerminalCommand = {
  id: number;
  command: string;
};

const XTERM_THEME = {
  background: "#08080b",
  foreground: "#e4e4ec",
  cursor: "#ff5b50",
  cursorAccent: "#08080b",
  selectionBackground: "rgba(255, 91, 80, 0.28)",
  black: "#18181b",
  red: "#f87171",
  green: "#4ade80",
  yellow: "#facc15",
  blue: "#60a5fa",
  magenta: "#c084fc",
  cyan: "#22d3ee",
  white: "#e4e4ec",
  brightBlack: "#71717a",
  brightRed: "#fca5a5",
  brightGreen: "#86efac",
  brightYellow: "#fde047",
  brightBlue: "#93c5fd",
  brightMagenta: "#d8b4fe",
  brightCyan: "#67e8f9",
  brightWhite: "#ffffff",
};

export function TerminalPane({
  tab,
  active,
  selectionRef,
  onRegisterBuffer,
  onRegisterSender,
  onReady,
  onChanged,
}: {
  tab: TermTab;
  active: boolean;
  selectionRef?: { current: (() => string) | null };
  onRegisterBuffer: (id: string, getter: (() => string) | null, clearer: (() => void) | null) => void;
  onRegisterSender?: (id: string, sender: ((data: string) => boolean) | null) => void;
  onReady?: (id: string) => void;
  onChanged: () => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const termRef = useRef<XTerm | null>(null);
  const onChangedRef = useRef(onChanged);
  onChangedRef.current = onChanged;
  const onReadyRef = useRef(onReady);
  onReadyRef.current = onReady;

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const term = new XTerm({
      cursorBlink: true,
      fontFamily: "'Cascadia Code', 'JetBrains Mono', Consolas, monospace",
      fontSize: 12.5,
      lineHeight: 1.32,
      scrollback: 10000,
      theme: XTERM_THEME,
      convertEol: false,
      allowProposedApi: true,
    });
    const fit = new FitAddon();
    const links = new WebLinksAddon();
    term.loadAddon(fit);
    term.loadAddon(links);
    term.open(el);
    termRef.current = term;
    if (selectionRef) selectionRef.current = () => term.getSelection();
    fitRef.current = fit;

    try {
      fit.fit();
    } catch {
      /* container may be hidden momentarily */
    }

    const sendWS = (payload: object) => {
      const ws = wsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify(payload));
      }
    };

    const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    const params = new URLSearchParams({
      shell: tab.shell,
      cwd: tab.cwd,
      cols: String(Math.max(40, term.cols || 100)),
      rows: String(Math.max(10, term.rows || 24)),
    });
    const ws = new WebSocket(`${protocol}//${window.location.host}/api/terminal/ws?${params.toString()}`);
    wsRef.current = ws;

    ws.onopen = () => {
      try {
        fit.fit();
      } catch {
        /* ignore */
      }
      sendWS({ type: "resize", cols: term.cols, rows: term.rows });
      term.focus();
      onReadyRef.current?.(tab.id);
    };

    let pendingWrite = "";
    let writeRaf = 0;
    const flushWrites = () => {
      writeRaf = 0;
      if (pendingWrite) {
        const chunk = pendingWrite;
        pendingWrite = "";
        term.write(chunk);
      }
    };

    ws.onmessage = (ev) => {
      if (typeof ev.data !== "string") return;
      if (ev.data.startsWith('{"type":"exit"}')) {
        flushWrites();
        term.writeln("\r\n\x1b[90m[Shell exited]\x1b[0m");
        onChangedRef.current();
        return;
      }
      pendingWrite += ev.data;
      if (!writeRaf) {
        writeRaf = requestAnimationFrame(flushWrites);
      }
    };

    ws.onerror = () => {
      term.writeln("\r\n\x1b[31m[Terminal connection error]\x1b[0m");
    };

    term.onData((data) => {
      sendWS({ type: "input", data });
    });

    term.attachCustomKeyEventHandler((ev) => {
      if (ev.type !== "keydown") return true;
      // Ctrl+C copies when text is selected; otherwise passes SIGINT to the real shell.
      if (ev.ctrlKey && !ev.shiftKey && ev.key.toLowerCase() === "c" && term.hasSelection()) {
        void navigator.clipboard.writeText(term.getSelection());
        term.clearSelection();
        return false;
      }
      // Ctrl+V pastes clipboard directly into the real shell.
      if (ev.ctrlKey && !ev.shiftKey && ev.key.toLowerCase() === "v") {
        void navigator.clipboard.readText().then((txt) => {
          if (txt) sendWS({ type: "input", data: txt });
        });
        return false;
      }
      return true;
    });

    const getRecentText = () => {
      const buf = term.buffer.active;
      const start = Math.max(0, buf.length - 100);
      const lines: string[] = [];
      for (let i = start; i < buf.length; i++) {
        const line = buf.getLine(i)?.translateToString(true) ?? "";
        lines.push(line);
      }
      return lines.join("\n").trim();
    };
    const clearTerm = () => term.clear();
    const sendRaw = (data: string) => {
      const sock = wsRef.current;
      if (sock && sock.readyState === WebSocket.OPEN) {
        sock.send(JSON.stringify({ type: "input", data }));
        term.focus();
        return true;
      }
      return false;
    };
    onRegisterBuffer(tab.id, getRecentText, clearTerm);
    onRegisterSender?.(tab.id, sendRaw);

    const ro = new ResizeObserver(() => {
      if (!el.offsetWidth || !el.offsetHeight) return;
      try {
        fit.fit();
        sendWS({ type: "resize", cols: term.cols, rows: term.rows });
      } catch {
        /* ignore */
      }
    });
    ro.observe(el);

    return () => {
      onRegisterBuffer(tab.id, null, null);
      onRegisterSender?.(tab.id, null);
      ro.disconnect();
      if (writeRaf) cancelAnimationFrame(writeRaf);
      ws.close();
      term.dispose();
      wsRef.current = null;
      if (selectionRef) selectionRef.current = null;
      termRef.current = null;
      fitRef.current = null;
    };
  }, [tab.id, tab.shell, tab.cwd, selectionRef, onRegisterBuffer, onRegisterSender]);

  useEffect(() => {
    if (!active) return;
    const id = requestAnimationFrame(() => {
      try {
        fitRef.current?.fit();
        const ws = wsRef.current;
        const term = termRef.current;
        if (ws && ws.readyState === WebSocket.OPEN && term) {
          ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
        }
        term?.focus();
      } catch {
        /* ignore */
      }
    });
    return () => cancelAnimationFrame(id);
  }, [active]);

  return (
    <div
      ref={containerRef}
      style={{ display: active ? "block" : "none" }}
      className="h-full w-full overflow-hidden px-2 py-1"
    />
  );
}

export default function BottomTerminal({
  root,
  workspaceName,
  pendingCommand,
  onCommandSent,
  onPickFolder: _onPickFolder,
  onClose,
  onChanged,
  onAttachOutput,
}: {
  root?: string;
  workspaceName?: string;
  pendingCommand?: PendingTerminalCommand | null;
  onCommandSent?: (id: number) => void;
  onPickFolder: () => void;
  onClose: () => void;
  onChanged: () => void;
  onAttachOutput: (name: string, text: string) => void;
}) {
  const [height, setHeight] = useState(250);
  const [shells, setShells] = useState<ShellOption[]>([
    { id: "powershell", label: "PowerShell" },
  ]);
  const [defaultCwd, setDefaultCwd] = useState("");
  const [selectedShell, setSelectedShell] = useState("powershell");
  const [tabs, setTabs] = useState<TermTab[]>([]);
  const [activeId, setActiveId] = useState<string>("");
  const buffersRef = useRef(new Map<string, () => string>());
  const clearersRef = useRef(new Map<string, () => void>());
  const sendersRef = useRef(new Map<string, (data: string) => boolean>());
  const sentCmdIdRef = useRef<number>(0);
  const pendingRef = useRef<PendingTerminalCommand | null>(null);
  pendingRef.current = pendingCommand ?? null;
  const seqRef = useRef(1);

  const registerBuffer = useCallback(
    (id: string, getter: (() => string) | null, clearer: (() => void) | null) => {
      if (getter) buffersRef.current.set(id, getter);
      else buffersRef.current.delete(id);
      if (clearer) clearersRef.current.set(id, clearer);
      else clearersRef.current.delete(id);
    },
    [],
  );

  const registerSender = useCallback(
    (id: string, sender: ((data: string) => boolean) | null) => {
      if (sender) sendersRef.current.set(id, sender);
      else sendersRef.current.delete(id);
    },
    [],
  );

  const flushPending = useCallback(
    (targetId?: string) => {
      const pending = pendingRef.current;
      if (!pending || pending.id === sentCmdIdRef.current) return;
      const id = targetId || activeId;
      const sender = sendersRef.current.get(id);
      if (sender && sender(pending.command + "\r")) {
        sentCmdIdRef.current = pending.id;
        onCommandSent?.(pending.id);
      }
    },
    [activeId, onCommandSent],
  );

  useEffect(() => {
    if (pendingCommand && activeId) {
      flushPending(activeId);
    }
  }, [pendingCommand, activeId, flushPending]);

  useEffect(() => {
    let active = true;
    fetch("/api/terminal/shells")
      .then((r) => (r.ok ? r.json() : null))
      .then((data: { shells?: ShellOption[]; defaultCwd?: string } | null) => {
        if (!active) return;
        const list = Array.isArray(data?.shells) && data.shells.length > 0
          ? data.shells
          : [{ id: "powershell", label: "PowerShell" }];
        setShells(list);
        const firstShell = list[0].id;
        setSelectedShell(firstShell);
        const cwd = root || data?.defaultCwd || "";
        setDefaultCwd(data?.defaultCwd || "");
        const id = `term-${seqRef.current++}`;
        setTabs([{ id, title: list[0].label, shell: firstShell, cwd }]);
        setActiveId(id);
      })
      .catch(() => {
        if (!active) return;
        const id = `term-${seqRef.current++}`;
        setTabs([{ id, title: "PowerShell", shell: "powershell", cwd: root || "" }]);
        setActiveId(id);
      });
    return () => {
      active = false;
    };
  }, []);

  const addTab = (shellOverride?: string) => {
    const shellID = shellOverride || selectedShell;
    const info = shells.find((s) => s.id === shellID) || shells[0];
    const id = `term-${seqRef.current++}`;
    const label = info?.label || shellID;
    setTabs((prev) => [...prev, { id, title: label, shell: shellID, cwd: root || defaultCwd }]);
    setActiveId(id);
  };

  const closeTab = (id: string) => {
    setTabs((prev) => {
      const next = prev.filter((t) => t.id !== id);
      if (next.length === 0) {
        onClose();
        return [];
      }
      if (activeId === id) {
        setActiveId(next[next.length - 1].id);
      }
      return next;
    });
  };

  return (
    <section
      aria-label="Bottom terminal"
      style={{ height }}
      className="relative z-20 flex shrink-0 flex-col bg-[#08080b]"
    >
      {/* Top resize handle */}
      <div
        role="separator"
        aria-orientation="horizontal"
        aria-label="Resize terminal"
        onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
        onPointerMove={(e) => {
          if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
          const next = window.innerHeight - e.clientY;
          setHeight(Math.max(160, Math.min(520, next)));
        }}
        className="h-1.5 w-full shrink-0 cursor-row-resize border-t border-white/[0.09] transition-colors hover:bg-red-500/40"
      />

      {/* Flat header bar */}
      <header className="flex h-[34px] shrink-0 items-center justify-between gap-2 border-b border-white/[0.06] bg-[#0a0a0d] px-2.5 text-[11.5px]">
        <div className="flex min-w-0 items-center gap-1 overflow-x-auto">
          <TerminalIcon size={13} className="mr-1 shrink-0 text-zinc-400" />
          {tabs.map((t, idx) => {
            const isAct = t.id === activeId;
            return (
              <div
                key={t.id}
                onClick={() => setActiveId(t.id)}
                className={`group inline-flex h-[24px] shrink-0 cursor-pointer items-center gap-1.5 rounded-md px-2 text-[11px] transition-colors ${
                  isAct
                    ? "bg-white/[0.09] text-white"
                    : "text-zinc-400 hover:bg-white/[0.04] hover:text-zinc-200"
                }`}
              >
                <span className="font-medium">
                  {t.title} {tabs.length > 1 ? idx + 1 : ""}
                </span>
                <button
                  type="button"
                  aria-label={`Close ${t.title}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    closeTab(t.id);
                  }}
                  className="rounded p-0.5 text-zinc-500 hover:bg-white/[0.1] hover:text-white cursor-pointer"
                >
                  <X size={10} />
                </button>
              </div>
            );
          })}
          <button
            type="button"
            onClick={() => addTab()}
            aria-label="New terminal tab"
            title="New terminal tab"
            className="flex size-6 shrink-0 items-center justify-center rounded text-zinc-400 hover:bg-white/[0.07] hover:text-white cursor-pointer"
          >
            <Plus size={13} />
          </button>
          {workspaceName && (
            <span className="ml-1 truncate font-mono text-[10.5px] text-zinc-500">
              {workspaceName}
            </span>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {shells.length > 1 && (
            <select
              aria-label="Shell profile"
              value={selectedShell}
              onChange={(e) => {
                setSelectedShell(e.target.value);
                addTab(e.target.value);
              }}
              className="h-6 rounded border border-white/[0.08] bg-[#121216] px-1.5 text-[11px] text-zinc-300 outline-none cursor-pointer"
            >
              {shells.map((s) => (
                <option key={s.id} value={s.id} className="bg-[#121216]">
                  {s.label}
                </option>
              ))}
            </select>
          )}
          {root && (
            <button
              type="button"
              onClick={() => {
                const activeTab = tabs.find((t) => t.id === activeId);
                const escaped = root.replace(/'/g, "''");
                const cmd =
                  activeTab?.shell === "cmd"
                    ? `cd /d "${root}"`
                    : activeTab?.shell === "bash"
                      ? `cd "${root.replace(/\\/g, "/")}"`
                      : `Set-Location -LiteralPath '${escaped}'`;
                sendersRef.current.get(activeId)?.(cmd + "\r");
              }}
              title={`Jump shell to ${root}`}
              className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] text-zinc-300 hover:bg-white/[0.07] hover:text-white cursor-pointer"
            >
              <FolderOpen size={11} />
              cd project
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              const txt = buffersRef.current.get(activeId)?.() || "";
              if (txt) onAttachOutput("terminal-output.log", txt);
            }}
            title="Attach recent terminal output to chat"
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] text-zinc-300 hover:bg-white/[0.07] hover:text-white cursor-pointer"
          >
            <SendHorizontal size={11} />
            Send to chat
          </button>
          <button
            type="button"
            onClick={() => clearersRef.current.get(activeId)?.()}
            aria-label="Clear terminal"
            title="Clear"
            className="flex size-6 items-center justify-center rounded text-zinc-400 hover:bg-white/[0.07] hover:text-white cursor-pointer"
          >
            <Trash2 size={12} />
          </button>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close terminal"
            title="Close terminal"
            className="flex size-6 items-center justify-center rounded text-zinc-400 hover:bg-white/[0.07] hover:text-white cursor-pointer"
          >
            <X size={13} />
          </button>
        </div>
      </header>

      {/* Live ConPTY xterm panes */}
      <div className="min-h-0 flex-1 overflow-hidden bg-[#08080b]">
        {tabs.map((tab) => (
          <TerminalPane
            key={tab.id}
            tab={tab}
            active={tab.id === activeId}
            onRegisterBuffer={registerBuffer}
            onRegisterSender={registerSender}
            onReady={(id) => flushPending(id)}
            onChanged={onChanged}
          />
        ))}
      </div>
    </section>
  );
}
