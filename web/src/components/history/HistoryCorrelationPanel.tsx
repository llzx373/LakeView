import type { DataState, EvidenceMeta, CorrelationChain } from '../../types';
import {
  HISTORY_CORRELATION_FIELDS,
  describeCorrelationIds,
  formatHistoryTimestamp,
  type HistoryCorrelationIds,
} from '../../historySeries';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';

/**
 * 跨组件关联面板。
 *
 * 语义边界（路线图 5.3.4 / 8.1）：这里的节点是按 runId / queryId / snapshotId /
 * assetId / pipelineId 字段相等匹配出来的，不是分布式 Trace。界面必须显著标注
 * 「字段匹配关联 · 非分布式 Trace」，并且不显示任何 traceId。
 */
export interface HistoryCorrelationPanelProps {
  correlation: HistoryCorrelationIds;
  chain: CorrelationChain | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
  onChange: (patch: Partial<HistoryCorrelationIds>) => void;
  onSubmit: () => void;
  onClear: () => void;
}

const KIND_LABELS: Record<string, string> = {
  run: '运行',
  query: '查询',
  'lineage-edge': '血缘边',
  'asset-snapshot': '资产快照',
  pipeline: '链路',
};

export function HistoryCorrelationPanel({
  correlation,
  chain,
  state,
  reason,
  evidence,
  onChange,
  onSubmit,
  onClear,
}: HistoryCorrelationPanelProps) {
  const hasAny = HISTORY_CORRELATION_FIELDS.some((field) => Boolean(correlation[field.key]?.trim()));
  const nodes = chain?.nodes ?? [];
  return (
    <section className="panel history-correlation" aria-label="跨组件关联面板">
      <header className="history-block-head">
        <div>
          <span>CROSS-COMPONENT CORRELATION</span>
          <h3>跨组件关联</h3>
          <p>
            输入任一标识即可沿运行历史、查询历史、血缘 producerId 与资产当前快照回溯字段匹配关联；
            时间顺序来自各节点自身的记录时间。
          </p>
        </div>
        <div className="history-block-actions">
          {evidence && <EvidenceBadge evidence={evidence} />}
          {evidence && <EvidenceDetail evidence={evidence} summary="关联链证据" />}
        </div>
      </header>

      <p className="history-trace-banner" role="note">
        <strong>字段匹配关联 · 非分布式 Trace</strong>
        <span>
          当前控制面没有接入分布式追踪，不产生 traceId，也没有 span 与父子关系。
          同一条链上的节点只是被多个系统用相同标识记录过，不代表同一次请求的因果传播路径。
        </span>
      </p>

      <form
        className="history-correlation-form"
        onSubmit={(event) => { event.preventDefault(); onSubmit(); }}
      >
        {HISTORY_CORRELATION_FIELDS.map((field) => (
          <label key={field.param} className="history-correlation-field">
            <span>{field.label}</span>
            <input
              type="text"
              value={correlation[field.key] ?? ''}
              onChange={(event) => onChange({ [field.key]: event.target.value })}
              placeholder={`可选 · 例如 ${field.key === 'runId' ? 'run-events-20261203-1720' : field.key === 'queryId' ? 'q-orders-daily' : field.key === 'assetId' ? 'orders' : field.key === 'pipelineId' ? 'pl-orders' : '841902761'}`}
              autoComplete="off"
              spellCheck={false}
            />
          </label>
        ))}
        <div className="history-correlation-actions">
          <button type="submit" className="primary-action" disabled={!hasAny}>查询关联链</button>
          <button type="button" className="secondary-action" onClick={onClear} disabled={!hasAny}>清除标识</button>
        </div>
      </form>

      {!hasAny && (
        <p className="history-muted" role="note">
          尚未提供关联标识。也可以从其它页面带着 URL 参数直接链接过来（?page=observability&amp;qtab=history&amp;hrun=…）。
        </p>
      )}

      {hasAny && state !== 'collected' && (
        <DataStatePanel
          state={state}
          reason={reason || `没有找到与 ${describeCorrelationIds(correlation)} 匹配的节点`}
          title="关联链"
        />
      )}

      {hasAny && state === 'collected' && chain && (
        <div className="history-correlation-result">
          <dl className="history-correlation-facts">
            <div><dt>标识</dt><dd>{describeCorrelationIds(correlation)}</dd></div>
            <div><dt>节点</dt><dd>{nodes.length} 个（运行 {chain.coverage.runs} · 查询 {chain.coverage.queries} · 血缘 {chain.coverage.lineageEdges} · 资产快照 {chain.coverage.assetSnapshots} · 链路 {chain.coverage.pipelines}）</dd></div>
            <div><dt>traceState</dt><dd><code>{chain.traceState}</code> · distributedTrace=false</dd></div>
            <div><dt>证据</dt><dd>{chain.evidence?.window || '未声明'}</dd></div>
          </dl>

          <ul className="history-identifier-list" aria-label="标识解析结果">
            {chain.identifiers.map((identifier) => (
              <li key={`${identifier.kind}-${identifier.value}`} className={cx('history-identifier', identifier.resolved ? 'resolved' : 'unresolved')}>
                <code>{identifier.kind}={identifier.value}</code>
                <span>{identifier.resolved ? `命中 ${identifier.matches} 处` : identifier.note || '未命中'}</span>
              </li>
            ))}
          </ul>

          {chain.truncated && <p className="history-insufficient" role="note">{chain.truncatedReason}</p>}
          {chain.missing.length > 0 && (
            <p className="history-muted" role="note">缺失来源：{chain.missing.join(' · ')}</p>
          )}

          <div className="history-table-scroll">
            <table className="history-table history-correlation-table" aria-label="按时间排序的关联链节点">
              <caption>关联链节点按时间升序排列（时间均为 UTC）；匹配字段说明该节点是靠哪个字段命中的，不代表因果关系。</caption>
              <thead>
                <tr>
                  <th scope="col">时间</th>
                  <th scope="col">类型</th>
                  <th scope="col">节点</th>
                  <th scope="col">匹配字段</th>
                  <th scope="col">标识</th>
                </tr>
              </thead>
              <tbody>
                {nodes.map((node) => (
                  <tr key={node.id}>
                    <th scope="row">{node.at ? formatHistoryTimestamp(node.at, 'minute') : '时间未记录'}</th>
                    <td>{KIND_LABELS[node.kind] ?? node.kind}</td>
                    <td>
                      <strong>{node.title}</strong>
                      <small>{node.detail}</small>
                    </td>
                    <td><code>{node.matchField}</code></td>
                    <td>
                      {node.runId && <small>runId={node.runId}</small>}
                      {node.queryId && <small>queryId={node.queryId}</small>}
                      {node.pipelineId && <small>pipelineId={node.pipelineId}</small>}
                      {node.assetId && <small>assetId={node.assetId}</small>}
                      {node.snapshotId && <small>snapshotId={node.snapshotId}</small>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {chain.links.length > 0 && (
            <details className="history-links">
              <summary>查看字段匹配连线（{chain.links.length} 条）</summary>
              <ul>
                {chain.links.map((link) => (
                  <li key={`${link.from}-${link.to}-${link.matchField}`}>
                    <code>{link.from}</code> → <code>{link.to}</code>
                    <span>{link.matchField} · {link.detail}</span>
                  </li>
                ))}
              </ul>
            </details>
          )}
        </div>
      )}
    </section>
  );
}

export default HistoryCorrelationPanel;
