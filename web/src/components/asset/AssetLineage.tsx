import { useId, useMemo, useState } from 'react';
import { ExternalLink, GitBranch, Info, List, LockKeyhole, Network, RefreshCw } from 'lucide-react';
import type {
  DataState,
  EvidenceMeta,
  ImpactAnalysis,
  ImpactConsumer,
  LineageEdge,
  LineageGraph,
  LineageGraphQuery,
  LineageNode,
} from '../../types';
import { cx } from '../../utils';
import { formatObservedAt } from '../../evidence';
import {
  LINEAGE_DEPTH_MAX,
  LINEAGE_DEPTH_MIN,
  LINEAGE_DIRECTIONS,
  LINEAGE_KIND_ORDER,
  buildLineageEdgeRows,
  buildLineageNodeRows,
  computeLineageRanks,
  describeLineageDirection,
  describeLineageDistance,
  describeLineageKind,
  describeLineageLevel,
  describeLineageProducer,
  describeLineageUnsupportedKind,
  findLineageEdgesForNode,
  findLineageNode,
  groupLineageNodes,
  isMaskedLineageNode,
  lineageAriaSummary,
  lineageEdgeKey,
  lineageNodeLabel,
  normalizeLineageQuery,
  summarizeImpact,
  summarizeMaskedNodes,
  trimLineageGraph,
} from '../../lineageGraph';
import type { LineageEdgeRow, LineageNodeRank, LineageNodeRow } from '../../lineageGraph';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

interface AssetLineageProps {
  assetName: string;
  assetId: string;
  columns: string[];
  query: LineageGraphQuery;
  onQueryChange: (next: LineageGraphQuery) => void;
  graph: LineageGraph | null;
  graphState: DataState;
  graphReason: string;
  graphEvidence?: EvidenceMeta | null;
  onRetryGraph?: () => void;
  impact: ImpactAnalysis | null;
  impactState: DataState;
  impactReason: string;
  impactEvidence?: EvidenceMeta | null;
  onRetryImpact?: () => void;
}

type LineageSelection = { type: 'node'; id: string } | { type: 'edge'; key: string } | null;

function BlockEvidence({ evidence, summary }: { evidence?: EvidenceMeta | null; summary: string }) {
  if (!evidence) return <span className="asset-missing">未采集</span>;
  return (
    <div className="asset-block-evidence">
      <EvidenceBadge evidence={evidence} compact={false} />
      <small className="asset-evidence-source">{evidence.source?.trim() || '来源未标注'}</small>
      <EvidenceDetail evidence={evidence} summary={summary} />
    </div>
  );
}

function LineageState({ state, reason, evidence, title, retryLabel, onRetry }: {
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  title: string;
  retryLabel: string;
  onRetry?: () => void;
}) {
  return (
    <div className="asset-lineage-state">
      <DataStatePanel state={state} title={title} reason={reason} />
      {evidence && <EvidenceDetail evidence={evidence} summary={`${title}检索证据`} />}
      {onRetry && <button type="button" className="secondary-action" onClick={onRetry}><RefreshCw size={14} aria-hidden="true" />{retryLabel}</button>}
    </div>
  );
}

function truncateSvgText(value: string, maxLength: number): string {
  return value.length > maxLength ? `${value.slice(0, Math.max(1, maxLength - 1))}…` : value;
}

function nodeMeta(node: LineageNode): string {
  const parts = [describeLineageKind(node.kind).short];
  if (node.column) parts.push(`列级 ${node.column}`);
  if (node.external) parts.push('外部系统 · 未接入');
  if (isMaskedLineageNode(node)) parts.push(`权限受限 · 隐藏 ${node.hiddenChildren}`);
  return parts.join(' · ');
}

const NODE_WIDTH = 168;
const NODE_HEIGHT = 46;
const COLUMN_GAP = 200;
const ROW_GAP = 70;

interface SvgLayoutNode {
  node: LineageNode;
  x: number;
  y: number;
  rank: number;
}

interface SvgLayoutEdge {
  edge: LineageEdge;
  key: string;
  path: string;
}

interface SvgLayout {
  width: number;
  height: number;
  nodes: SvgLayoutNode[];
  edges: SvgLayoutEdge[];
}

