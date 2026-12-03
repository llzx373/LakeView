import { useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from 'lucide-react';
import type { RecoveryDrillRequest, RecoveryDrillScope } from '../../types';
import useModalDialog from '../../useModalDialog';
import { cx } from '../../utils';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  RECOVERY_DRILL_SCOPES,
  describeDrillScope,
  describeRecoveryRequestState,
  formatRecoveryTimestamp,
} from '../../recoveryReadiness';

const SCOPE_IMPACTS: Record<RecoveryDrillScope, string[]> = {
  full: [
    '备份链路与本地 Catalog（metadata pointer / 表版本）',
    'Flink / Pipeline 配置、权限策略、质量规则、血缘与快照清单',
    '外部 S3 只读引用：备份责任未界定，申请不能替代责任方确认',
    '温备集群：全量演练可能触发 Failover，影响生产读写',
  ],
  'catalog-metadata': ['本地 Catalog metadata pointer 与表版本', '恢复期间新提交可能排队或失败'],
  'data-files': ['Iceberg 数据文件与快照清单', '恢复前必须冻结写入并确认恢复点'],
  'permission-policy': ['角色 / GRANT 与行列脱敏策略', '恢复后必须逐项核对授权与脱敏数量'],
  'failover-failback': ['温备集群、DNS / 路由、Flink 作业与查询入口', 'Failover 会切换生产主区域，必须准备 Failback 方案'],
};

interface RecoveryDrillDialogProps {
  onSubmit: (scope: RecoveryDrillScope, reason: string) => Promise<RecoveryDrillRequest>;
  onClose: () => void;
}

/**
 * 恢复演练申请确认对话框（路线图 5.3.6、12.3）。
 *
 * 只做一件事：登记一条待审批申请。提交前展示范围、影响与「仅登记申请，未执行」；
 * 提交后展示 requiresApproval=true、executed=false、state=pending 与
 * X-LakeView-Execution: not-executed；不包含任何恢复 / Failover / 回滚执行入口。
 */
export function RecoveryDrillDialog({ onSubmit, onClose }: RecoveryDrillDialogProps) {
  const dialogRef = useModalDialog();
  const [scope, setScope] = useState<RecoveryDrillScope>('full');
  const [reason, setReason] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<RecoveryDrillRequest | null>(null);
  const selected = RECOVERY_DRILL_SCOPES.find((item) => item.value === scope) ?? RECOVERY_DRILL_SCOPES[0];
  const impacts = SCOPE_IMPACTS[scope] ?? [];

  const submit = async () => {
    setError(null);
    if (reason.trim().length > 200) {
      setError('申请原因不能超过 200 个字符。');
      return;
    }
    setSubmitting(true);
    try {
      setResult(await onSubmit(scope, reason.trim()));
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : '演练申请提交失败，请检查控制面连接');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="modal-layer recovery-request-layer"
      aria-modal="true"
      aria-label="申请恢复演练"
      onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}
    >
      <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
      <section className="recovery-request-dialog" aria-labelledby="recovery-request-title">
        <header className="recovery-request-head">
          <div>
            <span>RECOVERY DRILL REQUEST</span>
            <h2 id="recovery-request-title">申请恢复演练</h2>
            <p>范围：{selected?.label ?? describeDrillScope(scope)} · 只登记待审批申请</p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="关闭恢复演练申请对话框" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {result ? (
          <RecoveryDrillRequestResult request={result} onClose={onClose} />
        ) : (
          <>
            <p className="recovery-request-warning" role="note">
              <AlertTriangle size={16} aria-hidden="true" />
              <span>
                <strong>仅登记申请，未执行：</strong>提交后固定 requiresApproval=true、executed=false、state=pending；
                不会执行恢复、Failover、Failback 或数据回滚，也不会改变任何演练记录。
              </span>
            </p>

            <label className="recovery-request-field">
              <span>演练范围</span>
              <select
                value={scope}
                onChange={(event) => setScope(event.target.value as RecoveryDrillScope)}
                aria-label="选择恢复演练范围"
                disabled={submitting}
              >
                {RECOVERY_DRILL_SCOPES.map((item) => (
                  <option key={item.value} value={item.value}>{item.label}</option>
                ))}
              </select>
              <small>{selected?.description}</small>
            </label>

            <section className="recovery-request-impact" aria-label="提交前影响预览">
              <h3>影响范围（提交前预览）</h3>
              <ul>
                {impacts.map((impact) => <li key={impact}>{impact}</li>)}
              </ul>
              <p>演练使用隔离环境或只读副本；演练不等于真实恢复，验证未通过项不能视为已恢复。</p>
            </section>

            <section className="recovery-request-risks" aria-label="风险提示">
              <h3>风险提示</h3>
              <ul>
                <li>申请登记不等于审批通过；审批通过也不等于演练执行，演练结果需要独立证据。</li>
                <li>未测量不得显示为达标：本次申请不会产生任何实测 RPO / RTO。</li>
                <li>外部存储的备份与恢复责任未界定：不能默认由平台执行。</li>
              </ul>
            </section>

            <label className="recovery-request-field">
              <span>申请原因（可选，最多 200 字）</span>
              <textarea
                value={reason}
                onChange={(event) => setReason(event.target.value)}
                maxLength={200}
                rows={3}
                aria-label="恢复演练申请原因"
                placeholder="说明业务原因、期望时间、责任方确认情况与验证计划"
                disabled={submitting}
              />
              <small>{reason.trim().length} / 200</small>
            </label>

            {error ? <p className="recovery-request-error" role="alert">{error}</p> : null}

            <footer className="recovery-request-foot">
              <button type="button" className="secondary-action" onClick={onClose} disabled={submitting}>取消</button>
              <button type="button" className={cx('primary-action', submitting && 'is-busy')} onClick={() => void submit()} disabled={submitting}>
                <span className="action-orbit"><ShieldAlert size={15} aria-hidden="true" /></span>
                <span>{submitting ? '提交中…' : '提交待审批申请'}<small>只登记 · 未执行</small></span>
              </button>
            </footer>
          </>
        )}
      </section>
    </dialog>
  );
}

