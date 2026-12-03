import {
  AlertTriangle,
  CircleSlash,
  Coins,
  Database,
  Gauge,
  History,
  ListTree,
  Network,
  RefreshCw,
  ShieldAlert,
  Sparkles,
  TriangleAlert,
  Waypoints,
  Wrench,
} from 'lucide-react';
import type {
  AIAssetDetail,
  AIConfigChange,
  AIEvidenceConfidence,
  AITraceNode,
  AssetAIContext,
  AssetAIConsumer,
  DataState,
  EvidenceMeta,
} from '../../types';
import {
  describeAIAssetKind,
  describeAIAssetStatus,
  describeAssetAIContext,
  describeEvidenceConfidence,
  describeExposureRisk,
  describeGovernanceFlag,
  describePolicyCoverage,
  describeSensitiveColumn,
  describeTraceNodeKind,
  describeTraceNodeStatus,
  describeTraceState,
  formatAITimestamp,
  formatAICallCount,
  formatTraceDuration,
  groupEndToEndChain,
  sortConsumersByRisk,
  summarizeAIConfigChange,
  summarizeAITrace,
  summarizeAssetConsumers,
  summarizeCallMetrics,
  summarizeSensitiveExposure,
} from '../../aiGovernance';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

export interface AssetAIProps {
  assetId: string;
  assetName: string;
  /** 资产 AI 上下文（独立 GET /api/v1/assets/{id}/ai）。 */
  context: AssetAIContext | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  /** 当前选中的 AI 资产；由资产工作区持有，保证刷新与深链接可恢复。 */
  selectedAssetId: string | null;
  onSelectAsset: (assetId: string) => void;
  /** 选中 AI 资产的治理明细（独立 GET /api/v1/ai/assets/{id}）。 */
  detail: AIAssetDetail | null;
  detailState: DataState;
  detailReason: string;
  detailEvidence?: EvidenceMeta | null;
  onRetryDetail: () => void;
  onRetry: () => void;
}

/**
 * 资产 · AI 与模型页签（步骤 22 / 路线图 5.1.7、7.2、8）。
 *
 * AI 资产是湖仓资产的扩展类型，不新增独立导航页（路线图 7.2）：本页签只在该资产
 * 确实被已登记的模型 / Agent 消费时出现，展示「谁在消费我」以及单个 AI 资产的治理明细。
 *
 * 证据边界：
 *  - 策略未采集（not-collected）时敏感暴露风险只能是「无法判定」，界面明确写不能视为已安全；
 *  - 低置信度分类只作为建议，必须带「低置信度建议」标记；
 *  - Token 与成本是估算，必须同时标注「估算 · 非账单 · 数据延迟」；
 *  - 执行 Trace 是字段匹配关联，顶部固定展示「字段匹配关联 · 非分布式 Trace」，不渲染 traceId；
 *  - 端到端血缘以表格为主通道，SVG 图只作为辅助，不承担唯一可访问通道。
 */
export function AssetAI(props: AssetAIProps) {
  const { assetName, context, state, reason, evidence, onRetry } = props;
  const hint = describeAssetAIContext(context);
  return (
    <section className="asset-ai" aria-label={`${assetName} AI 与模型`}>
      <header className="asset-ai-head">
        <div>
          <span>AI ASSETS</span>
          <h2>AI 与模型</h2>
          <p>
            本资产被哪些模型 / Agent 消费，以及这些 AI 资产的数据依赖、工具、调用与 Token、
            敏感暴露、配置变更、执行 Trace 与端到端血缘。策略或分类未采集时不会给出低风险结论。
          </p>
        </div>
        <div className="asset-ai-actions">
          {context && <EvidenceBadge evidence={context.evidence} />}
          {context && <EvidenceDetail evidence={context.evidence} summary="资产 AI 上下文证据" />}
          <button type="button" className="secondary-action" onClick={onRetry}>
            <RefreshCw size={14} aria-hidden="true" />刷新 AI 资产
          </button>
        </div>
      </header>

      {context ? (
        <>
          {hint.attentionCount > 0 && (
            <p className="asset-ai-banner warning" role="note">
              <AlertTriangle size={14} aria-hidden="true" />
              {hint.attentionCount} 个消费方需要优先处理（高风险 / 严重 / 无法判定）；
              风险等级只依据已采集的分类与策略结论，低置信度分类仅作建议。
            </p>
          )}
          <AssetAIContent {...props} context={context} />
        </>
      ) : (
        <>
          {evidence && (
            <div className="asset-ai-fallback-evidence">
              <EvidenceBadge evidence={evidence} />
              <EvidenceDetail evidence={evidence} summary="资产 AI 上下文证据" />
            </div>
          )}
          <DataStatePanel state={state} reason={reason} title="AI 与模型" />
        </>
      )}
    </section>
  );
}

type ContentProps = AssetAIProps & { context: AssetAIContext };

