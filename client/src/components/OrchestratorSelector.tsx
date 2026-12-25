import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowUpRight,
  BookmarkPlus,
  Check,
  ChevronDown,
  Clock,
  FileCode2,
  Flame,
  GitBranch,
  GitCompare,
  Layers,
  Plus,
  RefreshCw,
  Scale,
  Search,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Trash2,
  TrendingUp,
  User,
  Workflow,
  X,
  Zap,
} from "lucide-react";
import type { CLIProviderInfo, ProviderKind, ProviderProfile } from "@/chat/types";
import { ModelBrandIcon } from "@/components/ModelPicker";
import type { ModelFamily } from "@/components/useModelCatalog";
import { SpringHighlight } from "@/components/ui/MotionPrimitives";
import { cn } from "@/lib/utils";
import "@/app/orchestrator-selector.css";

export type ExecutionMode =
  | "single"
  | "auto"
  | "orchestrator"
  | "cross_review"
  | "race"
  | "council"
  | "red_blue"
  | "spec_swarm"
  | "best_of_n"
  | "cascade"
  | "tdd"
  | "mcts"
  | "autopilot"
  | "pipeline";

export type ChainableMode = Exclude<ExecutionMode, "single" | "auto" | "pipeline">;

export type OrchestratorStageSpec = {
  mode: ChainableMode;
  label?: string;
  maxRounds?: number;
};

export type OrchestratorMember = {
  id: string;
  label: string;
  provider: string;
  model: string;
  baseUrl?: string;
  apiKey?: string;
  thinkingLevel?: string;
  role?: string;
};

export type OrchestratorConfig = {
  mode: ExecutionMode;
  coordinator?: OrchestratorMember;
  workers: OrchestratorMember[];
  reviewer?: OrchestratorMember;
  fallbacks: OrchestratorMember[];
  isolateWorktrees: boolean;
  autoVerify: boolean;
  maxRounds: number;
  timeoutSecs?: number;
  stages?: OrchestratorStageSpec[];
};

type SavedRecipe = {
  id: string;
  name: string;
  builtin?: boolean;
  mode: ExecutionMode;
  workerCount?: number;
  roles?: string[];
  stages?: OrchestratorStageSpec[];
  isolateWorktrees?: boolean;
  autoVerify?: boolean;
  timeoutSecs?: number;
  customConfig?: OrchestratorConfig;
};

type ModeMeta = {
  id: ExecutionMode;
  label: string;
  short: string;
  desc: string;
  icon: typeof Layers;
};

const MODES: ModeMeta[] = [
  { id: "single", label: "Single", short: "Single", desc: "Direct reply from one model", icon: User },
  { id: "auto", label: "Auto", short: "Auto", desc: "Auto-picks best topology per prompt", icon: Sparkles },
  { id: "orchestrator", label: "Orchestrator", short: "Orchestrator", desc: "Plan, run parallel, synthesize", icon: Layers },
  { id: "cross_review", label: "Cross-Review", short: "Review", desc: "Author draft + peer audit loop", icon: GitCompare },
  { id: "race", label: "Race", short: "Race", desc: "Compete in parallel & pick best", icon: Zap },
  { id: "council", label: "Blind Council", short: "Council", desc: "Blind drafts + jury consensus", icon: Scale },
  { id: "red_blue", label: "Red / Blue", short: "Red/Blue", desc: "Builder vs adversarial breaker", icon: ShieldAlert },
  { id: "spec_swarm", label: "Spec Swarm", short: "Spec", desc: "Frozen contract + disjoint build", icon: FileCode2 },
  { id: "best_of_n", label: "Best-of-N", short: "Evolve", desc: "Diverse sampling + Gen 2 evolution", icon: Flame },
  { id: "cascade", label: "Cascade", short: "Cascade", desc: "Fast draft + verify gate escalation", icon: TrendingUp },
  { id: "tdd", label: "TDD Red→Green", short: "TDD", desc: "Failing tests first, minimal fix, refactor", icon: Check },
  { id: "mcts", label: "MCTS Tree", short: "MCTS", desc: "Tree search + UCB1 verified patches", icon: GitBranch },
  { id: "autopilot", label: "Autopilot", short: "Autopilot", desc: "Edit, verify, heal with failover", icon: RefreshCw },
  { id: "pipeline", label: "Chain", short: "Chain", desc: "Combine 2–4 topologies in order", icon: Workflow },
];

const CHAIN_CYCLE: ChainableMode[] = [
  "council",
  "orchestrator",
  "spec_swarm",
  "best_of_n",
  "cascade",
  "tdd",
  "mcts",
  "race",
  "cross_review",
  "red_blue",
  "autopilot",
];

const CHAIN_LABELS: Record<ChainableMode, string> = {
  orchestrator: "Orchestrator",
  cross_review: "Cross-Review",
  race: "Race",
  council: "Blind Council",
  red_blue: "Red/Blue",
  spec_swarm: "Spec Swarm",
  best_of_n: "Best-of-N",
  cascade: "Cascade",
  tdd: "TDD Red→Green",
  mcts: "MCTS Tree",
  autopilot: "Autopilot",
};

const DEFAULT_STAGES: OrchestratorStageSpec[] = [
  { mode: "council", label: "Blind Council" },
  { mode: "red_blue", label: "Red/Blue" },
];

const BUILTIN_RECIPES: SavedRecipe[] = [
  {
    id: "bp-council-harden",
    name: "Council → Harden",
    builtin: true,
    mode: "pipeline",
    workerCount: 2,
    stages: [{ mode: "council", label: "Blind Council" }, { mode: "red_blue", label: "Red/Blue" }],
  },
  {
    id: "bp-spec-auto",
    name: "Spec → Autopilot",
    builtin: true,
    mode: "pipeline",
    workerCount: 2,
    isolateWorktrees: true,
    autoVerify: true,
    stages: [{ mode: "spec_swarm", label: "Spec Swarm" }, { mode: "autopilot", label: "Autopilot" }],
  },
  {
    id: "bp-race-audit",
    name: "Race → Audit",
    builtin: true,
    mode: "pipeline",
    workerCount: 2,
    isolateWorktrees: true,
    autoVerify: true,
    stages: [{ mode: "race", label: "Race" }, { mode: "cross_review", label: "Cross-Review" }],
  },
  {
    id: "bp-cbh",
    name: "Council → Build → Harden",
    builtin: true,
    mode: "pipeline",
    workerCount: 2,
    stages: [
      { mode: "council", label: "Blind Council" },
      { mode: "orchestrator", label: "Orchestrator" },
      { mode: "red_blue", label: "Red/Blue" },
    ],
  },
  { id: "bp-evolve", name: "Open-Model Evolve", builtin: true, mode: "best_of_n", workerCount: 3, isolateWorktrees: true, autoVerify: true },
  { id: "bp-cascade", name: "Adaptive Cascade", builtin: true, mode: "cascade", workerCount: 2, isolateWorktrees: true, autoVerify: true },
  { id: "bp-tdd", name: "TDD Red→Green", builtin: true, mode: "tdd", workerCount: 2, roles: ["tester", "implementer"], isolateWorktrees: true, autoVerify: true },
  { id: "bp-frontier", name: "Frontier Trio", builtin: true, mode: "orchestrator", workerCount: 3, roles: ["architect", "implementer", "tester"], isolateWorktrees: true, autoVerify: true },
  { id: "bp-redblue", name: "Red / Blue", builtin: true, mode: "red_blue", workerCount: 1 },
  { id: "bp-council", name: "Blind Council", builtin: true, mode: "council", workerCount: 3 },
];

