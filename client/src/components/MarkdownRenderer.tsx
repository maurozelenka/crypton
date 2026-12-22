import { memo, useState, type ReactNode } from "react";
import {
  CheckIcon,
  CopyIcon,
  DownloadSimpleIcon,
  FileCodeIcon,
  FileTextIcon,
  FolderOpenIcon,
  GlobeIcon,
  GraphIcon,
} from "@phosphor-icons/react";
import { CodeDiffCard } from "@/components/uimaxxing/code-diff-card";
import { ImageGenLoader } from "@/components/uimaxxing/image-gen-loader";
import { TerminalCard } from "@/components/uimaxxing/terminal-card";

export type CitationSource = {
  title: string;
  url: string;
  snippet: string;
};

function stripEmojis(text: string): string {
  return text
    .replace(/[\p{Extended_Pictographic}\u{FE0F}\u{200D}]+/gu, "")
    .replace(/ {2,}/g, " ");
}

function normalizeLocalPath(raw: string): string {
  let p = raw.trim();
  if (p.startsWith("file:///")) {
    p = p.slice(8);
  } else if (p.startsWith("file://")) {
    p = p.slice(7);
  }
  const hashIdx = p.search(/[#?]/);
  if (hashIdx > 0) p = p.slice(0, hashIdx);
  try {
    p = decodeURIComponent(p);
  } catch {
    /* keep raw */
  }
  // Convert Windows drive paths to clean backslash format for clipboard convenience
  if (/^[a-zA-Z]:\//.test(p)) {
    p = p.replace(/\//g, "\\");
  }
  return p;
}

function isLikelyLocalPath(value: string): boolean {
  const v = value.trim();
  if (!v || v.length > 320 || /\s{2,}/.test(v)) return false;
  return /^(?:file:\/\/\/?|[a-zA-Z]:[\\/]|\/(?:Users|home|tmp|var|etc|opt|mnt)\/)/.test(v);
}

const CODE_EXTS = /\.(?:ts|tsx|js|jsx|mjs|cjs|go|py|rs|java|c|cpp|h|hpp|css|scss|html|json|yaml|yml|toml|sh|ps1|sql|typ)$/i;
const IMAGE_EXTS = /\.(?:png|jpe?g|webp|gif)$/i;

const FilePathChip = memo(function FilePathChip({
  label,
  rawPath,
}: {
  label?: string;
  rawPath: string;
}) {
  const [copied, setCopied] = useState(false);
  const [opening, setOpening] = useState(false);
  const cleanPath = normalizeLocalPath(rawPath);
  const baseName = cleanPath.split(/[\\/]/).filter(Boolean).pop() || cleanPath;
  const displayLabel = label && label.trim() && label.trim() !== cleanPath ? label.trim() : baseName;
  const isCode = CODE_EXTS.test(cleanPath);
  const isImage = IMAGE_EXTS.test(cleanPath);

  if (isImage) {
    const imgSrc = `/api/local-image?path=${encodeURIComponent(cleanPath)}`;
    return (
      <span className="my-2 block">
        <ImageGenLoader prompt={displayLabel} imageUrl={imgSrc} localPath={cleanPath} />
      </span>
    );
  }

  const handleCopy = async (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    try {
      await navigator.clipboard.writeText(cleanPath);
      setCopied(true);
      setTimeout(() => setCopied(false), 1400);
    } catch {
      /* ignore */
    }
  };

  const handleOpen = async (e: React.MouseEvent, reveal = false) => {
    e.preventDefault();
    e.stopPropagation();
    if (opening) return;
    setOpening(true);
    try {
      await fetch("/api/open-path", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: cleanPath, reveal }),
      });
    } finally {
      setTimeout(() => setOpening(false), 350);
    }
  };

  return (
    <span
      title={cleanPath}
      className="group/path my-0.5 inline-flex max-w-full items-center gap-1 rounded-md border border-white/[0.09] bg-white/[0.03] px-1.5 py-0.5 align-baseline font-mono text-[12px] text-zinc-200 transition-colors hover:border-white/[0.18] hover:bg-white/[0.06]"
    >
      <button
        type="button"
        onClick={(e) => {
          if (/\.pdf$/i.test(cleanPath)) {
            void handleOpen(e, false);
          } else {
            void handleCopy(e);
          }
        }}
        className="inline-flex min-w-0 items-center gap-1.5 text-left text-zinc-100 hover:text-white cursor-pointer"
        title={/\.pdf$/i.test(cleanPath) ? `Open PDF: ${cleanPath}` : `Copy path: ${cleanPath}`}
      >
        {isCode ? (
          <FileCodeIcon className="size-3.5 shrink-0 text-red-400/90" />
        ) : (
          <FileTextIcon className="size-3.5 shrink-0 text-red-400/90" />
        )}
        <span className="truncate font-medium">{displayLabel}</span>
      </button>
      <span className="h-3 w-px shrink-0 bg-white/[0.08]" aria-hidden="true" />
      <button
        type="button"
        onClick={(e) => void handleCopy(e)}
        title={`Copy path (${cleanPath})`}
        aria-label={`Copy path ${cleanPath}`}
        className="inline-flex shrink-0 items-center gap-0.5 rounded px-1 py-0.5 text-[10.5px] text-zinc-400 hover:bg-white/[0.08] hover:text-white cursor-pointer"
      >
        {copied ? (
          <>
            <CheckIcon className="size-3 text-emerald-400" />
            <span className="font-sans text-emerald-400">Copied</span>
          </>
        ) : (
          <CopyIcon className="size-3" />
        )}
      </button>
      <button
        type="button"
        onClick={(e) => void handleOpen(e, e.shiftKey)}
        title="Open file (Shift+click to show in folder)"
        aria-label={`Open ${displayLabel}`}
        className="inline-flex shrink-0 items-center rounded p-0.5 text-zinc-500 hover:bg-white/[0.08] hover:text-zinc-100 cursor-pointer"
      >
        <FolderOpenIcon className="size-3" />
      </button>
    </span>
  );
});

