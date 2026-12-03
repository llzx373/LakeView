import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import type { ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  AssetUsage,
  EvidenceMeta,
  RiskAsset,
  SharingObject,
} from '../../types.ts';

let server: ViteDevServer;
let AssetUsageView: (props: Record<string, unknown>) => ReactElement;
let RiskAssetsView: (props: Record<string, unknown>) => ReactElement;
let DeprecationDialogView: (props: Record<string, unknown>) => ReactElement;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
  const usageModule = await server.ssrLoadModule('/src/components/asset/AssetUsage.tsx');
  AssetUsageView = usageModule.AssetUsage;
  const riskModule = await server.ssrLoadModule('/src/components/asset/RiskAssets.tsx');
  RiskAssetsView = riskModule.RiskAssetsPanel;
  const dialogModule = await server.ssrLoadModule('/src/components/asset/DeprecationRequestDialog.tsx');
  DeprecationDialogView = dialogModule.DeprecationRequestDialog;
});

after(async () => {
  await server.close();
});

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置使用热度演示数据',
  window: '组件语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function usageModel(): AssetUsage {
  return {
    assetId: 'customer',
    assetName: 'customer_360',
    namespace: 'lakeview.ads',
    summary: {
      queryCount: 8640,
      uniqueUserCount: 26,
      lastAccessedAt: '2026-12-02T19:18:00Z',
      readBytes: 18_900_000_000_000,
      writtenBytes: 0,
      readRows: 84_260_000,
      peak: {
        window: '最近 30 天 · 按小时聚合',
        hours: [
          { hour: 9, label: '09:00–10:00', queryCount: 620, uniqueUsers: 18 },
          { hour: 10, label: '10:00–11:00', queryCount: 580, uniqueUsers: 16 },
        ],
        peakHour: 9,
        peakQueryCount: 620,
        note: '高峰时段只说明小时分布。',
        evidence,
      },
      trend: {
        points: [
          { label: '12-01', startAt: '2026-12-01T00:00:00Z', endAt: '2026-12-02T00:00:00Z', queryCount: 1840, uniqueUsers: 31, readBytes: 2_208_000_000 },
          { label: '12-02', startAt: '2026-12-02T00:00:00Z', endAt: '2026-12-03T00:00:00Z', queryCount: 1620, uniqueUsers: 28, readBytes: 1_944_000_000 },
        ],
        samplingInterval: '24h',
        coverage: '最近 2 天 · 每日一个窗口',
        window: '2026-12-01 00:00 → 2026-12-03 00:00',
        pointCount: 2,
        totalQueryCount: 3460,
        note: '趋势窗口只覆盖列出的采样点。',
        evidence,
      },
      note: '查询次数与独立用户数来自全量聚合。',
      evidence,
    },
    topConsumers: [
      { kind: 'role', name: 'crm-steward', queryCount: 2840, lastAccessedAt: '2026-12-03T14:48:00Z', resultRows: 8426, evidence },
      { kind: 'dashboard', name: '客户 360 运营看板', queryCount: 1240, lastAccessedAt: '2026-12-02T19:18:00Z', resultRows: 84000, evidence },
      { kind: 'query', name: 'q-customer-360-lookback', queryCount: 960, lastAccessedAt: '2026-12-02T19:18:00Z', resultRows: 200, evidence },
      { kind: 'application', name: 'CRM 客户视图（迁移中）', queryCount: 760, lastAccessedAt: '2026-12-03T01:18:00Z', resultRows: 4200, evidence },
      { kind: 'user', name: 'gu.yan', queryCount: 640, lastAccessedAt: '2026-12-03T14:00:00Z', resultRows: null, evidence },
    ],
    upstream: {
      items: [
        { kind: 'procedure', id: 'proc-customer-360-refresh', name: '客户 360 日快照存储过程', nodeId: 'customer-360-daily', nodeName: 'customer_360_daily', role: 'writer', lastSeenAt: '2026-11-19T00:00:00Z', note: '', evidence },
      ],
      state: 'collected',
      note: '只统计血缘图中指向该资产的直接入边。',
      evidence,
    },
    downstream: {
      teams: [
        { team: '客户数据域', assetCount: 1, consumers: ['customer_360_daily'], evidence },
        { team: '客户运营组', assetCount: 1, consumers: ['客户 360 运营看板'], evidence },
      ],
      totalAssetCount: 2,
      maskedCount: 1,
      state: 'collected',
      note: '只统计直达下游（1 跳）。',
      evidence,
    },
    deprecation: {
      status: 'awaiting-confirmation',
      catalogDeprecated: true,
      deprecatedAt: '2026-11-03T00:00:00Z',
      noticeSentAt: '2026-10-27T00:00:00Z',
      replacementAssetId: 'customer_360_v2',
      consumers: [
        { name: 'customer_360_daily', kind: 'query', notifiedAt: '2026-10-27T00:00:00Z', confirmed: true, confirmedAt: '2026-11-11T00:00:00Z', note: '已切换到试运行分支' },
        { name: '客户 360 运营看板', kind: 'dashboard', notifiedAt: '2026-10-27T00:00:00Z', confirmed: true, confirmedAt: '2026-11-15T00:00:00Z', note: '看板已切换替代资产' },
        { name: 'CRM 客户视图（迁移中）', kind: 'application', notifiedAt: '2026-10-27T00:00:00Z', confirmed: false, confirmedAt: null, note: '迁移排期未确认' },
        { name: '会员权益实验平台', kind: 'application', notifiedAt: '2026-10-27T00:00:00Z', confirmed: false, confirmedAt: null, note: '未回复确认' },
        { name: '营销自动化任务', kind: 'application', notifiedAt: '2026-10-27T00:00:00Z', confirmed: false, confirmedAt: null, note: '服务账号被拒绝' },
      ],
      confirmedCount: 2,
      unconfirmedCount: 3,
      nextAction: '建议：催促未确认消费者完成迁移并登记确认；未确认前不得下线。',
      nextActionExecuted: false,
      note: '资产目录已登记弃用，但 3 名消费者未确认。',
      evidence,
    },
    note: '全部为内置演示数据。',
    evidence,
  };
}

