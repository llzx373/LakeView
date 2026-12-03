import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { EvidenceMeta, PipelineRunDetail, Snapshot, TaskDAG } from '../../types.ts';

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
  source: '内置运行演示数据',
  window: '运行历史语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

const tasks = [
  { taskId: 'task-extract', name: '抽取订单', status: 'succeeded' as const, level: 0, durationMs: 12_000, dependsOn: [], critical: true },
  { taskId: 'task-compact', name: '压缩小文件', status: 'succeeded' as const, level: 1, durationMs: 9_000, dependsOn: ['task-extract'], critical: true },
  { taskId: 'task-publish', name: '发布快照', status: 'running' as const, level: 1, durationMs: 5_000, dependsOn: ['task-extract'], critical: false },
  { taskId: 'task-catalog', name: '更新 Catalog', status: 'queued' as const, level: 2, durationMs: 0, dependsOn: ['task-compact', 'task-publish'], critical: true },
];

const dag: TaskDAG = {
  state: 'complete',
  nodes: tasks,
  edges: [
    { from: 'task-extract', to: 'task-compact' },
    { from: 'task-extract', to: 'task-publish' },
    { from: 'task-compact', to: 'task-catalog' },
    { from: 'task-publish', to: 'task-catalog' },
  ],
  levels: [['task-extract'], ['task-compact', 'task-publish'], ['task-catalog']],
  criticalPath: ['task-extract', 'task-compact', 'task-catalog'],
  criticalPathDurationMs: 21_000,
  parallelBranches: [['task-compact', 'task-publish']],
  maxLevel: 2,
  missingDependencies: [],
  cycleNodes: [],
  degraded: false,
};

const taskRuns = tasks.map((task) => ({
  ...task,
  startedAt: '2026-12-03T09:00:00Z',
  finishedAt: task.status === 'running' ? null : '2026-12-03T09:00:12Z',
  input: 'staging.orders',
  output: 'lakeview.ods.fact_orders',
  inputRows: 1_000,
  outputRows: 990,
  attempt: 1,
  failureLog: [] as string[],
  evidence,
}));

const detail: PipelineRunDetail = {
  run: {
    runId: 'run-orders-20261203-1730',
    pipelineId: 'pl-orders',
    pipelineName: '交易订单实时入湖',
    outputAssetId: 'orders',
    trigger: 'schedule',
    status: 'failed',
    scheduleState: 'scheduled',
    queuedAt: '2026-12-03T08:59:52Z',
    startedAt: '2026-12-03T09:00:00Z',
    finishedAt: '2026-12-03T09:01:00Z',
    durationMs: 60_000,
    inputRows: 4_281_600,
    outputRows: 4_279_045,
    inputBytes: 8_642_000_000,
    outputBytes: 7_915_000_000,
    inputSnapshot: 'postgres_trade.public.orders@wal-8842136',
    outputSnapshot: 'lakeview.ods.fact_orders@841902761',
    partitions: ['dt=20261203/hour=17'],
    attemptCount: 2,
    lastSuccessAt: '2026-12-03T08:00:00Z',
    consecutiveFailures: 2,
    nextRunAt: '2026-12-03T09:10:00Z',
    failureSummary: 'Attempt 1 Checkpoint 超时；Attempt 2 重试成功',
    resources: {
      parallelism: 8,
      slotSeconds: 416,
      cpuCoreSeconds: 118.4,
      peakMemoryMiB: 18_432,
      shuffleBytes: 2_684_000_000,
      note: '资源用量来自内置演示编排；成本归集属于步骤 14。',
      evidence,
    },
    attempts: [
      {
        attemptId: 'run-orders-20261203-1730-a1',
        index: 1,
        status: 'failed',
        retryReason: '',
        startedAt: '2026-12-03T09:00:00Z',
        finishedAt: '2026-12-03T09:00:30Z',
        durationMs: 30_000,
        errorCode: 'CHECKPOINT_TIMEOUT',
        errorMessage: 'Checkpoint 47 在 30 秒超时阈值内未完成',
        logExcerpt: ['09:00:30 ERROR checkpoint 47 超时'],
        evidence,
      },
      {
        attemptId: 'run-orders-20261203-1730-a2',
        index: 2,
        status: 'succeeded',
        retryReason: 'Attempt 1 的 Checkpoint 超时导致状态未确认，按 exactly-once 保护重试',
        startedAt: '2026-12-03T09:00:31Z',
        finishedAt: '2026-12-03T09:01:00Z',
        durationMs: 29_000,
        logExcerpt: [],
        evidence,
      },
    ],
    taskRuns,
    backfill: {
      backfillId: 'bf-orders-20261201',
      pipelineId: 'pl-orders',
      runId: 'run-orders-20261203-1730',
      windowStart: '2026-12-01T17:00:00Z',
      windowEnd: '2026-12-01T19:00:00Z',
      inputParameters: { source: '内置演示编排' },
      progress: { coveredPartitionCount: 2, totalPartitionCount: 2, coveredRows: 3_420_600, estimatedTotalRows: 3_420_600, percent: 100 },
      coveredPartitions: ['dt=20261201/hour=17', 'dt=20261201/hour=18'],
      pendingPartitions: [],
      guard: {
        idempotencyKey: 'bf-orders-20261201-epoch',
        writeMode: 'overwrite',
        writeModeLabel: '覆盖写入',
        dedupeColumns: ['order_id'],
        duplicateWritesBlocked: true,
        description: '以幂等键 + 分区覆盖写入，不会追加重复行。',
      },
      estimatedAffectedRows: 3_420_600,
      status: 'completed',
      note: '回填已全部覆盖。',
      evidence,
    },
    evidence,
  },
  dag,
  failureLogs: [
    {
      scope: 'attempt',
      attemptId: 'run-orders-20261203-1730-a1',
      level: 'ERROR',
      message: 'CHECKPOINT_TIMEOUT Checkpoint 47 在 30 秒超时阈值内未完成',
      lines: ['09:00:30 ERROR checkpoint 47 超时'],
      evidence,
    },
  ],
  relatedAssets: [
    { assetId: 'orders', name: 'fact_orders', namespace: 'lakeview.ods', role: 'output', snapshotId: 'lakeview.ods.fact_orders@841902761' },
  ],
  downstreamImpact: {
    outputAssetId: 'orders',
    downstreamAssetCount: 3,
    maskedDownstreamCount: 1,
    downstreamAssets: ['orders_daily 经营分析看板'],
    evaluated: true,
    note: '基于内置演示血缘图评估',
    evidence,
  },
  note: '演示运行历史 · 重跑与回填只登记待审批申请，未执行任何动作。',
  evidence,
};

