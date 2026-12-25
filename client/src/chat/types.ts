export type Attachment = {
  id: string;
  name: string;
  size: number;
  kind: "image" | "text";
  content: string;
  previewUrl?: string;
};

export type InferenceStats = {
  tokPerSec?: string;
  ttft?: string;
  tokens?: number;
};

export type CompareBranch = {
  model: string;
  content: string;
  reasoning?: string;
  thoughtTime?: string;
  stats?: InferenceStats;
  done?: boolean;
};

export type WebSource = {
  title: string;
  url: string;
  snippet: string;
};

export type AgentStep = {
  id?: string;
  tool: string;
  target?: string;
  args: string;
  preview?: string;
  workspace?: string;
  canUndo?: boolean;
  output?: string;
  summary?: string;
  durationMs?: number;
  stepIndex?: number;
  maxSteps?: number;
  status: "running" | "pending_approval" | "done" | "rejected" | "failed" | "undone";
};

export type Message = {
  id: string;
  role: "user" | "assistant";
  content: string;
  apiContent?: string;
  images?: string[];
  generatedImage?: {
    prompt: string;
    url?: string;
    loading?: boolean;
    error?: string;
  };
  generatedVideo?: {
    prompt: string;
    url?: string;
    filename?: string;
    promptId?: string;
    status?: "queued" | "running" | "done" | "error";
    progress?: number;
    step?: number;
    maxSteps?: number;
    stage?: string;
    error?: string;
  };
  attachments?: { name: string; kind: "image" | "text"; previewUrl?: string }[];
  sources?: WebSource[];
  agentSteps?: AgentStep[];
  followups?: { label: string; prompt: string }[];
  planWorkspace?: string;
  checkpointId?: string;
  checkpointWorkspace?: string;
  searchingWeb?: boolean;
  reasoning?: string;
  thoughtTime?: string;
  stats?: InferenceStats;
  rating?: "up" | "down";
  claimVerification?: {
    score: number;
    verified: boolean;
    summary?: string;
    issues?: { severity: string; kind: string; claim: string; detail: string }[];
  };
  compare?: [CompareBranch, CompareBranch];
  model?: string;
  contextSize?: number;
  timestamp: string;
};

export type Thread = {
  id: string;
  pinned?: boolean;
  archived?: boolean;
  unread?: boolean;
  attention?: "approval" | "question" | "handoff" | "done" | "error";
  parentThreadId?: string;
  branchedFromMessageId?: string;
  branchIndex?: number;
  workspaceName?: string;
  cliSessions?: Record<string, string>;
  title: string;
  messages: Message[];
  updatedAt: number;
};

export type OllamaModel = {
  name: string;
  size?: number;
};

export type EffortLevel = "fast" | "balanced" | "deep";

export type ProviderKind =
  | "native"
  | "ollama"
  | "openai"
  | "claude-cli"
  | "codex-cli"
  | "antigravity-cli"
  | "gemini-cli"
  | "opencode-cli";

export type ThinkingLevel = "off" | "low" | "medium" | "high" | "extra";

export type CLIProviderModel = {
  id: string;
  label: string;
  short: string;
  desc?: string;
};

export type CLIProviderInfo = {
  id: "antigravity-cli" | "claude-cli" | "codex-cli" | "gemini-cli" | "opencode-cli";
  name: string;
  cli: string;
  installed: boolean;
  path?: string;
  version?: string;
  authenticated?: boolean;
  authDetail?: string;
  installCmd: string;
  loginHint: string;
  models: CLIProviderModel[];
};

export type ProviderProfile = {
  id: string;
  label: string;
  provider: "openai";
  baseUrl: string;
  apiKey: string;
  family: string;
  modelCount?: number;
  connectedAt?: number;
};

export type Settings = {
  provider: ProviderKind;
  baseUrl: string;
  apiKey: string;
  temperature: number;
  numCtx: number;
  effort: EffortLevel;
  thinkingLevel: ThinkingLevel;
  systemPrompt: string;
  selectedModel: string;
  presetIndex: number;
};

export type WorkspaceItem = {
  name: string;
  path: string;
};
