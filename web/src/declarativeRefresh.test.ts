import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  DeclarativeBackfill,
  DeclarativeConsistency,
  DeclarativeDetail,
  DeclarativeFreshness,
  DeclarativeObjectSummary,
  DeclarativeRefreshModeInfo,
  DeclarativeRequest,
  DeclarativeRequestImpact,
  DeclarativeSchedule,
  EvidenceMeta,
  RefreshRun,
} from './types.ts';
import {
  BACKFILL_STATUS_LABELS,
  CONSISTENCY_MEMBER_STATE_LABELS,
  CONSISTENCY_STATUS_LABELS,
  DECLARATIVE_STATUS_LABELS,
  DECLARATIVE_TYPE_LABELS,
  REFRESH_MODE_LABELS,
  REFRESH_RESULT_LABELS,
  REFRESH_TRIGGER_LABELS,
  backfillStatusLabel,
  backfillStatusTone,
  buildDeclarativeRequestPreview,
  consistencyMemberStateLabel,
  consistencyStatusLabel,
  consistencyStatusTone,
  declarativeRiskNotes,
  declarativeStatusLabel,
  declarativeStatusTone,
  declarativeTypeLabel,
  describeBackfill,
  describeConsistency,
  describeConsistencyMember,
  describeDeclarativeRequest,
  describeFreezeRange,
  describeFreshness,
  describeObjectFreshness,
  describePausedObject,
  describeRefreshCost,
  describeRefreshMode,
  describeRefreshResult,
  describeRefreshSummary,
  describeRequestImpact,
  describeSchedule,
  filterDeclarativeObjects,
  formatDeclarativeCount,
  formatDeclarativeTimestamp,
  formatLagSeconds,
  formatRefreshBytes,
  formatRefreshCost,
  formatRefreshDuration,
  formatRefreshRows,
  refreshModeLabel,
  refreshModeTone,
  refreshResultLabel,
  refreshResultTone,
  refreshTriggerLabel,
  requestActionLabel,
  resolveDeclarativeSelection,
  summarizeRefreshHistory,
} from './declarativeRefresh.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置声明式刷新演示数据',
  window: '声明式刷新纯函数测试',
  isEstimate: true,
  retention: '仅在内置演示环境有效',
};

const now = '2026-12-03T12:00:00Z';

function summary(overrides: Partial<DeclarativeObjectSummary> = {}): DeclarativeObjectSummary {
  return {
    id: 'dt-growth-funnel',
    name: 'dt_growth_funnel_1h',
    type: 'dynamic-table',
    typeLabel: '动态表',
    namespace: 'lakeview.growth',
    owner: '用户增长域',
    environment: 'prod',
    status: 'active',
    statusLabel: '运行中',
    targetLagSeconds: 300,
    targetLagText: '5 minutes',
    targetLagSource: "TARGET_LAG = '5 minutes'",
    actualLagSeconds: 180,
    actualLagSource: 'actualLagSeconds = 服务端当前时间 − 最近一次成功刷新结束时间',
    freshnessState: 'collected',
    freshnessViolated: false,
    freshnessThresholdText: '阈值：实际新鲜度 180 秒 ≤ 目标新鲜度 300 秒',
    refreshMode: 'adaptive',
    refreshModeLabel: '自适应刷新',
    consistencyGroupId: 'cg-hourly-realtime',
    consistencyGroupName: '整点实时一致快照组',
    consistencyStatus: 'consistent',
    lastRefreshAt: now,
    nextRefreshAt: now,
    refreshInProgress: false,
    lineageNodeId: 'dt-growth-funnel',
    lineageNodeKind: 'dynamic-table',
    note: '',
    evidence,
    ...overrides,
  };
}

function freshness(overrides: Partial<DeclarativeFreshness> = {}): DeclarativeFreshness {
  return {
    state: 'collected',
    targetLagSeconds: 300,
    targetLagText: '5 minutes',
    targetLagSource: "TARGET_LAG = '5 minutes'",
    actualLagSeconds: 180,
    actualLagSource: 'actualLagSeconds = 服务端当前时间 − 最近一次成功刷新结束时间',
    violated: false,
    thresholdText: '阈值：实际新鲜度 180 秒 ≤ 目标新鲜度 300 秒',
    lastSuccessfulRefreshAt: now,
    note: '实际新鲜度在 Target Lag 之内。',
    evidence,
    ...overrides,
  };
}

