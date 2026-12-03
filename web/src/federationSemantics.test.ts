import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { FederationConnection } from './types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const demoConnection: FederationConnection = {
  id: 'pg-demo', name: '订单 FDW', kind: 'fdw', provider: 'PostgreSQL FDW', description: '演示连接', origin: 'demo', status: 'healthy', access: 'read-only', endpoint: 'postgres.internal', localName: 'orders_fdw', owner: '交易域', syncScope: 'public.orders', capabilities: ['只读意图'],
  health: [{ id: 'query', label: '最近查询', status: 'healthy', detail: '录制演示', origin: 'demo' }],
  mappings: [{ id: 'orders', remoteName: 'public.orders', localName: 'orders_fdw.orders', remoteType: 'order_id BIGINT', localType: 'order_id BIGINT', status: 'synced', detail: '数据留在远端' }],
  query: {
    id: 'query-demo', name: '订单查询演示', origin: 'demo', sql: 'SELECT * FROM orders_fdw.orders;', totalLatencyMs: 16, rowsReturned: 10, bytesReturned: 2048,
    stages: [{ id: 'remote', label: '远端扫描', location: 'REMOTE', latencyMs: 12, rows: 10, bytes: null, status: 'healthy', detail: '演示远端扫描' }, { id: 'network', label: '结果返回', location: 'NETWORK', latencyMs: 4, rows: 10, bytes: 2048, status: 'healthy', detail: '演示网络返回' }],
  },
};

test('Mirror 提供同步膜、等价映射表、健康与来源语义', async () => {
  const { default: MirrorWorkspace } = await server.ssrLoadModule('/src/components/federation/MirrorWorkspace.tsx');
  const html = renderToStaticMarkup(createElement(MirrorWorkspace, { connection: demoConnection, onOpenXray: () => {} }));
  assert.match(html, /aria-label="同步膜层"/);
  assert.match(html, /aria-label="映射展示方式"/);
  assert.match(html, /aria-label="远端与本地对象映射表"/);
  assert.match(html, /DEMO · 演示数据/);
  assert.match(html, /状态不可互相替代/);
  assert.match(html, /打开 X-Ray 查询透视/);
  assert.match(html, /演示状态不会触发外部请求/);
});

test('配置型 Catalog 没有远端发现结果时保持未验证', async () => {
  const { default: MirrorWorkspace } = await server.ssrLoadModule('/src/components/federation/MirrorWorkspace.tsx');
  const configured = { ...demoConnection, id: 'config', kind: 'catalog' as const, origin: 'configuration' as const, status: 'unverified' as const, access: 'unverified' as const, query: undefined, mappings: [], health: [] };
  const html = renderToStaticMarkup(createElement(MirrorWorkspace, { connection: configured, onOpenXray: () => {} }));
  assert.match(html, /尚未获取远端对象/);
  assert.match(html, /未采集不是空目录/);
  assert.match(html, /CONFIG · 部署定义/);
  assert.doesNotMatch(html, /远端与本地对象映射表/);
});

test('X-Ray 提供样本披露、阶段选择与完整复核表', async () => {
  const { default: QueryXray } = await server.ssrLoadModule('/src/components/federation/QueryXray.tsx');
  const html = renderToStaticMarkup(createElement(QueryXray, { connection: demoConnection, onBack: () => {} }));
  assert.match(html, /aria-label="查询执行阶段"/);
  assert.match(html, /录制执行样本，不是当前会话 Query Profile/);
  assert.match(html, /播放只改变阶段高亮，不执行 SQL/);
  assert.match(html, /aria-label="X-Ray 查询阶段数据表"/);
  assert.match(html, /SELECT \* FROM orders_fdw\.orders/);
  assert.match(html, /合计 16\.0 ms/);
});

test('Intent 使用原生模态、明确本地规则与无密码边界', async () => {
  const { default: IntentPlanner } = await server.ssrLoadModule('/src/components/federation/IntentPlanner.tsx');
  const html = renderToStaticMarkup(createElement(IntentPlanner, { onClose: () => {}, onPreview: async () => { throw new Error('not called'); }, onSave: async () => {} }));
  assert.match(html, /<dialog[^>]*aria-modal="true"[^>]*aria-label="生成连接与联邦接入方案"/);
  assert.match(html, /本地规则规划器/);
  assert.match(html, /不调用大模型/);
  assert.match(html, /无需在此输入密码/);
  assert.match(html, /aria-label="接入方案进度"/);
  assert.doesNotMatch(html, /type="password"/);
});
