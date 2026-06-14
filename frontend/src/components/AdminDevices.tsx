'use client';

import { useEffect, useState } from 'react';
import {
  Smartphone,
  Plus,
  Trash2,
  Copy,
  Check,
  X,
  Loader2,
  ShieldCheck,
} from 'lucide-react';
import {
  listAdminDevices,
  addAdminDevice,
  revokeAdminDevice,
  type AdminDevice,
  type AdminDeviceCreated,
} from '@/lib/api';

/**
 * Manage remote-admin devices: authorize a phone to drive this node over the
 * mesh, and revoke access. Enrollment is loopback-only, so this card only works
 * from the node's own UI.
 */
export default function AdminDevices() {
  const [devices, setDevices] = useState<AdminDevice[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [name, setName] = useState('');
  const [address, setAddress] = useState('');
  const [creating, setCreating] = useState(false);

  // The just-issued credential, shown exactly once.
  const [issued, setIssued] = useState<AdminDeviceCreated | null>(null);
  const [copied, setCopied] = useState(false);

  const load = async () => {
    try {
      const { devices } = await listAdminDevices();
      setDevices(devices);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load devices');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const handleAuthorize = async () => {
    setCreating(true);
    setError(null);
    try {
      const result = await addAdminDevice(name.trim() || 'device', address.trim() || undefined);
      setIssued(result);
      setName('');
      setAddress('');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to authorize device');
    } finally {
      setCreating(false);
    }
  };

  const handleRevoke = async (id: string) => {
    setError(null);
    try {
      await revokeAdminDevice(id);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to revoke device');
    }
  };

  const copyToken = async () => {
    if (!issued) return;
    try {
      await navigator.clipboard.writeText(issued.token);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      /* clipboard may be unavailable; the token is still visible to copy manually */
    }
  };

  return (
    <div className="mt-6 bg-white border border-slate-200 rounded-lg shadow-sm overflow-hidden">
      {/* Header */}
      <div className="bg-gradient-to-r from-slate-50 to-slate-100 px-6 py-4 border-b border-slate-200">
        <div className="flex items-center space-x-3">
          <Smartphone className="w-6 h-6 text-slate-600" />
          <div>
            <h2 className="text-xl font-medium text-slate-900">Remote Admin Devices</h2>
            <p className="text-sm text-slate-600 mt-1">
              Authorize a phone to manage this node over the mesh. Pairing is done here,
              on the node itself.
            </p>
          </div>
        </div>
      </div>

      <div className="p-6">
        {error && (
          <div className="mb-6 p-4 bg-red-50 border border-red-200 rounded-lg flex items-start space-x-3">
            <X className="w-5 h-5 text-red-500 flex-shrink-0 mt-0.5" />
            <p className="text-sm text-red-700">{error}</p>
          </div>
        )}

        {/* Issued credential (shown once) */}
        {issued && (
          <div className="mb-6 p-4 bg-emerald-50 border border-emerald-200 rounded-lg">
            <div className="flex items-start space-x-3">
              <ShieldCheck className="w-5 h-5 text-emerald-600 flex-shrink-0 mt-0.5" />
              <div className="flex-1 min-w-0">
                <h4 className="text-sm font-medium text-emerald-900 mb-1">
                  Device authorized — copy this token now
                </h4>
                <p className="text-xs text-emerald-800 mb-3">{issued.note}</p>

                <div className="flex items-center gap-2 mb-3">
                  <code className="flex-1 text-xs bg-white border border-emerald-200 rounded px-2 py-1.5 font-mono break-all">
                    {issued.token}
                  </code>
                  <button
                    onClick={copyToken}
                    className="flex items-center gap-1 text-xs px-2 py-1.5 rounded bg-emerald-600 text-white hover:bg-emerald-700"
                  >
                    {copied ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
                    {copied ? 'Copied' : 'Copy'}
                  </button>
                </div>

                {issued.base_url && (
                  <p className="text-xs text-emerald-800 mb-3 break-all">
                    Node URL: <code className="font-mono">{issued.base_url}</code>
                  </p>
                )}

                {issued.pairing_qr && (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={issued.pairing_qr}
                    alt="Pairing QR code"
                    className="w-40 h-40 border border-emerald-200 rounded bg-white"
                  />
                )}

                <button
                  onClick={() => setIssued(null)}
                  className="block mt-3 text-xs text-emerald-700 underline"
                >
                  Done — hide this token
                </button>
              </div>
            </div>
          </div>
        )}

        {/* Authorize form */}
        <div className="mb-6 pb-6 border-b border-slate-200">
          <h3 className="text-sm font-medium text-slate-900 mb-3">Authorize a device</h3>
          <div className="flex flex-col sm:flex-row gap-3">
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Device name (e.g. Adam's phone)"
              className="flex-1 px-3 py-2 text-sm border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500"
            />
            <input
              type="text"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
              placeholder="Yggdrasil address (optional)"
              className="flex-1 px-3 py-2 text-sm border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 font-mono"
            />
            <button
              onClick={handleAuthorize}
              disabled={creating}
              className="flex items-center justify-center gap-2 px-4 py-2 text-sm rounded-lg bg-emerald-500 text-white hover:bg-emerald-600 disabled:opacity-50"
            >
              {creating ? <Loader2 className="w-4 h-4 animate-spin" /> : <Plus className="w-4 h-4" />}
              Authorize
            </button>
          </div>
          <p className="text-xs text-slate-500 mt-2">
            Leave the address blank for claim-on-first-use (the token binds to the first
            mesh address that uses it, within 10 minutes). Providing the address binds it
            immediately, which is stronger.
          </p>
        </div>

        {/* Device list */}
        <h3 className="text-sm font-medium text-slate-900 mb-3">Authorized devices</h3>
        {loading ? (
          <div className="flex items-center gap-2 text-sm text-slate-500">
            <Loader2 className="w-4 h-4 animate-spin" /> Loading…
          </div>
        ) : devices.length === 0 ? (
          <p className="text-sm text-slate-400">No remote admin devices yet.</p>
        ) : (
          <ul className="divide-y divide-slate-100">
            {devices.map((d) => (
              <li key={d.id} className="flex items-center justify-between py-3">
                <div className="min-w-0">
                  <p className="text-sm font-medium text-slate-800">{d.name}</p>
                  <p className="text-xs text-slate-500 font-mono break-all">
                    {d.bound_address || (
                      <span className="text-amber-600">unclaimed — awaiting first use</span>
                    )}
                  </p>
                  <p className="text-xs text-slate-400">
                    {d.last_seen ? `Last seen ${d.last_seen}` : 'Never used'}
                    {d.expires ? ` · expires ${d.expires}` : ''}
                  </p>
                </div>
                <button
                  onClick={() => handleRevoke(d.id)}
                  className="flex items-center gap-1 text-xs px-2 py-1.5 rounded text-red-600 hover:bg-red-50"
                >
                  <Trash2 className="w-3.5 h-3.5" /> Revoke
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
