import { CheckCircle2, Circle } from "lucide-react";

export type InlineWidgetPayload = {
  kind: "table" | "metrics" | "checklist" | "diff_summary" | "bar_chart" | string;
  title: string;
  data: Record<string, any>;
};

export default function InlineAgentWidget({ widget }: { widget: InlineWidgetPayload }) {
  const { kind, title, data } = widget;
  if (!data || typeof data !== "object") return null;

  return (
    <div className="my-2 border-l-2 border-red-400/50 bg-white/[0.025] px-3 py-2 text-[11.5px] text-zinc-200">
      <div className="mb-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-400">
        {title}
      </div>

      {kind === "metrics" && Array.isArray(data.items) && (
        <div className="flex flex-wrap gap-4 font-mono tabular-nums">
          {data.items.map((it: any, idx: number) => (
            <div key={idx} className="min-w-[80px]">
              <div className="text-[9.5px] text-zinc-500">{String(it.label ?? "")}</div>
              <div className="text-[14px] font-semibold text-white">{String(it.value ?? "")}</div>
            </div>
          ))}
        </div>
      )}

      {kind === "checklist" && Array.isArray(data.items) && (
        <div className="space-y-1">
          {data.items.map((it: any, idx: number) => {
            const done = Boolean(it.done || it.status === "done");
            return (
              <div key={idx} className="flex items-center gap-2">
                {done ? (
                  <CheckCircle2 size={12} className="shrink-0 text-emerald-400" />
                ) : (
                  <Circle size={12} className="shrink-0 text-zinc-500" />
                )}
                <span className={done ? "text-zinc-400 line-through" : "text-zinc-100"}>
                  {String(it.label ?? it.title ?? "")}
                </span>
              </div>
            );
          })}
        </div>
      )}

      {kind === "table" && Array.isArray(data.headers) && Array.isArray(data.rows) && (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left text-[11px]">
            <thead>
              <tr className="border-b border-white/[0.08] text-zinc-400">
                {data.headers.map((h: any, i: number) => (
                  <th key={i} className="py-1 pr-3 font-medium">
                    {String(h)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {data.rows.map((row: any[], ri: number) => (
                <tr key={ri} className="border-b border-white/[0.04]">
                  {Array.isArray(row) &&
                    row.map((cell: any, ci: number) => (
                      <td key={ci} className="py-1 pr-3 font-mono text-zinc-200">
                        {String(cell)}
                      </td>
                    ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {kind === "bar_chart" && Array.isArray(data.bars) && (() => {
        const maxVal = Math.max(1, ...data.bars.map((b: any) => Number(b.value) || 0));
        return (
          <div className="space-y-1.5">
            {data.bars.map((b: any, i: number) => {
              const v = Number(b.value) || 0;
              const pct = Math.max(2, Math.round((v / maxVal) * 100));
              return (
                <div key={i} className="flex items-center gap-2 font-mono text-[10.5px]">
                  <span className="w-24 truncate text-zinc-400">{String(b.label ?? "")}</span>
                  <div className="h-2 flex-1 overflow-hidden bg-white/[0.06]">
                    <div
                      className="h-full bg-gradient-to-r from-red-400/80 to-amber-300/80"
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                  <span className="w-10 text-right text-zinc-200 tabular-nums">{v}</span>
                </div>
              );
            })}
          </div>
        );
      })()}

      {kind === "diff_summary" && Array.isArray(data.files) && (
        <div className="space-y-0.5 font-mono text-[10.5px]">
          {data.files.map((f: any, i: number) => (
            <div key={i} className="flex items-center justify-between gap-2">
              <span className="truncate text-zinc-200">{String(f.path ?? "")}</span>
              <span className="shrink-0 tabular-nums">
                <span className="text-emerald-400">+{Number(f.additions) || 0}</span>{" "}
                <span className="text-red-400">-{Number(f.deletions) || 0}</span>
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
