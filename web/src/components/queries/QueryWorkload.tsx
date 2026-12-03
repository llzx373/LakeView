import { useCallback, useEffect, useMemo, useState } from 'react';
import { RefreshCw, ScanSearch } from 'lucide-react';
import type { DataState, EvidenceMeta, QueryFilterOptions, QueryLeaderboard, QueryRunDetail, QueryRunSummary } from '../../types';
import { useResource } from '../../useResource';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { QueryFilters } from './QueryFilters';
import { QueryLeaderboardCards } from './QueryLeaderboardCards';
import { QueryListTable } from './QueryListTable';
import { QueryDetail } from './QueryDetail';
import { describeQueriesTabHint } from '../../observabilityTabs';
import {
  QUERY_FILTERS_API_URL,
  buildQueriesApiUrl,
  buildQueryDetailApiUrl,
  buildQueryLeaderboardApiUrl,
  defaultQueryWorkloadFilters,
  defaultQuerySortDirection,
  describeQueryWorkloadFilters,
  getQueryWorkloadFromSearch,
  getSelectedQueryFromSearch,
  resolveQuerySelection,
  sortQueryRows,
  withQueryWorkloadInUrl,
  type QuerySortColumn,
  type QuerySortDirection,
  type QueryWorkloadFilters,
} from '../../queryWorkload';

export interface QueryWorkloadProps {
  /** 把「共 N 条查询」之类的页签提示回传给运维观测页面。 */
  onHint?: (hint?: string) => void;
}

interface QueryWorkloadState {
  filters: QueryWorkloadFilters;
  issues: string[];
  selectedQueryId?: string;
}

function initialState(): QueryWorkloadState {
  const search = typeof window === 'undefined' ? '' : window.location.search;
  const decoded = getQueryWorkloadFromSearch(search);
  return {
    filters: decoded.filters,
    issues: decoded.issues,
    selectedQueryId: getSelectedQueryFromSearch(search),
  };
}

/**
 * 运维观测 · 查询工作负载页签（路线图 5.2.2）。
 * 数据全部来自独立 GET（/api/v1/queries、/{id}、/leaderboard、/filters），
 * 不进入 2 秒 SSE 快照。筛选条件与选中查询写入 URL，刷新或分享后可以恢复；
 * 非法 URL 参数会回退默认值并给出可读原因，不会让页面崩溃。
 */
