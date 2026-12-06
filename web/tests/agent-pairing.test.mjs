import test from 'node:test';
import assert from 'node:assert/strict';
import {
  parseAgentProvider,
  providerLabel,
  providerSessionNoun,
  terminalPairingStatus,
  pairingStorageKey,
  reauthReturnPath,
  reauthHref,
} from '../src/lib/agent-pairing.ts';

test('provider parsing accepts only the named providers', () => {
  assert.equal(parseAgentProvider('devin'), 'devin');
  assert.equal(parseAgentProvider('codex'), 'codex');
  assert.equal(parseAgentProvider('claude'), 'claude');
  assert.equal(parseAgentProvider('Devin'), null);
  assert.equal(parseAgentProvider(''), null);
  assert.equal(parseAgentProvider(null), null);
  assert.equal(parseAgentProvider('evil'), null);
});

test('provider copy names the session the human already uses', () => {
  assert.equal(providerLabel('devin'), 'Devin');
  assert.equal(providerSessionNoun('codex'), 'your Codex session');
  assert.equal(providerSessionNoun('claude'), 'your Claude Code session');
  assert.equal(providerSessionNoun('generic'), 'your agent');
});

test('terminal pairing states stop polling and clear storage', () => {
  for (const status of ['connected', 'expired', 'cancelled', 'disconnected']) {
    assert.equal(terminalPairingStatus(status), true, status);
  }
  for (const status of ['waiting', 'ready', 'approved', '', undefined]) {
    assert.equal(terminalPairingStatus(status), false, status);
  }
});

test('pairing storage keys are scoped to the workspace', () => {
  assert.equal(pairingStorageKey('ws_one'), 'canter-pairing:ws_one');
  assert.notEqual(pairingStorageKey('ws_one'), pairingStorageKey('ws_two'));
});

test('reauth return path preserves the current surface and reopens the dialog', () => {
  assert.equal(reauthReturnPath('/app/agents', ''), '/app/agents?connectAgent=1');
  assert.equal(reauthReturnPath('/app/agents', 'view=all'), '/app/agents?view=all&connectAgent=1');
  assert.equal(reauthReturnPath('/app/conversations/abc', 'connectAgent=1'), '/app/conversations/abc?connectAgent=1');
});

test('reauth href round-trips through the identity confirmation route', () => {
  const href = reauthHref('/app/agents?connectAgent=1');
  assert.ok(href.startsWith('/sign-in?reauth=1&next='));
  assert.equal(decodeURIComponent(href.split('next=')[1]), '/app/agents?connectAgent=1');
});
