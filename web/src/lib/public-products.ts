import type { AcquisitionLandingPath } from "./acquisition";
import { dashboardRequestPrompts } from "./dashboard-request-prompts";

type PublicProduct = {
  path: AcquisitionLandingPath;
  label: string;
  description: string;
  prompt: string;
};

export const publicProducts = {
  computers: {
    path: "/sandboxes/computers",
    label: "Computers",
    description: "Give your agent a Linux computer to install packages, edit files and run tests in isolation.",
    prompt: dashboardRequestPrompts.createSandbox,
  },
  "super-sandboxes": {
    path: "/sandboxes/super",
    label: "Super Sandboxes",
    description: "Run independent jobs in parallel. Choose the number of workers and how many can run at once.",
    prompt: "Help me plan a Super Sandbox batch. Ask what tasks I want to run, then help me choose workers and concurrency before starting the batch.",
  },
  "saved-environments": {
    path: "/sandboxes/saved-environments",
    label: "Saved environments",
    description: "Keep your files, tools and installed packages together so the next session starts with your project ready.",
    prompt: dashboardRequestPrompts.savedEnvironments,
  },
  vps: {
    path: "/vps",
    label: "VPS overview",
    description: "Choose a server, pair your computer with the Canter CLI and review the price before you create it.",
    prompt: dashboardRequestPrompts.deployApp,
  },
  apps: {
    path: "/vps/apps",
    label: "Your apps",
    description: "Check the live release, inspect its services and follow a request through to the database.",
    prompt: "Help me review the apps deployed in this organisation. List what is running and help me inspect the resources and latest release of the app I choose.",
  },
  ci: {
    path: "/ci",
    label: "CI overview",
    description: "Run GitHub Actions on Canter. Change one line in your workflow and get the first hour of every job free.",
    prompt: "Help me try one free GitHub Actions job in a personal test repository. Check runner availability and show the manual starter workflow before making any changes.",
  },
  "ci-workspace": {
    path: "/ci/workspace",
    label: "CI workspace",
    description: "Follow a workflow from the branch that triggered it to the step that needs your attention.",
    prompt: "Help me inspect CI in this organisation. Show me how to find recent GitHub Actions jobs and check the runner pool.",
  },
} as const satisfies Record<string, PublicProduct>;

export type PublicProductId = keyof typeof publicProducts;

export function isPublicProductId(id: string): id is PublicProductId {
  return Object.hasOwn(publicProducts, id);
}

// The three entry points mirror Studio. Specialist guides keep their own
// URLs, demos and Chat drafts, one level inside the relevant product.
export const productFamilies = [
  { kind: "sandboxes", name: "Sandboxes", id: "computers", features: ["super-sandboxes", "saved-environments"],
    summary: "Run code in an isolated Linux computer." },
  { kind: "ci", name: "CI runners", id: "ci", features: ["ci-workspace"],
    summary: "Run GitHub Actions with an hour free per job." },
  { kind: "vps", name: "VPS", id: "vps", features: ["apps"],
    summary: "Host an app and its database on your own server." },
] as const;

export function productFamily(id: PublicProductId) {
  const family = productFamilies.find(item => item.id === id || item.features.some(feature => feature === id));
  if (!family) throw new Error(`Missing product family for ${id}`);
  return family;
}
