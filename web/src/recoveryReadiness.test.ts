import assert from 'node:assert/strict';
import test from 'node:test';
import {
  RECOVERY_DRILL_SCOPES,
  RECOVERY_OBSERVABILITY_TAB,
  RECOVERY_SCOPE_ITEMS,
  RECOVERY_TAB_LABEL,
  describeCoverageState,
  describeDrillResult,
  describeDrillRpoRto,
  describeDrillScale,
  describeDrillScope,
  describeDrillSideEffects,
  describeDrillVerificationStatus,
  describeDrillVerificationStep,
  describeFailoverResult,
  describeFailoverStatus,
  describeFailoverTimeline,
  describeImmutabilityLock,
  describeImmutabilityRisk,
  describeMeasurementSource,
  describeRecoveryMetric,
  describeRecoveryOwner,
  describeRecoveryRequestState,
  describeRecoveryResponsibilityArea,
  describeRecoveryVerdict,
  describeReplicationError,
  describeReplicationLatency,
  describeReplicationMode,
  describeReplicationStatus,
  describeStorageKind,
  evaluateRecoveryVerdict,
  formatRecoveryBytes,
  formatRecoveryDuration,
  formatRecoveryTimestamp,
  formatReplicationLag,
  summarizeBackupCoverage,
  summarizeDrillIssues,
  summarizeDrillVerification,
  summarizeDrills,
  summarizeImmutability,
  summarizeLagTrend,
  summarizeRecoveryObjectives,
  summarizeStorageResponsibility,
} from './recoveryReadiness.ts';
import type {
  ImmutabilityState,
  RecoveryDrill,
  RecoveryObjective,
  RecoveryScopeEntry,
  ReplicationLagSample,
  StorageResponsibilityRow,
} from './types.ts';

const evidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置恢复演示数据',
  window: '纯函数测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function scopeEntry(item: RecoveryScopeEntry['item'], state: RecoveryScopeEntry['state'], note = ''): RecoveryScopeEntry {
  return { item, label: RECOVERY_SCOPE_ITEMS.find((entry) => entry.value === item)?.label ?? item, state, note };
}

function objective(overrides: Partial<RecoveryObjective> = {}): RecoveryObjective {
  return {
    id: 'objective-test',
    name: '测试恢复目标',
    scope: '测试范围',
    storageKind: 'managed',
    storageKindLabel: '托管存储',
    rpoTargetSeconds: 900,
    rpoActualSeconds: 240,
    rpoVerdict: 'met',
    rpoVerdictLabel: '达标',
    rtoTargetSeconds: 3600,
    rtoActualSeconds: 1560,
    rtoVerdict: 'met',
    rtoVerdictLabel: '达标',
    measurementSource: 'drill',
    measurementSourceLabel: '最近恢复演练',
    measurementRefId: 'drill-managed-full',
    measurementNote: '',
    note: '',
    evidence,
    ...overrides,
  };
}

function drill(overrides: Partial<RecoveryDrill> = {}): RecoveryDrill {
  return {
    id: 'drill-test',
    name: '测试演练',
    scope: 'full',
    scopeLabel: '全量恢复演练',
    scopeNote: '',
    plannedAt: '2026-12-01T02:00:00Z',
    startedAt: '2026-12-01T02:01:00Z',
    completedAt: '2026-12-01T02:27:00Z',
    durationSeconds: 1560,
    result: 'succeeded',
    resultLabel: '成功',
    recoveryCompleted: true,
    executedBy: '秦溯',
    recoveredObjects: [],
    recoveredObjectCount: 0,
    recoveredDataBytes: null,
    verification: [],
    verificationPassed: 0,
    verificationFailed: 0,
    issues: [],
    measuredRpoSeconds: 240,
    measuredRtoSeconds: 1560,
    sideEffects: [],
    productionImpact: false,
    sideEffectNote: '',
    note: '',
    evidence,
    ...overrides,
  };
}

