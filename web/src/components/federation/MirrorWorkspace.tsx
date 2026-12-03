import { lazy, Suspense, useCallback, useEffect, useState } from 'react';
import { ArrowLeftRight, ArrowRight, Box, Braces, CheckCircle2, CircleDashed, FileClock, Layers3, List, Network, ScanSearch, ShieldCheck } from 'lucide-react';
import type { FederationConnection, FederationMapping } from '../../types';
import { getMappingCounts, getMappingStatusLabel } from '../../federation';
import { cx } from '../../utils';
import { FederationStatusBadge, HealthStatus, OriginBadge } from './Badges';
import { ConnectionAccess } from './ConnectionAccess';
import type { MirrorLayer } from './MirrorScene';

const MirrorScene = lazy(() => import('./MirrorScene'));

const layersFor = (connection: FederationConnection): Array<{ id: MirrorLayer; label: string; icon: typeof ScanSearch }> => connection.kind === 'catalog'
  ? [{ id: 'discovery', label: '发现', icon: ScanSearch }, { id: 'schema', label: 'Schema', icon: Braces }, { id: 'snapshot', label: '快照', icon: FileClock }]
  : [{ id: 'discovery', label: '发现', icon: ScanSearch }, { id: 'schema', label: 'Schema', icon: Braces }, { id: 'access', label: '访问', icon: ShieldCheck }];

function MappingDetails({ mapping }: { mapping?: FederationMapping }) {
  if (!mapping) return null;
  return <section className={cx('mapping-detail', mapping.status)} aria-label={`${mapping.remoteName} 映射差异`} aria-live="polite">
    <div className="mapping-detail-heading"><div><span>SELECTED MAPPING</span><strong>{mapping.remoteName}</strong></div><span className={cx('mapping-status', mapping.status)}>{getMappingStatusLabel(mapping.status)}</span></div>
    <p>{mapping.detail}</p>
    <div className="mapping-type-grid"><div><span>REMOTE TYPE</span><code>{mapping.remoteType}</code></div><ArrowRight size={16} /><div><span>LOCAL TYPE</span><code>{mapping.localType}</code></div></div>
    {(mapping.remoteSnapshot || mapping.localSnapshot) && <div className="mapping-snapshots"><span>REMOTE <code>{mapping.remoteSnapshot ?? '未采集'}</code></span><ArrowLeftRight size={13} /><span>LOCAL <code>{mapping.localSnapshot ?? '未采集'}</code></span></div>}
  </section>;
}

function MappingTable({ mappings, selectedId, onSelect }: { mappings: FederationMapping[]; selectedId?: string; onSelect: (id: string) => void }) {
  return <div className="federation-mapping-table-wrap"><table className="federation-mapping-table" aria-label="远端与本地对象映射表"><thead><tr><th>远端对象</th><th>本地映射</th><th>状态</th></tr></thead><tbody>{mappings.map((mapping) => <tr key={mapping.id} className={selectedId === mapping.id ? 'selected' : undefined}>
    <td data-label="远端对象"><button className="mapping-row-select" aria-pressed={selectedId === mapping.id} onClick={() => onSelect(mapping.id)}><span className="mapping-object-icon remote"><Box size={14} /></span><span><strong>{mapping.remoteName}</strong><small>{mapping.remoteType}</small></span></button></td>
    <td data-label="本地映射"><span className="mapping-local-name">{mapping.localName}</span></td>
    <td data-label="状态"><span className={cx('mapping-status', mapping.status)}>{getMappingStatusLabel(mapping.status)}</span></td>
  </tr>)}</tbody></table></div>;
}

