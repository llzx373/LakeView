import assert from 'node:assert/strict';
import test from 'node:test';
import {
  describeAccessAction,
  describeAccessIntent,
  describeAccessObjectLevel,
  describeAccessOutcome,
  describeAccessPrivilege,
  describeClassificationSource,
  describeConsistency,
  describeCredentialType,
  describeEffectiveAccessMode,
  describeGrantSource,
  describeGranteeType,
  describePermissionChangeType,
  describePolicyFamily,
  describePolicyState,
  describeSensitivityLevel,
  describeSensitivityTag,
  describeSourceIPPolicy,
  diffPermissionChange,
  evaluateCredentialExpiry,
  formatAccessResultRows,
  formatConfidence,
  formatGrantPath,
  formatGrantee,
  summarizeAccessRecords,
  summarizeConnectionAccess,
  summarizeEffectiveGrant,
  summarizeGrantDecisions,
  summarizeNetworkRisk,
  summarizePolicySummary,
  summarizeSensitivityScan,
} from './accessControl.ts';
import type { AccessNetworkBoundary, AccessPolicyFamily, AccessRowFilterPolicy, AccessSensitiveClassification, EffectiveGrant } from './types.ts';

const now = new Date('2026-12-03T12:00:00Z');

function grant(overrides: Partial<EffectiveGrant> = {}): EffectiveGrant {
  return {
    grantee: { type: 'user', name: 'alice' },
    objectLevel: 'table',
    object: 'lakeview.ods.orders',
    privilege: 'select',
    allowed: true,
    explicitDeny: false,
    source: 'direct',
    sourcePath: ['user:alice'],
    sources: [],
    grantedBy: 'owner',
    grantedAt: '2026-11-01T00:00:00Z',
    ...overrides,
  };
}

function classification(overrides: Partial<AccessSensitiveClassification> = {}): AccessSensitiveClassification {
  return {
    column: 'customer_id',
    tag: 'pii',
    source: 'automated-scanner',
    confidence: 0.9,
    lastScannedAt: '2026-12-01T00:00:00Z',
    lowConfidence: false,
    ...overrides,
  };
}

function boundary(overrides: Partial<AccessNetworkBoundary> = {}): AccessNetworkBoundary {
  return {
    privateLink: true,
    proxy: '',
    sourceIPPolicy: 'allowlist',
    allowedCIDRs: ['10.0.0.0/8'],
    note: '',
    evidence: {
      origin: 'demo',
      observedAt: null,
      source: '内置权限演示数据',
      window: '网络风险测试',
      isEstimate: true,
    },
    ...overrides,
  };
}

function policyFamily<T>(overrides: Partial<AccessPolicyFamily<T>>): AccessPolicyFamily<T> {
  return {
    state: 'configured',
    enforced: true,
    items: [],
    evidence: {
      origin: 'demo',
      observedAt: null,
      source: '内置权限演示数据',
      window: '策略测试',
      isEstimate: true,
    },
    ...overrides,
  };
}

test('主体、权限、层级与来源文案覆盖空值与未知枚举', () => {
  assert.equal(describeGranteeType(null).label, '未知主体');
  assert.equal(describeGranteeType('group').label, '组');
  assert.equal(describeGranteeType('service-account').label, '服务账号');
  assert.equal(describeGranteeType('robot').label, '未知主体');
  assert.match(describeGranteeType('robot').hint, /robot/);
  assert.equal(formatGrantee(null), '主体未采集');
  assert.equal(formatGrantee({ type: 'role', name: 'data-analyst' }), '角色 · data-analyst');

  assert.equal(describeAccessPrivilege('select'), 'SELECT');
  assert.equal(describeAccessPrivilege('ALL' as string), '未知权限「ALL」');
  assert.equal(describeAccessPrivilege(undefined), '权限未采集');

  assert.equal(describeAccessObjectLevel('column'), '列');
  assert.equal(describeAccessObjectLevel('database'), '未知层级');

  assert.equal(describeGrantSource('tag-policy'), '标签策略（ABAC）');
  assert.equal(describeGrantSource('shared'), '来源未采集');
  assert.equal(formatGrantPath(null), '来源路径未采集');
  assert.equal(formatGrantPath({ path: [] }), '来源路径未采集');
  assert.equal(formatGrantPath({ path: ['tag:pii', 'group:pii-readers', 'user:alice'] }), 'tag:pii → group:pii-readers → user:alice');
});

