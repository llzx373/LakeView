import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  EvidenceMeta,
  QueryFingerprintStats,
  QueryLeaderboardList,
  QueryLeaderboardWindow,
  QueryOperatorProfile,
  QueryRunSummary,
  QuerySort,
  QueryStage,
  QueryStatus,
} from './types.ts';
import {
  QUERY_FILTERS_API_URL,
  buildQueriesApiUrl,
  buildQueryDetailApiUrl,
  buildQueryLeaderboardApiUrl,
  compareQueryRows,
  decodeQueryWorkloadFilters,
  defaultQueryWorkloadFilters,
  defaultQuerySortDirection,
  describeDurationBreakdown,
  describeFingerprintChange,
  describeOperatorTree,
  describeQueryCost,
  describeQueryErrorCategory,
  describeQueryIO,
  describeQueryLeaderboard,
  describeQueryRow,
  describeQuerySourceApp,
  describeQueryStatus,
  describeQueryWorkloadFilters,
  describeQueryRetries,
  describeQueryTimeRange,
  encodeQueryWorkloadFilters,
  findSlowestQueryOperator,
  flattenQueryOperators,
  formatQueryRate,
  fromDateTimeLocalValue,
  getQueryWorkloadFromSearch,
  getSelectedQueryFromSearch,
  isDefaultQueryWorkloadFilters,
  resolveQuerySelection,
  sortQueryRows,
  summarizeQueryStages,
  toDateTimeLocalValue,
  withQueryWorkloadInUrl,
} from './queryWorkload.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置查询演示数据',
  window: '查询工作负载单元测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function makeSummary(overrides: Partial<QueryRunSummary> = {}): QueryRunSummary {
  return {
    queryId: 'q-a',
    fingerprint: 'fp-1',
    status: 'succeeded',
    submittedBy: 'zhao.min',
    role: 'finance_analyst',
    sourceApp: 'sql-editor',
    sourceAppName: 'LakeView SQL 编辑器',
    database: 'finance',
    warehouse: 'wh-finance-small',
    queuedAt: '2026-12-03T09:00:00Z',
    startedAt: '2026-12-03T09:00:01Z',
    durationMs: 1000,
    scannedBytes: 1024,
    returnedRows: 10,
    retryCount: 0,
    scannedTables: ['lakeview.dws.payment_wide'],
    failureNote: '',
    ...overrides,
  };
}

function makeOperator(nodeId: string, durationMs: number, children: QueryOperatorProfile[] = []): QueryOperatorProfile {
  return { nodeId, name: `算子 ${nodeId}`, type: 'scan', durationMs, rows: 1, outputBytes: 1, slowest: false, children };
}

function makeLeaderboard(overrides: Partial<QueryLeaderboardList> = {}): QueryLeaderboardList {
  return {
    kind: 'slow',
    title: '慢查询',
    window: '24h',
    windowLabel: '最近 24 小时',
    sampleSize: 5,
    minimumSample: 3,
    sortBasis: '窗口内已结束查询按总耗时降序',
    insufficientSample: false,
    items: [{
      rank: 1,
      queryId: 'q-a',
      status: 'succeeded',
      submittedBy: 'zhao.min',
      role: 'finance_analyst',
      warehouse: 'wh-finance-small',
      database: 'finance',
      sourceApp: 'sql-editor',
      startedAt: '2026-12-03T09:00:00Z',
      durationMs: 1000,
      scannedBytes: 1024,
      returnedRows: 10,
    }],
    note: '演示数据',
    evidence,
    ...overrides,
  };
}

