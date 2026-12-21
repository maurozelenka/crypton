import { useEffect, useRef, useState } from "react";
import { readChatEvents } from "@/chat/stream";
import { request } from "./api";

export default function Terminal({ root, changed }: { root: string; changed: () => void }) {
  const [command, setCommand] = useState("");
  const [log, setLog] = useState("");
  const [running, setRunning] = useState(false);
  const controller = useRef<AbortController | null>(null);
  const output = useRef<HTMLPreElement>(null);
  const history = useRef<string[]>([]);
  const cursor = useRef(0);
  useEffect(() => () => controller.current?.abort(), []);
  useEffect(() => {
    if (output.current) output.current.scrollTop = output.current.scrollHeight;
  }, [log]);
  const append = (text: string) => setLog(old => (old + text).slice(-262144));
  async function run() {
    if (!command.trim() || running) return;
    const job = new AbortController();
    controller.current = job;
    history.current = [...history.current.slice(-49), command];
    cursor.current = history.current.length;
    append("\n❯ " + command + "\n");
    setRunning(true);
    setCommand("");
    try {
      const response = await request(root, "terminal", { action: "run", value: command }, job.signal);
      for await (const event of readChatEvents(response.body)) {
        if (event.output) append(event.output);
        if (event.done) append("\n[" + event.summary + "]\n");
      }
    } catch (e) { append(job.signal.aborted ? "\n[Stopped]\n" : "\n" + e.message); }
    finally { setRunning(false); controller.current = null; changed(); }
  }
  return <div className="work-stack">
    <div className="work-row"><strong>Terminal</strong><button onClick={() => setLog("")}>Clear</button></div>
    <p>Each command starts in the project folder with your account permissions. Commands can affect other folders. No interactive input.</p>
    <pre ref={output} role="log" className="work-log h-[48vh]">{log || "Ready"}</pre>
    <form className="work-row" onSubmit={e => { e.preventDefault(); void run(); }}>
      <input aria-label="Terminal command" placeholder="Enter a command" autoComplete="off" spellCheck={false}
        disabled={running} value={command} onChange={e => setCommand(e.target.value)}
        onKeyDown={e => {
          if (!["ArrowUp", "ArrowDown"].includes(e.key)) return;
          e.preventDefault();
          cursor.current = Math.max(0, Math.min(history.current.length, cursor.current + (e.key === "ArrowUp" ? -1 : 1)));
          setCommand(history.current[cursor.current] || "");
        }} />
      {running ? <button type="button" onClick={() => controller.current?.abort()}>Stop</button>
        : <button className="primary" type="submit" disabled={!command.trim()}>Run</button>}
    </form>
  </div>;
}
