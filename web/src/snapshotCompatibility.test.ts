import assert from 'node:assert/strict';
import test from 'node:test';
import type { Asset, Snapshot } from './types.ts';
import { LEGACY_EVIDENCE, normalizeAssets, normalizeSnapshot } from './snapshotCompatibility.ts';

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

test('旧指标缺少证据时标记为来源未标注而不是已采集', () => {
  const legacy = {
    sampleId: 9,
    metrics: [{ id: 'throughput', label: '吞吐', value: '1.20', unit: 'K evt/s', delta: '+1%', trend: 'up', hint: '旧文案' }],
  } as unknown as Snapshot;
  const normalized = normalizeSnapshot(legacy);
  assert.equal(normalized.metrics.length, 1);
  assert.deepEqual(normalized.metrics[0].evidence, LEGACY_EVIDENCE);
  assert.equal(normalized.metrics[0].evidence.origin, 'unknown');
  assert.equal(normalized.metrics[0].hint, '旧文案');
  assert.equal(legacy.metrics?.[0]?.evidence, undefined, '不得修改原 payload');
});

test('已有证据保留来源并补齐缺省字段', () => {
  const snapshot = {
    sampleId: 10,
    metrics: [{ id: 'jobs', evidence: { origin: 'runtime', source: 'podman stats', window: '最近一次采样' } }],
    capacity: {
      configured: { value: 12524, unit: 'MiB', evidence: { origin: 'configuration', source: 'deploy/start.sh', window: '静态声明' } },
      observed: null,
      simulated: { value: 0, unit: 'MiB' },
    },
  } as unknown as Snapshot;
  const normalized = normalizeSnapshot(snapshot);
  assert.deepEqual(normalized.metrics[0].evidence, {
    origin: 'runtime',
    observedAt: null,
    source: 'podman stats',
    window: '最近一次采样',
    unit: undefined,
    isEstimate: false,
    retention: undefined,
  });
  assert.equal(normalized.capacity.configured?.value, 12524);
  assert.equal(normalized.capacity.configured?.evidence.origin, 'configuration');
  assert.equal(normalized.capacity.observed, null);
  assert.equal(normalized.capacity.used, null);
  assert.equal(normalized.capacity.simulated?.value, 0);
  assert.equal(normalized.capacity.simulated?.evidence.origin, 'unknown');
});

test('旧快照没有 capacity 时保持空对象而不是伪造 0 容量', () => {
  const normalized = normalizeSnapshot({ sampleId: 11 } as Snapshot);
  assert.deepEqual(normalized.capacity, {});
  assert.equal(normalized.metrics?.length, 0);
  assert.deepEqual(normalized.assets, []);
});

test('旧版资产缺少目录元数据时保持未采集，不伪造默认 Schema', () => {
  const legacy = {
    sampleId: 12,
    assets: [{ id: 'orders', name: 'fact_orders', namespace: 'lakeview.ods', format: 'ICEBERG v2', rows: '18.42 亿', size: '428.6 TB', snapshots: 1284, freshness: '4 秒前', owner: '交易数据域', quality: 99.8 }],
  } as unknown as Snapshot;
  const [asset] = normalizeSnapshot(legacy).assets;
  assert.deepEqual(asset.schemaFields, []);
  assert.deepEqual(asset.snapshotActivity, []);
  assert.equal(asset.schemaVersion, undefined);
  assert.equal(asset.currentSnapshotId, undefined);
  assert.equal(asset.snapshotCommittedAt, null);
  assert.equal(asset.compression, undefined);
  assert.equal(asset.fileFormat, undefined);
  assert.equal(asset.maintenanceStatus, undefined);
  assert.deepEqual(asset.evidence, LEGACY_EVIDENCE);
  // 旧的固定质量分没有规则证据，迁移时必须变成未采集，不得保留 99.8。
  assert.equal(asset.quality.scoreState, 'not-collected');
  assert.equal(asset.quality.score, null);
  assert.equal(asset.quality.ruleCount, 0);
  assert.equal((legacy.assets[0] as { schemaFields?: unknown }).schemaFields, undefined, '不得修改原 payload');
});

test('目录元数据保留资产模型值，并剔除无法渲染的字段与柱状值', () => {
  const snapshot = {
    sampleId: 13,
    assets: [{
      id: 'events',
      name: 'user_events',
      namespace: 'lakeview.dwd',
      format: 'ICEBERG v2',
      rows: '96.18 亿',
      size: '816.2 TB',
      snapshots: 3286,
      freshness: '2 秒前',
      owner: '用户增长域',
      quality: { scoreState: 'calculated', score: 83.3, ruleCount: 3, failedRuleCount: 0, warningRuleCount: 1, openIncidentCount: 1, isEstimate: true, evidence: { origin: 'demo', source: '内置质量演示数据', window: '质量摘要', isEstimate: true } },
      schemaVersion: 'v23',
      schemaFields: [
        { name: 'event_id', type: 'STRING', nullable: false, comment: '事件主键' },
        { name: '   ', type: 'LONG', nullable: true },
      ],
      currentSnapshotId: '903118472',
      snapshotCommittedAt: '2026-12-03T06:00:02Z',
      compression: 'GZIP',
      fileFormat: 'ORC',
      maintenanceStatus: 'COMPACTION_PENDING',
      snapshotActivity: [24, Number.NaN, Number.POSITIVE_INFINITY, 31],
      evidence: { origin: 'demo', source: '内置演示目录', window: '静态演示目录', isEstimate: true },
    }],
  } as unknown as Snapshot;
  const [asset] = normalizeSnapshot(snapshot).assets;
  assert.deepEqual(asset.schemaFields, [{ name: 'event_id', type: 'STRING', nullable: false, comment: '事件主键' }]);
  assert.deepEqual(asset.snapshotActivity, [24, 31]);
  assert.equal(asset.schemaVersion, 'v23');
  assert.equal(asset.currentSnapshotId, '903118472');
  assert.equal(asset.snapshotCommittedAt, '2026-12-03T06:00:02Z');
  assert.equal(asset.compression, 'GZIP');
  assert.equal(asset.fileFormat, 'ORC');
  assert.equal(asset.maintenanceStatus, 'COMPACTION_PENDING');
  assert.equal(asset.evidence?.origin, 'demo');
  assert.equal(asset.evidence?.isEstimate, true);
  assert.equal(asset.quality.scoreState, 'calculated');
  assert.equal(asset.quality.score, 83.3);
  assert.equal(asset.quality.ruleCount, 3);
  assert.equal(asset.quality.evidence.source, '内置质量演示数据');
});

test('无法解析的提交时间与缺失资产列表都按未采集处理', () => {
  const assets = normalizeAssets([{ id: 'legacy', snapshotCommittedAt: 'not-a-date', snapshotActivity: null }] as unknown as Asset[]);
  assert.equal(assets[0].snapshotCommittedAt, null);
  assert.deepEqual(assets[0].snapshotActivity, []);
  assert.deepEqual(normalizeAssets(null), []);
});
