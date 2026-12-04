import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import type { ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  AutoMaintenance,
  EvidenceMeta,
  MaintenanceDetail,
  MaintenanceHistory,
  MaintenanceOperationOption,
  SnapshotBlock,
  SnapshotDetail,
  SnapshotList,
  SnapshotRefs,
  SnapshotRetention,
  TableFileStats,
  TablePartitionStats,
  TableSnapshot,
  MetadataState,
} from '../../types.ts';

let server: ViteDevServer;
let AssetSnapshotsView: (props: Record<string, unknown>) => ReactElement;
let MaintenanceRequestDialog: (props: Record<string, unknown>) => ReactElement;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
  const module = await server.ssrLoadModule('/src/components/asset/AssetSnapshots.tsx');
  AssetSnapshotsView = module.AssetSnapshotsView;
  const dialogModule = await server.ssrLoadModule('/src/components/asset/MaintenanceRequestDialog.tsx');
  MaintenanceRequestDialog = dialogModule.MaintenanceRequestDialog;
});

after(async () => {
  await server.close();
});

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置快照演示数据',
  window: '快照与维护语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function collected<T>(value: T): SnapshotBlock<T> {
  return { collected: true, value, evidence };
}

function missing<T>(reason: string): SnapshotBlock<T> {
  return { collected: false, reason, value: null, evidence };
}

const currentSnapshot: TableSnapshot = {
  snapshotId: '918736500',
  parentSnapshotId: '918728581',
  committedAt: '2026-12-03T10:00:00Z',
  committedBy: 'Spark 清结算作业',
  operation: 'append',
  summary: { addedRecords: 8_400_000, deletedRecords: 120_000, addedFiles: 520, deletedFiles: 12, addedBytes: 4_600_000_000, deletedBytes: 90_000_000 },
  manifestCount: 96,
  manifestBytes: 20_000_000,
  isCurrent: true,
};

const snapshotList: SnapshotList = {
  limit: 10,
  returnedCount: 2,
  lifetimeSnapshotCount: 1642,
  retainedSnapshotCount: 10,
  expiredSnapshotCount: 6,
  snapshots: [
    currentSnapshot,
    { ...currentSnapshot, snapshotId: '918720662', isCurrent: false, committedAt: '2026-11-10T10:00:00Z', operation: 'overwrite' },
  ],
  activity: Array.from({ length: 8 }, (_, index) => ({
    index,
    startAt: '2026-11-01T00:00:00Z',
    endAt: '2026-11-06T00:00:00Z',
    commitCount: index + 1,
    addedRecords: 1000,
    deletedRecords: 100,
    addedBytes: 10_000,
  })),
  note: '演示快照列表',
};

const refs: SnapshotRefs = {
  branches: [{ name: 'main', type: 'branch', snapshotId: '918736500', retentionPolicy: '分支保留 30 天', maxRefAge: '30 天' }],
  tags: [{ name: 'audit-2026-10', type: 'tag', snapshotId: '918720662', retentionPolicy: '审计标签保留 1 年', maxRefAge: '365 天' }],
  rollbackPoints: [
    { snapshotId: '918736500', committedAt: '2026-12-03T10:00:00Z', refName: 'main', reason: '月结前回滚点', withinRetention: true },
    { snapshotId: '918720662', committedAt: '2026-11-10T10:00:00Z', refName: 'main', reason: '旧回滚点', withinRetention: false },
  ],
  currentBranch: 'main',
  note: '演示引用',
};

