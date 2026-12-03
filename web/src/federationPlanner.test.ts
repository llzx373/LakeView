import assert from 'node:assert/strict';
import test from 'node:test';
import { applyIntentHints, changeFederationKind, createFederationDraft, validateFederationDraft } from './federationPlanner.ts';

test('Intent 只根据显式关键词建议连接类型和访问意图', () => {
  const draft = { ...createFederationDraft(), intent: '通过 PostgreSQL FDW 查询订单库，只读，复核 PII。' };
  const hinted = applyIntentHints(draft);
  assert.equal(hinted.kind, 'fdw');
  assert.equal(hinted.provider, 'postgres');
  assert.equal(hinted.access, 'read-only');
  assert.equal(hinted.excludeSensitive, true);
  assert.equal(hinted.name, '');
  assert.equal(hinted.endpoint, '');
  const oracle = applyIntentHints({ ...draft, intent: '生成 Oracle DBLink 读写方案' });
  assert.equal(oracle.provider, 'oracle');
  assert.equal(oracle.access, 'read-write');
});

test('结构化配置动态校验名称、端点和 Warehouse', () => {
  const draft = createFederationDraft();
  assert.deepEqual(Object.keys(validateFederationDraft(draft)).sort(), ['endpoint', 'intent', 'name']);
  const invalid = { ...draft, intent: '接入订单目录', name: 'bad-name', endpoint: 'host\nDROP', database: '' };
  assert.deepEqual(Object.keys(validateFederationDraft(invalid)).sort(), ['database', 'endpoint', 'name']);
  const valid = { ...draft, intent: '接入订单目录', name: 'orders_catalog', endpoint: 'iceberg.internal:8181' };
  assert.deepEqual(validateFederationDraft(valid), {});
});

test('切换连接类型不会遗留 Iceberg Warehouse 到 FDW', () => {
  const catalog = createFederationDraft();
  const fdw = changeFederationKind(catalog, 'fdw');
  assert.equal(fdw.provider, 'postgres');
  assert.equal(fdw.database, '');
  assert.equal(changeFederationKind(fdw, 'catalog').provider, 'iceberg-rest');
});
