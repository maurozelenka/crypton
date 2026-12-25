import { DotsThreeIcon, GitForkIcon, PushPinSimpleIcon } from "@phosphor-icons/react";
import type { Thread } from "@/chat/types";
import { cn } from "@/lib/utils";

function formatThreadTime(ts?: number): string {
  if (!ts) return "";
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return "now";
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins}m`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}d`;
  const months = Math.floor(days / 30);
  return `${months}mo`;
}

export function ThreadRow({
  thread,
  active,
  isRenaming,
  renameDraft,
  onRenameChange,
  onRenameCommit,
  onRenameCancel,
  onSelect,
  onContextMenu,
}: {
  thread: Thread;
  active: boolean;
  isRenaming: boolean;
  renameDraft: string;
  onRenameChange: (v: string) => void;
  onRenameCommit: () => void;
  onRenameCancel: () => void;
  onSelect: () => void;
  onContextMenu: (e: React.MouseEvent) => void;
}) {
  const timeLabel = formatThreadTime(thread.updatedAt);
  return (
    <div
      onClick={onSelect}
      onContextMenu={onContextMenu}
      className={cn(
        "group flex cursor-pointer items-center gap-2 rounded-xl px-2.5 py-2 text-[13px] transition-colors",
        active
          ? "bg-[#1a1a1e] font-medium text-white"
          : "text-fg-secondary hover:bg-white/[0.04] hover:text-white",
      )}
    >
      {thread.attention ? (
        <span
          title={
            thread.attention === "approval"
              ? "Approval needed"
              : thread.attention === "question"
                ? "Input needed"
                : thread.attention === "handoff"
                  ? "Browser handoff waiting"
                  : thread.attention === "error"
                    ? "Attention needed"
                    : "Task finished"
          }
          className={cn(
            "size-1.5 shrink-0 rounded-full",
            thread.attention === "done"
              ? "bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.8)]"
              : thread.attention === "error"
                ? "bg-red-500 shadow-[0_0_8px_rgba(239,68,68,0.9)]"
                : "animate-pulse bg-amber-400 shadow-[0_0_8px_rgba(251,191,36,0.9)]",
          )}
        />
      ) : thread.unread ? (
        <span className="size-1.5 shrink-0 rounded-full bg-red-500 shadow-[0_0_8px_rgba(239,68,68,0.9)]" />
      ) : null}
      {thread.parentThreadId && !isRenaming && (
        <GitForkIcon className="size-3 shrink-0 text-zinc-500" />
      )}
      {isRenaming ? (
        <input
          type="text"
          autoFocus
          value={renameDraft}
          onClick={(e) => e.stopPropagation()}
          onChange={(e) => onRenameChange(e.target.value)}
          onBlur={onRenameCommit}
          onKeyDown={(e) => {
            if (e.key === "Enter") onRenameCommit();
            if (e.key === "Escape") onRenameCancel();
          }}
          className="min-w-0 flex-1 rounded bg-black/70 px-1.5 py-0.5 text-[12.5px] text-white outline-none ring-1 ring-red-500/50"
        />
      ) : (
        <span className="min-w-0 flex-1 truncate">{thread.title}</span>
      )}
      <div className="grid shrink-0 items-center justify-items-end">
        <div className="col-start-1 row-start-1 flex items-center gap-1 group-hover:invisible group-focus-within:invisible pointer-coarse:invisible">
          {thread.pinned && <PushPinSimpleIcon className="size-3 text-fg-muted" weight="fill" />}
          {timeLabel && !isRenaming && (
            <span className="font-mono text-[10.5px] text-fg-muted/75">{timeLabel}</span>
          )}
        </div>
        <button
          type="button"
          onClick={onContextMenu}
          aria-label={`Options for ${thread.title}`}
          className="pointer-events-none col-start-1 row-start-1 inline-grid size-5 cursor-pointer place-items-center rounded text-fg-muted opacity-0 hover:bg-white/[0.08] hover:text-white group-hover:pointer-events-auto group-hover:opacity-100 focus-visible:pointer-events-auto focus-visible:opacity-100 pointer-coarse:pointer-events-auto pointer-coarse:opacity-100"
        >
          <DotsThreeIcon className="size-4" weight="bold" />
        </button>
      </div>
    </div>
  );
}
