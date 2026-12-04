import assert from 'node:assert/strict';
import test from 'node:test';
import type { GovernanceContributor, GovernanceFilterOptions, GovernanceFilters, GovernanceGroup, GovernanceMetric, GovernanceMetricState } from './types.ts';
import {
  DEFAULT_GOVERNANCE_WINDOW,
  GOVERNANCE_FILTERS_API_PATH,
  GOVERNANCE_FILTER_URL_KEYS,
  GOVERNANCE_GROUP_ORDER,
  buildGovernanceApiUrl,
  buildGovernanceDrilldownHref,
  defaultExpandedGroupIds,
  defaultGovernanceFilters,
  describeGovernanceCoverage,
  describeGovernanceFilterApplication,
  describeGovernanceFilterSummary,
  describeGovernanceMetricState,
  describeGovernanceMetricValue,
  formatGovernanceBytes,
  formatGovernanceCurrency,
  formatGovernanceCount,
  formatGovernancePercent,
  formatGovernancePercentValue,
  governanceStateTone,
  governanceUnitLabel,
  governanceWindowLabel,
  isGovernanceWindow,
  pickGovernanceHighlights,
  readGovernanceFilters,
  resolveGovernanceFilters,
  sortGovernanceGroups,
  summarizeAnomalyContributors,
  withGovernanceFiltersInUrl,
} from './governance.ts';

const demoEvidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置演示数据',
  window: '治理测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function metric(overrides: Partial<GovernanceMetric> = {}): GovernanceMetric {
  return {
    id: 'quality.failed-rules',
    label: '失败规则数',
    value: 1,
    unit: 'count',
    state: 'collected',
    evidence: demoEvidence,
    source: '质量域',
    filterApplied: true,
    appliedFilters: [],
    drilldown: { page: 'assets', label: '查看资产', params: [{ key: 'asset', value: 'orders' }, { key: 'atab', value: 'quality' }] },
    contributors: [],
    ...overrides,
  };
}

function options(): GovernanceFilterOptions {
  return {
    environments: [
      { value: 'prod', label: 'prod', count: 12, sources: ['成本归集'] },
      { value: 'staging', label: 'staging', count: 3, sources: ['成本归集'] },
    ],
    domains: [
      { value: '财务数据域', label: '财务数据域', count: 1, sources: ['资产目录'] },
      { value: '交易数据域', label: '交易数据域', count: 1, sources: ['资产目录'] },
    ],
    owners: [
      { value: '陈静', label: '陈静', count: 9, sources: ['成本归集'] },
      { value: '李明（交易数据域负责人）', label: '李明（交易数据域负责人）', count: 1, sources: ['数据产品'] },
    ],
    windows: [
      { value: '24h', label: '最近 24 小时', count: 0, sources: ['治理快照窗口'] },
      { value: '7d', label: '最近 7 天', count: 0, sources: ['治理快照窗口'] },
      { value: '30d', label: '最近 30 天', count: 0, sources: ['治理快照窗口'] },
    ],
    defaultWindow: '24h',
    note: '',
    evidence: demoEvidence,
  };
}

// ---------------------------------------------------------------------------
// 状态与文案
// ---------------------------------------------------------------------------

test('治理指标状态覆盖全部枚举，未知状态按未采集处理', () => {
  const states: GovernanceMetricState[] = ['collected', 'insufficient-samples', 'empty', 'not-collected', 'not-connected', 'permission-denied', 'collection-failed'];
  const labels = states.map((state) => describeGovernanceMetricState(state).label);
  assert.deepEqual(labels, ['已采集', '样本不足', '空集合', '未采集', '未接入', '权限受限', '采集失败']);
  assert.equal(new Set(labels).size, states.length);
  const unknown = describeGovernanceMetricState('mystery');
  assert.equal(unknown.state, 'not-collected');
  assert.equal(unknown.label, '未采集');
  assert.equal(governanceStateTone('mystery'), 'pending');
  assert.equal(governanceStateTone('insufficient-samples'), 'sample');
  assert.equal(governanceStateTone('permission-denied'), 'warning');
  assert.match(describeGovernanceMetricState('insufficient-samples').hint, /样本不足/);
});

