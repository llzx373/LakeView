import { useMemo, useState } from 'react';
import { ChevronRight, RefreshCw } from 'lucide-react';
import type {
  AssetSchema as AssetSchemaModel,
  DataContract,
  DataState,
  EvidenceMeta,
  SchemaChange,
  SchemaChangeRequestBlock,
  SchemaConstraintBlock,
  SchemaLayout,
  SchemaVersion,
  SchemaVersionDiff,
} from '../../types';
import { MISSING_ASSET_VALUE } from '../../assetViews';
import { formatProfileDate } from '../../assetProfile';
import {
  classifyChangeRisk,
  countSchemaColumns,
  describeChangeRequestStatus,
  describeChangeType,
  describeColumnComment,
  describeColumnDefault,
  describeColumnNullability,
  describeColumnStatistics,
  describeColumnType,
  describeConstraintEnforcement,
  describeConstraintKind,
  describeContractEnforceMode,
  describeContractStatus,
  describeDownstreamConfirmations,
  describePartitionField,
  describeSchemaChangeValues,
  describeSortOrder,
  describeViolationLinks,
  flattenSchemaColumns,
  groupSchemaChanges,
  isSchemaColumnVisible,
  summarizeCompatibility,
  summarizeDeprecationWindow,
  summarizeVersionDiff,
} from '../../schemaDiff';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

function BlockEvidence({ evidence, summary }: { evidence?: EvidenceMeta | null; summary: string }) {
  if (!evidence) return <span className="asset-missing">{MISSING_ASSET_VALUE}</span>;
  return (
    <div className="asset-block-evidence">
      <EvidenceBadge evidence={evidence} compact={false} />
      <small className="asset-evidence-source">{evidence.source?.trim() || '来源未标注'}</small>
      <EvidenceDetail evidence={evidence} summary={summary} />
    </div>
  );
}

function Facts({ facts }: { facts: Array<[string, React.ReactNode]> }) {
  return (
    <dl className="asset-facts">
      {facts.map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value || <span className="asset-missing">{MISSING_ASSET_VALUE}</span>}</dd>
        </div>
      ))}
    </dl>
  );
}

function StatusPill({ description }: { description: { label: string; tone: string } }) {
  return <span className={cx('asset-status-pill', description.tone)}>{description.label}</span>;
}

function TagList({ label, items, emptyLabel = '未声明' }: { label: string; items: string[]; emptyLabel?: string }) {
  if (!items.length) return <span className="asset-missing">{emptyLabel}</span>;
  return (
    <ul className="asset-tag-list" aria-label={label}>
      {items.map((item, index) => <li key={`${item}-${index}`}>{item}</li>)}
    </ul>
  );
}

