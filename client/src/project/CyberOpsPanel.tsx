import { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  FileCode,
  Lock,
  Package,
  Play,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
} from "lucide-react";

interface ScanHit {
  ruleId: string;
  category: string;
  title: string;
  severity: string;
  cwe: string;
  owasp: string;
  attackRef?: string;
  file: string;
  line: number;
  snippet: string;
  remediation: string;
}

interface ScanReport {
  workspace: string;
  scope: string;
  filesScanned: number;
  durationMs: number;
  counts: Record<string, number>;
  hits: ScanHit[];
  truncated: boolean;
}

interface LedgerFinding {
  id: string;
  title: string;
  severity: string;
  cwe?: string;
  owasp?: string;
  file?: string;
  lines?: string;
  evidence?: string;
  remediation?: string;
  status: string;
  note?: string;
}

interface SBOMComponent {
  name: string;
  version: string;
  ecosystem: string;
  purl: string;
  manifest: string;
  devOnly?: boolean;
  flags?: string[];
}

interface CVEMatch {
  id: string;
  aliases?: string[];
  package: string;
  version: string;
  ecosystem: string;
  manifest: string;
  advisoryUrl: string;
}

interface CVEReport {
  queriedCount: number;
  vulnPackages: number;
  totalMatches: number;
  matches: CVEMatch[];
  durationMs: number;
}

interface SBOMReport {
  total: number;
  riskyCount: number;
  byEcosystem: Record<string, number>;
  components: SBOMComponent[];
}

interface AuditChainStatus {
  valid: boolean;
  checked: number;
  legacyUnhashed: number;
  brokenAt: number;
  headHash?: string;
  reason?: string;
}

interface AuditEntry {
  seq?: number;
  ts: number;
  tool: string;
  target?: string;
  decision: string;
  reason?: string;
  hash?: string;
}

interface SurfaceRoute {
  method: string;
  path: string;
  framework: string;
  file: string;
  line: number;
  authSignals?: string[];
  sinkSignals?: string[];
  reviewFlag?: string;
}

interface SurfaceReport {
  totalRoutes: number;
  guardedCount: number;
  flaggedCount: number;
  routes: SurfaceRoute[];
}

interface PostureReport {
  url: string;
  statusCode: number;
  score: number;
  grade: string;
  tlsVersion?: string;
  tlsIssuer?: string;
  certDaysLeft?: number;
  checks: { header: string; present: boolean; value?: string; status: string; recommendation?: string }[];
  cookieWarnings?: string[];
  infoLeaks?: string[];
}

interface ComplianceControl {
  id: string;
  title: string;
  iso27001: string;
  ens: string;
  nis2: string;
  owaspAsvs: string;
  status: string;
  evidence: string;
  actionItem?: string;
}

interface ComplianceReport {
  scorePercent: number;
  passCount: number;
  partialCount: number;
  failCount: number;
  controls: ComplianceControl[];
}

interface DFIRReport {
  linesAnalyzed: number;
  firstTimestamp?: string;
  lastTimestamp?: string;
  alerts: { category: string; attackRef: string; severity: string; count: number; sample: string }[];
  topIps: { defanged: string; public: boolean; hits: number; errorHits: number }[];
  cves?: string[];
}

interface PersistedTurn {
  turnId: string;
  goal?: string;
  status: string;
  lastStep: number;
  toolsRun: number;
  failedTools: number;
  filesModified?: string[];
  durationMs: number;
}

interface WorkspaceMemoryFact {
  id: string;
  category: string;
  key: string;
  value: string;
  evidence?: string;
}

interface PreCommitReport {
  safeToCommit: boolean;
  stagedFiles?: string[];
  hits?: ScanHit[];
  durationMs: number;
}

interface DiffRouteAlert {
  file: string;
  line: number;
  snippet: string;
  note: string;
}

interface GitDiffAuditReport {
  verdict: string;
  changedFiles?: string[];
  addedLines: number;
  durationMs: number;
  hits?: ScanHit[];
  dependencyChanges?: string[];
  newRoutes?: DiffRouteAlert[];
  prReviewMarkdown: string;
}

interface PipelineStageStatus {
  name: string;
  status: string;
  durationMs: number;
  summary: string;
}

interface CyberPipelineReport {
  mode: string;
  riskScore: number;
  grade: string;
  totalMs: number;
  autoRecorded: number;
  customRules: number;
  stages: PipelineStageStatus[];
  executiveBrief: string;
}

interface TelemetrySummary {
  totalTurns: number;
  totalSteps: number;
  estInputTokens: number;
  estOutputTokens: number;
  savedCompactionTokens: number;
  prefixCacheHits: number;
  prefixCacheMisses: number;
  prefixCacheHitRatePct: number;
  totalToolsRun: number;
  avgTurnMs: number;
}

interface ImpactAnalysisReport {
  targets: string[];
  totalFilesParsed: number;
  durationMs: number;
  directImporters?: string[];
  recommendedTests?: string[];
  securityHotspots?: string[];
  blastRadiusScore: string;
}

interface GitWorktreeItem {
  path: string;
  head?: string;
  branch?: string;
  isPrimary?: boolean;
  isCrypton?: boolean;
  name?: string;
}

interface AuditHistorySnap {
  id: string;
  timestamp: string;
  commit?: string;
  grade: string;
  riskScore: number;
}

interface AuditHistoryDelta {
  trend: string;
  scoreDelta: number;
  newFindings?: string[];
  fixedFindings?: string[];
  persistentCount: number;
}

interface TriageSummary {
  totalInput: number;
  highConfidence: number;
  mediumConfidence: number;
  lowConfidence: number;
  suppressedCount: number;
  hits: (ScanHit & { confidence: string; confidenceScore: number; triageReason: string; suppressed?: boolean })[];
}

interface TFMEvalSummary {
  totalCases: number;
  tp: number;
  tn: number;
  fp: number;
  fn: number;
  precision: number;
  recall: number;
  f1Score: number;
  latencyP50Ms: number;
  latencyP95Ms: number;
  totalMs: number;
}

interface SupplyChainAlertItem {
  type: string;
  severity: string;
  ecosystem: string;
  package: string;
  manifest: string;
  detail: string;
}

interface SupplyChainReport {
  totalPackages: number;
  alertCount: number;
  durationMs: number;
  alerts: SupplyChainAlertItem[];
  licenseCounts: Record<string, number>;
  lockfileStatus?: string[];
}

interface TurnDiffSummary {
  turnId: string;
  source: string;
  files: { path: string; status: string; added: number; removed: number; patch: string; canUndo: boolean }[];
}

interface OmniSearchHitItem {
  kind: string;
  id: string;
  title: string;
  subtitle?: string;
  file?: string;
  line?: number;
}

interface GitHistorySecretsSummary {
  commitsScanned: number;
  durationMs: number;
  totalHits: number;
  hits: { ruleId: string; file: string; line: number; commit: string; entropy?: number; snippet: string; severity: string }[];
}

interface CyberBenchReport {
  totalCases: number;
  passedCases: number;
  passRatePct: number;
  totalMs: number;
  cases: { id: string; engine: string; passed: boolean; durationMs: number; detail: string }[];
}

interface EngagementPolicy {
  enabled: boolean;
  name: string;
  readOnly: boolean;
  allowNetwork: boolean;
  allowedPaths?: string[];
  deniedPaths?: string[];
  allowedCommandPrefixes?: string[];
  deniedCommandPatterns?: string[];
}

const SEV_BADGE: Record<string, string> = {
  critical: "bg-red-500/20 text-red-300 border-red-500/40",
  high: "bg-orange-500/20 text-orange-300 border-orange-500/40",
  medium: "bg-amber-500/20 text-amber-300 border-amber-500/40",
  low: "bg-sky-500/20 text-sky-300 border-sky-500/40",
  info: "bg-zinc-500/20 text-zinc-300 border-zinc-500/40",
};

function parseFirstLine(lines?: string): number {
  if (!lines) return 1;
  const m = lines.match(/\d+/);
  return m ? Math.max(1, Number(m[0])) : 1;
}

function downloadUrl(url: string, filename: string) {
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
}

