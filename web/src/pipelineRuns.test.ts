import assert from 'node:assert/strict';
import test from 'node:test';
import type { Backfill, EvidenceMeta, PipelineRunDetail, PipelineRunHealth, PipelineRunSummary, RunRequest, TaskDAG, TaskDAGNode } from './types.ts';
import {
  MAX_BACKFILL_WINDOW_MS,
  buildDagLevels,
  buildImpactPreview,
  dagAriaSummary,
  defaultBackfillWindow,
  describeBackfillGuard,
  describeBackfillProgress,
  describeBackfillStatus,
  describeBackfillWindow,
  describeCriticalPath,
  describeFailureStreak,
  describeLastSuccess,
  describeNextRun,
  describeRunRequest,
  describeRunRow,
  describeRunStatus,
  describeRunTrigger,
  describeRunsLast24h,
  describeSuccessRate,
  estimatePartitionCount,
  filterRuns,
  formatRunBytes,
  formatRunDuration,
  formatRunRows,
  formatRunTimeRelative,
  formatRunTimestamp,
  layoutDag,
  resolveRunSelection,
  summarizeDag,
  summarizeRunCollection,
  summarizeRunRequestImpact,
  toRfc3339FromLocalInput,
  validateBackfillWindow,
} from './pipelineRuns.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置运行演示数据',
  window: '运行历史单元测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function makeNode(id: string, level: number, overrides: Partial<TaskDAGNode> = {}): TaskDAGNode {
  return {
    taskId: id,
    name: `任务 ${id}`,
    status: 'succeeded',
    level,
    durationMs: 1000,
    dependsOn: [],
    critical: false,
    ...overrides,
  };
}

function makeDag(overrides: Partial<TaskDAG> = {}): TaskDAG {
  return {
    state: 'complete',
    nodes: [],
    edges: [],
    levels: [],
    criticalPath: [],
    criticalPathDurationMs: 0,
    parallelBranches: [],
    maxLevel: 0,
    missingDependencies: [],
    cycleNodes: [],
    degraded: false,
    ...overrides,
  };
}

function makeHealth(overrides: Partial<PipelineRunHealth> = {}): PipelineRunHealth {
  return {
    pipelineId: 'pl-orders',
    pipelineName: '交易订单实时入湖',
    scheduleState: 'scheduled',
    lastSuccessAt: null,
    consecutiveFailures: 0,
    nextRunAt: null,
    successRate: null,
    successRateSample: 0,
    successRateWindow: '最近 7 天 · 仅统计已判定的成功与失败运行（取消与跳过不计入分母）',
    runsLast24h: 0,
    totalRuns: 0,
    note: '',
    evidence,
    ...overrides,
  };
}

function makeBackfill(overrides: Partial<Backfill> = {}): Backfill {
  return {
    backfillId: 'bf-1',
    pipelineId: 'pl-orders',
    windowStart: '2026-12-01T00:00:00Z',
    windowEnd: '2026-12-02T00:00:00Z',
    inputParameters: { source: '演示' },
    progress: {
      coveredPartitionCount: 12,
      totalPartitionCount: 24,
      coveredRows: 1_200_000,
      estimatedTotalRows: 2_400_000,
      percent: 50,
    },
    coveredPartitions: ['dt=20261201/hour=00'],
    pendingPartitions: ['dt=20261201/hour=12'],
    guard: {
      idempotencyKey: 'bf-1-epoch',
      writeMode: 'overwrite',
      writeModeLabel: '覆盖写入',
      dedupeColumns: ['order_id'],
      duplicateWritesBlocked: true,
      description: '按分区覆盖写入',
    },
    estimatedAffectedRows: 2_400_000,
    status: 'running',
    note: '演示回填',
    evidence,
    ...overrides,
  };
}

function makeSummary(overrides: Partial<PipelineRunSummary> = {}): PipelineRunSummary {
  return {
    runId: 'run-1',
    pipelineId: 'pl-orders',
    pipelineName: '交易订单实时入湖',
    trigger: 'schedule',
    status: 'succeeded',
    queuedAt: null,
    startedAt: '2026-12-03T09:00:00Z',
    finishedAt: '2026-12-03T09:01:00Z',
    durationMs: 60_000,
    inputRows: 100,
    outputRows: 90,
    attemptCount: 1,
    taskCount: 3,
    failureSummary: '',
    hasBackfill: false,
    ...overrides,
  };
}

