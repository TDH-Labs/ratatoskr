'use client';

import { useEffect, useState, useCallback } from 'react';
import {
  Crown,
  ShieldCheck,
  Lock,
  Loader2,
  Copy,
  Check,
  UserPlus,
  UserCheck,
  UserX,
  RefreshCw,
  LogOut,
  Network as NetworkIcon,
} from 'lucide-react';
import {
  getNetwork,
  createNetwork,
  getNetworkInvite,
  joinNetwork,
  approveDevice,
  denyDevice,
  revokeDevice,
  syncNetwork,
  setEnforcement,
  setPrivateMode,
  leaveNetwork,
  type NetworkStatus,
  type NetworkInvite,
} from '@/lib/api';

export default function NetworkPage() {
  const [status, setStatus] = useState<NetworkStatus | null>(null);
  const [invite, setInvite] = useState<NetworkInvite | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);

  // form fields
  const [createName, setCreateName] = useState('');
  const [joinId, setJoinId] = useState('');
  const [joinOwner, setJoinOwner] = useState('');
  const [joinName, setJoinName] = useState('');

  const refresh = useCallback(async () => {
    try {
      const s = await getNetwork();
      setStatus(s);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load network');
    }
  }, []);

  useEffect(() => {
    refresh();
    const interval = setInterval(refresh, 5000);
    return () => clearInterval(interval);
  }, [refresh]);

  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Action failed');
    } finally {
      setBusy(false);
    }
  };

  const loadInvite = async () => {
    try {
      setInvite(await getNetworkInvite());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load invite');
    }
  };

  const copyInvite = () => {
    if (!invite) return;
    navigator.clipboard.writeText(
      JSON.stringify({ network_id: invite.network_id, owner_address: invite.owner_address })
    );
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  useEffect(() => {
    if (status?.role === 'owner' && !invite) loadInvite();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [status?.role]);

  const role = status?.role ?? 'none';

  return (
    <div className="min-h-screen bg-slate-50">
      <div className="max-w-4xl mx-auto p-8">
        <div className="mb-8">
          <h1 className="text-3xl font-light text-slate-900 mb-2">Network</h1>
          <p className="text-slate-600">
            A sovereign network with no central account. The first device owns it;
            others join with the owner&apos;s approval.
          </p>
        </div>

        {error && (
          <div className="mb-6 p-4 bg-red-50 border border-red-200 rounded-lg">
            <p className="text-sm text-red-700">{error}</p>
          </div>
        )}

        {/* ---------------- No network yet ---------------- */}
        {role === 'none' && (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
            {/* Create */}
            <div className="bg-white border border-slate-200 rounded-lg p-6 shadow-sm">
              <div className="flex items-center space-x-2 mb-3">
                <Crown className="w-5 h-5 text-emerald-500" />
                <h2 className="text-lg font-medium text-slate-900">Create a network</h2>
              </div>
              <p className="text-sm text-slate-600 mb-4">
                Make this device the owner. You will approve devices that ask to join.
              </p>
              <input
                type="text"
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
                placeholder="This device's name"
                className="w-full mb-3 px-4 py-2 border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 text-sm"
              />
              <button
                onClick={() => run(() => createNetwork(createName || 'owner'))}
                disabled={busy}
                className="w-full bg-emerald-500 hover:bg-emerald-600 disabled:bg-emerald-300 text-white font-medium py-2 px-4 rounded-lg transition-colors flex items-center justify-center space-x-2"
              >
                {busy ? <Loader2 className="w-4 h-4 animate-spin" /> : <Crown className="w-4 h-4" />}
                <span>Create &amp; Own</span>
              </button>
            </div>

            {/* Join */}
            <div className="bg-white border border-slate-200 rounded-lg p-6 shadow-sm">
              <div className="flex items-center space-x-2 mb-3">
                <UserPlus className="w-5 h-5 text-slate-500" />
                <h2 className="text-lg font-medium text-slate-900">Join a network</h2>
              </div>
              <p className="text-sm text-slate-600 mb-4">
                Paste an invite from the owner. They will see your request and approve it.
              </p>
              <input
                type="text"
                value={joinName}
                onChange={(e) => setJoinName(e.target.value)}
                placeholder="This device's name"
                className="w-full mb-2 px-4 py-2 border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 text-sm"
              />
              <input
                type="text"
                value={joinId}
                onChange={(e) => setJoinId(e.target.value)}
                placeholder="Network ID"
                className="w-full mb-2 px-4 py-2 border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 font-mono text-xs"
              />
              <input
                type="text"
                value={joinOwner}
                onChange={(e) => setJoinOwner(e.target.value)}
                placeholder="Owner address (200:…)"
                className="w-full mb-3 px-4 py-2 border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 font-mono text-xs"
              />
              <button
                onClick={() => run(() => joinNetwork(joinId.trim(), joinOwner.trim(), joinName || 'device'))}
                disabled={busy || !joinId.trim() || !joinOwner.trim()}
                className="w-full bg-slate-100 hover:bg-slate-200 disabled:opacity-50 text-slate-700 font-medium py-2 px-4 rounded-lg transition-colors flex items-center justify-center space-x-2"
              >
                {busy ? <Loader2 className="w-4 h-4 animate-spin" /> : <UserPlus className="w-4 h-4" />}
                <span>Request to Join</span>
              </button>
            </div>
          </div>
        )}

        {/* ---------------- In a network ---------------- */}
        {role !== 'none' && status && (
          <div className="space-y-6">
            {/* Identity card */}
            <div className="bg-white border border-slate-200 rounded-lg p-6 shadow-sm">
              <div className="flex items-center justify-between mb-4">
                <div className="flex items-center space-x-2">
                  {role === 'owner' ? (
                    <Crown className="w-5 h-5 text-emerald-500" />
                  ) : (
                    <NetworkIcon className="w-5 h-5 text-emerald-500" />
                  )}
                  <h2 className="text-lg font-medium text-slate-900">
                    {role === 'owner' ? 'You own this network' : 'Member of network'}
                  </h2>
                </div>
                <button
                  onClick={() => {
                    if (window.confirm('Leave this network and disable enforcement?')) {
                      run(() => leaveNetwork());
                    }
                  }}
                  className="text-sm text-slate-400 hover:text-red-500 flex items-center space-x-1"
                >
                  <LogOut className="w-4 h-4" />
                  <span>Leave</span>
                </button>
              </div>
              <div className="text-xs text-slate-500">Fingerprint</div>
              <div className="font-mono text-sm text-slate-900 mb-2">{status.fingerprint}</div>
              <div className="text-xs text-slate-500">
                {status.member_count} member{status.member_count !== 1 ? 's' : ''} · roster v{status.roster_version}
              </div>

              {role === 'member' && (
                <div className="mt-4 flex items-center space-x-3">
                  <button
                    onClick={() => run(() => syncNetwork())}
                    disabled={busy}
                    className="bg-emerald-500 hover:bg-emerald-600 text-white text-sm font-medium py-2 px-4 rounded-lg flex items-center space-x-2"
                  >
                    {busy ? <Loader2 className="w-4 h-4 animate-spin" /> : <RefreshCw className="w-4 h-4" />}
                    <span>Sync roster</span>
                  </button>
                  {status.joined_pending && (
                    <span className="text-xs text-amber-600">
                      Awaiting owner approval — sync after they approve you.
                    </span>
                  )}
                </div>
              )}
            </div>

            {/* Owner: invite */}
            {role === 'owner' && invite && (
              <div className="bg-white border border-slate-200 rounded-lg p-6 shadow-sm">
                <h3 className="text-sm font-medium text-slate-900 mb-2">Invite</h3>
                <p className="text-xs text-slate-500 mb-3">
                  Share this with a device so it can request to join.
                </p>
                <div className="flex items-center space-x-2">
                  <code className="flex-1 px-3 py-2 bg-slate-50 border border-slate-200 rounded-lg font-mono text-xs text-slate-700 truncate">
                    {invite.network_id}
                  </code>
                  <button
                    onClick={copyInvite}
                    className="p-2 bg-emerald-500 hover:bg-emerald-600 text-white rounded-lg"
                    title="Copy invite"
                  >
                    {copied ? <Check className="w-4 h-4" /> : <Copy className="w-4 h-4" />}
                  </button>
                </div>
                <div className="text-xs text-slate-500 mt-2">
                  Owner address: <span className="font-mono">{invite.owner_address}</span>
                </div>
              </div>
            )}

            {/* Owner: pending requests */}
            {role === 'owner' && status.pending && status.pending.length > 0 && (
              <div className="bg-white border border-amber-200 rounded-lg shadow-sm">
                <div className="px-6 py-3 border-b border-amber-200 bg-amber-50">
                  <h3 className="text-sm font-medium text-amber-900">
                    Pending requests ({status.pending.length})
                  </h3>
                </div>
                <div className="divide-y divide-slate-200">
                  {status.pending.map((p) => (
                    <div key={p.node_key} className="px-6 py-3 flex items-center justify-between">
                      <div className="min-w-0">
                        <p className="font-medium text-slate-900">{p.name}</p>
                        <p className="font-mono text-xs text-slate-500 truncate">{p.ygg_address}</p>
                      </div>
                      <div className="flex items-center space-x-2">
                        <button
                          onClick={() => run(() => approveDevice(p.node_key))}
                          disabled={busy}
                          className="bg-emerald-500 hover:bg-emerald-600 text-white text-sm py-1.5 px-3 rounded-lg flex items-center space-x-1"
                        >
                          <UserCheck className="w-4 h-4" />
                          <span>Approve</span>
                        </button>
                        <button
                          onClick={() => run(() => denyDevice(p.node_key))}
                          disabled={busy}
                          className="text-slate-400 hover:text-red-500 p-1.5"
                          title="Deny"
                        >
                          <UserX className="w-4 h-4" />
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Member list */}
            <div className="bg-white border border-slate-200 rounded-lg shadow-sm">
              <div className="px-6 py-3 border-b border-slate-200">
                <h3 className="text-sm font-medium text-slate-900">Members</h3>
              </div>
              <div className="divide-y divide-slate-200">
                {status.members.map((m) => (
                  <div key={m.node_key} className="px-6 py-3 flex items-center justify-between">
                    <div className="flex items-center space-x-3 min-w-0">
                      {m.role === 'owner' && <Crown className="w-4 h-4 text-emerald-500 flex-shrink-0" />}
                      <div className="min-w-0">
                        <p className="font-medium text-slate-900 truncate">{m.name}</p>
                        <p className="font-mono text-xs text-slate-500 truncate">{m.ygg_address}</p>
                      </div>
                    </div>
                    {role === 'owner' && m.role !== 'owner' && (
                      <button
                        onClick={() => {
                          if (window.confirm(`Revoke "${m.name}" from the network?`)) {
                            run(() => revokeDevice(m.node_key));
                          }
                        }}
                        className="text-slate-400 hover:text-red-500 text-sm"
                      >
                        Revoke
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </div>

            {/* Enforcement + private mode */}
            <div className="bg-white border border-slate-200 rounded-lg p-6 shadow-sm space-y-5">
              <Toggle
                icon={<ShieldCheck className="w-5 h-5 text-emerald-500" />}
                title="Enforce membership"
                desc="Default-deny firewall on the mesh interface: only members can reach this node. Immediate; no restart."
                checked={status.firewall.enforced}
                busy={busy}
                onChange={(v) => run(() => setEnforcement(v))}
              />
              <div className="border-t border-slate-100" />
              <Toggle
                icon={<Lock className="w-5 h-5 text-slate-600" />}
                title="Private network mode"
                desc="Closed enclave: drop public peers and lock peering to member keys. Applies on node restart."
                checked={!!status.private_mode}
                busy={busy}
                onChange={(v) => run(() => setPrivateMode(v))}
              />
              {!status.firewall.enforced && status.private_mode && (
                <p className="text-xs text-amber-600">
                  Private mode locks peering, but enable enforcement for immediate traffic filtering.
                </p>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

function Toggle({
  icon,
  title,
  desc,
  checked,
  busy,
  onChange,
}: {
  icon: React.ReactNode;
  title: string;
  desc: string;
  checked: boolean;
  busy: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <div className="flex items-center justify-between">
      <div className="flex items-start space-x-3 pr-4">
        <div className="mt-0.5">{icon}</div>
        <div>
          <h3 className="font-medium text-slate-900">{title}</h3>
          <p className="text-sm text-slate-600">{desc}</p>
        </div>
      </div>
      <button
        onClick={() => onChange(!checked)}
        disabled={busy}
        className={`relative inline-flex h-7 w-12 flex-shrink-0 items-center rounded-full transition-colors disabled:opacity-50 ${
          checked ? 'bg-emerald-500' : 'bg-slate-300'
        }`}
      >
        <span
          className={`inline-block h-5 w-5 transform rounded-full bg-white shadow transition-transform ${
            checked ? 'translate-x-6' : 'translate-x-1'
          }`}
        />
      </button>
    </div>
  );
}
