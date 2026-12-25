import { useEffect, useMemo, useRef, useState } from "react";
import CodeMirror, { type ReactCodeMirrorRef } from "@uiw/react-codemirror";
import { javascript } from "@codemirror/lang-javascript";
import { python } from "@codemirror/lang-python";
import { go } from "@codemirror/lang-go";
import { json } from "@codemirror/lang-json";
import { html } from "@codemirror/lang-html";
import { css } from "@codemirror/lang-css";
import { markdown } from "@codemirror/lang-markdown";
import { autocompletion, completeFromList } from "@codemirror/autocomplete";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { readChatEvents } from "@/chat/stream";
import { splitReasoning } from "@/chat/reasoning";
import { project, type Model, type SymbolEntry } from "./api";

function language(path: string) {
  const ext = path.split(".").pop()?.toLowerCase();
  switch (ext) {
    case "js": case "mjs": case "ts": case "tsx": case "jsx":
      return javascript({ typescript: ext.startsWith("ts"), jsx: ext.endsWith("x") });
    case "go": return go();
    case "py": return python();
    case "json": return json();
    case "html": return html();
    case "css": return css();
    case "md": return markdown();
    default: return [];
  }
}

export type DocumentState = { path: string; content: string; original: string; revision: string; line: number; endLine?: number };
type Props = {
  root: string; file: DocumentState; update: (doc: DocumentState) => void; symbols: SymbolEntry[];
  model: Model; refresh: () => void; reload: () => void; attach: (path: string, text: string) => void;
};

