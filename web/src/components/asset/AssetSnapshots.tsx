import { useCallback, useState } from 'react';
import type { ReactNode } from 'react';
import { AlertTriangle, FileClock, GitBranch, RefreshCw, ShieldAlert, Tag } from 'lucide-react';
import type {
  AutoMaintenance,
  DataState,
  EvidenceMeta,
  MaintenanceDetail,
  MaintenanceHistory,
  MaintenanceOperationOption,
  MaintenanceRequest,
  MaintenanceRequestInput,
  SnapshotDetail,
  SnapshotList,
  SnapshotRefs,
  SnapshotRetention,
  TableFileStats,
  TablePartitionStats,
  TableSnapshot,
  MetadataState,
  RecordEnvelope,
  TimeTravelRange,
} from '../../types';
import {
  SNAPSHOT_LIMIT_OPTIONS,
  buildFileSizeBucketRows,
  describeAutoMaintenanceScope,
  describeExpiringSnapshot,
  describeHottestPartition,
  describeMaintenanceCost,
  describeMaintenanceDuration,
  describeMaintenanceOperation,
  describeMaintenanceResult,
  describeMaintenanceSkip,
  describeMaintenanceTrigger,
  describePartitionSkew,
  describeRetentionPolicy,
  describeSnapshotOperation,
  describeSnapshotRef,
  describeSnapshotRowState,
  describeTimeTravelRange,
  formatFileSize,
  formatSnapshotCount,
  formatSnapshotTimestamp,
  summarizeFileHealth,
  summarizeSnapshotAvailability,
} from '../../snapshotHealth';
import { describeTableType } from '../../assetProfile';
import { formatRunTimestamp } from '../../pipelineRuns';
import { MISSING_ASSET_VALUE } from '../../assetViews';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { MaintenanceRequestDialog } from './MaintenanceRequestDialog';

export interface AssetSnapshotsProps {
  assetId: string;
  assetName: string;
  detail: SnapshotDetail | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  maintenance: MaintenanceDetail | null;
  maintenanceState: DataState;
  maintenanceReason: string;
  maintenanceEvidence?: EvidenceMeta | null;
  limit: number;
  onLimitChange: (limit: number) => void;
  onRetry: () => void;
}

/**
 * 资产 · 快照与维护页签（路线图 5.2.1、7.1、12.3）。
 * 数据来自两个独立 GET，不进入 2 秒 SSE 快照；每块独立展示采集状态与证据。
 * 「申请维护」只登记待审批申请，绝不执行 optimize / compact / vacuum / expire / rewrite / analyze。
 */
export function AssetSnapshots(props: AssetSnapshotsProps) {
  const [dialogOpen, setDialogOpen] = useState(false);
  const { assetId, assetName, maintenance } = props;

  const submitRequest = useCallback(async (input: MaintenanceRequestInput): Promise<MaintenanceRequest> => {
    const response = await fetch(`/api/v1/assets/${encodeURIComponent(assetId)}/maintenance/requests`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(input),
      signal: AbortSignal.timeout(8000),
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const record = payload as RecordEnvelope<MaintenanceRequest> | null;
      const declaredReason = record && typeof record.reason === 'string' ? record.reason.trim() : '';
      const declaredError = payload && typeof payload === 'object' && typeof (payload as { error?: unknown }).error === 'string'
        ? (payload as { error: string }).error
        : '';
      throw new Error(declaredReason || declaredError || `维护申请提交失败（HTTP ${response.status}）`);
    }
    const record = payload as RecordEnvelope<MaintenanceRequest> | null;
    if (!record || record.value === null || record.value === undefined) {
      throw new Error('控制面返回了空的维护申请，未登记任何动作');
    }
    return record.value;
  }, [assetId]);

  return (
    <>
      <AssetSnapshotsView {...props} onRequestMaintenance={() => setDialogOpen(true)} />
      {dialogOpen && maintenance && (
        <MaintenanceRequestDialog
          assetId={assetId}
          assetName={assetName}
          detail={props.detail}
          operations={maintenance.operations ?? []}
          onSubmit={submitRequest}
          onClose={() => setDialogOpen(false)}
        />
      )}
    </>
  );
}

export interface AssetSnapshotsViewProps extends AssetSnapshotsProps {
  onRequestMaintenance: () => void;
}

