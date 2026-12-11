import test from "node:test";
import assert from "node:assert/strict";
import { hasLikelyPromptSecret } from "../src/lib/prompt-secrets.ts";

test("recognizes private-key headers and supported synthetic tokens", () => {
  for (const kind of ["", "RSA ", "EC ", "DSA ", "OPENSSH ", "ENCRYPTED ", "PGP "]) {
    assert.equal(hasLikelyPromptSecret(`before -----BEGIN ${kind}PRIVATE KEY${kind === "PGP " ? " BLOCK" : ""}-----`), true);
  }
  for (const value of [
    `canter_pk_${"a".repeat(43)}`,
    ...["p", "o", "u", "s", "r"].map(kind => `gh${kind}_${"b".repeat(36)}`),
    `github_pat_${"C_".repeat(41)}`,
    `xoxb-${"d".repeat(20)}`,
    `xoxa-${"e".repeat(20)}`,
    `xoxp-${"f".repeat(20)}`,
    `xoxr-${"g".repeat(20)}`,
    `xoxs-${"h".repeat(20)}`,
  ]) assert.equal(hasLikelyPromptSecret(`token: ${value}!`), true, value);
});

test("ignores placeholders and near misses, without scan state", () => {
  for (const value of ["canter_pk_your_token_here", "-----BEGIN PUBLIC KEY-----", `ghp_${"a".repeat(35)}`, `ghp_${"a".repeat(37)}`, `prefixghp_${"a".repeat(36)}`, `xoxb-${"a".repeat(19)}`]) {
    assert.equal(hasLikelyPromptSecret(value), false, value);
  }
  const token = `ghp_${"a".repeat(36)}`;
  for (let i = 0; i < 5; i++) assert.equal(hasLikelyPromptSecret(token), true);
  assert.equal(hasLikelyPromptSecret("cleared"), false);
});
