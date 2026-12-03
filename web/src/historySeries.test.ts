import assert from 'node:assert/strict';
import test from 'node:test';
import {
  DEFAULT_HISTORY_URL_STATE,
  HISTORY_BUCKET_MS,
  HISTORY_RETENTION_MS,
  breakdownHistoryPoints,
  buildHistoryApiUrl,
  buildHistoryCorrelationApiUrl,
  comparisonRanges,
  decodeHistoryParams,
  describeCorrelationIds,
  describeHistoryComparison,
  describeHistoryEmptyState,
  describeHistoryOrigin,
  describeHistoryWindow,
  encodeHistoryParams,
  formatDuration,
  formatHistoryRangeLabel,
  formatHistoryTimestamp,
  getHistoryFromSearch,
  granularityAvailability,
  hasCorrelationIds,
  hasHistoryData,
  hasHistoryParams,
  isGranularityEnabled,
  pickGranularity,
  resolveHistoryWindow,
  summarizeHistory,
  withHistoryInUrl,
} from './historySeries.ts';
import type { HistoryComparisonEntry, HistoryPoint, HistorySeries } from './types.ts';

const NOW = new Date('2026-12-03T12:00:00.000Z');

function point(overrides: Partial<HistoryPoint> & { timestamp: string }): HistoryPoint {
  return {
    samples: 30,
    expectedSamples: 30,
    coverage: 1,
    gap: false,
    origin: 'simulation',
    value: 100,
    ...overrides,
  };
}

function gapPoint(timestamp: string, reason = '采集中断：控制面停机'): HistoryPoint {
  return {
    timestamp,
    samples: 0,
    expectedSamples: 30,
    gap: true,
    gapReason: reason,
    origin: 'runtime',
  };
}

function comparisonEntry(overrides: Partial<HistoryComparisonEntry> = {}): HistoryComparisonEntry {
  return {
    kind: 'previous-equal-window',
    label: '前序等长窗口',
    state: 'sufficient',
    current: { from: '2026-12-02T12:00:00Z', to: '2026-12-03T12:00:00Z', points: 24, samples: 720, gaps: 0, mean: 125 },
    baseline: { from: '2026-12-01T12:00:00Z', to: '2026-12-02T12:00:00Z', points: 24, samples: 720, gaps: 0, mean: 100 },
    change: { absolute: 25, percent: 25, direction: 'up' },
    ...overrides,
  };
}

// -----------------------------------------------------------------------------
// 时间窗口
// -----------------------------------------------------------------------------

test('预设窗口按 now 倒推 7、30、90 天', () => {
  for (const [key, days] of [['7d', 7], ['30d', 30], ['90d', 90]] as const) {
    const { window, issues } = resolveHistoryWindow(key, { now: NOW });
    assert.deepEqual(issues, []);
    assert.equal(window.key, key);
    assert.equal(window.days, days);
    assert.equal(Date.parse(window.to), NOW.getTime());
    assert.equal(Date.parse(window.from), NOW.getTime() - days * 86_400_000);
    assert.equal(window.label, `最近 ${days} 天`);
  }
});

test('自定义窗口校验起始与结束时间', () => {
  const valid = resolveHistoryWindow('custom', {
    from: '2026-11-01T00:00:00Z',
    to: '2026-11-15T00:00:00Z',
    now: NOW,
  });
  assert.deepEqual(valid.issues, []);
  assert.equal(valid.window.key, 'custom');
  assert.equal(valid.window.from, '2026-11-01T00:00:00.000Z');
  assert.equal(valid.window.days, null);

  for (const options of [
    { now: NOW },
    { from: 'not-a-date', to: '2026-11-15T00:00:00Z', now: NOW },
    { from: '2026-11-15T00:00:00Z', to: '2026-11-01T00:00:00Z', now: NOW },
    { from: '2026-11-15T00:00:00Z', to: '2026-11-15T00:00:00Z', now: NOW },
  ]) {
    const resolved = resolveHistoryWindow('custom', options);
    assert.equal(resolved.window.key, '7d');
    assert.equal(resolved.issues.length, 1);
    assert.match(resolved.issues[0], /已回退为 7 天/);
  }
});

test('未知窗口 key 回退 7 天并给出原因', () => {
  const resolved = resolveHistoryWindow('quarter' as never, { now: NOW });
  assert.equal(resolved.window.key, '7d');
  assert.match(resolved.issues[0], /未知窗口/);
});

