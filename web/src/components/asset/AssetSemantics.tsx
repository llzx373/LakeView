import { useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowRightLeft,
  Bell,
  BookOpen,
  CheckCircle2,
  Code2,
  Database,
  FlaskConical,
  KeyRound,
  Layers3,
  ListTree,
  Network,
  RefreshCw,
  ShieldCheck,
  Siren,
  Sparkles,
  Tag,
  Timer,
  Users,
} from 'lucide-react';
import type {
  AssetSemantics as AssetSemanticsModel,
  DataState,
  EntityRelationship,
  EvidenceMeta,
  MetricCertification,
  MetricConsumer,
  MetricDefinitionDetail,
  MetricDefinitionSummary,
  SemanticEntity,
} from '../../types';
import {
  describeAggregation,
  describeAssetRole,
  describeCardinality,
  describeCertification,
  describeCertificationFilter,
  describeEntity,
  describeEntityKind,
  describeFanOut,
  describeMetricUnit,
  describeTimeBasis,
  describeTimeSemantics,
  describeVerification,
  describeVerifiedQuestion,
  filterMetricsByCertification,
  formatSemanticTimestamp,
  formatSynonyms,
  groupMetricConsumers,
  summarizeAssetSemantics,
  summarizeCertificationCoverage,
  summarizeConflicts,
  type CertificationFilter,
} from '../../semanticMetrics';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

export interface AssetSemanticsProps {
  assetId: string;
  assetName: string;
  semantics: AssetSemanticsModel | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  /** 当前选中的指标 ID；由资产工作区持有，保证刷新与深链接可恢复。 */
  metricId: string | null;
  onSelectMetric: (id: string) => void;
  /** 选中指标的完整定义（独立 GET /api/v1/semantics/metrics/{id}）。 */
  metric: MetricDefinitionDetail | null;
  metricState: DataState;
  metricReason: string;
  metricEvidence?: EvidenceMeta | null;
  onRetryMetric: () => void;
  /** 全量指标注册表（独立 GET /api/v1/semantics/metrics）。 */
  registry: MetricDefinitionSummary[] | null;
  registryState: DataState;
  registryReason: string;
  registryEvidence?: EvidenceMeta | null;
  onRetry: () => void;
}

const CERTIFICATION_FILTERS: Array<{ value: CertificationFilter; label: string }> = [
  { value: 'all', label: '全部认证状态' },
  { value: 'certified', label: '已认证' },
  { value: 'draft', label: '草稿' },
  { value: 'deprecated', label: '已弃用' },
  { value: 'pending-review', label: '待复核' },
];

/**
 * 资产 · 语义页签（路线图 5.1.7、7.1、8）。
 *
 * 数据来自三个独立 GET（资产语义、指标详情按需、全量指标注册表），不进入 2 秒 SSE 快照：
 *  - 语义角色与实体卡：业务实体 → 物理资产 / 主键 / 粒度 / Owner；
 *  - 关系表：Join 路径、基数、防重复计数规则与 fan-out 风险标记；
 *  - 指标清单与详情：公式、过滤条件、时间语义、同义词、单位格式、依赖、fan-out 处理、
 *    变更记录、消费者（仪表盘 / BI / 告警 / Agent）与已验证的自然语言问题 + SQL；
 *  - 全量指标注册表：认证覆盖统计、fan-out 风险数、缺验证样本数，并可按认证状态筛选。
 *
 * 硬性语义：认证状态是定义不是验证结果；没有验证样本时显示「未采集」而不是 0 条已验证；
 * Agent 只登记消费者标识与类型，模型 / 调用 / 敏感暴露治理属于步骤 22。
 */