function modeInfo(overrides: Partial<DeclarativeRefreshModeInfo> = {}): DeclarativeRefreshModeInfo {
  return {
    mode: 'full',
    modeLabel: '全量刷新',
    reason: '基表没有变更数据捕获，无法增量。',
    fullRefreshReason: '物化视图定义只能整段重算。',
    reinitialized: false,
    note: '',
    evidence,
    ...overrides,
  };
}

function schedule(overrides: Partial<DeclarativeSchedule> = {}): DeclarativeSchedule {
  return {
    state: 'collected',
    lastRefreshAt: now,
    lastRefreshResult: 'succeeded',
    lastRefreshResultLabel: '成功',
    lastDurationMs: 44_000,
    nextRefreshAt: now,
    nextRefreshSource: 'TARGET_LAG',
    refreshInProgress: false,
    currentRefreshNote: '',
    note: '',
    evidence,
    ...overrides,
  };
}

function run(overrides: Partial<RefreshRun> = {}): RefreshRun {
  return {
    refreshId: 'refresh-dt-1',
    objectId: 'dt-growth-funnel',
    mode: 'incremental',
    modeLabel: '增量刷新',
    modeReason: '上游有新的快照。',
    trigger: 'automatic',
    triggerLabel: '自动',
    triggerReason: '到达目标新鲜度窗口。',
    startedAt: now,
    endedAt: now,
    durationMs: 44_000,
    rowsProcessed: 1_340_000,
    bytesProcessed: 524_000_000,
    warehouseId: 'wh-analytics-large',
    warehouseName: '分析工作负载 · 大规格',
    estimatedCost: 0.96,
    currency: 'USD',
    costBasis: 'estimate',
    costBasisLabel: '估算成本',
    billingStatus: 'estimate-not-bill',
    isEstimate: true,
    costEstimateNote: '估算，不是账单。',
    result: 'succeeded',
    resultLabel: '成功',
    inputSnapshot: 'events@1',
    outputSnapshot: 'dt@1',
    reinitialized: false,
    evidence,
    ...overrides,
  };
}

function consistency(overrides: Partial<DeclarativeConsistency> = {}): DeclarativeConsistency {
  return {
    state: 'collected',
    groupId: 'cg-hourly-realtime',
    groupName: '整点实时一致快照组',
    status: 'consistent',
    statusLabel: '组内一致性已达成',
    consistentSnapshotAt: now,
    targetSnapshotAt: now,
    members: [
      { objectId: 'dt-growth-funnel', name: 'dt_growth_funnel_1h', type: 'dynamic-table', typeLabel: '动态表', lastRefreshAt: now, actualLagSeconds: 180, state: 'consistent', stateLabel: '与组快照一致', note: '' },
      { objectId: 'inventory', name: 'inventory_snapshot', type: 'streaming-table', typeLabel: 'Streaming Table', lastRefreshAt: now, actualLagSeconds: 180, state: 'consistent', stateLabel: '与组快照一致', note: '' },
      { objectId: 'orders', name: 'fact_orders', type: 'streaming-table', typeLabel: 'Streaming Table', lastRefreshAt: now, actualLagSeconds: 180, state: 'consistent', stateLabel: '与组快照一致', note: '' },
    ],
    memberCount: 3,
    consistentCount: 3,
    laggingCount: 0,
    missingCount: 0,
    snapshotSource: '共享刷新窗口提交的 Iceberg Snapshot',
    note: '所有成员共享同一快照时间。',
    evidence,
    ...overrides,
  };
}

