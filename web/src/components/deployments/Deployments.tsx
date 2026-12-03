import { useCallback, useMemo, useState } from 'react';
import { AlertTriangle, Filter, GitBranch, RefreshCw, ShieldCheck } from 'lucide-react';
import type { ConfigDrift, DeploymentDetail, DeploymentRollbackRequest, DeploymentSummary, Pipeline, RecordEnvelope } from '../../types';
import { useResource } from '../../useResource';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { resolveDefaultDeploymentId, resolveDeploymentSelection } from '../../deploymentDiff';
import {
  DeploymentConfigDiffPanel,
  DeploymentDefinitionDiffPanel,
  DeploymentDriftPanel,
  DeploymentHero,
  DeploymentPerformancePanel,
  DeploymentRollbackPanel,
  DeploymentRoster,
  DeploymentSchemaChangesPanel,
  DeploymentStatusTimeline,
} from './DeploymentPanels';
import { RollbackRequestDialog } from './RollbackRequestDialog';

/**
 * 数据链路 · 部署版本页签（步骤 17 / 路线图 5.3.3）。
 *
 * 数据全部来自独立按需 GET（/pipelines/{id}/deployments、/deployments/{id}、
 * /pipelines/{id}/config-drift），不读取 SSE 快照；回滚入口只 POST 待审批申请，
 * 绝不执行回滚。
 *
 * 三状态（计划 / 已应用 / 已验证）分开呈现：已应用但未验证的部署固定展示
 * 「已应用但未验证」；性能退化只作为相关性观察；未采集区块统一使用 DataStatePanel。
 */
