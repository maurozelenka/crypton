export type StudioProfile = "code" | "red" | "blue" | "purple" | "cti" | "grc";

export interface CyberShortcut {
  label: string;
  prompt: string;
}

export interface CyberSpecialization {
  id: string;
  domain: StudioProfile;
  label: string;
  shortDesc: string;
  frameworkRef: string;
  readOnly: boolean;
  autoVerify: boolean;
  defaultTemp?: number;
  defaultSkills?: string[];
  shortcuts: CyberShortcut[];
  source?: string;
}

export interface CyberDomain {
  id: StudioProfile;
  label: string;
  accent: string;
  hue: number;
  headline: string;
  subtitle: string;
  defaultSpecialization: string;
  specializations: CyberSpecialization[];
}

export function isStudioProfile(value: unknown): value is StudioProfile {
  return (
    value === "code" ||
    value === "red" ||
    value === "blue" ||
    value === "purple" ||
    value === "cti" ||
    value === "grc"
  );
}

export const BUILTIN_CYBER_DOMAINS: CyberDomain[] = [
  {
    id: "code",
    label: "Code",
    accent: "#ff5b50",
    hue: 0,
    headline: "What are we building",
    subtitle: "Engineering & DevSecOps",
    defaultSpecialization: "general",
    specializations: [
      {
        id: "general",
        domain: "code",
        label: "Software Engineer",
        shortDesc: "Build features, debug issues, refactor, and write tests.",
        frameworkRef: "NIST NICE DD",
        readOnly: false,
        autoVerify: false,
        shortcuts: [
          { label: "Write code", prompt: "Help me implement " },
          { label: "Debug", prompt: "Help me trace and fix this error. Here is the log:\n" },
          { label: "Review", prompt: "Review the following code for bugs and suggest tests:\n" },
          { label: "Plan", prompt: "Create a step-by-step implementation plan for " },
        ],
      },
      {
        id: "secure-by-design",
        domain: "code",
        label: "DevSecOps",
        shortDesc: "Implement features with secure defaults, validation, and security tests.",
        frameworkRef: "ENISA Implementer · NIST DD",
        readOnly: false,
        autoVerify: true,
        shortcuts: [
          { label: "Secure Feature", prompt: "Implement this feature with strict input validation, auth checks, and security unit tests: " },
          { label: "CI Security Gate", prompt: "Review our CI/CD workflow and add safe static analysis, dependency audit, and secret-scanning checks." },
          { label: "Auth Guard", prompt: "Design and implement fail-closed authentication and authorization middleware for " },
          { label: "Security Tests", prompt: "Write automated regression tests covering path traversal, injection, and authz edge cases for " },
        ],
      },
    ],
  },
  {
    id: "red",
    label: "Red",
    accent: "#ff4545",
    hue: 0,
    headline: "What are we auditing",
    subtitle: "Authorized Assessment & AppSec",
    defaultSpecialization: "appsec-web-api",
    specializations: [
      {
        id: "appsec-web-api",
        domain: "red",
        label: "Web & API AppSec",
        shortDesc: "OWASP Top 10, API Top 10, injection sinks, SSRF, and business logic review.",
        frameworkRef: "ENISA Penetration Tester · NIST PR",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "OWASP Audit", prompt: "Load owasp-code-review and audit this workspace for OWASP Top 10 / CWE vulnerabilities, recording confirmed findings with exact file and line evidence." },
          { label: "Surface Map", prompt: "Map every external entrypoint (HTTP routes, WebSockets, IPC, file parsers), input sources, and trust boundaries in this project." },
          { label: "Injection Review", prompt: "Trace untrusted user inputs to SQL, shell, template, file path, and outbound HTTP sinks; record confirmed findings." },
          { label: "Export Summary", prompt: "Call list_findings and produce an executive Red Team audit summary ranked by severity with CWE/OWASP tags." },
        ],
      },
      {
        id: "auth-access",
        domain: "red",
        label: "Auth & Access",
        shortDesc: "AuthN/AuthZ boundaries, JWT/OAuth/sessions, IDOR, and privilege checks.",
        frameworkRef: "ENISA Penetration Tester · NIST PR",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "Auth Matrix", prompt: "Build a route-by-route authorization matrix showing which endpoints check authentication, origin/loopback, and permissions." },
          { label: "IDOR & RBAC", prompt: "Inspect resource access handlers for missing ownership checks, IDOR, or privilege escalation paths." },
          { label: "Session & JWT", prompt: "Review token validation, cookie flags, session storage, and credential handling across the project." },
          { label: "Bypass Check", prompt: "Check middleware ordering and fallback paths for authentication or origin-check bypasses." },
        ],
      },
      {
        id: "cloud-containers",
        domain: "red",
        label: "Cloud & Docker",
        shortDesc: "Audit Dockerfiles, Compose, Kubernetes, Terraform, IAM, and exposure.",
        frameworkRef: "ENISA Architect & Auditor · NIST IO",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "Docker Audit", prompt: "Use glob_files to find all Dockerfiles and compose files, then audit for root containers, exposed ports, socket mounts, and unpinned images." },
          { label: "IaC & IAM", prompt: "Audit cloud/IaC configs for wildcard permissions, public buckets/endpoints, and missing encryption." },
          { label: "Network Exposure", prompt: "Inspect server bind addresses, CORS, proxy headers, and TLS configuration across the codebase." },
          { label: "Config Findings", prompt: "List all recorded infrastructure misconfigurations and prioritize fixes by exposure risk." },
        ],
      },
      {
        id: "supply-chain",
        domain: "red",
        label: "Secrets & Supply",
        shortDesc: "Hardcoded secrets, CI/CD workflow risks, lockfiles, and untrusted inputs.",
        frameworkRef: "ENISA Researcher · NIST PR",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "Secret Scan", prompt: "Load secrets-and-config-audit and search the workspace for hardcoded tokens, keys, default credentials, or unsafe .env handling." },
          { label: "CI/CD Audit", prompt: "Inspect .github/workflows and build scripts for unpinned actions, excessive GITHUB_TOKEN permissions, or script injection." },
          { label: "Deps Hygiene", prompt: "Review go.mod / package.json / lockfiles for risky, deprecated, or unpinned dependencies." },
          { label: "Trust Boundaries", prompt: "Trace how external downloads, templates, or third-party plugins are validated before use." },
        ],
      },
    ],
  },
  {
    id: "blue",
    label: "Blue",
    accent: "#38bdf8",
    hue: 202,
    headline: "What are we defending",
    subtitle: "Defense, Hardening, SOC & DFIR",
    defaultSpecialization: "patch-remediation",
    specializations: [
      {
        id: "patch-remediation",
        domain: "blue",
        label: "Patch & Verify",
        shortDesc: "Close open findings with minimal patches, run tests, and mark verified.",
        frameworkRef: "ENISA Implementer · NIST DD/PR",
        readOnly: false,
        autoVerify: true,
        shortcuts: [
          { label: "Patch Findings", prompt: "Call list_findings, load patch-and-verify, fix the highest-severity open finding with a minimal patch, run tests, and update its status." },
          { label: "Regression Tests", prompt: "Add automated security regression tests for the most recent fixes in this workspace and verify they pass." },
          { label: "Fix Input Sink", prompt: "Harden this vulnerable handler against injection and path traversal while keeping existing behavior intact: " },
          { label: "Verify All", prompt: "Review all patched findings with list_findings, verify the code and tests, and mark confirmed ones as verified." },
        ],
      },
      {
        id: "hardening",
        domain: "blue",
        label: "Hardening",
        shortDesc: "HTTP security headers, CSP, CORS, TLS, containers, and least privilege.",
        frameworkRef: "ENISA Implementer & Architect · NIST IO",
        readOnly: false,
        autoVerify: true,
        shortcuts: [
          { label: "HTTP Hardening", prompt: "Load blue-hardening-audit and inspect/harden HTTP headers, CORS, request limits, and timeouts in this project." },
          { label: "Container Hardening", prompt: "Harden our Dockerfile / docker-compose for non-root execution, minimal capabilities, and network isolation." },
          { label: "Least Privilege", prompt: "Audit file permissions, process spawning, and API boundaries to enforce least privilege." },
          { label: "Rate Limits", prompt: "Design and add defensive rate limiting and resource caps for sensitive endpoints in this workspace." },
        ],
      },
      {
        id: "detection-eng",
        domain: "blue",
        label: "Detection Eng",
        shortDesc: "Author Sigma, YARA, WAF, and SIEM/KQL detection rules mapped to ATT&CK.",
        frameworkRef: "ENISA Incident Responder · NIST PR",
        readOnly: false,
        autoVerify: false,
        shortcuts: [
          { label: "Sigma Rule", prompt: "Load detection-rules-and-triage and write a production-ready Sigma YAML rule (with MITRE ATT&CK tags and false-positive tuning) for " },
          { label: "YARA Rule", prompt: "Write a clean, low-false-positive YARA rule with metadata and string/condition explanations to detect " },
          { label: "WAF / Rate Rule", prompt: "Design defensive WAF and application-layer alert rules to detect abuse against our API routes." },
          { label: "Audit Telemetry", prompt: "Inspect our codebase and identify missing security audit logs needed to detect unauthorized access or tampering." },
        ],
      },
      {
        id: "dfir-triage",
        domain: "blue",
        label: "DFIR & Logs",
        shortDesc: "Forensic log analysis, timeline reconstruction, IOC extraction, containment.",
        frameworkRef: "ENISA Digital Forensics & IR · NIST IN",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "Log Triage", prompt: "Load dfir-incident-triage and analyze these logs to build an incident timeline, extract defanged IOCs, and identify root cause:\n" },
          { label: "IOC Extract", prompt: "Extract, deduplicate, and defang all IPs, URLs, domains, hashes, and suspicious actors from:\n" },
          { label: "Containment Plan", prompt: "Create a prioritized containment, eradication, and recovery runbook for this incident scenario:\n" },
          { label: "Code Correlation", prompt: "Correlate this suspicious log entry with the exact handler/code path in the workspace:\n" },
        ],
      },
    ],
  },
  {
    id: "purple",
    label: "Purple",
    accent: "#a855f7",
    hue: 272,
    headline: "What are we validating",
    subtitle: "Red -> Blue -> Verify Closed Loop",
    defaultSpecialization: "attack-defend-loop",
    specializations: [
      {
        id: "attack-defend-loop",
        domain: "purple",
        label: "Audit -> Patch -> Verify",
        shortDesc: "Full Purple Team loop: find confirmed weakness, patch, prove via test.",
        frameworkRef: "Purple Team · NIST PR + DD",
        readOnly: false,
        autoVerify: true,
        shortcuts: [
          { label: "Full Purple Loop", prompt: "Run a complete Purple Team cycle on this module: audit for CWE weaknesses, record findings, patch them cleanly, run tests, and mark verified: " },
          { label: "Verify Controls", prompt: "Verify whether our existing security guards (SSRF, path traversal, auth, policy) have test coverage and close any gaps." },
          { label: "Lab Benchmark", prompt: "Audit this authorized lab app, record all findings with CWE/OWASP tags, fix the top issue, and verify with automated tests." },
          { label: "Purple Report", prompt: "Call list_findings and summarize our closed-loop metrics: total findings, patched, verified, and remaining open risk." },
        ],
      },
      {
        id: "detection-validation",
        domain: "purple",
        label: "Detection Coverage",
        shortDesc: "Map telemetry against MITRE ATT&CK and close logging/alerting blind spots.",
        frameworkRef: "Purple Team · ENISA IR & Auditor",
        readOnly: false,
        autoVerify: true,
        shortcuts: [
          { label: "Blind Spot Audit", prompt: "Map security-relevant events in this codebase against MITRE ATT&CK and identify detection blind spots." },
          { label: "Add Audit Logs", prompt: "Add structured, tamper-evident audit logging for authentication, policy denials, and privileged actions." },
          { label: "ATT&CK Matrix", prompt: "Build a Markdown MITRE ATT&CK coverage matrix showing current preventive and detective controls in this project." },
          { label: "Test Alerts", prompt: "Design unit tests that confirm our security audit log records blocked and suspicious actions accurately." },
        ],
      },
      {
        id: "threat-modeling",
        domain: "purple",
        label: "STRIDE Model",
        shortDesc: "Architecture trust boundaries, Mermaid data flows, and STRIDE mitigations.",
        frameworkRef: "ENISA Cybersecurity Architect · NIST DD",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "STRIDE Model", prompt: "Load stride-threat-model and create a complete STRIDE threat model with Mermaid trust-boundary diagram for this project." },
          { label: "Trust Boundaries", prompt: "Identify every trust boundary, privilege transition, and external dependency in this codebase." },
          { label: "Abuse Cases", prompt: "Enumerate the top 5 realistic architectural abuse cases for this system and their concrete engineering mitigations." },
          { label: "Arch Review", prompt: "Review the security architecture of this feature design before implementation: " },
        ],
      },
    ],
  },
  {
    id: "cti",
    label: "CTI",
    accent: "#f59e0b",
    hue: 38,
    headline: "What are we investigating",
    subtitle: "Threat Intelligence & Vulnerability Research",
    defaultSpecialization: "cti-ttp",
    specializations: [
      {
        id: "cti-ttp",
        domain: "cti",
        label: "MITRE ATT&CK",
        shortDesc: "Map adversary behaviors to ATT&CK tactics, techniques, and hunt hypotheses.",
        frameworkRef: "ENISA CTI Specialist · NIST PR",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "ATT&CK Mapping", prompt: "Load cti-attack-analysis and map this incident/advisory to MITRE ATT&CK tactics, techniques, and defensive mitigations:\n" },
          { label: "Threat Brief", prompt: "Produce an executive + technical CTI threat brief with confidence levels and recommended detections for:\n" },
          { label: "Hunt Hypothesis", prompt: "Formulate structured threat-hunting hypotheses and telemetry data sources to check for:\n" },
          { label: "Diamond Model", prompt: "Analyze this threat scenario using the Diamond Model (Adversary, Capability, Infrastructure, Victim):\n" },
        ],
      },
      {
        id: "cve-advisory",
        domain: "cti",
        label: "CVE Reachability",
        shortDesc: "Assess CVE impact, CVSS context, and real code reachability in dependencies.",
        frameworkRef: "ENISA Cybersecurity Researcher · NIST PR",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "CVE Reachability", prompt: "Check whether this CVE/package is present in our dependencies and trace with find_references if the affected function is actually reachable: " },
          { label: "Advisory Triage", prompt: "Triage these dependency vulnerabilities by real reachability, exploitability context, and upgrade difficulty:\n" },
          { label: "CVSS Context", prompt: "Evaluate the environmental CVSS impact and compensating controls in our architecture for: " },
          { label: "Upgrade Plan", prompt: "Check breaking changes and outline a safe dependency remediation plan for: " },
        ],
      },
      {
        id: "malware-static-triage",
        domain: "cti",
        label: "Static Triage",
        shortDesc: "Safe static analysis of suspicious scripts, configs, and defanged IOCs.",
        frameworkRef: "ENISA Forensics & Researcher · NIST IN",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "Static Review", prompt: "Perform a safe, read-only static analysis of this suspicious script/artifact, summarize its behavior, and defang any IOCs:\n" },
          { label: "Deobfuscate", prompt: "Statically decode and explain the defensive indicators in this obfuscated snippet without executing anything:\n" },
          { label: "IOC & YARA", prompt: "Extract defanged IOCs and draft a defensive YARA signature for this artifact:\n" },
          { label: "Persistence Check", prompt: "Identify any persistence, credential-access, or C2 indicators in this configuration/log excerpt:\n" },
        ],
      },
    ],
  },
  {
    id: "grc",
    label: "GRC",
    accent: "#10b981",
    hue: 155,
    headline: "What are we certifying",
    subtitle: "Compliance, Audit & Risk Management",
    defaultSpecialization: "iso-ens-nis2",
    specializations: [
      {
        id: "iso-ens-nis2",
        domain: "grc",
        label: "ISO / ENS / NIS2",
        shortDesc: "Control gap analysis and audit evidence mapped to EU & ISO standards.",
        frameworkRef: "ENISA Auditor & Compliance · NIST OG",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "ISO 27001 Gap", prompt: "Load grc-compliance-audit and perform a technical gap assessment of this repository against ISO/IEC 27001:2022 Annex A controls." },
          { label: "ENS / NIS2 Check", prompt: "Map our implemented technical security controls against Spanish ENS and EU NIS2 technical obligations, highlighting gaps." },
          { label: "Evidence Pack", prompt: "Compile an auditor-ready evidence summary linking security controls to exact files, tests, and audit logs in this workspace." },
          { label: "Policy Draft", prompt: "Draft a clear, actionable internal security policy or Rules of Engagement document for " },
        ],
      },
      {
        id: "owasp-asvs",
        domain: "grc",
        label: "OWASP ASVS",
        shortDesc: "Code-backed verification against OWASP ASVS Level 1/2/3 requirements.",
        frameworkRef: "ENISA Cybersecurity Auditor · NIST OG/PR",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "ASVS Level 2", prompt: "Evaluate this codebase against key OWASP ASVS Level 2 controls (Auth, Access Control, Validation, Logging, API) with a Pass/Fail/Gap table." },
          { label: "V4 Access Check", prompt: "Verify OWASP ASVS V4 (Access Control) requirements against our HTTP/API handlers with exact line citations." },
          { label: "V7 Logging Check", prompt: "Verify OWASP ASVS V7 (Error Handling & Logging) controls across the backend." },
          { label: "TFM Methodology", prompt: "Structure an academic evaluation matrix (metrics, controls, test benchmarks) suitable for a Cybersecurity Master's thesis on this project." },
        ],
      },
      {
        id: "risk-ciso-brief",
        domain: "grc",
        label: "Risk & CISO",
        shortDesc: "Risk registers, business impact prioritization, and executive roadmaps.",
        frameworkRef: "ENISA Risk Manager & CISO · NIST OG",
        readOnly: true,
        autoVerify: false,
        shortcuts: [
          { label: "Risk Register", prompt: "Call list_findings and translate all recorded findings into a prioritized Risk Register (Likelihood, Impact, Residual Risk, Treatment)." },
          { label: "Executive Brief", prompt: "Write a 1-page CISO / Board executive summary of our current security posture, verified fixes, and top 3 priorities." },
          { label: "30-60-90 Plan", prompt: "Create a pragmatic 30-60-90 day security remediation and hardening roadmap based on this workspace." },
          { label: "RoE Charter", prompt: "Generate a formal Rules of Engagement & Authorization charter for our lab security assessment." },
        ],
      },
    ],
  },
];

