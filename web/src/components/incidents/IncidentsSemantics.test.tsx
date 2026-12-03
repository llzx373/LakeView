import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { AlertRule, EvidenceMeta, IncidentDetail, IncidentSummary, SLI } from '../../types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置事故演示数据',
  window: '事故页面语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function sli(overrides: Partial<SLI> = {}): SLI {
  return {
    id: 'sli-payment-settlement-success',
    name: '支付清结算成功率',
    formula: '成功入仓的结算记录数 ÷ 全部结算记录数',
    source: '结算作业明细（演示编排）',
    window: '滚动 28 天 · 1 小时采样窗口',
    exclusions: '排除对账重跑批次',
    unit: '%',
    direction: 'higher-is-better',
    directionLabel: '越高越好',
    currentValue: 99.905,
    target: 99.9,
    status: 'at-risk',
    statusLabel: '预算紧张',
    complete: true,
    missingElements: [],
    errorBudget: {
      state: 'calculated',
      stateLabel: '已计算',
      total: 100,
      consumed: 87.6,
      remaining: 12.4,
      remainingPercent: 12.4,
      burnRate: 2.15,
      burnRateWindow: '最近 1 小时窗口 · 统计周期 28 天',
      burnRateFormula: 'burnRate = 最近窗口消耗 ÷ (总额 × 窗口 ÷ 周期)',
      exhaustionEta: '2026-12-05T13:45:00Z',
      exhaustionFormula: '预计耗尽时间 = 当前时间 + 剩余 ÷ 最近窗口速度',
      exhaustionNote: '按最近窗口速度线性外推。',
      minSamples: 6,
      availableSamples: 60,
      windowUnits: 0.32,
      note: 'burn rate 为 2.15：错误预算正在超速消耗。',
      evidence,
    },
    note: '',
    evidence,
    ...overrides,
  };
}

function incompleteSlo(): SLI {
  return sli({
    id: 'sli-customer-query-latency',
    name: '客户画像查询 P95',
    formula: '',
    exclusions: '',
    currentValue: null,
    target: 800,
    unit: '毫秒',
    direction: 'lower-is-better',
    directionLabel: '越低越好',
    status: 'not-collected',
    statusLabel: '未采集',
    complete: false,
    missingElements: ['formula', 'exclusions'],
    errorBudget: {
      state: 'not-collected',
      stateLabel: '未采集',
      total: 100,
      consumed: 42,
      remaining: 58,
      remainingPercent: null,
      burnRate: null,
      burnRateWindow: '未定义',
      burnRateFormula: 'burnRate = 最近窗口消耗 ÷ (总额 × 窗口 ÷ 周期)',
      exhaustionEta: null,
      exhaustionFormula: '预计耗尽时间 = 当前时间 + 剩余 ÷ 最近窗口速度',
      exhaustionNote: 'SLI 定义不完整：预计耗尽时间为空。',
      minSamples: 6,
      availableSamples: 0,
      windowUnits: 0,
      note: 'SLI 定义不完整，不计算错误预算。',
      evidence,
    },
    note: '只有标题与目标值：公式和排除条件都没登记。',
  });
}

function alert(overrides: Partial<AlertRule> = {}): AlertRule {
  return {
    id: 'alert-orders-ingest-freshness',
    name: '交易订单入湖新鲜度低于目标',
    condition: 'sli_orders_ingest_freshness_ratio < 0.999',
    threshold: '< 99.9%',
    for: '10m',
    forSeconds: 600,
    severity: 'warning',
    severityLabel: '警告',
    status: 'silenced',
    statusLabel: '已抑制',
    groupingKeys: ['domain', 'asset'],
    silencedBy: [{ ruleId: 'alert-planned-maintenance-window', ruleName: '计划维护窗口静默', reason: 'ORDER_MAINT_20261203 维护窗口内已登记变更单' }],
    suppresses: [],
    lastFiredAt: '2026-12-03T06:00:00Z',
    pendingSince: null,
    sliIds: ['sli-orders-ingest-freshness'],
    notifications: [{
      id: 'ntf-orders-freshness-email',
      channel: 'email',
      channelLabel: '邮件',
      channelConfigured: true,
      target: 'oncall-trade@lakeview.local',
      state: 'pending',
      stateLabel: '待发送',
      deliveredAt: null,
      attempts: 0,
      note: '告警处于 silenced 状态：通知未发送。',
      evidence,
    }],
    note: '已抑制',
    evidence,
    ...overrides,
  };
}

