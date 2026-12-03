import type { PipelineStatus } from './types';

export type LensMetric = 'throughput' | 'latency';

export interface LensSample {
  throughput: number;
  latency: number;
  timestamp: string;
  status?: PipelineStatus;
}

export interface LensWindow {
  start: number;
  end: number;
}

export interface LensSummary {
  count: number;
  mean: number;
  minimum: number;
  maximum: number;
  firstTimestamp: string;
  lastTimestamp: string;
}

export interface LensAnalysis {
  metric: LensMetric;
  window: LensWindow;
  selection: LensSummary;
  baseline: LensSummary;
  delta: number;
  deltaPercent: number | null;
  statusCounts: Record<PipelineStatus | 'unknown', number>;
}

export function normalizeLensWindow(sampleCount: number, start: number, end: number): LensWindow {
  const last = Math.max(0, sampleCount - 1);
  const low = Math.max(0, Math.min(last, Math.floor(Math.min(start, end))));
  const high = Math.max(0, Math.min(last, Math.floor(Math.max(start, end))));
  return { start: low, end: Math.max(low, high) };
}

export function defaultLensWindow(sampleCount: number, selectionSize = 3): LensWindow {
  const size = Math.max(2, Math.floor(selectionSize));
  const end = Math.max(0, sampleCount - 1);
  if (sampleCount < 4) return { start: 0, end };
  return { start: Math.max(2, end - size + 1), end };
}

export function findLensWindowByTimestamps(samples: LensSample[], startTimestamp: string, endTimestamp: string): LensWindow | null {
  const start = samples.findIndex((sample) => sample.timestamp === startTimestamp);
  const end = samples.findIndex((sample) => sample.timestamp === endTimestamp);
  return start >= 2 && end > start ? { start, end } : null;
}

function summarize(samples: LensSample[], metric: LensMetric): LensSummary {
  const values = samples.map((sample) => sample[metric]);
  return {
    count: samples.length,
    mean: values.reduce((sum, value) => sum + value, 0) / values.length,
    minimum: Math.min(...values),
    maximum: Math.max(...values),
    firstTimestamp: samples[0].timestamp,
    lastTimestamp: samples[samples.length - 1].timestamp,
  };
}

export function compareLensWindow(samples: LensSample[], metric: LensMetric, start: number, end: number): LensAnalysis | null {
  if (samples.length < 4) return null;
  const window = normalizeLensWindow(samples.length, start, end);
  if (window.start < 2 || window.end <= window.start) return null;
  const selectedSamples = samples.slice(window.start, window.end + 1);
  const baselineSamples = samples.slice(0, window.start);
  const selection = summarize(selectedSamples, metric);
  const baseline = summarize(baselineSamples, metric);
  const delta = selection.mean - baseline.mean;
  const statusCounts: LensAnalysis['statusCounts'] = { running: 0, paused: 0, failed: 0, unknown: 0 };
  selectedSamples.forEach((sample) => { statusCounts[sample.status ?? 'unknown'] += 1; });
  return {
    metric,
    window,
    selection,
    baseline,
    delta,
    deltaPercent: baseline.mean === 0 ? (selection.mean === 0 ? 0 : null) : delta / baseline.mean * 100,
    statusCounts,
  };
}
