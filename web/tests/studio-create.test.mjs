import assert from "node:assert/strict";
import { test } from "node:test";
import { serverDraft, serverLifetimes, serverSizeName, serverSizes, serverSpecs } from "../src/lib/studio-create.ts";

const regions = ["us-central-1", "nl-west-1"];
const defaults = {
  name: "  api-staging ", size: "Medium", region: regions[1], forSeconds: 0,
};
const custom = { vcpus: 2, memoryMiB: 3072, diskGiB: 50 };

test("Studio drafts a named VPS for CLI pairing and never forwards access fields", () => {
  const draft = serverDraft({ ...defaults, custom, access: "ssh", sshPublicKey: "ignored", sshCidr: "ignored" }, regions);
  assert.deepEqual(draft, {
    name: "api-staging", vcpus: 2, memoryMiB: 4096, diskGiB: 40, forSeconds: 0, region: "nl-west-1",
  });
  assert.equal(serverSizeName(draft), "Medium");
  assert.equal(serverSizeName({ ...draft, diskGiB: 60 }), undefined);
  for (const size of serverSizes) {
    assert.equal(serverSizeName(serverDraft({ ...defaults, size: size.name }, regions)), size.name);
  }
  assert.match(serverSpecs(serverSizes[0]), /512 MiB RAM/);
});

test("custom dimensions and automatic placement are retained without configured regions", () => {
  for (const { value } of serverLifetimes) {
    const draft = serverDraft({ ...defaults, region: "", size: "Custom", custom, forSeconds: value }, []);
    assert.deepEqual(draft, { name: "api-staging", ...custom, forSeconds: value });
  }
});

test("stale locations, unknown sizes and malformed inputs stop before submission", () => {
  for (const patch of [
    { name: "" }, { name: "A Server" }, { name: "a".repeat(49) }, { size: "Unknown" }, { size: "Custom" },
    { region: "" }, { region: "internal" }, { forSeconds: 30 }, { forSeconds: 604801 },
  ]) assert.throws(() => serverDraft({ ...defaults, ...patch }, regions));
  for (const patch of [{ vcpus: 33 }, { vcpus: 1.1 }, { memoryMiB: 0 }, { memoryMiB: 140000 }, { diskGiB: 9 }]) {
    assert.throws(() => serverDraft({ ...defaults, size: "Custom", custom: { ...custom, ...patch } }, regions));
  }
  assert.throws(() => serverDraft(defaults, []));
});