test('窗口描述包含绝对时间与 UTC 标注', () => {
  const { window } = resolveHistoryWindow('7d', { now: NOW });
  assert.match(describeHistoryWindow(window), /最近 7 天/);
  assert.match(describeHistoryWindow(window), /UTC/);
});

// -----------------------------------------------------------------------------
// 粒度可用性
// -----------------------------------------------------------------------------

test('分钟级在超过 24 小时保留期的窗口上被禁用并说明原因', () => {
  const weekly = resolveHistoryWindow('7d', { now: NOW }).window;
  const availability = granularityAvailability(weekly, NOW);
  assert.deepEqual(availability.map((entry) => entry.granularity), ['minute', 'hour', 'day']);
  const minute = availability[0];
  assert.equal(minute.enabled, false);
  assert.match(minute.reason, /24 小时/);
  assert.match(minute.reason, /7 天/);
  assert.equal(availability[1].enabled, true);
  assert.equal(availability[1].reason, '');
  assert.equal(availability[2].enabled, true);
  assert.equal(isGranularityEnabled(weekly, 'minute', NOW), false);
  assert.equal(isGranularityEnabled(weekly, 'hour', NOW), true);
});

test('24 小时内窗口允许分钟级，90 天窗口只允许小时与天级', () => {
  const daily = resolveHistoryWindow('custom', {
    from: '2026-12-02T13:00:00Z',
    to: '2026-12-03T12:00:00Z',
    now: NOW,
  }).window;
  assert.equal(isGranularityEnabled(daily, 'minute', NOW), true);

  const quarterly = resolveHistoryWindow('90d', { now: NOW }).window;
  const availability = granularityAvailability(quarterly, NOW);
  assert.equal(availability[0].enabled, false);
  assert.equal(availability[1].enabled, true);
  assert.equal(availability[2].enabled, true);
});

test('非法窗口下所有粒度都不可用', () => {
  const invalid = { key: 'custom' as const, from: 'bad', to: 'worse', label: '自定义窗口', days: null };
  const availability = granularityAvailability(invalid, NOW);
  assert.equal(availability.every((entry) => entry.enabled === false), true);
  assert.match(availability[0].reason, /窗口时间范围无效/);
});

test('粒度回退到最细的可用粒度', () => {
  const weekly = resolveHistoryWindow('7d', { now: NOW }).window;
  assert.equal(pickGranularity(weekly, 'minute', NOW), 'hour');
  assert.equal(pickGranularity(weekly, 'day', NOW), 'day');
  assert.equal(pickGranularity(weekly, 'hour', NOW), 'hour');
  const tiny = resolveHistoryWindow('custom', {
    from: '2026-12-03T11:00:00Z',
    to: '2026-12-03T12:00:00Z',
    now: NOW,
  }).window;
  assert.equal(pickGranularity(tiny, 'hour', NOW), 'hour');
});

test('保留期常量与后端一致（分钟 24h / 小时 90d / 天 400d）', () => {
  assert.equal(HISTORY_RETENTION_MS.minute, 24 * 3_600_000);
  assert.equal(HISTORY_RETENTION_MS.hour, 90 * 24 * 3_600_000);
  assert.equal(HISTORY_RETENTION_MS.day, 400 * 24 * 3_600_000);
  assert.equal(HISTORY_BUCKET_MS.minute, 60_000);
  assert.equal(HISTORY_BUCKET_MS.hour, 3_600_000);
  assert.equal(HISTORY_BUCKET_MS.day, 86_400_000);
});

// -----------------------------------------------------------------------------
// 缺口合并与断点分段
// -----------------------------------------------------------------------------

test('空数据没有分段也没有缺口', () => {
  for (const input of [[], null, undefined]) {
    const breakdown = breakdownHistoryPoints(input, 'minute');
    assert.deepEqual(breakdown.segments, []);
    assert.deepEqual(breakdown.gaps, []);
    assert.equal(breakdown.points, 0);
    assert.equal(breakdown.gapMarkers, 0);
    assert.equal(breakdown.coverage, null);
  }
});

test('单点只形成一个单点段，不产生缺口', () => {
  const breakdown = breakdownHistoryPoints([point({ timestamp: '2026-12-03T10:00:00Z' })], 'minute');
  assert.equal(breakdown.segments.length, 1);
  assert.equal(breakdown.segments[0].length, 1);
  assert.deepEqual(breakdown.gaps, []);
  assert.equal(breakdown.points, 1);
});

