import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { EvidenceMeta, ResourceTimeline, WarehouseDetail, WarehouseSummary } from '../../types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置仓库容量演示数据',
  window: 'Warehouse 语义测试 · 演示窗口',
  unit: 'slot',
  isEstimate: true,
  retention: '最近 14 天（演示数据）',
};

const summary: WarehouseSummary = {
  id: 'wh-analytics-large',
  name: '分析工作负载 · 大规格',
  size: 'L',
  sizeLabel: 'L · 32 vCPU / 256 GiB',
  vcpuPerCluster: 32,
  memoryGiBPerCluster: 256,
  owner: '赵敏',
  environment: 'prod',
  status: 'resizing',
  statusLabel: '扩缩容中',
  runningQueries: 46,
  queuedQueries: 18,
  maxConcurrency: 48,
  averageQueueMs: 42_300,
  lastActivityAt: '2026-12-03T05:07:55Z',
  timeBasis: '演示时间轴：时间相对控制面启动时刻回推构造，不是真实观测时刻。',
  note: '持续饱和。',
  evidence,
};

const detail: WarehouseDetail = {
  warehouse: summary,
  autoScale: {
    state: 'collected',
    currentClusters: 4,
    targetClusters: 6,
    minClusters: 3,
    maxClusters: 8,
    inProgress: true,
    stateLabel: '扩缩容中 · 4 → 6 集群',
    events: [
      {
        id: 'evt-1', at: '2026-12-03T09:07:00Z', direction: 'scale-out', directionLabel: '扩容',
        reason: '排队时长再次超过 30 秒阈值', durationMs: 140_000, clustersFrom: 3, clustersTo: 4, evidence,
      },
      {
        id: 'evt-2', at: '2026-12-01T09:07:00Z', direction: 'scale-in', directionLabel: '缩容',
        reason: '周中负载回落', durationMs: 61_000, clustersFrom: 4, clustersTo: 3, evidence,
      },
    ],
    eventCount: 2,
    note: '事件按时间倒序。',
    evidence,
  },
  slots: {
    state: 'collected',
    unit: 'slot',
    configured: 192,
    allocated: 190,
    utilized: 186,
    idle: 2,
    utilization: 0.9688,
    utilizationNote: '利用率 = 实际利用 / 已配置 = 186 / 192 = 96.9%。',
    consistencyNote: '已配置 192 = 已分配 190 + 空闲 2；实际利用 186 ≤ 已分配 190。',
    evidence,
  },
  resources: {
    state: 'collected',
    metrics: [
      { kind: 'cpu', label: 'CPU', utilization: 0.94, threshold: 0.75, criticalThreshold: 0.9, signal: 'critical', signalLabel: '临界', absoluteValue: 30.08, absoluteUnit: 'vCPU', capacityValue: 32, capacityUnit: 'vCPU', note: '持续接近上限', evidence },
      { kind: 'memory', label: '内存', utilization: 0.88, threshold: 0.8, criticalThreshold: 0.92, signal: 'elevated', signalLabel: '偏高', absoluteValue: 225.28, absoluteUnit: 'GiB', capacityValue: 256, capacityUnit: 'GiB', note: '大 Join 占用高', evidence },
      { kind: 'disk', label: '磁盘', utilization: 0.72, threshold: 0.7, criticalThreshold: 0.85, signal: 'elevated', signalLabel: '偏高', absoluteValue: 1843, absoluteUnit: 'GiB', capacityValue: 2560, capacityUnit: 'GiB', note: 'Spill 与 Shuffle 推高', evidence },
      { kind: 'network', label: '网络', utilization: 0.81, threshold: 0.7, criticalThreshold: 0.85, signal: 'elevated', signalLabel: '偏高', absoluteValue: 648, absoluteUnit: 'MiB/s', capacityValue: 800, capacityUnit: 'MiB/s', note: 'Shuffle 读取偏高', evidence },
      { kind: 'spill', label: 'Spill', utilization: 0.34, threshold: 0.2, criticalThreshold: 0.4, signal: 'elevated', signalLabel: '偏高', absoluteValue: 87, absoluteUnit: 'GiB', capacityValue: 256, capacityUnit: 'GiB', note: '内存高同时出现 Spill', evidence },
    ],
    combinations: [
      { id: 'cpu-spill', label: 'CPU 与 Spill 同时高', active: true, severity: 'critical', metrics: ['cpu', 'spill'], detail: 'CPU 已接近上限且发生明显 Spill。' },
      { id: 'memory-spill', label: '内存与 Spill 同时高', active: true, severity: 'critical', metrics: ['memory', 'spill'], detail: '内存接近上限且发生 Spill。' },
      { id: 'cpu-network', label: 'CPU 与网络同时高', active: false, severity: 'warning', metrics: ['cpu', 'network'], detail: '未同时达到阈值。' },
      { id: 'disk-network', label: '磁盘与网络同时高', active: false, severity: 'warning', metrics: ['disk', 'network'], detail: '未同时达到阈值。' },
    ],
    flags: ['cpu-high', 'memory-high', 'spill-high', 'cpu-spill', 'memory-spill'],
    jointNote: '单一利用率不足以解释性能，需要结合成对阈值。',
    evidence,
  },
  objectStorage: {
    state: 'collected',
    provider: 'RustFS / S3 兼容对象存储',
    sourceDescription: 'RustFS / S3 兼容对象存储 · 服务端访问日志汇总（演示构造）',
    requestsPerSecond: 5400,
    requestCount: 466_560_000,
    errorCount: 16_230,
    errorRate: 0.0000348,
    throttledCount: 1240,
    throttleRate: 0.0000027,
    readLatencyP50Ms: 24.5,
    readLatencyP95Ms: 148.2,
    writeLatencyP50Ms: 31.4,
    writeLatencyP95Ms: 210.6,
    note: '错误率与限流率都由原始计数换算。',
    evidence,
  },
  capacity: {
    state: 'collected',
    dimension: 'Warehouse 计算内存（当前集群）',
    configured: { value: 1024, unit: 'GiB', evidence },
    used: { value: 902, unit: 'GiB', evidence },
    available: { value: 122, unit: 'GiB', evidence },
    utilization: 0.8809,
    separationNote: '配置容量、可用容量、已用容量是三个独立口径；禁止合并。',
    note: '配置来自规格 × 当前集群数。',
    evidence,
  },
  workloadGroups: {
    state: 'collected',
    groups: [
      { name: 'dashboard-refresh', priority: 'critical', priorityLabel: '关键', quotaSlots: 96, usedSlots: 104, quotaConcurrency: 24, usedConcurrency: 26, usageRatio: 1.0833, overQuota: true, overQuotaNote: '已超配额。', note: '关键看板刷新。', evidence },
      { name: 'adhoc-analytics', priority: 'normal', priorityLabel: '普通', quotaSlots: 64, usedSlots: 61, quotaConcurrency: 12, usedConcurrency: 11, usageRatio: 0.9531, overQuota: false, overQuotaNote: '未超配额。', note: '接近配额。', evidence },
    ],
    note: '超配额表示当前用量高于配额。',
    evidence,
  },
  recommendations: {
    state: 'collected',
    items: [
      {
        id: 'recommendation-wh-analytics-large-sustained-saturation', type: 'sustained-saturation', typeLabel: '持续饱和', severity: 'critical',
        title: '分析工作负载 · 大规格 持续饱和：排队 18 个查询', dataBasis: ['CPU 利用率 94.0%（饱和阈值 85.0%）', '排队查询 18 个 · 平均排队 42.3 秒'],
        rationale: 'CPU 与 Slot 连续处于高位。', action: '评估上调 Warehouse 规格一档，或在 Auto-scale 上限内增加最小集群数。',
        expectedImpact: '可能缩短平均排队时长，同时提高计算成本。', executed: false, requiresApproval: true,
        approver: 'Warehouse Owner + 平台值班审批', approvalNote: '变更规格会影响在跑查询与成本。',
        declaration: '仅建议：未执行任何变更。', note: '规则判定，不是自动执行结果。', evidence,
      },
      {
        id: 'recommendation-wh-analytics-large-size-mismatch', type: 'size-mismatch', typeLabel: '规格不匹配', severity: 'warning',
        title: '规格可能过大', dataBasis: ['CPU 峰值利用率 6.0%'], rationale: '规格与负载不匹配。',
        action: '评估降档一档（例如 L → M）。', expectedImpact: '降低单位时间成本。', executed: false, requiresApproval: true,
        approver: 'Warehouse Owner + 平台值班审批', approvalNote: '降档前需确认没有周期性批处理高峰。',
        declaration: '仅建议：未执行任何变更。', note: '规则判定。', evidence,
      },
    ],
    noChangesExecuted: true,
    declaration: '仅建议：未执行任何变更。',
    note: '本页不执行任何变更。',
    evidence,
  },
  costLink: {
    attributionKeys: ['wh-analytics-m', 'wh-analytics-s'],
    costEndpoint: '/api/v1/costs?groupBy=project&basis=estimate',
    costGroupBy: 'project',
    note: '成本域按 CostAttribution.warehouse 携带该归集键。',
    evidence,
  },
  note: 'Warehouse 容量视图来自内置演示数据。',
  evidence,
};