export function Deployments({ pipeline }: { pipeline: Pipeline }) {
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [rollbackOpen, setRollbackOpen] = useState(false);
  const list = useResource<DeploymentSummary>(`/api/v1/pipelines/${encodeURIComponent(pipeline.id)}/deployments?limit=20`);
  const rows = useMemo(() => list.data ?? [], [list.data]);
  const activeId = useMemo(
    () => resolveDeploymentSelection(rows, selectedId ?? resolveDefaultDeploymentId(rows)),
    [rows, selectedId],
  );
  const detail = useResource<DeploymentDetail>(activeId ? `/api/v1/deployments/${encodeURIComponent(activeId)}` : null, { shape: 'record' });
  const drift = useResource<ConfigDrift>(`/api/v1/pipelines/${encodeURIComponent(pipeline.id)}/config-drift`, { shape: 'record' });

  const reloadAll = useCallback(() => {
    void list.reload();
    void detail.reload();
    void drift.reload();
  }, [list.reload, detail.reload, drift.reload]);

  const submitRollback = useCallback(async (targetDeploymentId: string, reason: string): Promise<DeploymentRollbackRequest> => {
    if (!activeId) throw new Error('尚未选择部署');
    const response = await fetch(`/api/v1/deployments/${encodeURIComponent(activeId)}/rollback-requests`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ targetDeploymentId, ...(reason.trim() ? { reason: reason.trim() } : {}) }),
      signal: AbortSignal.timeout(8000),
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const record = payload as RecordEnvelope<DeploymentRollbackRequest> | null;
      const declaredReason = record && typeof record.reason === 'string' ? record.reason.trim() : '';
      const declaredError = payload && typeof payload === 'object' && typeof (payload as { error?: unknown }).error === 'string'
        ? (payload as { error: string }).error
        : '';
      throw new Error(declaredReason || declaredError || `回滚申请提交失败（HTTP ${response.status}）`);
    }
    const record = payload as RecordEnvelope<DeploymentRollbackRequest> | null;
    if (!record || record.value === null || record.value === undefined) {
      throw new Error('控制面返回了空的回滚申请，未登记任何动作');
    }
    void detail.reload();
    return record.value;
  }, [activeId, detail.reload]);

  const selectedDetail = detail.record;

  return (
    <div className="deployments" aria-label={`${pipeline.name} 部署版本`}>
      <section className="panel deployments-intro" aria-label="部署版本概览">
        <div className="deployments-intro-copy">
          <span>DEPLOYMENT VERSIONS</span>
          <h2>部署版本、配置差异与回滚证据</h2>
          <p>{pipeline.name} · 定义版本、Git Commit、Artifact 摘要、审批、三状态、配置与 SQL 差异、性能影响与回滚证据都来自独立按需接口。</p>
          <p className="deployments-note">
            <ShieldCheck size={13} aria-hidden="true" />
            全部为内置演示数据：未连接真实部署系统与镜像仓库；已应用不等于已验证；性能退化只是相关性观察；回滚只登记待审批申请，绝不执行。
          </p>
        </div>
        <div className="deployments-intro-meta">
          <span className="deployments-demo-chip"><Filter size={13} aria-hidden="true" />演示数据 · 非实时</span>
          <EvidenceBadge evidence={list.evidence} compact={false} />
          <EvidenceDetail evidence={list.evidence} summary="部署列表证据" />
          <button type="button" className="secondary-action" onClick={reloadAll}>
            <RefreshCw size={14} aria-hidden="true" />刷新部署数据
          </button>
        </div>
      </section>

      {list.state !== 'collected' || rows.length === 0 ? (
        <section className="panel deployments-block">
          <h2>部署历史</h2>
          <DataStatePanel
            state={list.state}
            reason={list.reason || (rows.length === 0 ? '已采集部署接口，但该链路没有部署历史。' : '')}
            title="部署历史"
          />
        </section>
      ) : (
        <>
          <DeploymentRoster items={rows} activeId={activeId} onSelect={setSelectedId} pipelineName={pipeline.name} />

          {detail.state !== 'collected' || !selectedDetail ? (
            <section className="panel deployments-block">
              <h2>部署详情</h2>
              <DataStatePanel state={detail.state} reason={detail.reason} title="部署详情" />
            </section>
          ) : (
            <>
              <DeploymentHero detail={selectedDetail} />
              <DeploymentStatusTimeline status={selectedDetail.deployment.status} />
              <DeploymentConfigDiffPanel diff={selectedDetail.configDiff} />
              <DeploymentDefinitionDiffPanel diff={selectedDetail.definitionDiff} />
              <DeploymentPerformancePanel impact={selectedDetail.performanceImpact} />
              <DeploymentRollbackPanel rollback={selectedDetail.rollback} onRequest={() => setRollbackOpen(true)} />
              <DeploymentDriftPanel
                drift={drift.record}
                state={drift.state}
                reason={drift.reason}
                evidence={drift.evidence ?? selectedDetail.drift.evidence}
              />
              <DeploymentSchemaChangesPanel changes={selectedDetail.schemaChanges} />
            </>
          )}
        </>
      )}

      <section className="deployments-disclosure" role="note" aria-label="部署数据边界">
        <AlertTriangle size={15} aria-hidden="true" />
        <div>
          <strong>证据与执行边界</strong>
          <p>计划、已应用与已验证分开登记；配置差异只展示密钥引用；性能差异只做相关性观察；回滚只登记待审批申请。</p>
          <small>来源：内置部署演示数据（origin=demo，observedAt 为空，isEstimate=true）。变更 ID 复用步骤 04 的演示 Schema 变更申请，回滚影响范围复用步骤 05 的血缘影响分析。</small>
        </div>
      </section>

      <p className="deployments-link-note">
        <GitBranch size={14} aria-hidden="true" />
        相关证据：流处理正确性页签用于核对 Exactly-once 与 Checkpoint 的实际覆盖；运行历史页签提供部署后运行的执行证据。
      </p>

      {rollbackOpen && selectedDetail && (
        <RollbackRequestDialog
          detail={selectedDetail}
          onSubmit={submitRollback}
          onClose={() => setRollbackOpen(false)}
        />
      )}
    </div>
  );
}

export default Deployments;