const retention: SnapshotRetention = {
  policy: {
    maxSnapshotCount: 10,
    maxSnapshotAgeDays: 30,
    minSnapshotsToKeep: 5,
    expiryWarningDays: 7,
    source: 'Catalog 默认 history.expire.*',
    evidence,
  },
  timeTravel: {
    earliestAt: '2026-11-10T00:00:00Z',
    earliestSnapshotId: '918720662',
    latestAt: '2026-12-03T10:00:00Z',
    latestSnapshotId: '918736500',
    retainedSnapshotCount: 10,
    excludedSnapshotCount: 6,
    basis: '由 16 个快照与保留策略推导',
    note: '最早可查询时间由仍保留的最旧快照决定',
  },
  expiring: [
    { snapshotId: '918720662', committedAt: '2026-11-10T00:00:00Z', expiresAt: '2026-12-10T00:00:00Z', daysUntilExpiry: 7, trigger: 'retention-age', reason: '还有 7 天超出保留天数（30 天）' },
  ],
  note: '保留说明',
};

const files: TableFileStats = {
  dataFileCount: 10_950,
  dataBytes: 1_300_000_000_000,
  averageFileBytes: 118_000_000,
  p50FileBytes: 96_000_000,
  p95FileBytes: 160_000_000,
  smallFileThresholdBytes: 67_108_864,
  smallFileRatioWarnThreshold: 0.2,
  smallFileCount: 150,
  smallFileRatio: 0.0137,
  fileSizeBuckets: [
    { label: '< 1 MiB', lowerBytes: 0, upperBytes: 1_048_576, fileCount: 0, bytes: 0 },
    { label: '1–16 MiB', lowerBytes: 1_048_576, upperBytes: 16_777_216, fileCount: 0, bytes: 0 },
    { label: '16–64 MiB', lowerBytes: 16_777_216, upperBytes: 67_108_864, fileCount: 150, bytes: 1_200_000_000 },
    { label: '64–256 MiB', lowerBytes: 67_108_864, upperBytes: 268_435_456, fileCount: 10_800, bytes: 1_290_000_000_000 },
    { label: '≥ 256 MiB', lowerBytes: 268_435_456, upperBytes: null, fileCount: 0, bytes: 0 },
  ],
  deleteFiles: {
    positionDeleteFileCount: 6000,
    positionDeleteBytes: 3_400_000_000,
    equalityDeleteFileCount: 400,
    equalityDeleteBytes: 96_000_000,
    danglingDeleteFileCount: 0,
    danglingDeleteBytes: 0,
  },
  orphanFileCount: 320,
  orphanBytes: 12_800_000_000,
  activeBytes: 1_303_496_000_000,
  reclaimableBytes: 12_800_000_000,
  metadataBytes: 40_000_000,
  note: '文件健康说明',
  evidence,
};

const partitions: TablePartitionStats = {
  partitionCount: 24,
  partitionField: 'settled_at · month / currency · identity',
  listedPartitionCount: 2,
  partitions: [
    { partition: 'settled_at=2026-12', fileCount: 1380, bytes: 62_000_000_000, recordCount: 41_000_000, isHottest: true },
    { partition: 'settled_at=2026-11', fileCount: 1320, bytes: 59_000_000_000, recordCount: 39_000_000, isHottest: false },
  ],
  hottest: { partition: 'settled_at=2026-12', fileCount: 1380, bytes: 62_000_000_000, recordCount: 41_000_000, isHottest: true },
  skew: {
    hottestShare: 0.51,
    p95P50Ratio: 1.05,
    threshold: { hottestShareMax: 0.35, p95P50RatioMax: 2.5, source: '演示阈值' },
    exceeded: true,
    measure: '最热分区文件占比 51.1%（阈值 35.0%）；分区文件数 P95/P50 = 1.05（阈值 2.50）',
  },
  note: '仅列出文件数最高的分区',
  evidence,
};

const metadata: MetadataState = {
  metadataFileLocation: 's3://lakeview-prod/warehouse/lakeview/dws/payment_wide/metadata/v63.metadata.json',
  manifestCount: 108,
  manifestBytes: 40_000_000,
  oldMetadataFileCount: 18,
  statisticsComputedAt: '2026-11-27T10:00:00Z',
  statisticsAgeHours: 144,
  statisticsStaleAfterHours: 24,
  statisticsStale: true,
  statisticsColumnCount: 6,
  note: '统计信息已过期',
  evidence,
};

