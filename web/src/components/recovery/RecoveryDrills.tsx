import type { RecoveryDrill } from '../../types';
import { AlertTriangle, FilePlus2, ShieldCheck } from 'lucide-react';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  describeDrillResult,
  describeDrillRpoRto,
  describeDrillScale,
  describeDrillScope,
  describeDrillSideEffects,
  describeDrillVerificationStatus,
  formatRecoveryDuration,
  formatRecoveryTimestamp,
  summarizeDrillIssues,
  summarizeDrillVerification,
} from '../../recoveryReadiness';
import { RecoveryChip } from './RecoveryPanels';

interface RecoveryDrillsPanelProps {
  items: RecoveryDrill[];
  state: string;
  reason: string;
  evidence?: RecoveryDrill['evidence'];
  onRequest: () => void;
}

/**
 * 恢复演练表：范围、时间、耗时、结果、恢复规模、验证项通过情况、问题清单、实测 RPO / RTO 与副作用。
 *
 * 演练不等于真实恢复：验证项与问题清单逐项保留在可展开区域里，
 * 结果摘要不允许把「部分成功」或「失败」说成成功。
 */
export function RecoveryDrillsPanel({ items, state, reason, evidence, onRequest }: RecoveryDrillsPanelProps) {
  return (
    <section className="panel recovery-block recovery-drills" aria-label="恢复演练">
      <header className="recovery-block-head">
        <div>
          <span>RECOVERY DRILLS</span>
          <h2>恢复演练记录</h2>
          <p>每次演练都保留范围、计划与执行时间、耗时、恢复规模、逐项验证结果、问题清单与实测 RPO / RTO。</p>
        </div>
        <div className="recovery-block-meta">
          <EvidenceBadge evidence={evidence} />
          <EvidenceDetail evidence={evidence} summary="恢复演练证据" />
          <button type="button" className="secondary-action" onClick={onRequest}>
            <FilePlus2 size={14} aria-hidden="true" />申请恢复演练
          </button>
        </div>
      </header>

      {state !== 'collected' || items.length === 0 ? (
        <DataStatePanel
          state={state === 'collected' ? 'empty' : state}
          title="恢复演练"
          reason={reason || '当前范围内没有登记恢复演练'}
        />
      ) : (
        <div className="recovery-table-scroll">
          <table className="recovery-table recovery-drills-table" aria-label="恢复演练记录">
            <caption>恢复演练：范围 / 时间 / 耗时 / 结果 / 恢复规模 / 验证项 / 问题 / 实测 RPO 与 RTO / 副作用</caption>
            <thead>
              <tr>
                <th scope="col">演练</th>
                <th scope="col">范围</th>
                <th scope="col">计划与执行时间</th>
                <th scope="col">耗时</th>
                <th scope="col">结果</th>
                <th scope="col">恢复规模</th>
                <th scope="col">验证项</th>
                <th scope="col">问题清单</th>
                <th scope="col">实测 RPO / RTO</th>
                <th scope="col">副作用</th>
              </tr>
            </thead>
            <tbody>
              {items.map((drill) => {
                const result = describeDrillResult(drill.result);
                const verification = summarizeDrillVerification(drill);
                const issues = summarizeDrillIssues(drill.issues);
                const scale = describeDrillScale(drill);
                const effects = describeDrillSideEffects(drill);
                return (
                  <tr key={drill.id} className={cx(drill.result === 'failed' && 'is-failed', drill.result === 'partial' && 'is-partial')}>
                    <th scope="row">
                      {drill.name}
                      <small>{drill.id}</small>
                      {drill.scopeNote ? <small>{drill.scopeNote}</small> : null}
                      {drill.note ? <small>{drill.note}</small> : null}
                    </th>
                    <td>{drill.scopeLabel || describeDrillScope(drill.scope)}</td>
                    <td>
                      <span>计划 {formatRecoveryTimestamp(drill.plannedAt)}</span>
                      <small>开始 {drill.startedAt ? formatRecoveryTimestamp(drill.startedAt) : '未执行'}</small>
                      <small>结束 {drill.completedAt ? formatRecoveryTimestamp(drill.completedAt) : '未执行'}</small>
                    </td>
                    <td>{formatRecoveryDuration(drill.durationSeconds)}</td>
                    <td>
                      <RecoveryChip tone={result.tone}>{result.label}</RecoveryChip>
                      <small>{drill.recoveryCompleted ? '恢复动作已跑完' : '恢复未完成'}</small>
                    </td>
                    <td>{scale.text}</td>
                    <td>
                      <RecoveryChip tone={verification.tone}>{verification.text}</RecoveryChip>
                      {drill.verification.length > 0 ? (
                        <details className="recovery-drill-details">
                          <summary>逐项验证结果</summary>
                          <ol className="recovery-verification-list" role="list">
                            {drill.verification.map((step) => {
                              const status = describeDrillVerificationStatus(step.status);
                              return (
                                <li key={step.id} className={cx('recovery-verification-item', step.status)}>
                                  <RecoveryChip tone={status.tone}>{status.label}</RecoveryChip>
                                  <span>{step.name}</span>
                                  <small>{step.detail}{step.checkedBy ? ` · 核对人 ${step.checkedBy}` : ''}</small>
                                </li>
                              );
                            })}
                          </ol>
                        </details>
                      ) : null}
                    </td>
                    <td>
                      <RecoveryChip tone={issues.tone}>{issues.text}</RecoveryChip>
                      {drill.issues.length > 0 ? (
                        <details className="recovery-drill-details">
                          <summary>问题与后续行动</summary>
                          <ul className="recovery-issue-list" role="list">
                            {drill.issues.map((issue) => (
                              <li key={issue.id}>
                                <strong>{issue.severityLabel}</strong>
                                <span>{issue.description}</span>
                                <small>Owner {issue.owner} · 后续：{issue.followUp}</small>
                              </li>
                            ))}
                          </ul>
                        </details>
                      ) : null}
                    </td>
                    <td>
                      <span>{describeDrillRpoRto(drill)}</span>
                      {drill.executedBy ? <small>执行人 {drill.executedBy}</small> : null}
                    </td>
                    <td className={cx(effects.tone === 'warning' && 'is-warning')}>{effects.text}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <p className="recovery-inline-note" role="note">
        <ShieldCheck size={13} aria-hidden="true" />
        演练不等于真实恢复：成功演练只证明演练范围内的验证项通过；未通过项与问题清单必须保留到闭环。
      </p>
      <p className="recovery-risk-note" role="note">
        <AlertTriangle size={13} aria-hidden="true" />
        任何恢复、Failover、Failback 或回滚动作都只登记申请，本页不提供执行入口。
      </p>
    </section>
  );
}
