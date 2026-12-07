import type { MetadataRoute } from "next";
import { publicProducts } from "@/lib/public-products";
import { siteOrigin } from "@/lib/seo";

export default function sitemap(): MetadataRoute.Sitemap {
  const productPaths = Object.values(publicProducts).map(product => product.path);
  const docPaths = [
    "/docs", "/docs/get-started/installation", "/docs/get-started/authentication", "/docs/get-started/quickstart",
    "/docs/general/authority", "/docs/general/billing", "/docs/general/protocol",
    "/docs/sandboxes", "/docs/sandboxes/computers", "/docs/sandboxes/super-sandboxes", "/docs/sandboxes/saved-environments", "/docs/sandboxes/sizes-and-billing",
    "/docs/vps", "/docs/vps/deployments", "/docs/vps/updates", "/docs/vps/scaling",
    "/docs/ci", "/docs/ci/setup", "/docs/ci/runners",
    "/docs/cli", "/docs/cli/commands",
    "/docs/sdk", "/docs/sdk/methods",
  ];
  return ["/", "/pricing", "/pricing/infra", ...docPaths, "/sandboxes/cost", "/compare/e2b", "/compare/daytona", "/compare/github-actions-runners", "/terms", "/privacy", ...productPaths].map(path => ({ url: `${siteOrigin}${path}` }));
}