/** 纯展示视图：不发起请求，便于 SSE 语义测试与后续复用。 */
export function AssetSnapshotsView({
  assetName,
  detail,
  state,
  reason,
  evidence,
  maintenance,
  maintenanceState,
  maintenanceReason,
  maintenanceEvidence,
  limit,
  onLimitChange,
  onRetry,
  onRequestMaintenance,
}: AssetSnapshotsViewProps) {
  const availability = summarizeSnapshotAvailability(detail);
  const tableType = describeTableType(detail?.tableType);
  const current = detail?.currentSnapshot ?? null;
  const currentId = current?.snapshotId ?? '';
  const retentionText = detail?.retention.value ? describeRetentionPolicy(detail.retention.value.policy) : '保留策略未采集';
  const maintenanceHistory = maintenance?.history.value ?? null;
  const auto = maintenance?.autoMaintenance.value ?? null;
  const operations = maintenance?.operations ?? [];

  return (
    <div className="asset-snapshots">
      <section className="panel snapshots-summary" aria-label="快照与维护摘要">
        <header className="snapshots-summary-head">
          <div>
            <span>ICEBERG SNAPSHOTS &amp; MAINTENANCE</span>
            <h2>快照与维护</h2>
            <p>{assetName} · 快照、分支 / 标签、保留与时间旅行、文件健康、分区、元数据与维护历史分块展示；未采集就是未采集</p>
          </div>
          <div className="snapshots-summary-actions">
            {(detail?.evidence || evidence) && <EvidenceBadge evidence={detail?.evidence ?? evidence} compact={false} />}
            {(detail?.evidence || evidence) && <EvidenceDetail evidence={detail?.evidence ?? evidence} summary="快照与维护证据" />}
            <button type="button" className="secondary-action" onClick={onRetry}>
              <RefreshCw size={14} aria-hidden="true" />刷新
            </button>
          </div>
        </header>
        {detail ? (
          <>
            <dl className="snapshots-facts">
              <div>
                <dt>资产类型</dt>
                <dd>{tableType.label}</dd>
                <small>{detail.hasPhysicalLayout ? '有物理布局，可维护数据文件与快照' : '没有物理布局，不能执行表维护'}</small>
              </div>
              <div>
                <dt>当前快照</dt>
                <dd><code>{currentId || '未采集'}</code></dd>
                <small>{current ? `${describeSnapshotOperation(current.operation).label} · ${formatRunTimestamp(current.committedAt)}` : '没有当前快照'}</small>
              </div>
              <div>
                <dt>保留范围</dt>
                <dd>{retentionText}</dd>
                <small>{detail.retention.value?.timeTravel?.basis?.trim() || '保留策略未采集'}</small>
              </div>
              <div>
                <dt>区块采集情况</dt>
                <dd className={cx('snapshots-value', availability.tone)}>{availability.text}</dd>
                <small>{availability.missingBlocks.length ? `未采集：${availability.missingBlocks.join('、')}` : '全部区块已采集'}</small>
              </div>
            </dl>
            {!detail.hasPhysicalLayout && (
              <p className="snapshots-view-note" role="note">
                <AlertTriangle size={15} aria-hidden="true" />
                <span><strong>视图资产没有物理布局：</strong>快照、Manifest、数据文件、分区与列级统计都未采集；维护操作全部标记为不适用，历史里只有跳过记录。0 个文件不代表健康。</span>
              </p>
            )}
            <p className="snapshots-note">{detail.note?.trim() || '演示数据 · 未连接 Iceberg Catalog API。'}</p>
          </>
        ) : (
          <>
            {evidence && <div className="snapshots-fallback-evidence"><EvidenceBadge evidence={evidence} /><EvidenceDetail evidence={evidence} summary="快照明细证据" /></div>}
            <DataStatePanel state={state} reason={reason} title="快照与维护" />
          </>
        )}
      </section>

      <BlockShell
        id="asset-snapshots-current"
        eyebrow="CURRENT SNAPSHOT"
        title="当前快照"
        hint="快照 ID、父快照、提交时间 / 提交者、操作类型与本次新增 / 删除"
        block={detail?.snapshots ?? null}
      >
        {current ? <CurrentSnapshotCard snapshot={current} /> : <DataStatePanel state="empty" title="当前快照" reason="接口返回了快照区块，但没有当前快照" />}
      </BlockShell>

      <BlockShell
        id="asset-snapshots-list"
        eyebrow="SNAPSHOT HISTORY"
        title="快照列表"
        hint="limit 只截断列表；保留与时间旅行始终基于完整快照列表推导"
        block={detail?.snapshots ?? null}
        actions={(
          <label className="snapshots-limit">
            <span>显示条数</span>
            <select value={limit} onChange={(event) => onLimitChange(Number(event.target.value))} aria-label="快照列表显示条数">
              {SNAPSHOT_LIMIT_OPTIONS.map((option) => <option key={option} value={option}>{option} 条</option>)}
            </select>
          </label>
        )}
      >
        {detail?.snapshots.value ? <SnapshotListTable list={detail.snapshots.value} range={detail.retention.value?.timeTravel ?? null} /> : null}
      </BlockShell>

      <BlockShell
        id="asset-snapshots-refs"
        eyebrow="BRANCHES · TAGS · ROLLBACK"
        title="分支、标签与回滚点"
        hint="引用仍可解析不等于仍在时间旅行范围内；已超出范围的回滚点会醒目标注"
        block={detail?.refs ?? null}
      >
        {detail?.refs.value ? <SnapshotRefsContent refs={detail.refs.value} /> : null}
      </BlockShell>

      <BlockShell
        id="asset-snapshots-retention"
        eyebrow="RETENTION & TIME TRAVEL"
        title="保留与时间旅行"
        hint="可查询范围由快照列表与保留策略推导，不是固定窗口"
        block={detail?.retention ?? null}
      >
        {detail?.retention.value ? <RetentionContent retention={detail.retention.value} /> : null}
      </BlockShell>

      <BlockShell
        id="asset-snapshots-files"
        eyebrow="FILE HEALTH"
        title="文件健康"
        hint="数据文件、Delete 文件、孤立文件、文件大小分位数与小文件比例"
        block={detail?.fileHealth ?? null}
      >
        {detail?.fileHealth.value ? <FileHealthContent stats={detail.fileHealth.value} /> : null}
      </BlockShell>

      <BlockShell
        id="asset-snapshots-partitions"
        eyebrow="PARTITION SKEW"
        title="分区统计"
        hint="分区数量、热点分区、最热占比与 P95/P50 倾斜度量"
        block={detail?.partitions ?? null}
      >
        {detail?.partitions.value ? <PartitionContent stats={detail.partitions.value} /> : null}
      </BlockShell>

      <BlockShell
        id="asset-snapshots-metadata"
        eyebrow="METADATA & STATISTICS"
        title="元数据状态"
        hint="metadata.json、Manifest 数量与大小、旧元数据、列级统计新鲜度"
        block={detail?.metadata ?? null}
      >
        {detail?.metadata.value ? <MetadataContent metadata={detail.metadata.value} /> : null}
      </BlockShell>

      <section className="panel snapshots-block" aria-labelledby="asset-snapshots-maintenance">
        <header className="snapshots-block-head">
          <div>
            <span className="snapshots-eyebrow">MAINTENANCE</span>
            <h2 id="asset-snapshots-maintenance">维护历史与自动维护</h2>
            <p>最近 optimize、compact、vacuum、expire-snapshots、rewrite-manifests 与 analyze 的真实结果、跳过原因与估算成本</p>
          </div>
          <div className="snapshots-block-evidence">
            {maintenance?.evidence && <EvidenceBadge evidence={maintenance.evidence} compact={false} />}
            {maintenance?.evidence && <EvidenceDetail evidence={maintenance.evidence} summary="维护证据" />}
          </div>
        </header>
        {maintenance ? (
          <div className="snapshots-maintenance-grid">
            <section className="snapshots-subblock" aria-label="维护历史">
              <div className="snapshots-subblock-head">
                <h3>维护历史</h3>
                {maintenance.history.evidence && <EvidenceBadge evidence={maintenance.history.evidence} />}
                {maintenance.history.evidence && <EvidenceDetail evidence={maintenance.history.evidence} summary="维护历史证据" />}
              </div>
              {maintenanceHistory ? <MaintenanceHistoryContent history={maintenanceHistory} /> : (
                <DataStatePanel state={maintenance.history.collected ? 'empty' : 'not-collected'} reason={maintenance.history.reason} title="维护历史" />
              )}
            </section>
            <section className="snapshots-subblock" aria-label="自动维护">
              <div className="snapshots-subblock-head">
                <h3>自动维护</h3>
                {maintenance.autoMaintenance.evidence && <EvidenceBadge evidence={maintenance.autoMaintenance.evidence} />}
                {maintenance.autoMaintenance.evidence && <EvidenceDetail evidence={maintenance.autoMaintenance.evidence} summary="自动维护证据" />}
              </div>
              {auto ? <AutoMaintenanceContent auto={auto} /> : (
                <DataStatePanel state={maintenance.autoMaintenance.collected ? 'empty' : 'not-collected'} reason={maintenance.autoMaintenance.reason} title="自动维护" />
              )}
            </section>
          </div>
        ) : (
          <>
            {maintenanceEvidence && <div className="snapshots-fallback-evidence"><EvidenceBadge evidence={maintenanceEvidence} /><EvidenceDetail evidence={maintenanceEvidence} summary="维护明细证据" /></div>}
            <DataStatePanel state={maintenanceState} reason={maintenanceReason} title="维护历史与自动维护" />
          </>
        )}
      </section>

      <section className="panel snapshots-block" aria-labelledby="asset-snapshots-requests">
        <header className="snapshots-block-head">
          <div>
            <span className="snapshots-eyebrow">MAINTENANCE REQUEST</span>
            <h2 id="asset-snapshots-requests">可执行操作与维护申请</h2>
            <p>每项操作都展示阈值、保留窗口与影响范围；申请只登记待审批记录，服务端不会执行任何维护动作</p>
          </div>
          <div className="snapshots-block-actions">
            {maintenance?.evidence && <EvidenceBadge evidence={maintenance.evidence} />}
            {maintenance?.evidence && <EvidenceDetail evidence={maintenance.evidence} summary="操作清单证据" />}
            {detail?.hasPhysicalLayout ? (
              <button type="button" className="primary-action" onClick={onRequestMaintenance} disabled={!maintenance}>
                <span className="action-orbit"><ShieldAlert size={15} aria-hidden="true" /></span>
                <span>申请维护<small>只登记 · 不执行</small></span>
              </button>
            ) : (
              <button type="button" className="secondary-action" disabled aria-describedby="asset-snapshots-request-disabled">
                无物理布局 · 不能维护
              </button>
            )}
          </div>
        </header>
        {!detail?.hasPhysicalLayout && (
          <p className="snapshots-request-disabled" id="asset-snapshots-request-disabled" role="note">
            视图资产没有物理布局，维护申请不可用；下方操作清单仍列出原因，避免把“没有按钮”误解成“没有问题”。
          </p>
        )}
        {operations.length ? (
          <div className="snapshots-operation-grid">
            {operations.map((option) => <OperationOptionCard key={option.operation} option={option} />)}
          </div>
        ) : maintenance ? (
          <DataStatePanel state="not-collected" title="可执行操作清单" reason="维护接口没有返回操作清单" />
        ) : (
          <DataStatePanel state={maintenanceState} reason={maintenanceReason} title="可执行操作清单" />
        )}
        {maintenance?.note && <p className="snapshots-note">{maintenance.note}</p>}
      </section>
    </div>
  );
}

