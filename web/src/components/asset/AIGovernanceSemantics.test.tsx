import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import type { ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  AIAssetDetail,
  AssetAIContext,
  EvidenceMeta,
} from '../../types.ts';

let server: ViteDevServer;
let AssetAIView: (props: Record<string, unknown>) => ReactElement;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
  const module = await server.ssrLoadModule('/src/components/asset/AssetAI.tsx');
  AssetAIView = module.AssetAI;
});

after(async () => {
  await server.close();
});

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置 AI 资产演示数据',
  window: 'AI 治理组件测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function context(): AssetAIContext {
  return {
    assetId: 'orders',
    assetName: 'fact_orders',
    namespace: 'lakeview.ods',
    consumers: [
      {
        assetId: 'agent-growth-copilot',
        name: 'growth_copilot_agent',
        kind: 'agent',
        version: '2026.11',
        owner: '增长平台组 · 许晨',
        status: 'active',
        purpose: '订单数指标与客户拆解依赖订单事实',
        callCount: 8640,
        sampleState: 'sufficient',
        totalTokens: 2820000,
        exposureRisk: 'high',
        policyCoverage: 'uncovered',
        sensitiveColumnCount: 2,
        lowConfidenceCount: 2,
        traceState: 'field-match',
        governanceFlags: ['low-confidence-only', 'sensitive-exposure'],
        evidence,
      },
      {
        assetId: 'model-fraud-detection',
        name: 'fraud_detection_v2',
        kind: 'model',
        version: 'v2',
        owner: '风控算法组 · 韩沐',
        status: 'active',
        purpose: '订单客户与履约仓用于关联分析',
        callCount: 486200,
        sampleState: 'sufficient',
        totalTokens: 10950000,
        exposureRisk: 'medium',
        policyCoverage: 'partial',
        sensitiveColumnCount: 2,
        lowConfidenceCount: 0,
        traceState: 'field-match',
        governanceFlags: ['sensitive-exposure'],
        evidence,
      },
    ],
    exposure: {
      consumerCount: 2,
      sensitiveConsumerCount: 2,
      attentionCount: 1,
      maxRisk: 'high',
      riskCounts: [
        { level: 'low', count: 0 },
        { level: 'medium', count: 1 },
        { level: 'high', count: 1 },
        { level: 'critical', count: 0 },
        { level: 'undetermined', count: 0 },
      ],
      coverageCounts: [
        { coverage: 'covered', count: 0 },
        { coverage: 'partial', count: 1 },
        { coverage: 'uncovered', count: 1 },
        { coverage: 'not-collected', count: 0 },
      ],
      sensitiveColumns: [],
      lowConfidenceCount: 2,
      totalTokens: 13770000,
      note: '共 2 个 AI 资产直接消费 fact_orders',
      evidence,
    },
    chain: {
      state: 'collected',
      rootNodeId: 'orders',
      nodes: [
        {
          nodeId: 'orders', name: 'fact_orders', kind: 'table', namespace: 'lakeview.ods', owner: '交易数据域',
          source: 'lineage', inLineage: true, registered: false, note: '', evidence,
        },
        {
          nodeId: 'model-fraud-detection', name: 'fraud_detection_v2', kind: 'model', assetKind: 'model', assetId: 'model-fraud-detection',
          namespace: 'ML · 风控模型', owner: '风控算法组 · 韩沐', source: 'ai-registry', inLineage: false, registered: true, note: '', evidence,
        },
        {
          nodeId: 'vidx-customer-segments', name: 'customer_segment_index', kind: 'feature', assetKind: 'vector-index', assetId: 'vidx-customer-segments',
          namespace: 'Vector Store · 增长', owner: '增长算法组 · 林越', source: 'ai-registry', inLineage: false, registered: true, note: '', evidence,
        },
        {
          nodeId: 'endpoint-ai-serving', name: 'ai_serving_endpoint', kind: 'model', assetKind: 'endpoint', assetId: 'endpoint-ai-serving',
          namespace: 'Model Serving · AI 网关', owner: 'AI 平台组 · 宋泽', source: 'ai-registry', inLineage: false, registered: true, note: '', evidence,
        },
      ],
      edges: [
        {
          fromNodeId: 'orders', toNodeId: 'model-fraud-detection', source: 'declared-dependency',
          purpose: '订单客户与履约仓用于关联分析', confidence: 'confirmed', evidence,
        },
        {
          fromNodeId: 'model-fraud-detection', toNodeId: 'endpoint-ai-serving', source: 'serving-endpoint',
          purpose: '模型部署到统一 AI 服务端点', confidence: 'confirmed', evidence,
        },
      ],
      note: '端到端链路 = 数据 → 特征 / 模型 → 服务端点',
      evidence,
    },
    note: '资产 AI 上下文只登记谁在消费这个资产',
    evidence,
  };
}

