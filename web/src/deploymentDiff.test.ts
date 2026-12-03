import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  ConfigDiff,
  ConfigDiffItem,
  ConfigDrift,
  ConfigDriftItem,
  DefinitionDiff,
  DeploymentDetail,
  DeploymentPhaseRecord,
  DeploymentRollbackRequest,
  DeploymentStatus,
  PerformanceImpact,
  RollbackHistoryEntry,
  RollbackImpact,
  RollbackState,
} from './types.ts';
import {
  canRequestRollback,
  checkPerformanceWindow,
  configCategoryLabel,
  configChangeTypeLabel,
  configRiskLabel,
  configRiskTone,
  definitionChangeKindLabel,
  describeConfigDiff,
  describeConfigDiffItem,
  describeConfigDrift,
  describeDefinitionDiff,
  describeDefinitionDiffLine,
  describeDeploymentPhase,
  describeDeploymentPhaseBadges,
  describeDeploymentStatus,
  describeDriftItem,
  describePerformanceImpact,
  describeRollbackHistoryEntry,
  describeRollbackImpact,
  describeRollbackRequest,
  describeRollbackState,
  describeRollbackTarget,
  deploymentEnvironmentLabel,
  deploymentPhaseLabel,
  deploymentPhaseStateLabel,
  driftStateLabel,
  driftStateTone,
  formatDeploymentMetric,
  formatDeploymentSignedPercent,
  formatDeploymentSignedPoints,
  formatDeploymentTimestamp,
  looksLikeSecretReference,
  performanceVerdictLabel,
  performanceVerdictTone,
  resolveDefaultDeploymentId,
  resolveDeploymentSelection,
  rollbackResultLabel,
  rollbackResultTone,
  summarizeRollbackImpact,
} from './deploymentDiff.ts';

const evidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置部署演示数据',
  window: '部署语义测试',
  isEstimate: true,
  retention: '仅在内置演示环境有效',
};

function phase(overrides: Partial<DeploymentPhaseRecord>): DeploymentPhaseRecord {
  return {
    phase: 'planned',
    phaseLabel: '计划',
    state: 'completed',
    stateLabel: '已完成',
    at: '2026-12-01T10:00:00Z',
    by: '张岚',
    note: '计划已登记。',
    evidence,
    ...overrides,
  };
}

function status(overrides: Partial<DeploymentStatus> = {}): DeploymentStatus {
  return {
    planned: phase({ phase: 'planned', phaseLabel: '计划', at: '2026-11-30T10:00:00Z' }),
    applied: phase({ phase: 'applied', phaseLabel: '已应用', at: '2026-11-30T11:00:00Z' }),
    verified: phase({ phase: 'verified', phaseLabel: '已验证', at: '2026-11-30T11:10:00Z' }),
    stage: 'verified',
    stageLabel: '已验证',
    appliedNotVerified: false,
    summary: '已验证：计划、已应用与部署后验证证据均已登记',
    note: '已验证只代表本次部署的验证项通过。',
    evidence,
    ...overrides,
  };
}

function configItem(overrides: Partial<ConfigDiffItem> = {}): ConfigDiffItem {
  return {
    field: 'spec.checkpoint.interval',
    label: 'Checkpoint 间隔',
    category: 'checkpoint',
    categoryLabel: 'Checkpoint',
    changeType: 'modified',
    changeTypeLabel: '修改',
    before: '10s',
    after: '5s',
    sensitive: false,
    risk: 'medium',
    riskLabel: '中风险',
    riskNote: '降低 Checkpoint 间隔可能增加开销。',
    evidence,
    ...overrides,
  };
}

function configDiff(overrides: Partial<ConfigDiff> = {}): ConfigDiff {
  return {
    state: 'collected',
    fromVersion: 'v41',
    toVersion: 'v42',
    items: [configItem()],
    changedCount: 1,
    riskCount: 1,
    highestRisk: 'medium',
    highestRiskLabel: '中风险',
    secretHandlingNote: '只允许密钥引用。',
    evidence,
    ...overrides,
  };
}

function definitionDiff(overrides: Partial<DefinitionDiff> = {}): DefinitionDiff {
  return {
    state: 'collected',
    fromVersion: 'v1',
    toVersion: 'v2',
    beforeText: 'SELECT a',
    afterText: 'SELECT b',
    lines: [
      { kind: 'removed', kindLabel: '删除', beforeLineNumber: 1, afterLineNumber: null, before: 'SELECT a', after: '', summary: '第 1 行删除：SELECT a' },
      { kind: 'added', kindLabel: '新增', beforeLineNumber: null, afterLineNumber: 1, before: '', after: 'SELECT b', summary: '第 1 行新增：SELECT b' },
    ],
    addedLines: 1,
    removedLines: 1,
    changedLines: 2,
    summary: '相对 v1 变更 2 行：新增 1 行、删除 1 行',
    note: '定义差异只说明声明变化。',
    evidence,
    ...overrides,
  };
}

