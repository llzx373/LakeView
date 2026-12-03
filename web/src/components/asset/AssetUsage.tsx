import { useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowRightLeft,
  Clock3,
  Database,
  RefreshCw,
  Share2,
  ShieldAlert,
  Users,
} from 'lucide-react';
import type {
  AssetUsage as AssetUsageModel,
  DataState,
  EvidenceMeta,
  SharingObject,
  TopConsumer,
} from '../../types';
import {
  describeDownstreamConsumers,
  describeSharingObject,
  describeSharingSubscriberStatus,
  describeTopConsumer,
  describeUpstreamDependency,
  describeUsageConsumerKind,
  describeUsagePeak,
  describeUsageSummary,
  describeUsageTrend,
  formatUsageCount,
  formatUsageTimestamp,
  summarizeDeprecation,
} from '../../usageCenter';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { AreaChart } from '../Charts';
import { DeprecationRequestDialog } from './DeprecationRequestDialog';

export interface AssetUsageProps {
  assetId: string;
  assetName: string;
  usage: AssetUsageModel | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta | null;
  sharing: SharingObject[] | null;
  sharingState: DataState;
  sharingReason: string;
  sharingEvidence?: EvidenceMeta | null;
  onRetry: () => void;
}

/**
 * 资产 · 使用与共享页签（路线图 5.1.6、7.1、10.5）。
 *
 * 数据来自两个独立 GET；每块独立展示证据与采集状态：
 *  - 使用热度：查询次数 / 独立用户 / 最近访问 / 读写量、趋势与高峰时段；
 *  - 高频消费者：用户、角色、查询、仪表盘、应用五类；
 *  - 上下游：写入方与下游消费团队（与血缘页签同源，仅 1 跳）；
 *  - 共享清单：内部清单 / Marketplace / 外部订阅、订阅者、只读意图与刷新状态；
 *  - 弃用：状态机、通知与确认、替代资产与下一步建议（仅建议，未执行）。
 *
 * 硬性语义：未采集不等于 0 访问或没有消费者；只读意图不等于已强制只读；
 * 通知与弃用只登记申请，绝不发送真实通知或改变状态。
 */
export function AssetUsage(props: AssetUsageProps) {
  const { assetName, usage, state, reason, evidence, onRetry } = props;
  const [requestAction, setRequestAction] = useState<'notify-consumers' | 'request-deprecation' | null>(null);
  return (
    <section className="asset-usage" aria-label={`${assetName} 使用与共享`}>
      <header className="asset-usage-head">
        <div>
          <span>USAGE &amp; SHARING</span>
          <h2>使用与共享</h2>
          <p>查询热度、消费者、共享订阅与弃用流程：每一项都区分已采集、未采集与仅建议，不把意图当作执行结果。</p>
        </div>
        <div className="asset-usage-actions">
          {usage && <EvidenceBadge evidence={usage.evidence} />}
          {usage && <EvidenceDetail evidence={usage.evidence} summary="使用与共享证据" />}
          <button type="button" className="secondary-action" onClick={onRetry}>
            <RefreshCw size={14} aria-hidden="true" />刷新使用与共享
          </button>
        </div>
      </header>

      {usage ? (
        <AssetUsageContent {...props} usage={usage} onRequest={setRequestAction} />
      ) : (
        <>
          {evidence && (
            <div className="asset-usage-fallback-evidence">
              <EvidenceBadge evidence={evidence} />
              <EvidenceDetail evidence={evidence} summary="使用与共享证据" />
            </div>
          )}
          <DataStatePanel state={state} reason={reason} title="使用与共享" />
        </>
      )}

      {usage && requestAction && (
        <DeprecationRequestDialog
          assetId={props.assetId}
          assetName={assetName}
          usage={usage}
          sharing={props.sharing}
          defaultAction={requestAction}
          onClose={() => setRequestAction(null)}
        />
      )}
    </section>
  );
}

type RequestAction = 'notify-consumers' | 'request-deprecation';

