import { AlertOctagon, RefreshCw, RotateCcw, Undo2 } from 'lucide-react';
import type { DataState, EvidenceMeta, PipelineRunDetail, RunRequestKind } from '../../types';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import {
  describeLastSuccess,
  describeNextRun,
  describeRunStatus,
  describeRunTrigger,
  formatRunBytes,
  formatRunDuration,
  formatRunRows,
  formatRunTimestamp,
} from '../../pipelineRuns';
import { RunBackfillPanel } from './RunBackfill';
import { RunDag } from './RunDag';

export interface RunDetailProps {
  detail?: PipelineRunDetail | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
  onRetry: () => void;
  onRequest: (kind: RunRequestKind) => void;
}

/**
 * 运行详情：Attempt 时间线（含重试原因与错误日志）、任务 DAG（图形 + 等价表格）、
 * 输入输出快照、处理行数与字节、资源用量、回填面板、关联资产与下游影响。
 * 重跑/回填入口只打开确认对话框，不直接调用任何执行动作。
 */
export function RunDetail({ detail, state, reason, evidence, onRetry, onRequest }: RunDetailProps) {
  if (!detail) {
    return (
      <section className="panel run-detail run-detail-empty" aria-label="运行详情">
        <header className="run-block-head">
          <div><span>RUN DETAIL</span><h3>运行详情</h3></div>
          <button type="button" className="secondary-action" onClick={onRetry}><RefreshCw size={14} aria-hidden="true" />刷新</button>
        </header>
        <DataStatePanel state={state} reason={reason} title="运行详情" />
      </section>
    );
  }
  const run = detail.run;
  const status = describeRunStatus(run.status);
  const trigger = describeRunTrigger(run.trigger);
  const facts: Array<[string, string]> = [
    ['排队时间', formatRunTimestamp(run.queuedAt)],
    ['开始时间', formatRunTimestamp(run.startedAt)],
    ['结束时间', run.finishedAt ? formatRunTimestamp(run.finishedAt) : run.status === 'running' ? '未结束' : '未记录'],
    ['总耗时', run.status === 'running' ? `${formatRunDuration(run.durationMs)}（已用时）` : formatRunDuration(run.durationMs)],
    ['尝试次数', run.attemptCount > 0 ? `${run.attemptCount} 次` : '未记录'],
    ['最近成功', describeLastSuccess(run.lastSuccessAt)],
    ['连续失败', run.consecutiveFailures > 0 ? `${run.consecutiveFailures} 次` : '最近无连续失败'],
    ['下次运行', describeNextRun(run.nextRunAt, run.scheduleState)],
    ['输入行数', formatRunRows(run.inputRows)],
    ['输出行数', formatRunRows(run.outputRows)],
    ['输入字节', formatRunBytes(run.inputBytes)],
    ['输出字节', formatRunBytes(run.outputBytes)],
  ];
  const resources: Array<[string, string]> = [
    ['并行度', Number.isFinite(run.resources?.parallelism) ? `${run.resources.parallelism}` : '未记录'],
    ['Slot 秒', Number.isFinite(run.resources?.slotSeconds) ? run.resources.slotSeconds.toLocaleString('zh-CN') : '未记录'],
    ['CPU 核秒', Number.isFinite(run.resources?.cpuCoreSeconds) ? run.resources.cpuCoreSeconds.toFixed(1) : '未记录'],
    ['峰值内存', Number.isFinite(run.resources?.peakMemoryMiB) ? `${run.resources.peakMemoryMiB.toLocaleString('zh-CN')} MiB` : '未记录'],
    ['Shuffle', formatRunBytes(run.resources?.shuffleBytes)],
  ];
  const related = detail.relatedAssets ?? [];
  const impact = detail.downstreamImpact;
  return (
    <section className="panel run-detail" aria-label={`${run.runId} 运行详情`}>
      <header className="run-detail-head">
        <div>
          <div className="run-detail-eyebrow"><span>PIPELINE RUN</span><i aria-hidden="true" /><span>{run.pipelineName || '链路未记录'}</span></div>
          <h2><code>{run.runId}</code></h2>
          <p>{trigger.label} · {status.label} · 输出资产 <code>{run.outputAssetId?.trim() || '未记录'}</code></p>
        </div>
        <div className="run-detail-actions">
          <span className={cx('run-status-pill', status.tone)}><i aria-hidden="true" />{status.label}</span>
          <EvidenceBadge evidence={run.evidence} />
          <EvidenceDetail evidence={run.evidence} summary="运行证据" />
          <button type="button" className="secondary-action" onClick={onRetry}><RefreshCw size={14} aria-hidden="true" />刷新</button>
          <button type="button" className="secondary-action" onClick={() => onRequest('rerun')}><RotateCcw size={14} aria-hidden="true" />重跑此运行</button>
          <button type="button" className="secondary-action" onClick={() => onRequest('backfill')}><Undo2 size={14} aria-hidden="true" />提交回填申请</button>
        </div>
      </header>

      {run.failureSummary?.trim() && (
        <p className="run-detail-failure" role="note"><AlertOctagon size={15} aria-hidden="true" /><span><strong>失败摘要：</strong>{run.failureSummary}</span></p>
      )}

      <dl className="run-facts">{facts.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>

      <section className="run-block" aria-label="输入输出快照">
        <header className="run-block-head"><div><span>SNAPSHOT</span><h3>输入与输出</h3></div></header>
        <dl className="run-facts compact">
          <div><dt>输入 Snapshot</dt><dd><code>{run.inputSnapshot?.trim() || '未记录'}</code></dd></div>
          <div><dt>输出 Snapshot</dt><dd><code>{run.outputSnapshot?.trim() || '未记录'}</code></dd></div>
        </dl>
        <h4>输出分区</h4>
        {run.partitions?.length
          ? <ul className="run-partition-list" aria-label="输出分区">{run.partitions.map((partition) => <li key={partition}><code>{partition}</code></li>)}</ul>
          : <p className="run-muted">未记录输出分区</p>}
      </section>

      <section className="run-block" aria-label="Attempt 时间线">
        <header className="run-block-head">
          <div><span>ATTEMPTS</span><h3>Attempt 时间线</h3></div>
          <small>{run.attemptCount} 次尝试 · 重试必须写明原因</small>
        </header>
        {run.attempts?.length ? (
          <ol className="run-attempt-timeline">
            {run.attempts.map((attempt) => {
              const attemptStatus = describeRunStatus(attempt.status);
              return (
                <li key={attempt.attemptId} className={cx(attemptStatus.tone)}>
                  <span className="run-attempt-marker" aria-hidden="true">{attempt.index}</span>
                  <div className="run-attempt-body">
                    <div className="run-attempt-head">
                      <strong>Attempt {attempt.index}</strong>
                      <span className={cx('run-status-pill', attemptStatus.tone)}><i aria-hidden="true" />{attemptStatus.label}</span>
                      <code>{attempt.attemptId}</code>
                      <small>
                        {formatRunTimestamp(attempt.startedAt)} → {attempt.finishedAt ? formatRunTimestamp(attempt.finishedAt) : '未结束'} · {formatRunDuration(attempt.durationMs)}
                      </small>
                    </div>
                    {attempt.retryReason?.trim() && (
                      <p className="run-attempt-retry"><strong>重试原因：</strong>{attempt.retryReason}</p>
                    )}
                    {(attempt.errorCode?.trim() || attempt.errorMessage?.trim()) && (
                      <p className="run-attempt-error"><strong>{attempt.errorCode?.trim() || 'ERROR'}：</strong>{attempt.errorMessage?.trim() || '未提供错误信息'}</p>
                    )}
                    {(attempt.logExcerpt?.length ?? 0) > 0 && (
                      <ul className="run-log-lines" aria-label={`Attempt ${attempt.index} 日志摘录`}>
                        {attempt.logExcerpt.map((line, index) => <li key={`${attempt.attemptId}-${index}`}><code>{line}</code></li>)}
                      </ul>
                    )}
                    <EvidenceBadge evidence={attempt.evidence} />
                  </div>
                </li>
              );
            })}
          </ol>
        ) : <DataStatePanel state="empty" title="Attempt 时间线" reason="该运行没有 Attempt 记录" />}
      </section>

      {(detail.failureLogs?.length ?? 0) > 0 && (
        <section className="run-block" aria-label="失败日志">
          <header className="run-block-head"><div><span>FAILURE LOGS</span><h3>失败日志</h3></div><small>{detail.failureLogs.length} 条</small></header>
          <ul className="run-failure-logs">
            {detail.failureLogs.map((log, index) => (
              <li key={`${log.scope}-${log.attemptId ?? log.taskId ?? index}-${index}`}>
                <div className="run-failure-log-head">
                  <span>{log.scope === 'attempt' ? 'Attempt' : '任务'}</span>
                  <code>{log.attemptId ?? log.taskId ?? '未记录'}</code>
                  <strong>{log.level}</strong>
                </div>
                <p>{log.message?.trim() || '未提供失败摘要'}</p>
                {(log.lines?.length ?? 0) > 0 && (
                  <ul className="run-log-lines">{log.lines.map((line, lineIndex) => <li key={lineIndex}><code>{line}</code></li>)}</ul>
                )}
                <EvidenceBadge evidence={log.evidence} />
              </li>
            ))}
          </ul>
        </section>
      )}

      <RunDag dag={detail.dag} runId={run.runId} tasks={run.taskRuns} />

      <section className="run-block" aria-label="资源用量">
        <header className="run-block-head"><div><span>RESOURCES</span><h3>资源用量</h3></div><EvidenceBadge evidence={run.resources?.evidence} /></header>
        <dl className="run-facts compact">{resources.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
        <p className="run-muted">{run.resources?.note?.trim() || '未记录资源口径说明'}</p>
      </section>

      <RunBackfillPanel backfill={run.backfill} onRequestBackfill={() => onRequest('backfill')} />

      <section className="run-block" aria-label="关联资产与下游影响">
        <header className="run-block-head"><div><span>IMPACT</span><h3>关联资产与下游影响</h3></div></header>
        <dl className="run-facts compact">
          <div>
            <dt>输出资产</dt>
            <dd>{related.length ? related.map((asset) => `${asset.name}（${asset.namespace || '命名空间未记录'}）`).join('、') : '未关联本地资产'}</dd>
          </div>
          <div><dt>输出快照</dt><dd><code>{run.outputSnapshot?.trim() || '未记录'}</code></dd></div>
          <div>
            <dt>下游资产数</dt>
            <dd>{impact?.evaluated ? `${impact.downstreamAssetCount} 个` : '未评估'}</dd>
            <small>{impact?.note?.trim() || '未记录下游影响说明'}</small>
          </div>
          <div>
            <dt>权限受限下游</dt>
            <dd>{impact?.evaluated ? `${impact.maskedDownstreamCount} 个` : '未评估'}</dd>
            <small>权限受限不等于没有下游，仍需单独授权后复核</small>
          </div>
        </dl>
        {(impact?.downstreamAssets?.length ?? 0) > 0 && (
          <ul className="run-chip-list" aria-label="下游资产">
            {impact.downstreamAssets.map((asset) => <li key={asset}>{asset}</li>)}
          </ul>
        )}
      </section>

      <footer className="run-detail-foot">
        <p>{detail.note?.trim() || '演示运行历史 · 重跑与回填只登记待审批申请，未执行任何动作。'}</p>
        <EvidenceDetail evidence={evidence ?? detail.evidence} summary="详情证据" />
      </footer>
    </section>
  );
}

export default RunDetail;
