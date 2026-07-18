'use client';

import { useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import { Link2, Loader2, Check, X, Wifi } from 'lucide-react';
import { getRemoteConfig, setRemoteConfig, getStatus } from '@/lib/api';
import QRScanInput from '@/components/QRScanInput';

interface PairingPayload {
  base_url: string;
  token: string;
}

/** Parses a pairing QR's payload — {"base_url":"...","token":"rk_..."} — from
 * either a decoded QR string or pasted text. A bare "rk_..." token is also
 * accepted (same-origin remote-control mode, no base_url). */
function parsePairingPayload(text: string): PairingPayload | null {
  try {
    const obj = JSON.parse(text);
    if (typeof obj?.token === 'string') {
      return { base_url: typeof obj.base_url === 'string' ? obj.base_url : '', token: obj.token };
    }
  } catch {
    // Not JSON.
  }
  if (text.startsWith('rk_')) return { base_url: '', token: text };
  return null;
}

export default function ConnectPage() {
  const router = useRouter();
  const [current, setCurrent] = useState({ baseUrl: '', token: '' });
  const [baseUrl, setBaseUrl] = useState('');
  const [token, setToken] = useState('');
  const [status, setStatus] = useState<'idle' | 'testing' | 'error' | 'success'>('idle');
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setCurrent(getRemoteConfig());
  }, []);

  const handleDecode = (text: string) => {
    const parsed = parsePairingPayload(text);
    if (parsed) {
      setBaseUrl(parsed.base_url);
      setToken(parsed.token);
    }
  };

  const handleConnect = async () => {
    setStatus('testing');
    setError(null);
    const previous = getRemoteConfig();
    setRemoteConfig(baseUrl, token);
    try {
      // Confirms the node is reachable at this URL. It does not by itself prove
      // the token is valid — an admin action will 401 immediately if it isn't.
      await getStatus();
      setStatus('success');
      setCurrent(getRemoteConfig());
      setTimeout(() => router.push('/'), 700);
    } catch (err) {
      setRemoteConfig(previous.baseUrl, previous.token); // don't leave the app pointed at a dead config
      setStatus('error');
      setError(err instanceof Error ? err.message : 'Could not reach that node');
    }
  };

  const handleDisconnect = () => {
    setRemoteConfig('', '');
    setCurrent({ baseUrl: '', token: '' });
    setBaseUrl('');
    setToken('');
    setStatus('idle');
    setError(null);
  };

  const isRemote = !!current.baseUrl;

  return (
    <div className="min-h-screen bg-slate-50">
      <div className="max-w-2xl mx-auto p-8">
        <div className="mb-8">
          <h1 className="text-3xl font-light text-slate-900 mb-2">Connect to a Node</h1>
          <p className="text-slate-600">
            Point this dashboard at a different node over the mesh, using a pairing
            token issued from that node&apos;s Settings → Remote Admin Devices.
          </p>
        </div>

        {isRemote && (
          <div className="mb-6 bg-emerald-50 border border-emerald-200 rounded-lg p-4 flex items-center justify-between gap-3">
            <div className="flex items-center gap-3 min-w-0">
              <Wifi className="w-5 h-5 text-emerald-600 flex-shrink-0" />
              <div className="min-w-0">
                <p className="text-sm font-medium text-emerald-900">Connected to a remote node</p>
                <p className="text-xs font-mono text-emerald-700 truncate">{current.baseUrl}</p>
              </div>
            </div>
            <button
              onClick={handleDisconnect}
              className="text-sm text-emerald-700 hover:text-emerald-900 underline flex-shrink-0"
            >
              Disconnect
            </button>
          </div>
        )}

        {error && (
          <div className="mb-6 p-4 bg-red-50 border border-red-200 rounded-lg flex items-start gap-2">
            <X className="w-5 h-5 text-red-500 flex-shrink-0 mt-0.5" />
            <p className="text-sm text-red-700">{error}</p>
          </div>
        )}

        <div className="bg-white border border-slate-200 rounded-lg p-6 shadow-sm space-y-5">
          <div>
            <h2 className="text-sm font-medium text-slate-900 mb-2">Pairing QR or token</h2>
            <QRScanInput
              onDecode={handleDecode}
              pastePlaceholder='{"base_url":"http://[200:...]:8080","token":"rk_..."}'
            />
          </div>

          <div className="border-t border-slate-200 pt-5 space-y-3">
            <h2 className="text-sm font-medium text-slate-900">Or enter it manually</h2>
            <input
              type="text"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder="Node URL, e.g. http://[200:...]:8080 — leave blank if you're already viewing this node"
              className="w-full px-3 py-2 border border-slate-300 rounded-lg font-mono text-xs focus:outline-none focus:ring-2 focus:ring-emerald-500"
            />
            <input
              type="text"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="Pairing token (rk_...)"
              className="w-full px-3 py-2 border border-slate-300 rounded-lg font-mono text-xs focus:outline-none focus:ring-2 focus:ring-emerald-500"
            />
          </div>

          <button
            onClick={handleConnect}
            disabled={!token || status === 'testing'}
            className="w-full bg-emerald-500 hover:bg-emerald-600 disabled:bg-emerald-300 text-white font-medium py-2.5 px-4 rounded-lg flex items-center justify-center gap-2"
          >
            {status === 'testing' ? (
              <Loader2 className="w-4 h-4 animate-spin" />
            ) : status === 'success' ? (
              <Check className="w-4 h-4" />
            ) : (
              <Link2 className="w-4 h-4" />
            )}
            {status === 'testing' ? 'Connecting…' : status === 'success' ? 'Connected' : 'Connect'}
          </button>
          <p className="text-xs text-slate-500">
            Leave the node URL blank to attach the token to <em>this</em> node — use that
            when you navigated here directly at the target node&apos;s own mesh address.
            Fill it in to control a different node from wherever this app is running.
          </p>
        </div>
      </div>
    </div>
  );
}
