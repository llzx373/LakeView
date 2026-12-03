import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement, type ComponentType } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  EvidenceMeta,
  QueryCostEstimate,
  QueryFingerprintStats,
  QueryFilterOptions,
  QueryIO,
  QueryLeaderboard,
  QueryOperatorProfile,
  QueryOperatorTree,
  QueryResources,
  QueryRetry,
  QueryRun,
  QueryRunDetail,
  QueryRunSummary,
  QueryStage,
} from '../../types.ts';

let server: ViteDevServer;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
});

after(async () => {
  await server.close();
});

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置查询演示数据',
  window: '查询工作负载语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function makeRun(overrides: Partial<QueryRun> = {}): QueryRun {
  return {
    queryId: 'q-payment-reconcile',
    sqlText: 'SELECT p.payment_id, o.order_id\nFROM lakeview.dws.payment_wide p\nJOIN lakeview.ods.fact_orders o ON o.order_id = p.order_id',
    fingerprint: 'fp-payment-reconcile',
    status: 'succeeded',
    submittedBy: 'zhao.min',
    role: 'finance_analyst',
    sourceApp: 'sql-editor',
    sourceAppName: 'LakeView SQL 编辑器',
    database: 'finance',
    schema: 'mart',
    warehouse: 'wh-finance-small',
    computeUnit: 'wh-finance-small',
    queuedAt: '2026-12-03T08:59:00Z',
    startedAt: '2026-12-03T09:00:00Z',
    finishedAt: '2026-12-03T09:01:36Z',
    queueMs: 400,
    compileMs: 600,
    executionMs: 95_000,
    durationMs: 96_000,
    returnedRows: 1_284_000,
    retryCount: 1,
    scannedBytes: 159 << 30,
    scannedTables: ['lakeview.dws.payment_wide', 'lakeview.ods.fact_orders'],
    evidence,
    ...overrides,
  };
}

const summaryRow: QueryRunSummary = {
  queryId: 'q-payment-reconcile',
  fingerprint: 'fp-payment-reconcile',
  status: 'succeeded',
  submittedBy: 'zhao.min',
  role: 'finance_analyst',
  sourceApp: 'sql-editor',
  sourceAppName: 'LakeView SQL 编辑器',
  database: 'finance',
  warehouse: 'wh-finance-small',
  queuedAt: '2026-12-03T08:59:00Z',
  startedAt: '2026-12-03T09:00:00Z',
  durationMs: 96_000,
  scannedBytes: 159 << 30,
  returnedRows: 1_284_000,
  retryCount: 1,
  scannedTables: ['lakeview.dws.payment_wide', 'lakeview.ods.fact_orders'],
  failureNote: '',
};

const secondRow: QueryRunSummary = {
  ...summaryRow,
  queryId: 'q-orders-daily-refresh',
  status: 'queued',
  submittedBy: 'wang.lei',
  role: 'bi_developer',
  sourceApp: 'bi',
  sourceAppName: 'Tableau Desktop · 交易分析',
  warehouse: 'wh-bi-small',
  startedAt: null,
  durationMs: 0,
  scannedBytes: 0,
  returnedRows: 0,
  scannedTables: [],
  failureNote: '排队中',
};

const filterOptions: QueryFilterOptions = {
  users: [{ value: 'zhao.min', label: 'zhao.min', count: 12 }],
  roles: [{ value: 'finance_analyst', label: 'finance_analyst', count: 12 }],
  warehouses: [{ value: 'wh-finance-small', label: 'wh-finance-small', count: 10 }],
  databases: [{ value: 'finance', label: 'finance', count: 8 }],
  statuses: [
    { value: 'succeeded', label: '成功', count: 30 },
    { value: 'failed', label: '失败', count: 5 },
  ],
  timeRange: { earliest: '2026-11-26T00:00:00Z', latest: '2026-12-03T09:00:00Z', note: '时间筛选按查询开始时间过滤' },
  totalQueries: 51,
  note: '演示数据',
  evidence,
};

