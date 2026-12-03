import assert from 'node:assert/strict';
import test from 'node:test';
import { classifyRecordResult, classifyResourceResult } from './useResource.ts';

const evidence = { origin: 'runtime' as const, observedAt: '2026-12-03T10:00:00Z', source: 'podman stats', window: '最近一次采样', isEstimate: false };

test('classifyResourceResult 把 HTTP 状态映射为可区分的空状态', () => {
  assert.deepEqual(classifyResourceResult(404, null), { state: 'not-connected', data: null, reason: '接口尚未接入或尚未部署' });
  assert.deepEqual(classifyResourceResult(403, { error: 'denied' }), { state: 'permission-denied', data: null, reason: '当前身份无权读取该数据（HTTP 403）' });
  assert.equal(classifyResourceResult(401, null).state, 'permission-denied');
  assert.deepEqual(classifyResourceResult(503, null), { state: 'collection-failed', data: null, reason: '采集服务返回 HTTP 503' });
  assert.deepEqual(classifyResourceResult(null, null), { state: 'collection-failed', data: null, reason: '请求未完成 · 网络或控制面不可达' });
  assert.equal(classifyResourceResult(418, null).state, 'collection-failed');
});

test('classifyResourceResult 区分空数组与已采集数组', () => {
  assert.deepEqual(classifyResourceResult<string>(200, ['orders']), { state: 'collected', data: ['orders'], reason: '' });
  assert.deepEqual(classifyResourceResult<string>(200, []), { state: 'empty', data: [], reason: '已采集，但当前范围内没有任何记录' });
  assert.equal(classifyResourceResult(204, undefined).state, 'collection-failed');
});

test('classifyResourceResult 尊重 Collection 外壳自带状态与证据', () => {
  const collected = classifyResourceResult<{ id: string }>(200, { state: 'collected', items: [{ id: 'orders' }], evidence });
  assert.equal(collected.state, 'collected');
  assert.deepEqual(collected.data, [{ id: 'orders' }]);
  assert.equal(collected.evidence?.source, 'podman stats');

  const denied = classifyResourceResult(200, { state: 'permission-denied', items: [], evidence, reason: '需要审计角色' });
  assert.equal(denied.state, 'permission-denied');
  assert.equal(denied.reason, '需要审计角色');
  assert.deepEqual(denied.data, []);

  const empty = classifyResourceResult(200, { state: 'empty', items: [], evidence });
  assert.equal(empty.state, 'empty');
  assert.match(empty.reason, /没有任何记录/);

  const unknownState = classifyResourceResult(200, { state: 'mystery', items: [], evidence });
  assert.equal(unknownState.state, 'empty', '未知外壳状态回落到空集合而不是已采集');

  const malformed = classifyResourceResult(200, { state: 'collected', items: 'nope', evidence });
  assert.equal(malformed.state, 'empty');
});

test('classifyResourceResult 不把无法识别的响应当作成功', () => {
  assert.equal(classifyResourceResult(200, 'ok').state, 'collection-failed');
  assert.equal(classifyResourceResult(200, null).state, 'collection-failed');
  assert.equal(classifyResourceResult(200, { message: 'hi' }).state, 'collection-failed');
});

test('classifyRecordResult 识别 Record 外壳并保留证据与原因', () => {
  const collected = classifyRecordResult<{ assetId: string }>(200, { state: 'collected', value: { assetId: 'orders' }, evidence });
  assert.deepEqual(collected, {
    state: 'collected',
    value: { assetId: 'orders' },
    reason: '',
    evidence,
    observedAt: '2026-12-03T10:00:00Z',
  });
  const denied = classifyRecordResult(200, { state: 'permission-denied', value: null, evidence, reason: '需要审计角色' });
  assert.equal(denied.state, 'permission-denied');
  assert.equal(denied.value, null);
  assert.equal(denied.reason, '需要审计角色');
});

test('classifyRecordResult 把 404 视为未接入并优先采用后端原因', () => {
  const missing = classifyRecordResult(404, {
    state: 'not-connected',
    value: null,
    evidence,
    reason: '当前目录中不存在 id 为 "missing" 的资产',
  });
  assert.equal(missing.state, 'not-connected');
  assert.equal(missing.value, null);
  assert.match(missing.reason, /当前目录中不存在/);
  assert.equal(missing.evidence?.source, 'podman stats');

  const legacyMissing = classifyRecordResult(404, { error: 'not found' });
  assert.equal(legacyMissing.state, 'not-connected');
  assert.equal(legacyMissing.reason, '接口尚未接入或尚未部署');
});

test('classifyRecordResult 区分权限受限、空值与无法识别的响应', () => {
  const denied = classifyRecordResult(403, null);
  assert.equal(denied.state, 'permission-denied');
  assert.match(denied.reason, /HTTP 403/);

  const declaredEmpty = classifyRecordResult(200, { state: 'collected', value: null, evidence });
  assert.equal(declaredEmpty.state, 'empty');
  assert.equal(declaredEmpty.value, null);
  assert.match(declaredEmpty.reason, /没有返回该资产的画像内容/);

  assert.equal(classifyRecordResult(200, { assetId: 'orders' }).state, 'collection-failed');
  assert.equal(classifyRecordResult(200, 'ok').state, 'collection-failed');
  assert.equal(classifyRecordResult(null, null).state, 'collection-failed');
  assert.equal(classifyRecordResult(204, undefined).state, 'collection-failed');
});
