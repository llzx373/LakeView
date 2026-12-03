import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement, type ComponentType } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { CorrelationChain, EvidenceMeta, HistorySeries } from '../../types.ts';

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
  origin: 'simulation',
  observedAt: '2026-12-03T12:00:00Z',
  source: 'monitor-generator 2 秒采样 → 分钟/小时/天聚合',
  window: '小时级历史 · 窗口 2 点 · 样本 3600',
  unit: 'K evt/s',
  isEstimate: true,
  retention: '90 天',
};

const window = {
  key: '7d' as const,
  from: '2026-11-26T12:00:00.000Z',
  to: '2026-12-03T12:00:00.000Z',
  label: '最近 7 天',
  days: 7,
};

function makeSeries(overrides: Partial<HistorySeries> = {}): HistorySeries {
  return {
    metric: 'throughput',
    metricLabel: '实时摄取吞吐',
    granularity: 'hour',
    unit: 'K evt/s',
    points: [
      { timestamp: '2026-12-03T10:00:00Z', value: 120, samples: 1800, expectedSamples: 1800, coverage: 1, minValue: 110, maxValue: 130, gap: false, origin: 'simulation' },
      { timestamp: '2026-12-03T11:00:00Z', samples: 0, expectedSamples: 1800, gap: true, gapReason: '采集中断：两次样本间隔 1 小时', origin: 'runtime' },
      { timestamp: '2026-12-03T12:00:00Z', value: 140, samples: 1800, expectedSamples: 1800, coverage: 1, minValue: 135, maxValue: 145, gap: false, origin: 'simulation' },
    ],
    gaps: [{ from: '2026-12-03T11:00:00Z', to: '2026-12-03T12:00:00Z', reason: '采集中断：两次样本间隔 1 小时', missingBuckets: 1, origin: 'runtime' }],
    range: { from: window.from, to: window.to, requestedTo: window.to, defaulted: false, clamped: false },
    available: { from: '2026-12-01T00:00:00Z', to: '2026-12-03T12:00:00Z', points: 60, gaps: 1, buckets: 61, origin: 'simulation', demoPoints: 0 },
    retention: { granularity: 'hour', label: '小时级保留 90 天', hours: 2160, note: '小时级数据超过 90 天 后由控制面自动清理，清理是删除而不是插值或补零' },
    sampling: { rawIntervalSeconds: 2, recorderIntervalSeconds: 2, bucketSeconds: 3600, expectedSamplesPerBucket: 1800 },
    downsample: {
      input: '分钟桶',
      output: '小时桶（桶起点对齐 UTC 整点）',
      value: '按样本数加权求均值',
      minMax: '最大值取分钟最大值中的最大者',
      samples: 'samples 为分钟内样本数之和',
      gapPolicy: '分钟桶缺失不生成数值',
      idempotent: '按分钟桶起点整体重算',
      summary: '1m → 1h：样本数加权均值 + 极值传播',
    },
    comparison: {
      granularity: 'hour',
      minimumSamples: 3,
      comparisons: [
        {
          kind: 'previous-equal-window',
          label: '前序等长窗口',
          state: 'sufficient',
          current: { from: '2026-12-01T00:00:00Z', to: '2026-12-03T12:00:00Z', points: 60, samples: 108_000, gaps: 1, mean: 130 },
          baseline: { from: '2026-11-28T12:00:00Z', to: '2026-12-01T00:00:00Z', points: 60, samples: 108_000, gaps: 0, mean: 100 },
          change: { absolute: 30, percent: 30, direction: 'up' },
        },
        {
          kind: 'previous-period',
          label: '环比（上一周期）',
          state: 'insufficient-samples',
          reason: '样本不足：需要至少 3 个原始样本，当前窗口 0、对比窗口 1800',
          current: { from: '2026-12-03T11:00:00Z', to: '2026-12-03T12:00:00Z', points: 0, samples: 0, gaps: 1 },
          baseline: { from: '2026-12-03T10:00:00Z', to: '2026-12-03T11:00:00Z', points: 1, samples: 1800, gaps: 0, mean: 120 },
          change: null,
        },
        {
          kind: 'same-period-shift',
          label: '同比（上一周同时段）',
          state: 'not-collected',
          reason: '对比窗口没有可用样本',
          current: { from: '2026-12-01T00:00:00Z', to: '2026-12-03T12:00:00Z', points: 60, samples: 108_000, gaps: 1, mean: 130 },
          baseline: { from: '2026-11-24T00:00:00Z', to: '2026-11-26T12:00:00Z', points: 0, samples: 0, gaps: 0 },
          change: null,
        },
      ],
      note: '任一窗口样本少于 3 个或覆盖率低于 50% 时只返回 insufficient-samples。',
    },
    timestampSource: 'generator-time',
    timestampSourceLabel: '生成器时间',
    stats: { points: 2, gapMarkers: 1, samples: 3600, expectedSamples: 5400, coverage: 0.667, demoPoints: 0, livePoints: 2, firstPoint: '2026-12-03T10:00:00Z', lastPoint: '2026-12-03T12:00:00Z' },
    demoSeed: false,
    evidence,
    ...overrides,
  };
}

