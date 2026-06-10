'use client';

/**
 * Compact brand header for small screens. Hidden on md+ where the Sidebar
 * shows the brand. Honors the top safe-area inset on notched phones and sits
 * under the status bar in standalone (installed) mode.
 */
export default function MobileHeader() {
  return (
    <header className="md:hidden sticky top-0 z-30 bg-white/90 backdrop-blur border-b border-slate-200 pt-[env(safe-area-inset-top)]">
      <div className="flex items-center gap-2 px-4 h-14">
        <div className="w-8 h-8 bg-emerald-500 rounded-lg flex items-center justify-center">
          <svg className="w-5 h-5 text-white" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 10V3L4 14h7v7l9-11h-7z" />
          </svg>
        </div>
        <span className="text-base font-semibold text-slate-900">Ratatoskr</span>
        <span className="text-xs text-slate-400">Sovereign mesh</span>
      </div>
    </header>
  );
}
