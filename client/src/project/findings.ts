export const severities = [
  "Critical",
  "High",
  "Medium",
  "Low",
  "Info",
] as const;
export const statuses = ["Open", "In review", "Resolved", "Dismissed"] as const;
export type Finding = {
  id: string;
  source: string;
  title: string;
  location: string;
  severity: (typeof severities)[number];
  status: (typeof statuses)[number];
  notes: string;
  evidence?: string;
  cve?: string;
  cvss?: string;
  fingerprint?: string;
};
export type Audit = {
  revision: number;
  scope: string;
  targets?: string;
  tasks?: { label: string; done: boolean }[];
  memory?: string;
  authorization?: string;
  history?: { at: string; action: string }[];
  findings: Finding[];
};
export const emptyAudit: Audit = { revision: 0, scope: "", findings: [] };

export function findingId() {
  return crypto.getRandomValues(new Uint32Array(4)).join("-");
}

function text(value: unknown) {
  return typeof value === "string" ? value.trim() : "";
}

function severity(score: unknown, level: string): Finding["severity"] {
  const numeric =
    typeof score === "number" || text(score) ? Number(score) : NaN;
  if (numeric >= 0 && numeric <= 10) {
    if (numeric >= 9) return "Critical";
    if (numeric >= 7) return "High";
    if (numeric >= 4) return "Medium";
    return numeric > 0 ? "Low" : "Info";
  }
  if (level === "error") return "High";
  return level === "warning" ? "Medium" : "Info";
}

export function importSarif(raw: string, previous: Finding[]) {
  const report = JSON.parse(raw);
  if (report?.version !== "2.1.0" || !Array.isArray(report.runs)) {
    throw new Error("Expected a SARIF 2.1.0 report.");
  }
  const batch = collector(previous);
  for (const run of report.runs) {
    const driver = run?.tool?.driver;
    if (!text(driver?.name) || !Array.isArray(run.results)) {
      throw new Error("Each run needs a tool name and a results array.");
    }
    const rules = new Map<
      string,
      {
        id?: string;
        properties?: Record<string, unknown>;
        defaultConfiguration?: { level?: string };
      }
    >();
    for (const rule of driver.rules ?? []) {
      if (text(rule?.id)) rules.set(rule.id, rule);
    }
    for (const result of run.results) {
      const title =
        text(result?.message?.text) || text(result?.message?.markdown);
      if (
        !title ||
        result.baselineState === "absent" ||
        result.suppressions?.some(
          (s: { status?: string }) => s?.status === "accepted",
        )
      ) {
        batch.skip();
        continue;
      }
      const rule = rules.get(result.ruleId) ?? driver.rules?.[result.ruleIndex];
      const ruleId = text(result.ruleId) || text(rule?.id);
      const source = [driver.name, ruleId].filter(Boolean).join(" · ");
      const place = result.locations?.[0]?.physicalLocation;
      const file = place?.artifactLocation;
      const path =
        text(file?.uri) || text(run.artifacts?.[file?.index]?.location?.uri);
      const location = [
        path,
        place?.region?.startLine,
        place?.region?.startColumn,
      ]
        .filter(Boolean)
        .join(":");
      batch.add({
        title,
        source,
        location,
        notes: "",
        status: "Open",
        severity: severity(
          result.properties?.["security-severity"] ??
            rule?.properties?.["security-severity"],
          result.level ?? rule?.defaultConfiguration?.level ?? "warning",
        ),
      });
    }
  }
  return batch.result();
}

export function rating(f: Finding) {
  return [f.cve, f.cvss && "CVSS " + f.cvss].filter(Boolean).join(" · ");
}

function overview(audit: Audit) {
  return [
    "Scope: " + (audit.scope || "Unspecified"),
    "Authorized targets: " + (audit.targets || "Unspecified"),
    "Approval: " + (audit.authorization || "Unspecified"),
    ...(audit.tasks?.length
      ? [
          "Review plan",
          ...audit.tasks.map((t) => (t.done ? "[x] " : "[ ] ") + t.label),
        ]
      : []),
    statuses
      .map(
        (state) =>
          state +
          ": " +
          audit.findings.filter((f) => f.status === state).length,
      )
      .join(" · "),
  ];
}
export function reportText(name: string, audit: Audit) {
  return [
    "Security review — " + name,
    ...overview(audit),
    ...audit.findings.map((item) =>
      [
        "[" + item.severity + "] " + item.title,
        rating(item),
        item.status + " · " + item.source,
        item.location,
        item.notes,
        item.evidence && "Evidence: " + item.evidence,
      ]
        .filter(Boolean)
        .join("\n"),
    ),
    ...(audit.history ?? []).map((h) => h.at + " " + h.action),
  ].join("\n\n");
}
function collector(previous: Finding[]) {
  const known = new Set(previous.map((f) => f.fingerprint));
  const added: Finding[] = [];
  let duplicates = 0,
    skipped = 0;
  return {
    skip() {
      skipped++;
    },
    add(item: Omit<Finding, "id" | "fingerprint">) {
      const { source, location, title } = item;
      if (!title) {
        skipped++;
        return;
      }
      if (source.length > 512 || location.length > 2048 || title.length > 16000)
        throw new Error("Report contains an oversized finding.");
      const fingerprint = JSON.stringify([source, location, title]);
      if (known.has(fingerprint)) {
        duplicates++;
        return;
      }
      if (added.length + previous.length >= 5000)
        throw new Error("Project limit of 5,000 findings exceeded.");
      known.add(fingerprint);
      added.push({ ...item, id: findingId(), fingerprint });
    },
    result: () => ({ added, duplicates, skipped }),
  };
}