export function QueryWorkload({ onHint }: QueryWorkloadProps) {
  const [state, setState] = useState<QueryWorkloadState>(initialState);
  const [sortColumn, setSortColumn] = useState<QuerySortColumn>('startedAt');
  const [sortDirection, setSortDirection] = useState<QuerySortDirection>('desc');

  const options = useResource<QueryFilterOptions>(QUERY_FILTERS_API_URL, { shape: 'record' });
  const list = useResource<QueryRunSummary>(buildQueriesApiUrl(state.filters));
  const leaderboard = useResource<QueryLeaderboard>(buildQueryLeaderboardApiUrl(state.filters.window), { shape: 'record' });

  const rows = useMemo(() => sortQueryRows(list.data ?? [], sortColumn, sortDirection), [list.data, sortColumn, sortDirection]);
  const effectiveSelectedId = useMemo(
    () => resolveQuerySelection(rows, state.selectedQueryId),
    [rows, state.selectedQueryId],
  );
  const detail = useResource<QueryRunDetail>(
    effectiveSelectedId ? buildQueryDetailApiUrl(effectiveSelectedId) : null,
    { shape: 'record', enabled: Boolean(effectiveSelectedId) },
  );
  const totalQueries = options.record?.totalQueries ?? null;

  useEffect(() => {
    onHint?.(describeQueriesTabHint({
      total: totalQueries,
      available: options.state === 'collected' && Boolean(options.record),
    }));
  }, [onHint, options.state, options.record, totalQueries]);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const handler = () => {
      const search = window.location.search;
      const decoded = getQueryWorkloadFromSearch(search);
      setState({ filters: decoded.filters, issues: decoded.issues, selectedQueryId: getSelectedQueryFromSearch(search) });
    };
    window.addEventListener('popstate', handler);
    return () => window.removeEventListener('popstate', handler);
  }, []);

  const writeUrl = useCallback((filters: QueryWorkloadFilters, selectedQueryId?: string) => {
    if (typeof window === 'undefined') return;
    const next = withQueryWorkloadInUrl(window.location.href, filters, selectedQueryId);
    window.history.replaceState({ ...window.history.state, queries: filters, query: selectedQueryId }, '', next);
  }, []);

  // 筛选变化后，如果原先选中的查询已经不在结果里，就清掉选中项与 URL 里的 query 参数，
  // 避免页面显示第一行详情、URL 却仍指向另一条查询。
  useEffect(() => {
    const selected = state.selectedQueryId;
    if (!selected || list.state !== 'collected') return;
    if (rows.some((row) => row.queryId === selected)) return;
    setState((current) => ({ ...current, selectedQueryId: undefined }));
    writeUrl(state.filters, undefined);
  }, [list.state, rows, state.filters, state.selectedQueryId, writeUrl]);

  const changeFilters = useCallback((patch: Partial<QueryWorkloadFilters>) => {
    const next: QueryWorkloadFilters = { ...state.filters, ...patch };
    if (patch.statuses) next.statuses = [...patch.statuses];
    if (next.from && next.to && Date.parse(next.to) <= Date.parse(next.from)) {
      setState((current) => ({ ...current, issues: ['结束时间必须晚于开始时间：本次修改未应用'] }));
      return;
    }
    if (!Number.isInteger(next.limit) || next.limit < 1 || next.limit > 100) {
      setState((current) => ({ ...current, issues: ['返回条数必须在 1 到 100 之间：本次修改未应用'] }));
      return;
    }
    setState({ filters: next, issues: [], selectedQueryId: state.selectedQueryId });
    writeUrl(next, state.selectedQueryId);
  }, [state.filters, state.selectedQueryId, writeUrl]);

  const resetFilters = useCallback(() => {
    const next = defaultQueryWorkloadFilters();
    setState({ filters: next, issues: [], selectedQueryId: undefined });
    writeUrl(next, undefined);
  }, [writeUrl]);

  const selectQuery = useCallback((queryId: string) => {
    setState((current) => ({ ...current, selectedQueryId: queryId, issues: [] }));
    writeUrl(state.filters, queryId);
  }, [state.filters, writeUrl]);

  const changeSort = (column: QuerySortColumn) => {
    if (column === sortColumn) {
      setSortDirection((current) => (current === 'asc' ? 'desc' : 'asc'));
      return;
    }
    setSortColumn(column);
    setSortDirection(defaultQuerySortDirection(column));
  };

  const refresh = useCallback(() => {
    void options.reload();
    void list.reload();
    void leaderboard.reload();
    void detail.reload();
  }, [detail, leaderboard, list, options]);

  const detailState: DataState = effectiveSelectedId
    ? detail.state
    : list.state === 'collected' && rows.length === 0
      ? 'empty'
      : 'not-collected';
  const detailReason = effectiveSelectedId
    ? detail.reason
    : '当前筛选范围内没有查询：请调整筛选条件或重置筛选后再查看详情。';

  return (
    <QueryWorkloadView
      filters={state.filters}
      issues={state.issues}
      rows={rows}
      listState={list.state}
      listReason={list.reason}
      listEvidence={list.evidence}
      filterOptions={options.record}
      filterOptionsState={options.state}
      filterOptionsReason={options.reason}
      filterOptionsEvidence={options.evidence}
      leaderboard={leaderboard.record}
      leaderboardState={leaderboard.state}
      leaderboardReason={leaderboard.reason}
      detail={detail.record}
      detailState={detailState}
      detailReason={detailReason}
      selectedQueryId={effectiveSelectedId}
      sortColumn={sortColumn}
      sortDirection={sortDirection}
      totalQueries={totalQueries}
      onChangeFilters={changeFilters}
      onResetFilters={resetFilters}
      onSort={changeSort}
      onSelectQuery={selectQuery}
      onRefresh={refresh}
    />
  );
}