function backfill(overrides: Partial<DeclarativeBackfill> = {}): DeclarativeBackfill {
  return {
    state: 'collected',
    status: 'pending-approval',
    statusLabel: '等待审批',
    range: { kind: 'time-range', from: '2026-11-01T00:00:00Z', to: '2026-11-15T00:00:00Z', partitions: ['2026-11-01', '2026-11-02'], text: '按 order_day 分区冻结' },
    progressPercent: 0,
    processedPartitions: 0,
    totalPartitions: 15,
    idempotencyNote: '按 order_id 幂等 upsert。',
    note: '等待审批。',
    evidence,
    ...overrides,
  };
}

function detail(overrides: Partial<DeclarativeDetail> = {}): DeclarativeDetail {
  return {
    object: summary(),
    freshness: freshness(),
    definition: {
      sql: 'CREATE DYNAMIC TABLE ...',
      version: 'def-v1',
      targetLagSeconds: 300,
      targetLagText: '5 minutes',
      targetLagSource: "TARGET_LAG = '5 minutes'",
      note: '演示定义。',
      evidence,
    },
    dependencies: {
      state: 'collected',
      baseTables: [],
      downstream: [{ id: 'dash-growth-funnel', name: '增长漏斗看板', kind: 'dashboard', kindLabel: '仪表盘', lineageNodeKind: 'dashboard', role: 'downstream', namespace: 'BI', owner: '增长分析组', distance: 1, masked: false, hiddenChildren: 0, external: false, note: '', evidence }],
      baseTableCount: 0,
      downstreamCount: 1,
      maskedDownstreamCount: 0,
      lineageNodeId: 'dt-growth-funnel',
      lineageNodeKind: 'dynamic-table',
      lineageNote: '',
      note: '',
      evidence,
    },
    refreshMode: modeInfo({ mode: 'adaptive', fullRefreshReason: '' }),
    schedule: schedule(),
    failure: { state: 'collected', hasFailure: false, consecutiveFailures: 0, note: '', evidence },
    consistency: consistency(),
    freezeBackfill: backfill(),
    costs: {
      state: 'collected',
      currency: 'USD',
      totalEstimatedCost: 2.66,
      averageEstimatedCost: 0.665,
      lastRefreshCost: 0.96,
      runCount: 4,
      rowsProcessed: 4_000_000,
      bytesProcessed: 1_500_000_000,
      costBasis: 'estimate',
      costBasisLabel: '估算成本',
      billingStatus: 'estimate-not-bill',
      isEstimate: true,
      attribution: { project: 'lakeview', environment: 'prod', domain: '用户增长域', owner: '用户增长域', pipelineId: '', assetId: 'events', warehouse: 'wh-analytics-large' },
      window: '演示窗口',
      note: '',
      evidence,
    },
    refreshSummary: {
      state: 'collected', runCount: 4, succeededRuns: 3, failedRuns: 0, skippedRuns: 1,
      totalRowsProcessed: 4_000_000, totalBytesProcessed: 1_500_000_000,
      lastRefreshAt: now, lastSuccessAt: now, lastFailureAt: null, note: '', evidence,
    },
    note: '',
    evidence,
    ...overrides,
  };
}

// ---------------------------------------------------------------------------
// 枚举与格式化
// ---------------------------------------------------------------------------

