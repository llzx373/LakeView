import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeft, ArrowRight, ArrowUpRight, Check, CheckCircle2, Circle, Code2, Database, Layers3, LoaderCircle, Radio, ShieldCheck, Sparkles, Waves, X, Zap } from 'lucide-react';
import type { PipelineDraft } from '../types';
import { cx } from '../utils';
import useModalDialog from '../useModalDialog';
import { getPipelineNameError } from '../pipelineValidation';

const sources = [
  { id: 'PostgreSQL', icon: Database, color: '#6aaeff', description: 'Logical Replication / WAL', tag: 'CDC' },
  { id: 'Kafka', icon: Radio, color: '#b49aff', description: 'Distributed event streaming', tag: 'STREAM' },
  { id: 'MySQL', icon: Database, color: '#73efcf', description: 'Binlog incremental capture', tag: 'CDC' },
  { id: 'Oracle', icon: Database, color: '#ffaf82', description: 'LogMiner change capture', tag: 'CDC' },
];
const targets = [
  { id: 'Iceberg', icon: Layers3, description: '开放湖仓 · ACID · 时间旅行', color: '#73efcf' },
  { id: 'StarRocks', icon: Zap, description: '实时分析 · 高并发查询', color: '#9ba8ff' },
];

export default function PipelineBuilder({ onClose, onSubmit }: { onClose: () => void; onSubmit: (draft: PipelineDraft) => Promise<void> }) {
  const [step, setStep] = useState(1);
  const [draft, setDraft] = useState<PipelineDraft>({ name: '交易订单实时入湖', source: 'PostgreSQL', target: 'Iceberg', parallelism: 8, checkpoint: '10s' });
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const nameInputRef = useRef<HTMLInputElement>(null);
  const dialogRef = useModalDialog();
  useEffect(() => {
    const handler = (event: KeyboardEvent) => { if (event.key === 'Escape' && !submitting) onClose(); };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [onClose, submitting]);
  useEffect(() => {
    if (step === 2 && error) nameInputRef.current?.focus();
  }, [error, step]);
  const yaml = useMemo(() => `apiVersion: lakeview.io/v1\nkind: RealtimePipeline\nmetadata:\n  name: ${draft.name.trim().toLowerCase().replaceAll(/[^a-z0-9\u4e00-\u9fa5]+/g, '-') || 'untitled'}\nspec:\n  source:\n    connector: ${draft.source.toLowerCase()}-cdc\n    mode: incremental\n  compute:\n    engine: flink:2.3.0\n    parallelism: ${draft.parallelism}\n    semantics: exactly-once\n  sink:\n    engine: ${draft.target.toLowerCase()}\n    format: ${draft.target === 'Iceberg' ? 'iceberg-v2 / parquet' : 'primary-key'}\n  checkpoint: ${draft.checkpoint}`, [draft]);
  const launch = async () => {
    const nameError = getPipelineNameError(draft.name);
    if (nameError) { setError(nameError); setStep(2); return; }
    setSubmitting(true); setError('');
    try { await onSubmit(draft); } catch (reason) { setError(reason instanceof Error ? reason.message : '创建失败，请检查 Go 控制面连接'); setSubmitting(false); }
  };
  return <dialog ref={dialogRef} className="modal-layer builder-layer" aria-modal="true" aria-label="创建同步链路" onCancel={(event) => { event.preventDefault(); if (!submitting) onClose(); }}>
    <div className="modal-backdrop" onClick={() => { if (!submitting) onClose(); }} />
    <section className="pipeline-builder">
      <div className="builder-ambient" />
      <header className="builder-header"><div className="builder-emblem"><GitBranchIcon /><i /></div><div><span>PIPELINE FABRICATOR</span><h2>创建同步链路</h2></div><button className="modal-close" onClick={onClose} disabled={submitting} aria-label="关闭链路创建"><X size={18} /></button></header>
      <div className="builder-steps">{[['01', '选择数据源'], ['02', '定义数据通路'], ['03', '检查并创建']].map(([number, label], index) => <div key={number} className={cx(step === index + 1 && 'active', step > index + 1 && 'done')}><span>{step > index + 1 ? <Check size={13} /> : number}</span><strong>{label}</strong>{index < 2 && <i />}</div>)}</div>
      <div className="builder-content">
        {step === 1 && <div className="builder-step-content"><div className="builder-section-heading"><span>SOURCE SELECTION</span><h3>数据从哪里出发？</h3><p>选择业务数据源，LakeView 将自动发现结构与增量捕获能力。</p></div><div className="source-choice-grid">{sources.map((source) => { const Icon = source.icon; return <button key={source.id} className={cx('source-choice', draft.source === source.id && 'selected')} onClick={() => setDraft({ ...draft, source: source.id })} style={{ '--choice-color': source.color } as React.CSSProperties}><span className="choice-radio">{draft.source === source.id ? <Check size={13} /> : <Circle size={12} />}</span><span className="source-choice-icon"><Icon size={24} /></span><strong>{source.id}</strong><p>{source.description}</p><span className="choice-tag">{source.tag}</span><div className="choice-scan" /></button>; })}</div><div className="discovery-note"><span className="discovery-pulse"><Radio size={16} /></span><div><strong>智能发现已就绪</strong><p>连接参数将在安全凭证面板中配置，本演示不会保存任何密码。</p></div><ShieldCheck size={18} /></div></div>}
        {step === 2 && <div className="builder-step-content"><div className="builder-section-heading"><span>ROUTE DEFINITION</span><h3>定义数据的目的地与形态</h3><p>声明式配置默认请求 Flink Exactly-once 语义；端到端语义需要运行证据验证。</p></div><label className="field-label">链路名称<input ref={nameInputRef} value={draft.name} aria-invalid={Boolean(error)} aria-describedby={error ? 'pipeline-name-error' : undefined} onChange={(e) => { setDraft({ ...draft, name: e.target.value }); if (error) setError(''); }} placeholder="例如：交易订单实时入湖" autoFocus />{error && <span className="field-error" id="pipeline-name-error" role="alert">{error}</span>}</label><div className="field-label">目标引擎<div className="target-choice-grid">{targets.map((target) => { const Icon = target.icon; return <button key={target.id} className={cx('target-choice', draft.target === target.id && 'selected')} onClick={() => setDraft({ ...draft, target: target.id })}><span style={{ color: target.color }}><Icon size={20} /></span><div><strong>{target.id}</strong><small>{target.description}</small></div><span className="choice-radio">{draft.target === target.id ? <Check size={13} /> : <Circle size={12} />}</span></button>; })}</div></div><div className="config-row"><label className="field-label">并行度 <span className="field-value">{draft.parallelism} SLOTS</span><div className="range-wrap"><input type="range" min="1" max="16" step="1" value={draft.parallelism} onChange={(e) => setDraft({ ...draft, parallelism: Number(e.target.value) })} style={{ '--range-progress': `${(draft.parallelism - 1) / 15 * 100}%` } as React.CSSProperties} /><div><span>1</span><span>4</span><span>8</span><span>12</span><span>16</span></div></div></label><label className="field-label">Checkpoint 间隔<select value={draft.checkpoint} onChange={(e) => setDraft({ ...draft, checkpoint: e.target.value })}><option value="5s">5 秒 · 低延迟</option><option value="10s">10 秒 · 推荐</option><option value="30s">30 秒 · 高吞吐</option><option value="60s">60 秒 · 大批量</option></select></label></div><div className="route-preview"><span><Database size={16} />{draft.source}</span><i><b /><b /><b /></i><span><Waves size={16} />Flink<small>EXACTLY ONCE</small></span><i><b /><b /><b /></i><span>{draft.target === 'Iceberg' ? <Layers3 size={16} /> : <Zap size={16} />}{draft.target}</span></div></div>}
        {step === 3 && <div className="builder-step-content review-step"><div className="builder-section-heading"><span>FINAL CALIBRATION</span><h3>确认配置并创建链路</h3><p>确认声明式配置。创建后可在链路矩阵中暂停或恢复。</p></div><div className="review-layout"><div className="code-preview"><div><span><Code2 size={13} />pipeline.yaml</span><small>DECLARATIVE SPEC</small></div><pre>{yaml}</pre></div><div className="review-checklist"><strong>声明式配置检查（未执行）</strong>{['数据源连接声明就绪', 'Flink 并行度声明可用', `${draft.target} Sink 声明就绪`, 'Exactly-once 为配置意图（未验证）', '遥测绑定为声明（未执行）'].map((item) => <div key={item}><CheckCircle2 size={15} /><span>{item}</span><small>声明</small></div>)}<div className="review-score"><Sparkles size={20} /><span>配置检查<strong>未执行</strong></span></div></div></div></div>}
        {error && step !== 2 && <div className="builder-error" role="alert">{error}</div>}
      </div>
      <footer className="builder-footer"><div><ShieldCheck size={13} />定义与差异可审计 · 回滚需审批与证据<small className="builder-evidence-note">创建后可在「数据链路 · 部署版本」查看版本、配置差异与回滚证据；创建不等于部署，回滚需要审批与证据。</small></div><div>{step > 1 && <button className="builder-back" onClick={() => setStep(step - 1)} disabled={submitting}><ArrowLeft size={14} />上一步</button>}{step < 3 ? <button className="builder-next" onClick={() => { if (step === 2) { const nameError = getPipelineNameError(draft.name); if (nameError) { setError(nameError); return; } } setError(''); setStep(step + 1); }}>继续<ArrowRight size={15} /></button> : <button className="builder-launch" onClick={() => void launch()} disabled={submitting}>{submitting ? <LoaderCircle size={16} className="spin" /> : <Sparkles size={16} />}<span>{submitting ? '正在创建链路…' : '创建链路'}</span>{!submitting && <ArrowUpRight size={15} />}</button>}</div></footer>
    </section>
  </dialog>;
}

function GitBranchIcon() { return <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="1.5"><circle cx="6" cy="5" r="2" /><circle cx="6" cy="19" r="2" /><circle cx="18" cy="8" r="2" /><path d="M6 7v10M8 12h6a4 4 0 0 0 4-4" /></svg>; }