function performance(overrides: Partial<PerformanceImpact> = {}): PerformanceImpact {
  return {
    state: 'collected',
    verdict: 'associated',
    verdictLabel: '关联（时间窗口观察）',
    before: {
      label: 'before', labelText: '部署前窗口', from: '2026-11-29T00:00:00Z', to: '2026-11-30T00:00:00Z',
      durationMinutes: 1440, sampleCount: 144, samplingIntervalMinutes: 10,
      p95LatencyMs: 302, throughputPerSecond: 12840, failureRatePercent: 0.4,
      window: '部署前窗口 · 144 个样本', evidence,
    },
    after: {
      label: 'after', labelText: '部署后窗口', from: '2026-11-30T00:00:00Z', to: '2026-12-01T00:00:00Z',
      durationMinutes: 1440, sampleCount: 144, samplingIntervalMinutes: 10,
      p95LatencyMs: 512, throughputPerSecond: 11290, failureRatePercent: 1.1,
      window: '部署后窗口 · 144 个样本', evidence,
    },
    p95ChangePercent: 69.5364,
    throughputChangePercent: -12.0717,
    failureRateChangePoints: 0.7,
    minSamplesPerWindow: 12,
    p95RegressionThresholdPercent: 20,
    throughputDropThresholdPercent: 15,
    failureRateRiseThresholdPoints: 1,
    associationNote: '两个窗口样本数均 ≥ 12 时判定。',
    causalityNote: '相关性观测，非因果证明：需要变更对照或回放实验。',
    evidence,
    ...overrides,
  };
}

function drift(overrides: Partial<ConfigDrift> = {}): ConfigDrift {
  return {
    state: 'collected',
    pipelineId: 'pl-events',
    deploymentId: 'dep-events-23',
    version: 'v23',
    environment: 'production',
    items: [],
    matchedCount: 0,
    driftedCount: 0,
    notCollectedCount: 0,
    driftDetected: false,
    summary: '',
    actualSourceNote: '内置部署演示数据 · 演示运行快照。',
    note: '未采集不等于一致。',
    evidence,
    ...overrides,
  };
}

function driftItem(overrides: Partial<ConfigDriftItem> = {}): ConfigDriftItem {
  return {
    field: 'spec.parallelism',
    label: '并行度',
    category: 'parallelism',
    categoryLabel: '并行度',
    definedValue: '12',
    actualValue: '16',
    state: 'drifted',
    stateLabel: '已漂移',
    note: '实际并行度高于定义值。',
    source: '内置部署演示数据 · 演示运行快照',
    evidence,
    ...overrides,
  };
}

function rollbackImpact(overrides: Partial<RollbackImpact> = {}): RollbackImpact {
  return {
    state: 'collected',
    targetAssetId: 'orders',
    targetAssetName: 'fact_orders',
    downstreamCount: 4,
    visibleConsumerCount: 3,
    maskedConsumerCount: 1,
    maxDistance: 2,
    consumerNames: ['orders_daily 经营分析看板', 'v_order_payment_daily'],
    impactNote: '影响范围复用血缘影响分析。',
    evidence,
    ...overrides,
  };
}

function rollback(overrides: Partial<RollbackState> = {}): RollbackState {
  return {
    state: 'collected',
    rollbackable: true,
    rollbackableReason: 'v41 已完成验证且摘要可解析。',
    requiresApproval: true,
    approvalNote: '需要人工审批。',
    targets: [{ deploymentId: 'dep-orders-41', version: 'v41', gitCommitShort: '4a17e9c', artifactImage: 'img', artifactDigest: 'sha256:1', deployedAt: '2026-11-28T00:00:00Z', verified: true, eligible: true, reason: '已验证。' }],
    recommendedTarget: { deploymentId: 'dep-orders-41', version: 'v41', gitCommitShort: '4a17e9c', artifactImage: 'img', artifactDigest: 'sha256:1', deployedAt: '2026-11-28T00:00:00Z', verified: true, eligible: true, reason: '已验证。' },
    lastRollback: null,
    history: [],
    impact: rollbackImpact(),
    executionBoundary: '只登记待审批申请，绝不执行回滚。',
    note: '没有历史回滚。',
    evidence,
    ...overrides,
  };
}