test('声明式枚举标签覆盖全部取值，未知值显式降级', () => {
  assert.deepEqual(Object.keys(DECLARATIVE_TYPE_LABELS), ['dynamic-table', 'materialized-view', 'streaming-table']);
  assert.deepEqual(Object.keys(DECLARATIVE_STATUS_LABELS), ['active', 'paused', 'failed', 'initializing']);
  assert.deepEqual(Object.keys(REFRESH_MODE_LABELS), ['incremental', 'full', 'auto', 'adaptive']);
  assert.deepEqual(Object.keys(REFRESH_TRIGGER_LABELS), ['automatic', 'manual', 'backfill']);
  assert.deepEqual(Object.keys(REFRESH_RESULT_LABELS), ['succeeded', 'failed', 'skipped']);
  assert.deepEqual(Object.keys(CONSISTENCY_STATUS_LABELS), ['consistent', 'partial', 'not-collected']);
  assert.deepEqual(Object.keys(CONSISTENCY_MEMBER_STATE_LABELS), ['consistent', 'lagging', 'not-collected']);
  assert.deepEqual(Object.keys(BACKFILL_STATUS_LABELS), ['none', 'pending-approval', 'running', 'completed', 'rejected']);
  assert.equal(declarativeTypeLabel('materialized-view'), '物化视图');
  assert.equal(declarativeTypeLabel('unknown'), '未知声明式对象');
  assert.equal(declarativeStatusLabel('paused'), '已暂停');
  assert.equal(declarativeStatusLabel('rewinding'), '未知状态');
  assert.equal(refreshModeLabel('adaptive'), '自适应刷新');
  assert.equal(refreshModeLabel(undefined), '未知刷新模式');
  assert.equal(refreshTriggerLabel('backfill'), '回填');
  assert.equal(refreshTriggerLabel('manual'), '手动');
  assert.equal(refreshResultLabel('skipped'), '跳过');
  assert.equal(consistencyStatusLabel('partial'), '组内部分落后');
  assert.equal(consistencyMemberStateLabel('lagging'), '落后于组快照');
  assert.equal(backfillStatusLabel('pending-approval'), '等待审批');
  assert.equal(backfillStatusLabel('unknown'), '未知回填状态');
  assert.equal(requestActionLabel('resume'), '恢复刷新');
  assert.equal(requestActionLabel('delete'), '未知操作');
  assert.equal(declarativeStatusTone('failed'), 'danger');
  assert.equal(declarativeStatusTone('paused'), 'neutral');
  assert.equal(refreshModeTone('full'), 'warning');
  assert.equal(refreshResultTone('failed'), 'danger');
  assert.equal(refreshResultTone('skipped'), 'warning');
  assert.equal(consistencyStatusTone('partial'), 'warning');
  assert.equal(backfillStatusTone('completed'), 'healthy');
});

test('行数、字节、时长与新鲜度格式化区分未采集与真实 0', () => {
  assert.equal(formatRefreshRows(null), '未采集');
  assert.equal(formatRefreshRows(0), '0 行');
  assert.equal(formatRefreshRows(1_234_567), '1,234,567 行');
  assert.equal(formatRefreshBytes(null), '未采集');
  assert.equal(formatRefreshBytes(0), '0 B');
  assert.equal(formatRefreshBytes(1024), '1.00 KiB');
  assert.equal(formatRefreshBytes(524_000_000), '499.7 MiB');
  assert.equal(formatRefreshDuration(null), '未采集');
  assert.equal(formatRefreshDuration(0), '0 毫秒');
  assert.equal(formatRefreshDuration(800), '800 毫秒');
  assert.equal(formatRefreshDuration(44_000), '44 秒');
  assert.equal(formatRefreshDuration(192_000), '3 分 12 秒');
  assert.equal(formatLagSeconds(null), '未采集');
  assert.equal(formatLagSeconds(0), '0 秒');
  assert.equal(formatLagSeconds(180), '3 分钟');
  assert.equal(formatLagSeconds(840), '14 分钟');
  assert.equal(formatLagSeconds(90_000), '1 天 1 小时');
  assert.equal(formatLagSeconds(-5), '时钟偏差（负数）');
  assert.equal(formatDeclarativeCount(null), '未采集');
  assert.equal(formatDeclarativeCount(0), '0');
  assert.equal(formatDeclarativeTimestamp(null), '未采集');
  assert.equal(formatDeclarativeTimestamp('not-a-time'), '时间无法解析');
  assert.match(formatDeclarativeTimestamp(now), /^2026-12-0[34] \d{2}:\d{2}:\d{2}$/);
});

test('成本格式化覆盖缺失、零成本、未知币种与非账单口径', () => {
  assert.equal(formatRefreshCost(null), '未采集');
  assert.equal(formatRefreshCost(Number.NaN), '未采集');
  assert.equal(formatRefreshCost(0), 'US$0.00');
  assert.equal(formatRefreshCost(12.3), 'US$12.30');
  assert.equal(formatRefreshCost(1.5, 'CNY'), '¥1.50');
  assert.equal(formatRefreshCost(1.5, 'XYZ'), 'XYZ 1.50');
  assert.equal(formatRefreshCost(1.5, ''), '未声明币种 1.50');
  assert.equal(describeRefreshCost(0), 'US$0.00（估算 · 非账单）');
  assert.equal(describeRefreshCost(null), '未采集刷新成本');
});