function unconfiguredAlert(): AlertRule {
  return alert({
    id: 'alert-customer-ltv-negative',
    name: '客户生命周期价值出现负值',
    condition: 'quality_rule_customer_ltv_non_negative_failed_rows > 0',
    threshold: '> 0 行',
    status: 'firing',
    statusLabel: '触发中',
    severity: 'warning',
    severityLabel: '警告',
    silencedBy: [],
    groupingKeys: ['asset', 'rule'],
    lastFiredAt: '2026-12-01T12:00:00Z',
    notifications: [{
      id: 'ntf-customer-ltv-im',
      channel: 'im',
      channelLabel: 'IM',
      channelConfigured: false,
      state: 'not-configured',
      stateLabel: '渠道未配置',
      deliveredAt: null,
      attempts: 0,
      note: '渠道未配置：控制面没有登记该 IM 接收方。',
      evidence,
    }],
  });
}

function failingAlert(): AlertRule {
  return alert({
    id: 'alert-inventory-spill-pressure',
    name: '库存 Warehouse Spill 压力',
    condition: 'warehouse_spill_bytes_per_second > 268435456',
    threshold: '> 256 MiB/s',
    status: 'firing',
    statusLabel: '触发中',
    severity: 'critical',
    severityLabel: '紧急',
    silencedBy: [],
    groupingKeys: ['warehouse', 'query_class'],
    notifications: [{
      id: 'ntf-inventory-spill-webhook',
      channel: 'webhook',
      channelLabel: 'Webhook',
      channelConfigured: true,
      state: 'failed',
      stateLabel: '发送失败',
      deliveredAt: null,
      attempts: 3,
      failureReason: 'Webhook 返回 HTTP 502：目标不可达。',
      note: '3 次发送全部失败。',
      evidence,
    }],
  });
}

function summary(overrides: Partial<IncidentSummary> = {}): IncidentSummary {
  return {
    id: 'inc-payment-settlement-lag',
    title: '支付清结算延迟 P95 突破 10 分钟目标',
    severity: 'critical',
    severityLabel: '严重',
    owner: '林可（财务域数据管家）',
    status: 'open',
    statusLabel: '待处理',
    ack: { status: 'pending', statusLabel: '待 Ack', acknowledged: false, by: '', at: null, localOnly: false, syncNote: '尚未 Ack。' },
    detectedAt: '2026-12-03T08:00:00Z',
    resolvedAt: null,
    mttrSeconds: null,
    mttrDisplay: '未解决',
    affectedAssetCount: 1,
    affectedProductCount: 1,
    affectedConsumerCount: 3,
    confirmedEvidenceCount: 2,
    temporalEvidenceCount: 1,
    recurrenceCount: 2,
    lastOccurredAt: '2026-10-31T08:00:00Z',
    localOnly: false,
    note: '演示事故。',
    evidence,
    ...overrides,
  };
}