function historyEntry(overrides: Partial<RollbackHistoryEntry> = {}): RollbackHistoryEntry {
  return {
    rollbackId: 'rb-1',
    result: 'failed',
    resultLabel: '回滚失败',
    requestedAt: '2026-12-01T10:00:00Z',
    completedAt: '2026-12-01T10:06:00Z',
    fromVersion: 'v19',
    toVersion: 'v18',
    fromDeploymentId: 'dep-archive-19',
    toDeploymentId: 'dep-archive-18',
    operator: '周航',
    approver: '何敏',
    failureReason: 'Artifact 拉取失败。',
    note: '回滚未生效。',
    evidence,
    ...overrides,
  };
}

// ---------------------------------------------------------------------------
// 枚举标签
// ---------------------------------------------------------------------------

test('部署枚举标签覆盖未知值', () => {
  assert.equal(deploymentEnvironmentLabel('production'), '生产');
  assert.equal(deploymentEnvironmentLabel('unknown'), '未知环境');
  assert.equal(deploymentPhaseLabel('applied'), '已应用');
  assert.equal(deploymentPhaseLabel('verified'), '已验证');
  assert.equal(deploymentPhaseLabel('rewinding'), '未知阶段');
  assert.equal(deploymentPhaseStateLabel('not-collected'), '未采集');
  assert.equal(deploymentPhaseStateLabel('failed'), '未知状态');
  assert.equal(configCategoryLabel('auth'), '认证引用');
  assert.equal(configCategoryLabel('retry'), '未知分类');
  assert.equal(configChangeTypeLabel('added'), '新增');
  assert.equal(configChangeTypeLabel('renamed'), '未知变更');
  assert.equal(configRiskLabel('high'), '高风险');
  assert.equal(configRiskLabel('critical'), '未知风险');
  assert.equal(configRiskTone('high'), 'danger');
  assert.equal(configRiskTone('none'), 'healthy');
  assert.equal(definitionChangeKindLabel('context'), '未变更');
  assert.equal(definitionChangeKindLabel('moved'), '未知行');
  assert.equal(performanceVerdictLabel('insufficient-samples'), '样本不足');
  assert.equal(performanceVerdictLabel('caused'), '未知判定');
  assert.equal(performanceVerdictTone('associated'), 'warning');
  assert.equal(performanceVerdictTone('nonsense'), 'neutral');
  assert.equal(driftStateLabel('drifted'), '已漂移');
  assert.equal(driftStateLabel('mixed'), '未知状态');
  assert.equal(driftStateTone('matches'), 'healthy');
  assert.equal(rollbackResultLabel('failed'), '回滚失败');
  assert.equal(rollbackResultLabel('partial'), '未知结果');
  assert.equal(rollbackResultTone('succeeded'), 'healthy');
  assert.equal(rollbackResultTone('failed'), 'danger');
});

// ---------------------------------------------------------------------------
// 格式化
// ---------------------------------------------------------------------------

test('部署格式化区分未采集与零值', () => {
  assert.equal(formatDeploymentTimestamp(null), '未采集');
  assert.equal(formatDeploymentTimestamp('not-a-date'), '时间无法解析');
  assert.match(formatDeploymentTimestamp('2026-12-03T10:00:00Z'), /^2026-12-03 \d{2}:\d{2}:\d{2}$/);
  assert.equal(formatDeploymentMetric(null, 'ms'), '未采集');
  assert.equal(formatDeploymentMetric(0, 'ms'), '0 ms');
  assert.equal(formatDeploymentMetric(12840, 'evt/s'), '12,840 evt/s');
  assert.equal(formatDeploymentSignedPercent(null), '未采集');
  assert.equal(formatDeploymentSignedPercent(0), '0.0%');
  assert.equal(formatDeploymentSignedPercent(69.5364), '+69.5%');
  assert.equal(formatDeploymentSignedPercent(-4.2), '−4.2%');
  assert.equal(formatDeploymentSignedPoints(null), '未采集');
  assert.equal(formatDeploymentSignedPoints(0.7), '+0.7 个百分点');
  assert.equal(formatDeploymentSignedPoints(-1.2), '−1.2 个百分点');
  assert.equal(looksLikeSecretReference('ref://secret/a'), true);
  assert.equal(looksLikeSecretReference('vault://lakeview/prod'), true);
  assert.equal(looksLikeSecretReference('hunter2'), false);
  assert.equal(looksLikeSecretReference(null), false);
});

// ---------------------------------------------------------------------------
// 三状态
// ---------------------------------------------------------------------------