const chain: CorrelationChain = {
  query: { runId: 'run-events-20261203-1720' },
  traceState: 'field-match',
  traceStateLabel: '字段匹配关联 · 非分布式 Trace',
  traceExplanation: '本控制面没有接入分布式追踪，不产生 traceId。',
  distributedTrace: false,
  identifiers: [{ kind: 'runId', value: 'run-events-20261203-1720', resolved: true, matches: 1 }],
  nodes: [
    {
      id: 'run:run-events-20261203-1720',
      kind: 'run',
      at: '2026-12-03T09:20:00Z',
      title: '用户行为流式同步 · 运行 run-events-20261203-1720',
      detail: '触发 schedule · 状态 succeeded',
      matchField: 'runId',
      runId: 'run-events-20261203-1720',
      pipelineId: 'pl-events',
      assetId: 'events',
      evidence,
    },
    {
      id: 'asset:events',
      kind: 'asset-snapshot',
      at: '2026-12-03T11:07:19Z',
      title: 'user_events · 当前快照 903118472',
      detail: 'lakeview.dwd · 快照数 3286',
      matchField: 'assetId',
      assetId: 'events',
      snapshotId: '903118472',
      evidence,
    },
  ],
  links: [{ from: 'run:run-events-20261203-1720', to: 'asset:events', matchField: 'run.outputAssetId', detail: '运行输出资产' }],
  coverage: { runs: 1, queries: 0, lineageEdges: 0, assetSnapshots: 1, pipelines: 1 },
  truncated: false,
  missing: [],
  evidence,
};

type ViewProps = Record<string, unknown>;

function baseProps(overrides: ViewProps = {}): ViewProps {
  return {
    metricOptions: [
      { id: 'throughput', label: '实时摄取吞吐', unit: 'K evt/s', description: '' },
      { id: 'latency', label: '端到端延迟 P95', unit: 'ms', description: '' },
    ],
    metricsState: 'collected',
    metricsReason: '',
    metricsEvidence: evidence,
    metric: 'throughput',
    granularity: 'hour',
    requestedGranularity: 'minute',
    granularityNote: '当前窗口不支持分钟级（分钟级只保留 24 小时，当前窗口约 7 天：请改用更粗的粒度），已改用小时级。',
    window,
    windowKey: '7d',
    availability: [
      { granularity: 'minute', label: '分钟', enabled: false, reason: '分钟级只保留 24 小时，当前窗口约 7 天：请改用更粗的粒度', retentionLabel: '保留 24 小时' },
      { granularity: 'hour', label: '小时', enabled: true, reason: '', retentionLabel: '保留 90 天' },
      { granularity: 'day', label: '天', enabled: true, reason: '', retentionLabel: '保留 400 天' },
    ],
    customFrom: '',
    customTo: '',
    issues: [],
    series: makeSeries(),
    seriesState: 'collected',
    seriesReason: '',
    seriesEvidence: evidence,
    correlation: {},
    correlationChain: null,
    correlationState: 'not-collected',
    correlationReason: '',
    correlationEvidence: undefined,
    onMetricChange: () => {},
    onGranularityChange: () => {},
    onWindowChange: () => {},
    onCustomRangeChange: () => {},
    onApplyCustomRange: () => {},
    onCorrelationChange: () => {},
    onCorrelationSubmit: () => {},
    onCorrelationClear: () => {},
    onRefresh: () => {},
    ...overrides,
  };
}

function renderView(overrides: ViewProps = {}) {
  return server.ssrLoadModule('/src/components/history/HistoryExplorer.tsx').then((module) => {
    const { HistoryExplorerView } = module as { HistoryExplorerView: ComponentType<ViewProps> };
    return renderToStaticMarkup(createElement(HistoryExplorerView, baseProps(overrides)));
  });
}

test('持久历史视图披露窗口、保留期、采样与降采样规则', async () => {
  const html = await renderView();
  assert.match(html, /aria-label="持久历史摘要"/);
  assert.match(html, /最近 7 天/);
  assert.match(html, /时间窗口/);
  assert.match(html, /aria-label="历史粒度"/);
  assert.match(html, /aria-label="保留期、采样与降采样披露"/);
  assert.match(html, /小时级保留 90 天/);
  assert.match(html, /2 秒原始采样/);
  assert.match(html, /1m → 1h：样本数加权均值 \+ 极值传播/);
  assert.match(html, /时间戳来源/);
  assert.match(html, /生成器时间/);
  // 与实时观测分工必须写清楚，避免把 SSE 会话序列当长期历史。
  assert.match(html, /实时 2 秒采样与当前快照仍由「实时观测」页签展示/);
});

test('分钟级粒度在 7 天窗口下被禁用并给出原因', async () => {
  const html = await renderView();
  assert.match(html, /分钟级不可用/);
  assert.match(html, /分钟级只保留 24 小时/);
  assert.match(html, /当前窗口不支持分钟级/);
  assert.match(html, /disabled=""/);
});

