import type {
  EvidenceMeta,
  ImpactAnalysis,
  ImpactConsumer,
  ImpactRecommendation,
  LineageDirection,
  LineageEdge,
  LineageGraph,
  LineageGraphQuery,
  LineageLevel,
  LineageNode,
  LineageNodeKind,
  LineageProducer,
  LineageRoot,
  LineageUnsupported,
  LineageUnsupportedKind,
} from './types';
import { formatObservedAt } from './evidence.ts';

/**
 * 血缘图的纯函数层：
 * - 服务端已经按方向/深度裁剪，这里提供兜底裁剪、rank 分层、分组与摘要；
 * - 所有函数都必须对空图、非法输入与有环图安全，且不能把权限遮罩当成空集合；
 * - 图形不是唯一信息通道，因此这里同时产出等价的节点/边清单行。
 */

export const LINEAGE_KIND_ORDER: readonly LineageNodeKind[] = [
  'table',
  'view',
  'materialized-view',
  'dynamic-table',
  'dashboard',
  'model',
  'feature',
  'agent',
  'external-report',
];

export const LINEAGE_DIRECTIONS: readonly LineageDirection[] = ['upstream', 'downstream', 'both'];
export const LINEAGE_DEPTH_MIN = 1;
export const LINEAGE_DEPTH_MAX = 4;
export const DEFAULT_LINEAGE_DEPTH = 2;

export type LineageKindTone = 'data' | 'analytics' | 'ai' | 'external' | 'neutral';
export type LineageNodeDirection = 'root' | 'upstream' | 'downstream' | 'both';

export interface LineageKindDescription {
  label: string;
  short: string;
  tone: LineageKindTone;
}

const KIND_DESCRIPTIONS: Record<LineageNodeKind, LineageKindDescription> = {
  table: { label: '表', short: 'TABLE', tone: 'data' },
  view: { label: '视图', short: 'VIEW', tone: 'data' },
  'materialized-view': { label: '物化视图', short: 'MAT VIEW', tone: 'data' },
  'dynamic-table': { label: '动态表', short: 'DYN TABLE', tone: 'data' },
  dashboard: { label: '仪表盘', short: 'DASHBOARD', tone: 'analytics' },
  model: { label: '模型', short: 'MODEL', tone: 'ai' },
  feature: { label: '特征', short: 'FEATURE', tone: 'ai' },
  agent: { label: 'Agent', short: 'AGENT', tone: 'ai' },
  'external-report': { label: '外部报表', short: 'EXTERNAL', tone: 'external' },
};

const UNKNOWN_KIND: LineageKindDescription = { label: '未知节点类型', short: 'UNKNOWN', tone: 'neutral' };

/** 把节点类型翻译成中文标签、缩写与视觉语气；非法值按未知类型处理。 */
export function describeLineageKind(kind?: string | null): LineageKindDescription {
  if (!kind) return UNKNOWN_KIND;
  return KIND_DESCRIPTIONS[kind as LineageNodeKind] ?? UNKNOWN_KIND;
}

export function isLineageNodeKind(value: unknown): value is LineageNodeKind {
  return typeof value === 'string' && (LINEAGE_KIND_ORDER as string[]).includes(value);
}

const PRODUCER_LABELS: Record<LineageProducer, string> = {
  sql: 'SQL 定义',
  pipeline: 'Pipeline',
  query: 'SQL 查询',
  procedure: '存储过程',
};

export function describeLineageProducer(producer?: string | null): string {
  if (!producer) return '未采集执行证据';
  return PRODUCER_LABELS[producer as LineageProducer] ?? '未知执行证据';
}

export function isLineageProducer(value: unknown): value is LineageProducer {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(PRODUCER_LABELS, value);
}

export function describeLineageDirection(direction?: string | null): string {
  switch (direction) {
    case 'upstream':
      return '上游';
    case 'downstream':
      return '下游';
    case 'both':
      return '双向';
    default:
      return '未指定';
  }
}

export function isLineageDirection(value: unknown): value is LineageDirection {
  return value === 'upstream' || value === 'downstream' || value === 'both';
}

export function describeLineageLevel(level?: string | null): string {
  return level === 'column' ? '列级' : level === 'table' ? '表级' : '未指定';
}

export function describeLineageVisibility(visibility?: string | null): string {
  return visibility === 'masked' ? '权限受限' : '可见';
}