export default function MirrorWorkspace({ connection, onOpenXray }: { connection: FederationConnection; onOpenXray: () => void }) {
  const [layer, setLayer] = useState<MirrorLayer>('discovery');
  const [view, setView] = useState<'scene' | 'list'>('scene');
  const [selectedMappingId, setSelectedMappingId] = useState<string | undefined>();
  useEffect(() => {
    const initial = connection.mappings.find((mapping) => mapping.status === 'drifted' || mapping.status === 'error') ?? connection.mappings.find((mapping) => mapping.status === 'pending') ?? connection.mappings[0];
    setSelectedMappingId(initial?.id);
    setLayer('discovery');
    setView('scene');
  }, [connection.id]);
  const selectedMapping = connection.mappings.find((mapping) => mapping.id === selectedMappingId);
  const selectMapping = useCallback((id: string) => setSelectedMappingId(id), []);
  const counts = getMappingCounts(connection.mappings);
  const layers = layersFor(connection);

  return <>
    <section className="panel mirror-panel" aria-label={`${connection.name} Mirror 工作区`}>
      <header className="mirror-header"><div><span>MIRROR / 双界镜像</span><h2>{connection.name}</h2></div><OriginBadge origin={connection.origin} compact /></header>
      <div className="mirror-toolbar"><div className="mirror-layer-tabs" role="group" aria-label="同步膜层">{layers.map((item) => { const Icon = item.icon; return <button key={item.id} className={layer === item.id ? 'active' : undefined} aria-pressed={layer === item.id} onClick={() => setLayer(item.id)}><Icon size={14} />{item.label}</button>; })}</div><div className="federation-view-switch" role="group" aria-label="映射展示方式"><button className={view === 'scene' ? 'active' : undefined} aria-pressed={view === 'scene'} onClick={() => setView('scene')}><Layers3 size={14} />空间</button><button className={view === 'list' ? 'active' : undefined} aria-pressed={view === 'list'} onClick={() => setView('list')}><List size={14} />清单</button></div></div>
      {connection.mappings.length ? <>
        {view === 'scene' ? <Suspense fallback={<div className="mirror-scene-loading" role="status">正在载入双界场景…</div>}><MirrorScene connection={connection} selectedMappingId={selectedMappingId} layer={layer} onSelectMapping={selectMapping} /></Suspense> : <div className="mapping-flow-list" aria-label="二维对象映射清单">{connection.mappings.map((mapping) => <button key={mapping.id} className={cx('mapping-flow-row', selectedMappingId === mapping.id && 'selected')} aria-pressed={selectedMappingId === mapping.id} onClick={() => selectMapping(mapping.id)}><span><Box size={14} />{mapping.remoteName}</span><i className={mapping.status}><ArrowLeftRight size={15} /></i><span>{mapping.localName}</span><b className={cx('mapping-status', mapping.status)}>{getMappingStatusLabel(mapping.status)}</b></button>)}</div>}
        <div className="mirror-evidence-strip"><span><i className="remote" />远端定义</span><span><i className="local" />本地映射</span><span><i className="synced" />实线：已对齐</span><span><i className="drifted" />虚线：需复核</span><b>{counts.synced} 对齐 · {counts.attention} 待处理</b></div>
        {view === 'scene' && <MappingTable mappings={connection.mappings} selectedId={selectedMappingId} onSelect={selectMapping} />}
        <MappingDetails mapping={selectedMapping} />
      </> : <div className="federation-empty-state"><CircleDashed size={30} /><strong>尚未获取远端对象</strong><p>当前只有部署定义。执行目录发现后，才能展示可核查的远端/本地映射。</p><span>未采集不是空目录，也不会被显示为成功。</span></div>}
    </section>
    <aside className="panel federation-inspector" aria-label={`${connection.name} 连接检查器`}>
      <div className="federation-inspector-top"><span>CONNECTION INSPECTOR</span><FederationStatusBadge status={connection.status} /></div>
      <OriginBadge origin={connection.origin} />
      <p className="federation-connection-description">{connection.description}</p>
      <section className="federation-health-section"><div className="inspector-section-title"><span>健康平面</span><small>状态不可互相替代</small></div><div className="federation-health-list">{connection.health.map((health) => <details key={health.id}><summary><span>{health.label}</span><HealthStatus status={health.status} /></summary><p>{health.detail}</p><OriginBadge origin={health.origin} compact /></details>)}</div></section>
      <section className="federation-definition-section"><div className="inspector-section-title"><span>定义与访问边界</span><ShieldCheck size={14} /></div><dl><div><dt>提供方</dt><dd>{connection.provider}</dd></div><div><dt>远端端点</dt><dd><code>{connection.endpoint}</code></dd></div><div><dt>本地对象</dt><dd><code>{connection.localName}</code></dd></div><div><dt>访问模式</dt><dd>{connection.access === 'read-only' ? '只读意图' : connection.access === 'read-write' ? '读写意图' : '未验证'}</dd></div><div><dt>负责人</dt><dd>{connection.owner}</dd></div><div><dt>范围</dt><dd>{connection.syncScope}</dd></div></dl><div className="federation-capabilities">{connection.capabilities.map((capability) => <span key={capability}><CheckCircle2 size={11} />{capability}</span>)}</div></section>
      <ConnectionAccess connection={connection} />
      <div className="federation-inspector-actions">{connection.kind === 'catalog' ? <button className="secondary-action" disabled={!connection.mappings.length} onClick={() => { setLayer('snapshot'); setView('scene'); }}><FileClock size={14} />查看快照对齐</button> : <button className="secondary-action" disabled={!connection.query} onClick={onOpenXray}><Network size={14} />{connection.query ? '打开 X-Ray 查询透视' : '未采集查询证据'}</button>}<small>{connection.origin === 'demo' ? '演示状态不会触发外部请求。' : '配置状态需要真实执行结果才能转为已验证。'}</small></div>
    </aside>
  </>;
}
