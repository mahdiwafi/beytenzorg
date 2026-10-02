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
  themeColor: "#000000",
};

// Desk-scan prefetch (R5.5). Scanning a participant's QR opens this app with
// ?scan=<code>, and normally the lookup cannot start until the JS bundle has
// downloaded AND React has hydrated — on a venue phone that gap is most of the
// wait. This tiny script runs while the HTML is still parsing, so the request
// is already in flight by the time the app mounts; app/page.tsx picks up
// window.__btzScan instead of firing its own. It is defensive on purpose: any
// failure here just means the app does the fetch itself, exactly as before.
const SCAN_PREFETCH = `(function () {
  try {
    var code = (new URLSearchParams(window.location.search).get("scan") || "").trim().toUpperCase();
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
    /* no prefetch — the app will do the lookup itself */
  }
})();`;

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="en" className={`${geistSans.variable} ${geistMono.variable}`}>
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
