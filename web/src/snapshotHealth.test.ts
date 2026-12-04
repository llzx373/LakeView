import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  EvidenceMeta,
  ExpiringSnapshot,
  MaintenanceImpact,
  MaintenanceRequest,
  PartitionSkew,
  SnapshotDetail,
  SnapshotRetentionPolicy,
  TableFileStats,
  TableSnapshot,
  TimeTravelRange,
} from './types.ts';
import {
  buildFileSizeBucketRows,
  describeAutoMaintenanceScope,
  describeExpiringSnapshot,
  describeHottestPartition,
  describeMaintenanceCost,
  describeMaintenanceDuration,
  describeMaintenanceOperation,
  describeMaintenanceResult,
  describeMaintenanceSkip,
  describeMaintenanceTrigger,
  describePartitionSkew,
  describeRetentionPolicy,
  describeSnapshotOperation,
  describeSnapshotRef,
  describeSnapshotRefType,
  describeSnapshotRowState,
  describeTimeTravelRange,
  formatFileSize,
  formatRatioText,
  formatSnapshotBytes,
  formatSnapshotCount,
  snapshotTravelState,
  summarizeFileHealth,
  summarizeMaintenanceRequest,
  summarizeMaintenanceRequestImpact,
  summarizeSnapshotAvailability,
} from './snapshotHealth.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置快照演示数据',
  window: '快照与维护单元测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function makeFiles(overrides: Partial<TableFileStats> = {}): TableFileStats {
  return {
    dataFileCount: 100,
    dataBytes: 10_000,
    averageFileBytes: 100,
    p50FileBytes: 96,
    p95FileBytes: 256,
    smallFileThresholdBytes: 64,
    smallFileRatioWarnThreshold: 0.2,
    smallFileCount: 10,
    smallFileRatio: 0.1,
    fileSizeBuckets: [
      { label: '< 1 MiB', lowerBytes: 0, upperBytes: 1, fileCount: 10, bytes: 5 },
      { label: '≥ 1 MiB', lowerBytes: 1, upperBytes: null, fileCount: 90, bytes: 9_995 },
    ],
    deleteFiles: {
      positionDeleteFileCount: 0,
      positionDeleteBytes: 0,
      equalityDeleteFileCount: 0,
      equalityDeleteBytes: 0,
      danglingDeleteFileCount: 0,
      danglingDeleteBytes: 0,
    },
    orphanFileCount: 0,
    orphanBytes: 0,
    activeBytes: 10_000,
    reclaimableBytes: 0,
    metadataBytes: 512,
    note: '测试数据',
    evidence,
    ...overrides,
  };
}

function makeSnapshot(overrides: Partial<TableSnapshot> = {}): TableSnapshot {
  return {
    snapshotId: '841902761',
    parentSnapshotId: '841894842',
    committedAt: '2026-12-03T10:00:00Z',
    committedBy: 'Flink 作业',
    operation: 'append',
    summary: { addedRecords: 1, deletedRecords: 0, addedFiles: 1, deletedFiles: 0, addedBytes: 1024, deletedBytes: 0 },
    manifestCount: 10,
    manifestBytes: 1024,
    isCurrent: false,
    ...overrides,
  };
}

function makeRange(overrides: Partial<TimeTravelRange> = {}): TimeTravelRange {
  return {
    earliestAt: '2026-11-10T00:00:00Z',
    earliestSnapshotId: '841800000',
    latestAt: '2026-12-03T10:00:00Z',
    latestSnapshotId: '841902761',
    retainedSnapshotCount: 10,
    excludedSnapshotCount: 2,
    basis: '由 12 个快照与保留策略推导',
    note: '最早可查询时间由仍保留的最旧快照决定',
    ...overrides,
  };
}

function makePolicy(overrides: Partial<SnapshotRetentionPolicy> = {}): SnapshotRetentionPolicy {
  return {
    maxSnapshotCount: 10,
    maxSnapshotAgeDays: 30,
    minSnapshotsToKeep: 5,
    expiryWarningDays: 7,
    source: '表属性 history.expire.*',
    evidence,
    ...overrides,
  };
}

