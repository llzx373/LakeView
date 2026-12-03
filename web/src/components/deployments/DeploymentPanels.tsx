import { useRef } from 'react';
import { AlertTriangle, ArrowRightLeft, Clock3, GitBranch, History, ShieldCheck } from 'lucide-react';
import type { ConfigDiff, ConfigDrift, DefinitionDiff, DeploymentDetail, DeploymentSchemaChange, DeploymentStatus, PerformanceImpact, RollbackState } from '../../types';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  checkPerformanceWindow,
  describeConfigDiff,
  describeConfigDiffItem,
  describeConfigDrift,
  describeDefinitionDiff,
  describeDefinitionDiffLine,
  describeDeploymentStatus,
  describeDriftItem,
  describePerformanceImpact,
  describeRollbackHistoryEntry,
  describeRollbackState,
  describeRollbackTarget,
  driftStateTone,
  formatDeploymentTimestamp,
  performanceVerdictTone,
} from '../../deploymentDiff';

/** 部署详情头：版本、环境、三状态徽章、部署人与审批人与 Artifact。 */
export function DeploymentHero({ detail }: { detail: DeploymentDetail }) {
  const deployment = detail.deployment;
  const status = describeDeploymentStatus(deployment.status);
  return (
    <section className="panel deployments-hero" aria-label={`${deployment.version} 部署概览`}>
      <span className={cx('deployments-hero-icon', status.tone)} aria-hidden="true"><GitBranch size={22} /></span>
      <div className="deployments-hero-copy">
        <span>DEPLOYMENT · {deployment.environmentLabel || '环境未采集'}</span>
        <h2>{deployment.version || '版本未采集'}<small>{deployment.pipelineName}</small></h2>
        <p>
          Commit <code>{deployment.gitCommitShort || '未采集'}</code> · 部署人 {deployment.deployedBy || '未采集'} · 部署时间 {formatDeploymentTimestamp(deployment.deployedAt)}
        </p>
        <p>
          审批人 {deployment.approver || '未采集'} · 审批时间 {formatDeploymentTimestamp(deployment.approvedAt)} · 变更单 {deployment.changeTicket || '未登记'}
        </p>
        <div className="deployments-phase-badges" aria-label="三状态徽章">
          {([
            ['planned', status.planned],
            ['applied', status.applied],
            ['verified', status.verified],
          ] as const).map(([phase, description]) => (
            <span key={phase} className={cx('deployments-phase-badge', description.tone)}>
              <i aria-hidden="true" />
              {description.label} · {description.stateLabel}
            </span>
          ))}
        </div>
        <p className={cx('deployments-status-summary', status.tone)} role="note">
          <AlertTriangle size={14} aria-hidden="true" />
          <span><strong>{status.stageLabel}</strong> · {status.summary}</span>
        </p>
        {status.appliedNotVerified && (
          <p className="deployments-unverified-note" role="note">
            已应用但未验证：部署后验证证据未采集，不能展示为已验证。
          </p>
        )}
      </div>
      <div className="deployments-hero-facts">
        <div>
          <dt>Artifact 镜像</dt>
          <dd><code>{detail.artifact.image || '未采集'}</code><small>Registry {detail.artifact.registry || '未采集'}</small></dd>
        </div>
        <div>
          <dt>镜像摘要</dt>
          <dd><code className="deployments-digest">{detail.artifact.digest || '未采集'}</code><small>构建于 {formatDeploymentTimestamp(detail.artifact.builtAt)}</small></dd>
        </div>
        <div>
          <dt>配置变化</dt>
          <dd>{detail.deployment.configChangedCount} 项<small>定义变更 {detail.deployment.definitionChangedLines} 行</small></dd>
        </div>
        <div>
          <dt>性能判定</dt>
          <dd className={cx('deployments-verdict', performanceVerdictTone(detail.performanceImpact.verdict))}>{detail.performanceImpact.verdictLabel || '未采集'}<small>相关性观测，非因果证明</small></dd>
        </div>
      </div>
      <div className="deployments-hero-meta">
        <EvidenceBadge evidence={detail.evidence} />
        <EvidenceDetail evidence={detail.evidence} summary="部署证据" />
      </div>
      <p className="deployments-hero-warning" role="note">{detail.separationNote || '计划、已应用与已验证必须分开登记；已应用不等于已验证。'}</p>
    </section>
  );
}

