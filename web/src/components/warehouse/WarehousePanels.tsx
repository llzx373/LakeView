import { AlertTriangle, Clock3, Gauge, MemoryStick, ShieldCheck, Warehouse } from 'lucide-react';
import type {
  AutoScaleState,
  CapacityBreakdown,
  EvidenceMeta,
  ObjectStorageStats,
  RecommendationBlock,
  ResourceUsage,
  SlotState,
  WarehouseCostLink,
  WarehouseDetail,
  WorkloadGroupBlock,
} from '../../types';
import {
  autoScaleDirectionLabel,
  describeAutoScale,
  describeAutoScaleEvent,
  describeObjectStorage,
  describeRecommendation,
  describeRecommendationBlock,
  describeResourceMetric,
  describeSlots,
  describeWorkloadGroup,
  formatWarehouseDuration,
  formatWarehouseNumber,
  formatWarehousePercent,
  formatWarehouseTimestamp,
  summarizeCapacityBreakdown,
  summarizeResourceAlerts,
  workloadPriorityLabel,
} from '../../warehouseCapacity';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

/** 每个 Warehouse 区块共用的标题与证据区。 */
function WarehouseBlockHeader({ eyebrow, title, description, evidence }: {
  eyebrow: string;
  title: string;
  description: string;
  evidence?: EvidenceMeta;
}) {
  return (
    <header className="warehouse-block-head">
      <div>
        <span>{eyebrow}</span>
        <h2>{title}</h2>
        <p>{description}</p>
      </div>
      <div className="warehouse-block-meta">
        <EvidenceBadge evidence={evidence} compact={false} />
        <EvidenceDetail evidence={evidence} summary={`${title}证据`} />
      </div>
    </header>
  );
}

function WarehouseBlockNote({ children }: { children: React.ReactNode }) {
  return <p className="warehouse-note">{children}</p>;
}

export function WarehouseDetailPanels({ detail }: { detail: WarehouseDetail }) {
  return (
    <div className="warehouse-blocks">
      <AutoScalePanel autoScale={detail.autoScale} />
      <SlotPanel slots={detail.slots} />
      <ResourcePanel resources={detail.resources} />
      <ObjectStoragePanel storage={detail.objectStorage} />
      <CapacityPanel capacity={detail.capacity} />
      <WorkloadGroupPanel block={detail.workloadGroups} />
      <RecommendationPanel block={detail.recommendations} />
      <CostLinkPanel costLink={detail.costLink} />
    </div>
  );
}