function makeExpiring(overrides: Partial<ExpiringSnapshot> = {}): ExpiringSnapshot {
  return {
    snapshotId: '841880000',
    committedAt: '2026-11-10T00:00:00Z',
    expiresAt: '2026-12-10T00:00:00Z',
    daysUntilExpiry: 7,
    trigger: 'retention-age',
    reason: '还有 7 天超出保留天数（30 天）',
    ...overrides,
  };
}

function makeSkew(overrides: Partial<PartitionSkew> = {}): PartitionSkew {
  return {
    hottestShare: 0.25,
    p95P50Ratio: 1.1,
    threshold: { hottestShareMax: 0.35, p95P50RatioMax: 2.5, source: '演示阈值' },
    exceeded: false,
    measure: '最热分区文件占比 25.0%（阈值 35.0%）；分区文件数 P95/P50 = 1.10（阈值 2.50）',
    ...overrides,
  };
}

function makeImpact(overrides: Partial<MaintenanceImpact> = {}): MaintenanceImpact {
  return {
    affectedSnapshotCount: 6,
    affectedSnapshots: ['a', 'b', 'c', 'd', 'e', 'f'],
    affectedFileCount: 0,
    affectedOrphanFileCount: 0,
    affectedManifestCount: 0,
    retentionWindow: '保留最近 10 个快照 / 30 天，至少保留 5 个',
    estimatedReclaimedBytes: 2048,
    estimatedScannedBytes: 1024,
    timeTravelEarliestBefore: '2026-11-10T00:00:00Z',
    timeTravelEarliestAfter: '2026-11-10T00:00:00Z',
    note: '估算口径：超出保留窗口快照的新增字节合计',
    evidence,
    ...overrides,
  };
}

function makeRequest(overrides: Partial<MaintenanceRequest> = {}): MaintenanceRequest {
  return {
    requestId: 'maintreq-payment-1',
    assetId: 'payment',
    operation: 'expire-snapshots',
    reason: '清理旧快照',
    requestedAt: '2026-12-03T10:00:00Z',
    dryRun: false,
    requiresApproval: true,
    executed: false,
    state: 'pending',
    impact: makeImpact(),
    approval: {
      required: true,
      state: 'pending',
      approvers: ['数据域负责人'],
      requestedBy: '演示操作员',
      executor: '未连接维护执行器',
      note: '只登记申请',
    },
    risks: ['过期快照不可恢复'],
    note: '只登记申请，不执行',
    evidence,
    ...overrides,
  };
}

// ---------------------------------------------------------------------------
// 格式化
// ---------------------------------------------------------------------------

test('字节与计数格式化区分 0、缺失与超大值', () => {
  assert.equal(formatSnapshotBytes(0), '0 B');
  assert.equal(formatSnapshotBytes(1024), '1.00 KiB');
  assert.equal(formatSnapshotBytes(1.5 * 1024 ** 5), '1.50 PiB');
  assert.equal(formatSnapshotBytes(null), '未采集');
  assert.equal(formatSnapshotBytes(undefined), '未采集');
  assert.equal(formatSnapshotBytes(-1), '未采集');
  assert.equal(formatSnapshotBytes(Number.NaN), '未采集');
  assert.equal(formatFileSize(0), '0 B');
  assert.equal(formatFileSize(undefined), '未采集');

  assert.equal(formatSnapshotCount(0), '0');
  assert.equal(formatSnapshotCount(12_345), '12,345');
  assert.equal(formatSnapshotCount(null), '未采集');
  assert.equal(formatSnapshotCount(-4), '未采集');
  assert.equal(formatSnapshotCount(Number.POSITIVE_INFINITY), '未采集');
});

test('比例格式化覆盖边界与非法值', () => {
  assert.equal(formatRatioText(0), '0.0%');
  assert.equal(formatRatioText(1), '100.0%');
  assert.equal(formatRatioText(0.375), '37.5%');
  assert.equal(formatRatioText(0.375, 2), '37.50%');
  assert.equal(formatRatioText(null), '未采集');
  assert.equal(formatRatioText(Number.NaN), '未采集');
  assert.equal(formatRatioText(-0.1), '无法计算');
  assert.equal(formatRatioText(1.1), '无法计算');
});