test('deny 优先于 allow，未授予与未采集分开', () => {
  const denyWins = summarizeEffectiveGrant(grant({ allowed: true, explicitDeny: true, sources: [
    { source: 'group', path: ['group:analysts', 'user:alice'], grantedBy: 'owner', deny: false, grantedAt: '2026-11-01T00:00:00Z' },
    { source: 'role', path: ['role:data-analyst', 'user:alice'], grantedBy: 'compliance', deny: true, grantedAt: '2026-12-01T00:00:00Z' },
  ] }));
  assert.equal(denyWins.decision, 'deny');
  assert.equal(denyWins.tone, 'danger');
  assert.equal(denyWins.deny, true);
  assert.equal(denyWins.sourceCount, 2);
  assert.match(denyWins.label, /DENY/);

  assert.equal(summarizeEffectiveGrant(grant()).decision, 'allow');
  assert.equal(summarizeEffectiveGrant(grant({ allowed: false })).decision, 'not-granted');
  assert.equal(summarizeEffectiveGrant(null).decision, 'unknown');
  assert.equal(summarizeEffectiveGrant(null).label, '未采集');

  const summary = summarizeGrantDecisions([
    grant(),
    grant({ explicitDeny: true, allowed: false }),
    grant({ allowed: false }),
  ]);
  assert.deepEqual([summary.total, summary.allowed, summary.denied, summary.notGranted], [3, 1, 1, 1]);
  assert.match(summary.text, /显式拒绝/);
  assert.equal(summarizeGrantDecisions([]).text, '有效权限未采集');
});

test('策略三态与展示四态严格区分，全部未配置不显示 0 已强制', () => {
  assert.equal(describePolicyState(null).state, 'not-collected');
  assert.equal(describePolicyState('configured').label, '已配置');
  assert.equal(describePolicyState('not-configured').label, '未配置');
  assert.equal(describePolicyState('not-collected').label, '未采集');
  assert.equal(describePolicyState('enabled').state, 'not-collected');
  assert.match(describePolicyState('enabled').hint, /enabled/);

  assert.equal(describePolicyFamily(policyFamily<AccessRowFilterPolicy>({ enforced: true })).state, 'enforced');
  assert.equal(describePolicyFamily(policyFamily<AccessRowFilterPolicy>({ enforced: false })).state, 'declared');
  assert.equal(describePolicyFamily(policyFamily<AccessRowFilterPolicy>({ state: 'not-configured', reason: '未配置' })).state, 'not-configured');
  assert.equal(describePolicyFamily(policyFamily<AccessRowFilterPolicy>({ state: 'not-collected', reason: '未采集' })).state, 'not-collected');
  assert.equal(describePolicyFamily<AccessRowFilterPolicy>(null).state, 'not-collected');
  assert.equal(describePolicyFamily(policyFamily<AccessRowFilterPolicy>({ state: 'mystery' })).state, 'not-collected');

  const allNotConfigured = summarizePolicySummary({ families: 4, enforced: 0, declared: 0, notConfigured: 4, notCollected: 0, enforcedItems: 0, declaredItems: 0 });
  assert.equal(allNotConfigured.allNotConfigured, true);
  assert.equal(allNotConfigured.tone, 'neutral');
  assert.match(allNotConfigured.text, /0 已强制/);
  assert.match(allNotConfigured.text, /4 未配置/);

  const mixed = summarizePolicySummary({ families: 4, enforced: 2, declared: 1, notConfigured: 1, notCollected: 0, enforcedItems: 3, declaredItems: 1 });
  assert.equal(mixed.tone, 'warning');
  assert.match(mixed.text, /2 已强制/);
  assert.match(mixed.text, /1 已声明/);
  assert.match(mixed.text, /1 未配置/);

  const uncollected = summarizePolicySummary({ families: 4, enforced: 0, declared: 0, notConfigured: 0, notCollected: 4, enforcedItems: 0, declaredItems: 0 });
  assert.equal(uncollected.tone, 'pending');
  assert.equal(summarizePolicySummary(null).missing, true);
});