test('全缺口窗口不成段，缺口合并为一段', () => {
  const breakdown = breakdownHistoryPoints(
    [
      gapPoint('2026-12-03T10:00:00Z', '写入失败'),
      gapPoint('2026-12-03T10:01:00Z', '写入失败'),
      gapPoint('2026-12-03T10:02:00Z', '写入失败'),
    ],
    'minute',
  );
  assert.deepEqual(breakdown.segments, []);
  assert.equal(breakdown.points, 0);
  assert.equal(breakdown.gapMarkers, 3);
  assert.equal(breakdown.gaps.length, 1);
  assert.equal(breakdown.gaps[0].from, '2026-12-03T10:00:00.000Z');
  assert.equal(breakdown.gaps[0].to, '2026-12-03T10:03:00.000Z');
  assert.equal(breakdown.gaps[0].missingBuckets, 3);
  assert.equal(breakdown.gaps[0].reason, '写入失败');
});

test('缺口把曲线切成两段，绝不跨缺口连线', () => {
  const breakdown = breakdownHistoryPoints(
    [
      point({ timestamp: '2026-12-03T10:00:00Z', value: 100 }),
      gapPoint('2026-12-03T10:01:00Z', '采集中断'),
      gapPoint('2026-12-03T10:02:00Z', '采集中断'),
      point({ timestamp: '2026-12-03T10:03:00Z', value: 140 }),
    ],
    'minute',
  );
  assert.equal(breakdown.segments.length, 2);
  assert.equal(breakdown.segments[0].length, 1);
  assert.equal(breakdown.segments[1].length, 1);
  assert.equal(breakdown.gaps.length, 1);
  assert.equal(breakdown.gaps[0].missingBuckets, 2);
  assert.equal(breakdown.points, 2);
  assert.equal(breakdown.gapMarkers, 2);
});

test('相邻数据点之间的空档按隐式缺口处理', () => {
  const breakdown = breakdownHistoryPoints(
    [
      point({ timestamp: '2026-12-03T10:00:00Z' }),
      point({ timestamp: '2026-12-03T10:05:00Z' }),
    ],
    'minute',
  );
  assert.equal(breakdown.segments.length, 2);
  assert.equal(breakdown.gaps.length, 1);
  assert.equal(breakdown.gaps[0].missingBuckets, 4);
  assert.match(breakdown.gaps[0].reason, /未采集/);
});

test('乱序输入按时间排序，重复时间戳开启新段', () => {
  const breakdown = breakdownHistoryPoints(
    [
      point({ timestamp: '2026-12-03T10:02:00Z', value: 120 }),
      point({ timestamp: '2026-12-03T10:00:00Z', value: 100 }),
      point({ timestamp: '2026-12-03T10:00:00Z', value: 101 }),
    ],
    'minute',
  );
  // 排序后：10:00、10:00、10:02。重复时间戳开启新段，10:00→10:02 之间是隐式缺口。
  assert.equal(breakdown.segments.length, 3);
  assert.equal(breakdown.points, 3);
  assert.equal(breakdown.gaps.length, 1);
  assert.equal(breakdown.gaps[0].from, '2026-12-03T10:01:00.000Z');
  assert.equal(breakdown.gaps[0].to, '2026-12-03T10:02:00.000Z');
  assert.equal(breakdown.gaps[0].missingBuckets, 1);
});

test('非法时间戳被忽略，覆盖率按样本数计算', () => {
  const breakdown = breakdownHistoryPoints(
    [
      point({ timestamp: 'not-a-time' }),
      point({ timestamp: '2026-12-03T10:00:00Z', samples: 10, expectedSamples: 30 }),
      point({ timestamp: '2026-12-03T10:01:00Z', samples: 20, expectedSamples: 30 }),
    ],
    'minute',
  );
  assert.equal(breakdown.points, 2);
  assert.equal(breakdown.samples, 30);
  assert.equal(breakdown.expectedSamples, 60);
  assert.equal(breakdown.coverage, 0.5);
});