const detail: SnapshotDetail = {
  assetId: 'payment',
  tableName: 'payment_wide',
  tableType: 'materialized-view',
  fileFormat: 'PARQUET',
  compression: 'LZ4',
  hasPhysicalLayout: true,
  currentSnapshot,
  snapshots: collected(snapshotList),
  refs: collected(refs),
  retention: collected(retention),
  fileHealth: collected(files),
  partitions: collected(partitions),
  metadata: collected(metadata),
  note: '快照与维护演示数据',
  evidence,
};

const history: MaintenanceHistory = {
  runs: [
    {
      runId: 'maint-payment-expire-01',
      operation: 'expire-snapshots',
      trigger: 'automatic',
      startedAt: '2026-12-03T08:00:00Z',
      finishedAt: '2026-12-03T08:00:00Z',
      durationMs: 0,
      scannedBytes: 0,
      reclaimedBytes: 0,
      affectedFiles: 0,
      affectedSnapshots: 0,
      estimatedCost: { amount: 0, currency: 'USD', basis: '按扫描字节 × 0.04 美元/GiB', isEstimate: true, owner: '步骤 14', note: '跳过不计成本' },
      result: 'skipped',
      skip: { code: 'retention-window', category: 'retention-window', reason: '保留窗口内快照不可删除' },
      note: '',
      evidence,
    },
    {
      runId: 'maint-payment-analyze-01',
      operation: 'analyze',
      trigger: 'automatic',
      startedAt: '2026-11-27T08:00:00Z',
      finishedAt: '2026-11-27T08:21:00Z',
      durationMs: 1_260_000,
      scannedBytes: 900_000_000_000,
      reclaimedBytes: 0,
      affectedFiles: 10_950,
      affectedSnapshots: 0,
      estimatedCost: { amount: 33.52, currency: 'USD', basis: '按扫描字节 × 0.04 美元/GiB', isEstimate: true, owner: '步骤 14', note: '估算' },
      result: 'failed',
      error: '统计信息重算失败：执行器内存不足',
      note: '',
      evidence,
    },
  ],
  succeededCount: 0,
  failedCount: 1,
  skippedCount: 1,
  lastSucceededAt: null,
  note: '维护历史演示数据',
};

const auto: AutoMaintenance = {
  enabled: true,
  inheritedFrom: 'catalog-default',
  scopeName: 'lakeview catalog default',
  effectivePolicy: { optimizeIntervalHours: 8, compactThresholdBytes: 67_108_864, snapshotRetentionDays: 30, statisticsRefreshHours: 24, vacuumGracePeriodHours: 72 },
  skippedOperations: [
    { operation: 'expire-snapshots', code: 'retention-window', category: 'retention-window', reason: '保留窗口内快照不可删除', since: '2026-12-03T08:00:00Z' },
  ],
  nextScheduledAt: '2026-12-03T12:00:00Z',
  note: '自动维护演示数据',
  evidence,
};

const operations: MaintenanceOperationOption[] = [
  {
    operation: 'expire-snapshots',
    label: 'Expire Snapshots',
    description: '删除超出保留策略且没有被分支 / 标签引用的快照。',
    applicable: true,
    threshold: '超出保留数量或保留天数',
    retentionWindow: '保留最近 10 个快照 / 30 天，至少保留 5 个',
    impactScope: '6 个超出保留窗口的快照',
    riskLevel: 'high',
    risks: ['过期快照不可恢复', '时间旅行最早可查询时间会推进'],
  },
];

const maintenance: MaintenanceDetail = {
  assetId: 'payment',
  tableName: 'payment_wide',
  tableType: 'materialized-view',
  hasPhysicalLayout: true,
  history: collected(history),
  autoMaintenance: collected(auto),
  operations,
  note: '维护只登记申请',
  evidence,
};