function makeFingerprint(overrides: Partial<QueryFingerprintStats> = {}): QueryFingerprintStats {
  return {
    fingerprint: 'fp-1',
    normalizedSql: 'select ?',
    executionCount: 6,
    completedCount: 6,
    averageDurationMs: 12000,
    maxDurationMs: 22400,
    latestDurationMs: 21800,
    latestQueryId: 'q-orders-daily',
    latestStartedAt: '2026-12-03T09:00:00Z',
    trendWindow: '同指纹最近 6 次执行',
    sampleIntervalSeconds: 86_400,
    trend: [],
    comparison: {
      available: true,
      changeRate: 1.5873,
      currentWindowLabel: '最近 3 次已完成执行',
      previousWindowLabel: '前序 3 次已完成执行',
      currentSampleCount: 3,
      previousSampleCount: 3,
      currentAverageMs: 21733.3,
      previousAverageMs: 8400,
      note: '对比说明',
    },
    degraded: true,
    degradeNote: '变慢超过阈值',
    note: '演示数据',
    evidence,
    ...overrides,
  };
}

/* ---------------------------------------------------------------------------
 * 筛选条件 ↔ URL
 * ------------------------------------------------------------------------- */

test('筛选编码只写非默认值，并能完整往返', () => {
  assert.equal(encodeQueryWorkloadFilters(defaultQueryWorkloadFilters()), '');
  assert.equal(isDefaultQueryWorkloadFilters(defaultQueryWorkloadFilters()), true);
  assert.equal(isDefaultQueryWorkloadFilters({ user: 'zhao.min' }), false);

  const filters = {
    ...defaultQueryWorkloadFilters(),
    user: 'zhao.min',
    role: 'finance_analyst',
    warehouse: 'wh-finance-small',
    database: 'finance',
    statuses: ['failed', 'timed-out'] as QueryStatus[],
    from: '2026-12-01T00:00:00.000Z',
    to: '2026-12-03T00:00:00.000Z',
    sort: 'duration-desc' as QuerySort,
    limit: 50,
    window: '7d' as QueryLeaderboardWindow,
  };
  const encoded = encodeQueryWorkloadFilters(filters);
  assert.equal(encoded.includes('status=failed%2Ctimed-out'), true);
  const params = new URLSearchParams(encoded);
  assert.equal(params.get('user'), 'zhao.min');
  assert.equal(params.get('role'), 'finance_analyst');
  assert.equal(params.get('warehouse'), 'wh-finance-small');
  assert.equal(params.get('database'), 'finance');
  assert.equal(params.get('status'), 'failed,timed-out');
  assert.equal(params.get('limit'), '50');
  assert.equal(params.get('sort'), 'duration-desc');
  assert.equal(params.get('window'), '7d');
  assert.equal(params.get('from'), '2026-12-01T00:00:00.000Z');

  const decoded = decodeQueryWorkloadFilters(encoded);
  assert.deepEqual(decoded.issues, []);
  assert.deepEqual(decoded.filters, filters);
});

test('非法查询串回退默认值并给出可读原因', () => {
  const decoded = decodeQueryWorkloadFilters(
    'status=failed,unknown&sort=fastest&limit=0&window=30m&from=yesterday&to=2026-12-01T00:00:00Z&bogus=1',
  );
  assert.ok(decoded.issues.length >= 5);
  assert.deepEqual(decoded.filters.statuses, ['failed']);
  assert.equal(decoded.filters.sort, 'recent');
  assert.equal(decoded.filters.limit, 20);
  assert.equal(decoded.filters.window, '24h');
  assert.equal(decoded.filters.from, '');
  assert.equal(decoded.filters.to, '2026-12-01T00:00:00.000Z');
  assert.ok(decoded.issues.some((issue) => issue.includes('unknown')));
  assert.ok(decoded.issues.some((issue) => issue.includes('bogus')));
  assert.ok(decoded.issues.some((issue) => issue.includes('limit')));

  const reversed = decodeQueryWorkloadFilters('from=2026-12-03T00:00:00Z&to=2026-12-01T00:00:00Z');
  assert.equal(reversed.filters.from, '');
  assert.equal(reversed.filters.to, '');
  assert.ok(reversed.issues.some((issue) => issue.includes('to 必须晚于 from')));

  const empty = decodeQueryWorkloadFilters(null);
  assert.deepEqual(empty.filters, defaultQueryWorkloadFilters());
  assert.deepEqual(empty.issues, []);
});

