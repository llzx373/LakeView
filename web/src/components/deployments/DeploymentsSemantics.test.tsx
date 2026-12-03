import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { DeploymentDetail, EvidenceMeta } from '../../types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置部署演示数据',
  window: '部署语义测试',
  isEstimate: true,
  retention: '仅在内置演示环境有效',
};

const at = '2026-12-03T10:00:00Z';

function detail(): DeploymentDetail {
  return {
    deployment: {
      id: 'dep-payment-31',
      pipelineId: 'pl-payment',
      pipelineName: '支付清结算宽表',
      assetId: 'payment',
      version: 'v31',
      gitCommit: 'd0b7f4a1c8e52b936f0d3a6c9e1b4f7a2d5c8e03',
      gitCommitShort: 'd0b7f4a',
      artifactImage: 'registry.lakeview.local/flink/payment-wide:2.3.0-v31',
      artifactDigest: 'sha256:7f2c9e5a',
      environment: 'production',
      environmentLabel: '生产',
      deployedBy: '部署机器人 · lakeview-deployer',
      deployedAt: at,
      approver: '秦溯 · 财务数据域 Owner',
      approvedAt: at,
      changeTicket: 'CHG-2026-1191',
      status: {
        planned: { phase: 'planned', phaseLabel: '计划', state: 'completed', stateLabel: '已完成', at, by: '秦溯', note: '变更单审批通过。', evidence },
        applied: { phase: 'applied', phaseLabel: '已应用', state: 'completed', stateLabel: '已完成', at, by: '部署机器人', note: '作业已应用 v31 定义。', evidence },
        verified: { phase: 'verified', phaseLabel: '已验证', state: 'not-collected', stateLabel: '未采集', at: null, by: '', note: '部署后验证证据未采集：已应用但未验证。', evidence },
        stage: 'applied',
        stageLabel: '已应用',
        appliedNotVerified: true,
        summary: '已应用但未验证：部署已应用，但部署后验证证据未采集，不能展示为已验证',
        note: '已应用不等于已验证。',
        evidence,
      },
      driftState: 'not-collected',
      driftLabel: '未采集 3 项',
      driftDetected: false,
      configChangedCount: 1,
      definitionChangedLines: 2,
      performanceVerdict: 'insufficient-samples',
      performanceVerdictLabel: '样本不足',
      rollbackable: false,
      schemaChangeCount: 1,
      note: '该部署已应用但未验证。',
      evidence,
    },
    artifact: {
      image: 'registry.lakeview.local/flink/payment-wide:2.3.0-v31',
      digest: 'sha256:7f2c9e5a1d8b4f0c6a3e9d2b5f8c1a4e7d0b3f6c9a2e5d8b1f4c7a0e3d6b9f12',
      registry: 'registry.lakeview.local',
      builtAt: at,
      builtFromCommit: 'd0b7f4a1c8e52b936f0d3a6c9e1b4f7a2d5c8e03',
      evidence,
    },
    configDiff: {
      state: 'collected',
      fromVersion: 'v30',
      toVersion: 'v31',
      items: [{
        field: 'spec.checkpoint.interval',
        label: 'Checkpoint 间隔',
        category: 'checkpoint',
        categoryLabel: 'Checkpoint',
        changeType: 'modified',
        changeTypeLabel: '修改',
        before: '15s',
        after: '10s',
        sensitive: false,
        risk: 'medium',
        riskLabel: '中风险',
        riskNote: '降低 Checkpoint 间隔可能增加开销。',
        evidence,
      }, {
        field: 'spec.source.authReference',
        label: '认证引用',
        category: 'auth',
        categoryLabel: '认证引用',
        changeType: 'modified',
        changeTypeLabel: '修改',
        before: 'ref://secret/lakeview/prod/payment-kafka#credential=payment-consumer-v3',
        after: 'ref://secret/lakeview/prod/payment-kafka#credential=payment-consumer-v4',
        sensitive: true,
        secretReference: 'payment-consumer-v4',
        risk: 'medium',
        riskLabel: '中风险',
        riskNote: '认证引用轮换：只登记引用，不展示明文密钥。',
        evidence,
      }],
      changedCount: 2,
      riskCount: 2,
      highestRisk: 'medium',
      highestRiskLabel: '中风险',
      secretHandlingNote: '配置差异只允许出现密钥引用，不得出现明文密钥。',
      evidence,
    },
    definitionDiff: {
      state: 'collected',
      fromVersion: 'v30',
      toVersion: 'v31',
      beforeText: 'SELECT payment_id, amount\nFROM lakeview.stg.payment_cdc',
      afterText: 'SELECT payment_id, amount, fee_amount\nFROM lakeview.stg.payment_cdc',
      lines: [
        { kind: 'removed', kindLabel: '删除', beforeLineNumber: 1, afterLineNumber: null, before: 'SELECT payment_id, amount', after: '', summary: '第 1 行删除：SELECT payment_id, amount' },
        { kind: 'added', kindLabel: '新增', beforeLineNumber: null, afterLineNumber: 1, before: '', after: 'SELECT payment_id, amount, fee_amount', summary: '第 1 行新增：SELECT payment_id, amount, fee_amount' },
      ],
      addedLines: 1,
      removedLines: 1,
      changedLines: 2,
      summary: '相对 v30 变更 2 行：新增 1 行、删除 1 行',
      note: '定义差异只说明声明变化。',
      evidence,
    },
    performanceImpact: {
      state: 'collected',
      verdict: 'insufficient-samples',
      verdictLabel: '样本不足',
      before: {
        label: 'before', labelText: '部署前窗口', from: at, to: at, durationMinutes: 1440, sampleCount: 144,
        samplingIntervalMinutes: 10, p95LatencyMs: 196, throughputPerSecond: 8640, failureRatePercent: 0.1,
        window: '部署前窗口', evidence,
      },
      after: {
        label: 'after', labelText: '部署后窗口', from: at, to: at, durationMinutes: 30, sampleCount: 3,
        samplingIntervalMinutes: 10, p95LatencyMs: 238, throughputPerSecond: 7920, failureRatePercent: 0.2,
        window: '部署后窗口', evidence,
      },
      p95ChangePercent: 21.43,
      throughputChangePercent: -8.33,
      failureRateChangePoints: 0.1,
      minSamplesPerWindow: 12,
      p95RegressionThresholdPercent: 20,
      throughputDropThresholdPercent: 15,
      failureRateRiseThresholdPoints: 1,
      associationNote: '两个窗口样本数均 ≥ 12 时判定。',
      causalityNote: '相关性观测，非因果证明：要建立因果关系需要变更对照或回放实验。',
      reason: '样本不足：部署前 144 个样本、部署后 3 个样本，低于最低要求 12 个；少量样本不能作为退化或关联结论。',
      evidence,
    },
    rollback: {
      state: 'collected',
      rollbackable: false,
      rollbackableReason: '存在 1 个候选历史版本，但没有可用回滚目标：摘要未解析。',
      requiresApproval: true,
      approvalNote: '回滚必须人工审批。',
      targets: [{
        deploymentId: 'dep-payment-30', version: 'v30', gitCommitShort: '8c15e2b',
        artifactImage: 'registry.lakeview.local/flink/payment-wide:2.3.0-v30', artifactDigest: '',
        deployedAt: at, verified: true, eligible: false, reason: 'Artifact 摘要未能在演示仓库中解析。',
      }],
      recommendedTarget: null,
      lastRollback: null,
      history: [{ rollbackId: 'rb-payment-1', result: 'failed', resultLabel: '回滚失败', requestedAt: at, completedAt: at, fromVersion: 'v31', toVersion: 'v30', fromDeploymentId: 'dep-payment-31', toDeploymentId: 'dep-payment-30', operator: '周航', approver: '何敏', failureReason: 'Artifact 拉取失败（演示 404）。', note: '回滚未生效。', evidence }],
      impact: {
        state: 'collected',
        targetAssetId: 'payment',
        targetAssetName: 'payment_wide',
        downstreamCount: 3,
        visibleConsumerCount: 2,
        maskedConsumerCount: 1,
        maxDistance: 2,
        consumerNames: ['财务清结算日报'],
        impactNote: '影响范围复用血缘影响分析。',
        evidence,
      },
      executionBoundary: '回滚属于高风险操作：本页只登记待审批申请，绝不执行回滚、不切换 Artifact、不回退配置。',
      note: '当前部署不可回滚。',
      evidence,
    },
    drift: {
      state: 'collected',
      pipelineId: 'pl-payment',
      deploymentId: 'dep-payment-31',
      version: 'v31',
      environment: 'production',
      items: [
        {
          field: 'spec.parallelism', label: '并行度', category: 'parallelism', categoryLabel: '并行度',
          definedValue: '6', actualValue: '6', state: 'matches', stateLabel: '一致',
          note: '并行度一致。', source: '内置部署演示数据 · 演示运行快照', evidence,
        },
        {
          field: 'spec.taskManager.memoryMb', label: 'TaskManager 内存', category: 'resource', categoryLabel: '资源配置',
          definedValue: '6144', actualValue: '', state: 'not-collected', stateLabel: '未采集',
          note: '资源配置实际值未采集。', source: '内置部署演示数据 · 演示运行快照', evidence,
        },
      ],
      matchedCount: 1,
      driftedCount: 0,
      notCollectedCount: 1,
      driftDetected: false,
      summary: '已比对 1 项一致；另有 1 项未采集，不能判定为一致',
      actualSourceNote: '实际运行值来源：内置部署演示数据（控制面内置的部署演示快照）；不是实时采集。',
      note: '未采集不等于一致。',
      evidence,
    },
    schemaChanges: [{
      state: 'collected',
      changeRequestId: 'scr-payment-fee-amount',
      changeRequestTitle: '新增 fee_amount 字段',
      assetId: 'payment',
      assetName: 'payment_wide',
      status: 'pending',
      statusLabel: '待审批',
      note: '关联不等于变更已应用。',
      evidence,
    }],
    separationNote: '计划、已应用与已验证必须分开登记：已应用不等于已验证。',
    note: '',
    evidence,
  };
}

