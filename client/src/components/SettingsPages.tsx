import { useState } from "react";
import {
  Check,
  Copy,
  Download,
  Eye,
  EyeOff,
  FolderOpen,
  Plus,
  RefreshCw,
  Terminal,
  Trash2,
  Upload,
} from "lucide-react";
import type {
  CLIProviderInfo,
  EffortLevel,
  ProviderKind,
  ProviderProfile,
  ThinkingLevel,
  WorkspaceItem,
} from "@/chat/types";
import { RuntimePanel, type SettingsPageId } from "@/components/Preferences";
import { ProviderBrandLogo } from "@/components/ConnectProviderModal";
import { GlassSlider } from "@/components/ui/glass-controls";
import { accents } from "@/components/Welcome";
import { cn } from "@/lib/utils";
import KeyReveal from "@/components/KeyReveal";
import { AuxVisionSection, HybridSandboxSection, MCPGatewaySection, RemoteSSHSection, SavedLoginsSection, SecretVaultAndImportSection, SystemDoctorSection } from "@/components/SettingsIntegrations";

function Switch({
  checked,
  onChange,
  label,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      onClick={() => onChange(!checked)}
      className="setting-toggle cursor-pointer"
    >
      <span />
    </button>
  );
}

const THINKING_OPTS: ThinkingLevel[] = ["off", "low", "medium", "high", "extra"];
const EFFORT_LABELS: Record<EffortLevel, { label: string; desc: string }> = {
  fast: { label: "Fast", desc: "4K ctx · 4 steps" },
  balanced: { label: "Balanced", desc: "8K ctx · 10 steps" },
  deep: { label: "Deep", desc: "16K ctx · 18 steps" },
};

const SHORTCUTS: [string, string][] = [
  ["Settings", "Ctrl + ,"],
  ["Command palette", "Ctrl + K"],
  ["Toggle sidebar", "Ctrl + B"],
  ["Bottom terminal", "Ctrl + `"],
  ["Git & Diffs", "Ctrl + Shift + G"],
  ["Build / Plan mode", "Shift + Tab"],
  ["Switch model", "Ctrl + 1–8"],
  ["Slash prompts", "/"],
  ["Attach project file", "@"],
  ["New line", "Shift + Enter"],
];

export type SettingsPagesProps = {
  // General
  desktopNotifications: boolean;
  onToggleDesktopNotifications: (v: boolean) => void;
  inAppToasts: boolean;
  onToggleInAppToasts: (v: boolean) => void;
  soundOnDone: boolean;
  onToggleSoundOnDone: (v: boolean) => void;
  sidebarGroupBy: "date" | "model" | "folder" | "none";
  onChangeSidebarGroupBy: (v: "date" | "model" | "folder" | "none") => void;
  sidebarSortBy: "updated" | "oldest" | "title";
  onChangeSidebarSortBy: (v: "updated" | "oldest" | "title") => void;
  confirmDeleteThread: boolean;
  onToggleConfirmDeleteThread: (v: boolean) => void;
  // Appearance
  accent: string;
  onChangeAccent: (a: string) => void;
  fontSize: "compact" | "normal" | "large";
  onChangeFontSize: (s: "compact" | "normal" | "large") => void;
  ambientMotion: boolean;
  onToggleAmbientMotion: (v: boolean) => void;
  showSnowCap: boolean;
  onToggleSnowCap: (v: boolean) => void;
  wallpaper: string;
  onChangeWallpaper: (dataUrl: string) => void;
  wallpaperOpacity: number;
  onChangeWallpaperOpacity: (v: number) => void;
  wallpaperBlur: number;
  onChangeWallpaperBlur: (v: number) => void;
  // Voice
  voiceLang: string;
  onChangeVoiceLang: (l: string) => void;
  autoSpeak: boolean;
  onToggleAutoSpeak: (v: boolean) => void;
  // Providers
  provider: ProviderKind;
  baseUrl: string;
  apiKey: string;
  onChangeBaseUrl: (url: string) => void;
  onChangeApiKey: (key: string) => void;
  onConnectManualApi: () => void;
  onSwitchProvider: (provider: ProviderKind, model?: string) => void;
  cliProviders: CLIProviderInfo[];
  cliPaths: Record<string, string>;
  onSaveCLIPath: (id: string, path: string) => void;
  onRefreshCLI: () => Promise<CLIProviderInfo[] | null>;
  onRunInTerminal: (command: string) => void;
  savedProfiles: ProviderProfile[];
  onOpenConnectModal: (opts?: { providerId?: string; profile?: ProviderProfile | null; step?: 1 | 2 | 3 }) => void;
  onSelectProfile: (profile: ProviderProfile) => void;
  onDeleteProfile: (id: string) => void;
  // Models & effort
  autoModel: boolean;
  onToggleAutoModel: (v: boolean) => void;
  effort: EffortLevel;
  onApplyEffort: (l: EffortLevel) => void;
  thinkingLevel: ThinkingLevel;
  onApplyThinkingLevel: (l: ThinkingLevel) => void;
  temperature: number;
  onChangeTemperature: (t: number) => void;
  numCtx: number;
  onChangeNumCtx: (c: number) => void;
  // Agents & safety
  approvalMode: "ask" | "auto_edits" | "full";
  onChangeApprovalMode: (m: "ask" | "auto_edits" | "full") => void;
  maxAgentSteps: number;
  onChangeMaxAgentSteps: (n: number) => void;
  autoVerify: boolean;
  onToggleAutoVerify: (v: boolean) => void;
  autoCompact: boolean;
  onToggleAutoCompact: (v: boolean) => void;
  showCyberSuite: boolean;
  onToggleCyberSuite: (v: boolean) => void;
  onOpenProjectTab: (tab: string) => void;
  // Prompts
  systemPrompt: string;
  onChangeSystemPrompt: (s: string) => void;
  savedPrompts: { cmd: string; desc: string; prompt: string }[];
  onAddSavedPrompt: (cmd: string, text: string) => void;
  onDeleteSavedPrompt: (cmd: string) => void;
  // Git & editor
  diffLayout: "unified" | "split";
  onChangeDiffLayout: (l: "unified" | "split") => void;
  autoCheckpoint: boolean;
  onToggleAutoCheckpoint: (v: boolean) => void;
  workspaces: WorkspaceItem[];
  onOpenWorkspace: (item: WorkspaceItem) => void;
  onRemoveWorkspace: (path: string) => void;
  onPickFolder: () => void;
  // Network & storage
  lanInfo: { lanEnabled?: boolean; lanIp?: string; lanUrl?: string; hostname?: string } | null;
  threadCount: number;
  archivedCount: number;
  onExportBackup: () => void;
  onImportBackup: (file: File) => void;
  onClearArchived: () => void;
  updateInfo: { currentVersion?: string; latestVersion?: string; updateAvailable?: boolean; releaseUrl?: string } | null;
  onCheckUpdates: () => void;
  onToast: (text: string) => void;
};

