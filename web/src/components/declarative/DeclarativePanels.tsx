import { useMemo } from 'react';
import { AlertTriangle, Boxes, Clock3, Database, GitBranch, History, Layers3, RefreshCw, Snowflake } from 'lucide-react';
import type { DeclarativeDetail, DeclarativeObjectSummary, RefreshRun } from '../../types';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  backfillStatusTone,
  consistencyMemberStateTone,
  consistencyStatusTone,
  declarativeStatusTone,
  declarativeTypeLabel,
  describeBackfill,
  describeConsistency,
  describeConsistencyMember,
  describeFreshness,
  describeFreezeRange,
  describePausedObject,
  describeRefreshCost,
  describeRefreshMode,
  describeRefreshResult,
  describeRefreshSummary,
  describeSchedule,
  formatDeclarativeTimestamp,
  formatLagSeconds,
  formatRefreshBytes,
  formatRefreshDuration,
  formatRefreshRows,
  refreshModeTone,
  refreshResultTone,
} from '../../declarativeRefresh';

/** 声明式对象详情头：类型、命名空间、Owner、状态与新鲜度。 */
export function DeclarativeHero({ detail }: { detail: DeclarativeDetail }) {
  const object = detail.object;
  const freshness = describeFreshness(detail.freshness);
  const pausedNote = describePausedObject(detail);
  return (
    <section className="panel declarative-hero" aria-label={`${object.name} 对象概览`}>
      <span className={cx('declarative-hero-icon', declarativeStatusTone(object.status))} aria-hidden="true"><Boxes size={22} /></span>
      <div className="declarative-hero-copy">
        <span>{declarativeTypeLabel(object.type)} · {object.namespace}</span>
        <h2>{object.name}</h2>
        <p>
          Owner {object.owner || '未采集'} · 环境 {object.environment || '未采集'} · 状态
          <strong className={cx('declarative-inline-status', declarativeStatusTone(object.status))}> {object.statusLabel}</strong>
          {object.refreshInProgress && <small className="declarative-refreshing">刷新中（未完成，不进入刷新历史）</small>}
        </p>
        <small>血缘节点 {object.lineageNodeId || '未采集'} · {object.lineageNodeKind || '未采集'}</small>
        {pausedNote && <p className="declarative-paused-note"><Snowflake size={13} aria-hidden="true" />{pausedNote}</p>}
      </div>
      <div className="declarative-hero-facts">
        <div>
          <dt>目标新鲜度</dt>
          <dd>{detail.definition.targetLagText || '未采集'}<small>{detail.definition.targetLagSource || '配置来源未采集'}</small></dd>
        </div>
        <div>
          <dt>实际新鲜度</dt>
          <dd className={cx('declarative-freshness', freshness.tone)}>{freshness.actualText}<small>{freshness.targetText}</small></dd>
        </div>
        <div>
          <dt>刷新模式</dt>
          <dd className={cx('declarative-mode', refreshModeTone(detail.refreshMode.mode))}>{detail.refreshMode.modeLabel}<small>{detail.refreshMode.reason || '模式原因未采集'}</small></dd>
        </div>
        <div>
          <dt>一致性</dt>
          <dd className={cx('declarative-consistency-inline', consistencyStatusTone(detail.consistency.status))}>{detail.consistency.statusLabel || '未采集'}<small>{detail.consistency.groupName || '未加入一致性组'}</small></dd>
        </div>
      </div>
      <div className="declarative-hero-meta">
        <EvidenceBadge evidence={object.evidence} />
        <EvidenceDetail evidence={object.evidence} summary="对象证据" />
      </div>
      <p className="declarative-hero-warning" role="note">
        <AlertTriangle size={15} aria-hidden="true" />
        <span>{freshness.detail} {freshness.thresholdText}</span>
      </p>
    </section>
  );
}