async function loadPanels() {
  return await server.ssrLoadModule('/src/components/deployments/DeploymentPanels.tsx') as typeof import('./DeploymentPanels.tsx');
}

async function renderPanels(value: DeploymentDetail) {
  const {
    DeploymentHero,
    DeploymentStatusTimeline,
    DeploymentConfigDiffPanel,
    DeploymentDefinitionDiffPanel,
    DeploymentPerformancePanel,
    DeploymentRollbackPanel,
    DeploymentDriftPanel,
    DeploymentSchemaChangesPanel,
  } = await loadPanels();
  return renderToStaticMarkup(createElement('div', null,
    createElement(DeploymentHero, { detail: value }),
    createElement(DeploymentStatusTimeline, { status: value.deployment.status }),
    createElement(DeploymentConfigDiffPanel, { diff: value.configDiff }),
    createElement(DeploymentDefinitionDiffPanel, { diff: value.definitionDiff }),
    createElement(DeploymentPerformancePanel, { impact: value.performanceImpact }),
    createElement(DeploymentRollbackPanel, { rollback: value.rollback, onRequest: () => {} }),
    createElement(DeploymentDriftPanel, { drift: value.drift, state: 'collected', reason: '', evidence }),
    createElement(DeploymentSchemaChangesPanel, { changes: value.schemaChanges }),
  ));
}

