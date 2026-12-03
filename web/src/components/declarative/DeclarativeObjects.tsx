import { useCallback, useMemo, useRef, useState } from 'react';
import { AlertTriangle, ArrowDownUp, Filter, RefreshCw, ShieldCheck, Snowflake } from 'lucide-react';
import type {
  DeclarativeDetail,
  DeclarativeObjectSummary,
  DeclarativeRequest,
  DeclarativeRequestAction,
  RefreshRun,
  RecordEnvelope,
} from '../../types';
import { useResource } from '../../useResource';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  declarativeStatusTone,
  declarativeTypeLabel,
  describeObjectFreshness,
  filterDeclarativeObjects,
  formatDeclarativeTimestamp,
  refreshModeLabel,
  refreshModeTone,
  resolveDeclarativeSelection,
} from '../../declarativeRefresh';
import {
  DeclarativeBackfillPanel,
  DeclarativeConsistencyPanel,
  DeclarativeCostPanel,
  DeclarativeDefinitionPanel,
  DeclarativeDependenciesPanel,
  DeclarativeHero,
  DeclarativeRefreshHistoryPanel,
  DeclarativeRefreshModePanel,
  DeclarativeSchedulePanel,
} from './DeclarativePanels';
import { DeclarativeRequestDialog } from './DeclarativeRequestDialog';

const TYPE_FILTERS = [
  { value: 'all', label: '全部类型' },
  { value: 'dynamic-table', label: '动态表' },
  { value: 'materialized-view', label: '物化视图' },
  { value: 'streaming-table', label: 'Streaming Table' },
] as const;

const STATUS_FILTERS = [
  { value: 'all', label: '全部状态' },
  { value: 'active', label: '运行中' },
  { value: 'paused', label: '已暂停' },
  { value: 'failed', label: '刷新失败' },
  { value: 'initializing', label: '初始化中' },
] as const;

interface DeclarativeRosterProps {
  items: DeclarativeObjectSummary[];
  activeId: string | null;
  onSelect: (id: string) => void;
}

