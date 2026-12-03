import { AlertTriangle, KeyRound, RefreshCw, ShieldAlert, ShieldCheck } from 'lucide-react';
import type {
  AccessColumnMaskPolicy,
  AccessNetworkBoundary,
  AccessPermissionChange,
  AccessPolicyFamily,
  AccessProjectionRestriction,
  AccessRecord,
  AccessRowFilterPolicy,
  AccessTagPolicy,
  AssetAccess as AssetAccessModel,
  DataState,
  EffectiveGrant,
  EvidenceMeta,
} from '../../types';
import { cx } from '../../utils';
import { formatRunTimestamp } from '../../pipelineRuns';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  describeAccessAction,
  describeAccessObjectLevel,
  describeAccessOutcome,
  describeAccessPrivilege,
  describeClassificationSource,
  describeCredentialType,
  describeGrantSource,
  describeGranteeType,
  describePermissionChangeType,
  describePolicyFamily,
  describeSensitivityLevel,
  describeSensitivityTag,
  describeSourceIPPolicy,
  diffPermissionChange,
  evaluateCredentialExpiry,
  formatAccessResultRows,
  formatConfidence,
  formatGrantPath,
  summarizeAccessRecords,
  summarizeEffectiveGrant,
  summarizeGrantDecisions,
  summarizeNetworkRisk,
  summarizePolicySummary,
  summarizeSensitivityScan,
} from '../../accessControl';

export interface AssetAccessProps {
  assetId: string;
  assetName: string;
  access: AssetAccessModel | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  records: AccessRecord[] | null;
  recordsState: DataState;
  recordsReason: string;
  recordsEvidence?: EvidenceMeta | null;
  changes: AccessPermissionChange[] | null;
  changesState: DataState;
  changesReason: string;
  changesEvidence?: EvidenceMeta | null;
  onRetry: () => void;
}

/**
 * 资产 · 权限与访问页签（路线图 5.1.4、7.1）。
 * 数据来自三个独立 GET，不进入 2 秒 SSE 快照；每块独立展示证据与采集状态。
 * 硬性语义：未配置策略与未采集策略分开；deny 优先于 allow；低置信度分类只作建议；
 * Secret 只显示引用，不显示任何密钥值。
 */
export function AssetAccess(props: AssetAccessProps) {
  const { assetName, access, state, reason, evidence, onRetry } = props;
  return (
    <section className="asset-access" aria-label={`${assetName} 权限与访问`}>
      <header className="asset-access-head">
        <div>
          <span>ACCESS &amp; AUDIT</span>
          <h2>权限与访问</h2>
          <p>有效权限、行列策略、敏感分类、访问审计、授权变更与凭证边界：每一项都区分已强制、已声明、未配置与未采集。</p>
        </div>
        <div className="asset-access-actions">
          {access && <EvidenceBadge evidence={access.evidence} />}
          {access && <EvidenceDetail evidence={access.evidence} summary="权限与访问证据" />}
          <button type="button" className="secondary-action" onClick={onRetry}>
            <RefreshCw size={14} aria-hidden="true" />刷新权限
          </button>
        </div>
      </header>

      {access ? (
        <AssetAccessContent {...props} access={access} />
      ) : (
        <>
          {evidence && (
            <div className="asset-access-fallback-evidence">
              <EvidenceBadge evidence={evidence} />
              <EvidenceDetail evidence={evidence} summary="权限与访问证据" />
            </div>
          )}
          <DataStatePanel state={state} reason={reason} title="权限与访问" />
        </>
      )}
    </section>
  );
}

