import { useEffect, useState } from "react";
import { Copy, Download, KeyRound, Plug, Plus, RefreshCw, Server, Stethoscope, Trash2 } from "lucide-react";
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
