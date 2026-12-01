import type { CSSProperties } from 'react';
import { ArrowUpRight, Grid3X3 } from 'lucide-react';
import type { Pipeline } from '../types';
import { buildHealthMatrix, healthCellKey } from '../pipelineViews';
import { cx, formatNumber } from '../utils';

export default function PipelineHealthMatrix({ pipelines, onCell }: { pipelines: Pipeline[]; onCell: (source: string, target: string) => void }) {
  const model = buildHealthMatrix(pipelines);
  return <section className="panel health-matrix-panel">
    <div className="collection-view-heading"><div><span>SOURCE × DESTINATION HEALTH</span><h2>链路健康矩阵</h2><p>颜色识别状态，背景强度表示相对吞吐；点击单元格进入对应链路清单</p></div><div className="matrix-legend"><span><i className="running" />运行</span><span><i className="paused" />暂停</span><span><i className="failed" />异常</span></div></div>
    <div className="health-matrix-scroll">
      <div className="health-matrix-grid" style={{ gridTemplateColumns: `150px repeat(${model.targets.length}, minmax(180px, 1fr)) 120px` }}>
        <div className="matrix-corner"><Grid3X3 size={14} /><span>数据源 / 目标</span></div>
        {model.targets.map((target) => <div className="matrix-column-heading" key={target}><strong>{target}</strong><small>{pipelines.filter((pipeline) => pipeline.target.split(' / ')[0] === target).length} 条链路</small></div>)}
        <div className="matrix-column-heading"><strong>来源合计</strong><small>ALL TARGETS</small></div>
        {model.sources.map((source) => {
          const sourcePipelines = pipelines.filter((pipeline) => pipeline.source === source);
          const sourceThroughput = sourcePipelines.filter((pipeline) => pipeline.status === 'running').reduce((sum, pipeline) => sum + pipeline.throughput, 0);
          return <div className="matrix-row" key={source} style={{ display: 'contents' }}>
            <div className="matrix-row-heading"><strong>{source}</strong><small>{sourcePipelines.length} 条链路</small></div>
            {model.targets.map((target) => {
              const cell = model.cells.get(healthCellKey(source, target));
              if (!cell) return <span className="matrix-cell-empty" key={target}>—</span>;
              const status = cell.failed ? 'failed' : cell.running ? 'running' : 'paused';
              const intensity = model.maximumThroughput ? cell.throughput / model.maximumThroughput : 0;
              return <button key={target} className={cx('matrix-cell', status)} onClick={() => onCell(source, target)} style={{ '--matrix-intensity': .04 + intensity * .16 } as CSSProperties} aria-label={`${source} 到 ${target}，${cell.pipelines.length} 条链路，${cell.failed} 条异常，吞吐 ${formatNumber(cell.throughput)} evt/s，查看清单`}>
                <i className="matrix-cell-load" /><span><b>{cell.pipelines.length}</b> 条链路</span><strong>{formatNumber(cell.throughput)}<small> evt/s</small></strong><div><span className={cx('matrix-cell-status', status)}>{cell.failed ? `${cell.failed} 条异常` : cell.running ? `${cell.running} 条运行` : '全部暂停'}</span><span>P95 ≤ {formatNumber(cell.peakLatency)} ms</span><ArrowUpRight size={13} /></div>
              </button>;
            })}
            <div className="matrix-row-total"><strong>{formatNumber(sourceThroughput)}</strong><small>evt/s</small></div>
          </div>;
        })}
      </div>
    </div>
    <div className="collection-view-footer"><span>{model.sources.length} 个来源 · {model.targets.length} 类目标 · {model.cells.size} 个有效组合</span><span>矩阵仅聚合当前筛选结果，无数据组合不参与绘制</span></div>
  </section>;
}