// ---------------------------------------------------------------------------
// 快照操作与引用
// ---------------------------------------------------------------------------

test('快照操作类型文案覆盖全部枚举与未知值', () => {
  const cases: Array<[string, string]> = [
    ['append', '追加'],
    ['overwrite', '覆盖'],
    ['delete', '删除'],
    ['replace', '替换'],
    ['expire', '过期清理'],
  ];
  for (const [operation, label] of cases) {
    assert.match(describeSnapshotOperation(operation).label, new RegExp(label));
    assert.notEqual(describeSnapshotOperation(operation).tone, 'neutral');
  }
  assert.equal(describeSnapshotOperation('rewrite').label, '未知快照操作');
  assert.equal(describeSnapshotOperation(null).tone, 'neutral');
  assert.equal(describeSnapshotOperation('').label, '未知快照操作');
});

test('分支 / 标签与回滚点状态说明真实时间范围', () => {
  assert.equal(describeSnapshotRefType('branch'), '分支');
  assert.equal(describeSnapshotRefType('tag'), '标签');
  assert.equal(describeSnapshotRefType('bogus'), '未知引用类型');
  assert.equal(describeSnapshotRef(null), '引用未采集');
  assert.match(describeSnapshotRef({ name: 'main', type: 'branch', snapshotId: '1', retentionPolicy: '30 天', maxRefAge: '30 天' }), /main · 分支 · 快照 1/);

  const range = makeRange();
  assert.equal(snapshotTravelState({ committedAt: '2026-11-01T00:00:00Z' }, range), 'outside');
  assert.equal(snapshotTravelState({ committedAt: '2026-11-20T00:00:00Z' }, range), 'in-range');
  assert.equal(snapshotTravelState({ committedAt: null }, range), 'unknown');
  assert.equal(snapshotTravelState({ committedAt: '2026-11-20T00:00:00Z' }, null), 'unknown');

  assert.deepEqual(describeSnapshotRowState(makeSnapshot({ isCurrent: true }), range), { text: '当前快照', tone: 'positive' });
  assert.deepEqual(describeSnapshotRowState(makeSnapshot({ committedAt: '2026-11-01T00:00:00Z' }), range), { text: '超出时间旅行范围', tone: 'warning' });
  assert.deepEqual(describeSnapshotRowState(makeSnapshot(), range), { text: '可时间旅行查询', tone: 'neutral' });
  assert.deepEqual(describeSnapshotRowState(makeSnapshot({ committedAt: null }), range), { text: '时间范围未知', tone: 'neutral' });
});

// ---------------------------------------------------------------------------
// 保留与时间旅行
// ---------------------------------------------------------------------------

test('保留策略文案从载荷推导，不写死窗口', () => {
  assert.equal(describeRetentionPolicy(null), '保留策略未采集');
  assert.match(describeRetentionPolicy(makePolicy()), /最近 10 个快照 \/ 30 天，至少保留 5 个，提前 7 天告警/);
  assert.match(describeRetentionPolicy(makePolicy({ maxSnapshotAgeDays: 0 })), /最近 10 个快照/);
  assert.doesNotMatch(describeRetentionPolicy(makePolicy({ maxSnapshotAgeDays: 0 })), /0 天/);
  assert.match(describeRetentionPolicy(makePolicy({ maxSnapshotCount: 0 })), /30 天/);
  assert.equal(describeRetentionPolicy(makePolicy({ maxSnapshotCount: 0, maxSnapshotAgeDays: 0 })), '保留策略未声明数量或天数');
});

test('时间旅行范围在缺失与完整数据下都给出可读说明', () => {
  const missing = describeTimeTravelRange(null);
  assert.equal(missing.available, false);
  assert.equal(missing.rangeText, '时间旅行范围未采集');

  const partial = describeTimeTravelRange(makeRange({ earliestAt: null, latestAt: null }));
  assert.equal(partial.available, false);
  assert.match(partial.rangeText, /841800000/);

  const full = describeTimeTravelRange(makeRange());
  assert.equal(full.available, true);
  assert.match(full.rangeText, /2026-11-10/);
  assert.match(full.rangeText, /2026-12-03/);
  assert.match(full.basisText, /保留策略/);
});