function DeclarativeRoster({ items, activeId, onSelect }: DeclarativeRosterProps) {
  const buttons = useRef<Record<string, HTMLButtonElement | null>>({});
  const selectAt = useCallback((index: number) => {
    if (!items.length) return;
    const bounded = (index + items.length) % items.length;
    const next = items[bounded]?.id;
    if (!next) return;
    onSelect(next);
    buttons.current[next]?.focus();
  }, [items, onSelect]);
  const currentIndex = Math.max(0, items.findIndex((item) => item.id === activeId));
  return (
    <section className="panel declarative-roster" aria-label="声明式对象清单">
      <header className="declarative-roster-head">
        <div>
          <span>DECLARATIVE OBJECTS</span>
          <h2>动态表、物化视图与 Streaming Table</h2>
          <p>按类型与状态筛选；选中对象后查看定义、依赖、刷新历史、一致性快照、冻结回填与成本。</p>
        </div>
        <small>键盘：Tab 聚焦行内按钮，↑ / ↓ 切换对象，Home / End 跳到首尾。</small>
      </header>
      <div className="declarative-table-scroll">
        <table className="declarative-table declarative-roster-table" aria-label="声明式对象清单（类型、命名空间、Owner、状态、目标与实际新鲜度、违约标记）">
          <thead>
            <tr>
              <th scope="col">对象</th>
              <th scope="col">类型</th>
              <th scope="col">命名空间 / Owner</th>
              <th scope="col">状态</th>
              <th scope="col">目标 / 实际新鲜度</th>
              <th scope="col">刷新模式</th>
              <th scope="col">一致性</th>
              <th scope="col">上次刷新</th>
              <th scope="col">下次刷新</th>
            </tr>
          </thead>
          <tbody>
            {items.map((row) => {
              const active = row.id === activeId;
              const freshness = describeObjectFreshness(row);
              return (
                <tr key={row.id} className={cx(active && 'is-selected')} aria-current={active ? 'true' : undefined}>
                  <th scope="row">
                    <button
                      type="button"
                      ref={(element) => { buttons.current[row.id] = element; }}
                      className={cx('declarative-select', active && 'active')}
                      aria-pressed={active}
                      aria-label={`选择声明式对象 ${row.name}`}
                      onClick={() => onSelect(row.id)}
                      onKeyDown={(event) => {
                        if (event.key === 'ArrowDown' || event.key === 'ArrowRight') {
                          event.preventDefault();
                          selectAt(currentIndex + 1);
                        } else if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') {
                          event.preventDefault();
                          selectAt(currentIndex - 1);
                        } else if (event.key === 'Home') {
                          event.preventDefault();
                          selectAt(0);
                        } else if (event.key === 'End') {
                          event.preventDefault();
                          selectAt(items.length - 1);
                        }
                      }}
                    >
                      <strong>{row.name}</strong>
                      <small>{row.id} · {row.environment || '环境未采集'}</small>
                    </button>
                  </th>
                  <td>{row.typeLabel || declarativeTypeLabel(row.type)}</td>
                  <td>{row.namespace || '未采集'}<small>Owner {row.owner || '未采集'}</small></td>
                  <td><span className={cx('declarative-status-pill', declarativeStatusTone(row.status))}>{row.statusLabel}</span>{row.refreshInProgress && <small className="declarative-refreshing">刷新中</small>}</td>
                  <td>
                    <span className="declarative-freshness-cell">
                      <strong>{row.targetLagText || '目标未采集'}</strong>
                      <span className={cx('declarative-freshness-text', row.freshnessViolated ? 'danger' : row.freshnessState === 'collected' ? 'healthy' : 'neutral')}>{freshness}</span>
                    </span>
                    {row.freshnessViolated && <small className="declarative-violation">新鲜度违约 · {row.freshnessThresholdText || '阈值未声明'}</small>}
                  </td>
                  <td><span className={cx('declarative-mode-label', refreshModeTone(row.refreshMode))}>{refreshModeLabel(row.refreshMode)}</span></td>
                  <td>
                    {row.consistencyGroupName || '未加入一致性组'}
                    <small className={cx('declarative-consistency-text', row.consistencyStatus === 'partial' ? 'warning' : row.consistencyStatus === 'consistent' ? 'healthy' : 'neutral')}>
                      {row.consistencyStatus === 'consistent' ? '已达成' : row.consistencyStatus === 'partial' ? '部分落后' : '未采集'}
                    </small>
                  </td>
                  <td>{formatDeclarativeTimestamp(row.lastRefreshAt)}</td>
                  <td>{formatDeclarativeTimestamp(row.nextRefreshAt)}{!row.nextRefreshAt && row.status === 'paused' && <small>已暂停 · 未排定</small>}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function DeclarativeActionBar({ detail, onRequest }: { detail: DeclarativeDetail; onRequest: (action: DeclarativeRequestAction) => void }) {
  const paused = detail.object.status === 'paused';
  const busy = detail.schedule.refreshInProgress;
  const initializing = detail.object.status === 'initializing';
  const refreshDisabled = paused || busy || initializing;
  const pauseDisabled = paused || busy || initializing;
  const resumeDisabled = !paused;
  return (
    <section className="panel declarative-block declarative-actions-panel" aria-label="声明式刷新操作申请">
      <header className="declarative-block-head">
        <div>
          <span>OPERATION REQUESTS</span>
          <h2>操作申请</h2>
          <p>手动刷新、暂停与恢复只登记待审批申请：不会执行刷新、不会改变对象状态，也不会改变排程。</p>
        </div>
        <div className="declarative-block-meta">
          <EvidenceBadge evidence={detail.object.evidence} />
          <EvidenceDetail evidence={detail.object.evidence} summary="对象证据" />
        </div>
      </header>
      <div className="declarative-action-row" role="group" aria-label="操作申请入口">
        <button type="button" className="secondary-action" disabled={refreshDisabled} onClick={() => onRequest('refresh')} aria-describedby="declarative-action-boundary">
          <RefreshCw size={14} aria-hidden="true" />手动刷新
        </button>
        <button type="button" className="secondary-action" disabled={pauseDisabled} onClick={() => onRequest('pause')} aria-describedby="declarative-action-boundary">
          <ArrowDownUp size={14} aria-hidden="true" />暂停刷新
        </button>
        <button type="button" className="secondary-action" disabled={resumeDisabled} onClick={() => onRequest('resume')} aria-describedby="declarative-action-boundary">
          <ShieldCheck size={14} aria-hidden="true" />恢复刷新
        </button>
      </div>
      <p id="declarative-action-boundary" className="declarative-declaration" role="note">
        <ShieldCheck size={14} aria-hidden="true" />
        仅登记申请：提交后固定 requiresApproval=true、executed=false、state=pending，响应头 X-LakeView-Execution: not-executed。
      </p>
      {paused && <p className="declarative-paused-note" role="note"><Snowflake size={13} aria-hidden="true" />对象已暂停：手动刷新不可用，必须先提交恢复申请并通过审批。</p>}
      {busy && <p className="declarative-note" role="note"><AlertTriangle size={13} aria-hidden="true" />对象正在刷新中：刷新与暂停申请暂不受理。</p>}
    </section>
  );
}

/**
 * 数据链路 · 声明式刷新页签（步骤 16 / 路线图 5.2.5）。
 *
 * 数据全部来自独立按需 GET（/declarative、/declarative/{id}、/declarative/{id}/refreshes），
 * 不读取 SSE 快照；操作入口只 POST 待审批申请，绝不执行刷新、暂停或恢复。
 * 定义、依赖、刷新模式、调度、失败、一致性、冻结回填与成本均按区块展示证据；
 * paused 对象的运行区块统一显示 DataStatePanel 与原因。
 */
export function DeclarativeObjects() {
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [typeFilter, setTypeFilter] = useState<(typeof TYPE_FILTERS)[number]['value']>('all');
  const [statusFilter, setStatusFilter] = useState<(typeof STATUS_FILTERS)[number]['value']>('all');
  const [requestAction, setRequestAction] = useState<DeclarativeRequestAction | null>(null);
  const list = useResource<DeclarativeObjectSummary>('/api/v1/declarative');
  const summaries = useMemo(() => list.data ?? [], [list.data]);
  const filtered = useMemo(
    () => filterDeclarativeObjects(summaries, { type: typeFilter, status: statusFilter }),
    [summaries, statusFilter, typeFilter],
  );
  const activeId = useMemo(() => resolveDeclarativeSelection(filtered, selectedId), [filtered, selectedId]);
  const detail = useResource<DeclarativeDetail>(activeId ? `/api/v1/declarative/${encodeURIComponent(activeId)}` : null, { shape: 'record' });
  const refreshes = useResource<RefreshRun>(activeId ? `/api/v1/declarative/${encodeURIComponent(activeId)}/refreshes?limit=50` : null, { shape: 'collection' });
  const runs = useMemo(() => refreshes.data ?? [], [refreshes.data]);

  const refreshAll = useCallback(() => {
    void list.reload();
    void detail.reload();
    void refreshes.reload();
  }, [list.reload, detail.reload, refreshes.reload]);

  const submitRequest = useCallback(async (action: DeclarativeRequestAction, reason: string): Promise<DeclarativeRequest> => {
    if (!activeId) throw new Error('尚未选择声明式对象');
    const response = await fetch(`/api/v1/declarative/${encodeURIComponent(activeId)}/requests`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ action, ...(reason.trim() ? { reason: reason.trim() } : {}) }),
      signal: AbortSignal.timeout(8000),
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const record = payload as RecordEnvelope<DeclarativeRequest> | null;
      const declaredReason = record && typeof record.reason === 'string' ? record.reason.trim() : '';
      const declaredError = payload && typeof payload === 'object' && typeof (payload as { error?: unknown }).error === 'string'
        ? (payload as { error: string }).error
        : '';
      throw new Error(declaredReason || declaredError || `申请提交失败（HTTP ${response.status}）`);
    }
    const record = payload as RecordEnvelope<DeclarativeRequest> | null;
    if (!record || record.value === null || record.value === undefined) {
      throw new Error('控制面返回了空的声明式刷新申请，未登记任何动作');
    }
    return record.value;
  }, [activeId]);

  const activeSummary = summaries.find((item) => item.id === activeId) ?? null;
  const selectedDetail = detail.record;
  const hasFilter = typeFilter !== 'all' || statusFilter !== 'all';
  const filterEmpty = list.state === 'collected' && filtered.length === 0 && summaries.length > 0;

  return (
    <div className="declarative-refresh" aria-label="声明式刷新">
      <section className="panel declarative-intro" aria-label="声明式刷新概览">
        <div className="declarative-intro-copy">
          <span>DECLARATIVE REFRESH</span>
          <h2>动态表、物化视图与声明式刷新</h2>
          <p>声明目标结果与目标新鲜度，由系统维护依赖顺序与一致性；定义、执行与验证分开呈现。</p>
          <p className="declarative-note">
            <ShieldCheck size={13} aria-hidden="true" />
            全部为内置演示数据：定义 SQL 不是远端已创建事实，刷新历史不是真实执行；手动刷新、暂停、恢复只登记待审批申请。
          </p>
        </div>
        <div className="declarative-intro-meta">
          <span className="declarative-demo-chip"><Filter size={13} aria-hidden="true" />演示数据 · 非实时</span>
          <EvidenceBadge evidence={list.evidence} compact={false} />
          <EvidenceDetail evidence={list.evidence} summary="声明式对象证据" />
          <button type="button" className="secondary-action" onClick={refreshAll}>
            <RefreshCw size={14} aria-hidden="true" />刷新声明式数据
          </button>
        </div>
      </section>

      <section className="panel declarative-filters" aria-label="声明式对象筛选">
        <label>
          <span>对象类型</span>
          <select value={typeFilter} onChange={(event) => setTypeFilter(event.target.value as (typeof TYPE_FILTERS)[number]['value'])} aria-label="按对象类型筛选声明式对象">
            {TYPE_FILTERS.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
          </select>
        </label>
        <label>
          <span>对象状态</span>
          <select value={statusFilter} onChange={(event) => setStatusFilter(event.target.value as (typeof STATUS_FILTERS)[number]['value'])} aria-label="按对象状态筛选声明式对象">
            {STATUS_FILTERS.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
          </select>
        </label>
        <span className="declarative-filter-count" role="status">
          显示 {filtered.length} / {summaries.length} 个对象
          {hasFilter && <button type="button" className="declarative-link-button" onClick={() => { setTypeFilter('all'); setStatusFilter('all'); }}>清除筛选</button>}
        </span>
      </section>

      {list.state !== 'collected' ? (
        <section className="panel declarative-block">
          <h2>声明式对象清单</h2>
          <DataStatePanel state={list.state} reason={list.reason} title="声明式对象清单" />
        </section>
      ) : summaries.length === 0 ? (
        <section className="panel declarative-block">
          <h2>声明式对象清单</h2>
          <DataStatePanel state="empty" reason="已采集声明式接口，但当前演示域没有对象。" title="声明式对象清单" />
        </section>
      ) : filterEmpty ? (
        <section className="panel declarative-block">
          <h2>声明式对象清单</h2>
          <DataStatePanel state="empty" reason="当前筛选条件下没有匹配的声明式对象；清除筛选后可以查看全部对象。" title="筛选结果" />
          <button type="button" className="secondary-action" onClick={() => { setTypeFilter('all'); setStatusFilter('all'); }}>清除筛选</button>
        </section>
      ) : (
        <>
          <DeclarativeRoster items={filtered} activeId={activeId} onSelect={setSelectedId} />
          {detail.state !== 'collected' || !selectedDetail ? (
            <section className="panel declarative-block">
              <h2>声明式对象详情</h2>
              <DataStatePanel state={detail.state} reason={detail.reason} title="声明式对象详情" />
            </section>
          ) : (
            <>
              <DeclarativeHero detail={selectedDetail} />
              <DeclarativeActionBar detail={selectedDetail} onRequest={setRequestAction} />
              <DeclarativeDefinitionPanel detail={selectedDetail} />
              <DeclarativeDependenciesPanel detail={selectedDetail} />
              <DeclarativeRefreshModePanel detail={selectedDetail} />
              <DeclarativeSchedulePanel detail={selectedDetail} />
              <DeclarativeRefreshHistoryPanel
                detail={selectedDetail}
                runs={runs}
                state={refreshes.state}
                reason={refreshes.reason}
                evidence={refreshes.evidence}
              />
              <DeclarativeConsistencyPanel detail={selectedDetail} />
              <DeclarativeBackfillPanel detail={selectedDetail} />
              <DeclarativeCostPanel detail={selectedDetail} />
            </>
          )}
        </>
      )}

      {activeSummary && activeSummary.refreshInProgress && (
        <p className="declarative-note" role="note">当前对象正在刷新：刷新中的执行尚未结束，因此不进入刷新历史结果。</p>
      )}

      <section className="declarative-disclosure" role="note" aria-label="声明式刷新数据边界">
        <AlertTriangle size={15} aria-hidden="true" />
        <div>
          <strong>演示数据与执行边界</strong>
          <p>实际新鲜度由最近一次成功刷新结束时间推导；没有刷新证据时显示未采集。刷新成本一律为估算口径，不是账单。</p>
          <small>来源：内置声明式刷新演示数据（origin=demo，observedAt 为空，isEstimate=true）。定义、执行与验证不互相冒充。</small>
        </div>
      </section>

      {requestAction && selectedDetail && (
        <DeclarativeRequestDialog
          detail={selectedDetail}
          action={requestAction}
          onSubmit={submitRequest}
          onClose={() => setRequestAction(null)}
        />
      )}
    </div>
  );
}

export default DeclarativeObjects;
