import { useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type { Pipeline, ReplayImpact, ReplayRequest, ReplayRequestInput, ReplaySource, SavepointState } from '../../types';
import useModalDialog from '../../useModalDialog';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import { formatRunTimestamp } from '../../pipelineRuns';
import { describeDuplicateWriteRisk, describeReplayRequest, formatStateSize, summarizeReplayImpact } from '../../streamingCorrectness';

export interface ReplayRequestDialogProps {
  pipeline: Pipeline;
  impact: ReplayImpact;
  savepoints?: SavepointState | null;
  onSubmit: (input: ReplayRequestInput) => Promise<ReplayRequest>;
  onClose: () => void;
}

/**
 * 重放确认对话框（路线图 3.5、12.3、10.4）。
 * 提交前必须展示影响范围，并明确说明“当前未连接重放通道，提交后仅登记待审批申请”；
 * 提交后展示返回的 ReplayRequest（state=pending、executed=false），不触发任何重放动作。
 */
export function ReplayRequestDialog({ pipeline, impact, savepoints, onSubmit, onClose }: ReplayRequestDialogProps) {
  const dialogRef = useModalDialog();
  const restorePoints = savepoints?.restorePoints ?? [];
  const [source, setSource] = useState<ReplaySource>(restorePoints.length ? 'savepoint' : 'offset');
  const [checkpointId, setCheckpointId] = useState(restorePoints[0]?.savepointId ?? '');
  const [offsetText, setOffsetText] = useState('');
  const [reason, setReason] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<ReplayRequest | null>(null);

  const title = `重放申请 · ${pipeline.name || pipeline.id}`;
  const preview = summarizeReplayImpact(impact);

  const submit = async () => {
    setError(null);
    const trimmedReason = reason.trim();
    if (!trimmedReason) {
      setError('请填写重放原因：审批人需要知道为什么必须重放。');
      return;
    }
    if (trimmedReason.length > 500) {
      setError('重放原因不能超过 500 个字符。');
      return;
    }
    const input: ReplayRequestInput = { source, reason: trimmedReason };
    if (source === 'savepoint') {
      if (!checkpointId.trim()) {
        setError('请选择一个可恢复点。');
        return;
      }
      input.checkpointId = checkpointId.trim();
    } else {
      const offset = Number(offsetText.trim());
      if (!offsetText.trim() || !Number.isInteger(offset) || offset < 0) {
        setError('起始 offset 必须是非负整数。');
        return;
      }
      input.offset = offset;
    }
    setSubmitting(true);
    try {
      const request = await onSubmit(input);
      setResult(request);
    } catch (reasonValue) {
      setError(reasonValue instanceof Error ? reasonValue.message : '重放申请提交失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer replay-request-layer"
      aria-modal="true"
      aria-label={title}
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="replay-request-dialog" aria-labelledby="replay-request-title">
        <header className="replay-request-head">
          <div>
            <span>PIPELINE REPLAY REQUEST</span>
            <h2 id="replay-request-title">{title}</h2>
            <p>链路 <code>{pipeline.id}</code> · 当前重放目标 <code>{preview.targetText}</code></p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭重放申请对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result ? (
          <ReplayRequestResult request={result} onClose={onClose} />
        ) : (
          <>
            <p className="replay-request-warning" role="note">
              <AlertTriangle size={16} aria-hidden="true" />
              <span><strong>当前未连接重放通道：</strong>提交后仅登记待审批申请，<strong>不会执行任何重放</strong>；申请状态为 pending，executed 恒为 false。</span>
            </p>

            <fieldset className="replay-request-sources">
              <legend>重放起点</legend>
              <label className={cx(source === 'savepoint' && 'active')}>
                <input
                  type="radio"
                  name="replay-source"
                  value="savepoint"
                  checked={source === 'savepoint'}
                  disabled={restorePoints.length === 0}
                  onChange={() => setSource('savepoint')}
                />
                <span>从 savepoint 恢复<small>{restorePoints.length ? `${restorePoints.length} 个可恢复点` : '未采集可恢复点'}</small></span>
              </label>
              <label className={cx(source === 'offset' && 'active')}>
                <input
                  type="radio"
                  name="replay-source"
                  value="offset"
                  checked={source === 'offset'}
                  onChange={() => setSource('offset')}
                />
                <span>从 offset 重放<small>指定分区位点</small></span>
              </label>
            </fieldset>

            <div className="replay-request-form">
              {source === 'savepoint' ? (
                <label>
                  <span>可恢复点</span>
                  <select
                    value={checkpointId}
                    onChange={(event) => setCheckpointId(event.target.value)}
                    aria-label="选择可恢复点"
                    disabled={restorePoints.length === 0}
                  >
                    {restorePoints.map((point) => (
                      <option key={point.savepointId} value={point.savepointId}>
                        {point.savepointId} · {formatStateSize(point.sizeBytes)} · {point.createdAt ? formatRunTimestamp(point.createdAt) : '时间未记录'}
                      </option>
                    ))}
                  </select>
                </label>
              ) : (
                <label>
                  <span>起始 offset</span>
                  <input
                    type="number"
                    min={0}
                    step={1}
                    inputMode="numeric"
                    value={offsetText}
                    onChange={(event) => setOffsetText(event.target.value)}
                    placeholder="例如 9214712"
                    aria-label="重放起始 offset"
                  />
                </label>
              )}
              <label className="replay-request-reason">
                <span>重放原因（必填，最多 500 字）</span>
                <textarea
                  value={reason}
                  onChange={(event) => setReason(event.target.value)}
                  maxLength={500}
                  rows={3}
                  aria-label="重放原因"
                  placeholder="说明故障、重放窗口与验证计划"
                />
              </label>
            </div>

            <section className="replay-request-impact" aria-label="当前影响分析">
              <h3>影响范围（提交前分析）</h3>
              <dl>
                <div><dt>受影响分区</dt><dd>{preview.partitionText}</dd><small>{impact.impactNote?.trim() || '影响说明未记录'}</small></div>
                <div><dt>重复写入风险</dt><dd className={cx('streaming-value', preview.riskTone)}>{preview.riskText}</dd><small>{impact.duplicateWriteNote?.trim() || '风险说明未记录'}</small></div>
                <div><dt>输出 Snapshot</dt><dd><code>{preview.outputSnapshotText}</code></dd><small>{impact.outputSnapshotNote?.trim() || '快照说明未记录'}</small></div>
                <div><dt>下游资产</dt><dd>{preview.downstreamText}</dd><small>{impact.impactEvaluated ? '基于内置演示血缘图评估' : '未评估，0 不代表没有下游'}</small></div>
                <div><dt>预计处理行数</dt><dd>{preview.rowsText}</dd><small>{impact.estimateNote?.trim() || '估算口径未声明'}</small></div>
                <div><dt>审批 / 执行</dt><dd>{preview.approvalText}</dd><small>{preview.executedText}</small></div>
              </dl>
              <p className="replay-request-impact-note">选择不同重放起点后，最终影响范围以提交后返回的申请为准；本对话框不会执行重放。</p>
            </section>

            {error && <p className="replay-request-error" role="alert">{error}</p>}

            <footer className="replay-request-foot">
              <button type="button" className="secondary-action" onClick={onClose} disabled={submitting}>取消</button>
              <button type="button" className="primary-action" onClick={() => void submit()} disabled={submitting}>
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

function ReplayRequestResult({ request, onClose }: { request: ReplayRequest; onClose: () => void }) {
  const view = describeReplayRequest(request);
  const impact = summarizeReplayImpact(request.impact);
  const risk = describeDuplicateWriteRisk(request.impact.duplicateWriteRisk);
  return (
    <div className="replay-request-result">
      <p className={cx('replay-request-result-banner', view.tone)} role="status">
        <CheckCircle2 size={16} aria-hidden="true" />
        <span><strong>{view.title}</strong> · {view.stateText}</span>
      </p>
      <dl className="replay-request-result-facts">
        <div><dt>申请 ID</dt><dd><code>{request.requestId}</code></dd></div>
        <div><dt>重放起点</dt><dd>{request.source === 'savepoint' ? 'Savepoint' : 'Offset'}</dd></div>
        {request.checkpointId && <div><dt>可恢复点</dt><dd><code>{request.checkpointId}</code></dd></div>}
        {typeof request.offset === 'number' && <div><dt>起始 offset</dt><dd><code>{request.offset.toLocaleString('zh-CN')}</code></dd></div>}
        <div><dt>申请时间</dt><dd>{formatRunTimestamp(request.requestedAt)}</dd></div>
        <div><dt>审批要求</dt><dd>{request.requiresApproval ? '需要人工审批' : '无需审批'}</dd></div>
        <div><dt>执行状态</dt><dd className="replay-request-not-executed">{request.executed ? '已执行' : '未执行 · executed=false'}</dd></div>
        <div><dt>申请状态</dt><dd><code>state={request.state}</code></dd></div>
        <div><dt>受影响分区</dt><dd>{impact.partitionText}</dd><small>{request.impact.impactNote || ''}</small></div>
        <div><dt>重复写入风险</dt><dd className={cx('streaming-value', risk.tone)}>{risk.label}</dd></div>
        <div><dt>输出 Snapshot</dt><dd><code>{impact.outputSnapshotText}</code></dd><small>{request.impact.outputSnapshotNote || ''}</small></div>
        <div><dt>下游资产</dt><dd>{impact.downstreamText}</dd><small>{request.impact.impactNote || ''}</small></div>
        <div><dt>预计处理行数</dt><dd>{impact.rowsText}</dd></div>
      </dl>
      <p className="replay-request-result-reason"><strong>重放原因：</strong>{request.reason}</p>
      <p className="replay-request-result-note">{view.detail}</p>
      <div className="replay-request-result-evidence">
        <EvidenceBadge evidence={request.evidence} />
        <EvidenceDetail evidence={request.evidence} summary="申请证据" />
        <span>来源：{request.evidence?.source?.trim() || '来源未标注'}</span>
      </div>
      <footer className="replay-request-foot">
        <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
      </footer>
    </div>
  );
}

export default ReplayRequestDialog;