test('URL 参数与服务端查询参数一一对应', () => {
  const filters = {
    ...defaultQueryWorkloadFilters(),
    statuses: ['succeeded', 'failed'] as QueryStatus[],
    user: 'zhao.min',
    role: 'finance_analyst',
    warehouse: 'wh-finance-small',
    database: 'finance',
    from: '2026-12-01T00:00:00.000Z',
    to: '2026-12-02T00:00:00.000Z',
    sort: 'scanned-desc' as QuerySort,
    limit: 10,
  };
  const url = new URL(buildQueriesApiUrl(filters), 'http://lakeview.local');
  assert.equal(url.pathname, '/api/v1/queries');
  assert.equal(url.searchParams.get('limit'), '10');
  assert.equal(url.searchParams.get('status'), 'succeeded,failed');
  assert.equal(url.searchParams.get('user'), 'zhao.min');
  assert.equal(url.searchParams.get('role'), 'finance_analyst');
  assert.equal(url.searchParams.get('warehouse'), 'wh-finance-small');
  assert.equal(url.searchParams.get('database'), 'finance');
  assert.equal(url.searchParams.get('from'), '2026-12-01T00:00:00.000Z');
  assert.equal(url.searchParams.get('to'), '2026-12-02T00:00:00.000Z');
  assert.equal(url.searchParams.get('sort'), 'scanned-desc');
  assert.equal(url.searchParams.get('window'), null);

  assert.equal(buildQueryLeaderboardApiUrl('7d'), '/api/v1/queries/leaderboard?window=7d');
  assert.equal(buildQueryDetailApiUrl('q-payment/reconcile'), '/api/v1/queries/q-payment%2Freconcile');
  assert.equal(QUERY_FILTERS_API_URL, '/api/v1/queries/filters');

  const defaultUrl = new URL(buildQueriesApiUrl({ ...defaultQueryWorkloadFilters(), statuses: [], user: '' }), 'http://lakeview.local');
  assert.equal(defaultUrl.searchParams.get('limit'), '20');
  assert.equal(defaultUrl.searchParams.get('status'), null);
  assert.equal(defaultUrl.searchParams.get('user'), null);
});

test('刷新恢复：筛选与选中查询写回 URL，并保留其它页面参数', () => {
  const current = 'http://lakeview.local/?page=observability&pipeline=pl-orders';
  const filters = { ...defaultQueryWorkloadFilters(), user: 'li.na', statuses: ['failed'] as QueryStatus[] };
  const written = withQueryWorkloadInUrl(current, filters, 'q-payment-reconcile');
  const url = new URL(written);
  assert.equal(url.searchParams.get('page'), 'observability');
  assert.equal(url.searchParams.get('pipeline'), 'pl-orders');
  assert.equal(url.searchParams.get('query'), 'q-payment-reconcile');
  assert.equal(url.searchParams.get('queries'), 'user=li.na&status=failed');

  const restored = getQueryWorkloadFromSearch(url.search);
  assert.deepEqual(restored.issues, []);
  assert.deepEqual(restored.filters, filters);
  assert.equal(getSelectedQueryFromSearch(url.search), 'q-payment-reconcile');

  const cleared = withQueryWorkloadInUrl(written, defaultQueryWorkloadFilters(), null);
  const clearedUrl = new URL(cleared);
  assert.equal(clearedUrl.searchParams.get('queries'), null);
  assert.equal(clearedUrl.searchParams.get('query'), null);
  assert.equal(clearedUrl.searchParams.get('page'), 'observability');
});

/* ---------------------------------------------------------------------------
 * 耗时分解与比率
 * ------------------------------------------------------------------------- */