test('统计摘要对缺失字段回退为 0 而不是 NaN', () => {
  assert.deepEqual(summarizeHistory(null), { points: 0, gapMarkers: 0, samples: 0, coverage: null });
  assert.deepEqual(
    summarizeHistory({ points: 3, gapMarkers: 1, samples: 90, expectedSamples: 120, coverage: 0.75, demoPoints: 0, livePoints: 3 }),
    { points: 3, gapMarkers: 1, samples: 90, coverage: 0.75 },
  );
});

// -----------------------------------------------------------------------------
// 比较区间与变化率
// -----------------------------------------------------------------------------

test('比较区间覆盖前序等长窗口、环比与同比', () => {
  const weekly = comparisonRanges('2026-11-26T12:00:00Z', '2026-12-03T12:00:00Z', 'hour');
  assert.deepEqual(weekly.map((range) => range.kind), ['previous-equal-window', 'previous-period', 'same-period-shift']);
  assert.equal(weekly[0].baselineFrom, '2026-11-19T12:00:00.000Z');
  assert.equal(weekly[0].baselineTo, '2026-11-26T12:00:00.000Z');
  assert.equal(weekly[1].baselineFrom, '2026-12-03T10:00:00.000Z');
  assert.equal(weekly[1].baselineTo, '2026-12-03T11:00:00.000Z');
  assert.equal(weekly[2].baselineFrom, '2026-11-19T12:00:00.000Z');
  assert.match(weekly[2].label, /上一周/);

  const minute = comparisonRanges('2026-12-03T11:00:00Z', '2026-12-03T12:00:00Z', 'minute');
  assert.equal(minute[2].baselineFrom, '2026-12-02T11:00:00.000Z');
  assert.match(minute[2].label, /上一日/);
});

test('非法比较区间返回空数组', () => {
  assert.deepEqual(comparisonRanges('bad', '2026-12-03T12:00:00Z', 'hour'), []);
  assert.deepEqual(comparisonRanges('2026-12-03T12:00:00Z', '2026-12-03T11:00:00Z', 'hour'), []);
});

test('变化率文案区分已计算、样本不足、基线为 0 与无样本', () => {
  const sufficient = describeHistoryComparison(comparisonEntry(), 'K evt/s');
  assert.equal(sufficient.label, '+25.00%');
  assert.equal(sufficient.percent, 25);
  assert.equal(sufficient.tone, 'danger');
  assert.match(sufficient.detail, /125\.0 K evt\/s/);

  const insufficient = describeHistoryComparison(
    comparisonEntry({
      state: 'insufficient-samples',
      change: null,
      reason: '样本不足：需要至少 3 个原始样本，当前窗口 1、对比窗口 0',
    }),
  );
  assert.equal(insufficient.label, '样本不足');
  assert.equal(insufficient.percent, null);
  assert.equal(insufficient.tone, 'warning');

  const zero = describeHistoryComparison(comparisonEntry({ state: 'zero-baseline', change: { absolute: 25, direction: 'flat', percent: null } }));
  assert.equal(zero.label, '基线为 0');
  assert.equal(zero.percent, null);

  const missing = describeHistoryComparison(comparisonEntry({ state: 'not-collected', change: null }));
  assert.equal(missing.label, '对比窗口无样本');

  const absent = describeHistoryComparison(null);
  assert.equal(absent.state, 'not-collected');
  assert.equal(absent.label, '未采集');
});

test('下降方向使用正向语气，持平使用中性语气', () => {
  const down = describeHistoryComparison(comparisonEntry({ change: { absolute: -10, percent: -10, direction: 'down' } }));
  assert.equal(down.label, '-10.00%');
  assert.equal(down.tone, 'positive');
  const flat = describeHistoryComparison(comparisonEntry({ change: { absolute: 0, percent: 0, direction: 'flat' } }));
  assert.equal(flat.tone, 'neutral');
});

// -----------------------------------------------------------------------------
// 时间戳格式化
// -----------------------------------------------------------------------------

test('时间戳按粒度格式化，非法时间显式说明', () => {
  assert.equal(formatHistoryTimestamp('2026-12-03T10:05:00Z', 'minute'), '12-03 10:05');
  assert.equal(formatHistoryTimestamp('2026-12-03T10:05:00Z', 'hour'), '12-03 10:00');
  assert.equal(formatHistoryTimestamp('2026-12-03T10:05:00Z', 'day'), '2026-12-03');
  assert.equal(formatHistoryTimestamp(null, 'minute'), '时间无法解析');
  assert.equal(formatHistoryTimestamp('nope', 'minute'), '时间无法解析');
  assert.equal(formatHistoryRangeLabel('2026-12-01T00:00:00Z', '2026-12-03T12:00:00Z', 'hour'), '12-01 00:00 → 12-03 12:00（UTC）');
  assert.equal(formatHistoryRangeLabel('bad', '2026-12-03T12:00:00Z', 'hour'), '时间范围无法解析');
});

