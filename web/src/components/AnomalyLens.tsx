import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Crosshair, Info } from 'lucide-react';
import { compareLensWindow, defaultLensWindow, findLensWindowByTimestamps, normalizeLensWindow, type LensMetric, type LensSample, type LensWindow } from '../anomalyLens';
import { cx } from '../utils';

const WIDTH = 640;
const HEIGHT = 150;
const PAD = 16;
const metricLabels: Record<LensMetric, { label: string; unit: string }> = {
  throughput: { label: '吞吐', unit: 'evt/s' },
  latency: { label: 'P95 延迟', unit: 'ms' },
};
const statusLabels = { running: '运行', paused: '暂停', failed: '异常', unknown: '未知' };

function timeLabel(timestamp: string) {
  const date = new Date(timestamp);
  return Number.isNaN(date.getTime()) ? timestamp : date.toLocaleTimeString('zh-CN', { hour12: false });
}

function decimal(value: number) {
  return new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 1 }).format(value);
}

export default function AnomalyLens({ pipelineName, samples }: { pipelineName: string; samples: LensSample[] }) {
  const id = useId().replaceAll(':', '');
  const [metric, setMetric] = useState<LensMetric>('throughput');
  const [window, setWindow] = useState<LensWindow>(() => defaultLensWindow(samples.length));
  const [customized, setCustomized] = useState(false);
  const [dragAnchor, setDragAnchor] = useState<number | null>(null);
  const selectionRef = useRef<{ start: string; end: string } | null>(null);

  useEffect(() => {
    selectionRef.current = null;
    setCustomized(false);
    setWindow(defaultLensWindow(samples.length));
  }, [pipelineName]);

  useEffect(() => {
    if (!customized) {
      setWindow(defaultLensWindow(samples.length));
      return;
    }
    const selected = selectionRef.current;
    if (!selected) return;
    const next = findLensWindowByTimestamps(samples, selected.start, selected.end);
    if (next) setWindow(next);
  }, [samples, customized]);

  const commitWindow = (start: number, end: number) => {
    const next = normalizeLensWindow(samples.length, start, end);
    selectionRef.current = { start: samples[next.start].timestamp, end: samples[next.end].timestamp };
    setCustomized(true);
    setWindow(next);
  };

  const analysis = useMemo(() => compareLensWindow(samples, metric, window.start, window.end), [samples, metric, window]);
  const values = useMemo(() => samples.map((sample) => sample[metric]), [samples, metric]);
  const domain = useMemo(() => {
    const minimum = Math.min(0, ...values);
    const maximum = Math.max(1, ...values);
    const padding = Math.max(1, (maximum - minimum) * .12);
    return { minimum: Math.max(0, minimum - padding), maximum: maximum + padding };
  }, [values]);
  const xFor = (index: number) => PAD + index * ((WIDTH - PAD * 2) / Math.max(1, samples.length - 1));
  const yFor = (value: number) => PAD + (1 - (value - domain.minimum) / Math.max(1, domain.maximum - domain.minimum)) * (HEIGHT - PAD * 2);
  const pathFor = (start: number, end: number) => values.slice(start, end + 1).map((value, offset) => {
    const index = start + offset;
    return `${offset === 0 ? 'M' : 'L'}${xFor(index).toFixed(1)},${yFor(value).toFixed(1)}`;
  }).join(' ');

  const applyBrush = (anchor: number, current: number) => {
    if (samples.length < 4) return;
    const low = Math.max(2, Math.min(samples.length - 2, Math.min(anchor, current)));
    const high = Math.max(low + 1, Math.min(samples.length - 1, Math.max(anchor, current)));
    commitWindow(low, high);
  };

  const indexFromPointer = (event: React.PointerEvent<HTMLDivElement> | React.MouseEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect();
    const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
    return Math.round(ratio * (samples.length - 1));
  };

  const changeStart = (start: number) => {
    commitWindow(start, Math.max(start + 1, window.end));
  };

  const changeEnd = (end: number) => {
    commitWindow(Math.min(window.start, end - 1), end);
  };

  const startOptions = samples.map((_, index) => index).filter((index) => index >= 2 && index <= samples.length - 2);
  const endOptions = samples.map((_, index) => index).filter((index) => index >= window.start + 1);
  const selectionStatus = analysis ? Object.entries(analysis.statusCounts).filter(([, count]) => count > 0).map(([status, count]) => `${statusLabels[status as keyof typeof statusLabels]} ${count}`).join(' · ') : '';

  return <section className="anomaly-lens" aria-labelledby={`${id}-title`}>
    <header className="anomaly-lens-heading"><div><span>INCIDENT LENS / WINDOW COMPARISON</span><h3 id={`${id}-title`}><Crosshair size={15} />异常透镜</h3></div><div className="anomaly-lens-metric" aria-label="比较指标">{(['throughput', 'latency'] as LensMetric[]).map((item) => <button key={item} className={metric === item ? 'active' : ''} aria-pressed={metric === item} onClick={() => setMetric(item)}>{metricLabels[item].label}</button>)}</div></header>
    <p className="anomaly-lens-intro">比较 {pipelineName} 的选择窗口与其前序会话基线 · 非机器学习异常检测，不生成异常分。</p>
    {samples.length < 4 ? <div className="anomaly-lens-empty" role="status"><Crosshair size={20} /><strong>继续积累真实样本</strong><span>至少需要 2 个基线点和 2 个选择点；当前 {samples.length} 点。不会回填启动前历史。</span></div> : <>
      <div className="anomaly-lens-chart" role="group" tabIndex={0} aria-label={`${pipelineName}${metricLabels[metric].label}窗口选择图。左右键调整终点，Shift 加左右键调整起点，Home 恢复最近窗口。`}
          onDragStart={(event) => event.preventDefault()}
          onClick={(event) => {
            event.preventDefault();
            const index = indexFromPointer(event);
            if (dragAnchor === null) {
              setDragAnchor(index);
              applyBrush(index, index);
            } else {
              applyBrush(dragAnchor, index);
              setDragAnchor(null);
            }
          }}
          onPointerDown={(event) => { event.preventDefault(); const index = indexFromPointer(event); setDragAnchor(index); applyBrush(index, index); }}
          onPointerMove={(event) => { if (dragAnchor !== null) { event.preventDefault(); applyBrush(dragAnchor, indexFromPointer(event)); } }}
          onPointerUp={(event) => { event.preventDefault(); if (dragAnchor !== null) applyBrush(dragAnchor, indexFromPointer(event)); setDragAnchor(null); }}
          onPointerLeave={() => setDragAnchor(null)}
          onPointerCancel={() => setDragAnchor(null)}
          onKeyDown={(event) => {
            if (event.key === 'Home') { event.preventDefault(); setCustomized(false); setWindow(defaultLensWindow(samples.length)); return; }
            if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
            event.preventDefault();
            const direction = event.key === 'ArrowRight' ? 1 : -1;
            if (event.shiftKey) changeStart(Math.max(2, Math.min(window.end - 1, window.start + direction)));
            else changeEnd(Math.max(window.start + 1, Math.min(samples.length - 1, window.end + direction)));
          }}>
        <svg viewBox={`0 0 ${WIDTH} ${HEIGHT + 24}`} preserveAspectRatio="none" aria-hidden="true">
          <defs><linearGradient id={`${id}-selection`} x1="0" y1="0" x2="1" y2="0"><stop stopColor="var(--content-selection)" stopOpacity=".16" /><stop offset="1" stopColor="var(--content-selection)" stopOpacity=".04" /></linearGradient></defs>
          {[.25, .5, .75].map((ratio) => <line key={ratio} x1={PAD} x2={WIDTH - PAD} y1={HEIGHT * ratio} y2={HEIGHT * ratio} className="anomaly-lens-grid" />)}
          {window.start > 0 && <rect x={xFor(0)} y={PAD} width={Math.max(0, xFor(window.start - 1) - xFor(0))} height={HEIGHT - PAD * 2} className="anomaly-lens-baseline-region" />}
          <rect x={xFor(window.start)} y={PAD} width={Math.max(2, xFor(window.end) - xFor(window.start))} height={HEIGHT - PAD * 2} fill={`url(#${id}-selection)`} className="anomaly-lens-selection-region" />
          {window.start > 0 && <path d={pathFor(0, window.start)} className="anomaly-lens-baseline-line" />}
          <path d={pathFor(window.start, window.end)} className="anomaly-lens-selection-line" />
          {samples.map((sample, index) => sample.status && sample.status !== 'running' && <circle key={`${sample.timestamp}-${index}`} cx={xFor(index)} cy={yFor(values[index])} r="3.5" className={cx('anomaly-lens-status-point', sample.status)} />)}
          <text x={xFor(0)} y={HEIGHT + 18} className="anomaly-lens-axis-label">{timeLabel(samples[0].timestamp)}</text>
          <text x={xFor(samples.length - 1)} y={HEIGHT + 18} textAnchor="end" className="anomaly-lens-axis-label">{timeLabel(samples[samples.length - 1].timestamp)}</text>
        </svg>
        <div className="anomaly-lens-sample-points" aria-hidden="true">{samples.map((sample, index) => <button key={`${sample.timestamp}-target`} tabIndex={-1} title={`选择第 ${index + 1} 个样本，${timeLabel(sample.timestamp)}`} style={{ left: `${index / Math.max(1, samples.length - 1) * 100}%`, width: `${100 / Math.max(1, samples.length - 1)}%` }} onClick={(event) => { event.stopPropagation(); applyBrush(index, index); }} />)}</div>
      </div>
      <div className="anomaly-lens-window-controls">
        <div className="anomaly-lens-control-group"><label>选择起点<select aria-label="异常透镜选择起点" value={window.start} onChange={(event) => changeStart(Number(event.target.value))}>{startOptions.map((index) => <option key={index} value={index}>{index + 1} · {timeLabel(samples[index].timestamp)}</option>)}</select></label><div className="anomaly-lens-stepper"><button aria-label="前移选择起点一个样本" disabled={window.start <= 2} onClick={() => changeStart(window.start - 1)}>−</button><button aria-label="后移选择起点一个样本" disabled={window.start >= window.end - 1} onClick={() => changeStart(window.start + 1)}>+</button></div></div>
        <div className="anomaly-lens-control-group"><label>选择终点<select aria-label="异常透镜选择终点" value={window.end} onChange={(event) => changeEnd(Number(event.target.value))}>{endOptions.map((index) => <option key={index} value={index}>{index + 1} · {timeLabel(samples[index].timestamp)}</option>)}</select></label><div className="anomaly-lens-stepper"><button aria-label="前移选择终点一个样本" disabled={window.end <= window.start + 1} onClick={() => changeEnd(window.end - 1)}>−</button><button aria-label="后移选择终点一个样本" disabled={window.end >= samples.length - 1} onClick={() => changeEnd(window.end + 1)}>+</button></div></div>
        <button onClick={() => { setCustomized(false); setWindow(defaultLensWindow(samples.length)); }}>最近窗口</button>
      </div>
      {analysis ? <>
        <div className="anomaly-lens-summary">
          <div><span>选择集均值</span><strong>{decimal(analysis.selection.mean)}<small> {metricLabels[metric].unit}</small></strong><small>{analysis.selection.count} 点 · {decimal(analysis.selection.minimum)}–{decimal(analysis.selection.maximum)}</small></div>
          <div><span>前序基线均值</span><strong>{decimal(analysis.baseline.mean)}<small> {metricLabels[metric].unit}</small></strong><small>{analysis.baseline.count} 点 · {decimal(analysis.baseline.minimum)}–{decimal(analysis.baseline.maximum)}</small></div>
          <div><span>均值变化</span><strong className={cx(analysis.delta > 0 && 'positive', analysis.delta < 0 && 'negative')}>{analysis.delta > 0 ? '+' : ''}{decimal(analysis.delta)}<small> {metricLabels[metric].unit}</small></strong><small>{analysis.deltaPercent === null ? '零基线 · N/A' : `${analysis.deltaPercent > 0 ? '+' : ''}${decimal(analysis.deltaPercent)}%`}</small></div>
        </div>
        <div className="anomaly-lens-evidence"><Info size={13} /><span>{timeLabel(analysis.selection.firstTimestamp)}–{timeLabel(analysis.selection.lastTimestamp)} · {selectionStatus}</span><span>基线严格早于选择集</span></div>
      </> : <div className="anomaly-lens-empty" role="status"><Info size={18} /><strong>当前窗口不可比较</strong><span>请保留至少 2 个前序基线点和 2 个选择点。</span></div>}
    </>}
    <details className="anomaly-lens-data"><summary>查看 {samples.length} 个真实样本</summary><div><table aria-label={`${pipelineName}异常透镜样本表`}><thead><tr><th>时间</th><th>角色</th><th>吞吐</th><th>P95</th><th>状态</th></tr></thead><tbody>{samples.map((sample, index) => <tr key={`${sample.timestamp}-${index}`}><td>{timeLabel(sample.timestamp)}</td><td>{index >= window.start && index <= window.end ? '选择集' : index < window.start ? '基线' : '未纳入'}</td><td>{decimal(sample.throughput)}</td><td>{decimal(sample.latency)}</td><td>{statusLabels[sample.status ?? 'unknown']}</td></tr>)}</tbody></table></div></details>
    <footer className="anomaly-lens-footnote">SELECTION 实线 · BASELINE 虚线 · 基线为选择起点之前全部会话样本 · 暂停/失败状态独立显示，不把 0 吞吐直接解释为引擎故障</footer>
  </section>;
}