function AssetAIContent(props: ContentProps) {
  const { context, detail, selectedAssetId, idBase } = { ...props, idBase: `asset-ai-${props.assetId}` };
  const consumers = sortConsumersByRisk(context.consumers);
  const exposure = summarizeSensitiveExposure(detail?.exposure);
  const selectedSummary = consumers.find((consumer) => consumer.assetId === selectedAssetId) ?? null;
  return (
    <>
      <section className="asset-ai-block" aria-label="消费本资产的 AI 资产">
        <header className="asset-ai-block-head">
          <div>
            <span>CONSUMERS</span>
            <h3>消费本资产的 AI 资产</h3>
            <p>按风险从高到低排序；选中任一资产可在下方查看完整治理明细。</p>
          </div>
          <div className="asset-ai-block-evidence">
            <EvidenceBadge evidence={context.evidence} />
            <EvidenceDetail evidence={context.evidence} summary="消费者清单证据" />
          </div>
        </header>
        <div className="asset-ai-table-scroll" role="region" aria-label="AI 消费者表容器（紧凑屏可横向滚动）" tabIndex={0}>
          <table className="asset-ai-table asset-ai-consumers">
            <caption>消费本资产的 AI 资产：类型、版本、Owner、状态、调用量、暴露等级、策略覆盖与 traceState</caption>
            <thead>
              <tr>
                <th scope="col">AI 资产</th>
                <th scope="col">类型</th>
                <th scope="col">版本</th>
                <th scope="col">Owner</th>
                <th scope="col">状态</th>
                <th scope="col">调用量</th>
                <th scope="col">暴露等级</th>
                <th scope="col">策略覆盖</th>
                <th scope="col">traceState</th>
                <th scope="col">查看</th>
              </tr>
            </thead>
            <tbody>
              {consumers.map((consumer) => (
                <ConsumerRow
                  key={consumer.assetId}
                  consumer={consumer}
                  selected={consumer.assetId === selectedAssetId}
                  onSelect={() => props.onSelectAsset(consumer.assetId)}
                />
              ))}
            </tbody>
          </table>
        </div>
        <dl className="asset-ai-consumer-summary" aria-label="消费方暴露摘要">
          <div><dt>消费方</dt><dd>{summarizeAssetConsumers(context).consumerCount} 个</dd><small>直接登记数据依赖的 AI 资产</small></div>
          <div><dt>访问敏感列</dt><dd>{summarizeAssetConsumers(context).sensitiveConsumerCount} 个</dd><small>分类已采集且识别到敏感列</small></div>
          <div><dt>需优先处理</dt><dd>{summarizeAssetConsumers(context).attentionCount} 个</dd><small>高风险 / 严重 / 无法判定</small></div>
          <div><dt>最高风险</dt><dd>{describeExposureRisk(context.exposure?.maxRisk).label}</dd><small>{describeExposureRisk(context.exposure?.maxRisk).hint}</small></div>
          <div><dt>风险分布</dt><dd>{summarizeAssetConsumers(context).riskText}</dd><small>无法判定不会退化成低风险</small></div>
          <div><dt>策略覆盖</dt><dd>{summarizeAssetConsumers(context).coverageText}</dd><small>未采集不能视为已覆盖</small></div>
          <div><dt>Token</dt><dd>{summarizeAssetConsumers(context).tokenText}</dd><small>估算口径，不是账单</small></div>
          <div>
            <dt>聚合敏感列</dt>
            <dd>{Array.isArray(context.exposure?.sensitiveColumns) && context.exposure.sensitiveColumns.length > 0
              ? context.exposure.sensitiveColumns.join('、')
              : '未采集或未发现敏感列'}</dd>
            <small>来自各消费者已采集的分类，分类未采集时不写成「无敏感列」</small>
          </div>
        </dl>
        <p className="asset-ai-note">{context.exposure.note}</p>
        <p className="asset-ai-note">{context.note}</p>
      </section>

      <section className="asset-ai-block" aria-label="AI 资产详情">
        <header className="asset-ai-block-head">
          <div>
            <span>AI ASSET DETAIL</span>
            <h3>AI 资产详情</h3>
            <p>数据依赖与字段、特征 / 向量索引来源、语义视图 / 指标与可调用工具（标注是否访问敏感数据）。</p>
          </div>
          <div className="asset-ai-block-evidence">
            {detail && <EvidenceBadge evidence={detail.evidence} />}
            {detail && <EvidenceDetail evidence={detail.evidence} summary="AI 资产证据" />}
            {detail && (
              <button type="button" className="secondary-action" onClick={props.onRetryDetail}>
                <RefreshCw size={14} aria-hidden="true" />刷新明细
              </button>
            )}
          </div>
        </header>
        {detail ? (
          <AIDetail detail={detail} summary={selectedSummary} idBase={idBase} />
        ) : (
          <DataStatePanel
            state={selectedAssetId ? props.detailState : 'not-collected'}
            reason={selectedAssetId
              ? (props.detailReason || 'AI 资产明细未采集')
              : '尚未选择 AI 资产：请在上方消费者清单中选择一个资产查看明细'}
            title="AI 资产详情"
          />
        )}
      </section>

      <section className="asset-ai-block" aria-label="端到端血缘">
        <header className="asset-ai-block-head">
          <div>
            <span>END-TO-END LINEAGE</span>
            <h3>端到端血缘</h3>
            <p>数据 → 特征 / 模型 / Agent → 服务端点：血缘边、已声明依赖与服务关系必须区分展示，表格是主通道。</p>
          </div>
          <div className="asset-ai-block-evidence">
            <EvidenceBadge evidence={context.chain.evidence} />
            <EvidenceDetail evidence={context.chain.evidence} summary="端到端链路证据" />
          </div>
        </header>
        <ChainSection chain={context.chain} evidence={context.chain.evidence} />
      </section>

      <section className="asset-ai-block" aria-label="敏感暴露汇总口径">
        <header className="asset-ai-block-head">
          <div>
            <span>EXPOSURE BOUNDARY</span>
            <h3>敏感暴露的判定边界</h3>
            <p>本页签的暴露摘要只做聚合，具体列、策略与风险依据在 AI 资产明细中逐项披露。</p>
          </div>
          <div className="asset-ai-block-evidence">
            <EvidenceBadge evidence={context.exposure.evidence} />
            <EvidenceDetail evidence={context.exposure.evidence} summary="暴露摘要证据" />
          </div>
        </header>
        <p className={cx('asset-ai-note', !exposure.safeLooking && 'is-warning')}>
          当前选中资产的风险等级：{exposure.risk.label}。{exposure.risk.hint}
        </p>
      </section>
    </>
  );
}

