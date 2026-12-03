import { useState } from 'react';
import { Braces, Clock3, FileClock, GitBranch, RefreshCw } from 'lucide-react';
import type { Asset, AssetProfile, DataState, EvidenceMeta } from '../../types';
import { MISSING_ASSET_VALUE, assetValue, describeSnapshotActivity, describeSnapshotActivityLabel, formatSnapshotCommittedAt, schemaFieldColor } from '../../assetViews';
import { alignSampleColumns, describeCertification, describeLifecycle, describeTableType, formatProfileDate, summarizeConsumers, summarizeTags } from '../../assetProfile';
import type { EnumDescription } from '../../assetProfile';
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

function StatusPill({ description }: { description: EnumDescription }) {
  return <span className={cx('asset-status-pill', description.tone)}>{description.label}</span>;
}

function TagList({ label, tags }: { label: string; tags?: string[] | null }) {
  const summary = summarizeTags(tags);
  if (summary.empty) return <span className="asset-missing">{MISSING_ASSET_VALUE}</span>;
  return (
    <ul className="asset-tag-list" aria-label={label}>
      {summary.items.map((tag, index) => <li key={`${tag}-${index}`}>{tag}</li>)}
    </ul>
  );
}

function ConsumerList({ consumers }: { consumers?: string[] | null }) {
  const summary = summarizeConsumers(consumers);
  if (summary.empty) return <span className="asset-missing">{MISSING_ASSET_VALUE}</span>;
  return (
    <>
      <p className="asset-consumer-summary">{summary.text}</p>
      <ul className="asset-consumer-list" aria-label="下游消费者">
        {summary.items.map((consumer, index) => <li key={`${consumer}-${index}`}>{consumer}</li>)}
      </ul>
    </>
  );
}

interface AssetOverviewProps {
  asset: Asset;
  profile: AssetProfile | null;
  state: DataState;
  reason: string;
  /** Record[AssetProfile] 外壳里的证据；画像缺失时仍可用于说明检索口径。 */
  recordEvidence?: EvidenceMeta | null;
  /** 跳转到同页的 Schema 页签（复用 Tabs 状态，不新增 URL 参数）。缺失时说明无法进入。 */
  onOpenSchema?: () => void;
  onRetry?: () => void;
}

/**
 * 「概览」页签：只展示本步骤采集到的数据产品、生命周期、治理属性、变更信息、
 * 使用说明、字段摘要、数据样本与当前快照。缺少数据的区块一律显示未采集/空状态，
 * 不预先渲染未来页签，也不用静态标签承担验证结论。
 */