test('三状态文案：已验证、计划中与已应用但未验证', () => {
  const verified = describeDeploymentStatus(status());
  assert.equal(verified.stageLabel, '已验证');
  assert.equal(verified.tone, 'healthy');
  assert.equal(verified.appliedNotVerified, false);
  assert.equal(verified.verifiedText, '已验证');
  assert.equal(verified.planned.reached, true);
  assert.equal(verified.verified.atText.startsWith('2026-11-30'), true);

  const planned = describeDeploymentStatus(status({
    applied: phase({ phase: 'applied', phaseLabel: '已应用', state: 'pending', stateLabel: '未开始', at: null, by: '' }),
    verified: phase({ phase: 'verified', phaseLabel: '已验证', state: 'pending', stateLabel: '未开始', at: null, by: '' }),
    stage: 'planned',
    stageLabel: '计划',
    appliedNotVerified: false,
    summary: '计划中：部署计划已登记，尚未应用',
  }));
  assert.equal(planned.stageLabel, '计划中');
  assert.equal(planned.tone, 'neutral');
  assert.equal(planned.applied.reached, false);

  const unverified = describeDeploymentStatus(status({
    verified: phase({ phase: 'verified', phaseLabel: '已验证', state: 'not-collected', stateLabel: '未采集', at: null, by: '' }),
    stage: 'applied',
    stageLabel: '已应用',
    appliedNotVerified: true,
    summary: '部署已应用，等待验证。',
  }));
  assert.equal(unverified.appliedNotVerified, true);
  assert.equal(unverified.stageLabel, '已应用但未验证');
  assert.equal(unverified.tone, 'warning');
  assert.match(unverified.summary, /^已应用但未验证/);
  assert.equal(unverified.summary.includes('已验证：'), false);
  assert.equal(unverified.verifiedText, '验证证据未采集');
});

test('三状态防御：后端误报已验证时仍按未验证展示', () => {
  const contradictory = describeDeploymentStatus(status({
    stage: 'verified',
    appliedNotVerified: true,
    summary: '已验证：部署成功',
    verified: phase({ phase: 'verified', state: 'not-collected', stateLabel: '未采集', at: null, by: '' }),
  }));
  assert.equal(contradictory.appliedNotVerified, true);
  assert.equal(contradictory.stageLabel, '已应用但未验证');
  assert.equal(contradictory.summary.startsWith('已应用但未验证'), true);
  assert.equal(contradictory.tone, 'warning');

  const incomplete = describeDeploymentStatus(status({ stage: 'applied', appliedNotVerified: false, verified: phase({ phase: 'verified', state: 'pending', stateLabel: '未开始', at: null }) }));
  assert.equal(incomplete.stageLabel, '已应用但未验证');
  assert.equal(incomplete.tone, 'warning');

  const badges = describeDeploymentPhaseBadges(status({ appliedNotVerified: true, stage: 'applied', verified: phase({ phase: 'verified', state: 'not-collected', stateLabel: '未采集', at: null }) }));
  assert.deepEqual(badges.map((badge) => badge.phase), ['planned', 'applied', 'verified']);
  assert.equal(badges[2].reached, false);
  assert.equal(badges[2].stateLabel, '未采集');
});

test('三状态与阶段描述处理空值', () => {
  const empty = describeDeploymentStatus(null);
  assert.equal(empty.stageLabel, '状态未采集');
  assert.equal(empty.tone, 'neutral');
  assert.equal(empty.summary, '部署状态未采集');
  assert.equal(empty.verifiedText, '未采集');
  assert.equal(empty.applied.atText, '未采集');

  const unknown = describeDeploymentStatus(status({
    stage: 'rewinding' as never,
    appliedNotVerified: false,
    applied: phase({ phase: 'applied', phaseLabel: '已应用', state: 'pending', stateLabel: '未开始', at: null, by: '' }),
    verified: phase({ phase: 'verified', state: 'pending', stateLabel: '未开始', at: null }),
  }));
  assert.equal(unknown.stageLabel, '未知阶段');

  const phaseDescription = describeDeploymentPhase(null);
  assert.equal(phaseDescription.stateLabel, '未采集');
  assert.equal(phaseDescription.reached, false);
});

// ---------------------------------------------------------------------------
// 配置差异
// ---------------------------------------------------------------------------