function detail(overrides: Partial<AIAssetDetail> = {}): AIAssetDetail {
  return {
    id: 'agent-growth-copilot',
    name: 'growth_copilot_agent',
    namespace: 'AI · 增长助手',
    kind: 'agent',
    version: '2026.11',
    owner: '增长平台组 · 许晨',
    status: 'active',
    endpoint: 'https://ai-gateway.lakeview.internal/agents/growth-copilot',
    description: '自然语言问数 Agent：把业务问题翻译为语义指标查询并解释结果。',
    dataDependencies: [
      { assetId: 'orders', assetName: 'fact_orders', columns: ['order_id', 'customer_id', 'event_time'], purpose: '订单数指标与客户拆解依赖订单事实', evidence },
      { assetId: 'events', assetName: 'user_events', columns: ['user_id', 'properties'], purpose: '活跃与渠道拆解依赖行为事件', evidence },
    ],
    featureSources: [
      { nodeId: 'feature-utm-attribution', name: 'utm_attribution_v2', kind: 'feature-table', purpose: '渠道归因特征用于回答渠道效果问题', evidence },
    ],
    semanticViews: [
      { metricId: 'metric-net-revenue', displayName: '净收入', purpose: '回答收入类问题', evidence },
      { metricId: 'metric-active-customers', displayName: '活跃客户数', purpose: '回答活跃客户类问题', evidence },
    ],
    tools: [
      { id: 'semantic_query', name: '语义指标查询', purpose: '按指标 ID 与维度查询语义指标', accessesSensitiveData: false, sensitiveColumns: [], callCount: 6120, note: '只命中语义层指标', evidence },
      { id: 'read_customer_profile', name: '读取客户画像', purpose: '读取会员等级与客户标签', accessesSensitiveData: true, sensitiveColumns: ['tags'], callCount: 1480, note: '访问 customer_360.tags', evidence },
    ],
    calls: {
      state: 'collected',
      sampleState: 'sufficient',
      window: '近 7 天',
      callCount: 8640,
      minSamples: 500,
      tokens: { inputTokens: 2180000, outputTokens: 640000, totalTokens: 2820000 },
      latencyP50Ms: 1240,
      latencyP95Ms: 3860,
      errorRate: 0.031,
      cost: {
        category: 'model-inference',
        basis: 'estimate',
        amountCny: 328,
        currency: 'CNY',
        isEstimate: true,
        isBill: false,
        pricingBasis: '按输入 0.08 元/千 Token、输出 0.24 元/千 Token 估算',
        delayHours: 1,
        delayNote: 'model-inference 类别估算延迟 1 小时，账单口径最长延迟 72 小时。',
        nonBillingNote: '这是估算值，不是账单项',
        evidence,
      },
      note: 'Token 与成本均为估算口径，不是账单',
      evidence,
    },
    exposure: {
      accessesSensitive: true,
      scanState: 'collected',
      threshold: 0.7,
      columns: [
        {
          assetId: 'orders', assetName: 'fact_orders', column: 'payload', tag: 'financial', source: 'automated-scanner',
          confidence: 0.58, lowConfidence: true, lastScannedAt: null, note: '自动扫描认为订单明细可能含金额字段',
        },
        {
          assetId: 'events', assetName: 'user_events', column: 'properties', tag: 'pii', source: 'automated-scanner',
          confidence: 0.62, lowConfidence: true, lastScannedAt: null, note: '自动扫描认为自定义属性可能含个人信息',
        },
      ],
      lowConfidenceCount: 2,
      policyCoverage: 'uncovered',
      policyNote: '已确认没有任何行过滤或列脱敏策略',
      rowFilterState: 'not-configured',
      columnMaskState: 'not-configured',
      tagPolicyState: 'not-configured',
      projectionState: 'not-configured',
      sensitiveAccessCount7d: 8640,
      accessWindow: '近 7 天',
      riskLevel: 'high',
      riskReasons: [
        '仅有低置信度分类：按复核建议处理，不能当作确定结论。',
        '且没有任何行 / 列策略覆盖：按高风险建议处理。',
      ],
      note: '只有低置信度分类且没有任何行 / 列策略',
      evidence,
    },
    configChanges: [
      {
        id: 'change-copilot-tools',
        changedAt: '2026-11-28T09:00:00Z',
        changedBy: '许晨（增长平台组）',
        items: [
          { kind: 'tool-set', label: '工具集', before: 'semantic_query, read_customer_profile', after: 'semantic_query, read_customer_profile, run_order_lookup', changed: true },
          { kind: 'system-prompt', label: '系统提示', before: '只回答语义指标问题', after: '只回答语义指标问题；不得输出敏感列原值', changed: true },
          { kind: 'semantic-view', label: '语义视图', before: '净收入', after: '净收入', changed: false },
        ],
        summary: '变更 2 项：工具集：semantic_query, read_customer_profile → semantic_query, read_customer_profile, run_order_lookup；系统提示：只回答语义指标问题 → 只回答语义指标问题；不得输出敏感列原值；未变更 1 项。',
        evidence,
      },
    ],
    configChangeState: 'collected',
    configChangeNote: '配置变更来自演示编排',
    trace: {
      state: 'collected',
      traceState: 'field-match',
      traceStateLabel: '字段匹配关联 · 非分布式 Trace',
      explanation: '本控制面没有接入分布式追踪',
      distributedTrace: false,
      matchFields: ['aiAssetId', 'requestKey'],
      nodes: [
        {
          id: 'trace-2', kind: 'model-call', label: '生成回答', startedAt: '2026-12-04T01:00:03Z', endedAt: '2026-12-04T01:00:04Z',
          status: 'ok', detail: '模型生成区域拆分解释', matchField: 'requestKey', confidence: 'confirmed',
          confidenceLabel: '已关联证据', confidenceNote: '对象级引用可核对', evidence,
        },
        {
          id: 'trace-1', kind: 'tool-call', label: '查询语义指标', startedAt: '2026-12-04T01:00:01Z', endedAt: '2026-12-04T01:00:02Z',
          status: 'error', detail: '调用 semantic_query', matchField: 'aiAssetId', confidence: 'temporal',
          confidenceLabel: '仅同时段、未证实因果', confidenceNote: '只有时间窗口重合', evidence,
        },
      ],
      note: '执行节点来自演示编排',
      evidence,
    },
    lineage: context().chain,
    note: '演示 AI 资产：低置信度分类且没有策略，按高风险建议处理。',
    evidence,
    ...overrides,
  };
}