export function buildSettingsPages(p: SettingsPagesProps): Record<SettingsPageId, React.ReactNode> {
  return {
    general: (
      <>
        <GeneralPage {...p} />
        <SystemDoctorSection onToast={p.onToast} />
      </>
    ),
    appearance: <AppearancePage {...p} />,
    voice: <VoicePage {...p} />,
    providers: (
      <>
        <ProvidersPage {...p} />
        <RemoteSSHSection onToast={p.onToast} />
      </>
    ),
    models: (
      <>
        <ModelsPage {...p} />
        <AuxVisionSection onToast={p.onToast} />
      </>
    ),
    agents: (
      <>
        <AgentsPage {...p} />
        <HybridSandboxSection onToast={p.onToast} />
        <MCPGatewaySection onToast={p.onToast} />
      </>
    ),
    prompts: <PromptsPage {...p} />,
    git: <GitPage {...p} />,
    storage: (
      <>
        <StoragePage {...p} />
        <SavedLoginsSection onToast={p.onToast} />
        <SecretVaultAndImportSection onToast={p.onToast} />
      </>
    ),
  };
}

function GeneralPage(p: SettingsPagesProps) {
  return (
    <>
      <div className="setting-section-title">Notifications</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Desktop alerts</div>
          <div className="setting-desc">
            Notify when an agent finishes or requests approval while Crypton is unfocused.
          </div>
        </div>
        <div className="setting-control">
          <Switch
            checked={p.desktopNotifications}
            onChange={p.onToggleDesktopNotifications}
            label="Desktop alerts"
          />
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">In-app notifications</div>
          <div className="setting-desc">Show brief status toasts in the corner after actions.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.inAppToasts} onChange={p.onToggleInAppToasts} label="In-app notifications" />
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Completion chime</div>
          <div className="setting-desc">Play a subtle sound when a response completes.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.soundOnDone} onChange={p.onToggleSoundOnDone} label="Completion chime" />
        </div>
      </div>

      <div className="setting-section-title">Sidebar</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Group conversations</div>
          <div className="setting-desc">Default grouping applied to the thread list.</div>
        </div>
        <div className="setting-control">
          <select
            aria-label="Group conversations"
            className="setting-select"
            value={p.sidebarGroupBy}
            onChange={(e) => p.onChangeSidebarGroupBy(e.target.value as SettingsPagesProps["sidebarGroupBy"])}
          >
            <option value="date">Date</option>
            <option value="model">Model</option>
            <option value="folder">Folder</option>
            <option value="none">None</option>
          </select>
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Sort order</div>
          <div className="setting-desc">Order threads inside each sidebar group.</div>
        </div>
        <div className="setting-control">
          <select
            aria-label="Sort order"
            className="setting-select"
            value={p.sidebarSortBy}
            onChange={(e) => p.onChangeSidebarSortBy(e.target.value as SettingsPagesProps["sidebarSortBy"])}
          >
            <option value="updated">Last updated</option>
            <option value="oldest">Oldest first</option>
            <option value="title">Title (A–Z)</option>
          </select>
        </div>
      </div>

      <div className="setting-section-title">Confirmations</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Confirm before deleting chats</div>
          <div className="setting-desc">Ask before permanently removing a conversation thread.</div>
        </div>
        <div className="setting-control">
          <Switch
            checked={p.confirmDeleteThread}
            onChange={p.onToggleConfirmDeleteThread}
            label="Confirm before deleting chats"
          />
        </div>
      </div>
    </>
  );
}

