import type { Pipeline, PipelineStatus } from './types';

export type PipelineView = 'detailed' | 'grouped' | 'focused' | 'list' | 'matrix';
export type PipelineViewPreference = PipelineView | 'auto';
export type PipelineSort = 'updated' | 'throughput' | 'latency' | 'name';

export interface PipelineFilters {
  query: string;
  status: 'all' | PipelineStatus;
  source: string;
  target: string;
  sort: PipelineSort;
}

export interface PipelineGroup {
  id: string;
  label: string;
  pipelines: Pipeline[];
  status: PipelineStatus;
  throughput: number;
  latency: number;
  parallelism: number;
}

export interface HealthCell {
  source: string;
  target: string;
  pipelines: Pipeline[];
  running: number;
  paused: number;
  failed: number;
  throughput: number;
  peakLatency: number;
}

export interface HealthMatrix {
  sources: string[];
  targets: string[];
  cells: Map<string, HealthCell>;
  maximumThroughput: number;
}

export interface VirtualRange {
  start: number;
  end: number;
  offset: number;
  totalHeight: number;
}

const sourceOrder = ['PostgreSQL', 'Kafka', 'MySQL', 'Oracle'];

export function getTargetEngine(pipeline: Pipeline) {
  return pipeline.target.split(' / ')[0];
}

export function compareSources(a: string, b: string) {
  const aIndex = sourceOrder.indexOf(a);
  const bIndex = sourceOrder.indexOf(b);
  const aOrder = aIndex < 0 ? sourceOrder.length : aIndex;
  const bOrder = bIndex < 0 ? sourceOrder.length : bIndex;
  return aOrder - bOrder || a.localeCompare(b);
}

export function recommendPipelineView(count: number): Exclude<PipelineView, 'focused'> {
  if (count <= 12) return 'detailed';
  if (count <= 200) return 'grouped';
  return 'matrix';
}

export function filterAndSortPipelines(pipelines: Pipeline[], filters: PipelineFilters) {
  const query = filters.query.trim().toLowerCase();
  return pipelines
    .filter((pipeline) => (filters.status === 'all' || pipeline.status === filters.status)
      && (filters.source === 'all' || pipeline.source === filters.source)
      && (filters.target === 'all' || getTargetEngine(pipeline) === filters.target)
      && `${pipeline.name}${pipeline.id}${pipeline.source}${pipeline.target}`.toLowerCase().includes(query))
    .sort((a, b) => {
      if (filters.sort === 'throughput') return b.throughput - a.throughput;
      if (filters.sort === 'latency') return b.latency - a.latency;
      if (filters.sort === 'name') return a.name.localeCompare(b.name, 'zh-CN');
      return Date.parse(b.updatedAt) - Date.parse(a.updatedAt);
    });
}

export function reconcilePipelineSelection(pipelines: Pipeline[], selected: string | undefined, selectionRequired: boolean) {
  if (selected && pipelines.some((pipeline) => pipeline.id === selected)) return selected;
  if (selected || selectionRequired) return pipelines[0]?.id;
  return selected;
}

export function createPipelineGroup(id: string, label: string, pipelines: Pipeline[]): PipelineGroup {
  const running = pipelines.filter((pipeline) => pipeline.status === 'running');
  const status: PipelineStatus = pipelines.some((pipeline) => pipeline.status === 'failed')
    ? 'failed'
    : running.length ? 'running' : 'paused';
  return {
    id,
    label,
    pipelines,
    status,
    throughput: running.reduce((sum, pipeline) => sum + pipeline.throughput, 0),
    latency: running.length ? Math.round(running.reduce((sum, pipeline) => sum + pipeline.latency, 0) / running.length) : 0,
    parallelism: pipelines.reduce((sum, pipeline) => sum + pipeline.parallelism, 0),
  };
}

export function groupPipelines(pipelines: Pipeline[], by: 'source' | 'target') {
  const groups = new Map<string, Pipeline[]>();
  pipelines.forEach((pipeline) => {
    const key = by === 'source' ? pipeline.source : getTargetEngine(pipeline);
    groups.set(key, [...(groups.get(key) ?? []), pipeline]);
  });
  return Array.from(groups, ([key, items]) => createPipelineGroup(`${by}-${key}`, key, items));
}

export function healthCellKey(source: string, target: string) {
  return `${source}::${target}`;
}

export function buildHealthMatrix(pipelines: Pipeline[]): HealthMatrix {
  const sources = Array.from(new Set(pipelines.map((pipeline) => pipeline.source))).sort(compareSources);
  const targets = Array.from(new Set(pipelines.map(getTargetEngine))).sort();
  const cells = new Map<string, HealthCell>();
  pipelines.forEach((pipeline) => {
    const target = getTargetEngine(pipeline);
    const key = healthCellKey(pipeline.source, target);
    const cell = cells.get(key) ?? { source: pipeline.source, target, pipelines: [], running: 0, paused: 0, failed: 0, throughput: 0, peakLatency: 0 };
    cell.pipelines.push(pipeline);
    cell[pipeline.status] += 1;
    if (pipeline.status === 'running') {
      cell.throughput += pipeline.throughput;
      cell.peakLatency = Math.max(cell.peakLatency, pipeline.latency);
    }
    cells.set(key, cell);
  });
  return { sources, targets, cells, maximumThroughput: Math.max(0, ...Array.from(cells.values(), (cell) => cell.throughput)) };
}

export function getVirtualRange(count: number, scrollTop: number, viewportHeight: number, rowHeight = 76, overscan = 6): VirtualRange {
  const safeCount = Math.max(0, Math.floor(count));
  const safeRowHeight = Math.max(1, rowHeight);
  const safeViewport = Math.max(0, viewportHeight);
  const totalHeight = safeCount * safeRowHeight;
  const maximumScroll = Math.max(0, totalHeight - safeViewport);
  const safeScroll = Math.max(0, Math.min(maximumScroll, scrollTop));
  const start = Math.min(safeCount, Math.max(0, Math.floor(safeScroll / safeRowHeight) - overscan));
  const visibleCount = Math.ceil(safeViewport / safeRowHeight) + overscan * 2;
  const end = Math.min(safeCount, Math.max(start, Math.ceil(safeScroll / safeRowHeight) + visibleCount));
  return { start, end, offset: start * safeRowHeight, totalHeight };
}
