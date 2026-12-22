import { useState } from "react";
import { CheckIcon, CopyIcon, PlayIcon } from "@phosphor-icons/react";

export function TerminalCard({
  code,
  lang = "shell",
  onRunCommand,
}: {
  code: string;
  lang?: string;
  onRunCommand?: (command: string) => void;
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
        <span className="size-2 rounded-full bg-red-400" aria-hidden />
        <span className="font-mono text-[11.5px] font-medium text-fg-secondary">
          Shell · {lang}
        </span>
        <div className="ml-auto flex items-center gap-1.5">
          {onRunCommand && (
            <button
              type="button"
              onClick={() => onRunCommand(code.trim())}
              title="Run in Crypton terminal"
              className="interactive flex items-center gap-1 rounded-md border border-white/[0.08] bg-white/[0.04] px-2 py-1 text-[11px] text-emerald-300 hover:border-emerald-500/40 hover:bg-emerald-500/15 hover:text-emerald-200 cursor-pointer"
            >
              <PlayIcon className="size-3" weight="fill" />
              Run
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
          className="pointer-events-none absolute inset-0 bg-gradient-to-tr from-transparent via-transparent to-white/[0.04]"
          aria-hidden
        />
        <pre className="relative whitespace-pre">{code}</pre>
      </div>
    </div>
  );
}