test('敏感分类覆盖低置信度边界与非法置信度', () => {
  assert.equal(describeSensitivityLevel(0.69, 0.7).level, 'low');
  assert.equal(describeSensitivityLevel(0.69, 0.7).suggestion, true);
  assert.match(describeSensitivityLevel(0.69, 0.7).label, /低置信度建议/);
  assert.equal(describeSensitivityLevel(0.7, 0.7).level, 'medium');
  assert.equal(describeSensitivityLevel(0.7, 0.7).suggestion, false);
  assert.equal(describeSensitivityLevel(0.9, 0.7).level, 'high');
  assert.equal(describeSensitivityLevel(0.2, 0.5).level, 'low');
  assert.equal(describeSensitivityLevel(0.5, 0.5).level, 'medium');
  assert.equal(describeSensitivityLevel(Number.NaN, 0.7).level, 'unknown');
  assert.equal(describeSensitivityLevel(Number.NaN, 0.7).suggestion, true);
  assert.equal(describeSensitivityLevel(1.2, 0.7).level, 'unknown');
  assert.equal(describeSensitivityLevel(undefined, undefined).level, 'unknown');
  assert.equal(describeSensitivityLevel(0.75, Number.NaN).suggestion, false);

  assert.equal(formatConfidence(0.936), '94%');
  assert.equal(formatConfidence(null), '未采集');
  assert.equal(formatConfidence(1.4), '未采集');
  assert.equal(describeSensitivityTag('pii'), '个人信息（PII）');
  assert.equal(describeSensitivityTag('unknown-tag'), '未知敏感标签');
  assert.equal(describeClassificationSource('automated-scanner'), '自动扫描');
  assert.equal(describeClassificationSource('guess'), '来源未采集');

  const low = classification({ confidence: 0.5, lowConfidence: true });
  const high = classification({ column: 'amount', tag: 'financial', confidence: 0.95 });
  const scan = summarizeSensitivityScan({
    state: 'collected',
    threshold: 0.7,
    classifications: [low, high],
    lowConfidenceCount: 1,
    evidence: {
      origin: 'demo',
      observedAt: null,
      source: '内置权限演示数据',
      window: '敏感分类测试',
      isEstimate: true,
    },
  });
  assert.equal(scan.total, 2);
  assert.equal(scan.lowConfidence, 1);
  assert.equal(scan.tone, 'warning');
  assert.match(scan.text, /1 条为低置信度建议/);

  const missing = summarizeSensitivityScan({ state: 'not-collected', threshold: 0.7, classifications: [], lowConfidenceCount: 0, reason: '未扫描', evidence: { origin: 'demo', observedAt: null, source: '内置权限演示数据', window: 'x', isEstimate: true } });
  assert.equal(missing.missing, true);
  assert.equal(missing.text, '敏感分类未采集');
  assert.equal(summarizeSensitivityScan({ state: 'not-connected', threshold: 0.7, classifications: [], lowConfidenceCount: 0, reason: '未接入', evidence: { origin: 'demo', observedAt: null, source: '内置权限演示数据', window: 'x', isEstimate: true } }).text, '敏感分类未接入');
  const noneFound = summarizeSensitivityScan({ state: 'empty', threshold: 0.7, classifications: [], lowConfidenceCount: 0, evidence: { origin: 'demo', observedAt: null, source: '内置权限演示数据', window: 'x', isEstimate: true } });
  assert.equal(noneFound.text, '已扫描，未发现敏感列');
  assert.equal(summarizeSensitivityScan(null).missing, true);
});

