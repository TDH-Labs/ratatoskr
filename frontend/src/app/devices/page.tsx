'use client';

import { useEffect, useState, useCallback } from 'react';
import {
  Plus,
  Trash2,
  Copy,
  Check,
  Loader2,
  RefreshCw,
  Globe,
  MonitorSmartphone,
  Info,
} from 'lucide-react';
import {
  getDevices,
  addDevice,
  removeDevice,
  getHostsExport,
  getClientExit,
  setClientExit,
  type Device,
  type ClientExitStatus,
} from '@/lib/api';

export default function DevicesPage() {
  const [devices, setDevices] = useState<Device[]>([]);
  const [clientExit, setClientExitState] = useState<ClientExitStatus | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lastUpdate, setLastUpdate] = useState<Date>(new Date());

  // Add form
  const [name, setName] = useState('');
  const [address, setAddress] = useState('');
  const [notes, setNotes] = useState('');
  const [isAdding, setIsAdding] = useState(false);

  // Hosts export
  const [copied, setCopied] = useState(false);

  // Exit node in-flight address
  const [exitBusy, setExitBusy] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    try {
      const [devicesData, exitData] = await Promise.all([
        getDevices(true),
        getClientExit(),
      ]);
      setDevices(devicesData.devices);
      setClientExitState(exitData);
      setError(null);
      setLastUpdate(new Date());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load devices');
    } finally {
      setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    refresh();
    const interval = setInterval(refresh, 5000);
    return () => clearInterval(interval);
  }, [refresh]);

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !address.trim()) return;
    setIsAdding(true);
    setError(null);
    try {
      await addDevice(name.trim(), address.trim(), notes.trim());
      setName('');
      setAddress('');
      setNotes('');
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add device');
    } finally {
      setIsAdding(false);
    }
  };

  const handleRemove = async (device: Device) => {
    if (!window.confirm(`Remove "${device.name}" from your devices?`)) return;
    try {
      await removeDevice(device.address);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to remove device');
    }
  };

  const handleCopyHosts = async () => {
    try {
      const { hosts } = await getHostsExport();
      await navigator.clipboard.writeText(hosts);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to export hosts');
    }
  };

  const isActiveExit = (device: Device) =>
    clientExit?.enabled && clientExit.exit_address === device.address;

  const handleToggleExit = async (device: Device) => {
    setExitBusy(device.address);
    setError(null);
    try {
      if (isActiveExit(device)) {
        await setClientExit(false);
      } else {
        await setClientExit(true, device.address);
      }
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update exit node');
    } finally {
      setExitBusy(null);
    }
  };

  return (
    <div className="min-h-screen bg-slate-50">
      <div className="max-w-5xl mx-auto p-8">
        {/* Header */}
        <div className="mb-8 flex items-start justify-between">
          <div>
            <h1 className="text-3xl font-light text-slate-900 mb-2">My Devices</h1>
            <p className="text-slate-600">
              Your sovereign address book — name the machines you connect to. No
              central account; this list lives only on this node.
            </p>
          </div>
          <div className="flex items-center space-x-4">
            <div className="flex items-center space-x-2 text-xs text-slate-500">
              <RefreshCw className="w-3 h-3" />
              <span>Updated {lastUpdate.toLocaleTimeString()}</span>
            </div>
            <button
              onClick={handleCopyHosts}
              className="bg-white border border-slate-200 hover:bg-slate-50 text-slate-700 font-medium py-2 px-4 rounded-lg transition-colors flex items-center space-x-2"
              title="Copy /etc/hosts entries for friendly name resolution"
            >
              {copied ? (
                <Check className="w-4 h-4 text-emerald-500" />
              ) : (
                <Copy className="w-4 h-4" />
              )}
              <span>{copied ? 'Copied' : 'Copy hosts'}</span>
            </button>
          </div>
        </div>

        {/* Active exit-node banner */}
        {clientExit?.enabled && (
          <div className="mb-6 p-4 bg-emerald-50 border border-emerald-200 rounded-lg flex items-center space-x-3">
            <Globe className="w-5 h-5 text-emerald-600 flex-shrink-0" />
            <p className="text-sm text-emerald-800">
              Routing <code className="font-mono">{clientExit.prefix}</code> through{' '}
              <span className="font-mono">{clientExit.exit_address}</span>
            </p>
          </div>
        )}

        {/* Error */}
        {error && (
          <div className="mb-6 p-4 bg-red-50 border border-red-200 rounded-lg">
            <p className="text-sm text-red-700">{error}</p>
          </div>
        )}

        {/* Add device form */}
        <form
          onSubmit={handleAdd}
          className="bg-white border border-slate-200 rounded-lg p-6 shadow-sm mb-8"
        >
          <h2 className="text-lg font-medium text-slate-900 mb-4">Add a device</h2>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Name (e.g. laptop)"
              className="px-4 py-2 border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 focus:border-transparent text-sm"
            />
            <input
              type="text"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
              placeholder="Yggdrasil address (200:…)"
              className="px-4 py-2 border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 focus:border-transparent font-mono text-sm"
            />
            <input
              type="text"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              placeholder="Notes (optional)"
              className="px-4 py-2 border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-emerald-500 focus:border-transparent text-sm"
            />
          </div>
          <div className="mt-4 flex justify-end">
            <button
              type="submit"
              disabled={isAdding || !name.trim() || !address.trim()}
              className="bg-emerald-500 hover:bg-emerald-600 disabled:bg-emerald-300 text-white font-medium py-2 px-6 rounded-lg transition-colors flex items-center space-x-2"
            >
              {isAdding ? (
                <Loader2 className="w-4 h-4 animate-spin" />
              ) : (
                <Plus className="w-4 h-4" />
              )}
              <span>Add Device</span>
            </button>
          </div>
        </form>

        {/* Device list */}
        {isLoading ? (
          <div className="bg-white border border-slate-200 rounded-lg p-12 text-center">
            <div className="animate-pulse text-slate-400">Loading devices...</div>
          </div>
        ) : devices.length === 0 ? (
          <div className="bg-white border border-slate-200 rounded-lg p-12 text-center">
            <MonitorSmartphone className="w-12 h-12 text-slate-300 mx-auto mb-4" />
            <h3 className="text-lg font-medium text-slate-900 mb-2">No devices yet</h3>
            <p className="text-slate-600">
              Add a Yggdrasil address above to start building your device book.
            </p>
          </div>
        ) : (
          <div className="bg-white border border-slate-200 rounded-lg shadow-sm divide-y divide-slate-200">
            {devices.map((device) => (
              <div
                key={device.address}
                className="px-6 py-4 flex items-center justify-between hover:bg-slate-50 transition-colors"
              >
                <div className="flex items-center space-x-4 min-w-0">
                  {/* Online dot */}
                  <span
                    className={`w-2.5 h-2.5 rounded-full flex-shrink-0 ${
                      device.online
                        ? 'bg-emerald-500 animate-pulse'
                        : device.online === false
                        ? 'bg-slate-300'
                        : 'bg-amber-400'
                    }`}
                    title={
                      device.online
                        ? 'Online'
                        : device.online === false
                        ? 'Offline'
                        : 'Unknown'
                    }
                  />
                  <div className="min-w-0">
                    <div className="flex items-center space-x-2">
                      <p className="font-medium text-slate-900 truncate">
                        {device.name}
                      </p>
                      {isActiveExit(device) && (
                        <span className="px-2 py-0.5 rounded-full text-xs font-medium bg-emerald-100 text-emerald-700">
                          Exit node
                        </span>
                      )}
                    </div>
                    <p className="font-mono text-xs text-slate-500 truncate">
                      {device.address}
                      {device.online && device.latency_ms != null && (
                        <span className="text-emerald-600">
                          {' '}
                          • {device.latency_ms.toFixed(1)} ms
                        </span>
                      )}
                    </p>
                    {device.notes && (
                      <p className="text-xs text-slate-400 truncate">{device.notes}</p>
                    )}
                  </div>
                </div>

                <div className="flex items-center space-x-2 flex-shrink-0">
                  <button
                    onClick={() => handleToggleExit(device)}
                    disabled={exitBusy === device.address}
                    className={`text-sm font-medium py-1.5 px-3 rounded-lg transition-colors flex items-center space-x-2 ${
                      isActiveExit(device)
                        ? 'bg-emerald-500 hover:bg-emerald-600 text-white'
                        : 'bg-slate-100 hover:bg-slate-200 text-slate-700'
                    }`}
                    title="Route this node's internet traffic through this device"
                  >
                    {exitBusy === device.address ? (
                      <Loader2 className="w-4 h-4 animate-spin" />
                    ) : (
                      <Globe className="w-4 h-4" />
                    )}
                    <span>{isActiveExit(device) ? 'Using exit' : 'Use as exit'}</span>
                  </button>
                  <button
                    onClick={() => handleRemove(device)}
                    className="text-slate-400 hover:text-red-500 transition-colors p-1.5"
                    title="Remove device"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}

        {/* Explainer */}
        <div className="mt-6 bg-slate-50 border border-slate-200 rounded-lg p-4">
          <div className="flex items-start space-x-3">
            <Info className="w-5 h-5 text-slate-500 flex-shrink-0 mt-0.5" />
            <div className="text-sm text-slate-600 leading-relaxed">
              <p className="mb-1">
                <strong>Online status</strong> is measured by pinging each device
                over the mesh. <strong>Use as exit</strong> routes this node&apos;s
                IPv6 traffic through the selected device (which must have its exit
                gateway enabled in Settings).
              </p>
              <p>
                <strong>Copy hosts</strong> exports friendly <code>name → address</code>{' '}
                entries you can paste into <code>/etc/hosts</code> for local name
                resolution.
              </p>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
