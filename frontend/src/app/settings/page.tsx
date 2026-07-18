'use client';

import { useState, useEffect } from 'react';
import Link from 'next/link';
import {
  Shield,
  AlertTriangle,
  Info,
  Loader2,
  Check,
  X,
  Wifi,
  ChevronRight
} from 'lucide-react';
import { setExitNode, getExitNode, getRemoteConfig, onRemoteConfigChange } from '@/lib/api';
import AdminDevices from '@/components/AdminDevices';

export default function SettingsPage() {
  const [exitNodeEnabled, setExitNodeEnabled] = useState(false);
  const [isLoading, setIsLoading] = useState(true);
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  const [remoteBaseUrl, setRemoteBaseUrl] = useState('');

  useEffect(() => {
    setRemoteBaseUrl(getRemoteConfig().baseUrl);
    // Covers disconnecting from the RemoteBanner while already on this page.
    return onRemoteConfigChange(() => setRemoteBaseUrl(getRemoteConfig().baseUrl));
  }, []);

  // Load initial state
  useEffect(() => {
    loadSettings();
  }, []);

  const loadSettings = async () => {
    try {
      const state = await getExitNode();
      setExitNodeEnabled(state.enabled);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load settings');
    } finally {
      setIsLoading(false);
    }
  };

  const handleExitNodeToggle = async (enabled: boolean) => {
    // Optimistic UI update
    setExitNodeEnabled(enabled);
    setIsSaving(true);
    setError(null);
    setSuccess(null);

    try {
      const result = await setExitNode(enabled);

      setExitNodeEnabled(result.enabled);
      setSuccess(
        result.enabled
          ? 'Exit node enabled — this node now routes IPv6 traffic for the mesh'
          : 'Exit node disabled'
      );

      // Clear success message after 3 seconds
      setTimeout(() => setSuccess(null), 3000);
    } catch (err) {
      // Revert optimistic update on error
      setExitNodeEnabled(!enabled);
      setError(err instanceof Error ? err.message : 'Failed to update exit node settings');
    } finally {
      setIsSaving(false);
    }
  };

  return (
    <div className="min-h-screen bg-slate-50">
      <div className="max-w-4xl mx-auto p-8">
        {/* Page Header */}
        <div className="mb-8">
          <h1 className="text-3xl font-light text-slate-900 mb-2">
            Settings
          </h1>
          <p className="text-slate-600">
            Configure your Yggdrasil node and interface preferences
          </p>
        </div>

        {/* Exit Node Card */}
        <div className="bg-white border border-slate-200 rounded-lg shadow-sm overflow-hidden">
          {/* Card Header */}
          <div className="bg-gradient-to-r from-slate-50 to-slate-100 px-6 py-4 border-b border-slate-200">
            <div className="flex items-center space-x-3">
              <Shield className="w-6 h-6 text-slate-600" />
              <div>
                <h2 className="text-xl font-medium text-slate-900">
                  Exit Node (VPN Gateway)
                </h2>
                <p className="text-sm text-slate-600 mt-1">
                  Allow other mesh devices to route internet traffic through this node
                </p>
              </div>
            </div>
          </div>

          {/* Card Content */}
          <div className="p-6">
            {/* Status Messages */}
            {error && (
              <div className="mb-6 p-4 bg-red-50 border border-red-200 rounded-lg flex items-start space-x-3">
                <X className="w-5 h-5 text-red-500 flex-shrink-0 mt-0.5" />
                <p className="text-sm text-red-700">{error}</p>
              </div>
            )}

            {success && (
              <div className="mb-6 p-4 bg-emerald-50 border border-emerald-200 rounded-lg flex items-start space-x-3">
                <Check className="w-5 h-5 text-emerald-500 flex-shrink-0 mt-0.5" />
                <p className="text-sm text-emerald-700">{success}</p>
              </div>
            )}

            {/* Toggle Switch */}
            <div className="flex items-center justify-between mb-6 pb-6 border-b border-slate-200">
              <div className="flex-1">
                <h3 className="text-lg font-medium text-slate-900 mb-1">
                  Enable Exit Node
                </h3>
                <p className="text-sm text-slate-600">
                  Enable IPv6 forwarding + NAT so mesh peers can route internet traffic through this node
                </p>
              </div>

              {/* Toggle */}
              <button
                onClick={() => handleExitNodeToggle(!exitNodeEnabled)}
                disabled={isSaving || isLoading}
                className={`
                  relative inline-flex h-8 w-14 items-center rounded-full
                  transition-colors duration-200 focus:outline-none focus:ring-2 focus:ring-emerald-500 focus:ring-offset-2
                  disabled:opacity-50 disabled:cursor-not-allowed
                  ${exitNodeEnabled ? 'bg-emerald-500' : 'bg-slate-300'}
                `}
              >
                <span
                  className={`
                    inline-block h-6 w-6 transform rounded-full bg-white shadow-lg
                    transition-transform duration-200
                    ${exitNodeEnabled ? 'translate-x-7' : 'translate-x-1'}
                  `}
                >
                  {isSaving && (
                    <Loader2 className="w-4 h-4 text-slate-400 animate-spin m-1" />
                  )}
                </span>
              </button>
            </div>

            {/* Warning Box */}
            <div className="bg-amber-50 border border-amber-200 rounded-lg p-4 mb-6">
              <div className="flex items-start space-x-3">
                <AlertTriangle className="w-5 h-5 text-amber-600 flex-shrink-0 mt-0.5" />
                <div className="flex-1">
                  <h4 className="text-sm font-medium text-amber-900 mb-2">
                    Important Considerations
                  </h4>
                  <ul className="text-sm text-amber-800 space-y-1 list-disc list-inside">
                    <li>Your IP address will be visible to other mesh users</li>
                    <li>You may be liable for traffic routed through your connection</li>
                    <li>Check your ISP&apos;s terms of service before enabling</li>
                    <li>Monitor your bandwidth usage regularly</li>
                  </ul>
                </div>
              </div>
            </div>

            {/* Info Box */}
            <div className="bg-slate-50 border border-slate-200 rounded-lg p-4">
              <div className="flex items-start space-x-3">
                <Info className="w-5 h-5 text-slate-500 flex-shrink-0 mt-0.5" />
                <div className="flex-1">
                  <h4 className="text-sm font-medium text-slate-900 mb-2">
                    How Exit Nodes Work
                  </h4>
                  <p className="text-sm text-slate-600 leading-relaxed">
                    When enabled, this node turns on IPv6 forwarding and masquerades (NATs)
                    traffic arriving over the Yggdrasil interface, acting as an IPv6 internet
                    gateway. Peer nodes opt in by routing their internet-bound traffic (for a
                    full tunnel, <code>::/0</code>) to this node&apos;s Yggdrasil address. Useful for:
                  </p>
                  <ul className="text-sm text-slate-600 space-y-1 list-disc list-inside mt-2 ml-2">
                    <li>Sharing your internet connection with trusted peers</li>
                    <li>Providing secure routing for remote devices</li>
                    <li>Building sovereign VPN infrastructure</li>
                  </ul>
                </div>
              </div>
            </div>

            {/* Current Status */}
            <div className="mt-6 pt-6 border-t border-slate-200">
              <div className="flex items-center justify-between">
                <div>
                  <p className="text-sm font-medium text-slate-700">Current Status</p>
                  <p className="text-xs text-slate-500 mt-1">
                    {exitNodeEnabled
                      ? 'Forwarding + NAT active for the mesh'
                      : 'Not forwarding mesh traffic'
                    }
                  </p>
                </div>
                <div className={`
                  px-3 py-1 rounded-full text-xs font-medium
                  ${exitNodeEnabled 
                    ? 'bg-emerald-100 text-emerald-700' 
                    : 'bg-slate-100 text-slate-700'
                  }
                `}>
                  {exitNodeEnabled ? 'Active' : 'Inactive'}
                </div>
              </div>
            </div>
          </div>
        </div>

        {/* Connect to a different node (use a pairing token issued elsewhere) */}
        <Link
          href="/connect"
          className="mt-6 bg-white border border-slate-200 rounded-lg shadow-sm p-6 flex items-center justify-between hover:border-emerald-300 transition-colors"
        >
          <div className="flex items-center space-x-3">
            <Wifi className="w-6 h-6 text-slate-600" />
            <div>
              <h2 className="text-lg font-medium text-slate-900">Connect to a Node</h2>
              <p className="text-sm text-slate-600 mt-1">
                {remoteBaseUrl
                  ? `Currently controlling a remote node: ${remoteBaseUrl}`
                  : "Use a pairing token to control a different node's dashboard"}
              </p>
            </div>
          </div>
          <ChevronRight className="w-5 h-5 text-slate-400 flex-shrink-0" />
        </Link>

        {/* Remote admin devices (pair a phone to manage this node over the mesh) */}
        <AdminDevices />
      </div>
    </div>
  );
}