test('凭证到期计算覆盖无到期、已过期、预警边界与非法日期', () => {
  assert.equal(describeCredentialType('vended'), '凭证下发（短时）');
  assert.equal(describeCredentialType('static-secret-ref'), '静态密钥引用');
  assert.equal(describeCredentialType('workload-identity'), '工作负载身份');
  assert.equal(describeCredentialType('plain-key'), '未知凭证类型');

  assert.equal(evaluateCredentialExpiry(null, now).state, 'no-expiry');
  assert.equal(evaluateCredentialExpiry('not-a-date', now).state, 'unknown');
  assert.equal(evaluateCredentialExpiry('2026-11-01T00:00:00Z', now).state, 'expired');
  assert.equal(evaluateCredentialExpiry('2026-12-09T12:00:00Z', now).state, 'expiring');
  assert.equal(evaluateCredentialExpiry('2026-12-09T12:00:00Z', now).daysUntilExpiry, 6);
  assert.equal(evaluateCredentialExpiry('2026-12-17T12:00:00Z', now).state, 'expiring');
  assert.equal(evaluateCredentialExpiry('2026-12-17T12:00:00Z', now).daysUntilExpiry, 14);
  assert.equal(evaluateCredentialExpiry('2026-12-18T12:00:00Z', now).state, 'healthy');
  assert.equal(evaluateCredentialExpiry('2026-12-18T12:00:00Z', now).daysUntilExpiry, 15);
  assert.equal(evaluateCredentialExpiry('2026-12-11T12:00:00Z', now, 7).state, 'healthy');
  assert.equal(evaluateCredentialExpiry('2026-12-09T12:00:00Z', now, 7).state, 'expiring');
  assert.equal(evaluateCredentialExpiry('2026-12-09T12:00:00Z', now).warn, true);
  assert.equal(evaluateCredentialExpiry(null, now).warn, false);
});

test('网络策略风险与来源策略文案覆盖未采集，不回落为低风险', () => {
  assert.equal(describeSourceIPPolicy('allowlist'), '来源 IP 允许列表');
  assert.equal(describeSourceIPPolicy('any'), '任意来源');
  assert.equal(describeSourceIPPolicy('not-collected'), '来源策略未采集');
  assert.equal(describeSourceIPPolicy('restricted'), '未知来源策略');

  assert.equal(summarizeNetworkRisk(null).level, 'unknown');
  assert.equal(summarizeNetworkRisk(null).tone, 'pending');
  assert.equal(summarizeNetworkRisk(boundary()).level, 'low');
  assert.equal(summarizeNetworkRisk(boundary({ allowedCIDRs: [] })).level, 'medium');
  assert.equal(summarizeNetworkRisk(boundary({ privateLink: false })).level, 'medium');
  assert.equal(summarizeNetworkRisk(boundary({ sourceIPPolicy: 'any' })).level, 'high');
  assert.equal(summarizeNetworkRisk(boundary({ sourceIPPolicy: 'not-collected', allowedCIDRs: [] })).level, 'unknown');
  assert.equal(summarizeNetworkRisk(boundary({ sourceIPPolicy: 'wat', allowedCIDRs: [] })).level, 'unknown');
  assert.ok(summarizeNetworkRisk(boundary({ sourceIPPolicy: 'any' })).reasons.length > 0);
});

