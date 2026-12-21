import type { EffortLevel } from "./types";

export const EFFORT_PROFILES: Record<
  EffortLevel,
  {
    label: string;
    desc: string;
    numCtx: number;
    temperature: number;
    maxSteps: number;
    stepIdx: number;
  }
> = {
  fast: {
    label: "Fast",
    desc: "Instant replies · 4K ctx · 2 agent steps",
    numCtx: 4096,
    temperature: 0.4,
    maxSteps: 2,
    stepIdx: 0,
  },
  balanced: {
    label: "Balanced",
    desc: "Speed & quality · 8K ctx · 5 agent steps",
    numCtx: 8192,
    temperature: 0.7,
    maxSteps: 5,
    stepIdx: 1,
  },
  deep: {
    label: "Deep",
    desc: "Max reasoning · 16K ctx · 8 agent steps",
    numCtx: 16384,
    temperature: 0.6,
    maxSteps: 8,
    stepIdx: 2,
  },
};

export const BACKEND_PRESETS = [
  { label: "Crypton Native", provider: "native" as const, baseUrl: "" },
  { label: "Ollama", provider: "ollama" as const, baseUrl: "http://127.0.0.1:11434" },
  { label: "LM Studio", provider: "openai" as const, baseUrl: "http://127.0.0.1:1234/v1" },
  { label: "OpenUncensored", provider: "openai" as const, baseUrl: "https://api.openuncensored.com/v1" },
  { label: "OpenRouter", provider: "openai" as const, baseUrl: "https://openrouter.ai/api/v1" },
  { label: "Groq", provider: "openai" as const, baseUrl: "https://api.groq.com/openai/v1" },
];

export const STORAGE_THREADS = "crimsongpt_kashy_threads_v3";
export const STORAGE_ACTIVE_THREAD = "crimsongpt_active_thread_v1";
export const STORAGE_SETTINGS = "crimsongpt_kashy_settings_v3";
export const STORAGE_WORKSPACES = "crimsongpt_workspaces_v1";

export const RECOMMENDED_MODELS = [
  {
    name: "DeepSeek V4 Pro 4B",
    tag: "Uncensored · Light",
    disk: "3.2 GB",
    ram: "6 GB RAM",
    cmd: "ollama pull hf.co/mradermacher/DeepSeek-V4-Pro-Qwen3.5-4B-UNCENSORED-heretic-GGUF:Q4_K_M",
  },
  {
    name: "Llama 3 Lexi 8B",
    tag: "Uncensored · Balanced",
    disk: "4.9 GB",
    ram: "8–10 GB RAM",
    cmd: "ollama pull godmoded/llama3-lexi-uncensored:latest",
  },
  {
    name: "Dolphin Mistral 7B",
    tag: "Uncensored · Fast",
    disk: "4.1 GB",
    ram: "8 GB RAM",
    cmd: "ollama pull dolphin-mistral:latest",
  },
  {
    name: "Dolphin Llama 3 8B",
    tag: "Uncensored · Coding",
    disk: "4.7 GB",
    ram: "8–10 GB RAM",
    cmd: "ollama pull dolphin-llama3:8b",
  },
];