test('部署详情展示三状态、Artifact 摘要、配置差异与密钥引用', async () => {
  const html = await renderPanels(detail());
  assert.match(html, /部署三状态时间线/);
  assert.match(html, /计划 · 已完成/);
  assert.match(html, /已验证 · 未采集/);
  assert.match(html, /已应用但未验证/);
  assert.match(html, /artifactImage|Artifact 镜像/);
  assert.match(html, /sha256:7f2c9e5a/);
  assert.match(html, /配置差异/);
  assert.match(html, /<th scope="col">字段路径<\/th>/);
  assert.match(html, /<th scope="col">风险<\/th>/);
  assert.match(html, /15s/);
  assert.match(html, /10s/);
  assert.match(html, /中风险/);
  assert.match(html, /降低 Checkpoint 间隔可能增加开销/);
  assert.match(html, /密钥只以引用出现/);
  assert.match(html, /payment-consumer-v4/);
  assert.match(html, /配置差异文本说明/);
});

test('定义差异同时提供真实前后文本、行号与逐行摘要', async () => {
  const html = await renderPanels(detail());
  assert.match(html, /定义 SQL 差异/);
  assert.match(html, /<pre[^>]*aria-label="部署前定义 SQL"/);
  assert.match(html, /<pre[^>]*aria-label="部署后定义 SQL"/);
  assert.match(html, /fee_amount/);
  assert.match(html, /变更 2 行（新增 1 \/ 删除 1）/);
  assert.match(html, /<th scope="col">前值行号<\/th>/);
  assert.match(html, /第 1 行新增/);
});

test('性能影响卡声明样本不足与「相关性观测，非因果证明」', async () => {
  const html = await renderPanels(detail());
  assert.match(html, /部署前后性能对比/);
  assert.match(html, /样本不足/);
  assert.match(html, /144 个样本/);
  assert.match(html, /3 个样本/);
  assert.match(html, /最低要求 12/);
  assert.match(html, /相关性观测，非因果证明/);
  assert.match(html, /不是因果证明|非因果证明/);
  assert.match(html, /判定规则/);
});

