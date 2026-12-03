import { useCallback, useEffect, useMemo, useState } from 'react';
import { AlertTriangle, Bell, Gauge, RefreshCw, ShieldCheck, Siren } from 'lucide-react';
import type { AlertRule, IncidentDetail, IncidentSummary, RecordEnvelope, SLI } from '../../types';
import { useResource } from '../../useResource';
import {
  buildIncidentFilterParams,
  describeIncidentsTabHint,
  filterIncidents,
  parseIncidentFilters,
  summarizeIncidentBoard,
  type IncidentFilters,
} from '../../incidentCenter';
import { SloPanel } from './SloPanel';
import { AlertRuleTable } from './AlertRuleTable';
import { IncidentList } from './IncidentList';
import { IncidentDetailPanel } from './IncidentDetailPanel';
import { AckDialog } from './AckDialog';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

function incidentsUrl(): string {
  return '/api/v1/incidents?limit=50';
}

/**
 * 运维观测 · 事故与 SLO 页签（步骤 18 / 路线图 5.3.5）。
 *
 * 数据全部来自独立按需 GET（/slos、/alerts、/incidents、/incidents/{id}），
 * 不读取 SSE 快照；页面的唯一写操作是本地 Ack 登记（POST /incidents/{id}/ack），
 * 且响应必须带 localOnly=true 与「未同步外部告警系统」。
 *
 * 既有的「实时观测」页签（含 SLO GUARDIAN 面板）不受影响：这里是新增页签，
 * 不改动实时观测里的任何卡片。
 */
