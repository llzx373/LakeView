import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';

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

const items = [
  { id: 'runs', label: '运行历史', hint: '12' },
  { id: 'schema', label: 'Schema' },
  { id: 'quality', label: '质量规则' },
];

test('标签页暴露 tablist / tab 语义与 roving tabindex', async () => {
  const { Tabs } = await server.ssrLoadModule('/src/components/Tabs.tsx');
  const html = renderToStaticMarkup(createElement(Tabs, { items, activeId: 'schema', onChange: () => {}, label: '资产视图', idBase: 'asset' }));
  assert.match(html, /<div class="tab-list" role="tablist" aria-label="资产视图" aria-orientation="horizontal">/);
  assert.equal((html.match(/role="tab"/g) ?? []).length, 3);
  assert.equal((html.match(/type="button"/g) ?? []).length, 3);
  assert.match(html, /id="asset-tab-runs"[^>]*aria-controls="asset-panel-runs"[^>]*aria-selected="false"[^>]*tabindex="-1"/);
  assert.match(html, /id="asset-tab-schema"[^>]*aria-controls="asset-panel-schema"[^>]*aria-selected="true"[^>]*tabindex="0"/);
  assert.equal((html.match(/aria-selected="false"/g) ?? []).length, 2);
  assert.match(html, /class="tab-button active"[^>]*>.*Schema/s);
  assert.match(html, /<span>运行历史<\/span><small>12<\/small>/);
});

test('标签面板关联回标签并隐藏未激活面板', async () => {
  const { TabPanel } = await server.ssrLoadModule('/src/components/Tabs.tsx');
  const active = renderToStaticMarkup(createElement(TabPanel, { idBase: 'asset', id: 'schema', active: true }, '面板内容'));
  assert.match(active, /^<div role="tabpanel" id="asset-panel-schema" aria-labelledby="asset-tab-schema" tabindex="0" class="tab-panel">/);
  assert.match(active, /面板内容/);
  const inactive = renderToStaticMarkup(createElement(TabPanel, { idBase: 'asset', id: 'runs', active: false }, '面板内容'));
  assert.match(inactive, /<div role="tabpanel"[^>]*hidden=""[^>]*>/);
  assert.doesNotMatch(inactive, /aria-selected/);
});

test('无效 activeId 时保留一个可聚焦标签', async () => {
  const { Tabs } = await server.ssrLoadModule('/src/components/Tabs.tsx');
  const html = renderToStaticMarkup(createElement(Tabs, { items, activeId: 'missing', onChange: () => {}, label: '资产视图', idBase: 'asset' }));
  assert.equal((html.match(/aria-selected="false"/g) ?? []).length, 3);
  assert.equal((html.match(/tabindex="0"/g) ?? []).length, 1);
  assert.match(html, /id="asset-tab-runs"[^>]*aria-selected="false"[^>]*tabindex="0"/);
});

test('键盘移动规则覆盖方向键、Home 与 End', async () => {
  const { resolveTabKey } = await server.ssrLoadModule('/src/components/Tabs.tsx');
  assert.equal(resolveTabKey(items, 0, 'ArrowRight'), 1);
  assert.equal(resolveTabKey(items, 2, 'ArrowRight'), 0, '右方向键应循环到首个标签');
  assert.equal(resolveTabKey(items, 0, 'ArrowLeft'), 2, '左方向键应循环到末尾标签');
  assert.equal(resolveTabKey(items, 1, 'Home'), 0);
  assert.equal(resolveTabKey(items, 1, 'End'), 2);
  for (const key of ['Enter', ' ', 'Tab', 'ArrowUp', 'a', 'Escape']) {
    assert.equal(resolveTabKey(items, 1, key), null, `${key} 不应触发标签切换`);
  }
  assert.equal(resolveTabKey([], 0, 'ArrowRight'), null);
  assert.equal(resolveTabKey(items, -5, 'ArrowRight'), 1);
  assert.equal(resolveTabKey(items, 99, 'ArrowRight'), 0);
});
