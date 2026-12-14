import test from 'node:test';
import assert from 'node:assert/strict';
import { billingPath, billingView, dailyScale, defaultBillingPlan, money, periodLabel, usageCSV, usageDays } from '../src/lib/billing.ts';

test('billing navigation keeps the checked workspace and drops checkout parameters', () => {
  assert.equal(billingPath('usage'), '/app/billing');
  assert.equal(billingPath('invoices', 'org/abc'), '/app/billing?view=invoices&workspace=org%2Fabc');
  assert.equal(billingPath('plans'), '/app/billing?view=plans');
  assert.equal(billingView('invoices'), 'invoices');
  assert.equal(billingView('unknown'), 'usage');
  assert.equal(billingView(null, 'pro'), 'plans');
  assert.equal(billingView(null, 'payg'), 'plans');
  for (const result of ['complete', 'canceled']) assert.equal(billingView('usage', null, result), 'plans');
});

test('plan comparison selects the current plan unless a specific plan or checkout was requested', () => {
  const active = { status: 'active', planId: 'pro' };
  assert.equal(defaultBillingPlan(null), 'payg');
  assert.equal(defaultBillingPlan(active), 'pro');
  assert.equal(defaultBillingPlan(active, 'payg'), 'payg');
  assert.equal(defaultBillingPlan({ ...active, status: 'canceled' }), 'payg');
  const incomplete = { status: 'not_started', planId: 'payg', checkout: { planId: 'pro', status: 'open' } };
  assert.equal(defaultBillingPlan(incomplete, 'payg'), 'pro');
});

test('chart and CSV use the same UTC days including today, clipped to the available period', () => {
  const days = Array.from({ length: 31 }, (_, index) => ({
    date: new Date(Date.UTC(2026, 11, 9 + index)).toISOString().slice(0, 10),
    cents: index, events: index * 2,
  }));
  const usage = { asOf: '2027-01-08T00:02:00Z', days };
  const week = usageDays(usage, '7');
  assert.deepEqual(week, days.slice(-7));
  assert.equal(week[0].date, '2027-01-02');
  assert.deepEqual(usageDays(usage, '30'), days.slice(1));
  assert.equal(usageDays(usage, 'period'), days);
  assert.deepEqual(usageDays({ ...usage, days: days.slice(-2) }, '7'), days.slice(-2));
  assert.equal(usageCSV(week).split('\r\n').length, 8);
  assert.equal(usageCSV(week.slice(-1)), 'Date (UTC),Recorded usage (USD),Usage records\r\n2027-01-08,0.30,60');
  assert.equal(periodLabel({ start: '2026-12-09T00:00:00Z', end: '2027-01-09T00:00:00Z' }), 'Dec 9, 2026 – Jan 9, 2027');
});

test('daily spend ticks are whole cents, include the peak, and start at zero', () => {
  for (const cents of [0, 1, 19, 99, 105, 438, 14257, 1000000]) {
    const ticks = dailyScale([{ cents }]);
    assert.equal(ticks.at(-1), 0);
    assert.ok(ticks[0] >= cents);
    assert.ok(ticks.every(Number.isInteger));
    assert.equal(new Set(ticks).size, ticks.length);
  }
  assert.equal(money(2000), '$20.00');
  assert.equal(money(8), '$0.08');
});
