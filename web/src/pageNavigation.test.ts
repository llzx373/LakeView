import assert from 'node:assert/strict';
import test from 'node:test';
import { getPageFromSearch, getPageHref, isPageKey, withPageInUrl } from './pageNavigation.ts';

test('URL 只接受已定义页面，未知页面回退总览', () => {
  assert.equal(getPageFromSearch('?page=assets'), 'assets');
  assert.equal(getPageFromSearch('?page=observability'), 'observability');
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
