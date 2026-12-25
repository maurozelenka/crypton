import type { Audit } from "./findings";
import { reviewPlan, planContext } from "./cyber";
import { useState } from "react";

type Props = {
  audit: Audit;
  busy: boolean;
  commit: (change: Partial<Audit>, message: string) => Promise<boolean>;
  ask: (prompt: string) => void;
};

export default function ReviewPlan({ audit, busy, commit, ask }: Props) {
  const [label, setLabel] = useState("");
  const tasks = audit.tasks ?? [];
  const next = reviewPlan(audit);
  const completed = tasks.filter((t) => t.done).length;
  return (
    <details className="review-plan" open>
      <summary>
        Review plan · {completed}/{tasks.length}
      </summary>
      {tasks.length > 0 && (
        <progress
          aria-label="Review progress"
          max={tasks.length}
          value={completed}
        />
      )}
      {tasks.map((task, i) => (
        <div className="security-line" key={i}>
          <button
            disabled={busy}
            type="button"
            aria-pressed={task.done}
            onClick={() =>
              commit(
                {
                  tasks: tasks.map((t, j) =>
                    i === j ? { ...task, done: !task.done } : t,
                  ),
                },
                (task.done ? "Reopened" : "Completed") + " task " + (i + 1),
              )
            }
          >
            {task.done ? "✓" : "○"} {task.label}
          </button>
          <button
            disabled={busy}
            aria-label={"Remove " + task.label}
            onClick={() =>
              commit(
                { tasks: tasks.filter((_, j) => i !== j) },
                "Removed task " + (i + 1),
              )
            }
          >
            ×
          </button>
        </div>
      ))}
      <form
        className="security-line"
        onSubmit={async (e) => {
          e.preventDefault();
          if (!label.trim() || busy) return;
          if (
            await commit(
              { tasks: [...tasks, { label: label.trim(), done: false }] },
              "Added task",
            )
          )
            setLabel("");
        }}
      >
        <input
          aria-label="New task"
          placeholder="Add a review task…"
          maxLength={180}
          disabled={busy}
          value={label}
          onChange={(e) => setLabel(e.target.value)}
        />
        <button disabled={busy || !label.trim()}>Add</button>
      </form>
      <div className="security-line">
        <button
          disabled={busy || !next.length}
          onClick={() =>
            commit({ tasks: [...tasks, ...next] }, "Generated review tasks")
          }
        >
          Generate tasks
        </button>
        <button disabled={busy} onClick={() => ask(planContext(audit))}>
          Draft AI plan ↗
        </button>
      </div>
      <small>
        Preview scope, memory, tasks and up to 20 active findings in chat before
        sending.
      </small>
    </details>
  );
}
