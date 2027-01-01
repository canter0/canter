import assert from "node:assert/strict";
import test from "node:test";
import { cost, duration, serverStep, validServerId } from "../src/lib/vps.ts";

test("a pairing link can only open code entry for an unpaired draft", () => {
  const draft = { phase: "drafted", needsDevice: true };
  assert.equal(serverStep(draft, false).name, "pair");
  assert.equal(serverStep(draft, true).name, "confirm");
  assert.equal(serverStep({ ...draft, needsDevice: false }, true).name, "review");
  assert.equal(serverStep({ ...draft, phase: "queued" }, true).name, "status");
});

test("a server being removed cannot show pairing, approval or connection actions", () => {
  for (const phase of ["drafted", "ready", "creating"]) {
    assert.equal(serverStep({ phase, deleteRequested: true }, true).name, "removing");
  }
  assert.equal(serverStep({ phase: "deleted", deleteRequested: true }, true).name, "removed");
  assert.equal(serverStep({ phase: "ready" }, false).name, "ready");
});

test("a server identifier must be a single CLI argument in the expected format", () => {
  assert.ok(validServerId.test("vps_abcdefghijklmnop"));
  assert.ok(!validServerId.test("vps_abcdefghijklm op"));
  assert.ok(!validServerId.test("vps_abc"));
});

test("server prices distinguish sub-cent estimates and dollar rates", () => {
  assert.equal(cost(600), "$6.00");
  assert.equal(cost(600 / 720), "0.83¢");
  assert.equal(duration(3600), "1 hour");
  assert.equal(duration(21600), "6 hours");
});
