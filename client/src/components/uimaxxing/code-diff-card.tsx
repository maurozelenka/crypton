import { useState } from "react";
import {
  ArrowRightIcon,
  CaretRightIcon,
  CaretUpIcon,
  CheckIcon,
  CopyIcon,
  FolderIcon,
} from "@phosphor-icons/react";
import { cn } from "@/lib/utils";

export function CodeDiffCard({
  code,
  filename = "changes.diff",
}: {
  code: string;
  filename?: string;
}) {
  const [expanded, setExpanded] = useState(true);
  const [copied, setCopied] = useState(false);

  const rawLines = code.split("\n");
  let added = 0;
  let removed = 0;
  for (const l of rawLines) {
    if (l.startsWith("+") && !l.startsWith("+++")) added++;
    else if (l.startsWith("-") && !l.startsWith("---")) removed++;
  }

  const handleCopy = async () => {
    await navigator.clipboard.writeText(code);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="stroke-lit my-3 w-full overflow-hidden rounded-xl bg-surface text-[13px] shadow-xl shadow-black/40">
      <div className="flex h-11 items-center gap-2.5 border-b border-border px-4">
        <FolderIcon className="size-4 text-fg-muted" />
        <span className="font-medium text-fg">diff</span>
        <ArrowRightIcon className="size-3.5 text-fg-muted" />
        <span className="truncate text-fg-secondary">{filename}</span>
        <div className="ml-auto flex items-center gap-2">
          <button
            type="button"
            onClick={handleCopy}
            className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] text-fg-secondary hover:border-white/[0.2] hover:text-white cursor-pointer"
          >
            {copied ? (
              <>
                <CheckIcon className="size-3.5 text-emerald-400" />
                Copiado
              </>
            ) : (
              <>
                <CopyIcon className="size-3.5" />
                Copiar
              </>
            )}
          </button>
        </div>
      </div>

      <div className="p-2.5">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className={cn(
            "interactive flex h-[36px] w-full items-center gap-2.5 rounded-lg border px-3 text-left cursor-pointer",
            expanded
              ? "border-select-line/70 bg-gradient-to-r from-select-bg to-select-bg-2"
              : "border-transparent hover:bg-white/[0.04]",
          )}
        >
          {expanded ? (
            <CaretUpIcon className="size-3.5 shrink-0 text-code-accent" weight="bold" />
          ) : (
            <CaretRightIcon className="size-3.5 shrink-0 text-fg-muted" weight="bold" />
          )}
          <span className="truncate font-mono text-xs text-fg">{filename}</span>
          <span className="ml-auto flex items-center gap-2 font-mono text-xs font-medium">
            <span className="text-code-add">+{added}</span>
            <span className="text-code-del">−{removed}</span>
          </span>
        </button>

        {expanded && (
          <div className="mt-1.5 overflow-x-auto rounded-lg bg-white/[0.02] py-2 font-mono text-[12px] leading-6">
            {rawLines.map((line, i) => {
              const isAdd = line.startsWith("+") && !line.startsWith("+++");
              const isDel = line.startsWith("-") && !line.startsWith("---");
              const isHunk = line.startsWith("@@");
              return (
                <div
                  key={i}
                  className={cn(
                    "flex items-center px-3",
                    isAdd && "bg-emerald-500/12 text-code-add",
                    isDel && "bg-red-500/12 text-code-del",
                    isHunk && "bg-white/[0.04] text-fg-muted",
                    !isAdd && !isDel && !isHunk && "text-fg-secondary",
                  )}
                >
                  <span className="w-8 shrink-0 select-none text-[11px] text-fg-muted/70 tabular-nums">
                    {i + 1}
                  </span>
                  <span className="whitespace-pre">{line || " "}</span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