function detail(overrides: Partial<IncidentDetail> = {}): IncidentDetail {
  const base: IncidentDetail = {
    incident: summary(),
    timeline: [
      { stage: 'detected', label: '发现', at: '2026-12-03T08:00:00Z', actor: '告警规则 alert-payment-settlement-lag（演示编排）', detail: '结算延迟 P95 达到 26 分钟。', completed: true, evidence },
      { stage: 'notified', label: '告警通知', at: '2026-12-03T08:01:00Z', actor: '通知渠道 email / IM（演示）', detail: '两条通知均已送达值班群。', completed: true, evidence },
      { stage: 'acknowledged', label: 'Ack', at: null, actor: '', detail: '等待 Owner Ack。', completed: false, evidence },
      { stage: 'investigating', label: '处理', at: null, actor: '', detail: '尚未开始处理。', completed: false, evidence },
      { stage: 'mitigated', label: '缓解', at: null, actor: '', detail: '尚未缓解。', completed: false, evidence },
      { stage: 'recovered', label: '恢复', at: null, actor: '', detail: '尚未恢复。', completed: false, evidence },
      { stage: 'retrospective', label: '事后复盘', at: null, actor: '', detail: '复盘未开始。', completed: false, evidence },
    ],
    impact: {
      assets: [{ id: 'payment', name: 'payment_wide', namespace: 'lakeview.dws', note: '读写受影响。' }],
      dataProducts: [{ id: 'dp-finance-settlement', businessName: '支付清结算数据集', owner: '何清', reason: '声明受影响。' }],
      consumers: [
        { id: 'dash-settlement-daily', name: '财务清结算日报', kind: '仪表盘', impact: '显示旧数据。' },
        { id: 'job-reconcile-hourly', name: '整点对账作业', kind: '定时作业', impact: '窗口推迟。' },
        { id: 'dash-finance-budget', name: '财务预算看板', kind: '仪表盘', impact: '刷新变慢。' },
      ],
      assetCount: 1,
      productCount: 1,
      consumerCount: 3,
      note: '只统计登记过的对象。',
      evidence,
    },
    evidenceLinks: [
      {
        id: 'link-payment-deploy', kind: 'deployment', kindLabel: '部署', refId: 'dep-payment-31',
        title: '支付清结算宽表 v31 部署', detail: '事故窗口前 6 小时应用了 v31。',
        at: '2026-12-03T02:00:00Z', confidence: 'confirmed', confidenceLabel: '已关联证据',
        confidenceNote: '对象级引用可核对；引用存在不代表它就是根因。', evidence,
      },
      {
        id: 'link-payment-query', kind: 'slow-query', kindLabel: '慢查询', refId: 'q-payment-reconcile-1202',
        title: '同窗口出现超时查询', detail: '14:05–14:20 同一时段命中超时查询。',
        at: '2026-12-03T06:02:00Z', confidence: 'temporal', confidenceLabel: '仅同时段、未证实因果',
        confidenceNote: '只有时间窗口重合，没有任何对象级关联证据。', evidence,
      },
    ],
    evidenceGroups: [],
    runbook: {
      id: 'rb-payment-settlement-lag', title: '支付清结算延迟 Runbook', url: 'https://runbooks.lakeview.local/payment/settlement-lag',
      steps: [
        { order: 1, title: '确认影响面', detail: '核对延迟 SLI 与受影响消费者。', executed: false, note: '仅步骤清单。' },
        { order: 2, title: '核对最近变更', detail: '对比 v31 的配置差异。', executed: false, note: '仅步骤清单。' },
      ],
      executed: false, note: 'Runbook 只提供步骤清单，不提供一键执行。', evidence,
    },
    rootCause: '演示推断：上游 Kafka 重放使延迟上升，需要对照回放实验确认因果。',
    actionItems: [
      { id: 'act-payment-replay-review', description: '核对 Kafka 重放批次与去重键', owner: '林可', dueAt: '2026-12-05T08:00:00Z', status: 'pending', statusLabel: '待办', executed: false, note: '建议动作，未执行。' },
      { id: 'act-payment-runbook', description: '补充 Runbook 自查清单', owner: '林可', dueAt: '2026-12-08T08:00:00Z', status: 'in-progress', statusLabel: '进行中', executed: false, note: '文档类动作，未执行。' },
    ],
    recurrence: {
      count: 2, lastOccurredAt: '2026-10-31T08:00:00Z', window: '最近 90 天',
      note: '最近 90 天同类延迟事故 2 次。', evidence,
    },
    mttr: {
      state: 'not-resolved', stateLabel: '未解决', seconds: null, display: '未解决',
      formula: 'mttrSeconds = resolvedAt − detectedAt', note: '事故尚未解决：不计算 MTTR。', evidence,
    },
    ackBoundary: 'Ack 是本步骤唯一允许产生状态变化的事故操作。',
    actionBoundary: '行动项只登记不执行。',
    evidenceBoundary: '「已关联证据」表示存在可核对的对象级引用；「仅同时段、未证实因果」只表示时间窗口重合。',
    note: '演示事故。',
    evidence,
  };
  return { ...base, ...overrides };
}