function ConsumerRow({ consumer, selected, onSelect }: { consumer: AssetAIConsumer; selected: boolean; onSelect: () => void }) {
  const kind = describeAIAssetKind(consumer.kind);
  const status = describeAIAssetStatus(consumer.status);
  const risk = describeExposureRisk(consumer.exposureRisk);
  const coverage = describePolicyCoverage(consumer.policyCoverage);
  const trace = describeTraceState(consumer.traceState);
  return (
    <tr className={cx(selected && 'is-selected', risk.attention && 'is-attention')}>
      <th scope="row">
        <strong>{consumer.name || consumer.assetId || 'AI 资产未命名'}</strong>
        <small>{consumer.assetId || '标识未登记'}</small>
        <small>{consumer.purpose || '用途未登记'}</small>
      </th>
      <td><span className={cx('asset-ai-pill', kind.tone)}>{kind.label}</span></td>
      <td>{consumer.version || '未登记'}</td>
      <td>{consumer.owner || 'Owner 未登记'}</td>
      <td><span className={cx('asset-ai-pill', status.tone)}>{status.label}</span></td>
      <td>
        {formatAICallCount(consumer.callCount, consumer.sampleState)}
        {consumer.totalTokens !== null && <small>{`${consumer.totalTokens.toLocaleString('zh-CN')} Token 合计`}</small>}
      </td>
      <td>
        <span className={cx('asset-ai-pill', risk.tone)}>{risk.label}</span>
        {consumer.lowConfidenceCount > 0 && <small>{consumer.lowConfidenceCount} 列低置信度建议</small>}
      </td>
      <td><span className={cx('asset-ai-pill', coverage.tone)}>{coverage.label}</span></td>
      <td>
        <span className="asset-ai-trace-state">{trace.label}</span>
        {consumer.governanceFlags.length > 0 && (
          <small>{consumer.governanceFlags.map((flag) => describeGovernanceFlag(flag).label).join(' · ')}</small>
        )}
      </td>
      <td>
        <button type="button" className="asset-ai-select" aria-pressed={selected} onClick={onSelect}>
          {selected ? '已选中' : '查看明细'}
        </button>
      </td>
    </tr>
  );
}