function AssetUsageContent(props: AssetUsageProps & { usage: AssetUsageModel; onRequest: (action: RequestAction) => void }) {
  const { usage, sharing, sharingState, sharingReason, sharingEvidence, onRequest } = props;
  const summary = describeUsageSummary(usage.summary);
  const trend = describeUsageTrend(usage.summary.trend);
  const peak = describeUsagePeak(usage.summary.peak);
  const downstream = describeDownstreamConsumers(usage.downstream);
  const deprecation = summarizeDeprecation(usage.deprecation);
  const trendPoints = Array.isArray(usage.summary.trend.points) ? usage.summary.trend.points : [];
  const trendValues = trendPoints.map((point) => point.queryCount);
  const trendLabels = trendPoints.map((point) => point.label);
  const peakHours = Array.isArray(usage.summary.peak.hours) ? usage.summary.peak.hours : [];
  const maxPeak = useMemo(() => Math.max(1, ...peakHours.map((hour) => hour.queryCount)), [peakHours]);
  const consumerEvidence = usage.topConsumers[0]?.evidence ?? usage.evidence;
  const sharingObjects = Array.isArray(sharing) ? sharing : [];
  const sharingCollected = sharingState === 'collected';

  return (
    <>
      <section className="asset-usage-block" aria-label="使用热度摘要">
        <header className="asset-usage-block-head">
          <div>
            <span>USAGE HEAT</span>
            <h3>使用热度摘要</h3>
            <p>{summary.text}</p>
          </div>
          <div className="asset-usage-block-evidence">
            <EvidenceBadge evidence={usage.summary.evidence} />
            <EvidenceDetail evidence={usage.summary.evidence} summary="热度摘要证据" />
          </div>
        </header>
        <dl className="asset-usage-facts">
          <div>
            <dt><Activity size={14} aria-hidden="true" />查询次数</dt>
            <dd>{summary.queriesText}</dd>
            <small>统计窗口内全部消费者的查询次数</small>
          </div>
          <div>
            <dt><Users size={14} aria-hidden="true" />独立用户</dt>
            <dd>{summary.usersText}</dd>
            <small>按访问者去重；不代表有权限查看全部列</small>
          </div>
          <div>
            <dt><Clock3 size={14} aria-hidden="true" />最近访问</dt>
            <dd>{summary.lastAccessText}</dd>
            <small>{usage.summary.lastAccessedAt ? '来自使用热度演示数据' : '未采集：不能判定长期无读取'}</small>
          </div>
          <div>
            <dt><ArrowRightLeft size={14} aria-hidden="true" />读取量</dt>
            <dd>{summary.readText}</dd>
            <small>{summary.rowsText}</small>
          </div>
          <div>
            <dt><Database size={14} aria-hidden="true" />写入量</dt>
            <dd>{summary.writeText}</dd>
            <small>写入量来自写入方任务，不代表查询读取</small>
          </div>
        </dl>
        <p className="asset-usage-note">{usage.summary.note}</p>
      </section>

      <section className="asset-usage-block" aria-label="查询趋势">
        <header className="asset-usage-block-head">
          <div>
            <span>QUERY TREND</span>
            <h3>查询趋势</h3>
            <p>{trend.text}</p>
          </div>
          <div className="asset-usage-block-evidence">
            <EvidenceBadge evidence={usage.summary.trend.evidence} />
            <EvidenceDetail evidence={usage.summary.trend.evidence} summary="趋势证据" />
          </div>
        </header>
        <div className="asset-usage-inline-meta">
          <span>采样间隔：{trend.intervalText}</span>
          <span>覆盖范围：{trend.coverageText}</span>
          <span>窗口：{trend.windowText}</span>
          <span>{trend.totalText}</span>
        </div>
        {trend.pointCount > 0 ? (
          <>
            <AreaChart values={trendValues} labels={trendLabels} unit="次查询" />
            <details className="asset-usage-table-details">
              <summary>趋势等价数据表</summary>
              <div className="asset-usage-table-scroll">
                <table className="asset-usage-table">
                  <caption>查询趋势：窗口、查询次数、独立用户与读取字节（与图表同源）</caption>
                  <thead>
                    <tr>
                      <th scope="col">窗口</th>
                      <th scope="col">查询次数</th>
                      <th scope="col">独立用户</th>
                      <th scope="col">读取字节</th>
                    </tr>
                  </thead>
                  <tbody>
                    {trendPoints.map((point) => (
                      <tr key={`${point.label}-${point.startAt}`}>
                        <th scope="row">{point.label || formatUsageTimestamp(point.startAt)}</th>
                        <td>{formatUsageCount(point.queryCount)}</td>
                        <td>{point.uniqueUsers}</td>
                        <td>{new Intl.NumberFormat('zh-CN').format(point.readBytes)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </details>
          </>
        ) : (
          <DataStatePanel state="empty" reason="已采集使用热度，但没有可用趋势窗口；不能把空趋势当作 0 次查询。" title="查询趋势" />
        )}
      </section>

      <section className="asset-usage-block" aria-label="高峰时段">
        <header className="asset-usage-block-head">
          <div>
            <span>PEAK HOURS</span>
            <h3>高峰时段</h3>
            <p>{peak.text}</p>
          </div>
          <div className="asset-usage-block-evidence">
            <EvidenceBadge evidence={usage.summary.peak.evidence} />
            <EvidenceDetail evidence={usage.summary.peak.evidence} summary="高峰时段证据" />
          </div>
        </header>
        {peak.hasData ? (
          <ol className="asset-usage-peak-bars" aria-hidden="true">
            {peakHours.map((hour) => (
              <li key={hour.hour} className={cx(usage.summary.peak.peakHour === hour.hour && 'is-peak')}>
                <i style={{ height: `${Math.max(2, (hour.queryCount / maxPeak) * 100)}%` }} />
                <span>{String(hour.hour).padStart(2, '0')}</span>
              </li>
            ))}
          </ol>
        ) : (
          <p className="asset-usage-note" role="note">没有可用访问高峰：peakHour 为空，不能显示为 0 点。</p>
        )}
        <details className="asset-usage-table-details">
          <summary>高峰时段等价数据表</summary>
          <div className="asset-usage-table-scroll">
            <table className="asset-usage-table">
              <caption>高峰时段：24 个小时桶的查询次数与独立用户（与柱状图同源）</caption>
              <thead>
                <tr>
                  <th scope="col">小时</th>
                  <th scope="col">查询次数</th>
                  <th scope="col">独立用户</th>
                </tr>
              </thead>
              <tbody>
                {peakHours.map((hour) => (
                  <tr key={hour.hour} className={cx(usage.summary.peak.peakHour === hour.hour && 'is-peak')}>
                    <th scope="row">{hour.label || `${String(hour.hour).padStart(2, '0')}:00`}</th>
                    <td>{formatUsageCount(hour.queryCount)}</td>
                    <td>{hour.uniqueUsers}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
        <p className="asset-usage-note">{usage.summary.peak.note}</p>
      </section>

      <section className="asset-usage-block" aria-label="高频消费者">
        <header className="asset-usage-block-head">
          <div>
            <span>TOP CONSUMERS</span>
            <h3>高频消费者</h3>
            <p>用户、角色、查询、仪表盘与应用五类消费者；结果规模未采集时显示未采集，不能当作 0 行。</p>
          </div>
          <div className="asset-usage-block-evidence">
            <EvidenceBadge evidence={consumerEvidence} />
            <EvidenceDetail evidence={consumerEvidence} summary="消费者证据" />
          </div>
        </header>
        {usage.topConsumers.length > 0 ? (
          <div className="asset-usage-table-scroll">
            <table className="asset-usage-table asset-usage-consumers">
              <caption>高频消费者：类型、名称、次数、最近访问、结果规模与说明</caption>
              <thead>
                <tr>
                  <th scope="col">类型</th>
                  <th scope="col">名称</th>
                  <th scope="col">次数</th>
                  <th scope="col">最近访问</th>
                  <th scope="col">结果规模</th>
                  <th scope="col">说明</th>
                </tr>
              </thead>
              <tbody>
                {usage.topConsumers.map((consumer) => <TopConsumerRow key={`${consumer.kind}-${consumer.name}`} consumer={consumer} />)}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="empty" reason="已采集：当前没有可展示的高频消费者" title="高频消费者" />
        )}
        <p className="asset-usage-note">{usage.note}</p>
      </section>

      <section className="asset-usage-block" aria-label="上下游依赖">
        <header className="asset-usage-block-head">
          <div>
            <span>DEPENDENCIES</span>
            <h3>上下游依赖</h3>
            <p>{downstream.text}</p>
          </div>
          <div className="asset-usage-block-evidence">
            <EvidenceBadge evidence={usage.downstream.evidence} />
            <EvidenceDetail evidence={usage.downstream.evidence} summary="下游证据" />
          </div>
        </header>
        <div className="asset-usage-dependency-grid">
          <section className="asset-usage-subblock" aria-label="上游写入方">
            <h4>上游写入方</h4>
            {usage.upstream.state === 'collected' && usage.upstream.items.length > 0 ? (
              <div className="asset-usage-table-scroll">
                <table className="asset-usage-table">
                  <caption>上游依赖：角色、执行者、类型、上游对象与最近写入时间</caption>
                  <thead>
                    <tr>
                      <th scope="col">角色</th>
                      <th scope="col">执行者</th>
                      <th scope="col">类型</th>
                      <th scope="col">上游对象</th>
                      <th scope="col">最近写入</th>
                    </tr>
                  </thead>
                  <tbody>
                    {usage.upstream.items.map((item) => {
                      const described = describeUpstreamDependency(item);
                      return (
                        <tr key={`${item.role}-${item.kind}-${item.id}`}>
                          <th scope="row">{described.roleText}</th>
                          <td><strong>{item.name || item.id || '未采集'}</strong><small>{item.id || 'ID 未采集'}</small></td>
                          <td>{described.kindText}</td>
                          <td><code>{item.nodeName || '未采集'}</code></td>
                          <td>{described.lastSeenText}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            ) : (
              <DataStatePanel
                state={usage.upstream.state === 'collected' ? 'empty' : usage.upstream.state}
                reason={usage.upstream.reason || '没有可展示的写入方'}
                title="上游写入方"
              />
            )}
            <div className="asset-usage-subblock-evidence">
              <EvidenceBadge evidence={usage.upstream.evidence} />
              <EvidenceDetail evidence={usage.upstream.evidence} summary="上游证据" />
            </div>
            <p className="asset-usage-note">{usage.upstream.note}</p>
          </section>

          <section className="asset-usage-subblock" aria-label="下游消费团队">
            <h4>下游消费团队</h4>
            {usage.downstream.state === 'collected' && usage.downstream.teams.length > 0 ? (
              <div className="asset-usage-table-scroll">
                <table className="asset-usage-table">
                  <caption>下游消费团队：团队、资产数与消费者清单（仅 1 跳直接下游）</caption>
                  <thead>
                    <tr>
                      <th scope="col">团队</th>
                      <th scope="col">资产数</th>
                      <th scope="col">消费者</th>
                    </tr>
                  </thead>
                  <tbody>
                    {usage.downstream.teams.map((team) => (
                      <tr key={team.team}>
                        <th scope="row">{team.team || 'Owner 未登记'}</th>
                        <td>{team.assetCount}</td>
                        <td>{team.consumers.length > 0 ? team.consumers.join('、') : '消费者清单未采集'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <DataStatePanel
                state={usage.downstream.state === 'collected' ? 'empty' : usage.downstream.state}
                reason={usage.downstream.reason || '没有可展示的直接下游'}
                title="下游消费团队"
              />
            )}
            <p className="asset-usage-note">
              {usage.downstream.note}
              {usage.downstream.maskedCount > 0 ? ` 另有 ${usage.downstream.maskedCount} 个权限受限下游，名称与 Owner 不可见。` : ''}
            </p>
          </section>
        </div>
      </section>

      <section className="asset-usage-block" aria-label="共享清单">
        <header className="asset-usage-block-head">
          <div>
            <span>SHARING OBJECTS</span>
            <h3>共享清单</h3>
            <p>内部数据产品清单、Marketplace Listing 与外部订阅：共享范围、订阅者、权限意图与刷新状态互不代表。</p>
          </div>
          <div className="asset-usage-block-evidence">
            <EvidenceBadge evidence={sharingEvidence ?? usage.evidence} />
            <EvidenceDetail evidence={sharingEvidence ?? usage.evidence} summary="共享证据" />
          </div>
        </header>
        {sharingCollected && sharingObjects.length > 0 ? (
          <div className="asset-usage-table-scroll">
            <table className="asset-usage-table asset-usage-sharing">
              <caption>共享对象：名称、类型、范围、权限意图、订阅者、刷新状态、最近同步与失败原因</caption>
              <thead>
                <tr>
                  <th scope="col">共享对象</th>
                  <th scope="col">类型 / 范围</th>
                  <th scope="col">权限意图</th>
                  <th scope="col">订阅者</th>
                  <th scope="col">刷新状态</th>
                  <th scope="col">最近同步</th>
                  <th scope="col">说明与失败原因</th>
                </tr>
              </thead>
              <tbody>
                {sharingObjects.map((object) => <SharingRow key={object.id} object={object} />)}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel
            state={sharingState === 'collected' ? 'empty' : sharingState}
            reason={sharingState === 'collected' ? '已采集：该资产没有登记共享对象' : sharingReason}
            title="共享清单"
          />
        )}
      </section>

      <section className="asset-usage-block asset-usage-deprecation" aria-label="弃用流程">
        <header className="asset-usage-block-head">
          <div>
            <span>DEPRECATION</span>
            <h3>弃用流程</h3>
            <p>{deprecation.text}</p>
          </div>
          <div className="asset-usage-block-evidence">
            <span className={cx('asset-usage-pill', deprecation.statusTone)}>{deprecation.statusLabel}</span>
            <EvidenceBadge evidence={usage.deprecation.evidence} />
            <EvidenceDetail evidence={usage.deprecation.evidence} summary="弃用证据" />
          </div>
        </header>
        <dl className="asset-usage-facts asset-usage-deprecation-facts">
          <div><dt>流程状态</dt><dd><span className={cx('asset-usage-pill', deprecation.statusTone)}>{deprecation.statusLabel}</span></dd><small>{deprecation.catalogText}</small></div>
          <div><dt>消费者通知</dt><dd>{deprecation.noticeText}</dd><small>通知登记不等于通知送达</small></div>
          <div><dt>确认情况</dt><dd>{deprecation.confirmedText}</dd><small>{deprecation.unconfirmedText}</small></div>
          <div><dt>替代资产</dt><dd>{deprecation.replacementText}</dd><small>{usage.deprecation.deprecatedAt ? `弃用日期：${formatUsageTimestamp(usage.deprecation.deprecatedAt)}` : '弃用日期未登记'}</small></div>
          <div><dt>下一步建议</dt><dd>{deprecation.nextActionText}</dd><small>{usage.deprecation.nextActionExecuted ? '异常：本步骤不应执行任何动作' : '仅建议，未执行任何通知或状态变更'}</small></div>
        </dl>
        {usage.deprecation.consumers.length > 0 ? (
          <div className="asset-usage-table-scroll">
            <table className="asset-usage-table">
              <caption>弃用消费者：名称、类型、通知时间、确认状态与说明</caption>
              <thead>
                <tr>
                  <th scope="col">消费者</th>
                  <th scope="col">类型</th>
                  <th scope="col">通知时间</th>
                  <th scope="col">确认状态</th>
                  <th scope="col">说明</th>
                </tr>
              </thead>
              <tbody>
                {usage.deprecation.consumers.map((consumer) => (
                  <tr key={consumer.name} className={cx(!consumer.confirmed && 'is-unconfirmed')}>
                    <th scope="row">{consumer.name}</th>
                    <td>{describeUsageConsumerKind(consumer.kind).label}</td>
                    <td>{formatUsageTimestamp(consumer.notifiedAt)}</td>
                    <td>
                      <span className={cx('asset-usage-pill', consumer.confirmed ? 'positive' : 'warning')}>
                        {consumer.confirmed ? '已确认' : '未确认'}
                      </span>
                      <small>{consumer.confirmedAt ? formatUsageTimestamp(consumer.confirmedAt) : '未登记确认时间'}</small>
                    </td>
                    <td>{consumer.note?.trim() || '未提供说明'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="empty" reason="已采集：该资产没有登记弃用消费者" title="弃用消费者" />
        )}
        <p className="asset-usage-note">{usage.deprecation.note}</p>
        <div className="asset-usage-request-actions">
          <p className="asset-usage-warning" role="note">
            <AlertTriangle size={15} aria-hidden="true" />
            <span>通知与弃用只登记申请：<strong>不会发送任何真实通知、不会改变共享或弃用状态</strong>；申请 fixed 为 pending，executed 恒为 false。</span>
          </p>
          <div className="asset-usage-buttons">
            <button type="button" className="secondary-action" onClick={() => onRequest('notify-consumers')}>
              <Share2 size={14} aria-hidden="true" />通知消费者
            </button>
            <button type="button" className="secondary-action asset-usage-danger-action" onClick={() => onRequest('request-deprecation')}>
              <ShieldAlert size={14} aria-hidden="true" />申请弃用
            </button>
          </div>
        </div>
      </section>
    </>
  );
}

function TopConsumerRow({ consumer }: { consumer: TopConsumer }) {
  const described = describeTopConsumer(consumer);
  return (
    <tr>
      <th scope="row"><span className={cx('asset-usage-pill', described.kindTone)}>{described.kindLabel}</span></th>
      <td>{consumer.name?.trim() || '名称未采集'}</td>
      <td>{described.countText}</td>
      <td>{described.lastAccessText}</td>
      <td>{described.resultRowsText}</td>
      <td>{consumer.note?.trim() || '—'}</td>
    </tr>
  );
}

function SharingRow({ object }: { object: SharingObject }) {
  const described = describeSharingObject(object);
  return (
    <tr>
      <th scope="row">
        <strong>{object.name?.trim() || '共享对象未命名'}</strong>
        <small>{object.id}</small>
      </th>
      <td>
        <span className={cx('asset-usage-pill', described.kindTone)}>{described.kindLabel}</span>
        <small>{described.scopeText}</small>
      </td>
      <td>
        <span className={cx('asset-usage-pill', object.intent === 'read-only' ? 'info' : 'warning')}>{described.intentText}</span>
        <small>{described.intentHint}</small>
      </td>
      <td>
        <span>{described.subscriberText}</span>
        {object.subscribers.length > 0 && (
          <ul className="asset-usage-subscribers" aria-label="订阅者清单">
            {object.subscribers.map((subscriber) => (
              <li key={subscriber.id}>
                <code>{subscriber.accountId || '账户未采集'}</code>
                <span>{subscriber.displayName || '名称未采集'}</span>
                <b className={cx('asset-usage-subscriber-status', subscriber.status)}>{describeSharingSubscriberStatus(subscriber.status)}</b>
              </li>
            ))}
          </ul>
        )}
      </td>
      <td>
        <span className={cx('asset-usage-pill', described.refreshTone)}>{described.refreshLabel}</span>
        <small>{described.refreshHint}</small>
      </td>
      <td>{described.lastSyncedText}</td>
      <td>
        <span>{object.note?.trim() || '未提供说明'}</span>
        {described.reasonText && <small className="asset-usage-failure-reason">{described.reasonText}</small>}
      </td>
    </tr>
  );
}

export default AssetUsage;
