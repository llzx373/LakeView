import { useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type { DeclarativeDetail, DeclarativeRequest, DeclarativeRequestAction } from '../../types';
import useModalDialog from '../../useModalDialog';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import {
  buildDeclarativeRequestPreview,
  describeDeclarativeRequest,
  describeRequestImpact,
  formatDeclarativeTimestamp,
  requestActionLabel,
} from '../../declarativeRefresh';

export interface DeclarativeRequestDialogProps {
  detail: DeclarativeDetail;
  action: DeclarativeRequestAction;
  onSubmit: (action: DeclarativeRequestAction, reason: string) => Promise<DeclarativeRequest>;
  onClose: () => void;
}

/**
 * 刷新 / 暂停 / 恢复确认对话框（路线图 3.5、12.3）。
 * 提交前展示下游影响、下次刷新、成本估算、审批要求与风险；
 * 提交后展示 state=pending、executed=false 的申请结果，绝不执行任何动作。
 */
export function DeclarativeRequestDialog({ detail, action, onSubmit, onClose }: DeclarativeRequestDialogProps) {
  const dialogRef = useModalDialog();
  const [reason, setReason] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<DeclarativeRequest | null>(null);
  const preview = buildDeclarativeRequestPreview(detail, action);
  const title = `${requestActionLabel(action)}申请 · ${detail.object.name}`;

  const submit = async () => {
    setError(null);
    const trimmed = reason.trim();
    if (trimmed.length > 500) {
      setError('申请原因不能超过 500 个字符。');
      return;
    }
    setSubmitting(true);
    try {
      const request = await onSubmit(action, trimmed);
      setResult(request);
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : '申请提交失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer declarative-request-layer"
      aria-modal="true"
      aria-label={title}
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="declarative-request-dialog" aria-labelledby="declarative-request-title">
        <header className="declarative-request-head">
          <div>
            <span>DECLARATIVE REFRESH REQUEST</span>
            <h2 id="declarative-request-title">{title}</h2>
            <p>{preview.detail} · 类型 {detail.object.typeLabel} · 环境 {detail.object.environment || '未采集'}</p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭声明式刷新申请对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result ? (
          <DeclarativeRequestResult request={result} onClose={onClose} />
        ) : (
          <>
            <p className="declarative-request-warning" role="note">
              <AlertTriangle size={16} aria-hidden="true" />
              <span><strong>当前未连接声明式刷新执行器：</strong>提交后仅登记待审批申请，<strong>不会执行刷新、暂停或恢复</strong>；申请固定 requiresApproval=true、executed=false、state=pending。</span>
            </p>

            <section className="declarative-request-impact" aria-label="提交前影响预览">
              <h3>影响范围（提交前预览）</h3>
              <dl>
                <div><dt>动作</dt><dd>{preview.actionLabel}</dd><small>{preview.detail}</small></div>
                <div><dt>下游影响</dt><dd>{preview.downstreamText}</dd><small>基于演示血缘图中的直接下游；多跳影响需单独分析。</small></div>
                <div><dt>下次刷新</dt><dd>{preview.nextRefreshText}</dd><small>{detail.object.refreshInProgress ? '对象当前有刷新进行中。' : '审批通过后排程才会变化。'}</small></div>
                <div><dt>成本估算</dt><dd>{preview.costText}</dd><small>估算口径，不是账单；实际成本以执行证据为准。</small></div>
                <div><dt>审批要求</dt><dd>{preview.approvalText}</dd><small>申请登记不等于审批通过，审批通过也不等于执行完成。</small></div>
              </dl>
            </section>

            <section className="declarative-request-risks" aria-label="风险提示">
              <h3>风险提示</h3>
              <ul>{preview.riskNotes.map((note) => <li key={note}>{note}</li>)}</ul>
            </section>

            <label className="declarative-request-reason">
              <span>申请原因（可选，最多 500 字）</span>
              <textarea
                value={reason}
                onChange={(event) => setReason(event.target.value)}
                maxLength={500}
                rows={3}
                aria-label="声明式刷新申请原因"
                placeholder="说明业务原因、期望完成时间与验证计划"
              />
              <small>{reason.trim().length} / 500</small>
            </label>

            {error && <p className="declarative-request-error" role="alert">{error}</p>}

            <footer className="declarative-request-foot">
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

function DeclarativeRequestResult({ request, onClose }: { request: DeclarativeRequest; onClose: () => void }) {
  const view = describeDeclarativeRequest(request);
  const impact = describeRequestImpact(request.impact);
  return (
    <div className="declarative-request-result">
      <p className={cx('declarative-request-result-banner', view.tone)} role="status">
        <CheckCircle2 size={16} aria-hidden="true" />
        <span><strong>{view.title}</strong> · {view.stateText}</span>
      </p>
      <dl className="declarative-request-result-facts">
        <div><dt>申请 ID</dt><dd><code>{request.requestId}</code></dd></div>
        <div><dt>对象</dt><dd>{request.objectName}<small>{request.objectId}</small></dd></div>
        <div><dt>动作</dt><dd>{request.actionLabel}<small>{request.action}</small></dd></div>
        <div><dt>申请时间</dt><dd>{formatDeclarativeTimestamp(request.requestedAt)}</dd></div>
        <div><dt>审批要求</dt><dd>{view.approvalText}</dd></div>
        <div><dt>执行状态</dt><dd className={cx('declarative-not-executed', view.tone)}>{view.executedText}</dd></div>
        <div><dt>申请状态</dt><dd><code>{view.stateText}</code></dd></div>
        <div><dt>下游影响</dt><dd>{impact.downstreamText}</dd><small>{request.impact.impactNote || ''}</small></div>
        <div><dt>下次刷新</dt><dd>{impact.nextRefreshText}</dd></div>
        <div><dt>成本估算</dt><dd>{impact.costText}</dd></div>
        <div><dt>预计行数 / 时长</dt><dd>{impact.rowsText} · {impact.durationText}</dd></div>
      </dl>
      <section className="declarative-request-risks" aria-label="申请风险提示">
        <h3>风险提示（登记时记录）</h3>
        <ul>{request.riskNotes.map((note) => <li key={note}>{note}</li>)}</ul>
      </section>
      {request.reason && <p className="declarative-request-result-reason"><strong>申请原因：</strong>{request.reason}</p>}
      <p className="declarative-request-result-note">{view.detail}</p>
      <div className="declarative-request-result-evidence">
        <EvidenceBadge evidence={request.evidence} />
        <EvidenceDetail evidence={request.evidence} summary="申请证据" />
        <span>来源：{request.evidence?.source?.trim() || '来源未标注'}</span>
      </div>
      <footer className="declarative-request-foot">
        <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
      </footer>
    </div>
  );
}

export default DeclarativeRequestDialog;