function AppearancePage(p: SettingsPagesProps) {
  return (
    <>
      <div className="setting-section-title">Identity</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Accent color</div>
          <div className="setting-desc">Highlights active controls, logo hue, and glow lines.</div>
        </div>
        <div className="setting-control accent-picker">
          <div>
            {Object.entries(accents).map(([name, value]) => (
              <button
                key={name}
                type="button"
                title={name}
                aria-label={name}
                aria-pressed={p.accent === name}
                style={{ background: value }}
                onClick={() => p.onChangeAccent(name)}
              >
                {p.accent === name && <Check size={13} strokeWidth={3} />}
              </button>
            ))}
          </div>
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Chat text size</div>
          <div className="setting-desc">Adjust message readability across conversations.</div>
        </div>
        <div className="setting-control">
          <div className="setting-seg">
            {(["compact", "normal", "large"] as const).map((sz) => (
              <button
                key={sz}
                type="button"
                aria-pressed={p.fontSize === sz}
                onClick={() => p.onChangeFontSize(sz)}
                className="capitalize"
              >
                {sz}
              </button>
            ))}
          </div>
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Ambient motion</div>
          <div className="setting-desc">Animate welcome contours and emblem rotation.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.ambientMotion} onChange={p.onToggleAmbientMotion} label="Ambient motion" />
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Composer snow effect</div>
          <div className="setting-desc">Show the interactive snow cap above the prompt bar.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.showSnowCap} onChange={p.onToggleSnowCap} label="Composer snow effect" />
        </div>
      </div>

      <div className="setting-section-title">Backdrop</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Chat wallpaper</div>
          <div className="setting-desc">Optional custom image shown behind the conversation canvas.</div>
        </div>
        <div className="setting-control">
          <label className="setting-btn cursor-pointer">
            {p.wallpaper ? "Change image" : "Choose image"}
            <input
              type="file"
              accept="image/*"
              className="hidden"
              onChange={(e) => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (!file) return;
                const reader = new FileReader();
                reader.onload = () => {
                  if (typeof reader.result === "string") {
                    p.onChangeWallpaper(reader.result);
                    p.onToast("Wallpaper updated");
                  }
                };
                reader.readAsDataURL(file);
              }}
            />
          </label>
          {p.wallpaper && (
            <button
              type="button"
              className="setting-btn setting-btn-danger"
              onClick={() => {
                p.onChangeWallpaper("");
                p.onToast("Wallpaper removed");
              }}
            >
              Remove
            </button>
          )}
        </div>
      </div>
      {p.wallpaper && (
        <>
          <div className="setting-row">
            <div>
              <div className="setting-label">Wallpaper visibility</div>
              <div className="setting-desc">{p.wallpaperOpacity}% opacity</div>
            </div>
            <div className="setting-control w-40">
              <GlassSlider
                value={p.wallpaperOpacity}
                min={5}
                max={75}
                step={1}
                onChange={p.onChangeWallpaperOpacity}
              />
            </div>
          </div>
          <div className="setting-row">
            <div>
              <div className="setting-label">Wallpaper blur</div>
              <div className="setting-desc">{p.wallpaperBlur}px blur</div>
            </div>
            <div className="setting-control w-40">
              <GlassSlider
                value={p.wallpaperBlur}
                min={0}
                max={14}
                step={1}
                onChange={p.onChangeWallpaperBlur}
              />
            </div>
          </div>
        </>
      )}
    </>
  );
}