test('耗时分解比例与总耗时一致性', () => {
  const breakdown = describeDurationBreakdown({
    queueMs: 100, compileMs: 200, executionMs: 700, durationMs: 1000, status: 'succeeded',
  });
  assert.equal(breakdown.totalMs, 1000);
  assert.equal(breakdown.chartable, true);
  assert.equal(breakdown.consistent, true);
  assert.deepEqual(breakdown.segments.map((segment) => segment.key), ['queue', 'compile', 'execution']);
  assert.ok(Math.abs(breakdown.segments[0].share - 0.1) < 1e-9);
  assert.ok(Math.abs(breakdown.segments[2].share - 0.7) < 1e-9);
  const shareSum = breakdown.segments.reduce((sum, segment) => sum + segment.share, 0);
  assert.ok(Math.abs(shareSum - 1) < 1e-9);

  const queued = describeDurationBreakdown({ queueMs: 0, compileMs: 0, executionMs: 0, durationMs: 0, status: 'queued' });
  assert.equal(queued.chartable, false);
  assert.deepEqual(queued.segments.map((segment) => segment.share), [0, 0, 0]);
  assert.ok(queued.note.includes('排队'));

  const inconsistent = describeDurationBreakdown({ queueMs: 100, compileMs: 200, executionMs: 700, durationMs: 2000, status: 'succeeded' });
  assert.equal(inconsistent.consistent, false);
  assert.ok(inconsistent.note.includes('不一致'));

  const running = describeDurationBreakdown({ queueMs: 40, compileMs: 70, executionMs: 62000, durationMs: 62110, status: 'running' });
  assert.equal(running.consistent, true);
  assert.ok(running.segments[2].label.includes('已用时'));

  assert.equal(describeDurationBreakdown(null).chartable, false);
});

test('裁剪率 / 命中率格式化覆盖 0、1 与缺失', () => {
  assert.equal(formatQueryRate(null), '未采集');
  assert.equal(formatQueryRate(undefined), '未采集');
  assert.equal(formatQueryRate(Number.NaN), '未采集');
  assert.equal(formatQueryRate(0), '0.0%');
  assert.equal(formatQueryRate(1), '100.0%');
  assert.equal(formatQueryRate(0.1234), '12.3%');
  assert.equal(formatQueryRate(1.5), '100.0%');
  assert.equal(formatQueryRate(-0.5), '0.0%');

  const io = describeQueryIO({
    scannedTables: [{
      tableName: 'lakeview.ods.fact_orders', assetId: 'orders',
      scannedPartitions: 0, totalPartitions: 0, scannedFiles: 0, totalFiles: 0, scannedBytes: 0,
    }],
    scannedPartitions: 0, totalPartitions: 0, scannedFiles: 0, totalFiles: 0,
    scannedBytes: 0, returnedBytes: 0,
    partitionPruningRate: 0, filePruningRate: 0, cacheHitRate: 1,
    materializedViewHitRate: 0, materializedViews: [],
    note: '', evidence,
  });
  assert.equal(io.available, true);
  assert.ok(io.cacheText.includes('100.0%'));
  assert.ok(io.rateText.includes('0.0%'));
  assert.ok(io.note.includes('不可解读'));

  const missing = describeQueryIO(null);
  assert.equal(missing.available, false);
  assert.equal(missing.scannedText, '未采集');
});

test('时间范围文案区分未设置与非法时间', () => {
  assert.equal(describeQueryTimeRange('', ''), '不限 → 不限');
  assert.ok(describeQueryTimeRange('2026-12-01T00:00:00Z', null).startsWith('2026-12-01'));
  assert.equal(describeQueryTimeRange('not-a-time', ''), '时间范围无法解析');
});

