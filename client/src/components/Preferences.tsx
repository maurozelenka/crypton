import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  Activity,
  Bot,
  Database,
  GitBranch,
  Keyboard,
  Palette,
  Plug,
  RefreshCw,
  RotateCcw,
  Search,
  Settings2,
  SlidersHorizontal,
  SquareTerminal,
  X,
} from "lucide-react";

export type SettingsPageId =
  | "general"
  | "appearance"
  | "voice"
  | "providers"
  | "models"
  | "agents"
  | "prompts"
  | "git"
  | "storage";

type PageDef = {
  id: SettingsPageId;
  group: "Workspace" | "Intelligence" | "Code & Data";
  title: string;
  description: string;
  terms: string;
  Icon: typeof Settings2;
};

const PAGES: PageDef[] = [
  {
    id: "general",
    group: "Workspace",
    title: "General",
    description: "Notifications, sidebar defaults, and confirmations.",
    terms: "notifications toast chime sound desktop alert sidebar group sort delete confirm",
    Icon: Settings2,
  },
  {
    id: "appearance",
    group: "Workspace",
    title: "Appearance",
    description: "Accent color, text size, ambient motion, and wallpaper.",
    terms: "theme accent color ember jade iris ocean rose size font wallpaper image blur opacity motion",
    Icon: Palette,
  },
  {
    id: "voice",
    group: "Workspace",
    title: "Voice & shortcuts",
    description: "Dictation language, read-aloud, and keyboard controls.",
    terms: "voice microphone dictation language speech read aloud tts keyboard shortcuts keybindings hotkeys",
    Icon: Keyboard,
  },
  {
    id: "providers",
    group: "Intelligence",
    title: "Providers",
    description: "Local engines, CLI subscriptions, and saved cloud APIs.",
    terms: "native ollama openai api key url openrouter groq deepseek grok xai lm studio claude codex gemini opencode cli subscription",
    Icon: Plug,
  },
  {
    id: "models",
    group: "Intelligence",
    title: "Models & effort",
    description: "Automatic selection, reasoning depth, temperature, and context.",
    terms: "model automatic thinking level effort fast balanced deep temperature context window tokens",
    Icon: SlidersHorizontal,
  },
  {
    id: "agents",
    group: "Intelligence",
    title: "Agents & safety",
    description: "Permissions, step limits, verification, and tool compaction.",
    terms: "agent permissions approval review auto turbo steps verify test compact specialists mcp",
    Icon: Bot,
  },
  {
    id: "prompts",
    group: "Intelligence",
    title: "Prompts",
    description: "Default instructions and reusable slash shortcuts.",
    terms: "system prompt custom instructions slash shortcuts commands templates",
    Icon: SquareTerminal,
  },
  {
    id: "git",
    group: "Code & Data",
    title: "Git & editor",
    description: "Diff layout, automatic checkpoints, and connected workspaces.",
    terms: "git diff split unified checkpoint worktree workspace folder repo branch",
    Icon: GitBranch,
  },
  {
    id: "storage",
    group: "Code & Data",
    title: "Network & storage",
    description: "Local Wi-Fi access, backups, archive cleanup, and updates.",
    terms: "lan wifi phone network backup export import json restore archive clear version update",
    Icon: Database,
  },
];

const GROUPS: PageDef["group"][] = ["Workspace", "Intelligence", "Code & Data"];

