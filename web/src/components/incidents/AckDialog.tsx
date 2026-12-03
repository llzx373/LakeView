import { useState } from 'react';
import { CheckCircle2, ShieldCheck, X, XCircle } from 'lucide-react';
import type { IncidentDetail, IncidentSummary } from '../../types';
import useModalDialog from '../../useModalDialog';
import { cx } from '../../utils';
import {
  ACK_LOCAL_NOTICE,
  INCIDENT_RESPONDERS,
  describeIncidentAck,
  describeIncidentHeading,
  describeIncidentStatus,
  isIncidentResponder,
} from '../../incidentCenter';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';

export interface AckDialogProps {
  detail: IncidentDetail;
  onSubmit: (by: string, note: string) => Promise<IncidentSummary>;
  onClose: () => void;
}

/**
 * 本地 Ack 对话框（路线图 5.3.5、12.3）。
 *
 * 只做一件事：把「谁在什么时候确认了这起事故」登记到本地控制面。
 * 提交前明确声明「未同步外部告警系统」，提交后展示 localOnly=true、
 * 执行边界与 X-LakeView-Execution: local-registration；不包含任何修复 / 回滚 / 重放入口。
 */
export function AckDialog({ detail, onSubmit, onClose }: AckDialogProps) {
  const dialogRef = useModalDialog();
  const incident = detail.incident;
  const [by, setBy] = useState(INCIDENT_RESPONDERS[0]?.name ?? '');
  const [note, setNote] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<IncidentSummary | null>(null);

  const submit = async () => {
    setError(null);
    if (!isIncidentResponder(by)) {
      setError('请选择演示值班名单中的操作人：未知身份不会被写入事故时间线。');
      return;
    }
    if (note.trim().length > 200) {
      setError('备注不能超过 200 个字符。');
      return;
    }
    setSubmitting(true);
    try {
      setResult(await onSubmit(by, note.trim()));
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : 'Ack 登记失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  const ackView = result ? describeIncidentAck(result.ack) : null;

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer incidents-ack-layer"
      aria-modal="true"
      aria-label={`事故 Ack · ${incident.title}`}
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="incidents-ack-dialog" aria-labelledby="incidents-ack-title">
        <header className="incidents-ack-head">
          <div>
            <span>LOCAL ACK REGISTRATION</span>
            <h2 id="incidents-ack-title">登记本地 Ack</h2>
            <p>{describeIncidentHeading(incident)} · {incident.id}</p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭 Ack 对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result && ackView ? (
          <div className="incidents-ack-result">
            <p className="incidents-ack-result-banner" role="status">
              <CheckCircle2 size={16} aria-hidden="true" />
              <span><strong>Ack 已在本地控制面登记</strong> · {describeIncidentStatus(result.status).label}</span>
            </p>
            <dl className="incidents-ack-result-facts">
              <div><dt>确认人</dt><dd>{result.ack.by || '未记录'}</dd></div>
              <div><dt>确认时间</dt><dd>{result.ack.at ? new Date(result.ack.at).toISOString() : '未记录'}</dd></div>
              <div><dt>事故状态</dt><dd>{describeIncidentStatus(result.status).label}</dd></div>
              <div><dt>同步状态</dt><dd className="incidents-ack-local">{ACK_LOCAL_NOTICE}</dd></div>
              <div><dt>localOnly</dt><dd><code>{String(result.localOnly)}</code></dd></div>
              <div><dt>执行边界</dt><dd><code>X-LakeView-Execution: local-registration</code></dd></div>
            </dl>
            <p className="incidents-inline-note" role="note">
              <ShieldCheck size={14} aria-hidden="true" />
              {result.executionNote || result.ack.syncNote || ACK_LOCAL_NOTICE}
            </p>
            <p className="incidents-ack-result-hint">只登记确认信息：不发送通知、不回写外部告警系统，也不执行修复、回滚或重放。</p>
            <div className="incidents-ack-result-evidence">
              <EvidenceBadge evidence={result.evidence} />
              <EvidenceDetail evidence={result.evidence} summary="Ack 证据" />
            </div>
            <footer className="incidents-ack-foot">
              <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
            </footer>
          </div>
        ) : (
          <>
            <p className="incidents-ack-warning" role="note">
              <ShieldCheck size={16} aria-hidden="true" />
              <span>
                <strong>只在本地控制面登记：</strong>本次 Ack 不会同步到外部告警系统（PagerDuty / IM / 工单都不回写），
                也不会触发任何修复、回滚或重放动作。
              </span>
            </p>

            <label className="incidents-ack-field">
              <span>确认人（演示值班名单）</span>
              <select value={by} onChange={(event) => setBy(event.target.value)} aria-label="选择 Ack 操作人" disabled={submitting}>
                {INCIDENT_RESPONDERS.map((responder) => (
                  <option key={responder.name} value={responder.name}>{responder.name} · {responder.role}</option>
                ))}
              </select>
            </label>

            <label className="incidents-ack-field">
              <span>备注（可选，最多 200 字）</span>
              <textarea
                value={note}
                onChange={(event) => setNote(event.target.value)}
                maxLength={200}
                rows={3}
                aria-label="Ack 备注"
                placeholder="说明接手人、当前判断与下一步（不会同步到外部系统）"
                disabled={submitting}
              />
              <small>{note.trim().length} / 200</small>
            </label>

            {error ? (
              <p className="incidents-ack-error" role="alert">
                <XCircle size={14} aria-hidden="true" />{error}
              </p>
            ) : null}

            <footer className="incidents-ack-foot">
              <button type="button" className="secondary-action" onClick={onClose} disabled={submitting}>取消</button>
              <button type="button" className={cx('primary-action', submitting && 'is-busy')} onClick={() => void submit()} disabled={submitting}>
                <span className="action-orbit"><ShieldCheck size={15} aria-hidden="true" /></span>
                <span>{submitting ? '登记中…' : '登记本地 Ack'}<small>本地登记 · 未同步外部告警系统</small></span>
              </button>
            </footer>
          </>
        )}
      </section>
    </dialog>
  );
}

export default AckDialog;
