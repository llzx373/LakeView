import assert from 'node:assert/strict';
import test from 'node:test';
import {
  DEFAULT_OBSERVABILITY_TAB,
  OBSERVABILITY_TABS,
  OBSERVABILITY_TAB_PARAM,
  QUERY_WORKLOAD_OBSERVABILITY_TAB,
  REALTIME_OBSERVABILITY_TAB,
  buildObservabilityTabs,
  describeQueriesTabHint,
  getObservabilityTabFromSearch,
  isObservabilityTabId,
  resolveObservabilityTab,
  resolveObservabilityTabFromSearch,
  withObservabilityTabInUrl,
} from './observabilityTabs.ts';

test('运维观测页签保留实时观测并新增查询工作负载', () => {
  assert.deepEqual(OBSERVABILITY_TABS.map((tab) => tab.id), ['realtime', 'queries']);
  assert.deepEqual(OBSERVABILITY_TABS.map((tab) => tab.label), ['实时观测', '查询工作负载']);
  assert.equal(DEFAULT_OBSERVABILITY_TAB, 'realtime');
  assert.equal(REALTIME_OBSERVABILITY_TAB, 'realtime');
  assert.equal(QUERY_WORKLOAD_OBSERVABILITY_TAB, 'queries');
  assert.equal(OBSERVABILITY_TAB_PARAM, 'qtab');

  const built = buildObservabilityTabs();
  assert.deepEqual(built.map((tab) => tab.id), ['realtime', 'queries']);
  assert.equal(built[1].hint, undefined);
});

test('页签构建支持提示与后续步骤追加，且不修改内置定义', () => {
  const withHint = buildObservabilityTabs({ queriesHint: '44 条查询' });
  assert.equal(withHint[1].hint, '44 条查询');
  assert.equal(OBSERVABILITY_TABS[1].hint, undefined);

  const appended = buildObservabilityTabs({
    queriesHint: '  ',
    extraTabs: [
      { id: 'history', label: '持久历史' },
      { id: 'queries', label: '重复页签' },
      { id: '  ', label: '空 id' },
      { id: 'incidents', label: '事故' },
    ],
  });
  assert.deepEqual(appended.map((tab) => tab.id), ['realtime', 'queries', 'history', 'incidents']);
  assert.equal(appended[1].label, '查询工作负载');
});

test('未知页签 id 回到默认页签而不是抛错', () => {
  assert.equal(resolveObservabilityTab('queries'), 'queries');
  assert.equal(resolveObservabilityTab('mystery'), 'realtime');
  assert.equal(resolveObservabilityTab(undefined), 'realtime');
  assert.equal(resolveObservabilityTab('mystery', []), 'realtime');
  assert.equal(isObservabilityTabId('queries'), true);
  assert.equal(isObservabilityTabId('mystery'), false);
  assert.equal(isObservabilityTabId(undefined), false);
});

test('查询页签提示只描述已采集条数，不推断健康度', () => {
  assert.equal(describeQueriesTabHint(undefined), undefined);
  assert.equal(describeQueriesTabHint({ available: false, total: 10 }), undefined);
  assert.equal(describeQueriesTabHint({ total: null }), undefined);
  assert.equal(describeQueriesTabHint({ total: 0 }), '未采集');
  assert.equal(describeQueriesTabHint({ total: 44 }), '44 条查询');
});

test('刷新恢复：qtab、queries 或 query 参数都能回到查询工作负载页签', () => {
  assert.equal(getObservabilityTabFromSearch('?page=observability&qtab=queries'), 'queries');
  assert.equal(getObservabilityTabFromSearch('?page=observability'), undefined);
  assert.equal(resolveObservabilityTabFromSearch('?page=observability'), 'realtime');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=queries'), 'queries');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=unknown'), 'realtime');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&queries=user%3Dli.na'), 'queries');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&query=q-orders-daily'), 'queries');
  assert.equal(
    resolveObservabilityTabFromSearch('?qtab=history', [{ id: 'realtime', label: '实时观测' }, { id: 'history', label: '持久历史' }]),
    'history',
  );
});

test('页签写回 URL：默认页签移除参数并保留其它查询参数', () => {
  const current = 'http://lakeview.local/?page=observability&pipeline=pl-orders';
  const queriesUrl = new URL(withObservabilityTabInUrl('queries', current));
  assert.equal(queriesUrl.searchParams.get('qtab'), 'queries');
  assert.equal(queriesUrl.searchParams.get('page'), 'observability');
  assert.equal(queriesUrl.searchParams.get('pipeline'), 'pl-orders');

  const defaultUrl = new URL(withObservabilityTabInUrl('realtime', queriesUrl.toString()));
  assert.equal(defaultUrl.searchParams.get('qtab'), null);
  assert.equal(defaultUrl.searchParams.get('page'), 'observability');
});