function makeLeaderboard(): QueryLeaderboard {
  return {
    window: '24h',
    windowLabel: '最近 24 小时',
    minimumSample: 3,
    slow: {
      kind: 'slow',
      title: '慢查询',
      window: '24h',
      windowLabel: '最近 24 小时',
      sampleSize: 9,
      minimumSample: 3,
      sortBasis: '窗口内已结束查询按总耗时降序',
      insufficientSample: false,
      items: [{
        rank: 1,
        queryId: 'q-payment-reconcile',
        status: 'succeeded',
        submittedBy: 'zhao.min',
        role: 'finance_analyst',
        warehouse: 'wh-finance-small',
        database: 'finance',
        sourceApp: 'sql-editor',
        startedAt: '2026-12-03T09:00:00Z',
        durationMs: 96_000,
        scannedBytes: 159 << 30,
        returnedRows: 1_284_000,
      }],
      note: '演示数据',
      evidence,
    },
    failed: {
      kind: 'failed',
      title: '失败查询',
      window: '24h',
      windowLabel: '最近 24 小时',
      sampleSize: 1,
      minimumSample: 3,
      sortBasis: '窗口内失败与超时查询按总耗时降序',
      insufficientSample: true,
      reason: '最近 24 小时 内仅有 1 条可比较样本，少于 3 条阈值：只陈列样本、不提供确定性排名。',
      items: [{
        rank: 0,
        queryId: 'q-user-events-dedup',
        status: 'failed',
        submittedBy: 'chen.yu',
        role: 'data_engineer',
        warehouse: 'wh-etl-medium',
        database: 'lakeview',
        sourceApp: 'sql-editor',
        startedAt: '2026-12-03T08:00:00Z',
        durationMs: 78_000,
        scannedBytes: 216 << 30,
        returnedRows: 0,
        failureNote: '算子 Window 峰值内存 96 GiB，超过 Warehouse 上限',
      }],
      note: '演示数据',
      evidence,
    },
    highScan: {
      kind: 'high-scan',
      title: '高扫描查询',
      window: '24h',
      windowLabel: '最近 24 小时',
      sampleSize: 6,
      minimumSample: 3,
      sortBasis: '窗口内成功查询按扫描字节降序',
      insufficientSample: false,
      items: [],
      note: '演示数据',
      evidence,
    },
    note: '排行榜样本来自内置演示查询历史；通用查询历史不是联邦 X-Ray。',
    evidence,
  };
}

const io: QueryIO = {
  scannedTables: [
    { tableName: 'lakeview.dws.payment_wide', assetId: 'payment', scannedPartitions: 28, totalPartitions: 48, scannedFiles: 640, totalFiles: 5200, scannedBytes: 128 << 30 },
    { tableName: 'lakeview.ods.fact_orders', assetId: 'orders', scannedPartitions: 16, totalPartitions: 24, scannedFiles: 380, totalFiles: 2400, scannedBytes: 31 << 30 },
  ],
  scannedPartitions: 44,
  totalPartitions: 72,
  scannedFiles: 1020,
  totalFiles: 7600,
  scannedBytes: 159 << 30,
  returnedBytes: 1_984_000_000,
  partitionPruningRate: 0.3889,
  filePruningRate: 0.8658,
  cacheHitRate: 0.09,
  materializedViewHitRate: 0.35,
  materializedViews: ['mv_payment_settled_daily'],
  note: '分区裁剪率 38.9% · 物化视图命中 mv_payment_settled_daily',
  evidence,
};

const resources: QueryResources = {
  shuffleBytes: 226_000_000_000,
  spillBytes: 0,
  networkBytes: 118_000_000_000,
  peakMemoryMiB: 36_864,
  cpuTimeMs: 612_000,
  concurrency: 12,
  note: '资源用量来自内置演示编排；成本归集属于步骤 14。',
  evidence,
};

const stages: QueryStage[] = [
  { stageId: 'stg-01', name: 'TableScan（payment_wide）', type: 'scan', durationMs: 28_800, rows: 2_568_000, bytes: 128 << 30, slowest: false },
  { stageId: 'stg-02', name: 'TableScan（fact_orders）', type: 'scan', durationMs: 17_100, rows: 2_568_000, bytes: 31 << 30, slowest: false },
  { stageId: 'stg-03', name: 'Shuffle Exchange', type: 'shuffle', durationMs: 25_650, rows: 2_568_000, bytes: 96 << 30, slowest: false, note: '第二次 Attempt 成功：Shuffle 服务就绪后 Join 阶段耗时 23.8 秒' },
  { stageId: 'stg-04', name: 'HashJoin + Aggregate', type: 'join', durationMs: 23_750, rows: 1_284_000, bytes: 24 << 30, slowest: false },
];

