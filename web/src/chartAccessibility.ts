export function moveChartIndex(key: string, current: number | null, length: number) {
  if (!length) return null;
  const index = current ?? length - 1;
  if (key === 'ArrowLeft') return Math.max(0, index - 1);
  if (key === 'ArrowRight') return Math.min(length - 1, index + 1);
  if (key === 'Home') return 0;
  if (key === 'End') return length - 1;
  return null;
}

export function getChartSampleLabel(labels: string[] | undefined, index: number, length: number) {
  if (!labels?.length) return '实时采样';
  const labelIndex = Math.round(index / Math.max(1, length - 1) * (labels.length - 1));
  return labels[labelIndex] ?? '实时采样';
}

export function getChartSummary(values: number[], unit: string, activeIndex: number | null, label?: string) {
  if (!values.length) return '数据趋势，暂无采样';
  const latest = values.at(-1)!.toFixed(1);
  const minimum = Math.min(...values).toFixed(1);
  const maximum = Math.max(...values).toFixed(1);
  const active = activeIndex === null ? '' : `，当前查看 ${label ?? '实时采样'}，数值 ${values[activeIndex].toFixed(1)} ${unit}`;
  return `数据趋势，${values.length} 个采样，最新 ${latest} ${unit}，范围 ${minimum} 至 ${maximum} ${unit}${active}`;
}