type SloModule = typeof import('./SloPanel.tsx');
type AlertModule = typeof import('./AlertRuleTable.tsx');
type ListModule = typeof import('./IncidentList.tsx');
type DetailModule = typeof import('./IncidentDetailPanel.tsx');
type AckModule = typeof import('./AckDialog.tsx');
type CenterModule = typeof import('./IncidentCenter.tsx');

async function loadModule<T>(path: string): Promise<T> {
  return await server.ssrLoadModule(path) as T;
}

test('SLO 卡展示四要素、错误预算与未采集说明', async () => {
  const { SloPanel } = await loadModule<SloModule>('/src/components/incidents/SloPanel.tsx');
  const html = renderToStaticMarkup(createElement(SloPanel, {
    items: [sli(), incompleteSlo()],
    state: 'collected',
    reason: '',
    evidence,
  }));
  assert.match(html, /服务等级指标（SLI）与错误预算/);
  assert.match(html, /成功入仓的结算记录数/);
  assert.match(html, /结算作业明细（演示编排）/);
  assert.match(html, /滚动 28 天 · 1 小时采样窗口/);
  assert.match(html, /排除对账重跑批次/);
  assert.match(html, /当前 99.905% \/ 目标 99.9%/);
  assert.match(html, /预算紧张/);
  assert.match(html, /剩余 12.4%/);
  assert.match(html, /2.15 × 可持续速度/);
  assert.match(html, /预计 2026-12-05 13:45 UTC 耗尽/);
  assert.match(html, /burnRate = 最近窗口消耗/);
  // 未采集 SLI：必须显示缺项说明，且不能出现被丢弃的当前值。
  assert.match(html, /未采集：缺少公式、排除条件/);
  assert.doesNotMatch(html, /当前 1240/);
  assert.match(html, /补齐四要素前不展示当前值/);
  assert.match(html, /data-state-panel/);
});

test('告警表显式标注抑制原因、通知失败与渠道未配置', async () => {
  const { AlertRuleTable } = await loadModule<AlertModule>('/src/components/incidents/AlertRuleTable.tsx');
  const html = renderToStaticMarkup(createElement(AlertRuleTable, {
    items: [alert(), unconfiguredAlert(), failingAlert()],
    state: 'collected',
    reason: '',
    evidence,
  }));
  assert.match(html, /<caption>告警规则/);
  assert.match(html, /<table[^>]*class="incidents-table incidents-alert-table"/);  assert.match(html, /分组：domain · asset/);
  assert.match(html, /被抑制/);
  assert.match(html, /计划维护窗口静默：ORDER_MAINT_20261203/);
  assert.match(html, /已抑制/);
  assert.match(html, /渠道未配置/);
  assert.match(html, /渠道未配置（1 个渠道均未配置）/);
  assert.match(html, /失败原因：Webhook 返回 HTTP 502.*尝试 3 次/);
  assert.match(html, /发送失败/);
  // 未配置渠道那一行绝不能出现「已送达」状态芯片（说明文案里的「不能显示为已送达」是允许的）。
  const unconfiguredRow = html.split('<tr').find((row) => row.includes('客户生命周期价值出现负值')) ?? '';
  assert.ok(unconfiguredRow.includes('渠道未配置'), '未配置渠道必须显示渠道未配置');
  assert.doesNotMatch(unconfiguredRow, />已送达</);
  assert.match(html, /触发 2 · 等待持续 0 · 已抑制 1 · 已恢复 0/);
});

