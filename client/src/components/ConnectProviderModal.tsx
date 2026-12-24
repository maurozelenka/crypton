import { useEffect, useRef, useState } from "react";
import {
  Check,
  Cloud,
  Copy,
  ExternalLink,
  Eye,
  EyeOff,
  Loader2,
  RefreshCw,
  Sparkles,
  Terminal,
  X,
} from "lucide-react";
import AntigravityColor from "@lobehub/icons/es/Antigravity/components/Color";
import ClaudeColor from "@lobehub/icons/es/Claude/components/Color";
import DeepSeekColor from "@lobehub/icons/es/DeepSeek/components/Color";
import GeminiColor from "@lobehub/icons/es/Gemini/components/Color";
import GrokMono from "@lobehub/icons/es/Grok/components/Mono";
import GroqMono from "@lobehub/icons/es/Groq/components/Mono";
import LmStudioMono from "@lobehub/icons/es/LmStudio/components/Mono";
import OllamaMono from "@lobehub/icons/es/Ollama/components/Mono";
import OpenAIMono from "@lobehub/icons/es/OpenAI/components/Mono";
import OpenRouterMono from "@lobehub/icons/es/OpenRouter/components/Mono";
import type { CLIProviderInfo, ProviderKind, ProviderProfile } from "@/chat/types";
import { cn } from "@/lib/utils";
import KeyReveal from "@/components/KeyReveal";

type OptionKind = "cli" | "api" | "local";

type ProviderOption = {
  id: string;
  label: string;
  subtitle: string;
  kind: OptionKind;
  family: string;
  cliId?: CLIProviderInfo["id"];
  localProvider?: "native" | "ollama";
  baseUrl?: string;
  needsKey?: boolean;
};