function sharingObjects(): SharingObject[] {
  return [
    {
      id: 'share-customer-subscription',
      name: '客户 360 外部订阅（弃用迁移中）',
      kind: 'external-subscriber',
      scope: 'cross-organization',
      intent: 'read-only',
      refreshState: 'not-collected',
      lastSyncedAt: null,
      refreshReason: '订阅清单未采集：远端订阅关系未导出。',
      subscribers: [],
      subscriberCount: 0,
      activeSubscriberCount: 0,
      note: '未采集不等于没有外部订阅者。',
      evidence,
    },
    {
      id: 'share-payment-marketplace',
      name: '财务清结算 Marketplace Listing',
      kind: 'marketplace',
      scope: 'cross-organization',
      intent: 'read-only',
      refreshState: 'failed',
      lastSyncedAt: '2026-11-30T15:18:00Z',
      refreshReason: 'Marketplace Listing 刷新失败：外部 API 返回 502。',
      subscribers: [
        { id: 'sub-1', accountId: 'org-finance-audit-21', displayName: '外部审计机构', status: 'active', subscribedAt: '2026-09-04T00:00:00Z', note: '' },
      ],
      subscriberCount: 1,
      activeSubscriberCount: 1,
      note: '刷新失败不等于订阅已中断。',
      evidence,
    },
  ];
}

function risks(): RiskAsset[] {
  return [
    {
      assetId: 'events',
      assetName: 'user_events',
      namespace: 'lakeview.dwd',
      owner: '',
      ownerSource: '使用与共享登记 · 责任人未登记',
      ownerMissing: true,
      ownerNote: '使用与共享登记缺少责任人；目录业务负责人为陈然。',
      hasQualityRules: false,
      qualityRuleCount: 0,
      enabledQualityRuleCount: 0,
      lastReadAt: '2026-12-03T14:00:00Z',
      idleDays: 0,
      longUnused: false,
      unusedThresholdDays: 30,
      thresholdNote: '长期无读取阈值 30 天。',
      sharingObjectCount: 1,
      activeSubscriberCount: 2,
      deprecated: false,
      unconfirmedConsumerCount: 0,
      risks: ['no-owner', 'no-quality-rules'],
      severity: 'high',
      note: '风险分 5。',
      evidence,
    },
    {
      assetId: 'inventory',
      assetName: 'inventory_snapshot',
      namespace: 'lakeview.dwd',
      owner: '周航',
      ownerSource: '数据产品目录 · Owner',
      ownerMissing: false,
      ownerNote: '',
      hasQualityRules: true,
      qualityRuleCount: 3,
      enabledQualityRuleCount: 0,
      lastReadAt: '2026-10-03T15:18:00Z',
      idleDays: 61,
      longUnused: true,
      unusedThresholdDays: 30,
      thresholdNote: '长期无读取阈值 30 天。',
      sharingObjectCount: 1,
      activeSubscriberCount: 1,
      deprecated: false,
      unconfirmedConsumerCount: 0,
      risks: ['long-unused'],
      severity: 'medium',
      note: '风险分 3。',
      evidence,
    },
  ];
}