/* ---------------------------------------------------------------------------
 * 区块外壳与通用展示
 * ------------------------------------------------------------------------- */

type AnyBlock = { collected: boolean; reason?: string; evidence: EvidenceMeta };

function BlockShell({ id, eyebrow, title, hint, block, actions, children }: {
  id: string;
  eyebrow: string;
  title: string;
  hint: string;
  block?: AnyBlock | null;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const collected = block?.collected === true;
  return (
    <section className="panel snapshots-block" aria-labelledby={id}>
      <header className="snapshots-block-head">
        <div>
          <span className="snapshots-eyebrow">{eyebrow}</span>
          <h2 id={id}>{title}</h2>
          <p>{hint}</p>
        </div>
        <div className="snapshots-block-actions">
          {actions}
          {block?.evidence && <EvidenceBadge evidence={block.evidence} />}
          {block?.evidence && <EvidenceDetail evidence={block.evidence} summary={`${title}证据`} />}
        </div>
      </header>
      {collected ? children : (
        <DataStatePanel
          state="not-collected"
          reason={block?.reason?.trim() || '接口没有返回该区块'}
          title={title}
        />
      )}
    </section>
  );
}

function Facts({ facts }: { facts: Array<[string, ReactNode, string?]> }) {
  return (
    <dl className="snapshots-facts">
      {facts.map(([label, value, hint]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value || <span className="asset-missing">{MISSING_ASSET_VALUE}</span>}</dd>
          {hint && <small>{hint}</small>}
        </div>
      ))}
    </dl>
  );
}