test('datetime-local 与 RFC3339 互相转换，非法输入显式返回空或 null', () => {
  const local = toDateTimeLocalValue('2026-12-01T00:00:00Z');
  assert.match(local, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/);
  assert.equal(toDateTimeLocalValue(''), '');
  assert.equal(toDateTimeLocalValue('not-a-time'), '');
  const roundTrip = fromDateTimeLocalValue(local);
  assert.ok(typeof roundTrip === 'string' && roundTrip.endsWith('Z'));
  assert.equal(fromDateTimeLocalValue(''), '');
  assert.equal(fromDateTimeLocalValue(null), '');
  assert.equal(fromDateTimeLocalValue('not-a-time'), null);
});

/* ---------------------------------------------------------------------------
 * 排行榜与指纹
 * ------------------------------------------------------------------------- */

test('排行榜样本不足必须显式标注且不给确定性排名', () => {
  const healthy = describeQueryLeaderboard(makeLeaderboard());
  assert.equal(healthy.available, true);
  assert.equal(healthy.insufficientSample, false);
  assert.equal(healthy.sampleText, '样本 5 条 · 阈值 3 条');
  assert.ok(healthy.windowText.includes('24'));
  assert.ok(healthy.basisText.includes('耗时'));

  const insufficient = describeQueryLeaderboard(makeLeaderboard({
    sampleSize: 2,
    insufficientSample: true,
    reason: '最近 24 小时 内仅有 2 条可比较样本，少于 3 条阈值：只陈列样本、不提供确定性排名。',
  }));
  assert.equal(insufficient.available, false);
  assert.equal(insufficient.insufficientSample, true);
  assert.equal(insufficient.shortLabel, '样本不足');
  assert.ok(insufficient.reasonText.includes('少于 3 条'));

  const empty = describeQueryLeaderboard(null);
  assert.equal(empty.available, false);
  assert.equal(empty.shortLabel, '未采集');
});

test('同指纹性能变化文案写明对比窗口与样本数，样本不足不下结论', () => {
  const degraded = describeFingerprintChange(makeFingerprint());
  assert.equal(degraded.available, true);
  assert.equal(degraded.degraded, true);
  assert.equal(degraded.tone, 'danger');
  assert.equal(degraded.text, '变慢 158.7%');
  assert.ok(degraded.detail.includes('最近 3 次已完成执行'));
  assert.ok(degraded.detail.includes('前序 3 次已完成执行'));
  assert.ok(degraded.detail.includes('8400.0 ms'));

  const faster = describeFingerprintChange(makeFingerprint({
    degraded: false,
    comparison: { ...makeFingerprint().comparison, changeRate: -0.25 },
  }));
  assert.equal(faster.text, '变快 25.0%');
  assert.equal(faster.tone, 'positive');

  const flat = describeFingerprintChange(makeFingerprint({
    degraded: false,
    comparison: { ...makeFingerprint().comparison, changeRate: 0.001 },
  }));
  assert.equal(flat.text, '与前序窗口基本持平');

  const insufficient = describeFingerprintChange(makeFingerprint({
    degraded: false,
    comparison: {
      available: false,
      changeRate: 0,
      currentWindowLabel: '最近窗口未形成（需要至少 2 次已完成执行）',
      previousWindowLabel: '前序窗口未形成（需要至少 2 次已完成执行）',
      currentSampleCount: 0,
      previousSampleCount: 0,
      currentAverageMs: 0,
      previousAverageMs: 0,
      note: '同指纹已完成执行 2 次；等长窗口各需 2 次，样本不足时不给变化率。',
    },
  }));
  assert.equal(insufficient.available, false);
  assert.equal(insufficient.text, '样本不足 · 不给变化率');
  assert.ok(insufficient.detail.includes('样本不足'));

  assert.equal(describeFingerprintChange(null).available, false);
});

/* ---------------------------------------------------------------------------
 * 算子树
 * ------------------------------------------------------------------------- */