const ROLE_CYCLE = ["architect", "implementer", "reviewer", "tester"] as const;
const EFFORT_CYCLE = ["low", "medium", "high", "extra"] as const;
const EFFORT_LABELS: Record<string, string> = { off: "Off", low: "Low", medium: "Med", high: "High", extra: "Max" };
const TIMEOUT_CYCLE = [0, 60, 180, 300] as const;
const RECIPE_STORAGE_KEY = "crypton.orchRecipes";

type SlotTarget =
  | { kind: "coordinator" }
  | { kind: "reviewer" }
  | { kind: "worker"; index: number };

type Props = {
  config: OrchestratorConfig;
  onChange: (next: OrchestratorConfig) => void;
  cliProviders: CLIProviderInfo[];
  savedProfiles: ProviderProfile[];
  localModels: { name: string }[];
  currentProvider: ProviderKind;
  currentModel: string;
  currentBaseUrl?: string;
  currentApiKey?: string;
  onOpenSwarm?: () => void;
};

function memberKey(m: OrchestratorMember) {
  return `${m.provider}|${m.baseUrl || ""}|${m.model}`;
}

function providerShortTag(provider: string): string {
  switch (provider) {
    case "antigravity-cli": return "Antigravity";
    case "claude-cli": return "Claude";
    case "codex-cli": return "Codex";
    case "gemini-cli": return "Gemini";
    case "opencode-cli": return "OpenCode";
    case "openai": return "API";
    case "ollama": return "Ollama";
    case "native": return "Local";
    default: return provider || "Model";
  }
}

function inferMemberFamily(m: OrchestratorMember): ModelFamily {
  const hint = `${m.provider} ${m.model} ${m.label}`.toLowerCase();
  if (m.provider === "claude-cli" || /claude|sonnet|opus|haiku|anthropic/.test(hint)) return "claude";
  if (m.provider === "gemini-cli" || (m.provider === "antigravity-cli" && !/claude/.test(hint)) || /gemini/.test(hint)) return "gemini";
  if (m.provider === "codex-cli" || /codex/.test(hint)) return "codex";
  if (/gpt-|openai|^o[134]-/.test(hint)) return "openai";
  if (/llama|muse/.test(hint)) return "llama";
  if (/deepseek/.test(hint)) return "deepseek";
  if (/qwen/.test(hint)) return "qwen";
  if (/mistral|nemo/.test(hint)) return "mistral";
  if (/gemma/.test(hint)) return "gemma";
  if (m.provider === "openai") return "openrouter";
  return "generic";
}

function cleanModelDisplayName(m: OrchestratorMember): string {
  const raw = (m.label || m.model || "").trim();
  const noParen = raw.replace(/\s*\([^)]*(?:CLI|Antigravity|Ollama|Native|Local|API)[^)]*\)\s*$/i, "");
  const tail = noParen.includes("/") ? noParen.slice(noParen.lastIndexOf("/") + 1) : noParen;
  const cleaned = tail
    .replace(/\.gguf$/i, "")
    .replace(/-(uncensored|instruct|abliterated|q\d+_[a-z0-9_]+)$/i, "")
    .replace(/-/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  return cleaned || m.model;
}

function groupForProvider(provider: string): "cli" | "api" | "local" {
  if (provider.endsWith("-cli")) return "cli";
  if (provider === "openai") return "api";
  return "local";
}