const suspended: WarehouseDetail = {
  ...detail,
  warehouse: {
    ...summary,
    id: 'wh-serverless-scan', name: 'Serverless 扫描 · 已挂起', size: 'XS', sizeLabel: 'XS · 4 vCPU / 16 GiB',
    status: 'suspended', statusLabel: '已挂起', runningQueries: 0, queuedQueries: 0, averageQueueMs: 0,
  },
  autoScale: { state: 'not-collected', reason: 'Warehouse 已挂起 6 天：控制面没有采集运行态数据。', currentClusters: 0, targetClusters: 0, minClusters: 0, maxClusters: 0, inProgress: false, stateLabel: '', events: [], eventCount: 0, note: '', evidence },
  slots: { state: 'not-collected', reason: 'Warehouse 已挂起 6 天：Slot 未采集。', unit: 'slot', configured: 0, allocated: 0, utilized: 0, idle: 0, utilization: 0, utilizationNote: '未采集 slot，不能给出利用率。', consistencyNote: '未采集。', evidence },
  resources: { state: 'not-collected', reason: 'Warehouse 已挂起 6 天：资源未采集。', metrics: [], combinations: [], flags: [], jointNote: '未采集资源，无法做联合分析。', evidence },
  objectStorage: {
    state: 'not-collected', reason: 'Warehouse 已挂起 6 天：对象存储请求未采集。', provider: 'RustFS / S3 兼容对象存储', sourceDescription: '未采集',
    requestsPerSecond: 0, requestCount: 0, errorCount: 0, errorRate: 0, throttledCount: 0, throttleRate: 0,
    readLatencyP50Ms: 0, readLatencyP95Ms: 0, writeLatencyP50Ms: 0, writeLatencyP95Ms: 0, note: '不能填 0 冒充已采集。', evidence,
  },
  capacity: {
    state: 'collected', reason: '已挂起：只保留规格推算的配置容量；已用与可用容量未采集。', dimension: 'Warehouse 计算内存（当前集群）',
    configured: { value: 16, unit: 'GiB', evidence }, available: null, used: null, utilization: 0,
    separationNote: '配置 / 可用 / 已用容量分别列示；挂起时可用与已用未采集。', note: '挂起后已用与可用容量停止采集。', evidence,
  },
  workloadGroups: { state: 'not-collected', reason: 'Warehouse 已挂起 6 天：没有运行中的工作负载组。', groups: [], note: '', evidence },
  recommendations: { state: 'not-collected', reason: '数据不足：挂起后没有资源与排队数据，不生成确定结论。', items: [], noChangesExecuted: true, declaration: '仅建议：未执行任何变更。', note: '资料不足时不给出容量建议。', evidence },
};