test('事故列表提供键盘可达的状态与级别筛选，并展示 MTTR 与 Ack', async () => {
  const { IncidentList } = await loadModule<ListModule>('/src/components/incidents/IncidentList.tsx');
  const rows = [
    summary(),
    summary({
      id: 'inc-events-checkpoint-recovery', title: '用户行为流 Checkpoint 连续失败后恢复', severity: 'major', severityLabel: '重大',
      status: 'resolved', statusLabel: '已解决', resolvedAt: '2026-12-03T09:20:00Z', mttrSeconds: 4800, mttrDisplay: '1 小时 20 分钟',
      ack: { status: 'acknowledged', statusLabel: '已 Ack', acknowledged: true, by: '陈然', at: '2026-12-03T08:10:00Z', localOnly: true, syncNote: '本地控制面登记，未同步到外部告警系统' },
      recurrenceCount: 1,
    }),
  ];
  const html = renderToStaticMarkup(createElement(IncidentList, {
    items: rows,
    total: 6,
    filters: { status: 'open', severity: '' },
    onFiltersChange: () => {},
    selectedId: 'inc-payment-settlement-lag',
    onSelect: () => {},
    state: 'collected',
    reason: '',
    evidence,
  }));
  assert.match(html, /<caption>事故列表/);
  assert.match(html, /aria-label="按事故状态筛选"/);
  assert.match(html, /aria-label="按事故级别筛选"/);
  assert.match(html, /全部状态/);
  assert.match(html, /清除筛选/);
  assert.match(html, /状态 待处理：显示 2 \/ 6 起/);
  assert.match(html, /未解决/);
  assert.match(html, /1 小时 20 分钟/);
  assert.match(html, /已解决不等于已确认/);
  assert.match(html, /aria-current="true"/);

  const empty = renderToStaticMarkup(createElement(IncidentList, {
    items: [],
    total: 6,
    filters: { status: 'resolved', severity: 'warning' },
    onFiltersChange: () => {},
    selectedId: null,
    onSelect: () => {},
    state: 'collected',
    reason: '',
    evidence,
  }));
  assert.match(empty, /data-state-panel/);
  assert.match(empty, /过滤不会伪造记录/);
});

test('事故详情用有序列表呈现时间线，并区分两类关联证据', async () => {
  const { IncidentDetailPanel } = await loadModule<DetailModule>('/src/components/incidents/IncidentDetailPanel.tsx');
  const html = renderToStaticMarkup(createElement(IncidentDetailPanel, {
    detail: detail(),
    state: 'collected',
    reason: '',
    onRequestAck: () => {},
  }));
  // 时间线：<ol role="list"> + 七个节点按顺序。
  assert.match(html, /<ol[^>]*class="incidents-timeline"[^>]*role="list"[^>]*>/);
  const order = ['发现', '告警通知', 'Ack', '处理', '缓解', '恢复', '事后复盘'];
  let cursor = -1;
  for (const label of order) {
    const index = html.indexOf(`<strong>${label}</strong>`);
    assert.ok(index > cursor, `时间线节点顺序错误：${label}`);
    cursor = index;
  }
  assert.match(html, /执行人：告警规则 alert-payment-settlement-lag（演示编排）/);
  assert.match(html, /node-evidence|节点证据/);
  // 影响面。
  assert.match(html, /payment_wide/);
  assert.match(html, /支付清结算数据集/);
  assert.match(html, /财务清结算日报/);
  assert.match(html, /1 个资产 · 1 个数据产品 · 3 个消费者/);
  // 两类关联证据与因果边界。
  assert.match(html, /已关联证据（1）/);
  assert.match(html, /仅同时段、未证实因果（1）/);
  assert.match(html, /dep-payment-31/);
  assert.match(html, /q-payment-reconcile-1202/);
  assert.match(html, /只有时间窗口重合，没有任何对象级关联证据/);
  assert.match(html, /不代表它就是根因/);
  // Runbook、根因、行动项、复发与 MTTR。
  assert.match(html, /支付清结算延迟 Runbook/);
  assert.match(html, /核对 Kafka 重放批次与去重键/);
  assert.match(html, /未执行 · 仅步骤清单/);
  assert.match(html, /演示推断：上游 Kafka 重放/);
  assert.match(html, /复发 2 次/);
  assert.match(html, /mttrSeconds = resolvedAt − detectedAt/);
  assert.match(html, /未解决/);
  // Ack 入口只声明本地登记。
  assert.match(html, /登记本地 Ack/);
  assert.match(html, /本地登记 · 未同步外部告警系统/);
  assert.doesNotMatch(html, /一键回滚|执行修复|立即重放/);
});