/** 三阶段时间线：每阶段独立状态、时间、执行人与证据。 */
export function DeploymentStatusTimeline({ status }: { status: DeploymentStatus }) {
  const described = describeDeploymentStatus(status);
  const rows = [described.planned, described.applied, described.verified];
  return (
    <section className="panel deployments-block" aria-label="部署三状态时间线">
      <header className="deployments-block-head">
        <div>
          <span>PLANNED · APPLIED · VERIFIED</span>
          <h2>三状态时间线</h2>
          <p>计划、已应用与已验证各自登记状态、时间与证据；已应用不等于已验证。</p>
        </div>
        <div className="deployments-block-meta">
          <EvidenceBadge evidence={status.evidence} />
          <EvidenceDetail evidence={status.evidence} summary="状态证据" />
        </div>
      </header>
      <ol className="deployments-timeline">
        {rows.map((row) => (
          <li key={row.label} className={cx('deployments-timeline-item', row.tone)}>
            <span className="deployments-timeline-dot" aria-hidden="true" />
            <div>
              <strong>{row.label}</strong>
              <span className={cx('deployments-phase-state', row.tone)}>{row.stateLabel}</span>
              <small>{row.atText} · {row.byText}</small>
              <p>{row.note}</p>
            </div>
          </li>
        ))}
      </ol>
      <p className="deployments-note" role="note">{status.note || '三状态必须分开登记。'}</p>
    </section>
  );
}

