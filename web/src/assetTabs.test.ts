import assert from 'node:assert/strict';
import test from 'node:test';
import {
  ASSET_TABS,
  DEFAULT_ASSET_TAB,
  LINEAGE_ASSET_TAB,
  SCHEMA_ASSET_TAB,
  buildAssetTabs,
  isAssetTabId,
  resolveAssetTab,
} from './assetTabs.ts';
import type { AssetProfile } from './types.ts';

test('已注册页签为概览、Schema 与血缘，未实现能力不建立空导航', () => {
  assert.deepEqual(ASSET_TABS.map((tab) => tab.id), ['overview', 'schema', 'lineage']);
  assert.equal(ASSET_TABS[0].label, '概览');
  assert.equal(ASSET_TABS[1].label, 'Schema');
  assert.equal(ASSET_TABS[2].label, '血缘');
  assert.equal(DEFAULT_ASSET_TAB, 'overview');
  assert.equal(SCHEMA_ASSET_TAB, 'schema');
  assert.equal(LINEAGE_ASSET_TAB, 'lineage');
});

test('Schema 页签只在数据可用时展示', () => {
  assert.deepEqual(buildAssetTabs().map((tab) => tab.id), ['overview']);
  assert.deepEqual(buildAssetTabs(null, { available: false }).map((tab) => tab.id), ['overview']);
  assert.deepEqual(buildAssetTabs(null, { available: true }).map((tab) => tab.id), ['overview', 'schema']);
  const withCount = buildAssetTabs(null, { available: true, fieldCount: 9 });
  assert.equal(withCount.length, 2);
  assert.equal(withCount[1].hint, '9 字段');
  const withoutCount = buildAssetTabs(null, { available: true, fieldCount: 0 });
  assert.equal(withoutCount[1].hint, undefined);
  assert.equal(buildAssetTabs(null, { available: true, fieldCount: Number.NaN })[1].hint, undefined);
});

test('血缘页签只在数据可用时展示，遮罩节点同样视为可用数据', () => {
  assert.deepEqual(buildAssetTabs(null, null, { available: false }).map((tab) => tab.id), ['overview']);
  assert.deepEqual(buildAssetTabs(null, null, { available: true }).map((tab) => tab.id), ['overview', 'lineage']);
  const withCount = buildAssetTabs(null, null, { available: true, nodeCount: 8, maskedCount: 1 });
  assert.equal(withCount.length, 2);
  assert.equal(withCount[1].hint, '8 节点 · 1 受限');
  assert.equal(buildAssetTabs(null, null, { available: true, nodeCount: 8, maskedCount: 0 })[1].hint, '8 节点');
  assert.equal(buildAssetTabs(null, null, { available: true, nodeCount: 0 })[1].hint, undefined);
  assert.equal(buildAssetTabs(null, null, { available: true, nodeCount: Number.NaN })[1].hint, undefined);
  // 权限受限不等于无数据：即使只有遮罩节点，也必须保留血缘页签。
  assert.deepEqual(buildAssetTabs(null, null, { available: true, nodeCount: 1, maskedCount: 1 }).map((tab) => tab.id), ['overview', 'lineage']);
  assert.deepEqual(buildAssetTabs(null, { available: true }, { available: true }).map((tab) => tab.id), ['overview', 'schema', 'lineage']);
});

test('概览页签继续显示画像字段数提示，未采集时不显示 0', () => {
  const withFields = buildAssetTabs({ fieldGuide: { fieldCount: 5 } } as unknown as AssetProfile);
  assert.equal(withFields.length, 1);
  assert.equal(withFields[0].hint, '5 字段');
  const withoutFields = buildAssetTabs({ fieldGuide: { fieldCount: 0 } } as unknown as AssetProfile);
  assert.equal(withoutFields[0].hint, undefined);
  assert.equal(buildAssetTabs(null)[0].hint, undefined);
});

test('未知页签回落到概览；Schema / 血缘无数据时同样回落，不渲染空面板', () => {
  assert.equal(resolveAssetTab('overview'), 'overview');
  assert.equal(resolveAssetTab(' overview '), 'overview');
  assert.equal(resolveAssetTab('schema'), 'schema');
  assert.equal(resolveAssetTab(' schema '), 'schema');
  assert.equal(resolveAssetTab('schema', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('lineage'), 'lineage');
  assert.equal(resolveAssetTab(' lineage '), 'lineage');
  assert.equal(resolveAssetTab('lineage', buildAssetTabs(null, { available: true })), 'overview');
  assert.equal(resolveAssetTab('lineage', buildAssetTabs(null, null, { available: true })), 'lineage');
  assert.equal(resolveAssetTab('quality'), 'overview');
  assert.equal(resolveAssetTab(''), 'overview');
  assert.equal(resolveAssetTab(null), 'overview');
  assert.equal(resolveAssetTab(undefined), 'overview');
  assert.equal(resolveAssetTab('schema', []), 'overview');
});

test('页签判断只认已实现页签', () => {
  assert.equal(isAssetTabId('overview'), true);
  assert.equal(isAssetTabId('schema'), true);
  assert.equal(isAssetTabId('lineage'), true);
  assert.equal(isAssetTabId(' schema '), true);
  assert.equal(isAssetTabId(' lineage '), true);
  for (const id of ['quality', 'snapshots', 'access', 'usage', 'semantic', '', null, undefined]) {
    assert.equal(isAssetTabId(id), false, `${String(id)} 不应被当作已实现页签`);
  }
  assert.equal(isAssetTabId('schema', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('schema', buildAssetTabs(null, { available: true })), true);
  assert.equal(isAssetTabId('lineage', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('lineage', buildAssetTabs(null, null, { available: true })), true);
});