function VoicePage(p: SettingsPagesProps) {
  return (
    <>
      <div className="setting-section-title">Speech</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Dictation language</div>
          <div className="setting-desc">Language used by the microphone button in the composer.</div>
        </div>
        <div className="setting-control">
          <select
            aria-label="Dictation language"
            className="setting-select"
            value={p.voiceLang}
            onChange={(e) => p.onChangeVoiceLang(e.target.value)}
          >
            <option value="">Browser default</option>
            <option value="es-ES">Español (ES)</option>
            <option value="en-US">English (US)</option>
            <option value="en-GB">English (UK)</option>
            <option value="fr-FR">Français</option>
            <option value="de-DE">Deutsch</option>
            <option value="pt-BR">Português (BR)</option>
          </select>
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Auto-read replies</div>
          <div className="setting-desc">Automatically speak completed assistant replies offline.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.autoSpeak} onChange={p.onToggleAutoSpeak} label="Auto-read replies" />
        </div>
      </div>

      <div className="setting-section-title">Keyboard shortcuts</div>
      <div className="grid grid-cols-1 gap-x-8 sm:grid-cols-2">
        {SHORTCUTS.map(([action, key]) => (
          <div
            key={action}
            className="flex items-center justify-between border-b border-white/[0.055] py-2.5 text-[12.5px]"
          >
            <span className="text-zinc-300">{action}</span>
            <kbd className="rounded border border-white/[0.1] bg-white/[0.04] px-2 py-0.5 font-mono text-[11px] text-zinc-200">
              {key}
            </kbd>
          </div>
        ))}
      </div>
    </>
  );
}

