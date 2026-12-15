import test from 'node:test';
import assert from 'node:assert/strict';
import { githubChatReturn, githubConnectURL, githubSettingsHref } from '../src/lib/github-connection.ts';
import { sanitizeSessionHref } from '../src/lib/session-tabs.ts';

const url = href => new URL(href, 'http://localhost:3000');
const returnTo = href => githubChatReturn(url(href).searchParams);

test('GitHub repository access returns to the requesting conversation or its blank draft tab', () => {
  const settings = url(githubSettingsHref('conv_123-test', 'tab-another'));
  assert.equal(settings.pathname, '/app/account/connections');
  assert.equal(settings.hash, '#repositories');
  assert.equal(settings.searchParams.has('draftTab'), false);
  assert.equal(returnTo(settings), '/app/conversations/conv_123-test');
  assert.equal(returnTo(githubSettingsHref(undefined, 'tab-1')), '/app?compose=1&draftTab=tab-1');
  assert.equal(returnTo(githubSettingsHref()), '/app?compose=1');
  assert.equal(returnTo('/app/account/connections'), null);
});

test('repository OAuth uses the right provider and round-trips only the chat and shortcut position', () => {
  const next = returnTo(githubSettingsHref(undefined, 'tab-1', 18));
  assert.equal(next, '/app?compose=1&draftTab=tab-1&githubAt=18');
  assert.equal(sanitizeSessionHref(next + '&github=connected'), '/app?compose=1&draftTab=tab-1');
  for (const appEnabled of [true, false]) {
    const auth = url(githubConnectURL({ appEnabled }, 'workspace_123', next));
    assert.equal(auth.pathname, '/api/canter/auth/oauth/' + (appEnabled ? 'github-app' : 'github'));
    assert.deepEqual(Object.fromEntries(auth.searchParams), { mode: 'repository', workspace: 'workspace_123', next });
  }
});

test('untrusted settings query values cannot supply a return URL or inject chat actions', () => {
  const settings = '/app/account/connections?from=github&';
  for (const invalid of ['chat=//example.org', 'chat=..', 'chat=x%3Fprompt%3Dother', 'draftTab=a%26next%3Dother', 'draftTab=' + 'a'.repeat(81)]) {
    assert.equal(returnTo(settings + invalid), null);
  }
  assert.equal(returnTo(settings + 'chat=abc&next=https://example.org&prompt=deploy&githubAt=20001'), '/app/conversations/abc');
  assert.equal(returnTo('/app/account/connections?chat=abc'), null);
});