function responsibilityRow(kind: StorageResponsibilityRow['storageKind'], area: StorageResponsibilityRow['area'], owner: StorageResponsibilityRow['owner'], undefinedFlag = owner === 'undefined'): StorageResponsibilityRow {
  return {
    storageKind: kind,
    storageKindLabel: kind === 'managed' ? '托管存储' : '外部存储',
    area,
    areaLabel: area === 'backup' ? '备份' : area === 'fail-safe' ? 'Fail-safe' : '恢复',
    owner,
    ownerNote: '',
    undefined: undefinedFlag,
    detail: '测试责任说明',
  };
}

test('时长与大小格式化覆盖空值、异常值与常见量级', () => {
  assert.equal(formatRecoveryDuration(undefined), '未测量');
  assert.equal(formatRecoveryDuration(null), '未测量');
  assert.equal(formatRecoveryDuration(Number.NaN), '未测量');
  assert.equal(formatRecoveryDuration(-1), '时间异常');
  assert.equal(formatRecoveryDuration(0), '小于 1 秒');
  assert.equal(formatRecoveryDuration(42), '42 秒');
  assert.equal(formatRecoveryDuration(90), '1 分钟 30 秒');
  assert.equal(formatRecoveryDuration(240), '4 分钟');
  assert.equal(formatRecoveryDuration(1560), '26 分钟');
  assert.equal(formatRecoveryDuration(5400), '1 小时 30 分钟');
  assert.equal(formatRecoveryDuration(7320), '2 小时 2 分钟');
  assert.equal(formatRecoveryDuration(172800), '2 天');

  assert.equal(formatRecoveryBytes(undefined), '未记录规模');
  assert.equal(formatRecoveryBytes(-1), '规模异常');
  assert.equal(formatRecoveryBytes(0), '0 B');
  assert.equal(formatRecoveryBytes(1536), '1.5 KiB');
  assert.equal(formatRecoveryBytes(1_920_000_000_000), '1.75 TiB');

  assert.equal(formatRecoveryTimestamp(null), '时间未记录');
  assert.equal(formatRecoveryTimestamp('not-a-date'), '时间无法解析');
  assert.equal(formatRecoveryTimestamp('2026-12-01T02:27:00Z'), '2026-12-01 02:27 UTC');
});

test('RPO / RTO 判定：未测量不得显示为达标，超目标不得显示为达标', () => {
  assert.equal(evaluateRecoveryVerdict(900, 240), 'met');
  assert.equal(evaluateRecoveryVerdict(900, 720), 'met');
  assert.equal(evaluateRecoveryVerdict(900, 800), 'at-risk');
  assert.equal(evaluateRecoveryVerdict(900, 900), 'at-risk');
  assert.equal(evaluateRecoveryVerdict(900, 901), 'breached');
  assert.equal(evaluateRecoveryVerdict(900, null), 'not-measured');
  assert.equal(evaluateRecoveryVerdict(null, 300), 'not-measured');
  assert.equal(evaluateRecoveryVerdict(null, null), 'not-measured');
  assert.equal(evaluateRecoveryVerdict(0, 0), 'not-measured');
  assert.equal(evaluateRecoveryVerdict(900, -1), 'not-measured');
  assert.equal(evaluateRecoveryVerdict(Number.NaN, 100), 'not-measured');

  assert.equal(describeRecoveryVerdict('not-measured').label, '未测量');
  assert.notEqual(describeRecoveryVerdict('not-measured').label, describeRecoveryVerdict('met').label);
  assert.equal(describeRecoveryVerdict('mystery').label, '未知判定');
  assert.notEqual(describeRecoveryVerdict('mystery').verdict, 'met');
  assert.equal(describeRecoveryVerdict('mystery').tone, 'neutral');

  const unmeasured = describeRecoveryMetric({ targetSeconds: 7200, actualSeconds: null });
  assert.equal(unmeasured.verdict, 'not-measured');
  assert.equal(unmeasured.measured, false);
  assert.match(unmeasured.text, /实测 未测量 · 未测量/);
  assert.doesNotMatch(unmeasured.text, /达标/);

  const met = describeRecoveryMetric({ targetSeconds: 900, actualSeconds: 240 });
  assert.equal(met.verdict, 'met');
  assert.match(met.text, /目标 15 分钟 · 实测 4 分钟 · 达标/);

  const missingTarget = describeRecoveryMetric({ targetSeconds: null, actualSeconds: 300 });
  assert.equal(missingTarget.verdict, 'not-measured');
  assert.match(missingTarget.text, /目标未登记/);
});

