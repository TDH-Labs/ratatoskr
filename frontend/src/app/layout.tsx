import type { Metadata, Viewport } from "next";
import { Inter } from "next/font/google";
import "./globals.css";
import Sidebar from "@/components/Sidebar";
import MobileNav from "@/components/MobileNav";
import MobileHeader from "@/components/MobileHeader";
import PWARegister from "@/components/PWARegister";
import RemoteBanner from "@/components/RemoteBanner";

const inter = Inter({ subsets: ["latin"] });

export const metadata: Metadata = {
  title: "Ratatoskr",
  description: "Sovereign network management for your Yggdrasil node",
  applicationName: "Ratatoskr",
  manifest: "/manifest.webmanifest",
  appleWebApp: {
    capable: true,
    statusBarStyle: "default",
    title: "Ratatoskr",
  },
  icons: {
    icon: "/icons/favicon-32.png",
    apple: "/icons/apple-touch-icon.png",
  },
};

export const viewport: Viewport = {
  themeColor: "#10b981",
  width: "device-width",
  initialScale: 1,
  viewportFit: "cover",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en">
      <head>
        {/* A baseline that travels WITH the bundle. Every real protective
            header is set by the Go binary (internal/server/headers.go), and
            next.config.js can't set headers under output:'export'. If this
            static export is ever served by anything else — a CDN, nginx, S3,
            `next start` — it would otherwise run with no CSP at all. Note a
            meta CSP cannot express frame-ancestors (ignored outside a real
            header), so anti-framing still depends on the Go host; this floor
            covers script/style/connect origins. */}
        <meta
          httpEquiv="Content-Security-Policy"
          content="default-src 'self'; script-src 'self' 'unsafe-inline'; img-src 'self' data:"
        />
        <meta name="referrer" content="no-referrer" />
      </head>
      <body className={`${inter.className} antialiased bg-slate-50`}>
        <div className="flex h-screen overflow-hidden">
          {/* Desktop sidebar (hidden on mobile) */}
          <Sidebar />

          {/* Content column */}
          <div className="flex-1 flex flex-col overflow-hidden">
            {/* Mobile brand header (hidden on md+) */}
            <MobileHeader />

            {/* Shown on every page whenever a remote node is configured */}
            <RemoteBanner />

            {/* Main scroll area. Extra bottom padding on mobile clears the
                fixed bottom tab bar (plus the safe-area inset). */}
            <main className="flex-1 overflow-y-auto bg-slate-50 pb-[calc(4rem+env(safe-area-inset-bottom))] md:pb-0">
              {children}
            </main>
          </div>
        </div>

        {/* Mobile bottom tab bar (hidden on md+) */}
        <MobileNav />

        {/* Registers the service worker (offline shell + installability) */}
        <PWARegister />
      </body>
    </html>
  );
}
