import { useMemo, useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type { DeploymentDetail, DeploymentRollbackRequest } from '../../types';
import useModalDialog from '../../useModalDialog';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import {
  describeRollbackImpact,
  describeRollbackRequest,
  describeRollbackState,
  describeRollbackTarget,
  formatDeploymentTimestamp,
  summarizeRollbackImpact,
} from '../../deploymentDiff';

export interface RollbackRequestDialogProps {
  detail: DeploymentDetail;
  onSubmit: (targetDeploymentId: string, reason: string) => Promise<DeploymentRollbackRequest>;
  onClose: () => void;
}

/**
 * 回滚确认对话框（路线图 3.5、12.3）。
 * 提交前展示目标版本、影响范围、审批要求、风险与「仅登记申请，未执行」；
 * 提交后展示 state=pending、executed=false 的申请结果，绝不执行任何回滚动作。
 */
export function RollbackRequestDialog({ detail, onSubmit, onClose }: RollbackRequestDialogProps) {
  const dialogRef = useModalDialog();
  const rollback = describeRollbackState(detail.rollback);
  const eligibleTargets = useMemo(
    () => (detail.rollback.targets ?? []).filter((target) => target.eligible),
    [detail.rollback.targets],
  );
  const recommendedId = detail.rollback.recommendedTarget?.deploymentId || eligibleTargets[0]?.deploymentId || '';
  const [targetId, setTargetId] = useState(recommendedId);
  const [reason, setReason] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<DeploymentRollbackRequest | null>(null);
  const selectedTarget = eligibleTargets.find((target) => target.deploymentId === targetId) ?? null;
  const selectedDescription = describeRollbackTarget(selectedTarget);
  const impact = describeRollbackImpact(detail.rollback.impact);

  const submit = async () => {
    setError(null);
    if (!targetId) {
      setError('请选择回滚目标版本。');
      return;
    }
    if (reason.trim().length > 500) {
      setError('申请原因不能超过 500 个字符。');
      return;
    }
    setSubmitting(true);
    try {
      const request = await onSubmit(targetId, reason.trim());
      setResult(request);
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : '回滚申请提交失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer deployments-request-layer"
      aria-modal="true"
      aria-label={`回滚申请 · ${detail.deployment.version}`}
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="deployments-request-dialog" aria-labelledby="deployments-request-title">
        <header className="deployments-request-head">
          <div>
            <span>ROLLBACK REQUEST</span>
            <h2 id="deployments-request-title">回滚申请 · {detail.deployment.version}</h2>
            <p>{detail.deployment.pipelineName} · 环境 {detail.deployment.environmentLabel || '未采集'} · 当前部署 {detail.deployment.id}</p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭回滚申请对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result ? (
          <RollbackRequestResult request={result} onClose={onClose} />
        ) : (
          <>
            <p className="deployments-request-warning" role="note">
              <AlertTriangle size={16} aria-hidden="true" />
              <span><strong>当前未连接部署执行器：</strong>提交后仅登记待审批申请，<strong>不会执行回滚、不会切换 Artifact、不会回退配置</strong>；申请固定 requiresApproval=true、executed=false、state=pending。</span>
            </p>

            {eligibleTargets.length === 0 ? (
              <p className="deployments-request-error" role="alert">
                {rollback.reason || '当前没有可用回滚目标'}
              </p>
            ) : (
              <label className="deployments-request-target">
                <span>回滚目标版本</span>
                <select value={targetId} onChange={(event) => setTargetId(event.target.value)} aria-label="选择回滚目标版本" disabled={submitting}>
                  {eligibleTargets.map((target) => (
                    <option key={target.deploymentId} value={target.deploymentId}>
                      {target.version} · {target.deploymentId} · Commit {target.gitCommitShort}
                    </option>
                  ))}
                </select>
                <small>{selectedDescription.reason} · 部署于 {selectedDescription.deployedAtText}</small>
              </label>
            )}

            <section className="deployments-request-impact" aria-label="提交前影响预览">
              <h3>影响范围（提交前预览）</h3>
              <dl>
                <div><dt>版本变化</dt><dd>{detail.deployment.version} → {selectedTarget?.version || '未选择'}</dd><small>回滚目标必须已完成验证且 Artifact 摘要可解析。</small></div>
                <div><dt>下游影响</dt><dd>{summarizeRollbackImpact(detail.rollback.impact)}</dd><small>基于演示血缘图的影响分析；多跳与非表消费者需单独复核。</small></div>
                <div>
                  <dt>影响范围状态</dt>
                  <dd className={cx(impact.missing ? 'deployments-verdict neutral' : 'deployments-verdict warning')}>{impact.missing ? '未采集' : impact.summary}</dd>
                  <small>{impact.reason}</small>
                </div>
                <div><dt>审批要求</dt><dd>{rollback.approvalText}</dd><small>申请登记不等于审批通过，审批通过也不等于回滚完成。</small></div>
                <div><dt>执行边界</dt><dd>仅登记申请 · 未执行</dd><small>{rollback.executionBoundary}</small></div>
              </dl>
            </section>

            <label className="deployments-request-reason">
              <span>申请原因（可选，最多 500 字）</span>
              <textarea
                value={reason}
                onChange={(event) => setReason(event.target.value)}
                maxLength={500}
                rows={3}
                aria-label="回滚申请原因"
                placeholder="说明业务原因、影响评估与回滚后的验证计划"
                disabled={submitting}
              />
              <small>{reason.trim().length} / 500</small>
            </label>

            {error && <p className="deployments-request-error" role="alert">{error}</p>}

            <footer className="deployments-request-foot">
              <button type="button" className="secondary-action" onClick={onClose} disabled={submitting}>取消</button>
              <button type="button" className="primary-action" onClick={() => void submit()} disabled={submitting || eligibleTargets.length === 0}>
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

function RollbackRequestResult({ request, onClose }: { request: DeploymentRollbackRequest; onClose: () => void }) {
  const view = describeRollbackRequest(request);
  const impact = describeRollbackImpact(request.impact);
  return (
    <div className="deployments-request-result">
      <p className={cx('deployments-request-result-banner', view.tone)} role="status">
        <CheckCircle2 size={16} aria-hidden="true" />
        <span><strong>{view.title}</strong> · {view.stateText}</span>
      </p>
      <dl className="deployments-request-result-facts">
        <div><dt>申请 ID</dt><dd><code>{request.requestId}</code></dd></div>
        <div><dt>链路</dt><dd>{request.pipelineName}<small>{request.pipelineId}</small></dd></div>
        <div><dt>目标版本</dt><dd>{view.targetText}</dd></div>
        <div><dt>申请时间</dt><dd>{formatDeploymentTimestamp(request.requestedAt)}</dd></div>
        <div><dt>审批要求</dt><dd>{view.approvalText}</dd></div>
        <div><dt>执行状态</dt><dd className="deployments-not-executed">{view.executedText}</dd></div>
        <div><dt>申请状态</dt><dd><code>{view.stateText}</code></dd></div>
        <div><dt>下游影响</dt><dd>{impact.summary}</dd><small>{impact.reason}</small></div>
      </dl>
      <section className="deployments-request-risks" aria-label="回滚申请风险提示">
        <h3>风险提示（登记时记录）</h3>
        <ul>{request.riskNotes.map((note) => <li key={note}>{note}</li>)}</ul>
      </section>
      {request.reason && <p className="deployments-request-result-reason"><strong>申请原因：</strong>{request.reason}</p>}
      <p className="deployments-request-result-note">{view.note}</p>
      <div className="deployments-request-result-evidence">
        <EvidenceBadge evidence={request.evidence} />
        <EvidenceDetail evidence={request.evidence} summary="回滚申请证据" />
        <span>来源：{request.evidence?.source?.trim() || '来源未标注'}</span>
      </div>
      {request.state === 'pending' && (
        <p className="deployments-request-result-hint" role="note">
          <ShieldAlert size={14} aria-hidden="true" />申请已登记为待审批；本次响应头声明 X-LakeView-Execution: not-executed。
        </p>
      )}
      <footer className="deployments-request-foot">
        <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
      </footer>
    </div>
  );
}

export default RollbackRequestDialog;
