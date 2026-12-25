import type { AgentStep, CompareBranch, Message, WebSource } from "./types";

type ChatEvent = {
  message?: { content?: string; thinking?: string };
  done?: boolean;
  eval_count?: number;
  eval_duration?: number;
  cli_session_id?: string;
  cli_provider?: string;
  agent_event?:
    | "approval_request"
    | "tool_approved"
    | "tool_call"
    | "tool_result"
    | "tool_output"
    | "checkpoint"
    | "ui_open"
    | "role_active"
    | "followups"
    | "security_hook_alert"
    | "todos_updated"
    | "ask_user"
    | "render_ui"
    | "file_hook"
    | "turn_started"
    | "steer_applied"
    | "browser_handoff"
    | "browser_cdp_updated"
    | "doom_loop_warning"
    | "goal_updated"
    | "claim_verification";
  action?: string;
  seq?: number;
  todos?: { id?: string; title?: string; status?: string }[];
  score?: number;
  verified?: boolean;
  issues?: { severity: string; kind: string; claim: string; detail: string }[];
  turnId?: string;
  threadId?: string;
  reason?: string;
  instructions?: string;
  messages?: string[];
  pattern?: string;
  questionId?: string;
  question?: string;
  options?: string[];
  allowFreeText?: boolean;
  data?: unknown;
  results?: unknown[];
  items?: { label: string; prompt: string }[];
  hits?: unknown[];
  kind?: "code" | "web";
  path?: string;
  line?: number;
  endLine?: number;
  url?: string;
  title?: string;
  domain?: string;
  specialization?: string;
  label?: string;
  readOnly?: boolean;
  id?: string;
  tool?: string;
  args?: string;
  target?: string;
  preview?: string;
  rejected?: boolean;
  workspace?: string;
  failed?: boolean;
  canUndo?: boolean;
  output?: string;
  summary?: string;
  durationMs?: number;
  stepIndex?: number;
  maxSteps?: number;
  sources?: WebSource[];
};