test('时长格式化覆盖分钟、小时与天', () => {
  assert.equal(formatDuration(0), '0 分钟');
  assert.equal(formatDuration(15 * 60_000), '15 分钟');
  assert.equal(formatDuration(2 * 3_600_000), '2 小时');
  assert.equal(formatDuration(1.5 * 3_600_000), '1.5 小时');
  assert.equal(formatDuration(7 * 86_400_000), '7 天');
  assert.equal(formatDuration(1.5 * 86_400_000), '1.5 天');
});

// -----------------------------------------------------------------------------
// URL 参数编解码
// -----------------------------------------------------------------------------

test('默认状态不写入 URL', () => {
  assert.equal(encodeHistoryParams(DEFAULT_HISTORY_URL_STATE), '');
  assert.equal(encodeHistoryParams(null), '');
});

test('URL 参数可以往返，且保留其它查询参数', () => {
  const state = {
    metric: 'storage',
    granularity: 'hour' as const,
    window: 'custom' as const,
    from: '2026-11-01T00:00:00Z',
    to: '2026-11-15T00:00:00Z',
    correlation: { runId: 'run-events-20261203-1720', assetId: 'orders' },
  };
  const encoded = encodeHistoryParams(state);
  assert.match(encoded, /hmetric=storage/);
  assert.match(encoded, /hwindow=custom/);
  assert.match(encoded, /hrun=run-events-20261203-1720/);
  const decoded = decodeHistoryParams(encoded);
  assert.deepEqual(decoded.issues, []);
  assert.equal(decoded.state.metric, 'storage');
  assert.equal(decoded.state.window, 'custom');
  assert.equal(decoded.state.from, '2026-11-01T00:00:00.000Z');
  assert.equal(decoded.state.correlation.runId, 'run-events-20261203-1720');
  assert.equal(decoded.state.correlation.assetId, 'orders');

  const url = withHistoryInUrl('http://lakeview.local/?page=observability&qtab=realtime&hgran=hour', state);
  const parsed = new URL(url);
  assert.equal(parsed.searchParams.get('page'), 'observability');
  assert.equal(parsed.searchParams.get('qtab'), 'realtime');
  // hour 是默认粒度，不写入 URL；其余参数（含自定义窗口与关联标识）必须写入。
  assert.equal(parsed.searchParams.get('hgran'), null);
  assert.equal(parsed.searchParams.get('hwindow'), 'custom');
  assert.equal(parsed.searchParams.get('hfrom'), '2026-11-01T00:00:00Z');
  assert.equal(parsed.searchParams.get('hrun'), 'run-events-20261203-1720');
  assert.equal(parsed.searchParams.get('hasset'), 'orders');
  // 已存在的历史参数会被整体替换，不会残留旧值。
  const replaced = new URL(withHistoryInUrl(url, { ...state, granularity: 'day', window: '7d', correlation: {} }));
  assert.equal(replaced.searchParams.get('hgran'), 'day');
  assert.equal(replaced.searchParams.get('hwindow'), null);
  assert.equal(replaced.searchParams.get('hrun'), null);
  assert.equal(replaced.searchParams.get('hfrom'), null);
});

test('非法 URL 参数回退默认值并给出可读原因', () => {
  const decoded = decodeHistoryParams('?hgran=week&hwindow=quarter&hfoo=bar');
  assert.equal(decoded.state.granularity, 'hour');
  assert.equal(decoded.state.window, '7d');
  assert.equal(decoded.issues.length, 3);

  const custom = decodeHistoryParams('?hwindow=custom&hfrom=2026-11-15T00:00:00Z&hto=2026-11-01T00:00:00Z');
  assert.equal(custom.state.window, '7d');
  assert.equal(custom.state.from, undefined);
  assert.match(custom.issues[0], /hfrom \/ hto/);

  const tooLong = decodeHistoryParams(`?hrun=${'a'.repeat(201)}`);
  assert.equal(tooLong.state.correlation.runId, undefined);
  assert.match(tooLong.issues[0], /200/);
});