export function IncidentCenter({ onHint }: { onHint?: (hint?: string) => void }) {
  const [filters, setFilters] = useState<IncidentFilters>(() => (typeof window === 'undefined' ? {} : parseIncidentFilters(window.location.search)));
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [ackOpen, setAckOpen] = useState(false);
  const [ackMessage, setAckMessage] = useState<string | null>(null);

  const slos = useResource<SLI>('/api/v1/slos');
  const alerts = useResource<AlertRule>('/api/v1/alerts');
  // 事故列表只取一次（不分服务端过滤）：看板统计与页签提示需要全量，
  // 列表本身用 filterIncidents 在本地过滤，避免「筛掉未解决事故后提示变成 0」这种误导。
  const incidents = useResource<IncidentSummary>(incidentsUrl());
  const rows = useMemo(() => incidents.data ?? [], [incidents.data]);
  const visible = useMemo(() => filterIncidents(rows, filters), [rows, filters]);
  const board = useMemo(() => summarizeIncidentBoard(rows), [rows]);

  // 选中项：默认第一起事故；筛选后如果当前选中项不在结果里，回落到首条。
  const activeId = useMemo(() => {
    if (selectedId && visible.some((item) => item.id === selectedId)) return selectedId;
    return visible[0]?.id ?? null;
  }, [selectedId, visible]);

  const detail = useResource<IncidentDetail>(activeId ? `/api/v1/incidents/${encodeURIComponent(activeId)}` : null, { shape: 'record' });

  useEffect(() => {
    onHint?.(describeIncidentsTabHint({ unresolved: board.unresolved }));
  }, [board.unresolved, onHint]);

  // 筛选条件写回 URL，刷新或分享后可以恢复（istatus / iseverity）。
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const url = new URL(window.location.href);
    url.searchParams.delete('istatus');
    url.searchParams.delete('iseverity');
    const params = buildIncidentFilterParams(filters);
    params.forEach((value, key) => url.searchParams.set(key, value));
    window.history.replaceState({ ...window.history.state }, '', url.toString());
  }, [filters]);

  const reloadAll = useCallback(() => {
    setAckMessage(null);
    void slos.reload();
    void alerts.reload();
    void incidents.reload();
    void detail.reload();
  }, [slos.reload, alerts.reload, incidents.reload, detail.reload]);

  const submitAck = useCallback(async (by: string, note: string): Promise<IncidentSummary> => {
    if (!activeId) throw new Error('尚未选择事故，无法登记 Ack');
    const response = await fetch(`/api/v1/incidents/${encodeURIComponent(activeId)}/ack`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ by, ...(note.trim() ? { note: note.trim() } : {}) }),
      signal: AbortSignal.timeout(8000),
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const record = payload as RecordEnvelope<IncidentSummary> | null;
      const declaredReason = record && typeof record.reason === 'string' ? record.reason.trim() : '';
      const declaredError = payload && typeof payload === 'object' && typeof (payload as { error?: unknown }).error === 'string'
        ? (payload as { error: string }).error
        : '';
      throw new Error(declaredReason || declaredError || `Ack 登记失败（HTTP ${response.status}）`);
    }
    const record = payload as RecordEnvelope<IncidentSummary> | null;
    if (!record || record.value === null || record.value === undefined) {
      throw new Error('控制面返回了空的 Ack 结果，未登记任何确认信息');
    }
    if (typeof window !== 'undefined' && window.history?.replaceState) {
      const url = new URL(window.location.href);
      url.searchParams.set('incident', record.value.id);
      window.history.replaceState({ ...window.history.state }, '', url.toString());
    }
    setAckMessage(`${record.value.ack.by || by} 已在本控制面登记 Ack；未同步外部告警系统。`);
    void incidents.reload();
    void detail.reload();
    return record.value;
  }, [activeId, incidents.reload, detail.reload]);

  const alertCount = alerts.data?.length ?? 0;
  const sloCount = slos.data?.length ?? 0;

  return (
    <div className="incidents" aria-label="事故与 SLO">
      <section className="panel incidents-intro" aria-label="事故与 SLO 概览">
        <div className="incidents-intro-copy">
          <span>INCIDENT &amp; SLO OPERATIONS</span>
          <h2>告警、事故与 SLO 的运营闭环</h2>
          <p>
            SLI 公式 / 来源 / 窗口 / 排除条件、错误预算 burn rate 与预计耗尽时间、告警规则与抑制、
            事故时间线、影响面、关联证据、Runbook、根因、行动项、复发与 MTTR。
          </p>
          <p className="incidents-note">
            <ShieldCheck size={13} aria-hidden="true" />
            全部为内置演示数据（origin=demo、observedAt 为空、isEstimate=true）：未连接真实告警系统、On-call 或事故平台；
            Ack 只在本地控制面登记，未同步到外部告警系统；不提供修复 / 回滚 / 重放入口。
          </p>
        </div>
        <div className="incidents-intro-meta">
          <span className="incidents-demo-chip"><AlertTriangle size={13} aria-hidden="true" />演示数据 · 非实时</span>
          <span className="incidents-intro-stat"><Siren size={14} aria-hidden="true" />未解决 {board.unresolved} · 待 Ack {board.unacknowledged}</span>
          <span className="incidents-intro-stat"><Bell size={14} aria-hidden="true" />告警规则 {alerts.state === 'collected' ? alertCount : '未采集'}</span>
          <span className="incidents-intro-stat"><Gauge size={14} aria-hidden="true" />SLI {slos.state === 'collected' ? sloCount : '未采集'}</span>
          <EvidenceBadge evidence={incidents.evidence ?? slos.evidence} compact={false} />
          <EvidenceDetail evidence={incidents.evidence ?? slos.evidence} summary="事故与 SLO 证据" />
          <button type="button" className="secondary-action" onClick={reloadAll}>
            <RefreshCw size={14} aria-hidden="true" />刷新事故数据
          </button>
        </div>
      </section>

      {ackMessage ? (
        <p className="incidents-ack-flash" role="status">
          <ShieldCheck size={14} aria-hidden="true" />{ackMessage}
        </p>
      ) : null}

      <SloPanel items={slos.data ?? []} state={slos.state} reason={slos.reason} evidence={slos.evidence} />
      <AlertRuleTable items={alerts.data ?? []} state={alerts.state} reason={alerts.reason} evidence={alerts.evidence} />

      <IncidentList
        items={visible}
        total={rows.length}
        filters={filters}
        onFiltersChange={setFilters}
        selectedId={activeId}
        onSelect={(id) => { setSelectedId(id); setAckMessage(null); }}
        state={incidents.state}
        reason={incidents.reason}
        evidence={incidents.evidence}
      />

      {incidents.state === 'collected' && rows.length > 0 ? (
        <IncidentDetailPanel
          detail={detail.record}
          state={detail.state}
          reason={detail.reason}
          onRequestAck={() => { setAckOpen(true); setAckMessage(null); }}
        />
      ) : (
        <section className="panel incidents-block" aria-label="事故详情">
          <h2>事故详情</h2>
          <DataStatePanel
            state={incidents.state === 'collected' ? 'empty' : incidents.state}
            title="事故详情"
            reason={incidents.reason || '当前筛选条件下没有可查看的事故'}
          />
        </section>
      )}

      <section className="incidents-disclosure" role="note" aria-label="事故数据边界">
        <AlertTriangle size={15} aria-hidden="true" />
        <div>
          <strong>证据与执行边界</strong>
          <p>SLI 四要素缺一即未采集；未配置渠道不会显示成已送达；性能与事故关联区分「已关联证据」与「仅同时段、未证实因果」。</p>
          <small>唯一允许的写操作是本地 Ack 登记（X-LakeView-Execution: local-registration），且响应声明 localOnly=true、未同步外部告警系统。</small>
        </div>
      </section>

      {ackOpen && detail.record ? (
        <AckDialog detail={detail.record} onSubmit={submitAck} onClose={() => setAckOpen(false)} />
      ) : null}
    </div>
  );
}

export default IncidentCenter;
