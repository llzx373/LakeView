import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { GovernanceGroup, GovernanceMetric } from '../types';

let server: ViteDevServer;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
});

after(async () => {
  await server.close();
});

const evidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置演示数据',
  window: '治理组件测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function metric(overrides: Partial<GovernanceMetric>): GovernanceMetric {
  return {
    id: 'quality.rule-coverage',
    label: '核心表质量规则覆盖率',
    description: '有质量规则的核心表 ÷ 核心表数量。',
    value: 0.8,
    unit: 'ratio',
    state: 'collected',
    evidence,
    source: '质量域 · GET /api/v1/quality/coverage',
    filterApplied: true,
    appliedFilters: [],
    drilldown: { page: 'assets', label: '查看质量页签', params: [{ key: 'asset', value: 'orders' }, { key: 'atab', value: 'quality' }] },
    contributors: [],
    numerator: 4,
    denominator: 5,
    ...overrides,
  };
}

const group: GovernanceGroup = {
  id: 'quality',
  label: '质量',
  description: '核心表质量规则覆盖率、失败规则数与未解决质量事故。',
  note: '覆盖率回答「多少核心表有规则」，不代表质量已经合格。',
  metrics: [
    metric({}),
    metric({ id: 'quality.failed-rules', label: '失败规则数', value: null, unit: 'count', state: 'not-collected', reason: '质量域未采集', numerator: null, denominator: null }),
    metric({ id: 'quality.incidents', label: '质量事故数', value: null, unit: 'count', state: 'empty', reason: '筛选范围内没有事故', numerator: null, denominator: null }),
    metric({
      id: 'costs.anomalies',
      label: '异常贡献者',
      value: 1,
      unit: 'count',
      state: 'insufficient-samples',
      reason: '样本不足，仅作参考',
      filterApplied: false,
      filterNote: '未应用筛选：环境。成本异常按类别与链路聚合，没有环境字段。',
      appliedFilters: ['domain'],
      drilldown: { page: 'infrastructure', label: '查看成本与预算', params: [{ key: 'itab', value: 'costs' }] },
      contributors: [{ label: '流计算 · 用户行为流式同步', dimension: 'pipeline', amount: 1200, share: 52.4, currency: 'CNY' }],
      numerator: null,
      denominator: null,
    }),
    {
      ...metric({ id: 'access.denied', label: '拒绝访问数', value: null, unit: 'count', state: 'permission-denied', reason: '当前身份无权读取该数据', numerator: null, denominator: null }),
      drilldown: { page: 'assets', label: '查看权限与访问页签', params: [{ key: 'asset', value: 'payment' }, { key: 'atab', value: 'access' }] },
    },
  ],
};

test('治理分组表格具备 caption、行标题与可读状态文案', async () => {
  const { GovernanceGroupCard } = await server.ssrLoadModule('/src/components/GovernancePanel.tsx');
  const html = renderToStaticMarkup(createElement(GovernanceGroupCard, { group, index: 0 }));

  assert.match(html, /<article class="governance-group" aria-labelledby="governance-group-quality">/);
  assert.match(html, /<h3 id="governance-group-quality"><button[^>]*aria-expanded="true"[^>]*aria-controls="governance-group-body-quality"/);
  assert.match(html, /<span>质量<\/span>/);
  assert.match(html, /governance-group-body" hidden|<div id="governance-group-body-quality"/);
  assert.match(html, /<caption>质量：覆盖率回答/);
  assert.match(html, /<table class="governance-table">/);
  assert.match(html, /<th scope="col">指标与来源<\/th>/);
  assert.match(html, /<th scope="row">/);
  assert.match(html, /核心表质量规则覆盖率/);
  assert.match(html, /80%/);
  assert.match(html, /分子 \/ 分母：4 \/ 5/);
  assert.match(html, /已采集/);
  assert.match(html, /未采集/);
  assert.match(html, /空集合/);
  assert.match(html, /样本不足/);
  assert.match(html, /权限受限/);
  assert.doesNotMatch(html, /<strong[^>]*>0<\/strong>/);
  assert.match(html, /质量域未采集/);
  assert.match(html, /未应用筛选：环境。成本异常按类别与链路聚合，没有环境字段。/);
  assert.match(html, /流计算 · 用户行为流式同步 52\.4%/);
  assert.match(html, /href="\?page=assets&amp;asset=orders&amp;atab=quality"/);
  assert.match(html, /href="\?page=infrastructure&amp;itab=costs"/);
  assert.match(html, /aria-label="核心表质量规则覆盖率：查看质量页签"/);
  assert.match(html, /证据来源：DEMO · 演示数据/);
});

test('治理总览区域 SSR 具备标题、筛选控件与加载状态说明', async () => {
  const { GovernancePanel } = await server.ssrLoadModule('/src/components/GovernancePanel.tsx');
  const html = renderToStaticMarkup(createElement(GovernancePanel, {}));
  assert.match(html, /aria-labelledby="governance-title"/);
  assert.match(html, /<h2 id="governance-title">治理与风险<\/h2>/);
  assert.match(html, /role="group" aria-label="治理指标筛选"/);
  assert.match(html, /<label class="governance-filter-field" for="governance-filter-environment">/);
  assert.match(html, /<label class="governance-filter-field" for="governance-filter-domain">/);
  assert.match(html, /<label class="governance-filter-field" for="governance-filter-owner">/);
  assert.match(html, /<label class="governance-filter-field" for="governance-filter-window">/);
  assert.match(html, /全部环境/);
  assert.match(html, /最近 24 小时/);
  assert.match(html, /正在加载治理指标|治理指标暂不可用/);
  assert.match(html, /口径与边界|治理指标/);
  assert.match(html, /当前范围：最近 24 小时/);
});
