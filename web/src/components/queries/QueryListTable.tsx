import { ArrowDown, ArrowUp, ListTree } from 'lucide-react';
import type { DataState, EvidenceMeta, QueryRunSummary } from '../../types';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  describeQueryRow,
  type QuerySortColumn,
  type QuerySortDirection,
} from '../../queryWorkload';

export interface QueryListTableProps {
  rows: QueryRunSummary[];
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
  sortColumn: QuerySortColumn;
  sortDirection: QuerySortDirection;
  selectedQueryId?: string;
  onSort: (column: QuerySortColumn) => void;
  onSelectQuery: (queryId: string) => void;
}

const COLUMNS: ReadonlyArray<{ key: QuerySortColumn; label: string }> = [
  { key: 'queryId', label: 'Query ID' },
  { key: 'status', label: '状态' },
  { key: 'submittedBy', label: '提交人 / 角色' },
  { key: 'sourceApp', label: '来源应用' },
  { key: 'warehouse', label: 'Warehouse' },
  { key: 'startedAt', label: '开始时间' },
  { key: 'durationMs', label: '总耗时' },
  { key: 'scannedBytes', label: '扫描字节' },
  { key: 'returnedRows', label: '返回行数' },
];

function SortHeader({ column, label, sortColumn, sortDirection, onSort }: {
  column: QuerySortColumn;
  label: string;
  sortColumn: QuerySortColumn;
  sortDirection: QuerySortDirection;
  onSort: (column: QuerySortColumn) => void;
}) {
  const active = sortColumn === column;
  const ariaSort = active ? (sortDirection === 'asc' ? 'ascending' : 'descending') : 'none';
  return (
    <th scope="col" aria-sort={ariaSort}>
      <button
        type="button"
        className={cx('query-sort-button', active && 'active')}
        onClick={() => onSort(column)}
        aria-label={`按${label}${active && sortDirection === 'asc' ? '降序' : '升序'}排序`}
      >
        {label}
        {active ? (sortDirection === 'asc' ? <ArrowUp size={12} aria-hidden="true" /> : <ArrowDown size={12} aria-hidden="true" />) : null}
      </button>
    </th>
  );
}

/**
 * 查询列表（路线图 5.2.2）。
 * 列排序作用于当前返回的这一页查询；服务端排序依据在筛选栏选择。
 * 表格带 caption、scope 与 aria-sort；紧凑屏通过横向滚动保留全部列。
 */
export function QueryListTable({
  rows,
  state,
  reason,
  evidence,
  sortColumn,
  sortDirection,
  selectedQueryId,
  onSort,
  onSelectQuery,
}: QueryListTableProps) {
  const showTable = state === 'collected' && rows.length > 0;
  return (
    <section className="panel query-list" aria-label="查询列表">
      <header className="query-block-head">
        <div>
          <span>QUERY HISTORY</span>
          <h3>查询列表</h3>
          <p>通用 SQL 查询历史 · 当前 {showTable ? rows.length : 0} 条 · 列排序作用于当前返回的这一页，服务端排序依据请使用筛选栏的「列表排序」</p>
        </div>
        <div className="query-block-actions">
          {evidence && <EvidenceBadge evidence={evidence} />}
          {evidence && <EvidenceDetail evidence={evidence} summary="查询列表证据" />}
        </div>
      </header>
      {!showTable ? (
        <DataStatePanel state={state} reason={reason} title="查询列表" />
      ) : (
        <div className="query-table-scroll">
          <table className="query-table">
            <caption>查询列表：Query ID、状态、提交人 / 角色、来源应用、Warehouse、开始时间、总耗时、扫描字节与返回行数</caption>
            <thead>
              <tr>
                {COLUMNS.map((column) => (
                  <SortHeader
                    key={column.key}
                    column={column.key}
                    label={column.label}
                    sortColumn={sortColumn}
                    sortDirection={sortDirection}
                    onSort={onSort}
                  />
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const described = describeQueryRow(row);
                const selected = row.queryId === selectedQueryId;
                return (
                  <tr key={row.queryId} className={cx('query-row', selected && 'selected')}>
                    <th scope="row">
                      <button type="button" className="query-id-link" onClick={() => onSelectQuery(row.queryId)} aria-current={selected ? 'true' : undefined}>
                        {row.queryId}
                      </button>
                      <small className="query-fingerprint">{row.fingerprint}</small>
                    </th>
                    <td><span className={cx('query-pill', described.status.tone)}>{described.status.label}</span></td>
                    <td><span>{row.submittedBy}</span><small>{row.role}</small></td>
                    <td><span>{described.sourceApp.label}</span><small>{row.sourceAppName || '来源应用未记录'}</small></td>
                    <td><code>{row.warehouse || '未记录'}</code></td>
                    <td>{described.startedAt}</td>
                    <td>{described.duration}</td>
                    <td>{described.scannedBytes}</td>
                    <td>{described.rows}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {showTable && (
        <p className="query-block-note">
          <ListTree size={13} aria-hidden="true" />
          点击 Query ID 查看耗时分解、IO、阶段、算子级 Query Profile、同指纹性能变化与成本估算。
        </p>
      )}
    </section>
  );
}
