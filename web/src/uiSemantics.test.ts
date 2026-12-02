import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { Service } from './types';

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

test('链路构筑器使用原生模态对话框', async () => {
  const { default: PipelineBuilder } = await server.ssrLoadModule('/src/components/PipelineBuilder.tsx');
  const html = renderToStaticMarkup(createElement(PipelineBuilder, { onClose: () => {}, onSubmit: async () => {} }));
  assert.match(html, /<dialog[^>]*aria-modal="true"[^>]*aria-label="构筑同步链路"/);
  assert.doesNotMatch(html, /role="dialog"/);
});

test('服务抽屉提供原生模态语义和可读名称', async () => {
  const { ServiceDrawer } = await server.ssrLoadModule('/src/components/Overlays.tsx');
  const html = renderToStaticMarkup(createElement(ServiceDrawer, { service, onClose: () => {}, onNavigate: () => {} }));
  assert.match(html, /<dialog[^>]*aria-label="Apache Flink 服务详情"/);
  assert.match(html, /aria-label="关闭服务详情"/);
});
