import assert from 'node:assert/strict';
import test from 'node:test';
import {
  DEFAULT_OBSERVABILITY_TAB,
  HISTORY_OBSERVABILITY_TAB,
  INCIDENTS_OBSERVABILITY_TAB,
  OBSERVABILITY_TABS,
  OBSERVABILITY_TAB_PARAM,
  QUERY_WORKLOAD_OBSERVABILITY_TAB,
  REALTIME_OBSERVABILITY_TAB,
  RECOVERY_OBSERVABILITY_TAB,
  RECOVERY_TAB_ITEM,
  buildObservabilityTabs,
  describeHistoryTabHint,
  describeQueriesTabHint,
  getObservabilityTabFromSearch,
  isObservabilityTabId,
  recoveryObservabilityTabs,
  resolveObservabilityTab,
  resolveObservabilityTabFromSearch,
  withObservabilityTabInUrl,
} from './observabilityTabs.ts';

test('运维观测页签保留实时观测与查询工作负载，并新增持久历史与事故与 SLO', () => {
  assert.deepEqual(OBSERVABILITY_TABS.map((tab) => tab.id), ['realtime', 'queries', 'history', 'incidents']);
  assert.deepEqual(OBSERVABILITY_TABS.map((tab) => tab.label), ['实时观测', '查询工作负载', '持久历史', '事故与 SLO']);
  assert.equal(DEFAULT_OBSERVABILITY_TAB, 'realtime');
  assert.equal(REALTIME_OBSERVABILITY_TAB, 'realtime');
  assert.equal(QUERY_WORKLOAD_OBSERVABILITY_TAB, 'queries');
  assert.equal(HISTORY_OBSERVABILITY_TAB, 'history');
  assert.equal(INCIDENTS_OBSERVABILITY_TAB, 'incidents');
  assert.equal(OBSERVABILITY_TAB_PARAM, 'qtab');

  const built = buildObservabilityTabs();
  assert.deepEqual(built.map((tab) => tab.id), ['realtime', 'queries', 'history', 'incidents']);
  assert.equal(built[1].hint, undefined);
  assert.equal(built[2].hint, undefined);
  assert.equal(built[3].hint, undefined);
});

test('页签构建支持提示与后续步骤追加，且不修改内置定义', () => {
  const withHint = buildObservabilityTabs({ queriesHint: '44 条查询', historyHint: '168 点 · 小时', incidentsHint: '3 起未解决' });
  assert.equal(withHint[1].hint, '44 条查询');
  assert.equal(withHint[2].hint, '168 点 · 小时');
  assert.equal(withHint[3].hint, '3 起未解决');
  assert.equal(OBSERVABILITY_TABS[1].hint, undefined);
  assert.equal(OBSERVABILITY_TABS[2].hint, undefined);
  assert.equal(OBSERVABILITY_TABS[3].hint, undefined);

  const appended = buildObservabilityTabs({
    queriesHint: '  ',
    historyHint: '  ',
    incidentsHint: '  ',
    extraTabs: [
      { id: 'history', label: '重复页签' },
      { id: 'queries', label: '重复页签' },
      { id: '  ', label: '空 id' },
      { id: 'incidents', label: '重复页签' },
      { id: 'recovery', label: '恢复演练' },
    ],
  });
  assert.deepEqual(appended.map((tab) => tab.id), ['realtime', 'queries', 'history', 'incidents', 'recovery']);
  assert.equal(appended[1].label, '查询工作负载');
  assert.equal(appended[2].label, '持久历史');
  assert.equal(appended[3].label, '事故与 SLO');
  assert.equal(appended[4].label, '恢复演练');
});

test('未知页签 id 回到默认页签而不是抛错', () => {
  assert.equal(resolveObservabilityTab('queries'), 'queries');
  assert.equal(resolveObservabilityTab('history'), 'history');
  assert.equal(resolveObservabilityTab('incidents'), 'incidents');
  assert.equal(resolveObservabilityTab('mystery'), 'realtime');
  assert.equal(resolveObservabilityTab(undefined), 'realtime');
  assert.equal(resolveObservabilityTab('mystery', []), 'realtime');
  assert.equal(isObservabilityTabId('queries'), true);
  assert.equal(isObservabilityTabId('history'), true);
  assert.equal(isObservabilityTabId('incidents'), true);
  assert.equal(isObservabilityTabId('mystery'), false);
  assert.equal(isObservabilityTabId(undefined), false);
});

test('查询与历史页签提示只描述已采集数量，不推断健康度', () => {
  assert.equal(describeQueriesTabHint(undefined), undefined);
  assert.equal(describeQueriesTabHint({ available: false, total: 10 }), undefined);
  assert.equal(describeQueriesTabHint({ total: null }), undefined);
  assert.equal(describeQueriesTabHint({ total: 0 }), '未采集');
  assert.equal(describeQueriesTabHint({ total: 44 }), '44 条查询');

  assert.equal(describeHistoryTabHint(undefined), undefined);
  assert.equal(describeHistoryTabHint({ available: false, points: 10 }), undefined);
  assert.equal(describeHistoryTabHint({ points: null }), undefined);
  assert.equal(describeHistoryTabHint({ points: 0 }), '未积累');
  assert.equal(describeHistoryTabHint({ points: 2 }), '2 点');
  assert.equal(describeHistoryTabHint({ points: 168, granularity: '小时' }), '168 点 · 小时');
});

