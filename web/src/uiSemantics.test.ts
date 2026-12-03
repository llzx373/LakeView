import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { Asset, AssetQuality, AssetSchema, GeneratorConfig, ImpactAnalysis, LineageGraph, QualityAssetSummary, SchemaVersion, Service, Snapshot } from './types';

const demoQualityEvidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置质量演示数据',
  window: '质量页签语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

const qualitySummary = (score = 100): QualityAssetSummary => ({
  scoreState: 'calculated',
  score,
  ruleCount: 6,
  failedRuleCount: 0,
  warningRuleCount: 0,
  openIncidentCount: 0,
  isEstimate: true,
  evidence: demoQualityEvidence,
});

const missingQuality: QualityAssetSummary = {
  scoreState: 'not-collected',
  score: null,
  ruleCount: 0,
  failedRuleCount: 0,
  warningRuleCount: 0,
  openIncidentCount: 0,
  isEstimate: false,
  evidence: demoQualityEvidence,
};

let server: ViteDevServer;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
});

after(async () => {
  await server.close();
});

const service: Service = {
  id: 'flink',
  name: 'Apache Flink',
  role: 'STREAM COMPUTE',
  description: '实时计算引擎',
  version: '2.3.0',
  status: 'healthy',
  cpu: 42,
  memory: 55,
  latency: 12,
  nodes: 3,
  healthyNodes: 3,
  endpoint: 'jobmanager:8081',
  url: 'http://localhost:8081',
};

test('链路创建器使用原生模态对话框', async () => {
  const { default: PipelineBuilder } = await server.ssrLoadModule('/src/components/PipelineBuilder.tsx');
  const html = renderToStaticMarkup(createElement(PipelineBuilder, { onClose: () => {}, onSubmit: async () => {} }));
  assert.match(html, /<dialog[^>]*aria-modal="true"[^>]*aria-label="创建同步链路"/);
  assert.doesNotMatch(html, /role="dialog"/);
  assert.match(html, /aria-label="关闭链路创建"/);
  assert.match(html, /检查并创建/);
  assert.match(html, />继续</);
  assert.doesNotMatch(html, /构筑|校准并启动/);
});

test('服务抽屉提供原生模态语义和可读名称', async () => {
  const { ServiceDrawer } = await server.ssrLoadModule('/src/components/Overlays.tsx');
  const html = renderToStaticMarkup(createElement(ServiceDrawer, { service, onClose: () => {}, onNavigate: () => {} }));
  assert.match(html, /<dialog[^>]*aria-label="Apache Flink 服务详情"/);
  assert.match(html, /aria-label="关闭服务详情"/);
});

test('通用趋势图提供键盘语义和真实数据表', async () => {
  const { AreaChart } = await server.ssrLoadModule('/src/components/Charts.tsx');
  const html = renderToStaticMarkup(createElement(AreaChart, { values: [2, 5, 3], secondary: [1, 3, 2], labels: ['10:00', '10:15', '10:30'], unit: 'ms' }));
  assert.match(html, /role="img"[^>]*aria-label="数据趋势，3 个采样/);
  assert.match(html, /tabindex="0"/);
  assert.match(html, /<summary>查看数据表<\/summary>/);
  assert.match(html, /aria-label="趋势图数据表"/);
  assert.match(html, /<th>基线 \(ms\)<\/th>/);
  assert.equal((html.match(/<tr>/g) ?? []).length, 4);
});

test('Toast 按结果类型提供状态或警告语义', async () => {
  const { Toast } = await server.ssrLoadModule('/src/components/Overlays.tsx');
  const success = renderToStaticMarkup(createElement(Toast, { title: '已保存', detail: '更改已应用', tone: 'success', onClose: () => {} }));
  const error = renderToStaticMarkup(createElement(Toast, { title: '未执行', detail: '连接中断', tone: 'error', onClose: () => {} }));
  assert.match(success, /role="status"[^>]*aria-live="polite"/);
  assert.match(error, /class="toast error"[^>]*role="alert"[^>]*aria-live="assertive"/);
  assert.match(error, /lucide-circle-alert/);
});

test('主导航和账户控件暴露当前位置与展开状态', async () => {
  const [{ Header }, { ThemeProvider }] = await Promise.all([
    server.ssrLoadModule('/src/components/Shell.tsx'),
    server.ssrLoadModule('/src/theme/ThemeProvider.tsx'),
  ]);
  const previousWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { localStorage: { getItem: () => null, setItem: () => {} } },
  });
  try {
    const html = renderToStaticMarkup(createElement(ThemeProvider, null, createElement(Header, { page: 'assets', onNavigate: () => {}, onCommand: () => {}, connection: 'connected', events: [] })));
    assert.match(html, /aria-label="账户与外观设置"[^>]*aria-expanded="false"[^>]*aria-controls="profile-popover"/);
    assert.match(html, /aria-label="通知"[^>]*aria-expanded="false"[^>]*aria-controls="notification-popover"/);
    assert.match(html, /class="nav-item active"[^>]*aria-current="page"[^>]*>.*湖仓资产/);
    assert.match(html, /href="\?page=assets"[^>]*class="nav-item active"/);
  } finally {
    if (previousWindow) Object.defineProperty(globalThis, 'window', previousWindow);
    else Reflect.deleteProperty(globalThis, 'window');
  }
});

test('生成器场景和故障状态使用可切换按钮语义', async () => {
  const { default: GeneratorControl } = await server.ssrLoadModule('/src/components/GeneratorControl.tsx');
  const config: GeneratorConfig = { enabled: true, scenario: 'normal', traffic: 1, volatility: 0.14, faults: [] };
  const html = renderToStaticMarkup(createElement(GeneratorControl, { config, pipelines: [], onConfig: async () => {}, onScenario: async () => {}, onFault: async () => {}, onClearFaults: async () => {} }));
  assert.match(html, /aria-pressed="true"[^>]*class="active"[^>]*>.*平稳基线/);
  assert.equal((html.match(/aria-pressed="true"/g) ?? []).length, 4);
  assert.equal((html.match(/aria-pressed="false"/g) ?? []).length, 13);
});

test('资产概览保留可展开的快照信息控件', async () => {
  const { AssetOverview } = await server.ssrLoadModule('/src/components/asset/AssetOverview.tsx');
  const asset = { id: 'orders', name: 'fact_orders', namespace: 'lakeview.ods', format: 'ICEBERG v2', rows: '18.42 亿', size: '428.6 TB', snapshots: 1284, freshness: '4 秒前', owner: 'ods', quality: qualitySummary(100) } as Asset;
  const html = renderToStaticMarkup(createElement(AssetOverview, { asset, profile: null, state: 'not-collected', reason: '尚未发起请求' }));
  assert.match(html, /aria-label="查看当前快照信息"[^>]*aria-expanded="false"[^>]*aria-controls="asset-snapshot-info"/);
  assert.match(html, /aria-label="资产画像：未采集"/);
  assert.match(html, /aria-label="字段说明摘要：未采集"/);
  assert.match(html, /aria-label="快照活跃度：未采集"/);
});

