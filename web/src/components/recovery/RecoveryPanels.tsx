import type { ReactNode } from 'react';
import { AlertTriangle, CheckCircle2, Database, RefreshCw, ShieldCheck, Siren, Snowflake } from 'lucide-react';
import type {
  BackupState,
  FailoverCoverage,
  ImmutabilityCoverage,
  RecoveryBlock,
  RecoveryDrill,
  RecoveryObjectives,
  RecoveryOverview,
  ReplicationState,
  ReplicationTarget,
  StorageResponsibility,
} from '../../types';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  RECOVERY_SCOPE_ITEM_LABELS,
  describeCoverageState,
  describeDrillRpoRto,
  describeFailoverStatus,
  describeFailoverTimeline,
  describeImmutabilityLock,
  describeImmutabilityRisk,
  describeRecoveryMetric,
  describeRecoveryOwner,
  describeReplicationError,
  describeReplicationLatency,
  describeReplicationMode,
  describeReplicationStatus,
  describeStorageKind,
  formatRecoveryBytes,
  formatRecoveryDuration,
  formatRecoveryTimestamp,
  summarizeBackupCoverage,
  summarizeDrills,
  summarizeImmutability,
  summarizeLagTrend,
  summarizeRecoveryObjectives,
  summarizeStorageResponsibility,
  type RecoveryTone,
} from '../../recoveryReadiness';

/** 恢复域统一状态芯片。 */
export function RecoveryChip({ tone, children }: { tone: RecoveryTone; children: ReactNode }) {
  return <span className={cx('recovery-chip', tone)}>{children}</span>;
}

interface RecoveryBlockShellProps<T> {
  title: string;
  code: string;
  description?: string;
  block: RecoveryBlock<T>;
  children: (value: T) => ReactNode;
}

/**
 * 恢复域区块外壳：标题 + 证据 + 未采集说明。
 * 未采集时只渲染 DataStatePanel，绝不用零值对象冒充「没有风险」。
 */
function RecoveryBlockShell<T>({ title, code, description, block, children }: RecoveryBlockShellProps<T>) {
  return (
    <section className="panel recovery-block" aria-label={title}>
      <header className="recovery-block-head">
        <div>
          <span>{code}</span>
          <h2>{title}</h2>
          {description ? <p>{description}</p> : null}
        </div>
        <div className="recovery-block-meta">
          <EvidenceBadge evidence={block.evidence} />
          <EvidenceDetail evidence={block.evidence} summary={`${title}证据`} />
        </div>
      </header>
      {block.collected && block.value !== null
        ? children(block.value)
        : <DataStatePanel state={block.collected ? 'empty' : 'not-collected'} title={title} reason={block.reason || '该区块没有返回可用数据'} />}
    </section>
  );
}

interface RecoveryIntroProps {
  overview: RecoveryOverview | null;
  drills: RecoveryDrill[];
  overviewState: string;
  overviewReason: string;
  overviewEvidence?: RecoveryOverview['evidence'];
  onRefresh: () => void;
  onRequest: () => void;
}

/**
 * 恢复与容灾页签顶部概览：汇总目标、演练与执行边界。
 * 只描述已采集的演示数据，不推断「已经具备真实恢复能力」。
 */