export default function CyberOpsPanel({
  root,
  onOpenCode,
  onOpenWeb,
  onPromptChat,
}: {
  root: string;
  onOpenCode: (path: string, line?: number) => void;
  onOpenWeb?: (url: string, title?: string) => void;
  onPromptChat?: (text: string) => void;
}) {
  const [subTab, setSubTab] = useState<"scan" | "findings" | "surface" | "sbom" | "grc" | "memory" | "policy">("scan");
  const [scope, setScope] = useState("all");
  const [scanning, setScanning] = useState(false);
  const [scanReport, setScanReport] = useState<ScanReport | null>(null);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");

  const [findings, setFindings] = useState<LedgerFinding[]>([]);
  const [surface, setSurface] = useState<SurfaceReport | null>(null);
  const [postureUrl, setPostureUrl] = useState("http://127.0.0.1:3005");
  const [postureBusy, setPostureBusy] = useState(false);
  const [posture, setPosture] = useState<PostureReport | null>(null);
  const [compliance, setCompliance] = useState<ComplianceReport | null>(null);
  const [dfirInput, setDfirInput] = useState("");
  const [dfirRep, setDfirRep] = useState<DFIRReport | null>(null);
  const [benchBusy, setBenchBusy] = useState(false);
  const [bench, setBench] = useState<CyberBenchReport | null>(null);
  const [turns, setTurns] = useState<PersistedTurn[]>([]);
  const [memFacts, setMemFacts] = useState<WorkspaceMemoryFact[]>([]);
  const [memCat, setMemCat] = useState("security_decision");
  const [memKey, setMemKey] = useState("");
  const [memVal, setMemVal] = useState("");
  const [preCommit, setPreCommit] = useState<PreCommitReport | null>(null);
  const [diffAudit, setDiffAudit] = useState<GitDiffAuditReport | null>(null);
  const [diffBusy, setDiffBusy] = useState(false);
  const [pipelineBusy, setPipelineBusy] = useState(false);
  const [pipelineRep, setPipelineRep] = useState<CyberPipelineReport | null>(null);
  const [telemetry, setTelemetry] = useState<TelemetrySummary | null>(null);
  const [impactPath, setImpactPath] = useState("");
  const [impactBusy, setImpactBusy] = useState(false);
  const [impactRep, setImpactRep] = useState<ImpactAnalysisReport | null>(null);
  const [worktrees, setWorktrees] = useState<GitWorktreeItem[]>([]);
  const [wtName, setWtName] = useState("");
  const [wtBusy, setWtBusy] = useState(false);
  const [auditHistory, setAuditHistory] = useState<AuditHistorySnap[]>([]);
  const [auditDelta, setAuditDelta] = useState<AuditHistoryDelta | null>(null);
  const [triageRep, setTriageRep] = useState<TriageSummary | null>(null);
  const [verifyingId, setVerifyingId] = useState("");
  const [importText, setImportText] = useState("");
  const [importFormat, setImportFormat] = useState("auto");
  const [importBusy, setImportBusy] = useState(false);
  const [tfmBusy, setTfmBusy] = useState(false);
  const [tfmEval, setTfmEval] = useState<TFMEvalSummary | null>(null);
  const [scBusy, setScBusy] = useState(false);
  const [scReport, setScReport] = useState<SupplyChainReport | null>(null);
  const [ruleStudioOpen, setRuleStudioOpen] = useState(false);
  const [ruleId, setRuleId] = useState("CUST-RULE-01");
  const [rulePattern, setRulePattern] = useState("");
  const [ruleSeverity, setRuleSeverity] = useState("high");
  const [ruleRedact, setRuleRedact] = useState(true);
  const [ruleSample, setRuleSample] = useState("");
  const [ruleMatches, setRuleMatches] = useState<{ line: number; preview: string }[] | null>(null);
  const [activeTurnDiff, setActiveTurnDiff] = useState<TurnDiffSummary | null>(null);
  const [omniQuery, setOmniQuery] = useState("");
  const [omniHits, setOmniHits] = useState<OmniSearchHitItem[] | null>(null);
  const [histBusy, setHistBusy] = useState(false);
  const [histSecrets, setHistSecrets] = useState<GitHistorySecretsSummary | null>(null);
  const [demoLabPath, setDemoLabPath] = useState("");
  const [sbom, setSbom] = useState<SBOMReport | null>(null);
  const [cveBusy, setCveBusy] = useState(false);
  const [cveReport, setCveReport] = useState<CVEReport | null>(null);
  const [sbomFilter, setSbomFilter] = useState("");
  const [sbomRiskyOnly, setSbomRiskyOnly] = useState(false);

  const [chain, setChain] = useState<AuditChainStatus | null>(null);
  const [auditEntries, setAuditEntries] = useState<AuditEntry[]>([]);
  const [policy, setPolicy] = useState<EngagementPolicy>({
    enabled: false,
    name: "Workspace Rules of Engagement",
    readOnly: false,
    allowNetwork: true,
    deniedPaths: [".env*", "**/*.pem", "**/*.key"],
  });
  const [deniedText, setDeniedText] = useState(".env*, **/*.pem, **/*.key");

  const loadFindings = useCallback(async () => {
    try {
      const res = await fetch(`/api/agent/findings?workspace=${encodeURIComponent(root)}`);
      if (!res.ok) return;
      const data = await res.json();
      setFindings(Array.isArray(data.findings) ? data.findings : []);
    } catch {
      /* ignore */
    }
  }, [root]);

  const loadAuditHistory = useCallback(async () => {
    try {
      const res = await fetch(`/api/agent/history?workspace=${encodeURIComponent(root)}`);
      if (!res.ok) return;
      const d = await res.json();
      setAuditHistory(Array.isArray(d.history) ? d.history : []);
      if (d.delta) setAuditDelta(d.delta as AuditHistoryDelta);
    } catch {
      /* ignore */
    }
  }, [root]);

  const runContextualTriage = async () => {
    setError("");
    try {
      const res = await fetch("/api/agent/triage", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, scope, hits: scanReport?.hits }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Triage failed");
      setTriageRep(d as TriageSummary);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Triage failed");
    }
  };

  const verifyFindingById = async (id: string) => {
    setVerifyingId(id);
    setError("");
    setNotice("");
    try {
      const res = await fetch("/api/agent/findings/verify", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, id, runTests: false }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Verification failed");
      if (d.verified) {
        setNotice(`Finding ${id} verified clear and closed.`);
      } else {
        setError(d.detail || `Finding ${id} is still present.`);
      }
      void loadFindings();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Verification failed");
    } finally {
      setVerifyingId("");
    }
  };

  const importExternalReport = async () => {
    if (!importText.trim()) return;
    setImportBusy(true);
    setError("");
    setNotice("");
    try {
      const res = await fetch("/api/agent/import-report", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, format: importFormat, content: importText }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Report import failed");
      setImportText("");
      setNotice(`Imported ${d.imported ?? 0} finding(s) (${d.format || importFormat}; ${d.skippedDuplicates ?? 0} dupes skipped).`);
      void loadFindings();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Report import failed");
    } finally {
      setImportBusy(false);
    }
  };

  const loadSBOM = useCallback(async () => {
    setError("");
    try {
      const res = await fetch(`/api/agent/sbom?workspace=${encodeURIComponent(root)}`);
      if (!res.ok) throw new Error("SBOM scan failed");
      const data = (await res.json()) as SBOMReport;
      setSbom(data);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load SBOM");
    }
  }, [root]);

  const loadPolicyAndAudit = useCallback(async () => {
    try {
      const [polRes, verRes, audRes] = await Promise.all([
        fetch(`/api/agent/policy?workspace=${encodeURIComponent(root)}`),
        fetch("/api/agent/audit/verify"),
        fetch(`/api/agent/audit?workspace=${encodeURIComponent(root)}&limit=30`),
      ]);
      if (polRes.ok) {
        const d = await polRes.json();
        if (d.policy) {
          setPolicy(d.policy);
          setDeniedText((d.policy.deniedPaths || []).join(", "));
        }
      }
      if (verRes.ok) setChain(await verRes.json());
      if (audRes.ok) {
        const d = await audRes.json();
        setAuditEntries(Array.isArray(d.entries) ? d.entries : []);
      }
    } catch {
      /* ignore */
    }
  }, [root]);

  const loadSurface = useCallback(async () => {
    setError("");
    try {
      const res = await fetch(`/api/agent/surface?workspace=${encodeURIComponent(root)}`);
      if (!res.ok) throw new Error("Surface mapping failed");
      setSurface((await res.json()) as SurfaceReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not map surface");
    }
  }, [root]);

  const loadCompliance = useCallback(async () => {
    setError("");
    try {
      const res = await fetch(`/api/agent/compliance?workspace=${encodeURIComponent(root)}`);
      if (!res.ok) throw new Error("Compliance assessment failed");
      setCompliance((await res.json()) as ComplianceReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not run compliance check");
    }
  }, [root]);

  const runPostureCheck = async () => {
    if (!postureUrl.trim()) return;
    setPostureBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/posture", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: postureUrl.trim() }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "Posture check failed");
      setPosture(data as PostureReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Posture check failed");
    } finally {
      setPostureBusy(false);
    }
  };

  const runSelfBenchmark = async () => {
    setBenchBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/benchmark");
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "Benchmark failed");
      setBench(data as CyberBenchReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Benchmark failed");
    } finally {
      setBenchBusy(false);
    }
  };

  const runTFMEvaluation = async () => {
    setTfmBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/eval/tfm?format=json");
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "TFM eval failed");
      setTfmEval(d as TFMEvalSummary);
    } catch (e) {
      setError(e instanceof Error ? e.message : "TFM eval failed");
    } finally {
      setTfmBusy(false);
    }
  };

  const runSupplyChainAudit = async () => {
    setScBusy(true);
    setError("");
    try {
      const res = await fetch(`/api/agent/supply-chain?workspace=${encodeURIComponent(root)}`);
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Supply-chain audit failed");
      setScReport(d as SupplyChainReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Supply-chain audit failed");
    } finally {
      setScBusy(false);
    }
  };

  const testCustomRuleLive = async () => {
    setError("");
    try {
      const res = await fetch("/api/agent/rules/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ pattern: rulePattern, sample: ruleSample, redact: ruleRedact }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Invalid regex");
      setRuleMatches(Array.isArray(d.matches) ? d.matches : []);
    } catch (e) {
      setRuleMatches(null);
      setError(e instanceof Error ? e.message : "Regex test failed");
    }
  };

  const saveCustomRuleStudio = async () => {
    setError("");
    setNotice("");
    try {
      const res = await fetch("/api/agent/rules/custom", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          workspace: root,
          rule: {
            id: ruleId.trim(),
            title: ruleId.trim(),
            category: "custom",
            severity: ruleSeverity,
            pattern: rulePattern,
            redact: ruleRedact,
          },
        }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Save rule failed");
      setNotice(`Saved custom rule ${d.rule?.id || ruleId} to .crypton/rules/custom-ui.json`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Save rule failed");
    }
  };

  const inspectTurnDiff = async (turnId: string) => {
    setError("");
    try {
      const res = await fetch(`/api/agent/turn-diff?turnId=${encodeURIComponent(turnId)}&workspace=${encodeURIComponent(root)}`);
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Could not load turn diff");
      setActiveTurnDiff(d as TurnDiffSummary);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Turn diff failed");
    }
  };

  const undoSingleTurnFile = async (turnId: string, path: string) => {
    setError("");
    try {
      const res = await fetch("/api/agent/undo-file", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ turnId, workspace: root, path }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Selective undo failed");
      setNotice(`Restored ${path} from turn ${turnId}.`);
      void inspectTurnDiff(turnId);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Selective undo failed");
    }
  };

  const undoFullTurn = async (turnId: string) => {
    setError("");
    try {
      const res = await fetch("/api/agent/undo-turn", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ turnId, workspace: root }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Turn rollback failed");
      setNotice(`Rolled back turn ${turnId} (${(d.restored || []).length} file(s)).`);
      setActiveTurnDiff(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Turn rollback failed");
    }
  };

  const runOmniSearch = async () => {
    if (!omniQuery.trim()) {
      setOmniHits(null);
      return;
    }
    setError("");
    try {
      const res = await fetch(`/api/agent/omni-search?workspace=${encodeURIComponent(root)}&q=${encodeURIComponent(omniQuery.trim())}&limit=15`);
      if (!res.ok) return;
      const d = await res.json();
      setOmniHits(Array.isArray(d.hits) ? d.hits : []);
    } catch {
      /* ignore */
    }
  };

  const runGitHistorySecrets = async () => {
    setHistBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/git/history-secrets", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, commits: 20 }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Git history scan failed");
      setHistSecrets(d as GitHistorySecretsSummary);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Git history scan failed");
    } finally {
      setHistBusy(false);
    }
  };

  const createOfflineTFMDemoLab = async () => {
    setError("");
    setNotice("");
    try {
      const res = await fetch("/api/agent/demo/create", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({}),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Demo lab creation failed");
      setDemoLabPath(String(d.path || ""));
      setNotice(`Offline TFM Demo Lab created at ${d.path} (${(d.files || []).length} files).`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Demo lab creation failed");
    }
  };

  const runDfirTriage = async () => {
    if (!dfirInput.trim()) return;
    setError("");
    try {
      const res = await fetch("/api/agent/dfir/triage", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, text: dfirInput }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "DFIR triage failed");
      setDfirRep(data as DFIRReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "DFIR triage failed");
    }
  };

  const runCVEScan = async () => {
    setCveBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/cve", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "OSV.dev CVE lookup failed");
      setCveReport(data as CVEReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "CVE scan failed");
    } finally {
      setCveBusy(false);
    }
  };

  const loadMemoryAndRuns = useCallback(async () => {
    try {
      const [mRes, jRes, tRes, wRes] = await Promise.all([
        fetch(`/api/agent/memory?workspace=${encodeURIComponent(root)}`),
        fetch(`/api/agent/journal?workspace=${encodeURIComponent(root)}`),
        fetch("/api/agent/telemetry/summary"),
        fetch(`/api/agent/worktrees?workspace=${encodeURIComponent(root)}`),
      ]);
      if (mRes.ok) {
        const d = await mRes.json();
        setMemFacts(Array.isArray(d.facts) ? d.facts : []);
      }
      if (jRes.ok) {
        const d = await jRes.json();
        setTurns(Array.isArray(d.turns) ? d.turns : []);
      }
      if (tRes.ok) {
        setTelemetry((await tRes.json()) as TelemetrySummary);
      }
      if (wRes.ok) {
        const d = await wRes.json();
        setWorktrees(Array.isArray(d.worktrees) ? d.worktrees : []);
      }
    } catch {
      /* ignore */
    }
  }, [root]);

  const runImpactCheck = async () => {
    if (!impactPath.trim()) return;
    setImpactBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/impact", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, path: impactPath.trim(), maxDepth: 3 }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Impact analysis failed");
      setImpactRep(d as ImpactAnalysisReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Impact analysis failed");
    } finally {
      setImpactBusy(false);
    }
  };

  const createWorktreeSandbox = async () => {
    if (!wtName.trim()) return;
    setWtBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/worktrees", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, name: wtName.trim() }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Could not create worktree");
      setWtName("");
      setNotice(`Created isolated Git worktree sandbox (${d.worktree?.branch || wtName}).`);
      void loadMemoryAndRuns();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not create worktree");
    } finally {
      setWtBusy(false);
    }
  };

  const removeWorktreeSandbox = async (name: string) => {
    setError("");
    try {
      const res = await fetch(
        `/api/agent/worktrees?workspace=${encodeURIComponent(root)}&name=${encodeURIComponent(name)}&force=1`,
        { method: "DELETE" },
      );
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Could not remove worktree");
      setNotice(`Removed isolated worktree "${name}".`);
      void loadMemoryAndRuns();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove worktree");
    }
  };

  const saveMemFact = async () => {
    if (!memKey.trim() || !memVal.trim()) return;
    setError("");
    try {
      const res = await fetch("/api/agent/memory", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, category: memCat, key: memKey.trim(), value: memVal.trim() }),
      });
      if (!res.ok) throw new Error("Could not save fact");
      setMemKey("");
      setMemVal("");
      setNotice("Saved persistent workspace memory fact.");
      void loadMemoryAndRuns();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Save failed");
    }
  };

  const deleteMemFact = async (id: string) => {
    try {
      await fetch(`/api/agent/memory?workspace=${encodeURIComponent(root)}&id=${encodeURIComponent(id)}`, {
        method: "DELETE",
      });
      setMemFacts((prev) => prev.filter((f) => f.id !== id));
    } catch {
      /* ignore */
    }
  };

  const resumeTurnInChat = async (turnId: string) => {
    if (!onPromptChat) return;
    try {
      const res = await fetch(`/api/agent/replay?turnId=${encodeURIComponent(turnId)}`);
      if (!res.ok) return;
      const d = await res.json();
      if (d.resumePrompt) {
        onPromptChat(String(d.resumePrompt));
        setNotice(`Loaded crash-recovery prompt for ${turnId}`);
      }
    } catch {
      /* ignore */
    }
  };

  const runPreCommitCheck = async () => {
    setError("");
    try {
      const res = await fetch("/api/agent/git/precommit-check", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Pre-commit check failed");
      setPreCommit(d as PreCommitReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Pre-commit check failed");
    }
  };

  const runDiffAudit = async () => {
    setDiffBusy(true);
    setError("");
    try {
      const res = await fetch("/api/agent/git/diff-audit", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Git diff audit failed");
      setDiffAudit(d as GitDiffAuditReport);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Git diff audit failed");
    } finally {
      setDiffBusy(false);
    }
  };

  const runParallelPipeline = async () => {
    setPipelineBusy(true);
    setError("");
    setNotice("");
    try {
      const res = await fetch("/api/agent/pipeline", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, mode: "full_audit", autoRecord: true }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || "Parallel pipeline failed");
      const rep = d as CyberPipelineReport;
      setPipelineRep(rep);
      if (rep.autoRecorded > 0) {
        void loadFindings();
      }
      void loadAuditHistory();
      setNotice(`Parallel pipeline completed in ${rep.totalMs}ms · Grade ${rep.grade} (${rep.riskScore}/100)`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Parallel pipeline failed");
    } finally {
      setPipelineBusy(false);
    }
  };

  useEffect(() => {
    if (subTab === "scan") void loadAuditHistory();
    if (subTab === "findings") void loadFindings();
    if (subTab === "surface" && !surface) void loadSurface();
    if (subTab === "sbom" && !sbom) void loadSBOM();
    if (subTab === "grc" && !compliance) void loadCompliance();
    if (subTab === "memory") void loadMemoryAndRuns();
    if (subTab === "policy") void loadPolicyAndAudit();
  }, [subTab, loadAuditHistory, loadFindings, loadSurface, loadSBOM, loadCompliance, loadMemoryAndRuns, loadPolicyAndAudit, surface, sbom, compliance]);

  const runScan = async (autoRecord: boolean) => {
    setScanning(true);
    setError("");
    setNotice("");
    try {
      const res = await fetch("/api/agent/scan", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, scope, autoRecord }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "Scan failed");
      setScanReport(data.report);
      if (autoRecord) {
        setNotice(`Recorded ${data.autoRecorded ?? 0} new finding(s) into ledger.`);
        void loadFindings();
      }
      void loadAuditHistory();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Scan failed");
    } finally {
      setScanning(false);
    }
  };

  const updateFindingStatus = async (id: string, status: string) => {
    try {
      const res = await fetch("/api/agent/findings", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ id, status }),
      });
      if (res.ok) {
        setFindings((prev) => prev.map((f) => (f.id === id ? { ...f, status } : f)));
      }
    } catch {
      /* ignore */
    }
  };

  const savePolicy = async () => {
    setError("");
    setNotice("");
    const deniedPaths = deniedText
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    const nextPolicy: EngagementPolicy = { ...policy, deniedPaths };
    try {
      const res = await fetch("/api/agent/policy", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: root, policy: nextPolicy }),
      });
      if (!res.ok) throw new Error("Failed to save policy");
      setPolicy(nextPolicy);
      setNotice("Rules of Engagement saved to .crypton/policy.json");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save policy");
    }
  };

  const filteredComponents = (sbom?.components || []).filter((c) => {
    if (sbomRiskyOnly && (!c.flags || c.flags.length === 0)) return false;
    const q = sbomFilter.trim().toLowerCase();
    if (!q) return true;
    return (
      c.name.toLowerCase().includes(q) ||
      c.ecosystem.toLowerCase().includes(q) ||
      c.manifest.toLowerCase().includes(q)
    );
  });

  return (
    <div className="work-stack">
      {/* Omni-Search bar (files, symbols, findings, memory, turns, rules, skills) */}
      <div className="work-row">
        <input
          value={omniQuery}
          onChange={(e) => {
            setOmniQuery(e.target.value);
            if (!e.target.value.trim()) setOmniHits(null);
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") void runOmniSearch();
          }}
          placeholder="Omni-Search workspace (symbols, findings, memory, rules, skills)…"
        />
        <button type="button" onClick={() => void runOmniSearch()}>Search</button>
      </div>
      {omniHits && (
        <div className="rounded-xl border border-white/[0.08] bg-black/40 p-2 text-[11px]">
          <div className="mb-1 flex items-center justify-between text-[10px] text-zinc-400">
            <span>{omniHits.length} unified match(es)</span>
            <button type="button" onClick={() => setOmniHits(null)} style={{ border: 0, padding: 0, background: "transparent" }} className="text-zinc-400 hover:text-white">Clear</button>
          </div>
          {omniHits.length === 0 ? (
            <div className="text-zinc-500">No matches across workspace sources.</div>
          ) : (
            <div className="flex max-h-32 flex-col gap-1 overflow-y-auto">
              {omniHits.map((oh, i) => (
                <div key={`${oh.kind}:${oh.id}:${i}`} className="flex items-center justify-between gap-2 rounded bg-white/[0.03] px-2 py-1">
                  <span className="truncate text-zinc-200">
                    <strong className="mr-1 font-mono text-[9.5px] text-sky-300">[{oh.kind.toUpperCase()}]</strong>
                    {oh.title}
                  </span>
                  {oh.file && (
                    <button
                      type="button"
                      onClick={() => onOpenCode(oh.file!, oh.line || 1)}
                      className="shrink-0 font-mono text-[10px] text-sky-300 hover:underline"
                      style={{ border: 0, padding: 0, background: "transparent" }}
                    >
                      {oh.file}:{oh.line || 1}
                    </button>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Sub-tab bar */}
      <div className="flex flex-wrap gap-1 rounded-lg border border-white/[0.08] bg-white/[0.02] p-1">
        {(
          [
            ["scan", "SAST"],
            ["findings", `Findings${findings.length ? ` (${findings.length})` : ""}`],
            ["surface", "Surface"],
            ["sbom", "SBOM"],
            ["grc", "GRC & DFIR"],
            ["memory", "Runs & Mem"],
            ["policy", "RoE & Audit"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => {
              setSubTab(id);
              setNotice("");
              setError("");
            }}
            className={`flex-1 rounded-md px-2 py-1 text-[11px] font-medium transition-colors ${
              subTab === id
                ? "bg-white/[0.11] text-white"
                : "text-zinc-400 hover:bg-white/[0.05] hover:text-zinc-200"
            }`}
            style={{ border: 0 }}
          >
            {label}
          </button>
        ))}
      </div>

      {error && (
        <div role="alert" className="rounded-lg border border-red-500/30 bg-red-500/10 px-2.5 py-1.5 text-[11.5px] text-red-300">
          {error}
        </div>
      )}
      {notice && (
        <div role="status" className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1.5 text-[11.5px] text-emerald-300">
          {notice}
        </div>
      )}

      {/* --- SAST & SECRETS SCAN --- */}
      {subTab === "scan" && (
        <div className="work-stack">
          <div className="work-row">
            <select value={scope} onChange={(e) => setScope(e.target.value)} aria-label="Scan scope">
              <option value="all">All rules (Secrets, Injection, Crypto, Net, Infra, Custom)</option>
              <option value="secrets">Secrets &amp; Credentials</option>
              <option value="injection">Injection &amp; XSS</option>
              <option value="crypto">Crypto &amp; TLS</option>
              <option value="network">Network &amp; CORS</option>
              <option value="infra">Docker &amp; CI/CD</option>
              <option value="custom">Custom Rules (.crypton/rules)</option>
            </select>
            <button type="button" className="primary inline-flex items-center gap-1" disabled={scanning} onClick={() => void runScan(false)}>
              <Play size={12} />
              {scanning ? "Scanning…" : "Scan"}
            </button>
          </div>

          <div className="flex flex-wrap gap-1.5">
            <button
              type="button"
              className="primary inline-flex items-center gap-1 text-[11px]"
              disabled={pipelineBusy}
              onClick={() => void runParallelPipeline()}
              title="Run SAST, Custom Rules, SBOM, Attack Surface, GRC Compliance, SHA-256 Chain and Git Diff Guard concurrently"
            >
              <Sparkles size={11} />
              {pipelineBusy ? "Running Pipeline…" : "Full Parallel Audit"}
            </button>
            <button type="button" disabled={scanning} onClick={() => void runScan(true)} className="text-[11px]">
              Scan &amp; Record Findings
            </button>
            <button type="button" onClick={() => void runContextualTriage()} className="text-[11px]">
              Triage FPs
            </button>
            <button type="button" onClick={() => setRuleStudioOpen((v) => !v)} className="text-[11px]">
              {ruleStudioOpen ? "Hide Rule Studio" : "Rule Studio"}
            </button>
            <button
              type="button"
              onClick={() =>
                downloadUrl(
                  `/api/agent/report?format=sarif&workspace=${encodeURIComponent(root)}`,
                  "crypton-report.sarif.json",
                )
              }
              className="inline-flex items-center gap-1 text-[11px]"
            >
              <Download size={11} />
              SARIF 2.1.0
            </button>
            <button
              type="button"
              onClick={() =>
                downloadUrl(
                  `/api/agent/evidence?workspace=${encodeURIComponent(root)}`,
                  "crypton-evidence-bundle.json",
                )
              }
              className="inline-flex items-center gap-1 text-[11px]"
            >
              <ShieldCheck size={11} />
              Evidence Bundle
            </button>
            <button
              type="button"
              onClick={() => {
                const url = `${window.location.origin}/api/agent/report?format=html&workspace=${encodeURIComponent(root)}`;
                if (onOpenWeb) onOpenWeb(url, "Security Report");
                else downloadUrl(url + "&download=1", "crypton-security-report.html");
              }}
              className="inline-flex items-center gap-1 text-[11px]"
            >
              <Sparkles size={11} />
              HTML Report
            </button>
            <button
              type="button"
              onClick={() =>
                downloadUrl(
                  `/api/agent/ci/workflow?download=1&workspace=${encodeURIComponent(root)}`,
                  "crypton-security-gate.yml",
                )
              }
              className="inline-flex items-center gap-1 text-[11px]"
              title="Generate hardened GitHub Actions security gate tailored to this repo stack"
            >
              <Download size={11} />
              CI Gate YAML
            </button>
          </div>

          {ruleStudioOpen && (
            <div className="rounded-xl border border-white/[0.09] bg-white/[0.02] p-2.5 text-[11px]">
              <div className="mb-1.5 font-semibold text-white">Custom SAST Rule Studio (.crypton/rules/custom-ui.json)</div>
              <div className="work-row">
                <input value={ruleId} onChange={(e) => setRuleId(e.target.value)} placeholder="Rule ID" />
                <select value={ruleSeverity} onChange={(e) => setRuleSeverity(e.target.value)} style={{ width: "auto" }}>
                  <option value="critical">critical</option>
                  <option value="high">high</option>
                  <option value="medium">medium</option>
                  <option value="low">low</option>
                </select>
              </div>
              <input
                className="mt-1.5 w-full"
                value={rulePattern}
                onChange={(e) => setRulePattern(e.target.value)}
                placeholder="Regex pattern (e.g. CORP_KEY_[A-Z0-9]{12})"
              />
              <textarea
                className="mt-1.5"
                rows={2}
                value={ruleSample}
                onChange={(e) => setRuleSample(e.target.value)}
                placeholder="Paste sample code line to live-test regex + redaction preview…"
              />
              <div className="mt-1.5 flex flex-wrap items-center justify-between gap-2">
                <label className="inline-flex items-center gap-1.5 text-[10.5px] text-zinc-300" style={{ padding: 0 }}>
                  <input type="checkbox" checked={ruleRedact} onChange={(e) => setRuleRedact(e.target.checked)} />
                  Redact match
                </label>
                <div className="flex gap-1.5">
                  <button type="button" onClick={() => void testCustomRuleLive()}>Test Regex</button>
                  <button type="button" className="primary" onClick={() => void saveCustomRuleStudio()}>Save Rule</button>
                </div>
              </div>
              {ruleMatches && (
                <div className="mt-1.5 rounded bg-black/40 p-1.5 font-mono text-[10px]">
                  <div className="text-emerald-300">{ruleMatches.length} match(es)</div>
                  {ruleMatches.slice(0, 5).map((m, i) => (
                    <div key={i} className="truncate text-zinc-300">L{m.line}: {m.preview}</div>
                  ))}
                </div>
              )}
            </div>
          )}

          {auditHistory.length > 0 && (
            <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5 text-[11px]">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-white">Audit Drift Evolution ({auditHistory.length} runs)</span>
                {auditDelta && (
                  <div className="flex items-center gap-1 font-mono text-[9.5px]">
                    <span className="rounded bg-amber-500/20 px-1.5 py-0.5 text-amber-300">NEW {auditDelta.newFindings?.length ?? 0}</span>
                    <span className="rounded bg-emerald-500/20 px-1.5 py-0.5 text-emerald-300">FIXED {auditDelta.fixedFindings?.length ?? 0}</span>
                    <span className="rounded bg-white/[0.08] px-1.5 py-0.5 text-zinc-300">PERSISTENT {auditDelta.persistentCount}</span>
                  </div>
                )}
              </div>
              <div className="mt-2 flex h-10 items-end gap-1">
                {auditHistory.slice(-12).map((snap) => (
                  <div
                    key={snap.id}
                    className="flex flex-1 flex-col items-center gap-0.5"
                    title={`${snap.id} · ${snap.grade} (${snap.riskScore}/100)${snap.commit ? ` · ${snap.commit}` : ""}`}
                  >
                    <div
                      className="w-full rounded-t"
                      style={{
                        height: `${Math.max(4, Math.round((snap.riskScore / 100) * 28))}px`,
                        background: snap.riskScore >= 80 ? "#10b981" : snap.riskScore >= 60 ? "#f59e0b" : "#ef4444",
                      }}
                    />
                    <span className="font-mono text-[8.5px] text-zinc-500">{snap.grade}</span>
                  </div>
                ))}
              </div>
            </div>
          )}

          {triageRep && (
            <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5 text-[11px]">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-white">Contextual Triage (FP Reduction)</span>
                <span className="font-mono text-[10px] text-zinc-300">
                  High {triageRep.highConfidence} · Med {triageRep.mediumConfidence} · Low {triageRep.lowConfidence} · Sup {triageRep.suppressedCount}
                </span>
              </div>
              <div className="mt-1.5 flex max-h-36 flex-col gap-1 overflow-y-auto">
                {triageRep.hits.slice(0, 12).map((h, i) => (
                  <div key={`${h.file}:${h.line}:${i}`} className="rounded bg-black/35 px-2 py-1 text-[10.5px]">
                    <span className="mr-1.5 font-mono text-sky-300">
                      [{h.suppressed ? "SUPPRESSED" : `${h.confidence.toUpperCase()} ${h.confidenceScore}%`}]
                    </span>
                    <strong className="text-zinc-100">{h.ruleId}</strong>{" "}
                    <span className="text-zinc-400">@ {h.file}:{h.line} — {h.triageReason}</span>
                  </div>
                ))}
              </div>
            </div>
          )}

          {pipelineRep && (
            <div className="rounded-xl border border-white/[0.1] bg-white/[0.03] p-2.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <span className="font-semibold text-white">Parallel Audit Pipeline</span>
                  <span className="ml-2 font-mono text-[10.5px] text-zinc-400">
                    {pipelineRep.totalMs}ms · {pipelineRep.customRules} custom rule(s)
                  </span>
                </div>
                <span className="rounded bg-white/[0.1] px-2 py-0.5 font-mono text-xs font-bold text-white">
                  {pipelineRep.grade} ({pipelineRep.riskScore}/100)
                </span>
              </div>
              <div className="mt-2 flex flex-col gap-1">
                {pipelineRep.stages.map((st, idx) => (
                  <div key={`${st.name}-${idx}`} className="flex items-center justify-between gap-2 rounded bg-black/35 px-2 py-1 text-[10.5px]">
                    <span className="truncate text-zinc-200">
                      <strong className={st.status === "ok" ? "text-emerald-400" : st.status === "warn" ? "text-amber-300" : st.status === "skipped" ? "text-zinc-400" : "text-red-400"}>
                        [{st.status.toUpperCase()}]
                      </strong>{" "}
                      {st.name}: <span className="text-zinc-400">{st.summary}</span>
                    </span>
                    <span className="shrink-0 font-mono text-zinc-500">{st.durationMs}ms</span>
                  </div>
                ))}
              </div>
              {onPromptChat && (
                <button
                  type="button"
                  onClick={() =>
                    onPromptChat(
                      `Analyze this parallel security audit pipeline output (Grade ${pipelineRep.grade}, ${pipelineRep.riskScore}/100) and prioritize the top concrete fixes:\n\n${pipelineRep.executiveBrief}`,
                    )
                  }
                  className="mt-2 inline-flex items-center gap-1 text-[11px] text-sky-300 hover:underline"
                  style={{ border: 0, padding: 0, background: "transparent" }}
                >
                  <Sparkles size={11} />
                  Send Audit Brief to AI
                </button>
              )}
            </div>
          )}

          {scanReport ? (
            <>
              <div className="grid grid-cols-4 gap-1.5 text-center font-mono text-[11px]">
                {(["critical", "high", "medium", "low"] as const).map((sev) => (
                  <div key={sev} className={`rounded-lg border px-2 py-1.5 ${SEV_BADGE[sev]}`}>
                    <div className="text-[14px] font-semibold">{scanReport.counts?.[sev] ?? 0}</div>
                    <div className="text-[9.5px] uppercase opacity-80">{sev}</div>
                  </div>
                ))}
              </div>
              <div className="work-caption">
                Scanned {scanReport.filesScanned} files in {scanReport.durationMs}ms · {scanReport.hits.length} hit(s)
              </div>
              {scanReport.hits.length === 0 ? (
                <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/5 p-3 text-xs text-emerald-300">
                  No static rule hits detected for scope "{scanReport.scope}".
                </div>
              ) : (
                <div className="flex flex-col gap-2">
                  {scanReport.hits.map((h, i) => (
                    <div key={`${h.file}:${h.line}:${h.ruleId}:${i}`} className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5 text-xs">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <span className={`mr-1.5 inline-block rounded border px-1.5 py-0.5 font-mono text-[9.5px] uppercase ${SEV_BADGE[h.severity] || SEV_BADGE.medium}`}>
                            {h.severity}
                          </span>
                          <span className="font-medium text-white">{h.title}</span>
                        </div>
                        <span className="shrink-0 font-mono text-[10px] text-zinc-400">{h.cwe}</span>
                      </div>
                      <div className="mt-1.5 flex flex-wrap items-center justify-between gap-1.5">
                        <button
                          type="button"
                          onClick={() => onOpenCode(h.file, h.line)}
                          className="inline-flex items-center gap-1 font-mono text-[11px] text-sky-300 hover:text-sky-200 hover:underline"
                          style={{ border: 0, padding: 0, background: "transparent" }}
                          title="Jump to exact line in Code editor"
                        >
                          <FileCode size={12} />
                          {h.file}:{h.line}
                        </button>
                        {onPromptChat && (
                          <button
                            type="button"
                            onClick={() =>
                              onPromptChat(
                                `Verify and fix this static finding (${h.ruleId} / ${h.cwe} / ${h.owasp}) at ${h.file}:${h.line}: ${h.title}. Open the code, confirm if it is a true positive, apply a minimal safe patch if needed, and verify with tests.`,
                              )
                            }
                            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] text-zinc-300 hover:bg-white/[0.08] hover:text-white"
                            style={{ border: "1px solid rgba(255,255,255,0.1)", background: "transparent" }}
                          >
                            <Sparkles size={10} />
                            Ask AI
                          </button>
                        )}
                      </div>
                      <pre className="mt-1.5 overflow-x-auto rounded bg-black/50 px-2 py-1 font-mono text-[10.5px] text-zinc-300">
                        {h.snippet}
                      </pre>
                    </div>
                  ))}
                </div>
              )}
            </>
          ) : (
            <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 text-xs text-zinc-400">
              Click <strong>Scan</strong> to run Crypton's pure-Go SAST, secret detector (auto-redacted), TLS/crypto checker, and Dockerfile/CI supply-chain analyzer across this repository.
            </div>
          )}
        </div>
      )}

      {/* --- FINDINGS LEDGER --- */}
      {subTab === "findings" && (
        <div className="work-stack">
          <div className="flex flex-wrap items-center justify-between gap-1.5">
            <button type="button" onClick={() => void loadFindings()} className="inline-flex items-center gap-1 text-[11px]">
              <RefreshCw size={11} />
              Refresh
            </button>
            <div className="flex flex-wrap gap-1">
              <button
                type="button"
                onClick={() => {
                  const url = `${window.location.origin}/api/agent/report?format=html&workspace=${encodeURIComponent(root)}`;
                  if (onOpenWeb) onOpenWeb(url, "Security Report");
                  else downloadUrl(url + "&download=1", "crypton-security-report.html");
                }}
                className="text-[11px]"
              >
                HTML
              </button>
              <button
                type="button"
                onClick={() =>
                  downloadUrl(
                    `/api/agent/report?format=markdown&workspace=${encodeURIComponent(root)}`,
                    "crypton-security-report.md",
                  )
                }
                className="text-[11px]"
              >
                .md
              </button>
              <button
                type="button"
                onClick={() =>
                  downloadUrl(
                    `/api/agent/report?format=sarif&workspace=${encodeURIComponent(root)}`,
                    "crypton-report.sarif.json",
                  )
                }
                className="text-[11px]"
              >
                SARIF
              </button>
              <button
                type="button"
                onClick={() =>
                  downloadUrl(
                    `/api/agent/evidence?workspace=${encodeURIComponent(root)}`,
                    "crypton-evidence-bundle.json",
                  )
                }
                className="text-[11px]"
              >
                Evidence
              </button>
            </div>
          </div>

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="text-[11px] font-semibold text-white">Import External Report (SARIF / Trivy / npm / govulncheck / Nuclei / ZAP)</span>
              <select value={importFormat} onChange={(e) => setImportFormat(e.target.value)} style={{ width: "auto", padding: "2px 6px", fontSize: "10.5px" }}>
                <option value="auto">Auto-detect</option>
                <option value="sarif">SARIF 2.1.0</option>
                <option value="trivy">Trivy JSON</option>
                <option value="npm_audit">npm audit</option>
                <option value="govulncheck">govulncheck</option>
                <option value="nuclei">Nuclei JSONL</option>
                <option value="zap">ZAP JSON</option>
              </select>
            </div>
            <textarea
              rows={2}
              value={importText}
              onChange={(e) => setImportText(e.target.value)}
              placeholder="Paste SARIF, Trivy, npm audit, govulncheck, Nuclei JSONL, or ZAP JSON…"
            />
            <div className="mt-1.5 flex items-center justify-between gap-2">
              <input
                type="file"
                accept=".json,.sarif,.jsonl"
                className="text-[10.5px] text-zinc-400"
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  if (!file) return;
                  void file.text().then((txt) => setImportText(txt));
                }}
              />
              <button type="button" className="primary text-[11px]" disabled={importBusy || !importText.trim()} onClick={() => void importExternalReport()}>
                {importBusy ? "Importing…" : "Import & Deduplicate"}
              </button>
            </div>
          </div>

          {findings.length === 0 ? (
            <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 text-xs text-zinc-400">
              No findings recorded yet. Run a Red Team audit or click <strong>Scan &amp; Record Findings</strong>.
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {findings.map((f) => (
                <div key={f.id} className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5 text-xs">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <span className={`mr-1.5 inline-block rounded border px-1.5 py-0.5 font-mono text-[9.5px] uppercase ${SEV_BADGE[f.severity] || SEV_BADGE.medium}`}>
                        {f.severity}
                      </span>
                      <span className="font-mono text-[10.5px] text-zinc-400">{f.id}</span>
                      <div className="mt-0.5 font-medium text-white">{f.title}</div>
                    </div>
                    <select
                      aria-label={`Status for ${f.id}`}
                      value={f.status}
                      onChange={(e) => void updateFindingStatus(f.id, e.target.value)}
                      style={{ width: "auto", padding: "3px 6px", fontSize: "11px" }}
                    >
                      <option value="open">open</option>
                      <option value="patched">patched</option>
                      <option value="verified">verified</option>
                      <option value="false_positive">false_positive</option>
                    </select>
                  </div>
                  {f.file && (
                    <button
                      type="button"
                      onClick={() => onOpenCode(f.file!, parseFirstLine(f.lines))}
                      className="mt-1 inline-flex items-center gap-1 font-mono text-[11px] text-sky-300 hover:underline"
                      style={{ border: 0, padding: 0, background: "transparent" }}
                    >
                      <FileCode size={11} />
                      {f.file}{f.lines ? `:${f.lines}` : ""}
                    </button>
                  )}
                  {(f.cwe || f.owasp) && (
                    <div className="mt-1 font-mono text-[10px] text-zinc-400">
                      {[f.cwe, f.owasp].filter(Boolean).join(" · ")}
                    </div>
                  )}
                  {f.evidence && <p className="mt-1 text-[11px] text-zinc-400">{f.evidence}</p>}
                  <div className="mt-1.5 flex flex-wrap items-center gap-2">
                    {f.status !== "verified" && (
                      <button
                        type="button"
                        disabled={verifyingId === f.id}
                        onClick={() => void verifyFindingById(f.id)}
                        className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-[10.5px] text-emerald-300 hover:bg-emerald-500/15"
                        style={{ border: "1px solid rgba(16,185,129,0.35)", background: "transparent" }}
                      >
                        <CheckCircle2 size={10} />
                        {verifyingId === f.id ? "Verifying…" : "Verify Fix"}
                      </button>
                    )}
                    {onPromptChat && f.status === "open" && (
                      <button
                        type="button"
                        onClick={() =>
                          onPromptChat(
                            `Remediate finding ${f.id} (${f.severity} / ${f.cwe || ""}) at ${f.file || ""}${f.lines ? `:${f.lines}` : ""}: ${f.title}. Check impact with analyze_impact, apply a minimal safe fix, and call verify_finding_fix(finding_id="${f.id}").`,
                          )
                        }
                        className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-[10.5px] text-sky-300 hover:bg-sky-500/15"
                        style={{ border: "1px solid rgba(56,189,248,0.3)", background: "transparent" }}
                      >
                        <Sparkles size={10} />
                        Remediate &amp; Close
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* --- ATTACK SURFACE & HTTP POSTURE --- */}
      {subTab === "surface" && (
        <div className="work-stack">
          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="mb-1.5 text-[11.5px] font-semibold text-white">HTTP Header &amp; TLS Posture Grader</div>
            <div className="work-row">
              <input
                value={postureUrl}
                onChange={(e) => setPostureUrl(e.target.value)}
                placeholder="http://127.0.0.1:3000 or https://..."
              />
              <button type="button" className="primary" disabled={postureBusy} onClick={() => void runPostureCheck()}>
                {postureBusy ? "Checking…" : "Grade"}
              </button>
            </div>
            {posture && (
              <div className="mt-2.5 flex flex-col gap-1.5 text-xs">
                <div className="flex items-center justify-between rounded-lg border border-white/[0.08] bg-black/40 px-2.5 py-1.5">
                  <span className="truncate font-mono text-[11px] text-zinc-300">
                    HTTP {posture.statusCode} {posture.tlsVersion ? `· ${posture.tlsVersion}` : ""}
                  </span>
                  <span className="rounded bg-white/[0.1] px-2 py-0.5 font-mono text-xs font-bold text-white">
                    {posture.grade} ({posture.score}/100)
                  </span>
                </div>
                {posture.checks.map((c) => (
                  <div key={c.header} className="flex items-center justify-between gap-2 text-[11px]">
                    <span className="truncate font-mono text-zinc-300">{c.header}</span>
                    <span
                      className={
                        c.status === "pass"
                          ? "text-emerald-400"
                          : c.status === "warn"
                            ? "text-amber-300"
                            : "text-red-400"
                      }
                    >
                      {c.status.toUpperCase()}
                    </span>
                  </div>
                ))}
                {(posture.cookieWarnings || []).map((w, i) => (
                  <div key={i} className="text-[11px] text-amber-300">• {w}</div>
                ))}
                {(posture.infoLeaks || []).map((l, i) => (
                  <div key={i} className="text-[11px] text-zinc-400">• {l}</div>
                ))}
              </div>
            )}
          </div>

          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-white">
              API Attack Surface {surface ? `(${surface.totalRoutes} routes)` : ""}
            </span>
            <button type="button" onClick={() => void loadSurface()} className="inline-flex items-center gap-1 text-[11px]">
              <RefreshCw size={11} />
              Rescan Routes
            </button>
          </div>
          {surface && (
            <div className="flex max-h-[38vh] flex-col gap-1.5 overflow-y-auto">
              {surface.routes.map((r, i) => (
                <div key={`${r.file}:${r.line}:${i}`} className="rounded-lg border border-white/[0.07] bg-white/[0.02] p-2 text-[11.5px]">
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate font-mono text-white">
                      <span className="mr-1.5 text-sky-300">{r.method}</span>
                      {r.path}
                    </span>
                    <span
                      className={`shrink-0 rounded px-1.5 py-0.5 font-mono text-[9.5px] ${
                        r.reviewFlag === "guarded"
                          ? "bg-emerald-500/15 text-emerald-300"
                          : r.reviewFlag === "unguarded_sink"
                            ? "bg-red-500/20 text-red-300"
                            : "bg-amber-500/15 text-amber-300"
                      }`}
                    >
                      {r.reviewFlag}
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => onOpenCode(r.file, r.line)}
                    className="mt-1 inline-flex items-center gap-1 font-mono text-[10.5px] text-zinc-400 hover:text-sky-300"
                    style={{ border: 0, padding: 0, background: "transparent" }}
                  >
                    <FileCode size={11} />
                    {r.file}:{r.line} ({r.framework})
                  </button>
                </div>
              ))}
              {surface.routes.length === 0 && (
                <p className="text-xs text-zinc-500">No Go/Node/Python HTTP routes detected.</p>
              )}
            </div>
          )}
        </div>
      )}

      {/* --- GRC SCORECARD & DFIR QUICK TRIAGE --- */}
      {subTab === "grc" && (
        <div className="work-stack">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-white">ISO 27001 / ENS / NIS2 / ASVS</span>
            <button type="button" onClick={() => void loadCompliance()} className="inline-flex items-center gap-1 text-[11px]">
              <RefreshCw size={11} />
              Re-score
            </button>
          </div>
          {compliance && (
            <>
              <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-semibold text-white">Compliance Posture</span>
                  <span className="font-mono text-sm font-bold text-emerald-300">{compliance.scorePercent}%</span>
                </div>
                <div className="mt-1.5 h-2 w-full overflow-hidden rounded-full bg-white/[0.08]">
                  <div
                    className="h-full rounded-full transition-all"
                    style={{
                      width: `${compliance.scorePercent}%`,
                      background:
                        compliance.scorePercent >= 80
                          ? "#10b981"
                          : compliance.scorePercent >= 55
                            ? "#f59e0b"
                            : "#ef4444",
                    }}
                  />
                </div>
                <div className="mt-1.5 font-mono text-[10.5px] text-zinc-400">
                  Pass: {compliance.passCount} · Partial: {compliance.partialCount} · Fail: {compliance.failCount}
                </div>
              </div>
              <div className="flex max-h-[34vh] flex-col gap-1.5 overflow-y-auto">
                {compliance.controls.map((c) => (
                  <div key={c.id} className="rounded-lg border border-white/[0.07] bg-white/[0.02] p-2 text-[11.5px]">
                    <div className="flex items-start justify-between gap-2">
                      <span className="font-medium text-white">{c.title}</span>
                      <span
                        className={`shrink-0 rounded px-1.5 py-0.5 font-mono text-[9.5px] uppercase ${
                          c.status === "pass"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : c.status === "partial"
                              ? "bg-amber-500/15 text-amber-300"
                              : "bg-red-500/20 text-red-300"
                        }`}
                      >
                        {c.status}
                      </span>
                    </div>
                    <div className="mt-0.5 font-mono text-[10px] text-zinc-500">
                      ISO {c.iso27001} · ENS {c.ens} · NIS2 {c.nis2} · ASVS {c.owaspAsvs}
                    </div>
                    <p className="mt-1 text-[11px] text-zinc-300">{c.evidence}</p>
                    {c.actionItem && <p className="mt-0.5 text-[10.5px] text-amber-300/90">→ {c.actionItem}</p>}
                  </div>
                ))}
              </div>
            </>
          )}

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[11.5px] font-semibold text-white">TFM Academic Eval (Precision / Recall / F1)</span>
              <button type="button" className="primary" disabled={tfmBusy} onClick={() => void runTFMEvaluation()}>
                {tfmBusy ? "Evaluating…" : "Run TFM Eval & Export Table"}
              </button>
            </div>
            {tfmEval && (
              <div className="mt-2 flex flex-col gap-1.5 text-[11px]">
                <div className="grid grid-cols-3 gap-1.5 text-center font-mono">
                  <div className="rounded bg-black/35 p-1.5">
                    <div className="text-emerald-300">{(tfmEval.precision * 100).toFixed(1)}%</div>
                    <div className="text-[9px] text-zinc-500">PRECISION</div>
                  </div>
                  <div className="rounded bg-black/35 p-1.5">
                    <div className="text-sky-300">{(tfmEval.recall * 100).toFixed(1)}%</div>
                    <div className="text-[9px] text-zinc-500">RECALL</div>
                  </div>
                  <div className="rounded bg-black/35 p-1.5">
                    <div className="text-white">{(tfmEval.f1Score * 100).toFixed(1)}%</div>
                    <div className="text-[9px] text-zinc-500">F1-SCORE</div>
                  </div>
                </div>
                <div className="font-mono text-[10px] text-zinc-400">
                  TP={tfmEval.tp} · TN={tfmEval.tn} · FP={tfmEval.fp} · FN={tfmEval.fn} · p50={tfmEval.latencyP50Ms.toFixed(2)}ms · p95={tfmEval.latencyP95Ms.toFixed(2)}ms
                </div>
                <div className="flex flex-wrap gap-1.5">
                  <button type="button" className="text-[10.5px]" onClick={() => downloadUrl("/api/agent/eval/tfm?format=latex&download=1", "crypton-tfm-eval.tex")}>LaTeX Table</button>
                  <button type="button" className="text-[10.5px]" onClick={() => downloadUrl("/api/agent/eval/tfm?format=md&download=1", "crypton-tfm-eval.md")}>Markdown</button>
                  <button type="button" className="text-[10.5px]" onClick={() => downloadUrl("/api/agent/eval/tfm?format=csv&download=1", "crypton-tfm-eval.csv")}>CSV</button>
                  <button type="button" className="text-[10.5px]" onClick={() => downloadUrl("/api/agent/eval/tfm?format=json&download=1", "crypton-tfm-eval.json")}>JSON</button>
                </div>
              </div>
            )}
          </div>

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[11.5px] font-semibold text-white">Offline TFM Defense Demo Lab</span>
              <button type="button" onClick={() => void createOfflineTFMDemoLab()} className="text-[11px]">
                Create Demo Lab
              </button>
            </div>
            {demoLabPath && (
              <div className="mt-1.5 rounded bg-black/35 px-2 py-1 font-mono text-[10px] text-emerald-300">
                Lab ready: {demoLabPath}
              </div>
            )}
          </div>

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[11.5px] font-semibold text-white">Cyber Engine Self-Benchmark (16 Suites)</span>
              <button type="button" className="primary" disabled={benchBusy} onClick={() => void runSelfBenchmark()}>
                {benchBusy ? "Running…" : "Run Benchmark"}
              </button>
            </div>
            {bench && (
              <div className="mt-2 flex flex-col gap-1 text-[11px]">
                <div className="flex items-center justify-between font-mono text-emerald-300">
                  <span>Pass rate: {bench.passedCases}/{bench.totalCases} ({bench.passRatePct}%)</span>
                  <span>{bench.totalMs}ms</span>
                </div>
                {bench.cases.map((bc) => (
                  <div key={bc.id} className="flex items-center justify-between gap-2 rounded bg-black/35 px-2 py-1 text-[10.5px]">
                    <span className="truncate text-zinc-200">{bc.engine}</span>
                    <span className={bc.passed ? "shrink-0 font-mono text-emerald-400" : "shrink-0 font-mono text-red-400"}>
                      {bc.passed ? "PASS" : "FAIL"} · {bc.durationMs}ms
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="mb-1.5 text-[11.5px] font-semibold text-white">DFIR Quick Log Triage (IOC Defanging &amp; ATT&amp;CK)</div>
            <textarea
              rows={4}
              value={dfirInput}
              onChange={(e) => setDfirInput(e.target.value)}
              placeholder="Paste Nginx/Apache/auth/Syslog lines here…"
            />
            <div className="mt-1.5 flex items-center gap-2">
              <button type="button" className="primary" onClick={() => void runDfirTriage()}>
                Triage Logs
              </button>
              {dfirRep && (
                <span className="font-mono text-[10.5px] text-zinc-400">
                  {dfirRep.linesAnalyzed} lines · {dfirRep.alerts.length} signal(s)
                </span>
              )}
            </div>
            {dfirRep && (
              <div className="mt-2 flex flex-col gap-1.5 text-[11px]">
                {dfirRep.alerts.map((a, i) => (
                  <div key={i} className="rounded border border-red-500/25 bg-red-500/10 px-2 py-1 text-red-200">
                    <strong>[{a.attackRef}] {a.category}</strong> ({a.count}x)
                  </div>
                ))}
                {dfirRep.topIps.length > 0 && (
                  <div className="font-mono text-[10.5px] text-zinc-300">
                    Top IPs: {dfirRep.topIps.slice(0, 4).map((ip) => `${ip.defanged} (${ip.hits})`).join(", ")}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}

      {/* --- SBOM & DEPENDENCIES --- */}
      {subTab === "sbom" && (
        <div className="work-stack">
          <div className="flex flex-wrap items-center justify-between gap-1.5">
            <div className="flex flex-wrap gap-1.5">
              <button type="button" onClick={() => void loadSBOM()} className="inline-flex items-center gap-1 text-[11px]">
                <RefreshCw size={11} />
                Rebuild SBOM
              </button>
              <button
                type="button"
                disabled={cveBusy}
                onClick={() => void runCVEScan()}
                className="inline-flex items-center gap-1 text-[11px]"
              >
                <ShieldAlert size={11} />
                {cveBusy ? "Querying OSV…" : "Check CVEs (OSV.dev)"}
              </button>
              <button
                type="button"
                disabled={scBusy}
                onClick={() => void runSupplyChainAudit()}
                className="inline-flex items-center gap-1 text-[11px]"
              >
                <AlertTriangle size={11} />
                {scBusy ? "Auditing…" : "Supply-Chain Deep Audit"}
              </button>
            </div>
            <button
              type="button"
              className="primary inline-flex items-center gap-1 text-[11px]"
              onClick={() =>
                downloadUrl(
                  `/api/agent/sbom?format=cyclonedx&workspace=${encodeURIComponent(root)}`,
                  "crypton-sbom.cdx.json",
                )
              }
            >
              <Download size={11} />
              CycloneDX 1.5
            </button>
          </div>

          {scReport && (
            <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-white">
                  Supply-Chain Audit ({scReport.totalPackages} pkgs · {scReport.durationMs}ms)
                </span>
                <span className={scReport.alertCount > 0 ? "font-mono text-amber-300" : "font-mono text-emerald-300"}>
                  {scReport.alertCount} alert(s)
                </span>
              </div>
              {scReport.lockfileStatus && scReport.lockfileStatus.length > 0 && (
                <div className="mt-1 font-mono text-[10px] text-zinc-400">
                  {scReport.lockfileStatus.join(" · ")}
                </div>
              )}
              {scReport.alerts.length > 0 && (
                <div className="mt-1.5 flex max-h-36 flex-col gap-1 overflow-y-auto">
                  {scReport.alerts.map((a, i) => (
                    <div key={`${a.package}:${a.type}:${i}`} className="rounded border border-amber-500/25 bg-amber-500/10 px-2 py-1 text-[10.5px] text-amber-100">
                      <strong>[{a.severity.toUpperCase()} / {a.type}]</strong> {a.package}: {a.detail}
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {cveReport && (
            <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-white">
                  OSV.dev Live CVE Scan ({cveReport.queriedCount} pkgs · {cveReport.durationMs}ms)
                </span>
                <span className={cveReport.totalMatches > 0 ? "font-mono text-red-300" : "font-mono text-emerald-300"}>
                  {cveReport.totalMatches} match(es)
                </span>
              </div>
              {cveReport.matches.length > 0 && (
                <div className="mt-2 flex max-h-40 flex-col gap-1 overflow-y-auto">
                  {cveReport.matches.map((m, i) => (
                    <div key={`${m.id}:${m.package}:${i}`} className="flex items-center justify-between gap-2 rounded border border-red-500/25 bg-red-500/10 px-2 py-1 text-[11px]">
                      <div className="min-w-0 truncate">
                        <a href={m.advisoryUrl} target="_blank" rel="noreferrer" className="font-mono font-semibold text-red-200 underline">
                          {m.id}
                        </a>{" "}
                        <span className="text-zinc-200">{m.package}@{m.version}</span>
                      </div>
                      {onPromptChat && (
                        <button
                          type="button"
                          onClick={() =>
                            onPromptChat(
                              `Check reachability for ${m.id} in ${m.package}@${m.version} (${m.manifest}) using inspect_dependencies and find_references, and propose a safe upgrade plan.`,
                            )
                          }
                          className="shrink-0 text-[10px] text-zinc-200 hover:underline"
                          style={{ border: 0, padding: 0, background: "transparent" }}
                        >
                          Trace
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {sbom && (
            <>
              <div className="flex flex-wrap gap-1.5 text-[11px]">
                <span className="inline-flex items-center gap-1 rounded-full border border-white/[0.1] bg-white/[0.04] px-2.5 py-0.5 text-zinc-200">
                  <Package size={11} />
                  {sbom.total} components
                </span>
                {sbom.riskyCount > 0 && (
                  <span className="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/15 px-2.5 py-0.5 text-amber-300">
                    <AlertTriangle size={11} />
                    {sbom.riskyCount} hygiene flags
                  </span>
                )}
                {Object.entries(sbom.byEcosystem || {}).map(([eco, count]) => (
                  <span key={eco} className="rounded-full border border-white/[0.08] px-2 py-0.5 font-mono text-[10.5px] text-zinc-400">
                    {eco}: {count}
                  </span>
                ))}
              </div>
              <div className="work-row">
                <input
                  placeholder="Filter packages (name, ecosystem, manifest)…"
                  value={sbomFilter}
                  onChange={(e) => setSbomFilter(e.target.value)}
                />
                <button
                  type="button"
                  onClick={() => setSbomRiskyOnly((v) => !v)}
                  className={sbomRiskyOnly ? "primary" : ""}
                >
                  Flagged
                </button>
              </div>
              <div className="flex max-h-[48vh] flex-col gap-1.5 overflow-y-auto">
                {filteredComponents.slice(0, 120).map((c, idx) => (
                  <div key={`${c.purl}:${idx}`} className="flex items-center justify-between gap-2 rounded-lg border border-white/[0.06] bg-white/[0.02] px-2.5 py-1.5 text-[11.5px]">
                    <div className="min-w-0">
                      <div className="truncate font-mono text-zinc-100">
                        {c.name} <span className="text-zinc-400">{c.version}</span>
                      </div>
                      <div className="truncate font-mono text-[10px] text-zinc-500">
                        {c.ecosystem} · {c.manifest}
                      </div>
                    </div>
                    {c.flags && c.flags.length > 0 && (
                      <span className="shrink-0 rounded border border-amber-500/40 bg-amber-500/15 px-1.5 py-0.5 font-mono text-[9.5px] text-amber-300">
                        {c.flags.join(", ")}
                      </span>
                    )}
                  </div>
                ))}
                {filteredComponents.length === 0 && (
                  <p className="text-center text-xs text-zinc-500">No matching packages.</p>
                )}
              </div>
            </>
          )}
        </div>
      )}

      {/* --- PERSISTENT RUNS, CRASH RECOVERY & WORKSPACE MEMORY --- */}
      {subTab === "memory" && (
        <div className="work-stack">
          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[11.5px] font-semibold text-white">Git Security Gates (Staged &amp; Diff Audit)</span>
              <div className="flex items-center gap-1.5">
                <button type="button" onClick={() => void runPreCommitCheck()}>
                  Check Staged
                </button>
                <button type="button" disabled={histBusy} onClick={() => void runGitHistorySecrets()}>
                  {histBusy ? "Scanning…" : "Git History Secrets"}
                </button>
                <button type="button" className="primary" disabled={diffBusy} onClick={() => void runDiffAudit()}>
                  {diffBusy ? "Auditing…" : "Audit Git Diff"}
                </button>
              </div>
            </div>
            {histSecrets && (
              <div className={`mt-2 rounded-lg border p-2 text-[11px] ${
                histSecrets.totalHits === 0
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-200"
                  : "border-red-500/40 bg-red-500/15 text-red-200"
              }`}>
                <div className="flex items-center justify-between font-mono">
                  <strong>History Secrets ({histSecrets.commitsScanned} commits)</strong>
                  <span>{histSecrets.totalHits} redacted hit(s) · {histSecrets.durationMs}ms</span>
                </div>
                {histSecrets.hits.slice(0, 5).map((h, i) => (
                  <div key={`${h.commit}:${h.file}:${i}`} className="mt-1 truncate font-mono text-[10px]">
                    [{h.commit}] {h.ruleId} @ {h.file}:{h.line} → {h.snippet}
                  </div>
                ))}
              </div>
            )}
            {preCommit && (
              <div className={`mt-2 rounded-lg border px-2 py-1.5 text-[11px] ${
                preCommit.safeToCommit
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-200"
                  : "border-red-500/40 bg-red-500/15 text-red-200"
              }`}>
                {preCommit.safeToCommit
                  ? `Safe to commit (${preCommit.stagedFiles?.length ?? 0} staged file(s) · ${preCommit.durationMs}ms)`
                  : `Blocked: ${preCommit.hits?.length ?? 0} secret/high finding(s) in staged files!`}
              </div>
            )}
            {diffAudit && (
              <div className={`mt-2 rounded-lg border p-2 text-[11px] ${
                diffAudit.verdict === "PASS"
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-200"
                  : diffAudit.verdict === "WARN"
                    ? "border-amber-500/35 bg-amber-500/10 text-amber-200"
                    : "border-red-500/40 bg-red-500/15 text-red-200"
              }`}>
                <div className="flex items-center justify-between gap-2 font-mono">
                  <strong>Diff Verdict: {diffAudit.verdict}</strong>
                  <span>{diffAudit.changedFiles?.length ?? 0} files · +{diffAudit.addedLines}L · {diffAudit.durationMs}ms</span>
                </div>
                {(diffAudit.hits || []).slice(0, 5).map((h, i) => (
                  <div key={`${h.file}:${h.line}:${i}`} className="mt-1 flex items-center justify-between gap-2 text-[10.5px]">
                    <span className="truncate">[{h.severity.toUpperCase()}] {h.title}</span>
                    <button
                      type="button"
                      onClick={() => onOpenCode(h.file, h.line)}
                      className="shrink-0 font-mono text-sky-300 hover:underline"
                      style={{ border: 0, padding: 0, background: "transparent" }}
                    >
                      {h.file}:{h.line}
                    </button>
                  </div>
                ))}
                {(diffAudit.newRoutes || []).length > 0 && (
                  <div className="mt-1 text-[10.5px] text-amber-200">
                    • {diffAudit.newRoutes?.length} new route(s) added without visible auth cue in hunk
                  </div>
                )}
                <div className="mt-1.5 flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      void navigator.clipboard?.writeText(diffAudit.prReviewMarkdown);
                      setNotice("Copied PR Security Review Markdown to clipboard.");
                    }}
                    className="text-[10.5px] underline"
                    style={{ border: 0, padding: 0, background: "transparent" }}
                  >
                    Copy PR Review
                  </button>
                  {onPromptChat && (diffAudit.hits?.length || diffAudit.newRoutes?.length) ? (
                    <button
                      type="button"
                      onClick={() =>
                        onPromptChat(
                          `Review and remediate the security regressions found in this Git diff:\n\n${diffAudit.prReviewMarkdown}`,
                        )
                      }
                      className="text-[10.5px] text-sky-300 underline"
                      style={{ border: 0, padding: 0, background: "transparent" }}
                    >
                      Fix Diff Regressions
                    </button>
                  ) : null}
                </div>
              </div>
            )}
          </div>

          {telemetry && telemetry.totalTurns > 0 && (
            <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5 text-[11px]">
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-semibold text-white">Persistent Efficiency &amp; Cache Telemetry</span>
                <span className="font-mono text-emerald-300">Cache Hit: {telemetry.prefixCacheHitRatePct}%</span>
              </div>
              <div className="grid grid-cols-3 gap-1.5 text-center font-mono text-[10.5px]">
                <div className="rounded bg-black/35 p-1.5">
                  <div className="text-white">{telemetry.totalTurns}</div>
                  <div className="text-[9.5px] text-zinc-500">TURNS</div>
                </div>
                <div className="rounded bg-black/35 p-1.5">
                  <div className="text-sky-300">{telemetry.savedCompactionTokens.toLocaleString()}</div>
                  <div className="text-[9.5px] text-zinc-500">TOK SAVED</div>
                </div>
                <div className="rounded bg-black/35 p-1.5">
                  <div className="text-zinc-200">{telemetry.avgTurnMs}ms</div>
                  <div className="text-[9.5px] text-zinc-500">AVG TURN</div>
                </div>
              </div>
            </div>
          )}

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="mb-1.5 text-[11.5px] font-semibold text-white">Blast-Radius Impact Analyzer (Go / TS / Py)</div>
            <div className="work-row">
              <input
                value={impactPath}
                onChange={(e) => setImpactPath(e.target.value)}
                placeholder="Relative file path (e.g. src/auth.ts)"
              />
              <button type="button" className="primary" disabled={impactBusy} onClick={() => void runImpactCheck()}>
                {impactBusy ? "Tracing…" : "Analyze"}
              </button>
            </div>
            {impactRep && (
              <div className="mt-2 rounded-lg border border-white/[0.08] bg-black/35 p-2 text-[11px]">
                <div className="flex items-center justify-between font-mono">
                  <strong className="text-white">Blast Radius: {impactRep.blastRadiusScore}</strong>
                  <span className="text-zinc-400">{impactRep.totalFilesParsed} files · {impactRep.durationMs}ms</span>
                </div>
                <div className="mt-1 text-zinc-300">
                  Direct importers: {impactRep.directImporters?.length ?? 0} · Security hotspots: {impactRep.securityHotspots?.length ?? 0} · Recommended tests: {impactRep.recommendedTests?.length ?? 0}
                </div>
                {(impactRep.recommendedTests || []).slice(0, 4).map((tst) => (
                  <button
                    key={tst}
                    type="button"
                    onClick={() => onOpenCode(tst, 1)}
                    className="mr-2 mt-1 inline-block font-mono text-[10px] text-sky-300 hover:underline"
                    style={{ border: 0, padding: 0, background: "transparent" }}
                  >
                    {tst}
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="text-[11.5px] font-semibold text-white">Isolated Git Worktree Sandboxes</span>
              <span className="font-mono text-[10px] text-zinc-500">{worktrees.length} active</span>
            </div>
            <div className="work-row">
              <input
                value={wtName}
                onChange={(e) => setWtName(e.target.value)}
                placeholder="Sandbox name (e.g. fix-auth)"
              />
              <button type="button" className="primary" disabled={wtBusy} onClick={() => void createWorktreeSandbox()}>
                {wtBusy ? "Creating…" : "New Sandbox"}
              </button>
            </div>
            {worktrees.length > 0 && (
              <div className="mt-2 flex max-h-32 flex-col gap-1 overflow-y-auto">
                {worktrees.map((wt) => (
                  <div key={wt.path} className="flex items-center justify-between gap-2 rounded bg-black/35 px-2 py-1 font-mono text-[10.5px]">
                    <span className="truncate text-zinc-200">
                      <strong className={wt.isCrypton ? "text-sky-300" : "text-zinc-400"}>
                        [{wt.isPrimary ? "primary" : wt.isCrypton ? "sandbox" : "user"}]
                      </strong>{" "}
                      {wt.branch || wt.head}
                    </span>
                    {wt.isCrypton && wt.name && (
                      <button
                        type="button"
                        onClick={() => void removeWorktreeSandbox(wt.name!)}
                        className="shrink-0 text-[10px] text-zinc-400 hover:text-red-300"
                        style={{ border: 0, padding: 0, background: "transparent" }}
                      >
                        Remove
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="text-[11.5px] font-semibold text-white">Persistent Memory (.crypton/memory.json)</span>
              <button type="button" onClick={() => void loadMemoryAndRuns()} className="text-[10.5px]">Refresh</button>
            </div>
            <div className="flex flex-col gap-1.5">
              <div className="work-row">
                <select value={memCat} onChange={(e) => setMemCat(e.target.value)} style={{ width: "auto" }}>
                  <option value="security_decision">security_decision</option>
                  <option value="architecture">architecture</option>
                  <option value="false_positive">false_positive</option>
                  <option value="environment">environment</option>
                  <option value="convention">convention</option>
                </select>
                <input value={memKey} onChange={(e) => setMemKey(e.target.value)} placeholder="Key (e.g. auth-mw)" />
              </div>
              <div className="work-row">
                <input value={memVal} onChange={(e) => setMemVal(e.target.value)} placeholder="Verified fact shared across all future chats…" />
                <button type="button" className="primary" onClick={() => void saveMemFact()}>Save</button>
              </div>
            </div>
            {memFacts.length > 0 && (
              <div className="mt-2 flex max-h-40 flex-col gap-1 overflow-y-auto">
                {memFacts.map((f) => (
                  <div key={f.id} className="flex items-start justify-between gap-2 rounded-lg border border-white/[0.06] bg-black/35 px-2 py-1.5 text-[11px]">
                    <div className="min-w-0">
                      <span className="mr-1 font-mono text-[9.5px] text-sky-300">[{f.category}]</span>
                      <strong className="text-white">{f.key}:</strong>{" "}
                      <span className="text-zinc-300">{f.value}</span>
                    </div>
                    <button
                      type="button"
                      onClick={() => void deleteMemFact(f.id)}
                      className="shrink-0 text-[10px] text-zinc-500 hover:text-red-300"
                      style={{ border: 0, padding: 0, background: "transparent" }}
                    >
                      Del
                    </button>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
            <div className="mb-1.5 text-[11.5px] font-semibold text-white">Persisted Turn Journal &amp; Crash Recovery</div>
            {turns.length === 0 ? (
              <p className="text-[11px] text-zinc-500">No persisted turns recorded for this workspace yet.</p>
            ) : (
              <div className="flex max-h-48 flex-col gap-1.5 overflow-y-auto">
                {turns.slice(0, 15).map((t) => (
                  <div key={t.turnId} className="rounded-lg border border-white/[0.06] bg-black/35 p-2 text-[11px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium text-white">{t.goal || t.turnId}</span>
                      <span className={`shrink-0 rounded px-1.5 py-0.5 font-mono text-[9.5px] ${
                        t.status === "completed"
                          ? "bg-emerald-500/15 text-emerald-300"
                          : "bg-amber-500/20 text-amber-300"
                      }`}>
                        {t.status}
                      </span>
                    </div>
                    <div className="mt-1 flex items-center justify-between font-mono text-[10px] text-zinc-400">
                      <span>step {t.lastStep} · {t.toolsRun} tools</span>
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          onClick={() => void inspectTurnDiff(t.turnId)}
                          className="text-zinc-300 hover:underline"
                          style={{ border: 0, padding: 0, background: "transparent" }}
                        >
                          Diff / Undo
                        </button>
                        {onPromptChat && (
                          <button
                            type="button"
                            onClick={() => void resumeTurnInChat(t.turnId)}
                            className="text-sky-300 hover:underline"
                            style={{ border: 0, padding: 0, background: "transparent" }}
                          >
                            Resume
                          </button>
                        )}
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}
            {activeTurnDiff && (
              <div className="mt-2 rounded-lg border border-white/[0.09] bg-black/45 p-2 text-[10.5px]">
                <div className="flex items-center justify-between gap-2 font-mono">
                  <strong className="text-white">Turn Diff: {activeTurnDiff.turnId} ({activeTurnDiff.source})</strong>
                  {activeTurnDiff.source === "rollback_store" && activeTurnDiff.files.length > 0 && (
                    <button
                      type="button"
                      onClick={() => void undoFullTurn(activeTurnDiff.turnId)}
                      className="text-red-300 hover:underline"
                      style={{ border: 0, padding: 0, background: "transparent" }}
                    >
                      Undo Full Turn
                    </button>
                  )}
                </div>
                {activeTurnDiff.files.length === 0 ? (
                  <p className="mt-1 text-zinc-500">No file diffs captured for this turn.</p>
                ) : (
                  <div className="mt-1.5 flex flex-col gap-1.5">
                    {activeTurnDiff.files.map((df) => (
                      <div key={df.path} className="rounded border border-white/[0.06] bg-white/[0.02] p-1.5">
                        <div className="flex items-center justify-between gap-2 font-mono">
                          <span className="truncate text-zinc-200">{df.path} (+{df.added}/-{df.removed})</span>
                          {df.canUndo && (
                            <button
                              type="button"
                              onClick={() => void undoSingleTurnFile(activeTurnDiff.turnId, df.path)}
                              className="shrink-0 text-amber-300 hover:underline"
                              style={{ border: 0, padding: 0, background: "transparent" }}
                            >
                              Undo File
                            </button>
                          )}
                        </div>
                        {df.patch && (
                          <pre className="mt-1 max-h-28 overflow-auto rounded bg-black/50 p-1 text-[9.5px] text-zinc-400">
                            {df.patch}
                          </pre>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}

      {/* --- RULES OF ENGAGEMENT & TAMPER-EVIDENT AUDIT CHAIN --- */}
      {subTab === "policy" && (
        <div className="work-stack">
          {chain && (
            <div
              className={`rounded-xl border p-2.5 text-xs ${
                chain.valid
                  ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-200"
                  : "border-red-500/45 bg-red-500/15 text-red-200"
              }`}
            >
              <div className="flex items-center justify-between gap-2 font-medium">
                <span className="inline-flex items-center gap-1.5">
                  {chain.valid ? <CheckCircle2 size={14} /> : <ShieldAlert size={14} />}
                  {chain.valid ? "SHA-256 Audit Chain Verified" : `Chain Integrity Alert (entry #${chain.brokenAt})`}
                </span>
                <button
                  type="button"
                  onClick={() => void loadPolicyAndAudit()}
                  className="text-[10.5px] opacity-80 hover:opacity-100"
                  style={{ border: 0, padding: "2px 4px", background: "transparent" }}
                >
                  Re-verify
                </button>
              </div>
              <div className="mt-1 font-mono text-[10px] opacity-80">
                Checked: {chain.checked} chained event(s)
                {chain.headHash ? ` · Head: ${chain.headHash.slice(0, 16)}…` : ""}
                {chain.reason ? ` · ${chain.reason}` : ""}
              </div>
            </div>
          )}

          <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3">
            <div className="mb-2 flex items-center gap-1.5 text-xs font-semibold text-white">
              <Lock size={13} />
              Rules of Engagement (.crypton/policy.json)
            </div>
            <label>
              <input
                type="checkbox"
                checked={policy.enabled}
                onChange={(e) => setPolicy((p) => ({ ...p, enabled: e.target.checked }))}
              />
              <span>
                <strong>Enforce scope guard</strong>
                <p>Intercept and audit every agent tool call against this workspace policy.</p>
              </span>
            </label>
            <label>
              <input
                type="checkbox"
                checked={policy.readOnly}
                onChange={(e) => setPolicy((p) => ({ ...p, readOnly: e.target.checked }))}
              />
              <span>
                <strong>Strict Read-Only</strong>
                <p>Block all file edits and shell commands regardless of active role.</p>
              </span>
            </label>
            <label>
              <input
                type="checkbox"
                checked={policy.allowNetwork}
                onChange={(e) => setPolicy((p) => ({ ...p, allowNetwork: e.target.checked }))}
              />
              <span>
                <strong>Allow external network tools</strong>
                <p>When unchecked, web_search, fetch_url, and non-localhost open_web are blocked.</p>
              </span>
            </label>
            <div className="mt-2.5 flex flex-col gap-1.5">
              <span className="text-[11px] text-zinc-400">Denied file globs (comma-separated)</span>
              <input
                value={deniedText}
                onChange={(e) => setDeniedText(e.target.value)}
                placeholder=".env*, **/*.pem, **/*.key"
              />
              <div className="mt-1 flex items-center gap-2">
                <button type="button" className="primary" onClick={() => void savePolicy()}>
                  Save Policy
                </button>
                <button
                  type="button"
                  onClick={() =>
                    downloadUrl(
                      `/api/agent/evidence?workspace=${encodeURIComponent(root)}`,
                      "crypton-evidence-bundle.json",
                    )
                  }
                >
                  Download Evidence
                </button>
                <button
                  type="button"
                  onClick={() =>
                    downloadUrl(
                      `/api/agent/bundle/export?download=1&workspace=${encodeURIComponent(root)}`,
                      "crypton-signed-engagement.json",
                    )
                  }
                >
                  Signed Archive (SHA-256)
                </button>
              </div>
            </div>
          </div>

          {auditEntries.length > 0 && (
            <div className="flex flex-col gap-1">
              <div className="text-[11px] font-medium text-zinc-400">Recent Hash-Chained Audit Trail</div>
              <div className="flex max-h-48 flex-col gap-1 overflow-y-auto">
                {auditEntries.map((e, i) => (
                  <div key={`${e.ts}-${i}`} className="flex items-center justify-between gap-2 rounded-lg border border-white/[0.06] bg-white/[0.02] px-2 py-1 font-mono text-[10.5px]">
                    <span className="truncate text-zinc-300">
                      <span className={e.decision === "blocked" ? "text-red-400" : "text-emerald-400"}>
                        [{e.decision}]
                      </span>{" "}
                      {e.tool} {e.target ? `· ${e.target}` : ""}
                    </span>
                    {e.hash && <span className="shrink-0 text-zinc-500">{e.hash.slice(0, 8)}</span>}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