test('配置差异条目区分新增、删除、修改与未知变更类型', () => {
  const modified = describeConfigDiffItem(configItem());
  assert.equal(modified.changeText, '10s → 5s');
  assert.equal(modified.riskText, '中风险：降低 Checkpoint 间隔可能增加开销。');
  assert.equal(modified.tone, 'warning');
  assert.equal(modified.secretText, '');

  const added = describeConfigDiffItem(configItem({ changeType: 'added', changeTypeLabel: '新增', before: '', after: '60000' }));
  assert.equal(added.changeText, '新增 60000');
  assert.equal(added.beforeText, '—');

  const removed = describeConfigDiffItem(configItem({ changeType: 'removed', changeTypeLabel: '删除', after: '' }));
  assert.equal(removed.changeText, '删除 10s');
  assert.equal(removed.afterText, '—');

  const unknownType = describeConfigDiffItem(configItem({ changeType: 'renamed' as never, before: 'a', after: 'b' }));
  assert.equal(unknownType.changeText, 'a → b（未知变更类型）');

  const sensitive = describeConfigDiffItem(configItem({ sensitive: true, secretReference: 'orders-cdc-v3' }));
  assert.match(sensitive.secretText, /orders-cdc-v3/);
  assert.match(sensitive.secretText, /不展示明文/);

  const missing = describeConfigDiffItem(null);
  assert.equal(missing.changeText, '配置差异条目未采集');
  assert.equal(missing.tone, 'neutral');
});

test('配置差异汇总处理未采集、无变化与风险等级', () => {
  const missing = describeConfigDiff(null);
  assert.equal(missing.missing, true);
  assert.equal(missing.summary, '配置差异未采集');
  assert.match(missing.secretNote, /密钥引用/);

  const notCollected = describeConfigDiff(configDiff({ state: 'not-collected', reason: '没有前版本配置。' }));
  assert.equal(notCollected.missing, true);
  assert.equal(notCollected.summary, '没有前版本配置。');

  const noChange = describeConfigDiff(configDiff({ items: [], changedCount: 0, riskCount: 0, highestRisk: 'none', highestRiskLabel: '无风险' }));
  assert.equal(noChange.isEmpty, true);
  assert.equal(noChange.tone, 'healthy');
  assert.equal(noChange.changedText, '0 项变化');

  const changed = describeConfigDiff(configDiff());
  assert.equal(changed.isEmpty, false);
  assert.match(changed.summary, /v41 → v42：1 项配置变化/);
  assert.match(changed.summary, /最高 中风险/);
  assert.equal(changed.riskText, '1 项风险 · 最高 中风险');

  const high = describeConfigDiff(configDiff({ items: [configItem({ risk: 'high', riskLabel: '高风险' })], highestRisk: 'high', highestRiskLabel: '高风险' }));
  assert.equal(high.tone, 'danger');
});

// ---------------------------------------------------------------------------
// 定义差异
// ---------------------------------------------------------------------------

test('定义差异区分未采集、无变化与逐行变更', () => {
  const missing = describeDefinitionDiff(null);
  assert.equal(missing.missing, true);
  assert.equal(missing.stateText, '未采集');
  assert.match(missing.summary, /定义差异未采集/);

  const firstVersion = describeDefinitionDiff(definitionDiff({ state: 'not-collected', reason: '首次部署没有前版本。' }));
  assert.equal(firstVersion.missing, true);
  assert.equal(firstVersion.summary, '首次部署没有前版本。');

  const noChange = describeDefinitionDiff(definitionDiff({ lines: [], addedLines: 0, removedLines: 0, changedLines: 0, summary: '与上一版本相比没有定义变化（逐行比对 0 行变更）' }));
  assert.equal(noChange.hasChanges, false);
  assert.equal(noChange.tone, 'healthy');
  assert.equal(noChange.changedText, '0 行变化');

  const changed = describeDefinitionDiff(definitionDiff());
  assert.equal(changed.hasChanges, true);
  assert.equal(changed.tone, 'warning');
  assert.equal(changed.changedText, '变更 2 行（新增 1 / 删除 1）');
  assert.equal(changed.summary, '相对 v1 变更 2 行：新增 1 行、删除 1 行');

  assert.match(describeDefinitionDiffLine(definitionDiff().lines[0]), /删除：第 1 行删除/);
  assert.match(describeDefinitionDiffLine(definitionDiff().lines[1]), /新增：第 1 行新增/);
  assert.equal(describeDefinitionDiffLine(null), '定义差异行未采集');
});

// ---------------------------------------------------------------------------
// 性能对比
// ---------------------------------------------------------------------------

