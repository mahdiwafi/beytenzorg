import type { NextConfig } from "next";

// Note: Next.js bakes `rewrites()` destinations at BUILD time, so a rewrite
// cannot read the container's runtime BACKEND_INTERNAL_URL. Proxying is done
// at request time instead, in app/api/[...path]/route.ts, which reads the env
// var on every call (falls back to localhost:8080 for local dev).
//
// `output: "standalone"` is what our Dockerfile ships (Northflank/Azure
// all run the self-hosted container, and the Dockerfile copies `.next/standalone`).
// Vercel does its own bundling of the same app and FAILS the build when
// standalone is set — "ENOENT: .next/next-server.js.nft.json" — so we only turn
// it on for non-Vercel builds. Vercel sets VERCEL=1 in its build environment.
const nextConfig: NextConfig = {
  // No free fingerprint: the framework's name in every response adds nothing
  // for a visitor and tells a scanner what to try first.
  poweredByHeader: false,
  // The app is its own origin and talks to the API only through /api, so links
  // may not navigate away as a form target and no third-party script is
  // allowed. Scripts stay inline-allowed because Next bootstraps every page
  // with inline JSON; the policy still blocks added remote scripts, framing and
  // base-tag injection. Skipped in development, where Turbopack needs eval.
  async headers() {
    const csp =
      process.env.NODE_ENV === "production"
        ? {
            key: "Content-Security-Policy",
            value: [
              "default-src 'self'",
              "base-uri 'self'",
              "object-src 'none'",
              "frame-ancestors 'none'",
              "frame-src 'none'",
              "form-action 'self'",
              "img-src 'self' data: blob:",
              "font-src 'self' data:",
              "style-src 'self' 'unsafe-inline'",
              "script-src 'self' 'unsafe-inline'",
              "connect-src 'self'",
            ].join("; "),
          }
        : null;
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "DENY" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          { key: "Permissions-Policy", value: "camera=(self), microphone=(), geolocation=()" },
          { key: "Strict-Transport-Security", value: "max-age=63072000; includeSubDomains" },
          ...(csp ? [csp] : []),
        ],
      },
    ];
  },
};

if (!process.env.VERCEL) {
  nextConfig.output = "standalone";
}

export default nextConfig;
