import { useCallback } from 'react';
import type { ReactNode } from 'react';
import { AlertTriangle, Database, Network, RefreshCw, ShieldCheck } from 'lucide-react';
import type {
  DataState,
  EvidenceMeta,
  FederationConnection,
  InteropBlock,
  InteropBoundary as InteropBoundaryPayload,
  InteropCatalogOwnership,
  InteropCatalogSync,
  InteropCostAndEgressRisk,
  InteropEngineAccessMatrix,
  InteropResponsibilityMatrix,
  InteropStorageBoundary,
  InteropTableTypeSummary,
  InteropWriteConflictState,
} from '../../types';
import { useResource } from '../../useResource';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { formatRunTimestamp } from '../../pipelineRuns';
import {
  countUndefinedResponsibility,
  describeAccessIntent,
  describeAccessPath,
  describeCatalogSyncMode,
  describeCatalogSyncState,
  describeCatalogType,
  describeCredentialMode,
  describeMetadataPointerManager,
  describeResponsibilityArea,
  describeResponsibilityOwner,
  describeStorageSystem,
  describeTableType,
  describeTableTypeCount,
  formatCallsPerDay,
  formatInteropDuration,
  formatSyncInterval,
  summarizeEgressRisk,
  summarizeEngineCapability,
  summarizeEngineMatrix,
  summarizeInteropAvailability,
} from '../../interopBoundary';

export interface InteropBoundaryProps {
  connection: FederationConnection;
}

/**
 * 连接与联邦 · 互操作与责任边界（路线图 5.2.6）。
 * 数据全部来自独立 GET：GET /api/v1/federation/connections/{id}/interop 返回 Record[InteropBoundary]，
 * 不进入 2 秒 SSE 快照。每个区块独立展示 collected 标记、证据与未采集原因；
 * 责任未界定保持为「未界定」，只读意图与远端强制只读分开描述。
 */
export function InteropBoundary({ connection }: InteropBoundaryProps) {
  const encodedId = encodeURIComponent(connection.id);
  const interop = useResource<InteropBoundaryPayload>(`/api/v1/federation/connections/${encodedId}/interop`, { shape: 'record' });
  const refresh = useCallback(() => {
    void interop.reload();
  }, [interop]);
  return (
    <InteropBoundaryView
      connection={connection}
      boundary={interop.record}
      state={interop.state}
      reason={interop.reason}
      evidence={interop.evidence}
      onRefresh={refresh}
    />
  );
}

export interface InteropBoundaryViewProps {
  connection: FederationConnection;
  boundary: InteropBoundaryPayload | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
  onRefresh: () => void;
}

