import type { Metadata } from "next";

export const siteOrigin = "https://canter.dev";
export const siteTitle = "Canter — Infrastructure You Can Talk To: Sandboxes, VPS, and CI";
export const siteDescription = "Run Linux sandboxes, VPS app hosting, and GitHub Actions runners operated by your agent with human approval. 2 vCPU / 4 GiB sandboxes from $6.94–$8.33 per 500 awake hours.";

export function publicPageMetadata(path: string, title: string, description: string): Metadata {
  const url = new URL(path, siteOrigin).href;
  return {
    title: { absolute: title },
    description,
    alternates: { canonical: url },
    robots: { index: true, follow: true },
    openGraph: {
      type: "website", siteName: "Canter", title, description, url,
      images: [{ url: `${siteOrigin}/og.png`, width: 1200, height: 630, alt: "Canter — Hosting, operated by your agent." }],
    },
    twitter: { card: "summary_large_image", title, description, images: [`${siteOrigin}/og.png`] },
  };
}