const timeline: ResourceTimeline = {
  warehouseId: 'wh-analytics-large',
  warehouseName: '分析工作负载 · 大规格',
  from: '2026-12-02T13:07:00Z',
  to: '2026-12-03T13:07:00Z',
  windowLabel: '2026-12-02 13:07 ~ 2026-12-03 13:07',
  events: [
    {
      id: 'evt-1', at: '2026-12-03T09:07:00Z', kind: 'scale-out', kindLabel: '扩容', title: '扩容 · 3 → 4 集群',
      detail: '排队时长再次超过 30 秒阈值', clustersFrom: 3, clustersTo: 4, source: 'demo', sourceLabel: '演示数据', evidence,
    },
  ],
  performance: [
    { at: '2026-12-03T07:07:00Z', p95LatencyMs: 3200, averageQueueMs: 12_000, sampleCount: 26, source: 'demo', sourceLabel: '演示数据', evidence },
    { at: '2026-12-03T01:07:00Z', p95LatencyMs: 2800, averageQueueMs: 9000, sampleCount: 24, source: 'demo', sourceLabel: '演示数据', evidence },
  ],
  points: [
    { at: '2026-12-03T01:07:00Z', kind: 'performance-sample', kindLabel: '性能采样', title: 'P95 2800 ms · 排队 9000 ms', detail: '', p95LatencyMs: 2800, averageQueueMs: 9000, source: 'demo', sourceLabel: '演示数据', evidence },
    { at: '2026-12-03T09:07:00Z', kind: 'resource-event', kindLabel: '资源变更', title: '扩容 · 3 → 4 集群', detail: '排队时长再次超过 30 秒阈值', eventKind: 'scale-out', source: 'demo', sourceLabel: '演示数据', evidence },
    { at: '2026-12-03T07:07:00Z', kind: 'performance-sample', kindLabel: '性能采样', title: 'P95 3200 ms · 排队 12000 ms', detail: '', p95LatencyMs: 3200, averageQueueMs: 12_000, source: 'demo', sourceLabel: '演示数据', evidence },
  ],
  eventSource: { kind: 'demo', label: '演示资源变更事件', window: '资源变更事件 · 演示时间轴', retention: '最近 14 天（演示数据）', isRealTime: false, note: '演示数据：资源变更事件是构造值。', evidence },
  performanceSource: {
    kind: 'demo', label: '演示时间轴', window: '最近 14 天 · 6h 采样间隔（演示构造）', granularity: '6h', retention: '最近 14 天（演示数据）',
    coverageStart: '2026-11-19T13:07:00Z', coverageEnd: '2026-12-03T13:07:00Z', isRealTime: false,
    note: '演示数据：不是 runtime 会话采样，也不是持久历史。', evidence,
  },
  coverageNote: '性能采样覆盖窗口：2026-11-19 13:07 ~ 2026-12-03 13:07（6h 粒度 · 57 个采样点 · 演示数据）；本次窗口命中 2 个采样点、1 个资源事件。',
  mergeNote: '资源变更事件与性能采样共用同一时间轴，按时间升序合并。',
  isRealTime: false,
  telemetryNote: 'Warehouse 容量视图来自内置演示数据，不是实时遥测。',
  source: '内置仓库容量演示数据',
  note: '两侧数据都是演示构造。',
  evidence,
};