/** 配置差异：表格 + 文本说明双通道，密钥只允许引用。 */
export function DeploymentConfigDiffPanel({ diff }: { diff: ConfigDiff }) {
  const described = describeConfigDiff(diff);
  return (
    <section className="panel deployments-block" aria-label="配置差异">
      <header className="deployments-block-head">
        <div>
          <span>CONFIG DIFF</span>
          <h2>配置差异</h2>
          <p>{described.summary}</p>
        </div>
        <div className="deployments-block-meta">
          <span className={cx('deployments-risk-chip', described.tone)}>{described.riskText}</span>
          <EvidenceBadge evidence={diff.evidence} />
          <EvidenceDetail evidence={diff.evidence} summary="配置差异证据" />
        </div>
      </header>
      {described.missing ? (
        <DataStatePanel state="not-collected" reason={described.reason} title="配置差异" />
      ) : described.isEmpty ? (
        <p className="deployments-empty-line" role="note">{described.changedText} · {described.summary}</p>
      ) : (
        <>
          <div className="deployments-table-scroll">
            <table className="deployments-table deployments-config-table" aria-label="配置差异（字段路径、变更类型、前值、后值、风险标记）">
              <thead>
                <tr>
                  <th scope="col">字段路径</th>
                  <th scope="col">分类</th>
                  <th scope="col">变更类型</th>
                  <th scope="col">前值</th>
                  <th scope="col">后值</th>
                  <th scope="col">风险</th>
                </tr>
              </thead>
              <tbody>
                {diff.items.map((item) => {
                  const itemDescription = describeConfigDiffItem(item);
                  return (
                    <tr key={item.field}>
                      <th scope="row"><code>{item.field}</code><small>{item.label}</small></th>
                      <td>{itemDescription.categoryLabel}</td>
                      <td><span className={cx('deployments-change-chip', configChangeTone(item.changeType))}>{item.changeTypeLabel || configChangeTypeLabelFallback(item.changeType)}</span></td>
                      <td><code>{itemDescription.beforeText}</code></td>
                      <td><code>{itemDescription.afterText}</code></td>
                      <td>
                        <span className={cx('deployments-risk-chip', itemDescription.tone)}>{item.riskLabel || '未知风险'}</span>
                        <small>{item.riskNote}</small>
                        {itemDescription.secretText && <small className="deployments-secret-note">{itemDescription.secretText}</small>}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <details className="deployments-text-alternative">
            <summary>配置差异文本说明（表格的等价可读通道）</summary>
            <ul>
              {diff.items.map((item) => {
                const itemDescription = describeConfigDiffItem(item);
                return (
                  <li key={`text-${item.field}`}>
                    <strong>{item.label}</strong>（<code>{item.field}</code>）：{itemDescription.changeText}；{itemDescription.riskText}
                  </li>
                );
              })}
            </ul>
          </details>
        </>
      )}
      <p className="deployments-note" role="note">
        <ShieldCheck size={13} aria-hidden="true" />{described.secretNote}
      </p>
    </section>
  );
}

function configChangeTone(value: string): string {
  if (value === 'added') return 'warning';
  if (value === 'removed') return 'danger';
  if (value === 'modified') return 'neutral';
  return 'neutral';
}

function configChangeTypeLabelFallback(value: string): string {
  if (value === 'added') return '新增';
  if (value === 'removed') return '删除';
  if (value === 'modified') return '修改';
  return '未知变更';
}

/** 定义文本差异：真实前后文本 + 逐行等价表格。 */
export function DeploymentDefinitionDiffPanel({ diff }: { diff: DefinitionDiff }) {
  const described = describeDefinitionDiff(diff);
  return (
    <section className="panel deployments-block" aria-label="定义差异">
      <header className="deployments-block-head">
        <div>
          <span>DEFINITION DIFF</span>
          <h2>定义 SQL 差异</h2>
          <p>{described.summary}</p>
        </div>
        <div className="deployments-block-meta">
          <span className={cx('deployments-change-chip', described.tone)}>{described.changedText}</span>
          <EvidenceBadge evidence={diff.evidence} />
          <EvidenceDetail evidence={diff.evidence} summary="定义差异证据" />
        </div>
      </header>
      {described.missing ? (
        <DataStatePanel state="not-collected" reason={described.reason} title="定义差异" />
      ) : null}
      <div className="deployments-sql-grid">
        <figure className="deployments-sql-figure">
          <figcaption>前值定义 {diff.fromVersion || '未采集'}</figcaption>
          <pre tabIndex={0} aria-label="部署前定义 SQL" className="deployments-sql">{diff.beforeText || '未采集前值定义'}</pre>
        </figure>
        <figure className="deployments-sql-figure">
          <figcaption>后值定义 {diff.toVersion || '未采集'}</figcaption>
          <pre tabIndex={0} aria-label="部署后定义 SQL" className="deployments-sql">{diff.afterText || '未采集后值定义'}</pre>
        </figure>
      </div>
      {!described.missing && diff.lines.length > 0 && (
        <details className="deployments-text-alternative" open>
          <summary>逐行差异表（行号、类型与摘要）</summary>
          <div className="deployments-table-scroll">
            <table className="deployments-table deployments-definition-table" aria-label="定义逐行差异">
              <thead>
                <tr>
                  <th scope="col">类型</th>
                  <th scope="col">前值行号</th>
                  <th scope="col">后值行号</th>
                  <th scope="col">前值</th>
                  <th scope="col">后值</th>
                  <th scope="col">摘要</th>
                </tr>
              </thead>
              <tbody>
                {diff.lines.map((line, index) => (
                  <tr key={`${line.kind}-${index}`} className={cx('deployments-diff-line', line.kind)}>
                    <th scope="row"><span className={cx('deployments-change-chip', definitionKindTone(line.kind))}>{line.kindLabel || line.kind}</span></th>
                    <td>{line.beforeLineNumber ?? '—'}</td>
                    <td>{line.afterLineNumber ?? '—'}</td>
                    <td><code>{line.before || '—'}</code></td>
                    <td><code>{line.after || '—'}</code></td>
                    <td>{describeDefinitionDiffLine(line)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
      )}
      <p className="deployments-note" role="note">{described.note || '定义差异只说明声明变化，不代表远端已按该定义运行。'}</p>
    </section>
  );
}

function definitionKindTone(value: string): string {
  if (value === 'added') return 'warning';
  if (value === 'removed') return 'danger';
  return 'neutral';
}

/** 性能影响：前后窗口、P95 / 吞吐 / 失败率、判定与非因果声明。 */
export function DeploymentPerformancePanel({ impact }: { impact: PerformanceImpact }) {
  const described = describePerformanceImpact(impact);
  const metrics = [described.p95, described.throughput, described.failureRate];
  const beforeCheck = checkPerformanceWindow(impact.before, impact.minSamplesPerWindow);
  const afterCheck = checkPerformanceWindow(impact.after, impact.minSamplesPerWindow);
  const windowCards = [
    { label: '部署前窗口', range: described.beforeWindowText, check: beforeCheck, window: impact.before },
    { label: '部署后窗口', range: described.afterWindowText, check: afterCheck, window: impact.after },
  ];
  return (
    <section className="panel deployments-block deployments-performance" aria-label="部署前后性能影响">
      <header className="deployments-block-head">
        <div>
          <span>PERFORMANCE IMPACT</span>
          <h2>部署前后性能对比</h2>
          <p>只比较两个绝对时间窗口的观察值，用来提示可能的退化，不证明因果。</p>
        </div>
        <div className="deployments-block-meta">
          <span className={cx('deployments-verdict', described.tone)}>{described.verdictLabel}</span>
          <EvidenceBadge evidence={impact.evidence} />
          <EvidenceDetail evidence={impact.evidence} summary="性能影响证据" />
        </div>
      </header>
      {impact.state !== 'collected' ? (
        <DataStatePanel state={impact.state} reason={described.reason} title="性能影响" />
      ) : null}
      <div className="deployments-window-grid">
        {windowCards.map((card) => (
          <div key={card.label} className={cx('deployments-window-card', !card.check.enoughSamples && 'is-thin')}>
            <span>{card.label}</span>
            <strong>{card.range}</strong>
            <small>采样间隔 {card.window.samplingIntervalMinutes} 分钟 · 样本 {card.check.sampleText}</small>
            {!card.check.enoughSamples && <em>样本不足：不能据此给出退化结论。</em>}
          </div>
        ))}
      </div>
      <div className="deployments-table-scroll">
        <table className="deployments-table deployments-performance-table" aria-label="部署前后性能指标对比">
          <thead>
            <tr><th scope="col">指标</th><th scope="col">部署前</th><th scope="col">部署后</th><th scope="col">变化</th></tr>
          </thead>
          <tbody>
            {metrics.map((metric) => (
              <tr key={metric.label}>
                <th scope="row">{metric.label}</th>
                <td>{metric.beforeText}</td>
                <td>{metric.afterText}</td>
                <td className={cx('deployments-change', metric.tone)}>{metric.changeText}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="deployments-sample-text">{described.sampleText}</p>
      <p className="deployments-note" role="note">{described.reason}</p>
      <p className="deployments-correlation-note" role="note">
        <AlertTriangle size={14} aria-hidden="true" />
        <span><strong>{described.causalityNote.includes('非因果') ? '相关性观测，非因果证明' : '相关性观察（未声明非因果，需人工确认）'}</strong> · {described.causalityNote}</span>
      </p>
      <p className="deployments-note">判定规则：{described.associationNote}</p>
    </section>
  );
}

/** 回滚证据卡：目标版本、是否可回滚、最近回滚结果、影响范围与申请入口。 */
export function DeploymentRollbackPanel({ rollback, onRequest }: { rollback: RollbackState; onRequest: () => void }) {
  const described = describeRollbackState(rollback);
  const history = rollback.history ?? [];
  return (
    <section className="panel deployments-block deployments-rollback" aria-label="回滚证据">
      <header className="deployments-block-head">
        <div>
          <span>ROLLBACK EVIDENCE</span>
          <h2>回滚证据</h2>
          <p>回滚目标、影响范围与历史结果都需要证据；回滚属于高风险操作，只登记申请，不执行。</p>
        </div>
        <div className="deployments-block-meta">
          <span className={cx('deployments-verdict', described.tone)}>{described.rollbackableText}</span>
          <EvidenceBadge evidence={rollback.evidence} />
          <EvidenceDetail evidence={rollback.evidence} summary="回滚证据" />
        </div>
      </header>
      {described.missing ? (
        <DataStatePanel state="not-collected" reason={described.reason} title="回滚证据" />
      ) : null}
      <dl className="deployments-fact-grid">
        <div><dt>是否可回滚</dt><dd className={cx('deployments-verdict', described.tone)}>{described.rollbackableText}<small>{described.reason}</small></dd></div>
        <div><dt>推荐回滚目标</dt><dd>{described.targetText}<small>回滚目标必须已完成验证且 Artifact 摘要可解析。</small></dd></div>
        <div><dt>最近回滚</dt><dd className={cx(described.lastRollbackTone)}>{described.lastRollbackText}<small>{rollback.lastRollback?.failureReason || rollback.lastRollback?.note || '没有回滚记录时按未执行展示。'}</small></dd></div>
        <div><dt>审批要求</dt><dd>{described.approvalText}<small>申请登记不等于审批通过，审批通过也不等于回滚完成。</small></dd></div>
      </dl>
      {rollback.targets?.length > 0 && (
        <div className="deployments-subblock">
          <h3>回滚候选版本</h3>
          <div className="deployments-table-scroll">
            <table className="deployments-table deployments-target-table" aria-label="回滚候选版本">
              <thead>
                <tr><th scope="col">版本 / 部署</th><th scope="col">部署时间</th><th scope="col">Artifact 摘要</th><th scope="col">是否可用</th><th scope="col">依据 / 原因</th></tr>
              </thead>
              <tbody>
                {rollback.targets.map((target) => {
                  const targetDescription = describeRollbackTarget(target);
                  return (
                    <tr key={target.deploymentId || target.version}>
                      <th scope="row">{targetDescription.versionText}</th>
                      <td>{targetDescription.deployedAtText}</td>
                      <td><code className="deployments-digest">{targetDescription.digestText}</code></td>
                      <td><span className={cx('deployments-risk-chip', targetDescription.tone)}>{targetDescription.eligibleText}</span></td>
                      <td>{targetDescription.reason}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}
      <div className="deployments-subblock">
        <h3><ArrowRightLeft size={14} aria-hidden="true" />影响范围</h3>
        {described.impact.missing ? (
          <DataStatePanel state="not-collected" reason={described.impact.reason} title="回滚影响范围" />
        ) : (
          <>
            <p className="deployments-impact-summary">{described.impact.summary}</p>
            <p className="deployments-note">{described.impact.consumersText}</p>
            <p className="deployments-note">{described.impact.reason}</p>
          </>
        )}
      </div>
      {history.length > 0 && (
        <div className="deployments-subblock">
          <h3><History size={14} aria-hidden="true" />回滚历史</h3>
          <div className="deployments-table-scroll">
            <table className="deployments-table deployments-history-table" aria-label="回滚历史">
              <thead>
                <tr><th scope="col">结果</th><th scope="col">版本变化</th><th scope="col">完成时间</th><th scope="col">执行人 / 审批人</th><th scope="col">原因 / 说明</th></tr>
              </thead>
              <tbody>
                {history.map((entry) => {
                  const entryDescription = describeRollbackHistoryEntry(entry);
                  return (
                    <tr key={entry.rollbackId}>
                      <th scope="row"><span className={cx('deployments-change-chip', entryDescription.tone)}>{entry.resultLabel || '未知结果'}</span></th>
                      <td>{entry.fromVersion} → {entry.toVersion}</td>
                      <td>{entryDescription.timeText}</td>
                      <td>{entry.operator || '未采集'}<small>审批 {entry.approver || '未采集'}</small></td>
                      <td>{entryDescription.failureReason || entryDescription.note}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}
      <div className="deployments-rollback-actions">
        <button type="button" className="secondary-action" onClick={onRequest} disabled={!described.canRequest} aria-describedby="deployments-rollback-boundary">
          <ShieldCheck size={14} aria-hidden="true" />提交回滚申请
        </button>
        {!described.canRequest && <span className="deployments-rollback-disabled">当前没有可用回滚目标，无法提交申请。</span>}
      </div>
      <p id="deployments-rollback-boundary" className="deployments-declaration" role="note">
        <ShieldCheck size={14} aria-hidden="true" />{described.executionBoundary}
      </p>
    </section>
  );
}

/** 配置漂移：定义值与实际运行值逐项对比，三态标注。 */
export function DeploymentDriftPanel({ drift, state, reason, evidence }: { drift: ConfigDrift | null; state: string; reason: string; evidence?: DeploymentDetail['drift']['evidence'] }) {
  const described = describeConfigDrift(drift);
  return (
    <section className="panel deployments-block" aria-label="配置漂移">
      <header className="deployments-block-head">
        <div>
          <span>CONFIG DRIFT</span>
          <h2>配置漂移</h2>
          <p>控制面定义值与实际运行值逐项比对；未采集不等于一致。</p>
        </div>
        <div className="deployments-block-meta">
          <span className={cx('deployments-risk-chip', described.tone)}>{described.countsText}</span>
          <EvidenceBadge evidence={evidence ?? drift?.evidence} />
          <EvidenceDetail evidence={evidence ?? drift?.evidence} summary="漂移证据" />
        </div>
      </header>
      {state !== 'collected' || !drift ? (
        <DataStatePanel state={state} reason={reason || described.summary} title="配置漂移" />
      ) : (
        <>
          <p className={cx('deployments-drift-summary', described.tone)} role="status">{described.summary}</p>
          {drift.items.length === 0 ? (
            <p className="deployments-empty-line" role="note">没有可对比的配置项：不能说明没有漂移。</p>
          ) : (
            <div className="deployments-table-scroll">
              <table className="deployments-table deployments-drift-table" aria-label="配置漂移（定义值、实际运行值、状态与来源）">
                <thead>
                  <tr>
                    <th scope="col">字段路径</th>
                    <th scope="col">定义值</th>
                    <th scope="col">实际运行值</th>
                    <th scope="col">状态</th>
                    <th scope="col">说明</th>
                    <th scope="col">实际值来源</th>
                  </tr>
                </thead>
                <tbody>
                  {drift.items.map((item) => {
                    const itemDescription = describeDriftItem(item);
                    return (
                      <tr key={item.field}>
                        <th scope="row"><code>{item.field}</code><small>{item.label}</small></th>
                        <td><code>{itemDescription.definedText}</code></td>
                        <td><code>{itemDescription.actualText}</code></td>
                        <td><span className={cx('deployments-change-chip', itemDescription.tone)}>{itemDescription.stateLabel}</span></td>
                        <td>{itemDescription.note}</td>
                        <td>{itemDescription.sourceText}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
          <p className="deployments-note" role="note"><Clock3 size={13} aria-hidden="true" />{described.sourceNote}</p>
          <p className="deployments-note">{described.note}</p>
        </>
      )}
    </section>
  );
}

/** Schema 变更关联：复用步骤 04 的变更申请 ID，关联不等于已应用。 */
export function DeploymentSchemaChangesPanel({ changes }: { changes: DeploymentSchemaChange[] }) {
  const collected = (changes ?? []).filter((change) => change.state === 'collected');
  return (
    <section className="panel deployments-block" aria-label="Schema 变更关联">
      <header className="deployments-block-head">
        <div>
          <span>SCHEMA CHANGES</span>
          <h2>关联 Schema 变更</h2>
          <p>关联只表示本次部署与该变更申请相关；关联不等于变更已应用或已验证。</p>
        </div>
        <div className="deployments-block-meta">
          <span className={cx('deployments-risk-chip', collected.length ? 'neutral' : 'warning')}>{collected.length} 条关联</span>
          <EvidenceBadge evidence={collected[0]?.evidence ?? changes?.[0]?.evidence} />
          <EvidenceDetail evidence={collected[0]?.evidence ?? changes?.[0]?.evidence} summary="Schema 关联证据" />
        </div>
      </header>
      {collected.length === 0 ? (
        <p className="deployments-empty-line" role="note">本次部署没有关联 Schema 变更申请。</p>
      ) : (
        <div className="deployments-table-scroll">
          <table className="deployments-table deployments-schema-table" aria-label="关联 Schema 变更">
            <thead>
              <tr><th scope="col">变更申请</th><th scope="col">资产</th><th scope="col">审批状态</th><th scope="col">说明</th></tr>
            </thead>
            <tbody>
              {collected.map((change) => (
                <tr key={change.changeRequestId}>
                  <th scope="row"><code>{change.changeRequestId}</code><small>{change.changeRequestTitle || '标题未采集'}</small></th>
                  <td>{change.assetName || change.assetId || '未采集'}<small>{change.assetId}</small></td>
                  <td><span className={cx('deployments-change-chip', change.status === 'pending' ? 'warning' : 'neutral')}>{change.statusLabel || '未知状态'}</span></td>
                  <td>{change.note || '未声明说明'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {collected.length === 0 && (changes ?? []).some((change) => change.state !== 'collected') && (
        <DataStatePanel state="not-collected" reason={(changes ?? []).find((change) => change.state !== 'collected')?.reason} title="Schema 变更关联" />
      )}
    </section>
  );
}

/** 部署列表选择器：表格 + 键盘导航；不含明细区块。 */
export function DeploymentRoster({ items, activeId, onSelect, pipelineName }: { items: DeploymentDetail['deployment'][]; activeId: string | null; onSelect: (id: string) => void; pipelineName: string }) {
  const buttons = useRef<Record<string, HTMLButtonElement | null>>({});
  const selectAt = (index: number) => {
    if (!items.length) return;
    const bounded = (index + items.length) % items.length;
    const next = items[bounded]?.id;
    if (!next) return;
    onSelect(next);
    buttons.current[next]?.focus();
  };
  const currentIndex = Math.max(0, items.findIndex((item) => item.id === activeId));
  return (
    <section className="panel deployments-roster" aria-label={`${pipelineName} 部署历史`}>
      <header className="deployments-roster-head">
        <div>
          <span>DEPLOYMENT HISTORY</span>
          <h2>{pipelineName} · 部署历史</h2>
          <p>按部署时间从新到旧；选中一行查看配置差异、定义差异、性能影响与回滚证据。</p>
        </div>
        <small>键盘：Tab 聚焦行内按钮，↑ / ↓ 切换部署，Home / End 跳到首尾。</small>
      </header>
      <div className="deployments-table-scroll">
        <table className="deployments-table deployments-roster-table" aria-label="部署版本列表（版本、Commit、环境、三状态、漂移与性能判定）">
          <thead>
            <tr>
              <th scope="col">版本 / Commit</th>
              <th scope="col">环境</th>
              <th scope="col">部署人 / 时间</th>
              <th scope="col">审批人</th>
              <th scope="col">三状态</th>
              <th scope="col">配置漂移</th>
              <th scope="col">性能判定</th>
            </tr>
          </thead>
          <tbody>
            {items.map((row) => {
              const active = row.id === activeId;
              const status = describeDeploymentStatus(row.status);
              return (
                <tr key={row.id} className={cx(active && 'is-selected')} aria-current={active ? 'true' : undefined}>
                  <th scope="row">
                    <button
                      type="button"
                      ref={(element) => { buttons.current[row.id] = element; }}
                      className={cx('deployments-select', active && 'active')}
                      aria-pressed={active}
                      aria-label={`选择部署 ${row.version} ${row.id}`}
                      onClick={() => onSelect(row.id)}
                      onKeyDown={(event) => {
                        if (event.key === 'ArrowDown' || event.key === 'ArrowRight') {
                          event.preventDefault();
                          selectAt(currentIndex + 1);
                        } else if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') {
                          event.preventDefault();
                          selectAt(currentIndex - 1);
                        } else if (event.key === 'Home') {
                          event.preventDefault();
                          selectAt(0);
                        } else if (event.key === 'End') {
                          event.preventDefault();
                          selectAt(items.length - 1);
                        }
                      }}
                    >
                      <strong>{row.version}</strong>
                      <small><code>{row.gitCommitShort}</code> · {row.changeTicket || '无变更单'}</small>
                    </button>
                  </th>
                  <td>{row.environmentLabel || '未知环境'}</td>
                  <td>{row.deployedBy || '未采集'}<small>{formatDeploymentTimestamp(row.deployedAt)}</small></td>
                  <td>{row.approver || '未采集'}<small>{row.changeTicket || '无变更单'}</small></td>
                  <td>
                    <span className="deployments-status-cell">
                      <span className={cx('deployments-phase-badge', status.planned.tone)}>计划 · {status.planned.stateLabel}</span>
                      <span className={cx('deployments-phase-badge', status.applied.tone)}>已应用 · {status.applied.stateLabel}</span>
                      <span className={cx('deployments-phase-badge', status.verified.tone)}>已验证 · {status.verified.stateLabel}</span>
                    </span>
                    <small className={cx('deployments-status-summary', status.tone)}>{status.stageLabel}</small>
                    {status.appliedNotVerified && <small className="deployments-unverified-note">已应用但未验证</small>}
                  </td>
                  <td><span className={cx('deployments-change-chip', driftStateTone(row.driftState))}>{row.driftLabel || '未采集'}</span>{row.driftDetected && <small className="deployments-drift-flag">检测到漂移</small>}</td>
                  <td><span className={cx('deployments-verdict', performanceVerdictTone(row.performanceVerdict))}>{row.performanceVerdictLabel || '未采集'}</span></td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p className="deployments-note">三状态分别登记：计划、已应用、已验证；任一项未完成都不会显示成已验证。</p>
    </section>
  );
}
