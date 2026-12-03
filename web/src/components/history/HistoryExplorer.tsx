import { useCallback, useEffect, useMemo, useState } from 'react';
import { DatabaseZap, RefreshCw } from 'lucide-react';
import type { CorrelationChain, DataState, EvidenceMeta, HistoryGranularity, HistoryMetricInfo, HistorySeries } from '../../types';
import { useResource } from '../../useResource';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { HistoryChart } from './HistoryChart';
import { HistoryComparisonCard } from './HistoryComparisonCard';
import { HistoryCorrelationPanel } from './HistoryCorrelationPanel';
import {
  HISTORY_GRANULARITY_LABELS,
  HISTORY_METRIC_FALLBACKS,
  HISTORY_METRICS_API_URL,
  HISTORY_WINDOW_KEYS,
  HISTORY_WINDOW_LABELS,
  buildHistoryApiUrl,
  buildHistoryCorrelationApiUrl,
  decodeHistoryParams,
  describeHistoryEmptyState,
  describeHistoryOrigin,
  describeHistoryWindow,
  formatDuration,
  formatHistoryRangeLabel,
  formatHistoryTimestamp,
  granularityAvailability,
  hasHistoryData,
  pickGranularity,
  resolveHistoryWindow,
  summarizeHistory,
  withHistoryInUrl,
  type GranularityAvailability,
  type HistoryCorrelationIds,
  type HistoryUrlState,
  type HistoryWindow,
  type HistoryWindowKey,
} from '../../historySeries';
import { cx } from '../../utils';

/**
 * 运维观测 · 持久历史页签（路线图 5.3.4 / 8.2）。
 *
 * 与「实时观测」的分工：
 *  - 本页只读取落盘的分钟/小时/天级历史（GET /api/v1/history、/history/metrics、
 *    /history/correlation），不读取也不伪装 2 秒 SSE 会话序列；
 *  - 进程启动前不存在的样本不会被回填，窗口早于积累起点时显示「尚无历史 · 尚未积累」；
 *  - 缺口、空窗口、未积累、采集失败是四种不同的空状态。
 */
export interface HistoryExplorerProps {
  /** 把「N 个数据点 / 未积累」之类的页签提示回传给运维观测页面。 */
  onHint?: (hint?: string) => void;
}

interface ExplorerState {
  metric: string;
  granularity: HistoryGranularity;
  windowKey: HistoryWindowKey;
  /** datetime-local 草稿值（自定义窗口）。 */
  customFrom: string;
  customTo: string;
  correlation: HistoryCorrelationIds;
  appliedCorrelation: HistoryCorrelationIds;
  issues: string[];
}

const pad = (value: number) => String(value).padStart(2, '0');