function CurrentSnapshotCard({ snapshot }: { snapshot: TableSnapshot }) {
  const operation = describeSnapshotOperation(snapshot.operation);
  return (
    <article className="snapshots-current-card" aria-label="当前快照详情">
      <header>
        <div>
          <span className="snapshots-current-label">CURRENT</span>
          <h3><code>{snapshot.snapshotId}</code></h3>
          <small>父快照 <code>{snapshot.parentSnapshotId || '无（根快照）'}</code></small>
        </div>
        <span className={cx('snapshots-pill', operation.tone)}>{operation.label}</span>
      </header>
      <Facts facts={[
        ['提交时间', formatRunTimestamp(snapshot.committedAt)],
        ['提交者', snapshot.committedBy?.trim() || MISSING_ASSET_VALUE],
        ['新增记录', `${formatSnapshotCount(snapshot.summary.addedRecords)} 条`],
        ['删除记录', `${formatSnapshotCount(snapshot.summary.deletedRecords)} 条`],
        ['新增文件', `${formatSnapshotCount(snapshot.summary.addedFiles)} 个`],
        ['删除文件', `${formatSnapshotCount(snapshot.summary.deletedFiles)} 个`],
        ['新增字节', formatFileSize(snapshot.summary.addedBytes)],
        ['删除字节', formatFileSize(snapshot.summary.deletedBytes)],
        ['Manifest', `${formatSnapshotCount(snapshot.manifestCount)} 个 · ${formatFileSize(snapshot.manifestBytes)}`],
      ]} />
    </article>
  );
}