function TopologyGraph({
  mode,
  coordinator,
  reviewer,
  workers,
  stages,
  onPickSlot,
  onCycleStage,
}: {
  mode: ExecutionMode;
  coordinator: OrchestratorMember;
  reviewer: OrchestratorMember;
  workers: OrchestratorMember[];
  stages: OrchestratorStageSpec[];
  onPickSlot: (slot: SlotTarget) => void;
  onCycleStage: (index: number) => void;
}) {
  const wList = workers.slice(0, 4);
  const count = Math.max(1, wList.length);
  const H = 84;
  const yFor = (idx: number, total: number) => (total === 1 ? 50 : 22 + ((78 - 22) * idx) / (total - 1));
  const labelFor = (m: OrchestratorMember) => {
    const clean = cleanModelDisplayName(m);
    return clean.length > 13 ? `${clean.slice(0, 12)}…` : clean;
  };
  const stageList = stages.length > 0 ? stages : DEFAULT_STAGES;

  return (
    <div className="orch-topo">
      <div className="orch-topo-caption">
        <span>Live topology</span>
        <span className="normal-case tracking-normal text-zinc-500">
          {mode === "pipeline" ? "Click stage to cycle" : "Click node to swap"}
        </span>
      </div>
      <div className="relative w-full" style={{ height: H }}>
        <svg className="h-full w-full" viewBox="0 0 400 100" preserveAspectRatio="none" aria-hidden="true">
          {mode === "auto" && (
            <>
              <path d="M 76 50 L 185 50" stroke="rgba(255,255,255,0.22)" strokeWidth="1.35" fill="none" />
              <path d="M 185 50 C 245 50, 250 22, 326 22" stroke="rgba(125,211,252,0.34)" strokeWidth="1.2" fill="none" strokeDasharray="3 3" />
              <path d="M 185 50 C 245 50, 250 50, 326 50" stroke="rgba(255,91,80,0.45)" strokeWidth="1.3" fill="none" strokeDasharray="3 3" />
              <path d="M 185 50 C 245 50, 250 78, 326 78" stroke="rgba(52,211,153,0.36)" strokeWidth="1.2" fill="none" strokeDasharray="3 3" />
            </>
          )}
          {mode === "orchestrator" && wList.map((_, i) => {
            const wy = yFor(i, count);
            return (
              <g key={i}>
                <path d={`M 68 50 C 145 50, 130 ${wy}, 200 ${wy}`} stroke="rgba(255,255,255,0.16)" strokeWidth="1.25" fill="none" />
                <path d={`M 200 ${wy} C 270 ${wy}, 260 50, 338 50`} stroke="rgba(255,91,80,0.28)" strokeWidth="1.25" fill="none" strokeDasharray="3 3" />
              </g>
            );
          })}
          {mode === "cross_review" && (
            <>
              <path d="M 112 42 Q 200 14 288 42" stroke="rgba(255,255,255,0.22)" strokeWidth="1.3" fill="none" />
              <path d="M 288 58 Q 200 86 112 58" stroke="rgba(255,91,80,0.42)" strokeWidth="1.3" fill="none" strokeDasharray="3 3" />
            </>
          )}
          {mode === "red_blue" && (
            <>
              <path d="M 108 42 Q 200 10 292 42" stroke="rgba(56,189,248,0.45)" strokeWidth="1.4" fill="none" />
              <path d="M 292 58 Q 200 90 108 58" stroke="rgba(248,113,113,0.52)" strokeWidth="1.4" fill="none" strokeDasharray="3 3" />
            </>
          )}
          {mode === "spec_swarm" && wList.map((_, i) => {
            const wy = yFor(i, count);
            return (
              <g key={i}>
                <path d={`M 74 50 L 200 ${wy}`} stroke="rgba(167,139,250,0.34)" strokeWidth="1.25" fill="none" />
                <path d={`M 200 ${wy} L 332 50`} stroke="rgba(52,211,153,0.38)" strokeWidth="1.25" fill="none" strokeDasharray="3 3" />
              </g>
            );
          })}
          {mode === "race" && wList.map((_, i) => {
            const wy = yFor(i, count);
            return (
              <g key={i}>
                <path d={`M 62 50 L 185 ${wy}`} stroke="rgba(255,255,255,0.16)" strokeWidth="1.25" fill="none" />
                <path d={`M 185 ${wy} L 336 50`} stroke="rgba(250,204,21,0.34)" strokeWidth="1.25" fill="none" />
              </g>
            );
          })}
          {mode === "council" && wList.map((_, i) => {
            const wy = yFor(i, count);
            return (
              <g key={i}>
                <path d={`M 90 ${wy} C 180 ${wy}, 190 50, 255 50`} stroke="rgba(125,211,252,0.28)" strokeWidth="1.25" fill="none" />
                <path d="M 255 50 L 342 50" stroke="rgba(52,211,153,0.4)" strokeWidth="1.4" fill="none" />
                {i < count - 1 && (
                  <path d={`M 90 ${wy} L 90 ${yFor(i + 1, count)}`} stroke="rgba(255,255,255,0.12)" strokeWidth="1" strokeDasharray="2 3" fill="none" />
                )}
              </g>
            );
          })}
          {mode === "best_of_n" && (
            <>
              <path d="M 60 50 L 160 22" stroke="rgba(251,146,60,0.42)" strokeWidth="1.25" fill="none" />
              <path d="M 60 50 L 160 50" stroke="rgba(251,146,60,0.52)" strokeWidth="1.25" fill="none" />
              <path d="M 60 50 L 160 78" stroke="rgba(251,146,60,0.42)" strokeWidth="1.25" fill="none" />
              <path d="M 160 22 C 215 22, 220 50, 260 50" stroke="rgba(52,211,153,0.38)" strokeWidth="1.2" fill="none" strokeDasharray="3 3" />
              <path d="M 160 50 L 260 50" stroke="rgba(52,211,153,0.48)" strokeWidth="1.3" fill="none" />
              <path d="M 160 78 C 215 78, 220 50, 260 50" stroke="rgba(52,211,153,0.38)" strokeWidth="1.2" fill="none" strokeDasharray="3 3" />
              <path d="M 260 50 L 340 50" stroke="rgba(250,204,21,0.5)" strokeWidth="1.4" fill="none" />
            </>
          )}
          {mode === "cascade" && (
            <>
              <path d="M 86 50 L 195 50" stroke="rgba(255,255,255,0.28)" strokeWidth="1.35" fill="none" />
              <path d="M 195 50 C 245 50, 250 28, 326 28" stroke="rgba(52,211,153,0.5)" strokeWidth="1.3" fill="none" />
              <path d="M 195 50 C 245 50, 250 74, 326 74" stroke="rgba(251,146,60,0.5)" strokeWidth="1.3" fill="none" strokeDasharray="3 3" />
            </>
          )}
          {mode === "tdd" && (
            <>
              <path d="M 80 50 L 200 50" stroke="rgba(248,113,113,0.55)" strokeWidth="1.35" fill="none" />
              <path d="M 200 50 L 320 50" stroke="rgba(52,211,153,0.55)" strokeWidth="1.35" fill="none" />
              <path d="M 320 58 Q 200 92 80 58" stroke="rgba(56,189,248,0.35)" strokeWidth="1.1" fill="none" strokeDasharray="3 3" />
            </>
          )}
          {mode === "autopilot" && (
            <>
              <path d="M 110 50 L 210 50" stroke="rgba(255,255,255,0.24)" strokeWidth="1.35" fill="none" />
              <path d="M 210 50 L 315 50" stroke="rgba(52,211,153,0.42)" strokeWidth="1.35" fill="none" />
              <path d="M 315 58 Q 210 92 110 58" stroke="rgba(251,191,36,0.32)" strokeWidth="1.2" fill="none" strokeDasharray="3 3" />
            </>
          )}
          {mode === "pipeline" && stageList.map((_, i) => {
            if (i === stageList.length - 1) return null;
            const x1 = 48 + (304 * i) / Math.max(1, stageList.length - 1);
            const x2 = 48 + (304 * (i + 1)) / Math.max(1, stageList.length - 1);
            return (
              <path key={i} d={`M ${x1} 50 L ${x2} 50`} stroke="rgba(255,91,80,0.48)" strokeWidth="1.4" fill="none" strokeDasharray="4 3" />
            );
          })}
        </svg>

        {mode === "auto" && (
          <>
            <div className="orch-topo-node pointer-events-none" style={{ left: "18%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-zinc-300">IN</span>
              <span className="orch-topo-tag">Prompt</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "46%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-red-300">AUTO</span>
              <span className="orch-topo-tag">Meta-Router</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "82%", top: "22%" }}>
              <span className="orch-topo-tag text-sky-300">Council</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "82%", top: "50%" }}>
              <span className="orch-topo-tag text-red-300">Red/Blue</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "82%", top: "78%" }}>
              <span className="orch-topo-tag text-emerald-300">Spec / Auto</span>
            </div>
          </>
        )}
        {mode === "orchestrator" && (
          <>
            <button type="button" onClick={() => onPickSlot({ kind: "coordinator" })} className="orch-topo-node" style={{ left: "17%", top: "50%" }}>
              <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(coordinator)} className="size-3.5" /></span>
              <span className="orch-topo-tag">Coord</span>
            </button>
            {wList.map((wk, i) => (
              <button key={wk.id || i} type="button" onClick={() => onPickSlot({ kind: "worker", index: i })} className="orch-topo-node" style={{ left: "50%", top: `${yFor(i, count)}%` }}>
                <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(wk)} className="size-3.5" /></span>
              </button>
            ))}
            <div className="orch-topo-node pointer-events-none" style={{ left: "84%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-red-300">SUM</span>
              <span className="orch-topo-tag">Synthesis</span>
            </div>
          </>
        )}

        {(mode === "cross_review" || mode === "red_blue") && (
          <>
            <button type="button" onClick={() => onPickSlot({ kind: "worker", index: 0 })} className="orch-topo-node" style={{ left: "27%", top: "50%" }}>
              <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(wList[0] || coordinator)} className="size-3.5" /></span>
              <span className="orch-topo-tag">{mode === "red_blue" ? "Blue Build" : labelFor(wList[0] || coordinator)}</span>
            </button>
            <button type="button" onClick={() => onPickSlot({ kind: "reviewer" })} className="orch-topo-node" style={{ left: "73%", top: "50%" }}>
              <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(reviewer)} className="size-3.5" /></span>
              <span className="orch-topo-tag">{mode === "red_blue" ? "Red Break" : labelFor(reviewer)}</span>
            </button>
          </>
        )}

        {mode === "spec_swarm" && (
          <>
            <button type="button" onClick={() => onPickSlot({ kind: "coordinator" })} className="orch-topo-node" style={{ left: "18%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-violet-300">SPEC</span>
              <span className="orch-topo-tag">Contract</span>
            </button>
            {wList.map((wk, i) => (
              <button key={wk.id || i} type="button" onClick={() => onPickSlot({ kind: "worker", index: i })} className="orch-topo-node" style={{ left: "50%", top: `${yFor(i, count)}%` }}>
                <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(wk)} className="size-3.5" /></span>
              </button>
            ))}
            <div className="orch-topo-node pointer-events-none" style={{ left: "83%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-emerald-300">CHK</span>
              <span className="orch-topo-tag">Merge OK</span>
            </div>
          </>
        )}

        {mode === "race" && (
          <>
            <div className="orch-topo-node pointer-events-none" style={{ left: "15%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-zinc-300">IN</span>
              <span className="orch-topo-tag">Prompt</span>
            </div>
            {wList.map((wk, i) => (
              <button key={wk.id || i} type="button" onClick={() => onPickSlot({ kind: "worker", index: i })} className="orch-topo-node" style={{ left: "46%", top: `${yFor(i, count)}%` }}>
                <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(wk)} className="size-3.5" /></span>
              </button>
            ))}
            <div className="orch-topo-node pointer-events-none" style={{ left: "84%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-amber-300">WIN</span>
              <span className="orch-topo-tag">Best diff</span>
            </div>
          </>
        )}

        {mode === "council" && (
          <>
            {wList.map((wk, i) => (
              <button key={wk.id || i} type="button" onClick={() => onPickSlot({ kind: "worker", index: i })} className="orch-topo-node" style={{ left: "22%", top: `${yFor(i, count)}%` }}>
                <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(wk)} className="size-3.5" /></span>
              </button>
            ))}
            <div className="orch-topo-node pointer-events-none" style={{ left: "64%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-sky-300">%</span>
              <span className="orch-topo-tag">Peer vote</span>
            </div>
            <button type="button" onClick={() => onPickSlot({ kind: "coordinator" })} className="orch-topo-node" style={{ left: "86%", top: "50%" }}>
              <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(coordinator)} className="size-3.5" /></span>
              <span className="orch-topo-tag">Chair</span>
            </button>
          </>
        )}

        {mode === "best_of_n" && (
          <>
            <button type="button" onClick={() => onPickSlot({ kind: "worker", index: 0 })} className="orch-topo-node" style={{ left: "14%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-orange-300">1/N</span>
              <span className="orch-topo-tag">Seeds</span>
            </button>
            <div className="orch-topo-node pointer-events-none" style={{ left: "40%", top: "22%" }}>
              <span className="orch-topo-tag text-zinc-300">t=0.15</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "40%", top: "50%" }}>
              <span className="orch-topo-tag text-orange-200">t=0.50</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "40%", top: "78%" }}>
              <span className="orch-topo-tag text-zinc-300">t=0.85</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "65%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-emerald-300">G2</span>
              <span className="orch-topo-tag">Verify/Evolve</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "86%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-amber-300">WIN</span>
              <span className="orch-topo-tag">Best</span>
            </div>
          </>
        )}

        {mode === "cascade" && (
          <>
            <button type="button" onClick={() => onPickSlot({ kind: "worker", index: 0 })} className="orch-topo-node" style={{ left: "21%", top: "50%" }}>
              <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(wList[0] || coordinator)} className="size-3.5" /></span>
              <span className="orch-topo-tag">Fast Draft</span>
            </button>
            <div className="orch-topo-node pointer-events-none" style={{ left: "49%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-sky-300">CHK</span>
              <span className="orch-topo-tag">Verify Gate</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "82%", top: "28%" }}>
              <span className="orch-topo-tag text-emerald-300">Pass · Done</span>
            </div>
            <button type="button" onClick={() => onPickSlot({ kind: "reviewer" })} className="orch-topo-node" style={{ left: "82%", top: "74%" }}>
              <span className="orch-topo-tag text-orange-300">Fail · Escalate</span>
            </button>
          </>
        )}

        {mode === "tdd" && (
          <>
            <button type="button" onClick={() => onPickSlot({ kind: "worker", index: 0 })} className="orch-topo-node" style={{ left: "20%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-red-300">RED</span>
              <span className="orch-topo-tag">Fail Tests</span>
            </button>
            <button type="button" onClick={() => onPickSlot({ kind: "worker", index: 1 })} className="orch-topo-node" style={{ left: "50%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-emerald-300">GRN</span>
              <span className="orch-topo-tag">Min Fix</span>
            </button>
            <button type="button" onClick={() => onPickSlot({ kind: "reviewer" })} className="orch-topo-node" style={{ left: "80%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-sky-300">REF</span>
              <span className="orch-topo-tag">Refactor</span>
            </button>
          </>
        )}

        {mode === "autopilot" && (
          <>
            <button type="button" onClick={() => onPickSlot({ kind: "worker", index: 0 })} className="orch-topo-node" style={{ left: "27%", top: "50%" }}>
              <span className="orch-topo-dot"><ModelBrandIcon family={inferMemberFamily(wList[0] || coordinator)} className="size-3.5" /></span>
              <span className="orch-topo-tag">{labelFor(wList[0] || coordinator)}</span>
            </button>
            <div className="orch-topo-node pointer-events-none" style={{ left: "53%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-emerald-300">TST</span>
              <span className="orch-topo-tag">Verify</span>
            </div>
            <div className="orch-topo-node pointer-events-none" style={{ left: "79%", top: "50%" }}>
              <span className="orch-topo-dot text-[9px] font-semibold text-amber-300">OK</span>
              <span className="orch-topo-tag">Done/Heal</span>
            </div>
          </>
        )}

        {mode === "pipeline" && stageList.map((st, i) => {
          const leftPct = stageList.length === 1 ? 50 : 12 + (76 * i) / (stageList.length - 1);
          return (
            <button
              key={`${st.mode}-${i}`}
              type="button"
              onClick={() => onCycleStage(i)}
              className="orch-topo-node"
              style={{ left: `${leftPct}%`, top: "50%" }}
              title="Click to cycle stage topology"
            >
              <span className="orch-topo-dot text-[9.5px] font-semibold text-red-300">{i + 1}</span>
              <span className="orch-topo-tag">{st.label || CHAIN_LABELS[st.mode]}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

export default function OrchestratorSelector({
  config,
  onChange,
  cliProviders,
  savedProfiles,
  localModels,
  currentProvider,
  currentModel,
  currentBaseUrl,
  currentApiKey,
  onOpenSwarm,
}: Props) {
  const [open, setOpen] = useState(false);
  const [pickingSlot, setPickingSlot] = useState<SlotTarget | null>(null);
  const [search, setSearch] = useState("");
  const [loadingPreset, setLoadingPreset] = useState(false);
  const [presetBadge, setPresetBadge] = useState("");
  const [savingRecipe, setSavingRecipe] = useState(false);
  const [recipeName, setRecipeName] = useState("");
  const [activeRecipeId, setActiveRecipeId] = useState("");
  const [customRecipes, setCustomRecipes] = useState<SavedRecipe[]>(() => {
    try {
      const raw = localStorage.getItem(RECIPE_STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) return parsed;
      }
    } catch { /* ignore */ }
    return [];
  });
  const triggerRef = useRef<HTMLButtonElement>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    try { localStorage.setItem(RECIPE_STORAGE_KEY, JSON.stringify(customRecipes)); } catch { /* ignore */ }
  }, [customRecipes]);

  useEffect(() => {
    if (!open) {
      setPickingSlot(null);
      setSearch("");
      setSavingRecipe(false);
      setRecipeName("");
    }
  }, [open]);

  useEffect(() => {
    if (pickingSlot && window.matchMedia("(pointer:fine)").matches) {
      requestAnimationFrame(() => searchRef.current?.focus({ preventScroll: true }));
    }
  }, [pickingSlot]);

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    const trigger = triggerRef.current;
    if (!open || !dialog || !trigger) return;

    const position = () => {
      if (!dialog || !trigger) return;
      const rect = trigger.getBoundingClientRect();
      const above = rect.top - 18;
      const below = window.innerHeight - rect.bottom - 18;
      const floating = window.innerWidth > 620 && Math.max(above, below) >= 340;
      dialog.classList.toggle("is-floating", floating);
      if (!floating) return;
      const down = below > above && above < 430;
      const maxH = Math.max(360, Math.min(520, down ? below : above));
      dialog.style.setProperty("--orch-height", `${maxH}px`);
      const renderedWidth = Math.min(dialog.getBoundingClientRect().width || 650, window.innerWidth - 24);
      const maxLeft = Math.max(12, window.innerWidth - renderedWidth - 12);
      const clampedLeft = Math.max(12, Math.min(rect.left, maxLeft));
      dialog.style.setProperty("--orch-x", `${clampedLeft}px`);
      dialog.style.setProperty("--orch-top", down ? `${rect.bottom + 8}px` : "auto");
      dialog.style.setProperty("--orch-bottom", down ? "auto" : `${window.innerHeight - rect.top + 8}px`);
    };

    if (!dialog.open) dialog.showModal();
    position();
    requestAnimationFrame(position);
    window.addEventListener("resize", position);
    return () => {
      window.removeEventListener("resize", position);
      if (dialog.open) dialog.close();
    };
  }, [open]);

  const catalog = useMemo<OrchestratorMember[]>(() => {
    const items: OrchestratorMember[] = [];
    const seen = new Set<string>();
    const push = (m: OrchestratorMember) => {
      const k = memberKey(m);
      if (!m.model || seen.has(k)) return;
      seen.add(k);
      items.push(m);
    };
    for (const cli of cliProviders) {
      if (!cli.installed || !cli.authenticated) continue;
      for (const m of cli.models || []) {
        push({ id: `${cli.id}-${m.id}`, label: m.label || m.id, provider: cli.id, model: m.id, thinkingLevel: "medium" });
      }
    }
    for (const prof of savedProfiles) {
      push({ id: `prof-${prof.id}`, label: prof.label, provider: "openai", model: prof.label, baseUrl: prof.baseUrl, apiKey: prof.apiKey, thinkingLevel: "medium" });
    }
    if (currentModel && currentModel !== "@auto") {
      push({
        id: `cur-${currentProvider}`,
        label: currentModel,
        provider: currentProvider,
        model: currentModel,
        baseUrl: currentProvider === "openai" ? currentBaseUrl : undefined,
        apiKey: currentProvider === "openai" ? currentApiKey : undefined,
        thinkingLevel: "medium",
      });
    }
    for (const lm of localModels) {
      push({ id: `local-${lm.name}`, label: lm.name, provider: currentProvider === "ollama" ? "ollama" : "native", model: lm.name, thinkingLevel: "medium" });
    }
    return items;
  }, [cliProviders, savedProfiles, localModels, currentProvider, currentModel, currentBaseUrl, currentApiKey]);

  const activeMeta = MODES.find((m) => m.id === config.mode) || MODES[0];
  const isMulti = config.mode !== "single";
  const activeStages = config.stages && config.stages.length > 0 ? config.stages : DEFAULT_STAGES;

  const ensureMember = (preferred?: OrchestratorMember): OrchestratorMember =>
    preferred || catalog[0] || { id: "w1", label: currentModel || "default", provider: currentProvider, model: currentModel || "default", thinkingLevel: "medium" };

  const applyMode = (mode: ExecutionMode) => {
    const next: OrchestratorConfig = { ...config, mode };
    if (mode === "pipeline" && (!next.stages || next.stages.length === 0)) {
      next.stages = [...DEFAULT_STAGES];
    }
    if (mode !== "single") {
      if (!next.coordinator && catalog.length > 0) next.coordinator = catalog[0];
      if (!next.workers.length && catalog.length > 0) {
        const w1 = { ...catalog[0], id: "w1", role: mode === "council" ? "juror" : mode === "red_blue" ? "builder" : "architect" };
        const w2 = catalog[1] ? { ...catalog[1], id: "w2", role: mode === "council" ? "juror" : "reviewer" } : undefined;
        next.workers = w2 && mode !== "autopilot" ? [w1, w2] : [w1];
      }
      if ((mode === "cross_review" || mode === "red_blue") && !next.reviewer) {
        next.reviewer = catalog[1] || catalog[0];
      }
    }
    setActiveRecipeId("");
    setPickingSlot(null);
    onChange(next);
  };

  const autoFillTeam = async (targetMode?: ExecutionMode, targetCount?: number, targetRoles?: string[], extra?: Partial<OrchestratorConfig>) => {
    setLoadingPreset(true);
    setPresetBadge("");
    try {
      const resp = await fetch("/api/agent/orchestrate/presets");
      const data = await resp.json().catch(() => ({}));
      const serverReady: OrchestratorMember[] = Array.isArray(data.ready) ? data.ready : [];
      const merged: OrchestratorMember[] = [];
      const seen = new Set<string>();
      for (const item of [...serverReady, ...catalog]) {
        const k = memberKey(item);
        if (!item.model || seen.has(k)) continue;
        seen.add(k);
        merged.push(item);
      }
      const rank = (m: OrchestratorMember) => (groupForProvider(m.provider) === "cli" ? 0 : groupForProvider(m.provider) === "api" ? 1 : 2);
      merged.sort((a, b) => rank(a) - rank(b));
      if (merged.length === 0) {
        setPresetBadge("No models");
        return;
      }
      const desired = targetCount ?? Math.min(3, merged.length);
      const coordinator = { ...merged[0], thinkingLevel: merged[0].thinkingLevel || "high" };
      const workers = Array.from({ length: Math.min(desired, Math.max(1, merged.length)) }, (_, idx) => {
        const src = merged[idx % merged.length];
        return { ...src, id: `w${idx + 1}`, role: targetRoles?.[idx] || ROLE_CYCLE[idx % ROLE_CYCLE.length], thinkingLevel: src.thinkingLevel || "medium" };
      });
      const reviewer = { ...(merged[1] || merged[0]), thinkingLevel: "high" };
      onChange({
        ...config,
        ...extra,
        mode: targetMode ?? (config.mode === "single" ? "orchestrator" : config.mode),
        coordinator,
        workers,
        reviewer,
        fallbacks: merged.slice(1, 3),
      });
      setPresetBadge(`Filled ${workers.length}`);
      setTimeout(() => setPresetBadge(""), 2000);
    } catch {
      setPresetBadge("Error");
    } finally {
      setLoadingPreset(false);
    }
  };

  const runSmartTeam = async () => {
    setLoadingPreset(true);
    try {
      const pRes = await fetch("/api/agent/orchestrate/presets");
      const pData = pRes.ok ? await pRes.json() : { ready: [] };
      const ready = Array.isArray(pData.ready) ? pData.ready : [];
      const recRes = await fetch("/api/agent/orchestrate/recommend-team", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ prompt: "tdd refactor implement", ready, preferLocalWorkers: true }),
      });
      if (recRes.ok) {
        const rec = await recRes.json();
        if (rec.coordinator && Array.isArray(rec.workers) && rec.workers.length > 0) {
          onChange({
            ...config,
            mode: rec.routing?.chosenMode && rec.routing.chosenMode !== "pipeline" ? rec.routing.chosenMode : config.mode,
            coordinator: rec.coordinator,
            reviewer: rec.reviewer || config.reviewer,
            workers: rec.workers.map((w: OrchestratorMember, i: number) => ({ ...w, id: w.id || `w${i + 1}` })),
            isolateWorktrees: true,
            autoVerify: true,
          });
        }
      }
    } catch { /* ignore */ } finally {
      setLoadingPreset(false);
    }
  };

  const applyRecipe = (r: SavedRecipe) => {
    setActiveRecipeId(r.id);
    if (r.customConfig) {
      onChange(r.customConfig);
      return;
    }
    void autoFillTeam(r.mode, r.workerCount, r.roles, {
      stages: r.stages ? r.stages.map((s) => ({ ...s })) : config.stages,
      isolateWorktrees: r.isolateWorktrees ?? config.isolateWorktrees,
      autoVerify: r.autoVerify ?? config.autoVerify,
      timeoutSecs: r.timeoutSecs ?? config.timeoutSecs,
    });
  };

  const saveCurrentRecipe = () => {
    const clean = recipeName.trim();
    if (!clean) return;
    const item: SavedRecipe = {
      id: `user-${Date.now().toString(36)}`,
      name: clean.slice(0, 22),
      mode: config.mode,
      customConfig: JSON.parse(JSON.stringify(config)),
    };
    setCustomRecipes((prev) => [item, ...prev].slice(0, 6));
    setActiveRecipeId(item.id);
    setRecipeName("");
    setSavingRecipe(false);
  };

  const cycleStage = (index: number) => {
    const stages = [...activeStages];
    const cur = stages[index]?.mode || "council";
    const nextMode = CHAIN_CYCLE[(CHAIN_CYCLE.indexOf(cur) + 1) % CHAIN_CYCLE.length];
    stages[index] = { mode: nextMode, label: CHAIN_LABELS[nextMode] };
    onChange({ ...config, mode: "pipeline", stages });
  };

  const addStage = () => {
    if (activeStages.length >= 4) return;
    const nextMode = CHAIN_CYCLE[activeStages.length % CHAIN_CYCLE.length];
    onChange({ ...config, mode: "pipeline", stages: [...activeStages, { mode: nextMode, label: CHAIN_LABELS[nextMode] }] });
  };

  const removeStage = (index: number) => {
    if (activeStages.length <= 1) return;
    onChange({ ...config, mode: "pipeline", stages: activeStages.filter((_, i) => i !== index) });
  };

  const assignSlot = (member: OrchestratorMember) => {
    if (!pickingSlot) return;
    setActiveRecipeId("");
    if (pickingSlot.kind === "coordinator") {
      onChange({ ...config, coordinator: { ...member, thinkingLevel: config.coordinator?.thinkingLevel || "high" } });
    } else if (pickingSlot.kind === "reviewer") {
      onChange({ ...config, reviewer: { ...member, thinkingLevel: config.reviewer?.thinkingLevel || "high" } });
    } else {
      const workers = [...config.workers];
      const existing = workers[pickingSlot.index];
      workers[pickingSlot.index] = { ...member, id: existing?.id || `w${pickingSlot.index + 1}`, role: existing?.role || "architect", thinkingLevel: existing?.thinkingLevel || "medium" };
      onChange({ ...config, workers });
    }
    setPickingSlot(null);
    setSearch("");
  };

  const cycleRole = (idx: number) => {
    const workers = [...config.workers];
    const cur = (workers[idx]?.role || "architect").toLowerCase();
    const pos = ROLE_CYCLE.indexOf(cur as (typeof ROLE_CYCLE)[number]);
    workers[idx] = { ...workers[idx], role: ROLE_CYCLE[(pos + 1) % ROLE_CYCLE.length] };
    onChange({ ...config, workers });
  };

  const cycleEffort = (target: SlotTarget) => {
    const step = (cur?: string) => EFFORT_CYCLE[(EFFORT_CYCLE.indexOf((cur || "medium") as (typeof EFFORT_CYCLE)[number]) + 1) % EFFORT_CYCLE.length];
    if (target.kind === "coordinator") {
      const m = ensureMember(config.coordinator);
      onChange({ ...config, coordinator: { ...m, thinkingLevel: step(m.thinkingLevel) } });
    } else if (target.kind === "reviewer") {
      const m = ensureMember(config.reviewer || config.coordinator);
      onChange({ ...config, reviewer: { ...m, thinkingLevel: step(m.thinkingLevel) } });
    } else {
      const workers = [...config.workers];
      workers[target.index] = { ...workers[target.index], thinkingLevel: step(workers[target.index]?.thinkingLevel) };
      onChange({ ...config, workers });
    }
  };

  const cycleTimeout = () => {
    const cur = config.timeoutSecs || 0;
    const pos = TIMEOUT_CYCLE.indexOf(cur as (typeof TIMEOUT_CYCLE)[number]);
    onChange({ ...config, timeoutSecs: TIMEOUT_CYCLE[(pos + 1) % TIMEOUT_CYCLE.length] });
  };

  const addWorker = () => {
    if (config.workers.length >= 4) return;
    const pick = catalog[config.workers.length % Math.max(1, catalog.length)] || ensureMember();
    onChange({
      ...config,
      workers: [...config.workers, { ...pick, id: `w${Date.now().toString(36)}`, role: ROLE_CYCLE[config.workers.length % ROLE_CYCLE.length], thinkingLevel: "medium" }],
    });
  };

  const removeWorker = (idx: number) => {
    if (config.workers.length <= 1) return;
    onChange({ ...config, workers: config.workers.filter((_, i) => i !== idx) });
  };

  const currentSlotMember = pickingSlot
    ? pickingSlot.kind === "coordinator"
      ? config.coordinator
      : pickingSlot.kind === "reviewer"
        ? config.reviewer || config.coordinator
        : config.workers[pickingSlot.index]
    : undefined;
  const currentSlotKey = currentSlotMember ? memberKey(currentSlotMember) : "";

  const filteredGroups = useMemo(() => {
    const q = search.trim().toLowerCase();
    const matches = catalog.filter(
      (m) =>
        !q ||
        cleanModelDisplayName(m).toLowerCase().includes(q) ||
        m.model.toLowerCase().includes(q) ||
        providerShortTag(m.provider).toLowerCase().includes(q),
    );
    return [
      { id: "cli", label: "Connected CLIs", items: matches.filter((m) => groupForProvider(m.provider) === "cli") },
      { id: "api", label: "Cloud APIs", items: matches.filter((m) => groupForProvider(m.provider) === "api") },
      { id: "local", label: "Local Models", items: matches.filter((m) => groupForProvider(m.provider) === "local") },
    ].filter((g) => g.items.length > 0);
  }, [catalog, search]);

  const badgeMembers = config.workers.slice(0, 3);
  const coordMember = ensureMember(config.coordinator);
  const revMember = ensureMember(config.reviewer || config.coordinator);

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        onClick={() => setOpen((v) => !v)}
        title="Multi-model execution mode"
        className={cn(
          "flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-[11px] font-medium transition-colors cursor-pointer",
          isMulti
            ? "border-red-500/40 bg-red-500/12 text-red-100 hover:bg-red-500/20"
            : "border-white/[0.08] bg-white/[0.04] text-zinc-300 hover:border-white/[0.16] hover:text-white",
        )}
      >
        {isMulti && badgeMembers.length > 0 ? (
          <span className="flex items-center -space-x-1">
            {badgeMembers.map((bm, i) => (
              <span key={`${bm.id}-${i}`} className="flex size-4 items-center justify-center rounded-full border border-black/80 bg-[#18181c]">
                <ModelBrandIcon family={inferMemberFamily(bm)} className="size-2.5" />
              </span>
            ))}
          </span>
        ) : (
          <Layers size={12} className="text-zinc-400" />
        )}
        <span>{activeMeta.short}</span>
        {isMulti && (
          <span className="text-[10px] text-zinc-300 tabular-nums">
            {config.mode === "pipeline" ? `${activeStages.length}s` : config.workers.length}
          </span>
        )}
        <ChevronDown size={11} className="opacity-60" />
      </button>

      {open && (
        <dialog
          ref={dialogRef}
          className="orch-picker"
          aria-label="Orchestrator mode settings"
          onCancel={(e) => { e.preventDefault(); setOpen(false); }}
          onClick={(e) => { if (e.target === dialogRef.current) setOpen(false); }}
        >
          <div className="orch-layout">
            <div className="orch-grid">
              {/* Left rail: borderless execution modes with spring indicator */}
              <div className="orch-modes">
                <div className="orch-modes-heading">Topology</div>
                {MODES.map((m) => {
                  const Icon = m.icon;
                  const active = config.mode === m.id;
                  return (
                    <button key={m.id} type="button" onClick={() => applyMode(m.id)} className={cn("orch-mode-btn", active && "is-active")}>
                      {active && (
                        <SpringHighlight
                          layoutId="orch-mode-pill"
                          className="absolute inset-0 -z-10 rounded-lg bg-white/[0.065]"
                        />
                      )}
                      <Icon size={13} className="orch-mode-icon" strokeWidth={1.9} />
                      <div className="min-w-0">
                        <div className="orch-mode-title">{m.label}</div>
                        <div className="orch-mode-desc">{m.desc}</div>
                      </div>
                    </button>
                  );
                })}
              </div>

              {/* Right stage: zero-card hairline studio */}
              <div className="orch-stage">
                {pickingSlot ? (
                  <>
                    <div className="orch-stage-head">
                      <button
                        type="button"
                        onClick={() => { setPickingSlot(null); setSearch(""); }}
                        className="flex items-center gap-1.5 border-0 bg-transparent p-0 text-[12px] font-medium text-zinc-300 hover:text-white cursor-pointer"
                      >
                        <ArrowLeft size={13} />
                        <span>
                          Swap {pickingSlot.kind === "coordinator" ? "Coordinator" : pickingSlot.kind === "reviewer" ? "Reviewer" : `Worker ${pickingSlot.index + 1}`}
                        </span>
                      </button>
                      <span className="text-[10.5px] text-zinc-500">{catalog.length} models</span>
                    </div>
                    <div className="orch-search-wrap">
                      <Search size={13} className="shrink-0 text-zinc-500" />
                      <input
                        ref={searchRef}
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        placeholder="Search models or providers…"
                        className="orch-search-input"
                      />
                    </div>
                    <div className="orch-stage-scroll">
                      {filteredGroups.length === 0 ? (
                        <div className="py-10 text-center text-[11.5px] text-zinc-500">No matching models.</div>
                      ) : (
                        filteredGroups.map((group) => (
                          <div key={group.id}>
                            <div className="orch-section-label"><span>{group.label}</span></div>
                            {group.items.map((item) => {
                              const key = memberKey(item);
                              const selected = key === currentSlotKey;
                              return (
                                <div key={key} className={cn("orch-row", selected && "bg-white/[0.05]")}>
                                  <button type="button" onClick={() => assignSlot(item)} className="orch-row-main">
                                    <ModelBrandIcon family={inferMemberFamily(item)} className="size-4" />
                                    <span className="min-w-0 flex-1 truncate text-[12px] font-medium text-zinc-100">
                                      {cleanModelDisplayName(item)}
                                    </span>
                                    <span className="shrink-0 text-[10.5px] text-zinc-500">{providerShortTag(item.provider)}</span>
                                    {selected && <Check size={13} className="shrink-0 text-red-400" />}
                                  </button>
                                </div>
                              );
                            })}
                          </div>
                        ))
                      )}
                    </div>
                  </>
                ) : (
                  <>
                    {/* Blueprints & chained recipes strip */}
                    <div className="orch-recipes">
                      {[...BUILTIN_RECIPES, ...customRecipes].map((r) => (
                        <span key={r.id} className="inline-flex items-center gap-1">
                          <button
                            type="button"
                            onClick={() => applyRecipe(r)}
                            className={cn("orch-recipe-tab", activeRecipeId === r.id && "is-active")}
                          >
                            {activeRecipeId === r.id && (
                              <SpringHighlight
                                layoutId="orch-recipe-underline"
                                className="absolute inset-x-0 -bottom-[9px] h-[1.5px] bg-[var(--accent,#ff5b50)]"
                              />
                            )}
                            {r.name}
                          </button>
                          {!r.builtin && (
                            <button
                              type="button"
                              aria-label={`Delete recipe ${r.name}`}
                              onClick={() => setCustomRecipes((prev) => prev.filter((x) => x.id !== r.id))}
                              className="border-0 bg-transparent p-0 text-zinc-600 hover:text-red-400 cursor-pointer"
                            >
                              <X size={10} />
                            </button>
                          )}
                        </span>
                      ))}
                      {isMulti && !savingRecipe && (
                        <button
                          type="button"
                          onClick={() => setSavingRecipe(true)}
                          className="orch-recipe-tab ml-auto text-zinc-500 hover:text-zinc-200"
                          title="Save current topology as recipe"
                        >
                          <BookmarkPlus size={11} /> Save
                        </button>
                      )}
                      {savingRecipe && (
                        <form onSubmit={(e) => { e.preventDefault(); saveCurrentRecipe(); }} className="ml-auto inline-flex items-center gap-1">
                          <input
                            autoFocus
                            value={recipeName}
                            onChange={(e) => setRecipeName(e.target.value)}
                            placeholder="Recipe name"
                            className="w-24 border-b border-white/25 bg-transparent text-[11px] text-white outline-none"
                          />
                          <button type="submit" className="border-0 bg-transparent p-0 text-emerald-400 cursor-pointer"><Check size={12} /></button>
                          <button type="button" onClick={() => setSavingRecipe(false)} className="border-0 bg-transparent p-0 text-zinc-500 cursor-pointer"><X size={11} /></button>
                        </form>
                      )}
                    </div>

                    {isMulti && (
                      <TopologyGraph
                        mode={config.mode}
                        coordinator={coordMember}
                        reviewer={revMember}
                        workers={config.workers}
                        stages={activeStages}
                        onPickSlot={setPickingSlot}
                        onCycleStage={cycleStage}
                      />
                    )}

                    <div className="orch-stage-head">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className="truncate text-[12px] font-semibold text-white">{activeMeta.label} Team</span>
                        {presetBadge && <span className="text-[10px] font-medium text-emerald-400">{presetBadge}</span>}
                      </div>
                      <div className="flex items-center gap-2.5">
                        {isMulti && config.mode === "pipeline" && activeStages.length < 4 && (
                          <button
                            type="button"
                            onClick={addStage}
                            className="inline-flex items-center gap-0.5 border-0 bg-transparent p-0 text-[11px] font-medium text-red-300 hover:text-red-200 cursor-pointer"
                          >
                            <Plus size={11} /> Stage
                          </button>
                        )}
                        {isMulti && config.mode !== "autopilot" && config.workers.length < 4 && (
                          <button
                            type="button"
                            onClick={addWorker}
                            className="inline-flex items-center gap-0.5 border-0 bg-transparent p-0 text-[11px] font-medium text-red-300 hover:text-red-200 cursor-pointer"
                          >
                            <Plus size={11} /> Worker
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => void runSmartTeam()}
                          disabled={loadingPreset}
                          title="Pick optimal team from leaderboard + local open-weight workers"
                          className="inline-flex items-center gap-1 border-0 bg-transparent p-0 text-[11px] font-medium text-sky-300 hover:text-sky-200 disabled:opacity-50 cursor-pointer"
                        >
                          <Sparkles size={10.5} />
                          Smart Team
                        </button>
                        <button
                          type="button"
                          onClick={() => void autoFillTeam()}
                          disabled={loadingPreset}
                          className="inline-flex items-center gap-1 border-0 bg-transparent p-0 text-[11px] font-medium text-zinc-400 hover:text-white disabled:opacity-50 cursor-pointer"
                        >
                          <RefreshCw size={10.5} className={loadingPreset ? "animate-spin" : ""} />
                          Auto-fill
                        </button>
                      </div>
                    </div>

                    <div className="orch-stage-scroll">
                      {!isMulti ? (
                        <div className="flex flex-col items-center justify-center px-6 py-10 text-center">
                          <div className="text-[12.5px] font-medium text-zinc-200">Single-model mode</div>
                          <p className="mt-1 max-w-[270px] text-[11px] text-zinc-500">
                            Pick a chained recipe above (like Council → Harden) or select any topology on the left.
                          </p>
                        </div>
                      ) : (
                        <>
                          {config.mode === "pipeline" && (
                            <>
                              <div className="orch-section-label">
                                <span>Chained Stages</span>
                                <span className="tabular-nums">{activeStages.length}/4</span>
                              </div>
                              {activeStages.map((st, idx) => (
                                <div key={`${st.mode}-${idx}`} className="orch-row">
                                  <button type="button" onClick={() => cycleStage(idx)} className="orch-row-main">
                                    <span className="w-4 text-center font-mono text-[10.5px] text-red-300">{idx + 1}</span>
                                    <span className="min-w-0 flex-1 truncate text-[12px] font-medium text-zinc-100">
                                      {st.label || CHAIN_LABELS[st.mode]}
                                    </span>
                                    <span className="shrink-0 text-[10px] text-zinc-500">click to cycle</span>
                                  </button>
                                  {activeStages.length > 1 && (
                                    <button type="button" aria-label="Remove stage" onClick={() => removeStage(idx)} className="orch-row-del">
                                      <Trash2 size={12} />
                                    </button>
                                  )}
                                </div>
                              ))}
                            </>
                          )}

                          {(config.mode === "auto" || config.mode === "orchestrator" || config.mode === "cross_review" || config.mode === "red_blue" || config.mode === "council" || config.mode === "spec_swarm") && (() => {
                            const slotKind: "coordinator" | "reviewer" = (config.mode === "cross_review" || config.mode === "red_blue") ? "reviewer" : "coordinator";
                            const m = slotKind === "reviewer" ? revMember : coordMember;
                            const label = config.mode === "council" ? "Chair" : config.mode === "red_blue" ? "Red Breaker" : config.mode === "spec_swarm" ? "Architect" : slotKind === "reviewer" ? "Reviewer" : "Coordinator";
                            return (
                              <>
                                <div className="orch-section-label"><span>{label}</span></div>
                                <div className="orch-row">
                                  <button type="button" onClick={() => setPickingSlot({ kind: slotKind })} className="orch-row-main">
                                    <ModelBrandIcon family={inferMemberFamily(m)} className="size-4" />
                                    <span className="min-w-0 flex-1 truncate text-[12px] font-medium text-zinc-100">{cleanModelDisplayName(m)}</span>
                                    <span className="shrink-0 text-[10.5px] text-zinc-500">{providerShortTag(m.provider)}</span>
                                  </button>
                                  <button type="button" title="Cycle thinking effort" onClick={() => cycleEffort({ kind: slotKind })} className="orch-row-action">
                                    {EFFORT_LABELS[m.thinkingLevel || "high"] || "High"}
                                  </button>
                                </div>
                              </>
                            );
                          })()}

                          <div className="orch-section-label">
                            <span>{config.mode === "council" ? "Blind Jurors" : config.mode === "red_blue" ? "Blue Builder" : config.mode === "autopilot" ? "Primary Worker" : "Workers"}</span>
                            <span className="tabular-nums">{config.workers.length}/4</span>
                          </div>
                          {config.workers.map((wk, idx) => (
                            <div key={wk.id || idx} className="orch-row">
                              <button type="button" onClick={() => setPickingSlot({ kind: "worker", index: idx })} className="orch-row-main">
                                <ModelBrandIcon family={inferMemberFamily(wk)} className="size-4" />
                                <span className="min-w-0 flex-1 truncate text-[12px] font-medium text-zinc-100">{cleanModelDisplayName(wk)}</span>
                                <span className="shrink-0 text-[10.5px] text-zinc-500">{providerShortTag(wk.provider)}</span>
                              </button>
                              <button type="button" title="Cycle role" onClick={() => cycleRole(idx)} className="orch-row-action capitalize">
                                {wk.role || "architect"}
                              </button>
                              <button type="button" title="Cycle thinking effort" onClick={() => cycleEffort({ kind: "worker", index: idx })} className="orch-row-action">
                                {EFFORT_LABELS[wk.thinkingLevel || "medium"] || "Med"}
                              </button>
                              {config.workers.length > 1 && (
                                <button type="button" aria-label="Remove worker" onClick={() => removeWorker(idx)} className="orch-row-del">
                                  <Trash2 size={12} />
                                </button>
                              )}
                            </div>
                          ))}
                        </>
                      )}
                    </div>
                  </>
                )}
              </div>
            </div>

            <div className="orch-footer">
              <div className="flex flex-wrap items-center gap-1">
                <button type="button" onClick={() => onChange({ ...config, isolateWorktrees: !config.isolateWorktrees })} className={cn("orch-foot-btn", config.isolateWorktrees && "is-green")}>
                  <GitBranch size={11.5} />
                  Worktrees
                </button>
                <button type="button" onClick={() => onChange({ ...config, autoVerify: !config.autoVerify })} className={cn("orch-foot-btn", config.autoVerify && "is-sky")}>
                  <ShieldCheck size={11.5} />
                  Auto-Verify
                </button>
                <button type="button" onClick={cycleTimeout} title="Cycle swarm timeout guard" className={cn("orch-foot-btn", Boolean(config.timeoutSecs) && "is-amber")}>
                  <Clock size={11.5} />
                  {config.timeoutSecs ? `${config.timeoutSecs}s` : "No cap"}
                </button>
              </div>
              {onOpenSwarm && (
                <button type="button" onClick={() => { onOpenSwarm(); setOpen(false); }} className="orch-foot-btn text-zinc-200 hover:text-white">
                  Swarm Studio
                  <ArrowUpRight size={12} className="text-red-400" />
                </button>
              )}
            </div>
          </div>
        </dialog>
      )}
    </>
  );
}