test('性能对比文案包含绝对窗口、样本数与变更幅度', () => {
  const described = describePerformanceImpact(performance());
  assert.equal(described.insufficient, false);
  assert.equal(described.tone, 'warning');
  assert.equal(described.verdictLabel, '关联（时间窗口观察）');
  assert.equal(described.p95.beforeText, '302 ms');
  assert.equal(described.p95.afterText, '512 ms');
  assert.equal(described.p95.changeText, '+69.5%');
  assert.equal(described.p95.tone, 'warning');
  assert.equal(described.throughput.changeText, '−12.1%');
  assert.equal(described.failureRate.changeText, '+0.7 个百分点');
  assert.match(described.sampleText, /部署前 144 个样本 · 部署后 144 个样本（最低要求 12）/);
  assert.match(described.beforeWindowText, /2026-11-29/);
  assert.match(described.afterWindowText, /2026-11-30/);
  assert.match(described.causalityNote, /非因果/);
  assert.match(described.associationNote, /样本数均 ≥ 12/);
  assert.equal(described.p95.label, 'P95 延迟');
});

test('性能对比处理样本不足、空值与未采集', () => {
  const insufficient = describePerformanceImpact(performance({
    verdict: 'insufficient-samples',
    verdictLabel: '样本不足',
    state: 'collected',
    reason: '部署后只有 3 个样本，低于最低要求 12 个。',
    p95ChangePercent: null,
    throughputChangePercent: null,
    failureRateChangePoints: null,
    after: { ...performance().after, sampleCount: 3, p95LatencyMs: null, throughputPerSecond: null, failureRatePercent: null },
  }));
  assert.equal(insufficient.insufficient, true);
  assert.equal(insufficient.tone, 'neutral');
  assert.equal(insufficient.p95.afterText, '未采集');
  assert.equal(insufficient.p95.changeText, '未采集');
  assert.match(insufficient.reason, /低于最低要求/);

  const empty = describePerformanceImpact(null);
  assert.equal(empty.insufficient, true);
  assert.equal(empty.verdictLabel, '未采集');
  assert.equal(empty.sampleText, '样本数未采集');
  assert.match(empty.causalityNote, /非因果/);

  const notCollected = describePerformanceImpact(performance({ state: 'not-collected', verdict: 'insufficient-samples', before: { ...performance().before, from: null, to: null, sampleCount: 0 } }));
  assert.equal(notCollected.insufficient, true);
  assert.equal(notCollected.beforeWindowText, '绝对时间范围未采集');

  const windowCheck = checkPerformanceWindow(performance().after);
  assert.deepEqual(windowCheck, { enoughSamples: true, sampleText: '144 / 12 个样本' });
  assert.equal(checkPerformanceWindow({ ...performance().after, sampleCount: 2 }).enoughSamples, false);
  assert.equal(checkPerformanceWindow(null).sampleText, '0 / 12 个样本');
});

// ---------------------------------------------------------------------------
// 配置漂移
// ---------------------------------------------------------------------------

test('漂移条目区分一致、漂移与未采集', () => {
  const drifted = describeDriftItem(driftItem());
  assert.equal(drifted.stateLabel, '已漂移');
  assert.equal(drifted.tone, 'warning');
  assert.equal(drifted.comparisonText, '定义值 12 ≠ 实际值 16');

  const matched = describeDriftItem(driftItem({ state: 'matches', stateLabel: '一致', actualValue: '12' }));
  assert.equal(matched.tone, 'healthy');
  assert.equal(matched.comparisonText, '定义值 12 = 实际值 12');

  const notCollected = describeDriftItem(driftItem({ state: 'not-collected', stateLabel: '未采集', actualValue: '' }));
  assert.equal(notCollected.tone, 'neutral');
  assert.match(notCollected.comparisonText, /实际值未采集/);
  assert.match(notCollected.comparisonText, /不能判定为一致/);

  const missing = describeDriftItem(null);
  assert.equal(missing.stateLabel, '未采集');
  assert.equal(missing.sourceText, '未采集');
});

test('配置漂移汇总处理未采集、无对比项与三态计数', () => {
  const missing = describeConfigDrift(null);
  assert.equal(missing.missing, true);
  assert.equal(missing.summary, '配置漂移未采集：没有实际运行值可对比。');
  assert.match(missing.sourceNote, /未声明/);

  const empty = describeConfigDrift(drift());
  assert.equal(empty.missing, false);
  assert.equal(empty.summary, '没有可对比的配置项：不能说明没有漂移');
  assert.equal(empty.tone, 'neutral');

  const drifted = describeConfigDrift(drift({
    items: [driftItem()],
    matchedCount: 0,
    driftedCount: 1,
    notCollectedCount: 1,
    driftDetected: true,
    summary: '发现 1 项配置漂移',
  }));
  assert.equal(drifted.drifted, true);
  assert.equal(drifted.tone, 'warning');
  assert.equal(drifted.countsText, '一致 0 项 · 漂移 1 项 · 未采集 1 项');
  assert.equal(drifted.summary, '发现 1 项配置漂移');

  const allMatched = describeConfigDrift(drift({ items: [driftItem({ state: 'matches' })], matchedCount: 1, driftedCount: 0, notCollectedCount: 0 }));
  assert.equal(allMatched.tone, 'healthy');

  const allNotCollected = describeConfigDrift(drift({ items: [driftItem({ state: 'not-collected', actualValue: '' })], matchedCount: 0, driftedCount: 0, notCollectedCount: 1, summary: '实际运行值全部未采集：无法判定是否漂移' }));
  assert.equal(allNotCollected.drifted, false);
  assert.equal(allNotCollected.tone, 'neutral');
});

