import { useState } from "react";
import {
  CheckIcon,
  CopyIcon,
  GlobeIcon,
  GraphIcon,
} from "@phosphor-icons/react";
import { CodeDiffCard } from "@/components/uimaxxing/code-diff-card";
import { TerminalCard } from "@/components/uimaxxing/terminal-card";

function escapeInline(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/`([^`]+)`/g, '<code class="rounded-md bg-white/[0.08] px-1.5 py-0.5 font-mono text-[0.86em] text-red-300">$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<strong class="font-semibold text-white">$1</strong>')
    .replace(/\*([^*]+)\*/g, '<em class="italic text-zinc-200">$1</em>');
}

function highlightCode(code: string): string {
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

function CodeBlockCard({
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
}

export function MarkdownRenderer({
  content,
  onPreviewHtml,
  onPreviewMermaid,
}: {
  content: string;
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
              if (lines.every((l) => /^[-*]\s+/.test(l.trim()))) {
                return (
                  <ul key={bIdx} className="list-disc space-y-1 pl-5 text-zinc-200">
                    {lines.map((l, lIdx) => (
                      <li
                        key={lIdx}
                        dangerouslySetInnerHTML={{
                          __html: escapeInline(l.trim().replace(/^[-*]\s+/, "")),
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
                    dangerouslySetInnerHTML={{ __html: escapeInline(heading) }}
                  />
                );
              }
              return (
                <p
                  key={bIdx}
                  className="text-zinc-200"
                  dangerouslySetInnerHTML={{
                    __html: lines.map(escapeInline).join("<br />"),
                  }}
                />
              );
            })}
          </div>
        );
      })}
    </div>
  );
}