test('恢复目标汇总把未测量单独计数，不并入达标', () => {
  const empty = summarizeRecoveryObjectives([]);
  assert.equal(empty.total, 0);
  assert.equal(empty.tone, 'pending');
  assert.match(empty.text, /未采集/);

  const summary = summarizeRecoveryObjectives([
    objective(),
    objective({
      id: 'objective-unmeasured',
      rpoActualSeconds: null,
      rpoVerdict: 'not-measured',
      rtoActualSeconds: null,
      rtoVerdict: 'not-measured',
      measurementSource: 'not-measured',
      measurementSourceLabel: '未测量',
      measurementRefId: '',
      measurementNote: '从未演练。',
    }),
    objective({
      id: 'objective-breached',
      rpoActualSeconds: 5400,
      rpoVerdict: 'breached',
      rtoActualSeconds: 7200,
      rtoVerdict: 'breached',
    }),
  ]);
  assert.equal(summary.total, 3);
  assert.equal(summary.met, 2);
  assert.equal(summary.notMeasured, 2);
  assert.equal(summary.breached, 2);
  assert.equal(summary.tone, 'critical');
  assert.match(summary.text, /未测量 2/);
});

test('备份覆盖统计区分 included / excluded / unknown 与未知枚举', () => {
  const entries: RecoveryScopeEntry[] = [
    scopeEntry('data-files', 'included'),
    scopeEntry('catalog-metadata', 'included'),
    scopeEntry('permission-policy', 'excluded', '远端账户维护'),
    scopeEntry('pipeline-config', 'included'),
    scopeEntry('quality-rules', 'unknown', '责任未登记'),
    scopeEntry('lineage', 'excluded', '不备份远端血缘'),
    scopeEntry('snapshot-manifest', 'unknown', '未提供清单'),
  ];
  const summary = summarizeBackupCoverage(entries);
  assert.equal(summary.total, 7);
  assert.equal(summary.included, 3);
  assert.equal(summary.excluded, 2);
  assert.equal(summary.unknown, 2);
  assert.equal(summary.gaps.length, 4);
  assert.ok(summary.gaps.some((gap) => gap.includes('权限策略（已排除）')));
  assert.ok(summary.gaps.some((gap) => gap.includes('快照清单（未界定）')));
  assert.equal(summary.tone, 'warning');
  assert.match(summary.text, /已纳入 3 · 已排除 2 · 未界定 2/);

  const empty = summarizeBackupCoverage(undefined);
  assert.equal(empty.total, 0);
  assert.equal(empty.tone, 'pending');
  assert.match(empty.text, /未采集/);

  const unknownEnum = summarizeBackupCoverage([
    { item: 'data-files', label: '数据文件', state: 'maybe' as never, note: '' },
  ]);
  assert.equal(unknownEnum.included, 0);
  assert.equal(unknownEnum.unknown, 1);
  assert.ok(unknownEnum.gaps[0].includes('未界定'));

  assert.equal(describeCoverageState('included').label, '已纳入');
  assert.equal(describeCoverageState('excluded').label, '已排除');
  assert.equal(describeCoverageState('unknown').label, '未界定');
  assert.notEqual(describeCoverageState('unknown').label, describeCoverageState('excluded').label);
  assert.equal(describeCoverageState('mystery').state, 'unknown-state');
  assert.equal(describeCoverageState(undefined).label, '未知状态');
  assert.equal(describeStorageKind('managed'), '托管存储');
  assert.equal(describeStorageKind('external'), '外部存储');
  assert.equal(describeStorageKind('mystery'), '未知存储形态');
});

