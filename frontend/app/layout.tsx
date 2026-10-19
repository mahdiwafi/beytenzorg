import type { Metadata, Viewport } from "next";
import { Geist, Geist_Mono } from "next/font/google";
import "./globals.css";

const geistSans = Geist({
  variable: "--font-geist-sans",
  subsets: ["latin"],
});

const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

export const metadata: Metadata = {
  title: "Beytenzorg",
  description: "Beytenzorg — Beyblade X community: registration, deck check-in and the season leaderboard",
};

export const viewport: Viewport = {
  themeColor: "#003333", // the kit's green field (D53) — matches --bg
};

// Desk-scan prefetch (R5.5). Scanning a participant's QR opens the desk page
// (/scan?code=…, D48), and normally the lookup cannot start until the JS bundle
// has downloaded AND React has hydrated — on a venue phone that gap is most of
// the wait. This tiny script runs while the HTML is still parsing, so the
// request is already in flight by the time the page mounts; app/scan/page.tsx
// picks up window.__btzScan instead of firing its own. The legacy `?scan=` form
// (an older QR, or the signed-out hand-off from /scan) is prefetched too, so the
// request survives the client-side redirect to /scan. It is defensive on
// purpose: any failure here just means the page does the fetch itself.
const SCAN_PREFETCH = `(function () {
  try {
    var q = new URLSearchParams(window.location.search);
    var code = (q.get("code") || q.get("scan") || "").trim().toUpperCase();
    if (!code) return;
    var tok = window.localStorage.getItem("beytenzorg_token") || "";
    if (!tok) return;
    var promise = fetch("/api/admin/proofs/" + encodeURIComponent(code), {
      headers: { Authorization: "Bearer " + tok },
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (body) {
        if (!res.ok) throw new Error((body && body.error) || "HTTP " + res.status);
        return body;
      });
    });
    window.__btzScan = { code: code, promise: promise };
  } catch (e) {
    /* no prefetch — the page will do the lookup itself */
  }
})();`;

// Indonesian is the default UI language (D80); the locale store switches the
// document language to "en" on hydration when that is what the visitor stored.
export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="id" className={`${geistSans.variable} ${geistMono.variable}`}>
      <body>
        {/* A plain inline script (NOT next/script, which queues the code into
            self.__next_s and runs it with the bundle): this executes as the
            HTML is parsed, so the request is in flight while the app bundle is
            still downloading. See SCAN_PREFETCH below. */}
        <script dangerouslySetInnerHTML={{ __html: SCAN_PREFETCH }} />
        {children}
      </body>
    </html>
  );
}