test('资产概览展示资产模型自己的 Schema、快照与格式来源', async () => {
  const { AssetOverview } = await server.ssrLoadModule('/src/components/asset/AssetOverview.tsx');
  const asset = {
    id: 'events',
    name: 'user_events',
    namespace: 'lakeview.dwd',
    format: 'ICEBERG v2',
    rows: '96.18 亿',
    size: '816.2 TB',
    snapshots: 3286,
    freshness: '2 秒前',
    owner: '用户增长域',
    quality: qualitySummary(100),
    schemaVersion: 'v23',
    schemaFields: [
      { name: 'event_id', type: 'STRING', nullable: false, comment: '事件主键' },
      { name: 'page_url', type: 'STRING', nullable: true },
    ],
    currentSnapshotId: '903118472',
    snapshotCommittedAt: '2026-12-03T06:00:02Z',
    compression: 'GZIP',
    fileFormat: 'ORC',
    maintenanceStatus: 'COMPACTION_PENDING',
    snapshotActivity: [24, 31, 52],
    evidence: { origin: 'demo', observedAt: null, source: '内置演示目录', window: '控制面启动时加载的静态演示目录', isEstimate: true },
  } as Asset;
  const html = renderToStaticMarkup(createElement(AssetOverview, { asset, profile: null, state: 'not-collected', reason: '尚未发起请求' }));
  assert.match(html, /user_events/);
  assert.match(html, /Schema 版本/);
  assert.match(html, />v23</);
  assert.match(html, /event_id/);
  assert.match(html, />STRING</);
  assert.match(html, />903118472</);
  assert.match(html, /ORC/);
  assert.match(html, /GZIP/);
  assert.match(html, /COMPACTION_PENDING/);
  assert.match(html, /DEMO · 演示数据/);
  assert.match(html, /aria-label="证据来源：DEMO · 演示数据"/);
  assert.match(html, /aria-label="快照活跃度，共 3 个窗口：24、31、52"/);
  assert.match(html, /aria-label="查看当前快照信息"[^>]*aria-expanded="false"[^>]*aria-controls="asset-snapshot-info"/);
  assert.match(html, /生成时间旅行查询/);
  assert.doesNotMatch(html, /ACID VERIFIED/);
  assert.doesNotMatch(html, /841902761/);
  assert.doesNotMatch(html, /order_id|customer_id|payload/);
  assert.doesNotMatch(html, /PARQUET|ZSTD|OPTIMIZED/);
});

test('旧资产缺少目录元数据时只显示未采集，不回退到固定 Schema', async () => {
  const { AssetOverview } = await server.ssrLoadModule('/src/components/asset/AssetOverview.tsx');
  const asset = { id: 'legacy', name: 'legacy_table', namespace: 'lakeview.ods', format: 'ICEBERG v2', rows: '1.00 万', size: '1 TB', snapshots: 0, freshness: '未采集', owner: 'ods', quality: missingQuality } as Asset;
  const html = renderToStaticMarkup(createElement(AssetOverview, { asset, profile: null, state: 'not-collected', reason: '尚未发起请求' }));
  assert.match(html, /aria-label="字段说明摘要：未采集"/);
  assert.match(html, /aria-label="快照活跃度：未采集"/);
  assert.match(html, /未采集/);
  assert.match(html, /aria-label="证据来源：来源未标注"/);
  assert.doesNotMatch(html, /order_id|event_time|customer_id|payload/);
  assert.doesNotMatch(html, /PARQUET|ZSTD|OPTIMIZED/);
});

test('资产页不再使用静态验证标签与固定目录字段', () => {
  const sourceDirectory = fileURLToPath(new URL('.', import.meta.url));
  const pages = readFileSync(join(sourceDirectory, 'components/Pages.tsx'), 'utf8');
  const workspace = readFileSync(join(sourceDirectory, 'components/asset/AssetWorkspace.tsx'), 'utf8');
  const overview = readFileSync(join(sourceDirectory, 'components/asset/AssetOverview.tsx'), 'utf8');
  assert.doesNotMatch(pages, /ACID VERIFIED/);
  assert.doesNotMatch(pages, /ICEBERG V2/);
  assert.doesNotMatch(pages, /841902761/);
  assert.doesNotMatch(pages, /\[38, 62, 47, 78, 52, 88, 68, 94\]/);
  assert.doesNotMatch(pages, /order_id|event_time|customer_id/);
  assert.doesNotMatch(pages, /AssetInspector/);
  assert.match(pages, /AssetWorkspace/);
  assert.match(pages, /resolveAssetSelection/);
  assert.match(pages, /summarizeFormatCoverage/);
  assert.match(workspace, /<Tabs items=\{tabs\}/);
  assert.match(workspace, /<EvidenceBadge evidence=\{asset\.evidence\}/);
  assert.match(overview, /alignSampleColumns/);
  assert.doesNotMatch(overview, /ACID VERIFIED|ICEBERG V2/);
});

test('资产页按 URL 恢复选中资产，返回目录后回到列表', async () => {
  const { AssetsPage } = await server.ssrLoadModule('/src/components/Pages.tsx');
  const baseAsset = { namespace: 'lakeview.dwd', format: 'ICEBERG v2', rows: '1.00 亿', size: '10 TB', snapshots: 12, freshness: '4 秒前', owner: '数据域', quality: qualitySummary(100) };
  const snapshot = {
    assets: [
      { ...baseAsset, id: 'orders', name: 'fact_orders' },
      {
        ...baseAsset,
        id: 'events',
        name: 'user_events',
        evidence: { origin: 'demo', observedAt: null, source: '内置演示目录', window: '静态演示目录', isEstimate: true },
      },
    ],
  } as unknown as Snapshot;
  const render = (selectedAssetId?: string) => renderToStaticMarkup(createElement(AssetsPage, { snapshot, selectedAssetId, onSelectAsset: () => {}, onRefresh: () => {} }));
  const workspace = render('events');
  assert.match(workspace, /aria-label="user_events 资产工作区"/);
  assert.match(workspace, /aria-label="资产路径"/);
  assert.match(workspace, /aria-label="返回湖仓资产目录"/);
  assert.match(workspace, /aria-label="资产页签"/);
  assert.doesNotMatch(workspace, /aria-label="fact_orders 资产工作区"/);
  assert.doesNotMatch(workspace, /格式覆盖：/);
  const catalog = render();
  assert.match(catalog, /格式覆盖：2 \/ 2 张表声明为 ICEBERG v2/);
  assert.match(catalog, /aria-label="搜索湖仓资产"/);
  assert.doesNotMatch(catalog, /资产工作区/);
  assert.doesNotMatch(render(''), /资产工作区/);
  assert.doesNotMatch(render('missing'), /资产工作区/);
});

