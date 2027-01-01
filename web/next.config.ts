import type { NextConfig } from "next";
import { createMDX } from "fumadocs-mdx/next";
import path from "node:path";

const canterAPIOrigin = process.env.CANTER_API_ORIGIN ?? "http://127.0.0.1:8081";

const nextConfig: NextConfig = {
  distDir: process.env.CANTER_NEXT_DIST_DIR ?? ".next",
  output: "standalone",
  // The public calculator and control plane share the repository's plan catalog.
  turbopack: { root: path.join(__dirname, "..") },
  poweredByHeader: false,
  devIndicators: process.env.CANTER_HIDE_DEV_INDICATOR === "1" ? false : { position: "bottom-right" },
  // Eight MiB of attachments expand when encoded in the task's JSON body.
  experimental: { proxyClientMaxBodySize: "16mb" },
  async redirects() {
    return [{
      source: "/:path*",
      has: [{ type: "host", value: "www.canter.dev" }],
      destination: "https://canter.dev/:path*",
      permanent: true,
    }];
  },
  async headers() {
    return [
      { source: "/release.json", headers: [{ key: "Cache-Control", value: "no-store" }] },
      {
        source: "/:path*",
        headers: [
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "DENY" },
          { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=()" },
        ],
      },
      {
        source: "/app/:path*",
        headers: [
          // Dictation still requires the person's explicit browser permission.
          // Permit it only in the workspace, not marketing or embedded origins.
          { key: "Permissions-Policy", value: "camera=(), microphone=(self), geolocation=()" },
        ],
      },
    ];
  },
  async rewrites() {
    return [
      { source: "/favicon.ico", destination: "/icon.svg" },
      {
        source: "/api/canter/mcp",
        destination: `${canterAPIOrigin}/mcp`,
      },
      {
        source: "/api/canter/v1/:path*",
        destination: `${canterAPIOrigin}/v1/:path*`,
      },
      {
        source: "/api/canter/:path*",
        destination: `${canterAPIOrigin}/v1/:path*`,
      },
    ];
  },
};

export default createMDX()(nextConfig);