// ---------------------------------------------------------------------------
// 回滚
// ---------------------------------------------------------------------------

test('回滚证据区分可回滚与不可回滚', () => {
  const available = describeRollbackState(rollback());
  assert.equal(available.missing, false);
  assert.equal(available.canRequest, true);
  assert.equal(available.rollbackableText, '可回滚（需人工审批）');
  assert.equal(available.tone, 'warning');
  assert.equal(available.targetText, 'v41（dep-orders-41）');
  assert.match(available.approvalText, /仅登记，不执行/);
  assert.match(available.executionBoundary, /绝不执行/);
  assert.equal(available.lastRollbackText, '没有回滚记录（未执行）');
  assert.equal(available.lastRollbackTone, 'neutral');
  assert.equal(available.impact.missing, false);
  assert.match(available.impact.summary, /下游 4 个消费者/);

  const blocked = describeRollbackState(rollback({
    rollbackable: false,
    rollbackableReason: '候选版本缺少可解析的 Artifact 摘要。',
    recommendedTarget: null,
    targets: [{ deploymentId: 'dep-payment-30', version: 'v30', gitCommitShort: '8c15e2b', artifactImage: 'img', artifactDigest: '', deployedAt: '2026-12-01T00:00:00Z', verified: true, eligible: false, reason: '摘要未解析。' }],
  }));
  assert.equal(blocked.rollbackableText, '不可回滚');
  assert.equal(blocked.tone, 'neutral');
  assert.equal(blocked.canRequest, false);
  assert.equal(blocked.reason, '候选版本缺少可解析的 Artifact 摘要。');
  assert.equal(blocked.targetText, '没有可用回滚目标');

  const missing = describeRollbackState(null);
  assert.equal(missing.missing, true);
  assert.equal(missing.rollbackableText, '回滚证据未采集');
  assert.equal(missing.canRequest, false);
  assert.match(missing.executionBoundary, /只登记待审批申请|绝不执行/);
});

test('回滚影响、目标与历史记录文案', () => {
  const impact = describeRollbackImpact(rollbackImpact());
  assert.equal(impact.tone, 'warning');
  assert.match(impact.summary, /可见 3 · 权限遮罩 1/);
  assert.match(impact.consumersText, /orders_daily 经营分析看板/);
  assert.equal(describeRollbackImpact(null).missing, true);
  assert.match(describeRollbackImpact(null).reason, /未采集/);
  assert.match(summarizeRollbackImpact(rollbackImpact()), /下游 4 个消费者/);

  const target = describeRollbackTarget(rollback().recommendedTarget);
  assert.equal(target.eligibleText, '可回滚（需审批）');
  assert.equal(target.tone, 'warning');
  assert.match(target.digestText, /sha256/);
  const ineligible = describeRollbackTarget({ ...rollback().recommendedTarget!, eligible: false, reason: '摘要未解析。' });
  assert.equal(ineligible.eligibleText, '不可回滚');
  assert.equal(describeRollbackTarget(null).versionText, '未采集');

  const failed = describeRollbackHistoryEntry(historyEntry());
  assert.equal(failed.tone, 'danger');
  assert.match(failed.text, /回滚失败：v19 → v18/);
  assert.equal(failed.failureReason, 'Artifact 拉取失败。');
  assert.equal(describeRollbackHistoryEntry(null).text, '回滚记录未采集');
});