test('资产工作区只展示已实现且当前可用的页签，不留空导航', async () => {
  const { AssetWorkspace } = await server.ssrLoadModule('/src/components/asset/AssetWorkspace.tsx');
  const baseAsset = { id: 'orders', name: 'fact_orders', namespace: 'lakeview.ods', format: 'ICEBERG v2', rows: '18.42 亿', size: '428.6 TB', snapshots: 1284, freshness: '4 秒前', owner: 'ods', quality: qualitySummary(100) } as Asset;
  const withoutSchema = renderToStaticMarkup(createElement(AssetWorkspace, { asset: baseAsset, onBack: () => {}, onRefresh: () => {} }));
  assert.equal((withoutSchema.match(/role="tab"/g) ?? []).length, 1, '没有 Schema 数据时不应出现 Schema 空页签');
  assert.doesNotMatch(withoutSchema, />Schema</);
  assert.match(withoutSchema, /role="tablist" aria-label="资产页签"/);
  assert.match(withoutSchema, /id="asset-orders-tab-overview"[^>]*aria-controls="asset-orders-panel-overview"[^>]*aria-selected="true"/);

  const withSchema = { ...baseAsset, schemaVersion: 'v18', schemaFields: [{ name: 'order_id', type: 'LONG', nullable: false }, { name: 'warehouse_id', type: 'LONG', nullable: true }] } as Asset;
  const html = renderToStaticMarkup(createElement(AssetWorkspace, { asset: withSchema, onBack: () => {}, onRefresh: () => {} }));
  assert.equal((html.match(/role="tab"/g) ?? []).length, 2);
  assert.match(html, /id="asset-orders-tab-schema"[^>]*aria-controls="asset-orders-panel-schema"[^>]*aria-selected="false"/);
  assert.match(html, />Schema</);
  assert.match(html, /id="asset-orders-panel-schema"[^>]*hidden/);
  assert.match(html, /湖仓资产/);
  assert.match(html, /aria-label="返回湖仓资产目录"/);
  assert.match(html, /fact_orders/);
  assert.match(html, /aria-label="查看当前快照信息"/);
  for (const label of ['质量', '血缘', '快照与维护', '权限与访问', '使用与共享', '语义']) {
    assert.doesNotMatch(html, new RegExp(`>${label}<`), `${label} 不应作为空页签出现`);
  }
});

test('血缘页签提供 SVG 替代文本、等价清单与遮罩降级', async () => {
  const { AssetLineage } = await server.ssrLoadModule('/src/components/asset/AssetLineage.tsx');
  const evidence = { origin: 'demo', observedAt: null, source: '内置演示血缘图', window: '血缘页签 · 测试窗口', isEstimate: true, retention: '仅在演示环境有效' } as const;
  const graph = {
    root: { nodeId: 'orders', assetId: 'orders', level: 'table', direction: 'both', depth: 2 },
    nodes: [
      { id: 'orders', kind: 'table', name: 'fact_orders', namespace: 'lakeview.ods', assetId: 'orders', owner: '交易数据域', visibility: 'visible', hiddenChildren: 0, external: false, lastActivityAt: null, lastWriteTask: 'pl-orders', lastReadQuery: 'q-orders-daily', sensitiveTags: ['核心资产'], evidence },
      { id: 'masked-model', kind: 'model', name: '真实模型名', namespace: '', assetId: '', owner: '', visibility: 'masked', maskReason: '无权限查看该数据域', hiddenChildren: 3, external: false, lastWriteTask: '', lastReadQuery: '', sensitiveTags: [], evidence },
    ],
    edges: [
      { fromNodeId: 'orders', toNodeId: 'masked-model', level: 'table', fromColumns: [], toColumns: [], producedBy: 'query', producerId: 'q-restricted', sqlText: '', firstSeenAt: null, lastSeenAt: null, evidence },
    ],
    unsupported: [{ nodeId: 'masked-model', kind: 'permission-masked', reason: '无权限查看该数据域', hiddenChildren: 3 }],
    evidence,
  } as unknown as LineageGraph;
  const impact = {
    assetId: 'orders',
    level: 'table',
    consumers: [
      { nodeId: 'masked-model', kind: 'model', name: '真实模型名', namespace: '', owner: '', distance: 1, masked: true, maskReason: '无权限查看该数据域', hiddenChildren: 3, external: false, requiresNotification: false },
    ],
    impactedCount: 1,
    visibleCount: 0,
    maskedCount: 1,
    notifiableConsumerCount: 0,
    maskedHiddenChildren: 3,
    maxDistance: 1,
    recommendations: [{ id: 'r1', title: '申请访问审批', detail: '取得授权后再评估完整影响。', requiresApproval: true, executed: false }],
    note: '仅建议，未执行任何动作。',
    evidence,
  } as unknown as ImpactAnalysis;
  const html = renderToStaticMarkup(createElement(AssetLineage, {
    assetName: 'fact_orders',
    assetId: 'orders',
    columns: ['customer_id'],
    query: { direction: 'both', depth: 2, column: '' },
    onQueryChange: () => {},
    graph,
    graphState: 'collected',
    graphReason: '',
    graphEvidence: evidence,
    impact,
    impactState: 'collected',
    impactReason: '',
    impactEvidence: evidence,
  }));
  assert.match(html, /role="img"[^>]*aria-label="[^"]*血缘图/);
  assert.match(html, /等价节点清单/);
  assert.match(html, /等价边清单/);
  assert.match(html, /权限受限节点/);
  assert.match(html, /隐藏下游 3 个/);
  assert.match(html, /仅建议，未执行/);
  assert.match(html, /aria-label="血缘查询控件"/);
  assert.match(html, /aria-pressed="true"[^>]*>双向/);
  assert.doesNotMatch(html, /真实模型名/);
});