test('即将过期快照按天数与数量边界给出不同语气', () => {
  assert.equal(describeExpiringSnapshot(null).tone, 'neutral');
  const countTrigger = describeExpiringSnapshot(makeExpiring({ trigger: 'retention-count', daysUntilExpiry: null, expiresAt: null }));
  assert.equal(countTrigger.tone, 'warning');
  assert.match(countTrigger.headline, /下一次提交后/);
  const expired = describeExpiringSnapshot(makeExpiring({ daysUntilExpiry: 0 }));
  assert.equal(expired.tone, 'danger');
  assert.match(expired.headline, /已超出保留天数/);
  const soon = describeExpiringSnapshot(makeExpiring({ daysUntilExpiry: 1 }));
  assert.equal(soon.tone, 'danger');
  assert.match(soon.headline, /1 天后过期/);
  const later = describeExpiringSnapshot(makeExpiring({ daysUntilExpiry: 7 }));
  assert.equal(later.tone, 'warning');
  const noDays = describeExpiringSnapshot(makeExpiring({ daysUntilExpiry: null, expiresAt: null }));
  assert.equal(noDays.tone, 'warning');
  assert.match(noDays.headline, /保留数量/);
});

// ---------------------------------------------------------------------------
// 文件健康与分区倾斜
// ---------------------------------------------------------------------------

test('文件健康摘要显示分位数、阈值与超阈值语气', () => {
  const missing = summarizeFileHealth(null);
  assert.equal(missing.available, false);
  assert.equal(missing.ratioTone, 'pending');

  const healthy = summarizeFileHealth(makeFiles());
  assert.equal(healthy.available, true);
  assert.equal(healthy.p50Text, '96.0 B');
  assert.equal(healthy.p95Text, '256.0 B');
  assert.equal(healthy.smallFileRatioText, '10.0%');
  assert.equal(healthy.ratioTone, 'positive');
  assert.match(healthy.thresholdText, /64\.0 B/);

  const hotspot = summarizeFileHealth(makeFiles({ smallFileRatio: 0.94 }));
  assert.equal(hotspot.ratioTone, 'danger');
  assert.match(hotspot.ratioHint, /超过告警阈值/);

  const boundary = summarizeFileHealth(makeFiles({ smallFileRatio: 0.2 }));
  assert.equal(boundary.ratioTone, 'positive', '恰好等于阈值不应判定超阈值');

  const unknownRatio = summarizeFileHealth(makeFiles({ smallFileRatio: Number.NaN }));
  assert.equal(unknownRatio.ratioTone, 'pending');
  assert.equal(unknownRatio.smallFileRatioText, '小文件比例未采集');

  const noThreshold = summarizeFileHealth(makeFiles({ smallFileRatioWarnThreshold: 0 }));
  assert.equal(noThreshold.ratioTone, 'positive');
  assert.match(noThreshold.ratioHint, /低于告警阈值 0.0%/);
});

test('文件大小分桶表在空值、负值与零占比时保持可读', () => {
  assert.deepEqual(buildFileSizeBucketRows(null), []);
  assert.deepEqual(buildFileSizeBucketRows([]), []);
  const rows = buildFileSizeBucketRows(makeFiles().fileSizeBuckets);
  assert.equal(rows.length, 2);
  assert.equal(rows[0].fileCountText, '10 个');
  assert.equal(rows[1].shareText, '100.0%');
  assert.ok(rows[1].widthPercent >= 2);
  const empty = buildFileSizeBucketRows([{ label: '', lowerBytes: 0, upperBytes: null, fileCount: 0, bytes: 0 }]);
  assert.equal(empty[0].label, '未命名分桶');
  assert.equal(empty[0].shareText, '无法计算');
  assert.equal(empty[0].widthPercent, 0);
  const invalid = buildFileSizeBucketRows([{ label: 'x', lowerBytes: 0, upperBytes: null, fileCount: -1, bytes: -1 }]);
  assert.equal(invalid[0].fileCount, 0);
  assert.equal(invalid[0].bytesText, '未采集');
});