export function RecoveryIntro({ overview, drills, overviewState, overviewReason, overviewEvidence, onRefresh, onRequest }: RecoveryIntroProps) {
  const objectiveSummary = overview?.objectives.value ? summarizeRecoveryObjectives(overview.objectives.value.objectives) : null;
  const drillSummary = summarizeDrills(drills);
  return (
    <section className="panel recovery-intro" aria-label="恢复与容灾概览">
      <div className="recovery-intro-copy">
        <span>BACKUP &amp; DISASTER RECOVERY</span>
        <h2>备份、复制、容灾与恢复演练</h2>
        <p>
          备份策略与覆盖矩阵、复制目标与延迟趋势、RPO / RTO 目标与实测、不可变备份、Failover / Failback，
          以及托管 / 外部存储的备份、Fail-safe 与恢复责任边界。
        </p>
        <p className="recovery-note">
          <ShieldCheck size={13} aria-hidden="true" />
          全部为内置演示数据（origin=demo、observedAt 为空、isEstimate=true）：演练不等于真实恢复，
          未测量不显示为达标，责任未界定不默认归平台；恢复、Failover、Failback 与回滚只登记申请，绝不执行。
        </p>
      </div>
      <div className="recovery-intro-meta">
        <span className="recovery-demo-chip"><AlertTriangle size={13} aria-hidden="true" />演示数据 · 非实时</span>
        {overviewState === 'collected' && objectiveSummary
          ? <RecoveryChip tone={objectiveSummary.tone}>{objectiveSummary.text}</RecoveryChip>
          : <RecoveryChip tone="pending">RPO / RTO {overviewState === 'collected' ? '未采集' : overviewState === 'not-connected' ? '未接入' : '未采集'}</RecoveryChip>}
        {drills.length > 0
          ? <RecoveryChip tone={drillSummary.tone}>{drillSummary.text}</RecoveryChip>
          : <RecoveryChip tone="pending">恢复演练未采集</RecoveryChip>}
        <EvidenceBadge evidence={overviewEvidence} compact={false} />
        <EvidenceDetail evidence={overviewEvidence} summary="恢复与容灾证据" />
        <button type="button" className="secondary-action" onClick={onRefresh}>
          <RefreshCw size={14} aria-hidden="true" />刷新恢复数据
        </button>
        <button type="button" className="primary-action" onClick={onRequest}>
          <span className="action-orbit"><Siren size={15} aria-hidden="true" /></span>
          <span>申请恢复演练<small>只登记 · 不执行</small></span>
        </button>
      </div>
      {overviewState !== 'collected' && overviewReason ? (
        <p className="recovery-inline-note" role="note">
          <AlertTriangle size={13} aria-hidden="true" />{overviewReason}
        </p>
      ) : null}
    </section>
  );
}