test('任务 DAG 同时提供图形语义与等价表格', async () => {
  const { RunDag } = await server.ssrLoadModule('/src/components/runs/RunDag.tsx');
  const html = renderToStaticMarkup(createElement(RunDag, { dag, runId: detail.run.runId, tasks: taskRuns }));
  assert.match(html, /<section class="run-block run-dag" aria-label="任务 DAG">/);
  assert.match(html, /<svg[^>]*role="img"[^>]*aria-labelledby="[^"]+-title [^"]+-desc"/);
  assert.match(html, /<title id="[^"]+-title">任务依赖图<\/title>/);
  assert.match(html, /<desc id="[^"]+-desc">运行 run-orders-20261203-1730 的任务依赖图：4 个任务，3 层，1 个并行分支。关键路径：抽取订单 → 压缩小文件 → 更新 Catalog（21 秒）。<\/desc>/);
  assert.match(html, /关键路径：抽取订单 → 压缩小文件 → 更新 Catalog/);
  assert.match(html, /<table class="run-dag-table">/);
  assert.match(html, /<caption>任务 DAG 等价表格/);
  for (const taskId of ['task-extract', 'task-compact', 'task-publish', 'task-catalog']) {
    assert.match(html, new RegExp(`data-task-id="${taskId}"`), `图形节点应包含 ${taskId}`);
    assert.match(html, new RegExp(`<code>${taskId}</code>`), `表格应包含 ${taskId}`);
  }
  assert.match(html, /data-edge="task-extract[^"]*task-compact"/);
  assert.match(html, /class="run-dag-edge critical"/);
  assert.match(html, /class="run-dag-node running"/);
  assert.match(html, /关键/);
  assert.match(html, /staging\.orders/);
  assert.match(html, /第 3 层/);
});

test('空 DAG 与依赖环 DAG 显式降级但仍提供表格', async () => {
  const { RunDag } = await server.ssrLoadModule('/src/components/runs/RunDag.tsx');
  const empty = renderToStaticMarkup(createElement(RunDag, { dag: null }));
  assert.match(empty, /DAG 未采集/);
  assert.match(empty, /data-state-panel/);
  assert.doesNotMatch(empty, /<svg/);
  assert.doesNotMatch(empty, /<table/);

  const emptyDag = { ...dag, state: 'empty' as const, nodes: [], edges: [], levels: [], criticalPath: [], parallelBranches: [] };
  const emptyHtml = renderToStaticMarkup(createElement(RunDag, { dag: emptyDag }));
  assert.match(emptyHtml, /没有任务实例/);
  assert.match(emptyHtml, /空集合/);
  assert.doesNotMatch(emptyHtml, /<svg/);

  const cyclic = {
    ...dag,
    state: 'cycle-detected' as const,
    degraded: true,
    cycleNodes: ['task-compact', 'task-catalog'],
    criticalPath: [],
    criticalPathDurationMs: 0,
    reason: '任务依赖存在环（task-compact、task-catalog）：关键路径无法计算',
    nodes: dag.nodes.map((node) => ({ ...node, level: -1, critical: false })),
    levels: [],
  };
  const cyclicHtml = renderToStaticMarkup(createElement(RunDag, { dag: cyclic }));
  assert.match(cyclicHtml, /依赖成环 · 已降级/);
  assert.match(cyclicHtml, /关键路径不可用：任务依赖成环/);
  assert.match(cyclicHtml, /role="note"/);
  assert.match(cyclicHtml, /<svg/);
  assert.match(cyclicHtml, /<table class="run-dag-table">/);
  assert.match(cyclicHtml, /层级未知（依赖环）/);
});