test('使用与共享页签覆盖热度、趋势、消费者、上下游、共享与弃用，并提供等价表格', () => {
  const html = renderToStaticMarkup(createElement(AssetUsageView, {
    assetId: 'customer',
    assetName: 'customer_360',
    usage: usageModel(),
    state: 'collected',
    reason: '',
    evidence,
    sharing: sharingObjects(),
    sharingState: 'collected',
    sharingReason: '',
    sharingEvidence: evidence,
    onRetry: () => {},
  }));
  assert.match(html, /aria-label="customer_360 使用与共享"/);
  for (const heading of ['使用热度摘要', '查询趋势', '高峰时段', '高频消费者', '上下游依赖', '共享清单', '弃用流程']) {
    assert.match(html, new RegExp(`<h3>${heading}</h3>`), `${heading} 区块必须存在`);
  }
  // 图表等价数据表与表格语义。
  assert.match(html, /趋势等价数据表/);
  assert.match(html, /高峰时段等价数据表/);
  assert.ok((html.match(/<caption>/g) ?? []).length >= 5, '每个数据表都必须有 caption');
  assert.ok((html.match(/scope="col"/g) ?? []).length >= 15, '表头必须带 scope=col');
  // 五类消费者。
  for (const label of ['用户', '角色', '查询', '仪表盘', '应用']) {
    assert.match(html, new RegExp(`>${label}<`), `消费者类型 ${label} 必须出现`);
  }
  assert.match(html, /结果规模未采集/);
  // 上下游与团队。
  assert.match(html, /客户 360 日快照存储过程/);
  assert.match(html, /客户数据域/);
  assert.match(html, /另有 1 个权限受限下游/);
  // 共享：三种状态、订阅者账户、失败原因与只读意图提示。
  assert.match(html, /外部订阅/);
  assert.match(html, /刷新失败/);
  assert.match(html, /订阅者清单未采集/);
  assert.match(html, /org-finance-audit-21/);
  assert.match(html, /只读意图不等于远端已强制只读/);
  // 弃用：状态、未确认数量、替代资产、仅建议未执行与入口按钮。
  assert.match(html, /等待消费者确认/);
  assert.match(html, /2 \/ 5 已确认/);
  assert.match(html, /3 名消费者未确认/);
  assert.match(html, /customer_360_v2/);
  assert.match(html, /仅建议，未执行/);
  assert.match(html, />通知消费者</);
  assert.match(html, />申请弃用</);
  assert.match(html, /不会发送任何真实通知/);
  // 每块证据。
  assert.ok((html.match(/evidence-badge/g) ?? []).length >= 5, '每个区块都必须展示证据徽标');
  assert.ok((html.match(/evidence-detail/g) ?? []).length >= 5, '每个区块都必须可展开证据详情');
});

test('使用与共享未采集时只显示数据状态，不伪造 0 次访问或 0 个消费者', () => {
  const html = renderToStaticMarkup(createElement(AssetUsageView, {
    assetId: 'orders',
    assetName: 'fact_orders',
    usage: null,
    state: 'not-collected',
    reason: '使用热度演示域未初始化',
    evidence,
    sharing: null,
    sharingState: 'not-collected',
    sharingReason: '共享数据未采集',
    sharingEvidence: null,
    onRetry: () => {},
  }));
  assert.match(html, /data-state-panel/);
  assert.match(html, /使用热度演示域未初始化/);
  assert.doesNotMatch(html, /0 次查询/);
  assert.doesNotMatch(html, /0 名独立用户/);
});

test('目录风险区块展示风险类型、等级与入口；未采集不显示 0 张风险资产', () => {
  const baseProps = {
    riskOnly: false,
    onToggleRiskOnly: () => {},
    onOpenUsage: () => {},
    onRetry: () => {},
  };
  const collected = renderToStaticMarkup(createElement(RiskAssetsView, {
    ...baseProps,
    risks: risks(),
    state: 'collected',
    reason: '',
    evidence,
  }));
  assert.match(collected, /aria-label="风险资产"/);
  assert.match(collected, /2 张风险资产/);
  assert.match(collected, /多重风险（2 项）/);
  assert.match(collected, /高风险/);
  assert.match(collected, /中风险/);
  assert.match(collected, /使用与共享/);
  assert.match(collected, /长期无读取阈值：30 天/);
  assert.match(collected, /风险等级由使用与共享页签的风险评分规则判定/);
  assert.match(collected, /使用与共享登记缺少责任人/);

  const notCollected = renderToStaticMarkup(createElement(RiskAssetsView, {
    ...baseProps,
    risks: null,
    state: 'not-collected',
    reason: '风险资产未采集',
    evidence: null,
  }));
  assert.match(notCollected, /风险资产未采集/);
  assert.doesNotMatch(notCollected, /0 张风险资产/);

  const empty = renderToStaticMarkup(createElement(RiskAssetsView, {
    ...baseProps,
    risks: [],
    state: 'empty',
    reason: '',
    evidence,
  }));
  assert.doesNotMatch(empty, /0 张风险资产/);
  assert.match(empty, /这不等于所有资产都安全/);
});

test('弃用申请对话框展示影响范围与只登记不执行的安全边界', () => {
  const html = renderToStaticMarkup(createElement(DeprecationDialogView, {
    assetId: 'customer',
    assetName: 'customer_360',
    usage: usageModel(),
    sharing: sharingObjects(),
    defaultAction: 'notify-consumers',
    onClose: () => {},
  }));
  assert.match(html, /aria-label="弃用申请 · customer_360"/);
  assert.match(html, /不会发送任何真实通知/);
  assert.match(html, /只登记 · 不执行/);
  assert.match(html, /5 名（3 未确认）/);
  assert.match(html, /2 个资产/);
  assert.match(html, /2 个 · 1 个活跃订阅者/);
  assert.match(html, /申请登记不会改变共享对象、订阅者或弃用状态/);
  assert.match(html, /name="deprecation-request-action"/);
  assert.match(html, /aria-label="弃用申请原因"/);
});