// ---------------------------------------------------------------------------
// 新鲜度
// ---------------------------------------------------------------------------

test('新鲜度文案覆盖空值、未采集、达标与违约', () => {
  const empty = describeFreshness(null);
  assert.equal(empty.label, '实际新鲜度未采集');
  assert.equal(empty.actualText, '未采集');
  assert.equal(empty.collected, false);
  assert.equal(empty.violated, false);

  const collected = describeFreshness(freshness());
  assert.equal(collected.label, '新鲜度达标');
  assert.equal(collected.tone, 'healthy');
  assert.equal(collected.actualText, '3 分钟');
  assert.match(collected.targetText, /5 minutes/);
  assert.match(collected.sourceText, /最近一次成功刷新结束时间/);

  const violated = describeFreshness(freshness({ violated: true, actualLagSeconds: 840, thresholdText: '阈值：实际新鲜度 840 秒 > 目标新鲜度 300 秒' }));
  assert.equal(violated.label, '新鲜度违约');
  assert.equal(violated.tone, 'danger');
  assert.equal(violated.violated, true);

  const notCollected = describeFreshness(freshness({ state: 'not-collected', actualLagSeconds: null, reason: '对象已暂停', violated: false }));
  assert.equal(notCollected.label, '实际新鲜度未采集');
  assert.match(notCollected.detail, /暂停/);
  assert.equal(notCollected.violated, false);
});

test('对象行新鲜度文案区分未采集与违约', () => {
  assert.equal(describeObjectFreshness(summary({ freshnessState: 'not-collected', actualLagSeconds: null })), '实际新鲜度未采集');
  assert.match(describeObjectFreshness(summary()), /在 5 minutes 内/);
  assert.match(describeObjectFreshness(summary({ freshnessViolated: true, actualLagSeconds: 840 })), /超过 5 minutes/);
});

// ---------------------------------------------------------------------------
// 模式与一致性
// ---------------------------------------------------------------------------

test('刷新模式文案保留选择原因、全量原因与重新初始化原因', () => {
  const full = describeRefreshMode(modeInfo());
  assert.equal(full.label, '全量刷新');
  assert.equal(full.tone, 'warning');
  assert.match(full.reason, /没有变更数据捕获/);
  assert.match(full.fullRefreshReason, /整段重算/);
  assert.equal(full.reasonMissing, false);

  const reinit = describeRefreshMode(modeInfo({ mode: 'auto', modeLabel: '自动刷新', fullRefreshReason: 'Schema 变更后重建', reinitialized: true, reinitializeReason: '上游新增字段' }));
  assert.ok(reinit.notes.some((note) => note.includes('重新初始化原因：上游新增字段')));
  assert.equal(reinit.reinitializeReason, '上游新增字段');

  const missing = describeRefreshMode({ ...modeInfo({ reason: '  ', fullRefreshReason: '' }), mode: 'full' });
  assert.equal(missing.reasonMissing, true);
  assert.match(missing.reason, /未说明/);
  assert.match(missing.fullRefreshReason, /必须补充/);

  const empty = describeRefreshMode(null);
  assert.equal(empty.label, '未知刷新模式');
  assert.equal(empty.reasonMissing, true);
  assert.match(empty.notes[0], /不能推断/);
});

