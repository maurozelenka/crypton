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

export type DocumentState = { path: string; content: string; original: string; revision: string; line: number };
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
      const pos = view.state.doc.line(Math.min(view.state.doc.lines, file.line)).from;
      view.dispatch({ selection: { anchor: pos }, effects: EditorView.scrollIntoView(pos, { y: "center" }) });
    }
  }, [file.line, file.path]);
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
    <div title={file.path} className="truncate font-mono">{edited ? "● " : ""}{file.path}</div>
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
