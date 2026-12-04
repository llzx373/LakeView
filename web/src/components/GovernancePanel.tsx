import { memo, useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowUpRight,
  CheckCircle2,
  ChevronRight,
  CircleDashed,
  Gauge,
  MinusCircle,
  RefreshCw,
  RotateCcw,
  ShieldAlert,
} from 'lucide-react';
import type {
  GovernanceFilterOptions,
  GovernanceFilters,
  GovernanceGroup,
  GovernanceMetric,
  GovernanceSnapshot,
  GovernanceWindow,
} from '../types';
import { useResource } from '../useResource';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from './Evidence';
import {
  GOVERNANCE_FILTERS_API_PATH,
  GOVERNANCE_WINDOWS,
  buildGovernanceApiUrl,
  defaultExpandedGroupIds,
  buildGovernanceDrilldownHref,
  defaultGovernanceFilters,
  describeGovernanceCoverage,
  describeGovernanceFilterApplication,
  describeGovernanceFilterSummary,
  describeGovernanceMetricState,
  describeGovernanceMetricValue,
  type GovernanceStateTone,
  governanceStateTone,
  governanceWindowLabel,
  isGovernanceWindow,
  readGovernanceFilters,
  resolveGovernanceFilters,
  sortGovernanceGroups,
  summarizeAnomalyContributors,
  withGovernanceFiltersInUrl,
} from '../governance';
import { cx } from '../utils';

export interface GovernancePanelProps {
  /** 双主题共用同一数据源与纯函数；该参数只影响 class 名称与语气。 */
  variant?: 'eclipse' | 'helios';
  className?: string;
  title?: string;
}

const TONE_RANK: Record<GovernanceStateTone, number> = { positive: 0, neutral: 1, sample: 2, pending: 3, warning: 4, error: 5 };

function toneRank(tone: GovernanceStateTone): number {
  return TONE_RANK[tone] ?? 0;
}

function currentSearch(): string {
  return typeof window === 'undefined' ? '' : window.location.search;
}

function replaceUrl(filters: GovernanceFilters) {
  if (typeof window === 'undefined') return;
  const next = withGovernanceFiltersInUrl(filters, window.location.href);
  window.history.replaceState({ ...window.history.state, governanceFilters: filters }, '', next);
}

function formatGeneratedAt(value?: string | null): string {
  if (!value) return '生成时间未记录';
  const parsed = Date.parse(value);
  if (Number.isNaN(parsed)) return '生成时间无法解析';
  return new Date(parsed).toLocaleString('zh-CN', { hour12: false });
}

function StateIcon({ tone }: { tone: ReturnType<typeof governanceStateTone> }) {
  switch (tone) {
    case 'positive':
      return <CheckCircle2 size={13} aria-hidden="true" />;
    case 'sample':
      return <Gauge size={13} aria-hidden="true" />;
    case 'warning':
      return <AlertTriangle size={13} aria-hidden="true" />;
    case 'error':
      return <ShieldAlert size={13} aria-hidden="true" />;
    case 'neutral':
      return <MinusCircle size={13} aria-hidden="true" />;
    default:
      return <CircleDashed size={13} aria-hidden="true" />;
  }
}

function FilterField({
  id,
  label,
  value,
  onChange,
  options,
  allLabel,
  disabled,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: readonly { value: string; label: string; count?: number; sources?: string[] }[];
  allLabel: string;
  disabled?: boolean;
}) {
  return (
    <label className="governance-filter-field" htmlFor={id}>
      <span>{label}</span>
      <select id={id} value={value} onChange={(event) => onChange(event.target.value)} disabled={disabled}>
        <option value="">{allLabel}</option>
        {options.map((option) => (
          <option
            key={option.value}
            value={option.value}
            title={[
              option.sources?.length ? `来源：${option.sources.join('、')}` : '',
              typeof option.count === 'number' && option.count > 0 ? `${option.count} 条来源记录` : '',
            ].filter(Boolean).join(' · ') || undefined}
          >
            {option.label}
          </option>
        ))}
      </select>
    </label>
  );
}