/** 备份策略卡：逐项覆盖矩阵、频率、保留、最近成功与失败、存储位置。 */
export function BackupPolicyPanel({ block }: { block: RecoveryBlock<BackupState> }) {
  return (
    <RecoveryBlockShell
      title="备份策略与覆盖矩阵"
      code="BACKUP POLICIES"
      description="每个覆盖类别单独给出 included / excluded / unknown；unknown 与 excluded 严格区分，最近成功与失败分别展示。"
      block={block}
    >
      {(value) => (
        <>
          <div className="recovery-policy-grid">
            {value.policies.map((policy) => {
              const coverage = summarizeBackupCoverage(policy.scope);
              const lastSuccess = policy.lastSuccessAt
                ? `${formatRecoveryTimestamp(policy.lastSuccessAt)} · ${formatRecoveryBytes(policy.lastSuccessSizeBytes)} · ${policy.lastSuccessObjectCount !== null ? `${policy.lastSuccessObjectCount.toLocaleString('zh-CN')} 个对象` : '对象数未记录'}`
                : (policy.lastSuccessNote || '没有登记成功备份');
              const lastFailure = policy.lastFailureAt
                ? `${formatRecoveryTimestamp(policy.lastFailureAt)} · ${policy.lastFailureReason || '失败原因未记录'}`
                : '没有失败备份记录';
              return (
                <article className="recovery-policy-card" key={policy.id} aria-label={`备份策略 ${policy.name}`}>
                  <header className="recovery-policy-head">
                    <div>
                      <span>{policy.storageKindLabel || describeStorageKind(policy.storageKind)}</span>
                      <h3>{policy.name}</h3>
                      <small>{policy.id}</small>
                    </div>
                    <RecoveryChip tone={coverage.tone}>{coverage.text}</RecoveryChip>
                  </header>
                  <dl className="recovery-facts">
                    <div><dt>存储位置</dt><dd>{policy.storageLocation || '未登记'}</dd></div>
                    <div><dt>计划频率</dt><dd>{policy.schedule || '未登记'}</dd></div>
                    <div>
                      <dt>保留期限</dt>
                      <dd>
                        {policy.retentionDays !== null ? `${policy.retentionDays} 天` : '保留期限未登记'}
                        {policy.retentionNote ? <small>{policy.retentionNote}</small> : null}
                      </dd>
                    </div>
                    <div><dt>最近成功</dt><dd>{lastSuccess}</dd></div>
                    <div><dt>最近失败</dt><dd>{lastFailure}</dd></div>
                  </dl>
                  <div className="recovery-table-scroll">
                    <table className="recovery-table recovery-coverage-table" aria-label={`${policy.name} 备份覆盖矩阵`}>
                      <caption>{policy.name} · 覆盖矩阵（included / excluded / unknown）</caption>
                      <thead>
                        <tr>
                          <th scope="col">覆盖类别</th>
                          <th scope="col">状态</th>
                          <th scope="col">说明</th>
                        </tr>
                      </thead>
                      <tbody>
                        {policy.scope.map((entry) => {
                          const description = describeCoverageState(entry.state);
                          return (
                            <tr key={entry.item}>
                              <th scope="row">{entry.label || RECOVERY_SCOPE_ITEM_LABELS[entry.item] || entry.item}</th>
                              <td><RecoveryChip tone={description.tone}>{description.label}</RecoveryChip></td>
                              <td>{entry.note || (entry.state === 'included' ? '已纳入备份范围' : '原因未记录')}</td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                  {coverage.gaps.length > 0 ? (
                    <p className="recovery-risk-note" role="note">
                      <AlertTriangle size={13} aria-hidden="true" />
                      未纳入项：{coverage.gaps.join('；')}。未界定不等于有意排除，恢复前必须确认责任方。
                    </p>
                  ) : (
                    <p className="recovery-inline-note" role="note">
                      <CheckCircle2 size={13} aria-hidden="true" />七个覆盖类别全部纳入。
                    </p>
                  )}
                  <div className="recovery-card-evidence">
                    <EvidenceBadge evidence={policy.evidence} />
                    <EvidenceDetail evidence={policy.evidence} summary="备份策略证据" />
                  </div>
                </article>
              );
            })}
          </div>
          <p className="recovery-block-note">{value.note}</p>
        </>
      )}
    </RecoveryBlockShell>
  );
}

/** 复制延迟趋势图 + 等价数据表；采样不足时明确写未采集。 */
function LagTrendChart({ target }: { target: ReplicationTarget }) {
  const samples = Array.isArray(target.lagSamples) ? target.lagSamples : [];
  const trend = summarizeLagTrend(samples);
  if (samples.length < 2) {
    return <p className="recovery-inline-note" role="note">{trend.text}：至少需要两个采样才能画趋势。</p>;
  }
  const values = samples.map((sample) => (Number.isFinite(sample.lagSeconds) ? sample.lagSeconds : 0));
  const max = Math.max(...values, 1);
  const width = 280;
  const height = 56;
  const points = values
    .map((value, index) => `${(index / (values.length - 1)) * width},${height - (value / max) * height}`)
    .join(' ');
  return (
    <figure className="recovery-lag-figure">
      <svg
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={`复制延迟趋势：${trend.text}`}
        tabIndex={0}
        preserveAspectRatio="none"
      >
        <title>复制延迟趋势</title>
        <polyline points={points} fill="none" stroke="currentColor" strokeWidth="2" vectorEffect="non-scaling-stroke" />
      </svg>
      <figcaption>{trend.text}</figcaption>
      <details className="recovery-chart-table">
        <summary>等价数据表</summary>
        <table aria-label="复制延迟采样数据表">
          <caption>复制延迟采样（按时间升序）</caption>
          <thead>
            <tr><th scope="col">采样时间</th><th scope="col">延迟（秒）</th></tr>
          </thead>
          <tbody>
            {samples.map((sample, index) => (
              <tr key={`${sample.at}-${index}`}>
                <td>{formatRecoveryTimestamp(sample.at)}</td>
                <td>{Number.isFinite(sample.lagSeconds) ? formatRecoveryDuration(sample.lagSeconds) : '无法解析'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </figure>
  );
}

/** 复制卡：目标区域 / 云、模式、延迟趋势、状态与错误。 */
export function ReplicationPanel({ block }: { block: RecoveryBlock<ReplicationState> }) {
  return (
    <RecoveryBlockShell
      title="复制目标与延迟"
      code="REPLICATION"
      description="复制状态五态：健康、延迟增长、失败、未配置、未采集；未配置与未采集都不能显示成健康。"
      block={block}
    >
      {(value) => (
        <>
          <div className="recovery-target-grid">
            {value.targets.map((target) => {
              const status = describeReplicationStatus(target.status);
              const trend = summarizeLagTrend(target.lagSamples);
              const coverage = summarizeBackupCoverage(target.scope);
              return (
                <article className="recovery-target-card" key={target.id} aria-label={`复制目标 ${target.name}`}>
                  <header className="recovery-target-head">
                    <div>
                      <span>{target.storageKindLabel || describeStorageKind(target.storageKind)}</span>
                      <h3>{target.name}</h3>
                      <small>{target.id}</small>
                    </div>
                    <RecoveryChip tone={status.tone}>{status.label}</RecoveryChip>
                  </header>
                  <dl className="recovery-facts">
                    <div><dt>目标区域</dt><dd>{target.targetRegion || '未登记'}</dd></div>
                    <div><dt>目标云</dt><dd>{target.targetCloud || '未登记'}</dd></div>
                    <div><dt>复制模式</dt><dd>{target.modeLabel || describeReplicationMode(target.mode)}</dd></div>
                    <div><dt>当前延迟</dt><dd>{describeReplicationLatency(target)}</dd></div>
                    <div><dt>最近同步</dt><dd>{formatRecoveryTimestamp(target.lastSyncAt)}</dd></div>
                    <div><dt>状态原因</dt><dd>{target.statusReason || '原因未记录'}</dd></div>
                  </dl>
                  <LagTrendChart target={target} />
                  <p className={cx('recovery-inline-note', status.tone === 'critical' && 'is-critical')} role="note">
                    <AlertTriangle size={13} aria-hidden="true" />
                    最近错误：{describeReplicationError(target)}
                  </p>
                  <p className="recovery-inline-note" role="note">
                    <Database size={13} aria-hidden="true" />复制范围：{coverage.text}
                    {coverage.gaps.length > 0 ? ` · 未纳入：${coverage.gaps.join('；')}` : ''}
                  </p>
                  {trend.direction === 'rising' ? (
                    <p className="recovery-risk-note" role="note">
                      <AlertTriangle size={13} aria-hidden="true" />
                      延迟持续增长：即使当前仍在同步，RPO 也可能已经违约。
                    </p>
                  ) : null}
                  <div className="recovery-card-evidence">
                    <EvidenceBadge evidence={target.evidence} />
                    <EvidenceDetail evidence={target.evidence} summary="复制目标证据" />
                  </div>
                </article>
              );
            })}
          </div>
          <p className="recovery-block-note">{value.note}</p>
        </>
      )}
    </RecoveryBlockShell>
  );
}

/** RPO / RTO 卡：目标与实测并列、判定与实测值来源；未测时明确「未测量」。 */
export function RecoveryObjectivesPanel({ block }: { block: RecoveryBlock<RecoveryObjectives> }) {
  return (
    <RecoveryBlockShell
      title="RPO / RTO 目标与实测"
      code="RECOVERY OBJECTIVES"
      description="判定由目标与实测重新计算：实测超过目标即违约；没有实测值固定显示「未测量」，不得显示成达标。"
      block={block}
    >
      {(value) => (
        <>
          <div className="recovery-table-scroll">
            <table className="recovery-table recovery-objective-table" aria-label="RPO / RTO 目标与实测">
              <caption>恢复目标：目标、实测、判定与实测值来源</caption>
              <thead>
                <tr>
                  <th scope="col">恢复目标</th>
                  <th scope="col">存储 / 范围</th>
                  <th scope="col">RPO</th>
                  <th scope="col">RTO</th>
                  <th scope="col">实测值来源</th>
                </tr>
              </thead>
              <tbody>
                {value.objectives.map((objective) => {
                  const rpo = describeRecoveryMetric({ targetSeconds: objective.rpoTargetSeconds, actualSeconds: objective.rpoActualSeconds });
                  const rto = describeRecoveryMetric({ targetSeconds: objective.rtoTargetSeconds, actualSeconds: objective.rtoActualSeconds });
                  return (
                    <tr key={objective.id}>
                      <th scope="row">
                        {objective.name}
                        <small>{objective.id}</small>
                      </th>
                      <td>
                        {objective.storageKindLabel || describeStorageKind(objective.storageKind)}
                        <small>{objective.scope}</small>
                      </td>
                      <td>
                        <span className="recovery-metric-cell">
                          <strong>{rpo.text}</strong>
                          <RecoveryChip tone={rpo.tone}>{rpo.measured ? rpo.verdictLabel : '未测量'}</RecoveryChip>
                        </span>
                      </td>
                      <td>
                        <span className="recovery-metric-cell">
                          <strong>{rto.text}</strong>
                          <RecoveryChip tone={rto.tone}>{rto.measured ? rto.verdictLabel : '未测量'}</RecoveryChip>
                        </span>
                      </td>
                      <td>
                        {objective.measurementSourceLabel || '未测量'}
                        {objective.measurementRefId ? <small>{objective.measurementRefId}</small> : null}
                        {objective.measurementNote ? <small>{objective.measurementNote}</small> : null}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <p className="recovery-inline-note" role="note">
            <Snowflake size={13} aria-hidden="true" />
            未测量不等于达标；实测值来源只区分最近恢复演练与最近真实故障，演练结果也不能替代真实恢复。
          </p>
          <p className="recovery-block-note">{value.note}</p>
        </>
      )}
    </RecoveryBlockShell>
  );
}

/** 不可变备份卡：启用状态、锁定截止、提供方与验证证据；未启用显示风险。 */
export function ImmutabilityPanel({ block }: { block: RecoveryBlock<ImmutabilityCoverage> }) {
  return (
    <RecoveryBlockShell
      title="不可变备份与存储保护"
      code="IMMUTABILITY"
      description="未启用或未验证都显示风险；未采集不能被当成「没有风险」。"
      block={block}
    >
      {(value) => {
        const summary = summarizeImmutability(value.states);
        return (
          <>
            <p className={cx('recovery-inline-note', summary.tone === 'critical' && 'is-critical')} role="note">
              <ShieldCheck size={13} aria-hidden="true" />{summary.text}
            </p>
            <div className="recovery-immutability-grid">
              {value.states.map((state) => {
                const risk = describeImmutabilityRisk(state);
                return (
                  <article className={cx('recovery-immutability-card', risk.risk && 'is-risk')} key={state.id} aria-label={`不可变备份 ${state.policyName}`}>
                    <header className="recovery-immutability-head">
                      <div>
                        <span>{state.storageKindLabel || describeStorageKind(state.storageKind)}</span>
                        <h3>{state.policyName}</h3>
                        <small>{state.policyId}</small>
                      </div>
                      <RecoveryChip tone={risk.tone}>{risk.label}</RecoveryChip>
                    </header>
                    <dl className="recovery-facts">
                      <div><dt>对象锁提供方</dt><dd>{state.provider || '未提供'}</dd></div>
                      <div><dt>保护模式</dt><dd>{state.mode || '未提供'}</dd></div>
                      <div><dt>锁定截止</dt><dd>{describeImmutabilityLock(state)}</dd></div>
                      <div><dt>验证证据</dt><dd>{state.verification || '未提供验证证据'}</dd></div>
                    </dl>
                    {risk.risk ? (
                      <p className="recovery-risk-note" role="note">
                        <AlertTriangle size={13} aria-hidden="true" />{risk.riskText}
                      </p>
                    ) : (
                      <p className="recovery-inline-note" role="note">
                        <CheckCircle2 size={13} aria-hidden="true" />{risk.riskText}
                      </p>
                    )}
                    <div className="recovery-card-evidence">
                      <EvidenceBadge evidence={state.evidence} />
                      <EvidenceDetail evidence={state.evidence} summary="不可变备份证据" />
                    </div>
                  </article>
                );
              })}
            </div>
            <p className="recovery-block-note">{value.note}</p>
          </>
        );
      }}
    </RecoveryBlockShell>
  );
}

/** Failover / Failback 卡：状态、最近时间、执行人、结果与当前主区域。 */
export function FailoverPanel({ block }: { block: RecoveryBlock<FailoverCoverage> }) {
  return (
    <RecoveryBlockShell
      title="Failover / Failback"
      code="FAILOVER STATE"
      description="备集群就绪不等于已切换；已切回必须同时有 Failover 与 Failback 时间、执行人与结果。"
      block={block}
    >
      {(value) => (
        <>
          <div className="recovery-failover-grid">
            {value.states.map((state) => {
              const status = describeFailoverStatus(state.status);
              const timeline = describeFailoverTimeline(state);
              return (
                <article className="recovery-failover-card" key={state.id} aria-label={`灾备单元 ${state.name}`}>
                  <header className="recovery-failover-head">
                    <div>
                      <span>{state.storageKindLabel || describeStorageKind(state.storageKind)}</span>
                      <h3>{state.name}</h3>
                      <small>{state.id}</small>
                    </div>
                    <RecoveryChip tone={status.tone}>{status.label}</RecoveryChip>
                  </header>
                  <dl className="recovery-facts">
                    <div><dt>当前主区域</dt><dd>{timeline.primaryText}</dd></div>
                    <div><dt>备区域</dt><dd>{state.standbyRegion || '未登记'}</dd></div>
                    <div><dt>最近 Failover</dt><dd>{timeline.failoverText}</dd></div>
                    <div><dt>最近 Failback</dt><dd>{timeline.failbackText}</dd></div>
                    <div><dt>执行人</dt><dd>{timeline.operatorText}</dd></div>
                    <div><dt>执行结果</dt><dd>{timeline.resultText}</dd></div>
                    <div><dt>状态原因</dt><dd>{state.statusReason || '原因未记录'}</dd></div>
                  </dl>
                  <p className="recovery-inline-note" role="note">{status.hint}</p>
                  <div className="recovery-card-evidence">
                    <EvidenceBadge evidence={state.evidence} />
                    <EvidenceDetail evidence={state.evidence} summary="Failover 证据" />
                  </div>
                </article>
              );
            })}
          </div>
          <p className="recovery-block-note">{value.note}</p>
        </>
      )}
    </RecoveryBlockShell>
  );
}

/** 责任边界表：托管 / 外部存储 × 备份 / Fail-safe / 恢复；未界定项显式标注。 */
export function StorageResponsibilityPanel({ block }: { block: RecoveryBlock<StorageResponsibility> }) {
  return (
    <RecoveryBlockShell
      title="存储责任边界"
      code="STORAGE RESPONSIBILITY"
      description="责任归属沿用步骤 12 的互操作责任矩阵；未界定项不会被默认归给平台。"
      block={block}
    >
      {(value) => {
        const summary = summarizeStorageResponsibility(value.rows);
        return (
          <>
            <p className={cx('recovery-inline-note', summary.tone === 'critical' && 'is-critical')} role="note">
              <AlertTriangle size={13} aria-hidden="true" />{summary.text}
              {summary.undefinedRows.length > 0 ? `：${summary.undefinedRows.join('；')}` : ''}
            </p>
            <div className="recovery-table-scroll">
              <table className="recovery-table recovery-responsibility-table" aria-label="存储责任边界">
                <caption>托管 / 外部存储在备份、Fail-safe 与恢复上的责任方</caption>
                <thead>
                  <tr>
                    <th scope="col">存储形态</th>
                    <th scope="col">责任维度</th>
                    <th scope="col">责任方</th>
                    <th scope="col">说明</th>
                  </tr>
                </thead>
                <tbody>
                  {value.rows.map((row) => {
                    const owner = describeRecoveryOwner(row.owner);
                    const undefinedRow = row.undefined || owner.undefined;
                    return (
                      <tr key={`${row.storageKind}-${row.area}`} className={cx(undefinedRow && 'is-undefined')}>
                        <th scope="row">{row.storageKindLabel || describeStorageKind(row.storageKind)}</th>
                        <td>{row.areaLabel}</td>
                        <td>
                          <RecoveryChip tone={undefinedRow ? 'warning' : 'neutral'}>{undefinedRow ? '未界定' : owner.label}</RecoveryChip>
                          <small>{row.ownerNote}</small>
                        </td>
                        <td>{row.detail}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            <p className="recovery-block-note">{value.note}</p>
            <p className="recovery-inline-note" role="note">
              来源连接：托管 {value.managedSourceConnectionId || '未登记'} · 外部 {value.externalSourceConnectionId || '未登记'}
            </p>
          </>
        );
      }}
    </RecoveryBlockShell>
  );
}

/** 供页面复用的演练行摘要（RPO / RTO 只读文案）。 */
export function drillRecoverySummary(drill: RecoveryDrill): string {
  return describeDrillRpoRto(drill);
}