export function AssetOverview({ asset, profile, state, reason, recordEvidence, onOpenSchema, onRetry }: AssetOverviewProps) {
  const [showSnapshotInfo, setShowSnapshotInfo] = useState(false);
  const [showTimeTravel, setShowTimeTravel] = useState(false);
  const schemaFields = asset.schemaFields ?? [];
  const snapshotId = asset.currentSnapshotId?.trim() ?? '';
  const bars = describeSnapshotActivity(asset.snapshotActivity ?? []);
  const profileCollected = state === 'collected' && profile !== null;
  // 外壳声明 collected 却没有 value 时按空值展示，不能显示成“已采集”。
  const effectiveState: DataState = state === 'collected' && !profile ? 'empty' : state;
  const sample = alignSampleColumns(profile?.sample, schemaFields);
  const certification = describeCertification(profile?.dataProduct?.certification);
  const lifecycle = describeLifecycle(profile);
  const tableType = describeTableType(profile?.tableType);

  return (
    <div className="asset-overview">
      {!profileCollected && (
        <div className="asset-profile-state">
          <DataStatePanel state={effectiveState} title="资产画像" reason={reason} />
          {recordEvidence && <EvidenceDetail evidence={recordEvidence} summary="画像检索证据" />}
          {onRetry && <button type="button" className="secondary-action asset-retry" onClick={onRetry}><RefreshCw size={14} />重新加载画像</button>}
        </div>
      )}

      {profileCollected && profile && (
        <>
          <div className="asset-overview-grid">
            <section className="panel asset-block" aria-labelledby="asset-product-heading">
              <header className="asset-block-head">
                <h2 id="asset-product-heading">数据产品与责任</h2>
                <BlockEvidence evidence={profile.dataProduct.evidence} summary="数据产品证据" />
              </header>
              <Facts facts={[
                ['业务名称', assetValue(profile.dataProduct.businessName)],
                ['业务描述', assetValue(profile.dataProduct.businessDescription)],
                ['数据域', assetValue(profile.dataProduct.domain)],
                ['子域', assetValue(profile.dataProduct.subdomain)],
                ['负责人', assetValue(profile.dataProduct.owner)],
                ['数据管家', assetValue(profile.dataProduct.steward)],
                ['技术联系人', assetValue(profile.dataProduct.technicalContact)],
                ['数据产品 ID', assetValue(profile.productId)],
              ]} />
            </section>

            <section className="panel asset-block" aria-labelledby="asset-lifecycle-heading">
              <header className="asset-block-head">
                <h2 id="asset-lifecycle-heading">认证与生命周期</h2>
                <BlockEvidence evidence={profile.dataProduct.evidence} summary="认证状态证据" />
              </header>
              <Facts facts={[
                ['认证状态', <><StatusPill description={certification} /><small className="asset-fact-note">{certification.detail}</small></>],
                ['生命周期', <><strong className="asset-fact-strong">{lifecycle.label}</strong><small className="asset-fact-note">{lifecycle.detail}</small></>],
                ['弃用日期', formatProfileDate(profile.deprecation.deprecatedAt)],
                ['替代资产', assetValue(profile.deprecation.replacementAssetId)],
                ['弃用原因', <>{assetValue(profile.deprecation.reason)} <EvidenceDetail evidence={profile.deprecation.evidence} summary="弃用信息证据" /></>],
              ]} />
            </section>

            <section className="panel asset-block" aria-labelledby="asset-governance-heading">
              <header className="asset-block-head">
                <h2 id="asset-governance-heading">治理属性</h2>
                <BlockEvidence evidence={profile.dataProduct.evidence} summary="治理属性证据" />
              </header>
              <Facts facts={[
                ['业务标签', <TagList label="业务标签" tags={profile.dataProduct.businessTags} />],
                ['治理标签', <TagList label="治理标签" tags={profile.dataProduct.governanceTags} />],
                ['项目', assetValue(profile.dataProduct.project)],
                ['环境', assetValue(profile.dataProduct.environment)],
                ['成本中心', assetValue(profile.dataProduct.costCenter)],
                ['合规级别', assetValue(profile.complianceLevel)],
                ['保留期限', assetValue(profile.retention)],
                ['表类型', <><StatusPill description={tableType} /><small className="asset-fact-note">{tableType.detail}</small></>],
              ]} />
            </section>

            <section className="panel asset-block" aria-labelledby="asset-service-heading">
              <header className="asset-block-head">
                <h2 id="asset-service-heading">服务与消费者</h2>
                <BlockEvidence evidence={profile.dataProduct.evidence} summary="服务与消费者证据" />
              </header>
              <Facts facts={[
                ['所属服务', assetValue(profile.dataProduct.service)],
                ['服务等级', assetValue(profile.dataProduct.serviceLevel)],
                ['下游消费者', <ConsumerList consumers={profile.dataProduct.consumers} />],
              ]} />
            </section>

            <section className="panel asset-block" aria-labelledby="asset-change-heading">
              <header className="asset-block-head">
                <h2 id="asset-change-heading">变更信息</h2>
                <BlockEvidence evidence={profile.evidence} summary="变更信息证据" />
              </header>
              <Facts facts={[
                ['创建时间', formatProfileDate(profile.createdAt)],
                ['更新时间', formatProfileDate(profile.updatedAt)],
                ['最近变更人', assetValue(profile.lastChangedBy)],
                ['变更原因', assetValue(profile.changeReason)],
              ]} />
            </section>
          </div>

          <section className="panel asset-block asset-usage" aria-labelledby="asset-usage-heading">
            <header className="asset-block-head">
              <h2 id="asset-usage-heading">使用说明与查询示例</h2>
              <BlockEvidence evidence={profile.queryExample.evidence} summary="查询示例证据" />
            </header>
            <p className="asset-usage-notes">{assetValue(profile.usageNotes)}</p>
            <figure className="asset-query" aria-label={`查询示例：${assetValue(profile.queryExample.title)}`}>
              <figcaption>{assetValue(profile.queryExample.title)}<EvidenceBadge evidence={profile.queryExample.evidence} /></figcaption>
              <pre><code>{assetValue(profile.queryExample.sql)}</code></pre>
            </figure>
          </section>

          <section className="panel asset-block" aria-labelledby="asset-sample-heading">
            <header className="asset-block-head">
              <h2 id="asset-sample-heading">数据样本</h2>
              <BlockEvidence evidence={profile.sample.evidence} summary="数据样本证据" />
            </header>
            {sample.state === 'not-collected'
              ? <DataStatePanel state="not-collected" title="数据样本" reason={sample.notice} />
              : (
                <>
                  <div className="asset-sample-scroll" role="region" aria-label="数据样本表容器" tabIndex={0}>
                    <table className="asset-sample-table">
                      <caption>{sample.aligned ? '数据样本（少量演示行，列名与 Schema 字段对齐）' : '数据样本（仅按样本原始列展示）'}</caption>
                      <thead>
                        <tr>
                          {sample.columns.map((column, columnIndex) => (
                            <th key={`${column.name}-${columnIndex}`} scope="col">{column.name}<small>{column.type}</small></th>
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {sample.rows.map((row, rowIndex) => (
                          <tr key={rowIndex}>
                            {row.map((value, columnIndex) => <td key={columnIndex}>{value}</td>)}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  {sample.notice && <p className="asset-sample-note">{sample.notice}{sample.truncated ? ' · 仅展示截断样本' : ''}</p>}
                </>
              )}
          </section>
        </>
      )}

      <section className="panel asset-block" aria-labelledby="asset-fields-heading">
        <header className="asset-block-head">
          <h2 id="asset-fields-heading">字段说明摘要</h2>
          <BlockEvidence evidence={profile?.fieldGuide?.evidence ?? asset.evidence} summary="字段说明证据" />
        </header>
        {profile?.fieldGuide?.summary && <p className="asset-field-summary-note">{profile.fieldGuide.summary}</p>}
        {schemaFields.length
          ? <ul className="asset-field-summary" aria-label={`${asset.name} 字段名与类型`}>{schemaFields.map((field) => <li key={field.name}><i aria-hidden="true" style={{ background: schemaFieldColor(field.type) }} /><strong>{field.name}</strong><span>{field.type?.trim() || '类型未采集'}</span></li>)}</ul>
          : <DataStatePanel state="not-collected" title="字段说明摘要" reason="资产模型尚未提供字段定义，不能按默认 Schema 渲染" />}
        {onOpenSchema
          ? <button type="button" className="asset-schema-entry" onClick={onOpenSchema}><Braces size={13} aria-hidden="true" />打开 Schema 页签，查看完整字段、约束、分区与数据契约</button>
          : <p className="asset-field-entry">该资产尚未采集到可用的 Schema 明细，无法进入完整字段视图。</p>}
      </section>

      <section className="panel asset-block asset-snapshot" aria-labelledby="asset-snapshot-heading">
        <header className="asset-block-head">
          <h2 id="asset-snapshot-heading">当前快照与文件</h2>
          <div className="asset-block-evidence">
            <EvidenceBadge evidence={asset.evidence} compact={false} />
            <small className="asset-evidence-source">{asset.evidence?.source?.trim() || '来源未标注'}</small>
            <EvidenceDetail evidence={asset.evidence} summary="快照元数据证据" />
            <button type="button" className="asset-snapshot-toggle" title="快照信息" aria-label="查看当前快照信息" aria-expanded={showSnapshotInfo} aria-controls="asset-snapshot-info" onClick={() => setShowSnapshotInfo(!showSnapshotInfo)}><FileClock size={13} /></button>
          </div>
        </header>
        <Facts facts={[
          ['当前快照', snapshotId || MISSING_ASSET_VALUE],
          ['提交时间', formatSnapshotCommittedAt(asset.snapshotCommittedAt)],
          ['文件格式', assetValue(asset.fileFormat)],
          ['压缩格式', assetValue(asset.compression)],
          ['维护状态', assetValue(asset.maintenanceStatus)],
          ['Schema 版本', assetValue(asset.schemaVersion)],
          ['存储大小', assetValue(asset.size)],
          ['记录数', assetValue(asset.rows)],
        ]} />
        <div className="snapshot-timeline">
          <div><span>SNAPSHOT ACTIVITY</span><small>按资产模型快照活跃度序列</small></div>
          {bars.length
            ? <div className="snapshot-track" role="img" aria-label={describeSnapshotActivityLabel(asset.snapshotActivity ?? [])}>{bars.map((bar, index) => <i key={index} style={{ height: `${bar.height}%` }} className={bar.active ? 'active' : ''} />)}</div>
            : <DataStatePanel state="not-collected" title="快照活跃度" reason="资产模型尚未提供快照活跃度序列" />}
          <p><GitBranch size={12} />当前快照 <strong>{snapshotId || MISSING_ASSET_VALUE}</strong>{snapshotId ? <> · 提交 {formatSnapshotCommittedAt(asset.snapshotCommittedAt)}</> : null}</p>
          {bars.length > 0 && <p className="snapshot-activity-note">活跃度序列来自资产模型 · <EvidenceBadge evidence={asset.evidence} /></p>}
        </div>
        {showSnapshotInfo && <div className="snapshot-info" id="asset-snapshot-info"><strong>{snapshotId ? `快照 ${snapshotId}` : '快照未采集'}</strong><span>{assetValue(asset.fileFormat)} · {assetValue(asset.compression)} · 提交 {formatSnapshotCommittedAt(asset.snapshotCommittedAt)}</span><small>{snapshotId ? `时间旅行查询模板将使用 VERSION AS OF ${snapshotId}；该快照是否仍可查询取决于保留策略，当前未采集。` : '未采集当前快照 ID，无法生成时间旅行查询模板。'}</small></div>}
        <button type="button" className="inspector-action asset-time-travel" onClick={() => setShowTimeTravel(!showTimeTravel)}><Clock3 size={15} />{showTimeTravel ? '收起查询模板' : '生成时间旅行查询'}</button>
        {showTimeTravel && (snapshotId
          ? <pre className="time-travel-query">{`SELECT * FROM ${asset.namespace}.${asset.name}\nVERSION AS OF ${snapshotId};`}</pre>
          : <p className="time-travel-missing">当前资产未采集快照 ID，无法生成时间旅行查询模板。</p>)}
      </section>
    </div>
  );
}