function notCollectedDetail(): AIAssetDetail {
  return detail({
    id: 'agent-support-triage',
    name: 'support_triage_agent',
    kind: 'agent',
    exposure: {
      ...detail().exposure,
      policyCoverage: 'not-collected',
      policyNote: '策略未采集：无法确认行列策略是否覆盖敏感列',
      rowFilterState: 'not-collected',
      columnMaskState: 'not-collected',
      tagPolicyState: 'not-collected',
      projectionState: 'not-collected',
      riskLevel: 'undetermined',
      riskReasons: ['策略未采集：无法确认行过滤与列脱敏是否覆盖敏感列，不能视为已安全。'],
      columns: [
        {
          assetId: 'customer', assetName: 'customer_360', column: 'customer_id', tag: 'pii', source: 'manual',
          confidence: 0.97, lowConfidence: false, lastScannedAt: null,
        },
      ],
      lowConfidenceCount: 0,
    },
    calls: {
      ...detail().calls,
      sampleState: 'insufficient-samples',
      callCount: 312,
      errorRate: null,
      cost: null,
      reason: '样本不足：调用样本少于最小样本量，错误率与成本估算不给出。',
      note: '新索引上线 5 天',
    },
    configChanges: [],
    configChangeState: 'not-collected',
    configChangeNote: '未采集配置变更历史：Prompt 仓库尚未接入',
  });
}