const PROVIDER_OPTIONS: ProviderOption[] = [
  // CLI Subscriptions
  { id: "antigravity-cli", label: "Antigravity", subtitle: "Google Antigravity CLI", kind: "cli", family: "antigravity", cliId: "antigravity-cli" },
  { id: "codex-cli", label: "Codex", subtitle: "OpenAI CLI subscription", kind: "cli", family: "openai", cliId: "codex-cli" },
  { id: "claude-cli", label: "Claude Code", subtitle: "Anthropic CLI subscription", kind: "cli", family: "claude", cliId: "claude-cli" },
  { id: "opencode-cli", label: "OpenCode", subtitle: "Local OpenCode CLI agent", kind: "cli", family: "opencode", cliId: "opencode-cli" },
  // Cloud & Open-source APIs
  { id: "openrouter", label: "OpenRouter", subtitle: "Multi-model gateway", kind: "api", family: "openrouter", baseUrl: "https://openrouter.ai/api/v1", needsKey: true },
  { id: "openai-api", label: "OpenAI", subtitle: "GPT & reasoning API", kind: "api", family: "openai", baseUrl: "https://api.openai.com/v1", needsKey: true },
  { id: "deepseek-api", label: "DeepSeek", subtitle: "DeepSeek V3 / R1 API", kind: "api", family: "deepseek", baseUrl: "https://api.deepseek.com/v1", needsKey: true },
  { id: "groq-api", label: "Groq", subtitle: "Ultra-fast inference API", kind: "api", family: "groq", baseUrl: "https://api.groq.com/openai/v1", needsKey: true },
  { id: "xai-api", label: "xAI / Grok", subtitle: "Grok OpenAI-compatible API", kind: "api", family: "grok", baseUrl: "https://api.x.ai/v1", needsKey: true },
  { id: "gemini-api", label: "Gemini API", subtitle: "Google AI Studio key", kind: "api", family: "gemini", baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai", needsKey: true },
  { id: "openuncensored", label: "OpenUncensored", subtitle: "Uncensored cloud API", kind: "api", family: "generic", baseUrl: "https://api.openuncensored.com/v1", needsKey: true },
  { id: "lmstudio", label: "LM Studio", subtitle: "Local OpenAI server", kind: "api", family: "lmstudio", baseUrl: "http://127.0.0.1:1234/v1", needsKey: false },
  { id: "custom-api", label: "Custom API", subtitle: "Any /v1 compatible URL", kind: "api", family: "generic", baseUrl: "", needsKey: false },
  // Local Engines
  { id: "native", label: "Crypton Native", subtitle: "Built-in llama.cpp GGUF", kind: "local", family: "native", localProvider: "native" },
  { id: "ollama", label: "Ollama", subtitle: "127.0.0.1:11434 runtime", kind: "local", family: "ollama", localProvider: "ollama" },
];

export function AntigravityLogo({ size = 16, className }: { size?: number; className?: string }) {
  return <AntigravityColor size={size} className={cn("shrink-0", className)} />;
}

export function ProviderBrandLogo({ family, size = 16 }: { family: string; size?: number }) {
  if (family === "antigravity") return <AntigravityLogo size={size} />;
  if (family === "claude") return <ClaudeColor size={size} className="shrink-0" />;
  if (family === "gemini") return <GeminiColor size={size} className="shrink-0" />;
  if (family === "deepseek") return <DeepSeekColor size={size} className="shrink-0" />;
  if (family === "openai") return <OpenAIMono size={size} className="shrink-0 text-zinc-100" />;
  if (family === "openrouter") return <OpenRouterMono size={size} className="shrink-0 text-zinc-200" />;
  if (family === "groq") return <GroqMono size={size} className="shrink-0 text-zinc-200" />;
  if (family === "grok") return <GrokMono size={size} className="shrink-0 text-zinc-100" />;
  if (family === "lmstudio") return <LmStudioMono size={size} className="shrink-0 text-zinc-200" />;
  if (family === "ollama") return <OllamaMono size={size} className="shrink-0 text-zinc-200" />;
  if (family === "opencode") return <Terminal size={size} className="shrink-0 text-zinc-200" strokeWidth={1.8} />;
  if (family === "native") return <img src="/logo.png" width={size} height={size} alt="" className="shrink-0 object-contain" />;
  if (family === "generic") return <Sparkles size={size} className="shrink-0 text-zinc-300" strokeWidth={1.75} />;
  return <Cloud size={size} className="shrink-0 text-zinc-300" strokeWidth={1.75} />;
}

export function ConnectProviderModal({
  open,
  hostname,
  cliProviders,
  cliPaths,
  initialProviderId,
  initialProfile,
  initialStep,
  onClose,
  onRefreshCLI,
  onSaveCLIPath,
  onRunInTerminal,
  onSaveProfile,
  onActivateProvider,
  onOpenCatalog,
}: {
  open: boolean;
  hostname?: string;
  cliProviders: CLIProviderInfo[];
  cliPaths: Record<string, string>;
  initialProviderId?: string;
  initialProfile?: ProviderProfile | null;
  initialStep?: 1 | 2 | 3;
  onClose: () => void;
  onRefreshCLI: () => Promise<CLIProviderInfo[] | null>;
  onSaveCLIPath: (cliId: string, path: string) => void;
  onRunInTerminal: (command: string) => void;
  onSaveProfile: (profile: ProviderProfile) => void;
  onActivateProvider: (opts: {
    provider: ProviderKind;
    model?: string;
    baseUrl?: string;
    apiKey?: string;
  }) => void;
  onOpenCatalog: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [selectedId, setSelectedId] = useState<string>("codex-cli");
  const [label, setLabel] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [showKey, setShowKey] = useState(false);
  const [customBinPath, setCustomBinPath] = useState("");
  const [testing, setTesting] = useState(false);
  const [testError, setTestError] = useState("");
  const [discoveredModels, setDiscoveredModels] = useState<string[]>([]);
  const [chosenModel, setChosenModel] = useState("");
  const [copiedKey, setCopiedKey] = useState("");
  const [waitingBrowserLogin, setWaitingBrowserLogin] = useState(false);
  const [showAllLocal, setShowAllLocal] = useState(true);

  const selected = PROVIDER_OPTIONS.find((p) => p.id === selectedId) ?? PROVIDER_OPTIONS[0];
  const selectedCLI = selected.cliId ? cliProviders.find((c) => c.id === selected.cliId) : undefined;

  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    if (open) {
      if (!dialog.open) dialog.showModal();
      setTestError("");
      setWaitingBrowserLogin(false);
      setDiscoveredModels([]);
      setChosenModel("");
      if (initialProfile) {
        const match = PROVIDER_OPTIONS.find((p) => p.baseUrl && p.baseUrl === initialProfile.baseUrl);
        setSelectedId(match?.id || "custom-api");
        setLabel(initialProfile.label);
        setBaseUrl(initialProfile.baseUrl);
        setApiKey(initialProfile.apiKey);
        setStep(initialStep ?? 2);
      } else {
        const initId = initialProviderId || "codex-cli";
        const opt = PROVIDER_OPTIONS.find((p) => p.id === initId) ?? PROVIDER_OPTIONS[0];
        setSelectedId(opt.id);
        setLabel(opt.label);
        setBaseUrl(opt.baseUrl || "");
        setApiKey("");
        setCustomBinPath(opt.cliId ? cliPaths[opt.cliId] || "" : "");
        setStep(initialStep ?? 1);
      }
    } else if (dialog.open) {
      dialog.close();
    }
  }, [open, initialProviderId, initialProfile, initialStep]);

  useEffect(() => {
    if (step !== 2) return;
    if (selected.kind === "cli" && selected.cliId) {
      setCustomBinPath(cliPaths[selected.cliId] || "");
    } else if (selected.kind === "api" && !initialProfile) {
      setLabel((prev) => prev || selected.label);
      setBaseUrl((prev) => prev || selected.baseUrl || "");
    }
  }, [step, selectedId]);

  useEffect(() => {
    if (!open || !waitingBrowserLogin || !selected.cliId) return;
    const cliId = selected.cliId;
    const timer = window.setInterval(async () => {
      const list = await onRefreshCLI();
      const updated = list?.find((c) => c.id === cliId);
      if (updated?.authenticated) {
        setWaitingBrowserLogin(false);
        setStep(3);
      }
    }, 2000);
    return () => window.clearInterval(timer);
  }, [open, waitingBrowserLogin, selected.cliId]);

  if (!open) return null;

  const startBrowserLogin = async (cliId: CLIProviderInfo["id"]) => {
    setTestError("");
    setWaitingBrowserLogin(true);
    try {
      const res = await fetch("/api/cli-providers/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ provider: cliId, cliPaths }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setWaitingBrowserLogin(false);
        setTestError(String(data.error || "Could not launch browser sign-in."));
      }
    } catch {
      setWaitingBrowserLogin(false);
      setTestError("Could not reach Crypton server to start browser sign-in.");
    }
  };

  const chooseOption = (opt: ProviderOption) => {
    setSelectedId(opt.id);
    setLabel(opt.label);
    setBaseUrl(opt.baseUrl || "");
    setTestError("");
    setDiscoveredModels([]);
    setChosenModel("");
    if (opt.cliId) setCustomBinPath(cliPaths[opt.cliId] || "");
  };

  const copyText = (key: string, text: string) => {
    void navigator.clipboard.writeText(text);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey((c) => (c === key ? "" : c)), 1400);
  };

  const testApiConnection = async () => {
    const cleanUrl = baseUrl.trim().replace(/\/+$/, "");
    if (!/^https?:\/\//i.test(cleanUrl)) {
      setTestError("Enter a valid http:// or https:// base URL.");
      return;
    }
    setTesting(true);
    setTestError("");
    try {
      const res = await fetch("/api/openai/models", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ baseUrl: cleanUrl, apiKey: apiKey.trim() }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setTestError(String(data.error || `Connection failed (${res.status})`));
        return;
      }
      const list = Array.isArray(data.models)
        ? data.models.map((m: { name?: string }) => String(m.name || "")).filter(Boolean)
        : [];
      setDiscoveredModels(list);
      setChosenModel(list[0] || "");
      const profile: ProviderProfile = {
        id: initialProfile?.id || `${selected.id}-${Date.now().toString(36)}`,
        label: label.trim() || selected.label,
        provider: "openai",
        baseUrl: cleanUrl,
        apiKey: apiKey.trim(),
        family: selected.family,
        modelCount: list.length,
        connectedAt: Date.now(),
      };
      onSaveProfile(profile);
      setStep(3);
    } catch {
      setTestError("Could not reach the provider endpoint.");
    } finally {
      setTesting(false);
    }
  };

  const testLocalConnection = async (localProv: "native" | "ollama") => {
    setTesting(true);
    setTestError("");
    try {
      const url = localProv === "native" ? "/api/models?provider=native" : "/api/models";
      const res = await fetch(url);
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setTestError(String(data.error || `${selected.label} is not available.`));
        return;
      }
      const list = Array.isArray(data.models)
        ? data.models.map((m: { name?: string }) => String(m.name || "")).filter(Boolean)
        : [];
      setDiscoveredModels(list);
      setChosenModel(list[0] || "");
      setStep(3);
    } catch {
      setTestError(`Could not reach ${selected.label}.`);
    } finally {
      setTesting(false);
    }
  };

  const primaryStep1Label =
    selected.kind === "cli"
      ? `Continue with ${selected.label}`
      : selected.kind === "local"
        ? `Check ${selected.label}`
        : `Connect ${selected.label}`;

  const cliList = PROVIDER_OPTIONS.filter((p) => p.kind === "cli");
  const apiList = PROVIDER_OPTIONS.filter((p) => p.kind === "api");
  const localList = PROVIDER_OPTIONS.filter((p) => p.kind === "local");

  return (
    <dialog
      ref={ref}
      aria-label="Connect provider"
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === ref.current) onClose();
      }}
      className="fixed inset-0 m-auto w-[min(640px,calc(100vw-24px))] max-h-[88dvh] overflow-hidden rounded-2xl border border-white/[0.11] bg-[#0c0c0f] p-0 text-zinc-100 shadow-[0_32px_90px_-16px_rgba(0,0,0,0.95)] backdrop:bg-black/75 backdrop:backdrop-blur-sm"
    >
      <div className="flex max-h-[88dvh] flex-col">
        {/* Header */}
        <header className="flex flex-none items-start justify-between gap-4 border-b border-white/[0.08] px-6 py-4">
          <div className="min-w-0">
            <h2 className="text-[17px] font-semibold tracking-tight text-white">
              Connect provider
            </h2>
            <p className="mt-0.5 text-[12px] text-zinc-400">
              Add a subscription CLI, cloud API, or local engine
              {hostname ? <span className="text-zinc-300"> on {hostname}</span> : ""}.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close connect provider"
            className="flex size-7 shrink-0 items-center justify-center rounded-md text-zinc-400 hover:bg-white/[0.08] hover:text-white cursor-pointer"
          >
            <X size={16} />
          </button>
        </header>

        {/* Clean 3-step hairline rail */}
        <div className="flex flex-none items-center gap-2 border-b border-white/[0.07] bg-[#09090c] px-6 py-2.5 text-[12px]">
          {(
            [
              [1, "Provider"],
              [2, "Connect"],
              [3, "Ready"],
            ] as const
          ).map(([n, title], idx) => {
            const active = step === n;
            const done = step > n;
            return (
              <div key={n} className="flex items-center gap-2">
                {idx > 0 && <span className="mx-1 h-px w-6 bg-white/[0.1]" aria-hidden="true" />}
                <button
                  type="button"
                  disabled={n === 3 && step < 3}
                  onClick={() => {
                    if (n < step) setStep(n);
                  }}
                  className={cn(
                    "inline-flex items-center gap-2 rounded-full px-2 py-0.5 transition-colors cursor-pointer disabled:cursor-default",
                    active ? "text-white font-medium" : done ? "text-zinc-300" : "text-zinc-500",
                  )}
                >
                  <span
                    className={cn(
                      "flex size-5 items-center justify-center rounded-full border text-[11px] tabular-nums",
                      active
                        ? "border-[var(--accent)] bg-[var(--accent)]/15 text-[var(--accent)]"
                        : done
                          ? "border-emerald-500/40 bg-emerald-500/15 text-emerald-300"
                          : "border-white/[0.12] text-zinc-500",
                    )}
                  >
                    {done ? <Check size={11} /> : n}
                  </span>
                  {title}
                </button>
              </div>
            );
          })}
        </div>

        {/* Body */}
        <div className="min-h-0 flex-1 overflow-y-auto px-6 py-5">
          {step === 1 && (
            <div className="space-y-5">
              <div>
                <div className="mb-2 text-[10.5px] font-medium uppercase tracking-wider text-zinc-500">
                  CLI Subscriptions
                </div>
                <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                  {cliList.map((opt) => {
                    const active = selectedId === opt.id;
                    const info = opt.cliId ? cliProviders.find((c) => c.id === opt.cliId) : undefined;
                    return (
                      <button
                        key={opt.id}
                        type="button"
                        onClick={() => chooseOption(opt)}
                        className={cn(
                          "flex items-center gap-3 rounded-lg border px-3 py-2.5 text-left transition-colors cursor-pointer",
                          active
                            ? "border-[var(--accent)] bg-[var(--accent)]/[0.08] text-white"
                            : "border-white/[0.07] bg-transparent text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.03]",
                        )}
                      >
                        <ProviderBrandLogo family={opt.family} size={17} />
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5 text-[13px] font-medium">
                            <span className="truncate">{opt.label}</span>
                            {info?.installed && (
                              <span
                                className="size-1.5 shrink-0 rounded-full bg-emerald-400"
                                title={info.authenticated ? "Installed & signed in" : "Installed"}
                              />
                            )}
                          </div>
                          <div className="truncate text-[11px] text-zinc-500">{opt.subtitle}</div>
                        </div>
                        {active && (
                          <span className="flex size-4 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] text-black">
                            <Check size={11} strokeWidth={3} />
                          </span>
                        )}
                      </button>
                    );
                  })}
                </div>
              </div>

              <div>
                <div className="mb-2 text-[10.5px] font-medium uppercase tracking-wider text-zinc-500">
                  Cloud &amp; Compatible APIs
                </div>
                <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                  {apiList.map((opt) => {
                    const active = selectedId === opt.id;
                    return (
                      <button
                        key={opt.id}
                        type="button"
                        onClick={() => chooseOption(opt)}
                        className={cn(
                          "flex items-center gap-3 rounded-lg border px-3 py-2.5 text-left transition-colors cursor-pointer",
                          active
                            ? "border-[var(--accent)] bg-[var(--accent)]/[0.08] text-white"
                            : "border-white/[0.07] bg-transparent text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.03]",
                        )}
                      >
                        <ProviderBrandLogo family={opt.family} size={17} />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[13px] font-medium">{opt.label}</div>
                          <div className="truncate text-[11px] text-zinc-500">{opt.subtitle}</div>
                        </div>
                        {active && (
                          <span className="flex size-4 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] text-black">
                            <Check size={11} strokeWidth={3} />
                          </span>
                        )}
                      </button>
                    );
                  })}
                </div>
              </div>

              <div>
                <button
                  type="button"
                  onClick={() => setShowAllLocal((v) => !v)}
                  className="mb-2 text-[10.5px] font-medium uppercase tracking-wider text-zinc-500 hover:text-zinc-300 cursor-pointer"
                >
                  Local Engines {showAllLocal ? "−" : "+"}
                </button>
                {showAllLocal && (
                  <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                    {localList.map((opt) => {
                      const active = selectedId === opt.id;
                      return (
                        <button
                          key={opt.id}
                          type="button"
                          onClick={() => chooseOption(opt)}
                          className={cn(
                            "flex items-center gap-3 rounded-lg border px-3 py-2.5 text-left transition-colors cursor-pointer",
                            active
                              ? "border-[var(--accent)] bg-[var(--accent)]/[0.08] text-white"
                              : "border-white/[0.07] bg-transparent text-zinc-200 hover:border-white/[0.15] hover:bg-white/[0.03]",
                          )}
                        >
                          <ProviderBrandLogo family={opt.family} size={17} />
                          <div className="min-w-0 flex-1">
                            <div className="truncate text-[13px] font-medium">{opt.label}</div>
                            <div className="truncate text-[11px] text-zinc-500">{opt.subtitle}</div>
                          </div>
                          {active && (
                            <span className="flex size-4 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] text-black">
                              <Check size={11} strokeWidth={3} />
                            </span>
                          )}
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>
          )}

          {step === 2 && selected.kind === "cli" && selectedCLI && (
            <div className="space-y-4">
              <div className="flex items-center justify-between border-b border-white/[0.08] pb-3">
                <div className="flex items-center gap-2.5">
                  <ProviderBrandLogo family={selected.family} size={20} />
                  <div>
                    <div className="text-[14px] font-semibold text-white">{selectedCLI.name}</div>
                    <div className="text-[11.5px] text-zinc-400">
                      {selectedCLI.installed
                        ? selectedCLI.authenticated
                          ? `Ready · ${selectedCLI.authDetail || "Authenticated"}`
                          : "Installed · Sign in required"
                        : "CLI not detected on this PC"}
                    </div>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => void onRefreshCLI()}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] px-2.5 py-1 text-[11.5px] text-zinc-200 hover:bg-white/[0.07] cursor-pointer"
                >
                  <RefreshCw size={12} />
                  Re-check
                </button>
              </div>

              {selectedCLI.installed ? (
                <div className="space-y-3 text-[12.5px]">
                  <div className="flex items-center justify-between border-b border-white/[0.06] pb-2.5">
                    <span className="text-zinc-400">Binary path</span>
                    <code className="max-w-[340px] truncate font-mono text-[11px] text-zinc-200">
                      {selectedCLI.path || selectedCLI.cli}
                    </code>
                  </div>
                  <div className="flex flex-wrap items-center gap-2 pt-1">
                    {(selectedCLI.id === "antigravity-cli" ||
                      selectedCLI.id === "codex-cli" ||
                      selectedCLI.id === "claude-cli") && (
                      <button
                        type="button"
                        disabled={waitingBrowserLogin}
                        onClick={() => void startBrowserLogin(selectedCLI.id)}
                        className="inline-flex items-center gap-1.5 rounded-lg bg-[var(--accent)] px-3.5 py-1.5 text-[12px] font-semibold text-black hover:opacity-90 disabled:opacity-60 cursor-pointer"
                      >
                        {waitingBrowserLogin ? (
                          <Loader2 size={13} className="animate-spin" />
                        ) : (
                          <ExternalLink size={13} />
                        )}
                        {waitingBrowserLogin
                          ? "Waiting for browser sign-in..."
                          : selectedCLI.authenticated
                            ? `Re-authenticate in browser`
                            : `Sign in to ${selectedCLI.name} in browser`}
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => {
                        const codeCmd =
                          selectedCLI.id === "antigravity-cli"
                            ? "agy login --no-browser"
                            : selectedCLI.id === "codex-cli"
                              ? "codex login --device-auth"
                              : selectedCLI.loginHint;
                        onRunInTerminal(codeCmd);
                        onClose();
                      }}
                      className={cn(
                        "inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-[12px] cursor-pointer",
                        selectedCLI.id === "antigravity-cli" ||
                          selectedCLI.id === "codex-cli" ||
                          selectedCLI.id === "claude-cli"
                          ? "border border-white/[0.1] text-zinc-200 hover:bg-white/[0.06]"
                          : "bg-[var(--accent)] font-semibold text-black hover:opacity-90",
                      )}
                    >
                      <Terminal size={13} />
                      {selectedCLI.id === "antigravity-cli" || selectedCLI.id === "codex-cli"
                        ? "Sign in with code (terminal)"
                        : `Sign in in terminal (${selectedCLI.loginHint})`}
                    </button>
                    <button
                      type="button"
                      onClick={() => copyText("login", selectedCLI.loginHint)}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] px-3 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.06] cursor-pointer"
                    >
                      {copiedKey === "login" ? <Check size={13} className="text-emerald-400" /> : <Copy size={13} />}
                      {copiedKey === "login" ? "Copied" : "Copy command"}
                    </button>
                  </div>
                  {testError && <div className="text-[12px] text-red-400">{testError}</div>}
                </div>
              ) : (
                <div className="space-y-3 text-[12.5px]">
                  <p className="text-zinc-400">
                    Install the official <code className="text-zinc-200">{selectedCLI.cli}</code> CLI to use your subscription directly inside Crypton:
                  </p>
                  <div className="flex items-center gap-2 rounded-lg border border-white/[0.08] bg-black/50 px-3 py-2 font-mono text-[11.5px] text-zinc-200">
                    <span className="min-w-0 flex-1 truncate">{selectedCLI.installCmd}</span>
                    <button
                      type="button"
                      onClick={() => copyText("install", selectedCLI.installCmd)}
                      className="shrink-0 text-zinc-400 hover:text-white cursor-pointer"
                      aria-label="Copy install command"
                    >
                      {copiedKey === "install" ? <Check size={13} className="text-emerald-400" /> : <Copy size={13} />}
                    </button>
                  </div>
                  <button
                    type="button"
                    onClick={() => {
                      onRunInTerminal(selectedCLI.installCmd);
                      onClose();
                    }}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-[var(--accent)] px-3.5 py-1.5 text-[12px] font-semibold text-black hover:opacity-90 cursor-pointer"
                  >
                    <Terminal size={13} />
                    Install CLI in terminal
                  </button>
                </div>
              )}

              <div className="space-y-1.5 border-t border-white/[0.07] pt-3">
                <label className="block text-[11.5px] text-zinc-400">
                  Custom binary path (optional)
                </label>
                <div className="flex gap-2">
                  <input
                    type="text"
                    value={customBinPath}
                    onChange={(e) => setCustomBinPath(e.target.value)}
                    placeholder={`Auto-detect (${selectedCLI.cli})`}
                    className="min-w-0 flex-1 rounded-lg border border-white/[0.1] bg-black/50 px-3 py-1.5 font-mono text-[12px] text-zinc-100 outline-none focus:border-[var(--accent)]"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      onSaveCLIPath(selectedCLI.id, customBinPath.trim());
                      void onRefreshCLI();
                    }}
                    className="rounded-lg border border-white/[0.1] px-3 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.07] cursor-pointer"
                  >
                    Save
                  </button>
                </div>
              </div>
            </div>
          )}

          {step === 2 && selected.kind === "api" && (
            <div className="space-y-4">
              <div className="flex items-center gap-2.5 border-b border-white/[0.08] pb-3">
                <ProviderBrandLogo family={selected.family} size={20} />
                <div>
                  <div className="text-[14px] font-semibold text-white">{selected.label}</div>
                  <div className="text-[11.5px] text-zinc-400">
                    OpenAI-compatible endpoint · keys stay on this PC
                  </div>
                </div>
              </div>

              <label className="block space-y-1.5">
                <span className="text-[12px] text-zinc-300">Display name</span>
                <input
                  type="text"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder={selected.label}
                  className="w-full rounded-lg border border-white/[0.1] bg-black/50 px-3 py-2 text-[13px] text-white outline-none focus:border-[var(--accent)]"
                />
              </label>

              <label className="block space-y-1.5">
                <span className="text-[12px] text-zinc-300">Base URL</span>
                <input
                  type="text"
                  value={baseUrl}
                  onChange={(e) => setBaseUrl(e.target.value)}
                  placeholder="https://openrouter.ai/api/v1"
                  className="w-full rounded-lg border border-white/[0.1] bg-black/50 px-3 py-2 font-mono text-[12px] text-white outline-none focus:border-[var(--accent)]"
                />
              </label>

              <label className="block space-y-1.5">
                <span className="text-[12px] text-zinc-300">
                  API key {selected.needsKey ? "" : "(optional for local servers)"}
                </span>
                <div className="flex items-center gap-2">
                  <input
                    type={showKey ? "text" : "password"}
                    value={apiKey}
                    onChange={(e) => setApiKey(e.target.value)}
                    placeholder="sk-..."
                    className="min-w-0 flex-1 rounded-lg border border-white/[0.1] bg-black/50 px-3 py-2 font-mono text-[12px] text-white outline-none focus:border-[var(--accent)]"
                  />
                  <button
                    type="button"
                    onClick={() => setShowKey((v) => !v)}
                    aria-label={showKey ? "Hide API key" : "Show API key"}
                    className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-white/[0.1] text-zinc-400 hover:bg-white/[0.06] hover:text-white cursor-pointer"
                  >
                    {showKey ? <EyeOff size={15} /> : <Eye size={15} />}
                  </button>
                </div>
                {apiKey.trim().length > 0 && (
                  <div className="pt-1.5">
                    <KeyReveal
                      value={apiKey}
                      label="API key"
                      mode="hold"
                      hideAfter={5000}
                      prefix={3}
                      suffix={4}
                      showIcon={true}
                      copyable={false}
                      width={352}
                      radius={18}
                      background="#19191b"
                      color="#fafafa"
                      accent="#91dfbf"
                      stagger={16}
                    />
                  </div>
                )}
              </label>

              {testError && (
                <p role="alert" className="text-[12px] text-red-400">
                  {testError}
                </p>
              )}
            </div>
          )}

          {step === 2 && selected.kind === "local" && (
            <div className="space-y-4">
              <div className="flex items-center gap-2.5 border-b border-white/[0.08] pb-3">
                <ProviderBrandLogo family={selected.family} size={20} />
                <div>
                  <div className="text-[14px] font-semibold text-white">{selected.label}</div>
                  <div className="text-[11.5px] text-zinc-400">{selected.subtitle}</div>
                </div>
              </div>
              <p className="text-[12.5px] text-zinc-400">
                {selected.localProvider === "native"
                  ? "Runs GGUF models directly on your CPU/GPU with zero external server required."
                  : "Connects to your local Ollama daemon at http://127.0.0.1:11434."}
              </p>
              {testError && (
                <p role="alert" className="text-[12px] text-red-400">
                  {testError}
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    onOpenCatalog();
                  }}
                  className="rounded-lg border border-white/[0.12] px-3 py-1.5 text-[12px] text-zinc-200 hover:bg-white/[0.07] cursor-pointer"
                >
                  Browse 274-model catalog
                </button>
              </div>
            </div>
          )}

          {step === 3 && (
            <div className="space-y-4">
              <div className="flex items-center gap-2.5 text-emerald-400">
                <span className="flex size-6 items-center justify-center rounded-full bg-emerald-500/15">
                  <Check size={14} />
                </span>
                <div>
                  <div className="text-[14px] font-semibold text-white">
                    {label || selected.label} connected
                  </div>
                  <div className="text-[11.5px] text-zinc-400">
                    {discoveredModels.length > 0
                      ? `${discoveredModels.length} model(s) discovered`
                      : "Ready to use"}
                  </div>
                </div>
              </div>

              {discoveredModels.length > 0 && (
                <div className="space-y-1.5">
                  <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                    Choose default model
                  </div>
                  <div className="max-h-56 divide-y divide-white/[0.06] overflow-y-auto border-y border-white/[0.08]">
                    {discoveredModels.slice(0, 60).map((m) => {
                      const active = chosenModel === m;
                      return (
                        <button
                          key={m}
                          type="button"
                          onClick={() => setChosenModel(m)}
                          className={cn(
                            "flex w-full items-center justify-between px-2 py-2 text-left font-mono text-[12px] cursor-pointer",
                            active ? "bg-white/[0.07] text-white" : "text-zinc-300 hover:bg-white/[0.04]",
                          )}
                        >
                          <span className="truncate">{m}</span>
                          {active && <Check size={13} className="shrink-0 text-[var(--accent)]" />}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>

        {/* Footer */}
        <footer className="flex flex-none items-center justify-between gap-2 border-t border-white/[0.08] bg-[#09090c] px-6 py-3.5">
          <button
            type="button"
            onClick={() => {
              if (step > 1) setStep((s) => (s === 3 ? 2 : 1));
              else onClose();
            }}
            className="rounded-lg px-3 py-1.5 text-[12.5px] text-zinc-400 hover:bg-white/[0.06] hover:text-white cursor-pointer"
          >
            {step > 1 ? "Back" : "Cancel"}
          </button>

          <div className="flex items-center gap-2">
            {step === 1 && (
              <button
                type="button"
                onClick={() => setStep(2)}
                className="rounded-lg border border-white/[0.12] px-3 py-1.5 text-[12.5px] text-zinc-200 hover:bg-white/[0.07] cursor-pointer"
              >
                Configure manually
              </button>
            )}

            {step === 1 && (
              <button
                type="button"
                onClick={() => setStep(2)}
                className="rounded-lg bg-[var(--accent)] px-4 py-1.5 text-[12.5px] font-semibold text-black hover:opacity-90 cursor-pointer"
              >
                {primaryStep1Label}
              </button>
            )}

            {step === 2 && selected.kind === "cli" && selectedCLI && (
              <button
                type="button"
                disabled={!selectedCLI.installed}
                onClick={() => {
                  setDiscoveredModels(selectedCLI.models.map((m) => m.id));
                  setChosenModel(selectedCLI.models[0]?.id || "");
                  setStep(3);
                }}
                className="rounded-lg bg-[var(--accent)] px-4 py-1.5 text-[12.5px] font-semibold text-black hover:opacity-90 disabled:opacity-40 cursor-pointer"
              >
                Use {selectedCLI.name}
              </button>
            )}

            {step === 2 && selected.kind === "api" && (
              <button
                type="button"
                disabled={testing || !baseUrl.trim()}
                onClick={() => void testApiConnection()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-[var(--accent)] px-4 py-1.5 text-[12.5px] font-semibold text-black hover:opacity-90 disabled:opacity-40 cursor-pointer"
              >
                {testing && <Loader2 size={13} className="animate-spin" />}
                {testing ? "Testing…" : "Test & save"}
              </button>
            )}

            {step === 2 && selected.kind === "local" && selected.localProvider && (
              <button
                type="button"
                disabled={testing}
                onClick={() => void testLocalConnection(selected.localProvider!)}
                className="inline-flex items-center gap-1.5 rounded-lg bg-[var(--accent)] px-4 py-1.5 text-[12.5px] font-semibold text-black hover:opacity-90 disabled:opacity-40 cursor-pointer"
              >
                {testing && <Loader2 size={13} className="animate-spin" />}
                {testing ? "Checking…" : "Verify & continue"}
              </button>
            )}

            {step === 3 && (
              <button
                type="button"
                onClick={() => {
                  if (selected.kind === "cli" && selected.cliId) {
                    onActivateProvider({ provider: selected.cliId, model: chosenModel || undefined });
                  } else if (selected.kind === "api") {
                    onActivateProvider({
                      provider: "openai",
                      model: chosenModel || undefined,
                      baseUrl: baseUrl.trim().replace(/\/+$/, ""),
                      apiKey: apiKey.trim(),
                    });
                  } else if (selected.localProvider) {
                    onActivateProvider({ provider: selected.localProvider, model: chosenModel || undefined });
                  }
                  onClose();
                }}
                className="rounded-lg bg-[var(--accent)] px-4 py-1.5 text-[12.5px] font-semibold text-black hover:opacity-90 cursor-pointer"
              >
                Use provider now
              </button>
            )}
          </div>
        </footer>
      </div>
    </dialog>
  );
}
