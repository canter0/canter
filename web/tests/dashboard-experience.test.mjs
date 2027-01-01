import assert from "node:assert/strict";
import test from "node:test";
import { activityStatuses, buildActivityTimeline, workspaceHome } from "../src/lib/activity-timeline.ts";
import { policyBounds, policyExpiry } from "../src/lib/policy-presentation.ts";
import { freeHoursText, freeTime } from "../src/lib/sandboxes.ts";

const timestamp = "2026-05-01T12:00:00.000Z";
const base = {
  workspace: { id: "one" }, conversations: [], tasks: [], actions: [], changes: [], initialDeployments: [],
};

test("home scopes sessions and tasks to the selected workspace, including mirrored identifiers", () => {
  const jobs = [
    { workspaceId: "one", id: "a/b?", status: "running", title: "Current", updatedAt: timestamp },
    { workspaceId: "two", id: "a/b?", status: "queued", title: "Other", updatedAt: timestamp },
  ];
  const home = workspaceHome({ ...base, conversations: jobs, tasks: jobs });
  assert.equal(home.sessions.length, 1);
  assert.equal(home.sessions[0].title, "Current");
  assert.deepEqual(home.active.map(item => item.href), ["/app/conversations/a%2Fb%3F", "/app/tasks/a%2Fb%3F"]);
  assert.deepEqual(home.recent, home.active);
});

test("home and activity use the execution phase and preserve each review destination", () => {
  const data = {
    ...base, changes: [
      { id: "2", phase: "authorized", executionPhase: "failed", system: "one" },
      { id: "2 / 3", phase: "drafted", system: "web & api" },
      { id: "3", phase: "drafted", executionPhase: "verifying", system: "web" },
    ],
    initialDeployments: [{ id: "a/b", phase: "drafted", system: "brand-new", createdAt: timestamp }],
  };
  const home = workspaceHome(data);
  const activity = buildActivityTimeline(data, { system: "", status: "all", showReads: false });
  assert.deepEqual(home.review.map(item => item.href), [
    "/app/changes/initial/a%2Fb", "/app/changes/2%20%2F%203?system=web%20%26%20api",
  ]);
  assert.deepEqual(home.review.map(item => item.href), activity.attention.map(item => item.href));
  assert.deepEqual(home.active.map(item => item.href), activity.inProgress.map(item => item.href));
  assert.equal(home.recent.filter(row => row.state === "failed").length, 1);
});

test("each status count predicts the actual result after applying the same app and read filters", () => {
  const data = {
    ...base,
    changes: ["drafted", "rejected", "applying", "succeeded", "failed", "unknown"].map((phase, i) => ({
      system: i < 4 ? "a" : "b", id: String(i), phase, createdAt: timestamp,
    })),
    actions: [
      { action: "agent.tool", actor: {}, metadata: { tool: "list", system: "a" }, occurredAt: timestamp },
      { action: "change.approved", actor: {}, subject: "3", metadata: { system: "a" }, occurredAt: timestamp },
    ],
  };
  for (const system of ["", "a", "b"]) for (const showReads of [true, false]) {
    const result = status => buildActivityTimeline(data, { system, status, showReads });
    const counts = result("all").byStatus;
    for (const status of activityStatuses) {
      const current = result(status);
      assert.deepEqual(current.byStatus, counts);
      assert.equal(current.counts.shown, counts[status]);
    }
  }
  assert.equal(buildActivityTimeline(data, { system: "a", status: "all", showReads: true }).byStatus.all, 5);
});

test("last free minutes never round up to a full hour, including beyond the allowance", () => {
  assert.equal(freeTime(0), "0 min");
  assert.equal(freeTime(45), "<1 min");
  assert.equal(freeTime(3599), "59 min");
  assert.equal(freeTime(3660), "1 h 1 min");
  assert.equal(freeHoursText(179760, 180000), "4 min of 50 h free time left this month");
  assert.equal(freeHoursText(180010, 180000), "0 min of 50 h free time left this month");
});

test("policy timers stop at expiry and a revocation wins over the clock", () => {
  const now = Date.parse(timestamp);
  assert.equal(policyExpiry(timestamp, now - 500), "Expires in 1 second");
  assert.equal(policyExpiry(timestamp, now), "Expired");
  assert.equal(policyExpiry(timestamp, now, timestamp), "Revoked");
  assert.equal(policyExpiry("bad", now), "Expiry unavailable");
});

test("a policy cannot silently accept fractional hours, negative cents or inverted replica bounds", () => {
  assert.deepEqual(policyBounds("8760", "0", ["1", "2"]), { hours: "", cents: "", replicas: "" });
  assert.ok(policyBounds("8761", "0").hours);
  assert.ok(policyBounds("0.5", "0").hours);
  assert.ok(policyBounds("1", "-1").cents);
  assert.ok(policyBounds("1", "12", ["2", "1"]).replicas);
  assert.ok(policyBounds("1", "12", ["0", "1"]).replicas);
});