test('复制五态、延迟与趋势文案区分未配置、未采集与延迟增长', () => {
  for (const status of ['healthy', 'lagging', 'failed', 'not-configured', 'not-collected'] as const) {
    const description = describeReplicationStatus(status);
    assert.equal(description.status, status);
    assert.ok(description.label.length > 0);
  }
  assert.equal(describeReplicationStatus('not-configured').tone, 'pending');
  assert.equal(describeReplicationStatus('not-collected').tone, 'pending');
  assert.equal(describeReplicationStatus('mystery').status, 'unknown');
  assert.notEqual(describeReplicationStatus('mystery').label, '复制正常');
  assert.equal(describeReplicationStatus(undefined).status, 'unknown');
  assert.equal(describeReplicationMode('sync'), '同步');
  assert.equal(describeReplicationMode('async'), '异步');
  assert.equal(describeReplicationMode('mystery'), '未知模式');
  assert.equal(formatReplicationLag(null), '未采集');
  assert.equal(formatReplicationLag(-1), '时间异常');
  assert.equal(formatReplicationLag(42), '42 秒');

  const rising: ReplicationLagSample[] = [
    { at: '2026-12-03T10:00:00Z', lagSeconds: 480 },
    { at: '2026-12-03T11:00:00Z', lagSeconds: 7320 },
  ];
  const risingSummary = summarizeLagTrend(rising);
  assert.equal(risingSummary.direction, 'rising');
  assert.equal(risingSummary.deltaSeconds, 6840);
  assert.equal(risingSummary.tone, 'critical');
  assert.match(risingSummary.text, /持续增长/);

  assert.equal(summarizeLagTrend([]).direction, 'not-collected');
  assert.equal(summarizeLagTrend([rising[0]]).direction, 'not-collected');
  assert.match(summarizeLagTrend([rising[0]]).text, /采样/);
  assert.equal(summarizeLagTrend([{ at: 'a', lagSeconds: Number.NaN }, { at: 'b', lagSeconds: 1 }]).direction, 'not-collected');
  assert.equal(summarizeLagTrend([{ at: 'a', lagSeconds: 42 }, { at: 'b', lagSeconds: 42 }]).direction, 'stable');
  assert.equal(summarizeLagTrend([{ at: 'a', lagSeconds: 90 }, { at: 'b', lagSeconds: 30 }]).direction, 'falling');

  assert.equal(describeReplicationLatency(undefined), '未知复制状态 · 复制延迟未采集');
  const latency = describeReplicationLatency({ status: 'lagging', lagSeconds: 7320 });
  assert.match(latency, /复制延迟增长/);
  assert.match(latency, /2 小时 2 分钟/);
  assert.equal(describeReplicationLatency({ status: 'not-collected', lagSeconds: null }), '未采集复制状态 · 复制延迟未采集');
  assert.equal(describeReplicationError({ status: 'healthy', lastError: '' }), '没有最近错误');
  assert.match(describeReplicationError({ status: 'failed', lastError: '401', lastErrorAt: '2026-12-03T10:00:00Z' }), /401（2026-12-03 10:00 UTC）/);
  assert.equal(describeReplicationError(undefined), '未采集复制状态');
});