export function describeLineageUnsupportedKind(kind?: string | null): { label: string; tone: 'permission' | 'not-connected' | 'not-collected' | 'limit' } {
  switch (kind) {
    case 'permission-masked':
      return { label: '权限受限', tone: 'permission' };
    case 'external-not-connected':
      return { label: '外部系统未接入', tone: 'not-connected' };
    case 'depth-limit':
      return { label: '深度上限', tone: 'limit' };
    default:
      return { label: '未采集', tone: 'not-collected' };
  }
}

/** 距离标签：0 跳是根节点，其余按跳数展示；非法值明确说明未知。 */
export function describeLineageDistance(distance?: number | null): string {
  if (typeof distance !== 'number' || !Number.isFinite(distance)) return '距离未知';
  const rounded = Math.max(0, Math.trunc(distance));
  return rounded === 0 ? '根节点 · 0 跳' : `${rounded} 跳`;
}

const EMPTY_EVIDENCE: EvidenceMeta = {
  origin: 'unknown',
  source: '',
  window: '未采集',
  isEstimate: true,
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function asString(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback;
}

function asStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is string => typeof item === 'string');
}

function asFiniteNumber(value: unknown, fallback = 0): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

function normalizeEvidence(value: unknown): EvidenceMeta {
  if (!isRecord(value)) return { ...EMPTY_EVIDENCE };
  const origin = typeof value.origin === 'string' ? value.origin : 'unknown';
  return {
    origin: origin as EvidenceMeta['origin'],
    observedAt: typeof value.observedAt === 'string' ? value.observedAt : null,
    source: asString(value.source),
    window: asString(value.window, '未采集'),
    unit: typeof value.unit === 'string' ? value.unit : undefined,
    isEstimate: Boolean(value.isEstimate),
    retention: typeof value.retention === 'string' ? value.retention : undefined,
  };
}

function emptyRoot(): LineageRoot {
  return { nodeId: '', assetId: '', level: 'table', direction: 'both', depth: 0 };
}

export function emptyLineageGraph(root?: Partial<LineageRoot> | null): LineageGraph {
  return {
    root: { ...emptyRoot(), ...(root ?? {}) } as LineageRoot,
    nodes: [],
    edges: [],
    unsupported: [],
    evidence: { ...EMPTY_EVIDENCE },
  };
}

function normalizeNode(value: unknown): LineageNode | null {
  if (!isRecord(value)) return null;
  const id = asString(value.id).trim();
  if (!id) return null;
  const kind = isLineageNodeKind(value.kind) ? value.kind : 'table';
  const visibility = value.visibility === 'masked' ? 'masked' : 'visible';
  return {
    id,
    kind,
    name: asString(value.name),
    namespace: asString(value.namespace),
    assetId: asString(value.assetId),
    column: typeof value.column === 'string' && value.column.trim() ? value.column.trim() : undefined,
    owner: asString(value.owner),
    visibility,
    maskReason: typeof value.maskReason === 'string' && value.maskReason.trim() ? value.maskReason.trim() : undefined,
    hiddenChildren: Math.max(0, Math.trunc(asFiniteNumber(value.hiddenChildren))),
    external: Boolean(value.external),
    lastActivityAt: typeof value.lastActivityAt === 'string' ? value.lastActivityAt : null,
    lastWriteTask: asString(value.lastWriteTask),
    lastReadQuery: asString(value.lastReadQuery),
    sensitiveTags: asStringArray(value.sensitiveTags),
    evidence: normalizeEvidence(value.evidence),
  };
}

function normalizeEdge(value: unknown): LineageEdge | null {
  if (!isRecord(value)) return null;
  const fromNodeId = asString(value.fromNodeId).trim();
  const toNodeId = asString(value.toNodeId).trim();
  if (!fromNodeId || !toNodeId) return null;
  const level: LineageLevel = value.level === 'column' ? 'column' : 'table';
  const producedBy: LineageProducer = isLineageProducer(value.producedBy) ? value.producedBy : 'query';
  return {
    fromNodeId,
    toNodeId,
    level,
    fromColumns: asStringArray(value.fromColumns),
    toColumns: asStringArray(value.toColumns),
    producedBy,
    producerId: asString(value.producerId),
    sqlText: asString(value.sqlText),
    firstSeenAt: typeof value.firstSeenAt === 'string' ? value.firstSeenAt : null,
    lastSeenAt: typeof value.lastSeenAt === 'string' ? value.lastSeenAt : null,
    evidence: normalizeEvidence(value.evidence),
  };
}