test('资产概览按 5.1.1 分组展示画像、查询示例与可访问样本表', async () => {
  const { AssetOverview } = await server.ssrLoadModule('/src/components/asset/AssetOverview.tsx');
  const evidence = { origin: 'demo', observedAt: null, source: '内置演示目录', window: '资产画像 · 测试窗口', isEstimate: true, retention: '仅在演示环境有效' };
  const asset = {
    id: 'orders',
    name: 'fact_orders',
    namespace: 'lakeview.ods',
    format: 'ICEBERG v2',
    rows: '18.42 亿',
    size: '428.6 TB',
    snapshots: 1284,
    freshness: '4 秒前',
    owner: '交易数据域',
    quality: qualitySummary(100),
    schemaVersion: 'v18',
    schemaFields: [
      { name: 'order_id', type: 'LONG', nullable: false },
      { name: 'warehouse_id', type: 'LONG', nullable: true },
    ],
    currentSnapshotId: '841902761',
    snapshotCommittedAt: '2026-12-03T06:00:00Z',
    compression: 'ZSTD',
    fileFormat: 'PARQUET',
    maintenanceStatus: 'OPTIMIZED',
    snapshotActivity: [42, 58],
    evidence,
  } as Asset;
  const product = {
    id: 'dp-trade-orders',
    businessName: '交易订单全集',
    businessDescription: '订单主数据',
    domain: '交易',
    subdomain: '订单与履约',
    owner: '李明',
    steward: '王雪',
    technicalContact: '订单链路值班组',
    certification: 'certified',
    businessTags: ['订单'],
    governanceTags: ['核心资产'],
    project: 'lakeview-trade',
    environment: 'production',
    costCenter: 'CC-1042',
    service: '交易订单实时入湖',
    consumers: ['经营分析看板'],
    serviceLevel: 'SLA 99.9%',
    complianceLevel: '内部受控',
    retention: '7 年',
    deprecatedAt: null,
    replacementAssetId: '',
    evidence,
  };
  const profile = {
    assetId: 'orders',
    tableType: 'managed',
    businessDescription: '订单主数据',
    createdAt: '2026-12-03T12:00:00',
    updatedAt: '2026-12-03T14:58:02',
    lastChangedBy: '李明',
    changeReason: '新增 warehouse_id',
    retention: '7 年 · 财务审计要求',
    complianceLevel: '内部受控',
    deprecation: { deprecatedAt: null, replacementAssetId: '', reason: '', evidence },
    usageNotes: '按 event_time 聚合，payload 需要展开。',
    queryExample: { title: '按履约仓统计', sql: 'SELECT 1;', evidence },
    fieldGuide: { summary: '2 个字段', fieldCount: 2, detailTab: 'schema', evidence },
    sample: { columns: ['order_id', 'warehouse_id'], rows: [['10004711', '17']], truncated: true, note: '仅少量演示行', evidence },
    productId: 'dp-trade-orders',
    dataProduct: product,
    evidence,
  };
  const html = renderToStaticMarkup(createElement(AssetOverview, { asset, profile, state: 'collected', reason: '' }));
  for (const heading of ['数据产品与责任', '认证与生命周期', '治理属性', '服务与消费者', '变更信息', '使用说明与查询示例', '数据样本', '字段说明摘要', '当前快照与文件']) {
    assert.match(html, new RegExp(`<h2[^>]*>${heading}</h2>`), `缺少分组：${heading}`);
  }
  assert.match(html, /交易订单全集/);
  assert.match(html, /李明/);
  assert.match(html, /王雪/);
  assert.match(html, /已认证 · 生产可用/);
  assert.match(html, /共 1 个消费者：经营分析看板/);
  assert.match(html, /aria-label="下游消费者"/);
  assert.match(html, /2026-12-03 12:00/);
  assert.match(html, /2026-12-03 14:58/);
  assert.match(html, /aria-label="查询示例：按履约仓统计"/);
  assert.match(html, /<pre><code>SELECT 1;<\/code><\/pre>/);
  assert.match(html, /aria-label="数据样本表容器"/);
  assert.match(html, /<table class="asset-sample-table">/);
  assert.match(html, /<caption>数据样本/);
  assert.match(html, /order_id<small>LONG<\/small>/);
  assert.match(html, /10004711/);
  assert.match(html, /aria-label="fact_orders 字段名与类型"/);
  assert.match(html, /该资产尚未采集到可用的 Schema 明细，无法进入完整字段视图/);
  assert.doesNotMatch(html, /打开 Schema 页签/);
  assert.match(html, /DEMO · 演示数据/);
  assert.match(html, /aria-label="证据来源：DEMO · 演示数据"/);
  const withSchemaEntry = renderToStaticMarkup(createElement(AssetOverview, { asset, profile, state: 'collected', reason: '', onOpenSchema: () => {} }));
  assert.match(withSchemaEntry, /<button type="button" class="asset-schema-entry">.*打开 Schema 页签，查看完整字段、约束、分区与数据契约/);
  assert.match(withSchemaEntry, /<button type="button" class="asset-schema-entry">/);
});

test('资产画像请求失败时显示对应空状态而不是假数据', async () => {
  const { AssetOverview } = await server.ssrLoadModule('/src/components/asset/AssetOverview.tsx');
  const asset = { id: 'missing', name: 'unknown_table', namespace: 'lakeview.ods', format: '', rows: '未采集', size: '未采集', snapshots: 0, freshness: '未采集', owner: '', quality: missingQuality } as Asset;
  const denied = renderToStaticMarkup(createElement(AssetOverview, { asset, profile: null, state: 'permission-denied', reason: '当前身份无权读取该数据（HTTP 403）' }));
  assert.match(denied, /aria-label="资产画像：权限受限"/);
  assert.match(denied, /当前身份无权读取该数据（HTTP 403）/);
  assert.doesNotMatch(denied, /数据产品与责任/);
  const missing = renderToStaticMarkup(createElement(AssetOverview, { asset, profile: null, state: 'not-connected', reason: '当前目录中不存在该资产', onRetry: () => {} }));
  assert.match(missing, /aria-label="资产画像：未接入"/);
  assert.match(missing, /重新加载画像/);
  assert.match(missing, /aria-label="字段说明摘要：未采集"/);
});

test('命令面板将输入框、活动选项和结果列表关联起来', async () => {
  const [{ CommandPalette }, { ThemeProvider }] = await Promise.all([
    server.ssrLoadModule('/src/components/Overlays.tsx'),
    server.ssrLoadModule('/src/theme/ThemeProvider.tsx'),
  ]);
  const snapshot = { services: [service], pipelines: [], assets: [], events: [] } as unknown as Snapshot;
  const previousWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { localStorage: { getItem: () => null, setItem: () => {} } },
  });
  try {
    const html = renderToStaticMarkup(createElement(ThemeProvider, null, createElement(CommandPalette, { snapshot, onClose: () => {}, onNavigate: () => {}, onPipeline: () => {}, onAsset: () => {}, onService: () => {} })));
    assert.match(html, /role="combobox"[^>]*aria-controls="command-results"[^>]*aria-autocomplete="list"[^>]*aria-activedescendant="command-option-0"/);
    assert.match(html, /id="command-results"[^>]*role="listbox"/);
    assert.match(html, /id="command-option-0"[^>]*role="option"[^>]*aria-selected="true"/);
    assert.equal((html.match(/role="option"/g) ?? []).length, 7);
    assert.match(html, /aria-live="polite"[^>]*aria-atomic="true">7 RESULTS/);
    assert.match(html, /连接与联邦/);
  } finally {
    if (previousWindow) Object.defineProperty(globalThis, 'window', previousWindow);
    else Reflect.deleteProperty(globalThis, 'window');
  }
});