test('数值格式化：null 显示状态标签而不是 0，0 是有效测量值', () => {
  const missing = describeGovernanceMetricValue({ value: null, unit: 'count', state: 'not-collected' });
  assert.equal(missing.text, '未采集');
  assert.equal(missing.missing, true);
  assert.notEqual(missing.text, '0');
  const empty = describeGovernanceMetricValue({ value: null, unit: 'ratio', state: 'empty' });
  assert.equal(empty.text, '空集合');
  const denied = describeGovernanceMetricValue({ value: null, unit: 'count', state: 'permission-denied' });
  assert.equal(denied.text, '权限受限');
  const zero = describeGovernanceMetricValue({ value: 0, unit: 'count', state: 'collected' });
  assert.equal(zero.text, '0');
  assert.equal(zero.missing, false);
  const samples = describeGovernanceMetricValue({ value: 42, unit: 'count', state: 'insufficient-samples' });
  assert.equal(samples.text, '42');
  assert.equal(samples.state.label, '样本不足');
});

test('覆盖率、百分比、字节、货币与未知单位格式化', () => {
  assert.equal(formatGovernancePercent(0.4286), '42.9%');
  assert.equal(formatGovernancePercent(1), '100%');
  assert.equal(formatGovernancePercent(Number.NaN), '—');
  assert.equal(formatGovernancePercentValue(118.01), '118%');
  assert.equal(formatGovernancePercentValue(118.66, 1), '118.7%');
  assert.equal(formatGovernanceCount(86963000), '86,963,000');
  assert.equal(formatGovernanceCount(null), '—');
  assert.equal(formatGovernanceBytes(0), '0 B');
  assert.equal(formatGovernanceBytes(1536), '1.5 KiB');
  assert.equal(formatGovernanceBytes(68167503052), '63.49 GiB');
  assert.equal(formatGovernanceCurrency(1234.5), '¥1,234.50');
  assert.equal(formatGovernanceCurrency(-12, 'CNY'), '−¥12.00');
  assert.equal(formatGovernanceCurrency(10, 'USD'), 'USD 10.00');
  assert.equal(governanceUnitLabel('ratio'), '');
  assert.equal(governanceUnitLabel('count'), '条');
  assert.equal(governanceUnitLabel('CNY'), 'CNY');
  assert.equal(governanceUnitLabel('custom'), 'custom');
  assert.deepEqual(describeGovernanceMetricValue({ value: 0.4, unit: 'ratio', state: 'collected' }), {
    text: '40%',
    unit: '',
    missing: false,
    state: describeGovernanceMetricState('collected'),
  });
  assert.equal(describeGovernanceMetricValue({ value: 1234567, unit: 'unknown', state: 'collected' }).unit, 'unknown');
});

test('分组排序固定且不修改输入', () => {
  const groups: GovernanceGroup[] = [
    { id: 'semantic-ai', label: '语义与 AI', metrics: [] },
    { id: 'zzz', label: '未知分组', metrics: [] },
    { id: 'quality', label: '质量', metrics: [] },
    { id: 'products', label: '数据产品与治理', metrics: [] },
    { id: 'aaa', label: '另一个未知', metrics: [] },
  ];
  const sorted = sortGovernanceGroups(groups);
  assert.deepEqual(sorted.map((group) => group.id), ['products', 'quality', 'semantic-ai', 'aaa', 'zzz']);
  assert.deepEqual(groups.map((group) => group.id), ['semantic-ai', 'zzz', 'quality', 'products', 'aaa']);
  assert.deepEqual(sortGovernanceGroups(null), []);
  assert.equal(GOVERNANCE_GROUP_ORDER.length, 9);
});

// ---------------------------------------------------------------------------
// 筛选条件与 URL
// ---------------------------------------------------------------------------

test('窗口枚举与标签', () => {
  assert.equal(isGovernanceWindow('24h'), true);
  assert.equal(isGovernanceWindow('1h'), false);
  assert.equal(isGovernanceWindow(null), false);
  assert.equal(governanceWindowLabel('7d'), '最近 7 天');
  assert.equal(governanceWindowLabel('bad'), '最近 24 小时');
  assert.equal(DEFAULT_GOVERNANCE_WINDOW, '24h');
});

