import type { NextConfig } from "next";

// Note: Next.js bakes `rewrites()` destinations at BUILD time, so a rewrite
// cannot read the container's runtime BACKEND_INTERNAL_URL. Proxying is done
// at request time instead, in app/api/[...path]/route.ts, which reads the env
// var on every call (falls back to localhost:8080 for local dev).
//
// `output: "standalone"` is what our Dockerfile ships (Render/Northflank/Azure
// all run the self-hosted container, and the Dockerfile copies `.next/standalone`).
// Vercel does its own bundling of the same app and FAILS the build when
// standalone is set — "ENOENT: .next/next-server.js.nft.json" — so we only turn
// it on for non-Vercel builds. Vercel sets VERCEL=1 in its build environment.
const nextConfig: NextConfig = {};

if (!process.env.VERCEL) {
  nextConfig.output = "standalone";
}

export default nextConfig;