/** 轻量分层布局：x 轴按 rank 展开，y 轴按同层顺序排列；不在图形上做三维或物理模拟。 */
function buildSvgLayout(graph: LineageGraph, ranks: Record<string, LineageNodeRank>): SvgLayout {
  if (!graph.nodes.length) return { width: 660, height: 260, nodes: [], edges: [] };
  const groups = new Map<number, LineageNode[]>();
  for (const node of graph.nodes) {
    const rank = ranks[node.id]?.rank ?? 0;
    const bucket = groups.get(rank);
    if (bucket) bucket.push(node);
    else groups.set(rank, [node]);
  }
  const rankKeys = [...groups.keys()].sort((left, right) => left - right);
  const minRank = rankKeys[0] ?? 0;
  const maxCount = Math.max(1, ...rankKeys.map((rank) => groups.get(rank)?.length ?? 0));
  const layoutNodes: SvgLayoutNode[] = [];
  const positions = new Map<string, SvgLayoutNode>();
  for (const rank of rankKeys) {
    const list = [...(groups.get(rank) ?? [])].sort((left, right) => {
      const leftKind = LINEAGE_KIND_ORDER.indexOf(left.kind);
      const rightKind = LINEAGE_KIND_ORDER.indexOf(right.kind);
      if (leftKind !== rightKind) return leftKind - rightKind;
      return lineageNodeLabel(left).localeCompare(lineageNodeLabel(right), 'zh-CN');
    });
    const offset = ((maxCount - list.length) * ROW_GAP) / 2;
    list.forEach((node, index) => {
      const layout: SvgLayoutNode = {
        node,
        x: 90 + (rank - minRank) * COLUMN_GAP,
        y: 70 + offset + index * ROW_GAP,
        rank,
      };
      layoutNodes.push(layout);
      positions.set(node.id, layout);
    });
  }
  const layoutEdges: SvgLayoutEdge[] = [];
  for (const edge of graph.edges) {
    const from = positions.get(edge.fromNodeId);
    const to = positions.get(edge.toNodeId);
    if (!from || !to) continue;
    const fromCenterY = from.y + NODE_HEIGHT / 2;
    const toCenterY = to.y + NODE_HEIGHT / 2;
    let path = '';
    if (from.x === to.x) {
      const centerX = from.x + NODE_WIDTH / 2;
      const startY = from.y < to.y ? from.y + NODE_HEIGHT : from.y;
      const endY = from.y < to.y ? to.y : to.y + NODE_HEIGHT;
      path = `M ${centerX} ${startY} C ${centerX} ${(startY + endY) / 2}, ${centerX} ${(startY + endY) / 2}, ${centerX} ${endY}`;
    } else if (to.x > from.x) {
      const startX = from.x + NODE_WIDTH;
      const midX = (startX + to.x) / 2;
      path = `M ${startX} ${fromCenterY} C ${midX} ${fromCenterY}, ${midX} ${toCenterY}, ${to.x} ${toCenterY}`;
    } else {
      const startX = from.x;
      const endX = to.x + NODE_WIDTH;
      const midX = (startX + endX) / 2;
      path = `M ${startX} ${fromCenterY} C ${midX} ${fromCenterY}, ${midX} ${toCenterY}, ${endX} ${toCenterY}`;
    }
    layoutEdges.push({ edge, key: lineageEdgeKey(edge), path });
  }
  const maxRank = rankKeys[rankKeys.length - 1] ?? 0;
  return {
    width: Math.max(660, 90 + (maxRank - minRank) * COLUMN_GAP + NODE_WIDTH + 60),
    height: Math.max(260, 70 + maxCount * ROW_GAP + 40),
    nodes: layoutNodes,
    edges: layoutEdges,
  };
}