function makeDetail(overrides: Partial<PipelineRunDetail> = {}): PipelineRunDetail {
  return {
    run: {
      runId: 'run-1',
      pipelineId: 'pl-orders',
      pipelineName: '交易订单实时入湖',
      outputAssetId: 'orders',
      trigger: 'schedule',
      status: 'succeeded',
      scheduleState: 'scheduled',
      queuedAt: null,
      startedAt: '2026-12-03T09:00:00Z',
      finishedAt: '2026-12-03T09:01:00Z',
      durationMs: 60_000,
      inputRows: 100,
      outputRows: 90,
      inputBytes: 1024,
      outputBytes: 512,
      inputSnapshot: 'in@1',
      outputSnapshot: 'orders@841902761',
      partitions: ['dt=20261203/hour=09'],
      attemptCount: 1,
      lastSuccessAt: null,
      consecutiveFailures: 0,
      nextRunAt: null,
      failureSummary: '',
      resources: {
        parallelism: 8,
        slotSeconds: 60,
        cpuCoreSeconds: 4,
        peakMemoryMiB: 512,
        shuffleBytes: 0,
        note: '',
        evidence,
      },
      attempts: [],
      taskRuns: [],
      backfill: null,
      evidence,
    },
    dag: makeDag(),
    failureLogs: [],
    relatedAssets: [],
    downstreamImpact: {
      outputAssetId: 'orders',
      downstreamAssetCount: 3,
      maskedDownstreamCount: 0,
      downstreamAssets: ['看板 A'],
      evaluated: true,
      note: '基于内置演示血缘图评估',
      evidence,
    },
    note: '',
    evidence,
    ...overrides,
  };
}

test('运行状态与触发方式覆盖全部枚举，未知值显式降级', () => {
  assert.equal(describeRunStatus('succeeded').label, '成功');
  assert.equal(describeRunStatus('succeeded').tone, 'positive');
  assert.equal(describeRunStatus('failed').tone, 'danger');
  assert.equal(describeRunStatus('running').tone, 'info');
  assert.equal(describeRunStatus('queued').tone, 'pending');
  assert.equal(describeRunStatus('cancelled').tone, 'neutral');
  assert.equal(describeRunStatus('skipped').tone, 'warning');
  for (const status of ['succeeded', 'running', 'queued', 'failed', 'cancelled', 'skipped'] as const) {
    assert.ok(describeRunStatus(status).hint.length > 0, `${status} 必须有提示语`);
  }
  assert.equal(describeRunStatus('unknown-status').label, '未知状态');
  assert.equal(describeRunStatus('unknown-status').status, null);
  assert.equal(describeRunStatus(null).label, '未知状态');
  assert.equal(describeRunStatus(undefined).label, '未知状态');

  assert.equal(describeRunTrigger('manual').label, '手动触发');
  assert.equal(describeRunTrigger('schedule').short, 'SCHEDULE');
  assert.equal(describeRunTrigger('api').label, 'API 调用');
  assert.equal(describeRunTrigger('event').label, '事件触发');
  assert.equal(describeRunTrigger('cron').label, '未知触发');
  assert.equal(describeRunTrigger(null).short, 'UNKNOWN');
});

test('时长、行数与字节格式化区分缺失值和真实 0', () => {
  assert.equal(formatRunDuration(null), '未记录');
  assert.equal(formatRunDuration(undefined), '未记录');
  assert.equal(formatRunDuration(-1), '未记录');
  assert.equal(formatRunDuration(Number.NaN), '未记录');
  assert.equal(formatRunDuration(0), '0 毫秒');
  assert.equal(formatRunDuration(240), '240 毫秒');
  assert.equal(formatRunDuration(5_000), '5.0 秒');
  assert.equal(formatRunDuration(52_000), '52 秒');
  assert.equal(formatRunDuration(72_000), '1 分 12 秒');
  assert.equal(formatRunDuration(3_900_000), '1 小时 5 分');
  assert.equal(formatRunDuration(90_000_000), '1 天 1 小时');

  assert.equal(formatRunRows(null), '未采集');
  assert.equal(formatRunRows(-10), '未采集');
  assert.equal(formatRunRows(0), '0 行');
  assert.equal(formatRunRows(1_234), '1,234 行');
  assert.equal(formatRunRows(12_340_000), '1234.00 万行');
  assert.equal(formatRunRows(1_842_000_000), '18.42 亿行');

  assert.equal(formatRunBytes(null), '未采集');
  assert.equal(formatRunBytes(-1), '未采集');
  assert.equal(formatRunBytes(0), '0 B');
  assert.equal(formatRunBytes(1024), '1.00 KiB');
  assert.equal(formatRunBytes(1536), '1.50 KiB');
  assert.equal(formatRunBytes(2_684_000_000), '2.50 GiB');
});