test('不可变备份未启用 / 未验证 / 未采集都显示风险', () => {
  const enabled: ImmutabilityState = {
    id: 'immutability-1',
    policyId: 'backup-1',
    policyName: '托管备份',
    storageKind: 'managed',
    storageKindLabel: '托管存储',
    enabled: true,
    provider: 'RustFS 对象锁',
    mode: 'COMPLIANCE',
    lockUntil: '2027-01-07T00:00:00Z',
    verification: '验证报告',
    verified: true,
    riskLevel: 'none',
    riskLevelLabel: '无已知风险',
    riskNote: '',
    note: '',
    evidence,
  };
  const disabled: ImmutabilityState = {
    ...enabled,
    id: 'immutability-2',
    enabled: false,
    provider: '',
    mode: '',
    lockUntil: null,
    verification: '',
    verified: false,
    riskLevel: 'high',
    riskLevelLabel: '高风险',
    riskNote: '备份可能被误删或覆盖。',
  };

  const ok = describeImmutabilityRisk(enabled);
  assert.equal(ok.risk, false);
  assert.equal(ok.state, 'enabled');
  assert.match(describeImmutabilityLock(enabled), /锁定至 2027-01-07 00:00 UTC/);

  const off = describeImmutabilityRisk(disabled);
  assert.equal(off.risk, true);
  assert.equal(off.state, 'disabled');
  assert.equal(off.tone, 'critical');
  assert.match(off.riskText, /误删或覆盖/);

  const offWithoutNote = describeImmutabilityRisk({ ...disabled, riskNote: '' });
  assert.equal(offWithoutNote.risk, true);
  assert.match(offWithoutNote.riskText, /未启用/);

  const unverified = describeImmutabilityRisk({ ...enabled, verified: false, riskLevel: 'medium', riskLevelLabel: '中风险', riskNote: '缺少验证证据。' });
  assert.equal(unverified.risk, true);
  assert.equal(unverified.state, 'enabled-unverified');
  assert.equal(unverified.tone, 'warning');

  const uncollected = describeImmutabilityRisk(null);
  assert.equal(uncollected.risk, true);
  assert.equal(uncollected.state, 'not-collected');
  assert.match(uncollected.riskText, /不能视为已启用/);
  assert.equal(describeImmutabilityLock(undefined), '未采集锁定截止时间');
  assert.equal(describeImmutabilityLock({ ...enabled, lockUntil: null }), '未提供锁定截止时间');

  const empty = summarizeImmutability([]);
  assert.equal(empty.total, 0);
  assert.equal(empty.tone, 'pending');
  assert.match(empty.text, /不能视为已启用/);

  const mixed = summarizeImmutability([enabled, disabled]);
  assert.equal(mixed.enabled, 1);
  assert.equal(mixed.disabled, 1);
  assert.equal(mixed.riskCount, 1);
  assert.equal(mixed.tone, 'critical');
});

test('Failover 状态与时间线文案：就绪不等于已切换', () => {
  for (const status of ['not-configured', 'standby-ready', 'failed-over', 'failed-back'] as const) {
    assert.ok(describeFailoverStatus(status).label.length > 0);
  }
  assert.equal(describeFailoverStatus('standby-ready').label, '备集群就绪');
  assert.match(describeFailoverStatus('standby-ready').hint, /就绪不等于/);
  assert.equal(describeFailoverStatus('mystery').status, 'unknown');
  assert.equal(describeFailoverStatus(undefined).status, 'unknown');
  assert.equal(describeFailoverResult('succeeded').label, '成功');
  assert.equal(describeFailoverResult('partial').tone, 'warning');
  assert.equal(describeFailoverResult('not-run').label, '未执行');
  assert.equal(describeFailoverResult('mystery').result, 'unknown');

  const empty = describeFailoverTimeline(null);
  assert.equal(empty.failoverText, '时间未记录');
  assert.equal(empty.operatorText, '未记录执行人');
  assert.equal(empty.primaryText, '未采集');

  const timeline = describeFailoverTimeline({
    status: 'failed-back',
    lastFailoverAt: '2026-11-18T03:10:00Z',
    lastFailbackAt: '2026-11-19T08:40:00Z',
    executedBy: '秦溯（平台 SRE 值班）',
    result: 'succeeded',
    resultNote: '远端确认完成。',
    primaryRegion: 'us-east-1',
  });
  assert.equal(timeline.failoverText, '2026-11-18 03:10 UTC');
  assert.equal(timeline.failbackText, '2026-11-19 08:40 UTC');
  assert.match(timeline.operatorText, /秦溯/);
  assert.match(timeline.resultText, /成功 · 远端确认完成/);
  assert.equal(timeline.primaryText, 'us-east-1');
});