function render(overrides: Record<string, unknown> = {}): string {
  return renderToStaticMarkup(createElement(AssetAIView, {
    assetId: 'orders',
    assetName: 'fact_orders',
    context: context(),
    state: 'collected',
    reason: '',
    evidence,
    selectedAssetId: 'agent-growth-copilot',
    onSelectAsset: () => {},
    detail: detail(),
    detailState: 'collected',
    detailReason: '',
    detailEvidence: evidence,
    onRetryDetail: () => {},
    onRetry: () => {},
    ...overrides,
  }));
}

test('AI 与模型页签渲染消费方清单、暴露摘要与端到端链路', () => {
  const html = render();
  assert.match(html, /aria-label="fact_orders AI 与模型"/);
  for (const heading of ['消费本资产的 AI 资产', 'AI 资产详情', '端到端血缘', '敏感暴露的判定边界']) {
    assert.match(html, new RegExp(`<h3>${heading}</h3>`), `${heading} 区块必须存在`);
  }
  // 消费者清单：类型、版本、Owner、状态、调用量、暴露等级、策略覆盖与 traceState。
  assert.match(html, /growth_copilot_agent/);
  assert.match(html, /fraud_detection_v2/);
  assert.match(html, /Agent/);
  assert.match(html, /高风险（建议）/);
  assert.match(html, /部分覆盖/);
  assert.match(html, /字段匹配关联 · 非分布式 Trace/);
  assert.match(html, /8,640 次/);
  // 风险优先排序：growth_copilot_agent（high）排在 fraud_detection_v2（medium）之前。
  assert.ok(html.indexOf('growth_copilot_agent') < html.indexOf('fraud_detection_v2'), '高风险消费者必须排在前面');
  assert.match(html, /1 个消费方需要优先处理/);
  // 端到端链路：辅助图形 + 等价节点表与边表。
  assert.match(html, /端到端链路示意/);
  assert.match(html, /已声明依赖/);
  assert.match(html, /服务关系/);
  assert.match(html, /向量索引/);
  assert.match(html, /customer_segment_index/);
  assert.match(html, /特征表：包含/);
});