export function AssetSemantics(props: AssetSemanticsProps) {
  const { assetName, semantics, state, reason, evidence, metricId, onSelectMetric, metric, registry, registryEvidence, onRetry } = props;
  const [certificationFilter, setCertificationFilter] = useState<CertificationFilter>('all');
  const summary = summarizeAssetSemantics(semantics);
  const registryItems = useMemo(() => (Array.isArray(registry) ? registry : []), [registry]);
  const coverage = useMemo(() => summarizeCertificationCoverage(registry), [registry]);
  const filteredMetrics = useMemo(
    () => filterMetricsByCertification(registryItems, certificationFilter),
    [registryItems, certificationFilter],
  );
  const idBase = `asset-semantics-${props.assetId}`;

  return (
    <section className="asset-semantics" aria-label={`${assetName} 语义定义`}>
      <header className="asset-semantics-head">
        <div>
          <span>SEMANTIC LAYER</span>
          <h2>语义与指标</h2>
          <p>
            业务实体、关系与指标定义：认证状态只描述定义是否评审，不代表数值已验证；
            每一块都区分已采集、未采集与仅登记，并披露 fan-out 与防重复计数规则。
          </p>
        </div>
        <div className="asset-semantics-actions">
          {semantics && <EvidenceBadge evidence={semantics.evidence} />}
          {semantics && <EvidenceDetail evidence={semantics.evidence} summary="语义定义证据" />}
          <button type="button" className="secondary-action" onClick={onRetry}>
            <RefreshCw size={14} aria-hidden="true" />刷新语义与指标
          </button>
        </div>
      </header>

      {semantics ? (
        <AssetSemanticsContent
          {...props}
          semantics={semantics}
          summary={summary}
          metricId={metricId}
          onSelectMetric={onSelectMetric}
          metric={metric}
          registryItems={registryItems}
          coverage={coverage}
          filteredMetrics={filteredMetrics}
          certificationFilter={certificationFilter}
          onFilterChange={setCertificationFilter}
          registryEvidence={registryEvidence ?? null}
          idBase={idBase}
        />
      ) : (
        <>
          {evidence && (
            <div className="asset-semantics-fallback-evidence">
              <EvidenceBadge evidence={evidence} />
              <EvidenceDetail evidence={evidence} summary="语义定义证据" />
            </div>
          )}
          <DataStatePanel state={state} reason={reason} title="语义与指标" />
        </>
      )}
    </section>
  );
}

type ContentProps = AssetSemanticsProps & {
  semantics: AssetSemanticsModel;
  summary: ReturnType<typeof summarizeAssetSemantics>;
  registryItems: MetricDefinitionSummary[];
  coverage: ReturnType<typeof summarizeCertificationCoverage>;
  filteredMetrics: MetricDefinitionSummary[];
  certificationFilter: CertificationFilter;
  onFilterChange: (filter: CertificationFilter) => void;
  registryEvidence: EvidenceMeta | null;
  idBase: string;
};