/** Auto-scale：当前 / 目标 / 范围 + 扩缩容事件表。 */
export function AutoScalePanel({ autoScale }: { autoScale: AutoScaleState }) {
  const description = describeAutoScale(autoScale);
  return (
    <section className="panel warehouse-block" aria-label="Auto-scale 与扩缩容">
      <WarehouseBlockHeader
        eyebrow="AUTO-SCALE"
        title="Auto-scale 与扩缩容"
        description="当前集群数、目标集群数与范围；事件列表按时间倒序，最近一次在最前。"
        evidence={autoScale.evidence}
      />
      {autoScale.state !== 'collected' ? (
        <DataStatePanel state={autoScale.state} reason={autoScale.reason} title="Auto-scale 与扩缩容" className="warehouse-block-state" />
      ) : (
        <>
          <p className="warehouse-block-summary">{description.text}</p>
          <div className="warehouse-fact-grid">
            <div><span>当前集群</span><strong>{formatWarehouseNumber(autoScale.currentClusters)}</strong></div>
            <div><span>目标集群</span><strong>{formatWarehouseNumber(autoScale.targetClusters)}</strong></div>
            <div><span>范围</span><strong>{formatWarehouseNumber(autoScale.minClusters)}–{formatWarehouseNumber(autoScale.maxClusters)}</strong></div>
            <div><span>扩缩容状态</span><strong>{autoScale.inProgress ? '进行中' : '稳定'}</strong></div>
          </div>
          {autoScale.events.length ? (
            <div className="warehouse-table-scroll">
              <table className="warehouse-table" aria-label="扩缩容事件表">
                <thead>
                  <tr><th scope="col">时间</th><th scope="col">方向</th><th scope="col">集群数</th><th scope="col">耗时</th><th scope="col">原因</th></tr>
                </thead>
                <tbody>
                  {autoScale.events.map((event) => {
                    const eventDescription = describeAutoScaleEvent(event);
                    return (
                      <tr key={event.id}>
                        <td>{formatWarehouseTimestamp(event.at)}</td>
                        <th scope="row"><span className={cx('warehouse-direction', eventDescription.tone)}>{autoScaleDirectionLabel(event.direction)}</span></th>
                        <td>{formatWarehouseNumber(event.clustersFrom)} → {formatWarehouseNumber(event.clustersTo)}</td>
                        <td>{formatWarehouseDuration(event.durationMs)}</td>
                        <td>{event.reason || '未记录原因'}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          ) : <WarehouseBlockNote>当前没有扩缩容事件。</WarehouseBlockNote>}
          <WarehouseBlockNote>{autoScale.note}</WarehouseBlockNote>
        </>
      )}
    </section>
  );
}

/** Slot：已配置 / 已分配 / 实际利用 / 空闲四个原始值 + 利用率。 */
export function SlotPanel({ slots }: { slots: SlotState }) {
  const description = describeSlots(slots);
  const width = description.utilizationPercent === null ? 0 : Math.max(0, Math.min(100, description.utilizationPercent));
  const values: Array<{ key: string; label: string; value: number | null }> = [
    { key: 'configured', label: '已配置', value: description.configured },
    { key: 'allocated', label: '已分配', value: description.allocated },
    { key: 'utilized', label: '实际利用', value: description.utilized },
    { key: 'idle', label: '空闲', value: description.idle },
  ];
  return (
    <section className="panel warehouse-block" aria-label="Slot 口径">
      <WarehouseBlockHeader
        eyebrow="SLOT ALLOCATION"
        title="Slot 口径"
        description="利用率 = 实际利用 / 已配置；四个原始值必须同时展示，百分比不能替代它们。"
        evidence={slots.evidence}
      />
      {slots.state !== 'collected' ? (
        <DataStatePanel state={slots.state} reason={slots.reason} title="Slot 口径" className="warehouse-block-state" />
      ) : (
        <>
          <div className="warehouse-slot-grid">
            {values.map((item) => (
              <div className="warehouse-slot-card" key={item.key} data-slot={item.key}>
                <span>{item.label}</span>
                <strong>{item.value === null ? '未采集' : formatWarehouseNumber(item.value)}</strong>
              </div>
            ))}
          </div>
          <div className="warehouse-slot-utilization">
            <div
              className="warehouse-progress"
              role="progressbar"
              aria-label="Slot 利用率（实际利用 / 已配置）"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={description.utilizationPercent === null ? undefined : Math.round(width)}
              aria-valuetext={description.utilizationPercent === null ? '不可计算' : `${width.toFixed(1)}%`}
            >
              <i style={{ width: `${width}%` }} />
              <span>{description.utilizationPercent === null ? '不可计算' : `${width.toFixed(1)}%`}</span>
            </div>
            <p>{description.utilizationText}</p>
            <small>{description.consistencyText}</small>
          </div>
        </>
      )}
    </section>
  );
}

/** 资源联合分析：逐项利用率 + 绝对量 + 成对阈值组合。 */
export function ResourcePanel({ resources }: { resources: ResourceUsage }) {
  const alerts = summarizeResourceAlerts(resources);
  return (
    <section className="panel warehouse-block" aria-label="资源联合分析">
      <WarehouseBlockHeader
        eyebrow="RESOURCE CORRELATION"
        title="资源联合分析"
        description="CPU / 内存 / 磁盘 / 网络 / Spill 同时给出利用率与绝对量，并用成对阈值标注「CPU 高且 Spill 也高」这类组合。"
        evidence={resources.evidence}
      />
      {resources.state !== 'collected' ? (
        <DataStatePanel state={resources.state} reason={resources.reason} title="资源联合分析" className="warehouse-block-state" />
      ) : (
        <>
          <p className={cx('warehouse-alert', alerts.tone)} role="status">{alerts.text}</p>
          {resources.flags.length > 0 && <p className="warehouse-flags">资源标记：{resources.flags.join(' · ')}</p>}
          <div className="warehouse-table-scroll">
            <table className="warehouse-table" aria-label="资源联合分析数据表">
              <thead>
                <tr><th scope="col">资源</th><th scope="col">利用率</th><th scope="col">绝对量 / 容量</th><th scope="col">阈值</th><th scope="col">信号</th><th scope="col">说明</th></tr>
              </thead>
              <tbody>
                {resources.metrics.map((metric) => {
                  const metricDescription = describeResourceMetric(metric);
                  return (
                    <tr key={metric.kind}>
                      <th scope="row">{metric.label || metric.kind}</th>
                      <td>{formatWarehousePercent(metric.utilization)}</td>
                      <td>{metricDescription.absoluteText}</td>
                      <td>{`偏高 ${formatWarehousePercent(metric.threshold)} / 临界 ${formatWarehousePercent(metric.criticalThreshold)}`}</td>
                      <td><span className={cx('warehouse-signal', metricDescription.tone)}>{metric.signalLabel || '未知信号'}</span></td>
                      <td>{metric.note || '—'}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <ul className="warehouse-combo-list" aria-label="资源组合判定">
            {resources.combinations.map((combination) => (
              <li key={combination.id} className={combination.active ? 'active' : 'idle'}>
                <span className="warehouse-combo-state">{combination.active ? '已触发' : '未触发'}</span>
                <strong>{combination.label}</strong>
                <small>{combination.metrics.join(' + ')}</small>
                {combination.active && <p>{combination.detail}</p>}
              </li>
            ))}
          </ul>
          <WarehouseBlockNote>{resources.jointNote}</WarehouseBlockNote>
        </>
      )}
    </section>
  );
}

/** 对象存储：请求量、错误率、限流与读写延迟。 */
export function ObjectStoragePanel({ storage }: { storage: ObjectStorageStats }) {
  const description = describeObjectStorage(storage);
  return (
    <section className="panel warehouse-block" aria-label="对象存储请求口径">
      <WarehouseBlockHeader
        eyebrow="OBJECT STORAGE"
        title="对象存储请求口径"
        description="RustFS / S3 兼容对象存储的请求量、错误率、限流次数与读写 P50 / P95 延迟。"
        evidence={storage.evidence}
      />
      {storage.state !== 'collected' ? (
        <DataStatePanel state={storage.state} reason={storage.reason} title="对象存储请求口径" className="warehouse-block-state" />
      ) : (
        <>
          <dl className="warehouse-fact-grid">
            <div><dt>请求量</dt><dd>{description.requestText}</dd></div>
            <div><dt>错误率</dt><dd>{description.errorText}</dd></div>
            <div><dt>限流</dt><dd>{description.throttleText}</dd></div>
            <div><dt>读写延迟</dt><dd>{description.latencyText}</dd></div>
          </dl>
          <WarehouseBlockNote>{storage.sourceDescription}</WarehouseBlockNote>
          <WarehouseBlockNote>{storage.note}</WarehouseBlockNote>
        </>
      )}
    </section>
  );
}

/** 容量三分：配置 / 已用 / 可用分别展示，不合并。 */
export function CapacityPanel({ capacity }: { capacity: CapacityBreakdown }) {
  const summary = summarizeCapacityBreakdown(capacity);
  return (
    <section className="panel warehouse-block" aria-label="容量三分口径">
      <WarehouseBlockHeader
        eyebrow="CAPACITY SPLIT"
        title="容量三分口径"
        description="配置容量、已用容量、可用容量分别给出独立的容量数值与证据，禁止合并成一个“总容量”。"
        evidence={capacity.evidence}
      />
      {capacity.state !== 'collected' ? (
        <DataStatePanel state={capacity.state} reason={capacity.reason} title="容量三分口径" className="warehouse-block-state" />
      ) : (
        <>
          <p className="warehouse-block-summary">{summary.text}</p>
          <div className="warehouse-capacity-grid">
            {summary.rows.map((row) => (
              <article className={cx('warehouse-capacity-card', row.key, row.missing && 'is-missing')} key={row.key} aria-label={`${row.label} ${row.text}`}>
                <span>{row.label}</span>
                <strong>{row.text}</strong>
                {row.figure ? <EvidenceBadge evidence={row.figure.evidence} /> : <small>该口径没有证据</small>}
              </article>
            ))}
          </div>
          <WarehouseBlockNote>{summary.separationNote}</WarehouseBlockNote>
          <WarehouseBlockNote>{capacity.note}</WarehouseBlockNote>
          {capacity.reason && <WarehouseBlockNote>{capacity.reason}</WarehouseBlockNote>}
        </>
      )}
    </section>
  );
}

/** 工作负载组：优先级、配额、用量与超配额标记。 */
export function WorkloadGroupPanel({ block }: { block: WorkloadGroupBlock }) {
  return (
    <section className="panel warehouse-block" aria-label="工作负载组与配额">
      <WarehouseBlockHeader
        eyebrow="WORKLOAD GROUPS"
        title="工作负载组与配额"
        description="优先级、资源配额与当前用量；用量超过配额时标记「超配额」。"
        evidence={block.evidence}
      />
      {block.state !== 'collected' ? (
        <DataStatePanel state={block.state} reason={block.reason} title="工作负载组与配额" className="warehouse-block-state" />
      ) : (
        <>
          {block.groups.length ? (
            <div className="warehouse-table-scroll">
              <table className="warehouse-table" aria-label="工作负载组配额数据表">
                <thead>
                  <tr><th scope="col">工作负载组</th><th scope="col">优先级</th><th scope="col">配额</th><th scope="col">用量</th><th scope="col">并发</th><th scope="col">状态</th></tr>
                </thead>
                <tbody>
                  {block.groups.map((group) => {
                    const description = describeWorkloadGroup(group);
                    return (
                      <tr key={group.name}>
                        <th scope="row">{group.name}</th>
                        <td>{workloadPriorityLabel(group.priority)}</td>
                        <td>{formatWarehouseNumber(group.quotaSlots)} slot</td>
                        <td>{description.usageText}</td>
                        <td>{description.concurrencyText}</td>
                        <td><span className={cx('warehouse-status-pill', description.tone)}>{description.overQuota ? '超配额' : description.tone === 'warning' ? '接近配额' : '配额内'}</span></td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          ) : <WarehouseBlockNote>当前没有工作负载组。</WarehouseBlockNote>}
          <WarehouseBlockNote>{block.note}</WarehouseBlockNote>
        </>
      )}
    </section>
  );
}

/** 容量建议：类型、依据、动作、审批与「仅建议、未执行」声明。 */
export function RecommendationPanel({ block }: { block: RecommendationBlock }) {
  const description = describeRecommendationBlock(block);
  return (
    <section className="panel warehouse-block" aria-label="容量建议">
      <WarehouseBlockHeader
        eyebrow="CAPACITY ADVICE"
        title="容量建议"
        description="由固定阈值规则生成的建议；每条都标记是否需要审批，并声明未执行任何变更。"
        evidence={block.evidence}
      />
      {block.state !== 'collected' ? (
        <>
          <DataStatePanel state={block.state} reason={block.reason} title="容量建议" className="warehouse-block-state" />
          <p className="warehouse-declaration"><ShieldCheck size={14} aria-hidden="true" />{description.declaration}</p>
        </>
      ) : (
        <>
          <div className={cx('warehouse-declaration', !description.allUnexecuted && 'danger')}>
            <ShieldCheck size={14} aria-hidden="true" />
            <span>{description.declaration} · {description.text}</span>
          </div>
          {block.items.length ? (
            <div className="warehouse-recommendation-list">
              {block.items.map((recommendation) => {
                const recommendationDescription = describeRecommendation(recommendation);
                return (
                  <article className={cx('warehouse-recommendation', recommendationDescription.tone)} key={recommendation.id} aria-label={`容量建议：${recommendation.title}`}>
                    <header>
                      <span className="warehouse-recommendation-type">{recommendationDescription.typeLabel}</span>
                      <span className={cx('warehouse-status-pill', recommendationDescription.tone)}>{recommendationDescription.executedText}</span>
                    </header>
                    <h3>{recommendation.title}</h3>
                    <dl className="warehouse-recommendation-facts">
                      <div>
                        <dt>依据数据</dt>
                        <dd>
                          <ul className="warehouse-recommendation-basis">
                            {(recommendation.dataBasis.length ? recommendation.dataBasis : ['未提供依据数据']).map((basis) => <li key={basis}>{basis}</li>)}
                          </ul>
                        </dd>
                      </div>
                      <div><dt>判断理由</dt><dd>{recommendation.rationale || '未提供理由'}</dd></div>
                      <div><dt>建议动作</dt><dd>{recommendation.action || '未提供动作'}</dd></div>
                      <div><dt>预期影响</dt><dd>{recommendation.expectedImpact || '未提供预期影响'}</dd></div>
                    </dl>
                    <p className="warehouse-approval">
                      <Clock3 size={13} aria-hidden="true" />
                      {recommendationDescription.approvalText}。{recommendation.approvalNote}
                    </p>
                    <p className="warehouse-declaration">
                      <ShieldCheck size={13} aria-hidden="true" />
                      {recommendationDescription.declaration}
                    </p>
                    <WarehouseBlockNote>{recommendation.note}</WarehouseBlockNote>
                    <footer>
                      <EvidenceBadge evidence={recommendation.evidence} />
                      <EvidenceDetail evidence={recommendation.evidence} summary="建议证据" />
                    </footer>
                  </article>
                );
              })}
            </div>
          ) : <WarehouseBlockNote>当前没有需要处理的容量建议。</WarehouseBlockNote>}
          <WarehouseBlockNote>{block.note}</WarehouseBlockNote>
        </>
      )}
    </section>
  );
}

/** Warehouse ↔ 成本归集键：只给关联口径，不伪造仓库级金额。 */
export function CostLinkPanel({ costLink }: { costLink: WarehouseCostLink }) {
  return (
    <section className="panel warehouse-block warehouse-cost-link" aria-label="与成本域的关联">
      <WarehouseBlockHeader
        eyebrow="COST ATTRIBUTION LINK"
        title="与成本域的关联"
        description="复用成本记录的 Warehouse 归集字段；Warehouse 页面不重建仓库级成本金额。"
        evidence={costLink.evidence}
      />
      <dl className="warehouse-fact-grid">
        <div><dt>归集键</dt><dd>{costLink.attributionKeys.length ? costLink.attributionKeys.join(' · ') : '未标注'}</dd></div>
        <div><dt>成本接口</dt><dd><code>{costLink.costEndpoint || '—'}</code></dd></div>
        <div><dt>默认归集维度</dt><dd>{costLink.costGroupBy || '—'}</dd></div>
      </dl>
      <WarehouseBlockNote>{costLink.note}</WarehouseBlockNote>
    </section>
  );
}

/** 详情页顶部摘要条：规格、Owner、环境、状态与最近活动。 */
export function WarehouseHero({ detail }: { detail: WarehouseDetail }) {
  const warehouse = detail.warehouse;
  const spillMetric = detail.resources.metrics.find((metric) => metric.kind === 'spill');
  return (
    <section className="panel warehouse-hero" aria-label={`${warehouse.name} 概览`}>
      <div className="warehouse-hero-icon" aria-hidden="true"><Warehouse size={22} /></div>
      <div className="warehouse-hero-copy">
        <span>{warehouse.id}</span>
        <h2>{warehouse.name}</h2>
        <p>{warehouse.sizeLabel} · Owner {warehouse.owner} · 环境 {warehouse.environment}</p>
        <small className="warehouse-time-basis">{warehouse.timeBasis}</small>
      </div>
      <dl className="warehouse-hero-facts">
        <div><dt>状态</dt><dd>{warehouse.statusLabel}</dd></div>
        <div><dt>最近活动</dt><dd>{formatWarehouseTimestamp(warehouse.lastActivityAt)}</dd></div>
        <div><dt>Spill 利用率</dt><dd><MemoryStick size={13} aria-hidden="true" />{detail.resources.state === 'collected' ? formatWarehousePercent(spillMetric?.utilization) : '未采集'}</dd></div>
        <div><dt>建议</dt><dd>{detail.recommendations.state === 'collected' ? `${detail.recommendations.items.length} 条 · 未执行` : '未采集'}</dd></div>
      </dl>
      <div className="warehouse-hero-meta">
        <Gauge size={14} aria-hidden="true" />
        <EvidenceBadge evidence={warehouse.evidence} />
        <EvidenceDetail evidence={warehouse.evidence} summary="Warehouse 证据" />
      </div>
      {detail.recommendations.items.some((item) => item.severity === 'critical') && (
        <p className="warehouse-hero-warning"><AlertTriangle size={14} aria-hidden="true" />存在 critical 级容量建议（仅建议，未执行）。</p>
      )}
    </section>
  );
}
