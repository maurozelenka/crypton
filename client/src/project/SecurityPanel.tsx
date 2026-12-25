import { useEffect, useRef, useState } from "react";
import { Download, Plus, Upload } from "lucide-react";
import { accessAudit } from "./auditStore";
import {
  rating,
  findingId,
  importReport,
  reportHtml,
  reportText,
  severities,
  statuses,
  type Audit,
  type Finding,
} from "./findings";
import ReviewPlan from "./ReviewPlan";
import { findingContext } from "./cyber";
import ReviewLabs from "./ReviewLabs";
import "./security.css";

export default function SecurityPanel({
  ask,
  root,
  name,
  excerpt,
  clearExcerpt,
  onEditing,
}: {
  ask: (prompt: string) => void;
  root: string;
  name: string;
  excerpt: string;
  clearExcerpt: () => void;
  onEditing: (value: boolean) => void;
}) {
  const [audit, setAudit] = useState<Audit>();
  const [notice, setNotice] = useState("");
  const [draft, setDraft] = useState<Finding>(() =>
    excerpt
      ? {
          id: findingId(),
          title: "",
          location: "",
          source: "Terminal",
          severity: "Info",
          status: "Open",
          notes: "",
          evidence: excerpt,
        }
      : undefined,
  );
  const [memory, setMemory] = useState("");
  const [targets, setTargets] = useState("");
  const [authorization, setAuthorization] = useState("");
  useEffect(() => {
    if (excerpt) clearExcerpt();
  }, [excerpt, clearExcerpt]);
  const [scope, setScope] = useState<string>();
  const [filter, setFilter] = useState("Active");
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [limit, setLimit] = useState(50);
  const picker = useRef<HTMLInputElement>(null);

  useEffect(() => {
    onEditing(!!draft || scope !== undefined);
    return () => onEditing(false);
  }, [!!draft, scope !== undefined, onEditing]);

  useEffect(() => {
    let current = true;
    accessAudit(root)
      .then((data) => {
        if (current) setAudit(data);
      })
      .catch(() => {
        if (current)
          setNotice(
            "Cannot read findings from IndexedDB. Reopen Security to retry.",
          );
      });
    return () => {
      current = false;
    };
  }, [root]);

  if (!audit) return <p role="status">{notice || "Loading…"}</p>;
  const { findings } = audit;
  const active = findings.filter(
    (f) => f.status === "Open" || f.status === "In review",
  );
  const visible = (filter === "Active" ? active : findings)
    .filter((f) => ["Active", "All"].includes(filter) || f.status === filter)
    .filter((f) =>
      [
        f.title,
        f.location,
        f.source,
        rating(f),
        f.notes,
        f.evidence ?? "",
        f.severity,
      ].some((s) => s.toLowerCase().includes(query.trim().toLowerCase())),
    )
    .sort(
      (a, b) => severities.indexOf(a.severity) - severities.indexOf(b.severity),
    );

  async function commit(change: Partial<Audit>, message: string) {
    setBusy(true);
    try {
      setAudit(
        await accessAudit(root, {
          ...audit,
          ...change,
          history: [
            { at: new Date().toISOString(), action: message },
            ...(audit.history ?? []),
          ].slice(0, 200),
        }),
      );
      setDraft(undefined);
      setScope(undefined);
      setNotice(message);
      return true;
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "Could not save.");
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function ingest(file: File) {
    if (file.size > 5 * 1024 * 1024)
      return setNotice("Choose a report up to 5 MB.");
    setBusy(true);
    try {
      const { added, duplicates, skipped } = importReport(
        await file.text(),
        findings,
      );
      const summary =
        added.length +
        " added · " +
        duplicates +
        " duplicates · " +
        skipped +
        " skipped";
      if (added.length) {
        setFilter("Active");
        setQuery("");
        await commit({ findings: [...added, ...findings] }, summary);
      } else setNotice(summary);
    } catch (error) {
      setNotice(
        error instanceof SyntaxError ? "Invalid report JSON." : String(error),
      );
    } finally {
      setBusy(false);
    }
  }

  function download(html = false) {
    const link = document.createElement("a");
    link.href = URL.createObjectURL(
      new Blob([html ? reportHtml(name, audit) : reportText(name, audit)], {
        type: html ? "text/html;charset=utf-8" : "text/plain;charset=utf-8",
      }),
    );
    link.download = html ? "security-review.html" : "security-review.txt";
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  }

  return (
    <section className="security-review">
      <div className="security-line">
        <strong>Crypton Cyber</strong>
        <button
          disabled={busy || !findings.length}
          title="Print or save as PDF"
          onClick={() => {
            const popup = window.open("", "_blank");
            if (!popup)
              return setNotice(
                "Allow pop-ups to print, or export HTML and print from your browser.",
              );
            popup.document.write(reportHtml(name, audit));
            popup.document.close();
            popup.focus();
            popup.print();
          }}
        >
          PDF
        </button>
        <button
          disabled={!findings.length || busy}
          onClick={() => download(true)}
          title="Export all saved findings"
        >
          <Download size={14} /> HTML
        </button>
        <button disabled={!findings.length || busy} onClick={() => download()}>
          TXT
        </button>
      </div>
      <p role="status">{notice || "Saved locally in this browser · " + name}</p>
      {draft ? (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            const saved = { ...draft, title: draft.title.trim() };
            const exists = findings.some((f) => f.id === saved.id);
            if (!exists) {
              setQuery("");
              setFilter("All");
            }
            void commit(
              {
                findings: exists
                  ? findings.map((f) => (f.id === saved.id ? saved : f))
                  : [saved, ...findings],
              },
              (exists ? "Updated" : "Added") +
                " · " +
                saved.source +
                " · " +
                "#" +
                saved.id.slice(0, 8) +
                " · " +
                saved.status,
            );
          }}
        >
          <small>
            {draft.source} · #{draft.id.slice(0, 8)}
          </small>
          <label>
            Finding
            <textarea
              required
              readOnly={!!draft.fingerprint}
              value={draft.title}
              onChange={(e) => setDraft({ ...draft, title: e.target.value })}
            />
          </label>
          <label>
            Location
            <input
              readOnly={!!draft.fingerprint}
              value={draft.location}
              onChange={(e) => setDraft({ ...draft, location: e.target.value })}
            />
          </label>
          <div className="security-line">
            <label>
              Severity
              <select
                value={draft.severity}
                onChange={(e) =>
                  setDraft({
                    ...draft,
                    severity: e.target.value as Finding["severity"],
                  })
                }
              >
                {severities.map((s) => (
                  <option key={s}>{s}</option>
                ))}
              </select>
            </label>
            <label>
              Status
              <select
                value={draft.status}
                onChange={(e) =>
                  setDraft({
                    ...draft,
                    status: e.target.value as Finding["status"],
                  })
                }
              >
                {statuses.map((s) => (
                  <option key={s}>{s}</option>
                ))}
              </select>
            </label>
          </div>
          <label>
            CVE identifier
            <input
              maxLength={32}
              placeholder="CVE-YYYY-NNNN"
              pattern="CVE-[0-9]{4}-[0-9]{4,}"
              value={draft.cve ?? ""}
              onChange={(e) =>
                setDraft({ ...draft, cve: e.target.value.toUpperCase() })
              }
            />
          </label>
          <label>
            CVSS base score · optional
            <input
              type="number"
              min="0"
              max="10"
              step="0.1"
              value={draft.cvss ?? ""}
              onChange={(e) => setDraft({ ...draft, cvss: e.target.value })}
            />
          </label>
          <label>
            Evidence · Remove secrets before saving or exporting
            <textarea
              rows={4}
              maxLength={4000}
              value={draft.evidence ?? ""}
              onChange={(e) => setDraft({ ...draft, evidence: e.target.value })}
            />
          </label>
          <label>
            Remediation and verification
            <textarea
              rows={6}
              value={draft.notes}
              onChange={(e) => setDraft({ ...draft, notes: e.target.value })}
            />
          </label>
          <div className="security-line">
            <button
              type="button"
              disabled={busy || !draft.title.trim()}
              onClick={() => ask(findingContext(draft))}
            >
              Draft AI review ↗
            </button>
            {draft.evidence && (
              <button
                type="button"
                disabled={busy}
                onClick={() => ask(findingContext(draft, true))}
              >
                Draft with evidence ↗
              </button>
            )}
          </div>
          <small>
            Review the draft before sending it to the selected provider.
          </small>
          <div className="security-line">
            <button
              type="button"
              disabled={busy}
              onClick={() => setDraft(undefined)}
            >
              Cancel
            </button>
            <button
              className="primary"
              disabled={
                busy ||
                !draft.title.trim() ||
                (findings.length >= 5000 &&
                  !findings.some((f) => f.id === draft.id))
              }
            >
              Save finding
            </button>
          </div>
        </form>
      ) : (
        <>
          {scope !== undefined ? (
            <>
              <label>
                Authorized targets · one per line
                <textarea
                  rows={3}
                  value={targets}
                  onChange={(e) => setTargets(e.target.value)}
                />
              </label>
              <label>
                Audit memory · internal notes excluded from reports
                <textarea
                  rows={4}
                  maxLength={4000}
                  value={memory}
                  onChange={(e) => setMemory(e.target.value)}
                />
              </label>
              <label>
                Approval reference and validity
                <input
                  value={authorization}
                  onChange={(e) => setAuthorization(e.target.value)}
                />
              </label>
              <label>
                Review scope and exclusions
                <textarea
                  aria-label="Review scope"
                  rows={3}
                  value={scope}
                  onChange={(e) => setScope(e.target.value)}
                />
              </label>
              <div className="security-line">
                <button disabled={busy} onClick={() => setScope(undefined)}>
                  Cancel
                </button>
                <button
                  disabled={busy}
                  onClick={() =>
                    commit(
                      {
                        memory: memory.trim(),
                        scope: scope.trim(),
                        targets: targets.trim(),
                        authorization: authorization.trim(),
                      },
                      "Scope saved",
                    )
                  }
                >
                  Save scope
                </button>
              </div>
            </>
          ) : (
            <>
              <button
                className="scope"
                disabled={busy}
                onClick={() => {
                  setMemory(audit.memory ?? "");
                  setScope(audit.scope);
                  setTargets(audit.targets ?? "");
                  setAuthorization(audit.authorization ?? "");
                }}
              >
                Scope & memory ·{" "}
                {audit.scope || audit.targets || "Define review boundaries"}
              </button>
              <div className="security-line">
                <button disabled={busy} onClick={() => picker.current?.click()}>
                  <Upload size={14} /> Import report
                </button>
                <input
                  hidden
                  ref={picker}
                  type="file"
                  accept=".sarif,.json,.xml"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    e.target.value = "";
                    if (file) void ingest(file);
                  }}
                />
                <button
                  className="primary"
                  disabled={busy || findings.length >= 5000}
                  onClick={() =>
                    setDraft({
                      id: findingId(),
                      source: "Manual",
                      title: "",
                      location: "",
                      notes: "",
                      severity: "Medium",
                      status: "Open",
                    })
                  }
                >
                  <Plus size={14} /> Add finding
                </button>
              </div>
              <small>
                SARIF · Burp XML · ZAP JSON/XML · Nmap XML totals · 5 MB
              </small>
              <details>
                <summary>
                  Recent activity · {audit.history?.length ?? 0}
                </summary>
                {audit.history?.map((h, i) => (
                  <p key={i}>
                    <small>{new Date(h.at).toLocaleString()}</small>
                    <br />
                    {h.action}
                  </p>
                ))}
                <small>
                  Last 200 saved changes. Reports include activity and evidence.
                </small>
              </details>
              <ReviewLabs />
              <ReviewPlan audit={audit} busy={busy} commit={commit} ask={ask} />
              <div className="security-line">
                <input
                  type="search"
                  aria-label="Search findings"
                  placeholder="Search findings…"
                  value={query}
                  onChange={(e) => {
                    setQuery(e.target.value);
                    setLimit(50);
                  }}
                />
                <select
                  aria-label="Status filter"
                  value={filter}
                  onChange={(e) => {
                    setFilter(e.target.value);
                    setLimit(50);
                  }}
                >
                  {["Active", "All", ...statuses].map((s) => (
                    <option key={s}>{s}</option>
                  ))}
                </select>
              </div>
              <small>
                {active.length} active · {findings.length} total
              </small>
              {!visible.length && (
                <p>
                  {findings.length
                    ? "No matches for these filters."
                    : "Import a report or record a finding to start the review."}
                </p>
              )}
              {visible.slice(0, limit).map((f) => (
                <button
                  key={f.id}
                  className="finding"
                  disabled={busy}
                  onClick={() => setDraft(f)}
                >
                  <div className="security-line">
                    <span data-severity={f.severity}>{f.severity}</span>
                    <small>{f.status}</small>
                  </div>
                  <span>{f.title}</span>
                  <small>
                    {[rating(f), f.source, f.location]
                      .filter(Boolean)
                      .join(" · ")}
                  </small>
                </button>
              ))}
              {visible.length > limit && (
                <button onClick={() => setLimit(limit + 50)}>Show more</button>
              )}
            </>
          )}
        </>
      )}
    </section>
  );
}