function normalizeUnsupported(value: unknown): LineageUnsupported | null {
  if (!isRecord(value)) return null;
  const nodeId = asString(value.nodeId).trim();
  if (!nodeId) return null;
  const kind: LineageUnsupportedKind = value.kind === 'depth-limit' || value.kind === 'permission-masked' || value.kind === 'external-not-connected'
    ? value.kind
    : 'not-collected';
  return {
    nodeId,
    kind,
    reason: asString(value.reason),
    hiddenChildren: Math.max(0, Math.trunc(asFiniteNumber(value.hiddenChildren))),
  };
}

function normalizeRoot(value: unknown, nodes: LineageNode[]): LineageRoot {
  if (!isRecord(value)) {
    const first = nodes[0];
    return { ...emptyRoot(), nodeId: first?.id ?? '', assetId: first?.assetId ?? '' };
  }
  const direction: LineageDirection = isLineageDirection(value.direction) ? value.direction : 'both';
  const level: LineageLevel = value.level === 'column' ? 'column' : 'table';
  return {
    nodeId: asString(value.nodeId).trim(),
    assetId: asString(value.assetId).trim(),
    column: typeof value.column === 'string' && value.column.trim() ? value.column.trim() : undefined,
    level,
    direction,
    depth: Math.max(0, Math.trunc(asFiniteNumber(value.depth))),
  };
}

/**
 * 把服务端 payload 归一化为安全的血缘图：
 * 缺失/非法结构返回空图；节点与边按稳定 key 去重；孤立边与孤立未展开原因会被丢弃。
 */
export function normalizeLineageGraph(value: unknown): LineageGraph {
  if (!isRecord(value) || !Array.isArray(value.nodes)) return emptyLineageGraph();
  const seenNodes = new Set<string>();
  const nodes: LineageNode[] = [];
  for (const item of value.nodes) {
    const node = normalizeNode(item);
    if (!node || seenNodes.has(node.id)) continue;
    seenNodes.add(node.id);
    nodes.push(node);
  }
  if (!nodes.length) return emptyLineageGraph();
  const seenEdges = new Set<string>();
  const edges: LineageEdge[] = [];
  for (const item of Array.isArray(value.edges) ? value.edges : []) {
    const edge = normalizeEdge(item);
    if (!edge || !seenNodes.has(edge.fromNodeId) || !seenNodes.has(edge.toNodeId)) continue;
    const key = lineageEdgeKey(edge);
    if (seenEdges.has(key)) continue;
    seenEdges.add(key);
    edges.push(edge);
  }
  const seenUnsupported = new Set<string>();
  const unsupported: LineageUnsupported[] = [];
  for (const item of Array.isArray(value.unsupported) ? value.unsupported : []) {
    const entry = normalizeUnsupported(item);
    if (!entry || !seenNodes.has(entry.nodeId)) continue;
    const key = `${entry.kind}|${entry.nodeId}`;
    if (seenUnsupported.has(key)) continue;
    seenUnsupported.add(key);
    unsupported.push(entry);
  }
  const root = normalizeRoot(value.root, nodes);
  if (!root.nodeId || !seenNodes.has(root.nodeId)) {
    return emptyLineageGraph(root);
  }
  return {
    root,
    nodes,
    edges,
    unsupported,
    evidence: normalizeEvidence(value.evidence),
  };
}

export function lineageEdgeKey(edge: LineageEdge): string {
  return [
    edge.fromNodeId,
    edge.toNodeId,
    edge.level,
    edge.producedBy,
    edge.producerId,
    edge.fromColumns.join(','),
    edge.toColumns.join(','),
  ].join('|');
}

export function isMaskedLineageNode(node?: LineageNode | null): boolean {
  return node?.visibility === 'masked';
}

/** 遮罩节点不得展示真实名称；表级/列级清单统一走这里。 */
export function lineageNodeLabel(node?: LineageNode | null): string {
  if (!node) return '未命名节点';
  if (isMaskedLineageNode(node)) return '权限受限节点';
  const name = node.name?.trim();
  return name || '未命名节点';
}