test('刷新恢复：qtab、历史参数、queries 或 query、事故参数都能回到对应页签', () => {
  assert.equal(getObservabilityTabFromSearch('?page=observability&qtab=queries'), 'queries');
  assert.equal(getObservabilityTabFromSearch('?page=observability'), undefined);
  assert.equal(resolveObservabilityTabFromSearch('?page=observability'), 'realtime');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=queries'), 'queries');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=history'), 'history');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=incidents'), 'incidents');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=unknown'), 'realtime');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&queries=user%3Dli.na'), 'queries');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&query=q-orders-daily'), 'queries');
  // 事故页签的深链接参数：带 incident / istatus / iseverity 任一参数就恢复到事故与 SLO。
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&incident=inc-payment-settlement-lag'), 'incidents');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&istatus=open'), 'incidents');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&iseverity=critical'), 'incidents');
  assert.equal(
    resolveObservabilityTabFromSearch('?qtab=history', [{ id: 'realtime', label: '实时观测' }, { id: 'history', label: '持久历史' }]),
    'history',
  );

  // 历史页签的深链接参数：带任一 h* 参数就恢复到持久历史。
  for (const search of [
    '?page=observability&hmetric=throughput',
    '?page=observability&hgran=day',
    '?page=observability&hwindow=custom&hfrom=2026-11-01T00:00:00Z&hto=2026-11-15T00:00:00Z',
    '?page=observability&hrun=run-events-20261203-1720',
    '?page=observability&hasset=orders',
  ]) {
    assert.equal(resolveObservabilityTabFromSearch(search), 'history', search);
  }
  // 显式 qtab 优先于历史参数与事故参数。
  assert.equal(resolveObservabilityTabFromSearch('?qtab=queries&hrun=run-1'), 'queries');
  assert.equal(resolveObservabilityTabFromSearch('?qtab=history&incident=inc-1'), 'history');
});

test('页签写回 URL：默认页签移除参数并保留其它查询参数', () => {
  const current = 'http://lakeview.local/?page=observability&pipeline=pl-orders';
  const queriesUrl = new URL(withObservabilityTabInUrl('queries', current));
  assert.equal(queriesUrl.searchParams.get('qtab'), 'queries');
  assert.equal(queriesUrl.searchParams.get('page'), 'observability');
  assert.equal(queriesUrl.searchParams.get('pipeline'), 'pl-orders');

  const historyUrl = new URL(withObservabilityTabInUrl('history', queriesUrl.toString()));
  assert.equal(historyUrl.searchParams.get('qtab'), 'history');
  assert.equal(historyUrl.searchParams.get('page'), 'observability');

  const incidentsUrl = new URL(withObservabilityTabInUrl('incidents', historyUrl.toString()));
  assert.equal(incidentsUrl.searchParams.get('qtab'), 'incidents');
  assert.equal(incidentsUrl.searchParams.get('page'), 'observability');

  const defaultUrl = new URL(withObservabilityTabInUrl('realtime', incidentsUrl.toString()));
  assert.equal(defaultUrl.searchParams.get('qtab'), null);
  assert.equal(defaultUrl.searchParams.get('page'), 'observability');
});

test('步骤 19 增量注册恢复与容灾页签，不改变内置四个页签', () => {
  assert.equal(RECOVERY_OBSERVABILITY_TAB, 'recovery');
  assert.deepEqual(RECOVERY_TAB_ITEM, { id: 'recovery', label: '恢复与容灾' });
  assert.deepEqual(recoveryObservabilityTabs().map((tab) => tab.id), ['recovery']);

  // 内置定义保持不变：恢复页签只能通过 extraTabs 追加。
  assert.deepEqual(OBSERVABILITY_TABS.map((tab) => tab.id), ['realtime', 'queries', 'history', 'incidents']);
  const built = buildObservabilityTabs({ extraTabs: recoveryObservabilityTabs() });
  assert.deepEqual(built.map((tab) => tab.id), ['realtime', 'queries', 'history', 'incidents', 'recovery']);
  assert.equal(built[4].label, '恢复与容灾');
  assert.equal(built[4].hint, undefined);

  const withHints = buildObservabilityTabs({
    queriesHint: '44 条查询',
    historyHint: '168 点 · 小时',
    incidentsHint: '3 起未解决',
    extraTabs: recoveryObservabilityTabs(),
  });
  assert.equal(withHints[1].hint, '44 条查询');
  assert.equal(withHints[2].hint, '168 点 · 小时');
  assert.equal(withHints[3].hint, '3 起未解决');
  assert.equal(withHints[4].hint, undefined);

  // 深链接 qtab=recovery 在完整页签集合下可以恢复；默认集合下也不会误判为恢复。
  assert.equal(resolveObservabilityTab('recovery', built), 'recovery');
  assert.equal(isObservabilityTabId('recovery', built), true);
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=recovery', built), 'recovery');
  assert.equal(resolveObservabilityTabFromSearch('?page=observability&qtab=recovery'), 'realtime');
  const recoveryUrl = new URL(withObservabilityTabInUrl('recovery', 'http://lakeview.local/?page=observability'));
  assert.equal(recoveryUrl.searchParams.get('qtab'), 'recovery');
  assert.equal(recoveryUrl.searchParams.get('page'), 'observability');
});
