import { useMemo } from 'react';
import { Filter, RotateCcw } from 'lucide-react';
import type { DataState, EvidenceMeta, QueryFilterOptions, QueryLeaderboardWindow, QuerySort, QueryStatus } from '../../types';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  QUERY_LIMIT_MAX,
  QUERY_LIMIT_MIN,
  QUERY_SORTS,
  QUERY_WINDOWS,
  describeQuerySort,
  describeQueryStatus,
  fromDateTimeLocalValue,
  toDateTimeLocalValue,
  type QueryWorkloadFilters,
} from '../../queryWorkload';

export interface QueryFiltersProps {
  filters: QueryWorkloadFilters;
  options: QueryFilterOptions | null;
  optionsState: DataState;
  optionsReason: string;
  optionsEvidence?: EvidenceMeta;
  issues: string[];
  onChange: (patch: Partial<QueryWorkloadFilters>) => void;
  onReset: () => void;
}

function optionLabel(value: string, label: string, count?: number): string {
  const text = label?.trim() || value;
  return typeof count === 'number' ? `${text}（${count}）` : text;
}

/**
 * 查询工作负载筛选栏（路线图 5.2.2）。
 * 所有可选项都来自 /api/v1/queries/filters 的真实聚合；筛选条件与 URL 一一对应，
 * 非法值由父组件给出可读原因，不会让页面崩溃或静默忽略。
 */