function GraphCanvas({ graph, layout, markerId, ariaSummary, selection, onSelectNode, onSelectEdge }: {
  graph: LineageGraph;
  layout: SvgLayout;
  markerId: string;
  ariaSummary: string;
  selection: LineageSelection;
  onSelectNode: (nodeId: string) => void;
  onSelectEdge: (key: string) => void;
}) {
  return (
    <div className="asset-lineage-graph-scroll" role="region" aria-label="血缘关系图容器（紧凑屏可横向滚动）" tabIndex={0}>
      <svg
        className="asset-lineage-svg"
        role="img"
        aria-label={ariaSummary}
        width={layout.width}
        height={layout.height}
        viewBox={`0 0 ${layout.width} ${layout.height}`}
        xmlns="http://www.w3.org/2000/svg"
      >
        <title>{ariaSummary}</title>
        <desc>{ariaSummary}</desc>
        <defs>
          <marker id={markerId} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" className="asset-lineage-arrow-head" />
          </marker>
        </defs>
        {layout.edges.map(({ edge, key, path }) => {
          const selected = selection?.type === 'edge' && selection.key === key;
          return (
            <g
              key={key}
              className={cx('asset-lineage-edge-group', edge.level === 'column' && 'column', selected && 'selected')}
              onClick={(event) => {
                event.stopPropagation();
                onSelectEdge(key);
              }}
            >
              <title>{`${lineageNodeLabel(findLineageNode(graph, edge.fromNodeId))} → ${lineageNodeLabel(findLineageNode(graph, edge.toNodeId))} · ${describeLineageProducer(edge.producedBy)}`}</title>
              <path d={path} className="asset-lineage-edge-hit" />
              <path d={path} className="asset-lineage-edge-line" markerEnd={`url(#${markerId})`} />
            </g>
          );
        })}
        {layout.nodes.map(({ node, x, y }) => {
          const masked = isMaskedLineageNode(node);
          const selected = selection?.type === 'node' && selection.id === node.id;
          return (
            <g
              key={node.id}
              className={cx(
                'asset-lineage-node',
                `tone-${describeLineageKind(node.kind).tone}`,
                masked && 'masked',
                node.external && 'external',
                node.id === graph.root.nodeId && 'root',
                selected && 'selected',
              )}
              onClick={(event) => {
                event.stopPropagation();
                onSelectNode(node.id);
              }}
            >
              <title>{masked ? `权限受限节点 · ${node.maskReason ?? '无权限查看该数据域'}` : `${lineageNodeLabel(node)} · ${nodeMeta(node)}`}</title>
              <rect x={x} y={y} width={NODE_WIDTH} height={NODE_HEIGHT} rx={8} />
              <text x={x + 12} y={y + 19} className="asset-lineage-node-name">
                {masked ? '权限受限节点' : truncateSvgText(lineageNodeLabel(node), 18)}
              </text>
              <text x={x + 12} y={y + 35} className="asset-lineage-node-meta">
                {masked ? `隐藏下游 ${node.hiddenChildren} 个` : truncateSvgText(nodeMeta(node), 20)}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

function NodeList({ rows, onSelectNode, onSelectEdge }: {
  rows: LineageNodeRow[];
  onSelectNode: (nodeId: string) => void;
  onSelectEdge: (key: string) => void;
}) {
  if (!rows.length) return <DataStatePanel state="empty" title="等价节点清单" reason="已采集，但当前范围内没有节点。" />;
  return (
    <div className="asset-lineage-table-scroll" role="region" aria-label="等价血缘节点清单容器" tabIndex={0}>
      <table className="asset-lineage-table">
        <caption>等价节点清单：类型、名称、方向、距离、最后活动与产生关系的执行证据；键盘用户可在此完成同样的查看任务。</caption>
        <thead>
          <tr>
            <th scope="col">类型</th>
            <th scope="col">名称</th>
            <th scope="col">方向</th>
            <th scope="col">距离</th>
            <th scope="col">最后活动</th>
            <th scope="col">产生关系的执行证据</th>
            <th scope="col">查看</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.id} className={cx(row.masked && 'masked', row.external && 'external')}>
              <td>{row.kindLabel}</td>
              <td>
                <div className="asset-lineage-name-cell">
                  <strong>{row.name}</strong>
                  {row.masked && <span className="asset-lineage-pill masked"><LockKeyhole size={11} aria-hidden="true" />权限受限</span>}
                  {row.external && <span className="asset-lineage-pill external"><ExternalLink size={11} aria-hidden="true" />外部系统 · 未接入采集</span>}
                  <EvidenceBadge evidence={row.evidence} />
                </div>
                {row.masked && (
                  <small className="asset-lineage-masked-reason">{row.node.maskReason || '无权限查看该数据域'} · 隐藏下游 {row.node.hiddenChildren} 个</small>
                )}
              </td>
              <td>{row.directionLabel}</td>
              <td>{row.distanceLabel}</td>
              <td>{row.lastActivityLabel}</td>
              <td>
                <span className="asset-lineage-execution">{row.executionLabel}</span>
                {row.executionEdgeKey && (
                  <button
                    type="button"
                    className="asset-lineage-row-action"
                    onClick={() => {
                      const key = row.executionEdgeKey;
                      if (key) onSelectEdge(key);
                    }}
                  >查看执行证据</button>
                )}
              </td>
              <td><button type="button" className="asset-lineage-row-action" onClick={() => onSelectNode(row.id)}>查看节点</button></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function EdgeList({ rows, onSelectEdge }: { rows: LineageEdgeRow[]; onSelectEdge: (key: string) => void }) {
  if (!rows.length) return <DataStatePanel state="empty" title="等价边清单" reason="当前范围内没有已采集的血缘边。" />;
  return (
    <div className="asset-lineage-table-scroll" role="region" aria-label="等价血缘边清单容器" tabIndex={0}>
      <table className="asset-lineage-table">
        <caption>等价边清单：起点、终点、层级、产生方式、执行 ID 与 SQL 摘要；与上方图形表达同一组关系。</caption>
        <thead>
          <tr>
            <th scope="col">起点</th>
            <th scope="col">终点</th>
            <th scope="col">层级</th>
            <th scope="col">产生方式</th>
            <th scope="col">执行 ID</th>
            <th scope="col">SQL 摘要</th>
            <th scope="col">最近发现</th>
            <th scope="col">查看</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.key} className={cx(row.redacted && 'masked')}>
              <td>{row.fromLabel}</td>
              <td>{row.toLabel}</td>
              <td>{row.levelLabel}</td>
              <td>{row.producerLabel}</td>
              <td><code>{row.producerId || '未登记'}</code></td>
              <td>{row.sqlSummary}</td>
              <td>{row.lastSeenLabel}</td>
              <td><button type="button" className="asset-lineage-row-action" onClick={() => onSelectEdge(row.key)}>查看 SQL</button></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function DetailFacts({ facts }: { facts: Array<[string, React.ReactNode]> }) {
  return (
    <dl className="asset-facts asset-lineage-facts">
      {facts.map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value || <span className="asset-missing">未采集</span>}</dd>
        </div>
      ))}
    </dl>
  );
}

function LineageDetail({ graph, selection, onSelectEdge, onClear }: {
  graph: LineageGraph;
  selection: LineageSelection;
  onSelectEdge: (key: string) => void;
  onClear: () => void;
}) {
  const selectedNode = selection?.type === 'node' ? findLineageNode(graph, selection.id) : null;
  const selectedEdge = selection?.type === 'edge' ? graph.edges.find((edge) => lineageEdgeKey(edge) === selection.key) ?? null : null;
  if (!selectedNode && !selectedEdge) {
    return (
      <section className="asset-block asset-lineage-detail" aria-label="节点与边详情" aria-live="polite">
        <header className="asset-block-head">
          <h2><Info size={15} aria-hidden="true" />执行证据</h2>
        </header>
        <p className="asset-lineage-hint">选择图中的节点或边，或使用上方等价清单中的「查看节点 / 查看执行证据」按钮，查看产生该关系的 SQL、Pipeline ID 与 Query ID。</p>
      </section>
    );
  }
  if (selectedNode) {
    const masked = isMaskedLineageNode(selectedNode);
    const related = findLineageEdgesForNode(graph, selectedNode.id);
    return (
      <section className="asset-block asset-lineage-detail" aria-label="节点详情" aria-live="polite">
        <header className="asset-block-head">
          <h2>{masked ? '权限受限节点' : `节点详情 · ${lineageNodeLabel(selectedNode)}`}</h2>
          <div className="asset-block-evidence">
            <BlockEvidence evidence={selectedNode.evidence} summary="节点证据" />
            <button type="button" className="asset-lineage-row-action" onClick={onClear}>清除选择</button>
          </div>
        </header>
        <DetailFacts facts={[
          ['节点 ID', <code key="id">{selectedNode.id}</code>],
          ['类型', describeLineageKind(selectedNode.kind).label],
          ['命名空间', masked ? '权限受限' : selectedNode.namespace],
          ['Owner', masked ? '权限受限' : selectedNode.owner],
          ['可见性', masked ? `权限受限 · ${selectedNode.maskReason || '未提供原因'}` : '可见'],
          ['隐藏下游', masked ? `${selectedNode.hiddenChildren} 个` : '不适用'],
          ['最后活动', selectedNode.lastActivityAt ? formatObservedAt(selectedNode.lastActivityAt) : selectedNode.external ? '未采集 · 外部系统' : '未采集'],
          ['最后写入任务', masked ? '权限受限' : selectedNode.lastWriteTask],
          ['最后读取查询', masked ? '权限受限' : selectedNode.lastReadQuery],
          ['外部系统', selectedNode.external ? '外部系统 · 未接入采集' : '否'],
          ['敏感标签', masked ? '权限受限' : selectedNode.sensitiveTags.length ? selectedNode.sensitiveTags.join('、') : '未采集'],
        ]} />
        {masked && (
          <DataStatePanel
            state="permission-denied"
            title="权限受限节点"
            reason={`${selectedNode.maskReason || '无权限查看该数据域'} · 隐藏下游 ${selectedNode.hiddenChildren} 个；具体名称、Owner 与下游明细不可见。`}
          />
        )}
        {!masked && (
          <div className="asset-lineage-related">
            <h3>相关血缘边</h3>
            {related.incoming.length === 0 && related.outgoing.length === 0 && <p className="asset-lineage-hint">没有已采集的上下游关系。</p>}
            <ul>
              {related.incoming.map((edge) => (
                <li key={`in-${lineageEdgeKey(edge)}`}>
                  <span>上游</span>
                  <button type="button" className="asset-lineage-row-action" onClick={() => onSelectEdge(lineageEdgeKey(edge))}>
                    {lineageNodeLabel(findLineageNode(graph, edge.fromNodeId))} → {lineageNodeLabel(findLineageNode(graph, edge.toNodeId))} · {describeLineageProducer(edge.producedBy)}
                  </button>
                </li>
              ))}
              {related.outgoing.map((edge) => (
                <li key={`out-${lineageEdgeKey(edge)}`}>
                  <span>下游</span>
                  <button type="button" className="asset-lineage-row-action" onClick={() => onSelectEdge(lineageEdgeKey(edge))}>
                    {lineageNodeLabel(findLineageNode(graph, edge.fromNodeId))} → {lineageNodeLabel(findLineageNode(graph, edge.toNodeId))} · {describeLineageProducer(edge.producedBy)}
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}
      </section>
    );
  }
  const edge = selectedEdge as LineageEdge;
  const from = findLineageNode(graph, edge.fromNodeId);
  const to = findLineageNode(graph, edge.toNodeId);
  const maskedTarget = Boolean(to && isMaskedLineageNode(to));
  return (
    <section className="asset-block asset-lineage-detail" aria-label="血缘边执行证据" aria-live="polite">
      <header className="asset-block-head">
        <h2>执行证据 · {describeLineageProducer(edge.producedBy)}</h2>
        <div className="asset-block-evidence">
          <BlockEvidence evidence={edge.evidence} summary="血缘边证据" />
          <button type="button" className="asset-lineage-row-action" onClick={onClear}>清除选择</button>
        </div>
      </header>
      <DetailFacts facts={[
        ['起点', lineageNodeLabel(from)],
        ['终点', lineageNodeLabel(to)],
        ['层级', describeLineageLevel(edge.level)],
        ['产生方式', describeLineageProducer(edge.producedBy)],
        ['执行 ID', <code key="producer">{maskedTarget ? '权限受限' : edge.producerId || '未登记'}</code>],
        ['首次发现', edge.firstSeenAt ? formatObservedAt(edge.firstSeenAt) : '未采集'],
        ['最近发现', edge.lastSeenAt ? formatObservedAt(edge.lastSeenAt) : '未采集'],
        ['列映射', edge.fromColumns.length || edge.toColumns.length ? `${edge.fromColumns.join(', ') || '—'} → ${edge.toColumns.join(', ') || '—'}` : '表级关系，无列映射'],
      ]} />
      {maskedTarget ? (
        <DataStatePanel state="permission-denied" title="执行证据" reason="下游节点被权限遮罩，SQL 与执行 ID 不展示；取得授权后才能展开明细。" />
      ) : (
        <figure className="asset-query asset-lineage-sql">
          <figcaption>产生该关系的 SQL / Pipeline 定义 <EvidenceBadge evidence={edge.evidence} /></figcaption>
          <pre>{edge.sqlText.trim() || '未采集 SQL'}</pre>
        </figure>
      )}
      <p className="asset-lineage-hint">执行 ID 以可识别文本展示；Pipeline / Query 深链接将在步骤 09（查询）与步骤 10（运行）接入，本步骤不伪造路由。</p>
    </section>
  );
}

function ImpactConsumerRow({ consumer }: { consumer: ImpactConsumer }) {
  return (
    <li className={cx('asset-lineage-impact-row', consumer.masked && 'masked', consumer.external && 'external')}>
      <div className="asset-lineage-impact-identity">
        <strong>{consumer.masked ? '权限受限节点' : consumer.name || '未命名消费者'}</strong>
        <small>{consumer.masked ? consumer.maskReason || '无权限查看该数据域' : consumer.namespace || '命名空间未采集'}</small>
        {consumer.masked && <span className="asset-lineage-pill masked"><LockKeyhole size={11} aria-hidden="true" />权限受限</span>}
        {consumer.external && <span className="asset-lineage-pill external"><ExternalLink size={11} aria-hidden="true" />外部系统 · 未接入采集</span>}
      </div>
      <dl className="asset-lineage-impact-facts">
        <div><dt>距离</dt><dd>{describeLineageDistance(consumer.distance)}</dd></div>
        <div><dt>Owner</dt><dd>{consumer.masked ? '不可见' : consumer.owner || '未采集'}</dd></div>
        <div><dt>通知</dt><dd>{consumer.masked ? '无法通知' : consumer.requiresNotification ? '需要通知' : '无需通知'}</dd></div>
        {consumer.masked && <div><dt>隐藏下游</dt><dd>{consumer.hiddenChildren} 个</dd></div>}
        {consumer.external && <div><dt>采集状态</dt><dd>外部系统 · 未接入</dd></div>}
      </dl>
    </li>
  );
}

function ImpactPanel({ analysis, state, reason, evidence, onRetry }: {
  analysis: ImpactAnalysis | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  onRetry?: () => void;
}) {
  const summary = useMemo(() => summarizeImpact(analysis), [analysis]);
  const collected = state === 'collected' && analysis !== null;
  return (
    <section className="asset-block asset-lineage-impact" aria-label="变更影响分析">
      <header className="asset-block-head">
        <h2>变更影响分析</h2>
        <BlockEvidence evidence={analysis?.evidence ?? evidence} summary="影响分析证据" />
      </header>
      {!collected && (
        <LineageState state={state === 'collected' ? 'empty' : state} reason={reason} evidence={evidence} title="变更影响分析" retryLabel="重新加载影响分析" onRetry={onRetry} />
      )}
      {collected && (
        <>
          <div className="asset-lineage-impact-summary" aria-label="影响摘要">
            <div><span>受影响资产</span><strong>{summary.total}</strong></div>
            <div><span>可见消费者</span><strong>{summary.visible}</strong></div>
            <div><span>权限受限</span><strong>{summary.masked}</strong></div>
            <div><span>需通知消费者</span><strong>{summary.notifiable}</strong></div>
            <div><span>涉及 Owner</span><strong>{summary.notificationOwners}</strong></div>
            <div><span>最大距离</span><strong>{summary.maxDistance ? `${summary.maxDistance} 跳` : '0 跳'}</strong></div>
            <div><span>隐藏下游</span><strong>{summary.maskedHiddenChildren}</strong></div>
          </div>
          <p className="asset-lineage-impact-note"><Info size={13} aria-hidden="true" />{summary.note}</p>
          {summary.masked > 0 && (
            <DataStatePanel
              state="permission-denied"
              title="权限受限的消费者"
              reason={`${summary.masked} 个消费者被遮罩，隐藏下游 ${summary.maskedHiddenChildren} 个；未取得授权前影响评估不完整，不能按「无下游」处理。`}
            />
          )}
          {summary.groups.length === 0 && (
            <DataStatePanel state="empty" title="受影响的消费者" reason="已采集，但当前范围内没有下游消费者；这不等于已确认没有下游。" />
          )}
          <div className="asset-lineage-impact-groups">
            {summary.groups.map((group) => (
              <section key={group.kind} className="asset-lineage-impact-group" aria-label={`受影响的${group.label}`}>
                <header>
                  <h3>{group.label}</h3>
                  <small>{group.consumers.length} 个</small>
                </header>
                <ul className="asset-lineage-impact-list">
                  {group.consumers.map((consumer) => <ImpactConsumerRow key={consumer.nodeId} consumer={consumer} />)}
                </ul>
              </section>
            ))}
          </div>
          <section className="asset-lineage-recommendations" aria-label="变更建议，仅建议未执行">
            <header>
              <h3>变更建议</h3>
              <span className="asset-lineage-pill warning">仅建议，未执行</span>
            </header>
            {summary.recommendations.length === 0 && <p className="asset-lineage-hint">未提供变更建议。</p>}
            <ul>
              {summary.recommendations.map((recommendation) => (
                <li key={recommendation.id}>
                  <div>
                    <strong>{recommendation.title}</strong>
                    {recommendation.requiresApproval && <span className="asset-lineage-pill warning">需审批</span>}
                    <span className="asset-lineage-pill neutral">仅建议，未执行</span>
                  </div>
                  <p>{recommendation.detail}</p>
                </li>
              ))}
            </ul>
          </section>
        </>
      )}
    </section>
  );
}

/**
 * 血缘页签：方向 / 深度 / 表级列级控件、轻量 SVG 关系图、等价节点与边清单、
 * 执行证据详情与变更影响分析。图形只是辅助通道，键盘用户可通过清单完成同样任务。
 */
export function AssetLineage({
  assetName,
  assetId,
  columns,
  query,
  onQueryChange,
  graph,
  graphState,
  graphReason,
  graphEvidence,
  onRetryGraph,
  impact,
  impactState,
  impactReason,
  impactEvidence,
  onRetryImpact,
}: AssetLineageProps) {
  const currentQuery = normalizeLineageQuery(query);
  const [selection, setSelection] = useState<LineageSelection>(null);
  const effectiveGraph = useMemo(
    () => trimLineageGraph(graph, { direction: currentQuery.direction, depth: currentQuery.depth }),
    [graph, currentQuery.direction, currentQuery.depth],
  );
  const graphCollected = graphState === 'collected' && graph !== null && (graph.nodes?.length ?? 0) > 0;
  const effectiveGraphState: DataState = graphState === 'collected' && !graph ? 'empty' : graphState;
  const ranks = useMemo(() => computeLineageRanks(effectiveGraph), [effectiveGraph]);
  const nodeRows = useMemo(() => buildLineageNodeRows(effectiveGraph), [effectiveGraph]);
  const edgeRows = useMemo(() => buildLineageEdgeRows(effectiveGraph), [effectiveGraph]);
  const groups = useMemo(() => groupLineageNodes(effectiveGraph.nodes), [effectiveGraph.nodes]);
  const maskedSummary = useMemo(() => summarizeMaskedNodes(effectiveGraph.nodes), [effectiveGraph.nodes]);
  const layout = useMemo(() => buildSvgLayout(effectiveGraph, ranks), [effectiveGraph, ranks]);
  const ariaSummary = useMemo(() => lineageAriaSummary(effectiveGraph), [effectiveGraph]);
  const markerId = `lineage-arrow-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
  const columnOptions = currentQuery.column && !columns.includes(currentQuery.column)
    ? [currentQuery.column, ...columns]
    : columns;

  const updateQuery = (next: LineageGraphQuery) => {
    setSelection(null);
    onQueryChange(normalizeLineageQuery(next));
  };

  return (
    <div className="asset-lineage" role="region" aria-label={`${assetName}（${assetId}）血缘页签`}>
      <section className="asset-block asset-lineage-controls" aria-label="血缘查询控件">
        <header className="asset-block-head">
          <h2><GitBranch size={15} aria-hidden="true" />血缘查询</h2>
          <span className="asset-lineage-subject">{assetName}</span>
        </header>
        <div className="asset-lineage-control-grid">
          <div className="asset-lineage-control-group" role="group" aria-label="血缘方向">
            <span className="asset-lineage-control-label">方向</span>
            {LINEAGE_DIRECTIONS.map((direction) => (
              <button
                key={direction}
                type="button"
                className={cx('asset-lineage-toggle', currentQuery.direction === direction && 'active')}
                aria-pressed={currentQuery.direction === direction}
                disabled={!graphCollected}
                onClick={() => updateQuery({ ...currentQuery, direction })}
              >
                {describeLineageDirection(direction)}
              </button>
            ))}
          </div>
          <label className="asset-lineage-control-field">
            <span className="asset-lineage-control-label">深度</span>
            <select
              value={currentQuery.depth}
              disabled={!graphCollected}
              aria-label="血缘展开深度"
              onChange={(event) => updateQuery({ ...currentQuery, depth: Number(event.target.value) })}
            >
              {Array.from({ length: LINEAGE_DEPTH_MAX - LINEAGE_DEPTH_MIN + 1 }, (_, index) => LINEAGE_DEPTH_MIN + index).map((depth) => (
                <option key={depth} value={depth}>{depth} 跳</option>
              ))}
            </select>
          </label>
          <div className="asset-lineage-control-group" role="group" aria-label="血缘层级">
            <span className="asset-lineage-control-label">层级</span>
            <button
              type="button"
              className={cx('asset-lineage-toggle', !currentQuery.column && 'active')}
              aria-pressed={!currentQuery.column}
              disabled={!graphCollected}
              onClick={() => updateQuery({ ...currentQuery, column: '' })}
            >
              表级
            </button>
            <button
              type="button"
              className={cx('asset-lineage-toggle', Boolean(currentQuery.column) && 'active')}
              aria-pressed={Boolean(currentQuery.column)}
              disabled={!graphCollected || columnOptions.length === 0}
              onClick={() => {
                if (!columnOptions.length) return;
                updateQuery({ ...currentQuery, column: currentQuery.column || columnOptions[0] });
              }}
            >
              列级
            </button>
          </div>
          <label className="asset-lineage-control-field">
            <span className="asset-lineage-control-label">列</span>
            <select
              value={currentQuery.column}
              disabled={!graphCollected || !currentQuery.column || columnOptions.length === 0}
              aria-label="选择列级血缘"
              onChange={(event) => updateQuery({ ...currentQuery, column: event.target.value })}
            >
              <option value="">表级（全部列）</option>
              {columnOptions.map((column) => <option key={column} value={column}>列级 · {column}</option>)}
            </select>
          </label>
        </div>
        <p className="asset-lineage-control-note">
          默认表级；选择列后展开列级血缘并保留所属表上下文。深度上限 {LINEAGE_DEPTH_MAX} 跳，超出范围的请求会由服务端返回可读错误，控件不会静默纠正。
        </p>
      </section>

      <section className="asset-block asset-lineage-graph-block" aria-label="血缘关系图">
        <header className="asset-block-head">
          <h2><Network size={15} aria-hidden="true" />血缘关系图</h2>
          <BlockEvidence evidence={graph?.evidence ?? graphEvidence} summary="血缘图证据" />
        </header>
        {!graphCollected && (
          <LineageState state={effectiveGraphState} reason={graphReason} evidence={graphEvidence} title="资产血缘" retryLabel="重新加载血缘" onRetry={onRetryGraph} />
        )}
        {graphCollected && (
          <>
            <p className="asset-lineage-graph-summary">
              {describeLineageLevel(effectiveGraph.root.level)} · {describeLineageDirection(effectiveGraph.root.direction)} · 深度 {effectiveGraph.root.depth} 跳 · {effectiveGraph.nodes.length} 个节点 · {effectiveGraph.edges.length} 条边
            </p>
            <GraphCanvas
              graph={effectiveGraph}
              layout={layout}
              markerId={markerId}
              ariaSummary={ariaSummary}
              selection={selection}
              onSelectNode={(id) => setSelection({ type: 'node', id })}
              onSelectEdge={(key) => setSelection({ type: 'edge', key })}
            />
            <div className="asset-lineage-legend" aria-label="节点类型图例">
              {groups.map((group) => (
                <span key={group.kind} className={`asset-lineage-legend-item tone-${describeLineageKind(group.kind).tone}`}>
                  <i aria-hidden="true" />{group.label}<small>{group.nodes.length}</small>
                </span>
              ))}
              {maskedSummary.maskedCount > 0 && (
                <span className="asset-lineage-legend-item masked"><LockKeyhole size={11} aria-hidden="true" />权限受限<small>{maskedSummary.maskedCount}</small></span>
              )}
              {maskedSummary.maskedCount > 0 && (
                <span className="asset-lineage-legend-hidden">隐藏下游 {maskedSummary.hiddenChildren} 个</span>
              )}
            </div>
            {maskedSummary.maskedCount > 0 && (
              <DataStatePanel
                state="permission-denied"
                title="权限受限节点"
                reason={`${maskedSummary.reasons.join('；') || '无权限查看该数据域'} · ${maskedSummary.maskedCount} 个节点被遮罩，隐藏下游 ${maskedSummary.hiddenChildren} 个；具体名称与下游明细不可见。`}
              />
            )}
            {effectiveGraph.unsupported.filter((entry) => entry.kind !== 'permission-masked').length > 0 && (
              <div className="asset-lineage-unsupported" aria-label="未展开原因">
                {effectiveGraph.unsupported.filter((entry) => entry.kind !== 'permission-masked').map((entry) => {
                  const description = describeLineageUnsupportedKind(entry.kind);
                  const nodeLabel = lineageNodeLabel(findLineageNode(effectiveGraph, entry.nodeId));
                  const state: DataState = entry.kind === 'permission-masked' ? 'permission-denied' : entry.kind === 'external-not-connected' ? 'not-connected' : 'not-collected';
                  return (
                    <DataStatePanel
                      key={`${entry.kind}-${entry.nodeId}`}
                      state={state}
                      title={`未展开原因 · ${description.label}`}
                      reason={`${nodeLabel}：${entry.reason}${entry.hiddenChildren ? ` · 隐藏下游 ${entry.hiddenChildren} 个` : ''}`}
                    />
                  );
                })}
              </div>
            )}
            <p className="asset-lineage-hint"><Info size={13} aria-hidden="true" />图形仅用于关系理解；键盘与读屏用户请使用下方等价清单，二者覆盖同一组节点与边。</p>
          </>
        )}
      </section>

      {graphCollected && (
        <section className="asset-block asset-lineage-lists" aria-label="等价血缘清单">
          <header className="asset-block-head">
            <h2><List size={15} aria-hidden="true" />等价血缘清单</h2>
            <BlockEvidence evidence={graph?.evidence ?? graphEvidence} summary="等价清单证据" />
          </header>
          <NodeList
            rows={nodeRows}
            onSelectNode={(id) => setSelection({ type: 'node', id })}
            onSelectEdge={(key) => setSelection({ type: 'edge', key })}
          />
          <EdgeList rows={edgeRows} onSelectEdge={(key) => setSelection({ type: 'edge', key })} />
        </section>
      )}

      {graphCollected && (
        <LineageDetail
          graph={effectiveGraph}
          selection={selection}
          onSelectEdge={(key) => setSelection({ type: 'edge', key })}
          onClear={() => setSelection(null)}
        />
      )}

      <ImpactPanel
        analysis={impact}
        state={impactState}
        reason={impactReason}
        evidence={impactEvidence}
        onRetry={onRetryImpact}
      />
    </div>
  );
}