test('Warehouse 详情区块同时展示 Auto-scale、Slot 四值、资源组合、对象存储、容量三分与超配额', async () => {
  const { WarehouseDetailPanels, WarehouseHero } = await server.ssrLoadModule('/src/components/warehouse/WarehousePanels.tsx');
  const panels = renderToStaticMarkup(createElement(WarehouseDetailPanels, { detail }));
  const hero = renderToStaticMarkup(createElement(WarehouseHero, { detail }));

  // Auto-scale
  assert.match(panels, /aria-label="Auto-scale 与扩缩容"/);
  assert.match(panels, /当前 4 集群/);
  assert.match(panels, /目标 6 集群/);
  assert.match(panels, /范围 3–8 集群/);
  assert.match(panels, /正在扩缩容/);
  assert.match(panels, /aria-label="扩缩容事件表"/);
  assert.match(panels, /3 → 4/);
  assert.match(panels, /排队时长再次超过 30 秒阈值/);

  // Slot：四个原始值必须同时出现，利用率写公式
  assert.match(panels, /aria-label="Slot 口径"/);
  assert.match(panels, /已配置/);
  assert.match(panels, /已分配/);
  assert.match(panels, /实际利用/);
  assert.match(panels, /空闲/);
  assert.match(panels, /role="progressbar"/);
  assert.match(panels, /96\.9%（实际利用 \/ 已配置）/);
  assert.match(panels, /已配置 192 = 已分配 190 \+ 空闲 2/);

  // 资源联合分析
  assert.match(panels, /aria-label="资源联合分析数据表"/);
  assert.match(panels, /30\.08 \/ 32 vCPU/);
  assert.match(panels, /CPU 与 Spill 同时高/);
  assert.match(panels, /已触发/);
  assert.match(panels, /资源标记：cpu-high · memory-high · spill-high · cpu-spill · memory-spill/);
  assert.match(panels, /role="status"/);

  // 对象存储
  assert.match(panels, /466,560,000 次请求/);
  assert.match(panels, /错误率 0\.003%/);
  assert.match(panels, /限流 1,240 次/);
  assert.match(panels, /读 P50 24\.5 ms \/ P95 148\.2 ms/);
  assert.match(panels, /RustFS \/ S3 兼容对象存储/);

  // 容量三分：三张卡，不合并
  assert.match(panels, /aria-label="容量三分口径"/);
  assert.match(panels, /配置容量/);
  assert.match(panels, /已用容量/);
  assert.match(panels, /可用容量/);
  assert.match(panels, /1,024 GiB/);
  assert.match(panels, /902 GiB/);
  assert.match(panels, /122 GiB/);
  assert.match(panels, /禁止合并/);

  // 工作负载组
  assert.match(panels, /aria-label="工作负载组配额数据表"/);
  assert.match(panels, /dashboard-refresh/);
  assert.match(panels, /用量 104 \/ 配额 96/);
  assert.match(panels, /超配额/);

  // 建议：类型、依据、审批与「仅建议未执行」
  assert.match(panels, /aria-label="容量建议：分析工作负载 · 大规格 持续饱和：排队 18 个查询"/);
  assert.match(panels, /持续饱和/);
  assert.match(panels, /规格不匹配/);
  assert.match(panels, /CPU 利用率 94\.0%（饱和阈值 85\.0%）/);
  assert.match(panels, /评估上调 Warehouse 规格一档/);
  assert.match(panels, /评估降档一档/);
  assert.match(panels, /仅建议：未执行任何变更。/);
  assert.match(panels, /未执行 · 仅建议/);
  assert.match(panels, /需要审批：Warehouse Owner \+ 平台值班审批/);

  // Hero
  assert.match(hero, /aria-label="分析工作负载 · 大规格 概览"/);
  assert.match(hero, /L · 32 vCPU \/ 256 GiB/);
  assert.match(hero, /Owner 赵敏/);
  assert.match(hero, /环境 prod/);
  assert.match(hero, /Spill 利用率/);
  assert.match(hero, /34\.0%/);
  assert.match(hero, /存在 critical 级容量建议（仅建议，未执行）/);
  assert.match(hero, /证据来源/);
});