/** 纯展示视图：不发起请求，便于 SSR 语义测试与后续复用。 */
export function InteropBoundaryView({ connection, boundary, state, reason, evidence, onRefresh }: InteropBoundaryViewProps) {
  const access = describeAccessIntent(boundary?.access ?? connection.access, boundary?.readOnlyIntentVerified ?? false);
  const availability = summarizeInteropAvailability(boundary);
  const responsibility = countUndefinedResponsibility(boundary?.responsibilityMatrix.value?.items);
  return (
    <section className="panel interop-boundary" id="federation-interop" aria-label={`${connection.name} 互操作与责任边界`}>
      <header className="interop-header">
        <div className="interop-header-title">
          <span>OPEN TABLE INTEROP</span>
          <h2>互操作与责任边界</h2>
          <p>谁持有 Catalog、数据在哪里、哪个引擎能读写、同步走到哪一步、哪些责任仍未界定 —— 每个区块独立展示采集状态与证据。</p>
        </div>
        <div className="interop-header-actions">
          {boundary && <EvidenceBadge evidence={boundary.evidence} />}
          {boundary && <EvidenceDetail evidence={boundary.evidence} summary="互操作证据" />}
          <button type="button" className="secondary-action" onClick={onRefresh}>
            <RefreshCw size={14} aria-hidden="true" />刷新
          </button>
        </div>
      </header>

      {connection.kind === 'fdw' && (
        <p className="interop-fdw-note" role="note">
          <Network size={15} aria-hidden="true" />
          <span><strong>FDW 连接不管理表格式生命周期：</strong>Catalog 所有权、存储边界、表类型责任与写冲突不适用；未采集不代表没有风险，也不会被展示为健康。</span>
        </p>
      )}

      {boundary ? (
        <>
          <dl className="interop-facts">
            <div>
              <dt>访问意图</dt>
              <dd className={cx('interop-value', access.tone)}>{access.label}</dd>
              <small>{access.hint}</small>
            </div>
            <div>
              <dt>区块采集情况</dt>
              <dd>{availability.text}</dd>
              <small>{availability.missing.length ? `未采集：${availability.missing.join('、')}` : '全部区块已采集'}</small>
            </div>
            <div>
              <dt>责任界定</dt>
              <dd className={cx('interop-value', responsibility.undefined > 0 || responsibility.total === 0 ? 'warning' : 'positive')}>
                {responsibility.total === 0 ? '责任矩阵未采集' : responsibility.text}
              </dd>
              <small>{responsibility.total === 0 ? '未采集不等于责任齐全，也不能默认归给平台' : '未界定项必须由责任人补齐'}</small>
            </div>
          </dl>
          <p className="interop-access-note">
            <ShieldCheck size={14} aria-hidden="true" />
            <span>{boundary.accessNote?.trim() || '只读意图不等于远端已强制只读：访问模式需由远端授权与运行证据共同确认。'}</span>
          </p>
          {boundary.note?.trim() && <p className="interop-note">{boundary.note}</p>}

          <div className="interop-grid">
            <InteropCard eyebrow="CATALOG OWNERSHIP" title="Catalog 所有权" hint="类型、Owner、metadata pointer 管理者与管理范围" block={boundary.catalogOwnership}>
              {(value: InteropCatalogOwnership) => <CatalogOwnershipContent value={value} />}
            </InteropCard>
            <InteropCard eyebrow="STORAGE BOUNDARY" title="存储边界" hint="数据与元数据位置、存储 Owner、跨账户与托管 / 外部边界" block={boundary.storageBoundary}>
              {(value: InteropStorageBoundary) => <StorageBoundaryContent value={value} />}
            </InteropCard>
            <InteropCard eyebrow="CATALOG SYNC" title="Catalog 同步" hint="方式、间隔、最近刷新、延迟、游标与错误清单；三态严格区分" block={boundary.catalogSync}>
              {(value: InteropCatalogSync) => <CatalogSyncContent value={value} />}
            </InteropCard>
            <InteropCard eyebrow="WRITE CONFLICTS" title="写冲突与提交失败" hint="跨引擎写冲突、提交失败原因与仅建议的处置建议" block={boundary.writeConflicts}>
              {(value: InteropWriteConflictState) => <WriteConflictContent value={value} />}
            </InteropCard>
            <InteropCard eyebrow="COST & EGRESS" title="成本与 Egress 风险" hint="自动刷新与外部查询费用归属、跨云 / 跨区域 / 公网风险（估算口径，非账单）" block={boundary.costEgress} wide>
              {(value: InteropCostAndEgressRisk) => <CostEgressContent value={value} />}
            </InteropCard>
            <InteropCard eyebrow="ENGINE ACCESS" title="引擎读写矩阵" hint="哪个引擎能读、哪个能写、走哪条访问路径、是否经过凭证下发" block={boundary.engineAccess} wide>
              {(value: InteropEngineAccessMatrix) => <EngineMatrixContent value={value} />}
            </InteropCard>
            <InteropCard eyebrow="TABLE TYPE RESPONSIBILITY" title="表类型责任" hint="托管表、外部表与外部目录表的数量与存储 / 元数据 / 删除责任差异" block={boundary.tableTypes} wide>
              {(value: InteropTableTypeSummary) => <TableTypeContent value={value} />}
            </InteropCard>
            <InteropCard eyebrow="RESPONSIBILITY MATRIX" title="责任矩阵" hint="逐项责任人；未界定项醒目保留，不默认归给平台" block={boundary.responsibilityMatrix} wide>
              {(value: InteropResponsibilityMatrix) => <ResponsibilityMatrixContent value={value} />}
            </InteropCard>
          </div>
        </>
      ) : (
        <>
          {evidence && (
            <div className="interop-fallback-evidence">
              <EvidenceBadge evidence={evidence} />
              <EvidenceDetail evidence={evidence} summary="互操作与责任边界证据" />
            </div>
          )}
          <DataStatePanel state={state} reason={reason} title="互操作与责任边界" />
        </>
      )}
    </section>
  );
}

function InteropCard<T>({ eyebrow, title, hint, block, wide = false, children }: {
  eyebrow: string;
  title: string;
  hint?: string;
  block?: InteropBlock<T> | null;
  wide?: boolean;
  children: (value: T) => ReactNode;
}) {
  return (
    <section className={cx('interop-card', wide && 'is-wide')} aria-label={title}>
      <header className="interop-card-head">
        <div>
          <span>{eyebrow}</span>
          <h3>{title}</h3>
          {hint && <p>{hint}</p>}
        </div>
        <div className="interop-card-actions">
          {block && <EvidenceBadge evidence={block.evidence} />}
          {block && <EvidenceDetail evidence={block.evidence} summary={`${title}证据`} />}
        </div>
      </header>
      {block?.collected && block.value !== null && block.value !== undefined
        ? children(block.value)
        : <DataStatePanel state="not-collected" title={title} reason={block?.reason} />}
    </section>
  );
}