const InlineText = memo(function InlineText({
  text,
  sources,
}: {
  text: string;
  sources?: CitationSource[];
}) {
  const cleaned = stripEmojis(text);
  // Matches:
  // 1) Markdown links [label](url) — handles file:///, http(s)://, or local paths
  // 2) Inline code `...`
  // 3) Bold **...**
  // 4) Italic *...*
  // 5) Citation [1]
  // 6) Bare Windows absolute path C:\... or C:/...
  const tokenRegex =
    /\[([^\]]+)\]\(([^)\s]+)\)|`([^`]+)`|\*\*([^*]+)\*\*|\*([^*\n]+)\*|\[(\d{1,2})\]|((?:[a-zA-Z]:[\\/])[^\s`'"<>()[\]]+\.[a-zA-Z0-9]{1,8})/g;

  const nodes: ReactNode[] = [];
  let last = 0;
  let m: RegExpExecArray | null;
  let key = 0;

  while ((m = tokenRegex.exec(cleaned)) !== null) {
    if (m.index > last) {
      nodes.push(cleaned.slice(last, m.index));
    }
    const [full, linkLabel, linkUrl, codeText, boldText, italicText, citeNum, barePath] = m;

    if (linkLabel && linkUrl) {
      if (isLikelyLocalPath(linkUrl)) {
        nodes.push(<FilePathChip key={key++} label={linkLabel} rawPath={linkUrl} />);
      } else if (/^https?:\/\//i.test(linkUrl)) {
        nodes.push(
          <a
            key={key++}
            href={linkUrl}
            target="_blank"
            rel="noreferrer"
            className="text-red-300 underline decoration-red-400/40 underline-offset-2 transition-colors hover:text-red-200 hover:decoration-red-300"
          >
            {linkLabel}
          </a>,
        );
      } else {
        nodes.push(full);
      }
    } else if (codeText !== undefined) {
      if (isLikelyLocalPath(codeText)) {
        nodes.push(<FilePathChip key={key++} rawPath={codeText} />);
      } else {
        nodes.push(
          <code
            key={key++}
            className="rounded-[5px] border border-white/[0.06] bg-white/[0.05] px-1.5 py-0.5 font-mono text-[0.85em] text-zinc-200"
          >
            {codeText}
          </code>,
        );
      }
    } else if (boldText !== undefined) {
      nodes.push(
        <strong key={key++} className="font-semibold text-white">
          {boldText}
        </strong>,
      );
    } else if (italicText !== undefined) {
      nodes.push(
        <em key={key++} className="italic text-zinc-200">
          {italicText}
        </em>,
      );
    } else if (citeNum !== undefined) {
      const idx = Number(citeNum) - 1;
      const src = sources?.[idx];
      if (src && /^https?:\/\//i.test(src.url)) {
        let host = src.url;
        try {
          host = new URL(src.url).hostname.replace(/^www\./, "");
        } catch {
          /* ignore */
        }
        nodes.push(
          <span key={key++} className="group/cite relative mx-0.5 inline-block align-baseline">
            <a
              href={src.url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center rounded border border-red-500/35 bg-red-600/20 px-1 py-0 font-mono text-[10.5px] text-red-300 no-underline hover:bg-red-600/35 hover:text-white"
            >
              {citeNum}
            </a>
            <span className="pointer-events-none absolute bottom-full left-0 z-50 mb-1.5 hidden w-64 rounded-xl border border-white/[0.12] bg-[#141418] p-2.5 text-left shadow-[0_16px_40px_-8px_rgba(0,0,0,0.95)] group-hover/cite:block">
              <span className="block truncate text-[11.5px] font-semibold text-white">
                {src.title || host}
              </span>
              <span className="mt-0.5 block truncate font-mono text-[10px] text-red-400/90">
                {host}
              </span>
              {src.snippet && (
                <span className="mt-1 block text-[11px] leading-snug text-zinc-400">
                  {src.snippet.slice(0, 150)}
                </span>
              )}
            </span>
          </span>,
        );
      } else {
        nodes.push(full);
      }
    } else if (barePath !== undefined) {
      nodes.push(<FilePathChip key={key++} rawPath={barePath} />);
    }

    last = tokenRegex.lastIndex;
  }

  if (last < cleaned.length) {
    nodes.push(cleaned.slice(last));
  }

  return <>{nodes}</>;
});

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
      <div className="flex h-9 items-center gap-2.5 border-b border-white/[0.06] bg-white/[0.02] px-3.5">
        <span className="size-1.5 rounded-full bg-red-400/90" aria-hidden />
        <span className="font-mono text-[11px] font-medium uppercase tracking-wider text-fg-secondary">
          {lang || "code"}
        </span>
        <div className="ml-auto flex items-center gap-1.5">
          {(lang === "html" || lang === "svg") && (
            <button
              type="button"
              onClick={() => onPreviewHtml(code)}
              className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-0.5 text-[11px] text-fg-secondary hover:border-red-500/40 hover:bg-red-500/15 hover:text-white cursor-pointer"
            >
              <GlobeIcon className="size-3" />
              Preview
            </button>
          )}
          {lang === "mermaid" && (
            <button
              type="button"
              onClick={() => onPreviewMermaid(code)}
              className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-0.5 text-[11px] text-fg-secondary hover:border-red-500/40 hover:bg-red-500/15 hover:text-white cursor-pointer"
            >
              <GraphIcon className="size-3" />
              Diagram
            </button>
          )}
          <button
            type="button"
            onClick={handleDownload}
            title="Download code as file"
            className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-0.5 text-[11px] text-fg-secondary hover:border-white/[0.2] hover:text-white cursor-pointer"
          >
            <DownloadSimpleIcon className="size-3" />
            Save
          </button>
          <button
            type="button"
            onClick={handleCopy}
            className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-0.5 text-[11px] text-fg-secondary hover:border-white/[0.2] hover:text-white cursor-pointer"
          >
            {copied ? (
              <>
                <CheckIcon className="size-3 text-emerald-400" />
                Copied
              </>
            ) : (
              <>
                <CopyIcon className="size-3" />
                Copy
              </>
            )}
          </button>
        </div>
      </div>

      <div className="relative overflow-x-auto p-3.5 font-mono text-[12.5px] leading-relaxed text-zinc-200">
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
  onRunCommand,
}: {
  content: string;
  sources?: CitationSource[];
  onPreviewHtml: (code: string) => void;
  onPreviewMermaid: (code: string) => void;
  onRunCommand?: (cmd: string) => void;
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
            return <TerminalCard key={idx} code={part.value} lang={lang} onRunCommand={onRunCommand} />;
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
                    className="my-2 overflow-x-auto rounded-lg border border-white/[0.08] bg-black/40"
                  >
                    <table className="w-full border-collapse text-left text-[12.5px]">
                      <thead>
                        <tr className="border-b border-white/[0.08] bg-white/[0.02]">
                          {headers.map((h, hi) => (
                            <th key={hi} className="px-3 py-2 font-semibold text-white">
                              <InlineText text={h} sources={sources} />
                            </th>
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {bodyRows.map((row, ri) => (
                          <tr key={ri} className="border-b border-white/[0.05] last:border-b-0">
                            {headers.map((_, ci) => (
                              <td key={ci} className="px-3 py-1.5 text-zinc-200">
                                <InlineText text={row[ci] ?? ""} sources={sources} />
                              </td>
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
                  <ul key={bIdx} className="space-y-1.5 pl-4 text-zinc-200">
                    {lines.map((l, lIdx) => (
                      <li key={lIdx} className="list-disc marker:text-zinc-600">
                        <InlineText text={l.trim().replace(/^[-*]\s+/, "")} sources={sources} />
                      </li>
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
                  >
                    <InlineText text={heading} sources={sources} />
                  </h3>
                );
              }
              return (
                <p key={bIdx} className="text-zinc-200">
                  {lines.map((line, li) => (
                    <span key={li}>
                      {li > 0 && <br />}
                      <InlineText text={line} sources={sources} />
                    </span>
                  ))}
                </p>
              );
            })}
          </div>
        );
      })}
    </div>
  );
});