/** ISO → datetime-local，非法值返回空串。 */
function toDateTimeLocal(iso?: string | null): string {
  const parsed = iso ? Date.parse(iso) : Number.NaN;
  if (Number.isNaN(parsed)) return '';
  const date = new Date(parsed);
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** datetime-local → ISO；空值或非法值返回 null。 */
function fromDateTimeLocal(value?: string | null): string | null {
  if (!value?.trim()) return null;
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? null : new Date(parsed).toISOString();
}

function readInitialState(): ExplorerState {
  const search = typeof window === 'undefined' ? '' : window.location.search;
  const decoded = decodeHistoryParams(search);
  return {
    metric: decoded.state.metric,
    granularity: decoded.state.granularity,
    windowKey: decoded.state.window,
    customFrom: toDateTimeLocal(decoded.state.from),
    customTo: toDateTimeLocal(decoded.state.to),
    correlation: { ...decoded.state.correlation },
    appliedCorrelation: { ...decoded.state.correlation },
    issues: decoded.issues,
  };
}

function toUrlState(state: ExplorerState): HistoryUrlState {
  const custom = state.windowKey === 'custom';
  return {
    metric: state.metric,
    granularity: state.granularity,
    window: state.windowKey,
    from: custom ? fromDateTimeLocal(state.customFrom) ?? undefined : undefined,
    to: custom ? fromDateTimeLocal(state.customTo) ?? undefined : undefined,
    correlation: state.appliedCorrelation,
  };
}

function trimCorrelation(correlation: HistoryCorrelationIds): HistoryCorrelationIds {
  const out: HistoryCorrelationIds = {};
  for (const key of ['runId', 'queryId', 'snapshotId', 'assetId', 'pipelineId'] as const) {
    const value = correlation[key]?.trim();
    if (value) out[key] = value;
  }
  return out;
}

export function HistoryExplorer({ onHint }: HistoryExplorerProps) {
  const [state, setState] = useState<ExplorerState>(readInitialState);
  // 预设窗口以“锚点时间”为终点，避免每次渲染都生成新的时间窗口。
  const [anchor, setAnchor] = useState(() => new Date());

  const resolved = useMemo(() => resolveHistoryWindow(state.windowKey, {
    from: state.windowKey === 'custom' ? fromDateTimeLocal(state.customFrom) : null,
    to: state.windowKey === 'custom' ? fromDateTimeLocal(state.customTo) : null,
    now: anchor,
  }), [state.windowKey, state.customFrom, state.customTo, anchor]);
  const historyWindow: HistoryWindow = resolved.window;
  const availability = useMemo(() => granularityAvailability(historyWindow, anchor), [historyWindow, anchor]);
  const effectiveGranularity = pickGranularity(historyWindow, state.granularity, anchor);
  const granularityNote = effectiveGranularity === state.granularity
    ? undefined
    : `当前窗口不支持${HISTORY_GRANULARITY_LABELS[state.granularity]}级（${availability.find((entry) => entry.granularity === state.granularity)?.reason ?? '超出保留期'}），已改用${HISTORY_GRANULARITY_LABELS[effectiveGranularity]}级。`;

  const metrics = useResource<HistoryMetricInfo>(HISTORY_METRICS_API_URL);
  const seriesUrl = buildHistoryApiUrl({
    metric: state.metric,
    granularity: effectiveGranularity,
    from: historyWindow.from,
    to: historyWindow.to,
  });
  const series = useResource<HistorySeries>(seriesUrl, { shape: 'record' });
  const correlationUrl = buildHistoryCorrelationApiUrl(state.appliedCorrelation);
  const correlation = useResource<CorrelationChain>(correlationUrl, { shape: 'record', enabled: Boolean(correlationUrl) });

  // URL 写回：页面刷新、分享深链接后可以恢复指标、粒度、窗口与关联标识。
  useEffect(() => {
    if (typeof window === 'undefined') return;
    window.history.replaceState({ ...window.history.state, history: state }, '', withHistoryInUrl(window.location.href, toUrlState(state)));
  }, [state]);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const handler = () => setState(readInitialState());
    window.addEventListener('popstate', handler);
    return () => window.removeEventListener('popstate', handler);
  }, []);

  useEffect(() => {
    if (!onHint) return;
    if (series.record) {
      const stats = summarizeHistory(series.record.stats);
      onHint(stats.points > 0 ? `${stats.points} 点 · ${HISTORY_GRANULARITY_LABELS[series.record.granularity]}` : '未积累');
      return;
    }
    if (series.state === 'not-collected') onHint('未积累');
    else if (series.state === 'collection-failed') onHint('采集失败');
    else onHint(undefined);
  }, [onHint, series.record, series.state]);

  const changeMetric = useCallback((metric: string) => {
    setState((current) => ({ ...current, metric, issues: [] }));
  }, []);

  const changeGranularity = useCallback((granularity: HistoryGranularity) => {
    setState((current) => ({ ...current, granularity, issues: [] }));
  }, []);

  const changeWindow = useCallback((key: HistoryWindowKey) => {
    const nextAnchor = new Date();
    setAnchor(nextAnchor);
    setState((current) => {
      let customFrom = current.customFrom;
      let customTo = current.customTo;
      if (key === 'custom' && (!fromDateTimeLocal(customFrom) || !fromDateTimeLocal(customTo))) {
        const preset = resolveHistoryWindow('7d', { now: nextAnchor }).window;
        customFrom = toDateTimeLocal(preset.from);
        customTo = toDateTimeLocal(preset.to);
      }
      const nextWindow = resolveHistoryWindow(key, {
        from: key === 'custom' ? fromDateTimeLocal(customFrom) : null,
        to: key === 'custom' ? fromDateTimeLocal(customTo) : null,
        now: nextAnchor,
      }).window;
      return {
        ...current,
        windowKey: key,
        customFrom,
        customTo,
        granularity: pickGranularity(nextWindow, current.granularity, nextAnchor),
        issues: [],
      };
    });
  }, []);

  const changeCustomRange = useCallback((patch: { from?: string; to?: string }) => {
    setState((current) => ({
      ...current,
      customFrom: patch.from ?? current.customFrom,
      customTo: patch.to ?? current.customTo,
      issues: [],
    }));
  }, []);

  const applyCustomRange = useCallback(() => {
    const from = fromDateTimeLocal(state.customFrom);
    const to = fromDateTimeLocal(state.customTo);
    if (!from || !to) {
      setState((current) => ({ ...current, issues: ['自定义窗口需要合法的起始与结束时间'] }));
      return;
    }
    if (Date.parse(from) >= Date.parse(to)) {
      setState((current) => ({ ...current, issues: ['自定义窗口的起始时间必须早于结束时间'] }));
      return;
    }
    const nextAnchor = new Date();
    setAnchor(nextAnchor);
    setState((current) => {
      const nextWindow = resolveHistoryWindow('custom', { from, to, now: nextAnchor }).window;
      return { ...current, windowKey: 'custom', granularity: pickGranularity(nextWindow, current.granularity, nextAnchor), issues: [] };
    });
  }, [state.customFrom, state.customTo]);

  const changeCorrelation = useCallback((patch: Partial<HistoryCorrelationIds>) => {
    setState((current) => ({ ...current, correlation: { ...current.correlation, ...patch } }));
  }, []);

  const submitCorrelation = useCallback(() => {
    setState((current) => ({ ...current, appliedCorrelation: trimCorrelation(current.correlation), issues: [] }));
  }, []);

  const clearCorrelation = useCallback(() => {
    setState((current) => ({ ...current, correlation: {}, appliedCorrelation: {} }));
  }, []);

  const refresh = useCallback(() => {
    setAnchor(new Date());
    void metrics.reload();
    void series.reload();
    void correlation.reload();
  }, [correlation, metrics, series]);

  const metricOptions = useMemo(() => {
    const items = metrics.data ?? [];
    if (items.length) return items.map((item) => ({ id: item.id, label: item.label, unit: item.unit, description: item.description }));
    return HISTORY_METRIC_FALLBACKS.map((item) => ({ ...item, description: '' }));
  }, [metrics.data]);

  return (
    <HistoryExplorerView
      metricOptions={metricOptions}
      metricsState={metrics.state}
      metricsReason={metrics.reason}
      metricsEvidence={metrics.evidence}
      metric={state.metric}
      granularity={effectiveGranularity}
      requestedGranularity={state.granularity}
      granularityNote={granularityNote}
      window={historyWindow}
      windowKey={state.windowKey}
      availability={availability}
      customFrom={state.customFrom}
      customTo={state.customTo}
      issues={[...state.issues, ...resolved.issues]}
      series={series.record}
      seriesState={series.state}
      seriesReason={series.reason}
      seriesEvidence={series.evidence}
      correlation={state.correlation}
      correlationChain={correlation.record}
      correlationState={correlation.state}
      correlationReason={correlation.reason}
      correlationEvidence={correlation.evidence}
      onMetricChange={changeMetric}
      onGranularityChange={changeGranularity}
      onWindowChange={changeWindow}
      onCustomRangeChange={changeCustomRange}
      onApplyCustomRange={applyCustomRange}
      onCorrelationChange={changeCorrelation}
      onCorrelationSubmit={submitCorrelation}
      onCorrelationClear={clearCorrelation}
      onRefresh={refresh}
    />
  );
}