test('时间格式化对缺失与非法时间不猜测', () => {
  assert.equal(formatRunTimestamp(null), '未记录');
  assert.equal(formatRunTimestamp('not-a-time'), '时间无法解析');
  const iso = '2026-12-03T09:30:00Z';
  const date = new Date(iso);
  const pad = (value: number) => value.toString().padStart(2, '0');
  const expected = `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
  assert.equal(formatRunTimestamp(iso), expected);

  const now = new Date('2026-12-03T12:00:00Z');
  assert.equal(formatRunTimeRelative('2026-12-03T11:48:00Z', now), '12 分钟前');
  assert.equal(formatRunTimeRelative('2026-12-03T12:10:00Z', now), '还有 10 分钟');
  assert.equal(formatRunTimeRelative('2026-12-03T11:59:58Z', now), '刚刚');
  assert.equal(formatRunTimeRelative(null, now), '未记录');
  assert.equal(formatRunTimeRelative('bad', now), '时间无法解析');

  assert.equal(describeLastSuccess(null), '未采集');
  assert.match(describeLastSuccess('2026-12-03T11:48:00Z', now), /2026-12-03/);
});

test('下次运行对暂停链路与缺失调度时间分别说明', () => {
  const now = new Date('2026-12-03T12:00:00Z');
  assert.equal(describeNextRun('2026-12-03T12:10:00Z', 'paused', now), '已暂停 · 无下次运行');
  assert.equal(describeNextRun(null, 'scheduled', now), '未采集');
  assert.equal(describeNextRun('bad', 'scheduled', now), '时间无法解析');
  assert.match(describeNextRun('2026-12-03T12:10:00Z', 'scheduled', now), /还有 10 分钟/);
  assert.match(describeNextRun('2026-12-03T11:00:00Z', 'scheduled', now), /计划时间已过/);
});

test('连续失败与成功率不伪造数值', () => {
  assert.equal(describeFailureStreak(null).text, '连续失败未采集');
  assert.equal(describeFailureStreak(-1).tone, 'pending');
  assert.equal(describeFailureStreak(0).text, '最近无连续失败');
  assert.equal(describeFailureStreak(0).tone, 'positive');
  assert.equal(describeFailureStreak(2).text, '连续失败 2 次');
  assert.equal(describeFailureStreak(2).tone, 'warning');
  assert.equal(describeFailureStreak(5).tone, 'danger');

  assert.equal(describeSuccessRate(null).text, '成功率未采集');
  assert.equal(describeSuccessRate(null).available, false);
  assert.equal(describeSuccessRate(makeHealth()).text, '成功率未采集');
  assert.equal(describeSuccessRate(makeHealth({ successRate: 0.9, successRateSample: 0 })).available, false);
  assert.equal(describeSuccessRate(makeHealth({ successRate: Number.NaN, successRateSample: 3 })).text, '成功率未采集');
  const perfect = describeSuccessRate(makeHealth({ successRate: 1, successRateSample: 6 }));
  assert.equal(perfect.text, '100.0%');
  assert.equal(perfect.tone, 'positive');
  assert.match(perfect.detail, /样本 6 次/);
  const low = describeSuccessRate(makeHealth({ successRate: 0.3333, successRateSample: 3 }));
  assert.equal(low.text, '33.3%');
  assert.equal(low.tone, 'danger');
  assert.equal(describeSuccessRate(makeHealth({ successRate: 1.4, successRateSample: 2 })).text, '100.0%');
  assert.equal(describeSuccessRate(makeHealth({ successRate: -1, successRateSample: 2 })).text, '0.0%');

  assert.equal(describeRunsLast24h(null), '未采集');
  assert.equal(describeRunsLast24h(makeHealth({ runsLast24h: 3 })), '3 次');
});

test('回填状态、进度、窗口与重复写入防护', () => {
  assert.equal(describeBackfillStatus('completed').label, '已完成');
  assert.equal(describeBackfillStatus('awaiting-approval').tone, 'warning');
  assert.equal(describeBackfillStatus('running').tone, 'info');
  assert.equal(describeBackfillStatus('pending').tone, 'pending');
  assert.equal(describeBackfillStatus('rejected').tone, 'danger');
  assert.equal(describeBackfillStatus('unknown').label, '未知回填状态');
  assert.equal(describeBackfillStatus(null).status, null);

  assert.equal(describeBackfillProgress(null).text, '无回填记录');
  assert.equal(describeBackfillProgress(makeBackfill({ progress: { coveredPartitionCount: 0, totalPartitionCount: 0, coveredRows: 0, estimatedTotalRows: 0, percent: 0 } })).text, '分区总数未采集');
  const half = describeBackfillProgress(makeBackfill());
  assert.equal(half.text, '12 / 24 分区（50.0%）');
  assert.equal(half.percent, 50);
  const fallback = describeBackfillProgress(makeBackfill({ progress: { coveredPartitionCount: 1, totalPartitionCount: 4, coveredRows: 0, estimatedTotalRows: 0, percent: Number.NaN } }));
  assert.equal(fallback.percent, 25);

  assert.equal(describeBackfillWindow(null), '未记录');
  assert.equal(describeBackfillWindow(makeBackfill({ windowStart: null, windowEnd: null })), '窗口未记录');
  assert.match(describeBackfillWindow(makeBackfill()), /→/);

  assert.equal(describeBackfillGuard(null), '未记录重复写入防护');
  const guard = describeBackfillGuard(makeBackfill());
  assert.match(guard, /覆盖写入/);
  assert.match(guard, /幂等键 bf-1-epoch/);
  assert.match(guard, /重复写入已阻止/);
  assert.match(guard, /去重列 order_id/);
  const append = describeBackfillGuard(makeBackfill({ guard: { ...makeBackfill().guard, writeModeLabel: '', writeMode: 'append', duplicateWritesBlocked: false } }));
  assert.match(append, /追加写入/);
  assert.match(append, /重复写入未防护/);
});

test('列表筛选、选中回落与集合空状态区分', () => {
  const runs = [makeSummary({ runId: 'a', status: 'failed' }), makeSummary({ runId: 'b', status: 'succeeded' })];
  assert.deepEqual(filterRuns(runs, 'all').map((run) => run.runId), ['a', 'b']);
  assert.deepEqual(filterRuns(runs, 'failed').map((run) => run.runId), ['a']);
  assert.deepEqual(filterRuns([], 'failed'), []);

  assert.equal(resolveRunSelection(runs, 'b'), 'b');
  assert.equal(resolveRunSelection(runs, 'missing'), 'a');
  assert.equal(resolveRunSelection(runs, null), 'a');
  assert.equal(resolveRunSelection([], 'a'), undefined);

  const collected = summarizeRunCollection('collected', 3);
  assert.equal(collected.showList, true);
  assert.equal(collected.label, '已采集');
  assert.equal(summarizeRunCollection('collected', 0).showList, false);
  assert.equal(summarizeRunCollection('collected', 0).label, '空集合');
  assert.match(summarizeRunCollection('collected', 0).hint, /没有运行记录/);
  assert.equal(summarizeRunCollection('not-collected', 0).label, '未采集');
  assert.equal(summarizeRunCollection('not-connected', 0).label, '未接入');
  assert.equal(summarizeRunCollection('permission-denied', 0).label, '权限受限');
  assert.equal(summarizeRunCollection('collection-failed', 0).label, '采集失败');
  assert.equal(summarizeRunCollection(null, 0).label, '未采集');
  assert.equal(summarizeRunCollection('empty', 0).showList, false);
});

test('DAG 分层对空任务与层级未知的节点保持稳定', () => {
  assert.deepEqual(buildDagLevels(null), []);
  assert.deepEqual(buildDagLevels([]), []);
  const levels = buildDagLevels([
    makeNode('b', 1),
    makeNode('a', 0),
    makeNode('c', 0),
    makeNode('loop', -1),
  ]);
  assert.deepEqual(levels.map((level) => level.level), [0, 1, -1]);
  assert.deepEqual(levels[0].tasks.map((task) => task.taskId), ['a', 'c']);
  assert.deepEqual(levels[2].tasks.map((task) => task.taskId), ['loop']);
});

test('关键路径与 DAG 摘要在空、缺依赖与成环时降级', () => {
  assert.equal(describeCriticalPath(null).available, false);
  assert.equal(describeCriticalPath(null).text, '关键路径未采集');
  const empty = makeDag({ state: 'empty', reason: '该运行没有任务实例' });
  assert.equal(describeCriticalPath(empty).available, false);
  assert.equal(summarizeDag(empty).canRenderGraph, false);
  assert.equal(summarizeDag(empty).label, '没有任务实例');
  assert.equal(summarizeDag(null).state, 'not-collected');

  const complete = makeDag({
    nodes: [makeNode('a', 0, { critical: true }), makeNode('b', 1, { critical: true })],
    edges: [{ from: 'a', to: 'b' }],
    levels: [['a'], ['b']],
    criticalPath: ['a', 'b'],
    criticalPathDurationMs: 2_000,
    maxLevel: 1,
    parallelBranches: [['a', 'b']],
  });
  const critical = describeCriticalPath(complete);
  assert.equal(critical.available, true);
  assert.match(critical.text, /关键路径：任务 a → 任务 b（2\.0 秒）/);
  const summary = summarizeDag(complete);
  assert.equal(summary.state, 'complete');
  assert.equal(summary.tone, 'positive');
  assert.equal(summary.canRenderGraph, true);
  assert.match(summary.note, /2 个任务/);

  const missing = summarizeDag(makeDag({
    ...complete,
    degraded: true,
    missingDependencies: [{ taskId: 'b', missingDependency: 'missing' }],
    reason: '存在未声明的上游依赖（missing→b），这些边已跳过',
  }));
  assert.equal(missing.label, '完整 · 存在缺依赖');
  assert.equal(missing.tone, 'warning');
  assert.match(missing.note, /未声明的上游依赖/);

  const cyclic = makeDag({
    state: 'cycle-detected',
    degraded: true,
    nodes: [makeNode('a', -1), makeNode('b', -1)],
    cycleNodes: ['a', 'b'],
    reason: '任务依赖存在环（a、b）：关键路径无法计算',
  });
  assert.equal(describeCriticalPath(cyclic).available, false);
  assert.match(describeCriticalPath(cyclic).text, /依赖成环/);
  const cyclicSummary = summarizeDag(cyclic);
  assert.equal(cyclicSummary.canRenderGraph, true);
  assert.equal(cyclicSummary.degraded, true);
  assert.equal(cyclicSummary.tone, 'danger');
  assert.match(cyclicSummary.note, /依赖存在环/);
});

test('DAG 图形摘要与布局可读且在成环时仍可降级渲染', () => {
  const complete = makeDag({
    nodes: [makeNode('a', 0, { critical: true }), makeNode('b', 1, { critical: true })],
    edges: [{ from: 'a', to: 'b' }],
    levels: [['a'], ['b']],
    criticalPath: ['a', 'b'],
    criticalPathDurationMs: 2_000,
    maxLevel: 1,
  });
  const aria = dagAriaSummary(complete, 'run-1');
  assert.match(aria, /运行 run-1 的任务依赖图/);
  assert.match(aria, /2 个任务/);
  assert.match(aria, /关键路径/);
  assert.match(dagAriaSummary(null), /DAG 未采集|未采集/);

  const layout = layoutDag(complete);
  assert.equal(layout.nodes.length, 2);
  assert.equal(layout.edges.length, 1);
  assert.equal(layout.degraded, false);
  assert.ok(layout.width > 0 && layout.height > 0);
  assert.notEqual(layout.nodes[0].x, layout.nodes[1].x);
  assert.equal(layout.edges[0].critical, true);
  assert.equal(layout.edges[0].x1, layout.nodes[0].x + layout.nodes[0].width);
  assert.equal(layout.edges[0].y1, layout.nodes[0].y + layout.nodes[0].height / 2);

  assert.deepEqual(layoutDag(null), { width: 0, height: 0, nodes: [], edges: [], degraded: false });
  assert.deepEqual(layoutDag(makeDag({ nodes: [] })).nodes, []);

  const parallel = makeDag({
    nodes: [makeNode('a', 0), makeNode('b', 0), makeNode('c', 1)],
    edges: [{ from: 'a', to: 'c' }, { from: 'b', to: 'c' }],
    levels: [['a', 'b'], ['c']],
    parallelBranches: [['a', 'b']],
  });
  const parallelLayout = layoutDag(parallel);
  assert.equal(parallelLayout.nodes[0].x, parallelLayout.nodes[1].x);
  assert.notEqual(parallelLayout.nodes[0].y, parallelLayout.nodes[1].y);
  assert.equal(parallelLayout.nodes[2].y, parallelLayout.nodes[0].y);
  assert.notEqual(parallelLayout.nodes[2].x, parallelLayout.nodes[0].x);

  const cyclic = makeDag({ state: 'cycle-detected', degraded: true, nodes: [makeNode('a', -1), makeNode('b', -1)] });
  const cyclicLayout = layoutDag(cyclic);
  assert.equal(cyclicLayout.degraded, true);
  assert.equal(cyclicLayout.nodes[0].column, 0);
  assert.equal(cyclicLayout.nodes[1].column, 0);
  assert.notEqual(cyclicLayout.nodes[0].y, cyclicLayout.nodes[1].y);

  const deterministic = layoutDag(complete);
  assert.deepEqual(deterministic, layout);
});

test('回填窗口输入助手与校验覆盖缺失、非法与超长窗口', () => {
  const window = defaultBackfillWindow(new Date('2026-12-03T12:00:00Z'));
  assert.match(window.start, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/);
  assert.match(window.end, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/);
  assert.ok(new Date(window.start).getTime() < new Date(window.end).getTime());

  assert.equal(toRfc3339FromLocalInput(null), null);
  assert.equal(toRfc3339FromLocalInput(''), null);
  assert.equal(toRfc3339FromLocalInput('not-a-time'), null);
  const iso = toRfc3339FromLocalInput('2026-12-01T10:30');
  assert.ok(iso && iso.endsWith('Z'));

  const now = new Date('2026-12-03T12:00:00Z');
  assert.match(validateBackfillWindow('', '', now) ?? '', /请填写/);
  assert.match(validateBackfillWindow('bad', 'worse', now) ?? '', /无法解析/);
  assert.match(validateBackfillWindow('2026-12-02T10:00', '2026-12-01T10:00', now) ?? '', /晚于开始时间/);
  assert.match(validateBackfillWindow('2026-11-01T10:00', '2026-12-03T10:00', now) ?? '', /不能超过 31 天/);
  assert.match(validateBackfillWindow('2026-12-05T10:00', '2026-12-05T12:00', now) ?? '', /不能晚于当前时间/);
  assert.equal(validateBackfillWindow('2026-12-02T10:00', '2026-12-03T10:00', now), null);
  assert.ok(MAX_BACKFILL_WINDOW_MS === 31 * 24 * 60 * 60 * 1000);
  assert.equal(estimatePartitionCount(null, null), null);
  assert.equal(estimatePartitionCount('2026-12-03T10:00', '2026-12-03T08:00'), null);
  const hourly = estimatePartitionCount('2026-12-02T10:00', '2026-12-03T10:00');
  assert.ok(hourly !== null && hourly >= 23 && hourly <= 24);
  const daily = estimatePartitionCount('2026-11-20T00:00', '2026-12-01T00:00');
  assert.ok(daily !== null && daily >= 10 && daily <= 11);
});

test('申请影响范围摘要区分已评估与未评估', () => {
  const missing = summarizeRunRequestImpact(null);
  assert.equal(missing.evaluated, false);
  assert.equal(missing.partitionText, '受影响分区未采集');
  assert.equal(missing.downstreamText, '下游影响未评估');

  const partial = summarizeRunRequestImpact({
    affectedPartitions: ['a', 'b', 'c', 'd', 'e'],
    affectedPartitionCount: 5,
    outputSnapshot: 'orders@1',
    outputSnapshotNote: '执行后生成新快照',
    downstreamAssetCount: 0,
    downstreamAssets: [],
    maskedDownstreamCount: 0,
    estimatedAffectedRows: 1_234,
    estimateNote: '按最近一次运行估算',
    impactEvaluated: false,
    impactNote: '输出资产不在演示血缘图内',
    evidence,
  });
  assert.match(partial.partitionText, /5 个分区：a、b、c 等/);
  assert.equal(partial.downstreamText, '下游影响未评估');
  assert.match(partial.downstreamHint, /不在演示血缘图内/);
  assert.equal(partial.estimateText, '1,234 行 · 按最近一次运行估算');

  const evaluated = summarizeRunRequestImpact({
    affectedPartitions: ['a'],
    affectedPartitionCount: 1,
    outputSnapshot: 'orders@1',
    outputSnapshotNote: '',
    downstreamAssetCount: 4,
    downstreamAssets: ['x'],
    maskedDownstreamCount: 2,
    estimatedAffectedRows: 0,
    estimateNote: '',
    impactEvaluated: true,
    impactNote: '基于演示血缘图',
    evidence,
  });
  assert.equal(evaluated.evaluated, true);
  assert.equal(evaluated.downstreamText, '4 个下游资产');
  assert.match(evaluated.downstreamHint, /2 个权限受限下游/);
  assert.equal(evaluated.estimateText, '0 行 · 估算口径未声明');

  const preview = buildImpactPreview(makeDetail());
  assert.match(preview.partitionText, /1 个分区/);
  assert.equal(preview.outputSnapshotText, 'orders@841902761');
  assert.equal(buildImpactPreview(null).evaluated, false);
});

test('申请结果文案始终声明未执行', () => {
  const empty = describeRunRequest(null);
  assert.equal(empty.title, '尚未提交申请');
  const pending: RunRequest = {
    requestId: 'req-1',
    pipelineId: 'pl-orders',
    kind: 'rerun',
    targetRunId: 'run-1',
    requestedAt: '2026-12-03T12:00:00Z',
    requiresApproval: true,
    executed: false,
    state: 'pending',
    impact: {
      affectedPartitions: [],
      affectedPartitionCount: 0,
      outputSnapshot: '',
      outputSnapshotNote: '',
      downstreamAssetCount: 0,
      downstreamAssets: [],
      maskedDownstreamCount: 0,
      estimatedAffectedRows: 0,
      estimateNote: '',
      impactEvaluated: false,
      impactNote: '',
      evidence,
    },
    note: '当前未连接调度器：本次仅登记待审批申请（state=pending、executed=false），未执行任何重跑或回填动作。',
    evidence,
  };
  const view = describeRunRequest(pending);
  assert.equal(view.title, '申请已登记 · 待审批');
  assert.equal(view.executed, false);
  assert.equal(view.tone, 'warning');
  assert.match(view.stateText, /executed=false/);
  assert.match(view.detail, /未执行/);

  const executed = describeRunRequest({ ...pending, executed: true });
  assert.equal(executed.executed, true);
  assert.equal(executed.tone, 'danger');
  assert.match(executed.title, /已执行/);
});

test('运行列表行文案处理运行中、失败摘要与缺失字段', () => {
  const running = describeRunRow(makeSummary({ status: 'running', durationMs: 30_000, outputRows: 0, attemptCount: 0 }));
  assert.equal(running.duration, '30 秒（已用时）');
  assert.equal(running.rows, '0 行');
  assert.equal(running.attempts, '未记录');
  assert.equal(running.failure, '—');

  const failed = describeRunRow(makeSummary({ status: 'failed', failureSummary: '' }));
  assert.equal(failed.failure, '失败摘要未采集');
  assert.equal(failed.status.tone, 'danger');

  const missing = describeRunRow(makeSummary({ startedAt: null, durationMs: Number.NaN }));
  assert.equal(missing.startedAt, '未记录');
  assert.equal(missing.duration, '未记录');
  assert.equal(missing.rows, '90 行');
  assert.equal(missing.attempts, '1 次');
});
