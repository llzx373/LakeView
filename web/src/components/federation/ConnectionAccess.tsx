import { useCallback } from 'react';
import { ShieldCheck } from 'lucide-react';
import type { ConnectionAccessSummary, DataState, EvidenceMeta, FederationConnection } from '../../types';
import { useResource } from '../../useResource';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  describeAccessIntent,
  describeConsistency,
  describeEffectiveAccessMode,
  summarizeConnectionAccess,
  summarizeGrantDecisions,
} from '../../accessControl';

/**
 * 连接检查器 · 实际有效权限（路线图 5.1.4、3.3）。
 * 数据来自独立 GET /api/v1/federation/connections/{id}/access，不进入 SSE 快照。
 * 只读意图与实际生效权限并排展示；无法验证时保持 unverified 并写明原因。
 */
export function ConnectionAccess({ connection }: { connection: FederationConnection }) {
  const access = useResource<ConnectionAccessSummary>(
    `/api/v1/federation/connections/${encodeURIComponent(connection.id)}/access`,
    { shape: 'record' },
  );
  const refresh = useCallback(() => {
    void access.reload();
  }, [access]);
  return (
    <ConnectionAccessView
      connection={connection}
      summary={access.record}
      state={access.state}
      reason={access.reason}
      evidence={access.evidence}
      onRefresh={refresh}
    />
  );
}

export interface ConnectionAccessViewProps {
  connection: FederationConnection;
  summary: ConnectionAccessSummary | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
  onRefresh: () => void;
}

/** 纯展示视图：不发起请求，便于 SSG / SSR 语义测试与复用。 */
export function ConnectionAccessView({ connection, summary, state, reason, evidence, onRefresh }: ConnectionAccessViewProps) {
  const intent = describeAccessIntent(summary?.intent ?? connection.access);
  const effective = describeEffectiveAccessMode(summary?.effective?.mode);
  const consistency = describeConsistency(summary?.consistency);
  const overview = summarizeConnectionAccess(summary);
  const grants = summarizeGrantDecisions(summary?.effective?.grantees);
  return (
    <section className="federation-access-block" aria-label={`${connection.name} 实际有效权限`}>
      <div className="federation-access-head">
        <div>
          <span>EFFECTIVE ACCESS</span>
          <h3><ShieldCheck size={14} aria-hidden="true" />实际有效权限</h3>
        </div>
        <div className="federation-access-evidence">
          {summary && <EvidenceBadge evidence={summary.evidence} />}
          {summary && <EvidenceDetail evidence={summary.evidence} summary="实际有效权限证据" />}
          <button type="button" className="federation-access-refresh" onClick={onRefresh} aria-label="刷新实际有效权限">刷新</button>
        </div>
      </div>
      {summary ? (
        <>
          <dl className="federation-access-compare">
            <div>
              <dt>访问意图</dt>
              <dd className={cx('federation-access-value', intent.tone)}>{intent.label}</dd>
              <small>{summary.intentNote?.trim() || intent.hint}</small>
            </div>
            <div>
              <dt>实际生效权限</dt>
              <dd className={cx('federation-access-value', effective.tone)}>{effective.label}</dd>
              <small>{summary.effective?.note?.trim() || effective.hint}</small>
            </div>
            <div>
              <dt>一致性</dt>
              <dd className={cx('federation-access-value', consistency.tone)}>{consistency.label}</dd>
              <small>{summary.consistencyReason?.trim() || consistency.hint}</small>
            </div>
          </dl>
          <p className={cx('federation-access-summary', overview.tone)}>{overview.text}</p>
          <p className="federation-access-grants">
            {grants.text}
            {summary.effective?.source?.trim() && <small> · 来源：{summary.effective.source}</small>}
            <small> · {summary.effective?.verified ? '已基于授权清单判定' : '未经远端验证'}</small>
          </p>
          {summary.effective?.note?.trim() && summary.effective.note !== summary.consistencyReason && (
            <p className="federation-access-note">{summary.effective.note}</p>
          )}
          {summary.note?.trim() && <p className="federation-access-note muted">{summary.note}</p>}
          <p className="federation-access-boundary" role="note">
            只读意图不等于远端已强制只读；实际权限来自远端授权清单，无法验证时保持「无法验证」。
          </p>
        </>
      ) : (
        <>
          {evidence && (
            <div className="federation-access-evidence">
              <EvidenceBadge evidence={evidence} />
              <EvidenceDetail evidence={evidence} summary="实际有效权限证据" />
            </div>
          )}
          <DataStatePanel state={state} reason={reason} title="实际有效权限" />
        </>
      )}
    </section>
  );
}

export default ConnectionAccess;