test('异常透镜提供窗口选择、前序基线和可复核数据表', async () => {
  const { default: AnomalyLens } = await server.ssrLoadModule('/src/components/AnomalyLens.tsx');
  const samples = [10, 20, 30, 40, 60, 80].map((value, index) => ({ throughput: value, latency: value * 2, timestamp: new Date(Date.UTC(2026, 11, 2, 0, 0, index * 2)).toISOString(), status: 'running' as const }));
  const html = renderToStaticMarkup(createElement(AnomalyLens, { pipelineName: '订单实时入湖', samples }));
  assert.match(html, /aria-label="订单实时入湖吞吐窗口选择图/);
  assert.match(html, /aria-label="异常透镜选择起点"/);
  assert.match(html, /aria-label="异常透镜选择终点"/);
  assert.match(html, /前序基线均值/);
  assert.match(html, /非机器学习异常检测/);
  assert.match(html, /aria-label="订单实时入湖异常透镜样本表"/);
});

test('资源清单区分集群指标与未接入的节点资源', async () => {
  const { default: RuntimeInventory } = await server.ssrLoadModule('/src/components/RuntimeInventory.tsx');
  const html = renderToStaticMarkup(createElement(RuntimeInventory, { services: [service], pipelines: [], selectedServiceId: 'flink', selectedNodeId: 'flink-0', onSelectService: () => {}, onSelectNode: () => {} }));
  assert.match(html, /<table class="runtime-inventory-table">/);
  assert.match(html, /aria-label="flink-jobmanager，JobManager，在线，节点资源未接入"/);
  assert.match(html, /节点级 CPU、内存和延迟未接入/);
  assert.doesNotMatch(html, /flink-jobmanager[^<]*42%/);
});

test('状态栏只保留运行上下文、连接状态、同步时间和命令入口', async () => {
  const { StatusBar } = await server.ssrLoadModule('/src/components/Shell.tsx');
  const html = renderToStaticMarkup(createElement(StatusBar, { connection: 'connected', runtime: 'TEST DATA STREAM', lastUpdated: new Date(2026, 0, 1, 12, 34, 56), onCommand: () => {} }));
  assert.match(html, /TEST DATA STREAM/);
  assert.match(html, /遥测通道已建立/);
  assert.match(html, /LAST SYNC/);
  assert.match(html, /12:34:56/);
  assert.doesNotMatch(html, /BUILD 2026|WEBGL 2\.0|EVENT STREAM \/ SSE/);
});

test('证据徽章、证据详情与容量三分提供可访问语义', async () => {
  const { CapacitySplit, DataStatePanel, EvidenceBadge, EvidenceDetail } = await server.ssrLoadModule('/src/components/Evidence.tsx');
  const now = new Date('2026-12-03T12:00:00Z');
  const evidence = {
    origin: 'runtime',
    observedAt: '2026-12-03T11:59:30Z',
    source: 'podman stats',
    window: '最近一次 podman stats 快照',
    unit: 'MiB',
    isEstimate: false,
    retention: '仅最近一次采样',
  };
  const capacity = {
    configured: { value: 12524, unit: 'MiB', evidence: { origin: 'configuration', source: 'deploy/start.sh', window: '静态声明', isEstimate: false } },
    observed: null,
    simulated: { value: 512, unit: 'MiB', evidence: { origin: 'simulation', source: 'monitor-generator', window: '2 秒采样窗口', isEstimate: true } },
  };
  const html = renderToStaticMarkup(createElement('div', null, [
    createElement(EvidenceBadge, { evidence, key: 'badge' }),
    createElement(EvidenceDetail, { evidence, now, key: 'detail' }),
    createElement(DataStatePanel, { state: 'permission-denied', key: 'state' }),
    createElement(CapacitySplit, { capacity, now, key: 'capacity' }),
  ]));
  assert.match(html, /class="evidence-badge runtime compact" title="RUNTIME · 运行时采集[^"]*" role="img" aria-label="证据来源：RUNTIME · 运行时采集"/);
  assert.match(html, /<summary aria-label="证据详情：RUNTIME · 运行时采集[^"]*">证据详情<\/summary>/);
  assert.match(html, /<dl class="evidence-detail-grid">/);
  assert.match(html, /<dt>采集来源<\/dt><dd>podman stats<\/dd>/);
  assert.match(html, /<dt>是否估算<\/dt><dd>否<\/dd>/);
  assert.match(html, /role="note" aria-label="数据状态：权限受限"/);
  assert.match(html, /权限受限/);
  assert.match(html, /aria-label="集群容量口径"/);
  assert.match(html, /<dt>配置<\/dt>.*<dt>观测<\/dt>.*<dt>模拟<\/dt>/s);
  assert.match(html, /12,524 MiB/);
  assert.match(html, /未采集/);
  assert.match(html, /未连接 Podman 采集器/);
  assert.match(html, /aria-label="观测容量：未接入"/);
  assert.match(html, /SIMULATION/);
});

test('总览、计算存储与拓扑不再用固定展示值代替容量证据', () => {
  const sourceDirectory = fileURLToPath(new URL('.', import.meta.url));
  const overview = readFileSync(join(sourceDirectory, 'components/Overview.tsx'), 'utf8');
  const pages = readFileSync(join(sourceDirectory, 'components/Pages.tsx'), 'utf8');
  const topology = readFileSync(join(sourceDirectory, 'components/PipelineTopology.tsx'), 'utf8');
  assert.match(overview, /<CapacitySplit capacity=\{snapshot\.capacity\}/);
  assert.match(overview, /<EvidenceBadge evidence=\{metric\.evidence\}/);
  assert.match(overview, /<EvidenceDetail evidence=\{metric\.evidence\}/);
  assert.doesNotMatch(overview, /128 <small>vCPU<\/small>/);
  assert.doesNotMatch(overview, /512 <small>GiB<\/small>/);
  assert.match(pages, /<CapacitySplit capacity=\{snapshot\.capacity\}/);
  assert.doesNotMatch(pages, /8 vCPU · 8 GiB PROFILE/);
  assert.doesNotMatch(pages, /128<small>vCPU<\/small>/);
  assert.doesNotMatch(pages, /EC 2\+2/);
  assert.doesNotMatch(topology, /EC 2\+2/);
});

test('计算与存储页在缺少观测容量时显示未采集而不是零值', async () => {
  const [{ InfrastructurePage }, { ThemeProvider }] = await Promise.all([
    server.ssrLoadModule('/src/components/Pages.tsx'),
    server.ssrLoadModule('/src/theme/ThemeProvider.tsx'),
  ]);
  const snapshot = {
    services: [service],
    pipelines: [],
    capacity: {
      configured: { value: 12524, unit: 'MiB', evidence: { origin: 'configuration', source: 'deploy/start.sh', window: '静态声明', isEstimate: false } },
      observed: null,
      simulated: null,
    },
  } as unknown as Snapshot;
  const previousWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { localStorage: { getItem: () => null, setItem: () => {} } },
  });
  try {
    const html = renderToStaticMarkup(createElement(ThemeProvider, null, createElement(InfrastructurePage, { snapshot, onService: () => {}, onRefresh: () => {} })));
    assert.match(html, /aria-label="集群容量口径"/);
    assert.match(html, /12,524 MiB/);
    assert.match(html, /<dt>观测<\/dt><dd><span class="capacity-missing">未采集<\/span><\/dd>/);
    assert.match(html, /未连接 Podman 采集器/);
    assert.match(html, /aria-label="观测容量：未接入"/);
    assert.match(html, /内存上限 12,524 MiB · deploy\/start\.sh/);
    assert.doesNotMatch(html, /128\s*<small>vCPU/);
    assert.doesNotMatch(html, /EC 2\+2/);
    assert.doesNotMatch(html, /8 vCPU · 8 GiB PROFILE/);
  } finally {
    if (previousWindow) Object.defineProperty(globalThis, 'window', previousWindow);
    else Reflect.deleteProperty(globalThis, 'window');
  }
});

const schemaEvidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置演示目录',
  window: 'Schema 明细 · 测试窗口',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

const schemaColumns = [
  {
    name: 'order_id', type: 'LONG', nullable: false, hasDefault: false, partitionKey: false,
    hasStatistics: true, statisticsNote: 'null 比例 0', children: [],
  },
  {
    name: 'payload', type: 'STRUCT<…>', nullable: true, hasDefault: false, partitionKey: false,
    hasStatistics: false, children: [
      {
        name: 'channel', type: 'STRING', nullable: true, hasDefault: false, partitionKey: false,
        hasStatistics: false, children: [],
      },
    ],
  },
];

const schemaVersion = (version: string): SchemaVersion => ({
  version,
  effectiveAt: '2026-12-03T06:00:00Z',
  changeTask: 'job-orders-schema-apply-20261203',
  changedBy: '李明',
  changeReason: '新增 warehouse_id',
  contractStatus: 'pending',
  defaultsCollected: true,
  statisticsCollected: true,
  columns: schemaColumns,
  renames: [],
  evidence: schemaEvidence,
});

const breakingChange = {
  type: 'rename-column', column: 'membership_tier', before: 'tier', after: 'membership_tier',
  nullable: true, beforeNullable: true, hasDefault: false, renameAlias: false, destructive: true,
};

const demoAssetSchema: AssetSchema = {
  assetId: 'orders',
  currentVersion: schemaVersion('v18'),
  history: [schemaVersion('v18'), schemaVersion('v17')],
  diff: {
    fromVersion: 'v17',
    toVersion: 'v18',
    changes: [breakingChange],
    evidence: schemaEvidence,
  },
  compatibility: {
    verdict: 'breaking',
    backwardCompatible: false,
    forwardCompatible: false,
    requiresContractApproval: true,
    reasons: ['重命名列 tier → membership_tier 且未登记别名：旧读取器与旧数据都无法解析该列；属于破坏性变更，需要契约审批。'],
    changes: [breakingChange],
    evidence: schemaEvidence,
  },
  constraints: {
    collected: true,
    items: [
      { id: 'pk-fact-orders', kind: 'primary-key', columns: ['order_id'], enforced: true, enforcementNote: '引擎拒绝重复主键', evidence: schemaEvidence },
      { id: 'fk-fact-orders-customer', kind: 'foreign-key', columns: ['customer_id'], referencedTable: 'lakeview.ads.customer_360', referencedColumns: ['customer_id'], enforced: false, enforcementNote: '仅登记引用关系，Iceberg 不强制外键', evidence: schemaEvidence },
    ],
    evidence: schemaEvidence,
  },
  layout: {
    collected: true,
    partitionFields: [{ sourceColumn: 'customer_id', transform: 'bucket', transformParameter: 16, kind: 'partition' }],
    clusterKeys: ['warehouse_id'],
    sortOrders: [{ column: 'event_time', direction: 'desc', nullOrder: 'nulls-last' }],
    evidence: schemaEvidence,
  },
  contract: {
    collected: true,
    policy: {
      enforceMode: 'reject', owner: '林可', violationsLast7d: 128, rejectedRecords: 96,
      sampleViolation: 'channel IS NULL 共 128 条', sampleRedaction: '支付单号中段脱敏，不含客户信息',
    },
    violations: [
      {
        id: 'cv-payment-channel-null', rule: 'not-null(channel)', column: 'channel', occurredAt: '2026-11-28T03:42:00Z',
        recordCount: 128, sample: 'PAY-2026***-8841 · channel = NULL', sampleRedacted: true,
        qualityIncidentId: 'qi-payment-channel-null', pipelineFailureId: 'pl-payment-failure', evidence: schemaEvidence,
      },
    ],
    evidence: schemaEvidence,
  },
  pendingRequests: {
    collected: true,
    items: [
      {
        id: 'scr-customer-retire', title: '按迁移计划下线 customer_360', requester: '沈悦',
        submittedAt: '2026-11-03T00:00:00Z', status: 'pending', changes: [breakingChange],
        downstreamConfirmations: 2, downstreamTotal: 5,
        deprecation: { start: '2026-11-03T00:00:00Z', end: '2027-02-01T00:00:00Z', note: '迁移窗口内保持只读', evidence: schemaEvidence },
        evidence: schemaEvidence,
      },
    ],
    evidence: schemaEvidence,
  },
  evidence: schemaEvidence,
};

test('Schema 页签按 5.1.5 分块展示字段、约束、布局、版本、兼容性、契约与审批', async () => {
  const { AssetSchema } = await server.ssrLoadModule('/src/components/asset/AssetSchema.tsx');
  const html = renderToStaticMarkup(createElement(AssetSchema, { assetName: 'fact_orders', schema: demoAssetSchema, state: 'collected', reason: '' }));
  for (const heading of ['当前版本', '兼容性判定', '字段定义', '约束与强制执行', '分区、聚簇与排序', '版本历史', '版本差异', '数据契约', '变更审批与弃用周期']) {
    assert.match(html, new RegExp(`<h2[^>]*>${heading}</h2>`), `缺少分组：${heading}`);
  }
  assert.match(html, /<table class="asset-schema-table">/);
  assert.match(html, /<caption>字段定义：fact_orders · v18 · 共 3 个字段（含嵌套），1 个字段可展开<\/caption>/);
  assert.match(html, /<th scope="col">字段<\/th>/);
  assert.match(html, /<th scope="row">/);
  assert.match(html, /aria-expanded="false"[^>]*aria-label="展开 payload 的子字段"/);
  assert.match(html, /aria-label="字段定义表容器"[^>]*tabindex="0"/);
  assert.match(html, /已强制执行/);
  assert.match(html, /已声明 · 未强制/);
  assert.match(html, /仅登记引用关系，Iceberg 不强制外键/);
  assert.match(html, /bucket\[16\]/);
  assert.match(html, />warehouse_id</);
  assert.match(html, /event_time · 降序 · NULL 在后/);
  assert.match(html, />v17</);
  assert.match(html, /字段改名/);
  assert.match(html, /破坏性变更/);
  assert.match(html, /aria-label="兼容性判定理由"/);
  assert.match(html, /重命名列 tier → membership_tier/);
  assert.match(html, /契约已审批|契约待审批/);
  assert.match(html, /拒绝写入/);
  assert.match(html, /质量事故 qi-payment-channel-null · 链路失败 pl-payment-failure/);
  assert.match(html, /支付单号中段脱敏/);
  assert.match(html, /样例已脱敏/);
  assert.match(html, /2 \/ 5 个下游已确认/);
  assert.match(html, /迁移窗口内保持只读/);
  assert.match(html, /aria-label="证据来源：DEMO · 演示数据"/);
  assert.doesNotMatch(html, /字段说明入口：完整字段约束/);
});