test('一致性三态、成员状态与快照时间文案', () => {
  const consistent = describeConsistency(consistency());
  assert.equal(consistent.label, '组内一致性已达成');
  assert.equal(consistent.tone, 'healthy');
  assert.match(consistent.countsText, /一致 3/);
  assert.match(consistent.snapshotText, /^2026-/);

  const partial = describeConsistency(consistency({
    status: 'partial', statusLabel: '组内部分落后', consistentSnapshotAt: null,
    consistentCount: 1, laggingCount: 1, missingCount: 1, note: '成员未对齐',
  }));
  assert.equal(partial.label, '组内部分落后');
  assert.equal(partial.tone, 'warning');
  assert.equal(partial.snapshotText, '未达成共享快照');
  assert.match(partial.countsText, /落后 1/);

  const notCollected = describeConsistency(consistency({ state: 'not-collected', reason: '对象已暂停' }));
  assert.equal(notCollected.label, '一致性未采集');
  assert.equal(notCollected.collected, false);
  assert.match(notCollected.detail, /暂停/);

  assert.equal(describeConsistency(null).label, '一致性未采集');
  const member = describeConsistencyMember(consistency().members[1]);
  assert.match(member, /与组快照一致/);
  assert.match(member, /3 分钟/);
  assert.equal(describeConsistencyMember(null), '未采集');
});

// ---------------------------------------------------------------------------
// 刷新历史与结果
// ---------------------------------------------------------------------------

test('刷新结果文案区分成功、失败、跳过与未知枚举', () => {
  const succeeded = describeRefreshResult(run());
  assert.equal(succeeded.label, '成功');
  assert.equal(succeeded.tone, 'healthy');
  assert.match(succeeded.detail, /1,340,000 行/);

  const failed = describeRefreshResult(run({ result: 'failed', resultLabel: '失败', failureReason: '快照不可见', errorExcerpt: 'DELTA_SCAN_FAILED' }));
  assert.equal(failed.label, '失败');
  assert.equal(failed.tone, 'danger');
  assert.equal(failed.reasonText, '快照不可见');
  assert.equal(failed.excerptText, 'DELTA_SCAN_FAILED');

  const skipped = describeRefreshResult(run({ result: 'skipped', resultLabel: '跳过', rowsProcessed: 0, bytesProcessed: 0, estimatedCost: 0, skipReason: '上游无新提交' }));
  assert.equal(skipped.label, '跳过');
  assert.equal(skipped.tone, 'warning');
  assert.match(skipped.reasonText, /上游无新提交/);
  assert.match(skipped.detail, /跳过不是成功刷新/);

  const unknown = describeRefreshResult(run({ result: 'pending' as unknown as RefreshRun['result'], resultLabel: '未知' }));
  assert.equal(unknown.label, '未知结果');
  assert.match(unknown.reasonText, /不能按成功处理/);
  assert.equal(describeRefreshResult(null).label, '未采集刷新结果');
});

test('刷新历史聚合覆盖空历史、成功/失败/跳过与零成本', () => {
  const empty = summarizeRefreshHistory([]);
  assert.equal(empty.hasData, false);
  assert.equal(empty.count, 0);
  assert.equal(empty.costText, '未采集');
  assert.equal(empty.latest, null);

  const skipped = run({ result: 'skipped', resultLabel: '跳过', rowsProcessed: 0, bytesProcessed: 0, estimatedCost: 0 });
  const failed = run({ refreshId: 'refresh-2', result: 'failed', resultLabel: '失败', estimatedCost: 0.12, rowsProcessed: 120, bytesProcessed: 46, failureReason: '失败', errorExcerpt: 'E' });
  const summaryValue = summarizeRefreshHistory([run(), failed, skipped]);
  assert.equal(summaryValue.hasData, true);
  assert.equal(summaryValue.count, 3);
  assert.equal(summaryValue.succeeded, 1);
  assert.equal(summaryValue.failed, 1);
  assert.equal(summaryValue.skipped, 1);
  assert.equal(summaryValue.totalRows, 1_340_000 + 120);
  assert.equal(summaryValue.totalCost, 0.96 + 0.12);
  assert.match(summaryValue.costText, /估算 · 非账单/);

  const zero = summarizeRefreshHistory([skipped]);
  assert.equal(zero.totalCost, 0);
  assert.equal(zero.costText, 'US$0.00（估算 · 非账单）');
  assert.equal(zero.rowsText, '0 行');
  assert.equal(zero.bytesText, '0 B');
});

// ---------------------------------------------------------------------------
// 冻结与回填
// ---------------------------------------------------------------------------

