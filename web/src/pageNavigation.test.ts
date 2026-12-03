import assert from 'node:assert/strict';
import test from 'node:test';
import { getAssetFromSearch, getFederationFromSearch, getPageFromSearch, getPageHref, getPipelineFromSearch, isPageKey, withAssetInUrl, withFederationInUrl, withPageInUrl, withPipelineInUrl } from './pageNavigation.ts';

test('URL 只接受已定义页面，未知页面回退总览', () => {
  assert.equal(getPageFromSearch('?page=assets'), 'assets');
  assert.equal(getPageFromSearch('?page=observability'), 'observability');
  assert.equal(getPageFromSearch('?page=federation'), 'federation');
  assert.equal(getPageFromSearch('?page=unknown'), 'overview');
  assert.equal(getPageFromSearch(''), 'overview');
  assert.equal(isPageKey('pipelines'), true);
  assert.equal(isPageKey('admin'), false);
  assert.equal(isPageKey(null), false);
});

test('导航链接可分享且更新 URL 时保留其他参数和锚点', () => {
  assert.equal(getPageHref('infrastructure'), '?page=infrastructure');
  assert.equal(withPageInUrl('assets', 'http://localhost:5173/?debug=animation#metrics'), '/?debug=animation&page=assets#metrics');
  assert.equal(withPageInUrl('pipelines', 'http://localhost:5173/?page=assets'), '/?page=pipelines');
});

test('链路上下文可分享、清除并保留页面参数', () => {
  assert.equal(getPipelineFromSearch('?page=pipelines&pipeline=pipe-orders'), 'pipe-orders');
  assert.equal(getPipelineFromSearch('?pipeline='), undefined);
  assert.equal(withPipelineInUrl('pipe-orders', 'http://localhost:5173/?page=pipelines#evidence'), '/?page=pipelines&pipeline=pipe-orders#evidence');
  assert.equal(withPipelineInUrl(undefined, 'http://localhost:5173/?page=pipelines&pipeline=pipe-orders#evidence'), '/?page=pipelines#evidence');
});

test('联邦连接上下文可分享、清除并保留页面参数', () => {
  assert.equal(getFederationFromSearch('?page=federation&federation=glue-orders-demo'), 'glue-orders-demo');
  assert.equal(getFederationFromSearch('?federation='), undefined);
  assert.equal(withFederationInUrl('pg-orders-demo', 'http://localhost:5173/?page=federation#mirror'), '/?page=federation&federation=pg-orders-demo#mirror');
  assert.equal(withFederationInUrl(undefined, 'http://localhost:5173/?page=federation&federation=pg-orders-demo#mirror'), '/?page=federation#mirror');
});

test('资产上下文可分享、清除并保留页面参数', () => {
  assert.equal(getAssetFromSearch('?page=assets&asset=orders'), 'orders');
  assert.equal(getAssetFromSearch('?page=assets&asset=%20events%20'), 'events');
  assert.equal(getAssetFromSearch('?asset='), undefined);
  assert.equal(getAssetFromSearch('?asset=%20%20'), undefined);
  assert.equal(getAssetFromSearch(''), undefined);
  assert.equal(withAssetInUrl('customer', 'http://localhost:5173/?page=assets#schema'), '/?page=assets&asset=customer#schema');
  assert.equal(withAssetInUrl(undefined, 'http://localhost:5173/?page=assets&asset=orders#schema'), '/?page=assets#schema');
  assert.equal(withAssetInUrl('events', 'http://localhost:5173/?debug=animation&asset=orders'), '/?debug=animation&asset=events');
});