test('Schema 页签在权限受限与未接入时给出对应空状态而不是演示数据', async () => {
  const { AssetSchema } = await server.ssrLoadModule('/src/components/asset/AssetSchema.tsx');
  const denied = renderToStaticMarkup(createElement(AssetSchema, { assetName: 'orders', schema: null, state: 'permission-denied', reason: '当前身份无权读取该数据（HTTP 403）' }));
  assert.match(denied, /aria-label="Schema 明细：权限受限"/);
  assert.match(denied, /当前身份无权读取该数据（HTTP 403）/);
  assert.doesNotMatch(denied, /字段定义/);
  const missing = renderToStaticMarkup(createElement(AssetSchema, { assetName: 'orders', schema: null, state: 'not-connected', reason: '当前目录中不存在该资产', onRetry: () => {} }));
  assert.match(missing, /aria-label="Schema 明细：未接入"/);
  assert.match(missing, /重新加载 Schema/);
  const empty = renderToStaticMarkup(createElement(AssetSchema, { assetName: 'orders', schema: null, state: 'collected', reason: '' }));
  assert.match(empty, /aria-label="Schema 明细：空集合"/);
  assert.doesNotMatch(empty, /字段定义/);
});

test('质量页签展示分数公式、规则表、脱敏样本、样本不足与事故闭环', async () => {
  const { AssetQuality } = await server.ssrLoadModule('/src/components/asset/AssetQuality.tsx');
  const threshold = { comparison: 'lte', value: 0, lower: null, upper: null, unit: '行', display: '<= 0 行' };
  const quality = {
    assetId: 'payment',
    assetName: 'payment_wide',
    score: {
      scoreState: 'calculated',
      value: 0,
      scoreFormula: 'qualityScore = 100 × Σ(状态权重) ÷ 已执行规则数；pass=1.0、warn=0.5、fail=0',
      scoreEvidence: demoQualityEvidence,
      isEstimate: true,
      source: '内置质量演示数据 · 规则结果加权推导',
      enabledRuleCount: 1,
      evaluatedRuleCount: 1,
      notRunRuleCount: 0,
      passingRuleCount: 0,
      warningRuleCount: 0,
      failingRuleCount: 1,
      partial: false,
      weights: [
        { status: 'pass', weight: 1, ruleCount: 0 },
        { status: 'warn', weight: 0.5, ruleCount: 0 },
        { status: 'fail', weight: 0, ruleCount: 1 },
        { status: 'not-run', weight: 0, ruleCount: 0 },
      ],
    },
    rules: [{
      id: 'payment-id-uniqueness',
      assetId: 'payment',
      name: 'payment_id 唯一性',
      dimension: 'uniqueness',
      expression: 'COUNT(*) - COUNT(DISTINCT payment_id) = 0',
      owner: '林可',
      enabled: true,
      scope: { kind: 'column', columns: ['payment_id'], description: '字段：payment_id' },
      schedule: '每 10 分钟',
      threshold,
      evidence: demoQualityEvidence,
    }],
    results: [{
      id: 'result-payment-id-uniqueness',
      ruleId: 'payment-id-uniqueness',
      status: 'fail',
      actualValue: 128,
      expectedValue: 0,
      threshold,
      executedAt: '2026-12-03T04:00:00Z',
      durationMs: 5230,
      dataWindow: '2026-12-03 11:00 → 12:00',
      totalRows: 4216880,
      failedRows: 128,
      failedRatio: 128 / 4216880,
      samples: {
        collected: true,
        redacted: true,
        columns: ['payment_id', 'amount'],
        rows: [['PAY-****-88401', '***']],
        redaction: '脱敏边界：payment_id 仅保留后 4 位，amount 以 *** 替换。',
        note: '脱敏演示样本',
        evidence: demoQualityEvidence,
      },
      consecutiveFailures: 3,
      lastRecoveredAt: null,
      note: '连续 3 个窗口未通过。',
      evidence: demoQualityEvidence,
    }],
    trend: {
      window: '最近 2 天 · 每 24 小时一个窗口',
      sampleInterval: '24 小时',
      minSamples: 5,
      availableSamples: 2,
      baselineState: 'insufficient-samples',
      note: '仅 2 个可用窗口，少于基线所需的 5 个；样本不足，不做漂移结论。',
      points: [
        { label: '12-02', windowStart: '2026-12-02T00:00:00Z', passRate: 66.7, failedRules: 1, warningRules: 0, evaluatedRules: 1, notRunRules: 0 },
        { label: '12-03', windowStart: '2026-12-03T00:00:00Z', passRate: 66.7, failedRules: 1, warningRules: 0, evaluatedRules: 1, notRunRules: 0 },
      ],
      evidence: demoQualityEvidence,
    },
    drift: {
      state: 'insufficient-samples',
      metric: '规则通过率',
      currentValue: null,
      baselineValue: null,
      deviationPoints: null,
      minSamples: 5,
      availableSamples: 2,
      thresholdPoints: 2,
      note: '样本不足，不做漂移结论。',
      evidence: demoQualityEvidence,
    },
    dimensions: [
      { dimension: 'uniqueness', ruleCount: 1, enabledRuleCount: 1, covered: true, note: '1 条规则' },
      { dimension: 'validity', ruleCount: 0, enabledRuleCount: 0, covered: false, note: '缺失：没有任何该维度的质量规则' },
    ],
    incidents: [{
      id: 'qi-payment-duplicate-ids',
      assetId: 'payment',
      title: 'payment_id 重复导致清结算行重复',
      severity: 'high',
      owner: '林可',
      status: 'open',
      ackStatus: 'pending',
      acknowledgedAt: null,
      acknowledgedBy: '',
      detectedAt: '2026-12-03T03:30:00Z',
      resolvedAt: null,
      timeline: [
        { stage: 'detected', label: '发现', at: '2026-12-03T03:30:00Z', actor: '质量调度器', detail: '唯一性规则连续失败。', completed: true },
        { stage: 'acknowledged', label: 'Ack', at: null, actor: '', detail: '等待 Owner Ack。', completed: false },
        { stage: 'mitigating', label: '处理中', at: null, actor: '', detail: '尚未开始处理。', completed: false },
        { stage: 'recovered', label: '恢复', at: null, actor: '', detail: '尚未恢复。', completed: false },
      ],
      affectedAssetIds: ['payment'],
      affectedDataProducts: [{ id: 'dp-finance-settlement', businessName: '支付清结算数据集', owner: '何清' }],
      ruleIds: ['payment-id-uniqueness'],
      pipelineRunIds: ['run-payment-settle-20261203-1200'],
      queryIds: [],
      schemaChangeIds: [],
      rootCause: '上游重放导致同一 payment_id 多批次写入。',
      followUps: [{ id: 'fu-payment-dedup', action: '在清洗链路补充去重', owner: '林可', status: 'open', executed: false, note: '建议动作，本步骤未执行。' }],
      note: '演示数据，未执行任何处理动作。',
      evidence: demoQualityEvidence,
    }],
    coverage: {
      ruleCount: 1,
      enabledRuleCount: 1,
      evaluatedRuleCount: 1,
      passingRuleCount: 0,
      warningRuleCount: 0,
      failedRuleCount: 1,
      notRunRuleCount: 0,
      openIncidentCount: 1,
      unacknowledgedIncidentCount: 1,
      consecutiveFailures: 3,
      lastRecoveredAt: null,
      affectedProducts: [{ id: 'dp-finance-settlement', businessName: '支付清结算数据集', owner: '何清', reason: '1 条失败规则 · 1 个未解决质量事故' }],
    },
    note: '演示数据。',
    evidence: demoQualityEvidence,
  } as unknown as AssetQuality;
  const html = renderToStaticMarkup(createElement(AssetQuality, {
    assetId: 'payment', assetName: 'payment_wide', quality, state: 'collected', reason: '', onRetry: () => {},
  }));
  assert.match(html, /质量分与推导证据/);
  assert.match(html, /<strong>0\.0<\/strong>/);
  assert.match(html, /qualityScore = 100 ×/);
  assert.match(html, /质量规则清单/);
  assert.match(html, /<caption>payment_wide · 共 1 条质量规则/);
  assert.equal((html.match(/scope="col"/g) ?? []).length >= 12, true, '规则表必须使用 th scope=col');
  assert.match(html, /失败规则与脱敏样本/);
  assert.match(html, /脱敏边界：payment_id 仅保留后 4 位/);
  assert.match(html, /已脱敏/);
  assert.match(html, /3 次/);
  assert.match(html, /样本不足/);
  assert.match(html, /样本不足，不做漂移结论/);
  assert.match(html, /六维度覆盖矩阵/);
  assert.match(html, /缺失/);
  assert.match(html, /质量事故与闭环/);
  assert.match(html, /未 Ack/);
  assert.match(html, /时间线：发现 → Ack → 处理 → 恢复/);
  assert.match(html, /未执行/);
  assert.match(html, /演示数据，未执行任何处理动作/);
  assert.doesNotMatch(html, /<button[^>]*>Ack<\/button>/);
});

