import { useEffect, useRef, useState } from 'react';
import { ArrowRight, CheckCircle2, CirclePause, CirclePlay, GitBranch, Radio, RefreshCw } from 'lucide-react';
import type { Pipeline, Snapshot } from '../types';
import { getVirtualRange } from '../pipelineViews';
import { cx, formatNumber } from '../utils';
import { PipelineDetails, StatusBadge } from './PipelineTopology';
import type { PipelineSample } from './PipelineTopology';

const ROW_HEIGHT = 78;

export default function PipelineList({ snapshot, pipelines, selectedPipelineId, history, busyPipelineId, resetKey, onSelectPipeline, onFocusPipeline, onShowEvents, onStatus }: { snapshot: Snapshot; pipelines: Pipeline[]; selectedPipelineId?: string; history: Record<string, PipelineSample[]>; busyPipelineId: string | null; resetKey: string; onSelectPipeline: (id: string) => void; onFocusPipeline: (id: string) => void; onShowEvents: (id: string) => void; onStatus: (pipeline: Pipeline) => Promise<void> }) {
  const [scrollTop, setScrollTop] = useState(0);
  const [viewportHeight, setViewportHeight] = useState(560);
  const scrollRef = useRef<HTMLDivElement>(null);
  const range = getVirtualRange(pipelines.length, scrollTop, viewportHeight, ROW_HEIGHT);
  const visible = pipelines.slice(range.start, range.end);
  const active = pipelines.find((pipeline) => pipeline.id === selectedPipelineId);
  const flink = snapshot.services.find((service) => service.id === 'flink');

  useEffect(() => {
    setScrollTop(0);
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
  }, [resetKey]);

  useEffect(() => {
    const element = scrollRef.current;
    if (!element) return;
    const observer = new ResizeObserver(() => setViewportHeight(element.clientHeight));
    observer.observe(element);
    return () => observer.disconnect();
  }, [pipelines.length]);

  return <div className={cx('pipeline-list-layout', !active && 'no-inspector')}>
    <section className="panel data-panel pipeline-list-panel">
      <div className="collection-list-heading"><div><GitBranch size={15} /><span>链路清单</span><small>VIRTUALIZED LIVE LIST</small></div><span><Radio size={12} />2 秒实时更新</span></div>
      <div className="pipeline-list-horizontal">
        <div className="pipeline-list-table">
          <div className="data-table-head"><span>链路 / 标识</span><span>数据通路</span><span>吞吐 / 延迟</span><span>最近 Checkpoint</span><span>状态</span><span>操作</span></div>
          <div className="virtual-list-scroll" ref={scrollRef} style={{ height: Math.min(560, range.totalHeight) }} onScroll={(event) => setScrollTop(event.currentTarget.scrollTop)} role="rowgroup" aria-rowcount={pipelines.length}>
            <div className="virtual-list-spacer" style={{ height: range.totalHeight }}>
              {visible.map((pipeline, visibleIndex) => {
                const index = range.start + visibleIndex;
                return <div className={cx('data-table-row', 'virtual-pipeline-row', selectedPipelineId === pipeline.id && 'selected')} key={pipeline.id} data-pipeline-id={pipeline.id} role="row" tabIndex={0} aria-selected={selectedPipelineId === pipeline.id} aria-rowindex={index + 1} style={{ transform: `translateY(${index * ROW_HEIGHT}px)` }} onClick={() => onSelectPipeline(pipeline.id)} onKeyDown={(event) => { if (event.target === event.currentTarget && event.key === 'Enter') onSelectPipeline(pipeline.id); }}>
                  <span className="name-cell"><span className="pipeline-glyph"><GitBranch size={15} /></span><span><strong>{pipeline.name}</strong><small>{pipeline.id.toUpperCase()}</small></span></span>
                  <span className="route-cell"><b>{pipeline.source}</b><i><ArrowRight size={12} /></i><b>{pipeline.target}</b></span>
                  <span className="throughput-cell"><strong>{formatNumber(pipeline.throughput)} <small>evt/s</small></strong><small>P95 {formatNumber(pipeline.latency)} ms · 并行度 {pipeline.parallelism}</small></span>
                  <span className={cx('checkpoint-cell', pipeline.status)}><CheckCircle2 size={14} /><span><strong>{pipeline.checkpoint}</strong><small>{pipeline.status === 'running' ? '最近完成' : pipeline.status === 'paused' ? '最近记录' : '需要检查'}</small></span></span>
                  <StatusBadge status={pipeline.status} />
                  <span className="row-actions"><button disabled={busyPipelineId === pipeline.id} onClick={(event) => { event.stopPropagation(); void onStatus(pipeline); }} title={pipeline.status === 'running' ? '暂停链路' : '恢复链路'}>{busyPipelineId === pipeline.id ? <RefreshCw size={15} className="spin" /> : pipeline.status === 'running' ? <CirclePause size={16} /> : <CirclePlay size={16} />}</button><button onClick={(event) => { event.stopPropagation(); onFocusPipeline(pipeline.id); }} title="查看局部血缘"><GitBranch size={15} /></button></span>
                </div>;
              })}
            </div>
          </div>
        </div>
      </div>
      <div className="pipeline-table-footer"><span>显示 {pipelines.length} / {snapshot.pipelines.length} 条链路</span><span>虚拟滚动 · 当前渲染 {visible.length} 行 · 点击行查看指标</span></div>
    </section>
    {active && <aside className="panel pipeline-list-inspector" aria-label={`${active.name} 链路详情`}><PipelineDetails pipeline={active} samples={history[active.id] ?? []} events={snapshot.events} flink={flink} busy={busyPipelineId === active.id} onStatus={onStatus} onShowEvents={onShowEvents} /></aside>}
  </div>;
}
