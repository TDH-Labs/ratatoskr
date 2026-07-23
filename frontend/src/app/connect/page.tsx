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
 * accepted (same-origin remote-control mode, no base_url). A non-empty
 * base_url must be a valid http(s) URL — rejecting the whole payload
 * otherwise — so a crafted QR can't smuggle in a javascript:/data:/file:
 * scheme via a field the app later persists and displays. */
function parsePairingPayload(text: string): PairingPayload | null {
  try {
    const obj = JSON.parse(text);
    if (typeof obj?.token === 'string') {
      const base_url = typeof obj.base_url === 'string' ? obj.base_url : '';
      if (base_url && !isAcceptablePairingTarget(base_url)) return null;
      return { base_url, token: obj.token };
    }
  } catch {
    // Not JSON.
  }
  if (text.startsWith('rk_')) return { base_url: '', token: text };
  return null;
}

/** True for a Yggdrasil mesh address literal (0200::/7 — first 16-bit group in
 * 0x0200..0x03ff). URL.hostname strips the brackets from an IPv6 literal. */
function isMeshHost(hostname: string): boolean {
  const h = hostname.toLowerCase();
  if (!h.includes(':')) return false;
  const first = h.split(':')[0];
  if (!first) return false; // "::1" and friends
  const group = parseInt(first, 16);
  return !Number.isNaN(group) && group >= 0x0200 && group <= 0x03ff;
}

/** True for an address that can't leave the local network. */
function isLocalHost(hostname: string): boolean {
  const h = hostname.toLowerCase();
  if (h === 'localhost' || h === '127.0.0.1' || h === '::1') return true;
  if (/^10\./.test(h) || /^192\.168\./.test(h)) return true;
  if (/^172\.(1[6-9]|2\d|3[01])\./.test(h)) return true;
  return /^(fe80|fc|fd)/.test(h); // link-local / unique-local IPv6
}

/** Whether a pairing payload's base_url is somewhere we're willing to send an
 * admin bearer token.
 *
 * Scheme validation alone (the previous isHttpUrl) blocked javascript:/data:/
 * file: smuggling but still accepted `http://evil.example` — so a crafted QR
 * could point the dashboard at an attacker's host and the very next request
 * would ship the token there in cleartext, while the user believed they were
 * administering their own node.
 *
 * https is fine anywhere. Cleartext http is allowed only where it cannot be
 * read off the wire by a stranger: a mesh address (Yggdrasil encrypts at L3,
 * and this is the normal pairing target) or a loopback/private-LAN address
 * (the documented same-LAN flow). Cleartext to a public host is refused. */
function isAcceptablePairingTarget(value: string): boolean {
  try {
    const u = new URL(value);
    if (u.protocol === 'https:') return true;
    if (u.protocol !== 'http:') return false;
    return isMeshHost(u.hostname) || isLocalHost(u.hostname);
  } catch {
    return false;
  }
}

/** The host to show in the explicit "you are about to connect to X"
 * confirmation line — null when baseUrl isn't a parseable http(s) URL
 * (including empty, meaning "this device"). */
function targetHost(baseUrl: string): string | null {
  if (!baseUrl) return null;
  try {
    return new URL(baseUrl).host;
  } catch {
    return null;
  }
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
    if (baseUrl && !isAcceptablePairingTarget(baseUrl)) {
      setStatus('error');
      setError(
        'Node URL must be https://, or http:// to a mesh (200::/7) or local address — ' +
          'an admin token must never be sent in cleartext to a public host'
      );
      return;
    }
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

          <p className="text-xs text-slate-600 bg-slate-50 border border-slate-200 rounded-lg px-3 py-2">
            {targetHost(baseUrl) ? (
              <>
                Connecting to <span className="font-mono font-medium">{targetHost(baseUrl)}</span>
              </>
            ) : baseUrl ? (
              <span className="text-red-600">Not a valid http:// or https:// URL</span>
            ) : (
              'Connecting to this device'
            )}
          </p>

          <button
            onClick={handleConnect}
            disabled={!token || status === 'testing' || (!!baseUrl && !targetHost(baseUrl))}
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