test('图表提供等价数据表，缺口行没有数值', async () => {
  const html = await renderView();
  assert.match(html, /aria-label="持久历史曲线"/);
  assert.match(html, /aria-label="历史曲线：实时摄取吞吐 · 小时级/);
  assert.match(html, /缺口区间（不连线、不插值）/);
  assert.match(html, /aria-label="持久历史等价数据表"/);
  assert.match(html, /缺口 · 采集中断：两次样本间隔 1 小时/);
  assert.match(html, /is-gap/);
  // 缺口桶的数值列必须是占位符而不是 0。
  assert.match(html, /<td>—<\/td><td>0 \/ 1800<\/td>/);
});

test('基线比较卡给出对比区间与样本数，样本不足时只说样本不足', async () => {
  const html = await renderView();
  assert.match(html, /aria-label="历史基线比较"/);
  assert.match(html, /\+30\.00%/);
  assert.match(html, /前序等长窗口/);
  assert.match(html, /环比（上一周期）/);
  assert.match(html, /同比（上一周同时段）/);
  assert.match(html, /60 个桶 · 108000 个样本/);
  assert.match(html, /样本不足/);
  assert.match(html, /不计算变化率，避免在数据不足时给出确定结论/);
});

test('关联面板显著标注字段匹配关联而非分布式 Trace', async () => {
  const html = await renderView({
    correlation: { runId: 'run-events-20261203-1720' },
    correlationChain: chain,
    correlationState: 'collected',
    correlationReason: '',
    correlationEvidence: evidence,
  });
  assert.match(html, /字段匹配关联 · 非分布式 Trace/);
  assert.match(html, /没有接入分布式追踪/);
  assert.match(html, /traceState/);
  assert.match(html, /distributedTrace=false/);
  assert.match(html, /aria-label="按时间排序的关联链节点"/);
  assert.match(html, /runId=run-events-20261203-1720/);
  assert.match(html, /run\.outputAssetId/);
  assert.doesNotMatch(html, /traceId=/);
});

test('未积累、空窗口与采集失败显示为不同空状态', async () => {
  const notCollected = await renderView({
    series: makeSeries({ points: [], gaps: [], stats: { points: 0, gapMarkers: 0, samples: 0, expectedSamples: 0, demoPoints: 0, livePoints: 0 } }),
    seriesState: 'not-collected',
    seriesReason: '尚无历史 · 尚未积累：长期历史从控制面首次运行开始积累，启动前的样本不会被回填，也不使用插值或 0 占位',
  });
  assert.match(notCollected, /尚无历史 · 尚未积累/);
  assert.match(notCollected, /不会被回填/);

  const empty = await renderView({
    series: makeSeries({ points: [], stats: { points: 0, gapMarkers: 1, samples: 0, expectedSamples: 0, demoPoints: 0, livePoints: 0 } }),
    seriesState: 'empty',
    seriesReason: '该窗口位于已积累历史范围内，但没有任何采样点',
  });
  assert.match(empty, /该窗口无数据/);
  assert.doesNotMatch(empty, /尚无历史 · 尚未积累/);

  // 没有接口原因时，空状态必须给出内置的默认解释（接口在未积累时仍返回元数据载荷）。
  const notCollectedDefault = await renderView({
    series: makeSeries({ points: [], gaps: [], stats: { points: 0, gapMarkers: 0, samples: 0, expectedSamples: 0, demoPoints: 0, livePoints: 0 } }),
    seriesState: 'not-collected',
    seriesReason: '',
  });
  assert.match(notCollectedDefault, /尚无历史 · 尚未积累/);
  assert.match(notCollectedDefault, /启动前的样本不会被回填/);

  // 历史存储未挂载：not-connected，而不是“加载中”或“没有数据”。
  const notConnected = await renderView({ series: null, seriesState: 'not-connected', seriesReason: '长期历史存储尚未初始化' });
  assert.match(notConnected, /未接入/);
  assert.doesNotMatch(notConnected, /正在加载/);

  const failed = await renderView({ series: null, seriesState: 'collection-failed', seriesReason: '采集服务返回 HTTP 503' });
  assert.match(failed, /采集失败/);
  assert.match(failed, /HTTP 503/);
  assert.notEqual(notCollected, empty);
});

test('演示种子必须显示为非真实历史', async () => {
  const html = await renderView({ series: makeSeries({ demoSeed: true, timestampSource: 'demo-seed', timestampSourceLabel: '演示种子时间' }) });
  assert.match(html, /演示种子 · 非真实历史/);
});

test('参数提示与自定义窗口控件可见', async () => {
  const html = await renderView({
    windowKey: 'custom',
    customFrom: '2026-11-01T00:00',
    customTo: '2026-11-15T00:00',
    issues: ['自定义窗口的起始时间必须早于结束时间'],
  });
  assert.match(html, /type="datetime-local"/);
  assert.match(html, /应用自定义窗口/);
  assert.match(html, /参数提示/);
  assert.match(html, /起始时间必须早于结束时间/);
});

test('指标目录未采集时说明回退清单不代表已采集历史', async () => {
  const html = await renderView({ metricsState: 'collection-failed', metricsReason: '采集服务返回 HTTP 500' });
  assert.match(html, /指标目录采集失败/);
  assert.match(html, /不代表已采集历史/);
});
