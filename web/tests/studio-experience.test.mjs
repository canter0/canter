import assert from "node:assert/strict";
import { test } from "node:test";
import { experienceFor, experienceHomes, visitExperience } from "../src/lib/experience.ts";
import { infrastructure, jobHref, latestFailure } from "../src/lib/studio.ts";

const now = Date.parse("2026-12-23T17:00:00Z");
const ago = minutes => new Date(now - minutes * 60_000).toISOString();
const job = {
  id: "build", githubJobId: 15, createdAt: ago(5), completedAt: ago(1),
  repository: "acme/storefront", workflowName: "CI", ref: "main", name: "Build",
  status: "completed", conclusion: "failure",
};

test("Chat and Studio remember independent locations through shared settings", () => {
  const initial = { mode: "chat", ...experienceHomes };
  const studio = visitExperience(initial, "/app/ci?job=build&workspace=personal");
  const chat = visitExperience(studio, "/app/conversations/2?draftTab=a&focusComposer=1&new=1&workspaceId=p&dashboardRequest=tmp#anchor");
  assert.deepEqual(chat, { mode: "chat", chat: "/app/conversations/2?draftTab=a", studio: "/app/ci?job=build&workspace=personal" });
  for (const href of ["/app/billing", "/app/account", "/app/settings/agent", "/app/system"]) {
    assert.equal(visitExperience(chat, href), chat);
  }
  assert.equal(visitExperience(chat, chat.chat), chat);
  assert.equal(visitExperience(chat, chat.studio).chat, chat.chat);
  assert.equal(experienceFor("/app/city"), null);
  assert.equal(experienceFor("/app/vps/server1"), "studio");
  assert.equal(experienceFor("/app?welcome=1"), "chat");
});

test("plugins belong to Chat and product settings preserve each view's location", () => {
  const studio = visitExperience({ mode: "chat", ...experienceHomes }, "/app/sandboxes/example");
  const chat = visitExperience(studio, "/app/customize?view=skills");
  assert.equal(chat.mode, "chat");
  assert.equal(chat.chat, "/app/customize?view=skills");
  assert.equal(chat.studio, studio.studio);
  for (const location of [studio, chat]) {
    assert.equal(visitExperience(location, "/app/products"), location);
    assert.equal(visitExperience(location, "/app/settings/products"), location);
  }
});

test("Overview interleaves last activity and omits deleted machines without changing source arrays", () => {
  const sandboxes = [{ phase: "deleted", lastUsedAt: ago(1) }, { phase: "asleep", createdAt: ago(50), lastUsedAt: ago(2) }];
  const servers = [{ phase: "ready" }, { phase: "ready", createdAt: ago(3) }, { phase: "deleted" }];
  const entries = infrastructure([job], sandboxes, servers);
  assert.deepEqual(entries.map(row => row.data), [job, sandboxes[1], servers[1], servers[0]]);
  assert.deepEqual(entries.map(row => row.kind), ["ci", "sandboxes", "vps", "vps"]);
  assert.equal(servers.length, 3);
  assert.equal(sandboxes.length, 2);
});

test("A job link keeps the correct workspace even when its name contains URL punctuation", () => {
  const url = new URL(jobHref("a + b&c", { ...job, id: "pr/55?x&y" }), "https://workspace.invalid");
  assert.equal(url.pathname, "/app/ci");
  assert.deepEqual([...url.searchParams], [["job", "pr/55?x&y"], ["workspace", "a + b&c"]]);
});

test("An active or successful retry supersedes a failure even if it finished first", () => {
  for (const retry of [
    { status: "in_progress" }, { status: "queued" }, { conclusion: "success" },
    { conclusion: "success", createdAt: job.createdAt, githubJobId: 16 },
  ]) {
    const jobs = [job, { ...job, createdAt: ago(4), completedAt: ago(3), ...retry }];
    assert.equal(latestFailure(jobs, now), undefined);
    assert.equal(jobs[0], job);
  }
});

test("A success elsewhere cannot hide a failing branch, repository, workflow or matrix job", () => {
  for (const change of [{ ref: "dev" }, { repository: "acme/api" }, { workflowName: "Docs" }, { name: "Windows" }]) {
    const other = { ...job, ...change, createdAt: ago(3), conclusion: "success" };
    assert.equal(latestFailure([other, job], now), job);
  }
});

test("Chat skips old, future, invalid and cancelled jobs and picks the newest actionable failure", () => {
  const ignored = [{ createdAt: ago(48 * 60) }, { createdAt: ago(-1) }, { createdAt: "bad" }, { conclusion: "cancelled" }];
  for (const fields of ignored) assert.equal(latestFailure([{ ...job, ...fields }], now), undefined);
  const timedOut = { ...job, createdAt: ago(2), conclusion: "timed_out", name: "Test" };
  assert.equal(latestFailure([job, timedOut], now), timedOut);
});