const operatorRoots: QueryOperatorProfile[] = [
  {
    nodeId: 'op-01', name: 'Output', type: 'limit', durationMs: 2_850, rows: 1_284_000, outputBytes: 1_984_000_000, slowest: false,
    children: [{
      nodeId: 'op-02', name: 'HashJoin', type: 'join', durationMs: 19_950, rows: 1_284_000, outputBytes: 12 << 30, slowest: false,
      children: [
        { nodeId: 'op-03', name: 'TableScan（payment_wide）', type: 'scan', durationMs: 41_800, rows: 2_568_000, outputBytes: 128 << 30, slowest: true, children: [] },
        {
          nodeId: 'op-04', name: 'HashAggregate', type: 'aggregate', durationMs: 11_400, rows: 2_568_000, outputBytes: 5 << 30, slowest: false,
          children: [{ nodeId: 'op-05', name: 'TableScan（fact_orders）', type: 'scan', durationMs: 19_000, rows: 2_568_000, outputBytes: 31 << 30, slowest: false, children: [] }],
        },
      ],
    }],
  },
];

const operatorTree: QueryOperatorTree = {
  roots: operatorRoots,
  slowestNodeId: 'op-03',
  slowestNodeName: 'TableScan（payment_wide）',
  slowestNodeDurationMs: 41_800,
  slowestNodeDepth: 3,
  totalSelfDurationMs: 95_000,
  maxDepth: 4,
  nodeCount: 5,
  degraded: false,
  note: '算子耗时按自耗时（不含子节点）记录；最耗时节点取自耗时最大的算子。',
  evidence,
};

const cost: QueryCostEstimate = {
  available: true,
  currency: 'CNY',
  estimatedCost: 0.12,
  basis: 'runtime',
  basisLabel: '按运行时长 × Warehouse 单价',
  unitPrice: 4.6,
  unit: 'CNY/小时',
  quantity: 0.0267,
  quantityUnit: '小时运行',
  isEstimate: true,
  billingStatus: 'estimate-not-bill',
  billingNote: '估算 · 非账单 · 可能有延迟',
  dataDelayHours: 72,
  delayNote: '成本数据最长可能有 72 小时延迟；该估算不随 2 秒实时遥测更新，不能当作实时账单。',
  costDomainNote: '成本域、预算与单位经济性属于步骤 14。',
  note: '估算金额 = 按运行时长 × Warehouse 单价 × 0.0267 小时运行 = 0.12 CNY。',
  evidence,
};

const fingerprint: QueryFingerprintStats = {
  fingerprint: 'fp-payment-reconcile',
  normalizedSql: 'select p.payment_id, o.order_id ...',
  executionCount: 4,
  completedCount: 4,
  averageDurationMs: 80_250,
  maxDurationMs: 120_000,
  latestDurationMs: 96_000,
  latestQueryId: 'q-payment-reconcile',
  latestStartedAt: '2026-12-03T09:00:00Z',
  trendWindow: '同指纹最近 4 次执行 · 按开始时间升序 · 采样间隔 = 每次执行',
  sampleIntervalSeconds: 19_200,
  trend: [
    { queryId: 'q-payment-reconcile-1129', status: 'succeeded', startedAt: '2026-11-29T00:00:00Z', durationMs: 74_000, scannedBytes: 118 << 30 },
    { queryId: 'q-payment-reconcile-1201', status: 'failed', startedAt: '2026-12-02T00:00:00Z', durationMs: 31_000, scannedBytes: 138 << 30 },
    { queryId: 'q-payment-reconcile-1202', status: 'timed-out', startedAt: '2026-12-02T12:00:00Z', durationMs: 120_000, scannedBytes: 380 << 30 },
    { queryId: 'q-payment-reconcile', status: 'succeeded', startedAt: '2026-12-03T09:00:00Z', durationMs: 96_000, scannedBytes: 159 << 30 },
  ],
  comparison: {
    available: true,
    changeRate: 1.0571,
    currentWindowLabel: '最近 2 次已完成执行',
    previousWindowLabel: '前序 2 次已完成执行',
    currentSampleCount: 2,
    previousSampleCount: 2,
    currentAverageMs: 108_000,
    previousAverageMs: 52_500,
    note: '最近 2 次已完成执行 对比 前序 2 次已完成执行：平均耗时 52500.0 ms → 108000.0 ms。',
  },
  degraded: true,
  degradeNote: '同指纹最近窗口比前序等长窗口慢 105.7%，超过 30% 阈值：需要检查扫描量、裁剪率或 Warehouse 规格变化。',
  note: '变化率按“最近 k 次执行”与“前序 k 次执行”等长窗口对比；不包含未结束的执行。',
  evidence,
};