function RecoveryDrillRequestResult({ request, onClose }: { request: RecoveryDrillRequest; onClose: () => void }) {
  const state = describeRecoveryRequestState(request.state);
  const impact = request.impact;
  return (
    <div className="recovery-request-result">
      <p className="recovery-request-result-banner" role="status">
        <CheckCircle2 size={16} aria-hidden="true" />
        <span><strong>演练申请已登记</strong> · {state.label} · 未执行任何恢复动作</span>
      </p>
      <dl className="recovery-request-result-facts">
        <div><dt>申请 ID</dt><dd><code>{request.requestId}</code></dd></div>
        <div><dt>范围</dt><dd>{request.scopeLabel || describeDrillScope(request.scope)}</dd></div>
        <div><dt>申请时间</dt><dd>{formatRecoveryTimestamp(request.requestedAt)}</dd></div>
        <div><dt>审批要求</dt><dd><code>requiresApproval={String(request.requiresApproval)}</code></dd></div>
        <div><dt>执行状态</dt><dd className="recovery-not-executed"><code>executed={String(request.executed)}</code></dd></div>
        <div><dt>申请状态</dt><dd><code>{request.state}</code> · {state.label}</dd></div>
        <div><dt>执行边界</dt><dd><code>X-LakeView-Execution: not-executed</code></dd></div>
        <div><dt>涉及存储</dt><dd>{impact.includesManagedStorage ? '托管存储' : ''}{impact.includesManagedStorage && impact.includesExternalStorage ? ' + ' : ''}{impact.includesExternalStorage ? '外部存储' : ''}{!impact.includesManagedStorage && !impact.includesExternalStorage ? '未声明' : ''}</dd></div>
        <div><dt>受影响系统</dt><dd>{impact.affectedSystems.length ? impact.affectedSystems.join('、') : '未登记'}</dd></div>
        <div><dt>生产影响风险</dt><dd>{impact.productionImpactRisk || '未登记'}</dd></div>
        <div><dt>预计耗时</dt><dd>{impact.estimatedDurationNote || '未估算'}</dd></div>
      </dl>
      <p className="recovery-inline-note" role="note">{impact.impactNote}</p>
      <section className="recovery-request-risks" aria-label="申请风险提示">
        <h3>风险提示（登记时记录）</h3>
        <ul>{request.riskNotes.map((note) => <li key={note}>{note}</li>)}</ul>
      </section>
      {request.reason ? <p className="recovery-request-result-reason"><strong>申请原因：</strong>{request.reason}</p> : null}
      <p className="recovery-request-result-note">{request.executionNote || request.note}</p>
      <div className="recovery-request-result-evidence">
        <EvidenceBadge evidence={request.evidence} />
        <EvidenceDetail evidence={request.evidence} summary="演练申请证据" />
        <span>来源：{request.evidence?.source?.trim() || '来源未标注'}</span>
      </div>
      <footer className="recovery-request-foot">
        <button type="button" className="secondary-action" onClick={onClose}>关闭</button>
      </footer>
    </div>
  );
}

export default RecoveryDrillDialog;
