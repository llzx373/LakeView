import assert from 'node:assert/strict';
import test from 'node:test';
import type { FederationConnection, FederationQueryStage, FederationWorkspace } from './types.ts';
import { filterFederationConnections, formatFederationBytes, getFederationCounts, getInitialMapping, getMappingCounts, getQueryStageTotal, hasFederationIssue } from './federation.ts';

const connection = (overrides: Partial<FederationConnection> = {}): FederationConnection => ({
  id: 'catalog-demo', name: '订单 Catalog', kind: 'catalog', provider: 'Iceberg REST', description: '', origin: 'demo', status: 'healthy', access: 'read-only', endpoint: 'catalog.internal', localName: 'orders', owner: '交易域', syncScope: 'orders', capabilities: [], health: [],
  mappings: [
    { id: 'synced', remoteName: 'orders', localName: 'local_orders', remoteType: 'BIGINT', localType: 'BIGINT', status: 'synced', detail: '' },
    { id: 'drifted', remoteName: 'items', localName: 'local_items', remoteType: 'DECIMAL(14,2)', localType: 'DECIMAL(12,2)', status: 'drifted', detail: '' },
  ],
  ...overrides,
});

test('联邦摘要与筛选保持 Catalog、FDW 和待处理语义分离', () => {
  const catalog = connection();
  const fdw = connection({ id: 'fdw-demo', name: '订单 FDW', kind: 'fdw', mappings: [] });
  const workspace: FederationWorkspace = { connections: [catalog, fdw], plans: [] };
  assert.deepEqual(getFederationCounts(workspace), { total: 2, catalogs: 1, fdw: 1, issues: 1, plans: 0, demos: 2 });
  assert.equal(hasFederationIssue(catalog), true);
  assert.equal(hasFederationIssue(fdw), false);
  assert.deepEqual(filterFederationConnections(workspace.connections, '', 'fdw').map((item) => item.id), ['fdw-demo']);
  assert.deepEqual(filterFederationConnections(workspace.connections, 'items', 'all'), []);
  assert.deepEqual(filterFederationConnections(workspace.connections, 'catalog.internal', 'issues').map((item) => item.id), ['catalog-demo']);
});

test('默认映射优先暴露漂移，并保留完整状态计数', () => {
  const mappings = connection().mappings;
  assert.equal(getInitialMapping(mappings)?.id, 'drifted');
  assert.deepEqual(getMappingCounts(mappings), { synced: 1, attention: 1, unverified: 0 });
  assert.equal(getInitialMapping([]), undefined);
});

test('X-Ray 只合计已采集阶段，不把缺失值当成零完成度', () => {
  const stages: FederationQueryStage[] = [
    { id: 'a', label: '远端', location: 'REMOTE', latencyMs: 12.5, rows: null, bytes: null, status: 'healthy', detail: '' },
    { id: 'b', label: '网络', location: 'NETWORK', latencyMs: 3.5, rows: 10, bytes: 2048, status: 'healthy', detail: '' },
  ];
  assert.deepEqual(getQueryStageTotal(stages), { observedStages: 2, totalMs: 16, complete: true });
  assert.deepEqual(getQueryStageTotal([...stages, { ...stages[0], id: 'c', latencyMs: null }]), { observedStages: 2, totalMs: 16, complete: false });
  assert.deepEqual(getQueryStageTotal([]), { observedStages: 0, totalMs: 0, complete: false });
  assert.equal(formatFederationBytes(null), '未采集');
  assert.equal(formatFederationBytes(2048), '2.0 KiB');
});