test('URL 读取：合法值保留，非法窗口回退并给出可读提示', () => {
  const decoded = readGovernanceFilters('?page=overview&genv=prod&gdomain=%E8%B4%A2%E5%8A%A1%E6%95%B0%E6%8D%AE%E5%9F%9F&gowner=%E9%99%88%E9%9D%99&gwindow=7d');
  assert.deepEqual(decoded.filters, { environment: 'prod', domain: '财务数据域', owner: '陈静', window: '7d' });
  assert.deepEqual(decoded.issues, []);
  assert.equal(decoded.requested, true);
  assert.deepEqual(readGovernanceFilters('').filters, defaultGovernanceFilters());
  const invalid = readGovernanceFilters('?gwindow=90d');
  assert.equal(invalid.filters.window, '24h');
  assert.equal(invalid.issues.length, 1);
  assert.match(invalid.issues[0], /90d/);
  assert.match(invalid.issues[0], /24/);
  const spaces = readGovernanceFilters('?genv=%20prod%20');
  assert.equal(spaces.filters.environment, 'prod');
});

test('筛选项校验：未知环境 / 数据域 / Owner 回退并保留原因', () => {
  const resolved = resolveGovernanceFilters('?genv=nope&gdomain=%E8%B4%A2%E5%8A%A1%E6%95%B0%E6%8D%AE%E5%9F%9F&gowner=%E7%8E%8B%E4%BC%9F&gwindow=30d', options());
  assert.deepEqual(resolved.filters, { environment: '', domain: '财务数据域', owner: '', window: '30d' });
  assert.equal(resolved.issues.length, 2);
  assert.match(resolved.issues[0], /环境 nope/);
  assert.match(resolved.issues[1], /Owner 王伟/);
  const withoutOptions = resolveGovernanceFilters('?genv=prod', null);
  assert.equal(withoutOptions.filters.environment, 'prod');
  assert.equal(withoutOptions.issues.length, 1);
  assert.match(withoutOptions.issues[0], /未校验/);
  const emptyOptions = resolveGovernanceFilters('?gdomain=x', { ...options(), domains: [] });
  assert.equal(emptyOptions.filters.domain, '');
  assert.match(emptyOptions.issues[0], /没有可用/);
  const valid = resolveGovernanceFilters('?genv=staging&gdomain=%E4%BA%A4%E6%98%93%E6%95%B0%E6%8D%AE%E5%9F%9F&gowner=%E9%99%88%E9%9D%99', options());
  assert.deepEqual(valid.issues, []);
  assert.deepEqual(valid.filters, { environment: 'staging', domain: '交易数据域', owner: '陈静', window: '24h' });
});

test('URL 写回：默认窗口与空值不写入，保留其它参数与锚点', () => {
  const filters: GovernanceFilters = { environment: 'prod', domain: '', owner: '陈静', window: '7d' };
  const url = withGovernanceFiltersInUrl(filters, 'http://localhost:5173/?page=overview&debug=animation#top');
  const parsed = new URL(url, 'http://localhost:5173');
  assert.equal(parsed.searchParams.get('page'), 'overview');
  assert.equal(parsed.searchParams.get('debug'), 'animation');
  assert.equal(parsed.searchParams.get(GOVERNANCE_FILTER_URL_KEYS.environment), 'prod');
  assert.equal(parsed.searchParams.get(GOVERNANCE_FILTER_URL_KEYS.domain), null);
  assert.equal(parsed.searchParams.get(GOVERNANCE_FILTER_URL_KEYS.owner), '陈静');
  assert.equal(parsed.searchParams.get(GOVERNANCE_FILTER_URL_KEYS.window), '7d');
  assert.equal(parsed.hash, '#top');
  const cleared = withGovernanceFiltersInUrl(defaultGovernanceFilters(), `http://localhost:5173${url}`);
  assert.equal(cleared, '/?page=overview&debug=animation#top');
});