test('访问意图、实际权限与一致性三态分开描述', () => {
  assert.equal(describeAccessIntent('read-only').label, '只读意图');
  assert.match(describeAccessIntent('read-only').hint, /不代表远端已强制只读/);
  assert.equal(describeAccessIntent('read-write').label, '读写意图');
  assert.equal(describeAccessIntent('unverified').label, '访问意图未验证');
  assert.equal(describeAccessIntent(null).label, '访问意图未采集');
  assert.equal(describeAccessIntent(undefined).label, '访问意图未采集');

  assert.equal(describeEffectiveAccessMode('read-only').label, '实际只读');
  assert.equal(describeEffectiveAccessMode('read-write').label, '实际可读写');
  assert.equal(describeEffectiveAccessMode('not-collected').label, '实际权限未采集');
  assert.equal(describeEffectiveAccessMode('wat').tone, 'pending');

  assert.equal(describeConsistency('consistent').label, '意图与实际一致');
  assert.equal(describeConsistency('inconsistent').tone, 'danger');
  assert.equal(describeConsistency('unverified').verified, false);
  assert.equal(describeConsistency('unverified').label, '无法验证');
  assert.equal(describeConsistency('wat').label, '一致性未采集');

  const summary = summarizeConnectionAccess({
    intent: 'read-only',
    effective: { mode: 'read-write', verified: true, source: '远端授权清单', note: '', grantees: [] },
    consistency: 'inconsistent',
  });
  assert.match(summary.text, /只读意图 → 实际可读写/);
  assert.equal(summary.tone, 'danger');
  assert.equal(summary.verified, true);
  assert.equal(summarizeConnectionAccess(null).tone, 'pending');
});

test('访问结果规模、动作、结果与拒绝原因覆盖空值', () => {
  assert.equal(formatAccessResultRows(null), '未采集');
  assert.equal(formatAccessResultRows(undefined), '未采集');
  assert.equal(formatAccessResultRows(Number.NaN), '未采集');
  assert.equal(formatAccessResultRows(0), '0 行');
  assert.equal(formatAccessResultRows(12840), '12,840 行');

  assert.equal(describeAccessAction('select'), '查询');
  assert.equal(describeAccessAction('export'), '导出');
  assert.equal(describeAccessAction('delete'), '未知动作');

  assert.equal(describeAccessOutcome({ outcome: 'denied', denialReason: '缺少列权限' }).label, '已拒绝');
  assert.equal(describeAccessOutcome({ outcome: 'denied' }).hint, '拒绝原因未采集');
  assert.equal(describeAccessOutcome({ outcome: 'allowed' }).tone, 'positive');
  assert.equal(describeAccessOutcome({ outcome: 'maybe' }).label, '未知结果');
  assert.equal(describeAccessOutcome(null).label, '未采集');

  const records = summarizeAccessRecords([
    { id: 'a', actor: '', actorRole: '', object: '', columns: [], sourceApp: '', action: 'select', outcome: 'allowed', evidence: { origin: 'demo', observedAt: null, source: '', window: '', isEstimate: true } },
    { id: 'b', actor: '', actorRole: '', object: '', columns: [], sourceApp: '', action: 'select', outcome: 'denied', denialReason: 'no', evidence: { origin: 'demo', observedAt: null, source: '', window: '', isEstimate: true } },
  ]);
  assert.deepEqual([records.total, records.denied], [2, 1]);
  assert.match(records.text, /1 条被拒绝/);
  assert.equal(summarizeAccessRecords([]).text, '访问记录未采集');
});

test('权限变更前后差异展示新增与移除，空差异不伪造变化', () => {
  assert.equal(describePermissionChangeType('grant'), '授予');
  assert.equal(describePermissionChangeType('revoke'), '撤销');
  assert.equal(describePermissionChangeType('deny'), '显式拒绝');
  assert.equal(describePermissionChangeType('revoke-deny'), '撤销显式拒绝');
  assert.equal(describePermissionChangeType('modify'), '修改');
  assert.equal(describePermissionChangeType('wat'), '未知变更类型');

  const diff = diffPermissionChange({ before: ['select', 'insert'], after: ['insert', 'update'] });
  assert.deepEqual(diff.added, ['update']);
  assert.deepEqual(diff.removed, ['select']);
  assert.deepEqual(diff.unchanged, ['insert']);
  assert.match(diff.text, /新增 UPDATE/);
  assert.match(diff.text, /移除 SELECT/);

  const none = diffPermissionChange({ before: [], after: [] });
  assert.equal(none.added.length, 0);
  assert.equal(none.removed.length, 0);
  assert.equal(none.text, '前后均为空');
  const same = diffPermissionChange({ before: ['select'], after: ['select'] });
  assert.match(same.text, /权限未变化/);
  assert.equal(diffPermissionChange(null).text, '前后均为空');
});