function GovernanceMetricRow({ metric }: { metric: GovernanceMetric }) {
  const state = describeGovernanceMetricState(metric.state);
  const tone = governanceStateTone(metric.state);
  const value = describeGovernanceMetricValue(metric);
  const filterWarning = describeGovernanceFilterApplication(metric);
  const href = buildGovernanceDrilldownHref(metric.drilldown);
  const contributors = summarizeAnomalyContributors(metric.contributors, {
    insufficient: metric.state === 'insufficient-samples',
  });
  return (
    <tr className={cx('governance-metric-row', `tone-${tone}`)}>
      <th scope="row">
        <span className="governance-metric-label">{metric.label}</span>
        {metric.description && <span className="governance-metric-description">{metric.description}</span>}
        <span className="governance-metric-source">
          <EvidenceBadge evidence={metric.evidence} />
          <EvidenceDetail evidence={metric.evidence} summary="证据" />
          <small>{metric.source}</small>
        </span>
        {filterWarning && (
          <span className="governance-filter-warning" role="note">
            <AlertTriangle size={12} aria-hidden="true" />
            {filterWarning}
          </span>
        )}
      </th>
      <td>
        <span className="governance-value">
          <strong className={cx(value.missing && 'is-missing')}>{value.text}</strong>
          {value.unit && <small>{value.unit}</small>}
        </span>
        {metric.display && <span className="governance-display">{metric.display}</span>}
        {metric.numerator != null && metric.denominator != null && (
          <span className="governance-coverage">分子 / 分母：{describeGovernanceCoverage(metric)}</span>
        )}
        {metric.contributors.length > 0 && (
          <span className="governance-contributors">
            <span>贡献者</span>
            {contributors}
          </span>
        )}
        {metric.reason && <span className="governance-reason">{metric.reason}</span>}
      </td>
      <td>
        <span className={cx('governance-state', `tone-${tone}`)}>
          <StateIcon tone={tone} />
          {state.label}
        </span>
        {state.hint && <span className="governance-state-hint">{state.hint}</span>}
      </td>
      <td>
        <a className="governance-drilldown" href={href} aria-label={`${metric.label}：${metric.drilldown.label}`}>
          <span>{metric.drilldown.label}</span>
          <ArrowUpRight size={13} aria-hidden="true" />
        </a>
      </td>
    </tr>
  );
}

export function GovernanceGroupCard({ group, index, expanded = true, onToggle }: {
  group: GovernanceGroup;
  index: number;
  expanded?: boolean;
  onToggle?: (id: string) => void;
}) {
  const headingId = `governance-group-${group.id}`;
  const panelId = `governance-group-body-${group.id}`;
  const problemCount = group.metrics.filter((metric) => metric.state !== 'collected').length;
  const worstTone = group.metrics.reduce<GovernanceStateTone>((worst, metric) => {
    const tone = governanceStateTone(metric.state);
    return toneRank(tone) > toneRank(worst) ? tone : worst;
  }, 'positive');
  return (
    <article className={cx('governance-group', !expanded && 'is-collapsed')} aria-labelledby={headingId}>
      <header className="governance-group-head">
        <h3 id={headingId}>
          <button
            type="button"
            className="governance-group-toggle"
            aria-expanded={expanded}
            aria-controls={panelId}
            onClick={() => onToggle?.(group.id)}
          >
            <ChevronRight size={14} aria-hidden="true" className="governance-group-chevron" />
            <span className="governance-group-index">{String(index + 1).padStart(2, '0')}</span>
            <span>{group.label}</span>
          </button>
        </h3>
        <div className="governance-group-meta">
          <span className={cx('governance-group-state', `tone-${worstTone}`)}>
            {problemCount > 0 ? `${problemCount} 项需关注` : '全部已采集'}
          </span>
          <span className="governance-group-count">{group.metrics.length} 项</span>
        </div>
      </header>
      {group.description && <p className="governance-group-description">{group.description}</p>}
      <div id={panelId} className="governance-group-body" hidden={!expanded}>
        <div className="governance-table-scroll">
          <table className="governance-table">
            <caption>
              {group.label}：{group.note || '指标口径来自各来源域，未采集与空集合严格区分。'}
            </caption>
            <thead>
              <tr>
                <th scope="col">指标与来源</th>
                <th scope="col">数值</th>
                <th scope="col">状态</th>
                <th scope="col">下钻</th>
              </tr>
            </thead>
            <tbody>
              {group.metrics.map((metric) => <GovernanceMetricRow key={metric.id} metric={metric} />)}
            </tbody>
          </table>
        </div>
      </div>
    </article>
  );
}

/**
 * 治理与风险区域（步骤 23）。两套主题共用：
 * - 数据来自 GET /api/v1/governance 与 /api/v1/governance/filters；
 * - 筛选写入 URL（genv / gdomain / gowner / gwindow），刷新可恢复，非法值回退并提示；
 * - 九组指标全部显示值、单位、状态、证据与下钻链接；
 * - 未采集 / 样本不足 / 权限受限使用不同文案与语气，不只靠颜色。
 */