test('治理 API URL 使用服务端参数名并编码中文', () => {
  const url = buildGovernanceApiUrl({ environment: 'prod', domain: '财务数据域', owner: '陈静', window: '7d' });
  const parsed = new URL(url, 'http://localhost:5173');
  assert.equal(parsed.pathname, '/api/v1/governance');
  assert.equal(parsed.searchParams.get('environment'), 'prod');
  assert.equal(parsed.searchParams.get('domain'), '财务数据域');
  assert.equal(parsed.searchParams.get('owner'), '陈静');
  assert.equal(parsed.searchParams.get('window'), '7d');
  assert.equal(url.includes('gdomain'), false);
  const defaults = buildGovernanceApiUrl(defaultGovernanceFilters());
  assert.equal(defaults, '/api/v1/governance');
  const unknown = buildGovernanceApiUrl({ environment: 'nope', domain: '', owner: '', window: '24h' }, options());
  assert.equal(unknown, '/api/v1/governance');
  const explicitDefault = buildGovernanceApiUrl({ environment: '', domain: '', owner: '', window: '24h' });
  assert.equal(explicitDefault.includes('window='), false);
  assert.equal(GOVERNANCE_FILTERS_API_PATH, '/api/v1/governance/filters');
});

test('筛选摘要只描述条件', () => {
  assert.equal(describeGovernanceFilterSummary(defaultGovernanceFilters()), '最近 24 小时');
  assert.equal(
    describeGovernanceFilterSummary({ environment: 'prod', domain: '财务数据域', owner: '陈静', window: '30d' }),
    '环境 prod · 数据域 财务数据域 · Owner 陈静 · 最近 30 天',
  );
  assert.equal(describeGovernanceFilterSummary(null), '全部范围 · 最近 24 小时');
});

// ---------------------------------------------------------------------------
// 下钻
// ---------------------------------------------------------------------------

test('下钻 URL 与各页真实参数一致', () => {
  assert.equal(
    buildGovernanceDrilldownHref({ page: 'infrastructure', label: '成本', params: [{ key: 'itab', value: 'costs' }] }),
    '?page=infrastructure&itab=costs',
  );
  assert.equal(
    buildGovernanceDrilldownHref({
      page: 'pipelines',
      label: '失败运行',
      params: [{ key: 'pipeline', value: 'pl-payment' }, { key: 'ptab', value: 'runs' }],
    }),
    '?page=pipelines&pipeline=pl-payment&ptab=runs',
  );
  assert.equal(
    buildGovernanceDrilldownHref({
      page: 'assets',
      label: '质量',
      params: [{ key: 'asset', value: 'orders' }, { key: 'atab', value: 'quality' }],
    }),
    '?page=assets&asset=orders&atab=quality',
  );
  assert.equal(
    buildGovernanceDrilldownHref({ page: 'observability', label: '查询', params: [{ key: 'qtab', value: 'queries' }] }),
    '?page=observability&qtab=queries',
  );
  assert.equal(
    buildGovernanceDrilldownHref({ page: 'assets', label: '未知', params: [{ key: 'asset', value: '  ' }, { key: '', value: 'x' }] }),
    '?page=assets',
  );
  assert.equal(buildGovernanceDrilldownHref({ page: 'admin' as never, label: '非法', params: [] }), '?page=overview');
  assert.equal(buildGovernanceDrilldownHref(null), '?page=overview');
});

// ---------------------------------------------------------------------------
// 贡献者、筛选提示与覆盖率
// ---------------------------------------------------------------------------

test('异常贡献者摘要：空、限额、样本不足文案不同', () => {
  const contributors: GovernanceContributor[] = [
    { label: '流计算 · 用户行为流式同步', dimension: 'pipeline', amount: 1200, share: 52.4, currency: 'CNY' },
    { label: '存储 · user_events', dimension: 'pipeline', amount: 800, share: 31.2, currency: 'CNY' },
    { label: '网络出口', dimension: 'pipeline', amount: 300, share: 9.1, currency: 'CNY' },
    { label: '监控自身', dimension: 'pipeline', amount: 100, share: 3.4, currency: 'CNY' },
  ];
  assert.equal(summarizeAnomalyContributors(contributors), '流计算 · 用户行为流式同步 52.4% · 存储 · user_events 31.2% · 网络出口 9.1% · 等 4 项');
  assert.equal(summarizeAnomalyContributors(contributors, { limit: 2 }), '流计算 · 用户行为流式同步 52.4% · 存储 · user_events 31.2% · 等 4 项');
  assert.equal(summarizeAnomalyContributors([]), '没有已确认的贡献者');
  assert.equal(summarizeAnomalyContributors(null, { insufficient: true }), '样本不足，无法给出贡献者结论');
  assert.equal(summarizeAnomalyContributors([{ label: '标题', dimension: 'pipeline' }]), '标题');
  assert.equal(
    summarizeAnomalyContributors([{ label: '预算', dimension: 'owner', amount: 100, currency: 'CNY' }]),
    '预算 ¥100.00',
  );
});

