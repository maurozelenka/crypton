import { useEffect, useState } from "react";
import { Box, Copy, Download, Eye, KeyRound, Lock, Plug, Plus, RefreshCw, Server, Stethoscope, Trash2 } from "lucide-react";
import KeyReveal from "@/components/KeyReveal";

type MCPSrv = {
  id: string;
  name: string;
  transport: string;
  command?: string;
  url?: string;
  toolPolicy?: string;
};

export function MCPGatewaySection({ onToast }: { onToast: (msg: string) => void }) {
  const [servers, setServers] = useState<MCPSrv[]>([]);
  const [name, setName] = useState("");
  const [transport, setTransport] = useState<"stdio" | "http">("stdio");
  const [target, setTarget] = useState("");
  const [policy, setPolicy] = useState("ask");

  const load = async () => {
    try {
      const r = await fetch("/api/mcp/gateway/servers");
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.servers)) setServers(d.servers);
      }
    } catch { /* ignore */ }
  };

  useEffect(() => {
    void load();
  }, []);

  const addServer = async () => {
    if (!name.trim() || !target.trim()) return;
    const payload =
      transport === "stdio"
        ? { name: name.trim(), transport, command: target.trim().split(" ")[0], args: target.trim().split(" ").slice(1), toolPolicy: policy, enabled: true }
        : { name: name.trim(), transport, url: target.trim(), toolPolicy: policy, enabled: true };
    const r = await fetch("/api/mcp/gateway/servers", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    if (r.ok) {
      setName("");
      setTarget("");
      onToast("MCP server added");
      await load();
    }
  };

  const connect = async (id: string) => {
    const r = await fetch("/api/mcp/gateway/connect", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id }),
    });
    const d = await r.json().catch(() => ({}));
    onToast(r.ok ? `Connected (${Array.isArray(d.tools) ? d.tools.length : 0} tools)` : String(d.error || "Connect failed"));
  };

  const remove = async (id: string) => {
    await fetch(`/api/mcp/gateway/servers?id=${encodeURIComponent(id)}`, { method: "DELETE" });
    await load();
  };

  return (
    <div className="mt-5 border-t border-white/[0.08] pt-4">
      <div className="setting-section-title flex items-center gap-1.5">
        <Plug size={13} /> MCP Gateway (stdio / HTTP / OAuth)
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-2 text-[12px]">
        <input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Name"
          className="w-28 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <select
          value={transport}
          onChange={(e) => setTransport(e.target.value as "stdio" | "http")}
          className="rounded-md border border-white/[0.1] bg-[#141418] px-2 py-1 text-zinc-200 outline-none"
        >
          <option value="stdio">stdio</option>
          <option value="http">http</option>
        </select>
        <input
          value={target}
          onChange={(e) => setTarget(e.target.value)}
          placeholder={transport === "stdio" ? "npx -y @modelcontextprotocol/server-..." : "https://mcp.example.com"}
          className="min-w-[180px] flex-1 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <select
          value={policy}
          onChange={(e) => setPolicy(e.target.value)}
          className="rounded-md border border-white/[0.1] bg-[#141418] px-2 py-1 text-zinc-200 outline-none"
        >
          <option value="allow">allow</option>
          <option value="ask">ask</option>
          <option value="deny">deny</option>
        </select>
        <button
          type="button"
          onClick={() => void addServer()}
          className="inline-flex items-center gap-1 rounded-md bg-white/[0.1] px-2.5 py-1 text-[11.5px] font-medium text-white hover:bg-white/[0.18] cursor-pointer"
        >
          <Plus size={12} /> Add
        </button>
      </div>
      <div className="mt-2 divide-y divide-white/[0.05] text-[12px]">
        {servers.map((srv) => (
          <div key={srv.id} className="flex items-center justify-between gap-2 py-2">
            <div>
              <span className="font-medium text-zinc-100">{srv.name}</span>
              <span className="ml-2 font-mono text-[10px] text-zinc-500">{srv.transport} · {srv.toolPolicy || "ask"}</span>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => void connect(srv.id)}
                className="border-0 bg-transparent text-[11px] text-emerald-300 hover:text-emerald-200 cursor-pointer"
              >
                Connect
              </button>
              <button
                type="button"
                onClick={() => void remove(srv.id)}
                className="border-0 bg-transparent text-zinc-500 hover:text-red-300 cursor-pointer"
              >
                <Trash2 size={12} />
              </button>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

type SSHHostRow = {
  id: string;
  label: string;
  host: string;
  user: string;
  port: number;
  remotePort?: number;
  localPort?: number;
};

export function RemoteSSHSection({ onToast }: { onToast: (msg: string) => void }) {
  const [hosts, setHosts] = useState<SSHHostRow[]>([]);
  const [tunnels, setTunnels] = useState<string[]>([]);
  const [label, setLabel] = useState("");
  const [user, setUser] = useState("ubuntu");
  const [host, setHost] = useState("");
  const [remotePort, setRemotePort] = useState(11434);
  const [probeOut, setProbeOut] = useState<Record<string, string>>({});

  const load = async () => {
    try {
      const r = await fetch("/api/remote/hosts");
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.hosts)) setHosts(d.hosts);
        if (Array.isArray(d.activeTunnels)) setTunnels(d.activeTunnels);
      }
    } catch { /* ignore */ }
  };

  useEffect(() => {
    void load();
  }, []);

  const addHost = async () => {
    if (!host.trim() || !user.trim()) return;
    const r = await fetch("/api/remote/hosts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        label: label.trim() || `${user}@${host}`,
        user: user.trim(),
        host: host.trim(),
        port: 22,
        remotePort: Number(remotePort) || 11434,
        localPort: Number(remotePort) || 11434,
      }),
    });
    if (r.ok) {
      setLabel("");
      setHost("");
      onToast("Remote SSH host saved");
      await load();
    } else {
      const d = await r.json().catch(() => ({}));
      onToast(String(d.error || "Invalid host"));
    }
  };

  const probe = async (id: string) => {
    const r = await fetch("/api/remote/probe", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ hostId: id }),
    });
    const d = await r.json().catch(() => ({}));
    setProbeOut((prev) => ({ ...prev, [id]: d.ok ? String(d.gpus || "OK") : String(d.error || "Probe failed") }));
  };

  const toggleTunnel = async (id: string) => {
    const active = tunnels.includes(id);
    await fetch(`/api/remote/tunnel/${active ? "stop" : "start"}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ hostId: id }),
    });
    await load();
  };

  const remove = async (id: string) => {
    await fetch(`/api/remote/hosts?id=${encodeURIComponent(id)}`, { method: "DELETE" });
    await load();
  };

  return (
    <div className="mt-5 border-t border-white/[0.08] pt-4">
      <div className="setting-section-title flex items-center gap-1.5">
        <Server size={13} /> Remote SSH &amp; GPU Hosts
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-2 text-[12px]">
        <input
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          placeholder="Label (e.g. A100 Box)"
          className="w-32 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <input
          value={user}
          onChange={(e) => setUser(e.target.value)}
          placeholder="user"
          className="w-24 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <input
          value={host}
          onChange={(e) => setHost(e.target.value)}
          placeholder="gpu-server.local"
          className="min-w-[140px] flex-1 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <input
          type="number"
          value={remotePort}
          onChange={(e) => setRemotePort(Number(e.target.value))}
          className="w-20 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 font-mono text-zinc-100 outline-none"
        />
        <button
          type="button"
          onClick={() => void addHost()}
          className="inline-flex items-center gap-1 rounded-md bg-white/[0.1] px-2.5 py-1 text-[11.5px] font-medium text-white hover:bg-white/[0.18] cursor-pointer"
        >
          <Plus size={12} /> Add
        </button>
      </div>
      <div className="mt-2 divide-y divide-white/[0.05] text-[12px]">
        {hosts.map((h) => (
          <div key={h.id} className="py-2">
            <div className="flex items-center justify-between gap-2">
              <div>
                <span className="font-medium text-zinc-100">{h.label}</span>
                <span className="ml-2 font-mono text-[10px] text-zinc-500">{h.user}@{h.host}:{h.port}</span>
              </div>
              <div className="flex items-center gap-2.5 text-[11px]">
                <button type="button" onClick={() => void probe(h.id)} className="border-0 bg-transparent text-sky-300 hover:text-sky-200 cursor-pointer">Probe GPU</button>
                <button type="button" onClick={() => void toggleTunnel(h.id)} className="border-0 bg-transparent text-emerald-300 hover:text-emerald-200 cursor-pointer">
                  {tunnels.includes(h.id) ? "Stop tunnel" : "Start tunnel"}
                </button>
                <button type="button" onClick={() => void remove(h.id)} className="border-0 bg-transparent text-zinc-500 hover:text-red-300 cursor-pointer">
                  <Trash2 size={12} />
                </button>
              </div>
            </div>
            {probeOut[h.id] && <div className="mt-1 font-mono text-[10px] text-zinc-400">{probeOut[h.id]}</div>}
          </div>
        ))}
      </div>
    </div>
  );
}

export function SecretVaultAndImportSection({ onToast }: { onToast: (msg: string) => void }) {
  const [keys, setKeys] = useState<{ name: string }[]>([]);
  const [keyName, setKeyName] = useState("");
  const [keyVal, setKeyVal] = useState("");
  const [discovered, setDiscovered] = useState<{ source: string; path: string; title: string }[]>([]);

  const loadSecrets = async () => {
    try {
      const r = await fetch("/api/secrets");
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.secrets)) setKeys(d.secrets);
      }
    } catch { /* ignore */ }
  };

  useEffect(() => {
    void loadSecrets();
  }, []);

  const saveSecret = async () => {
    if (!keyName.trim() || !keyVal.trim()) return;
    const r = await fetch("/api/secrets", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: keyName.trim(), value: keyVal.trim() }),
    });
    if (r.ok) {
      setKeyName("");
      setKeyVal("");
      onToast("Saved encrypted secret in OS Vault");
      await loadSecrets();
    }
  };

  const deleteSecret = async (name: string) => {
    await fetch(`/api/secrets?name=${encodeURIComponent(name)}`, { method: "DELETE" });
    await loadSecrets();
  };

  const discoverSessions = async () => {
    const r = await fetch("/api/threads/import/discover");
    if (r.ok) {
      const d = await r.json();
      setDiscovered(Array.isArray(d.sessions) ? d.sessions : []);
      onToast(`Found ${Array.isArray(d.sessions) ? d.sessions.length : 0} external session(s)`);
    }
  };

  const importSession = async (path: string, source: string) => {
    const r = await fetch("/api/threads/import", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ path, source }),
    });
    onToast(r.ok ? "Session imported" : "Import failed");
  };

  return (
    <div className="mt-5 space-y-5 border-t border-white/[0.08] pt-4">
      <div>
        <div className="setting-section-title flex items-center gap-1.5">
          <KeyRound size={13} /> Encrypted OS Secret Vault (DPAPI)
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-2 text-[12px]">
          <input
            value={keyName}
            onChange={(e) => setKeyName(e.target.value)}
            placeholder="GITHUB_TOKEN"
            className="w-36 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
          />
          <input
            type="password"
            value={keyVal}
            onChange={(e) => setKeyVal(e.target.value)}
            placeholder="Secret value"
            className="min-w-[160px] flex-1 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
          />
          <button
            type="button"
            onClick={() => void saveSecret()}
            className="inline-flex items-center gap-1 rounded-md bg-white/[0.1] px-2.5 py-1 text-[11.5px] font-medium text-white hover:bg-white/[0.18] cursor-pointer"
          >
            <Plus size={12} /> Store
          </button>
        </div>
        <div className="mt-2 space-y-1.5">
          {keys.map((k) => (
            <div key={k.name} className="flex items-center justify-between gap-2">
              <KeyReveal value={`secret:${k.name}`} label={k.name} mode="toggle" prefix={7} suffix={2} width={300} radius={10} />
              <button
                type="button"
                onClick={() => void deleteSecret(k.name)}
                className="border-0 bg-transparent text-zinc-500 hover:text-red-300 cursor-pointer"
              >
                <Trash2 size={12} />
              </button>
            </div>
          ))}
        </div>
      </div>

      <div className="border-t border-white/[0.06] pt-4">
        <div className="flex items-center justify-between">
          <div className="setting-section-title flex items-center gap-1.5">
            <Download size={13} /> Import External Sessions (Claude Code / Codex)
          </div>
          <button
            type="button"
            onClick={() => void discoverSessions()}
            className="rounded-md bg-white/[0.08] px-2.5 py-1 text-[11px] font-medium text-zinc-100 hover:bg-white/[0.16] cursor-pointer"
          >
            Discover
          </button>
        </div>
        <div className="mt-2 divide-y divide-white/[0.05] text-[12px]">
          {discovered.map((s) => (
            <div key={s.path} className="flex items-center justify-between gap-2 py-1.5">
              <span className="truncate text-zinc-300">{s.source} · {s.title}</span>
              <button
                type="button"
                onClick={() => void importSession(s.path, s.source)}
                className="border-0 bg-transparent text-[11px] text-emerald-300 hover:text-emerald-200 cursor-pointer"
              >
                Import
              </button>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

type DoctorCheck = {
  name: string;
  installed: boolean;
  path?: string;
  optional?: boolean;
  installHint?: string;
};

export function SystemDoctorSection({ onToast }: { onToast: (msg: string) => void }) {
  const [checks, setChecks] = useState<DoctorCheck[]>([]);
  const [meta, setMeta] = useState<{ os?: string; gpu?: string; ramFreeGB?: number; ramTotalGB?: number; secretBackend?: string }>({});
  const [loading, setLoading] = useState(false);

  const load = async () => {
    setLoading(true);
    try {
      const r = await fetch("/api/system/doctor");
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.checks)) setChecks(d.checks);
        setMeta({ os: d.os, gpu: d.gpu, ramFreeGB: d.ramFreeGB, ramTotalGB: d.ramTotalGB, secretBackend: d.secretBackend });
      }
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const copyHint = async (hint: string) => {
    try {
      await navigator.clipboard.writeText(hint);
      onToast(`Copied: ${hint}`);
    } catch {
      onToast(hint);
    }
  };

  return (
    <div className="mt-5 border-t border-white/[0.08] pt-4">
      <div className="flex items-center justify-between">
        <div className="setting-section-title flex items-center gap-1.5">
          <Stethoscope size={13} /> System Readiness &amp; LSP Doctor
        </div>
        <button
          type="button"
          onClick={() => void load()}
          disabled={loading}
          className="inline-flex items-center gap-1 border-0 bg-transparent text-[11px] text-zinc-400 hover:text-white cursor-pointer"
        >
          <RefreshCw size={11} className={loading ? "animate-spin" : ""} /> Refresh
        </button>
      </div>
      {meta.os && (
        <div className="mt-1 font-mono text-[10px] text-zinc-500">
          {meta.os} · RAM {meta.ramFreeGB}/{meta.ramTotalGB}G · Vault {meta.secretBackend || "file"}{meta.gpu ? ` · ${meta.gpu}` : ""}
        </div>
      )}
      <div className="mt-2 divide-y divide-white/[0.05] text-[12px]">
        {checks.map((c) => (
          <div key={c.name} className="flex items-center justify-between gap-2 py-1.5">
            <div className="flex items-center gap-2">
              <span className={`h-2 w-2 rounded-full ${c.installed ? "bg-emerald-400" : c.optional ? "bg-amber-400" : "bg-red-400"}`} />
              <span className="font-mono text-[11.5px] text-zinc-100">{c.name}</span>
              {c.optional && !c.installed && <span className="text-[10px] text-zinc-500">optional</span>}
            </div>
            {c.installed ? (
              <span className="max-w-[260px] truncate font-mono text-[10px] text-zinc-500">{c.path || "ready"}</span>
            ) : c.installHint ? (
              <button
                type="button"
                onClick={() => void copyHint(c.installHint || "")}
                className="inline-flex items-center gap-1 border-0 bg-transparent font-mono text-[10px] text-sky-300 hover:text-sky-200 cursor-pointer"
              >
                <Copy size={10} /> Copy install
              </button>
            ) : (
              <span className="text-[10px] text-amber-300">missing</span>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

export function AuxVisionSection({ onToast }: { onToast: (msg: string) => void }) {
  const [enabled, setEnabled] = useState(true);
  const [provider, setProvider] = useState<"auto" | "ollama" | "openai">("auto");
  const [model, setModel] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [autoDetect, setAutoDetect] = useState(true);

  useEffect(() => {
    fetch("/api/agent/aux-vision/config")
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.config) {
          setEnabled(Boolean(d.config.enabled));
          setProvider(d.config.provider || "auto");
          setModel(d.config.model || "");
          setBaseUrl(d.config.baseUrl || "");
          setAutoDetect(d.config.autoDetectOllama !== false);
        }
      })
      .catch(() => {});
  }, []);

  const save = async () => {
    const r = await fetch("/api/agent/aux-vision/config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ enabled, provider, model: model.trim(), baseUrl: baseUrl.trim(), autoDetectOllama: autoDetect }),
    });
    onToast(r.ok ? "Auxiliary Vision saved" : "Failed to save Auxiliary Vision config");
  };

  return (
    <div className="mt-5 border-t border-white/[0.08] pt-4">
      <div className="setting-section-title flex items-center gap-1.5">
        <Eye size={13} /> Auxiliary Vision Fallback (Text-Only Models)
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-2 text-[12px]">
        <label className="inline-flex items-center gap-1.5 text-zinc-300">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
          Enabled
        </label>
        <select
          value={provider}
          onChange={(e) => setProvider(e.target.value as "auto" | "ollama" | "openai")}
          className="rounded-md border border-white/[0.1] bg-[#141418] px-2 py-1 text-zinc-200 outline-none"
        >
          <option value="auto">auto</option>
          <option value="ollama">ollama</option>
          <option value="openai">openai-compatible</option>
        </select>
        <input
          value={model}
          onChange={(e) => setModel(e.target.value)}
          placeholder="qwen2.5vl:7b / gpt-4o-mini"
          className="min-w-[160px] flex-1 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <input
          value={baseUrl}
          onChange={(e) => setBaseUrl(e.target.value)}
          placeholder="Optional OpenAI baseUrl"
          className="min-w-[160px] flex-1 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <button
          type="button"
          onClick={() => void save()}
          className="rounded-md bg-white/[0.1] px-2.5 py-1 text-[11.5px] font-medium text-white hover:bg-white/[0.18] cursor-pointer"
        >
          Save
        </button>
      </div>
      <label className="mt-2 inline-flex items-center gap-1.5 text-[11px] text-zinc-500">
        <input type="checkbox" checked={autoDetect} onChange={(e) => setAutoDetect(e.target.checked)} />
        Auto-detect local Ollama vision model when model field is empty
      </label>
    </div>
  );
}

export function HybridSandboxSection({ onToast }: { onToast: (msg: string) => void }) {
  const [mode, setMode] = useState<"local" | "docker" | "ssh" | "e2b">("local");
  const [dockerImage, setDockerImage] = useState("alpine:3.20");
  const [dockerNetwork, setDockerNetwork] = useState<"none" | "bridge">("none");
  const [sshHostId, setSshHostId] = useState("");
  const [e2bTemplate, setE2bTemplate] = useState("base");
  const [health, setHealth] = useState<{ healthy?: boolean; detail?: string } | null>(null);

  const loadHealth = async () => {
    try {
      const r = await fetch("/api/agent/sandbox/health");
      if (r.ok) {
        const d = await r.json();
        setHealth(d.health || null);
      }
    } catch { /* ignore */ }
  };

  useEffect(() => {
    fetch("/api/agent/sandbox/config")
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.config) {
          setMode(d.config.mode || "local");
          setDockerImage(d.config.dockerImage || "alpine:3.20");
          setDockerNetwork(d.config.dockerNetwork || "none");
          setSshHostId(d.config.sshHostId || "");
          setE2bTemplate(d.config.e2bTemplate || "base");
        }
      })
      .catch(() => {});
    void loadHealth();
  }, []);

  const save = async () => {
    const r = await fetch("/api/agent/sandbox/config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        config: { mode, dockerImage: dockerImage.trim(), dockerNetwork, sshHostId: sshHostId.trim(), e2bTemplate: e2bTemplate.trim() },
      }),
    });
    if (r.ok) {
      onToast(`Sandbox mode set to ${mode}`);
      await loadHealth();
    }
  };

  return (
    <div className="mt-5 border-t border-white/[0.08] pt-4">
      <div className="flex items-center justify-between">
        <div className="setting-section-title flex items-center gap-1.5">
          <Box size={13} /> Hybrid Sandbox Runtime (Local / Docker / SSH / E2B)
        </div>
        {health && (
          <span className={`font-mono text-[10px] ${health.healthy ? "text-emerald-400" : "text-amber-300"}`}>
            {health.healthy ? "● Ready" : "○ Check setup"}
          </span>
        )}
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-2 text-[12px]">
        <select
          value={mode}
          onChange={(e) => setMode(e.target.value as "local" | "docker" | "ssh" | "e2b")}
          className="rounded-md border border-white/[0.1] bg-[#141418] px-2 py-1 text-zinc-200 outline-none"
        >
          <option value="local">local</option>
          <option value="docker">docker</option>
          <option value="ssh">ssh</option>
          <option value="e2b">e2b</option>
        </select>
        {mode === "docker" && (
          <>
            <input
              value={dockerImage}
              onChange={(e) => setDockerImage(e.target.value)}
              placeholder="alpine:3.20"
              className="w-36 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 font-mono text-zinc-100 outline-none"
            />
            <select
              value={dockerNetwork}
              onChange={(e) => setDockerNetwork(e.target.value as "none" | "bridge")}
              className="rounded-md border border-white/[0.1] bg-[#141418] px-2 py-1 text-zinc-200 outline-none"
            >
              <option value="none">network: none</option>
              <option value="bridge">network: bridge</option>
            </select>
          </>
        )}
        {mode === "ssh" && (
          <input
            value={sshHostId}
            onChange={(e) => setSshHostId(e.target.value)}
            placeholder="SSH host ID"
            className="w-40 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 font-mono text-zinc-100 outline-none"
          />
        )}
        {mode === "e2b" && (
          <input
            value={e2bTemplate}
            onChange={(e) => setE2bTemplate(e.target.value)}
            placeholder="base"
            className="w-36 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 font-mono text-zinc-100 outline-none"
          />
        )}
        <button
          type="button"
          onClick={() => void save()}
          className="rounded-md bg-white/[0.1] px-2.5 py-1 text-[11.5px] font-medium text-white hover:bg-white/[0.18] cursor-pointer"
        >
          Apply
        </button>
      </div>
      {health?.detail && <div className="mt-1 font-mono text-[10px] text-zinc-500">{health.detail}</div>}
    </div>
  );
}

type SavedLoginRow = {
  id: string;
  label: string;
  allowedOrigins: string[];
  authType: string;
  maskedPreview: string;
};

export function SavedLoginsSection({ onToast }: { onToast: (msg: string) => void }) {
  const [logins, setLogins] = useState<SavedLoginRow[]>([]);
  const [label, setLabel] = useState("");
  const [origin, setOrigin] = useState("");
  const [authType, setAuthType] = useState<"bearer" | "cookie" | "basic" | "header">("bearer");
  const [secret, setSecret] = useState("");

  const load = async () => {
    try {
      const r = await fetch("/api/agent/saved-logins");
      if (r.ok) {
        const d = await r.json();
        if (Array.isArray(d.logins)) setLogins(d.logins);
      }
    } catch { /* ignore */ }
  };

  useEffect(() => {
    void load();
  }, []);

  const add = async () => {
    if (!label.trim() || !origin.trim() || !secret.trim()) return;
    const r = await fetch("/api/agent/saved-logins", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        label: label.trim(),
        allowedOrigins: [origin.trim()],
        authType,
        secret: secret.trim(),
      }),
    });
    if (r.ok) {
      setLabel("");
      setOrigin("");
      setSecret("");
      onToast("Origin-locked login saved (encrypted)");
      await load();
    } else {
      const d = await r.json().catch(() => ({}));
      onToast(String(d.error || "Failed to save login"));
    }
  };

  const remove = async (id: string) => {
    await fetch(`/api/agent/saved-logins?id=${encodeURIComponent(id)}`, { method: "DELETE" });
    await load();
  };

  return (
    <div className="mt-5 border-t border-white/[0.08] pt-4">
      <div className="setting-section-title flex items-center gap-1.5">
        <Lock size={13} /> Saved Logins Vault (Origin-Locked &amp; Auto-Redacted)
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-2 text-[12px]">
        <input
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          placeholder="Staging API"
          className="w-28 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <input
          value={origin}
          onChange={(e) => setOrigin(e.target.value)}
          placeholder="https://api.example.com"
          className="min-w-[160px] flex-1 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 font-mono text-zinc-100 outline-none"
        />
        <select
          value={authType}
          onChange={(e) => setAuthType(e.target.value as "bearer" | "cookie" | "basic" | "header")}
          className="rounded-md border border-white/[0.1] bg-[#141418] px-2 py-1 text-zinc-200 outline-none"
        >
          <option value="bearer">bearer</option>
          <option value="cookie">cookie</option>
          <option value="header">header</option>
          <option value="basic">basic</option>
        </select>
        <input
          type="password"
          value={secret}
          onChange={(e) => setSecret(e.target.value)}
          placeholder="Token / Cookie"
          className="w-36 rounded-md border border-white/[0.1] bg-white/[0.03] px-2 py-1 text-zinc-100 outline-none"
        />
        <button
          type="button"
          onClick={() => void add()}
          className="inline-flex items-center gap-1 rounded-md bg-white/[0.1] px-2.5 py-1 text-[11.5px] font-medium text-white hover:bg-white/[0.18] cursor-pointer"
        >
          <Plus size={12} /> Save
        </button>
      </div>
      <div className="mt-2 divide-y divide-white/[0.05] text-[12px]">
        {logins.map((l) => (
          <div key={l.id} className="flex items-center justify-between gap-2 py-1.5">
            <div className="min-w-0">
              <span className="font-medium text-zinc-100">{l.label}</span>
              <span className="ml-2 font-mono text-[10px] text-zinc-500">
                {l.authType} · {l.allowedOrigins.join(", ")} · {l.maskedPreview}
              </span>
            </div>
            <button
              type="button"
              onClick={() => void remove(l.id)}
              className="border-0 bg-transparent text-zinc-500 hover:text-red-300 cursor-pointer"
            >
              <Trash2 size={12} />
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}