// The proxy sends one JSON object per SSE data line.
export async function* readChatEvents(body: ReadableStream<Uint8Array> | null): AsyncGenerator<ChatEvent> {
  if (!body) throw new Error("Missing chat response body");
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  try {
    while (true) {
      const { done, value } = await reader.read();
      buffer += decoder.decode(value, { stream: !done });
      const lines = buffer.split("\n");
      buffer = done ? "" : lines.pop()!;
      for (const line of lines) {
        if (!line.startsWith("data:")) continue;
        const payload = line.slice(5).trim();
        if (payload === "[DONE]") return;
        let event: ChatEvent;
        try {
          event = JSON.parse(payload);
        } catch {
          // A malformed frame should not discard subsequent tokens.
          continue;
        }
        if (event && typeof event === "object") yield event;
      }
      if (done) return;
    }
  } finally {
    await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}

export function patchResponse(message: Message, patch: Partial<CompareBranch>, branch?: 0 | 1): Message {
  if (branch !== undefined && message.compare) {
    const compare: [CompareBranch, CompareBranch] = [...message.compare];
    compare[branch] = { ...compare[branch], ...patch };
    return { ...message, compare, content: compare[0].content || compare[1].content };
  }
  return {
    ...message,
    content: patch.content ?? message.content,
    reasoning: patch.reasoning ?? message.reasoning,
    thoughtTime: patch.thoughtTime ?? message.thoughtTime,
    stats: patch.stats ?? message.stats,
  };
}

export function applyAgentEvent(message: Message, event: ChatEvent): Message {
  const agentSteps = [...(message.agentSteps ?? [])];
  const tool = String(event.tool || "tool");
  const args = String(event.args || "");
  switch (event.agent_event) {
    case "approval_request":
      agentSteps.push({
        id: String(event.id || ""),
        tool,
        args,
        target: String(event.target || ""),
        preview: String(event.preview || ""),
        workspace: event.workspace,
        stepIndex: event.stepIndex,
        maxSteps: event.maxSteps,
        status: "pending_approval",
      });
      break;
    case "tool_call": {
      if (event.id) {
        const idx = agentSteps.findIndex((step) => step.id && step.id === event.id);
        if (idx >= 0) {
          const prev = agentSteps[idx];
          agentSteps[idx] = {
            ...prev,
            tool: tool || prev.tool,
            target: event.target || prev.target,
            args: args || prev.args,
            output: event.output || prev.output,
            stepIndex: event.stepIndex ?? prev.stepIndex,
            maxSteps: event.maxSteps ?? prev.maxSteps,
          };
          break;
        }
      }
      agentSteps.push({
        id: event.id,
        target: event.target,
        tool,
        args,
        output: event.output,
        stepIndex: event.stepIndex,
        maxSteps: event.maxSteps,
        status: "running",
      });
      break;
    }
    case "tool_approved": {
      const index = agentSteps.findIndex((step) => step.id && step.id === event.id);
      if (index < 0) return message;
      agentSteps[index] = { ...agentSteps[index], status: "running" };
      break;
    }
    case "tool_output": {
      const index = agentSteps.findIndex(step => step.id && step.id === event.id);
      if (index < 0 || agentSteps[index].status !== "running") return message;
      const step = agentSteps[index];
      agentSteps[index] = { ...step, output: ((step.output || "") + (event.output || "")).slice(-65536) };
      break;
    }
    case "tool_result":
      finishStep(agentSteps, event);
      return { ...message, agentSteps, sources: mergeSources(message.sources, event.sources) };
    case "checkpoint":
      if (event.id) {
        return {
          ...message,
          checkpointId: String(event.id),
          checkpointWorkspace: event.workspace,
        };
      }
      return message;
    case "followups":
      if (Array.isArray(event.items) && event.items.length > 0) {
        return {
          ...message,
          followups: event.items
            .filter((it) => it && typeof it.label === "string" && typeof it.prompt === "string")
            .slice(0, 3),
        };
      }
      return message;
    default:
      return message;
  }
  return { ...message, agentSteps };
}

function finishStep(steps: AgentStep[], event: ChatEvent) {
  // Calls without approval have no ID. Match the latest unfinished call of this tool.
  for (let i = steps.length - 1; i >= 0; i--) {
    const step = steps[i];
    const pending = step.status === "running" || step.status === "pending_approval";
    if (event.id ? step.id !== event.id : step.tool !== event.tool || !pending) continue;
    const isCommand = /^(run_command|bash|shell|execute)$/i.test(step.tool);
    const nextOutput = !event.output
      ? step.output
      : isCommand && step.output && step.output.length > event.output.length
        ? step.output
        : event.output;
    steps[i] = {
      ...step,
      target: event.target || step.target,
      args: event.args || step.args,
      preview: event.preview || step.preview,
      canUndo: event.canUndo ?? step.canUndo,
      durationMs: event.durationMs ?? step.durationMs,
      status: event.rejected ? "rejected" : event.failed ? "failed" : "done",
      summary: String(event.summary || (event.rejected ? "Rejected" : event.failed ? "Failed" : "done")),
      output: nextOutput,
    };
    return;
  }
  // If a CLI provider emits only a DONE/FAILED event without a prior ACTIVE frame, keep it.
  steps.push({
    id: event.id,
    tool: String(event.tool || "tool"),
    target: event.target,
    args: String(event.args || ""),
    preview: event.preview,
    workspace: event.workspace,
    canUndo: event.canUndo,
    durationMs: event.durationMs,
    status: event.rejected ? "rejected" : event.failed ? "failed" : "done",
    summary: String(event.summary || (event.rejected ? "Rejected" : event.failed ? "Failed" : "done")),
    output: event.output,
  });
}

function mergeSources(existing?: WebSource[], incoming?: WebSource[]) {
  if (!Array.isArray(incoming)) return existing;
  const sources = [...(existing ?? [])];
  const urls = new Set(sources.map((source) => source.url));
  for (const source of incoming) {
    if (!source?.url || urls.has(source.url)) continue;
    urls.add(source.url);
    sources.push(source);
  }
  return sources.length ? sources : existing;
}