function AssetAccessContent(props: AssetAccessProps & { access: AssetAccessModel }) {
  const { access, records, recordsState, recordsReason, recordsEvidence, changes, changesState, changesReason, changesEvidence } = props;
  const policy = summarizePolicySummary(access.policySummary);
  const sensitivity = summarizeSensitivityScan(access.sensitivity);
  const grantDecisions = summarizeGrantDecisions(access.effectiveGrants.state === 'collected' ? access.effectiveGrants.items : []);
  const recordSummary = summarizeAccessRecords(recordsState === 'collected' ? records : []);
  const expiry = evaluateCredentialExpiry(access.credential.expiresAt);
  const networkRisk = summarizeNetworkRisk(access.networkBoundary);

  return (
    <>
      <dl className="asset-access-facts" aria-label="权限与访问摘要">
        <div>
          <dt>有效权限</dt>
          <dd className={cx('asset-access-value', grantDecisions.denied > 0 ? 'danger' : access.effectiveGrants.state === 'collected' ? 'positive' : 'pending')}>{grantDecisions.text}</dd>
          <small>{access.effectiveGrants.state === 'collected' ? 'deny 优先于 allow；同一权限合并多来源' : access.effectiveGrants.reason || '有效权限未采集'}</small>
        </div>
        <div>
          <dt>策略覆盖</dt>
          <dd className={cx('asset-access-value', policy.tone)}>{policy.text}</dd>
          <small>{policy.allNotConfigured ? '四类策略均已确认未配置，不是采集失败' : policy.missing ? '尚未采集策略状态' : '已强制与已声明必须分开阅读'}</small>
        </div>
        <div>
          <dt>敏感分类</dt>
          <dd className={cx('asset-access-value', sensitivity.tone)}>{sensitivity.text}</dd>
          <small>{sensitivity.lowConfidence > 0 ? '低置信度分类只能作为建议，不能当作确定结论' : `置信度阈值 ${formatConfidence(access.sensitivity.threshold)}`}</small>
        </div>
        <div>
          <dt>访问审计</dt>
          <dd className={cx('asset-access-value', access.deniedRecordCount > 0 ? 'warning' : 'neutral')}>
            {`${access.accessRecordCount || 0} 条记录 · ${access.deniedRecordCount || 0} 条拒绝`}
          </dd>
          <small>{recordSummary.total > 0 ? recordSummary.text : recordsState === 'not-collected' ? recordsReason || '访问记录未采集' : '当前过滤范围内没有记录'}</small>
        </div>
        <div>
          <dt>凭证到期</dt>
          <dd className={cx('asset-access-value', expiry.tone)}>{expiry.label}</dd>
          <small>{describeCredentialType(access.credential.type)}</small>
        </div>
        <div>
          <dt>网络边界</dt>
          <dd className={cx('asset-access-value', networkRisk.tone)}>{networkRisk.label}</dd>
          <small>{describeSourceIPPolicy(access.networkBoundary.sourceIPPolicy)}</small>
        </div>
      </dl>

      {access.note?.trim() && <p className="asset-access-note">{access.note}</p>}

      <section className="asset-access-block" aria-label="有效权限">
        <header className="asset-access-block-head">
          <div>
            <span>EFFECTIVE GRANTS</span>
            <h3>有效权限</h3>
            <p>{grantDecisions.text} · 对象层级、来源路径、授予人与时间均来自实际解析结果。</p>
          </div>
          <div className="asset-access-block-evidence">
            <EvidenceBadge evidence={access.effectiveGrants.evidence} />
            <EvidenceDetail evidence={access.effectiveGrants.evidence} summary="有效权限证据" />
          </div>
        </header>
        {access.effectiveGrants.state === 'collected' && access.effectiveGrants.items.length > 0 ? (
          <div className="asset-access-table-scroll">
            <table className="asset-access-table asset-access-grants">
              <caption>有效权限：主体、对象层级、对象、权限、判定、来源路径、授予人与授予时间；显式 DENY 优先于 allow</caption>
              <thead>
                <tr>
                  <th scope="col">主体类型</th>
                  <th scope="col">名称</th>
                  <th scope="col">对象层级</th>
                  <th scope="col">对象</th>
                  <th scope="col">权限</th>
                  <th scope="col">判定</th>
                  <th scope="col">来源路径</th>
                  <th scope="col">授予人</th>
                  <th scope="col">授予时间</th>
                </tr>
              </thead>
              <tbody>
                {access.effectiveGrants.items.map((grant, index) => <GrantRow key={`${grant.grantee.type}-${grant.grantee.name}-${grant.objectLevel}-${grant.object}-${grant.privilege}-${index}`} grant={grant} />)}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel
            state={access.effectiveGrants.state === 'collected' ? 'empty' : access.effectiveGrants.state}
            reason={access.effectiveGrants.state === 'collected' ? '已采集，但没有可展示的有效权限条目' : access.effectiveGrants.reason}
            title="有效权限"
          />
        )}
      </section>

      <section className="asset-access-block" aria-label="策略覆盖">
        <header className="asset-access-block-head">
          <div>
            <span>POLICY COVERAGE</span>
            <h3>策略覆盖</h3>
            <p>行过滤、列脱敏、标签策略与投影限制：已强制、已声明、未配置、未采集互不替代。</p>
          </div>
          <span className={cx('asset-access-pill', policy.tone)}>{policy.text}</span>
        </header>
        <div className="asset-access-policy-grid">
          <PolicyCard
            eyebrow="ROW FILTERS"
            title="行过滤"
            family={access.policies.rowFilters}
            renderItem={(item) => <RowFilterItem item={item} />}
          />
          <PolicyCard
            eyebrow="COLUMN MASKS"
            title="列脱敏"
            family={access.policies.columnMasks}
            renderItem={(item) => <ColumnMaskItem item={item} />}
          />
          <PolicyCard
            eyebrow="TAG POLICIES"
            title="标签策略（ABAC）"
            family={access.policies.tagPolicies}
            renderItem={(item) => <TagPolicyItem item={item} />}
          />
          <PolicyCard
            eyebrow="PROJECTION LIMITS"
            title="投影 / 聚合限制"
            family={access.policies.projectionRestrictions}
            renderItem={(item) => <ProjectionItem item={item} />}
          />
        </div>
      </section>

      <section className="asset-access-block" aria-label="敏感分类">
        <header className="asset-access-block-head">
          <div>
            <span>SENSITIVE CLASSIFICATION</span>
            <h3>敏感分类</h3>
            <p>分类来源、置信度与最近扫描时间；低于阈值的分类只标注为建议。</p>
          </div>
          <div className="asset-access-block-evidence">
            <EvidenceBadge evidence={access.sensitivity.evidence} />
            <EvidenceDetail evidence={access.sensitivity.evidence} summary="敏感分类证据" />
          </div>
        </header>
        <div className="asset-access-inline-meta">
          <span className={cx('asset-access-pill', sensitivity.tone)}>{sensitivity.text}</span>
          <span>阈值 {formatConfidence(access.sensitivity.threshold)}</span>
          <span>最近扫描：{access.sensitivity.classifications.length > 0 ? formatRunTimestamp(access.sensitivity.classifications[0].lastScannedAt) : '未采集'}</span>
        </div>
        {access.sensitivity.state === 'collected' && access.sensitivity.classifications.length > 0 ? (
          <div className="asset-access-table-scroll">
            <table className="asset-access-table asset-access-sensitivity">
              <caption>敏感分类：列、标签、分类来源、置信度、最近扫描与说明；低置信度只能作为建议</caption>
              <thead>
                <tr>
                  <th scope="col">列</th>
                  <th scope="col">标签</th>
                  <th scope="col">分类来源</th>
                  <th scope="col">置信度</th>
                  <th scope="col">最近扫描</th>
                  <th scope="col">说明</th>
                </tr>
              </thead>
              <tbody>
                {access.sensitivity.classifications.map((item) => {
                  const level = describeSensitivityLevel(item.confidence, access.sensitivity.threshold);
                  return (
                    <tr key={`${item.column}-${item.tag}`} className={cx(item.lowConfidence && 'is-low-confidence')}>
                      <th scope="row"><code>{item.column || '列未采集'}</code></th>
                      <td>{describeSensitivityTag(item.tag)}</td>
                      <td>{describeClassificationSource(item.source)}</td>
                      <td>
                        <span className={cx('asset-access-pill', level.tone)}>{level.label}</span>
                        <small>置信度 {formatConfidence(item.confidence)}</small>
                      </td>
                      <td>{item.lastScannedAt ? formatRunTimestamp(item.lastScannedAt) : '未采集'}</td>
                      <td>{item.note?.trim() || '未提供说明'}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel
            state={access.sensitivity.state === 'collected' ? 'empty' : access.sensitivity.state}
            reason={access.sensitivity.state === 'collected' ? '已扫描，未发现敏感列' : access.sensitivity.reason}
            title="敏感分类"
          />
        )}
        {access.sensitivity.note?.trim() && <p className="asset-access-note">{access.sensitivity.note}</p>}
      </section>

      <section className="asset-access-block" aria-label="权限变更历史">
        <header className="asset-access-block-head">
          <div>
            <span>PERMISSION HISTORY</span>
            <h3>权限变更历史</h3>
            <p>授权人、授权时间与变更前后差异；时间线以语义列表呈现，可键盘与读屏顺序阅读。</p>
          </div>
          <div className="asset-access-block-evidence">
            {changesEvidence && <EvidenceBadge evidence={changesEvidence} />}
            {changesEvidence && <EvidenceDetail evidence={changesEvidence} summary="权限变更证据" />}
          </div>
        </header>
        {changesState === 'collected' && changes && changes.length > 0 ? (
          <ol className="asset-access-timeline" aria-label="权限变更时间线">
            {changes.map((change) => <PermissionChangeItem key={change.id} change={change} />)}
          </ol>
        ) : (
          <DataStatePanel
            state={changesState === 'collected' ? 'empty' : changesState}
            reason={changesState === 'empty' ? changesReason || '已采集，但当前资产没有权限变更记录' : changesReason}
            title="权限变更历史"
          />
        )}
      </section>

      <section className="asset-access-block" aria-label="访问记录">
        <header className="asset-access-block-head">
          <div>
            <span>ACCESS AUDIT</span>
            <h3>访问记录</h3>
            <p>访问者、角色、对象与列、时间、来源应用与结果规模；拒绝记录必须展示原因。</p>
          </div>
          <div className="asset-access-block-evidence">
            {recordsEvidence && <EvidenceBadge evidence={recordsEvidence} />}
            {recordsEvidence && <EvidenceDetail evidence={recordsEvidence} summary="访问记录证据" />}
          </div>
        </header>
        {recordsState === 'collected' && records && records.length > 0 ? (
          <div className="asset-access-table-scroll">
            <table className="asset-access-table asset-access-records">
              <caption>访问记录：访问者、角色、对象与列、时间、来源应用、动作、结果规模与允许 / 拒绝</caption>
              <thead>
                <tr>
                  <th scope="col">访问者</th>
                  <th scope="col">角色</th>
                  <th scope="col">对象与列</th>
                  <th scope="col">时间</th>
                  <th scope="col">来源应用</th>
                  <th scope="col">动作</th>
                  <th scope="col">结果规模</th>
                  <th scope="col">结果</th>
                </tr>
              </thead>
              <tbody>
                {records.map((record) => {
                  const outcome = describeAccessOutcome(record);
                  return (
                    <tr key={record.id} className={cx(outcome.denied && 'is-denied')}>
                      <th scope="row">{record.actor?.trim() || '访问者未采集'}</th>
                      <td>{record.actorRole?.trim() || '角色未采集'}</td>
                      <td>
                        <code>{record.object?.trim() || '对象未采集'}</code>
                        <small>{record.columns?.length ? record.columns.join('、') : '列未采集'}</small>
                      </td>
                      <td>{record.accessedAt ? formatRunTimestamp(record.accessedAt) : '未采集'}</td>
                      <td>{record.sourceApp?.trim() || '来源应用未采集'}</td>
                      <td>{describeAccessAction(record.action)}</td>
                      <td>{formatAccessResultRows(record.resultRows)}</td>
                      <td>
                        <span className={cx('asset-access-pill', outcome.tone)}>{outcome.label}</span>
                        {outcome.denied && <small className="asset-access-denial-reason">拒绝原因：{outcome.hint}</small>}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel
            state={recordsState === 'collected' ? 'empty' : recordsState}
            reason={recordsState === 'empty' ? recordsReason || '已采集，但当前过滤范围内没有访问记录' : recordsReason}
            title="访问记录"
          />
        )}
      </section>

      <div className="asset-access-boundary-grid">
        <CredentialCard credential={access.credential} />
        <NetworkCard boundary={access.networkBoundary} />
      </div>
    </>
  );
}

function GrantRow({ grant }: { grant: EffectiveGrant }) {
  const type = describeGranteeType(grant.grantee?.type);
  const decision = summarizeEffectiveGrant(grant);
  return (
    <tr className={cx(decision.deny && 'is-deny')}>
      <th scope="row">{type.label}</th>
      <td>{grant.grantee?.name?.trim() || '名称未采集'}</td>
      <td>{describeAccessObjectLevel(grant.objectLevel)}</td>
      <td><code>{grant.object?.trim() || '对象未采集'}</code></td>
      <td>{describeAccessPrivilege(grant.privilege)}</td>
      <td>
        <span className={cx('asset-access-pill', decision.tone)}>{decision.label}</span>
        {decision.deny && <small>{decision.hint}</small>}
      </td>
      <td>
        {(grant.sources ?? []).length > 0 ? (
          <ul className="asset-access-source-list" aria-label="授权来源路径">
            {grant.sources.map((source, index) => (
              <li key={`${source.source}-${index}`}>
                <span>{describeGrantSource(source.source)}</span>
                <small>{formatGrantPath(source)}</small>
                {source.deny && <b className="is-deny">DENY</b>}
              </li>
            ))}
          </ul>
        ) : (
          <small>{grant.sourcePath?.length ? grant.sourcePath.join(' → ') : '来源路径未采集'}</small>
        )}
      </td>
      <td>{grant.grantedBy?.trim() || '授予人未采集'}</td>
      <td>{grant.grantedAt ? formatRunTimestamp(grant.grantedAt) : '未采集'}</td>
    </tr>
  );
}

function PolicyCard<T>({ eyebrow, title, family, renderItem }: {
  eyebrow: string;
  title: string;
  family: AccessPolicyFamily<T>;
  renderItem: (item: T) => React.ReactNode;
}) {
  const description = describePolicyFamily(family);
  return (
    <section className={cx('asset-access-policy-card', description.state)} aria-label={title}>
      <header className="asset-access-policy-head">
        <div>
          <span>{eyebrow}</span>
          <h4>{title}</h4>
        </div>
        <span className={cx('asset-access-pill', description.tone)}>{description.label}</span>
      </header>
      <div className="asset-access-policy-evidence">
        <EvidenceBadge evidence={family?.evidence} />
        <EvidenceDetail evidence={family?.evidence} summary={`${title}证据`} />
      </div>
      {description.state === 'enforced' || description.state === 'declared' ? (
        <ul className="asset-access-policy-list">
          {(family.items ?? []).map((item, index) => <li key={index}>{renderItem(item)}</li>)}
        </ul>
      ) : (
        <div className={cx('asset-access-policy-missing', description.state)} role="note">
          <strong>{description.label}</strong>
          <p>{family?.reason?.trim() || description.hint}</p>
          <small>{description.hint}</small>
        </div>
      )}
    </section>
  );
}

function PolicyItemHead({ name, enforced }: { name: string; enforced: boolean }) {
  return (
    <div className="asset-access-policy-item-head">
      <strong>{name || '策略未命名'}</strong>
      <span className={cx('asset-access-pill', enforced ? 'positive' : 'warning')}>{enforced ? '已强制' : '已声明'}</span>
    </div>
  );
}

function RowFilterItem({ item }: { item: AccessRowFilterPolicy }) {
  return (
    <div className="asset-access-policy-item">
      <PolicyItemHead name={item.name} enforced={item.enforced} />
      <code>{item.expression?.trim() || '表达式未采集'}</code>
      <small>{item.scope?.trim() || '适用范围未采集'}</small>
      <small>{item.appliesTo?.length ? `适用：${item.appliesTo.join('、')}` : '适用主体未采集'} · {item.enabled ? '已启用' : '未启用'}</small>
      {item.note?.trim() && <p>{item.note}</p>}
    </div>
  );
}

function ColumnMaskItem({ item }: { item: AccessColumnMaskPolicy }) {
  return (
    <div className="asset-access-policy-item">
      <PolicyItemHead name={item.name} enforced={item.enforced} />
      <code>{item.column?.trim() || '列未采集'}</code>
      <small>脱敏方式：{describeColumnMasking(item.masking)}</small>
      <small>{item.appliesTo?.length ? `适用：${item.appliesTo.join('、')}` : '适用主体未采集'} · {item.enabled ? '已启用' : '未启用'}</small>
      {item.note?.trim() && <p>{item.note}</p>}
    </div>
  );
}

function TagPolicyItem({ item }: { item: AccessTagPolicy }) {
  return (
    <div className="asset-access-policy-item">
      <PolicyItemHead name={item.name} enforced={item.enforced} />
      <code>{item.tag?.trim() || '标签未采集'}</code>
      <small>作用：{describeTagEffect(item.effect)} · {item.appliesTo?.trim() || '适用主体未采集'}</small>
      <small>{item.privileges?.length ? `权限：${item.privileges.map((privilege) => describeAccessPrivilege(privilege)).join('、')}` : '权限未采集'} · {item.enabled ? '已启用' : '未启用'}</small>
      {item.note?.trim() && <p>{item.note}</p>}
    </div>
  );
}

function ProjectionItem({ item }: { item: AccessProjectionRestriction }) {
  return (
    <div className="asset-access-policy-item">
      <PolicyItemHead name={item.name} enforced={item.enforced} />
      <p>{item.restriction?.trim() || '限制说明未采集'}</p>
      <small>{typeof item.maxColumns === 'number' ? `最多投影 ${item.maxColumns} 列` : '列数限制未配置'}</small>
      <small>{item.allowedAggregations?.length ? `允许聚合：${item.allowedAggregations.join('、')}` : '聚合限制未配置'}</small>
      {item.note?.trim() && <p>{item.note}</p>}
    </div>
  );
}

function PermissionChangeItem({ change }: { change: AccessPermissionChange }) {
  const diff = diffPermissionChange(change);
  return (
    <li className={cx('asset-access-timeline-item', change.changeType)}>
      <div className="asset-access-timeline-marker" aria-hidden="true" />
      <article>
        <header>
          <time dateTime={change.changedAt ?? undefined}>{change.changedAt ? formatRunTimestamp(change.changedAt) : '变更时间未采集'}</time>
          <span className={cx('asset-access-pill', changeTone(change.changeType))}>{describePermissionChangeType(change.changeType)}</span>
          <span>{change.changedBy?.trim() || '变更人未采集'}</span>
        </header>
        <p>
          <strong>{describeGranteeType(change.grantee?.type).label} · {change.grantee?.name?.trim() || '主体未采集'}</strong>
          <span> → {describeAccessObjectLevel(change.objectLevel)} <code>{change.object?.trim() || '对象未采集'}</code></span>
        </p>
        <div className="asset-access-diff">
          <span>变更前：{formatPrivilegeList(change.before)}</span>
          <span>变更后：{formatPrivilegeList(change.after)}</span>
        </div>
        <ul className="asset-access-diff-list" aria-label="权限变更差异">
          {diff.added.map((privilege) => <li key={`added-${privilege}`} className="added"><span>新增</span><code>{privilege.toUpperCase()}</code></li>)}
          {diff.removed.map((privilege) => <li key={`removed-${privilege}`} className="removed"><span>移除</span><code>{privilege.toUpperCase()}</code></li>)}
          {diff.added.length === 0 && diff.removed.length === 0 && <li className="unchanged"><span>无变化</span></li>}
        </ul>
        <p className="asset-access-change-reason">{change.reason?.trim() || '变更原因未记录'}</p>
      </article>
    </li>
  );
}

function CredentialCard({ credential }: { credential: AssetAccessModel['credential'] }) {
  const expiry = evaluateCredentialExpiry(credential.expiresAt);
  return (
    <section className="asset-access-boundary-card" aria-label="凭证信息">
      <header>
        <div>
          <span>CREDENTIAL</span>
          <h3><KeyRound size={15} aria-hidden="true" />凭证信息</h3>
        </div>
        <div className="asset-access-block-evidence">
          <EvidenceBadge evidence={credential.evidence} />
          <EvidenceDetail evidence={credential.evidence} summary="凭证证据" />
        </div>
      </header>
      <dl className="asset-access-boundary-facts">
        <div><dt>凭证类型</dt><dd>{describeCredentialType(credential.type)}</dd></div>
        <div>
          <dt>Secret 引用</dt>
          <dd><code>{credential.secretRef?.trim() || '未采集'}</code></dd>
          <small>仅显示引用，不包含任何密钥值。</small>
        </div>
        <div><dt>最近轮换</dt><dd>{credential.lastRotatedAt ? formatRunTimestamp(credential.lastRotatedAt) : '未采集'}</dd></div>
        <div><dt>到期时间</dt><dd>{credential.expiresAt ? formatRunTimestamp(credential.expiresAt) : '未登记'}</dd></div>
        <div>
          <dt>剩余天数</dt>
          <dd><span className={cx('asset-access-pill', expiry.tone)}>{expiry.label}</span></dd>
          <small>{expiry.hint}</small>
        </div>
        <div><dt>轮换责任人</dt><dd>{credential.rotationOwner?.trim() || '未登记'}</dd></div>
      </dl>
      {credential.note?.trim() && <p className="asset-access-note">{credential.note}</p>}
    </section>
  );
}

function NetworkCard({ boundary }: { boundary: AccessNetworkBoundary }) {
  const risk = summarizeNetworkRisk(boundary);
  return (
    <section className="asset-access-boundary-card" aria-label="网络边界">
      <header>
        <div>
          <span>NETWORK BOUNDARY</span>
          <h3><ShieldCheck size={15} aria-hidden="true" />网络边界</h3>
        </div>
        <div className="asset-access-block-evidence">
          <EvidenceBadge evidence={boundary.evidence} />
          <EvidenceDetail evidence={boundary.evidence} summary="网络边界证据" />
        </div>
      </header>
      <div className="asset-access-inline-meta">
        <span className={cx('asset-access-pill', risk.tone)}>{risk.label}</span>
        <span>{describeSourceIPPolicy(boundary.sourceIPPolicy)}</span>
      </div>
      <dl className="asset-access-boundary-facts">
        <div><dt>私网连接</dt><dd>{boundary.privateLink ? '已启用' : <span className="asset-access-inline-warning"><ShieldAlert size={13} aria-hidden="true" />未启用</span>}</dd></div>
        <div><dt>代理</dt><dd>{boundary.proxy?.trim() || '未配置'}</dd></div>
        <div><dt>来源 IP 策略</dt><dd>{describeSourceIPPolicy(boundary.sourceIPPolicy)}</dd></div>
        <div>
          <dt>允许 CIDR</dt>
          <dd>{boundary.allowedCIDRs?.length ? boundary.allowedCIDRs.join('、') : '未登记'}</dd>
        </div>
      </dl>
      <ul className="asset-access-risk-reasons" aria-label="网络风险原因">
        {risk.reasons.map((reason) => <li key={reason}><AlertTriangle size={12} aria-hidden="true" />{reason}</li>)}
      </ul>
      {boundary.note?.trim() && <p className="asset-access-note">{boundary.note}</p>}
    </section>
  );
}

function describeColumnMasking(masking?: string | null): string {
  switch ((masking ?? '').trim()) {
    case 'full':
      return '完全脱敏';
    case 'partial':
      return '部分脱敏';
    case 'hash':
      return '哈希';
    case 'null':
      return '置空';
    default:
      return '脱敏方式未采集';
  }
}

function describeTagEffect(effect?: string | null): string {
  switch ((effect ?? '').trim()) {
    case 'allow':
      return '允许';
    case 'deny':
      return '拒绝';
    case 'mask':
      return '脱敏';
    case 'row-filter':
      return '行过滤';
    default:
      return '作用未采集';
  }
}

function changeTone(type?: string | null): 'positive' | 'warning' | 'danger' | 'info' | 'neutral' {
  switch ((type ?? '').trim()) {
    case 'grant':
      return 'positive';
    case 'revoke':
      return 'warning';
    case 'deny':
      return 'danger';
    case 'revoke-deny':
      return 'info';
    case 'modify':
      return 'info';
    default:
      return 'neutral';
  }
}

function formatPrivilegeList(privileges?: string[] | null): string {
  const list = (privileges ?? []).map((privilege) => describeAccessPrivilege(privilege));
  return list.length ? list.join('、') : '无';
}

export default AssetAccess;
