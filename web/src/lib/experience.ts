export type Experience = "chat" | "studio";
export type Locations = { mode: Experience; chat: string; studio: string };
export const experienceHomes = { chat: "/app", studio: "/app/studio" };

// Only primary destinations select a mode. Shared surfaces (account, settings,
// usage, activity) keep the mode that opened them and both return locations.
export function experienceFor(href: string): Experience | null {
  const path = href.split(/[?#]/, 1)[0];
  if (/^\/app\/(studio|sandboxes|vps|ci)(\/|$)/.test(path)) return "studio";
  if (path === "/app" || /^\/app\/(conversations|tasks|agents|wrens|customize)(\/|$)/.test(path)) return "chat";
  return null;
}

// The provider supplies a sanitized, workspace-scoped session route. One-use
// transfers belong to the destination page and must never replay on a switch.
export function visitExperience(previous: Locations, href: string): Locations {
  const mode = experienceFor(href);
  if (!mode) return previous;
  const url = new URL(href, "https://workspace.invalid");
  for (const key of ["dashboardRequest", "workspaceId", "focusComposer", "new"]) url.searchParams.delete(key);
  const target = url.pathname + url.search;
  return previous.mode === mode && previous[mode] === target ? previous : { ...previous, mode, [mode]: target };
}