test('分区倾斜文案区分未采集、超阈值与阈值边界', () => {
  const missing = describePartitionSkew(null);
  assert.equal(missing.available, false);
  assert.equal(missing.tone, 'pending');

  const normal = describePartitionSkew(makeSkew());
  assert.equal(normal.exceeded, false);
  assert.equal(normal.tone, 'positive');
  assert.match(normal.thresholdText, /35.0%/);

  const skewed = describePartitionSkew(makeSkew({ exceeded: true, hottestShare: 0.63, p95P50Ratio: 10.1 }));
  assert.equal(skewed.tone, 'danger');
  assert.match(skewed.headline, /超过阈值/);

  assert.equal(describeHottestPartition(null), '最热分区未采集');
  assert.match(describeHottestPartition({ partition: 'warehouse_id=17', fileCount: 1420, bytes: 1024, recordCount: 10, isHottest: true }), /1420 个文件|1,420 个文件/);
});

// ---------------------------------------------------------------------------
// 维护操作、结果与跳过原因
// ---------------------------------------------------------------------------

test('维护操作、触发方式与结果覆盖全部枚举', () => {
  for (const operation of ['optimize', 'compact', 'vacuum', 'expire-snapshots', 'rewrite-manifests', 'analyze'] as const) {
    assert.notEqual(describeMaintenanceOperation(operation), '');
    assert.doesNotMatch(describeMaintenanceOperation(operation), /未知/);
  }
  assert.match(describeMaintenanceOperation('vacuum'), /vacuum/);
  assert.match(describeMaintenanceOperation('rewrite'), /未知维护操作/);
  assert.match(describeMaintenanceOperation(null), /空值/);

  assert.equal(describeMaintenanceTrigger('automatic'), '自动');
  assert.equal(describeMaintenanceTrigger('manual'), '手动');
  assert.equal(describeMaintenanceTrigger('scheduled'), '计划');
  assert.equal(describeMaintenanceTrigger('cron'), '未知触发方式');

  assert.equal(describeMaintenanceResult('succeeded').tone, 'positive');
  assert.equal(describeMaintenanceResult('failed').tone, 'danger');
  assert.equal(describeMaintenanceResult('skipped').tone, 'warning');
  assert.equal(describeMaintenanceResult('running').tone, 'neutral');
});

test('跳过原因必须显示真实编码、分类与原因', () => {
  const missing = describeMaintenanceSkip(null);
  assert.equal(missing.tone, 'neutral');
  assert.match(missing.reason, /不是跳过状态/);

  const retention = describeMaintenanceSkip({ code: 'retention-window', category: 'retention-window', reason: '至少保留 5 个快照' });
  assert.equal(retention.label, '保留窗口内快照不可删除');
  assert.equal(retention.categoryText, '保留窗口');
  assert.equal(retention.tone, 'danger');
  assert.match(retention.reason, /至少保留 5 个/);

  const deferred = describeMaintenanceSkip({ code: 'write-in-progress', category: 'deferred', reason: '写入锁' });
  assert.equal(deferred.tone, 'warning');

  const unknown = describeMaintenanceSkip({ code: 'bogus' as never, category: 'bogus' as never, reason: '' });
  assert.match(unknown.label, /未知跳过编码/);
  assert.match(unknown.categoryText, /未知分类/);
  assert.equal(unknown.reason, '跳过原因未记录');
});

test('自动维护继承层级与成本文案', () => {
  assert.equal(describeAutoMaintenanceScope('table'), '表级策略');
  assert.equal(describeAutoMaintenanceScope('namespace'), '命名空间策略');
  assert.equal(describeAutoMaintenanceScope('catalog-default'), 'Catalog 默认策略');
  assert.equal(describeAutoMaintenanceScope('cluster'), '未知继承层级');

  assert.equal(describeMaintenanceCost(null), '成本未估算');
  assert.equal(describeMaintenanceCost({ amount: -1, currency: 'USD', basis: '', isEstimate: true, owner: '', note: '' }), '成本未估算');
  const cost = describeMaintenanceCost({ amount: 0.42, currency: 'USD', basis: '按扫描字节 × 0.04 美元/GiB', isEstimate: true, owner: '步骤 14', note: '' });
  assert.match(cost, /≈ \$0\.42/);
  assert.match(cost, /估算/);
  assert.match(cost, /步骤 14/);

  assert.equal(describeMaintenanceDuration(null), '耗时未记录');
  assert.equal(describeMaintenanceDuration(0), '0 毫秒');
  assert.equal(describeMaintenanceDuration(90_000), '1 分 30 秒');
});

