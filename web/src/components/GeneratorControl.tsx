import { useEffect, useState } from 'react';
import { Activity, AlertTriangle, Gauge, RotateCcw, Zap } from 'lucide-react';
import type { GeneratorConfig, GeneratorScenario, Pipeline, ServiceFaultKind } from '../types';
import { cx } from '../utils';
import './GeneratorControl.css';

const scenarios: Array<{ id: Exclude<GeneratorScenario, 'custom'>; name: string; detail: string }> = [
  { id: 'normal', name: '平稳基线', detail: '×1.0 · 低波动' },
  { id: 'burst', name: '突发流量', detail: '×2.2 · 流量抖动' },
  { id: 'stress', name: '高压拥塞', detail: '×4.0 · 资源饱和' },
  { id: 'fault', name: '组合故障', detail: '降级 + 过载 + 失败' },
];

const services = [
  { id: 'flink', name: 'Flink' },
  { id: 'starrocks', name: 'StarRocks' },
  { id: 'rustfs', name: 'RustFS' },
];

const faultKinds: Array<{ id: ServiceFaultKind; name: string }> = [
  { id: 'degraded', name: '降级' },
  { id: 'overload', name: '过载' },
  { id: 'offline', name: '离线' },
];

interface GeneratorControlProps {
  config: GeneratorConfig;
  pipelines: Pipeline[];
  onConfig: (config: GeneratorConfig) => Promise<void>;
  onScenario: (scenario: Exclude<GeneratorScenario, 'custom'>) => Promise<void>;
  onFault: (fault: { target: string; kind: 'failed' }, active: boolean) => Promise<void>;
  onClearFaults: () => Promise<void>;
}

export default function GeneratorControl({ config, pipelines, onConfig, onScenario, onFault, onClearFaults }: GeneratorControlProps) {
  const [traffic, setTraffic] = useState(config.traffic);
  const [volatility, setVolatility] = useState(config.volatility);
  const [selectedPipeline, setSelectedPipeline] = useState(pipelines[0]?.id ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    setTraffic(config.traffic);
    setVolatility(config.volatility);
  }, [config.traffic, config.volatility]);

  const run = async (operation: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      await operation();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '生成器控制指令失败');
    } finally {
      setBusy(false);
    }
  };

  const commitLimits = () => {
    if (traffic === config.traffic && volatility === config.volatility) return;
    void run(() => onConfig({ ...config, traffic, volatility, scenario: 'custom' }));
  };

  const setServiceFault = (target: string, kind: ServiceFaultKind | null) => {
    const faults = config.faults.filter((fault) => fault.target !== target);
    if (kind) faults.push({ target, kind });
    void run(() => onConfig({ ...config, enabled: true, scenario: 'custom', faults }));
  };

  const pipelineFailed = config.faults.some((fault) => fault.target === selectedPipeline && fault.kind === 'failed');

  return <section className="panel generator-control">
    <div className="generator-control-heading">
      <div><span><Activity size={14} />TEST PERFORMANCE STREAM</span><h2>压力与故障发生器</h2><p>所有指标由 Go 后端按同一场景生成，并通过统一快照与 SSE 数据流发布</p></div>
      <label className="generator-enabled"><input type="checkbox" checked={config.enabled} disabled={busy} onChange={(event) => void run(() => onConfig({ ...config, enabled: event.target.checked }))} /><span><i /></span><b>{config.enabled ? '生成中' : '已停用'}</b></label>
    </div>
    <div className="generator-scenarios">{scenarios.map((scenario) => <button key={scenario.id} disabled={busy} aria-pressed={config.scenario === scenario.id} className={cx(config.scenario === scenario.id && 'active')} onClick={() => void run(() => onScenario(scenario.id))}><Gauge size={15} /><span><strong>{scenario.name}</strong><small>{scenario.detail}</small></span></button>)}</div>
    <div className="generator-tuning">
      <label><span>流量倍率 <b>×{traffic.toFixed(1)}</b></span><input type="range" min="0" max="8" step="0.1" value={traffic} disabled={busy} onChange={(event) => setTraffic(Number(event.target.value))} onPointerUp={commitLimits} onKeyUp={commitLimits} /><small>0–8 倍 · 高压时吞吐受容量约束，延迟非线性增长</small></label>
      <label><span>波动幅度 <b>{Math.round(volatility * 100)}%</b></span><input type="range" min="0" max="1" step="0.01" value={volatility} disabled={busy} onChange={(event) => setVolatility(Number(event.target.value))} onPointerUp={commitLimits} onKeyUp={commitLimits} /><small>确定性波形 · 同一时点的所有指标保持一致</small></label>
      <div className="generator-readout-current"><Zap size={16} /><span>当前场景</span><strong>{config.scenario.toUpperCase()}</strong><small>{config.faults.length} 个活动故障 · 2 秒采样</small></div>
    </div>
    <div className="generator-faults">
      <div className="generator-faults-title"><span><AlertTriangle size={13} />故障注入</span><button disabled={busy || !config.faults.length} onClick={() => void run(onClearFaults)}><RotateCcw size={12} />清除全部故障</button></div>
      <div className="generator-service-faults">{services.map((service) => {
        const active = config.faults.find((fault) => fault.target === service.id)?.kind;
        return <div key={service.id}><strong>{service.name}</strong><div><button disabled={busy} aria-pressed={!active} className={cx(!active && 'active')} onClick={() => setServiceFault(service.id, null)}>健康</button>{faultKinds.map((fault) => <button key={fault.id} disabled={busy} aria-pressed={active === fault.id} className={cx(active === fault.id && 'active', fault.id)} onClick={() => setServiceFault(service.id, fault.id)}>{fault.name}</button>)}</div></div>;
      })}</div>
      <div className="generator-pipeline-fault"><label>链路失败<select value={selectedPipeline} disabled={busy || !pipelines.length} onChange={(event) => setSelectedPipeline(event.target.value)}>{pipelines.map((pipeline) => <option key={pipeline.id} value={pipeline.id}>{pipeline.name}</option>)}</select></label><button disabled={busy || !selectedPipeline} aria-pressed={pipelineFailed} className={cx(pipelineFailed && 'active')} onClick={() => void run(() => onFault({ target: selectedPipeline, kind: 'failed' }, !pipelineFailed))}>{pipelineFailed ? '恢复选中链路' : '注入选中链路失败'}</button></div>
    </div>
    {error && <div className="generator-error" role="alert">{error}</div>}
  </section>;
}