// -----------------------------------------------------------------------------
// 纯展示视图（SSR 语义测试直接复用，不发起请求）
// -----------------------------------------------------------------------------

export interface HistoryExplorerViewProps {
  metricOptions: ReadonlyArray<{ id: string; label: string; unit: string; description?: string }>;
  metricsState: DataState;
  metricsReason: string;
  metricsEvidence?: EvidenceMeta;
  metric: string;
  granularity: HistoryGranularity;
  requestedGranularity: HistoryGranularity;
  granularityNote?: string;
  window: HistoryWindow;
  windowKey: HistoryWindowKey;
  availability: GranularityAvailability[];
  customFrom: string;
  customTo: string;
  issues: string[];
  series: HistorySeries | null;
  seriesState: DataState;
  seriesReason: string;
  seriesEvidence?: EvidenceMeta;
  correlation: HistoryCorrelationIds;
  correlationChain: CorrelationChain | null;
  correlationState: DataState;
  correlationReason: string;
  correlationEvidence?: EvidenceMeta;
  onMetricChange: (metric: string) => void;
  onGranularityChange: (granularity: HistoryGranularity) => void;
  onWindowChange: (key: HistoryWindowKey) => void;
  onCustomRangeChange: (patch: { from?: string; to?: string }) => void;
  onApplyCustomRange: () => void;
  onCorrelationChange: (patch: Partial<HistoryCorrelationIds>) => void;
  onCorrelationSubmit: () => void;
  onCorrelationClear: () => void;
  onRefresh: () => void;
}