function AssetSemanticsContent(props: ContentProps) {
  const { semantics, summary, idBase, metric } = props;
  const role = describeAssetRole(semantics.role);
  return (
    <>
      <section className="asset-semantics-block" aria-label="语义层中的角色">
        <header className="asset-semantics-block-head">
          <div>
            <span>ROLE IN SEMANTIC LAYER</span>
            <h3>语义层中的角色</h3>
            <p>{semantics.roleNote || role.hint}</p>
          </div>
          <div className="asset-semantics-block-evidence">
            <span className={cx('asset-semantics-pill', role.tone)}>{role.label}</span>
            <EvidenceBadge evidence={semantics.evidence} />
            <EvidenceDetail evidence={semantics.evidence} summary="角色证据" />
          </div>
        </header>
        <dl className="asset-semantics-facts">
          <div><dt><Database size={14} aria-hidden="true" />物理资产</dt><dd>{semantics.assetName || '未采集'}</dd><small>{semantics.namespace || '命名空间未采集'}</small></div>
          <div><dt><Network size={14} aria-hidden="true" />实体</dt><dd>{summary.entityCount} 个</dd><small>业务实体 → 资产 / 主键 / 粒度</small></div>
          <div><dt><Activity size={14} aria-hidden="true" />指标</dt><dd>{summary.metricCount} 个</dd><small>其中已认证定义 {summary.certifiedCount} 个（认证不是验证）</small></div>
          <div><dt><ArrowRightLeft size={14} aria-hidden="true" />关系</dt><dd>{summary.relationshipCount} 条</dd><small>含 Join 路径与防重复计数规则</small></div>
          <div><dt><AlertTriangle size={14} aria-hidden="true" />fan-out 风险</dt><dd>{summary.fanOutCount} 个指标</dd><small>风险指标必须给出处理方式</small></div>
        </dl>
        <p className="asset-semantics-note">{semantics.note}</p>
      </section>

      <section className="asset-semantics-block" aria-label="业务实体">
        <header className="asset-semantics-block-head">
          <div>
            <span>ENTITIES</span>
            <h3>业务实体</h3>
            <p>每个实体绑定一个物理资产与主键；缺少字段时显示未采集，不回落到默认 Schema。</p>
          </div>
          <div className="asset-semantics-block-evidence">
            <EvidenceBadge evidence={semantics.entities[0]?.evidence ?? semantics.evidence} />
            <EvidenceDetail evidence={semantics.entities[0]?.evidence ?? semantics.evidence} summary="实体证据" />
          </div>
        </header>
        {semantics.entities.length > 0 ? (
          <ul className="asset-semantics-entity-grid" aria-label="实体卡片列表">
            {semantics.entities.map((entity) => <EntityCard key={entity.id} entity={entity} />)}
          </ul>
        ) : (
          <DataStatePanel state="empty" reason="已采集：该资产在语义层中没有绑定实体" title="业务实体" />
        )}
      </section>

      <section className="asset-semantics-block" aria-label="实体关系">
        <header className="asset-semantics-block-head">
          <div>
            <span>RELATIONSHIPS</span>
            <h3>实体关系与防重复计数</h3>
            <p>一对多与多对多关系必须给出防重复计数规则；fan-out 标记表示连接会放大行数。</p>
          </div>
          <div className="asset-semantics-block-evidence">
            <EvidenceBadge evidence={semantics.relationships[0]?.evidence ?? semantics.evidence} />
            <EvidenceDetail evidence={semantics.relationships[0]?.evidence ?? semantics.evidence} summary="关系证据" />
          </div>
        </header>
        {semantics.relationships.length > 0 ? (
          <div className="asset-semantics-table-scroll" role="region" aria-label="实体关系表容器（紧凑屏可横向滚动）" tabIndex={0}>
            <table className="asset-semantics-table asset-semantics-relationships">
              <caption>实体关系：左右实体、Join 条件、基数、防重复计数规则与 fan-out 风险</caption>
              <thead>
                <tr>
                  <th scope="col">关系</th>
                  <th scope="col">左实体 → 右实体</th>
                  <th scope="col">Join 条件</th>
                  <th scope="col">基数</th>
                  <th scope="col">防重复计数规则</th>
                  <th scope="col">fan-out 风险</th>
                </tr>
              </thead>
              <tbody>
                {semantics.relationships.map((relationship) => <RelationshipRow key={relationship.id} relationship={relationship} />)}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="empty" reason="已采集：该资产在语义层中没有参与关系" title="实体关系" />
        )}
      </section>

      <section className="asset-semantics-block" aria-label="相关指标清单">
        <header className="asset-semantics-block-head">
          <div>
            <span>METRICS OF THIS ASSET</span>
            <h3>相关指标</h3>
            <p>选中任一指标可在下方查看公式、时间语义、依赖、消费者与验证样本。</p>
          </div>
          <div className="asset-semantics-block-evidence">
            <EvidenceBadge evidence={semantics.metrics[0]?.evidence ?? semantics.evidence} />
            <EvidenceDetail evidence={semantics.metrics[0]?.evidence ?? semantics.evidence} summary="指标清单证据" />
          </div>
        </header>
        {semantics.metrics.length > 0 ? (
          <div className="asset-semantics-table-scroll" role="region" aria-label="相关指标表容器（紧凑屏可横向滚动）" tabIndex={0}>
            <table className="asset-semantics-table asset-semantics-metrics">
              <caption>与该资产相关的指标：认证状态、版本、Owner、聚合方式、单位与 fan-out 风险</caption>
              <thead>
                <tr>
                  <th scope="col">指标</th>
                  <th scope="col">认证状态</th>
                  <th scope="col">版本</th>
                  <th scope="col">Owner</th>
                  <th scope="col">聚合方式</th>
                  <th scope="col">单位</th>
                  <th scope="col">fan-out</th>
                  <th scope="col">查看</th>
                </tr>
              </thead>
              <tbody>
                {semantics.metrics.map((metric) => (
                  <MetricSummaryRow
                    key={metric.id}
                    metric={metric}
                    selected={metric.id === props.metricId}
                    onSelect={() => props.onSelectMetric(metric.id)}
                  />
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="empty" reason="已采集：该资产没有被任何指标依赖" title="相关指标" />
        )}
      </section>

      <section className="asset-semantics-block" aria-label="指标详情">
        <header className="asset-semantics-block-head">
          <div>
            <span>METRIC DETAIL</span>
            <h3>指标详情</h3>
            <p>公式、过滤条件、时间语义、依赖与基数、fan-out 处理、消费者与已验证问题。</p>
          </div>
          <div className="asset-semantics-block-evidence">
            {metric && <EvidenceBadge evidence={metric.evidence} />}
            {metric && <EvidenceDetail evidence={metric.evidence} summary="指标定义证据" />}
            {metric && (
              <button type="button" className="secondary-action" onClick={props.onRetryMetric}>
                <RefreshCw size={14} aria-hidden="true" />刷新指标详情
              </button>
            )}
          </div>
        </header>
        {props.metricId === null ? (
          <DataStatePanel state="not-collected" reason="尚未选择指标：请在上方相关指标或全量注册表中选择一个指标" title="指标详情" />
        ) : metric ? (
          <MetricDetail definition={metric} idBase={idBase} />
        ) : (
          <DataStatePanel state={props.metricState} reason={props.metricReason || '指标详情未采集'} title="指标详情" />
        )}
      </section>

      <RegistryPanel {...props} />
    </>
  );
}

function EntityCard({ entity }: { entity: SemanticEntity }) {
  const described = describeEntity(entity);
  const kind = describeEntityKind(entity.kind);
  return (
    <li className="asset-semantics-entity-card">
      <header>
        <div className="asset-semantics-entity-identity">
          <span className={cx('asset-semantics-pill', kind.tone)}>{kind.label}</span>
          <strong>{entity.name || '实体未命名'}</strong>
          <small>{described.titleText}</small>
        </div>
        <EvidenceBadge evidence={entity.evidence} />
      </header>
      <p className="asset-semantics-entity-description">{entity.description || '业务说明未采集'}</p>
      <dl className="asset-semantics-entity-facts">
        <div><dt><Database size={13} aria-hidden="true" />物理资产</dt><dd>{described.assetText}</dd></div>
        <div><dt><KeyRound size={13} aria-hidden="true" />主键</dt><dd>{described.primaryKeyText}</dd></div>
        <div><dt><Layers3 size={13} aria-hidden="true" />粒度</dt><dd>{described.grainText}</dd></div>
        <div><dt><Tag size={13} aria-hidden="true" />维度</dt><dd>{described.dimensionsText}</dd></div>
        <div><dt><Users size={13} aria-hidden="true" />Owner</dt><dd>{described.ownerText}</dd></div>
      </dl>
      <div className="asset-semantics-entity-foot">
        <EvidenceDetail evidence={entity.evidence} summary="实体证据" />
      </div>
    </li>
  );
}

function RelationshipRow({ relationship }: { relationship: EntityRelationship }) {
  const cardinality = describeCardinality(relationship.cardinality);
  return (
    <tr className={cx(relationship.fanOutRisk && 'is-fanout')}>
      <th scope="row">
        <strong>{relationship.name || relationship.id || '关系未命名'}</strong>
        <small>{relationship.owner || 'Owner 未登记'}</small>
      </th>
      <td>
        <span>{relationship.leftEntityName || '左实体未采集'}</span>
        <span aria-hidden="true"> → </span>
        <span>{relationship.rightEntityName || '右实体未采集'}</span>
      </td>
      <td><code className="asset-semantics-join">{relationship.joinPath || 'Join 条件未采集'}</code></td>
      <td>
        <span className={cx('asset-semantics-pill', cardinality.tone)}>{cardinality.label}</span>
        <small>{cardinality.hint}</small>
      </td>
      <td>{relationship.dedupRule?.trim() || (cardinality.requiresDedup ? '未给出防重复计数规则' : '该基数不强制去重规则')}</td>
      <td>
        <span className={cx('asset-semantics-pill', relationship.fanOutRisk ? 'warning' : 'positive')}>
          {relationship.fanOutRisk ? '存在 fan-out 风险' : '未标记 fan-out 风险'}
        </span>
        <small>{relationship.fanOutNote?.trim() || '未采集 fan-out 说明'}</small>
      </td>
    </tr>
  );
}

function MetricSummaryRow({ metric, selected, onSelect }: { metric: MetricDefinitionSummary; selected: boolean; onSelect: () => void }) {
  const certification = describeCertification(metric.certification);
  const aggregation = describeAggregation(metric.aggregation);
  return (
    <tr className={cx(selected && 'is-selected')}>
      <th scope="row">
        <strong>{metric.displayName || metric.name || '指标未命名'}</strong>
        <small>{metric.name || '指标名未登记'}</small>
      </th>
      <td>
        <span className={cx('asset-semantics-pill', certification.tone)}>{certification.label}</span>
        <small>认证是定义，不是验证结果</small>
      </td>
      <td>{metric.version || '未登记'}</td>
      <td>{metric.owner || 'Owner 未登记'}</td>
      <td>{aggregation.label}</td>
      <td>{metric.unit?.trim() || '单位未声明'}</td>
      <td>
        <span className={cx('asset-semantics-pill', metric.fanOutRisk ? 'warning' : 'positive')}>
          {metric.fanOutRisk ? '有风险' : '未标记'}
        </span>
      </td>
      <td>
        <button type="button" className="asset-semantics-select" aria-pressed={selected} onClick={onSelect}>
          {selected ? '已选中' : '查看详情'}
        </button>
      </td>
    </tr>
  );
}

function MetricDetail({ definition, idBase }: { definition: MetricDefinitionDetail; idBase: string }) {
  const certification = describeCertification(definition.certification);
  const aggregation = describeAggregation(definition.aggregation);
  const time = describeTimeSemantics(definition.timeSemantics);
  const unit = describeMetricUnit(definition.unit);
  const synonyms = formatSynonyms(definition.synonyms);
  const fanOut = describeFanOut(definition.fanOut);
  const consumers = groupMetricConsumers(definition.consumers);
  const verification = describeVerification(definition.verifiedQuestions, definition.verificationState, definition.verificationNote);
  const conflicts = summarizeConflicts(definition.conflicts, definition.grainUnique, definition.grainNote);
  const questions = Array.isArray(definition.verifiedQuestions) ? definition.verifiedQuestions : [];
  const filters = Array.isArray(definition.filters) ? definition.filters.filter((filter) => Boolean(filter?.trim())) : [];
  const changeLog = Array.isArray(definition.changeLog) ? definition.changeLog : [];
  const dependencies = Array.isArray(definition.dependencies) ? definition.dependencies : [];
  const relationships = Array.isArray(definition.relationships) ? definition.relationships : [];

  return (
    <div className="asset-semantics-detail">
      <header className="asset-semantics-detail-head">
        <div>
          <div className="asset-semantics-detail-title">
            <h4>{definition.displayName || definition.name || '指标未命名'}</h4>
            <span className={cx('asset-semantics-pill', certification.tone)}>{certification.label}</span>
            <span className="asset-semantics-pill info">{aggregation.label}</span>
            <span className={cx('asset-semantics-pill', time.basisTone)}>{time.basisLabel}</span>
          </div>
          <p>{definition.description || '业务说明未采集'}</p>
          <dl className="asset-semantics-inline-facts">
            <div><dt>指标名</dt><dd><code>{definition.name || '未登记'}</code></dd></div>
            <div><dt>版本</dt><dd>{definition.version || '未登记'}</dd></div>
            <div><dt>Owner</dt><dd>{definition.owner || 'Owner 未登记'}</dd></div>
            <div><dt>同义词</dt><dd>{synonyms.text}</dd></div>
          </dl>
        </div>
      </header>

      <section className="asset-semantics-subblock" aria-label="计算语义">
        <h4><Code2 size={15} aria-hidden="true" />计算语义</h4>
        <SqlFigure id={`${idBase}-formula`} caption="可读公式（不是可直接执行的 SQL）" sql={definition.formula || '未采集公式'} evidence={definition.evidence} label="指标公式" />
        <div className="asset-semantics-two-col">
          <div>
            <h5>过滤条件</h5>
            {filters.length > 0 ? (
              <ul className="asset-semantics-list">{filters.map((filter) => <li key={filter}>{filter}</li>)}</ul>
            ) : (
              <p className="asset-semantics-muted" role="note">未采集过滤条件：不能假设指标统计了全部数据。</p>
            )}
          </div>
          <div>
            <h5>单位与格式</h5>
            <dl className="asset-semantics-inline-facts">
              <div><dt>单位</dt><dd>{unit.displayUnit || '单位未声明'}</dd></div>
              <div><dt>原始单位</dt><dd>{unit.rawUnit || '未声明'}</dd></div>
              <div><dt>小数位</dt><dd>{unit.decimalsText}</dd></div>
              <div><dt>格式</dt><dd>{unit.formatText}</dd></div>
            </dl>
            <p className="asset-semantics-muted">{certification.hint}</p>
          </div>
        </div>
      </section>

      <section className="asset-semantics-subblock" aria-label="时间语义">
        <h4><Timer size={15} aria-hidden="true" />时间语义</h4>
        <dl className="asset-semantics-inline-facts">
          <div><dt>基线</dt><dd>{time.basisLabel}</dd></div>
          <div><dt>事件时间字段</dt><dd>{time.eventTimeText}</dd></div>
          <div><dt>时区</dt><dd>{time.timezoneText}</dd></div>
          <div><dt>期间定义</dt><dd>{time.periodText}</dd></div>
          <div><dt>迟到数据</dt><dd>{time.lateDataText}</dd></div>
        </dl>
        <p className="asset-semantics-note">{time.note}</p>
      </section>

      <section className="asset-semantics-subblock" aria-label="依赖与基数">
        <h4><ArrowRightLeft size={15} aria-hidden="true" />依赖的实体与关系</h4>
        {dependencies.length > 0 ? (
          <div className="asset-semantics-table-scroll" role="region" aria-label="依赖实体表容器" tabIndex={0}>
            <table className="asset-semantics-table">
              <caption>依赖实体：实体、物理资产与字段</caption>
              <thead>
                <tr><th scope="col">实体</th><th scope="col">物理资产</th><th scope="col">字段</th></tr>
              </thead>
              <tbody>
                {dependencies.map((dependency) => (
                  <tr key={`${dependency.entityId}-${dependency.assetId}`}>
                    <th scope="row">{dependency.entityName || dependency.entityId || '实体未登记'}</th>
                    <td>{dependency.assetName || dependency.assetId || '资产未登记'}</td>
                    <td><code>{(dependency.fields ?? []).join(', ') || '字段未登记'}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="not-collected" reason="未采集依赖实体：不能判断指标读取了哪些表" title="依赖实体" />
        )}
        {relationships.length > 0 ? (
          <div className="asset-semantics-table-scroll" role="region" aria-label="依赖关系表容器" tabIndex={0}>
            <table className="asset-semantics-table">
              <caption>依赖的关系与基数：基数、防重复计数规则与 fan-out 标记（与语义关系注册表同源）</caption>
              <thead>
                <tr><th scope="col">关系</th><th scope="col">基数</th><th scope="col">防重复计数规则</th><th scope="col">fan-out</th></tr>
              </thead>
              <tbody>
                {relationships.map((relationship) => {
                  const cardinality = describeCardinality(relationship.cardinality);
                  return (
                    <tr key={relationship.relationshipId}>
                      <th scope="row">{relationship.name || relationship.relationshipId}</th>
                      <td>{cardinality.label}</td>
                      <td>{relationship.dedupRule?.trim() || (cardinality.requiresDedup ? '未给出防重复计数规则' : '该基数不强制去重规则')}</td>
                      <td>{relationship.fanOutRisk ? '有风险' : '未标记'}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="asset-semantics-muted" role="note">该指标未声明依赖关系：因此不依赖跨实体连接，也不存在关系层面的 fan-out。</p>
        )}
        <div className={cx('asset-semantics-fanout', fanOut.risky && 'is-risky')} role="note">
          <span className={cx('asset-semantics-pill', fanOut.tone)}>{fanOut.label}</span>
          <p>
            <strong>处理方式：</strong>{fanOut.handlingText}
          </p>
          {fanOut.available && fanOut.risky && <p><strong>放大来源：</strong>{fanOut.sourceText}</p>}
        </div>
      </section>

      <section className="asset-semantics-subblock" aria-label="版本与变更记录">
        <h4><ListTree size={15} aria-hidden="true" />版本与变更记录</h4>
        <p className="asset-semantics-muted">当前版本 {definition.version || '未登记'}；认证状态：{certification.label}。{definition.certificationNote || ''}</p>
        {changeLog.length > 0 ? (
          <div className="asset-semantics-table-scroll" role="region" aria-label="变更记录表容器" tabIndex={0}>
            <table className="asset-semantics-table">
              <caption>版本变更记录：版本、时间、变更人与变更说明（按时间升序）</caption>
              <thead>
                <tr><th scope="col">版本</th><th scope="col">时间</th><th scope="col">变更人</th><th scope="col">变更说明</th></tr>
              </thead>
              <tbody>
                {changeLog.map((entry) => (
                  <tr key={`${entry.version}-${entry.changedAt}`}>
                    <th scope="row">{entry.version || '未登记'}</th>
                    <td>{formatSemanticTimestamp(entry.changedAt)}</td>
                    <td>{entry.changedBy || '未登记'}</td>
                    <td>{entry.summary || '未登记变更说明'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="not-collected" reason="未采集版本变更记录：不能判断口径是否发生过变化" title="变更记录" />
        )}
      </section>

      <section className="asset-semantics-subblock" aria-label="消费者">
        <h4><Users size={15} aria-hidden="true" />消费者</h4>
        <p className="asset-semantics-muted">{consumers.text}</p>
        <div className="asset-semantics-consumer-grid">
          {consumers.groups.map((group) => (
            <div key={group.kind} className={cx('asset-semantics-consumer-group', group.count === 0 && 'is-empty')}>
              <h5>
                {group.kind === 'dashboard' && <Activity size={14} aria-hidden="true" />}
                {group.kind === 'bi' && <BookOpen size={14} aria-hidden="true" />}
                {group.kind === 'alert' && <Bell size={14} aria-hidden="true" />}
                {group.kind === 'agent' && <Sparkles size={14} aria-hidden="true" />}
                {group.kind === 'unknown' && <AlertTriangle size={14} aria-hidden="true" />}
                {group.label}
                <span className={cx('asset-semantics-pill', group.tone)}>{group.count}</span>
              </h5>
              {group.count > 0 ? (
                <ul className="asset-semantics-consumer-list">
                  {group.items.map((consumer) => <ConsumerItem key={`${group.kind}-${consumer.id}`} consumer={consumer} />)}
                </ul>
              ) : (
                <p className="asset-semantics-muted" role="note">未登记该类型消费者；这不等于没有消费方。</p>
              )}
            </div>
          ))}
        </div>
        <p className="asset-semantics-muted" role="note">Agent 只登记指标消费者标识与类型；模型、调用量、Token 与敏感暴露治理属于步骤 22。</p>
      </section>

      <section className="asset-semantics-subblock" aria-label="已验证问题与 SQL">
        <h4><CheckCircle2 size={15} aria-hidden="true" />已验证的自然语言问题与 SQL</h4>
        <p className="asset-semantics-muted">{verification.text}</p>
        {verification.hasSamples ? (
          <ol className="asset-semantics-questions">
            {questions.map((question) => {
              const described = describeVerifiedQuestion(question);
              return (
                <li key={question.id}>
                  <p className="asset-semantics-question">{described.question}</p>
                  <SqlFigure
                    id={`${idBase}-question-${question.id}`}
                    caption={`SQL 样本 · 验证人与时间：${described.verifiedText}${described.note ? ` · ${described.note}` : ''}`}
                    sql={described.sql}
                    evidence={definition.evidence}
                    label={`已验证问题的 SQL 样本：${described.question}`}
                  />
                </li>
              );
            })}
          </ol>
        ) : (
          <DataStatePanel
            state={verification.state === 'collected' ? 'empty' : verification.state}
            reason={verification.text}
            title="已验证问题"
          />
        )}
      </section>

      <section className="asset-semantics-subblock" aria-label="口径是否唯一">
        <h4><ShieldCheck size={15} aria-hidden="true" />口径是否唯一</h4>
        <dl className="asset-semantics-inline-facts">
          <div><dt>是否唯一</dt><dd>{conflicts.unique ? '是' : '否 · 口径未统一'}</dd></div>
          <div><dt>历史冲突</dt><dd>{conflicts.count} 条</dd></div>
        </dl>
        <p className={cx('asset-semantics-note', !conflicts.unique && 'is-warning')}>{definition.grainNote || conflicts.text}</p>
        {conflicts.items.length > 0 ? (
          <ul className="asset-semantics-conflicts">
            {conflicts.items.map((conflict) => (
              <li key={conflict.id}>
                <strong>{conflict.label}</strong>
                <p>采纳口径：{conflict.decisionText}</p>
                <p>采纳理由：{conflict.rationaleText}</p>
                <p className="asset-semantics-muted">决策：{conflict.decidedText}</p>
                {conflict.alternatives.length > 0 && (
                  <ul className="asset-semantics-list" aria-label={`${conflict.label} 的候选口径`}>
                    {conflict.alternatives.map((alternative) => <li key={alternative}>{alternative}</li>)}
                  </ul>
                )}
              </li>
            ))}
          </ul>
        ) : (
          <p className="asset-semantics-muted">未登记历史口径冲突。</p>
        )}
      </section>

      <p className="asset-semantics-note">{definition.note}</p>
      <div className="asset-semantics-detail-foot">
        <EvidenceBadge evidence={definition.evidence} />
        <EvidenceDetail evidence={definition.evidence} summary="指标定义证据" />
      </div>
    </div>
  );
}

function ConsumerItem({ consumer }: { consumer: MetricConsumer }) {
  return (
    <li>
      <strong>{consumer.name || consumer.id || '消费者未命名'}</strong>
      <small>{consumer.purpose || '用途未登记'}</small>
      {consumer.note?.trim() && <small>{consumer.note}</small>}
      <EvidenceBadge evidence={consumer.evidence} />
    </li>
  );
}

function RegistryPanel(props: ContentProps) {
  const { registryItems, coverage, filteredMetrics, certificationFilter, onFilterChange, registryState, registryReason, registryEvidence, idBase } = props;
  const filterId = `${idBase}-certification-filter`;
  const groups = [
    { key: 'certified', label: '已认证', tone: 'positive' as const },
    { key: 'draft', label: '草稿', tone: 'pending' as const },
    { key: 'deprecated', label: '已弃用', tone: 'warning' as const },
    { key: 'pending-review', label: '待复核', tone: 'info' as const },
  ];
  return (
    <section className="asset-semantics-block" aria-label="全量指标注册表">
      <header className="asset-semantics-block-head">
        <div>
          <span>METRIC REGISTRY</span>
          <h3>全量指标注册表</h3>
          <p>认证覆盖、fan-out 风险与验证样本缺口来自同一份注册表摘要；可按认证状态筛选。</p>
        </div>
        <div className="asset-semantics-block-evidence">
          <EvidenceBadge evidence={registryItems[0]?.evidence ?? registryEvidence} />
          <EvidenceDetail evidence={registryItems[0]?.evidence ?? registryEvidence} summary="注册表证据" />
        </div>
      </header>
      {registryState === 'collected' && registryItems.length > 0 ? (
        <>
          <dl className="asset-semantics-coverage">
            {groups.map((group) => (
              <div key={group.key}>
                <dt><span className={cx('asset-semantics-pill', group.tone)}>{group.label}</span></dt>
                <dd>{coverage.counts[group.key as MetricCertification]}</dd>
                <small>认证状态（定义评测，不是验证结果）</small>
              </div>
            ))}
            <div>
              <dt><AlertTriangle size={13} aria-hidden="true" />fan-out 风险</dt>
              <dd>{coverage.fanOutRiskCount}</dd>
              <small>依赖会被放大的连接</small>
            </div>
            <div>
              <dt><FlaskConical size={13} aria-hidden="true" />缺验证样本</dt>
              <dd>{coverage.missingVerifiedSampleCount}</dd>
              <small>未采集，不等于 0 条已验证</small>
            </div>
            <div>
              <dt><Siren size={13} aria-hidden="true" />登记口径冲突</dt>
              <dd>{coverage.conflictMetricCount}</dd>
              <small>另有 {coverage.grainNotUniqueCount} 个指标口径未统一</small>
            </div>
          </dl>
          <p className="asset-semantics-note">{coverage.text}</p>
          <div className="asset-semantics-filter">
            <label htmlFor={filterId}>按认证状态筛选</label>
            <select
              id={filterId}
              value={certificationFilter}
              onChange={(event) => onFilterChange(event.target.value as CertificationFilter)}
            >
              {CERTIFICATION_FILTERS.map((option) => (
                <option key={option.value} value={option.value}>{option.label}</option>
              ))}
            </select>
            <span role="status" aria-live="polite">显示 {filteredMetrics.length} / {registryItems.length} 个指标</span>
          </div>
          {filteredMetrics.length > 0 ? (
            <div className="asset-semantics-table-scroll" role="region" aria-label="全量指标注册表容器（紧凑屏可横向滚动）" tabIndex={0}>
              <table className="asset-semantics-table asset-semantics-registry">
                <caption>全量指标注册表：认证状态、版本、Owner、聚合方式、时间语义、fan-out、验证样本与依赖资产</caption>
                <thead>
                  <tr>
                    <th scope="col">指标</th>
                    <th scope="col">认证状态</th>
                    <th scope="col">版本</th>
                    <th scope="col">Owner</th>
                    <th scope="col">聚合方式</th>
                    <th scope="col">时间语义</th>
                    <th scope="col">fan-out</th>
                    <th scope="col">验证样本</th>
                    <th scope="col">依赖资产</th>
                    <th scope="col">查看</th>
                  </tr>
                </thead>
                <tbody>
                  {filteredMetrics.map((metric) => {
                    const certification = describeCertification(metric.certification);
                    const aggregation = describeAggregation(metric.aggregation);
                    const time = describeTimeBasis(metric.timeBasis);
                    const selected = metric.id === props.metricId;
                    return (
                      <tr key={metric.id} className={cx(selected && 'is-selected')}>
                        <th scope="row">
                          <strong>{metric.displayName || metric.name || '指标未命名'}</strong>
                          <small>{metric.name || '指标名未登记'}</small>
                        </th>
                        <td><span className={cx('asset-semantics-pill', certification.tone)}>{certification.label}</span></td>
                        <td>{metric.version || '未登记'}</td>
                        <td>{metric.owner || 'Owner 未登记'}</td>
                        <td>{aggregation.label}</td>
                        <td>{time.label}</td>
                        <td>
                          <span className={cx('asset-semantics-pill', metric.fanOutRisk ? 'warning' : 'positive')}>
                            {metric.fanOutRisk ? '有风险' : '未标记'}
                          </span>
                        </td>
                        <td>
                          {metric.hasVerifiedSamples ? (
                            <span>{metric.verifiedQuestionCount} 条已验证问题</span>
                          ) : (
                            <span className="asset-semantics-missing">未采集验证样本</span>
                          )}
                          {metric.conflictCount > 0 && <small>{metric.conflictCount} 条口径冲突</small>}
                        </td>
                        <td>{(metric.dependencyAssetNames ?? []).filter(Boolean).join('、') || '未登记依赖资产'}</td>
                        <td>
                          <button type="button" className="asset-semantics-select" aria-pressed={selected} onClick={() => props.onSelectMetric(metric.id)}>
                            {selected ? '已选中' : '查看详情'}
                          </button>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          ) : (
            <DataStatePanel
              state="empty"
              reason={`已采集：当前筛选（${describeCertificationFilter(certificationFilter)}）下没有指标`}
              title="全量指标注册表"
            />
          )}
        </>
      ) : (
        <DataStatePanel state={registryState} reason={registryReason || '指标注册表未采集'} title="全量指标注册表" />
      )}
    </section>
  );
}

function SqlFigure({ id, caption, sql, evidence, label }: {
  id: string;
  caption: string;
  sql: string;
  evidence?: EvidenceMeta | null;
  label: string;
}) {
  return (
    <figure className="asset-semantics-sql">
      <figcaption id={`${id}-caption`}>
        <span>{caption}</span>
        <EvidenceBadge evidence={evidence} />
      </figcaption>
      <pre tabIndex={0} aria-label={label} aria-describedby={`${id}-caption`}>{sql}</pre>
    </figure>
  );
}

export default AssetSemantics;
