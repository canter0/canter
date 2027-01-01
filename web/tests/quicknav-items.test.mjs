import test from 'node:test';
import assert from 'node:assert/strict';
import {productTitle, quicknavItems, quicknavFooterItems, quicknavWorkspaceItems, studioNavItems} from '../src/lib/quicknav-items.ts';

const catalog = [
  {id:'wrens',name:'Wrens',description:'',enabled:true,alwaysOn:true},
  {id:'sandboxes',name:'Sandboxes',description:'',enabled:false,alwaysOn:false},
];
test('quicknav lists home and enabled destinations without a product catalog', () => {
  const items = quicknavItems(catalog);
  assert.deepEqual(items.map(item => item.href), ['/app','/app/wrens']);
  assert.equal(items[1].wren, true);
});
test('Studio lists available infrastructure and keeps chat tools out of navigation', () => {
  assert.deepEqual(studioNavItems(catalog).map(x => x.href), ['/app/studio','/app/vps']);
  const enabled = [...catalog.map(p => ({...p,enabled:true})), {id:'ci',name:'CI',enabled:true}];
  assert.deepEqual(studioNavItems(enabled).map(x => x.href), ['/app/studio','/app/sandboxes','/app/ci','/app/vps']);
});
test('enabling a product adds its icon without reload', () => {
  const items = quicknavItems(catalog.map(product => product.id==='sandboxes' ? {...product, enabled:true} : product));
  assert.deepEqual(items.map(item => item.href), ['/app','/app/wrens','/app/sandboxes']);
  assert.equal(items[2].icon, 'sandbox');
});
test('unknown or missing products never appear', () => {
  const items = quicknavItems([...catalog, {id:'future',name:'Future',description:'',enabled:true,alwaysOn:false}]);
  assert.deepEqual(items.map(item => item.href), ['/app','/app/wrens']);
  assert.deepEqual(quicknavItems(undefined).map(item => item.href), ['/app']);
});
test('quicknav previews recent conversations on home and describes products', () => {
  const items = quicknavItems([{id:'wrens',name:'Wrens',description:'Persistent agents.',enabled:true,alwaysOn:true}]);
  assert.equal(items[0].preview, 'recent');
  assert.equal(items[1].preview, 'product');
  assert.equal(items[1].description, 'Persistent agents.');
  assert.equal(items.length, 2);
});
test('workspace destinations remain reachable without the sidebar and Settings only appears in the header', () => {
  assert.deepEqual(quicknavWorkspaceItems.map(item => item.href), ['/app/system','/app/changes','/app/agents','/app/billing']);
  assert.deepEqual(quicknavFooterItems.map(item => item.href), ['/app/customize']);
});

test('product tabs have their destination title before the page mounts', () => {
  assert.equal(productTitle('/app/ci'), 'CI');
  assert.equal(productTitle('/app/sandboxes'), 'Sandboxes');
  assert.equal(productTitle('/app/sandboxes/developers'), 'CLI and SDK');
  assert.equal(productTitle('/app/sandboxes/library'), 'Saved environments');
  assert.equal(productTitle('/app/sandboxes/super'), 'Super Sandboxes');
  assert.equal(productTitle('/app/sandboxes/super/one'), 'Super Sandbox');
  assert.equal(productTitle('/app/sandboxes/one'), 'Sandbox');
  assert.equal(productTitle('/app/settings'), undefined);
});