/** 归一化控件状态：方向非法回落 both，深度夹在 1..4，列名去空格。 */
export function normalizeLineageQuery(query?: Partial<LineageGraphQuery> | null): LineageGraphQuery {
  const direction: LineageDirection = isLineageDirection(query?.direction) ? query.direction : 'both';
  const rawDepth = typeof query?.depth === 'number' && Number.isFinite(query.depth) ? Math.trunc(query.depth) : DEFAULT_LINEAGE_DEPTH;
  const depth = Math.min(LINEAGE_DEPTH_MAX, Math.max(LINEAGE_DEPTH_MIN, rawDepth));
  const column = typeof query?.column === 'string' ? query.column.trim() : '';
  return { direction, depth, column };
}

export function buildLineageRequestUrl(assetId: string, query?: Partial<LineageGraphQuery> | null): string {
  const normalized = normalizeLineageQuery(query);
  const params = new URLSearchParams({ direction: normalized.direction, depth: String(normalized.depth) });
  if (normalized.column) params.set('column', normalized.column);
  return `/api/v1/assets/${encodeURIComponent(assetId.trim())}/lineage?${params.toString()}`;
}

export function buildImpactRequestUrl(assetId: string, column?: string | null): string {
  const trimmed = column?.trim() ?? '';
  const suffix = trimmed ? `?column=${encodeURIComponent(trimmed)}` : '';
  return `/api/v1/assets/${encodeURIComponent(assetId.trim())}/impact${suffix}`;
}

export interface TrimLineageOptions {
  direction?: LineageDirection;
  depth?: number;
}

export interface LineageAdjacency {
  outgoing: Map<string, LineageEdge[]>;
  incoming: Map<string, LineageEdge[]>;
}

export function buildLineageAdjacency(graph: LineageGraph): LineageAdjacency {
  const outgoing = new Map<string, LineageEdge[]>();
  const incoming = new Map<string, LineageEdge[]>();
  for (const edge of graph.edges) {
    const out = outgoing.get(edge.fromNodeId);
    if (out) out.push(edge);
    else outgoing.set(edge.fromNodeId, [edge]);
    const inc = incoming.get(edge.toNodeId);
    if (inc) inc.push(edge);
    else incoming.set(edge.toNodeId, [edge]);
  }
  return { outgoing, incoming };
}

/**
 * 前端兜底裁剪：服务端已裁剪，这里防止缓存或手工构造数据超出控件范围。
 * 有环图通过 visited 保证终止；非法输入返回空图。
 */
export function trimLineageGraph(graph?: LineageGraph | null, options: TrimLineageOptions = {}): LineageGraph {
  const normalized = graph ? normalizeLineageGraph(graph) : emptyLineageGraph();
  if (!normalized.nodes.length || !normalized.root.nodeId) return emptyLineageGraph(normalized.root);
  const direction = isLineageDirection(options.direction) ? options.direction : normalized.root.direction;
  const rawDepth = typeof options.depth === 'number' && Number.isFinite(options.depth) ? Math.trunc(options.depth) : normalized.root.depth || DEFAULT_LINEAGE_DEPTH;
  const depth = Math.min(LINEAGE_DEPTH_MAX, Math.max(LINEAGE_DEPTH_MIN, rawDepth));
  const nodeById = new Map(normalized.nodes.map((node) => [node.id, node]));
  const { outgoing, incoming } = buildLineageAdjacency(normalized);
  const includedNodes = new Set<string>([normalized.root.nodeId]);
  const includedEdges = new Set<string>();
  const visited = new Map<string, number>([[normalized.root.nodeId, 0]]);
  const queue: Array<{ id: string; distance: number }> = [{ id: normalized.root.nodeId, distance: 0 }];
  while (queue.length) {
    const step = queue.shift();
    if (!step || step.distance >= depth) continue;
    const candidates: LineageEdge[] = [];
    if (direction !== 'upstream') candidates.push(...(outgoing.get(step.id) ?? []));
    if (direction !== 'downstream') candidates.push(...(incoming.get(step.id) ?? []));
    for (const edge of candidates) {
      const nextId = edge.fromNodeId === step.id ? edge.toNodeId : edge.fromNodeId;
      if (nextId === step.id || !nodeById.has(nextId)) continue;
      includedEdges.add(lineageEdgeKey(edge));
      if (visited.has(nextId)) continue;
      visited.set(nextId, step.distance + 1);
      includedNodes.add(nextId);
      queue.push({ id: nextId, distance: step.distance + 1 });
    }
  }
  return {
    ...normalized,
    root: { ...normalized.root, direction, depth },
    nodes: normalized.nodes.filter((node) => includedNodes.has(node.id)),
    edges: normalized.edges.filter((edge) => includedEdges.has(lineageEdgeKey(edge))),
    unsupported: normalized.unsupported.filter((entry) => includedNodes.has(entry.nodeId)),
  };
}