test('演练验证摘要与问题清单保留未通过项，不被结果摘要抹平', () => {
  for (const result of ['succeeded', 'partial', 'failed', 'not-run'] as const) {
    assert.ok(describeDrillResult(result).label.length > 0);
  }
  assert.equal(describeDrillResult('partial').label, '部分成功');
  assert.match(describeDrillResult('partial').hint, /不能视为恢复完成/);
  assert.equal(describeDrillResult('mystery').result, 'unknown');
  assert.equal(describeDrillResult(undefined).result, 'unknown');

  const empty = summarizeDrillVerification(null);
  assert.equal(empty.total, 0);
  assert.equal(empty.text, '验证项未采集');

  const mixed = summarizeDrillVerification(drill({
    verification: [
      { id: 'v1', order: 1, name: 'Catalog', status: 'passed', statusLabel: '通过', detail: '一致', checkedBy: '秦溯' },
      { id: 'v2', order: 2, name: '权限', status: 'failed', statusLabel: '未通过', detail: '少 3 条 GRANT', checkedBy: '秦溯' },
      { id: 'v3', order: 3, name: '查询', status: 'skipped', statusLabel: '跳过', detail: '未执行抽样', checkedBy: '秦溯' },
      { id: 'v4', order: 4, name: '未知', status: 'mystery' as never, statusLabel: '未知', detail: '无法识别', checkedBy: '秦溯' },
    ],
  }));
  assert.equal(mixed.total, 4);
  assert.equal(mixed.passed, 1);
  assert.equal(mixed.failed, 1);
  assert.equal(mixed.skipped, 1);
  assert.equal(mixed.unknown, 1);
  assert.equal(mixed.tone, 'critical');
  assert.match(mixed.text, /未通过 1/);

  assert.equal(describeDrillVerificationStatus('passed').label, '通过');
  assert.equal(describeDrillVerificationStatus('failed').tone, 'critical');
  assert.equal(describeDrillVerificationStatus('mystery').label, '未知状态');
  assert.match(describeDrillVerificationStep({ name: '权限', status: 'failed', detail: '少 3 条 GRANT' }), /权限 · 未通过：少 3 条 GRANT/);
  assert.equal(describeDrillVerificationStep(null), '验证项未采集');

  assert.equal(summarizeDrillIssues([]).text, '没有登记问题');
  const issues = summarizeDrillIssues([
    { id: 'i1', severity: 'high', severityLabel: '严重', description: '权限缺口', owner: '林可', followUp: '补齐' },
    { id: 'i2', severity: 'medium', severityLabel: '中', description: '脚本漏检', owner: '秦溯', followUp: '补齐回归' },
  ]);
  assert.equal(issues.total, 2);
  assert.equal(issues.high, 1);
  assert.equal(issues.tone, 'critical');
  assert.match(issues.text, /严重 1 个/);

  assert.equal(describeDrillScale(drill({ result: 'not-run' })).text, '未执行，没有恢复对象');
  assert.match(describeDrillScale(drill({ recoveredObjectCount: 5, recoveredDataBytes: 1_920_000_000_000 })).text, /5 个对象/);
  assert.equal(describeDrillScale(null).text, '恢复规模未采集');

  assert.equal(describeDrillSideEffects(drill({ result: 'not-run' })).text, '未执行：没有产生副作用');
  assert.match(describeDrillSideEffects(drill({ productionImpact: true, sideEffectNote: '分析查询变慢 35 分钟', sideEffects: ['只读副本压力'] })).text, /有生产影响：分析查询变慢 35 分钟；只读副本压力/);
  assert.equal(describeDrillSideEffects(drill({ sideEffects: [] })).text, '没有登记副作用');
  assert.match(describeDrillRpoRto(drill({ result: 'not-run', measuredRpoSeconds: null, measuredRtoSeconds: null })), /没有实测/);
  assert.match(describeDrillRpoRto(drill()), /实测 RPO 4 分钟 · RTO 26 分钟/);

  const drills = summarizeDrills([
    drill(),
    drill({ id: 'd2', result: 'partial' }),
    drill({ id: 'd3', result: 'not-run' }),
  ]);
  assert.equal(drills.total, 3);
  assert.equal(drills.executed, 2);
  assert.equal(drills.notRun, 1);
  assert.equal(drills.tone, 'warning');
  assert.equal(summarizeDrills([]).tone, 'pending');
});

