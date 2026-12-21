import { memo, useState } from "react";
import {
  CheckIcon,
  CopyIcon,
  DownloadSimpleIcon,
  GlobeIcon,
  GraphIcon,
} from "@phosphor-icons/react";
import { CodeDiffCard } from "@/components/uimaxxing/code-diff-card";
import { TerminalCard } from "@/components/uimaxxing/terminal-card";

export type CitationSource = {
  title: string;
  url: string;
  snippet: string;
};

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function stripEmojis(text: string): string {
  return text
    .replace(/[\p{Extended_Pictographic}\u{FE0F}\u{200D}]+/gu, "")
    .replace(/ {2,}/g, " ");
}

function escapeInline(text: string, sources?: CitationSource[]): string {
  let out = escapeHtml(stripEmojis(text))
    .replace(/`([^`]+)`/g, '<code class="rounded-md bg-white/[0.08] px-1.5 py-0.5 font-mono text-[0.86em] text-red-300">$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<strong class="font-semibold text-white">$1</strong>')
    .replace(/\*([^*]+)\*/g, '<em class="italic text-zinc-200">$1</em>');

  if (sources && sources.length > 0) {
    out = out.replace(/\[(\d{1,2})\]/g, (full, numStr) => {
      const idx = Number(numStr) - 1;
      const src = sources[idx];
      if (!src || !/^https?:\/\//i.test(src.url)) return full;
      let host = src.url;
      try {
        host = new URL(src.url).hostname.replace(/^www\./, "");
      } catch {}
      const title = escapeHtml(src.title || host);
      const safeUrl = escapeHtml(src.url);
      const snippet = escapeHtml((src.snippet || "").slice(0, 150));
      return (
        `<span class="group/cite relative inline-block align-baseline mx-0.5">` +
        `<a href="${safeUrl}" target="_blank" rel="noreferrer" class="inline-flex items-center rounded bg-red-600/20 px-1 py-0 font-mono text-[10.5px] text-red-300 border border-red-500/35 hover:bg-red-600/35 hover:text-white no-underline">${numStr}</a>` +
        `<span class="pointer-events-none hidden group-hover/cite:block absolute bottom-full left-0 z-50 mb-1.5 w-64 rounded-xl border border-white/[0.12] bg-[#141418] p-2.5 text-left shadow-[0_16px_40px_-8px_rgba(0,0,0,0.95)]">` +
        `<span class="block truncate text-[11.5px] font-semibold text-white">${title}</span>` +
        `<span class="block truncate font-mono text-[10px] text-red-400/90 mt-0.5">${escapeHtml(host)}</span>` +
        (snippet ? `<span class="mt-1 block text-[11px] leading-snug text-zinc-400">${snippet}</span>` : "") +
        `</span></span>`
      );
    });
  }
  return out;
}

export function highlightCode(code: string): string {
  const escaped = code
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");

  const tokenRegex =
    /(\/\*[\s\S]*?\*\/|\/\/[^\n]*|#[^\n]*|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`|\b(?:import|from|export|default|as|def|class|return|if|elif|else|for|while|in|with|try|except|finally|raise|async|await|function|const|let|var|new|throw|catch|switch|case|break|continue|true|false|null|None|True|False|self|this|void|int|str|bool|struct|pub|fn|use|package)\b|\b\d+(?:\.\d+)?\b|\b([a-zA-Z_][a-zA-Z0-9_]*)(?=\s*\())/g;

  return escaped.replace(tokenRegex, (match, _g1, fnName) => {
    if (match.startsWith("//") || match.startsWith("#") || match.startsWith("/*")) {
      return `<span class="text-zinc-500 italic">${match}</span>`;
    }
    if (match.startsWith('"') || match.startsWith("'") || match.startsWith("`")) {
      return `<span class="text-emerald-400">${match}</span>`;
    }
    if (fnName) {
      return `<span class="text-sky-300">${match}</span>`;
    }
    if (/^\d/.test(match)) {
      return `<span class="text-amber-300">${match}</span>`;
    }
    return `<span class="text-rose-400 font-medium">${match}</span>`;
  });
}