export interface LineageNodeRank {
  /** 下游为正、上游为负；双向可达时为两个距离之差。 */
  rank: number;
  distance: number;
  direction: LineageNodeDirection;
}

function walkDistances(startId: string, edges: Map<string, LineageEdge[]>, pick: (edge: LineageEdge) => string): Map<string, number> {
  const distances = new Map<string, number>([[startId, 0]]);
  const queue: Array<{ id: string; distance: number }> = [{ id: startId, distance: 0 }];
  while (queue.length) {
    const step = queue.shift();
    if (!step) continue;
    for (const edge of edges.get(step.id) ?? []) {
      const nextId = pick(edge);
      if (distances.has(nextId)) continue;
      distances.set(nextId, step.distance + 1);
      queue.push({ id: nextId, distance: step.distance + 1 });
    }
  }
  return distances;
}

/** 节点分层：下游 rank 为正、上游为负；有环图通过 visited 保证终止。 */
export function computeLineageRanks(graph?: LineageGraph | null): Record<string, LineageNodeRank> {
  const normalized = graph ? normalizeLineageGraph(graph) : emptyLineageGraph();
  const ranks: Record<string, LineageNodeRank> = {};
  if (!normalized.nodes.length || !normalized.root.nodeId) return ranks;
  const { outgoing, incoming } = buildLineageAdjacency(normalized);
  const downstream = walkDistances(normalized.root.nodeId, outgoing, (edge) => edge.toNodeId);
  const upstream = walkDistances(normalized.root.nodeId, incoming, (edge) => edge.fromNodeId);
  for (const node of normalized.nodes) {
    if (node.id === normalized.root.nodeId) {
      ranks[node.id] = { rank: 0, distance: 0, direction: 'root' };
      continue;
    }
    const down = downstream.get(node.id);
    const up = upstream.get(node.id);
    if (down !== undefined && up !== undefined) {
      ranks[node.id] = { rank: down - up, distance: Math.min(down, up), direction: 'both' };
      continue;
    }
    if (down !== undefined) {
      ranks[node.id] = { rank: down, distance: down, direction: 'downstream' };
      continue;
    }
    if (up !== undefined) {
      ranks[node.id] = { rank: -up, distance: up, direction: 'upstream' };
      continue;
    }
    ranks[node.id] = { rank: 0, distance: 0, direction: 'both' };
  }
  return ranks;
}

export function describeLineageNodeDirection(direction: LineageNodeDirection): string {
  switch (direction) {
    case 'root':
      return '根节点';
    case 'upstream':
      return '上游';
    case 'downstream':
      return '下游';
    case 'both':
      return '双向可达';
    default:
      return '未确定';
  }
}

export interface LineageNodeGroup {
  kind: LineageNodeKind;
  label: string;
  nodes: LineageNode[];
}

/** 按节点类型分组，组的顺序与影响分析分组一致。 */
export function groupLineageNodes(nodes?: readonly LineageNode[] | null): LineageNodeGroup[] {
  const groups = new Map<LineageNodeKind, LineageNode[]>();
  for (const node of nodes ?? []) {
    if (!isLineageNodeKind(node.kind)) continue;
    const bucket = groups.get(node.kind);
    if (bucket) bucket.push(node);
    else groups.set(node.kind, [node]);
  }
  return LINEAGE_KIND_ORDER
    .filter((kind) => (groups.get(kind)?.length ?? 0) > 0)
    .map((kind) => ({
      kind,
      label: describeLineageKind(kind).label,
      nodes: [...(groups.get(kind) ?? [])].sort((left, right) => lineageNodeLabel(left).localeCompare(lineageNodeLabel(right), 'zh-CN')),
    }));
}

export interface MaskedLineageSummary {
  maskedCount: number;
  hiddenChildren: number;
  reasons: string[];
  nodes: LineageNode[];
}

/** 遮罩聚合：只统计遮罩节点，不猜测隐藏下游的具体名称。 */
export function summarizeMaskedNodes(nodes?: readonly LineageNode[] | null): MaskedLineageSummary {
  const masked = (nodes ?? [])
    .filter((node) => isMaskedLineageNode(node))
    .sort((left, right) => left.id.localeCompare(right.id));
  const reasons = [...new Set(masked.map((node) => node.maskReason?.trim()).filter((reason): reason is string => Boolean(reason)))];
  return {
    maskedCount: masked.length,
    hiddenChildren: masked.reduce((total, node) => total + Math.max(0, node.hiddenChildren), 0),
    reasons,
    nodes: masked,
  };
}