const retries: QueryRetry[] = [
  {
    attempt: 1, status: 'failed', startedAt: '2026-12-03T09:00:01Z', finishedAt: '2026-12-03T09:00:32Z', durationMs: 31_666,
    reason: 'Warehouse 启动时 Shuffle 服务未就绪（TRANSIENT_SHUFFLE_UNAVAILABLE），同一 SQL 重试后成功',
    errorCode: 'TRANSIENT_SHUFFLE_UNAVAILABLE', errorMessage: 'Shuffle 服务在查询开始 8 秒内未就绪，Attempt 被终止', evidence,
  },
  {
    attempt: 2, status: 'succeeded', startedAt: '2026-12-03T09:00:32Z', finishedAt: '2026-12-03T09:01:35Z', durationMs: 63_334, evidence,
  },
];

const detail: QueryRunDetail = {
  query: makeRun(),
  io,
  resources,
  stages,
  operatorTree,
  cost,
  fingerprint,
  errors: [],
  retries,
  relatedAssets: [
    { assetId: 'payment', name: 'payment_wide', namespace: 'lakeview.dws', role: 'scan', scannedBytes: 128 << 30, scannedPartitions: 28 },
    { assetId: 'orders', name: 'fact_orders', namespace: 'lakeview.ods', role: 'scan', scannedBytes: 31 << 30, scannedPartitions: 16 },
  ],
  lineageLinks: [{
    producerId: 'q-payment-reconcile',
    producerKind: 'query',
    fromNodeId: 'orders',
    toNodeId: 'dash-orders-daily',
    fromName: 'fact_orders',
    toName: '订单日报看板',
    evidence,
  }],
  note: '演示查询明细：通用 SQL 查询历史（不是联邦 X-Ray）。成本为单查询粒度的估算，不是账单。',
  evidence,
};

const queuedDetail: QueryRunDetail = {
  ...detail,
  query: makeRun({
    queryId: 'q-orders-daily-refresh',
    status: 'queued',
    queueMs: 40_000,
    compileMs: 0,
    executionMs: 0,
    durationMs: 0,
    startedAt: null,
    finishedAt: null,
    retryCount: 0,
    scannedBytes: 0,
    scannedTables: [],
    submittedBy: 'wang.lei',
    role: 'bi_developer',
    warehouse: 'wh-bi-small',
    database: 'lakeview',
    schema: 'ods',
    sourceApp: 'bi',
    sourceAppName: 'Tableau Desktop · 交易分析',
  }),
  io: { ...io, scannedTables: [], scannedPartitions: 0, totalPartitions: 0, scannedFiles: 0, totalFiles: 0, scannedBytes: 0, returnedBytes: 0, partitionPruningRate: 0, filePruningRate: 0, cacheHitRate: 0, materializedViewHitRate: 0, materializedViews: [], note: '查询尚未结束', evidence },
  resources: { ...resources, shuffleBytes: 0, networkBytes: 0, peakMemoryMiB: 0, cpuTimeMs: 0, concurrency: 0 },
  stages: [],
  operatorTree: {
    roots: [], slowestNodeId: '', slowestNodeName: '', slowestNodeDurationMs: 0, slowestNodeDepth: 0,
    totalSelfDurationMs: 0, maxDepth: 0, nodeCount: 0, degraded: true,
    note: '没有算子级 Profile：查询尚未进入执行阶段或未采集。', evidence,
  },
  cost: {
    ...cost, available: false, estimatedCost: 0, quantity: 0,
    billingNote: '估算 · 非账单 · 查询尚未结束，未生成成本估算',
    note: '查询尚未结束：成本估算需在结束后按实际运行时长或扫描字节计算。',
  },
  fingerprint: {
    ...fingerprint, executionCount: 7, completedCount: 6, latestQueryId: 'q-orders-daily-refresh', latestDurationMs: 0,
    trend: [...fingerprint.trend, { queryId: 'q-orders-daily-refresh', status: 'queued', startedAt: '2026-12-03T09:30:00Z', durationMs: 0, scannedBytes: 0 }],
  },
  errors: [],
  retries: [],
  relatedAssets: [],
  lineageLinks: [],
};

