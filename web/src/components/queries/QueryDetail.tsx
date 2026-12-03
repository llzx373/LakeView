import { useId } from 'react';
import { AlertTriangle, Database, GitBranch, Gauge, Receipt, Share2, Timer } from 'lucide-react';
import type { DataState, EvidenceMeta, QueryFingerprintStats, QueryRunDetail } from '../../types';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { QueryProfileTree } from './QueryProfileTree';
import { formatRunBytes, formatRunDuration, formatRunRows, formatRunTimestamp } from '../../pipelineRuns';
import {
  describeDurationBreakdown,
  describeFingerprintChange,
  describeOperatorTree,
  describeQueryCost,
  describeQueryErrorCategory,
  describeQueryIO,
  describeQueryRetries,
  describeQueryRow,
  describeQueryStatus,
  summarizeQueryStages,
} from '../../queryWorkload';

export interface QueryDetailProps {
  detail: QueryRunDetail | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
}

/**
 * 查询详情（路线图 5.2.2）。
 * 覆盖耗时分解、IO 与资源、阶段、算子级 Query Profile、同指纹性能变化、
 * 成本估算、错误与重试，以及资产 / 血缘的跨页证据链。
 * 成本一律标注“估算 · 非账单 · 可能有延迟”；未采集/空集合/失败用 DataStatePanel 区分。
 */
