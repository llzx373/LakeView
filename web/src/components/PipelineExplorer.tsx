import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowDownUp, GitBranch, Grid3X3, Layers3, List, ListFilter, Network, Search, Sparkles } from 'lucide-react';
import type { Pipeline, PipelineStatus, Snapshot } from '../types';
import { compareSources, filterAndSortPipelines, getTargetEngine, reconcilePipelineSelection, recommendPipelineView } from '../pipelineViews';
import type { PipelineFilters, PipelineSort, PipelineView, PipelineViewPreference } from '../pipelineViews';
import PipelineTopology, { usePipelineHistory } from './PipelineTopology';
import PipelineList from './PipelineList';
import PipelineHealthMatrix from './PipelineHealthMatrix';
import { cx } from '../utils';

const viewOptions: Array<{ id: PipelineView; label: string; icon: typeof Network }> = [
  { id: 'detailed', label: '详细拓扑', icon: Network },
  { id: 'grouped', label: '聚合拓扑', icon: Layers3 },
  { id: 'focused', label: '局部血缘', icon: GitBranch },
  { id: 'list', label: '链路清单', icon: List },
  { id: 'matrix', label: '健康矩阵', icon: Grid3X3 },
];

const viewLabels: Record<PipelineView, string> = { detailed: '详细拓扑', grouped: '聚合拓扑', focused: '局部血缘', list: '链路清单', matrix: '健康矩阵' };

