import { useCallback, useState } from 'react';
import { AlertTriangle, CheckCircle2, ShieldCheck } from 'lucide-react';
import type { RecoveryDrill, RecoveryDrillRequest, RecoveryDrillScope, RecoveryOverview, RecordEnvelope } from '../../types';
import { useResource } from '../../useResource';
import { DataStatePanel } from '../Evidence';
import {
  BackupPolicyPanel,
  FailoverPanel,
  ImmutabilityPanel,
  RecoveryIntro,
  RecoveryObjectivesPanel,
  ReplicationPanel,
  StorageResponsibilityPanel,
} from './RecoveryPanels';
import { RecoveryDrillsPanel } from './RecoveryDrills';
import { RecoveryDrillDialog } from './RecoveryDrillDialog';

/**
 * 运维观测 · 恢复与容灾页签（步骤 19 / 路线图 5.3.6）。
 *
 * 数据全部来自独立按需 GET（/recovery、/recovery/drills），不读取 SSE 快照；
 * 页面唯一的写操作是「申请恢复演练」（POST /recovery/drill-requests），
 * 且响应固定 requiresApproval=true、executed=false、state=pending，响应头
 * X-LakeView-Execution: not-executed。任何恢复、Failover、Failback 或回滚都不会被执行。
 *
 * 既有的「实时观测」「查询工作负载」「持久历史」「事故与 SLO」页签不受影响：
 * 这里是新增页签，不改动其它页签的任何卡片。
 */
export function RecoveryCenter() {
  const overview = useResource<RecoveryOverview>('/api/v1/recovery', { shape: 'record' });
  const drills = useResource<RecoveryDrill>('/api/v1/recovery/drills?limit=50');
  const [requestOpen, setRequestOpen] = useState(false);
  const [flash, setFlash] = useState<string | null>(null);

  const reloadAll = useCallback(() => {
    setFlash(null);
    void overview.reload();
    void drills.reload();
  }, [overview.reload, drills.reload]);

  const submitRequest = useCallback(async (scope: RecoveryDrillScope, reason: string): Promise<RecoveryDrillRequest> => {
    const response = await fetch('/api/v1/recovery/drill-requests', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ scope, ...(reason.trim() ? { reason: reason.trim() } : {}) }),
      signal: AbortSignal.timeout(8000),
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const record = payload as RecordEnvelope<RecoveryDrillRequest> | null;
      const declaredReason = record && typeof record.reason === 'string' ? record.reason.trim() : '';
      const declaredError = payload && typeof payload === 'object' && typeof (payload as { error?: unknown }).error === 'string'
        ? (payload as { error: string }).error
        : '';
      throw new Error(declaredReason || declaredError || `演练申请提交失败（HTTP ${response.status}）`);
    }
    const record = payload as RecordEnvelope<RecoveryDrillRequest> | null;
    if (!record || record.value === null || record.value === undefined) {
      throw new Error('控制面返回了空的演练申请，未登记任何动作');
    }
    setFlash(`演练申请 ${record.value.requestId} 已登记：state=pending、executed=false；未执行任何恢复、Failover 或回滚动作。`);
    void drills.reload();
    return record.value;
  }, [drills.reload]);

  const value = overview.record;
  const overviewCollected = overview.state === 'collected' && value !== null;

  return (
    <div className="recovery" aria-label="恢复与容灾">
      <RecoveryIntro
        overview={value}
        drills={drills.data ?? []}
        overviewState={overview.state}
        overviewReason={overview.reason}
        overviewEvidence={overview.evidence}
        onRefresh={reloadAll}
        onRequest={() => { setFlash(null); setRequestOpen(true); }}
      />

      {flash ? (
        <p className="recovery-flash" role="status">
          <CheckCircle2 size={14} aria-hidden="true" />{flash}
        </p>
      ) : null}

      {overviewCollected && value ? (
        <>
          <BackupPolicyPanel block={value.backup} />
          <ReplicationPanel block={value.replication} />
          <RecoveryObjectivesPanel block={value.objectives} />
          <ImmutabilityPanel block={value.immutability} />
          <FailoverPanel block={value.failover} />
          <RecoveryDrillsPanel
            items={drills.data ?? []}
            state={drills.state}
            reason={drills.reason}
            evidence={drills.evidence}
            onRequest={() => { setFlash(null); setRequestOpen(true); }}
          />
          <StorageResponsibilityPanel block={value.responsibility} />
        </>
      ) : (
        <>
          <section className="panel recovery-block" aria-label="恢复与容灾概览">
            <h2>恢复与容灾概览</h2>
            <DataStatePanel state={overview.state} reason={overview.reason} title="恢复与容灾概览" />
          </section>
          <RecoveryDrillsPanel
            items={drills.data ?? []}
            state={drills.state}
            reason={drills.reason}
            evidence={drills.evidence}
            onRequest={() => { setFlash(null); setRequestOpen(true); }}
          />
        </>
      )}

      <section className="recovery-disclosure" role="note" aria-label="恢复数据与执行边界">
        <AlertTriangle size={15} aria-hidden="true" />
        <div>
          <strong>演示数据与执行边界</strong>
          <p>
            备份、复制、RPO / RTO、不可变备份、Failover / Failback 与恢复演练全部来自内置恢复演示数据
            （origin=demo、observedAt 为空、isEstimate=true），没有连接真实备份或灾备系统。
          </p>
          <small>
            演练不等于真实恢复；未测量不显示为达标；责任未界定不默认归平台。
            唯一写操作是演练申请登记（X-LakeView-Execution: not-executed），申请不会执行恢复、Failover、Failback 或数据回滚。
          </small>
          <p className="recovery-inline-note">
            <ShieldCheck size={13} aria-hidden="true" />
            责任边界直接沿用步骤 12 的互操作责任矩阵，外部存储的备份责任保持「未界定」。
          </p>
        </div>
      </section>

      {requestOpen ? (
        <RecoveryDrillDialog onSubmit={submitRequest} onClose={() => setRequestOpen(false)} />
      ) : null}
    </div>
  );
}

export default RecoveryCenter;