export function QueryDetail({ detail, state, reason, evidence }: QueryDetailProps) {
  if (!detail) {
    return (
      <section className="panel query-detail" aria-label="查询详情">
        <header className="query-block-head">
          <div>
            <span>QUERY DETAIL</span>
            <h3>查询详情</h3>
            <p>选择一条查询查看耗时分解、IO、阶段、Query Profile、同指纹历史与成本估算</p>
          </div>
        </header>
        {evidence && <div className="query-fallback-evidence"><EvidenceBadge evidence={evidence} /><EvidenceDetail evidence={evidence} summary="查询详情证据" /></div>}
        <DataStatePanel state={state} reason={reason} title="查询详情" />
      </section>
    );
  }

  const { query } = detail;
  const status = describeQueryStatus(query.status);
  const row = describeQueryRow(query);
  const breakdown = describeDurationBreakdown(query);
  const io = describeQueryIO(detail.io);
  const stages = summarizeQueryStages(detail.stages);
  const operatorTree = describeOperatorTree(detail.operatorTree);
  const fingerprint = describeFingerprintChange(detail.fingerprint);
  const cost = describeQueryCost(detail.cost);
  const retries = describeQueryRetries(detail);
  const errors = Array.isArray(detail.errors) ? detail.errors : [];
  const attempts = Array.isArray(detail.retries) ? detail.retries : [];
  const relatedAssets = Array.isArray(detail.relatedAssets) ? detail.relatedAssets : [];
  const lineageLinks = Array.isArray(detail.lineageLinks) ? detail.lineageLinks : [];

  return (
    <section className="panel query-detail" aria-label="查询详情">
      <header className="query-block-head">
        <div>
          <span>QUERY DETAIL</span>
          <h3>
            {query.queryId}
            <span className={cx('query-pill', status.tone)}>{status.label}</span>
          </h3>
          <p>{query.sourceAppName || '来源应用未记录'} · {query.database}.{query.schema} · {query.warehouse}</p>
        </div>
        <div className="query-block-actions">
          <EvidenceBadge evidence={detail.evidence} />
          <EvidenceDetail evidence={detail.evidence} summary="查询详情证据" />
        </div>
      </header>

      <dl className="query-detail-facts">
        <div><dt>提交人 / 角色</dt><dd>{query.submittedBy} / {query.role}</dd></div>
        <div><dt>来源应用</dt><dd>{row.sourceApp.label}<small>{query.sourceAppName || '未记录'}</small></dd></div>
        <div><dt>数据库 / Schema</dt><dd><code>{query.database}.{query.schema}</code></dd></div>
        <div><dt>Warehouse / 计算资源</dt><dd><code>{query.computeUnit || query.warehouse}</code></dd></div>
        <div><dt>开始 / 结束</dt><dd>{row.startedAt}<small>{query.finishedAt ? formatRunTimestamp(query.finishedAt) : '尚未结束'}</small></dd></div>
        <div><dt>总耗时</dt><dd className={cx('query-value', status.tone)}>{row.duration}</dd></div>
        <div><dt>扫描 / 返回</dt><dd>{row.scannedBytes} · {row.rows}</dd></div>
        <div><dt>重试</dt><dd>{retries.retryText}</dd></div>
        <div><dt>指纹</dt><dd><code>{query.fingerprint || '未生成'}</code></dd></div>
      </dl>

      {(query.errorCode || query.errorMessage || query.cancelReason || query.timeoutReason) && (
        <p className="query-detail-error" role="note">
          <AlertTriangle size={15} aria-hidden="true" />
          <span>
            <strong>{query.errorCode || '状态说明'}：</strong>
            {query.errorMessage || query.timeoutReason || query.cancelReason}
          </span>
        </p>
      )}

      <div className="query-sql-block">
        <span>SQL（只读展示，不会在这里重新执行）</span>
        <pre className="query-sql" tabIndex={0}><code>{query.sqlText}</code></pre>
      </div>
      <p className="query-block-note">{detail.note}</p>

      <section className="query-section" aria-label="耗时分解">
        <header className="query-block-head">
          <div>
            <span><Timer size={14} aria-hidden="true" /> DURATION BREAKDOWN</span>
            <h4>耗时分解</h4>
            <p>排队 + 编译 + 执行；总耗时 {formatRunDuration(breakdown.totalMs)}</p>
          </div>
          <div className="query-block-actions">
            <EvidenceBadge evidence={detail.evidence} />
            <EvidenceDetail evidence={detail.evidence} summary="耗时分解证据" />
          </div>
        </header>
        {breakdown.chartable ? (
          <>
            <div
              className="query-duration-bar"
              role="img"
              aria-label={`耗时分解：排队 ${breakdown.segments[0].text}，编译 ${breakdown.segments[1].text}，执行 ${breakdown.segments[2].text}，合计 ${formatRunDuration(breakdown.totalMs)}`}
            >
              {breakdown.segments.map((segment) => (
                <span
                  key={segment.key}
                  className={cx('query-duration-segment', segment.key)}
                  style={{ width: `${Math.max(segment.share * 100, segment.ms > 0 ? 1 : 0)}%` }}
                  title={`${segment.label} ${segment.text}（${(segment.share * 100).toFixed(1)}%）`}
                />
              ))}
            </div>
            <div className="query-table-scroll">
              <table className="query-table query-duration-table">
                <caption>耗时分解数据表：阶段、耗时与占比</caption>
                <thead><tr><th scope="col">阶段</th><th scope="col">耗时</th><th scope="col">占比</th></tr></thead>
                <tbody>
                  {breakdown.segments.map((segment) => (
                    <tr key={segment.key}><th scope="row">{segment.label}</th><td>{segment.text}</td><td>{(segment.share * 100).toFixed(1)}%</td></tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        ) : (
          <DataStatePanel state="not-collected" title="耗时分解" reason={breakdown.note} />
        )}
        <p className="query-block-note">{breakdown.note}</p>
      </section>

      <div className="query-detail-grid">
        <section className="query-section query-io" aria-label="扫描与命中">
          <header className="query-block-head">
            <div>
              <span><Database size={14} aria-hidden="true" /> SCAN &amp; CACHE</span>
              <h4>IO 与命中口径</h4>
              <p>{io.scannedText}</p>
            </div>
            <div className="query-block-actions">
              <EvidenceBadge evidence={detail.io.evidence} />
              <EvidenceDetail evidence={detail.io.evidence} summary="IO 证据" />
            </div>
          </header>
          <dl className="query-detail-facts compact">
            <div><dt>扫描 / 返回字节</dt><dd>{formatRunBytes(detail.io.scannedBytes)} / {formatRunBytes(detail.io.returnedBytes)}</dd></div>
            <div><dt>分区</dt><dd>{detail.io.scannedPartitions.toLocaleString('zh-CN')} / {detail.io.totalPartitions.toLocaleString('zh-CN')}</dd></div>
            <div><dt>文件</dt><dd>{detail.io.scannedFiles.toLocaleString('zh-CN')} / {detail.io.totalFiles.toLocaleString('zh-CN')}</dd></div>
            <div><dt>裁剪率</dt><dd>{io.rateText}</dd></div>
            <div><dt>缓存 / 物化视图</dt><dd>{io.cacheText}</dd></div>
            <div><dt>命中物化视图</dt><dd>{detail.io.materializedViews?.length ? detail.io.materializedViews.join('、') : '未命中'}</dd></div>
          </dl>
          {io.tables.length > 0 ? (
            <div className="query-table-scroll">
              <table className="query-table query-io-table">
                <caption>扫描表清单：表名、分区、文件、扫描字节与目录资产 ID</caption>
                <thead><tr><th scope="col">表</th><th scope="col">分区</th><th scope="col">文件</th><th scope="col">扫描字节</th><th scope="col">目录资产</th></tr></thead>
                <tbody>
                  {io.tables.map((table) => (
                    <tr key={table.tableName}>
                      <th scope="row"><code>{table.tableName}</code></th>
                      <td>{table.partitionText}</td>
                      <td>{table.fileText}</td>
                      <td>{table.bytesText}</td>
                      <td>{table.assetId ? <code>{table.assetId}</code> : <span className="query-muted">不在演示目录内</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : <DataStatePanel state="not-collected" title="扫描表清单" reason="该查询没有扫描表明细（例如排队中或权限失败）" />}
          <p className="query-block-note">{io.note}</p>
        </section>

        <section className="query-section query-resources" aria-label="资源用量">
          <header className="query-block-head">
            <div>
              <span><Gauge size={14} aria-hidden="true" /> RESOURCES</span>
              <h4>资源用量</h4>
              <p>Shuffle、Spill、网络、内存峰值、CPU 时间与并发度</p>
            </div>
            <div className="query-block-actions">
              <EvidenceBadge evidence={detail.resources.evidence} />
              <EvidenceDetail evidence={detail.resources.evidence} summary="资源证据" />
            </div>
          </header>
          <dl className="query-detail-facts compact">
            <div><dt>Shuffle</dt><dd>{formatRunBytes(detail.resources.shuffleBytes)}</dd></div>
            <div><dt>Spill</dt><dd>{formatRunBytes(detail.resources.spillBytes)}</dd></div>
            <div><dt>网络传输</dt><dd>{formatRunBytes(detail.resources.networkBytes)}</dd></div>
            <div><dt>内存峰值</dt><dd>{detail.resources.peakMemoryMiB ? `${detail.resources.peakMemoryMiB.toLocaleString('zh-CN')} MiB` : '未采集'}</dd></div>
            <div><dt>CPU 时间</dt><dd>{formatRunDuration(detail.resources.cpuTimeMs)}</dd></div>
            <div><dt>并发度</dt><dd>{detail.resources.concurrency || '未采集'}</dd></div>
          </dl>
          <p className="query-block-note">{detail.resources.note}</p>
        </section>
      </div>

      <section className="query-section" aria-label="查询阶段">
        <header className="query-block-head">
          <div>
            <span>STAGES</span>
            <h4>查询阶段</h4>
            <p>阶段耗时按墙钟记录，可并行；最耗时阶段会单独标记</p>
          </div>
          <div className="query-block-actions">
            <EvidenceBadge evidence={detail.evidence} />
            <EvidenceDetail evidence={detail.evidence} summary="查询阶段证据" />
          </div>
        </header>
        {detail.stages.length > 0 ? (
          <div className="query-table-scroll">
            <table className="query-table query-stage-table">
              <caption>查询阶段表：阶段 ID、名称、类型、耗时、行数、字节与最耗时阶段标记</caption>
              <thead><tr><th scope="col">阶段</th><th scope="col">名称</th><th scope="col">类型</th><th scope="col">耗时</th><th scope="col">行数</th><th scope="col">字节</th><th scope="col">最耗时</th></tr></thead>
              <tbody>
                {detail.stages.map((stage) => (
                  <tr key={stage.stageId} className={cx('query-stage-row', stage.slowest && 'is-slowest')}>
                    <th scope="row"><code>{stage.stageId}</code></th>
                    <td>{stage.name}{stage.note ? <small>{stage.note}</small> : null}</td>
                    <td>{stage.type}</td>
                    <td>{formatRunDuration(stage.durationMs)}</td>
                    <td>{formatRunRows(stage.rows)}</td>
                    <td>{formatRunBytes(stage.bytes)}</td>
                    <td>{stage.slowest ? `是${stages.slowestStageId === stage.stageId ? '' : '（待复核）'}` : '否'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <DataStatePanel state="not-collected" title="查询阶段" reason="该查询尚未进入执行阶段或未采集阶段明细" />}
        <p className="query-block-note">{stages.note}</p>
      </section>

      <section className="query-section" aria-label="算子级 Query Profile">
        <header className="query-block-head">
          <div>
            <span>QUERY PROFILE</span>
            <h4>算子级 Query Profile</h4>
            <p>{operatorTree.note}</p>
          </div>
        </header>
        {operatorTree.available ? (
          <QueryProfileTree tree={detail.operatorTree} />
        ) : (
          <DataStatePanel state="not-collected" title="算子级 Query Profile" reason={detail.operatorTree.note || '没有算子级 Profile'} />
        )}
      </section>

      <section className="query-section query-fingerprint" aria-label="同指纹历史性能变化">
        <header className="query-block-head">
          <div>
            <span>FINGERPRINT HISTORY</span>
            <h4>同指纹历史性能变化</h4>
            <p>
              {detail.fingerprint.executionCount} 次执行 · {detail.fingerprint.completedCount} 次已完成 · {detail.fingerprint.trendWindow}
              {detail.fingerprint.sampleIntervalSeconds > 0 ? ` · 采样间隔约 ${formatRunDuration(detail.fingerprint.sampleIntervalSeconds * 1000)}` : ''}
            </p>
          </div>
          <div className="query-block-actions">
            <EvidenceBadge evidence={detail.fingerprint.evidence} />
            <EvidenceDetail evidence={detail.fingerprint.evidence} summary="指纹历史证据" />
          </div>
        </header>
        <p className={cx('query-fingerprint-change', fingerprint.tone)} role="note">
          <strong>{fingerprint.text}</strong>
          <span>{fingerprint.detail}</span>
        </p>
        {detail.fingerprint.degraded && (
          <p className="query-fingerprint-degrade" role="note">
            <AlertTriangle size={14} aria-hidden="true" />
            <span>{detail.fingerprint.degradeNote}</span>
          </p>
        )}
        {detail.fingerprint.trend.length >= 2 && <FingerprintTrendChart stats={detail.fingerprint} />}
        <div className="query-table-scroll">
          <table className="query-table query-fingerprint-table">
            <caption>
              同指纹执行趋势数据表：执行序号、Query ID、状态、开始时间、耗时与扫描字节（窗口：{detail.fingerprint.trendWindow}
              {detail.fingerprint.sampleIntervalSeconds > 0 ? `；采样间隔约 ${formatRunDuration(detail.fingerprint.sampleIntervalSeconds * 1000)}` : '；采样间隔未形成'}）
            </caption>
            <thead><tr><th scope="col">执行</th><th scope="col">Query ID</th><th scope="col">状态</th><th scope="col">开始时间</th><th scope="col">耗时</th><th scope="col">扫描字节</th></tr></thead>
            <tbody>
              {detail.fingerprint.trend.map((point, index) => (
                <tr key={point.queryId} className={cx(point.queryId === query.queryId && 'selected')}>
                  <th scope="row">第 {index + 1} 次</th>
                  <td><code>{point.queryId}</code></td>
                  <td>{describeQueryStatus(point.status).label}</td>
                  <td>{point.startedAt ? formatRunTimestamp(point.startedAt) : '未记录'}</td>
                  <td>{point.status === 'queued' ? '排队中' : formatRunDuration(point.durationMs)}</td>
                  <td>{formatRunBytes(point.scannedBytes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="query-block-note">{detail.fingerprint.note}</p>
      </section>

      <section className="query-section query-cost" aria-label="查询成本估算">
        <header className="query-block-head">
          <div>
            <span><Receipt size={14} aria-hidden="true" /> COST ESTIMATE</span>
            <h4>成本估算</h4>
            <p>{cost.estimateText}</p>
          </div>
          <div className="query-block-actions">
            <span className="query-cost-badge">估算 · 非账单 · 可能有延迟</span>
            <EvidenceBadge evidence={detail.cost.evidence} />
            <EvidenceDetail evidence={detail.cost.evidence} summary="成本证据" />
          </div>
        </header>
        {cost.available ? (
          <>
            <p className="query-cost-amount">{cost.amountText}<small>{cost.detailText}</small></p>
            <dl className="query-detail-facts compact">
              <div><dt>估算方式</dt><dd>{detail.cost.basisLabel}</dd></div>
              <div><dt>单价</dt><dd>{detail.cost.unitPrice} {detail.cost.unit}</dd></div>
              <div><dt>用量</dt><dd>{detail.cost.quantity} {detail.cost.quantityUnit}</dd></div>
              <div><dt>数据延迟</dt><dd>最长 {detail.cost.dataDelayHours} 小时</dd></div>
            </dl>
          </>
        ) : (
          <DataStatePanel state="not-collected" title="成本估算" reason={detail.cost.billingNote || '查询尚未结束，未生成成本估算'} />
        )}
        <p className="query-cost-delay" role="note">{cost.delayText} {detail.cost.costDomainNote}</p>
        <p className="query-block-note">{detail.cost.note}</p>
      </section>

      <section className="query-section query-errors" aria-label="错误与重试">
        <header className="query-block-head">
          <div>
            <span>ERRORS &amp; RETRIES</span>
            <h4>错误与重试</h4>
            <p>{retries.retryText}{retries.reasonText ? ` · ${retries.reasonText}` : ''}</p>
          </div>
          <div className="query-block-actions">
            <EvidenceBadge evidence={detail.evidence} />
            <EvidenceDetail evidence={detail.evidence} summary="错误与重试证据" />
          </div>
        </header>
        {errors.length > 0 ? (
          <div className="query-table-scroll">
            <table className="query-table query-error-table">
              <caption>错误记录：错误码、分类、信息、是否可重试与发生时间</caption>
              <thead><tr><th scope="col">错误码</th><th scope="col">分类</th><th scope="col">信息</th><th scope="col">可重试</th><th scope="col">发生时间</th></tr></thead>
              <tbody>
                {errors.map((error) => (
                  <tr key={`${error.code}-${error.occurredAt ?? ''}`}>
                    <th scope="row"><code>{error.code || '未记录'}</code></th>
                    <td>{describeQueryErrorCategory(error.category)}</td>
                    <td>{error.message || '无错误信息'}</td>
                    <td>{error.retryable ? '是' : '否'}</td>
                    <td>{error.occurredAt ? formatRunTimestamp(error.occurredAt) : '未记录'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <p className="query-block-note">没有错误记录。</p>}
        {attempts.length > 0 ? (
          <div className="query-table-scroll">
            <table className="query-table query-retry-table">
              <caption>Attempt 记录：序号、状态、耗时、重试原因与错误码</caption>
              <thead><tr><th scope="col">Attempt</th><th scope="col">状态</th><th scope="col">耗时</th><th scope="col">重试原因</th><th scope="col">错误码</th></tr></thead>
              <tbody>
                {attempts.map((attempt) => (
                  <tr key={attempt.attempt}>
                    <th scope="row">第 {attempt.attempt} 次</th>
                    <td>{describeQueryStatus(attempt.status).label}</td>
                    <td>{formatRunDuration(attempt.durationMs)}</td>
                    <td>{attempt.reason?.trim() || '—'}</td>
                    <td>{attempt.errorCode ? <code>{attempt.errorCode}</code> : '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <DataStatePanel state="not-collected" title="Attempt 记录" reason="查询尚未进入执行阶段，没有 Attempt 记录" />}
      </section>

      <section className="query-section query-crossrefs" aria-label="跨页证据链">
        <header className="query-block-head">
          <div>
            <span><Share2 size={14} aria-hidden="true" /> CROSS REFERENCES</span>
            <h4>跨页证据链</h4>
            <p>查询扫描的目录资产与步骤 05 血缘 producerId 引用，用于从查询回到资产与血缘页面</p>
          </div>
          <div className="query-block-actions">
            <EvidenceBadge evidence={detail.evidence} />
            <EvidenceDetail evidence={detail.evidence} summary="跨页证据链证据" />
          </div>
        </header>
        <div className="query-crossrefs-grid">
          <div>
            <h5><Database size={13} aria-hidden="true" /> 扫描的目录资产</h5>
            {relatedAssets.length > 0 ? (
              <ul className="query-crossref-list">
                {relatedAssets.map((asset) => (
                  <li key={asset.assetId}>
                    <code>{asset.assetId}</code>
                    <span>{asset.name} · {asset.namespace}</span>
                    <small>扫描 {formatRunBytes(asset.scannedBytes)} · {asset.scannedPartitions.toLocaleString('zh-CN')} 个分区</small>
                  </li>
                ))}
              </ul>
            ) : <p className="query-block-note">该查询扫描的表不在当前演示目录内：无法回到资产页，0 不代表没有扫描。</p>}
          </div>
          <div>
            <h5><GitBranch size={13} aria-hidden="true" /> 血缘 producerId 引用</h5>
            {lineageLinks.length > 0 ? (
              <ul className="query-crossref-list">
                {lineageLinks.map((link) => (
                  <li key={`${link.fromNodeId}-${link.toNodeId}`}>
                    <code>{link.producerId}</code>
                    <span>{link.fromName} → {link.toName}</span>
                    <span className="query-crossref-evidence"><EvidenceBadge evidence={link.evidence} compact={false} /><EvidenceDetail evidence={link.evidence} summary="血缘边证据" /></span>
                  </li>
                ))}
              </ul>
            ) : <p className="query-block-note">该查询 ID 未出现在演示血缘图的 producerId 中：没有可复核的执行到资产的连线。</p>}
          </div>
        </div>
      </section>
    </section>
  );
}

/**
 * 同指纹扫描字节趋势图。图形只用于趋势理解，窗口、采样间隔与每个采样点都在
 * 等价数据表中列出（路线图 12.5）。
 */
function FingerprintTrendChart({ stats }: { stats: QueryFingerprintStats }) {
  const reactId = useId();
  const svgId = `query-fingerprint-${reactId.replace(/[^a-zA-Z0-9_-]/g, '')}`;
  const points = stats.trend.filter((point) => Number.isFinite(point.scannedBytes));
  if (points.length < 2) return null;
  const width = 560;
  const height = 150;
  const padding = 14;
  const maximum = Math.max(...points.map((point) => point.scannedBytes));
  const minimum = Math.min(...points.map((point) => point.scannedBytes));
  const span = maximum - minimum || 1;
  const coordinates = points.map((point, index) => {
    const x = padding + (index / (points.length - 1)) * (width - padding * 2);
    const y = height - padding - ((point.scannedBytes - minimum) / span) * (height - padding * 2);
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  });
  const description = `${points.length} 次执行（${stats.trendWindow}）。${stats.comparison?.available
    ? `${stats.comparison.currentWindowLabel}对比${stats.comparison.previousWindowLabel}的变化率 ${(stats.comparison.changeRate * 100).toFixed(1)}%。`
    : '前序等长窗口样本不足，不给变化率。'}扫描字节从 ${formatRunBytes(points[0].scannedBytes)} 到 ${formatRunBytes(points[points.length - 1].scannedBytes)}。`;
  return (
    <div className="query-fingerprint-chart">
      <svg role="img" aria-labelledby={`${svgId}-title ${svgId}-desc`} viewBox={`0 0 ${width} ${height}`} width={width} height={height}>
        <title id={`${svgId}-title`}>同指纹扫描字节趋势图</title>
        <desc id={`${svgId}-desc`}>{description}</desc>
        <line className="query-chart-axis" x1={padding} y1={height - padding} x2={width - padding} y2={height - padding} />
        <polyline className="query-chart-line" points={coordinates.join(' ')} fill="none" />
        {coordinates.map((point, index) => {
          const [x, y] = point.split(',');
          return <circle key={points[index].queryId} className="query-chart-dot" cx={x} cy={y} r="2.6" />;
        })}
      </svg>
    </div>
  );
}
