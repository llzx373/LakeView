import { useEffect, useMemo, useState } from 'react';
import { AlertTriangle, ArrowRight, CheckCircle2, ChevronRight, CircleDashed, Database, FileCode2, Filter, Layers3, Network, Plus, Search, ShieldCheck, Sparkles, Trash2, X } from 'lucide-react';
import type { FederationConnection, FederationPlan, FederationPlanDraft, FederationWorkspace } from '../../types';
import { filterFederationConnections, getFederationCounts, getMappingCounts, type FederationFilter } from '../../federation';
import { cx } from '../../utils';
import { WorkspaceHeading } from '../Pages';
import { FederationStatusBadge, OriginBadge } from './Badges';
import MirrorWorkspace from './MirrorWorkspace';
import QueryXray from './QueryXray';
import IntentPlanner from './IntentPlanner';
import InteropBoundary from './InteropBoundary';

function SavedPlans({ plans, onDelete }: { plans: FederationPlan[]; onDelete: (id: string) => Promise<void> }) {
  const [confirmId, setConfirmId] = useState<string>();
  const [deleting, setDeleting] = useState(false);
  const [error, setError] = useState('');
  const remove = async (id: string) => {
    setDeleting(true);
    setError('');
    try {
      await onDelete(id);
      setConfirmId(undefined);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '方案未删除，请重试。');
    } finally {
      setDeleting(false);
    }
  };
  return <section className="panel saved-federation-plans" id="saved-federation-plans" aria-label="已保存接入方案"><div className="panel-title"><div><span>LOCAL PLAN REGISTRY</span><h2>已保存接入方案</h2></div><span className="saved-plan-count">{plans.length} 待执行</span></div>{error && <div className="saved-plan-error" role="alert">{error}</div>}{plans.length ? <div className="saved-plan-list">{plans.map((plan) => <article key={plan.id} className="saved-plan"><header><div className="saved-plan-icon">{plan.kind === 'catalog' ? <Database size={18} /> : <Network size={18} />}</div><div><span>{plan.provider} · {plan.access === 'read-only' ? '只读意图' : '读写意图'}</span><h3>{plan.name}</h3></div><OriginBadge origin={plan.origin} compact /><span className="saved-plan-status"><CircleDashed size={12} />待执行</span></header><p>{plan.intent}</p><div className="saved-plan-contract"><code>{plan.endpoint}</code><ArrowRight size={13} /><code>{plan.database}</code><span>{new Date(plan.createdAt).toLocaleString('zh-CN', { hour12: false })}</span></div><div className="saved-plan-step-line">{plan.steps.map((step, index) => <span key={step.id}><i>{index + 1}</i>{step.title}<small>待执行</small></span>)}</div><details className="saved-plan-sql"><summary><FileCode2 size={14} />查看 SQL 与执行边界<ChevronRight size={13} /></summary><div><ul>{plan.warnings.map((warning) => <li key={warning}>{warning}</li>)}</ul><pre tabIndex={0}><code>{plan.sql}</code></pre></div></details><footer>{confirmId === plan.id ? <><span>只删除本地方案，不影响外部系统。</span><button className="filter-button" disabled={deleting} onClick={() => setConfirmId(undefined)}>取消</button><button className="danger-action" disabled={deleting} onClick={() => void remove(plan.id)}><Trash2 size={13} />{deleting ? '正在删除' : '确认删除方案'}</button></> : <><span><ShieldCheck size={13} />未执行远端验证</span><button className="filter-button" onClick={() => setConfirmId(plan.id)}><Trash2 size={13} />删除本地方案</button></>}</footer></article>)}</div> : <div className="saved-plan-empty"><FileCode2 size={23} /><div><strong>还没有待执行方案</strong><span>使用“生成接入方案”创建可审阅的连接步骤和 SQL 模板。</span></div></div>}</section>;
}