test('演练范围与申请状态文案', () => {
  assert.equal(RECOVERY_DRILL_SCOPES.length, 5);
  assert.equal(describeDrillScope('full'), '全量恢复演练');
  assert.equal(describeDrillScope('failover-failback'), 'Failover / Failback 演练');
  assert.equal(describeDrillScope('mystery'), '未知演练范围');
  assert.equal(describeDrillScope(null), '未知演练范围');
  assert.equal(describeRecoveryRequestState('pending').label, '待审批');
  assert.equal(describeRecoveryRequestState('mystery').label, '未知状态');
  assert.equal(describeMeasurementSource('drill'), '最近恢复演练');
  assert.equal(describeMeasurementSource('incident'), '最近真实故障');
  assert.equal(describeMeasurementSource('not-measured'), '未测量');
  assert.equal(describeMeasurementSource('mystery'), '未知来源');
});

test('责任归属文案与统计：未界定不默认归平台', () => {
  assert.equal(describeRecoveryOwner('local-platform').label, '本地平台');
  assert.equal(describeRecoveryOwner('undefined').undefined, true);
  assert.equal(describeRecoveryOwner(undefined).undefined, true);
  assert.equal(describeRecoveryOwner('').undefined, true);
  assert.equal(describeRecoveryOwner('mystery').undefined, true);
  assert.equal(describeRecoveryOwner('mystery').label, '未知归属（按未界定处理）');
  assert.notEqual(describeRecoveryOwner('mystery').label, '本地平台');

  assert.equal(describeRecoveryResponsibilityArea('backup'), '备份');
  assert.equal(describeRecoveryResponsibilityArea('fail-safe'), 'Fail-safe');
  assert.equal(describeRecoveryResponsibilityArea('recovery'), '恢复');
  assert.equal(describeRecoveryResponsibilityArea('mystery'), '未知维度');

  const empty = summarizeStorageResponsibility(null);
  assert.equal(empty.total, 0);
  assert.equal(empty.tone, 'pending');

  const rows: StorageResponsibilityRow[] = [
    responsibilityRow('managed', 'backup', 'local-platform'),
    responsibilityRow('external', 'backup', 'undefined'),
    responsibilityRow('external', 'fail-safe', 'remote-catalog'),
  ];
  const partial = summarizeStorageResponsibility(rows);
  assert.equal(partial.total, 3);
  assert.equal(partial.defined, 2);
  assert.equal(partial.undefined, 1);
  assert.equal(partial.tone, 'warning');
  assert.equal(partial.undefinedRows[0], '外部存储 / 备份');

  const allUndefined = summarizeStorageResponsibility([
    responsibilityRow('external', 'backup', 'undefined'),
    responsibilityRow('external', 'fail-safe', 'undefined'),
  ]);
  assert.equal(allUndefined.text, '全部责任未界定');
  assert.equal(allUndefined.tone, 'critical');

  const allDefined = summarizeStorageResponsibility([
    responsibilityRow('managed', 'backup', 'local-platform'),
    responsibilityRow('managed', 'fail-safe', 'local-platform'),
  ]);
  assert.equal(allDefined.text, '全部责任已界定');
  assert.equal(allDefined.tone, 'positive');

  // undefined 标记与 owner 不一致时，任一信号为未界定都按未界定计数。
  const inconsistent = summarizeStorageResponsibility([
    responsibilityRow('managed', 'backup', 'local-platform', true),
  ]);
  assert.equal(inconsistent.undefined, 1);
});

test('页签注册常量与 Go 侧范围清单保持稳定', () => {
  assert.equal(RECOVERY_OBSERVABILITY_TAB, 'recovery');
  assert.equal(RECOVERY_TAB_LABEL, '恢复与容灾');
  assert.deepEqual(RECOVERY_SCOPE_ITEMS.map((item) => item.value), [
    'data-files',
    'catalog-metadata',
    'permission-policy',
    'pipeline-config',
    'quality-rules',
    'lineage',
    'snapshot-manifest',
  ]);
});