test('算子树拍平、最耗时节点定位与降级', () => {
  const roots: QueryOperatorProfile[] = [
    makeOperator('op-01', 100, [
      makeOperator('op-02', 800, [
        makeOperator('op-03', 4200),
        makeOperator('op-04', 700, [makeOperator('op-05', 2100)]),
      ]),
    ]),
  ];
  const flat = flattenQueryOperators(roots);
  assert.equal(flat.length, 5);
  assert.deepEqual(flat.map((node) => node.depth), [1, 2, 3, 3, 4]);
  assert.deepEqual(flat[4].path, ['算子 op-01', '算子 op-02', '算子 op-04', '算子 op-05']);
  assert.equal(flat[4].parentId, 'op-04');
  assert.equal(flat[0].hasChildren, true);
  assert.equal(flat[2].hasChildren, false);

  const slowest = findSlowestQueryOperator(flat, 'op-03');
  assert.equal(slowest?.nodeId, 'op-03');
  assert.equal(slowest?.durationMs, 4200);

  const fallback = findSlowestQueryOperator(flat, 'op-missing');
  assert.equal(fallback?.nodeId, 'op-03');

  const tie = findSlowestQueryOperator(flattenQueryOperators([makeOperator('op-z', 500), makeOperator('op-a', 500)]));
  assert.equal(tie?.nodeId, 'op-a');
  assert.equal(findSlowestQueryOperator([]), null);
  assert.deepEqual(flattenQueryOperators(null), []);

  const described = describeOperatorTree({
    roots,
    slowestNodeId: 'op-03',
    slowestNodeName: '算子 op-03',
    slowestNodeDurationMs: 4200,
    slowestNodeDepth: 3,
    totalSelfDurationMs: 6900,
    maxDepth: 4,
    nodeCount: 5,
    degraded: false,
    note: '自耗时',
    evidence,
  });
  assert.equal(described.available, true);
  assert.equal(described.nodeCount, 5);
  assert.equal(described.maxDepth, 4);
  assert.ok(described.slowestText.includes('第 3 层'));
  assert.ok(described.slowestText.includes('4.2 秒'));

  const degraded = describeOperatorTree({
    roots: [], slowestNodeId: '', slowestNodeName: '', slowestNodeDurationMs: 0, slowestNodeDepth: 0,
    totalSelfDurationMs: 0, maxDepth: 0, nodeCount: 0, degraded: true, note: '查询尚未进入执行阶段', evidence,
  });
  assert.equal(degraded.available, false);
  assert.equal(degraded.degraded, true);
  assert.equal(describeOperatorTree(null).available, false);

  const stages: QueryStage[] = [
    { stageId: 'stg-01', name: 'scan', type: 'scan', durationMs: 100, rows: 1, bytes: 1, slowest: false },
    { stageId: 'stg-02', name: 'join', type: 'join', durationMs: 200, rows: 1, bytes: 1, slowest: true },
  ];
  const stageSummary = summarizeQueryStages(stages);
  assert.equal(stageSummary.slowestStageId, 'stg-02');
  assert.equal(stageSummary.totalMs, 300);
  assert.equal(summarizeQueryStages([]).slowestStageId, null);
});

/* ---------------------------------------------------------------------------
 * 成本与错误
 * ------------------------------------------------------------------------- */