/** 定义 SQL：figure + 可聚焦 pre；不以语法高亮作为唯一信息通道。 */
export function DeclarativeDefinitionPanel({ detail }: { detail: DeclarativeDetail }) {
  const definition = detail.definition;
  return (
    <section className="panel declarative-block" aria-label="对象定义">
      <header className="declarative-block-head">
        <div>
          <span>DECLARATIVE DEFINITION</span>
          <h2>定义 SQL</h2>
          <p>定义存在不等于已在远端创建，也不等于刷新已执行或结果已验证。</p>
        </div>
        <div className="declarative-block-meta">
          <EvidenceBadge evidence={definition.evidence} />
          <EvidenceDetail evidence={definition.evidence} summary="定义证据" />
        </div>
      </header>
      <figure className="declarative-sql-figure">
        <figcaption>定义版本 {definition.version || '未采集'} · 定义时间 {formatDeclarativeTimestamp(definition.definedAt)}</figcaption>
        <pre tabIndex={0} aria-label={`${detail.object.name} 的定义 SQL`} className="declarative-sql">{definition.sql || '未采集定义 SQL'}</pre>
      </figure>
      <dl className="declarative-fact-grid">
        <div><dt>Target Lag</dt><dd>{definition.targetLagText || '未采集'}（{definition.targetLagSeconds} 秒）<small>{definition.targetLagSource || '配置来源未采集'}</small></dd></div>
        <div><dt>定义边界</dt><dd>{definition.note || '未声明'}</dd></div>
      </dl>
    </section>
  );
}

/** 基表与直接下游依赖：表格是主通道，说明图形只是补充。 */
export function DeclarativeDependenciesPanel({ detail }: { detail: DeclarativeDetail }) {
  const dependencies = detail.dependencies;
  return (
    <section className="panel declarative-block" aria-label="基表与下游依赖">
      <header className="declarative-block-head">
        <div>
          <span>DEPENDENCIES & DOWNSTREAM</span>
          <h2>基表与下游依赖</h2>
          <p>{dependencies.lineageNote || '依赖来自演示血缘图。'}</p>
        </div>
        <div className="declarative-block-meta">
          <EvidenceBadge evidence={dependencies.evidence} />
          <EvidenceDetail evidence={dependencies.evidence} summary="依赖证据" />
        </div>
      </header>
      {dependencies.state !== 'collected' ? (
        <DataStatePanel state={dependencies.state} reason={dependencies.reason} title="依赖关系" />
      ) : (
        <>
          <div className="declarative-dependency-summary">
            基表 {dependencies.baseTableCount} 个 · 直接下游 {dependencies.downstreamCount} 个
            {dependencies.maskedDownstreamCount > 0 && <span className="declarative-masked">其中 {dependencies.maskedDownstreamCount} 个下游被权限遮罩</span>}
          </div>
          <DependencyTable title="基表依赖" rows={dependencies.baseTables} empty="没有采集到基表依赖；这不等于没有上游。" />
          <DependencyTable title="直接下游" rows={dependencies.downstream} empty="没有采集到直接下游；0 不代表没有下游。" />
          <p className="declarative-note">{dependencies.note || '只列出直接依赖；多跳影响请查看资产血缘与影响分析。'}</p>
        </>
      )}
    </section>
  );
}

