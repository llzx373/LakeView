import type { QueryOperatorProfile, QueryOperatorTree } from '../../types';
import { cx } from '../../utils';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { formatRunBytes, formatRunDuration, formatRunRows } from '../../pipelineRuns';
import { findSlowestQueryOperator, flattenQueryOperators } from '../../queryWorkload';

export interface QueryProfileTreeProps {
  tree: QueryOperatorTree;
}

function OperatorNode({ node, depth, maxDurationMs, slowestNodeId }: {
  node: QueryOperatorProfile;
  depth: number;
  maxDurationMs: number;
  slowestNodeId?: string;
}) {
  const children = Array.isArray(node.children) ? node.children : [];
  const slowest = node.slowest || (slowestNodeId ? node.nodeId === slowestNodeId : false);
  const width = Math.max(2, Math.min(100, (node.durationMs / maxDurationMs) * 100));
  return (
    <li className={cx('query-profile-node', slowest && 'is-slowest')}>
      <div className="query-profile-node-row">
        <span className="query-profile-node-name" style={{ paddingLeft: `${(depth - 1) * 14}px` }}>
          <code>{node.nodeId}</code>
          {node.name}
        </span>
        <span className="query-profile-node-meta">
          自耗时 {formatRunDuration(node.durationMs)} · {formatRunRows(node.rows)} · {formatRunBytes(node.outputBytes)}
        </span>
        {slowest && <span className="query-profile-node-flag">最耗时节点</span>}
      </div>
      <span className="query-profile-bar" aria-hidden="true"><i style={{ width: `${width}%` }} /></span>
      {children.length > 0 && (
        <ul className="query-profile-children">
          {children.map((child) => (
            <OperatorNode
              key={child.nodeId}
              node={child}
              depth={depth + 1}
              maxDurationMs={maxDurationMs}
              slowestNodeId={slowestNodeId}
            />
          ))}
        </ul>
      )}
    </li>
  );
}

/**
 * 算子级 Query Profile：树形结构 + 等价数据表（路线图 5.2.2、12.5）。
 * 算子耗时为自耗时（不含子节点），因此最耗时节点可能出现在深层；
 * 图形本身对辅助技术隐藏，层级、耗时与最耗时标记全部在表格中可读。
 */
export function QueryProfileTree({ tree }: QueryProfileTreeProps) {
  const flat = flattenQueryOperators(tree.roots);
  if (flat.length === 0) return null;
  const slowest = findSlowestQueryOperator(flat, tree.slowestNodeId);
  const maxDurationMs = Math.max(1, ...flat.map((node) => node.durationMs));
  return (
    <div className="query-profile">
      <div className="query-profile-summary">
        <p>
          共 {flat.length} 个算子节点 · 最大深度 {tree.maxDepth || '-'} 层 · 最耗时节点：
          <strong>{slowest ? `${slowest.name}（${formatRunDuration(slowest.durationMs)}，第 ${slowest.depth} 层）` : '无法确定'}</strong>
        </p>
        <div className="query-block-actions">
          {tree.evidence && <EvidenceBadge evidence={tree.evidence} />}
          {tree.evidence && <EvidenceDetail evidence={tree.evidence} summary="Query Profile 证据" />}
        </div>
      </div>
      <div className="query-profile-tree" aria-hidden="true">
        <ul>
          {tree.roots.map((root) => (
            <OperatorNode key={root.nodeId} node={root} depth={1} maxDurationMs={maxDurationMs} slowestNodeId={tree.slowestNodeId} />
          ))}
        </ul>
      </div>
      <div className="query-table-scroll">
        <table className="query-table query-profile-table">
          <caption>算子级 Query Profile 等价数据表：层级、算子、类型、自耗时、行数、输出字节与最耗时标记</caption>
          <thead>
            <tr>
              <th scope="col">层级</th>
              <th scope="col">算子树路径</th>
              <th scope="col">节点 ID</th>
              <th scope="col">类型</th>
              <th scope="col">自耗时</th>
              <th scope="col">行数</th>
              <th scope="col">输出字节</th>
              <th scope="col">最耗时节点</th>
            </tr>
          </thead>
          <tbody>
            {flat.map((node) => {
              const isSlowest = slowest?.nodeId === node.nodeId;
              return (
                <tr key={node.nodeId} className={cx('query-profile-row', isSlowest && 'is-slowest')}>
                  <td>第 {node.depth} 层</td>
                  <th scope="row" style={{ paddingLeft: `${8 + (node.depth - 1) * 12}px` }}>{node.path.join(' → ')}</th>
                  <td><code>{node.nodeId}</code></td>
                  <td>{node.type}</td>
                  <td>{formatRunDuration(node.durationMs)}</td>
                  <td>{formatRunRows(node.rows)}</td>
                  <td>{formatRunBytes(node.outputBytes)}</td>
                  <td>{isSlowest ? '是' : '否'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p className="query-block-note">{tree.note}</p>
    </div>
  );
}
