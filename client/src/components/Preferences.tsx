import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  Activity,
  Check,
  ChevronRight,
  Cpu,
  Database,
  Keyboard,
  Palette,
  RefreshCw,
  Search,
  SlidersHorizontal,
  SquareTerminal,
  X,
} from "lucide-react";

const pages = [
  [
    "engine",
    "Inference",
    Cpu,
    "Choose how Crypton runs your models.",
    "gpu ram memory hardware model automatic native ollama openai api key url provider groq lm studio router unload vram",
  ],
  [
    "generation",
    "Generation",
    SlidersHorizontal,
    "Tune how the model responds.",
    "temperature context tokens window effort",
  ],
  [
    "appearance",
    "Appearance",
    Palette,
    "Make the workspace yours.",
    "theme accent size wallpaper image font blur sound chime color text background",
  ],
  [
    "prompts",
    "Instructions",
    SquareTerminal,
    "Set defaults and create reusable shortcuts.",
    "system custom prompt slash shortcuts commands",
  ],
  [
    "storage",
    "Data & backups",
    Database,
    "Manage conversations and saved prompts.",
    "archive history import export backup restore chats",
  ],
  [
    "about",
    "About & shortcuts",
    Keyboard,
    "Version information and keyboard controls.",
    "update version keyboard keys command palette",
  ],
] as const;
type Page = (typeof pages)[number][0];

export function Preferences({
  children,
  onClose,
  version,
  notice,
}: {
  children: Record<Page, ReactNode>;
  onClose: () => void;
  version?: string;
  notice?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const [query, search] = useState("");
  const [page, select] = useState<Page>("engine");
  const matches = pages.filter(([, title, , description, terms]) =>
    query
      .toLowerCase()
      .trim()
      .split(/\s+/)
      .every((word) =>
        (title + " " + description + " " + terms).toLowerCase().includes(word),
      ),
  );
  const current = matches.find(([key]) => key === page) ?? matches[0];
  useEffect(() => {
    const el = ref.current!;
    el.showModal();
    if (window.innerWidth <= 760)
      el.querySelector<HTMLButtonElement>(".prefs-x")?.focus({
        preventScroll: true,
      });
    return () => el.close();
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
          <h2>Settings</h2>
          <label className="prefs-search">
            <Search size={15} />
            <input
              autoFocus={window.innerWidth > 760}
              type="search"
              aria-label="Search settings"
              placeholder="Search settings"
              value={query}
              onChange={(e) => search(e.target.value)}
            />
          </label>
          <nav aria-label="Settings sections">
            {matches.map(([key, title, Icon]) => (
              <button
                key={key}
                aria-current={current?.[0] === key ? "page" : undefined}
                onClick={() => {
                  select(key);
                  search("");
                }}
              >
                <Icon size={16} />
                {title}
                {current?.[0] === key && (
                  <ChevronRight className="ml-auto" size={14} />
                )}
              </button>
            ))}
          </nav>
          <footer>
            <img src="/logo.png" width={17} alt="" /> Crypton{" "}
            <span>{version}</span>
          </footer>
        </aside>
        <section>
          <button
            className="prefs-x"
            aria-label="Close settings"
            onClick={onClose}
          >
            <X size={18} />
          </button>
          {current ? (
            <>
              <header>
                <h2>{current[1]}</h2>
                <p>{current[3]}</p>
              </header>
              <div className="prefs-body" key={current[0]}>
                {children[current[0]]}
              </div>
            </>
          ) : (
            <header>
              <h2>No settings found</h2>
              <button className="mt-4 underline" onClick={() => search("")}>
                Clear search
              </button>
            </header>
          )}
          <footer>
            <span role="status">
              <Check size={14} />
              {notice || "Changes apply immediately"}
            </span>
            <button className="prefs-done" onClick={onClose}>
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
        setError(previous => previous === "Hardware information unavailable." ? "" : previous);
      } catch {
        if (!controller.signal.aborted)
          setError("Hardware information unavailable.");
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
      if (!result.ok)
        throw Error(
          result.status === 409
            ? "Finish the current generation first."
            : "Unable to unload the model.",
        );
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
        <Activity size={17} />
        System resources
        <button
          title="Refresh resources"
          aria-label="Refresh resources"
          onClick={() => {
            setError("");
            refresh((v) => v + 1);
          }}
        >
          <RefreshCw size={14} />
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
            <Meter
              label="RAM"
              total={data.totalRamGb}
              free={data.freeRamGb || undefined}
            />
            <Meter
              label="VRAM"
              total={data.vramGb}
              free={data.freeVramGb || undefined}
            />
          </div>
          {plan?.model ? (
            <>
              <div className="runtime-model">
                <strong title={plan.model}>
                  {plan.model.split("/").pop()}
                </strong>
                <button disabled={busy} onClick={unload}>
                  {busy ? "Unloading…" : "Unload model"}
                </button>
              </div>
              <p>
                {plan.device === "none"
                  ? "CPU"
                  : plan.device + " · GPU layers " + plan.layers}{" "}
                · {plan.context} tokens · {plan.threads} threads
              </p>
              {plan.tight && <p>{plan.shortIdle ? "Low RAM · Model unloads after 90 seconds of inactivity" : "Memory-saving mode active"}</p>}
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