test('已解决事故不再提供 Ack 入口', async () => {
  const { IncidentDetailPanel } = await loadModule<DetailModule>('/src/components/incidents/IncidentDetailPanel.tsx');
  const resolved = detail({
    incident: summary({
      status: 'resolved', statusLabel: '已解决', resolvedAt: '2026-12-03T09:20:00Z', mttrSeconds: 4800, mttrDisplay: '1 小时 20 分钟',
      ack: { status: 'acknowledged', statusLabel: '已 Ack', acknowledged: true, by: '陈然', at: '2026-12-03T08:10:00Z', localOnly: true, syncNote: '本地控制面登记，未同步到外部告警系统' },
    }),
    mttr: { state: 'calculated', stateLabel: '已计算', seconds: 4800, display: '1 小时 20 分钟', formula: 'mttrSeconds = resolvedAt − detectedAt', note: '由发现时间与解决时间相减得到。', evidence },
  });
  const html = renderToStaticMarkup(createElement(IncidentDetailPanel, { detail: resolved, state: 'collected', reason: '', onRequestAck: () => {} }));
  assert.match(html, /1 小时 20 分钟/);
  assert.match(html, /事故已解决：不再允许 Ack/);
  assert.doesNotMatch(html, /登记本地 Ack/);
});

test('未采集详情使用 DataStatePanel，不伪造事故对象', async () => {
  const { IncidentDetailPanel } = await loadModule<DetailModule>('/src/components/incidents/IncidentDetailPanel.tsx');
  const html = renderToStaticMarkup(createElement(IncidentDetailPanel, {
    detail: null,
    state: 'not-connected',
    reason: '当前事故演示数据中不存在该事故',
    onRequestAck: () => {},
  }));
  assert.match(html, /data-state-panel/);
  assert.match(html, /当前事故演示数据中不存在该事故/);
  assert.doesNotMatch(html, /时间线/);
});

test('Ack 对话框声明本地登记边界并提供操作人选择', async () => {
  const { AckDialog } = await loadModule<AckModule>('/src/components/incidents/AckDialog.tsx');
  const html = renderToStaticMarkup(createElement(AckDialog, {
    detail: detail(),
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(html, /<dialog[^>]*aria-modal="true"/);
  assert.match(html, /未同步外部告警系统/);
  assert.match(html, /不会触发任何修复、回滚或重放动作/);
  assert.match(html, /<select[^>]*aria-label="选择 Ack 操作人"/);
  assert.match(html, /李明 · 交易数据域负责人/);
  assert.match(html, /最多 200 字/);
  assert.match(html, /本地登记 · 未同步外部告警系统/);
  assert.doesNotMatch(html, /同步到 PagerDuty 并关闭/);
});

test('事故页签容器在无浏览器环境下渲染边界声明且不崩溃', async () => {
  const { IncidentCenter } = await loadModule<CenterModule>('/src/components/incidents/IncidentCenter.tsx');
  const html = renderToStaticMarkup(createElement(IncidentCenter, {}));
  assert.match(html, /告警、事故与 SLO 的运营闭环/);
  assert.match(html, /origin=demo/);
  assert.match(html, /未同步到外部告警系统/);
  assert.match(html, /证据与执行边界/);
  // 数据未加载时三块都用 DataStatePanel 说明未采集，而不是渲染空表。
  assert.match(html, /data-state-panel/);
  assert.doesNotMatch(html, /<table/);
});

test('运维观测页签保留实时观测里的 SLO GUARDIAN，并接入事故与 SLO 页签', () => {
  const pages = readFileSync(fileURLToPath(new URL('../Pages.tsx', import.meta.url)), 'utf8');
  // 三步不能破坏既有实时观测面板。
  assert.match(pages, /SLO GUARDIAN/);
  assert.match(pages, /id="realtime"/);
  assert.match(pages, /id="queries"/);
  assert.match(pages, /id="history"/);
  assert.match(pages, /id="incidents"/);
  assert.match(pages, /<IncidentCenter onHint=\{handleIncidentsHint\} \/>/);
  const tabs = readFileSync(fileURLToPath(new URL('../../observabilityTabs.ts', import.meta.url)), 'utf8');
  assert.match(tabs, /\{ id: 'incidents', label: '事故与 SLO' \}/);
  assert.match(tabs, /INCIDENTS_OBSERVABILITY_TAB/);
});