function CatalogOwnershipContent({ value }: { value: InteropCatalogOwnership }) {
  return (
    <>
      <dl className="interop-facts compact">
        <div><dt>Catalog 类型</dt><dd>{describeCatalogType(value.catalogType)}</dd></div>
        <div><dt>Catalog Owner</dt><dd>{value.catalogOwner?.trim() || '未采集'}</dd></div>
        <div><dt>Metadata pointer 管理者</dt><dd>{describeMetadataPointerManager(value.metadataPointerManager)}</dd></div>
        <div><dt>管理范围</dt><dd>{`${value.databaseCount} 个数据库 · ${value.tableCount} 张表`}</dd></div>
      </dl>
      {value.scopeNote?.trim() && <p className="interop-note">{value.scopeNote}</p>}
      {value.note?.trim() && <p className="interop-note muted">{value.note}</p>}
    </>
  );
}

function StorageBoundaryContent({ value }: { value: InteropStorageBoundary }) {
  return (
    <>
      <dl className="interop-facts compact">
        <div><dt>数据文件位置</dt><dd><code>{value.dataLocationPrefix?.trim() || '未采集'}</code></dd></div>
        <div><dt>元数据位置</dt><dd><code>{value.metadataLocationPrefix?.trim() || '未采集'}</code></dd></div>
        <div><dt>存储系统</dt><dd>{describeStorageSystem(value.storageSystem)}</dd></div>
        <div><dt>存储 Owner</dt><dd>{value.storageOwner?.trim() || '未采集'}</dd></div>
        <div><dt>跨账户</dt><dd>{value.crossAccount ? '是 · 需存储桶策略与密钥授权' : '否'}</dd></div>
        <div><dt>存储边界</dt><dd>{value.managedStorage ? '托管存储 · 平台负责' : '外部存储 · 存储 Owner 负责'}</dd></div>
      </dl>
      {value.boundaryNote?.trim() && <p className="interop-note">{value.boundaryNote}</p>}
      {value.note?.trim() && <p className="interop-note muted">{value.note}</p>}
    </>
  );
}

function CatalogSyncContent({ value }: { value: InteropCatalogSync }) {
  const sync = describeCatalogSyncState(value.state);
  const errors = value.errors ?? [];
  const notConfigured = sync.state === 'not-configured';
  return (
    <>
      <div className="interop-state-line">
        <span className={cx('interop-state-pill', sync.tone)}>{sync.label}</span>
        <small>{sync.hint}</small>
      </div>
      <dl className="interop-facts compact">
        <div><dt>同步方式</dt><dd>{describeCatalogSyncMode(value.mode)}</dd></div>
        <div><dt>同步间隔</dt><dd>{formatSyncInterval(value.intervalSeconds)}</dd></div>
        <div><dt>最近刷新</dt><dd>{notConfigured ? '未配置同步' : formatRunTimestamp(value.lastRefreshAt)}</dd></div>
        <div><dt>同步延迟</dt><dd>{notConfigured ? '未配置同步' : formatInteropDuration(value.lagSeconds)}</dd></div>
        <div><dt>同步游标</dt><dd><code>{value.cursor?.trim() || (notConfigured ? '未配置同步' : '未采集')}</code></dd></div>
        <div><dt>错误记录</dt><dd>{errors.length > 0 ? `${errors.length} 条` : sync.collected ? '0 条（已采集）' : '未采集'}</dd></div>
      </dl>
      <p className="interop-note">{value.stateReason?.trim() || '同步状态原因未记录'}</p>
      {errors.length > 0 && (
        <ul className="interop-error-list" aria-label="Catalog 同步错误清单">
          {errors.map((error, index) => (
            <li key={`${error.code}-${index}`}>
              <span className={cx('interop-error-code', error.retryable ? 'is-retryable' : 'is-terminal')}>
                <AlertTriangle size={12} aria-hidden="true" />{error.code || '未命名错误'}
              </span>
              <p>{error.message?.trim() || '错误说明未采集'}</p>
              <small>{formatRunTimestamp(error.occurredAt)} · {error.retryable ? '可重试' : '不可自动重试'}</small>
            </li>
          ))}
        </ul>
      )}
      {value.note?.trim() && <p className="interop-note muted">{value.note}</p>}
    </>
  );
}

