import { useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type {
  AssetUsage,
  DeprecationRequest,
  DeprecationRequestAction,
  DeprecationRequestInput,
  RecordEnvelope,
  SharingObject,
} from '../../types';
import useModalDialog from '../../useModalDialog';
import {
  describeDeprecationRequestAction,
  formatUsageTimestamp,
  summarizeDeprecationRequest,
} from '../../usageCenter';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';

export interface DeprecationRequestDialogProps {
  assetId: string;
  assetName: string;
  usage: AssetUsage;
  sharing: SharingObject[] | null;
  defaultAction: DeprecationRequestAction;
  onClose: () => void;
}

/**
 * 弃用申请确认对话框（路线图 10.5 / 12.3）。
 *
 * 提交前必须展示影响范围（消费者、直接下游、共享对象与活跃订阅者）与
 * 「仅登记申请、未执行」的安全边界；提交后只展示返回的 pending 记录，
 * 绝不发送真实通知、绝不改变共享或弃用状态。
 */
export function DeprecationRequestDialog({ assetId, assetName, usage, sharing, defaultAction, onClose }: DeprecationRequestDialogProps) {
  const dialogRef = useModalDialog();
  const [action, setAction] = useState<DeprecationRequestAction>(defaultAction);
  const [reason, setReason] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<DeprecationRequest | null>(null);

  const consumers = usage.deprecation.consumers;
  const unconfirmed = Math.max(0, usage.deprecation.unconfirmedCount);
  const objects = Array.isArray(sharing) ? sharing : [];
  const activeSubscribers = objects.reduce((sum, object) => sum + object.activeSubscriberCount, 0);
  const title = `弃用申请 · ${assetName || assetId}`;

  const submit = async () => {
    setError(null);
    setSubmitting(true);
    try {
      const input: DeprecationRequestInput = { action, reason: reason.trim() || undefined };
      const response = await fetch(`/api/v1/assets/${encodeURIComponent(assetId)}/deprecation-requests`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(input),
        signal: AbortSignal.timeout(8000),
      });
      const payload = await response.json().catch(() => null);
      if (!response.ok) {
        const message = payload && typeof payload.error === 'string' ? payload.error : `弃用申请失败（HTTP ${response.status}）`;
        throw new Error(message);
      }
      const execution = response.headers.get('X-LakeView-Execution') ?? '';
      if (execution !== 'not-executed') {
        throw new Error(`响应头 X-LakeView-Execution 不是 not-executed（收到 ${execution || '缺失'}），拒绝把该响应当作只登记申请`);
      }
      const record = payload as RecordEnvelope<DeprecationRequest> | null;
      if (!record?.value) throw new Error('响应缺少弃用申请记录');
      if (record.value.executed || record.value.state !== 'pending' || !record.value.requiresApproval) {
        throw new Error('响应违反「只登记、不执行」边界：executed 必须为 false、state 必须为 pending、requiresApproval 必须为 true');
      }
      setResult(record.value);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '弃用申请提交失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer asset-usage-request-layer"
      aria-modal="true"
      aria-label={title}
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="asset-usage-request-dialog" aria-labelledby="asset-usage-request-title">
        <header className="asset-usage-request-head">
          <div>
            <span>DEPRECATION REQUEST</span>
            <h2 id="asset-usage-request-title">{title}</h2>
            <p>资产 <code>{assetId}</code> · 当前流程状态 <code>{usage.deprecation.status}</code></p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭弃用申请对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result ? (
          <DeprecationRequestResult request={result} onClose={onClose} />
        ) : (
          <>
            <p className="asset-usage-request-warning" role="note">
              <AlertTriangle size={16} aria-hidden="true" />
              <span><strong>当前未连接通知与弃用执行器：</strong>提交后只登记待审批申请，<strong>不会发送任何真实通知、不会改变共享或弃用状态、不会回收权限或停止写入</strong>；申请状态保持 pending，executed 恒为 false。</span>
            </p>

            <fieldset className="asset-usage-request-actions-field">
              <legend>申请动作</legend>
              {(['notify-consumers', 'request-deprecation'] as DeprecationRequestAction[]).map((candidate) => (
                <label key={candidate} className={cx('asset-usage-request-option', action === candidate && 'is-selected')}>
                  <input
                    type="radio"
                    name="deprecation-request-action"
                    value={candidate}
                    checked={action === candidate}
                    onChange={() => setAction(candidate)}
                  />
                  <span>
                    <strong>{describeDeprecationRequestAction(candidate)}</strong>
                    <small>{candidate === 'notify-consumers' ? '登记一次消费者通知申请；不会真正发送通知' : '登记弃用审批申请；不会改变弃用状态或下线'}</small>
                  </span>
                </label>
              ))}
            </fieldset>

            <label className="asset-usage-request-reason">
              <span>申请原因（可选，最多 200 字）</span>
              <textarea
                value={reason}
                maxLength={200}
                onChange={(event) => setReason(event.target.value)}
                aria-label="弃用申请原因"
                placeholder="例如：迁移期再次通知未确认消费者，并记录替代资产切换计划"
              />
            </label>

            <section className="asset-usage-request-impact" aria-label="影响范围与安全边界">
              <h3>影响范围与安全边界</h3>
              <dl>
                <div><dt>消费者</dt><dd>{consumers.length} 名（{unconfirmed} 未确认）</dd><small>申请登记不会改变确认状态</small></div>
                <div><dt>直接下游</dt><dd>{usage.downstream.totalAssetCount} 个资产</dd><small>仅 1 跳直接下游；多跳影响请查看血缘页签</small></div>
                <div><dt>共享对象</dt><dd>{objects.length} 个 · {activeSubscribers} 个活跃订阅者</dd><small>未采集的订阅者不计入，也不等于没有订阅者</small></div>
                <div><dt>替代资产</dt><dd>{usage.deprecation.replacementAssetId || '未登记'}</dd><small>{usage.deprecation.deprecatedAt ? `弃用日期：${formatUsageTimestamp(usage.deprecation.deprecatedAt)}` : '弃用日期未登记'}</small></div>
                <div><dt>执行边界</dt><dd>只登记 · 未执行</dd><small>审批后仍需在具备执行器的环境人工执行并留下验证证据</small></div>
              </dl>
              <div className="asset-usage-request-risks">
                <strong><ShieldAlert size={14} aria-hidden="true" />风险提示</strong>
                <ul>
                  <li>申请登记不等于通知送达，也不等于消费者已确认迁移。</li>
                  <li>申请登记不会改变共享对象、订阅者或弃用状态。</li>
                  <li>未采集的订阅者、权限与通知结果不在影响范围中，不能当作 0。</li>
                </ul>
              </div>
              <div className="asset-usage-request-evidence">
                <EvidenceBadge evidence={usage.deprecation.evidence} />
                <EvidenceDetail evidence={usage.deprecation.evidence} summary="弃用流程证据" />
              </div>
            </section>

            {error && <p className="asset-usage-request-error" role="alert">{error}</p>}

            <footer className="asset-usage-request-foot">
              <button type="button" className="secondary-action" onClick={onClose} disabled={submitting}>取消</button>
              <button type="button" className="primary-action" onClick={() => void submit()} disabled={submitting}>
                <span className="action-orbit"><ShieldAlert size={15} aria-hidden="true" /></span>
                <span>{submitting ? '提交中…' : '登记待审批申请'}<small>只登记 · 不执行</small></span>
              </button>
            </footer>
          </>
        )}
      </section>
    </dialog>
  );
}