function normalizeImpactConsumer(value: unknown): ImpactConsumer | null {
  if (!isRecord(value)) return null;
  const nodeId = asString(value.nodeId).trim();
  if (!nodeId) return null;
  const masked = Boolean(value.masked);
  return {
    nodeId,
    kind: isLineageNodeKind(value.kind) ? value.kind : 'table',
    name: masked ? '权限受限节点' : asString(value.name),
    namespace: masked ? '' : asString(value.namespace),
    owner: masked ? '' : asString(value.owner),
    distance: Math.max(0, Math.trunc(asFiniteNumber(value.distance))),
    masked,
    maskReason: typeof value.maskReason === 'string' && value.maskReason.trim() ? value.maskReason.trim() : undefined,
    hiddenChildren: Math.max(0, Math.trunc(asFiniteNumber(value.hiddenChildren))),
    external: Boolean(value.external),
    requiresNotification: !masked && Boolean(value.requiresNotification),
  };
}

function consumerSort(left: ImpactConsumer, right: ImpactConsumer): number {
  if (left.distance !== right.distance) return left.distance - right.distance;
  const leftKind = LINEAGE_KIND_ORDER.indexOf(left.kind);
  const rightKind = LINEAGE_KIND_ORDER.indexOf(right.kind);
  if (leftKind !== rightKind) return leftKind - rightKind;
  if (left.masked !== right.masked) return left.masked ? 1 : -1;
  if (left.name !== right.name) return left.name.localeCompare(right.name, 'zh-CN');
  return left.nodeId.localeCompare(right.nodeId);
}

export interface ImpactGroup {
  kind: LineageNodeKind;
  label: string;
  consumers: ImpactConsumer[];
}

export interface ImpactSummary {
  total: number;
  visible: number;
  masked: number;
  maskedHiddenChildren: number;
  notifiable: number;
  notificationOwners: number;
  maxDistance: number;
  groups: ImpactGroup[];
  recommendations: ImpactRecommendation[];
  note: string;
}

function normalizeImpactAnalysis(analysis?: ImpactAnalysis | null): ImpactAnalysis | null {
  if (!analysis || !Array.isArray(analysis.consumers)) return null;
  const seen = new Set<string>();
  const consumers: ImpactConsumer[] = [];
  for (const item of analysis.consumers) {
    const consumer = normalizeImpactConsumer(item);
    if (!consumer || seen.has(consumer.nodeId)) continue;
    seen.add(consumer.nodeId);
    consumers.push(consumer);
  }
  consumers.sort(consumerSort);
  return {
    assetId: asString(analysis.assetId),
    column: typeof analysis.column === 'string' ? analysis.column : undefined,
    level: analysis.level === 'column' ? 'column' : 'table',
    consumers,
    impactedCount: consumers.length,
    visibleCount: consumers.filter((consumer) => !consumer.masked).length,
    maskedCount: consumers.filter((consumer) => consumer.masked).length,
    notifiableConsumerCount: consumers.filter((consumer) => consumer.requiresNotification && consumer.owner.trim()).length,
    notificationOwnerCount: new Set(consumers.filter((consumer) => consumer.requiresNotification && consumer.owner.trim()).map((consumer) => consumer.owner)).size,
    maskedHiddenChildren: consumers.filter((consumer) => consumer.masked).reduce((total, consumer) => total + consumer.hiddenChildren, 0),
    maxDistance: consumers.reduce((max, consumer) => Math.max(max, consumer.distance), 0),
    recommendations: Array.isArray(analysis.recommendations)
      ? analysis.recommendations.filter((item): item is ImpactRecommendation => isRecord(item))
        .map((item) => ({
          id: asString(item.id),
          title: asString(item.title),
          detail: asString(item.detail),
          requiresApproval: Boolean(item.requiresApproval),
          executed: false,
        }))
      : [],
    note: asString(analysis.note, '仅建议，未执行任何动作。'),
    evidence: normalizeEvidence(analysis.evidence),
  };
}

