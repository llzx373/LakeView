import assert from 'node:assert/strict';
import test from 'node:test';
import type { Snapshot } from './types.ts';
import { normalizeSnapshot } from './snapshotCompatibility.ts';

test('旧后端缺少 Federation 时返回可渲染的空工作区且不修改原快照', () => {
  const legacy = { sampleId: 7 } as Snapshot;
  const normalized = normalizeSnapshot(legacy);
  assert.deepEqual(normalized.federation, { connections: [], plans: [] });
  assert.equal(normalized.sampleId, 7);
  assert.equal(legacy.federation, undefined);
});

test('部分旧连接字段为 null 时统一恢复数组和查询阶段契约', () => {
  const snapshot = {
    sampleId: 8,
    federation: {
      connections: [{ id: 'legacy', capabilities: null, health: null, mappings: null, query: { id: 'query', stages: null } }],
      plans: [{ id: 'plan', steps: null, warnings: null }],
    },
  } as unknown as Snapshot;
  const normalized = normalizeSnapshot(snapshot);
  assert.deepEqual(normalized.federation.connections[0].capabilities, []);
  assert.deepEqual(normalized.federation.connections[0].health, []);
  assert.deepEqual(normalized.federation.connections[0].mappings, []);
  assert.deepEqual(normalized.federation.connections[0].query?.stages, []);
  assert.deepEqual(normalized.federation.plans[0].steps, []);
  assert.deepEqual(normalized.federation.plans[0].warnings, []);
});
