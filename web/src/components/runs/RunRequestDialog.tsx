import { useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type { PipelineRunDetail, RunRequest, RunRequestInput, RunRequestKind } from '../../types';
import useModalDialog from '../../useModalDialog';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import {
  buildImpactPreview,
  defaultBackfillWindow,
  describeRunRequest,
  estimatePartitionCount,
  formatRunTimestamp,
  summarizeRunRequestImpact,
  toRfc3339FromLocalInput,
  validateBackfillWindow,
} from '../../pipelineRuns';

export interface RunRequestDialogProps {
  pipelineId: string;
  pipelineName: string;
  kind: RunRequestKind;
  run?: PipelineRunDetail | null;
  onSubmit: (input: RunRequestInput) => Promise<RunRequest>;
  onClose: () => void;
}

const KIND_TITLES: Record<RunRequestKind, string> = {
  rerun: '重跑申请',
  backfill: '回填申请',
};

/**
 * 重跑 / 回填确认对话框（路线图 3.5、12.3）。
 * 提交前必须展示影响范围，并明确说明“当前未连接调度器，提交后仅登记待审批申请”；
 * 提交后展示返回的 RunRequest（state=pending、executed=false），不触发任何执行动作。
 */
export function RunRequestDialog({ pipelineId, pipelineName, kind, run, onSubmit, onClose }: RunRequestDialogProps) {
  const dialogRef = useModalDialog();
  const defaults = defaultBackfillWindow();
  const [windowStart, setWindowStart] = useState(defaults.start);
  const [windowEnd, setWindowEnd] = useState(defaults.end);
  const [partitionFilter, setPartitionFilter] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<RunRequest | null>(null);

  const preview = buildImpactPreview(run);
  const partitionEstimate = kind === 'backfill' ? estimatePartitionCount(windowStart, windowEnd) : null;
  const title = `${KIND_TITLES[kind]} · ${pipelineName || pipelineId}`;
  const targetRunId = run?.run.runId;

  const submit = async () => {
    setError(null);
    if (kind === 'rerun' && !targetRunId) {
      setError('请先在运行列表中选择要重跑的目标运行');
      return;
    }
    if (kind === 'backfill') {
      const invalid = validateBackfillWindow(windowStart, windowEnd);
      if (invalid) {
        setError(invalid);
        return;
      }
    }
    const input: RunRequestInput = kind === 'rerun'
      ? { kind, runId: targetRunId }
      : {
        kind,
        windowStart: toRfc3339FromLocalInput(windowStart) ?? undefined,
        windowEnd: toRfc3339FromLocalInput(windowEnd) ?? undefined,
        partitionFilter: partitionFilter.trim() || undefined,
      };
    setSubmitting(true);
    try {
      const request = await onSubmit(input);
      setResult(request);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '申请提交失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer run-request-layer"
      aria-modal="true"
      aria-label={title}
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="run-request-dialog" aria-labelledby="run-request-title">
        <header className="run-request-head">
          <div>
            <span>PIPELINE RUN REQUEST</span>
            <h2 id="run-request-title">{title}</h2>
            <p>链路 <code>{pipelineId}</code>{targetRunId ? <> · 目标运行 <code>{targetRunId}</code></> : null}</p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭运行申请对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result ? (
          <RunRequestResult request={result} kind={kind} onClose={onClose} />
        ) : (
          <>
            <p className="run-request-warning" role="note">
              <AlertTriangle size={16} aria-hidden="true" />
              <span><strong>当前未连接调度器：</strong>提交后仅登记待审批申请，<strong>不会执行任何重跑或回填</strong>；申请状态为 pending，executed 恒为 false。</span>
            </p>

            {kind === 'backfill' && (
              <div className="run-request-form">
                <label>
                  <span>窗口开始</span>
                  <input
                    type="datetime-local"
                    value={windowStart}
                    onChange={(event) => setWindowStart(event.target.value)}
                    aria-label="回填窗口开始时间"
                  />
                </label>
                <label>
                  <span>窗口结束</span>
                  <input
                    type="datetime-local"
                    value={windowEnd}
                    onChange={(event) => setWindowEnd(event.target.value)}
                    aria-label="回填窗口结束时间"
                  />
                </label>
                <label className="run-request-filter">
                  <span>分区过滤（可选）</span>
                  <input
                    type="text"
                    value={partitionFilter}
                    onChange={(event) => setPartitionFilter(event.target.value)}
                    placeholder="例如 region=apac"
                    aria-label="回填分区过滤条件"
                    maxLength={200}
                  />
                </label>
              </div>
            )}

            <section className="run-request-impact" aria-label="影响范围">
              <h3>影响范围</h3>
              <dl>
                <div>
                  <dt>受影响分区</dt>
                  <dd>
                    {kind === 'rerun'
                      ? preview.partitionText
                      : partitionEstimate === null
                        ? '窗口无效，无法估算分区'
                        : `预计 ${partitionEstimate} 个分区（提交后由控制面按窗口生成最终清单）`}
                  </dd>
                  <small>{kind === 'rerun' ? preview.partitionHint : '所选运行的分区仅供参考，实际以申请返回为准。'}</small>
                </div>
                <div>
                  <dt>输出 Snapshot</dt>
                  <dd><code>{preview.outputSnapshotText}</code></dd>
                  <small>{preview.outputSnapshotHint || '未记录快照说明'}</small>
                </div>
                <div>
                  <dt>下游资产数</dt>
                  <dd>{preview.downstreamText}</dd>
                  <small>{preview.downstreamHint || '未记录下游影响说明'}</small>
                </div>
                <div>
                  <dt>预计影响行数</dt>
                  <dd>{preview.estimateText}</dd>
                  <small>估算值，执行后需要以实际运行结果复核。</small>
                </div>
              </dl>
            </section>

            {error && <p className="run-request-error" role="alert">{error}</p>}

            <footer className="run-request-foot">
              <button type="button" className="secondary-action" onClick={onClose} disabled={submitting}>取消</button>
              <button type="button" className="primary-action" onClick={() => void submit()} disabled={submitting || (kind === 'rerun' && !targetRunId)}>
                <span className="action-orbit"><ShieldAlert size={15} aria-hidden="true" /></span>
                <span>{submitting ? '提交中…' : '提交待审批申请'}<small>只登记 · 不执行</small></span>
              </button>
            </footer>
          </>
        )}
      </section>
    </dialog>
  );
}

function RunRequestResult({ request, kind, onClose }: { request: RunRequest; kind: RunRequestKind; onClose: () => void }) {
  const view = describeRunRequest(request);
  const impact = summarizeRunRequestImpact(request.impact);
  return (
    <div className="run-request-result">
      <p className={cx('run-request-result-banner', view.tone)} role="status">
        <CheckCircle2 size={16} aria-hidden="true" />
        <span><strong>{view.title}</strong> · {view.stateText}</span>
      </p>
      <dl className="run-request-result-facts">
        <div><dt>申请 ID</dt><dd><code>{request.requestId}</code></dd></div>
        <div><dt>类型</dt><dd>{kind === 'rerun' ? '重跑' : '回填'}</dd></div>
        {request.targetRunId && <div><dt>目标运行</dt><dd><code>{request.targetRunId}</code></dd></div>}
        {(request.windowStart || request.windowEnd) && (
          <div>
            <dt>回填窗口</dt>
            <dd>{formatRunTimestamp(request.windowStart)} → {formatRunTimestamp(request.windowEnd)}</dd>
          </div>
        )}
        <div><dt>申请时间</dt><dd>{formatRunTimestamp(request.requestedAt)}</dd></div>
        <div><dt>审批要求</dt><dd>{request.requiresApproval ? '需要人工审批' : '无需审批'}</dd></div>
        <div><dt>执行状态</dt><dd className="run-request-not-executed">{request.executed ? '已执行' : '未执行 · executed=false'}</dd></div>
        <div><dt>申请状态</dt><dd><code>state={request.state}</code></dd></div>
        <div><dt>受影响分区</dt><dd>{impact.partitionText}</dd><small>{impact.partitionHint}</small></div>
        <div><dt>输出 Snapshot</dt><dd><code>{impact.outputSnapshotText}</code></dd><small>{impact.outputSnapshotHint}</small></div>
        <div><dt>下游资产数</dt><dd>{impact.downstreamText}</dd><small>{impact.downstreamHint}</small></div>
        <div><dt>预计影响行数</dt><dd>{impact.estimateText}</dd></div>
      </dl>
      <p className="run-request-result-note">{view.detail}</p>
      {(request.impact.affectedPartitions?.length ?? 0) > 0 && (
        <details className="run-request-result-partitions">
          <summary>查看 {request.impact.affectedPartitions.length} 个受影响分区</summary>
          <ul className="run-partition-list">
            {request.impact.affectedPartitions.map((partition) => <li key={partition}><code>{partition}</code></li>)}
          </ul>
        </details>
      )}
      <div className="run-request-result-evidence">
        <EvidenceBadge evidence={request.evidence} />
        <EvidenceDetail evidence={request.evidence} summary="申请证据" />
        <span className="run-request-result-source">来源：{request.evidence?.source?.trim() || '来源未标注'}</span>
      </div>
      <footer className="run-request-foot">
        <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
      </footer>
    </div>
  );
}

export default RunRequestDialog;