export function QueryFilters({ filters, options, optionsState, optionsReason, optionsEvidence, issues, onChange, onReset }: QueryFiltersProps) {
  const available = Boolean(options) && optionsState === 'collected';
  const statusOptions = useMemo(() => {
    const merged = new Map<string, { value: string; label: string; count: number }>();
    for (const option of options?.statuses ?? []) merged.set(option.value, option);
    for (const status of filters.statuses) {
      if (!merged.has(status)) merged.set(status, { value: status, label: describeQueryStatus(status).label, count: 0 });
    }
    return [...merged.values()];
  }, [options, filters.statuses]);

  // URL 恢复的合法 limit 可能不是预设值（例如 37）：把它补进选项，避免下拉框显示空白。
  const limitOptions = useMemo(() => {
    const values = [20, 50, 100];
    if (!values.includes(filters.limit)) values.push(filters.limit);
    return values.sort((left, right) => left - right);
  }, [filters.limit]);

  const toggleStatus = (status: QueryStatus) => {
    const next = filters.statuses.includes(status)
      ? filters.statuses.filter((value) => value !== status)
      : [...filters.statuses, status];
    onChange({ statuses: next });
  };

  const changeTime = (key: 'from' | 'to', raw: string) => {
    const iso = fromDateTimeLocalValue(raw);
    // datetime-local 只会给出合法时间或空值；无法解析时按“不限”处理，由父组件统一校验先后顺序。
    onChange({ [key]: iso ?? '' } as Partial<QueryWorkloadFilters>);
  };

  return (
    <section className="panel query-filters" aria-label="查询筛选">
      <header className="query-block-head">
        <div>
          <span>QUERY FILTERS</span>
          <h3>筛选条件</h3>
          <p>用户、角色、Warehouse、数据库、状态与时间范围都来自演示查询数据的真实聚合，并同步到 URL</p>
        </div>
        <div className="query-block-actions">
          {optionsEvidence && <EvidenceBadge evidence={optionsEvidence} />}
          {optionsEvidence && <EvidenceDetail evidence={optionsEvidence} summary="过滤器选项证据" />}
          <span className="query-filter-count" aria-label="当前结果数量">
            <Filter size={13} aria-hidden="true" />
            {available && options ? `共 ${options.totalQueries} 条查询` : '过滤器未采集'}
          </span>
          <button type="button" className="filter-button" onClick={onReset}>
            <RotateCcw size={13} aria-hidden="true" />重置筛选
          </button>
        </div>
      </header>

      {!available || !options ? (
        <DataStatePanel state={optionsState} reason={optionsReason} title="查询过滤器" />
      ) : (
        <div className="query-filter-grid">
          <label className="query-filter-field">
            <span>用户</span>
            <select aria-label="筛选用户" value={filters.user} onChange={(event) => onChange({ user: event.target.value })}>
              <option value="">全部用户</option>
              {options.users.map((option) => <option key={option.value} value={option.value}>{optionLabel(option.value, option.label, option.count)}</option>)}
            </select>
          </label>
          <label className="query-filter-field">
            <span>角色</span>
            <select aria-label="筛选角色" value={filters.role} onChange={(event) => onChange({ role: event.target.value })}>
              <option value="">全部角色</option>
              {options.roles.map((option) => <option key={option.value} value={option.value}>{optionLabel(option.value, option.label, option.count)}</option>)}
            </select>
          </label>
          <label className="query-filter-field">
            <span>Warehouse</span>
            <select aria-label="筛选 Warehouse" value={filters.warehouse} onChange={(event) => onChange({ warehouse: event.target.value })}>
              <option value="">全部 Warehouse</option>
              {options.warehouses.map((option) => <option key={option.value} value={option.value}>{optionLabel(option.value, option.label, option.count)}</option>)}
            </select>
          </label>
          <label className="query-filter-field">
            <span>数据库</span>
            <select aria-label="筛选数据库" value={filters.database} onChange={(event) => onChange({ database: event.target.value })}>
              <option value="">全部数据库</option>
              {options.databases.map((option) => <option key={option.value} value={option.value}>{optionLabel(option.value, option.label, option.count)}</option>)}
            </select>
          </label>
          <label className="query-filter-field">
            <span>起始时间</span>
            <input
              type="datetime-local"
              aria-label="起始时间"
              value={toDateTimeLocalValue(filters.from)}
              onChange={(event) => changeTime('from', event.target.value)}
            />
          </label>
          <label className="query-filter-field">
            <span>结束时间</span>
            <input
              type="datetime-local"
              aria-label="结束时间"
              value={toDateTimeLocalValue(filters.to)}
              onChange={(event) => changeTime('to', event.target.value)}
            />
          </label>
          <label className="query-filter-field">
            <span>列表排序</span>
            <select aria-label="查询排序" value={filters.sort} onChange={(event) => onChange({ sort: event.target.value as QuerySort })}>
              {QUERY_SORTS.map((sort) => <option key={sort} value={sort}>{describeQuerySort(sort)}</option>)}
            </select>
          </label>
          <label className="query-filter-field">
            <span>返回条数</span>
            <select aria-label="返回条数" value={String(filters.limit)} onChange={(event) => onChange({ limit: Number(event.target.value) })}>
              {limitOptions.map((limit) => <option key={limit} value={limit}>{limit} 条</option>)}
            </select>
          </label>
          <label className="query-filter-field">
            <span>排行榜窗口</span>
            <select aria-label="排行榜窗口" value={filters.window} onChange={(event) => onChange({ window: event.target.value as QueryLeaderboardWindow })}>
              {QUERY_WINDOWS.map((window) => <option key={window} value={window}>{window === '1h' ? '最近 1 小时' : window === '24h' ? '最近 24 小时' : '最近 7 天'}</option>)}
            </select>
          </label>
        </div>
      )}

      {available && (
        <div className="query-filter-statuses" role="group" aria-label="状态筛选">
          <span className="query-filter-statuses-label">状态</span>
          <button
            type="button"
            className={cx('query-status-toggle', filters.statuses.length === 0 && 'active')}
            aria-pressed={filters.statuses.length === 0}
            onClick={() => onChange({ statuses: [] })}
          >
            全部状态
          </button>
          {statusOptions.map((option) => {
            const status = option.value as QueryStatus;
            const selected = filters.statuses.includes(status);
            return (
              <button
                key={option.value}
                type="button"
                className={cx('query-status-toggle', selected && 'active')}
                aria-pressed={selected}
                onClick={() => toggleStatus(status)}
              >
                {optionLabel(option.value, option.label, option.count)}
              </button>
            );
          })}
        </div>
      )}

      {issues.length > 0 && (
        <div className="query-filter-issues" role="alert">
          <strong>URL 中的筛选参数有 {issues.length} 处问题，已回退为可用的默认值：</strong>
          <ul>{issues.map((issue) => <li key={issue}>{issue}</li>)}</ul>
        </div>
      )}

      <p className="query-filter-hint">
        时间筛选按查询开始时间过滤（排队中的查询使用入队时间）；返回条数范围 {QUERY_LIMIT_MIN}–{QUERY_LIMIT_MAX}。
        查询工作负载是通用 SQL 查询历史，不是联邦 X-Ray：联邦查询只作为一种来源应用参与统计。
      </p>
    </section>
  );
}