export function HistoryExplorerView({
  metricOptions,
  metricsState,
  metricsReason,
  metricsEvidence,
  metric,
  granularity,
  requestedGranularity,
  granularityNote,
  window,
  windowKey,
  availability,
  customFrom,
  customTo,
  issues,
  series,
  seriesState,
  seriesReason,
  seriesEvidence,
  correlation,
  correlationChain,
  correlationState,
  correlationReason,
  correlationEvidence,
  onMetricChange,
  onGranularityChange,
  onWindowChange,
  onCustomRangeChange,
  onApplyCustomRange,
  onCorrelationChange,
  onCorrelationSubmit,
  onCorrelationClear,
  onRefresh,
}: HistoryExplorerViewProps) {
  const stats = summarizeHistory(series?.stats);
  const hasData = hasHistoryData(series);
  const empty = describeHistoryEmptyState(seriesState, seriesReason);
  const selectedMetric = metricOptions.find((option) => option.id === metric);
  const unit = series?.unit ?? selectedMetric?.unit ?? '';
  const loading = !series && (seriesState === 'not-collected' || seriesState === 'empty');

  return (
    <div className="history-explorer">
      <section className="panel history-summary" aria-label="持久历史摘要">
        <header className="history-block-head">
          <div>
            <span>PERSISTENT HISTORY</span>
            <h2>持久历史</h2>
            <p>
              {describeHistoryWindow(window)} · 粒度 {HISTORY_GRANULARITY_LABELS[granularity]}级 · 已积累 {stats.points} 个数据点 · {stats.gapMarkers} 个缺口标记
            </p>
          </div>
          <div className="history-block-actions">
            {seriesEvidence && <EvidenceBadge evidence={seriesEvidence} />}
            {seriesEvidence && <EvidenceDetail evidence={seriesEvidence} summary="持久历史证据" />}
            <button type="button" className="secondary-action" onClick={onRefresh}>
              <RefreshCw size={14} aria-hidden="true" />刷新
            </button>
          </div>
        </header>

        <p className="history-note" role="note">
          <DatabaseZap size={15} aria-hidden="true" />
          <span>
            本页只展示落盘的分钟/小时/天级历史（采样间隔 {series?.sampling.rawIntervalSeconds ?? 2} 秒 → 落盘 {series?.sampling.recorderIntervalSeconds ?? 2} 秒）。
            实时 2 秒采样与当前快照仍由「实时观测」页签展示，二者不互相伪装；进程启动前的样本不会被回填，没有数据的区间不会插值或补 0。
          </span>
        </p>

        <div className="history-controls">
          <label className="history-control history-control-metric">
            <span>指标</span>
            <select value={metric} onChange={(event) => onMetricChange(event.target.value)} aria-label="选择历史指标">
              {metricOptions.map((option) => (
                <option key={option.id} value={option.id}>{option.label}{option.unit ? `（${option.unit}）` : ''}</option>
              ))}
            </select>
          </label>

          <div className="history-control" role="group" aria-label="时间窗口">
            <span>时间窗口</span>
            <div className="history-segmented">
              {HISTORY_WINDOW_KEYS.map((key) => (
                <button
                  key={key}
                  type="button"
                  className={cx('history-segment', windowKey === key && 'active')}
                  aria-pressed={windowKey === key}
                  onClick={() => onWindowChange(key)}
                >
                  {HISTORY_WINDOW_LABELS[key]}
                </button>
              ))}
            </div>
          </div>

          <div className="history-control" role="group" aria-label="历史粒度">
            <span>粒度</span>
            <div className="history-segmented">
              {availability.map((entry) => (
                <button
                  key={entry.granularity}
                  type="button"
                  className={cx('history-segment', granularity === entry.granularity && 'active', !entry.enabled && 'is-disabled')}
                  aria-pressed={granularity === entry.granularity}
                  aria-disabled={!entry.enabled}
                  disabled={!entry.enabled}
                  title={entry.enabled ? `${entry.label}级 · ${entry.retentionLabel}` : entry.reason}
                  onClick={() => onGranularityChange(entry.granularity)}
                >
                  {entry.label}
                </button>
              ))}
            </div>
          </div>
        </div>

        {windowKey === 'custom' && (
          <div className="history-custom-range">
            <label className="history-control">
              <span>起始时间（本地时区输入）</span>
              <input
                type="datetime-local"
                value={customFrom}
                onChange={(event) => onCustomRangeChange({ from: event.target.value })}
              />
            </label>
            <label className="history-control">
              <span>结束时间</span>
              <input
                type="datetime-local"
                value={customTo}
                onChange={(event) => onCustomRangeChange({ to: event.target.value })}
              />
            </label>
            <button type="button" className="secondary-action" onClick={onApplyCustomRange}>应用自定义窗口</button>
          </div>
        )}

        {availability.some((entry) => !entry.enabled) && (
          <ul className="history-granularity-reasons">
            {availability.filter((entry) => !entry.enabled).map((entry) => (
              <li key={entry.granularity}><strong>{entry.label}级不可用</strong>：{entry.reason}</li>
            ))}
          </ul>
        )}
        {requestedGranularity !== granularity && granularityNote && (
          <p className="history-granularity-note" role="status">{granularityNote}</p>
        )}

        {issues.length > 0 && (
          <div className="history-issues" role="alert">
            <strong>参数提示</strong>
            <ul>{issues.map((issue) => <li key={issue}>{issue}</li>)}</ul>
          </div>
        )}

        {metricsState !== 'collected' && (
          <>
            <p className="history-muted" role="note">
              指标目录{metricsState === 'collection-failed' ? '采集失败' : metricsState === 'not-connected' ? '未接入' : '未采集'}
              {metricsReason ? `（${metricsReason}）` : ''}：当前使用内置指标清单渲染选项，不代表已采集历史。
            </p>
            {metricsEvidence && <EvidenceDetail evidence={metricsEvidence} summary="指标目录证据" />}
          </>
        )}
      </section>

      <DisclosurePanel
        window={window}
        granularity={granularity}
        series={series}
        stats={stats}
        evidence={seriesEvidence}
      />

      <section className="panel history-chart-panel" aria-label="持久历史曲线">
        <header className="history-block-head">
          <div>
            <span>TIME SERIES</span>
            <h3>{series?.metricLabel ?? selectedMetric?.label ?? '历史曲线'}</h3>
            <p>
              {formatHistoryRangeLabel(window.from, window.to, granularity)} · 单位 {unit || '未声明'} · 时间戳来源 {series?.timestampSourceLabel ?? '未声明'}
            </p>
          </div>
          {series?.demoSeed && <span className="history-demo-badge">演示种子 · 非真实历史</span>}
        </header>

        {loading && <p className="history-muted" role="status">正在加载持久历史…</p>}

        {!loading && seriesState !== 'collected' && (
          <>
            <DataStatePanel state={empty.state} reason={empty.hint} title={empty.title} />
            {series && series.gaps.length > 0 && (
              <GapList gaps={series.gaps} granularity={granularity} />
            )}
          </>
        )}

        {!loading && seriesState === 'collected' && series && !hasData && (
          <DataStatePanel state="empty" reason={seriesReason || empty.hint} title="该窗口无数据" />
        )}

        {!loading && seriesState === 'collected' && series && hasData && (
          <HistoryChart series={series} />
        )}
      </section>

      {series && (
        <HistoryComparisonCard comparison={series.comparison} unit={series.unit} />
      )}

      <HistoryCorrelationPanel
        correlation={correlation}
        chain={correlationChain}
        state={correlationState}
        reason={correlationReason}
        evidence={correlationEvidence}
        onChange={onCorrelationChange}
        onSubmit={onCorrelationSubmit}
        onClear={onCorrelationClear}
      />
    </div>
  );
}

