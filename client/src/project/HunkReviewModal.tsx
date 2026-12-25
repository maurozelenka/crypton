import { useEffect, useState } from "react";
import { Check, X } from "lucide-react";

type DiffHunk = {
  id: string;
  file: string;
  header: string;
  content: string;
  additions: number;
  deletions: number;
};

type Props = {
  workspacePath?: string;
  patch: string;
  onClose: () => void;
  onApplied: (count: number) => void;
};

export default function HunkReviewModal({ workspacePath, patch, onClose, onApplied }: Props) {
  const [hunks, setHunks] = useState<DiffHunk[]>([]);
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [revisionPrompt, setRevisionPrompt] = useState("");
  const [revStatus, setRevStatus] = useState("");

  useEffect(() => {
    let cancel = false;
    fetch("/api/agent/diff/hunks", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ patch }),
    })
      .then((r) => r.json())
      .then((d) => {
        if (cancel || !Array.isArray(d.hunks)) return;
        setHunks(d.hunks as DiffHunk[]);
        const init: Record<string, boolean> = {};
        for (const h of d.hunks as DiffHunk[]) init[h.id] = true;
        setSelected(init);
      })
      .catch(() => setErr("Failed to parse diff hunks."));
    return () => { cancel = true; };
  }, [patch]);

  const applySelected = async () => {
    if (!workspacePath) {
      setErr("No workspace selected.");
      return;
    }
    const acceptedIds = hunks.filter((h) => selected[h.id]).map((h) => h.id);
    if (acceptedIds.length === 0) {
      setErr("Select at least one hunk.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      const resp = await fetch("/api/agent/diff/apply-hunks", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: workspacePath, patch, acceptedIds }),
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        setErr(data.error || "Failed to apply selected hunks.");
        return;
      }
      onApplied(acceptedIds.length);
      onClose();
    } finally {
      setBusy(false);
    }
  };

  const hasFeedback = hunks.some((h) => !selected[h.id] || Boolean(notes[h.id]?.trim()));

  const generateRevision = async () => {
    setBusy(true);
    setErr("");
    setRevStatus("");
    try {
      const rejectedIds = hunks.filter((h) => !selected[h.id]).map((h) => h.id);
      const resp = await fetch("/api/agent/diff/revise", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          workspace: workspacePath || "",
          patch,
          notes,
          rejectedIds,
        }),
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok || !data.revisionPrompt) {
        setErr(data.error || "Add a hunk note or uncheck a hunk first.");
        return;
      }
      setRevisionPrompt(String(data.revisionPrompt));
      try {
        await navigator.clipboard.writeText(String(data.revisionPrompt));
        setRevStatus(`Revision prompt copied (${data.lessonsRecorded || 0} Reflexion lesson(s) saved)`);
      } catch {
        setRevStatus(`Revision prompt ready (${data.lessonsRecorded || 0} Reflexion lesson(s) saved)`);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="flex max-h-[85vh] w-full max-w-3xl flex-col border border-white/[0.12] bg-[#0e0e12] text-zinc-200 shadow-2xl">
        <div className="flex items-center justify-between border-b border-white/[0.08] px-4 py-3">
          <div>
            <div className="text-[13px] font-semibold text-white">Hunk-by-Hunk Diff Review</div>
            <div className="text-[11px] text-zinc-500">
              {hunks.filter((h) => selected[h.id]).length}/{hunks.length} hunk(s) selected
            </div>
          </div>
          <div className="flex items-center gap-2">
            {hasFeedback && (
              <button
                type="button"
                disabled={busy}
                onClick={() => void generateRevision()}
                className="rounded-md bg-sky-500/20 px-2.5 py-1 text-[11px] font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-40 cursor-pointer"
              >
                Generate Revision
              </button>
            )}
            <button
              type="button"
              disabled={busy}
              onClick={() => void applySelected()}
              className="inline-flex items-center gap-1 rounded-md bg-emerald-500/20 px-3 py-1 text-[11.5px] font-medium text-emerald-200 hover:bg-emerald-500/30 disabled:opacity-40 cursor-pointer"
            >
              <Check size={12} /> Apply selected
            </button>
            <button
              type="button"
              onClick={onClose}
              aria-label="Close hunk review"
              className="border-0 bg-transparent p-1 text-zinc-400 hover:text-white cursor-pointer"
            >
              <X size={15} />
            </button>
          </div>
        </div>
        {err && <div className="border-b border-red-500/30 bg-red-500/10 px-4 py-1.5 text-[11px] text-red-300">{err}</div>}
        {revStatus && (
          <div className="border-b border-sky-500/25 bg-sky-500/10 px-4 py-2 text-[11px] text-sky-200">
            <div>{revStatus}</div>
            {revisionPrompt && (
              <pre className="mt-1.5 max-h-28 overflow-auto font-mono text-[9.5px] text-zinc-200 whitespace-pre-wrap">{revisionPrompt}</pre>
            )}
          </div>
        )}
        <div className="min-h-0 flex-1 overflow-y-auto">
          {hunks.map((h) => {
            const on = Boolean(selected[h.id]);
            return (
              <div key={h.id} className="border-b border-white/[0.07] px-4 py-2.5 text-[11px]">
                <label className="flex cursor-pointer items-center justify-between gap-2">
                  <span className="flex items-center gap-2 font-mono text-zinc-100">
                    <input
                      type="checkbox"
                      checked={on}
                      onChange={(e) => setSelected((p) => ({ ...p, [h.id]: e.target.checked }))}
                    />
                    {h.file} <span className="text-zinc-500">{h.header}</span>
                  </span>
                  <span className="font-mono text-[10.5px] tabular-nums">
                    <span className="text-emerald-400">+{h.additions}</span>{" "}
                    <span className="text-red-400">-{h.deletions}</span>
                  </span>
                </label>
                <pre className="mt-1.5 max-h-48 overflow-auto border-l border-white/[0.1] pl-2.5 font-mono text-[10px] leading-relaxed text-zinc-300">
                  {h.content}
                </pre>
                <input
                  value={notes[h.id] || ""}
                  onChange={(e) => setNotes((p) => ({ ...p, [h.id]: e.target.value }))}
                  placeholder="Optional line/hunk review note…"
                  className="mt-1.5 w-full rounded border border-white/[0.07] bg-white/[0.02] px-2 py-1 text-[10.5px] text-zinc-200 placeholder:text-zinc-600 outline-none"
                />
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