function AIDetail({ detail, summary, idBase }: { detail: AIAssetDetail; summary: AssetAIConsumer | null; idBase: string }) {
  const kind = describeAIAssetKind(detail.kind);
  const status = describeAIAssetStatus(detail.status);
  return (
    <div className="asset-ai-detail">
      <header className="asset-ai-detail-head">
        <div>
          <div className="asset-ai-detail-title">
            <h4>{detail.name}</h4>
            <span className={cx('asset-ai-pill', kind.tone)}>{kind.label}</span>
            <span className={cx('asset-ai-pill', status.tone)}>{status.label}</span>
            <span className="asset-ai-pill neutral">{detail.version || '版本未登记'}</span>
          </div>
          <p>{detail.description || '用途未采集'}</p>
          <dl className="asset-ai-inline-facts">
            <div><dt>Owner</dt><dd>{detail.owner || 'Owner 未登记'}</dd></div>
            <div><dt>命名空间</dt><dd>{detail.namespace || '未登记'}</dd></div>
            <div><dt>服务端点</dt><dd>{detail.endpoint || '未声明'}</dd></div>
            <div><dt>治理标记</dt><dd>{summary && summary.governanceFlags.length > 0 ? summary.governanceFlags.map((flag) => describeGovernanceFlag(flag).label).join(' · ') : '未发现治理标记'}</dd></div>
          </dl>
        </div>
      </header>

      <section className="asset-ai-subblock" aria-label="数据依赖与字段">
        <h4><Database size={15} aria-hidden="true" />数据依赖与字段</h4>
        <div className="asset-ai-table-scroll" role="region" aria-label="数据依赖表容器" tabIndex={0}>
          <table className="asset-ai-table">
            <caption>AI 资产消费的数据对象与字段：用途与字段清单来自 AI 资产登记</caption>
            <thead>
              <tr><th scope="col">数据对象</th><th scope="col">字段</th><th scope="col">用途</th></tr>
            </thead>
            <tbody>
              {detail.dataDependencies.length > 0 ? detail.dataDependencies.map((dependency) => (
                <tr key={`${dependency.assetId}-${dependency.purpose}`}>
                  <th scope="row">
                    <strong>{dependency.assetName || dependency.assetId || '资产未登记'}</strong>
                    <small>{dependency.assetId || '标识未登记'}</small>
                  </th>
                  <td><code>{(dependency.columns ?? []).join(', ') || '字段未登记'}</code></td>
                  <td>{dependency.purpose || '用途未登记'}</td>
                </tr>
              )) : (
                <tr>
                  <th scope="row">无数据依赖</th>
                  <td>—</td>
                  <td>该资产（例如服务端点）只做转发，不直接读取数据列。</td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        {detail.featureSources.length > 0 && (
          <div className="asset-ai-table-scroll" role="region" aria-label="特征来源表容器" tabIndex={0}>
            <table className="asset-ai-table">
              <caption>特征表与向量索引来源：血缘图按 feature 节点登记，单独列示以便核对链路</caption>
              <thead>
                <tr><th scope="col">节点</th><th scope="col">类型</th><th scope="col">用途</th></tr>
              </thead>
              <tbody>
                {detail.featureSources.map((source) => (
                  <tr key={source.nodeId}>
                    <th scope="row"><strong>{source.name || source.nodeId}</strong><small>{source.nodeId}</small></th>
                    <td>{describeAIAssetKind(source.kind).label}</td>
                    <td>{source.purpose || '用途未登记'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="asset-ai-subblock" aria-label="语义视图与指标">
        <h4><Sparkles size={15} aria-hidden="true" />语义视图 / 指标</h4>
        {detail.semanticViews.length > 0 ? (
          <div className="asset-ai-table-scroll" role="region" aria-label="语义视图表容器" tabIndex={0}>
            <table className="asset-ai-table">
              <caption>引用的步骤 21 语义指标：指标 ID 必须能在语义层注册表中找到</caption>
              <thead>
                <tr><th scope="col">指标</th><th scope="col">指标 ID</th><th scope="col">用途</th></tr>
              </thead>
              <tbody>
                {detail.semanticViews.map((view) => (
                  <tr key={view.metricId}>
                    <th scope="row">{view.displayName || '显示名未登记'}</th>
                    <td><code>{view.metricId}</code></td>
                    <td>{view.purpose || '用途未登记'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="asset-ai-note" role="note">该 AI 资产没有登记语义视图 / 指标：它只消费原始数据对象或特征产物。</p>
        )}
      </section>

      <section className="asset-ai-subblock" aria-label="可调用工具">
        <h4><Wrench size={15} aria-hidden="true" />可调用工具</h4>
        {detail.tools.length > 0 ? (
          <>
            <p className="asset-ai-note" role="note">工具必须显式声明是否访问敏感数据；未声明的工具按「无法判定」处理，不能默认安全。</p>
            <div className="asset-ai-table-scroll" role="region" aria-label="工具清单表容器" tabIndex={0}>
              <table className="asset-ai-table asset-ai-tools">
                <caption>Agent 可调用的工具：用途、是否访问敏感数据、涉及列与调用量</caption>
                <thead>
                  <tr><th scope="col">工具</th><th scope="col">用途</th><th scope="col">敏感数据</th><th scope="col">涉及列</th><th scope="col">调用量</th></tr>
                </thead>
                <tbody>
                  {detail.tools.map((tool) => (
                    <tr key={tool.id} className={cx(tool.accessesSensitiveData && 'is-sensitive')}>
                      <th scope="row"><strong>{tool.name || tool.id}</strong><small>{tool.id}</small></th>
                      <td>{tool.purpose || '用途未登记'}{tool.note?.trim() && <small>{tool.note}</small>}</td>
                      <td>
                        <span className={cx('asset-ai-pill', tool.accessesSensitiveData ? 'danger' : 'positive')}>
                          {tool.accessesSensitiveData ? '访问敏感数据' : '不访问敏感数据'}
                        </span>
                      </td>
                      <td><code>{(tool.sensitiveColumns ?? []).join(', ') || '—'}</code></td>
                      <td>{tool.callCount === null || tool.callCount === undefined ? '未采集' : `${tool.callCount.toLocaleString('zh-CN')} 次`}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        ) : (
          <DataStatePanel state="empty" reason="已采集：该 AI 资产没有登记可调用工具（模型与索引通常不需要工具）" title="可调用工具" />
        )}
      </section>

      <CallCard detail={detail} />
      <ExposureCard detail={detail} idBase={idBase} />
      <ConfigChangeSection detail={detail} />
      <TraceSection detail={detail} idBase={idBase} />

      <p className="asset-ai-note">{detail.note}</p>
      <div className="asset-ai-detail-foot">
        <EvidenceBadge evidence={detail.evidence} />
        <EvidenceDetail evidence={detail.evidence} summary="AI 资产证据" />
      </div>
    </div>
  );
}

function CallCard({ detail }: { detail: AIAssetDetail }) {
  const calls = summarizeCallMetrics(detail.calls);
  const sampleMissing = calls.sample.state !== 'sufficient';
  return (
    <section className="asset-ai-subblock" aria-label="调用与成本">
      <header className="asset-ai-subblock-head">
        <h4><Gauge size={15} aria-hidden="true" />调用与成本</h4>
        <div className="asset-ai-subblock-evidence">
          <EvidenceBadge evidence={detail.calls.evidence} />
          <EvidenceDetail evidence={detail.calls.evidence} summary="调用证据" />
        </div>
      </header>
      <p className={cx('asset-ai-badge', calls.sample.tone)}>{calls.sample.label} · {calls.windowText}</p>
      <dl className="asset-ai-call-grid">
        <div><dt>调用量</dt><dd>{calls.callCountText}</dd><small>窗口 {calls.windowText}</small></div>
        <div><dt>Token</dt><dd>{calls.tokenText}</dd><small>输入 / 输出 / 合计必须自洽</small></div>
        <div><dt>延迟</dt><dd>{calls.latencyText}</dd><small>P50 / P95 · {calls.sample.label}</small></div>
        <div><dt>错误率</dt><dd>{calls.errorRateText}</dd><small>样本不足时不给确定结论</small></div>
        <div className={cx('is-cost', sampleMissing && 'is-muted')}>
          <dt><Coins size={13} aria-hidden="true" />估算成本</dt>
          <dd>{calls.cost.amountText}</dd>
          <small>{calls.cost.available ? `${calls.cost.estimateNote} · ${calls.cost.delayText}` : calls.cost.estimateNote}</small>
        </div>
      </dl>
      {calls.cost.available && (
        <p className="asset-ai-note" role="note">
          {calls.cost.text}
          {detail.calls.cost?.delayNote?.trim() ? ` ${detail.calls.cost.delayNote}` : ''}
        </p>
      )}
      {calls.sample.state === 'insufficient-samples' && (
        <p className="asset-ai-banner warning" role="note">
          <TriangleAlert size={14} aria-hidden="true" />
          样本不足：调用量 {formatAICallCount(detail.calls.callCount, detail.calls.sampleState)}，低于最小样本量{' '}
          {detail.calls.minSamples.toLocaleString('zh-CN')}；因此不给出错误率与成本估算，延迟分位数仅供参考。
        </p>
      )}
      {calls.reasons.map((reason) => (
        <p key={reason} className="asset-ai-note">{reason}</p>
      ))}
    </section>
  );
}

function ExposureCard({ detail, idBase }: { detail: AIAssetDetail; idBase: string }) {
  const exposure = summarizeSensitiveExposure(detail.exposure);
  const coverage = describePolicyCoverage(detail.exposure.policyCoverage);
  const families: Array<{ key: string; label: string; state: string }> = [
    { key: 'rowFilter', label: '行过滤', state: detail.exposure.rowFilterState },
    { key: 'columnMask', label: '列脱敏', state: detail.exposure.columnMaskState },
    { key: 'tagPolicy', label: '标签策略', state: detail.exposure.tagPolicyState },
    { key: 'projection', label: '投影限制', state: detail.exposure.projectionState },
  ];
  const familyDescription = (state: string) => {
    switch (state) {
      case 'enforced': return { label: '已强制', labelText: '按策略强制生效' };
      case 'declared': return { label: '已声明·未强制', labelText: '已配置但未验证生效' };
      case 'not-configured': return { label: '未配置', labelText: '已确认没有配置' };
      case 'not-collected': return { label: '未采集', labelText: '没有采集结果，不能视为安全' };
      default: return { label: '未知状态', labelText: '无法判断策略状态' };
    }
  };
  return (
    <section className="asset-ai-subblock" aria-label="敏感暴露">
      <header className="asset-ai-subblock-head">
        <h4><ShieldAlert size={15} aria-hidden="true" />敏感暴露</h4>
        <div className="asset-ai-subblock-evidence">
          <EvidenceBadge evidence={detail.exposure.evidence} />
          <EvidenceDetail evidence={detail.exposure.evidence} summary="敏感暴露证据" />
        </div>
      </header>
      <dl className="asset-ai-exposure-grid">
        <div><dt>是否访问敏感数据</dt><dd>{exposure.accessText}</dd><small>分类采集状态：{detail.exposure.scanState === 'collected' ? '已采集' : detail.exposure.scanState === 'empty' ? '已采集（无分类）' : '未采集'}</small></div>
        <div><dt>敏感列</dt><dd>{exposure.columnsText}</dd><small>{exposure.lowConfidenceText}</small></div>
        <div><dt>策略覆盖</dt><dd><span className={cx('asset-ai-pill', coverage.tone)}>{coverage.label}</span></dd><small>{coverage.hint}</small></div>
        <div><dt>近 7 天敏感访问</dt><dd>{exposure.accessCountText}</dd><small>未采集时显示未采集，不写成 0</small></div>
        <div className={cx('is-risk', exposure.risk.attention && 'is-attention')}>
          <dt>风险等级</dt><dd><span className={cx('asset-ai-pill', exposure.risk.tone)}>{exposure.risk.label}</span></dd><small>{exposure.risk.hint}</small>
        </div>
      </dl>
      {!exposure.safeLooking && (
        <p className="asset-ai-banner warning" role="note">
          <ShieldAlert size={14} aria-hidden="true" />
          {detail.exposure.policyCoverage === 'not-collected'
            ? '策略未采集：无法确认行过滤与列脱敏是否覆盖敏感列，不能视为已安全。'
            : '当前暴露判定不满足「低风险且策略完整覆盖」：请按风险依据与低置信度建议逐项复核。'}
        </p>
      )}
      <div className="asset-ai-table-scroll" role="region" aria-label="敏感列表容器（紧凑屏可横向滚动）" tabIndex={0}>
        <table className="asset-ai-table asset-ai-columns">
          <caption>敏感列与分类：分类来源、置信度与低置信度建议标记</caption>
          <thead>
            <tr><th scope="col">数据对象</th><th scope="col">列</th><th scope="col">分类</th><th scope="col">来源</th><th scope="col">置信度</th><th scope="col">建议</th></tr>
          </thead>
          <tbody>
            {detail.exposure.columns.length > 0 ? detail.exposure.columns.map((column) => {
              const described = describeSensitiveColumn(column);
              return (
                <tr key={`${column.assetId}-${column.column}`} className={cx(column.lowConfidence && 'is-low-confidence')}>
                  <th scope="row">{column.assetName || column.assetId || '资产未登记'}</th>
                  <td><code>{described.column}</code></td>
                  <td>{described.tagLabel}</td>
                  <td>{described.sourceLabel}</td>
                  <td>{described.confidenceText}</td>
                  <td>
                    {column.lowConfidence
                      ? <span className="asset-ai-pill warning">低置信度建议（需人工复核）</span>
                      : <span className="asset-ai-pill positive">高置信度分类</span>}
                    {column.note?.trim() && <small>{column.note}</small>}
                  </td>
                </tr>
              );
            }) : (
              <tr>
                <th scope="row">无敏感列</th>
                <td>—</td>
                <td>—</td>
                <td>—</td>
                <td>{detail.exposure.scanState === 'not-collected' ? '未采集' : '已采集'}</td>
                <td>{detail.exposure.scanState === 'not-collected' ? '分类未采集，不能视为没有敏感列' : '未发现敏感列'}</td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      <div className="asset-ai-table-scroll" role="region" aria-label="策略覆盖表容器" tabIndex={0}>
        <table className="asset-ai-table asset-ai-policies">
          <caption>四类策略的展示状态：已强制 / 已声明未强制 / 未配置 / 未采集</caption>
          <thead>
            <tr><th scope="col">策略族</th><th scope="col">状态</th><th scope="col">含义</th></tr>
          </thead>
          <tbody>
            {families.map((family) => {
              const described = familyDescription(family.state);
              return (
                <tr key={family.key} className={cx(family.state === 'not-collected' && 'is-not-collected')}>
                  <th scope="row">{family.label}</th>
                  <td><span className={cx('asset-ai-pill', family.state === 'enforced' ? 'positive' : family.state === 'not-collected' ? 'pending' : family.state === 'declared' ? 'warning' : 'danger')}>{described.label}</span></td>
                  <td>{described.labelText}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <div className="asset-ai-risk-reasons" role="note" aria-label="风险判定依据">
        <strong>判定依据</strong>
        <ul>
          {exposure.reasons.map((reason) => <li key={reason}>{reason}</li>)}
        </ul>
        {exposure.note && <p className="asset-ai-note">{exposure.note}</p>}
      </div>
      <span id={`${idBase}-exposure-note`} className="asset-ai-note">
        分类阈值 {detail.exposure.threshold}：置信度低于阈值的分类只作建议；未采集策略不得视为已安全。
      </span>
    </section>
  );
}

function ConfigChangeSection({ detail }: { detail: AIAssetDetail }) {
  return (
    <section className="asset-ai-subblock" aria-label="配置变更历史">
      <header className="asset-ai-subblock-head">
        <h4><History size={15} aria-hidden="true" />配置变更历史</h4>
        <div className="asset-ai-subblock-evidence">
          {detail.configChanges[0] && <EvidenceBadge evidence={detail.configChanges[0].evidence} />}
          {detail.configChanges[0] && <EvidenceDetail evidence={detail.configChanges[0].evidence} summary="配置变更证据" />}
        </div>
      </header>
      {detail.configChangeState === 'collected' && detail.configChanges.length > 0 ? (
        <div className="asset-ai-table-scroll" role="region" aria-label="配置变更表容器（紧凑屏可横向滚动）" tabIndex={0}>
          <table className="asset-ai-table asset-ai-config">
            <caption>配置变更历史：时间、操作人、变更项与前后差异摘要（按时间从新到旧）</caption>
            <thead>
              <tr><th scope="col">时间</th><th scope="col">操作人</th><th scope="col">变更项</th><th scope="col">前后差异</th></tr>
            </thead>
            <tbody>
              {detail.configChanges.map((change) => <ConfigChangeRow key={change.id} change={change} />)}
            </tbody>
          </table>
        </div>
      ) : (
        <DataStatePanel
          state={detail.configChangeState}
          reason={detail.configChangeNote || '配置变更未采集：不能假设配置从未变更'}
          title="配置变更历史"
        />
      )}
      {detail.configChangeState === 'collected' && detail.configChangeNote && (
        <p className="asset-ai-note">{detail.configChangeNote}</p>
      )}
    </section>
  );
}

function ConfigChangeRow({ change }: { change: AIConfigChange }) {
  const described = summarizeAIConfigChange(change);
  return (
    <tr>
      <th scope="row">{described.changedAtText}</th>
      <td>{described.changedBy}</td>
      <td>
        {described.changed.length > 0
          ? described.changed.map((item) => (
            <span key={`${item.kind}-${item.label}`} className="asset-ai-pill info">{item.label || item.kind}</span>
          ))
          : <span className="asset-ai-pill neutral">未发生变更</span>}
        {described.unchanged.length > 0 && <small>另有 {described.unchanged.length} 项未变更</small>}
      </td>
      <td>
        <p>{described.text}</p>
        {described.itemLines.length > 0 && (
          <ul className="asset-ai-diff-list">
            {described.itemLines.map((line) => <li key={line}>{line}</li>)}
          </ul>
        )}
        <EvidenceDetail evidence={change.evidence} summary="变更证据" />
      </td>
    </tr>
  );
}

function TraceSection({ detail, idBase }: { detail: AIAssetDetail; idBase: string }) {
  const trace = summarizeAITrace(detail.trace);
  const traceState = describeTraceState(detail.trace.traceState, detail.trace.distributedTrace);
  return (
    <section className="asset-ai-subblock" aria-label="执行 Trace">
      <header className="asset-ai-subblock-head">
        <h4><Waypoints size={15} aria-hidden="true" />执行 Trace</h4>
        <div className="asset-ai-subblock-evidence">
          <EvidenceBadge evidence={detail.trace.evidence} />
          <EvidenceDetail evidence={detail.trace.evidence} summary="执行 Trace 证据" />
        </div>
      </header>
      <p className="asset-ai-trace-banner" role="note">
        <Network size={14} aria-hidden="true" />
        <strong>{traceState.label}</strong>
        <span>{traceState.explanation}</span>
      </p>
      {trace.available ? (
        <>
          <p className="asset-ai-note">
            {trace.text} 匹配字段：{(detail.trace.matchFields ?? []).join(' / ') || '未声明'}。
          </p>
          <div className="asset-ai-table-scroll" role="region" aria-label="执行节点表容器（紧凑行可横向滚动）" tabIndex={0}>
            <table className="asset-ai-table asset-ai-trace">
              <caption>执行节点（按开始时间升序）：类型、起止时间、时长、状态、关联方式与详情</caption>
              <thead>
                <tr>
                  <th scope="col">#</th>
                  <th scope="col">类型</th>
                  <th scope="col">节点</th>
                  <th scope="col">开始</th>
                  <th scope="col">时长</th>
                  <th scope="col">状态</th>
                  <th scope="col">关联方式</th>
                  <th scope="col">详情</th>
                </tr>
              </thead>
              <tbody>
                {trace.nodes.map((node, index) => <TraceRow key={node.id} node={node} index={index + 1} />)}
              </tbody>
            </table>
          </div>
          {trace.errorCount > 0 && (
            <p className="asset-ai-banner warning" role="note">
              <CircleSlash size={14} aria-hidden="true" />
              有 {trace.errorCount} 个节点失败：失败节点只说明该步骤返回错误，不能据此推断根因。
            </p>
          )}
          <p className="asset-ai-note">{trace.note}</p>
        </>
      ) : (
        <DataStatePanel state={detail.trace.state} reason={trace.reason || '执行 Trace 未采集'} title="执行 Trace" />
      )}
      <span id={`${idBase}-trace-note`} className="asset-ai-note">
        本页签不渲染 traceId：执行节点按字段相等关联，不代表同一次请求的因果传播。
      </span>
    </section>
  );
}

function TraceRow({ node, index }: { node: AITraceNode; index: number }) {
  const kind = describeTraceNodeKind(node.kind);
  const status = describeTraceNodeStatus(node.status);
  const confidence = describeEvidenceConfidence(node.confidence as AIEvidenceConfidence);
  return (
    <tr className={cx(node.status === 'error' && 'is-error')}>
      <td>{index}</td>
      <td><span className={cx('asset-ai-pill', kind.tone)}>{kind.label}</span></td>
      <th scope="row">{node.label || node.id}</th>
      <td>{formatAITimestamp(node.startedAt)}</td>
      <td>{formatTraceDuration(node)}</td>
      <td><span className={cx('asset-ai-pill', status.tone)}>{status.label}</span></td>
      <td>
        <span className={cx('asset-ai-pill', confidence.tone)}>{confidence.label}</span>
        <small>{node.matchField ? `匹配字段 ${node.matchField}` : '匹配字段未声明'}</small>
      </td>
      <td>{node.detail || '未登记详情'}</td>
    </tr>
  );
}

function ChainSection({ chain, evidence }: { chain: AssetAIContext['chain']; evidence: EvidenceMeta }) {
  const grouped = groupEndToEndChain(chain.nodes, chain.edges);
  if (chain.state !== 'collected' || !grouped.available) {
    return (
      <>
        <DataStatePanel
          state={chain.state === 'collected' ? 'not-collected' : chain.state}
          reason={chain.reason || '端到端链路未采集：不能据此判断数据到模型、模型到服务的依赖关系'}
          title="端到端血缘"
        />
        <div className="asset-ai-chain-evidence">
          <EvidenceBadge evidence={evidence} />
          <EvidenceDetail evidence={evidence} summary="端到端链路证据" />
        </div>
      </>
    );
  }
  return (
    <div className="asset-ai-chain">
      <p className="asset-ai-note">{grouped.text}</p>
      <ChainFigure grouped={grouped} />
      <div className="asset-ai-table-scroll" role="region" aria-label="端到端链路节点表容器（紧凑屏可横向滚动）" tabIndex={0}>
        <table className="asset-ai-table asset-ai-chain-nodes">
          <caption>端到端链路节点：血缘节点类型、AI 资产类型、来源与是否已登记</caption>
          <thead>
            <tr><th scope="col">阶段</th><th scope="col">节点</th><th scope="col">血缘节点类型</th><th scope="col">AI 资产类型</th><th scope="col">来源</th><th scope="col">已登记</th></tr>
          </thead>
          <tbody>
            {grouped.stages.flatMap((stage) => stage.nodes.map((node) => (
              <tr key={`${stage.key}-${node.nodeId}`}>
                <th scope="row">{stage.label}</th>
                <td><strong>{node.name}</strong><small>{node.nodeId}</small>{node.note?.trim() && <small>{node.note}</small>}</td>
                <td>{node.kind}</td>
                <td>{node.assetKind ? describeAIAssetKind(node.assetKind).label : '—'}</td>
                <td>
                  <span className={cx('asset-ai-pill', node.source === 'lineage' ? 'info' : 'neutral')}>
                    {node.source === 'lineage' ? '血缘图' : 'AI 资产登记'}
                  </span>
                </td>
                <td>{node.registered ? '是' : '否（仅作为链路节点）'}</td>
              </tr>
            )))}
            {grouped.ungrouped.map((node) => (
              <tr key={`ungrouped-${node.nodeId}`}>
                <th scope="row">其它</th>
                <td><strong>{node.name}</strong><small>{node.nodeId}</small></td>
                <td>{node.kind}</td>
                <td>{node.assetKind ? describeAIAssetKind(node.assetKind).label : '—'}</td>
                <td>{node.source === 'lineage' ? '血缘图' : 'AI 资产登记'}</td>
                <td>{node.registered ? '是' : '否（仅作为链路节点）'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="asset-ai-table-scroll" role="region" aria-label="端到端链路边表容器（紧凑屏可横向滚动）" tabIndex={0}>
        <table className="asset-ai-table asset-ai-chain-edges">
          <caption>端到端链路边：血缘边（带 producerId）/ 已声明依赖 / 服务关系必须区分展示</caption>
          <thead>
            <tr><th scope="col">起点</th><th scope="col">终点</th><th scope="col">边来源</th><th scope="col">producerId</th><th scope="col">用途</th></tr>
          </thead>
          <tbody>
            {chain.edges.map((edge) => {
              const from = chain.nodes.find((node) => node.nodeId === edge.fromNodeId);
              const to = chain.nodes.find((node) => node.nodeId === edge.toNodeId);
              return (
                <tr key={`${edge.source}-${edge.fromNodeId}-${edge.toNodeId}`}>
                  <th scope="row">{from?.name ?? edge.fromNodeId}</th>
                  <td>{to?.name ?? edge.toNodeId}</td>
                  <td>
                    <span className={cx('asset-ai-pill', edge.source === 'lineage' ? 'info' : edge.source === 'declared-dependency' ? 'warning' : 'neutral')}>
                      {edge.source === 'lineage' ? '血缘边' : edge.source === 'declared-dependency' ? '已声明依赖' : '服务关系'}
                    </span>
                  </td>
                  <td><code>{edge.producerId || '—'}</code></td>
                  <td>{edge.purpose || '用途未登记'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p className="asset-ai-note">{chain.note}</p>
      <div className="asset-ai-chain-evidence">
        <EvidenceBadge evidence={evidence} />
        <EvidenceDetail evidence={evidence} summary="端到端链路证据" />
      </div>
    </div>
  );
}

function ChainFigure({ grouped }: { grouped: ReturnType<typeof groupEndToEndChain> }) {
  const width = 720;
  const columnWidth = 210;
  const rowHeight = 34;
  const height = Math.max(120, ...grouped.stages.map((stage) => stage.nodes.length)) * rowHeight + 48;
  return (
    <figure className="asset-ai-chain-figure">
      <figcaption>
        <ListTree size={14} aria-hidden="true" />
        端到端链路示意（辅助图形，等价数据在下方的节点表与边表中）
      </figcaption>
      <svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label={`端到端链路示意：${grouped.stages.map((stage) => `${stage.label} ${stage.nodes.length} 个节点`).join('，')}`}>
        {grouped.stages.map((stage, stageIndex) => {
          const x = 18 + stageIndex * (columnWidth + 24);
          return (
            <g key={stage.key}>
              <text x={x} y={20} className="asset-ai-chain-figure-title">{stage.label}</text>
              {stage.nodes.map((node, nodeIndex) => {
                const y = 34 + nodeIndex * rowHeight;
                return (
                  <g key={`${stage.key}-${node.nodeId}`}>
                    <rect x={x} y={y} width={columnWidth} height={rowHeight - 8} rx={7} className="asset-ai-chain-figure-node" />
                    <text x={x + 10} y={y + 17} className="asset-ai-chain-figure-label">{node.name.slice(0, 26)}</text>
                    {stageIndex < grouped.stages.length - 1 && (
                      <line
                        x1={x + columnWidth}
                        y1={y + (rowHeight - 8) / 2}
                        x2={x + columnWidth + 24}
                        y2={y + (rowHeight - 8) / 2}
                        className="asset-ai-chain-figure-edge"
                        aria-hidden="true"
                      />
                    )}
                  </g>
                );
              })}
              {grouped.stages[stageIndex + 1] && (
                <text x={x + columnWidth + 4} y={height - 6} className="asset-ai-chain-figure-arrow" aria-hidden="true">→</text>
              )}
            </g>
          );
        })}
      </svg>
      <p className="asset-ai-note">
        特征表：{grouped.hasFeature ? '包含' : '不包含'} · 向量索引：{grouped.hasVectorIndex ? '包含' : '不包含'} ·
        服务端点：{grouped.hasEndpoint ? '包含' : '不包含'}。
      </p>
    </figure>
  );
}

export default AssetAI;