export default function FederationPage({ workspace, selectedConnectionId, onSelectConnection, onPreviewPlan, onSavePlan, onDeletePlan }: {
  workspace: FederationWorkspace;
  selectedConnectionId?: string;
  onSelectConnection: (id?: string) => void;
  onPreviewPlan: (draft: FederationPlanDraft) => Promise<FederationPlan>;
  onSavePlan: (draft: FederationPlanDraft) => Promise<void>;
  onDeletePlan: (id: string) => Promise<void>;
}) {
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<FederationFilter>('all');
  const [plannerOpen, setPlannerOpen] = useState(false);
  const [xrayOpen, setXrayOpen] = useState(false);
  const counts = getFederationCounts(workspace);
  const visible = useMemo(() => filterFederationConnections(workspace.connections, query, filter), [workspace.connections, query, filter]);
  const selected = workspace.connections.find((connection) => connection.id === selectedConnectionId) ?? workspace.connections[0];
  useEffect(() => {
    if (selected && selected.id !== selectedConnectionId) onSelectConnection(selected.id);
  }, [selected, selectedConnectionId, onSelectConnection]);
  const selectConnection = (connection: FederationConnection) => {
    setXrayOpen(false);
    onSelectConnection(connection.id);
  };
  const summary = [
    { id: 'all' as const, label: '全部连接', value: counts.total, note: `${counts.demos} 个明确标记的演示`, icon: Layers3 },
    { id: 'catalog' as const, label: '外部 Catalog', value: counts.catalogs, note: '元数据关系，不是持续同步', icon: Database },
    { id: 'fdw' as const, label: 'FDW / DBLink', value: counts.fdw, note: '按需查询与执行证据', icon: Network },
    { id: 'issues' as const, label: '需要复核', value: counts.issues, note: '漂移、待映射或错误', icon: AlertTriangle },
  ];

  return <div className="page federation-page">
    <WorkspaceHeading code="FEDERATION CONTROL" title="连接与联邦" description="分清远端定义、本地映射与实际查询，让每一条关系都能抵达证据">
      <div className="federation-heading-contract"><ShieldCheck size={16} /><span><strong>引用 ≠ 查询 ≠ 复制</strong><small>来源与验证状态全程可见</small></span></div>
      <button className="primary-action" onClick={() => setPlannerOpen(true)}><span className="action-orbit"><Sparkles size={17} /></span><span>生成接入方案<small>LOCAL INTENT PLANNER</small></span><Plus size={16} /></button>
    </WorkspaceHeading>
    <section className="federation-summary" aria-label="连接与联邦摘要">{summary.map((item) => { const Icon = item.icon; return <button key={item.id} className={cx('federation-summary-item', filter === item.id && 'active')} aria-pressed={filter === item.id} onClick={() => setFilter(item.id)}><span className="federation-summary-icon"><Icon size={18} /></span><div><span>{item.label}</span><strong>{item.value}</strong><small>{item.note}</small></div></button>; })}<div className="federation-summary-plan"><FileCode2 size={18} /><span>待执行方案</span><strong>{counts.plans}</strong><small>保存不代表远端已创建</small></div></section>
    <div className="federation-truth-banner"><CircleDashed size={15} /><span><strong>证据边界：</strong>DEMO 仅用于交互预览，CONFIG 仅确认项目内定义；没有 RUNTIME 标记的数值都不是实时远端采集。</span></div>
    {workspace.connections.length === 0 ? <section className="panel federation-empty-state federation-unavailable" role="status"><CircleDashed size={30} /><strong>当前控制面未提供连接与联邦数据</strong><p>请使用包含 Federation API 的新版 Go 控制面。页面已保留导航和其他功能，不再因版本不兼容而崩溃。</p></section> : <div className={cx('federation-workspace', xrayOpen && 'xray-active')}>
      <aside className="panel federation-connection-rail" aria-label="连接清单"><div className="connection-rail-heading"><div><span>CONNECTIONS</span><h2>连接清单</h2></div><b>{visible.length} / {counts.total}</b></div><div className="connection-rail-search"><Search size={14} /><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="搜索名称、端点或本地对象" aria-label="搜索连接与联邦对象" />{query && <button onClick={() => setQuery('')} aria-label="清除连接搜索"><X size={13} /></button>}</div><div className="connection-rail-filters" role="group" aria-label="连接类型筛选">{([['all', '全部'], ['catalog', 'Catalog'], ['fdw', 'FDW'], ['issues', '待处理']] as Array<[FederationFilter, string]>).map(([id, label]) => <button key={id} className={filter === id ? 'active' : undefined} aria-pressed={filter === id} onClick={() => setFilter(id)}>{label}</button>)}</div><div className="federation-connection-list">{visible.map((connection) => { const mappingCounts = getMappingCounts(connection.mappings); return <button key={connection.id} className={cx('federation-connection-card', selected?.id === connection.id && 'selected')} aria-pressed={selected?.id === connection.id} onClick={() => selectConnection(connection)}><div className="connection-card-top"><span className={cx('connection-kind-icon', connection.kind)}>{connection.kind === 'catalog' ? <Database size={17} /> : <Network size={17} />}</span><OriginBadge origin={connection.origin} compact /><ChevronRight size={14} /></div><strong>{connection.name}</strong><span className="connection-provider">{connection.provider}</span><div className="connection-card-status"><FederationStatusBadge status={connection.status} /><span>{connection.mappings.length ? `${mappingCounts.synced} 对齐 · ${mappingCounts.attention} 待处理` : '无远端发现结果'}</span></div></button>; })}{!visible.length && <div className="connection-rail-empty"><Filter size={22} /><strong>没有匹配连接</strong><span>调整关键词或类型筛选。</span><button onClick={() => { setQuery(''); setFilter('all'); }}>清除全部筛选</button></div>}</div><footer><CheckCircle2 size={13} /><span>连接定义与运行集群分离</span></footer></aside>
      {selected && (xrayOpen ? <QueryXray connection={selected} onBack={() => setXrayOpen(false)} /> : <MirrorWorkspace key={selected.id} connection={selected} onOpenXray={() => setXrayOpen(true)} />)}
    </div>}
    {selected && <InteropBoundary key={selected.id} connection={selected} />}
    <SavedPlans plans={workspace.plans} onDelete={onDeletePlan} />
    {plannerOpen && <IntentPlanner onClose={() => setPlannerOpen(false)} onPreview={onPreviewPlan} onSave={onSavePlan} />}
  </div>;
}