export function Preferences({
  children,
  onClose,
  onResetDefaults,
  initialPage = "general",
  version,
  notice,
}: {
  children: Record<SettingsPageId, ReactNode>;
  onClose: () => void;
  onResetDefaults?: () => void;
  initialPage?: SettingsPageId;
  version?: string;
  notice?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [page, setPage] = useState<SettingsPageId>(initialPage);

  const tokens = query.toLowerCase().trim().split(/\s+/).filter(Boolean);
  const matches = PAGES.filter((p) => {
    if (!tokens.length) return true;
    const hay = `${p.group} ${p.title} ${p.description} ${p.terms}`.toLowerCase();
    return tokens.every((word) => hay.includes(word));
  });
  const current = matches.find((p) => p.id === page) ?? matches[0];

  useEffect(() => {
    const el = ref.current!;
    el.showModal();
    if (window.innerWidth <= 760) {
      el.querySelector<HTMLButtonElement>(".prefs-x")?.focus({ preventScroll: true });
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "/" && !e.ctrlKey && !e.metaKey && !e.altKey) {
        const active = document.activeElement;
        if (
          active &&
          (active.tagName === "INPUT" || active.tagName === "TEXTAREA" || active.tagName === "SELECT")
        ) {
          return;
        }
        e.preventDefault();
        searchRef.current?.focus();
      }
    };
    el.addEventListener("keydown", onKey);
    return () => {
      el.removeEventListener("keydown", onKey);
      el.close();
    };
  }, []);

  return (
    <dialog
      ref={ref}
      aria-label="Settings"
      className="preferences"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => {
        if (event.target === ref.current) onClose();
      }}
    >
      <div className="prefs-layout">
        <aside>
          <label className="prefs-search">
            <Search size={14} />
            <input
              ref={searchRef}
              type="search"
              aria-label="Search settings"
              placeholder="Search settings"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <kbd className="prefs-kbd">/</kbd>
          </label>

          <nav aria-label="Settings sections">
            {GROUPS.map((group) => {
              const items = matches.filter((p) => p.group === group);
              if (!items.length) return null;
              return (
                <div key={group} className="prefs-group">
                  <div className="prefs-group-label">{group}</div>
                  {items.map((item) => {
                    const Icon = item.Icon;
                    const active = current?.id === item.id;
                    return (
                      <button
                        key={item.id}
                        type="button"
                        aria-current={active ? "page" : undefined}
                        onClick={() => {
                          setPage(item.id);
                          setQuery("");
                        }}
                      >
                        <Icon size={15} strokeWidth={1.75} />
                        <span>{item.title}</span>
                      </button>
                    );
                  })}
                </div>
              );
            })}
          </nav>

          <footer>
            <img src="/logo.png" width={15} height={15} alt="" />
            <span>Crypton</span>
            <span className="ml-auto font-mono text-[10.5px]">{version || "v1.2.1"}</span>
          </footer>
        </aside>

        <section>
          <header className="prefs-topbar">
            {current ? (
              <div className="min-w-0">
                <div className="prefs-breadcrumb">
                  <span>Settings</span>
                  <span className="prefs-sep">/</span>
                  <strong>{current.title}</strong>
                </div>
                <p>{current.description}</p>
              </div>
            ) : (
              <div>
                <div className="prefs-breadcrumb">
                  <span>Settings</span>
                  <span className="prefs-sep">/</span>
                  <strong>No matches</strong>
                </div>
              </div>
            )}

            <div className="prefs-top-actions">
              {onResetDefaults && (
                <button
                  type="button"
                  className="prefs-reset"
                  onClick={() => {
                    if (window.confirm("Restore default workspace preferences? Conversations and API keys are kept.")) {
                      onResetDefaults();
                    }
                  }}
                >
                  <RotateCcw size={12.5} />
                  <span>Reset defaults</span>
                </button>
              )}
              <button
                type="button"
                className="prefs-x"
                aria-label="Close settings"
                onClick={onClose}
              >
                <X size={16} />
              </button>
            </div>
          </header>

          {current ? (
            <div className="prefs-body">
              {children[current.id]}
            </div>
          ) : (
            <div className="prefs-body">
              <div className="py-8 text-center">
                <p>No settings match &ldquo;{query}&rdquo;.</p>
                <button
                  type="button"
                  className="mt-3 text-[12.5px] text-[var(--accent)] underline underline-offset-2"
                  onClick={() => setQuery("")}
                >
                  Clear search
                </button>
              </div>
            </div>
          )}

          <footer>
            <span role="status">
              <span className="prefs-status-dot" aria-hidden="true" />
              {notice || "Saved automatically"}
            </span>
            <button type="button" className="prefs-done" onClick={onClose}>
              Done
            </button>
          </footer>
        </section>
      </div>
    </dialog>
  );
}