test('缺依赖的 DAG 并列展示缺失依赖', async () => {
  const { RunDag } = await server.ssrLoadModule('/src/components/runs/RunDag.tsx');
  const missing = {
    ...dag,
    degraded: true,
    missingDependencies: [{ taskId: 'task-compact', missingDependency: 'task-missing' }],
    reason: '存在未声明的上游依赖（task-missing→task-compact），这些边已跳过',
  };
  const html = renderToStaticMarkup(createElement(RunDag, { dag: missing }));
  assert.match(html, /完整 · 存在缺依赖/);
  assert.match(html, /缺失依赖/);
  assert.match(html, /task-missing/);
  assert.match(html, /这些边已跳过/);
});

test('运行详情展示重试原因、失败日志、快照与回填防护', async () => {
  const { RunDetail } = await server.ssrLoadModule('/src/components/runs/RunDetail.tsx');
  const html = renderToStaticMarkup(createElement(RunDetail, {
    detail,
    state: 'collected',
    reason: '',
    evidence,
    onRetry: () => {},
    onRequest: () => {},
  }));
  assert.match(html, /aria-label="run-orders-20261203-1730 运行详情"/);
  assert.match(html, /Attempt 时间线/);
  assert.match(html, /重试原因：<\/strong>Attempt 1 的 Checkpoint 超时导致状态未确认/);
  assert.match(html, /CHECKPOINT_TIMEOUT/);
  assert.match(html, /失败日志/);
  assert.match(html, /postgres_trade\.public\.orders@wal-8842136/);
  assert.match(html, /lakeview\.ods\.fact_orders@841902761/);
  assert.match(html, /dt=20261203\/hour=17/);
  assert.match(html, /回填 · <code>bf-orders-20261201<\/code>/);
  assert.match(html, /覆盖写入 · 幂等键 bf-orders-20261201-epoch · 重复写入已阻止/);
  assert.match(html, /role="progressbar"/);
  assert.match(html, /aria-valuenow="100"/);
  assert.match(html, /重跑此运行/);
  assert.match(html, /提交回填申请/);
  assert.match(html, /3 个/);
  assert.match(html, /权限受限下游/);
  assert.match(html, /7\.37 GiB/);
  assert.match(html, /aria-label="任务 DAG"/);
  assert.match(html, /演示运行历史 · 重跑与回填只登记待审批申请/);
});

test('运行详情在未采集时显示空状态而不是演示详情', async () => {
  const { RunDetail } = await server.ssrLoadModule('/src/components/runs/RunDetail.tsx');
  const html = renderToStaticMarkup(createElement(RunDetail, {
    detail: null,
    state: 'not-connected',
    reason: '当前运行历史演示数据中不存在该运行',
    onRetry: () => {},
    onRequest: () => {},
  }));
  assert.match(html, /运行详情/);
  assert.match(html, /未接入/);
  assert.match(html, /当前运行历史演示数据中不存在该运行/);
  assert.doesNotMatch(html, /Attempt 时间线/);
  assert.doesNotMatch(html, /重跑此运行/);
});

