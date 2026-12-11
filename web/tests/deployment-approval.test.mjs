import test from "node:test";
import assert from "node:assert/strict";
import { deploymentCompareHref, deploymentSource, isStaleDeploymentFailure } from "../src/lib/deployment-approval.ts";

test("recognizes typed and prior exact deployment version failures", () => {
  for (const failure of [
    "deployment_approval_stale",
    "conflict: deployment_approval_stale: workspace changed after the initial deployment was drafted",
    "conflict: deployment is not authorized for its exact digest",
    "conflict: deployment plan no longer matches its immutable digest",
    "conflict: workspace changed after the initial deployment was drafted",
    "conflict: deployment document digest differs from durable digest",
  ]) assert.equal(isStaleDeploymentFailure(failure), true);
  for (const failure of [undefined, "", "conflict", "conflict: already running", "conflict: workspace changed"]) {
    assert.equal(isStaleDeploymentFailure(failure), false);
  }
});

test("source diff links require two distinct commits in the same safe repository", () => {
  const before = `Serve owner/repo.name at commit ${"a".repeat(40)}`;
  const after = `Serve Owner/repo.name at commit ${"b".repeat(40)}`;
  assert.deepEqual(deploymentSource(before), { repository: "owner/repo.name", commit: "a".repeat(40) });
  assert.equal(deploymentCompareHref(before, after), `https://github.com/owner/repo.name/compare/${"a".repeat(40)}...${"b".repeat(40)}`);
  for (const invalid of [
    before,
    `Serve other/repo at commit ${"b".repeat(40)}`,
    `Serve ../repo at commit ${"b".repeat(40)}`,
    `Serve owner/. at commit ${"b".repeat(40)}`,
    `Serve owner/repo at commit ${"B".repeat(40)}`,
    `Serve owner/repo at commit ${"b".repeat(39)}`,
    `Serve owner/repo?query at commit ${"b".repeat(40)}`,
    undefined,
  ]) assert.equal(deploymentCompareHref(before, invalid), undefined, String(invalid));
  assert.equal(deploymentSource(`Serve ./repo at commit ${"a".repeat(40)}`), undefined);
  assert.equal(deploymentSource(`Serve owner/.. at commit ${"a".repeat(40)}`), undefined);
});