const CodeBlockCard = memo(function CodeBlockCard({
  lang,
  code,
  onPreviewHtml,
  onPreviewMermaid,
}: {
  lang: string;
  code: string;
  onPreviewHtml: (code: string) => void;
  onPreviewMermaid: (code: string) => void;
}) {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    await navigator.clipboard.writeText(code);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  const handleDownload = () => {
    const extMap: Record<string, string> = {
      python: "py", py: "py", javascript: "js", js: "js", jsx: "jsx",
      typescript: "ts", ts: "ts", tsx: "tsx", html: "html", css: "css",
      json: "json", yaml: "yml", yml: "yml", bash: "sh", sh: "sh",
      shell: "sh", powershell: "ps1", ps1: "ps1", go: "go", golang: "go",
      rust: "rs", rs: "rs", c: "c", cpp: "cpp", java: "java", sql: "sql",
      markdown: "md", md: "md", xml: "xml", svg: "svg", dockerfile: "Dockerfile",
    };
    const key = (lang || "").trim().toLowerCase();
    const ext = extMap[key] || (key && /^[a-z0-9]+$/.test(key) ? key : "txt");
    const filename = ext === "Dockerfile" ? "Dockerfile" : `snippet.${ext}`;
    const blob = new Blob([code], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  return (
    <div className="stroke-lit relative my-3 w-full overflow-hidden rounded-xl bg-well shadow-2xl shadow-black/60">
      <div className="flex h-10 items-center gap-2.5 border-b border-white/[0.06] bg-white/[0.02] px-3.5">
        <span className="size-2 rounded-full bg-red-400/90" aria-hidden />
        <span className="font-mono text-[11px] font-medium uppercase tracking-wider text-fg-secondary">
          {lang || "code"}
        </span>
        <div className="ml-auto flex items-center gap-1.5">
          {(lang === "html" || lang === "svg") && (
            <button
              type="button"
              onClick={() => onPreviewHtml(code)}
              className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] text-fg-secondary hover:border-red-500/40 hover:bg-red-500/15 hover:text-white cursor-pointer"
            >
              <GlobeIcon className="size-3.5" />
              Preview
            </button>
          )}
          {lang === "mermaid" && (
            <button
              type="button"
              onClick={() => onPreviewMermaid(code)}
              className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] text-fg-secondary hover:border-red-500/40 hover:bg-red-500/15 hover:text-white cursor-pointer"
            >
              <GraphIcon className="size-3.5" />
              Diagram
            </button>
          )}
          <button
            type="button"
            onClick={handleDownload}
            title="Download code as file"
            className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] text-fg-secondary hover:border-white/[0.2] hover:text-white cursor-pointer"
          >
            <DownloadSimpleIcon className="size-3.5" />
            Save
          </button>
          <button
            type="button"
            onClick={handleCopy}
            className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] text-fg-secondary hover:border-white/[0.2] hover:text-white cursor-pointer"
          >
            {copied ? (
              <>
                <CheckIcon className="size-3.5 text-emerald-400" />
                Copied
              </>
            ) : (
              <>
                <CopyIcon className="size-3.5" />
                Copy
              </>
            )}
          </button>
        </div>
      </div>

      <div className="relative overflow-x-auto p-3.5 font-mono text-[12.5px] leading-relaxed text-zinc-200">
        <div
          className="pointer-events-none absolute inset-0 bg-gradient-to-tr from-transparent via-transparent to-white/[0.03]"
          aria-hidden
        />
        <pre
          className="relative whitespace-pre"
          dangerouslySetInnerHTML={{ __html: highlightCode(code) }}
        />
      </div>
    </div>
  );
});