test('成本估算文案始终声明估算、非账单与延迟', () => {
  const available = describeQueryCost({
    available: true, currency: 'CNY', estimatedCost: 0.02, basis: 'runtime', basisLabel: '按运行时长 × Warehouse 单价',
    unitPrice: 3.2, unit: 'CNY/小时', quantity: 0.0061, quantityUnit: '小时运行', isEstimate: true,
    billingStatus: 'estimate-not-bill', billingNote: '估算 · 非账单 · 可能有延迟', dataDelayHours: 72,
    delayNote: '成本数据最长可能有 72 小时延迟；该估算不随 2 秒实时遥测更新，不能当作实时账单。',
    costDomainNote: '成本域属于步骤 14', note: '', evidence,
  });
  assert.equal(available.available, true);
  assert.equal(available.amountText, '¥0.02');
  assert.equal(available.estimateText, '估算 · 非账单 · 可能有延迟');
  assert.ok(available.delayText.includes('72 小时'));
  assert.equal(available.tone, 'warning');
  assert.ok(available.detailText.includes('按运行时长 × Warehouse 单价'));

  const pending = describeQueryCost({
    available: false, currency: 'CNY', estimatedCost: 0, basis: 'runtime', basisLabel: '按运行时长 × Warehouse 单价',
    unitPrice: 3.2, unit: 'CNY/小时', quantity: 0, quantityUnit: '小时运行', isEstimate: true,
    billingStatus: 'estimate-not-bill', billingNote: '估算 · 非账单 · 查询尚未结束，未生成成本估算', dataDelayHours: 72,
    delayNote: '成本数据最长可能有 72 小时延迟', costDomainNote: '成本域属于步骤 14', note: '', evidence,
  });
  assert.equal(pending.available, false);
  assert.ok(pending.detailText.includes('尚未结束'));

  const missing = describeQueryCost(null);
  assert.equal(missing.available, false);
  assert.equal(missing.amountText, '未采集');
});

test('错误分类与重试摘要', () => {
  assert.equal(describeQueryErrorCategory('timeout'), '超时');
  assert.equal(describeQueryErrorCategory('unknown-kind'), '未识别分类');
  assert.equal(describeQueryErrorCategory(null), '未分类');

  const summary = describeQueryRetries({
    query: {
      queryId: 'q-payment-reconcile', sqlText: '', fingerprint: 'fp', status: 'succeeded', submittedBy: 'zhao.min',
      role: 'finance_analyst', sourceApp: 'sql-editor', sourceAppName: '', database: 'finance', schema: 'mart',
      warehouse: 'wh-finance-small', computeUnit: '', queueMs: 0, compileMs: 0, executionMs: 0, durationMs: 0,
      returnedRows: 0, retryCount: 1, scannedBytes: 0, scannedTables: [], evidence,
    },
    retries: [
      { attempt: 1, status: 'failed', durationMs: 100, reason: 'Shuffle 服务未就绪', errorCode: 'TRANSIENT_SHUFFLE_UNAVAILABLE', evidence },
      { attempt: 2, status: 'succeeded', durationMs: 200, evidence },
    ],
    errors: [{ code: 'OUT_OF_MEMORY', message: '内存超限', category: 'resource', retryable: true, evidence }],
  });
  assert.equal(summary.retried, true);
  assert.equal(summary.retryText, '1 次重试 · 2 个 Attempt');
  assert.equal(summary.reasonText, 'Shuffle 服务未就绪');
  assert.ok(summary.errorText.includes('资源不足'));

  const plain = describeQueryRetries({
    query: {
      queryId: 'q', sqlText: '', fingerprint: 'fp', status: 'succeeded', submittedBy: '', role: '', sourceApp: 'bi',
      sourceAppName: '', database: '', schema: '', warehouse: '', computeUnit: '', queueMs: 0, compileMs: 0,
      executionMs: 0, durationMs: 0, returnedRows: 0, retryCount: 0, scannedBytes: 0, scannedTables: [], evidence,
    },
    retries: [{ attempt: 1, status: 'succeeded', durationMs: 100, evidence }],
    errors: [],
  });
  assert.equal(plain.retried, false);
  assert.equal(plain.retryText, '没有重试');
  assert.equal(plain.errorText, '没有错误记录');
});

/* ---------------------------------------------------------------------------
 * 列表行、排序与选中
 * ------------------------------------------------------------------------- */

test('列表行文案区分排队、执行中与已结束', () => {
  const succeeded = describeQueryRow(makeSummary());
  assert.equal(succeeded.status.label, '成功');
  assert.equal(succeeded.sourceApp.label, 'SQL 编辑器');
  assert.equal(succeeded.scannedBytes, '1.00 KiB');
  assert.equal(succeeded.rows, '10 行');

  const queued = describeQueryRow(makeSummary({ status: 'queued', startedAt: null, durationMs: 0, scannedBytes: 0, returnedRows: 0, scannedTables: [] }));
  assert.equal(queued.duration, '排队中 · 尚未开始');
  assert.ok(queued.startedAt.includes('排队'));
  assert.equal(queued.tables, '未采集');

  const running = describeQueryRow(makeSummary({ status: 'running', durationMs: 62000 }));
  assert.ok(running.duration.includes('已用时'));
});

