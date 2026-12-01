import type { IOChannel, PlanetIOSample, PlanetTelemetry } from './telemetry';

export interface TelemetryChartBounds {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface TelemetryChartPoint {
  x: number;
  y: number;
  value: number;
  sampleIndex: number;
}

export const telemetryColors = {
  read: '#63dce9',
  write: '#b69cff',
} as const;

export function hasTelemetryGap(previous: PlanetIOSample, current: PlanetIOSample) {
  const previousTime = Date.parse(previous.timestamp);
  const currentTime = Date.parse(current.timestamp);
  return Number.isFinite(previousTime) && Number.isFinite(currentTime) && currentTime - previousTime > 5000;
}

export function getTelemetrySampleX(samples: PlanetIOSample[], sampleIndex: number, windowSeconds: number, bounds: TelemetryChartBounds) {
  const latestTime = Date.parse(samples[samples.length - 1]?.timestamp ?? '');
  const sampleTime = Date.parse(samples[sampleIndex]?.timestamp ?? '');
  const age = Number.isFinite(latestTime) && Number.isFinite(sampleTime)
    ? Math.max(0, (latestTime - sampleTime) / 1000)
    : (samples.length - 1 - sampleIndex) * 2;
  return bounds.left + bounds.width * (1 - Math.min(1, age / Math.max(1, windowSeconds)));
}

export function getTelemetrySegments(samples: PlanetIOSample[], channel: IOChannel, scaleMax: number, windowSeconds: number, bounds: TelemetryChartBounds) {
  const segments: TelemetryChartPoint[][] = [];
  let current: TelemetryChartPoint[] = [];
  samples.forEach((sample, sampleIndex) => {
    const value = sample[channel];
    if (value === null || (sampleIndex > 0 && hasTelemetryGap(samples[sampleIndex - 1], sample))) {
      if (current.length) segments.push(current);
      current = [];
      if (value === null) return;
    }
    current.push({
      x: getTelemetrySampleX(samples, sampleIndex, windowSeconds, bounds),
      y: bounds.top + (1 - Math.max(0, Math.min(1, value / Math.max(1, scaleMax)))) * bounds.height,
      value,
      sampleIndex,
    });
  });
  if (current.length) segments.push(current);
  return segments;
}

export function getTelemetryLinePath(points: TelemetryChartPoint[]) {
  return points.map((point, index) => `${index === 0 ? 'M' : 'L'}${point.x.toFixed(2)},${point.y.toFixed(2)}`).join(' ');
}

export function getTelemetryAreaPath(points: TelemetryChartPoint[], baseline: number) {
  if (points.length < 2) return '';
  const first = points[0];
  const last = points[points.length - 1];
  return `${getTelemetryLinePath(points)} L${last.x.toFixed(2)},${baseline.toFixed(2)} L${first.x.toFixed(2)},${baseline.toFixed(2)} Z`;
}

export function renderTelemetrySparkline(telemetry: PlanetTelemetry, scaleMax: number, windowSeconds: number) {
  const bounds = { left: 3, top: 4, width: 214, height: 42 };
  const baseline = bounds.top + bounds.height;
  const channels: IOChannel[] = ['read', 'write'];
  const content = channels.map((channel) => {
    const color = telemetryColors[channel];
    const segments = getTelemetrySegments(telemetry.samples, channel, scaleMax, windowSeconds, bounds);
    const latest = segments.at(-1)?.at(-1);
    return segments.map((segment) => {
      const line = getTelemetryLinePath(segment);
      const area = getTelemetryAreaPath(segment, baseline);
      return `${area ? `<path d="${area}" fill="${color}" fill-opacity=".07" />` : ''}<path d="${line}" fill="none" stroke="${color}" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" vector-effect="non-scaling-stroke" />`;
    }).join('') + (latest ? `<circle cx="${latest.x.toFixed(2)}" cy="${latest.y.toFixed(2)}" r="5" fill="${color}" fill-opacity=".13" /><circle cx="${latest.x.toFixed(2)}" cy="${latest.y.toFixed(2)}" r="1.9" fill="${color}" />` : '');
  }).join('');
  return `<svg viewBox="0 0 220 52" aria-hidden="true"><line x1="3" x2="217" y1="25" y2="25" class="telemetry-spark-grid" /><line x1="3" x2="217" y1="46" y2="46" class="telemetry-spark-grid baseline" /><line x1="217" x2="217" y1="4" y2="46" class="telemetry-spark-now" />${content}</svg>`;
}
