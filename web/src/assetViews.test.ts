import assert from 'node:assert/strict';
import test from 'node:test';
import { getInitialAssetSelection } from './assetViews.ts';
import type { Asset } from './types.ts';

const assets = [
  { id: 'orders', name: 'fact_orders' },
  { id: 'events', name: 'user_events' },
] as Asset[];

test('桌面默认展示第一项资产详情', () => {
  assert.equal(getInitialAssetSelection(assets, false), 'orders');
});

test('窄屏等待用户选择，不自动遮挡资产列表', () => {
  assert.equal(getInitialAssetSelection(assets, true), '');
});

test('空目录不会生成无效选中项', () => {
  assert.equal(getInitialAssetSelection([], false), '');
  assert.equal(getInitialAssetSelection([], true), '');
});