/** 影响摘要：按类型分组、重算计数，并保证「仅建议、未执行」。 */
export function summarizeImpact(analysis?: ImpactAnalysis | null): ImpactSummary {
  const normalized = normalizeImpactAnalysis(analysis);
  if (!normalized) {
    return {
      total: 0,
      visible: 0,
      masked: 0,
      maskedHiddenChildren: 0,
      notifiable: 0,
      notificationOwners: 0,
      maxDistance: 0,
      groups: [],
      recommendations: [],
      note: '未采集影响分析。',
    };
  }
  const groups = new Map<LineageNodeKind, ImpactConsumer[]>();
  for (const consumer of normalized.consumers) {
    const bucket = groups.get(consumer.kind);
    if (bucket) bucket.push(consumer);
    else groups.set(consumer.kind, [consumer]);
  }
  return {
    total: normalized.consumers.length,
    visible: normalized.visibleCount,
    masked: normalized.maskedCount,
    maskedHiddenChildren: normalized.maskedHiddenChildren,
    notifiable: normalized.notifiableConsumerCount,
    notificationOwners: normalized.notificationOwnerCount,
    maxDistance: normalized.maxDistance,
    groups: LINEAGE_KIND_ORDER
      .filter((kind) => (groups.get(kind)?.length ?? 0) > 0)
      .map((kind) => ({
        kind,
        label: describeLineageKind(kind).label,
        consumers: groups.get(kind) ?? [],
      })),
    recommendations: normalized.recommendations,
    note: normalized.note,
  };
}

export interface LineageNodeRow {
  node: LineageNode;
  id: string;
  kindLabel: string;
  name: string;
  masked: boolean;
  external: boolean;
  direction: LineageNodeDirection;
  directionLabel: string;
  distance: number;
  distanceLabel: string;
  lastActivityLabel: string;
  executionLabel: string;
  executionEdgeKey?: string;
  evidence: EvidenceMeta;
}

function lineageActivityLabel(node: LineageNode, now: Date): string {
  if (node.lastActivityAt) return formatObservedAt(node.lastActivityAt, now);
  return node.external ? '未采集 · 外部系统' : '未采集';
}

function executionEdgeFor(
  nodeId: string,
  direction: LineageNodeDirection,
  incoming: Map<string, LineageEdge[]>,
  outgoing: Map<string, LineageEdge[]>,
): LineageEdge | undefined {
  if (direction === 'root') {
    return outgoing.get(nodeId)?.[0] ?? incoming.get(nodeId)?.[0];
  }
  if (direction === 'upstream' || direction === 'both') {
    const next = outgoing.get(nodeId)?.[0];
    if (next) return next;
  }
  if (direction === 'downstream' || direction === 'both') {
    const prev = incoming.get(nodeId)?.[0];
    if (prev) return prev;
  }
  return undefined;
}

/** 与图形等价的节点清单行：类型、名称、方向、距离、最后活动与产生关系的执行证据。 */
export function buildLineageNodeRows(graph?: LineageGraph | null, now: Date = new Date()): LineageNodeRow[] {
  const normalized = graph ? normalizeLineageGraph(graph) : emptyLineageGraph();
  if (!normalized.nodes.length) return [];
  const ranks = computeLineageRanks(normalized);
  const { outgoing, incoming } = buildLineageAdjacency(normalized);
  return normalized.nodes
    .map((node) => {
      const rank = ranks[node.id] ?? { rank: 0, distance: 0, direction: 'both' as LineageNodeDirection };
      const edge = executionEdgeFor(node.id, rank.direction, incoming, outgoing);
      return {
        node,
        id: node.id,
        kindLabel: describeLineageKind(node.kind).label,
        name: lineageNodeLabel(node),
        masked: isMaskedLineageNode(node),
        external: node.external,
        direction: rank.direction,
        directionLabel: describeLineageNodeDirection(rank.direction),
        distance: rank.distance,
        distanceLabel: describeLineageDistance(rank.distance),
        lastActivityLabel: lineageActivityLabel(node, now),
        executionLabel: edge ? `${describeLineageProducer(edge.producedBy)} · ${edge.producerId || '未登记 ID'}` : '无执行证据',
        executionEdgeKey: edge ? lineageEdgeKey(edge) : undefined,
        evidence: node.evidence,
      };
    })
    .sort((left, right) => {
      if (left.direction === 'root' && right.direction !== 'root') return -1;
      if (right.direction === 'root' && left.direction !== 'root') return 1;
      if (left.distance !== right.distance) return left.distance - right.distance;
      const leftKind = LINEAGE_KIND_ORDER.indexOf(left.node.kind);
      const rightKind = LINEAGE_KIND_ORDER.indexOf(right.node.kind);
      if (leftKind !== rightKind) return leftKind - rightKind;
      return left.name.localeCompare(right.name, 'zh-CN');
    });
}