test('冻结区间文案覆盖空值、时间区间、分区与未声明', () => {
  assert.equal(describeFreezeRange(null), '未采集冻结范围');
  assert.equal(describeFreezeRange({ kind: 'none', partitions: [], text: '' }), '未声明冻结范围');
  assert.match(describeFreezeRange({ kind: 'time-range', from: now, to: now, partitions: [], text: '' }), /~/);
  assert.equal(describeFreezeRange({ kind: 'partition', partitions: ['2026-11-01', '2026-11-02'], text: '' }), '2 个分区（2026-11-01 ~ 2026-11-02）');
  assert.equal(describeFreezeRange({ kind: 'time-range', partitions: [], text: '按 order_day 分区冻结' }), '按 order_day 分区冻结');
});

test('回填文案覆盖待审批、已完成、未采集与 paused 对象', () => {
  const pending = describeBackfill(backfill());
  assert.equal(pending.label, '等待审批');
  assert.equal(pending.tone, 'warning');
  assert.equal(pending.progressText, '0% · 0 / 15 分区');
  assert.match(pending.idempotencyText, /幂等/);

  const completed = describeBackfill(backfill({ status: 'completed', statusLabel: '回填完成', progressPercent: 100, processedPartitions: 15 }));
  assert.equal(completed.label, '回填完成');
  assert.equal(completed.tone, 'healthy');
  assert.match(completed.progressText, /100%/);

  const paused = describeBackfill(backfill({ state: 'not-collected', reason: '对象已暂停：未采集' }));
  assert.equal(paused.collected, false);
  assert.match(paused.detail, /暂停/);

  assert.equal(describeBackfill(null).label, '未采集冻结与回填');
});

// ---------------------------------------------------------------------------
// 筛选、选中与暂停对象
// ---------------------------------------------------------------------------

test('对象筛选按类型与状态组合，未知筛选不会误匹配', () => {
  const items = [
    summary({ id: 'a', type: 'dynamic-table', status: 'active' }),
    summary({ id: 'b', type: 'materialized-view', status: 'active' }),
    summary({ id: 'c', type: 'streaming-table', status: 'paused' }),
  ];
  assert.deepEqual(filterDeclarativeObjects(items).map((item) => item.id), ['a', 'b', 'c']);
  assert.deepEqual(filterDeclarativeObjects(items, { type: 'streaming-table', status: 'all' }).map((item) => item.id), ['c']);
  assert.deepEqual(filterDeclarativeObjects(items, { type: 'all', status: 'active' }).map((item) => item.id), ['a', 'b']);
  assert.deepEqual(filterDeclarativeObjects(items, { type: 'streaming-table', status: 'active' }), []);
  assert.deepEqual(filterDeclarativeObjects(null), []);
  assert.equal(resolveDeclarativeSelection(items, 'b'), 'b');
  assert.equal(resolveDeclarativeSelection(items, 'missing'), 'a');
  assert.equal(resolveDeclarativeSelection([], 'a'), null);
});

test('paused 对象给出原因，非 paused 返回 null', () => {
  const paused = detail({
    object: summary({ status: 'paused', statusLabel: '已暂停' }),
    schedule: schedule({ state: 'not-collected', reason: '对象已暂停 14 天：调度器不再排定刷新。' }),
  });
  assert.match(describePausedObject(paused) ?? '', /暂停/);
  assert.equal(describePausedObject(detail()), null);
  assert.equal(describePausedObject(null), null);
});

// ---------------------------------------------------------------------------
// 操作申请
// ---------------------------------------------------------------------------

test('申请预览包含下游、下次刷新、成本、审批与风险', () => {
  const preview = buildDeclarativeRequestPreview(detail(), 'refresh');
  assert.equal(preview.actionLabel, '手动刷新');
  assert.match(preview.downstreamText, /1 个直接下游/);
  assert.match(preview.nextRefreshText, /下次刷新/);
  assert.match(preview.costText, /估算 · 非账单/);
  assert.equal(preview.approvalText, '需要人工审批 · 仅登记，不执行');
  assert.ok(preview.riskNotes.some((note) => note.includes('只登记申请')));

  const pausedDetail = detail({
    object: summary({ status: 'paused', statusLabel: '已暂停' }),
    costs: { ...detail().costs, state: 'not-collected', reason: '对象已暂停' },
    schedule: schedule({ state: 'not-collected', reason: '对象已暂停' }),
  });
  const pausedPreview = buildDeclarativeRequestPreview(pausedDetail, 'resume');
  assert.equal(pausedPreview.costText, '未采集刷新成本，无法估算');
  assert.match(pausedPreview.nextRefreshText, /重新排定/);
});