test('列排序比较函数稳定且空值排在最后', () => {
  const rows = [
    makeSummary({ queryId: 'q-b', durationMs: 500, startedAt: '2026-12-03T09:00:02Z', status: 'failed' }),
    makeSummary({ queryId: 'q-a', durationMs: 900, startedAt: '2026-12-03T09:00:01Z', status: 'succeeded' }),
    makeSummary({ queryId: 'q-c', durationMs: 900, startedAt: null, queuedAt: null, status: 'queued' }),
  ];
  const byDurationDesc = sortQueryRows(rows, 'durationMs');
  assert.deepEqual(byDurationDesc.map((row) => row.queryId), ['q-a', 'q-c', 'q-b']);
  const byDurationAsc = sortQueryRows(rows, 'durationMs', 'asc');
  assert.deepEqual(byDurationAsc.map((row) => row.queryId), ['q-b', 'q-a', 'q-c']);

  const byStartDesc = sortQueryRows(rows, 'startedAt', 'desc');
  assert.deepEqual(byStartDesc.map((row) => row.queryId), ['q-b', 'q-a', 'q-c']);
  const byStartAsc = sortQueryRows(rows, 'startedAt', 'asc');
  assert.deepEqual(byStartAsc.map((row) => row.queryId), ['q-a', 'q-b', 'q-c']);

  const byStatus = sortQueryRows(rows, 'status', 'asc');
  assert.deepEqual(byStatus.map((row) => row.queryId), ['q-c', 'q-a', 'q-b']);

  assert.equal(defaultQuerySortDirection('durationMs'), 'desc');
  assert.equal(defaultQuerySortDirection('queryId'), 'asc');
  assert.ok(compareQueryRows(rows[0], rows[1], 'queryId', 'asc') > 0);

  const originalOrder = rows.map((row) => row.queryId);
  sortQueryRows(rows, 'queryId', 'asc');
  assert.deepEqual(rows.map((row) => row.queryId), originalOrder);
});

test('选中查询解析与筛选摘要', () => {
  const rows = [makeSummary({ queryId: 'q-a' }), makeSummary({ queryId: 'q-b' })];
  assert.equal(resolveQuerySelection(rows, 'q-b'), 'q-b');
  assert.equal(resolveQuerySelection(rows, 'q-missing'), 'q-a');
  assert.equal(resolveQuerySelection([], 'q-a'), undefined);

  const filters = {
    ...defaultQueryWorkloadFilters(),
    user: 'zhao.min',
    statuses: ['failed'] as QueryStatus[],
    from: '2026-12-01T00:00:00Z',
    to: '2026-12-03T00:00:00Z',
  };
  const text = describeQueryWorkloadFilters(filters);
  assert.ok(text.includes('用户 zhao.min'));
  assert.ok(text.includes('失败'));
  assert.ok(text.includes('时间'));
  assert.equal(describeQueryWorkloadFilters(defaultQueryWorkloadFilters()), '未设置筛选');
});

test('未知枚举与缺失值按未知处理，不猜测', () => {
  assert.equal(describeQueryStatus('mystery').label, '未知状态');
  assert.equal(describeQueryStatus(null).label, '未知状态');
  assert.equal(describeQueryStatus('timed-out').label, '超时');
  assert.equal(describeQuerySourceApp('mystery').label, '未知来源');
  assert.equal(describeQuerySourceApp('federation').label, '联邦查询');
  assert.equal(describeQuerySourceApp('federation').hint.includes('X-Ray'), true);
});