export function resolveDomainAndSpec(
  domains: CyberDomain[],
  profile: StudioProfile,
  specId: string,
): { domain: CyberDomain; spec: CyberSpecialization } {
  const list = domains.length ? domains : BUILTIN_CYBER_DOMAINS;
  const domain = list.find((d) => d.id === profile) ?? list[0];
  const spec =
    domain.specializations.find((s) => s.id === specId) ??
    domain.specializations.find((s) => s.id === domain.defaultSpecialization) ??
    domain.specializations[0];
  return { domain, spec };
}

export function mergeServerDomains(rawDomains: unknown): CyberDomain[] {
  if (!Array.isArray(rawDomains) || rawDomains.length === 0) {
    return BUILTIN_CYBER_DOMAINS;
  }
  const parsed: CyberDomain[] = [];
  for (const item of rawDomains) {
    if (!item || typeof item !== "object") continue;
    const d = item as Partial<CyberDomain>;
    if (!isStudioProfile(d.id) || !Array.isArray(d.specializations) || d.specializations.length === 0) {
      continue;
    }
    const fallback = BUILTIN_CYBER_DOMAINS.find((b) => b.id === d.id);
    parsed.push({
      id: d.id,
      label: d.label || fallback?.label || d.id,
      accent: d.accent || fallback?.accent || "#ff5b50",
      hue: typeof d.hue === "number" ? d.hue : (fallback?.hue ?? 0),
      headline: d.headline || fallback?.headline || "What are we working on",
      subtitle: d.subtitle || fallback?.subtitle || "",
      defaultSpecialization:
        d.defaultSpecialization || fallback?.defaultSpecialization || d.specializations[0].id,
      specializations: d.specializations.map((sp) => ({
        id: String(sp.id || "general"),
        domain: d.id!,
        label: String(sp.label || sp.id || "Role"),
        shortDesc: String(sp.shortDesc || ""),
        frameworkRef: String(sp.frameworkRef || ""),
        readOnly: Boolean(sp.readOnly),
        autoVerify: Boolean(sp.autoVerify),
        defaultTemp: typeof sp.defaultTemp === "number" ? sp.defaultTemp : undefined,
        defaultSkills: Array.isArray(sp.defaultSkills) ? sp.defaultSkills : undefined,
        shortcuts: Array.isArray(sp.shortcuts) && sp.shortcuts.length > 0
          ? sp.shortcuts.map((sc) => ({ label: String(sc.label || ""), prompt: String(sc.prompt || "") }))
          : fallback?.specializations[0]?.shortcuts || [],
        source: sp.source,
      })),
    });
  }
  return parsed.length ? parsed : BUILTIN_CYBER_DOMAINS;
}