test('申请影响摘要处理未评估、零成本与未采集成本', () => {
  const impact: DeclarativeRequestImpact = {
    action: 'refresh',
    actionLabel: '手动刷新',
    downstreamCount: 0,
    downstreamNames: [],
    maskedDownstreamCount: 0,
    nextRefreshAt: null,
    nextRefreshNote: '未排定',
    estimatedCost: 0,
    estimatedRows: 0,
    estimatedDurationMs: 0,
    costNote: '历史平均估算',
    impactEvaluated: false,
    impactNote: '影响范围未评估',
    evidence,
  };
  const described = describeRequestImpact(impact);
  assert.match(described.downstreamText, /0 不代表没有下游/);
  assert.equal(described.costText, 'US$0.00（估算 · 非账单） · 历史平均估算');
  assert.equal(described.rowsText, '0 行');
  assert.equal(described.durationText, '0 毫秒');
  const missing = describeRequestImpact({ ...impact, estimatedCost: null, estimatedRows: null, estimatedDurationMs: null });
  assert.equal(missing.costText, '未采集估算成本');
  assert.equal(missing.rowsText, '未采集');
  assert.equal(describeRequestImpact(null).downstreamText, '未采集');
});

test('申请结果文案区分 pending 与异常 executed，并包含风险提示', () => {
  const request: DeclarativeRequest = {
    requestId: 'declreq-1',
    objectId: 'dt-growth-funnel',
    objectName: 'dt_growth_funnel_1h',
    action: 'pause',
    actionLabel: '暂停刷新',
    reason: '埋点切换',
    requestedAt: now,
    requiresApproval: true,
    executed: false,
    state: 'pending',
    impact: {
      action: 'pause', actionLabel: '暂停刷新', downstreamCount: 4, downstreamNames: ['a'], maskedDownstreamCount: 0,
      nextRefreshAt: null, nextRefreshNote: '暂停后取消', estimatedCost: 0.6, estimatedRows: 100, estimatedDurationMs: 1000,
      costNote: '', impactEvaluated: true, impactNote: '', evidence,
    },
    riskNotes: declarativeRiskNotes('pause'),
    note: '仅登记待审批申请。',
    evidence,
  };
  const pending = describeDeclarativeRequest(request);
  assert.equal(pending.stateText, 'state=pending · 待审批');
  assert.equal(pending.executedText, '未执行 · executed=false');
  assert.equal(pending.tone, 'warning');
  const executed = describeDeclarativeRequest({ ...request, executed: true });
  assert.equal(executed.tone, 'danger');
  assert.match(executed.executedText, /异常/);
  assert.match(executed.approvalText, /需要人工审批/);
  assert.equal(describeDeclarativeRequest(null).stateText, '未采集');
  assert.ok(declarativeRiskNotes('resume').some((note) => note.includes('全量重新初始化')));
});

test('调度与刷新摘要文案处理未采集、刷新中与无下次刷新', () => {
  assert.equal(describeSchedule(null), '调度未采集');
  assert.match(describeSchedule(schedule({ state: 'not-collected', reason: '对象已暂停' })), /调度未采集/);
  assert.match(describeSchedule(schedule({ refreshInProgress: true, currentRefreshStartedAt: now })), /刷新中/);
  assert.equal(describeSchedule(schedule({ nextRefreshAt: null })), '没有下次刷新时间');
  assert.match(describeSchedule(schedule()), /下次刷新/);
  assert.equal(describeRefreshSummary(null), '刷新历史未采集');
  assert.match(describeRefreshSummary(detail().refreshSummary), /4 次刷新/);
});