// ---------------------------------------------------------------------------
// 维护申请摘要
// ---------------------------------------------------------------------------

test('申请影响摘要覆盖快照、文件、保留窗口与预计量', () => {
  const missing = summarizeMaintenanceRequestImpact(null);
  assert.match(missing.snapshotText, /未采集/);

  const summary = summarizeMaintenanceRequestImpact(makeImpact());
  assert.match(summary.snapshotText, /6 个/);
  assert.match(summary.snapshotText, /a、b、c…/);
  assert.match(summary.retentionText, /保留最近 10/);
  assert.match(summary.reclaimedText, /2\.00 KiB/);
  assert.match(summary.scannedText, /1\.00 KiB/);
  assert.match(summary.timeTravelText, /2026-11-10/);

  const vacuum = summarizeMaintenanceRequestImpact(makeImpact({
    affectedSnapshotCount: 0,
    affectedSnapshots: [],
    affectedFileCount: 1962,
    affectedOrphanFileCount: 1842,
    affectedManifestCount: 0,
  }));
  assert.match(vacuum.snapshotText, /没有超出保留窗口/);
  assert.match(vacuum.fileText, /1,962 个文件/);
  assert.match(vacuum.fileText, /1,842 个孤立文件/);

  const noTime = summarizeMaintenanceRequestImpact(makeImpact({ timeTravelEarliestBefore: null, timeTravelEarliestAfter: null }));
  assert.equal(noTime.timeTravelText, '不改变时间旅行范围');
});

test('申请状态摘要显式区分 pending 与 executed', () => {
  const missing = summarizeMaintenanceRequest(null);
  assert.equal(missing.tone, 'pending');
  assert.match(missing.stateText, /未采集/);

  const pending = summarizeMaintenanceRequest(makeRequest());
  assert.equal(pending.tone, 'warning');
  assert.equal(pending.stateText, 'state=pending');
  assert.equal(pending.executedText, 'executed=false（未执行）');
  assert.match(pending.approvalText, /需要人工审批/);

  const executed = summarizeMaintenanceRequest(makeRequest({ executed: true, state: 'pending' }));
  assert.equal(executed.tone, 'danger');
  assert.equal(executed.executedText, 'executed=true（已执行）');
});

// ---------------------------------------------------------------------------
// 区块可用性
// ---------------------------------------------------------------------------

test('快照区块可用性区分物理表、缺失区块与视图', () => {
  const missing = summarizeSnapshotAvailability(null);
  assert.equal(missing.text, '快照明细未采集');

  const detail = {
    assetId: 'orders',
    tableName: 'fact_orders',
    tableType: 'managed',
    fileFormat: 'PARQUET',
    compression: 'ZSTD',
    hasPhysicalLayout: true,
    currentSnapshot: null,
    snapshots: { collected: true, value: null, evidence },
    refs: { collected: true, value: null, evidence },
    retention: { collected: false, reason: '未采集', value: null, evidence },
    fileHealth: { collected: true, value: null, evidence },
    partitions: { collected: true, value: null, evidence },
    metadata: { collected: true, value: null, evidence },
    note: '',
    evidence,
  } as unknown as SnapshotDetail;
  const partial = summarizeSnapshotAvailability(detail);
  assert.equal(partial.physical, true);
  assert.deepEqual(partial.missingBlocks, ['保留与时间旅行']);
  assert.equal(partial.tone, 'warning');
  assert.match(partial.text, /5\/6/);

  const view = summarizeSnapshotAvailability({ ...detail, hasPhysicalLayout: false });
  assert.equal(view.physical, false);
  assert.match(view.text, /视图资产/);
});