function cleanLocation(value: string) {
  return value.split(/[?#]/, 1)[0].replace(/^(https?:\/\/)[^/]*@/i, "$1");
}

export function importReport(raw: string, previous: Finding[]) {
  const batch = collector(previous);
  function alert(source: string, title: string, place: string, risk: string) {
    const severity =
      severities.find((s) => s.toLowerCase() === risk.toLowerCase()) ??
      (["Info", "Low", "Medium", "High"] as const).find(
        (_, i) => String(i) === risk,
      ) ??
      "Info";
    batch.add({
      title,
      source,
      location: cleanLocation(place),
      severity,
      notes: "",
      status: "Open",
    });
  }
  if (!raw.trimStart().startsWith("<")) {
    const report = JSON.parse(raw);
    if (!Array.isArray(report?.site)) return importSarif(raw, previous);
    for (const site of report.site) {
      if (!Array.isArray(site?.alerts)) throw new Error("Missing ZAP alerts.");
      for (const row of site.alerts) {
        alert(
          "ZAP",
          text(row?.name) || text(row?.alert),
          text(site["@name"]) || text(row?.instances?.[0]?.uri),
          String(row?.riskcode),
        );
      }
    }
    return batch.result();
  }
  // Strip inert tool schemas before parsing. Reject external and entity declarations.
  const xml = raw
    .replace(
      /<!DOCTYPE\s+issues\s*\[\s*(?:<!(?:ELEMENT|ATTLIST)\s+[^<>%]*>\s*)*\]\s*>/i,
      "",
    )
    .replace(/<!DOCTYPE\s+nmaprun\s*>/i, "")
    .replace(/<\?xml-stylesheet[^?]*\?>/gi, "");
  if (/<!DOCTYPE|<!ENTITY/i.test(xml))
    throw new Error("XML declarations with DTDs or entities are unsupported.");
  const root = new DOMParser().parseFromString(
    xml,
    "application/xml",
  ).documentElement;
  if (root.querySelector("parsererror")) throw new Error("Malformed XML.");
  function read(el: Element, key: string) {
    return text(el.querySelector(":scope > " + key)?.textContent);
  }
  if (root.tagName === "issues") {
    for (const row of root.querySelectorAll(":scope > issue")) {
      alert(
        "Burp Suite",
        read(row, "name"),
        read(row, "host") + read(row, "path"),
        read(row, "severity"),
      );
    }
  } else if (root.tagName === "OWASPZAPReport") {
    for (const site of root.querySelectorAll(":scope > site")) {
      for (const row of site.querySelectorAll("alerts > alertitem")) {
        alert(
          "ZAP",
          read(row, "name") || read(row, "alert"),
          text(site.getAttribute("name")),
          read(row, "riskcode"),
        );
      }
    }
  } else if (root.tagName === "nmaprun") {
    const total = root.querySelector("runstats > hosts")?.getAttribute("total");
    if (!/^\d{1,10}$/.test(total ?? ""))
      throw new Error("Missing Nmap host count.");
    alert(
      "Nmap",
      "Inventory summary · " + total + " hosts",
      text(root.getAttribute("start")).replace(/\D/g, "").slice(0, 12),
      "Info",
    );
  } else throw new Error("Unsupported or malformed XML report.");
  return batch.result();
}
export function reportHtml(name: string, audit: Audit) {
  const escape = (s: string) =>
    s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  const sections = severities
    .map((level) => {
      const rows = audit.findings.filter((f) => f.severity === level);
      if (!rows.length) return "";
      return (
        "<h2>" +
        level +
        " · " +
        rows.length +
        "</h2>" +
        rows
          .map(
            (f) =>
              "<article><strong>" +
              escape(f.title) +
              "</strong><p>" +
              escape(
                [f.status, rating(f), f.source, f.location]
                  .filter(Boolean)
                  .join(" · "),
              ) +
              "</p>" +
              (f.notes
                ? "<b>Remediation and verification</b><p>" +
                  escape(f.notes) +
                  "</p>"
                : "") +
              (f.evidence
                ? "<b>Evidence</b><pre>" + escape(f.evidence) + "</pre>"
                : "") +
              "</article>",
          )
          .join("")
      );
    })
    .join("");
  return `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'"><title>Security review</title>
  <style>body{margin:5% auto;padding:0 5%;max-width:820px;font:15px/1.55 system-ui;color:#202126;overflow-wrap:anywhere}h2{border-bottom:2px solid #bc342e}h2,strong{break-after:avoid}article{break-inside:avoid;padding:16px 0;border-bottom:1px solid #ccc}strong{font-size:18px}pre,p{white-space:pre-wrap}small{color:#555}</style>
  <small>CRYPTON / SECURITY REVIEW · ${new Date().toISOString()}</small><h1>${escape(name)}</h1>
  <p>${escape(overview(audit).join("\n"))}</p>
  ${sections}<h2>Recent activity</h2>${(audit.history ?? []).map((h) => "<p>" + escape(h.at + " · " + h.action) + "</p>").join("")}`;
}