test('AI 资产详情覆盖依赖、语义视图、工具、调用与成本、配置变更与 Trace', () => {
  const html = render();
  // 数据依赖与字段。
  assert.match(html, /order_id, customer_id, event_time/);
  assert.match(html, /utm_attribution_v2/);
  // 语义视图 / 指标。
  assert.match(html, /metric-net-revenue/);
  assert.match(html, /活跃客户数/);
  // 工具清单标注是否访问敏感数据。
  assert.match(html, /语义指标查询/);
  assert.match(html, /访问敏感数据/);
  assert.match(html, /不访问敏感数据/);
  assert.match(html, /customer_360.tags/);
  // 调用与成本：Token 分项与合计、P50/P95、错误率、估算成本口径。
  assert.match(html, /2,180,000 输入/);
  assert.match(html, /640,000 输出/);
  assert.match(html, /2,820,000 合计/);
  assert.match(html, /P50 1240 ms · P95 3860 ms/);
  assert.match(html, /3\.10%/);
  assert.match(html, /328\.00 CNY/);
  assert.match(html, /估算成本，不是账单/);
  assert.match(html, /数据延迟约 1 小时/);
  assert.match(html, /非账单口径/);
  // 敏感暴露：低置信度建议、策略四态与风险依据。
  assert.match(html, /低置信度建议（需人工复核）/);
  assert.match(html, /未配置/);
  assert.match(html, /判定依据/);
  assert.match(html, /按高风险建议处理/);
  assert.match(html, /8,640 次（近 7 天）/);
  // 配置变更：时间、操作人、变更项与前后差异。
  assert.match(html, /许晨（增长平台组）/);
  assert.match(html, /工具集：semantic_query, read_customer_profile → semantic_query, read_customer_profile, run_order_lookup/);
  assert.match(html, /另有 1 项未变更/);
  // 执行 Trace：固定横幅 + 时间序表格（乱序入参也会按时间排序）。
  assert.match(html, /字段匹配关联 · 非分布式 Trace/);
  assert.match(html, /<strong>字段匹配关联 · 非分布式 Trace<\/strong>/);
  assert.ok(html.indexOf('查询语义指标') < html.indexOf('生成回答'), 'Trace 节点必须按开始时间升序');
  assert.match(html, /仅同时段/);
  assert.match(html, /1 个失败/);
  assert.match(html, /不渲染 traceId/);
  assert.doesNotMatch(html, /traceId="/);
  // 表格语义完整：每个表都有 caption 与 scope，滚动容器可聚焦。
  assert.ok((html.match(/<caption>/g) ?? []).length >= 9, '每个数据表都必须有 caption');
  assert.ok((html.match(/scope="col"/g) ?? []).length >= 40, '表头必须带 scope=col');
  assert.ok((html.match(/scope="row"/g) ?? []).length >= 12, '行首单元格必须带 scope=row');
  assert.ok((html.match(/tabindex="0"/g) ?? []).length >= 6, '表格容器必须可键盘聚焦');
  // 证据：每块都有 EvidenceBadge / EvidenceDetail。
  assert.ok((html.match(/evidence-badge/g) ?? []).length >= 8, '每个区块都必须展示证据徽标');
  assert.ok((html.match(/evidence-detail/g) ?? []).length >= 6, '每个区块都必须可展开证据详情');
});

test('策略未采集与样本不足时不给出安全或成本结论', () => {
  const html = render({ detail: notCollectedDetail(), selectedAssetId: 'agent-support-triage' });
  assert.match(html, /策略未采集/);
  assert.match(html, /无法判定/);
  assert.match(html, /不能视为已安全/);
  assert.match(html, /样本不足/);
  assert.match(html, /样本不足，未给出成本/);
  assert.match(html, /样本不足，未给出错误率/);
  assert.match(html, /未采集配置变更历史/);
  assert.doesNotMatch(html, /0\.00 CNY/);
  // 高置信度分类不能被说成低置信度建议。
  assert.doesNotMatch(html, /低置信度建议（需人工复核）/);
});

test('没有 AI 消费方时只显示数据状态，不渲染空表格', () => {
  const html = render({ context: null, state: 'not-collected', reason: '当前没有任何已登记的模型或 Agent 直接消费该资产', detail: null, detailState: 'not-collected', detailReason: '尚未选择 AI 资产' });
  assert.match(html, /data-state-panel/);
  assert.match(html, /当前没有任何已登记的模型或 Agent 直接消费该资产/);
  assert.doesNotMatch(html, /<h3>消费本资产的 AI 资产<\/h3>/);
  assert.doesNotMatch(html, /0 个 AI 资产/);
});

test('端到端链路未采集时显示数据状态而不是空图', () => {
  const html = render({
    context: {
      ...context(),
      chain: { state: 'not-collected', reason: '端到端链路未编排', nodes: [], edges: [], note: '未采集', evidence },
    },
  });
  assert.match(html, /端到端链路未编排/);
  assert.match(html, /data-state-panel/);
  assert.doesNotMatch(html, /端到端链路示意/);
});
