'use client';

import { useEffect, useState } from 'react';
import { Wifi } from 'lucide-react';
import { getRemoteConfig, setRemoteConfig, onRemoteConfigChange } from '@/lib/api';

/**
 * Persistent, site-wide indicator that this dashboard is currently pointed at
 * a remote node (not the one that served this page). Situational awareness
 * matters here: it's easy to forget you're remote-controlling a different
 * node and be confused why actions don't affect the device in front of you.
 */
export default function RemoteBanner() {
  const [baseUrl, setBaseUrl] = useState('');

  useEffect(() => {
    setBaseUrl(getRemoteConfig().baseUrl);
    // This component lives in the root layout and does not remount on
    // client-side route changes, so it needs to react to the event rather
    // than only reading the config once on mount.
    return onRemoteConfigChange(() => setBaseUrl(getRemoteConfig().baseUrl));
  }, []);

  if (!baseUrl) return null;

  return (
    <div className="bg-amber-500 text-amber-950 text-xs px-4 py-1.5 flex items-center justify-center gap-2 flex-wrap">
      <Wifi className="w-3.5 h-3.5 flex-shrink-0" />
      <span className="font-medium">Remote-controlling a different node:</span>
      <span className="font-mono truncate max-w-[16rem]">{baseUrl}</span>
      <button
        onClick={() => {
          setRemoteConfig('', '');
          setBaseUrl('');
        }}
        className="underline hover:no-underline font-medium"
      >
        Disconnect
      </button>
    </div>
  );
}