test('回滚证据卡展示不可回滚原因、影响范围与历史失败记录', async () => {
  const html = await renderPanels(detail());
  assert.match(html, /回滚证据/);
  assert.match(html, /不可回滚/);
  assert.match(html, /Artifact 摘要未能在演示仓库中解析/);
  assert.match(html, /下游 3 个消费者/);
  assert.match(html, /财务清结算日报/);
  assert.match(html, /回滚失败/);
  assert.match(html, /Artifact 拉取失败/);
  assert.match(html, /只登记待审批申请，绝不执行回滚/);
  assert.match(html, /<button[^>]*disabled=""[^>]*>[\s\S]*提交回滚申请/);
});

test('配置漂移卡与 Schema 变更关联展示三态与待审批状态', async () => {
  const html = await renderPanels(detail());
  assert.match(html, /配置漂移/);
  assert.match(html, /一致 1 项 · 漂移 0 项 · 未采集 1 项/);
  assert.match(html, /实际值未采集/);
  assert.match(html, /未采集不等于一致/);
  assert.match(html, /scr-payment-fee-amount/);
  assert.match(html, /待审批/);
  assert.match(html, /关联不等于变更已应用/);
});

test('未采集区块使用 DataStatePanel，不伪造零值', async () => {
  const { DeploymentDriftPanel, DeploymentPerformancePanel } = await loadPanels();
  const value = detail();
  const html = renderToStaticMarkup(createElement('div', null,
    createElement(DeploymentDriftPanel, { drift: null, state: 'not-collected', reason: '该链路当前没有已应用部署：没有实际运行值可对比。', evidence }),
    createElement(DeploymentPerformancePanel, {
      impact: {
        ...value.performanceImpact,
        state: 'not-collected',
        verdict: 'insufficient-samples',
        reason: '两个窗口都没有采集到性能样本：无法做部署前后对比。',
        before: { ...value.performanceImpact.before, from: null, to: null, sampleCount: 0, p95LatencyMs: null, throughputPerSecond: null, failureRatePercent: null },
        after: { ...value.performanceImpact.after, from: null, to: null, sampleCount: 0, p95LatencyMs: null, throughputPerSecond: null, failureRatePercent: null },
      },
    }),
  ));
  assert.match(html, /data-state-panel/);
  assert.match(html, /没有实际运行值可对比/);
  assert.match(html, /两个窗口都没有采集到性能样本/);
  assert.match(html, /未采集/);
});

test('回滚申请对话框声明影响范围、审批要求与「只登记 · 不执行」', async () => {
  const { RollbackRequestDialog } = await server.ssrLoadModule('/src/components/deployments/RollbackRequestDialog.tsx') as typeof import('./RollbackRequestDialog.tsx');
  const value = detail();
  value.rollback.rollbackable = true;
  value.rollback.recommendedTarget = { ...value.rollback.targets[0], eligible: true, artifactDigest: 'sha256:ok', reason: '已验证。' };
  value.rollback.targets = [value.rollback.recommendedTarget];
  const html = renderToStaticMarkup(createElement(RollbackRequestDialog, {
    detail: value,
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(html, /<dialog[^>]*aria-modal="true"/);
  assert.match(html, /不会执行回滚、不会切换 Artifact、不会回退配置/);
  assert.match(html, /影响范围（提交前预览）/);
  assert.match(html, /下游影响/);
  assert.match(html, /需要人工审批/);
  assert.match(html, /仅登记申请 · 未执行/);
  assert.match(html, /只登记 · 不执行/);
  assert.match(html, /风险提示|执行边界/);
  assert.match(html, /<select[^>]*aria-label="选择回滚目标版本"/);
});

test('链路创建器不再承诺无证据的可回滚，并指向部署版本页签', async () => {
  const { default: PipelineBuilder } = await server.ssrLoadModule('/src/components/PipelineBuilder.tsx') as typeof import('../PipelineBuilder.tsx');
  const html = renderToStaticMarkup(createElement(PipelineBuilder, {
    onClose: () => {},
    onSubmit: async () => {},
  }));
  assert.match(html, /定义与差异可审计 · 回滚需审批与证据/);
  assert.doesNotMatch(html, /声明式编排 · 可审计 · 可回滚/);
  assert.match(html, /部署版本/);
  assert.match(html, /创建不等于部署/);
  assert.doesNotMatch(html, /创建链路后自动部署/);
});
