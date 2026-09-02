import type { NextConfig } from "next";

// Note: Next.js bakes `rewrites()` destinations at BUILD time, so a rewrite
// cannot read the container's runtime BACKEND_INTERNAL_URL. Proxying is done
// at request time instead, in app/api/[...path]/route.ts, which reads the env
// var on every call (falls back to localhost:8080 for local dev).
const nextConfig: NextConfig = {
  output: "standalone",
};

export default nextConfig;