// -----------------------------------------------------------------------------
// 保留期 / 采样 / 降采样披露
// -----------------------------------------------------------------------------

function DisclosurePanel({ window, granularity, series, stats, evidence }: {
  window: HistoryWindow;
  granularity: HistoryGranularity;
  series: HistorySeries | null;
  stats: ReturnType<typeof summarizeHistory>;
  evidence?: EvidenceMeta;
}) {
  const available = series?.available ?? null;
  const coverage = stats.coverage === null ? '未采集' : `${(stats.coverage * 100).toFixed(1)}%`;
  return (
    <section className="panel history-disclosure" aria-label="保留期、采样与降采样披露">
      <header className="history-block-head">
        <div>
          <span>RETENTION / SAMPLING / DOWNSAMPLING</span>
          <h3>保留期与采样口径</h3>
          <p>长期历史从控制面首次运行开始积累；以下所有数字都来自接口返回，不由前端推算。</p>
        </div>
        {evidence && <EvidenceDetail evidence={evidence} summary="序列证据" />}
      </header>
      <dl className="history-disclosure-grid">
        <div>
          <dt>已积累历史起点</dt>
          <dd>{available?.from ? `${formatHistoryTimestamp(available.from, 'minute')}（UTC）` : '尚未积累'}</dd>
          <small>{available?.to ? `最新样本 ${formatHistoryTimestamp(available.to, 'minute')}（UTC）` : '没有可用样本'}</small>
        </div>
        <div>
          <dt>采集间隔</dt>
          <dd>{series ? `${series.sampling.rawIntervalSeconds} 秒原始采样 · ${series.sampling.recorderIntervalSeconds} 秒落盘` : '未采集'}</dd>
          <small>{series ? `一个${HISTORY_GRANULARITY_LABELS[granularity]}级桶 = ${formatDuration(series.sampling.bucketSeconds * 1000)} · 期望 ${series.sampling.expectedSamplesPerBucket} 个样本` : '未采集'}</small>
        </div>
        <div>
          <dt>保留期限</dt>
          <dd>{series?.retention.label ?? `保留 ${granularity === 'minute' ? '24 小时' : granularity === 'hour' ? '90 天' : '400 天'}`}</dd>
          <small>{series?.retention.note ?? '过期数据由控制面自动清理（删除而不是插值）'}</small>
        </div>
        <div>
          <dt>降采样规则</dt>
          <dd>{series?.downsample.summary ?? '未采集'}</dd>
          <small>{series?.downsample.value ?? '未采集'}</small>
        </div>
        <div>
          <dt>本窗口样本</dt>
          <dd>{stats.points} 个数据点 · {stats.samples} 个样本</dd>
          <small>覆盖率 {coverage} · 缺口 {stats.gapMarkers} 个桶 · 窗口 {formatDuration(Date.parse(window.to) - Date.parse(window.from))}</small>
        </div>
        <div>
          <dt>时间戳来源</dt>
          <dd>{series?.timestampSourceLabel ?? '未声明'}</dd>
          <small>{describeHistoryOrigin(series)}</small>
        </div>
      </dl>
      {series && (
        <details className="history-downsample-details">
          <summary>查看完整降采样规则</summary>
          <dl>
            <div><dt>输入</dt><dd>{series.downsample.input}</dd></div>
            <div><dt>输出</dt><dd>{series.downsample.output}</dd></div>
            <div><dt>点值</dt><dd>{series.downsample.value}</dd></div>
            <div><dt>极值</dt><dd>{series.downsample.minMax}</dd></div>
            <div><dt>样本数</dt><dd>{series.downsample.samples}</dd></div>
            <div><dt>缺口策略</dt><dd>{series.downsample.gapPolicy}</dd></div>
            <div><dt>幂等</dt><dd>{series.downsample.idempotent}</dd></div>
          </dl>
        </details>
      )}
    </section>
  );
}

// -----------------------------------------------------------------------------
// 缺口清单
// -----------------------------------------------------------------------------

function GapList({ gaps, granularity }: { gaps: HistorySeries['gaps']; granularity: HistoryGranularity }) {
  return (
    <div className="history-table-scroll">
      <table className="history-table" aria-label="该窗口的缺口区间">
        <caption>缺口区间没有数值；控制面不会用插值或 0 填补这些时间桶。</caption>
        <thead>
          <tr><th scope="col">起始</th><th scope="col">结束</th><th scope="col">缺失桶数</th><th scope="col">原因</th></tr>
        </thead>
        <tbody>
          {gaps.map((gap) => (
            <tr key={`${gap.from}-${gap.to}`}>
              <th scope="row">{formatHistoryTimestamp(gap.from, granularity)}</th>
              <td>{formatHistoryTimestamp(gap.to, granularity)}</td>
              <td>{gap.missingBuckets}</td>
              <td>{gap.reason}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default HistoryExplorer;