function ProvidersPage(p: SettingsPagesProps) {
  const [showKey, setShowKey] = useState(false);
  const [editingCliId, setEditingCliId] = useState<string | null>(null);
  const [cliPathDraft, setCliPathDraft] = useState("");

  return (
    <>
      <div className="setting-section-title flex items-center justify-between !pb-2">
        <span>Local engines</span>
        <button
          type="button"
          onClick={() => p.onOpenConnectModal({ step: 1 })}
          className="setting-btn setting-btn-accent normal-case tracking-normal !py-1 !text-[11.5px]"
        >
          <Plus size={12} />
          Connect provider
        </button>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Active runtime</div>
          <div className="setting-desc">Switch between built-in llama.cpp and local Ollama.</div>
        </div>
        <div className="setting-control">
          <div className="setting-seg">
            <button
              type="button"
              aria-pressed={p.provider === "native"}
              onClick={() => p.onSwitchProvider("native")}
            >
              Crypton Native
            </button>
            <button
              type="button"
              aria-pressed={p.provider === "ollama"}
              onClick={() => p.onSwitchProvider("ollama")}
            >
              Ollama
            </button>
          </div>
        </div>
      </div>

      {p.provider === "native" && (
        <div className="setting-row setting-row-stack">
          <RuntimePanel />
        </div>
      )}

      <div className="setting-section-title flex items-center justify-between !pb-2">
        <span>CLI subscriptions</span>
        <button
          type="button"
          onClick={() => void p.onRefreshCLI().then(() => p.onToast("CLI providers scanned"))}
          className="inline-flex items-center gap-1 normal-case tracking-normal text-[11px] font-normal text-zinc-400 hover:text-white cursor-pointer"
        >
          <RefreshCw size={11} />
          Re-scan
        </button>
      </div>
      {p.cliProviders.map((cli) => (
        <div key={cli.id} className="border-b border-white/[0.055] py-3">
          <div className="flex items-center justify-between gap-3">
            <div className="flex min-w-0 items-center gap-2.5">
              <span
                className={cn(
                  "size-2 shrink-0 rounded-full",
                  cli.installed ? (cli.authenticated ? "bg-emerald-400" : "bg-amber-400") : "bg-zinc-600",
                )}
              />
              <div className="min-w-0">
                <div className="text-[13px] font-medium text-zinc-100">{cli.name}</div>
                <div className="truncate font-mono text-[10.5px] text-zinc-500">
                  {cli.installed
                    ? `${cli.path || cli.cli}${cli.authenticated ? ` · ${cli.authDetail || "Ready"}` : " · Needs sign-in"}`
                    : cli.installCmd}
                </div>
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-1.5">
              <button
                type="button"
                className="setting-btn !py-1 !text-[11px]"
                onClick={() => {
                  if (editingCliId === cli.id) {
                    setEditingCliId(null);
                  } else {
                    setEditingCliId(cli.id);
                    setCliPathDraft(p.cliPaths[cli.id] || "");
                  }
                }}
              >
                Path
              </button>
              {cli.installed ? (
                <>
                  {cli.authenticated &&
                    (cli.id === "antigravity-cli" ||
                      cli.id === "codex-cli" ||
                      cli.id === "claude-cli") && (
                      <button
                        type="button"
                        className="setting-btn !py-1 !text-[11px]"
                        onClick={() => {
                          void fetch("/api/cli-providers/logout", {
                            method: "POST",
                            headers: { "Content-Type": "application/json" },
                            body: JSON.stringify({ provider: cli.id, cliPaths: p.cliPaths }),
                          }).then((r) => {
                            void p.onRefreshCLI();
                            p.onToast(r.ok ? `Signed out of ${cli.name}` : `Could not sign out of ${cli.name}`);
                          });
                        }}
                      >
                        Sign out
                      </button>
                    )}
                  {!cli.authenticated && (
                    <button
                      type="button"
                      className="setting-btn !py-1 !text-[11px]"
                      onClick={() => {
                        if (
                          cli.id === "antigravity-cli" ||
                          cli.id === "codex-cli" ||
                          cli.id === "claude-cli"
                        ) {
                          void fetch("/api/cli-providers/login", {
                            method: "POST",
                            headers: { "Content-Type": "application/json" },
                            body: JSON.stringify({ provider: cli.id, cliPaths: p.cliPaths }),
                          }).then((r) => {
                            if (r.ok) p.onToast(`Browser sign-in opened for ${cli.name}`);
                            else p.onRunInTerminal(cli.loginHint);
                          });
                        } else {
                          p.onRunInTerminal(cli.loginHint);
                        }
                      }}
                    >
                      <Terminal size={11} />
                      Sign in
                    </button>
                  )}
                  <button
                    type="button"
                    className={cn(
                      "setting-btn !py-1 !text-[11px]",
                      p.provider === cli.id && "border-[var(--accent)] text-white",
                    )}
                    onClick={() => p.onSwitchProvider(cli.id, cli.models[0]?.id)}
                  >
                    {p.provider === cli.id ? "Active" : "Use"}
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  className="setting-btn !py-1 !text-[11px]"
                  onClick={() => p.onRunInTerminal(cli.installCmd)}
                >
                  <Terminal size={11} />
                  Install
                </button>
              )}
            </div>
          </div>
          {editingCliId === cli.id && (
            <div className="mt-2.5 flex items-center gap-2 pl-4">
              <input
                type="text"
                value={cliPathDraft}
                onChange={(e) => setCliPathDraft(e.target.value)}
                placeholder={`Custom path to ${cli.cli} binary`}
                className="min-w-0 flex-1 rounded-md border border-white/[0.1] bg-black/50 px-2.5 py-1 font-mono text-[11.5px] text-zinc-100 outline-none focus:border-[var(--accent)]"
              />
              <button
                type="button"
                className="setting-btn !py-1 !text-[11px]"
                onClick={() => {
                  p.onSaveCLIPath(cli.id, cliPathDraft.trim());
                  setEditingCliId(null);
                  void p.onRefreshCLI();
                }}
              >
                Save
              </button>
            </div>
          )}
        </div>
      ))}

      <div className="setting-section-title flex items-center justify-between">
        <span>Saved cloud APIs</span>
        <span className="font-mono text-[10.5px] font-normal normal-case tracking-normal text-zinc-500">
          {p.savedProfiles.length}
        </span>
      </div>
      {p.savedProfiles.length === 0 ? (
        <div className="setting-row">
          <div className="setting-desc">
            No saved API connections yet. Click &ldquo;Connect provider&rdquo; to add OpenRouter, OpenAI, DeepSeek, Groq, xAI, or LM Studio.
          </div>
        </div>
      ) : (
        p.savedProfiles.map((prof) => {
          const active = p.provider === "openai" && p.baseUrl === prof.baseUrl;
          return (
            <div key={prof.id} className="setting-row">
              <div className="flex min-w-0 items-center gap-2.5">
                <ProviderBrandLogo family={prof.family} size={16} />
                <div className="min-w-0">
                  <div className="text-[13px] font-medium text-zinc-100">{prof.label}</div>
                  <div className="truncate font-mono text-[10.5px] text-zinc-500">
                    {prof.baseUrl}
                    {prof.modelCount != null ? ` · ${prof.modelCount} models` : ""}
                  </div>
                </div>
              </div>
              <div className="setting-control">
                <button
                  type="button"
                  className="setting-btn !py-1 !text-[11px]"
                  onClick={() => p.onOpenConnectModal({ profile: prof, step: 2 })}
                >
                  Edit
                </button>
                <button
                  type="button"
                  className={cn(
                    "setting-btn !py-1 !text-[11px]",
                    active && "border-[var(--accent)] text-white",
                  )}
                  onClick={() => p.onSelectProfile(prof)}
                >
                  {active ? "Active" : "Use"}
                </button>
                <button
                  type="button"
                  aria-label={`Remove ${prof.label}`}
                  className="setting-btn setting-btn-danger !px-2 !py-1"
                  onClick={() => p.onDeleteProfile(prof.id)}
                >
                  <Trash2 size={12} />
                </button>
              </div>
            </div>
          );
        })
      )}

      {p.provider === "openai" && (
        <>
          <div className="setting-section-title">Active OpenAI-compatible endpoint</div>
          <div className="setting-row setting-row-stack">
            <label className="block space-y-1">
              <span className="text-[11.5px] text-zinc-400">Base URL (/v1)</span>
              <input
                type="text"
                value={p.baseUrl}
                onChange={(e) => p.onChangeBaseUrl(e.target.value)}
                placeholder="https://openrouter.ai/api/v1"
                className="w-full rounded-md border border-white/[0.1] bg-black/50 px-3 py-1.5 font-mono text-[12px] text-white outline-none focus:border-[var(--accent)]"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-[11.5px] text-zinc-400">API key (stored locally)</span>
              <div className="flex gap-2">
                <input
                  type={showKey ? "text" : "password"}
                  value={p.apiKey}
                  onChange={(e) => p.onChangeApiKey(e.target.value)}
                  placeholder="sk-..."
                  className="min-w-0 flex-1 rounded-md border border-white/[0.1] bg-black/50 px-3 py-1.5 font-mono text-[12px] text-white outline-none focus:border-[var(--accent)]"
                />
                <button
                  type="button"
                  aria-label={showKey ? "Hide API key" : "Show API key"}
                  onClick={() => setShowKey((v) => !v)}
                  className="setting-btn !px-2.5"
                >
                  {showKey ? <EyeOff size={13} /> : <Eye size={13} />}
                </button>
                <button type="button" onClick={p.onConnectManualApi} className="setting-btn">
                  Connect
                </button>
              </div>
              {p.apiKey.trim().length > 0 && (
                <div className="pt-1.5">
                  <KeyReveal
                    value={p.apiKey}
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
          </div>
        </>
      )}
    </>
  );
}

function ModelsPage(p: SettingsPagesProps) {
  return (
    <>
      <div className="setting-section-title">Selection</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Automatic model selection</div>
          <div className="setting-desc">
            Pick an installed Crypton Native model using free RAM and VRAM.
          </div>
        </div>
        <div className="setting-control">
          <Switch
            checked={p.autoModel}
            onChange={p.onToggleAutoModel}
            label="Automatic model selection"
          />
        </div>
      </div>

      <div className="setting-section-title">Reasoning &amp; effort</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Effort profile</div>
          <div className="setting-desc">
            Preset for context window and temperature ({EFFORT_LABELS[p.effort].desc}).
          </div>
        </div>
        <div className="setting-control">
          <div className="setting-seg">
            {(["fast", "balanced", "deep"] as const).map((lvl) => (
              <button
                key={lvl}
                type="button"
                aria-pressed={p.effort === lvl}
                onClick={() => p.onApplyEffort(lvl)}
              >
                {EFFORT_LABELS[lvl].label}
              </button>
            ))}
          </div>
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Default thinking level</div>
          <div className="setting-desc">Controls reasoning depth across native, Ollama, CLI, and APIs.</div>
        </div>
        <div className="setting-control">
          <div className="setting-seg">
            {THINKING_OPTS.map((lvl) => (
              <button
                key={lvl}
                type="button"
                aria-pressed={p.thinkingLevel === lvl}
                onClick={() => p.onApplyThinkingLevel(lvl)}
                className="capitalize"
              >
                {lvl}
              </button>
            ))}
          </div>
        </div>
      </div>

      <div className="setting-section-title">Sampling</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Temperature</div>
          <div className="setting-desc">Lower values are more deterministic ({p.temperature.toFixed(1)}).</div>
        </div>
        <div className="setting-control w-44">
          <GlassSlider
            value={p.temperature}
            min={0}
            max={1.5}
            step={0.1}
            onChange={p.onChangeTemperature}
          />
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Context window</div>
          <div className="setting-desc">Larger windows hold more history (auto-capped if RAM is tight).</div>
        </div>
        <div className="setting-control">
          <div className="setting-seg">
            {[4096, 8192, 16384, 32768].map((ctx) => (
              <button
                key={ctx}
                type="button"
                aria-pressed={p.numCtx === ctx}
                onClick={() => p.onChangeNumCtx(ctx)}
              >
                {ctx / 1024}K
              </button>
            ))}
          </div>
        </div>
      </div>
    </>
  );
}

function AgentsPage(p: SettingsPagesProps) {
  return (
    <>
      <div className="setting-section-title">Safety &amp; approvals</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Local permissions</div>
          <div className="setting-desc">Control whether file edits and commands require review.</div>
        </div>
        <div className="setting-control">
          <div className="setting-seg">
            {(
              [
                ["ask", "Review"],
                ["auto_edits", "Auto edits"],
                ["full", "Turbo"],
              ] as const
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                aria-pressed={p.approvalMode === id}
                onClick={() => p.onChangeApprovalMode(id)}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
      </div>

      <div className="setting-section-title">Autonomous execution</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Max agent steps</div>
          <div className="setting-desc">Upper limit of tool iterations per turn ({p.maxAgentSteps} steps).</div>
        </div>
        <div className="setting-control w-44">
          <GlassSlider
            value={p.maxAgentSteps}
            min={4}
            max={20}
            step={1}
            onChange={p.onChangeMaxAgentSteps}
          />
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Auto-verify after edits</div>
          <div className="setting-desc">Ask the agent to run relevant tests or builds after changing code.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.autoVerify} onChange={p.onToggleAutoVerify} label="Auto-verify after edits" />
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Auto-compact tool outputs</div>
          <div className="setting-desc">Trim older verbose tool logs mid-loop to avoid hitting context limits.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.autoCompact} onChange={p.onToggleAutoCompact} label="Auto-compact tool outputs" />
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Cybersecurity / TFM Suite</div>
          <div className="setting-desc">Show optional security domain roles, Cyber Ops panel (SAST, SBOM, GRC, DFIR, TFM eval), and Security Review tab.</div>
        </div>
        <div className="setting-control">
          <Switch checked={p.showCyberSuite} onChange={p.onToggleCyberSuite} label="Cybersecurity / TFM Suite" />
        </div>
      </div>

      <div className="setting-section-title">Workspace extensions</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Project specialists &amp; MCP</div>
          <div className="setting-desc">Configure Developer, Reviewer, Tester specialists and external MCP tools.</div>
        </div>
        <div className="setting-control">
          <button type="button" className="setting-btn" onClick={() => p.onOpenProjectTab("Team")}>
            Specialists
          </button>
          <button type="button" className="setting-btn" onClick={() => p.onOpenProjectTab("MCP")}>
            MCP tools
          </button>
        </div>
      </div>
    </>
  );
}

function PromptsPage(p: SettingsPagesProps) {
  const [cmdDraft, setCmdDraft] = useState("");
  const [textDraft, setTextDraft] = useState("");

  return (
    <>
      <div className="setting-section-title">System instructions</div>
      <div className="setting-row setting-row-stack">
        <textarea
          rows={5}
          value={p.systemPrompt}
          onChange={(e) => p.onChangeSystemPrompt(e.target.value)}
          placeholder="e.g. Always answer clearly and concisely with working code examples."
          className="w-full rounded-lg border border-white/[0.1] bg-black/50 p-3 text-[13px] text-zinc-100 outline-none focus:border-[var(--accent)]"
        />
      </div>

      <div className="setting-section-title flex items-center justify-between">
        <span>Saved slash prompts (/)</span>
        <span className="font-mono text-[10.5px] font-normal normal-case tracking-normal text-zinc-500">
          {p.savedPrompts.length}
        </span>
      </div>
      {p.savedPrompts.map((item) => (
        <div key={item.cmd} className="setting-row">
          <div className="min-w-0">
            <span className="font-mono text-[12px] text-[var(--accent)]">{item.cmd}</span>
            <span className="ml-2.5 text-[12px] text-zinc-400">{item.prompt.trim()}</span>
          </div>
          <button
            type="button"
            aria-label={`Delete ${item.cmd}`}
            onClick={() => p.onDeleteSavedPrompt(item.cmd)}
            className="setting-btn setting-btn-danger !px-2 !py-1"
          >
            <Trash2 size={12} />
          </button>
        </div>
      ))}
      <div className="setting-row setting-row-stack">
        <div className="flex gap-2">
          <input
            type="text"
            value={cmdDraft}
            onChange={(e) => setCmdDraft(e.target.value)}
            placeholder="/shortcut"
            className="w-28 rounded-md border border-white/[0.1] bg-black/50 px-2.5 py-1.5 font-mono text-[12px] text-white outline-none focus:border-[var(--accent)]"
          />
          <input
            type="text"
            value={textDraft}
            onChange={(e) => setTextDraft(e.target.value)}
            placeholder="Instruction text..."
            className="min-w-0 flex-1 rounded-md border border-white/[0.1] bg-black/50 px-2.5 py-1.5 text-[12px] text-white outline-none focus:border-[var(--accent)]"
          />
          <button
            type="button"
            className="setting-btn"
            onClick={() => {
              if (!cmdDraft.trim() || !textDraft.trim()) return;
              p.onAddSavedPrompt(cmdDraft, textDraft);
              setCmdDraft("");
              setTextDraft("");
            }}
          >
            Save
          </button>
        </div>
      </div>
    </>
  );
}

function GitPage(p: SettingsPagesProps) {
  return (
    <>
      <div className="setting-section-title">Diffs &amp; safety</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Default diff layout</div>
          <div className="setting-desc">Preferred view when opening file diffs in the Git panel.</div>
        </div>
        <div className="setting-control">
          <div className="setting-seg">
            <button
              type="button"
              aria-pressed={p.diffLayout === "unified"}
              onClick={() => p.onChangeDiffLayout("unified")}
            >
              Unified
            </button>
            <button
              type="button"
              aria-pressed={p.diffLayout === "split"}
              onClick={() => p.onChangeDiffLayout("split")}
            >
              Split
            </button>
          </div>
        </div>
      </div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Automatic Git checkpoints</div>
          <div className="setting-desc">Snapshot working files into refs/crypton/checkpoints before agent edits.</div>
        </div>
        <div className="setting-control">
          <Switch
            checked={p.autoCheckpoint}
            onChange={p.onToggleAutoCheckpoint}
            label="Automatic Git checkpoints"
          />
        </div>
      </div>

      <div className="setting-section-title flex items-center justify-between">
        <span>Connected workspaces</span>
        <button
          type="button"
          onClick={p.onPickFolder}
          className="inline-flex items-center gap-1 normal-case tracking-normal text-[11px] font-normal text-zinc-300 hover:text-white cursor-pointer"
        >
          <FolderOpen size={12} />
          Open folder…
        </button>
      </div>
      {p.workspaces.length === 0 ? (
        <div className="setting-row">
          <div className="setting-desc">No project folders opened yet.</div>
        </div>
      ) : (
        p.workspaces.map((ws) => (
          <div key={ws.path} className="setting-row">
            <div className="min-w-0">
              <div className="text-[13px] font-medium text-zinc-100">{ws.name}</div>
              <div className="truncate font-mono text-[10.5px] text-zinc-500">{ws.path}</div>
            </div>
            <div className="setting-control">
              <button
                type="button"
                className="setting-btn !py-1 !text-[11px]"
                onClick={() => p.onOpenWorkspace(ws)}
              >
                Open
              </button>
              <button
                type="button"
                aria-label={`Remove ${ws.name}`}
                className="setting-btn setting-btn-danger !px-2 !py-1"
                onClick={() => p.onRemoveWorkspace(ws.path)}
              >
                <Trash2 size={12} />
              </button>
            </div>
          </div>
        ))
      )}
    </>
  );
}

function StoragePage(p: SettingsPagesProps) {
  return (
    <>
      <div className="setting-section-title">Local network</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">
            Phone / Wi-Fi access{" "}
            <span className="ml-1.5 font-mono text-[10.5px] text-zinc-500">
              {p.lanInfo?.lanEnabled ? "LAN Active" : "Loopback only"}
            </span>
          </div>
          <div className="setting-desc font-mono">
            {p.lanInfo?.lanEnabled ? p.lanInfo.lanUrl : "crypton.exe --lan"}
            {p.lanInfo?.hostname ? ` · ${p.lanInfo.hostname}` : ""}
          </div>
        </div>
        <div className="setting-control">
          <button
            type="button"
            className="setting-btn"
            onClick={() => {
              const val = p.lanInfo?.lanEnabled ? p.lanInfo.lanUrl || "" : "crypton.exe --lan";
              void navigator.clipboard.writeText(val);
              p.onToast(p.lanInfo?.lanEnabled ? "Wi-Fi URL copied" : "Launch command copied");
            }}
          >
            <Copy size={12} />
            Copy
          </button>
        </div>
      </div>

      <div className="setting-section-title">Data &amp; backups</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">Backup conversations &amp; prompts</div>
          <div className="setting-desc">
            {p.threadCount} thread{p.threadCount === 1 ? "" : "s"} · {p.savedPrompts.length} custom prompt
            {p.savedPrompts.length === 1 ? "" : "s"}
          </div>
        </div>
        <div className="setting-control">
          <button type="button" className="setting-btn" onClick={p.onExportBackup}>
            <Download size={12} />
            Export JSON
          </button>
          <label className="setting-btn cursor-pointer">
            <Upload size={12} />
            Import JSON
            <input
              type="file"
              accept="application/json,.json"
              className="hidden"
              onChange={(e) => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (file) p.onImportBackup(file);
              }}
            />
          </label>
        </div>
      </div>
      {p.archivedCount > 0 && (
        <div className="setting-row">
          <div>
            <div className="setting-label">Archived conversations</div>
            <div className="setting-desc">
              {p.archivedCount} archived chat{p.archivedCount === 1 ? "" : "s"} stored locally.
            </div>
          </div>
          <div className="setting-control">
            <button
              type="button"
              className="setting-btn setting-btn-danger"
              onClick={p.onClearArchived}
            >
              Clear archived
            </button>
          </div>
        </div>
      )}

      <div className="setting-section-title">Updates</div>
      <div className="setting-row">
        <div>
          <div className="setting-label">
            Crypton <span className="font-mono text-zinc-400">{p.updateInfo?.currentVersion || "v1.2.1"}</span>
          </div>
          <div className="setting-desc">
            {p.updateInfo?.updateAvailable && p.updateInfo.latestVersion
              ? `Update available: ${p.updateInfo.latestVersion}`
              : p.updateInfo?.latestVersion
                ? "Up to date"
                : "GitHub release check"}
          </div>
        </div>
        <div className="setting-control">
          {p.updateInfo?.updateAvailable && p.updateInfo.releaseUrl && (
            <a
              href={p.updateInfo.releaseUrl}
              target="_blank"
              rel="noreferrer"
              className="setting-btn setting-btn-accent"
            >
              Download {p.updateInfo.latestVersion}
            </a>
          )}
          <button type="button" className="setting-btn" onClick={p.onCheckUpdates}>
            <RefreshCw size={12} />
            Check now
          </button>
        </div>
      </div>
    </>
  );
}
