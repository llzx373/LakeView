import { useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type { MaintenanceOperation, MaintenanceOperationOption, MaintenanceRequest, MaintenanceRequestInput, SnapshotDetail } from '../../types';
import useModalDialog from '../../useModalDialog';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import {
  describeMaintenanceOperation,
  summarizeMaintenanceRequest,
  summarizeMaintenanceRequestImpact,
} from '../../snapshotHealth';
import { formatRunTimestamp } from '../../pipelineRuns';

export interface MaintenanceRequestDialogProps {
  assetId: string;
  assetName: string;
  detail: SnapshotDetail | null;
  operations: MaintenanceOperationOption[];
  onSubmit: (input: MaintenanceRequestInput) => Promise<MaintenanceRequest>;
  onClose: () => void;
}

/**
 * 维护申请确认对话框（路线图 12.3）。
 * 提交前必须展示保留窗口、影响对象、执行者、审批状态与风险，并明确说明
 * “当前未连接维护执行器，提交后仅登记待审批申请”；提交后展示返回的 pending 记录，
 * 不触发任何执行动作。
 */
export function MaintenanceRequestDialog({ assetId, assetName, detail, operations, onSubmit, onClose }: MaintenanceRequestDialogProps) {
  const dialogRef = useModalDialog();
  const fallbackOperation = operations.find((option) => option.applicable)?.operation ?? operations[0]?.operation ?? 'optimize';
  const [operation, setOperation] = useState<MaintenanceOperation>(fallbackOperation);
  const [reason, setReason] = useState('');
  const [dryRun, setDryRun] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<MaintenanceRequest | null>(null);

  const selected = operations.find((option) => option.operation === operation) ?? null;
  const title = `维护申请 · ${assetName || assetId}`;
  const physical = detail?.hasPhysicalLayout === true;

  const submit = async () => {
    setError(null);
    if (!physical) {
      setError('当前资产没有物理布局，不能登记表维护申请');
      return;
    }
    if (!selected || !selected.applicable) {
      setError('请选择适用于当前资产的操作');
      return;
    }
    setSubmitting(true);
    try {
      const request = await onSubmit({ operation, reason: reason.trim() || undefined, dryRun });
      setResult(request);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '维护申请提交失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer maintenance-request-layer"
      aria-modal="true"
      aria-label={title}
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="maintenance-request-dialog" aria-labelledby="maintenance-request-title">
        <header className="maintenance-request-head">
          <div>
            <span>ICEBERG MAINTENANCE REQUEST</span>
            <h2 id="maintenance-request-title">{title}</h2>
            <p>资产 <code>{assetId}</code> · 当前快照 <code>{detail?.currentSnapshot?.snapshotId || '未采集'}</code></p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭维护申请对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result ? (
          <MaintenanceRequestResult request={result} onClose={onClose} />
        ) : (
          <>
            <p className="maintenance-request-warning" role="note">
              <AlertTriangle size={16} aria-hidden="true" />
              <span><strong>当前未连接维护执行器：</strong>提交后仅登记待审批申请，<strong>不会执行任何 optimize / compact / vacuum / expire-snapshots / rewrite-manifests / analyze</strong>；申请状态保持 pending，executed 恒为 false。</span>
            </p>

            <div className="maintenance-request-form">
              <label>
                <span>维护操作</span>
                <select value={operation} onChange={(event) => setOperation(event.target.value as MaintenanceOperation)} aria-label="选择维护操作">
                  {operations.map((option) => (
                    <option key={option.operation} value={option.operation} disabled={!option.applicable}>
                      {describeMaintenanceOperation(option.operation)}{option.applicable ? '' : '（不适用）'}
                    </option>
                  ))}
                </select>
              </label>
              <label className="maintenance-request-dryrun">
                <input type="checkbox" checked={dryRun} onChange={(event) => setDryRun(event.target.checked)} aria-describedby="maintenance-request-dryrun-hint" />
                <span>标记为预演申请（dryRun）<small id="maintenance-request-dryrun-hint">即使不勾选，本接口也不会执行任何维护动作。</small></span>
              </label>
              <label className="maintenance-request-reason">
                <span>申请原因（可选，最多 500 字）</span>
                <textarea value={reason} maxLength={500} onChange={(event) => setReason(event.target.value)} aria-label="维护申请原因" placeholder="例如：统计信息已过期 6 天，需要重算后复核查询计划" />
              </label>
            </div>

            {selected && (
              <section className="maintenance-request-impact" aria-label="影响范围与安全边界">
                <h3>影响范围与安全边界</h3>
                <p className="maintenance-request-operation">{selected.description}</p>
                {!selected.applicable && <p className="maintenance-request-blocked" role="note">{selected.applicabilityReason || '该操作不适用于当前资产'}</p>}
                <dl>
                  <div><dt>阈值</dt><dd>{selected.threshold || '未声明'}</dd></div>
                  <div><dt>保留窗口</dt><dd>{selected.retentionWindow || '未声明'}</dd></div>
                  <div><dt>影响对象</dt><dd>{selected.impactScope || '未声明'}</dd></div>
                  <div><dt>执行者</dt><dd>未连接维护执行器（提交后只登记申请）</dd><small>服务端返回的 approval.executor 会再次确认这一点。</small></div>
                  <div><dt>审批状态</dt><dd>需要人工审批 · 提交后 state=pending</dd><small>审批通过后仍需在具备维护执行器的环境人工执行。</small></div>
                  <div><dt>申请状态</dt><dd>登记后 executed=false，不会重写 / 删除 / 过期任何文件</dd></div>
                </dl>
                {selected.risks.length > 0 && (
                  <div className="maintenance-request-risks">
                    <strong><ShieldAlert size={14} aria-hidden="true" />风险提示</strong>
                    <ul>{selected.risks.map((risk) => <li key={risk}>{risk}</li>)}</ul>
                  </div>
                )}
              </section>
            )}

            {error && <p className="maintenance-request-error" role="alert">{error}</p>}

            <footer className="maintenance-request-foot">
              <button type="button" className="secondary-action" onClick={onClose} disabled={submitting}>取消</button>
              <button type="button" className="primary-action" onClick={() => void submit()} disabled={submitting || !physical || !selected?.applicable}>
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

function MaintenanceRequestResult({ request, onClose }: { request: MaintenanceRequest; onClose: () => void }) {
  const view = summarizeMaintenanceRequest(request);
  const impact = summarizeMaintenanceRequestImpact(request.impact);
  return (
    <div className="maintenance-request-result">
      <p className={cx('maintenance-request-result-banner', view.tone)} role="status">
        <CheckCircle2 size={16} aria-hidden="true" />
        <span><strong>{view.title}</strong> · {view.stateText} · {view.executedText}</span>
      </p>
      <dl className="maintenance-request-result-facts">
        <div><dt>操作</dt><dd>{describeMaintenanceOperation(request.operation)}</dd></div>
        <div><dt>申请时间</dt><dd>{formatRunTimestamp(request.requestedAt)}</dd></div>
        <div><dt>预演标记</dt><dd>{request.dryRun ? 'dryRun=true' : 'dryRun=false'}</dd></div>
        <div><dt>审批</dt><dd>{view.approvalText}</dd><small>{request.approval.executor || '执行者未记录'}</small></div>
        <div><dt>执行状态</dt><dd className="maintenance-request-not-executed">{request.executed ? '已执行' : '未执行 · executed=false'}</dd></div>
        <div><dt>受影响快照</dt><dd>{impact.snapshotText}</dd></div>
        <div><dt>受影响文件</dt><dd>{impact.fileText}</dd></div>
        <div><dt>保留窗口</dt><dd>{impact.retentionText}</dd></div>
        <div><dt>预计释放</dt><dd>{impact.reclaimedText}</dd></div>
        <div><dt>预计扫描</dt><dd>{impact.scannedText}</dd></div>
        <div><dt>时间旅行影响</dt><dd>{impact.timeTravelText}</dd></div>
        <div><dt>申请原因</dt><dd>{request.reason?.trim() || '未填写'}</dd></div>
      </dl>
      <p className="maintenance-request-result-note">{impact.note}</p>
      {request.risks.length > 0 && (
        <div className="maintenance-request-result-risks">
          <strong>风险提示</strong>
          <ul>{request.risks.map((risk) => <li key={risk}>{risk}</li>)}</ul>
        </div>
      )}
      <p className="maintenance-request-result-note">{request.note}</p>
      <div className="maintenance-request-result-evidence">
        <EvidenceBadge evidence={request.evidence} compact={false} />
        <EvidenceDetail evidence={request.evidence} summary="申请证据" />
        <span>来源：{request.evidence?.source?.trim() || '来源未标注'}</span>
      </div>
      <footer className="maintenance-request-foot">
        <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
      </footer>
    </div>
  );
}

export default MaintenanceRequestDialog;