export function GovernancePanelImpl({ variant = 'eclipse', className, title = '治理与风险' }: GovernancePanelProps) {
  const initial = useMemo(() => readGovernanceFilters(currentSearch()), []);
  const [filters, setFilters] = useState<GovernanceFilters>(initial.filters);
  const [issues, setIssues] = useState<string[]>(initial.issues);
  const [validated, setValidated] = useState(false);

  const optionsResource = useResource<GovernanceFilterOptions>(GOVERNANCE_FILTERS_API_PATH, { shape: 'record' });

  useEffect(() => {
    const search = currentSearch();
    if (optionsResource.state === 'collected' && optionsResource.record) {
      const decoded = resolveGovernanceFilters(search, optionsResource.record);
      setFilters(decoded.filters);
      setIssues(decoded.issues);
      setValidated(true);
      if (decoded.issues.length > 0) replaceUrl(decoded.filters);
      return;
    }
    if (optionsResource.state === 'not-connected' || optionsResource.state === 'collection-failed' || optionsResource.state === 'permission-denied' || optionsResource.state === 'empty') {
      const decoded = resolveGovernanceFilters(search, null);
      const safe = { ...decoded.filters, environment: '', domain: '', owner: '' };
      setFilters(safe);
      setIssues([...decoded.issues, '筛选项不可用：环境 / 数据域 / Owner 筛选未生效，仅按时间窗口展示全部范围。']);
      setValidated(true);
      replaceUrl(safe);
    }
  }, [optionsResource.state, optionsResource.record]);

  // 在筛选项校验完成前，只用窗口请求治理数据，避免把非法 URL 值直接发给服务端。
  const safeFilters = validated ? filters : { ...defaultGovernanceFilters(), window: isGovernanceWindow(filters.window) ? filters.window : '24h' };
  const governanceUrl = buildGovernanceApiUrl(safeFilters, optionsResource.record);
  const governanceResource = useResource<GovernanceSnapshot>(governanceUrl, { shape: 'record' });
  const snapshot = governanceResource.record;
  const groups = useMemo(() => sortGovernanceGroups(snapshot?.groups), [snapshot]);
  // 九个分组默认只展开「有非 collected 指标」的最多两组，其余折叠：否则首屏下方的
  // 治理面板会变成上万像素的长列表，用户容易以为「没有治理入口」。
  const [expandedIds, setExpandedIds] = useState<string[]>([]);
  const snapshotStamp = snapshot?.generatedAt ?? '';
  useEffect(() => {
    setExpandedIds(groups.length ? defaultExpandedGroupIds(groups) : []);
  }, [snapshotStamp, groups.length]);
  const toggleGroup = useCallback((id: string) => {
    setExpandedIds((current) => (current.includes(id) ? current.filter((item) => item !== id) : [...current, id]));
  }, []);
  const expandAll = useCallback(() => setExpandedIds(groups.map((group) => group.id)), [groups]);
  const collapseAll = useCallback(() => setExpandedIds([]), []);
  const metricCount = useMemo(() => groups.reduce((sum, group) => sum + group.metrics.length, 0), [groups]);
  const filterSummary = describeGovernanceFilterSummary(validated ? filters : safeFilters);

  const changeFilter = useCallback((key: keyof GovernanceFilters, value: string, options?: readonly string[]) => {
    setFilters((current) => {
      const next: GovernanceFilters = {
        ...current,
        [key]: key === 'window' && options && !options.includes(value) ? current.window : value,
      } as GovernanceFilters;
      replaceUrl(next);
      return next;
    });
    setIssues([]);
  }, []);

  const resetFilters = useCallback(() => {
    const next = defaultGovernanceFilters();
    setFilters(next);
    setIssues([]);
    replaceUrl(next);
  }, []);

  const options = optionsResource.record;
  const loadingOptions = optionsResource.state === 'not-collected' && optionsResource.reason === '尚未发起请求';
  const loadingGovernance = governanceResource.state === 'not-collected' && governanceResource.reason === '尚未发起请求';

  return (
    <section id="governance" className={cx('governance-panel', `governance-panel-${variant}`, className)} aria-labelledby="governance-title">
      <header className="governance-heading">
        <div>
          <span className="governance-eyebrow">GOVERNANCE &amp; RISK</span>
          <h2 id="governance-title">{title}</h2>
          <p>
            九个治理分组只组合各域已有摘要并下钻到原始证据：未采集、空集合、权限受限与样本不足严格区分；
            成本按口径分列，Token 成本标注估算·非账单。
          </p>
        </div>
        <div className="governance-heading-meta" role="status" aria-live="polite">
          {snapshot ? (
            <>
              <strong>{groups.length} 个分组 · {metricCount} 项指标</strong>
              <span>生成于 {formatGeneratedAt(snapshot.generatedAt)}</span>
              <span className="governance-heading-evidence">
                <EvidenceBadge evidence={snapshot.evidence} />
                <EvidenceDetail evidence={snapshot.evidence} summary="聚合证据" />
              </span>
            </>
          ) : (
            <span>{loadingGovernance ? '正在加载治理指标…' : '治理指标暂不可用'}</span>
          )}
        </div>
      </header>

      <div className="governance-filters" role="group" aria-label="治理指标筛选">
        <FilterField
          id="governance-filter-environment"
          label="环境"
          value={filters.environment}
          onChange={(value) => changeFilter('environment', value)}
          options={options?.environments ?? []}
          allLabel="全部环境"
          disabled={!options}
        />
        <FilterField
          id="governance-filter-domain"
          label="数据域"
          value={filters.domain}
          onChange={(value) => changeFilter('domain', value)}
          options={options?.domains ?? []}
          allLabel="全部数据域"
          disabled={!options}
        />
        <FilterField
          id="governance-filter-owner"
          label="Owner"
          value={filters.owner}
          onChange={(value) => changeFilter('owner', value)}
          options={options?.owners ?? []}
          allLabel="全部 Owner"
          disabled={!options}
        />
        <label className="governance-filter-field" htmlFor="governance-filter-window">
          <span>时间窗口</span>
          <select
            id="governance-filter-window"
            value={filters.window}
            onChange={(event) => changeFilter('window', event.target.value, [...GOVERNANCE_WINDOWS])}
          >
            {GOVERNANCE_WINDOWS.map((window: GovernanceWindow) => (
              <option key={window} value={window}>{governanceWindowLabel(window)}</option>
            ))}
          </select>
        </label>
        <div className="governance-filter-actions">
          <button type="button" className="governance-reset" onClick={resetFilters}>
            <RotateCcw size={14} aria-hidden="true" />
            重置筛选
          </button>
          <button
            type="button"
            className="governance-refresh"
            onClick={() => { void optionsResource.reload(); void governanceResource.reload(); }}
          >
            <RefreshCw size={14} aria-hidden="true" />
            刷新
          </button>
        </div>
      </div>
      <p className="governance-filter-summary">当前范围：{filterSummary}</p>
      {issues.length > 0 && (
        <ul className="governance-filter-issues" role="status" aria-live="polite">
          {issues.map((issue, index) => <li key={`${index}-${issue}`}>{issue}</li>)}
        </ul>
      )}
      {!options && !loadingOptions && optionsResource.state !== 'not-collected' && (
        <DataStatePanel state={optionsResource.state} reason={optionsResource.reason} title="治理筛选项" />
      )}
      {loadingOptions && <p className="governance-loading" role="status">正在加载筛选项…</p>}

      {loadingGovernance ? (
        <p className="governance-loading" role="status">正在加载九组治理指标与来源证据…</p>
      ) : governanceResource.state !== 'collected' ? (
        <>
          <DataStatePanel state={governanceResource.state} reason={governanceResource.reason} title="治理指标" />
          <button type="button" className="governance-retry" onClick={() => void governanceResource.reload()}>
            <RefreshCw size={14} aria-hidden="true" />
            重新加载治理指标
          </button>
        </>
      ) : null}

      {snapshot && groups.length > 0 && <>
        <div className="governance-groups-toolbar">
          <span>{groups.filter((group) => expandedIds.includes(group.id)).length} / {groups.length} 个分组已展开</span>
          <div>
            <button type="button" className="governance-groups-toggle" onClick={expandAll}>展开全部分组</button>
            <button type="button" className="governance-groups-toggle" onClick={collapseAll}>收起全部分组</button>
          </div>
        </div>
        <div className="governance-groups">
          {groups.map((group, index) => (
            <GovernanceGroupCard
              key={group.id}
              group={group}
              index={index}
              expanded={expandedIds.includes(group.id)}
              onToggle={toggleGroup}
            />
          ))}
        </div>
      </>}
      {snapshot && groups.length === 0 && (
        <DataStatePanel state="empty" title="治理分组" reason="接口已返回快照，但没有任何分组；这属于异常空结果，不能当作健康。" />
      )}

      {snapshot && snapshot.notes.length > 0 && (
        <div className="governance-notes">
          <h3>口径与边界</h3>
          <ul>{snapshot.notes.map((note) => <li key={note}>{note}</li>)}</ul>
        </div>
      )}
    </section>
  );
}

/**
 * 总览每 2 秒随 SSE 快照重渲染；治理面板的 props 是静态的，
 * 用 memo 避免整张 43 行指标表跟着实时遥测重复渲染。
 */
export const GovernancePanel = memo(GovernancePanelImpl);

export default GovernancePanel;