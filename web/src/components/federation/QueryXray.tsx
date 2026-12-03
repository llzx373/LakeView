import { useEffect, useRef, useState } from 'react';
import { ArrowLeft, Box, CheckCircle2, CircleDashed, Clock3, Database, Network, Play, Server, ShieldCheck } from 'lucide-react';
import type { FederationConnection, FederationQueryStage } from '../../types';
import { formatFederationBytes, getQueryStageTotal } from '../../federation';
import { cx } from '../../utils';
import { HealthStatus, OriginBadge } from './Badges';

const stageIcon = (stage: FederationQueryStage) => stage.location === 'REMOTE' ? Server : stage.location === 'NETWORK' ? Network : stage.location === 'FDW' ? ShieldCheck : Database;

export default function QueryXray({ connection, onBack }: { connection: FederationConnection; onBack: () => void }) {
  const query = connection.query;
  const [selectedStageId, setSelectedStageId] = useState<string | undefined>(query?.stages[0]?.id);
  const [visibleCount, setVisibleCount] = useState(query?.stages.length ?? 0);
  const [playing, setPlaying] = useState(false);
  const timers = useRef<number[]>([]);
  const stop = () => { timers.current.forEach((timer) => window.clearTimeout(timer)); timers.current = []; setPlaying(false); };
  useEffect(() => {
    stop();
    setSelectedStageId(query?.stages[0]?.id);
    setVisibleCount(query?.stages.length ?? 0);
    return () => { timers.current.forEach((timer) => window.clearTimeout(timer)); timers.current = []; };
  }, [query?.id]);
  if (!query) return <section className="panel query-xray-panel federation-empty-state"><CircleDashed size={30} /><strong>尚未采集查询证据</strong><p>执行带有 Query Profile 的联邦查询后，才能展示真实阶段。</p><button className="secondary-action" onClick={onBack}><ArrowLeft size={14} />返回 Mirror</button></section>;

  const totals = getQueryStageTotal(query.stages);
  const selectedStage = query.stages.find((stage) => stage.id === selectedStageId) ?? query.stages[0];
  const replay = () => {
    stop();
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      setVisibleCount(query.stages.length);
      setSelectedStageId(query.stages[0]?.id);
      return;
    }
    setPlaying(true);
    setVisibleCount(0);
    query.stages.forEach((stage, index) => {
      timers.current.push(window.setTimeout(() => {
        setVisibleCount(index + 1);
        setSelectedStageId(stage.id);
        if (index === query.stages.length - 1) setPlaying(false);
      }, 280 * (index + 1)));
    });
  };
  const selectStage = (id: string) => { stop(); setSelectedStageId(id); setVisibleCount(query.stages.length); };

  return <section className="panel query-xray-panel" aria-label={`${connection.name} X-Ray 查询透视`}>
    <header className="xray-header"><div><button className="xray-back" onClick={onBack}><ArrowLeft size={15} />Mirror</button><span>QUERY X-RAY / 联邦查询透视</span><h2>{query.name}</h2></div><div><OriginBadge origin={query.origin} /><button className="secondary-action" onClick={replay} disabled={playing}><Play size={14} />{playing ? '正在播放演示' : '播放演示'}</button></div></header>
    <div className="xray-disclosure"><CircleDashed size={15} /><div><strong>录制执行样本，不是当前会话 Query Profile</strong><span>播放只改变阶段高亮，不执行 SQL、不生成新样本。所有数值均按 DEMO 解释。</span></div></div>
    <div className="xray-summary"><div><Clock3 size={16} /><span>样本总耗时</span><strong>{query.totalLatencyMs?.toFixed(1) ?? '未采集'}<small>ms</small></strong></div><div><Box size={16} /><span>返回行数</span><strong>{query.rowsReturned?.toLocaleString('zh-CN') ?? '未采集'}</strong></div><div><Network size={16} /><span>返回字节</span><strong>{formatFederationBytes(query.bytesReturned)}</strong></div><div><CheckCircle2 size={16} /><span>阶段可复算</span><strong>{totals.observedStages}<small>/ {query.stages.length}</small></strong></div></div>
    <div className="xray-conduit" role="group" aria-label="查询执行阶段">{query.stages.map((stage, index) => { const Icon = stageIcon(stage); return <button key={stage.id} className={cx('xray-stage', selectedStageId === stage.id && 'selected', index < visibleCount && 'revealed')} aria-pressed={selectedStageId === stage.id} onClick={() => selectStage(stage.id)}><span className="xray-stage-index">{String(index + 1).padStart(2, '0')}</span><span className="xray-stage-icon"><Icon size={19} /></span><small>{stage.location}</small><strong>{stage.label}</strong><b>{stage.latencyMs?.toFixed(1) ?? '未采集'}<em>{stage.latencyMs === null ? '' : ' ms'}</em></b><i aria-hidden="true" /></button>; })}</div>
    {selectedStage && <section className="xray-stage-detail" aria-live="polite"><div><span>{selectedStage.location} / STAGE EVIDENCE</span><h3>{selectedStage.label}</h3></div><HealthStatus status={selectedStage.status} /><p>{selectedStage.detail}</p><dl><div><dt>耗时</dt><dd>{selectedStage.latencyMs?.toFixed(1) ?? '未采集'} {selectedStage.latencyMs === null ? '' : 'ms'}</dd></div><div><dt>行数</dt><dd>{selectedStage.rows?.toLocaleString('zh-CN') ?? '未采集'}</dd></div><div><dt>字节</dt><dd>{formatFederationBytes(selectedStage.bytes)}</dd></div></dl></section>}
    <div className="xray-evidence-grid"><section><div className="inspector-section-title"><span>原始 SQL</span><small>仅查看，不会自动执行</small></div><pre className="xray-sql" tabIndex={0}><code>{query.sql}</code></pre></section><section><div className="inspector-section-title"><span>阶段复核</span><small>{totals.complete ? `合计 ${totals.totalMs.toFixed(1)} ms` : '存在未采集阶段'}</small></div><div className="xray-table-wrap"><table aria-label="X-Ray 查询阶段数据表"><thead><tr><th>阶段</th><th>位置</th><th>耗时</th><th>行数</th><th>字节</th></tr></thead><tbody>{query.stages.map((stage) => <tr key={stage.id}><td>{stage.label}</td><td>{stage.location}</td><td>{stage.latencyMs?.toFixed(1) ?? '未采集'}{stage.latencyMs === null ? '' : ' ms'}</td><td>{stage.rows?.toLocaleString('zh-CN') ?? '未采集'}</td><td>{formatFederationBytes(stage.bytes)}</td></tr>)}</tbody></table></div>{query.totalLatencyMs !== null && Math.abs(totals.totalMs - query.totalLatencyMs) > .1 && <p className="xray-mismatch" role="alert">阶段合计与样本总耗时不一致，需要核查采集口径。</p>}</section></div>
  </section>;
}
