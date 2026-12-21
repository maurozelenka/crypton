import { createCheckpoint } from "../src/chat/checkpoint.ts";
import assert from "node:assert/strict";
import test from "node:test";
import { readChatEvents, applyAgentEvent, patchResponse } from "../src/chat/stream.ts";
import { splitReasoning } from "../src/chat/reasoning.ts";

const message = { id: "1", role: "assistant", content: "", timestamp: "" };

test("decodes fragmented UTF-8, skips invalid frames and flushes the final line", async () => {
  const data = 'data: invalid\r\n\r\ndata: {"message":{"content":"sí"}}\r\n\r\ndata: {"done":true}';
  const body = new ReadableStream({
    start(controller) {
      for (const byte of new TextEncoder().encode(data)) controller.enqueue(Uint8Array.of(byte));
      controller.close();
    },
  });
  assert.deepEqual(await Array.fromAsync(readChatEvents(body)), [
    { message: { content: "sí" } }, { done: true },
  ]);
  assert.equal(body.locked, false);
});

test("DONE stops the stream even if the server keeps sending data", async () => {
  let cancelled = false;
  const body = new ReadableStream({
    start(controller) {
      controller.enqueue(new TextEncoder().encode('data: [DONE]\n\ndata: {"done":true}\n\n'));
    },
    cancel() { cancelled = true; },
  });
  assert.deepEqual(await Array.fromAsync(readChatEvents(body)), []);
  assert.equal(cancelled, true);
});

test("approval and rejection update only the matching step without mutating history", () => {
  const request = { agent_event: "approval_request", tool: "write_file" };
  const first = applyAgentEvent(message, { ...request, id: "a" });
  const both = applyAgentEvent(first, { ...request, id: "b" });
  const approved = applyAgentEvent(both, { agent_event: "tool_approved", id: "a" });
  const result = applyAgentEvent(approved, { agent_event: "tool_result", id: "b", rejected: true });
  assert.equal(first.agentSteps[0].status, "pending_approval");
  assert.deepEqual(result.agentSteps.map(step => step.status), ["running", "rejected"]);
});

test("anonymous results finish the latest call and deduplicate sources by URL", () => {
  const call = { agent_event: "tool_call", tool: "search" };
  const pending = applyAgentEvent(applyAgentEvent(message, call), call);
  const a = { url: "a" };
  const b = { url: "b" };
  const result = applyAgentEvent({ ...pending, sources: [a] }, {
    ...call, agent_event: "tool_result", sources: [a, b, b],
  });
  assert.deepEqual(result.agentSteps.map(step => step.status), ["running", "done"]);
  assert.deepEqual(result.sources, [a, b]);
});

test("comparison streams keep independent responses", () => {
  const original = { ...message, compare: [{ content: "" }, { content: "" }] };
  const second = patchResponse(original, { content: "B" }, 1);
  const both = patchResponse(second, { content: "A" }, 0);
  assert.equal(second.content, "B");
  assert.equal(both.content, "A");
  assert.equal(both.compare[1].content, "B");
  assert.equal(original.compare[1].content, "");
});

test("reasoning stays separate while the closing tag is pending", () => {
  assert.deepEqual(splitReasoning("<think>abc"), { reasoning: "abc", content: "" });
  assert.deepEqual(splitReasoning("<think>abc</think>xyz"), { reasoning: "abc", content: "xyz" });
});


test("streaming checkpoints save the latest snapshot on a fixed cadence", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const writes = [];
  const checkpoint = createCheckpoint(value => writes.push(value), 500);
  for (let i = 1; i <= 100; i++) {
    checkpoint.update(i, true);
    t.mock.timers.tick(10);
  }
  assert.deepEqual(writes, [50, 100]);
  checkpoint.update(101, true);
  checkpoint.update(102, false);
  assert.deepEqual(writes, [50, 100, 102]);
  t.mock.timers.tick(500);
  assert.equal(writes.length, 3);
});

test("page exit flushes pending tokens only once", () => {
  const writes = [];
  const checkpoint = createCheckpoint(value => writes.push(value), 500);
  checkpoint.update("partial", true);
  checkpoint.update("latest", true);
  checkpoint.flush();
  checkpoint.flush();
  assert.deepEqual(writes, ["latest"]);
});

test("IndexedDB migrates legacy threads, queues changes and deletes removed conversations", async () => {
  await import("fake-indexeddb/auto");
  const { openHistory, mergeThreads } = await import("../src/chat/history.ts");
  const old = { id: "one", updatedAt: 1, messages: [message] };
  const newer = { ...old, updatedAt: 3, messages: [] };
  const other = { ...old, id: "two" };
  const history = await openHistory();
  const merged = mergeThreads([old, other], history.threads, [newer]);
  assert.deepEqual(merged, [newer, other]);
  await history.save(merged);
  const updated = { ...newer, title: "new" };
  await Promise.all([history.save([other, updated]), history.save([updated])]);
  await history.close();
  const reopened = await openHistory();
  assert.deepEqual(reopened.threads, [updated]);
  await reopened.close();
});

test("frame batching coalesces tokens and flushes once on completion or background timeout", async (t) => {
  const { createFrameBatch } = await import("../src/chat/frameBatch.ts");
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const frames = new Map();
  let calls = 0;
  globalThis.requestAnimationFrame = fn => { frames.set(calls, fn); return calls++; };
  globalThis.cancelAnimationFrame = id => frames.delete(id);
  t.after(() => {
    delete globalThis.requestAnimationFrame;
    delete globalThis.cancelAnimationFrame;
  });
  const output = [];
  let text = "";
  const batch = createFrameBatch(() => output.push(text));
  for (const token of "hello") {
    text += token;
    batch.schedule();
  }
  assert.equal(calls, 1);
  frames.get(0)();
  text += "!";
  batch.schedule();
  t.mock.timers.tick(250);
  text += "!";
  batch.schedule();
  batch.flush();
  batch.flush();
  assert.deepEqual(output, ["hello", "hello!", "hello!!"]);
  assert.equal(frames.size, 0);
});

test("failed commands remain distinct from successful edits after approval", () => {
  const request = applyAgentEvent(message, {
    agent_event: "approval_request", id: "edit", tool: "edit_file",
    workspace: "fixture", target: "test.js", preview: "- x\n+ y",
  });
  const applied = applyAgentEvent(request, { agent_event: "tool_result", id: "edit", summary: "Applied" });
  const command = applyAgentEvent(applied, { agent_event: "tool_call", id: "check", tool: "run_command" });
  const failed = applyAgentEvent(command, {
    agent_event: "tool_result", id: "check", failed: true, output: "test failed",
  });
  assert.equal(failed.agentSteps[0].workspace, "fixture");
  assert.equal(failed.agentSteps[0].preview, "- x\n+ y");
  assert.equal(failed.agentSteps[0].status, "done");
  assert.equal(failed.agentSteps[1].status, "failed");
  assert.equal(failed.agentSteps[1].output, "test failed");
});

test("live terminal chunks are attached to the right step and survive completion", () => {
  const running = applyAgentEvent(message, { agent_event: "tool_call", id: "job", tool: "run_command" });
  const a = applyAgentEvent(running, { agent_event: "tool_output", id: "job", output: "one " });
  const b = applyAgentEvent(a, { agent_event: "tool_output", id: "job", output: "two" });
  const done = applyAgentEvent(b, { agent_event: "tool_result", id: "job", output: "summary" });
  assert.equal(done.agentSteps[0].output, "one two");
  assert.equal(applyAgentEvent(done, { agent_event: "tool_output", id: "job", output: "late" }), done);
});