export interface LineageEdgeRow {
  edge: LineageEdge;
  key: string;
  fromLabel: string;
  toLabel: string;
  levelLabel: string;
  producerLabel: string;
  producerId: string;
  sqlText: string;
  sqlSummary: string;
  lastSeenLabel: string;
  redacted: boolean;
  evidence: EvidenceMeta;
}

export function summarizeLineageSql(sql?: string | null, maxLength = 120): string {
  const text = sql?.trim() ?? '';
  if (!text) return '未采集 SQL';
  const condensed = text.replace(/\s+/g, ' ');
  return condensed.length > maxLength ? `${condensed.slice(0, Math.max(1, maxLength - 1))}…` : condensed;
}

/** 与图形等价的边清单行：起点/终点、层级、产生方式、执行 ID 与 SQL 摘要。 */
export function buildLineageEdgeRows(graph?: LineageGraph | null, now: Date = new Date()): LineageEdgeRow[] {
  const normalized = graph ? normalizeLineageGraph(graph) : emptyLineageGraph();
  const nodeById = new Map(normalized.nodes.map((node) => [node.id, node]));
  return normalized.edges.map((edge) => {
    const from = nodeById.get(edge.fromNodeId);
    const to = nodeById.get(edge.toNodeId);
    const maskedTarget = Boolean(to && isMaskedLineageNode(to));
    const redacted = maskedTarget || !edge.sqlText.trim();
    return {
      edge,
      key: lineageEdgeKey(edge),
      fromLabel: lineageNodeLabel(from),
      toLabel: lineageNodeLabel(to),
      levelLabel: describeLineageLevel(edge.level),
      producerLabel: describeLineageProducer(edge.producedBy),
      producerId: maskedTarget ? '权限受限' : edge.producerId,
      sqlText: edge.sqlText,
      sqlSummary: maskedTarget ? '权限受限 · SQL 未采集' : summarizeLineageSql(edge.sqlText),
      lastSeenLabel: edge.lastSeenAt ? formatObservedAt(edge.lastSeenAt, now) : '未采集',
      redacted,
      evidence: edge.evidence,
    };
  });
}

export function findLineageNode(graph?: LineageGraph | null, nodeId?: string | null): LineageNode | null {
  const id = nodeId?.trim();
  if (!id) return null;
  return graph?.nodes.find((node) => node.id === id) ?? null;
}

export function findLineageEdgesForNode(graph?: LineageGraph | null, nodeId?: string | null): { incoming: LineageEdge[]; outgoing: LineageEdge[] } {
  const id = nodeId?.trim();
  if (!id) return { incoming: [], outgoing: [] };
  return {
    incoming: (graph?.edges ?? []).filter((edge) => edge.toNodeId === id),
    outgoing: (graph?.edges ?? []).filter((edge) => edge.fromNodeId === id),
  };
}

/** SVG 的替代文本摘要：节点/边/遮罩数量，并明确提示等价清单位置。 */
export function lineageAriaSummary(graph?: LineageGraph | null): string {
  const normalized = graph ? normalizeLineageGraph(graph) : emptyLineageGraph();
  if (!normalized.nodes.length) return '血缘图暂无可用节点；请查看数据状态说明。';
  const ranks = computeLineageRanks(normalized);
  const root = normalized.nodes.find((node) => node.id === normalized.root.nodeId);
  const downstream = Object.values(ranks).filter((rank) => rank.direction === 'downstream' || rank.direction === 'both').length;
  const upstream = Object.values(ranks).filter((rank) => rank.direction === 'upstream').length;
  const masked = summarizeMaskedNodes(normalized.nodes);
  const direction = describeLineageDirection(normalized.root.direction);
  const level = describeLineageLevel(normalized.root.level);
  const unsupported = normalized.unsupported.length ? `，${normalized.unsupported.length} 个节点存在未展开原因` : '';
  return `${level}血缘图，${direction}方向，根节点 ${lineageNodeLabel(root)}；共 ${normalized.nodes.length} 个节点、${normalized.edges.length} 条边，下游 ${downstream} 个、上游 ${upstream} 个，权限受限 ${masked.maskedCount} 个${unsupported}。图形不是唯一信息通道，等价的节点与边清单在本区块下方。`;
}