test('重跑与回填确认对话框使用原生 dialog 语义并声明未执行', async () => {
  const { RunRequestDialog } = await server.ssrLoadModule('/src/components/runs/RunRequestDialog.tsx');
  const rerun = renderToStaticMarkup(createElement(RunRequestDialog, {
    pipelineId: 'pl-orders',
    pipelineName: '交易订单实时入湖',
    kind: 'rerun',
    run: detail,
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(rerun, /<dialog[^>]*class="modal-layer run-request-layer"[^>]*aria-modal="true"[^>]*aria-label="重跑申请 · 交易订单实时入湖"/);
  assert.match(rerun, /aria-labelledby="run-request-title"/);
  assert.match(rerun, /当前未连接调度器/);
  assert.match(rerun, /不会执行任何重跑或回填/);
  assert.match(rerun, /影响范围/);
  assert.match(rerun, /输出 Snapshot/);
  assert.match(rerun, /下游资产数/);
  assert.match(rerun, /3 个下游资产/);
  assert.match(rerun, /提交待审批申请/);
  assert.match(rerun, /只登记 · 不执行/);
  assert.match(rerun, /aria-label="关闭运行申请对话框"/);
  assert.doesNotMatch(rerun, /type="datetime-local"/);

  const backfill = renderToStaticMarkup(createElement(RunRequestDialog, {
    pipelineId: 'pl-orders',
    pipelineName: '交易订单实时入湖',
    kind: 'backfill',
    run: detail,
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(backfill, /aria-label="回填窗口开始时间"/);
  assert.match(backfill, /aria-label="回填窗口结束时间"/);
  assert.match(backfill, /aria-label="回填分区过滤条件"/);
  assert.match(backfill, /预计 \d+ 个分区/);
  assert.match(backfill, /提交后由控制面按窗口生成最终清单/);
});

test('重跑对话框在没有选中运行时禁用提交', async () => {
  const { RunRequestDialog } = await server.ssrLoadModule('/src/components/runs/RunRequestDialog.tsx');
  const html = renderToStaticMarkup(createElement(RunRequestDialog, {
    pipelineId: 'pl-orders',
    pipelineName: '交易订单实时入湖',
    kind: 'rerun',
    run: null,
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(html, /<button type="button" class="primary-action"[^>]*disabled=""/);
  assert.match(html, /受影响分区未采集|受影响分区/);
});

test('数据链路页默认进入拓扑视图并保留五个既有视图入口', async () => {
  const { PipelinesPage } = await server.ssrLoadModule('/src/components/Pages.tsx');
  const pipeline = {
    id: 'pl-orders',
    name: '交易订单实时入湖',
    source: 'PostgreSQL',
    target: 'Iceberg / orders',
    status: 'running',
    throughput: 42860,
    latency: 184,
    parallelism: 8,
    checkpoint: '12 秒前',
    updatedAt: '2026-12-03T09:00:00Z',
  };
  const snapshot = {
    sampleId: 1,
    timestamp: '2026-12-03T09:00:00Z',
    mode: 'simulation',
    runtime: 'SIMULATION',
    generator: { enabled: false, scenario: 'normal', intensity: 1, faults: [] },
    metrics: [],
    throughputSeries: [],
    throughputBaseline: [],
    latencySeries: [],
    storageSeries: [],
    jobsSeries: [],
    services: [],
    pipelines: [pipeline],
    assets: [],
    events: [],
    observability: { stages: [], slos: [], errorBudget: 100 },
    capacity: {},
    federation: { connections: [], plans: [] },
  } as unknown as Snapshot;
  const html = renderToStaticMarkup(createElement(PipelinesPage, {
    snapshot,
    selectedPipelineId: 'pl-orders',
    onSelectPipeline: () => {},
    onShowEvents: () => {},
    onCreate: () => {},
    onStatus: async () => {},
  }));
  assert.match(html, /class="tab-list pipeline-page-tabs" role="tablist" aria-label="数据链路页签"/);
  // 10 个 role=tab = 数据链路 5 个页签（拓扑 / 运行 / 流处理 / 声明式刷新 / 部署版本）
  // + 拓扑视图自身的 5 个展示方式页签（PipelineExplorer 原样保留）。
  assert.equal((html.match(/role="tab"/g) ?? []).length, 10);
  assert.match(html, /<span>拓扑视图<\/span>/);
  assert.match(html, /<span>运行历史<\/span>/);
  assert.match(html, /<span>流处理正确性<\/span>/);
  assert.match(html, /<span>声明式刷新<\/span>/);
  assert.match(html, /<span>部署版本<\/span>/);
  for (const label of ['详细拓扑', '聚合拓扑', '局部血缘', '链路清单', '健康矩阵']) {
    assert.match(html, new RegExp(label), `拓扑视图应保留「${label}」入口`);
  }
  assert.match(html, /id="pipelines-tab-topology"[^>]*aria-selected="true"/);
  assert.match(html, /id="pipelines-tab-runs"[^>]*aria-selected="false"/);
  assert.match(html, /id="pipelines-tab-streaming"[^>]*aria-selected="false"/);
  assert.match(html, /id="pipelines-tab-declarative"[^>]*aria-selected="false"/);
  assert.match(html, /id="pipelines-tab-deployments"[^>]*aria-selected="false"/);
  assert.match(html, /id="pipelines-panel-topology"/);
  assert.match(html, /id="pipelines-panel-runs"[^>]*hidden=""/);
  assert.match(html, /id="pipelines-panel-streaming"[^>]*hidden=""/);
  assert.match(html, /id="pipelines-panel-declarative"[^>]*hidden=""/);
  assert.match(html, /id="pipelines-panel-deployments"[^>]*hidden=""/);
  assert.match(html, /页签选择会写入 URL（\?pipeline=&amp;ptab=）/);
});