export type LiveHardware = {
  totalRamGb?: number;
  freeRamGb?: number;
  vramGb?: number;
  freeVramGb?: number;
  gpuName?: string;
  cpus?: number;
  inference?: {
    model: string;
    device: string;
    gpu: string;
    layers: string;
    shortIdle?: boolean;
    threads: number;
    context: number;
    tight: boolean;
    recovery: boolean;
  };
};

function Meter({
  label,
  total,
  free,
}: {
  label: string;
  total?: number;
  free?: number;
}) {
  if (!total) return null;
  const known = typeof free === "number" && free >= 0;
  const used = known ? Math.max(0, total - free) : 0;
  return (
    <div className="memory-meter">
      <div>
        {label}
        <span>
          {known ? used.toFixed(1) + " / " : ""}
          {total} GB
        </span>
      </div>
      {known && (
        <meter
          aria-label={label + " in use"}
          min={0}
          max={total}
          value={used}
        />
      )}
    </div>
  );
}

export function RuntimePanel() {
  const [data, setData] = useState<LiveHardware>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [revision, refresh] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    async function read() {
      try {
        const response = await fetch("/api/hardware", {
          signal: controller.signal,
        });
        if (!response.ok) throw Error();
        setData(await response.json());
        setError((previous) => (previous === "Hardware information unavailable." ? "" : previous));
      } catch {
        if (!controller.signal.aborted) setError("Hardware information unavailable.");
      } finally {
        if (!controller.signal.aborted) timer = window.setTimeout(read, 5000);
      }
    }
    void read();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [revision]);
  async function unload() {
    setBusy(true);
    setError("");
    try {
      const result = await fetch("/api/engine/unload", { method: "POST" });
      if (!result.ok) {
        throw Error(
          result.status === 409
            ? "Finish the current generation first."
            : "Unable to unload the model.",
        );
      }
      refresh((v) => v + 1);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const plan = data?.inference;
  return (
    <div className="runtime-panel">
      <div className="runtime-title">
        <Activity size={15} />
        System resources
        <button
          type="button"
          title="Refresh resources"
          aria-label="Refresh resources"
          onClick={() => {
            setError("");
            refresh((v) => v + 1);
          }}
        >
          <RefreshCw size={13} />
        </button>
      </div>
      {data && (
        <>
          <p>
            {[
              plan?.gpu || data.gpuName,
              data.cpus && data.cpus + " logical CPUs",
            ]
              .filter(Boolean)
              .join(" · ")}
          </p>
          <div className="memory-grid">
            <Meter label="RAM" total={data.totalRamGb} free={data.freeRamGb || undefined} />
            <Meter label="VRAM" total={data.vramGb} free={data.freeVramGb || undefined} />
          </div>
          {plan?.model ? (
            <>
              <div className="runtime-model">
                <strong title={plan.model}>{plan.model.split("/").pop()}</strong>
                <button type="button" disabled={busy} onClick={unload}>
                  {busy ? "Unloading…" : "Unload model"}
                </button>
              </div>
              <p>
                {plan.device === "none" ? "CPU" : plan.device + " · GPU layers " + plan.layers} ·{" "}
                {plan.context} tokens · {plan.threads} threads
              </p>
              {plan.tight && (
                <p>
                  {plan.shortIdle
                    ? "Low RAM · Model unloads after 90 seconds of inactivity"
                    : "Memory-saving mode active"}
                </p>
              )}
              {plan.recovery && <p>Running with recovery settings</p>}
            </>
          ) : (
            <p>Native engine idle</p>
          )}
        </>
      )}
      {error ? <p role="alert">{error}</p> : !data && <p>Reading hardware…</p>}
    </div>
  );
}