test('质量页签在无规则与全部未运行时显示状态而不是分数', async () => {
  const { AssetQuality } = await server.ssrLoadModule('/src/components/asset/AssetQuality.tsx');
  const base = {
    assetId: 'events',
    assetName: 'user_events',
    score: {
      scoreState: 'not-collected', value: null, scoreFormula: 'formula', scoreEvidence: demoQualityEvidence,
      isEstimate: false, source: '内置质量演示数据', enabledRuleCount: 0, evaluatedRuleCount: 0,
      notRunRuleCount: 0, passingRuleCount: 0, warningRuleCount: 0, failingRuleCount: 0, partial: false, weights: [],
    },
    rules: [], results: [],
    trend: { window: '无可用窗口', sampleInterval: '24 小时', minSamples: 5, availableSamples: 0, baselineState: 'not-collected', note: '没有规则', points: [], evidence: demoQualityEvidence },
    drift: { state: 'not-evaluated', metric: '规则通过率', currentValue: null, baselineValue: null, deviationPoints: null, minSamples: 5, availableSamples: 0, thresholdPoints: 2, note: '无法评估', evidence: demoQualityEvidence },
    dimensions: [], incidents: [],
    coverage: { ruleCount: 0, enabledRuleCount: 0, evaluatedRuleCount: 0, passingRuleCount: 0, warningRuleCount: 0, failedRuleCount: 0, notRunRuleCount: 0, openIncidentCount: 0, unacknowledgedIncidentCount: 0, consecutiveFailures: 0, lastRecoveredAt: null, affectedProducts: [] },
    note: '没有规则。', evidence: demoQualityEvidence,
  } as unknown as AssetQuality;
  const html = renderToStaticMarkup(createElement(AssetQuality, { assetId: 'events', assetName: 'user_events', quality: base, state: 'collected', reason: '' }));
  assert.match(html, /未采集/);
  assert.match(html, /该资产没有任何质量规则/);
  assert.doesNotMatch(html, /<strong>0\.0<\/strong>/);
  const notRun = {
    ...base,
    score: { ...base.score, scoreState: 'not-run', value: null, enabledRuleCount: 2, evaluatedRuleCount: 0, notRunRuleCount: 2 },
    trend: { ...base.trend, baselineState: 'insufficient-samples', note: '规则全部停用，从未执行' },
    rules: [{
      id: 'inventory-on-hand-validity', assetId: 'inventory', name: 'on_hand 非负', dimension: 'validity',
      expression: 'on_hand >= 0', owner: '周航', enabled: false,
      scope: { kind: 'column', columns: ['on_hand'], description: '字段：on_hand' },
      schedule: '每 2 小时（已停用）',
      threshold: { comparison: 'lte', value: 0, lower: null, upper: null, unit: '行', display: '<= 0 行' },
      evidence: demoQualityEvidence,
    }],
    results: [{
      id: 'result-inventory-on-hand-validity', ruleId: 'inventory-on-hand-validity', status: 'not-run',
      actualValue: null, expectedValue: null, threshold: { comparison: 'lte', value: 0, lower: null, upper: null, unit: '行', display: '<= 0 行' },
      executedAt: null, durationMs: 0, dataWindow: '未执行', totalRows: 0, failedRows: 0, failedRatio: null,
      samples: { collected: false, redacted: false, columns: [], rows: [], redaction: '没有失败样本可展示', note: '规则未执行', evidence: demoQualityEvidence },
      consecutiveFailures: 0, lastRecoveredAt: null, note: '规则已停用', evidence: demoQualityEvidence,
    }],
  } as unknown as AssetQuality;
  const notRunHtml = renderToStaticMarkup(createElement(AssetQuality, { assetId: 'inventory', assetName: 'inventory_snapshot', quality: notRun, state: 'collected', reason: '' }));
  assert.match(notRunHtml, /未运行/);
  assert.doesNotMatch(notRunHtml, /<strong>0\.0<\/strong>/);
});

test('资产目录用规则覆盖率替代平均质量分，质量列给出规则数与查看质量入口', async () => {
  const { AssetsPage } = await server.ssrLoadModule('/src/components/Pages.tsx');
  const baseAsset = { namespace: 'lakeview.dwd', format: 'ICEBERG v2', rows: '1.00 亿', size: '10 TB', snapshots: 12, freshness: '4 秒前', owner: '数据域' };
  const snapshot = {
    assets: [
      { ...baseAsset, id: 'payment', name: 'payment_wide', quality: { ...qualitySummary(75), failedRuleCount: 1, openIncidentCount: 1 } },
      { ...baseAsset, id: 'events', name: 'user_events', quality: { ...missingQuality, evidence: demoQualityEvidence } },
    ],
  } as unknown as Snapshot;
  const html = renderToStaticMarkup(createElement(AssetsPage, { snapshot, selectedAssetId: '', onSelectAsset: () => {}, onRefresh: () => {} }));
  assert.match(html, /质量规则覆盖/);
  assert.match(html, /\/ 2 张核心表/);
  assert.match(html, /1 条失败规则/);
  assert.match(html, /75\.0/);
  assert.match(html, /查看质量/);
  assert.match(html, /无规则/);
  assert.doesNotMatch(html, /平均质量分/);
  assert.doesNotMatch(html, />99\.8</);
});