function renderView(overrides: Record<string, unknown> = {}) {
  return renderToStaticMarkup(createElement(AssetSnapshotsView, {
    assetId: 'payment',
    assetName: 'payment_wide',
    detail,
    state: 'collected',
    reason: '',
    evidence,
    maintenance,
    maintenanceState: 'collected',
    maintenanceReason: '',
    maintenanceEvidence: evidence,
    limit: 10,
    onLimitChange: () => {},
    onRetry: () => {},
    onRequestMaintenance: () => {},
    ...overrides,
  }));
}

test('快照页签提供表格语义、图表等价数据表与维护申请入口', () => {
  const html = renderView();
  assert.match(html, /aria-label="快照与维护摘要"/);
  assert.match(html, /role="img" aria-label="文件大小分布：/);
  assert.match(html, /查看文件大小分布数据表/);
  assert.match(html, /<caption>快照列表/);
  assert.match(html, /<caption>文件大小分桶（图形等价数据表）<\/caption>/);
  assert.match(html, /<th scope="col">Snapshot ID<\/th>/);
  assert.match(html, /aria-label="快照列表显示条数"/);
  assert.match(html, /申请维护/);
  assert.match(html, /只登记 · 不执行/);
  assert.match(html, /即将过期快照/);
  assert.match(html, /role="note"/);
  assert.match(html, /已超出时间旅行范围/);
  assert.match(html, /统计信息已过期|已过期/);
  assert.match(html, /保留窗口内快照不可删除/);
  assert.match(html, /分区倾斜已超过阈值/);
  assert.match(html, />= 256 MiB|≥ 256 MiB/);
});

test('视图资产把物理区块显示为未采集并解释无法维护', () => {
  const reason = '视图没有物理布局：没有 Iceberg 快照、Manifest、数据文件或列级统计可采集';
  const viewDetail: SnapshotDetail = {
    ...detail,
    assetId: 'customer',
    tableName: 'customer_360',
    tableType: 'view',
    hasPhysicalLayout: false,
    currentSnapshot: null,
    snapshots: missing(reason),
    refs: missing(reason),
    retention: missing(reason),
    fileHealth: missing(reason),
    partitions: missing(reason),
    metadata: missing(reason),
  };
  const viewMaintenance: MaintenanceDetail = {
    ...maintenance,
    assetId: 'customer',
    tableName: 'customer_360',
    tableType: 'view',
    hasPhysicalLayout: false,
    autoMaintenance: collected({ ...auto, enabled: false, inheritedFrom: 'catalog-default', nextScheduledAt: null }),
    operations: operations.map((option) => ({ ...option, applicable: false, applicabilityReason: '视图没有物理布局：没有数据文件、Manifest、快照或列级统计可维护', impactScope: '无物理对象' })),
  };
  const html = renderView({ detail: viewDetail, maintenance: viewMaintenance, assetId: 'customer', assetName: 'customer_360' });
  assert.match(html, /视图资产没有物理布局/);
  assert.match(html, /无物理布局 · 不能维护/);
  assert.match(html, /视图没有物理布局/);
  assert.match(html, /未采集/);
  assert.match(html, /不适用/);
  assert.doesNotMatch(html, /role="img" aria-label="文件大小分布/);
});

test('维护申请对话框展示保留窗口、影响对象、执行者、审批与风险', () => {
  const html = renderToStaticMarkup(createElement(MaintenanceRequestDialog, {
    assetId: 'payment',
    assetName: 'payment_wide',
    detail,
    operations,
    onSubmit: async () => { throw new Error('SSR 不应提交'); },
    onClose: () => {},
  }));
  assert.match(html, /当前未连接维护执行器/);
  assert.match(html, /state=pending/);
  assert.match(html, /executed/);
  assert.match(html, /保留窗口/);
  assert.match(html, /影响对象/);
  assert.match(html, /执行者/);
  assert.match(html, /审批状态/);
  assert.match(html, /风险提示/);
  assert.match(html, /过期快照不可恢复/);
  assert.match(html, /只登记 · 不执行/);
  assert.match(html, /aria-label="选择维护操作"/);
});