test('空查询串与 hasHistoryParams 语义', () => {
  assert.deepEqual(getHistoryFromSearch('').issues, []);
  assert.deepEqual(getHistoryFromSearch('').state, DEFAULT_HISTORY_URL_STATE);
  assert.equal(hasHistoryParams('?page=observability'), false);
  assert.equal(hasHistoryParams('?page=observability&hmetric=latency'), true);
  assert.equal(hasHistoryParams('?page=observability&hrun=run-1'), true);
});

// -----------------------------------------------------------------------------
// 接口地址与关联标识
// -----------------------------------------------------------------------------

test('历史接口地址包含指标、粒度与时间范围', () => {
  const url = buildHistoryApiUrl({
    metric: 'latency',
    granularity: 'day',
    from: '2026-09-01T00:00:00Z',
    to: '2026-12-01T00:00:00Z',
  });
  const parsed = new URL(url, 'http://lakeview.local');
  assert.equal(parsed.pathname, '/api/v1/history');
  assert.equal(parsed.searchParams.get('metric'), 'latency');
  assert.equal(parsed.searchParams.get('granularity'), 'day');
  assert.equal(parsed.searchParams.get('from'), '2026-09-01T00:00:00Z');
  assert.equal(parsed.searchParams.get('to'), '2026-12-01T00:00:00Z');
});

test('关联链地址只在提供标识时生成', () => {
  assert.equal(buildHistoryCorrelationApiUrl({}), null);
  assert.equal(buildHistoryCorrelationApiUrl(null), null);
  assert.equal(hasCorrelationIds({ runId: '  ' }), false);
  assert.equal(hasCorrelationIds({ assetId: 'orders' }), true);
  const url = buildHistoryCorrelationApiUrl({ queryId: 'q-orders-daily', pipelineId: 'pl-orders' });
  assert.ok(url);
  const parsed = new URL(url, 'http://lakeview.local');
  assert.equal(parsed.pathname, '/api/v1/history/correlation');
  assert.equal(parsed.searchParams.get('queryId'), 'q-orders-daily');
  assert.equal(parsed.searchParams.get('pipelineId'), 'pl-orders');
  assert.equal(describeCorrelationIds({ runId: 'run-1', assetId: 'orders' }), 'runId=run-1 · assetId=orders');
  assert.equal(describeCorrelationIds({}), '未提供关联标识');
});

// -----------------------------------------------------------------------------
// 空状态与来源
// -----------------------------------------------------------------------------

test('未积累、空窗口与采集失败必须是不同状态', () => {
  const notCollected = describeHistoryEmptyState('not-collected', '该窗口早于已积累历史起点');
  const empty = describeHistoryEmptyState('empty');
  const failed = describeHistoryEmptyState('collection-failed');
  assert.equal(notCollected.title, '尚无历史 · 尚未积累');
  assert.match(notCollected.hint, /早于已积累历史起点/);
  assert.equal(empty.title, '该窗口无数据');
  assert.equal(failed.title, '采集失败');
  assert.notEqual(notCollected.title, empty.title);
  assert.notEqual(empty.title, failed.title);
  assert.match(describeHistoryEmptyState('not-connected').title, /未接入/);
  assert.match(describeHistoryEmptyState('permission-denied').title, /权限受限/);
});

test('演示种子必须被标注为非真实历史', () => {
  const demo = describeHistoryOrigin({
    demoSeed: true,
    timestampSource: 'demo-seed',
    evidence: { origin: 'demo', source: '', window: '', isEstimate: true },
  } as HistorySeries);
  assert.match(demo, /非真实历史/);
  const simulated = describeHistoryOrigin({
    demoSeed: false,
    timestampSource: 'generator-time',
    evidence: { origin: 'simulation', source: '', window: '', isEstimate: true },
  } as HistorySeries);
  assert.match(simulated, /非实测/);
  assert.equal(describeHistoryOrigin(null), '未采集');
  assert.equal(hasHistoryData(null), false);
  assert.equal(hasHistoryData({ stats: { points: 0, gapMarkers: 3 } } as HistorySeries), false);
  assert.equal(hasHistoryData({ stats: { points: 2, gapMarkers: 0 } } as HistorySeries), true);
});
