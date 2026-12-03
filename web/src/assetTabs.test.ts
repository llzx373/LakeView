import assert from 'node:assert/strict';
import test from 'node:test';
import { ASSET_TABS, DEFAULT_ASSET_TAB, buildAssetTabs, isAssetTabId, resolveAssetTab } from './assetTabs.ts';
import type { AssetProfile } from './types.ts';

test('本步骤只注册概览页签，不为未实现能力建立空导航', () => {
  assert.deepEqual(ASSET_TABS.map((tab) => tab.id), ['overview']);
  assert.equal(ASSET_TABS[0].label, '概览');
  assert.equal(DEFAULT_ASSET_TAB, 'overview');
  assert.equal(buildAssetTabs().length, 1);
});

test('画像采集后概览页签显示字段数提示，未采集时不显示 0', () => {
  const withFields = buildAssetTabs({ fieldGuide: { fieldCount: 5 } } as unknown as AssetProfile);
  assert.equal(withFields.length, 1);
  assert.equal(withFields[0].hint, '5 字段');
  const withoutFields = buildAssetTabs({ fieldGuide: { fieldCount: 0 } } as unknown as AssetProfile);
  assert.equal(withoutFields[0].hint, undefined);
  assert.equal(buildAssetTabs(null)[0].hint, undefined);
});

test('未知页签回落到概览，而不是渲染不存在的空面板', () => {
  assert.equal(resolveAssetTab('overview'), 'overview');
  assert.equal(resolveAssetTab(' overview '), 'overview');
  assert.equal(resolveAssetTab('schema'), 'overview');
  assert.equal(resolveAssetTab('quality'), 'overview');
  assert.equal(resolveAssetTab(''), 'overview');
  assert.equal(resolveAssetTab(null), 'overview');
  assert.equal(resolveAssetTab(undefined), 'overview');
});

test('页签判断只认已实现页签', () => {
  assert.equal(isAssetTabId('overview'), true);
  assert.equal(isAssetTabId(' overview '), true);
  for (const id of ['schema', 'lineage', 'quality', 'snapshots', 'access', 'usage', 'semantic', '', null, undefined]) {
    assert.equal(isAssetTabId(id), false, `${String(id)} 不应被当作已实现页签`);
  }
});
