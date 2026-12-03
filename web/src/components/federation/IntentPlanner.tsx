import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeft, ArrowRight, Check, CheckCircle2, CircleDashed, Database, FileCode2, LoaderCircle, LockKeyhole, Network, ShieldCheck, Sparkles, X } from 'lucide-react';
import type { FederationPlan, FederationPlanDraft } from '../../types';
import { applyIntentHints, changeFederationKind, createFederationDraft, validateFederationDraft, type FederationDraftErrors } from '../../federationPlanner';
import { cx } from '../../utils';
import useModalDialog from '../../useModalDialog';

const examples = [
  '接入 Iceberg REST Catalog 的订单域，只读，要求复核敏感字段。',
  '通过 PostgreSQL FDW 查询订单库，只读，先复核字段映射。',
  '生成 Oracle DBLink 接入方案，读写意图由我后续人工确认。',
];

export default function IntentPlanner({ onClose, onPreview, onSave }: {
  onClose: () => void;
  onPreview: (draft: FederationPlanDraft) => Promise<FederationPlan>;
  onSave: (draft: FederationPlanDraft) => Promise<void>;
}) {
  const dialogRef = useModalDialog();
  const textarea = useRef<HTMLTextAreaElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const [step, setStep] = useState(0);
  const [draft, setDraft] = useState<FederationPlanDraft>(createFederationDraft);
  const [touched, setTouched] = useState<Record<string, boolean>>({});
  const [showErrors, setShowErrors] = useState(false);
  const [plan, setPlan] = useState<FederationPlan | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const errors = useMemo(() => validateFederationDraft(draft), [draft]);
  useEffect(() => { textarea.current?.focus(); }, []);
  useEffect(() => { if (step > 0) heading.current?.focus(); }, [step]);
  const update = <K extends keyof FederationPlanDraft>(key: K, value: FederationPlanDraft[K]) => {
    setDraft((current) => ({ ...current, [key]: value }));
    setPlan(null);
    setError('');
  };
  const touch = (key: string) => setTouched((current) => ({ ...current, [key]: true }));
  const fieldError = (key: keyof FederationDraftErrors) => (showErrors || touched[key]) && errors[key] ? <span className="intent-field-error">{errors[key]}</span> : null;
  const preview = async () => {
    setShowErrors(true);
    if (Object.keys(errors).length) return;
    setLoading(true);
    setError('');
    try {
      setPlan(await onPreview(draft));
      setStep(2);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '方案生成失败，请检查控制面连接。');
    } finally {
      setLoading(false);
    }
  };
  const save = async () => {
    setSaving(true);
    setError('');
    try {
      await onSave(draft);
      setStep(3);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '方案未保存，请重试。');
    } finally {
      setSaving(false);
    }
  };

  return <dialog ref={dialogRef} className="modal-layer intent-planner-layer" aria-modal="true" aria-label="生成连接与联邦接入方案" onCancel={(event) => { event.preventDefault(); onClose(); }}>
    <div className="modal-backdrop" onClick={onClose} />
    <section className="intent-planner">
      <header className="intent-header"><div className="builder-emblem"><Sparkles size={20} /><i /></div><div><span>INTENT / LOCAL PLANNER</span><h2 ref={heading} tabIndex={-1}>生成接入方案</h2></div><button className="modal-close" onClick={onClose} aria-label="关闭接入方案规划器"><X size={18} /></button></header>
      <div className="intent-disclosure"><ShieldCheck size={15} /><span><strong>本地规则规划器</strong>不调用大模型、不发送输入到外部服务，也不会自动创建远端对象。</span></div>
      <div className="builder-steps intent-steps" aria-label="接入方案进度">{['描述目标', '配置边界', '审阅方案'].map((label, index) => <div key={label} className={cx(index === step && 'active', index < step && 'done')} aria-current={index === step ? 'step' : undefined}><span>{index < step ? <Check size={13} /> : index + 1}</span><strong>{label}</strong>{index < 2 && <i />}</div>)}</div>
      <div className="intent-content">
        {step === 0 && <section className="intent-step"><div className="builder-section-heading"><span>01 / INTENT</span><h3>要接入什么，如何使用？</h3><p>规则只读取显式关键词。端点、对象名和权限始终在下一步由你确认。</p></div><label className="intent-prompt-field"><span>接入目标</span><textarea ref={textarea} value={draft.intent} onChange={(event) => update('intent', event.target.value)} onBlur={() => touch('intent')} rows={5} maxLength={1000} placeholder="例如：接入 Glue 中的 Iceberg 订单域，只读，仅映射订单与客户表…" aria-invalid={Boolean((touched.intent || showErrors) && errors.intent)} />{fieldError('intent')}<small>{draft.intent.length} / 1000 · 不会提交给模型</small></label><div className="intent-examples"><span>示例目标</span>{examples.map((example) => <button key={example} onClick={() => update('intent', example)}>{example}<ArrowRight size={13} /></button>)}</div><div className="intent-local-note"><LockKeyhole size={16} /><span>无需在此输入密码。凭证由执行者在目标系统中安全提供。</span></div></section>}
        {step === 1 && <section className="intent-step"><div className="builder-section-heading"><span>02 / CONTRACT</span><h3>确认连接契约</h3><p>以下设置只生成 SQL 模板；访问模式仍需远端角色与本地授权共同落实。</p></div><div className="intent-kind-switch" role="group" aria-label="连接类型"><button className={draft.kind === 'catalog' ? 'active' : undefined} aria-pressed={draft.kind === 'catalog'} onClick={() => setDraft((current) => changeFederationKind(current, 'catalog'))}><Database size={17} /><span><strong>外部 Catalog</strong><small>元数据发现与对象映射</small></span></button><button className={draft.kind === 'fdw' ? 'active' : undefined} aria-pressed={draft.kind === 'fdw'} onClick={() => setDraft((current) => changeFederationKind(current, 'fdw'))}><Network size={17} /><span><strong>FDW / DBLink</strong><small>按需联邦查询</small></span></button></div><div className="intent-form-grid"><label><span>提供方</span><select value={draft.provider} onChange={(event) => update('provider', event.target.value as FederationPlanDraft['provider'])}>{draft.kind === 'catalog' ? <option value="iceberg-rest">Iceberg REST → StarRocks</option> : <><option value="postgres">PostgreSQL FDW</option><option value="oracle">Oracle DBLink</option></>}</select></label><label><span>本地对象名</span><input value={draft.name} onChange={(event) => update('name', event.target.value)} onBlur={() => touch('name')} placeholder="orders_federation" aria-invalid={Boolean((touched.name || showErrors) && errors.name)} />{fieldError('name')}</label><label><span>{draft.provider === 'iceberg-rest' ? 'Catalog Endpoint' : draft.provider === 'postgres' ? 'PostgreSQL Host' : 'Oracle Connect Descriptor'}</span><input value={draft.endpoint} onChange={(event) => update('endpoint', event.target.value)} onBlur={() => touch('endpoint')} placeholder={draft.provider === 'iceberg-rest' ? 'https://iceberg.internal:8181' : draft.provider === 'postgres' ? 'postgres.internal' : 'oracle.internal:1521/ORCLPDB1'} aria-invalid={Boolean((touched.endpoint || showErrors) && errors.endpoint)} />{fieldError('endpoint')}</label><label><span>{draft.provider === 'iceberg-rest' ? 'Warehouse' : '数据库 / 目标 Schema'}</span><input value={draft.database} onChange={(event) => update('database', event.target.value)} onBlur={() => touch('database')} placeholder={draft.provider === 'iceberg-rest' ? 's3://warehouse/lakeview' : 'orders'} aria-invalid={Boolean((touched.database || showErrors) && errors.database)} />{fieldError('database')}</label><label><span>访问意图</span><select value={draft.access} onChange={(event) => update('access', event.target.value as FederationPlanDraft['access'])}><option value="read-only">只读意图</option><option value="read-write">读写意图</option></select></label><label className="intent-checkbox"><input type="checkbox" checked={draft.excludeSensitive} onChange={(event) => update('excludeSensitive', event.target.checked)} /><span><strong>要求敏感字段人工复核</strong><small>不会自动识别或排除字段</small></span></label></div></section>}
        {step === 2 && plan && <section className="intent-step intent-review"><div className="builder-section-heading"><span>03 / REVIEW</span><h3>审阅后再保存</h3><p>保存只写入 LakeView 控制面快照。以下步骤全部保持“待执行”。</p></div><div className="intent-review-grid"><div className="intent-plan-steps">{plan.steps.map((item, index) => <div key={item.id}><span>{index + 1}</span><div><strong>{item.title}</strong><p>{item.detail}</p></div><small>待执行</small></div>)}</div><div className="intent-warnings"><strong><ShieldCheck size={14} />执行边界</strong>{plan.warnings.map((warning) => <p key={warning}>{warning}</p>)}</div></div><div className="intent-sql-heading"><span><FileCode2 size={14} />生成的 SQL 模板</span><small>执行前可返回修改结构化配置</small></div><pre className="intent-sql" tabIndex={0}><code>{plan.sql}</code></pre></section>}
        {step === 3 && <section className="intent-saved" role="status"><span><CheckCircle2 size={32} /></span><h3>待执行方案已保存</h3><p>{draft.name} 已加入“已保存接入方案”。没有连接外部系统，也没有执行 SQL。</p><div><CircleDashed size={15} />下一步：由执行者审阅凭证、对象映射与验证结果。</div><button className="builder-next" onClick={onClose}>查看已保存方案<ArrowRight size={14} /></button></section>}
        {error && <div className="builder-error" role="alert">{error}</div>}
      </div>
      {step < 3 && <footer className="builder-footer intent-footer"><div><ShieldCheck size={14} /><span>预览与保存均不访问远端</span></div><div>{step > 0 && <button className="builder-back" disabled={loading || saving} onClick={() => { setStep((current) => current - 1); setError(''); }}><ArrowLeft size={14} />返回</button>}{step === 0 && <button className="builder-next" disabled={!draft.intent.trim()} onClick={() => { setDraft((current) => applyIntentHints(current)); setStep(1); }}>确认连接契约<ArrowRight size={14} /></button>}{step === 1 && <button className="builder-next" disabled={loading} onClick={() => void preview()}>{loading ? <LoaderCircle className="spin" size={14} /> : <Sparkles size={14} />}{loading ? '正在生成方案' : '生成并审阅方案'}</button>}{step === 2 && <button className="builder-launch" disabled={saving || !plan} onClick={() => void save()}>{saving ? <LoaderCircle className="spin" size={14} /> : <CheckCircle2 size={14} />}{saving ? '正在保存' : '保存待执行方案'}</button>}</div></footer>}
    </section>
  </dialog>;
}