function renderView(overrides: Record<string, unknown> = {}) {
  return server.ssrLoadModule('/src/components/queries/QueryWorkload.tsx').then((module) => {
    const { QueryWorkloadView } = module as { QueryWorkloadView: ComponentType<Record<string, unknown>> };
    return renderToStaticMarkup(createElement(QueryWorkloadView, {
      filters: {
        user: '', role: '', warehouse: '', database: '', statuses: [], from: '', to: '',
        sort: 'recent', limit: 20, window: '24h',
      },
      issues: [],
      rows: [summaryRow, secondRow],
      listState: 'collected',
      listReason: '',
      listEvidence: evidence,
      filterOptions,
      filterOptionsState: 'collected',
      filterOptionsReason: '',
      filterOptionsEvidence: evidence,
      leaderboard: makeLeaderboard(),
      leaderboardState: 'collected',
      leaderboardReason: '',
      detail,
      detailState: 'collected',
      detailReason: '',
      selectedQueryId: 'q-payment-reconcile',
      sortColumn: 'startedAt',
      sortDirection: 'desc',
      totalQueries: 51,
      onChangeFilters: () => {},
      onResetFilters: () => {},
      onSort: () => {},
      onSelectQuery: () => {},
      onRefresh: () => {},
      ...overrides,
    }));
  });
}

test('查询工作负载视图展示筛选、排行榜样本口径、列表与完整查询详情', async () => {
  const html = await renderView();

  assert.match(html, /aria-label="查询工作负载摘要"/);
  assert.match(html, /共 51 条查询/);
  assert.match(html, /不是联邦 X-Ray/);
  assert.match(html, /成本为估算且可能有延迟，不是账单/);
  assert.match(html, /aria-label="查询筛选"/);
  assert.match(html, /aria-label="筛选用户"/);
  assert.match(html, /过滤器选项证据/);
  assert.match(html, /aria-label="筛选角色"/);
  assert.match(html, /aria-label="筛选 Warehouse"/);
  assert.match(html, /aria-label="筛选数据库"/);
  assert.match(html, /aria-label="起始时间"/);
  assert.match(html, /aria-label="结束时间"/);
  assert.match(html, /aria-label="状态筛选"/);
  assert.match(html, /全部状态/);
  assert.match(html, /成功（30）/);

  assert.match(html, /aria-label="慢查询排行榜"/);
  assert.match(html, /最近 24 小时/);
  assert.match(html, /样本 9 条 · 阈值 3 条/);
  assert.match(html, /窗口内已结束查询按总耗时降序/);
  assert.match(html, /q-payment-reconcile/);
  assert.match(html, /aria-label="失败查询排行榜"/);
  assert.match(html, /样本不足/);
  assert.match(html, /只陈列样本、不提供确定性排名/);
  assert.match(html, /aria-label="未排名"/);

  assert.match(html, /aria-label="查询列表"/);
  assert.match(html, /<caption>查询列表：Query ID、状态、提交人 \/ 角色、来源应用、Warehouse、开始时间、总耗时、扫描字节与返回行数<\/caption>/);
  assert.match(html, /aria-sort="descending"/);
  assert.match(html, /query-fingerprint/);
  assert.match(html, /排队中 · 尚未开始/);

  assert.match(html, /aria-label="查询详情"/);
  assert.match(html, /aria-label="耗时分解"/);
  assert.match(html, /<caption>耗时分解数据表：阶段、耗时与占比<\/caption>/);
  assert.match(html, /role="img" aria-label="耗时分解：排队 400 毫秒，编译 600 毫秒，执行 1 分 35 秒，合计 1 分 36 秒"/);

  assert.match(html, /aria-label="扫描与命中"/);
  assert.match(html, /<caption>扫描表清单：表名、分区、文件、扫描字节与目录资产 ID<\/caption>/);
  assert.match(html, /lakeview\.dws\.payment_wide/);
  assert.match(html, /mv_payment_settled_daily/);
  assert.match(html, /aria-label="资源用量"/);
  assert.match(html, /36,864 MiB/);

  assert.match(html, /aria-label="查询阶段"/);
  assert.match(html, /<caption>查询阶段表：阶段 ID、名称、类型、耗时、行数、字节与最耗时阶段标记<\/caption>/);
  assert.match(html, /stg-03/);

  assert.match(html, /aria-label="算子级 Query Profile"/);
  assert.match(html, /<caption>算子级 Query Profile 等价数据表：层级、算子、类型、自耗时、行数、输出字节与最耗时标记<\/caption>/);
  assert.match(html, /最耗时节点/);
  assert.match(html, /TableScan（payment_wide）/);

  assert.match(html, /aria-label="同指纹历史性能变化"/);
  assert.match(html, /<svg role="img" aria-labelledby="[^"]+-title [^"]+-desc"/);
  assert.match(html, /<title id="[^"]+-title">同指纹扫描字节趋势图<\/title>/);
  assert.match(html, /同指纹最近 4 次执行/);
  assert.match(html, /采样间隔约/);
  assert.match(html, /<caption>\s*同指纹执行趋势数据表/);
  assert.match(html, /变慢 105\.7%/);
  assert.match(html, /前序 2 次已完成执行/);
  assert.match(html, /超过 30% 阈值/);

  assert.match(html, /aria-label="查询成本估算"/);
  assert.match(html, /估算 · 非账单 · 可能有延迟/);
  assert.match(html, /¥0\.12/);
  assert.match(html, /最长 72 小时/);
  assert.match(html, /步骤 14/);

  assert.match(html, /aria-label="错误与重试"/);
  assert.match(html, /<caption>Attempt 记录：序号、状态、耗时、重试原因与错误码<\/caption>/);
  assert.match(html, /TRANSIENT_SHUFFLE_UNAVAILABLE/);
  assert.match(html, /1 次重试 · 2 个 Attempt/);

  assert.match(html, /aria-label="跨页证据链"/);
  assert.match(html, /<code>payment<\/code>/);
  assert.match(html, /<code>orders<\/code>/);
  assert.match(html, /fact_orders/);
  assert.match(html, /订单日报看板/);
  assert.match(html, /证据来源：DEMO · 演示数据/);
});