function WriteConflictContent({ value }: { value: InteropWriteConflictState }) {
  const reasons = value.failureReasons ?? [];
  const engines = (value.engines ?? []).filter((engine) => engine.trim() !== '');
  return (
    <>
      <dl className="interop-facts compact">
        <div><dt>跨引擎写冲突</dt><dd className={cx('interop-value', value.conflictCount > 0 ? 'warning' : 'positive')}>{`${value.conflictCount} 次`}</dd></div>
        <div><dt>最近冲突</dt><dd>{value.conflictCount > 0 ? formatRunTimestamp(value.lastConflictAt) : '无已采集冲突'}</dd></div>
        <div><dt>提交失败</dt><dd className={cx('interop-value', value.commitFailureCount > 0 ? 'danger' : 'positive')}>{`${value.commitFailureCount} 次`}</dd></div>
        <div><dt>涉及引擎</dt><dd>{engines.length ? engines.join('、') : '未采集'}</dd></div>
      </dl>
      {reasons.length > 0 && (
        <ul className="interop-reason-list" aria-label="提交失败原因">
          {reasons.map((reason) => <li key={reason}>{reason}</li>)}
        </ul>
      )}
      <p className="interop-advisory">
        <span className={cx('interop-advisory-tag', !value.advisoryOnly && 'is-warning')}>
          {value.advisoryOnly ? '仅建议 · 未执行' : '建议未标记为仅建议 · 需复核'}
        </span>
        <span>{value.advisory?.trim() || '未提供处置建议'}</span>
      </p>
      {value.note?.trim() && <p className="interop-note muted">{value.note}</p>}
    </>
  );
}

function CostEgressContent({ value }: { value: InteropCostAndEgressRisk }) {
  const egress = summarizeEgressRisk(value.egress);
  return (
    <>
      <div className="interop-cost-grid">
        <div className="interop-cost-block">
          <h4>自动刷新</h4>
          <p>{value.refreshCost.basis?.trim() || '口径未采集'}</p>
          <dl className="interop-inline-facts">
            <div><dt>估算调用量</dt><dd>{formatCallsPerDay(value.refreshCost.callsPerDay)}</dd></div>
            <div><dt>费用归属</dt><dd>{value.refreshCost.costOwner?.trim() || '未采集'}</dd></div>
          </dl>
          {value.refreshCost.note?.trim() && <small>{value.refreshCost.note}</small>}
        </div>
        <div className="interop-cost-block">
          <h4>外部引擎查询</h4>
          <p>{value.queryCost.basis?.trim() || '口径未采集'}</p>
          <dl className="interop-inline-facts">
            <div><dt>估算调用量</dt><dd>{formatCallsPerDay(value.queryCost.callsPerDay)}</dd></div>
            <div><dt>费用归属</dt><dd>{value.queryCost.costOwner?.trim() || '未采集'}</dd></div>
          </dl>
          {value.queryCost.note?.trim() && <small>{value.queryCost.note}</small>}
        </div>
      </div>
      <div className="interop-egress-block">
        <div className="interop-egress-head">
          <span className={cx('interop-risk-pill', egress.tone)}>{egress.label}</span>
          <span>{egress.channelsText}</span>
          <span className={cx('interop-approval', egress.requiresApproval && 'is-required')}>{egress.approvalText}</span>
        </div>
        <p>{egress.description || 'Egress 风险说明未采集'}</p>
        {value.egress?.note?.trim() && <small>{value.egress.note}</small>}
      </div>
      <p className="interop-billing-note">
        <Database size={14} aria-hidden="true" />
        <span><strong>估算口径 · 非账单：</strong>{value.billingNote?.trim() || '成本口径未采集'}</span>
      </p>
    </>
  );
}