export const MarkdownRenderer = memo(function MarkdownRenderer({
  content,
  sources,
  onPreviewHtml,
  onPreviewMermaid,
}: {
  content: string;
  sources?: CitationSource[];
  onPreviewHtml: (code: string) => void;
  onPreviewMermaid: (code: string) => void;
}) {
  const parts: Array<{ type: "text" | "code"; value: string; lang?: string }> = [];
  const fenceRegex = /```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  while ((match = fenceRegex.exec(content)) !== null) {
    if (match.index > lastIndex) {
      parts.push({ type: "text", value: content.slice(lastIndex, match.index) });
    }
    parts.push({
      type: "code",
      lang: (match[1] || "text").toLowerCase(),
      value: match[2].replace(/\n$/, ""),
    });
    lastIndex = fenceRegex.lastIndex;
  }

  if (lastIndex < content.length) {
    parts.push({ type: "text", value: content.slice(lastIndex) });
  }

  return (
    <div className="space-y-2.5 text-[14px] leading-relaxed text-zinc-100">
      {parts.map((part, idx) => {
        if (part.type === "code") {
          const lang = part.lang || "text";
          if (lang === "diff" || lang === "patch") {
            return <CodeDiffCard key={idx} code={part.value} />;
          }
          if (["bash", "sh", "shell", "zsh", "powershell", "ps1", "cmd", "terminal"].includes(lang)) {
            return <TerminalCard key={idx} code={part.value} lang={lang} />;
          }
          return (
            <CodeBlockCard
              key={idx}
              lang={lang}
              code={part.value}
              onPreviewHtml={onPreviewHtml}
              onPreviewMermaid={onPreviewMermaid}
            />
          );
        }
        const blocks = part.value.split(/\n{2,}/);
        return (
          <div key={idx} className="space-y-2.5">
            {blocks.map((block, bIdx) => {
              const trimmed = block.trim();
              if (!trimmed) return null;
              const lines = trimmed.split("\n");
              if (/^-{3,}$/.test(trimmed)) {
                return <hr key={bIdx} className="my-2 border-white/[0.08]" />;
              }
              if (
                lines.length >= 2 &&
                lines[0].includes("|") &&
                /^\|?[\s:-]+\|[\s|:-]*$/.test(lines[1].trim())
              ) {
                const parseRow = (row: string) =>
                  row
                    .trim()
                    .replace(/^\|/, "")
                    .replace(/\|$/, "")
                    .split("|")
                    .map((c) => c.trim());
                const headers = parseRow(lines[0]);
                const bodyRows = lines.slice(2).filter((l) => l.includes("|")).map(parseRow);
                return (
                  <div
                    key={bIdx}
                    className="my-2 overflow-x-auto rounded-xl border border-white/[0.08] bg-black/40"
                  >
                    <table className="w-full border-collapse text-left text-[12.5px]">
                      <thead>
                        <tr className="border-b border-white/[0.08] bg-white/[0.03]">
                          {headers.map((h, hi) => (
                            <th
                              key={hi}
                              className="px-3 py-2 font-semibold text-white"
                              dangerouslySetInnerHTML={{ __html: escapeInline(h, sources) }}
                            />
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {bodyRows.map((row, ri) => (
                          <tr key={ri} className="border-b border-white/[0.05] last:border-b-0">
                            {headers.map((_, ci) => (
                              <td
                                key={ci}
                                className="px-3 py-1.5 text-zinc-200"
                                dangerouslySetInnerHTML={{
                                  __html: escapeInline(row[ci] ?? "", sources),
                                }}
                              />
                            ))}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                );
              }
              if (lines.every((l) => /^[-*]\s+/.test(l.trim()))) {
                return (
                  <ul key={bIdx} className="list-disc space-y-1 pl-5 text-zinc-200">
                    {lines.map((l, lIdx) => (
                      <li
                        key={lIdx}
                        dangerouslySetInnerHTML={{
                          __html: escapeInline(l.trim().replace(/^[-*]\s+/, ""), sources),
                        }}
                      />
                    ))}
                  </ul>
                );
              }
              if (/^#{1,3}\s+/.test(trimmed)) {
                const heading = trimmed.replace(/^#{1,3}\s+/, "");
                return (
                  <h3
                    key={bIdx}
                    className="pt-1 text-[15px] font-semibold tracking-tight text-white"
                    dangerouslySetInnerHTML={{ __html: escapeInline(heading, sources) }}
                  />
                );
              }
              return (
                <p
                  key={bIdx}
                  className="text-zinc-200"
                  dangerouslySetInnerHTML={{
                    __html: lines.map((line) => escapeInline(line, sources)).join("<br />"),
                  }}
                />
              );
            })}
          </div>
        );
      })}
    </div>
  );
});