test('回滚申请文案固定待审批与未执行', () => {
  const request: DeploymentRollbackRequest = {
    requestId: 'rbreq-dep-orders-42-1',
    deploymentId: 'dep-orders-42',
    pipelineId: 'pl-orders',
    pipelineName: '交易订单实时入湖',
    currentVersion: 'v42',
    targetDeploymentId: 'dep-orders-41',
    targetVersion: 'v41',
    reason: '回滚观察',
    requestedAt: '2026-12-03T10:00:00Z',
    requiresApproval: true,
    executed: false,
    state: 'pending',
    impact: rollbackImpact(),
    riskNotes: ['只登记申请。'],
    note: '只登记待审批申请。',
    evidence,
  };
  const described = describeRollbackRequest(request);
  assert.equal(described.tone, 'warning');
  assert.equal(described.stateText, '待审批（pending）');
  assert.equal(described.approvalText, '需要人工审批');
  assert.match(described.executedText, /未执行/);
  assert.equal(described.targetText, 'v42 → v41（dep-orders-41）');
  assert.match(described.impactText, /下游 4 个消费者/);
  assert.equal(describeRollbackRequest(null).title, '回滚申请未采集');

  assert.equal(canRequestRollback(rollback()), true);
  assert.equal(canRequestRollback(rollback({ requiresApproval: false })), false);
  assert.equal(canRequestRollback(rollback({ state: 'not-collected' })), false);
  assert.equal(canRequestRollback(null), false);
});

// ---------------------------------------------------------------------------
// 选择
// ---------------------------------------------------------------------------

test('部署选择在列表变化时回落到第一条', () => {
  const items = [{ id: 'dep-1' }, { id: 'dep-2' }];
  assert.equal(resolveDeploymentSelection(items, 'dep-2'), 'dep-2');
  assert.equal(resolveDeploymentSelection(items, 'dep-missing'), 'dep-1');
  assert.equal(resolveDeploymentSelection(items, '  dep-1  '), 'dep-1');
  assert.equal(resolveDeploymentSelection([], 'dep-1'), null);
  assert.equal(resolveDeploymentSelection(items, null), 'dep-1');
});

test('默认部署优先选择最近一次已应用部署，而不是计划中的记录', () => {
  const plannedStatus = status({
    stage: 'planned',
    appliedNotVerified: false,
    applied: phase({ phase: 'applied', phaseLabel: '已应用', state: 'pending', stateLabel: '未开始', at: null, by: '' }),
    verified: phase({ phase: 'verified', phaseLabel: '已验证', state: 'pending', stateLabel: '未开始', at: null }),
  });
  const appliedStatus = status({ appliedNotVerified: true, verified: phase({ phase: 'verified', state: 'not-collected', stateLabel: '未采集', at: null }) });
  const items = [
    { id: 'dep-planned', status: plannedStatus },
    { id: 'dep-applied', status: appliedStatus },
  ];
  assert.equal(resolveDefaultDeploymentId(items), 'dep-applied');
  assert.equal(resolveDefaultDeploymentId([{ id: 'dep-only-planned', status: plannedStatus }]), 'dep-only-planned');
  assert.equal(resolveDefaultDeploymentId([]), null);
  assert.equal(resolveDeploymentSelection(items, resolveDefaultDeploymentId(items)), 'dep-applied');
});

// ---------------------------------------------------------------------------
// 类型契约：保证 DeploymentDetail 覆盖关键区块
// ---------------------------------------------------------------------------

test('部署详情类型包含差异、性能、回滚、漂移与 Schema 关联', () => {
  const detail: DeploymentDetail = {
    deployment: {
      id: 'dep-orders-42', pipelineId: 'pl-orders', pipelineName: '交易订单实时入湖', assetId: 'orders',
      version: 'v42', gitCommit: '9f3c2ab7d4e18c25a90f6b4317e5d2c8a1f0b9e4', gitCommitShort: '9f3c2ab',
      artifactImage: 'img', artifactDigest: 'sha256:5c1f', environment: 'production', environmentLabel: '生产',
      deployedBy: '部署机器人', deployedAt: '2026-12-03T04:00:00Z', approver: '张岚', approvedAt: '2026-12-03T03:00:00Z',
      changeTicket: 'CHG-1', status: status(), driftState: 'matches', driftLabel: '一致 7 项', driftDetected: false,
      configChangedCount: 7, definitionChangedLines: 4, performanceVerdict: 'not-associated', performanceVerdictLabel: '未观察到关联',
      rollbackable: true, schemaChangeCount: 0, note: '', evidence,
    },
    artifact: { image: 'img', digest: 'sha256:5c1f', registry: 'registry', builtAt: '2026-12-03T02:00:00Z', builtFromCommit: '9f3c2ab', evidence },
    configDiff: configDiff(),
    definitionDiff: definitionDiff(),
    performanceImpact: performance(),
    rollback: rollback(),
    drift: drift(),
    schemaChanges: [],
    separationNote: '三状态必须分开。',
    note: '',
    evidence,
  };
  assert.equal(detail.deployment.id, 'dep-orders-42');
  assert.equal(detail.schemaChanges.length, 0);
});
