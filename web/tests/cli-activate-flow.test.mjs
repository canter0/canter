import test from 'node:test';
import assert from 'node:assert/strict';
import { validCLIFlowID, sanitizeCLIFlowParams, trustedCallbackURL } from '../src/lib/cli-activate-flow.ts';

const VALID_FLOW = 'clr_Abcd-Efgh_123456';

test('flow IDs accept the full base64url alphabet at exact length', () => {
  assert.equal(validCLIFlowID(VALID_FLOW), true);
  assert.equal(validCLIFlowID('clr_1234567890123456'), true);
  assert.equal(validCLIFlowID('clr_Abcd-Efgh_12345'), false, 'too short');
  assert.equal(validCLIFlowID('clr_Abcd-Efgh_1234567'), false, 'too long');
  assert.equal(validCLIFlowID('clr_Abcd+Efgh/123456'), false, 'standard base64 alphabet');
  assert.equal(validCLIFlowID('clr_Abcd.Efgh_123456'), false, 'unexpected character');
  assert.equal(validCLIFlowID('CLR_Abcd-Efgh_123456'), false, 'prefix is case-sensitive');
  assert.equal(validCLIFlowID('clr_'), false);
  assert.equal(validCLIFlowID(''), false);
  assert.equal(validCLIFlowID(16), false, 'non-strings rejected');
});

test('checkout markers are strict', () => {
  assert.deepEqual(sanitizeCLIFlowParams(VALID_FLOW, 'return', ''), { flow: VALID_FLOW, checkout: 'return', request: '' });
  assert.deepEqual(sanitizeCLIFlowParams(VALID_FLOW, 'cancel', ''), { flow: VALID_FLOW, checkout: 'cancel', request: '' });
  assert.equal(sanitizeCLIFlowParams(VALID_FLOW, 'RETURN').checkout, '');
  assert.equal(sanitizeCLIFlowParams(VALID_FLOW, 'resume').checkout, '');
  assert.equal(sanitizeCLIFlowParams(VALID_FLOW, 'cancel ').checkout, '');
  assert.equal(sanitizeCLIFlowParams(VALID_FLOW, '').checkout, '');
});

test('duplicated and non-string query parameters are rejected outright', () => {
  assert.equal(sanitizeCLIFlowParams([VALID_FLOW, VALID_FLOW], 'return').flow, '');
  assert.equal(sanitizeCLIFlowParams([VALID_FLOW, 'clr_zzzz-zzzz_zzzzzz'], 'return').flow, '');
  assert.equal(sanitizeCLIFlowParams(VALID_FLOW, ['return', 'cancel']).checkout, '');
  assert.equal(sanitizeCLIFlowParams(VALID_FLOW, ['return']).checkout, '');
  assert.equal(sanitizeCLIFlowParams(undefined, undefined).flow, '');
  assert.equal(sanitizeCLIFlowParams({ flow: VALID_FLOW }, 'return').flow, '');
  assert.equal(sanitizeCLIFlowParams(42, 'cancel').checkout, 'cancel');
});

test('the automatic request parameter follows the same strict shape', () => {
  assert.equal(sanitizeCLIFlowParams('', '', VALID_FLOW).request, VALID_FLOW);
  assert.equal(sanitizeCLIFlowParams('', '', 'clr_short').request, '');
  assert.equal(sanitizeCLIFlowParams('', '', [VALID_FLOW, VALID_FLOW]).request, '');
  assert.equal(sanitizeCLIFlowParams('', '', 7).request, '');
});

const STATE = 'A'.repeat(43);
const CODE = 'B'.repeat(42) + 'A';
const CALLBACK = `http://127.0.0.1:12345/cli/callback?code=${CODE}&state=${STATE}`;

test('loopback callback URLs are validated narrowly', () => {
  assert.equal(trustedCallbackURL(CALLBACK), CALLBACK);
  for (const bad of [
    'https://127.0.0.1:12345/cli/callback?code=' + CODE + '&state=' + STATE,
    'http://localhost:12345/cli/callback?code=' + CODE + '&state=' + STATE,
    'http://127.0.0.1:80/cli/callback?code=' + CODE + '&state=' + STATE,
    'http://127.0.0.1:1023/cli/callback?code=' + CODE + '&state=' + STATE,
    'http://127.0.0.1/cli/callback?code=' + CODE + '&state=' + STATE,
    'http://127.0.0.1:12345/cli/callback/extra?code=' + CODE + '&state=' + STATE,
    'http://127.0.0.1:12345/cli/callback?code=' + CODE + '&state=' + STATE + '&x=1',
    'http://127.0.0.1:12345/cli/callback?code=' + CODE + '&state=' + STATE + '&state=' + STATE,
    'http://127.0.0.1:12345/cli/callback?code=short&state=' + STATE,
    'http://127.0.0.1:12345/cli/callback?code=' + CODE + '&state=short',
    'http://user@127.0.0.1:12345/cli/callback?code=' + CODE + '&state=' + STATE,
    'http://127.0.0.1:12345/cli/callback?code=' + CODE + '&state=' + STATE + '#frag',
    'not a url',
  ]) {
    assert.equal(trustedCallbackURL(bad), null, bad);
  }
});
