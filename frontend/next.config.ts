import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  output: "standalone",
  async rewrites() {
    // Proxies browser /api calls to the Go backend.
    // Override via BACKEND_INTERNAL_URL (e.g. the Azure Container App URL).
    const backend = process.env.BACKEND_INTERNAL_URL || "http://localhost:8080";
    return [{ source: "/api/:path*", destination: `${backend}/api/:path*` }];
  },
};

export default nextConfig;
