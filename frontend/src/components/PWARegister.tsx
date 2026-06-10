'use client';

import { useEffect } from 'react';

/**
 * Registers the service worker once, on the client, after the page loads.
 * Renders nothing. Safe to include in the root layout.
 */
export default function PWARegister() {
  useEffect(() => {
    if (typeof window === 'undefined' || !('serviceWorker' in navigator)) return;

    const register = () => {
      navigator.serviceWorker.register('/sw.js').catch((err) => {
        // Non-fatal: the app works fine without the SW (just no offline shell).
        console.warn('Service worker registration failed:', err);
      });
    };

    // Wait for load so SW registration never competes with first paint.
    if (document.readyState === 'complete') {
      register();
    } else {
      window.addEventListener('load', register, { once: true });
      return () => window.removeEventListener('load', register);
    }
  }, []);

  return null;
}