export default function PipelineExplorer({ snapshot, selectedPipelineId: selected, onSelectPipeline, onShowEvents, onStatus }: { snapshot: Snapshot; selectedPipelineId?: string; onSelectPipeline: (id?: string) => void; onShowEvents: (id: string) => void; onStatus: (id: string, action: 'pause' | 'resume') => Promise<void> }) {
  const [query, setQuery] = useState('');
  const [status, setStatus] = useState<'all' | PipelineStatus>('all');
  const [source, setSource] = useState('all');
  const [target, setTarget] = useState('all');
  const [sort, setSort] = useState<PipelineSort>('updated');
  const [preference, setPreference] = useState<PipelineViewPreference>('auto');
  const [busy, setBusy] = useState<string | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const history = usePipelineHistory(snapshot);
  const filters = useMemo<PipelineFilters>(() => ({ query, status, source, target, sort }), [query, status, source, target, sort]);
  const filtered = useMemo(() => filterAndSortPipelines(snapshot.pipelines, filters), [snapshot.pipelines, filters]);
  const sources = useMemo(() => Array.from(new Set(snapshot.pipelines.map((pipeline) => pipeline.source))).sort(compareSources), [snapshot.pipelines]);
  const targets = useMemo(() => Array.from(new Set(snapshot.pipelines.map(getTargetEngine))).sort(), [snapshot.pipelines]);
  const recommended = recommendPipelineView(filtered.length);
  const view = preference === 'auto' ? recommended : preference;
  const active = filtered.find((pipeline) => pipeline.id === selected);
  const resetKey = `${query}|${status}|${source}|${target}|${sort}`;

  useEffect(() => {
    const nextSelected = reconcilePipelineSelection(filtered, selected, preference === 'focused');
    if (nextSelected !== selected) onSelectPipeline(nextSelected);
  }, [filtered, selected, preference, onSelectPipeline]);

  useEffect(() => {
    if (preference === 'detailed' && filtered.length > 50) setPreference('grouped');
  }, [filtered.length, preference]);

  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      const element = event.target as HTMLElement | null;
      if (event.key !== '/' || event.ctrlKey || event.metaKey || event.altKey || element?.matches('input, textarea, select') || element?.isContentEditable) return;
      event.preventDefault();
      searchRef.current?.focus();
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, []);

  const toggle = async (pipeline: Pipeline) => {
    setBusy(pipeline.id);
    try { await onStatus(pipeline.id, pipeline.status === 'running' ? 'pause' : 'resume'); } finally { setBusy(null); }
  };

  const selectPipeline = (id?: string) => {
    onSelectPipeline(id);
    if (!id && preference === 'focused') setPreference('detailed');
  };

  const chooseView = (next: PipelineView) => {
    if (next === 'focused' && !selected && filtered[0]) onSelectPipeline(filtered[0].id);
    setPreference(next);
  };

  const showGroupInList = (filter: { source?: string; target?: string }) => {
    setQuery('');
    setStatus('all');
    setSource(filter.source ?? 'all');
    setTarget(filter.target ?? 'all');
    setPreference('list');
  };

  const focusPipeline = (id: string) => {
    onSelectPipeline(id);
    setPreference('focused');
  };

  const resetFilters = () => {
    setQuery('');
    setStatus('all');
    setSource('all');
    setTarget('all');
    setSort('updated');
  };

  return <div className="pipeline-explorer">
    <section className="panel pipeline-view-control">
      <div className="pipeline-view-control-top"><div className="pipeline-view-tabs" role="tablist" aria-label="数据链路展示方式">{viewOptions.map((option) => { const Icon = option.icon; return <button key={option.id} role="tab" aria-selected={view === option.id} disabled={option.id === 'detailed' && filtered.length > 50} title={option.id === 'detailed' && filtered.length > 50 ? '详细拓扑最多展示 50 条，请先缩小筛选范围' : option.label} className={cx(view === option.id && 'active')} onClick={() => chooseView(option.id)}><Icon size={14} /><span>{option.label}</span></button>; })}</div><button className={cx('pipeline-auto-view', preference === 'auto' && 'active')} onClick={() => setPreference('auto')} aria-pressed={preference === 'auto'} title="根据当前筛选结果自动选择展示方式"><Sparkles size={13} /><span>自动推荐</span><small>{preference === 'auto' ? viewLabels[recommended] : '已手动选择'}</small></button></div>
      <div className="pipeline-shared-filters">
        <div className="search-field"><Search size={15} /><input ref={searchRef} value={query} onChange={(event) => setQuery(event.target.value)} placeholder="搜索链路、ID、数据源或目标表" aria-label="搜索数据链路" /><kbd>/</kbd></div>
        <div className="filter-tabs" aria-label="按状态筛选">{[['all', '全部'], ['running', '运行中'], ['paused', '已暂停'], ['failed', '异常']].map(([value, label]) => <button key={value} className={status === value ? 'active' : ''} aria-pressed={status === value} onClick={() => setStatus(value as 'all' | PipelineStatus)}>{label}<span>{value === 'all' ? snapshot.pipelines.length : snapshot.pipelines.filter((pipeline) => pipeline.status === value).length}</span></button>)}</div>
        <label className="pipeline-filter-select"><span>来源</span><select value={source} onChange={(event) => setSource(event.target.value)} aria-label="按来源筛选"><option value="all">全部来源</option>{sources.map((item) => <option key={item} value={item}>{item}</option>)}</select></label>
        <label className="pipeline-filter-select"><span>目标</span><select value={target} onChange={(event) => setTarget(event.target.value)} aria-label="按目标筛选"><option value="all">全部目标</option>{targets.map((item) => <option key={item} value={item}>{item}</option>)}</select></label>
        <label className="pipeline-filter-select pipeline-sort"><ArrowDownUp size={13} /><select value={sort} onChange={(event) => setSort(event.target.value as PipelineSort)} aria-label="链路排序"><option value="updated">最近更新</option><option value="throughput">吞吐最高</option><option value="latency">延迟最高</option><option value="name">链路名称</option></select></label>
      </div>
      <div className="pipeline-filter-meta"><span>当前结果 <strong>{filtered.length}</strong> / {snapshot.pipelines.length} 条</span><span>{view === 'grouped' ? (filtered.length > 50 ? '详细拓扑限 50 条；当前按来源与目标聚合，异常优先级最高' : '按来源与目标聚合连线，异常优先级最高') : view === 'focused' ? '仅绘制选中链路的直接上下游' : view === 'list' ? '仅渲染可见行，适合数百至数千条链路' : view === 'matrix' ? '从来源与目标组合快速定位异常和热点' : '展示每条独立链路与实时指标'}</span><button className="filter-meta-reset" onClick={resetFilters} title="重置筛选"><ListFilter size={12} />重置</button></div>
    </section>
    {!filtered.length && <section className="panel empty-state pipeline-explorer-empty"><Search size={28} /><strong>没有匹配的数据链路</strong><span>当前筛选会同步应用于所有视图，请调整条件后重试</span><button className="secondary-action" onClick={resetFilters}>清除全部筛选</button></section>}
    {filtered.length > 0 && view === 'list' && <PipelineList snapshot={snapshot} pipelines={filtered} selectedPipelineId={active?.id} history={history} busyPipelineId={busy} resetKey={resetKey} onSelectPipeline={onSelectPipeline} onFocusPipeline={focusPipeline} onShowEvents={onShowEvents} onStatus={toggle} />}
    {filtered.length > 0 && view === 'matrix' && <PipelineHealthMatrix pipelines={filtered} onCell={(cellSource, cellTarget) => showGroupInList({ source: cellSource, target: cellTarget })} />}
    {filtered.length > 0 && view !== 'list' && view !== 'matrix' && <PipelineTopology snapshot={snapshot} pipelines={view === 'focused' ? (active ? [active] : []) : filtered} mode={view} selectedPipelineId={active?.id} history={history} onSelectPipeline={selectPipeline} onFilterGroup={showGroupInList} onShowEvents={onShowEvents} onStatus={toggle} busyPipelineId={busy} />}
  </div>;
}