function DeprecationRequestResult({ request, onClose }: { request: DeprecationRequest; onClose: () => void }) {
  const view = summarizeDeprecationRequest(request);
  return (
    <div className="asset-usage-request-result">
      <p className={cx('asset-usage-request-result-banner', view.tone)} role="status">
        <CheckCircle2 size={16} aria-hidden="true" />
        <span><strong>{view.title}</strong> · {view.stateText} · {view.executedText}</span>
      </p>
      <dl className="asset-usage-request-result-facts">
        <div><dt>申请类型</dt><dd>{view.actionText}</dd></div>
        <div><dt>申请时间</dt><dd>{formatUsageTimestamp(request.requestedAt)}</dd></div>
        <div><dt>审批</dt><dd>{view.approvalText}</dd><small>{request.executionNote || '未说明执行边界'}</small></div>
        <div><dt>影响范围</dt><dd>{view.impactText}</dd></div>
        <div><dt>执行状态</dt><dd className="asset-usage-not-executed">{view.executedText}</dd></div>
        <div><dt>申请原因</dt><dd>{request.reason?.trim() || '未填写'}</dd></div>
      </dl>
      <p className="asset-usage-request-safety" role="note">{view.safetyText}</p>
      {request.riskNotes.length > 0 && (
        <div className="asset-usage-request-risks">
          <strong>风险提示</strong>
          <ul>{request.riskNotes.map((note) => <li key={note}>{note}</li>)}</ul>
        </div>
      )}
      <p className="asset-usage-request-note">{request.note}</p>
      <div className="asset-usage-request-evidence">
        <EvidenceBadge evidence={request.evidence} compact={false} />
        <EvidenceDetail evidence={request.evidence} summary="申请证据" />
        <EvidenceBadge evidence={request.impact.evidence} />
        <EvidenceDetail evidence={request.impact.evidence} summary="影响范围证据" />
      </div>
      <footer className="asset-usage-request-foot">
        <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
      </footer>
    </div>
  );
}

export default DeprecationRequestDialog;