/** 字段表：按嵌套层级拍平，用可展开按钮表达 STRUCT / ARRAY / MAP 的子字段。 */
function ColumnTable({
  columns,
  tableName,
  version,
  defaultsCollected,
  statisticsCollected,
}: {
  columns: SchemaVersion['columns'];
  tableName: string;
  version: string;
  defaultsCollected: boolean;
  statisticsCollected: boolean;
}) {
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const rows = useMemo(() => flattenSchemaColumns(columns), [columns]);
  const rowIds = useMemo(() => new Map(rows.map((row, index) => [row.path, `asset-schema-column-row-${index}`])), [rows]);
  const toggle = (path: string) => {
    setExpanded((current) => {
      const next = new Set(current);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  };
  const nestedCount = rows.filter((row) => row.hasChildren).length;

  return (
    <>
      <div className="asset-schema-scroll" role="region" aria-label="字段定义表容器" tabIndex={0}>
        <table className="asset-schema-table">
          <caption>
            字段定义：{tableName} · {version} · 共 {rows.length} 个字段（含嵌套），{nestedCount} 个字段可展开
          </caption>
          <thead>
            <tr>
              <th scope="col">字段</th>
              <th scope="col">类型</th>
              <th scope="col">可空性</th>
              <th scope="col">默认值</th>
              <th scope="col">注释</th>
              <th scope="col">统计信息</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => {
              const hasChildren = row.hasChildren;
              const isExpanded = expanded.has(row.path);
              const visible = isSchemaColumnVisible(row, expanded);
              const childIds = hasChildren
                ? rows
                  .filter((candidate) => candidate.ancestors.includes(row.path))
                  .map((candidate) => rowIds.get(candidate.path))
                  .filter((id): id is string => Boolean(id))
                  .join(' ')
                : '';
              return (
                <tr key={row.path} id={rowIds.get(row.path)} hidden={!visible} className={cx('asset-schema-row', row.depth > 0 && 'nested')}>
                  <th scope="row">
                    <span className="asset-schema-column" style={{ paddingLeft: `${row.depth * 16}px` }}>
                      {hasChildren ? (
                        <button
                          type="button"
                          className="asset-schema-toggle"
                          aria-expanded={isExpanded}
                          aria-controls={childIds || undefined}
                          aria-label={`${isExpanded ? '收起' : '展开'} ${row.column.name || '未命名列'} 的子字段`}
                          onClick={() => toggle(row.path)}
                        >
                          <ChevronRight size={13} aria-hidden="true" />
                        </button>
                      ) : <span className="asset-schema-toggle-spacer" aria-hidden="true" />}
                      <span className="asset-schema-column-name">{row.column.name?.trim() || '未命名列'}</span>
                      {row.column.partitionKey && <span className="asset-schema-tag">分区键</span>}
                      {hasChildren && <span className="asset-schema-subcount">{row.column.children.length} 个子字段</span>}
                    </span>
                  </th>
                  <td>{describeColumnType(row.column.type).label}</td>
                  <td>{describeColumnNullability(row.column)}</td>
                  <td>{describeColumnDefault(row.column, defaultsCollected)}</td>
                  <td>{describeColumnComment(row.column)}</td>
                  <td>{describeColumnStatistics(row.column, statisticsCollected)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p className="asset-schema-note">
        嵌套层级按 STRUCT / ARRAY&lt;T&gt; / MAP&lt;K,V&gt; 子节点表达；默认值与列统计分别按版本采集状态展示，未采集时不会显示成「无」。
      </p>
    </>
  );
}

function ConstraintTable({ block }: { block: SchemaConstraintBlock }) {
  if (!block.collected) {
    return (
      <>
        <DataStatePanel state="not-collected" title="约束" reason={block.note || '上游没有返回约束定义，不能推断主键或唯一性'} />
        <BlockEvidence evidence={block.evidence} summary="约束证据" />
      </>
    );
  }
  if (!block.items.length) {
    return <p className="asset-schema-empty">已采集约束区块，但该资产没有登记任何约束声明。</p>;
  }
  return (
    <div className="asset-schema-scroll" role="region" aria-label="约束表容器" tabIndex={0}>
      <table className="asset-schema-table">
        <caption>表级约束与强制执行状态（已声明与已强制必须分开看）</caption>
        <thead>
          <tr>
            <th scope="col">约束类型</th>
            <th scope="col">列</th>
            <th scope="col">引用</th>
            <th scope="col">执行状态</th>
            <th scope="col">说明</th>
          </tr>
        </thead>
        <tbody>
          {block.items.map((constraint) => {
            const kind = describeConstraintKind(constraint.kind);
            const enforcement = describeConstraintEnforcement(constraint);
            const reference = constraint.referencedTable
              ? `${constraint.referencedTable}(${(constraint.referencedColumns ?? []).join('、') || MISSING_ASSET_VALUE})`
              : '不适用';
            return (
              <tr key={constraint.id}>
                <th scope="row"><StatusPill description={kind} /></th>
                <td>{constraint.columns?.join('、') || MISSING_ASSET_VALUE}</td>
                <td>{reference}</td>
                <td>
                  <StatusPill description={enforcement} />
                  <small className="asset-fact-note">{enforcement.detail}</small>
                </td>
                <td>
                  {constraint.enforcementNote?.trim() || MISSING_ASSET_VALUE}
                  <EvidenceDetail evidence={constraint.evidence} summary={`${constraint.id} 证据`} />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function LayoutBlock({ layout }: { layout: SchemaLayout }) {
  if (!layout.collected) {
    return (
      <>
        <DataStatePanel state="not-collected" title="分区与布局" reason={layout.note || '上游没有返回分区、聚簇或排序布局'} />
        <BlockEvidence evidence={layout.evidence} summary="分区与布局证据" />
      </>
    );
  }
  return (
    <>
      {layout.partitionFields.length ? (
        <div className="asset-schema-scroll" role="region" aria-label="分区与聚簇转换表容器" tabIndex={0}>
          <table className="asset-schema-table">
            <caption>分区与聚簇转换</caption>
            <thead>
              <tr><th scope="col">源列</th><th scope="col">转换</th><th scope="col">角色</th></tr>
            </thead>
            <tbody>
              {layout.partitionFields.map((field, index) => {
                const description = describePartitionField(field);
                return (
                  <tr key={`${field.sourceColumn}-${field.transform}-${index}`}>
                    <th scope="row">{description.sourceColumn}</th>
                    <td>{description.transform}{description.missingParameter && <small className="asset-fact-note">转换参数未采集</small>}</td>
                    <td>{description.role}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : <p className="asset-schema-empty">已采集布局，但没有声明分区或聚簇转换。</p>}
      <dl className="asset-facts asset-schema-layout-facts">
        <div><dt>聚簇键</dt><dd><TagList label="聚簇键" items={layout.clusterKeys ?? []} emptyLabel="未声明聚簇键" /></dd></div>
        <div>
          <dt>排序键</dt>
          <dd>
            {layout.sortOrders?.length
              ? <ul className="asset-schema-list" aria-label="排序键">{layout.sortOrders.map((sort, index) => <li key={`${sort.column}-${index}`}>{describeSortOrder(sort)}</li>)}</ul>
              : <span className="asset-missing">未声明排序键</span>}
          </dd>
        </div>
      </dl>
      <p className="asset-schema-note">分区字段用于裁剪扫描，聚簇与排序键用于加速查询；三者互不替代。</p>
    </>
  );
}

function VersionHistory({ history }: { history: SchemaVersion[] }) {
  return (
    <ol className="asset-schema-versions">
      {history.map((version, index) => (
        <li key={version.version} className={cx('asset-schema-version', index === 0 && 'current')}>
          <div className="asset-schema-version-head">
            <strong>{version.version}</strong>
            {index === 0 && <span className="asset-schema-tag">当前版本</span>}
            <StatusPill description={describeContractStatus(version.contractStatus)} />
            <small className="asset-schema-version-time">生效 {formatProfileDate(version.effectiveAt)}</small>
          </div>
          <dl className="asset-schema-version-facts">
            <div><dt>变更任务</dt><dd>{version.changeTask?.trim() || MISSING_ASSET_VALUE}</dd></div>
            <div><dt>变更人</dt><dd>{version.changedBy?.trim() || MISSING_ASSET_VALUE}</dd></div>
            <div><dt>变更原因</dt><dd>{version.changeReason?.trim() || MISSING_ASSET_VALUE}</dd></div>
            <div><dt>字段数</dt><dd>{countSchemaColumns(version.columns)} 个（含嵌套）</dd></div>
          </dl>
          <EvidenceDetail evidence={version.evidence} summary={`${version.version} 证据`} />
        </li>
      ))}
    </ol>
  );
}

function DiffTable({ diff }: { diff: SchemaVersionDiff }) {
  const summary = summarizeVersionDiff(diff);
  const grouped = groupSchemaChanges(diff.changes);
  if (!summary.total) {
    return <p className="asset-schema-empty">{summary.note}</p>;
  }
  return (
    <>
      <p className="asset-schema-diff-summary">
        <strong>{summary.note}</strong>
        <span>共 {summary.total} 项变更 · 破坏性 {grouped.breaking.length} 项 · 需审批 {grouped.approval.length} 项 · 兼容 {grouped.compatible.length} 项</span>
      </p>
      <div className="asset-schema-scroll" role="region" aria-label="版本差异表容器" tabIndex={0}>
        <table className="asset-schema-table">
          <caption>{summary.toVersion ? `${summary.fromVersion || '上一版本'} → ${summary.toVersion} 的字段差异` : '版本差异'}</caption>
          <thead>
            <tr>
              <th scope="col">变更</th>
              <th scope="col">字段</th>
              <th scope="col">前值</th>
              <th scope="col">后值</th>
              <th scope="col">风险</th>
            </tr>
          </thead>
          <tbody>
            {diff.changes.map((change, index) => {
              const type = describeChangeType(change.type);
              const risk = classifyChangeRisk(change);
              const values = describeSchemaChangeValues(change);
              return (
                <tr key={`${change.type}-${change.column}-${index}`}>
                  <th scope="row"><StatusPill description={type} /></th>
                  <td>{change.column?.trim() || MISSING_ASSET_VALUE}</td>
                  <td>{values.before}</td>
                  <td>{values.after}{values.note && <small className="asset-fact-note">{values.note}</small>}</td>
                  <td>
                    <StatusPill description={risk} />
                    <small className="asset-fact-note">{risk.detail}</small>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </>
  );
}

function ContractBlock({ contract }: { contract: DataContract }) {
  if (!contract.collected) {
    return (
      <>
        <DataStatePanel state="not-collected" title="数据契约" reason={contract.note || '上游没有返回数据契约，不能推断执行模式与违反记录'} />
        <BlockEvidence evidence={contract.evidence} summary="数据契约证据" />
      </>
    );
  }
  const mode = describeContractEnforceMode(contract.policy.enforceMode);
  return (
    <>
      <Facts facts={[
        ['执行模式', <><StatusPill description={mode} /><small className="asset-fact-note">{mode.detail}</small></>],
        ['契约负责人', contract.policy.owner?.trim() || MISSING_ASSET_VALUE],
        ['最近 7 天违反', `${Math.max(0, contract.policy.violationsLast7d ?? 0)} 条`],
        ['拒绝记录数', `${Math.max(0, contract.policy.rejectedRecords ?? 0)} 条`],
        ['样例违反', <>{contract.policy.sampleViolation?.trim() || '未登记样例（没有可展示的违反）'}</>],
        ['脱敏边界', contract.policy.sampleRedaction?.trim() || MISSING_ASSET_VALUE],
      ]} />
      {contract.note?.trim() && <p className="asset-schema-note">{contract.note.trim()}</p>}
      {contract.violations?.length ? (
        <div className="asset-schema-scroll" role="region" aria-label="契约违反记录表容器" tabIndex={0}>
          <table className="asset-schema-table">
            <caption>数据契约违反记录（样例已脱敏，关联质量事故与链路失败 ID）</caption>
            <thead>
              <tr>
                <th scope="col">规则</th>
                <th scope="col">字段</th>
                <th scope="col">发生时间</th>
                <th scope="col">记录数</th>
                <th scope="col">样例</th>
                <th scope="col">关联</th>
              </tr>
            </thead>
            <tbody>
              {contract.violations.map((violation) => {
                const links = describeViolationLinks(violation);
                return (
                  <tr key={violation.id}>
                    <th scope="row"><code>{violation.rule || MISSING_ASSET_VALUE}</code></th>
                    <td>{violation.column?.trim() || MISSING_ASSET_VALUE}</td>
                    <td>{formatProfileDate(violation.occurredAt)}</td>
                    <td>{Math.max(0, violation.recordCount ?? 0)}</td>
                    <td>
                      <code>{violation.sample?.trim() || MISSING_ASSET_VALUE}</code>
                      <small className="asset-fact-note">{violation.sampleRedacted ? '样例已脱敏' : '样例未标记脱敏，请勿据此判断真实数据'}</small>
                      <EvidenceDetail evidence={violation.evidence} summary={`${violation.id} 证据`} />
                    </td>
                    <td className={cx(!links.hasQualityIncident && !links.hasPipelineFailure && 'asset-missing')}>{links.text}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : <p className="asset-schema-empty">已采集契约区块，但当前窗口没有登记违反记录。</p>}
    </>
  );
}

function RequestBlock({ block }: { block: SchemaChangeRequestBlock }) {
  if (!block.collected) {
    return (
      <>
        <DataStatePanel state="not-collected" title="变更审批" reason={block.note || '上游没有返回变更申请，不能推断审批状态与弃用周期'} />
        <BlockEvidence evidence={block.evidence} summary="变更审批证据" />
      </>
    );
  }
  if (!block.items.length) {
    return <p className="asset-schema-empty">{block.note?.trim() || '已采集审批区块，但当前没有待审批变更。'}</p>;
  }
  return (
    <div className="asset-schema-requests">
      {block.items.map((request) => {
        const status = describeChangeRequestStatus(request.status);
        const downstream = describeDownstreamConfirmations(request);
        const deprecation = summarizeDeprecationWindow(request.deprecation);
        const deprecationText = deprecation.declared
          ? `${deprecation.start ? formatProfileDate(deprecation.start) : '开始时间未采集'} → ${deprecation.end ? formatProfileDate(deprecation.end) : '结束时间未采集'}`
          : '未登记弃用周期';
        return (
          <article className="asset-schema-request" key={request.id}>
            <header className="asset-schema-request-head">
              <h3>{request.title?.trim() || request.id}</h3>
              <StatusPill description={status} />
            </header>
            <Facts facts={[
              ['申请 ID', request.id],
              ['申请人', request.requester?.trim() || MISSING_ASSET_VALUE],
              ['提交时间', formatProfileDate(request.submittedAt)],
              ['下游确认', <>{downstream.text}{downstream.unknown ? '' : `（${Math.round((downstream.ratio ?? 0) * 100)}%）`}</>],
              ['弃用周期', <>{deprecationText}{request.deprecation?.note?.trim() && <small className="asset-fact-note">{request.deprecation.note.trim()}</small>}</>],
            ]} />
            {request.changes?.length ? (
              <ul className="asset-schema-request-changes" aria-label={`${request.title || request.id} 的变更清单`}>
                {request.changes.map((change: SchemaChange, index) => {
                  const type = describeChangeType(change.type);
                  const risk = classifyChangeRisk(change);
                  return (
                    <li key={`${change.column}-${index}`}>
                      <StatusPill description={type} />
                      <strong>{change.column?.trim() || MISSING_ASSET_VALUE}</strong>
                      <StatusPill description={risk} />
                    </li>
                  );
                })}
              </ul>
            ) : <p className="asset-schema-empty">变更清单未采集。</p>}
            <EvidenceDetail evidence={request.evidence} summary={`${request.id} 证据`} />
            {request.deprecation && <EvidenceDetail evidence={request.deprecation.evidence} summary={`${request.id} 弃用周期证据`} />}
          </article>
        );
      })}
    </div>
  );
}

interface AssetSchemaProps {
  assetName: string;
  schema: AssetSchemaModel | null;
  state: DataState;
  reason: string;
  /** Record[AssetSchema] 外壳里的证据；明细缺失时仍可用于说明检索口径。 */
  recordEvidence?: EvidenceMeta | null;
  onRetry?: () => void;
}

/**
 * 「Schema」页签：按路线图 5.1.5 分块展示完整字段、约束、分区布局、版本历史与差异、
 * 兼容性判定、数据契约与变更审批/弃用周期。
 * 每个区块都带来源徽章；没有数据时显示对应的未采集状态，不用静态标签承担结论。
 */
export function AssetSchema({ assetName, schema, state, reason, recordEvidence, onRetry }: AssetSchemaProps) {
  const effectiveState: DataState = state === 'collected' && !schema ? 'empty' : state;
  const collected = effectiveState === 'collected' && schema !== null;
  const compatibility = summarizeCompatibility(schema?.compatibility ?? null, schema?.diff?.changes ?? null);
  const columnCount = schema ? countSchemaColumns(schema.currentVersion?.columns) : 0;

  return (
    <div className="asset-schema">
      {!collected && (
        <div className="asset-schema-state">
          <DataStatePanel state={effectiveState} title="Schema 明细" reason={reason} />
          {recordEvidence && <EvidenceDetail evidence={recordEvidence} summary="Schema 检索证据" />}
          {onRetry && <button type="button" className="secondary-action asset-retry" onClick={onRetry}><RefreshCw size={14} aria-hidden="true" />重新加载 Schema</button>}
        </div>
      )}

      {collected && schema && (
        <>
          {schema.note?.trim() && <p className="asset-schema-note asset-schema-global-note">{schema.note.trim()}</p>}

          <div className="asset-schema-summary">
            <section className="panel asset-block" aria-labelledby="asset-schema-current-heading">
              <header className="asset-block-head">
                <h2 id="asset-schema-current-heading">当前版本</h2>
                <BlockEvidence evidence={schema.evidence} summary="Schema 证据" />
              </header>
              <Facts facts={[
                ['当前版本', <><strong className="asset-fact-strong">{schema.currentVersion.version || MISSING_ASSET_VALUE}</strong><StatusPill description={describeContractStatus(schema.currentVersion.contractStatus)} /></>],
                ['生效时间', formatProfileDate(schema.currentVersion.effectiveAt)],
                ['变更任务', schema.currentVersion.changeTask?.trim() || MISSING_ASSET_VALUE],
                ['变更人', schema.currentVersion.changedBy?.trim() || MISSING_ASSET_VALUE],
                ['变更原因', schema.currentVersion.changeReason?.trim() || MISSING_ASSET_VALUE],
                ['字段总数', `${columnCount} 个（含嵌套）`],
                ['默认值定义', schema.currentVersion.defaultsCollected ? '已采集' : MISSING_ASSET_VALUE],
                ['列统计信息', schema.currentVersion.statisticsCollected ? '已采集' : MISSING_ASSET_VALUE],
              ]} />
            </section>

            <section className="panel asset-block" aria-labelledby="asset-schema-compat-heading">
              <header className="asset-block-head">
                <h2 id="asset-schema-compat-heading">兼容性判定</h2>
                <BlockEvidence evidence={schema.compatibility.evidence} summary="兼容性判定证据" />
              </header>
              <div className="asset-schema-verdict">
                <StatusPill description={compatibility} />
                <p>{compatibility.detail}</p>
              </div>
              <Facts facts={[
                ['向后兼容（新 Schema 读旧数据）', compatibility.backward === null ? MISSING_ASSET_VALUE : compatibility.backward ? '是' : '否'],
                ['向前兼容（旧 Schema 读新数据）', compatibility.forward === null ? MISSING_ASSET_VALUE : compatibility.forward ? '是' : '否'],
                ['契约审批', compatibility.known ? (compatibility.requiresApproval ? '需要' : '不需要') : MISSING_ASSET_VALUE],
                ['判定来源', compatibility.source === 'server' ? '服务端判定' : compatibility.source === 'local' ? '前端按差异兜底' : MISSING_ASSET_VALUE],
              ]} />
              {compatibility.reasons.length
                ? <ul className="asset-schema-reasons" aria-label="兼容性判定理由">{compatibility.reasons.map((reason, index) => <li key={`${index}-${reason}`}>{reason}</li>)}</ul>
                : <p className="asset-schema-empty">上游没有返回逐条兼容性理由。</p>}
            </section>
          </div>

          <section className="panel asset-block" aria-labelledby="asset-schema-columns-heading">
            <header className="asset-block-head">
              <h2 id="asset-schema-columns-heading">字段定义</h2>
              <BlockEvidence evidence={schema.currentVersion.evidence} summary="字段定义证据" />
            </header>
            <ColumnTable
              columns={schema.currentVersion.columns ?? []}
              tableName={assetName}
              version={schema.currentVersion.version || MISSING_ASSET_VALUE}
              defaultsCollected={schema.currentVersion.defaultsCollected}
              statisticsCollected={schema.currentVersion.statisticsCollected}
            />
          </section>

          <section className="panel asset-block" aria-labelledby="asset-schema-constraints-heading">
            <header className="asset-block-head">
              <h2 id="asset-schema-constraints-heading">约束与强制执行</h2>
              <BlockEvidence evidence={schema.constraints.evidence} summary="约束证据" />
            </header>
            <ConstraintTable block={schema.constraints} />
          </section>

          <section className="panel asset-block" aria-labelledby="asset-schema-layout-heading">
            <header className="asset-block-head">
              <h2 id="asset-schema-layout-heading">分区、聚簇与排序</h2>
              <BlockEvidence evidence={schema.layout.evidence} summary="分区与布局证据" />
            </header>
            <LayoutBlock layout={schema.layout} />
          </section>

          <section className="panel asset-block" aria-labelledby="asset-schema-versions-heading">
            <header className="asset-block-head">
              <h2 id="asset-schema-versions-heading">版本历史</h2>
              <BlockEvidence evidence={schema.currentVersion.evidence} summary="版本历史证据" />
            </header>
            <VersionHistory history={schema.history ?? []} />
          </section>

          <section className="panel asset-block" aria-labelledby="asset-schema-diff-heading">
            <header className="asset-block-head">
              <h2 id="asset-schema-diff-heading">版本差异</h2>
              <BlockEvidence evidence={schema.diff.evidence} summary="版本差异证据" />
            </header>
            <DiffTable diff={schema.diff} />
          </section>

          <section className="panel asset-block" aria-labelledby="asset-schema-contract-heading">
            <header className="asset-block-head">
              <h2 id="asset-schema-contract-heading">数据契约</h2>
              <BlockEvidence evidence={schema.contract.evidence} summary="数据契约证据" />
            </header>
            <ContractBlock contract={schema.contract} />
          </section>

          <section className="panel asset-block" aria-labelledby="asset-schema-requests-heading">
            <header className="asset-block-head">
              <h2 id="asset-schema-requests-heading">变更审批与弃用周期</h2>
              <BlockEvidence evidence={schema.pendingRequests.evidence} summary="变更审批证据" />
            </header>
            <RequestBlock block={schema.pendingRequests} />
          </section>
        </>
      )}
    </div>
  );
}