export interface QueryWorkloadViewProps {
  filters: QueryWorkloadFilters;
  issues: string[];
  rows: QueryRunSummary[];
  listState: DataState;
  listReason: string;
  listEvidence?: EvidenceMeta;
  filterOptions: QueryFilterOptions | null;
  filterOptionsState: DataState;
  filterOptionsReason: string;
  filterOptionsEvidence?: EvidenceMeta;
  leaderboard: QueryLeaderboard | null;
  leaderboardState: DataState;
  leaderboardReason: string;
  detail: QueryRunDetail | null;
  detailState: DataState;
  detailReason: string;
  selectedQueryId?: string;
  sortColumn: QuerySortColumn;
  sortDirection: QuerySortDirection;
  totalQueries: number | null;
  onChangeFilters: (patch: Partial<QueryWorkloadFilters>) => void;
  onResetFilters: () => void;
  onSort: (column: QuerySortColumn) => void;
  onSelectQuery: (queryId: string) => void;
  onRefresh: () => void;
}

/** 纯展示视图：不发起请求，便于 SSR 语义测试与复用。 */
export function QueryWorkloadView({
  filters,
  issues,
  rows,
  listState,
  listReason,
  listEvidence,
  filterOptions,
  filterOptionsState,
  filterOptionsReason,
  filterOptionsEvidence,
  leaderboard,
  leaderboardState,
  leaderboardReason,
  detail,
  detailState,
  detailReason,
  selectedQueryId,
  sortColumn,
  sortDirection,
  totalQueries,
  onChangeFilters,
  onResetFilters,
  onSort,
  onSelectQuery,
  onRefresh,
}: QueryWorkloadViewProps) {
  const leaderboardWindow = leaderboard?.windowLabel || (filters.window === '1h' ? '最近 1 小时' : filters.window === '7d' ? '最近 7 天' : '最近 24 小时');
  return (
    <div className="query-workload">
      <section className="panel query-workload-summary" aria-label="查询工作负载摘要">
        <header className="query-block-head">
          <div>
            <span>QUERY WORKLOAD</span>
            <h2>查询工作负载</h2>
            <p>
              {totalQueries === null ? '查询总数未采集' : `共 ${totalQueries} 条查询`} · 当前筛选 {rows.length} 条 · {describeQueryWorkloadFilters(filters)} · 排行榜窗口 {leaderboardWindow}
            </p>
          </div>
          <div className="query-block-actions">
            {listEvidence && <EvidenceBadge evidence={listEvidence} />}
            {listEvidence && <EvidenceDetail evidence={listEvidence} summary="查询工作负载证据" />}
            <button type="button" className="secondary-action" onClick={onRefresh}>
              <RefreshCw size={14} aria-hidden="true" />刷新
            </button>
          </div>
        </header>
        <p className="query-workload-note" role="note">
          <ScanSearch size={15} aria-hidden="true" />
          <span>
            通用 SQL 查询历史来自查询域的证据（Query ID、SQL、指纹、扫描、Profile、成本估算），
            不是联邦 X-Ray：联邦查询在这里只作为一种来源应用参与工作负载统计，
            单次 FDW 查询的阶段透视仍在「连接与联邦」页查看。全部数据为演示数据，成本为估算且可能有延迟，不是账单。
          </span>
        </p>
        {listState === 'collection-failed' && <DataStatePanel state={listState} reason={listReason} title="查询列表" />}
      </section>

      <QueryFilters
        filters={filters}
        options={filterOptions}
        optionsState={filterOptionsState}
        optionsReason={filterOptionsReason}
        optionsEvidence={filterOptionsEvidence}
        issues={issues}
        onChange={onChangeFilters}
        onReset={onResetFilters}
      />

      <QueryLeaderboardCards
        leaderboard={leaderboard}
        state={leaderboardState}
        reason={leaderboardReason}
        onSelectQuery={onSelectQuery}
      />

      <QueryListTable
        rows={rows}
        state={listState}
        reason={listReason}
        evidence={listEvidence}
        sortColumn={sortColumn}
        sortDirection={sortDirection}
        selectedQueryId={selectedQueryId}
        onSort={onSort}
        onSelectQuery={onSelectQuery}
      />

      <QueryDetail
        detail={detail}
        state={detailState}
        reason={detailReason}
        evidence={listEvidence}
      />
    </div>
  );
}

export default QueryWorkload;
