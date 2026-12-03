import assert from 'node:assert/strict';
import test from 'node:test';
import {
  assetValue,
  describeAssetField,
  describeSnapshotActivity,
  describeSnapshotActivityLabel,
  formatSnapshotCommittedAt,
  resolveAssetSelection,
  summarizeFormatCoverage,
} from './assetViews.ts';
import type { Asset, EvidenceMeta } from './types.ts';

const demoEvidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置演示目录',
  window: '控制面启动时加载的静态演示目录',
  unit: 'table',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

const assets: Asset[] = [
  {
    id: 'orders',
    name: 'fact_orders',
    namespace: 'lakeview.ods',
    format: 'ICEBERG v2',
    rows: '18.42 亿',
    size: '428.6 TB',
    snapshots: 1284,
    freshness: '4 秒前',
    owner: '交易数据域',
    quality: 99.8,
    schemaVersion: 'v18',
    schemaFields: [{ name: 'order_id', type: 'LONG', nullable: false }],
    currentSnapshotId: '841902761',
    snapshotCommittedAt: '2026-12-03T06:00:00Z',
    compression: 'ZSTD',
    fileFormat: 'PARQUET',
    maintenanceStatus: 'OPTIMIZED',
    snapshotActivity: [42, 58],
    evidence: demoEvidence,
  },
  {
    id: 'events',
    name: 'user_events',
    namespace: 'lakeview.dwd',
    format: 'ICEBERG v2',
    rows: '96.18 亿',
    size: '816.2 TB',
    snapshots: 3286,
    freshness: '2 秒前',
    owner: '用户增长域',
    quality: 99.9,
    schemaVersion: 'v23',
    schemaFields: [{ name: 'event_id', type: 'STRING', nullable: false }],
    currentSnapshotId: '903118472',
    snapshotCommittedAt: '2026-12-03T06:00:02Z',
    compression: 'GZIP',
    fileFormat: 'ORC',
    maintenanceStatus: 'COMPACTION_PENDING',
    snapshotActivity: [24, 31],
    evidence: demoEvidence,
  },
];

test('URL 指定有效资产时优先恢复该资产，窄屏也不例外', () => {
  assert.equal(resolveAssetSelection(assets, 'events', false), 'events');
  assert.equal(resolveAssetSelection(assets, 'events', true), 'events');
  assert.equal(resolveAssetSelection(assets, ' events ', false), 'events');
});

test('URL 指定无效资产时不展示检查器，回落到默认选择', () => {
  assert.equal(resolveAssetSelection(assets, 'missing', true), '');
  assert.equal(resolveAssetSelection(assets, 'missing', false), 'orders');
});

test('显式关闭检查器后桌面端不再自动展开', () => {
  assert.equal(resolveAssetSelection(assets, '', false), '');
  assert.equal(resolveAssetSelection(assets, '   ', false), '');
});

test('桌面默认展示第一项资产详情', () => {
  assert.equal(resolveAssetSelection(assets, undefined, false), 'orders');
});

test('窄屏等待用户选择，不自动遮挡资产列表', () => {
  assert.equal(resolveAssetSelection(assets, undefined, true), '');
});

test('空目录不会生成无效选中项', () => {
  assert.equal(resolveAssetSelection([], undefined, false), '');
  assert.equal(resolveAssetSelection([], undefined, true), '');
  assert.equal(resolveAssetSelection([], 'orders', false), '');
  assert.equal(resolveAssetSelection([], 'orders', true), '');
});

test('目录元数据缺失时统一显示未采集，不回退到默认 Schema', () => {
  assert.equal(assetValue(undefined), '未采集');
  assert.equal(assetValue('   '), '未采集');
  assert.equal(assetValue('v18'), 'v18');
  assert.equal(formatSnapshotCommittedAt(null), '未采集');
  assert.equal(formatSnapshotCommittedAt('not-a-date'), '提交时间无法解析');
  assert.equal(formatSnapshotCommittedAt(new Date(2026, 11, 3, 12, 30).toISOString()), '2026-12-03 12:30');
  assert.equal(describeAssetField({ name: 'order_id', type: 'LONG', nullable: false }), 'LONG · 非空');
  assert.equal(describeAssetField({ name: 'payload', type: '', nullable: true }), '类型未采集 · 可空');
});

test('快照时间条由资产活跃度数组驱动并保留可读数值', () => {
  const bars = describeSnapshotActivity([25, 50, 100]);
  assert.deepEqual(bars.map((bar) => bar.height), [25, 50, 100]);
  assert.deepEqual(bars.map((bar) => bar.active), [false, false, true]);
  assert.deepEqual(describeSnapshotActivity([0, 0]), [
    { value: 0, height: 3, active: false },
    { value: 0, height: 3, active: true },
  ]);
  assert.deepEqual(describeSnapshotActivity([]), []);
  assert.match(describeSnapshotActivityLabel([1200, 340]), /共 2 个窗口：1,200、340/);
  assert.equal(describeSnapshotActivityLabel([]), '快照活跃度未采集');
});

test('格式覆盖由资产数据聚合，并带上聚合来源', () => {
  const coverage = summarizeFormatCoverage(assets);
  assert.equal(coverage.declared, 2);
  assert.equal(coverage.total, 2);
  assert.equal(coverage.format, 'ICEBERG v2');
  assert.equal(coverage.text, '格式覆盖：2 / 2 张表声明为 ICEBERG v2');
  assert.equal(coverage.evidence?.origin, 'demo');
  assert.equal(coverage.evidence?.source, '内置演示目录');
  assert.equal(coverage.evidence?.isEstimate, true);
  assert.match(coverage.evidence?.window ?? '', /聚合 2 张表/);
});

test('混合格式、混合来源与空目录都不会得出统一的格式结论', () => {
  const mixed = summarizeFormatCoverage([assets[0], { ...assets[1], format: 'DELTA' }]);
  assert.equal(mixed.format, null);
  assert.equal(mixed.text, '格式覆盖：2 / 2 张表 · 2 种声明格式');
  assert.equal(mixed.evidence?.origin, 'demo');

  const mixedOrigins = summarizeFormatCoverage([
    assets[0],
    { ...assets[1], evidence: { ...demoEvidence, origin: 'runtime', source: 'iceberg-rest', isEstimate: false } },
  ]);
  assert.equal(mixedOrigins.evidence?.origin, 'unknown');
  assert.match(mixedOrigins.evidence?.source ?? '', /多来源聚合/);

  const empty = summarizeFormatCoverage([]);
  assert.equal(empty.text, '格式覆盖：未采集');
  assert.equal(empty.evidence, null);
  assert.equal(empty.format, null);
});