function EngineMatrixContent({ value }: { value: InteropEngineAccessMatrix }) {
  const engines = value.engines ?? [];
  const summary = summarizeEngineMatrix(engines);
  return (
    <>
      <p className="interop-summary-line">{summary.text}</p>
      <div className="interop-table-scroll">
        <table className="interop-table">
          <caption>引擎读写矩阵：引擎、能力摘要、可读、可写、访问路径、凭证下发方式与写入约束</caption>
          <thead>
            <tr>
              <th scope="col">引擎</th>
              <th scope="col">能力摘要</th>
              <th scope="col">可读</th>
              <th scope="col">可写</th>
              <th scope="col">访问路径</th>
              <th scope="col">凭证下发</th>
              <th scope="col">写入约束</th>
            </tr>
          </thead>
          <tbody>
            {engines.map((engine) => {
              const capability = summarizeEngineCapability(engine);
              const credential = describeCredentialMode(engine.credentialMode);
              const constraints = (engine.writeConstraints ?? []).filter((constraint) => constraint.trim() !== '');
              return (
                <tr key={engine.engineId}>
                  <th scope="row">{engine.engineName?.trim() || engine.engineId}<small>{engine.engineId}</small></th>
                  <td><span className={cx('interop-capability', capability.tone)}>{capability.label}</span></td>
                  <td>{engine.readable ? '可读' : '不可读'}</td>
                  <td>{engine.writable ? '可写' : '不可写'}</td>
                  <td>{describeAccessPath(engine.accessPath)}</td>
                  <td><span title={credential.hint}>{credential.label}</span></td>
                  <td>{engine.writable ? '—' : constraints.length ? constraints.join('；') : '未说明写入约束'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {summary.missingConstraints.length > 0 && (
        <p className="interop-warning-line" role="note">
          <AlertTriangle size={14} aria-hidden="true" />
          <span>{summary.missingConstraints.join('、')} 不可写但未说明写入约束，需补齐后再确认访问边界。</span>
        </p>
      )}
      {value.note?.trim() && <p className="interop-note muted">{value.note}</p>}
    </>
  );
}

function TableTypeContent({ value }: { value: InteropTableTypeSummary }) {
  const tables = value.tables ?? [];
  return (
    <>
      <div className="interop-table-scroll">
        <table className="interop-table">
          <caption>表类型责任：托管表、外部表与外部目录表的数量、存储 / 元数据 / 删除责任与差异</caption>
          <thead>
            <tr>
              <th scope="col">表类型</th>
              <th scope="col">数量</th>
              <th scope="col">存储责任</th>
              <th scope="col">元数据责任</th>
              <th scope="col">删除责任</th>
              <th scope="col">责任差异</th>
            </tr>
          </thead>
          <tbody>
            {tables.map((row) => {
              const storage = describeResponsibilityOwner(row.storageOwner);
              const metadata = describeResponsibilityOwner(row.metadataOwner);
              const deletion = describeResponsibilityOwner(row.deleteOwner);
              return (
                <tr key={row.tableType}>
                  <th scope="row">{describeTableType(row.tableType)}<small>{row.tableType}</small></th>
                  <td>
                    <span className="interop-count">{row.count}</span>
                    <small className="interop-count-note">{describeTableTypeCount(row.localAssetIds)}</small>
                  </td>
                  <td><span className={cx('interop-owner', storage.undefined && 'is-undefined')}>{storage.label}</span></td>
                  <td><span className={cx('interop-owner', metadata.undefined && 'is-undefined')}>{metadata.label}</span></td>
                  <td><span className={cx('interop-owner', deletion.undefined && 'is-undefined')}>{deletion.label}</span></td>
                  <td>{row.difference?.trim() || '责任差异未采集'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {value.note?.trim() && <p className="interop-note">{value.note}</p>}
    </>
  );
}

function ResponsibilityMatrixContent({ value }: { value: InteropResponsibilityMatrix }) {
  const items = value.items ?? [];
  const summary = countUndefinedResponsibility(items);
  return (
    <>
      <div className="interop-state-line">
        <span className={cx('interop-state-pill', summary.undefined > 0 ? 'warning' : 'positive')}>{summary.text}</span>
        <small>{summary.undefined > 0 ? '未界定项需由责任人补齐；不能默认归给本地平台' : '责任归属已逐项登记'}</small>
      </div>
      <div className="interop-table-scroll">
        <table className="interop-table">
          <caption>责任矩阵：Catalog 元数据、数据文件、权限策略、备份、Fail-safe、恢复与维护的责任人</caption>
          <thead>
            <tr>
              <th scope="col">责任项</th>
              <th scope="col">责任人</th>
              <th scope="col">说明</th>
            </tr>
          </thead>
          <tbody>
            {items.map((item) => {
              const owner = describeResponsibilityOwner(item.owner);
              const undefined = owner.undefined || item.undefined === true;
              return (
                <tr key={item.area} className={cx(undefined && 'is-undefined')}>
                  <th scope="row">{describeResponsibilityArea(item.area)}<small>{item.area}</small></th>
                  <td>
                    <span className={cx('interop-owner', undefined && 'is-undefined')}>{owner.label}</span>
                    {item.ownerNote?.trim() && <small>{item.ownerNote}</small>}
                  </td>
                  <td>{item.detail?.trim() || '责任说明未采集'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {value.note?.trim() && <p className="interop-note">{value.note}</p>}
    </>
  );
}

export default InteropBoundary;