test('挂起 Warehouse 的区块用 DataStatePanel 说明未采集，容量只保留配置口径', async () => {
  const { WarehouseDetailPanels } = await server.ssrLoadModule('/src/components/warehouse/WarehousePanels.tsx');
  const html = renderToStaticMarkup(createElement(WarehouseDetailPanels, { detail: suspended }));
  for (const title of ['Auto-scale 与扩缩容', 'Slot 口径', '资源联合分析', '对象存储请求口径', '工作负载组与配额', '容量建议']) {
    assert.match(html, new RegExp(`aria-label="${title}：未采集"`));
  }
  assert.match(html, /Warehouse 已挂起 6 天：控制面没有采集运行态数据。/);
  assert.match(html, /数据不足：挂起后没有资源与排队数据，不生成确定结论。/);
  assert.match(html, /仅建议：未执行任何变更。/);
  assert.match(html, /配置容量/);
  assert.match(html, /16 GiB/);
  assert.match(html, /已用容量/);
  assert.match(html, /可用容量/);
  assert.match(html, /未采集/);
  assert.doesNotMatch(html, /aria-label="已用容量 0 GiB"/);
  assert.doesNotMatch(html, /aria-label="可用容量 0 GiB"/);
});

test('时间线叠加图提供等价数据表、来源与覆盖窗口', async () => {
  const { WarehouseTimelinePanel } = await server.ssrLoadModule('/src/components/warehouse/WarehouseTimeline.tsx');
  const html = renderToStaticMarkup(createElement(WarehouseTimelinePanel, {
    timeline, state: 'collected', range: '24h', onRangeChange: () => {},
  }));
  assert.match(html, /aria-label="资源与性能时间线"/);
  assert.match(html, /aria-label="资源与性能叠加时间线数据表（图形等价数据表）"/);
  assert.match(html, /role="img"/);
  assert.match(html, /两条曲线各自按自身峰值缩放/);
  assert.match(html, /性能采样覆盖窗口/);
  assert.match(html, /演示数据/);
  assert.match(html, /非实时/);
  assert.match(html, /不是 runtime 会话采样/);
  assert.match(html, /2026-12-03 09:07 UTC/);
  assert.match(html, /3,200 ms/);
  assert.match(html, /12,000 ms/);
  assert.match(html, /aria-pressed="true"/);
  assert.match(html, /最近 24 小时/);
  // 演示数据不能出现“实时”徽标。
  assert.doesNotMatch(html, />实时</);
});