test('排队查询的未采集区块给出原因而不是空表', async () => {
  const html = await renderView({
    rows: [secondRow],
    detail: queuedDetail,
    detailState: 'collected',
    selectedQueryId: 'q-orders-daily-refresh',
  });
  assert.match(html, /排队中/);
  assert.match(html, /排队中 · 尚未开始/);
  assert.match(html, /该查询尚未进入执行阶段或未采集阶段明细/);
  assert.match(html, /没有算子级 Profile：查询尚未进入执行阶段或未采集。/);
  assert.match(html, /查询尚未结束，未生成成本估算/);
  assert.match(html, /查询尚未进入执行阶段，没有 Attempt 记录/);
  assert.doesNotMatch(html, /<caption>查询阶段表/);
  assert.doesNotMatch(html, /<caption>算子级 Query Profile/);
  assert.doesNotMatch(html, /<caption>Attempt 记录/);
});

test('空集合、过滤器未采集与非法 URL 参数都给可读状态', async () => {
  const html = await renderView({
    rows: [],
    listState: 'empty',
    listReason: '已采集，但当前筛选范围内没有任何记录',
    detail: null,
    detailState: 'empty',
    detailReason: '当前筛选范围内没有查询：请调整筛选条件或重置筛选后再查看详情。',
    filterOptions: null,
    filterOptionsState: 'not-connected',
    filterOptionsReason: '接口尚未接入或尚未部署',
    issues: ['sort 必须是 recent、duration-desc、scanned-desc 之一，收到 “fastest” 已回退为 recent'],
  });
  assert.match(html, /aria-label="查询筛选"/);
  assert.match(html, /data-state-panel/);
  assert.match(html, /接口尚未接入或尚未部署/);
  assert.match(html, /role="alert"/);
  assert.match(html, /sort 必须是 recent/);
  assert.match(html, /已采集，但当前筛选范围内没有任何记录/);
  assert.match(html, /当前筛选范围内没有查询/);
  assert.doesNotMatch(html, /<caption>查询列表/);
  assert.doesNotMatch(html, /<caption>耗时分解数据表/);
});
