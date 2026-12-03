import assert from 'node:assert/strict';
import test from 'node:test';
import { DECLARATIVE_PIPELINE_TAB, DEPLOYMENTS_PIPELINE_TAB, PIPELINE_TABS, RUNS_PIPELINE_TAB, STREAMING_PIPELINE_TAB, TOPOLOGY_PIPELINE_TAB, buildPipelineTabs, describeRunsTabHint, getPipelineTabFromSearch, isPipelineTabId, resolvePipelineTab, withPipelineTabInUrl } from './pipelineTabs.ts';

test('数据链路页签先保留拓扑视图，再追加运行历史、流处理正确性、声明式刷新与部署版本', () => {
  assert.deepEqual(PIPELINE_TABS.map((tab) => tab.id), [TOPOLOGY_PIPELINE_TAB, RUNS_PIPELINE_TAB, STREAMING_PIPELINE_TAB, DECLARATIVE_PIPELINE_TAB, DEPLOYMENTS_PIPELINE_TAB]);
  assert.equal(PIPELINE_TABS[0].label, '拓扑视图');
  assert.equal(PIPELINE_TABS[1].label, '运行历史');
  assert.equal(PIPELINE_TABS[2].label, '流处理正确性');
  assert.equal(PIPELINE_TABS[3].label, '声明式刷新');
  assert.equal(PIPELINE_TABS[4].label, '部署版本');
  const built = buildPipelineTabs();
  assert.deepEqual(built.map((tab) => tab.id), ['topology', 'runs', 'streaming', 'declarative', 'deployments']);
  assert.equal(built[1].hint, undefined);
  assert.equal(built[2].hint, undefined);
  assert.equal(built[3].hint, undefined);
  assert.equal(built[4].hint, undefined);
});

test('运行历史提示只作用于运行历史页签', () => {
  const built = buildPipelineTabs({ runsHint: ' 12 次运行 ' });
  assert.equal(built[0].hint, undefined);
  assert.equal(built[1].hint, '12 次运行');
  assert.equal(built[3].hint, undefined);
  assert.equal(buildPipelineTabs({ runsHint: '   ' })[1].hint, undefined);
  // 传入提示不得修改注册表本身（步骤 08/16/17 会继续复用同一份注册表）。
  assert.equal(PIPELINE_TABS[1].hint, undefined);
});

test('后续步骤的额外页签追加在内置页签之后，且忽略重复与空 id', () => {
  const built = buildPipelineTabs({
    extraTabs: [
      { id: 'stream-correctness', label: '流处理正确性（扩展）' },
      { id: 'runs', label: '重复的运行历史' },
      { id: 'streaming', label: '重复的流处理正确性' },
      { id: 'declarative', label: '重复的声明式刷新' },
      { id: 'deployments', label: '重复的部署版本' },
      { id: '   ', label: '空页签' },
    ],
  });
  assert.deepEqual(built.map((tab) => tab.id), ['topology', 'runs', 'streaming', 'declarative', 'deployments', 'stream-correctness']);
  assert.equal(built[5].label, '流处理正确性（扩展）');
});

test('页签解析对未知 id 回落到默认拓扑视图', () => {
  assert.equal(resolvePipelineTab('runs'), 'runs');
  assert.equal(resolvePipelineTab('  runs  '), 'runs');
  assert.equal(resolvePipelineTab('declarative'), 'declarative');
  assert.equal(resolvePipelineTab('deployments'), 'deployments');
  assert.equal(resolvePipelineTab('deployment'), 'topology');
  assert.equal(resolvePipelineTab(''), 'topology');
  assert.equal(resolvePipelineTab(null), 'topology');
  assert.equal(resolvePipelineTab(undefined, []), 'topology');
  assert.equal(resolvePipelineTab('runs', [{ id: 'overview', label: '概览' }]), 'overview');
  assert.equal(isPipelineTabId('runs'), true);
  assert.equal(isPipelineTabId('declarative'), true);
  assert.equal(isPipelineTabId('deployments'), true);
  assert.equal(isPipelineTabId('deployment'), false);
  assert.equal(isPipelineTabId(null), false);
});

test('运行历史页签提示区分未采集、运行中与已采集', () => {
  assert.equal(describeRunsTabHint(null), undefined);
  assert.equal(describeRunsTabHint(undefined), undefined);
  assert.equal(describeRunsTabHint({ available: false, totalRuns: 12 }), undefined);
  assert.equal(describeRunsTabHint({ totalRuns: 0 }), '未采集');
  assert.equal(describeRunsTabHint({ totalRuns: 12 }), '12 次运行');
  assert.equal(describeRunsTabHint({ totalRuns: 12, runningCount: 1 }), '12 次运行 · 1 运行中');
  assert.equal(describeRunsTabHint({ totalRuns: 12, runningCount: 0 }), '12 次运行');
  assert.equal(describeRunsTabHint({ totalRuns: Number.NaN }), undefined);
});

test('步骤 23：ptab 深链接可恢复运行历史 / 部署版本页签', () => {
  assert.equal(getPipelineTabFromSearch('?page=pipelines&pipeline=pl-payment&ptab=runs'), 'runs');
  assert.equal(getPipelineTabFromSearch('?ptab=%20deployments%20'), 'deployments');
  assert.equal(getPipelineTabFromSearch('?ptab='), undefined);
  assert.equal(getPipelineTabFromSearch(''), undefined);
  assert.equal(withPipelineTabInUrl('runs', 'http://localhost:5173/?page=pipelines&pipeline=pl-payment#proof'), '/?page=pipelines&pipeline=pl-payment&ptab=runs#proof');
  assert.equal(withPipelineTabInUrl('topology', 'http://localhost:5173/?page=pipelines&ptab=runs'), '/?page=pipelines');
  assert.equal(resolvePipelineTab('runs'), 'runs');
  assert.equal(resolvePipelineTab('nope'), 'topology');
});