function DependencyTable({ title, rows, empty }: { title: string; rows: DeclarativeDetail['dependencies']['baseTables']; empty: string }) {
  return (
    <div className="declarative-subblock">
      <h3>{title}</h3>
      {rows.length === 0 ? (
        <p className="declarative-note" role="note">{empty}</p>
      ) : (
        <div className="declarative-table-scroll">
          <table className="declarative-table declarative-dependency-table" aria-label={title}>
            <thead>
              <tr><th scope="col">节点</th><th scope="col">类型</th><th scope="col">命名空间</th><th scope="col">Owner</th><th scope="col">来源</th><th scope="col">说明</th></tr>
            </thead>
            <tbody>
              {rows.map((dependency) => (
                <tr key={`${dependency.role}-${dependency.id}`} className={cx(dependency.masked && 'is-masked')}>
                  <th scope="row">
                    {dependency.masked ? <span className="declarative-masked">{dependency.name}</span> : dependency.name}
                    <small>{dependency.assetId || dependency.externalTable || dependency.id}</small>
                  </th>
                  <td>{dependency.kindLabel || dependency.kind || '未知类型'}</td>
                  <td>{dependency.namespace || '—'}</td>
                  <td>{dependency.owner || '—'}</td>
                  <td>
                    {dependency.masked ? '权限受限' : dependency.external ? '外部系统' : dependency.role === 'base' ? '演示血缘' : '演示血缘'}
                    {dependency.masked && dependency.hiddenChildren > 0 && <small>隐藏 {dependency.hiddenChildren} 个下游</small>}
                  </td>
                  <td>{dependency.maskReason || dependency.note || '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/** 刷新模式与选择原因、全量 / 重新初始化原因。 */
export function DeclarativeRefreshModePanel({ detail }: { detail: DeclarativeDetail }) {
  const info = detail.refreshMode;
  const described = describeRefreshMode(info);
  return (
    <section className="panel declarative-block" aria-label="刷新模式与原因">
      <header className="declarative-block-head">
        <div>
          <span>REFRESH MODE</span>
          <h2>刷新模式与原因</h2>
          <p>模式选择必须解释“为什么”；全量刷新与重新初始化必须分别给出触发原因。</p>
        </div>
        <div className="declarative-block-meta">
          <span className={cx('declarative-mode-pill', described.tone)}>{described.label}</span>
          <EvidenceBadge evidence={info.evidence} />
          <EvidenceDetail evidence={info.evidence} summary="模式证据" />
        </div>
      </header>
      <dl className="declarative-fact-grid">
        <div>
          <dt>为什么选择该模式</dt>
          <dd className={cx(described.reasonMissing && 'declarative-missing-value')}>{described.reason}</dd>
        </div>
        <div>
          <dt>全量刷新原因</dt>
          <dd className={cx(!described.fullRefreshReason && 'declarative-missing-value')}>{described.fullRefreshReason || '当前没有全量刷新原因（非全量模式）'}</dd>
        </div>
        <div>
          <dt>重新初始化原因</dt>
          <dd className={cx(!described.reinitializeReason && 'declarative-missing-value')}>
            {described.reinitializeReason || '没有发生重新初始化'}
            {info.reinitialized && <small>最近重新初始化 {formatDeclarativeTimestamp(info.lastReinitializedAt)}</small>}
          </dd>
        </div>
        <div>
          <dt>最近全量刷新</dt>
          <dd>{info.lastFullRefreshAt ? formatDeclarativeTimestamp(info.lastFullRefreshAt) : '未记录全量刷新时间'}</dd>
        </div>
      </dl>
      <p className="declarative-note">{info.note || '模式原因来自演示定义与上游能力评估。'}</p>
    </section>
  );
}

/** 调度、执行与最近失败。 */
export function DeclarativeSchedulePanel({ detail }: { detail: DeclarativeDetail }) {
  const schedule = detail.schedule;
  const failure = detail.failure;
  return (
    <section className="panel declarative-block" aria-label="调度与最近失败">
      <header className="declarative-block-head">
        <div>
          <span>SCHEDULE & EXECUTION</span>
          <h2>调度与最近失败</h2>
          <p>{describeSchedule(schedule)}</p>
        </div>
        <div className="declarative-block-meta">
          <EvidenceBadge evidence={schedule.evidence} />
          <EvidenceDetail evidence={schedule.evidence} summary="调度证据" />
        </div>
      </header>
      {schedule.state !== 'collected' ? (
        <DataStatePanel state={schedule.state} reason={schedule.reason} title="调度与执行" />
      ) : (
        <dl className="declarative-fact-grid">
          <div><dt>上次刷新时间</dt><dd>{formatDeclarativeTimestamp(schedule.lastRefreshAt)}<small>{schedule.lastRefreshResultLabel || '结果未采集'}</small></dd></div>
          <div><dt>下次刷新时间</dt><dd>{formatDeclarativeTimestamp(schedule.nextRefreshAt)}<small>{schedule.nextRefreshSource || '排程来源未采集'}</small></dd></div>
          <div><dt>上次刷新时长</dt><dd>{formatRefreshDuration(schedule.lastDurationMs)}</dd></div>
          <div><dt>当前刷新</dt><dd>{schedule.refreshInProgress ? `刷新中 · ${formatDeclarativeTimestamp(schedule.currentRefreshStartedAt)}` : '没有进行中的刷新'}<small>{schedule.currentRefreshNote || '刷新中的执行不计入历史结果'}</small></dd></div>
        </dl>
      )}
      <div className="declarative-failure-block">
        <header>
          <h3>最近失败</h3>
          <EvidenceBadge evidence={failure.evidence} />
          <EvidenceDetail evidence={failure.evidence} summary="失败证据" />
        </header>
        {failure.state !== 'collected' ? (
          <DataStatePanel state={failure.state} reason={failure.reason} title="最近失败" />
        ) : failure.hasFailure ? (
          <div className="declarative-failure-card">
            <p><AlertTriangle size={14} aria-hidden="true" />{failure.reason || '失败原因未采集'}</p>
            <small>失败时间 {formatDeclarativeTimestamp(failure.lastFailedAt)} · 连续失败 {failure.consecutiveFailures} 次</small>
            {failure.errorExcerpt && <pre tabIndex={0} aria-label="最近失败错误摘录">{failure.errorExcerpt}</pre>}
            <small>{failure.note}</small>
          </div>
        ) : (
          <p className="declarative-note">{failure.note || '已采集的刷新历史中没有失败记录。'}</p>
        )}
      </div>
      <p className="declarative-note">{schedule.note}</p>
    </section>
  );
}

/** 刷新历史：图形只做趋势提示，表格是等价数据通道。 */
export function DeclarativeRefreshHistoryPanel({ detail, runs, state, reason, evidence }: {
  detail: DeclarativeDetail;
  runs: RefreshRun[];
  state: DeclarativeDetail['object']['freshnessState'] | string;
  reason: string;
  evidence?: DeclarativeDetail['evidence'] | null;
}) {
  const summary = describeRefreshSummary(detail.refreshSummary);
  return (
    <section className="panel declarative-block" aria-label="刷新历史">
      <header className="declarative-block-head">
        <div>
          <span>REFRESH HISTORY</span>
          <h2>刷新历史</h2>
          <p>{summary} · 成本一律为估算口径，不是账单。</p>
        </div>
        <div className="declarative-block-meta">
          {evidence && <EvidenceBadge evidence={evidence} />}
          {evidence && <EvidenceDetail evidence={evidence} summary="刷新历史证据" />}
        </div>
      </header>
      {state !== 'collected' ? (
        <DataStatePanel state={state} reason={reason} title="刷新历史" />
      ) : runs.length === 0 ? (
        <DataStatePanel state="empty" reason="已采集刷新接口，但当前范围内没有已结束的刷新记录。" title="刷新历史" />
      ) : (
        <RefreshHistoryChart runs={runs} />
      )}
      <p className="declarative-note">{detail.refreshSummary.note || '刷新历史只包含已结束的刷新；刷新中的执行不计入结果统计。'}</p>
    </section>
  );
}

function RefreshHistoryChart({ runs }: { runs: RefreshRun[] }) {
  const chronological = useMemo(() => [...runs].reverse(), [runs]);
  const maxDuration = Math.max(1, ...chronological.map((run) => Math.max(0, run.durationMs)));
  const width = 640;
  const height = 160;
  const gap = 6;
  const barWidth = Math.max(8, (width - gap * (chronological.length + 1)) / chronological.length);
  const summary = `刷新耗时图：${runs.length} 次已结束刷新，最长 ${formatRefreshDuration(maxDuration)}；等价数据表见下方。`;
  return (
    <figure className="declarative-refresh-figure">
      <figcaption>刷新耗时（毫秒） · 仅展示已结束刷新</figcaption>
      <svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label={summary} className="declarative-refresh-chart">
        <line x1={0} y1={height - 20} x2={width} y2={height - 20} className="declarative-refresh-axis" />
        {chronological.map((run, index) => {
          const value = Math.max(0, run.durationMs);
          const barHeight = Math.max(2, (value / maxDuration) * (height - 46));
          const x = gap + index * (barWidth + gap);
          const y = height - 22 - barHeight;
          return (
            <g key={run.refreshId}>
              <rect x={x} y={y} width={barWidth} height={barHeight} rx={3} className={cx('declarative-refresh-bar', refreshResultTone(run.result))}>
                <title>{`${formatDeclarativeTimestamp(run.startedAt)} · ${run.modeLabel} · ${run.resultLabel} · ${formatRefreshDuration(run.durationMs)}`}</title>
              </rect>
              <text x={x + barWidth / 2} y={height - 6} textAnchor="middle" className="declarative-refresh-axis-label">
                {index + 1}
              </text>
            </g>
          );
        })}
      </svg>
      <div className="declarative-refresh-legend" aria-hidden="true">
        <span><i className="legend-success" />成功</span>
        <span><i className="legend-failed" />失败</span>
        <span><i className="legend-skipped" />跳过</span>
      </div>
      <div className="declarative-table-scroll">
        <table className="declarative-table declarative-refresh-table" aria-label="刷新历史等价数据表（模式、触发、时长、行数、字节、Warehouse、估算成本、结果与原因）">
          <thead>
            <tr>
              <th scope="col">刷新</th>
              <th scope="col">模式</th>
              <th scope="col">触发</th>
              <th scope="col">时长</th>
              <th scope="col">行数</th>
              <th scope="col">字节</th>
              <th scope="col">Warehouse</th>
              <th scope="col">估算成本</th>
              <th scope="col">结果</th>
              <th scope="col">跳过 / 失败原因</th>
            </tr>
          </thead>
          <tbody>
            {runs.map((run) => {
              const result = describeRefreshResult(run);
              return (
                <tr key={run.refreshId}>
                  <th scope="row">
                    {formatDeclarativeTimestamp(run.startedAt)}
                    <small>{run.refreshId}{run.reinitialized ? ' · 重新初始化' : ''}</small>
                    <small>输入 {run.inputSnapshot || '未采集'} → 输出 {run.outputSnapshot || '未采集'}</small>
                  </th>
                  <td>{run.modeLabel}<small>{run.modeReason}</small></td>
                  <td>{run.triggerLabel}<small>{run.triggerReason}</small></td>
                  <td>{formatRefreshDuration(run.durationMs)}</td>
                  <td>{formatRefreshRows(run.rowsProcessed)}</td>
                  <td>{formatRefreshBytes(run.bytesProcessed)}</td>
                  <td>{run.warehouseName}<small>{run.warehouseId}</small></td>
                  <td>{describeRefreshCost(run.estimatedCost, run.currency)}</td>
                  <td><span className={cx('declarative-result-pill', result.tone)}>{result.label}</span><small>{result.detail}</small></td>
                  <td>
                    {result.reasonText}
                    {result.excerptText && <pre tabIndex={0} aria-label="刷新错误摘录">{result.excerptText}</pre>}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </figure>
  );
}

/** 一致性快照卡：达成 / 部分落后 / 未采集三态 + 成员清单。 */
export function DeclarativeConsistencyPanel({ detail }: { detail: DeclarativeDetail }) {
  const consistency = detail.consistency;
  const described = describeConsistency(consistency);
  return (
    <section className="panel declarative-block" aria-label="一致性快照">
      <header className="declarative-block-head">
        <div>
          <span>CONSISTENCY SNAPSHOT</span>
          <h2>一致性快照</h2>
          <p>{consistency.groupName || '该对象不属于任何一致性快照组'} · {described.detail}</p>
        </div>
        <div className="declarative-block-meta">
          <span className={cx('declarative-consistency-pill', described.tone)}>{described.label}</span>
          <EvidenceBadge evidence={consistency.evidence} />
          <EvidenceDetail evidence={consistency.evidence} summary="一致性证据" />
        </div>
      </header>
      {consistency.state !== 'collected' ? (
        <DataStatePanel state={consistency.state} reason={consistency.reason} title="一致性快照" />
      ) : (
        <>
          <dl className="declarative-fact-grid">
            <div><dt>一致快照时间</dt><dd>{described.snapshotText}<small>目标快照 {described.targetSnapshotText}</small></dd></div>
            <div><dt>成员计数</dt><dd>{described.countsText}</dd></div>
            <div><dt>快照来源</dt><dd>{described.sourceText}</dd></div>
          </dl>
          <div className="declarative-table-scroll">
            <table className="declarative-table declarative-consistency-table" aria-label="一致性快照组成员与各自最近刷新时间">
              <thead>
                <tr><th scope="col">成员</th><th scope="col">类型</th><th scope="col">最近刷新</th><th scope="col">实际新鲜度</th><th scope="col">状态</th></tr>
              </thead>
              <tbody>
                {(consistency.members ?? []).map((member) => (
                  <tr key={member.objectId}>
                    <th scope="row">{member.name}<small>{member.objectId}</small></th>
                    <td>{member.typeLabel || declarativeTypeLabel(member.type)}</td>
                    <td>{formatDeclarativeTimestamp(member.lastRefreshAt)}</td>
                    <td>{formatLagSeconds(member.actualLagSeconds)}</td>
                    <td><span className={cx('declarative-member-pill', consistencyMemberStateTone(member.state))}>{member.stateLabel}</span><small>{describeConsistencyMember(member)}</small></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      <p className="declarative-note">{consistency.note}</p>
    </section>
  );
}

/** 冻结与回填卡：范围、状态、进度与幂等说明。 */
export function DeclarativeBackfillPanel({ detail }: { detail: DeclarativeDetail }) {
  const backfill = detail.freezeBackfill;
  const described = describeBackfill(backfill);
  // 后端可能把「已采集但为空」的集合序列化为 null（历史版本会这样），
  // 这里统一收敛为数组，避免对 null 取 length 导致整页渲染失败。
  const partitions = backfill.range?.partitions ?? [];
  return (
    <section className="panel declarative-block" aria-label="冻结与回填">
      <header className="declarative-block-head">
        <div>
          <span>FREEZE & BACKFILL</span>
          <h2>冻结与回填</h2>
          <p>{described.detail}</p>
        </div>
        <div className="declarative-block-meta">
          <span className={cx('declarative-backfill-pill', described.tone, backfillStatusTone(backfill.status))}>{described.label}</span>
          <EvidenceBadge evidence={backfill.evidence} />
          <EvidenceDetail evidence={backfill.evidence} summary="回填证据" />
        </div>
      </header>
      {backfill.state !== 'collected' ? (
        <DataStatePanel state={backfill.state} reason={backfill.reason} title="冻结与回填" />
      ) : (
        <>
          <dl className="declarative-fact-grid">
            <div><dt>冻结范围</dt><dd>{describeFreezeRange(backfill.range)}</dd></div>
            <div><dt>回填状态</dt><dd>{backfill.statusLabel || described.label}</dd></div>
            <div><dt>进度</dt><dd>{described.progressText}</dd></div>
            <div><dt>幂等说明</dt><dd>{described.idempotencyText}</dd></div>
          </dl>
          <div className="declarative-progress" role="progressbar" aria-label="回填进度" aria-valuemin={0} aria-valuemax={100} aria-valuenow={backfill.progressPercent ?? undefined}>
            <i style={{ width: `${Math.max(0, Math.min(100, backfill.progressPercent ?? 0))}%` }} />
            <span>{backfill.progressPercent === null ? '进度未采集' : `${Math.round(backfill.progressPercent)}%`}</span>
          </div>
          {partitions.length > 0 && (
            <details className="declarative-partitions">
              <summary>查看冻结分区清单（{partitions.length} 个）</summary>
              <p>{partitions.join('、')}</p>
            </details>
          )}
        </>
      )}
      <p className="declarative-note">{backfill.note}</p>
    </section>
  );
}

/** 刷新成本聚合：按对象归集，标注估算与非账单口径。 */
export function DeclarativeCostPanel({ detail }: { detail: DeclarativeDetail }) {
  const costs = detail.costs;
  return (
    <section className="panel declarative-block" aria-label="刷新成本聚合">
      <header className="declarative-block-head">
        <div>
          <span>REFRESH COST</span>
          <h2>刷新成本聚合</h2>
          <p>按对象归集的估算刷新成本，不是账单；跳过刷新成本为 0，但仍计入刷新次数。</p>
        </div>
        <div className="declarative-block-meta">
          <EvidenceBadge evidence={costs.evidence} />
          <EvidenceDetail evidence={costs.evidence} summary="成本证据" />
        </div>
      </header>
      {costs.state !== 'collected' ? (
        <DataStatePanel state={costs.state} reason={costs.reason} title="刷新成本" />
      ) : (
        <>
          <div className="declarative-cost-cards">
            <div className="declarative-cost-card"><span>总估算成本</span><strong>{describeRefreshCost(costs.totalEstimatedCost, costs.currency)}</strong><small>{costs.runCount} 次已结束刷新</small></div>
            <div className="declarative-cost-card"><span>平均每次</span><strong>{describeRefreshCost(costs.averageEstimatedCost, costs.currency)}</strong><small>含零成本跳过</small></div>
            <div className="declarative-cost-card"><span>最近一次</span><strong>{describeRefreshCost(costs.lastRefreshCost, costs.currency)}</strong><small>最近一次已结束刷新</small></div>
          </div>
          <dl className="declarative-fact-grid">
            <div><dt>处理行数 / 字节</dt><dd>{formatRefreshRows(costs.rowsProcessed)} · {formatRefreshBytes(costs.bytesProcessed)}</dd></div>
            <div><dt>口径</dt><dd>{costs.costBasisLabel || '估算成本'} · {costs.billingStatus || 'estimate-not-bill'}<small>{costs.isEstimate ? 'isEstimate=true' : 'isEstimate=false（异常）'}</small></dd></div>
            <div><dt>归集维度</dt><dd>{costs.attribution.project || '未采集'} · {costs.attribution.environment || '未采集'} · {costs.attribution.domain || '未采集'}<small>Owner {costs.attribution.owner || '未采集'} · Warehouse {costs.attribution.warehouse || '未采集'} · Asset {costs.attribution.assetId || '未关联'}</small></dd></div>
            <div><dt>统计窗口</dt><dd>{costs.window || '未采集'}</dd></div>
          </dl>
          <p className="declarative-note">{costs.note}</p>
        </>
      )}
    </section>
  );
}

/** 一致性证明：把摘要对象转为可读说明，供列表与详情共用。 */
export function describeDeclarativeRow(row: DeclarativeObjectSummary): string {
  if (row.freshnessState !== 'collected') return '实际新鲜度未采集';
  if (row.freshnessViolated) return `新鲜度违约 · ${row.freshnessThresholdText || '阈值未声明'}`;
  return `新鲜度达标 · ${formatLagSeconds(row.actualLagSeconds)}`;
}

export const DECLARATIVE_ICONS = { Boxes, Database, GitBranch, Clock3, History, Layers3, RefreshCw };