export default function Editor({ root, file, update, symbols, model, refresh, reload, attach }: Props) {
  const ref = useRef<ReactCodeMirrorRef>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [suggesting, setSuggesting] = useState(false);
  const [suggestion, setSuggestion] = useState<{ text: string; from: number; to: number; source: string }>();
  const controller = useRef<AbortController | null>(null);
  const edited = file.original !== file.content || !file.revision;
  const extensions = useMemo(() => [
    language(file.path),
    autocompletion(),
    EditorView.theme({ "&": { fontSize: "13px" }, ".cm-scroller": { fontFamily: "JetBrains Mono, monospace" } }),
    EditorView.contentAttributes.of({ "aria-label": "Source editor" }),
    // Add repository symbols alongside language and snippet completions.
    EditorView.editorAttributes.of({ "data-file": file.path }),
  ], [file.path]);
  const completions = useMemo(() => completeFromList(
    [...new Set(symbols.map(s => s.name))].map(label => ({ label, type: "variable", detail: "project" }))
  ), [symbols]);
  const editorExtensions = useMemo(() => [...extensions, EditorState.languageData.of(() => [{ autocomplete: completions }])], [extensions, completions]);

  useEffect(() => () => controller.current?.abort(), []);
  useEffect(() => {
    const view = ref.current?.view;
    if (view && file.line > 0) {
      const startLineNo = Math.min(view.state.doc.lines, Math.max(1, file.line));
      const endLineNo = file.endLine && file.endLine >= startLineNo
        ? Math.min(view.state.doc.lines, file.endLine)
        : startLineNo;
      const from = view.state.doc.line(startLineNo).from;
      const to = file.endLine && file.endLine >= startLineNo ? view.state.doc.line(endLineNo).to : from;
      view.dispatch({
        selection: { anchor: from, head: to },
        effects: EditorView.scrollIntoView(from, { y: "center" }),
      });
    }
  }, [file.line, file.endLine, file.path]);
  async function save() {
    if (!edited || busy) return;
    setBusy(true);
    setNotice("");
    try {
      const result = await project<{ revision: string }>(root, "file", {
        path: file.path, content: file.content, revision: file.revision,
      });
      update({ ...file, revision: result.revision, original: file.content });
      setNotice("Saved");
      refresh();
    } catch (e) { setNotice(e.message); }
    finally { setBusy(false); }
  }
  async function suggest() {
    const view = ref.current?.view;
    if (!view || suggesting) return;
    const { from, to } = view.state.selection.main;
    const source = view.state.doc.toString();
    const context = source.slice(Math.max(0, from - 3500), from) + "<cursor>" + source.slice(to, to + 1600);
    const job = new AbortController();
    controller.current = job;
    setSuggesting(true);
    setSuggestion(undefined);
    setNotice("");
    try {
      const res = await fetch("/api/chat", {
        method: "POST", headers: { "Content-Type": "application/json" }, signal: job.signal,
        body: JSON.stringify({
          provider: model.provider,
          model: model.selectedModel,
          numCtx: model.numCtx,
          baseUrl: model.baseUrl,
          apiKey: model.apiKey,
          thinkingLevel: "off",
          temperature: 0.15,
          system: "Complete code at <cursor>. Return only the inserted text. No Markdown, explanation or surrounding code.",
          messages: [{ role: "user", content: file.path + "\n" + context +
            (from !== to ? "\nImprove this selected code in place:\n" + source.slice(from, to).slice(0, 3000) : "") }],
        }),
      });
      if (!res.ok) throw new Error((await res.json()).error || "Suggestion failed");
      let text = "";
      for await (const event of readChatEvents(res.body)) text += event.message?.content || "";
      text = splitReasoning(text).content.replace(/^`{3}[^\n]*\n/, "").replace(/\n`{3}\s*$/, "");
      if (!text) throw new Error("No suggestion returned");
      setSuggestion({ text, from, to, source });
    } catch (e) { if (!job.signal.aborted) setNotice(e.message); }
    finally { setSuggesting(false); }
  }
  return <div className="work-stack" onKeyDownCapture={e => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") { e.preventDefault(); void save(); }
  }}>
    <div className="flex items-center justify-between gap-2 rounded-lg border border-white/[0.07] bg-white/[0.025] px-2.5 py-1.5 font-mono text-[11.5px]" title={file.path}>
      <div className="flex min-w-0 items-center gap-1 overflow-hidden">
        {edited && <span className="shrink-0 text-amber-400">●</span>}
        {file.path.split("/").map((seg, i, arr) => (
          <span key={i} className="flex min-w-0 items-center gap-1">
            {i > 0 && <span className="text-zinc-600">›</span>}
            <span className={i === arr.length - 1 ? "truncate font-semibold text-white" : "truncate text-zinc-400"}>
              {seg}
            </span>
          </span>
        ))}
        {file.line > 0 && (
          <span className="ml-1 shrink-0 rounded bg-white/[0.06] px-1.5 py-0.5 text-[10px] text-zinc-300">
            L{file.line}{file.endLine && file.endLine > file.line ? `–${file.endLine}` : ""}
          </span>
        )}
      </div>
      <button
        type="button"
        onClick={() => {
          void navigator.clipboard.writeText(file.path);
          setNotice("Path copied");
        }}
        className="shrink-0 rounded px-1.5 py-0.5 text-[10.5px] text-zinc-400 hover:bg-white/[0.08] hover:text-white"
        style={{ border: 0, background: "transparent" }}
        title="Copy relative file path"
      >
        Copy path
      </button>
    </div>
    <div className="work-row flex-wrap">
      <button className="primary" disabled={!edited || busy} onClick={save}>Save</button>
      <button disabled={busy || !file.revision} onClick={reload}>Reload</button>
      <button onClick={() => {
        const view = ref.current?.view;
        const range = view?.state.selection.main;
        const selected = range && !range.empty ? view.state.sliceDoc(range.from, range.to) : "";
        attach(file.path, selected || file.content);
      }}>Attach</button>
      {suggesting ? <button onClick={() => controller.current?.abort()}>Cancel</button> :
        <button disabled={!model.selectedModel} onClick={suggest}
          title="Use the active model to complete at the cursor or rewrite selected code">AI suggestion</button>}
    </div>
    {notice && <p role="status">{notice}</p>}
    {suggestion && <div className="work-stack">
      <pre className="work-log max-h-44 text-emerald-300">{suggestion.text}</pre>
      <div className="work-row">
        <button onClick={() => {
          const view = ref.current?.view;
          if (!view || view.state.doc.toString() !== suggestion.source) return setNotice("File changed. Request a fresh suggestion.");
          view.dispatch({ changes: { from: suggestion.from, to: suggestion.to, insert: suggestion.text } });
          setSuggestion(undefined);
        }}>Accept suggestion</button>
        <button onClick={() => setSuggestion(undefined)}>Dismiss</button>
      </div>
    </div>}
    <CodeMirror key={file.path} ref={ref} theme="dark" height="48vh" readOnly={busy}
      extensions={editorExtensions} value={file.content.replaceAll("\r\n", "\n")}
      onChange={value => {
        setNotice("");
        update({ ...file, content: file.original.includes("\r\n") ? value.replaceAll("\n", "\r\n") : value });
      }} />
    <p>Ctrl+Space completes symbols. Ctrl+S saves. Attach uses the selection or the whole file.</p>
  </div>;
}