test('filterApplied=false 给出来源域原因，true 时返回 null', () => {
  assert.equal(describeGovernanceFilterApplication(metric()), null);
  assert.equal(
    describeGovernanceFilterApplication(metric({ filterApplied: false, filterNote: '未应用筛选：环境。资产目录没有环境字段。', appliedFilters: ['domain'] })),
    '未应用筛选：环境。资产目录没有环境字段。',
  );
  assert.equal(
    describeGovernanceFilterApplication(metric({ filterApplied: false, filterNote: '', appliedFilters: ['domain'] })),
    '已应用：domain。部分筛选未生效：该指标的来源域没有提供对应维度，请按未筛选口径阅读。',
  );
  assert.match(describeGovernanceFilterApplication(metric({ filterApplied: false, filterNote: '' })) ?? '', /来源域没有提供对应维度/);
});

test('覆盖率分子分母缺失时明确写未提供', () => {
  assert.equal(describeGovernanceCoverage({ numerator: 4, denominator: 5 }), '4 / 5');
  assert.equal(describeGovernanceCoverage({ numerator: null, denominator: null }), '未提供 / 未提供');
  assert.equal(describeGovernanceCoverage({}), '未提供 / 未提供');
});

test('首屏摘要只挑固定六项指标，缺失项跳过且不显示 0', () => {
  const full = [
    metric({ id: 'quality.rule-coverage', label: '质量规则覆盖率', value: 0.8, unit: 'ratio' }),
    metric({ id: 'quality.failed-rules', label: '失败规则数', value: 2, unit: 'count' }),
    metric({ id: 'incidents.unacked', label: '未 Ack 事故', value: 1, unit: 'count' }),
    metric({ id: 'usage.risk-assets', label: '风险资产', value: 3, unit: 'count' }),
    metric({ id: 'costs.anomalies', label: '成本异常', value: null, state: 'insufficient-samples', reason: '样本不足' }),
    metric({ id: 'ai.sensitive-exposure', label: 'AI 敏感暴露', value: null, state: 'not-collected', reason: '策略未采集' }),
    metric({ id: 'lineage.coverage', label: '血缘覆盖', value: 1, unit: 'ratio' }),
  ];
  const items = pickGovernanceHighlights([{ id: 'quality', label: '质量', description: '', note: '', metrics: full }]);
  assert.equal(items.length, 6);
  assert.deepEqual(items.map((item: { metricId: string }) => item.metricId), [
    'quality.rule-coverage', 'quality.failed-rules', 'incidents.unacked',
    'usage.risk-assets', 'costs.anomalies', 'ai.sensitive-exposure',
  ]);
  assert.equal(items[0].valueText, '80%');
  assert.equal(items[4].valueText, '样本不足');
  assert.equal(items[5].valueText, '未采集');
  assert.equal(items[5].tone, 'pending');
  assert.match(items[0].href, /^\?page=/);
  assert.equal(pickGovernanceHighlights(null).length, 0);
  assert.equal(pickGovernanceHighlights([]).length, 0);
});

test('分组默认展开有异常的分组，最多两个；无异常时展开第一个', () => {
  const healthy = (id: string) => ({ id, label: id, description: '', note: '', metrics: [metric({ id: `${id}.ok` })] });
  const broken = (id: string) => ({ id, label: id, description: '', note: '', metrics: [metric({ id: `${id}.bad`, state: 'not-collected', value: null, reason: '未采集' })] });
  assert.deepEqual(defaultExpandedGroupIds([healthy('products'), healthy('quality')]), ['products', 'quality']);
  assert.deepEqual(defaultExpandedGroupIds([healthy('products'), healthy('quality'), healthy('access')]), ['products', 'quality']);
  const mixed = [healthy('products'), broken('quality'), broken('access'), broken('costs')];
  assert.deepEqual(defaultExpandedGroupIds(mixed), ['quality', 'access']);
  assert.deepEqual(defaultExpandedGroupIds(mixed, 1), ['quality']);
  assert.deepEqual(defaultExpandedGroupIds([]), []);
});