function SnapshotListTable({ list, range }: { list: SnapshotList; range?: TimeTravelRange | null }) {
  return (
    <div className="snapshots-list">
      <div className="snapshots-list-meta">
        <span>显示 {formatSnapshotCount(list.returnedCount)} / 生命周期 {formatSnapshotCount(list.lifetimeSnapshotCount)} 个</span>
        <span>保留 {formatSnapshotCount(list.retainedSnapshotCount)} 个 · 超出保留窗口 {formatSnapshotCount(list.expiredSnapshotCount)} 个</span>
      </div>
      <div className="snapshots-table-scroll">
        <table className="snapshots-table snapshots-table-wide">
          <caption>快照列表（按提交时间从新到旧；limit 只影响展示条数）</caption>
          <thead>
            <tr>
              <th scope="col">Snapshot ID</th>
              <th scope="col">操作</th>
              <th scope="col">提交时间 / 提交者</th>
              <th scope="col">新增 / 删除记录</th>
              <th scope="col">新增 / 删除文件</th>
              <th scope="col">新增 / 删除字节</th>
              <th scope="col">Manifest</th>
              <th scope="col">时间旅行状态</th>
            </tr>
          </thead>
          <tbody>
            {list.snapshots.map((snapshot) => {
              const operation = describeSnapshotOperation(snapshot.operation);
              const rowState = describeSnapshotRowState(snapshot, range);
              return (
                <tr key={snapshot.snapshotId} className={cx(snapshot.isCurrent && 'is-current', rowState.tone === 'warning' && 'is-outside')}>
                  <th scope="row">
                    <code>{snapshot.snapshotId}</code>
                    {snapshot.isCurrent && <span className="snapshots-current-pill">当前</span>}
                  </th>
                  <td><span className={cx('snapshots-pill', operation.tone)}>{operation.label}</span></td>
                  <td>{formatRunTimestamp(snapshot.committedAt)}<small>{snapshot.committedBy?.trim() || '提交者未采集'}</small></td>
                  <td>{formatSnapshotCount(snapshot.summary.addedRecords)} / {formatSnapshotCount(snapshot.summary.deletedRecords)}</td>
                  <td>{formatSnapshotCount(snapshot.summary.addedFiles)} / {formatSnapshotCount(snapshot.summary.deletedFiles)}</td>
                  <td>{formatFileSize(snapshot.summary.addedBytes)} / {formatFileSize(snapshot.summary.deletedBytes)}</td>
                  <td>{formatSnapshotCount(snapshot.manifestCount)} 个<small>{formatFileSize(snapshot.manifestBytes)}</small></td>
                  <td><span className={cx('snapshots-row-state', rowState.tone)}>{rowState.text}</span></td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {list.note && <p className="snapshots-note">{list.note}</p>}
      <div className="snapshots-activity" aria-label="快照提交活跃度">
        <span>提交活跃度（{list.activity.length} 个窗口）</span>
        <ol>
          {list.activity.map((point) => (
            <li key={point.index} title={`${formatRunTimestamp(point.startAt)} → ${formatRunTimestamp(point.endAt)} · ${point.commitCount} 次提交`}>
              <span>{point.commitCount}</span>
              <small>{point.index + 1}</small>
            </li>
          ))}
        </ol>
      </div>
    </div>
  );
}

function SnapshotRefsContent({ refs }: { refs: SnapshotRefs }) {
  return (
    <div className="snapshots-ref-grid">
      <section className="snapshots-ref-card" aria-label="分支">
        <h3><GitBranch size={14} aria-hidden="true" />分支（{refs.branches.length}）</h3>
        {refs.branches.length ? (
          <ul>
            {refs.branches.map((ref) => (
              <li key={ref.name}>
                <strong>{ref.name || '未命名分支'}{ref.name === refs.currentBranch && <span className="snapshots-current-pill">当前</span>}</strong>
                <span>{describeSnapshotRef(ref)}</span>
                <small>{ref.retentionPolicy || '保留策略未采集'} · 最长引用 {ref.maxRefAge || '未采集'}</small>
              </li>
            ))}
          </ul>
        ) : <p className="snapshots-empty-line">没有分支</p>}
      </section>
      <section className="snapshots-ref-card" aria-label="标签">
        <h3><Tag size={14} aria-hidden="true" />标签（{refs.tags.length}）</h3>
        {refs.tags.length ? (
          <ul>
            {refs.tags.map((ref) => (
              <li key={ref.name}>
                <strong>{ref.name || '未命名标签'}</strong>
                <span>{describeSnapshotRef(ref)}</span>
                <small>{ref.retentionPolicy || '保留策略未采集'} · 最长引用 {ref.maxRefAge || '未采集'}</small>
              </li>
            ))}
          </ul>
        ) : <p className="snapshots-empty-line">没有标签</p>}
      </section>
      <section className="snapshots-ref-card" aria-label="回滚点">
        <h3><FileClock size={14} aria-hidden="true" />回滚点（{refs.rollbackPoints.length}）</h3>
        {refs.rollbackPoints.length ? (
          <ul>
            {refs.rollbackPoints.map((point) => (
              <li key={`${point.snapshotId}-${point.refName}`}>
                <strong><code>{point.snapshotId}</code></strong>
                <span>{point.reason || '未登记回滚原因'}</span>
                <small>
                  {point.refName || '未关联引用'} · {formatRunTimestamp(point.committedAt)} ·{' '}
                  <span className={cx('snapshots-row-state', point.withinRetention ? 'positive' : 'warning')}>
                    {point.withinRetention ? '仍在时间旅行范围内' : '已超出时间旅行范围'}
                  </span>
                </small>
              </li>
            ))}
          </ul>
        ) : <p className="snapshots-empty-line">没有回滚点</p>}
      </section>
      {refs.note && <p className="snapshots-note">{refs.note}</p>}
    </div>
  );
}

function RetentionContent({ retention }: { retention: SnapshotRetention }) {
  const timeTravel = describeTimeTravelRange(retention.timeTravel);
  const expiring = retention.expiring.map((entry) => describeExpiringSnapshot(entry));
  return (
    <div className="snapshots-retention">
      <Facts facts={[
        ['保留策略', describeRetentionPolicy(retention.policy)],
        ['策略来源', retention.policy.source?.trim() || MISSING_ASSET_VALUE],
        ['可查询最早', timeTravel.earliestText, timeTravel.basisText],
        ['可查询最晚', timeTravel.latestText],
        ['保留快照数', `${formatSnapshotCount(retention.timeTravel.retainedSnapshotCount)} 个`, `超出保留窗口 ${formatSnapshotCount(retention.timeTravel.excludedSnapshotCount)} 个`],
      ]} />
      <p className="snapshots-time-travel" role="note">
        <FileClock size={14} aria-hidden="true" />
        <span><strong>时间旅行范围：</strong>{timeTravel.rangeText}。{timeTravel.note}</span>
      </p>
      <section className={cx('snapshots-expiring', expiring.some((item) => item.tone === 'danger') && 'has-danger')} aria-label="即将过期快照" role={expiring.length ? 'note' : undefined}>
        <header>
          <h3>即将过期快照（{expiring.length}）</h3>
          <small>告警窗口 {formatSnapshotCount(retention.policy.expiryWarningDays)} 天；清单由保留策略推导</small>
        </header>
        {expiring.length ? (
          <ul>
            {retention.expiring.map((entry, index) => (
              <li key={`${entry.snapshotId}-${entry.trigger}`} className={expiring[index].tone}>
                <AlertTriangle size={14} aria-hidden="true" />
                <div>
                  <strong>{expiring[index].headline}</strong>
                  <small>{expiring[index].detail}</small>
                </div>
              </li>
            ))}
          </ul>
        ) : <p className="snapshots-empty-line">当前没有落在告警窗口内的快照。</p>}
      </section>
      <p className="snapshots-note">{retention.note}</p>
    </div>
  );
}

function FileHealthContent({ stats }: { stats: TableFileStats }) {
  const health = summarizeFileHealth(stats);
  const rows = buildFileSizeBucketRows(stats.fileSizeBuckets);
  const histogramLabel = rows.length
    ? `文件大小分布：${rows.map((row) => `${row.label} ${row.fileCountText}`).join('，')}`
    : '文件大小分布未采集';
  return (
    <div className="snapshots-file-health">
      <Facts facts={[
        ['数据文件', `${formatSnapshotCount(stats.dataFileCount)} 个`, formatFileSize(stats.dataBytes)],
        ['Position Delete', `${formatSnapshotCount(stats.deleteFiles.positionDeleteFileCount)} 个`, formatFileSize(stats.deleteFiles.positionDeleteBytes)],
        ['Equality Delete', `${formatSnapshotCount(stats.deleteFiles.equalityDeleteFileCount)} 个`, formatFileSize(stats.deleteFiles.equalityDeleteBytes)],
        ['悬空 Delete', `${formatSnapshotCount(stats.deleteFiles.danglingDeleteFileCount)} 个`, formatFileSize(stats.deleteFiles.danglingDeleteBytes)],
        ['孤立文件', `${formatSnapshotCount(stats.orphanFileCount)} 个`, formatFileSize(stats.orphanBytes)],
        ['平均文件大小', health.averageText, `P50 ${health.p50Text} · P95 ${health.p95Text}`],
        ['小文件', health.smallFileCountText, `阈值 ${health.thresholdText}`],
        ['小文件比例', <span className={cx('snapshots-value', health.ratioTone)}>{health.smallFileRatioText}</span>, health.ratioHint],
        ['Active Bytes', formatFileSize(stats.activeBytes)],
        ['可清理字节', <span className="snapshots-value warning">{formatFileSize(stats.reclaimableBytes)}</span>, '孤立文件 + 悬空 Delete 文件'],
        ['元数据字节', formatFileSize(stats.metadataBytes)],
      ]} />
      <section className="snapshots-histogram-block" aria-label="文件大小分布">
        <h3>文件大小分布</h3>
        {rows.length ? (
          <>
            <div className="snapshots-histogram" role="img" aria-label={histogramLabel}>
              {rows.map((row) => (
                <div className="snapshots-bar-row" key={row.label}>
                  <span className="snapshots-bar-label">{row.label}</span>
                  <span className="snapshots-bar-track"><i style={{ width: `${row.widthPercent}%` }} /></span>
                  <b>{row.fileCountText}</b>
                  <small>{row.bytesText}</small>
                </div>
              ))}
            </div>
            <details className="snapshots-data-details">
              <summary>查看文件大小分布数据表</summary>
              <div className="snapshots-table-scroll">
                <table className="snapshots-table">
                  <caption>文件大小分桶（图形等价数据表）</caption>
                  <thead><tr><th scope="col">分桶</th><th scope="col">文件数</th><th scope="col">字节</th><th scope="col">相对最大分桶</th></tr></thead>
                  <tbody>
                    {rows.map((row) => <tr key={row.label}><th scope="row">{row.label}</th><td>{row.fileCountText}</td><td>{row.bytesText}</td><td>{row.shareText}</td></tr>)}
                  </tbody>
                </table>
              </div>
            </details>
          </>
        ) : <DataStatePanel state="not-collected" title="文件大小分布" reason="接口没有返回文件大小分桶" />}
      </section>
      <p className="snapshots-note">{stats.note}</p>
    </div>
  );
}

function PartitionContent({ stats }: { stats: TablePartitionStats }) {
  const skew = describePartitionSkew(stats.skew);
  return (
    <div className="snapshots-partitions">
      <Facts facts={[
        ['分区数', `${formatSnapshotCount(stats.partitionCount)} 个`, `列出 ${formatSnapshotCount(stats.listedPartitionCount)} 个分区`],
        ['分区字段', stats.partitionField || MISSING_ASSET_VALUE],
        ['最热分区', describeHottestPartition(stats.hottest)],
        ['倾斜度量', <span className={cx('snapshots-value', skew.tone)}>{skew.headline}</span>, skew.measure],
        ['判定阈值', skew.thresholdText],
      ]} />
      <div className="snapshots-table-scroll">
        <table className="snapshots-table">
          <caption>分区文件分布（按文件数降序）</caption>
          <thead><tr><th scope="col">分区</th><th scope="col">文件数</th><th scope="col">字节</th><th scope="col">记录数</th><th scope="col">热点</th></tr></thead>
          <tbody>
            {(stats.partitions ?? []).map((partition) => (
              <tr key={partition.partition} className={cx(partition.isHottest && 'is-hot')}>
                <th scope="row"><code>{partition.partition}</code></th>
                <td>{formatSnapshotCount(partition.fileCount)}</td>
                <td>{formatFileSize(partition.bytes)}</td>
                <td>{formatSnapshotCount(partition.recordCount)}</td>
                <td>{partition.isHottest ? '最热' : '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {stats.note && <p className="snapshots-note">{stats.note}</p>}
      <p className={cx('snapshots-skew-note', skew.tone)} role="note">{skew.measure}</p>
    </div>
  );
}

function MetadataContent({ metadata }: { metadata: MetadataState }) {
  const ageText = metadata.statisticsAgeHours < 0
    ? '统计信息计算时间未采集'
    : `${formatSnapshotCount(metadata.statisticsAgeHours)} 小时前`;
  return (
    <div className="snapshots-metadata">
      <Facts facts={[
        ['metadata.json', <code className="snapshots-path">{metadata.metadataFileLocation || MISSING_ASSET_VALUE}</code>],
        ['Manifest', `${formatSnapshotCount(metadata.manifestCount)} 个`, formatFileSize(metadata.manifestBytes)],
        ['旧元数据文件', `${formatSnapshotCount(metadata.oldMetadataFileCount)} 个`],
        ['统计信息计算时间', formatSnapshotTimestamp(metadata.statisticsComputedAt), ageText],
        ['统计信息状态', <span className={cx('snapshots-value', metadata.statisticsStale ? 'danger' : 'positive')}>{metadata.statisticsStale ? '已过期' : metadata.statisticsAgeHours < 0 ? '未采集' : '新鲜'}</span>, `阈值 ${formatSnapshotCount(metadata.statisticsStaleAfterHours)} 小时`],
        ['列级统计', `${formatSnapshotCount(metadata.statisticsColumnCount)} 列`],
      ]} />
      <p className={cx('snapshots-note', metadata.statisticsStale && 'warning')}>{metadata.note}</p>
    </div>
  );
}

function MaintenanceHistoryContent({ history }: { history: MaintenanceHistory }) {
  return (
    <div className="snapshots-history">
      <div className="snapshots-history-meta">
        <span>成功 {formatSnapshotCount(history.succeededCount)}</span>
        <span>失败 {formatSnapshotCount(history.failedCount)}</span>
        <span>跳过 {formatSnapshotCount(history.skippedCount)}</span>
        <span>最近成功 {history.lastSucceededAt ? formatRunTimestamp(history.lastSucceededAt) : '未记录'}</span>
      </div>
      {history.runs.length ? (
        <div className="snapshots-table-scroll">
          <table className="snapshots-table snapshots-table-wide">
            <caption>维护历史（新 → 旧；跳过原因必须可读）</caption>
            <thead>
              <tr>
                <th scope="col">操作 / 触发</th>
                <th scope="col">开始 / 耗时</th>
                <th scope="col">扫描 / 释放</th>
                <th scope="col">估算成本</th>
                <th scope="col">结果</th>
                <th scope="col">跳过原因 / 错误</th>
              </tr>
            </thead>
            <tbody>
              {history.runs.map((run) => {
                const result = describeMaintenanceResult(run.result);
                const skip = run.result === 'skipped' ? describeMaintenanceSkip(run.skip) : null;
                return (
                  <tr key={run.runId} className={cx(`is-${result.tone}`)}>
                    <th scope="row">
                      {describeMaintenanceOperation(run.operation)}
                      <small>{describeMaintenanceTrigger(run.trigger)} · <code>{run.runId}</code></small>
                    </th>
                    <td>{formatRunTimestamp(run.startedAt)}<small>{describeMaintenanceDuration(run.durationMs)}</small></td>
                    <td>{formatFileSize(run.scannedBytes)}<small>释放 {formatFileSize(run.reclaimedBytes)}</small></td>
                    <td>{describeMaintenanceCost(run.estimatedCost)}</td>
                    <td><span className={cx('snapshots-pill', result.tone)}>{result.label}</span></td>
                    <td>
                      {skip ? (
                        <span className={cx('snapshots-skip', skip.tone)}>
                          <strong>{skip.label} · {skip.categoryText}</strong>
                          <small>{skip.reason}</small>
                        </span>
                      ) : run.result === 'failed' ? (
                        <span className="snapshots-error">{run.error || '失败原因未记录'}</span>
                      ) : (
                        <span className="snapshots-muted">{run.note || '—'}</span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : <DataStatePanel state="empty" title="维护历史" reason="接口返回了维护历史区块，但没有运行记录" />}
      {history.note && <p className="snapshots-note">{history.note}</p>}
    </div>
  );
}

function AutoMaintenanceContent({ auto }: { auto: AutoMaintenance }) {
  const policy = auto.effectivePolicy;
  return (
    <div className="snapshots-auto">
      <Facts facts={[
        ['启用状态', <span className={cx('snapshots-value', auto.enabled ? 'positive' : 'warning')}>{auto.enabled ? '已启用' : '未启用'}</span>],
        ['继承层级', describeAutoMaintenanceScope(auto.inheritedFrom), auto.scopeName || '作用域未采集'],
        ['下次计划', auto.nextScheduledAt ? formatRunTimestamp(auto.nextScheduledAt) : '无下次计划'],
        ['策略', `优化每 ${policy.optimizeIntervalHours} 小时 · 压缩阈值 ${formatFileSize(policy.compactThresholdBytes)}`, `快照保留 ${policy.snapshotRetentionDays} 天 · 统计刷新 ${policy.statisticsRefreshHours} 小时 · 清理宽限 ${policy.vacuumGracePeriodHours} 小时`],
      ]} />
      <section className="snapshots-auto-skips" aria-label="自动维护跳过项">
        <h4>跳过项与原因（{auto.skippedOperations.length}）</h4>
        {auto.skippedOperations.length ? (
          <ul>
            {auto.skippedOperations.map((skip) => {
              const description = describeMaintenanceSkip({ code: skip.code, category: skip.category, reason: skip.reason });
              return (
                <li key={`${skip.operation}-${skip.code}`} className={description.tone}>
                  <strong>{describeMaintenanceOperation(skip.operation)} · {description.label}</strong>
                  <span>{skip.reason || '跳过原因未记录'}</span>
                  <small>{description.categoryText}{skip.since ? ` · 自 ${formatRunTimestamp(skip.since)}` : ''}</small>
                </li>
              );
            })}
          </ul>
        ) : <p className="snapshots-empty-line">没有跳过项。</p>}
      </section>
      <p className="snapshots-note">{auto.note}</p>
    </div>
  );
}

function OperationOptionCard({ option }: { option: MaintenanceOperationOption }) {
  return (
    <article className={cx('snapshots-operation', !option.applicable && 'is-disabled')} aria-label={describeMaintenanceOperation(option.operation)}>
      <header>
        <div>
          <h3>{option.label || describeMaintenanceOperation(option.operation)}</h3>
          <small>{describeMaintenanceOperation(option.operation)}</small>
        </div>
        <span className={cx('snapshots-pill', option.applicable ? option.riskLevel : 'neutral')}>
          {option.applicable ? `${option.riskLevel === 'high' ? '高风险' : option.riskLevel === 'medium' ? '中风险' : '低风险'}` : '不适用'}
        </span>
      </header>
      <p>{option.description}</p>
      {!option.applicable && <p className="snapshots-operation-reason" role="note">{option.applicabilityReason || '该操作不适用于当前资产'}</p>}
      <dl>
        <div><dt>阈值</dt><dd>{option.threshold || MISSING_ASSET_VALUE}</dd></div>
        <div><dt>保留窗口</dt><dd>{option.retentionWindow || MISSING_ASSET_VALUE}</dd></div>
        <div><dt>影响范围</dt><dd>{option.impactScope || MISSING_ASSET_VALUE}</dd></div>
      </dl>
      {option.risks.length > 0 && (
        <ul className="snapshots-operation-risks">
          {option.risks.map((risk) => <li key={risk}><AlertTriangle size={12} aria-hidden="true" />{risk}</li>)}
        </ul>
      )}
    </article>
  );
}