test('时间线未采集时显示原因而不是空白图', async () => {
  const { WarehouseTimelinePanel } = await server.ssrLoadModule('/src/components/warehouse/WarehouseTimeline.tsx');
  const html = renderToStaticMarkup(createElement(WarehouseTimelinePanel, {
    timeline: null, state: 'not-collected', reason: 'Warehouse 已挂起 6 天：挂起期间没有资源变更事件。', range: '7d', onRangeChange: () => {},
  }));
  assert.match(html, /aria-label="资源与性能时间线：未采集"/);
  assert.match(html, /Warehouse 已挂起 6 天/);
  assert.doesNotMatch(html, /图形等价数据表/);
});

test('Warehouse 与容量页在请求完成前显示未采集状态与演示边界', async () => {
  const { WarehouseCapacity } = await server.ssrLoadModule('/src/components/warehouse/WarehouseCapacity.tsx');
  const html = renderToStaticMarkup(createElement(WarehouseCapacity));
  assert.match(html, /aria-label="Warehouse 与容量"/);
  assert.match(html, /Warehouse、工作负载与容量/);
  assert.match(html, /演示数据 · 非实时/);
  assert.match(html, /aria-label="Warehouse 列表：未采集"/);
  assert.match(html, /仅建议、未执行/);
  assert.match(html, /配置容量、已用容量与可用容量始终分三行展示/);
  assert.match(html, /isEstimate=true/);
});
