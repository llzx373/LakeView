import { useMemo } from 'react';
import { RefreshCw } from 'lucide-react';
import type {
  AssetQuality as AssetQualityModel,
  DataState,
  EvidenceMeta,
  QualityCheckResult,
  QualityIncident,
  QualityRule,
} from '../../types';
import { formatProfileDate } from '../../assetProfile';
import { MISSING_ASSET_VALUE } from '../../assetViews';
import {
  buildQualityDimensionMatrix,
  describeAckStatus,
  describeIncidentSeverity,
  describeIncidentStage,
  describeIncidentStatus,
  describeQualityDrift,
  describeQualityFollowUp,
  describeQualityDimension,
  describeQualityComparison,
  describeQualityResultStatus,
  describeQualityRuleScope,
  describeQualityScore,
  describeQualityScoreState,
  describeQualityTrendAvailability,
  describeQualityTrendWindow,
  formatFailureRatio,
  formatQualityRate,
  formatQualityThreshold,
  formatQualityValue,
} from '../../qualityScore';
import { cx } from '../../utils';
import { Sparkline } from '../Charts';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

interface AssetQualityProps {
  assetId: string;
  assetName: string;
  quality: AssetQualityModel | null;
  state: DataState;
  reason: string;
  recordEvidence?: EvidenceMeta | null;
  onRetry?: () => void;
}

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

function StatusPill({ description }: { description: { label: string; tone: string } }) {
  return <span className={cx('asset-status-pill', description.tone)}>{description.label}</span>;
}

function Facts({ facts }: { facts: Array<[string, React.ReactNode]> }) {
  return (
    <dl className="asset-quality-facts">
      {facts.map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value || <span className="asset-missing">{MISSING_ASSET_VALUE}</span>}</dd>
        </div>
      ))}
    </dl>
  );
}

function LinkedIds({ label, ids }: { label: string; ids: string[] }) {
  return (
    <div className="asset-quality-links">
      <span>{label}</span>
      {ids.length
        ? <span className="asset-quality-link-list">{ids.map((id) => <code key={id}>{id}</code>)}</span>
        : <span className="asset-missing">未关联</span>}
    </div>
  );
}

function IncidentCard({ incident, idBase }: { incident: QualityIncident; idBase: string }) {
  const severity = describeIncidentSeverity(incident.severity);
  const status = describeIncidentStatus(incident.status);
  const ack = describeAckStatus(incident.ackStatus);
  return (
    <article className="asset-quality-incident" aria-labelledby={`${idBase}-incident-${incident.id}`}>
      <header className="asset-quality-incident-head">
        <div>
          <h3 id={`${idBase}-incident-${incident.id}`}>{incident.title || '未命名质量事故'}</h3>
          <small>{incident.id} · Owner {incident.owner?.trim() || MISSING_ASSET_VALUE}</small>
        </div>
        <div className="asset-quality-pill-row">
          <StatusPill description={severity} />
          <StatusPill description={status} />
          <StatusPill description={ack} />
        </div>
      </header>
      <Facts facts={[
        ['发现时间', formatProfileDate(incident.detectedAt)],
        ['Ack', incident.ackStatus === 'acknowledged'
          ? `${formatProfileDate(incident.acknowledgedAt)} · ${incident.acknowledgedBy?.trim() || '确认人未采集'}`
          : '未 Ack'],
        ['解决时间', incident.status === 'resolved' ? formatProfileDate(incident.resolvedAt) : '尚未解决'],
        ['受影响资产', incident.affectedAssetIds?.length
          ? <span className="asset-quality-link-list">{incident.affectedAssetIds.map((id) => <code key={id}>{id}</code>)}</span>
          : MISSING_ASSET_VALUE],
        ['受影响数据产品', incident.affectedDataProducts?.length
          ? <ul className="asset-quality-product-list">{incident.affectedDataProducts.map((product) => (
            <li key={product.id}>{product.businessName?.trim() || product.id}（<code>{product.id}</code>）· {product.owner?.trim() || 'Owner 未采集'}</li>
          ))}</ul>
          : MISSING_ASSET_VALUE],
        ['关联规则', incident.ruleIds?.length
          ? <span className="asset-quality-link-list">{incident.ruleIds.map((id) => <code key={id}>{id}</code>)}</span>
          : MISSING_ASSET_VALUE],
      ]} />
      <div className="asset-quality-related">
        <LinkedIds label="关联 Pipeline Run" ids={incident.pipelineRunIds ?? []} />
        <LinkedIds label="关联 Query" ids={incident.queryIds ?? []} />
        <LinkedIds label="关联 Schema 变更" ids={incident.schemaChangeIds ?? []} />
      </div>
      <section className="asset-quality-root-cause" aria-label="事故根因">
        <h4>根因</h4>
        <p>{incident.rootCause?.trim() || <span className="asset-missing">{MISSING_ASSET_VALUE}</span>}</p>
      </section>
      <section className="asset-quality-timeline-block" aria-label="事故时间线">
        <h4>时间线：发现 → Ack → 处理 → 恢复</h4>
        {incident.timeline?.length ? (
          <ol className="asset-quality-timeline">
            {incident.timeline.map((event, index) => (
              <li key={`${event.stage}-${index}`} className={cx(event.completed ? 'completed' : 'pending')}>
                <span className="asset-quality-timeline-marker" aria-hidden="true">{index + 1}</span>
                <div>
                  <strong>{describeIncidentStage(event.stage)}</strong>
                  <small>{event.at ? formatProfileDate(event.at) : '待发生'} · {event.actor?.trim() || '执行人未采集'}</small>
                  <p>{event.detail?.trim() || '未登记细节'}</p>
                </div>
              </li>
            ))}
          </ol>
        ) : <DataStatePanel state="not-collected" title="事故时间线" reason="接口没有返回时间线阶段" />}
      </section>
      <section className="asset-quality-followups" aria-label="事故后续行动">
        <h4>后续行动（仅建议，未执行）</h4>
        {incident.followUps?.length ? (
          <ul>
            {incident.followUps.map((followUp) => {
              const followUpStatus = describeQualityFollowUp(followUp.status);
              return (
                <li key={followUp.id}>
                  <div>
                    <strong>{followUp.action?.trim() || '未登记行动'}</strong>
                    <small>{followUp.owner?.trim() || 'Owner 未采集'}</small>
                  </div>
                  <div className="asset-quality-pill-row">
                    <StatusPill description={followUpStatus} />
                    <span className={cx('asset-quality-execution', followUp.executed ? 'executed' : 'not-executed')}>
                      {followUp.executed ? '已执行（演示记录）' : '未执行'}
                    </span>
                  </div>
                  {followUp.note?.trim() && <p>{followUp.note}</p>}
                </li>
              );
            })}
          </ul>
        ) : <DataStatePanel state="empty" title="后续行动" reason="事故没有登记后续行动" />}
      </section>
      <div className="asset-quality-incident-foot">
        <p className="asset-quality-demo-note">{incident.note?.trim() || '演示数据，未执行任何处理动作。'}</p>
        <BlockEvidence evidence={incident.evidence} summary="事故证据" />
      </div>
    </article>
  );
}

function FailureResultCard({ rule, result, idBase }: { rule: QualityRule; result: QualityCheckResult; idBase: string }) {
  const status = describeQualityResultStatus(result.status);
  const samples = result.samples;
  return (
    <article className="asset-quality-failure" aria-labelledby={`${idBase}-failure-${rule.id}`}>
      <header className="asset-quality-failure-head">
        <div>
          <h3 id={`${idBase}-failure-${rule.id}`}>{rule.name}</h3>
          <small>{rule.id} · {rule.scope?.description || describeQualityRuleScope(rule.scope)}</small>
        </div>
        <StatusPill description={status} />
      </header>
      <Facts facts={[
        ['失败行数 / 比例', formatFailureRatio(result.failedRows, result.failedRatio)],
        ['总行数', result.totalRows > 0 ? result.totalRows.toLocaleString('zh-CN') : MISSING_ASSET_VALUE],
        ['连续失败次数', `${result.consecutiveFailures} 次`],
        ['最近恢复时间', result.lastRecoveredAt ? formatProfileDate(result.lastRecoveredAt) : '尚未恢复'],
        ['执行时间', formatProfileDate(result.executedAt)],
        ['数据窗口', result.dataWindow?.trim() || MISSING_ASSET_VALUE],
        ['实际值 / 期望值', `${formatQualityValue(result.actualValue, rule.threshold.unit)} / ${formatQualityValue(result.expectedValue, rule.threshold.unit)}`],
        ['阈值', formatQualityThreshold(result.threshold)],
      ]} />
      {result.note?.trim() && <p className="asset-quality-result-note">{result.note}</p>}
      <section className="asset-quality-samples" aria-label={`失败样本：${rule.name}`}>
        <header>
          <h4>失败样本</h4>
          <div className="asset-quality-pill-row">
            <StatusPill description={{ label: samples.redacted ? '已脱敏' : '脱敏状态未声明', tone: samples.redacted ? 'positive' : 'warning' }} />
            <BlockEvidence evidence={samples.evidence} summary="失败样本证据" />
          </div>
        </header>
        {samples.collected && samples.redacted && samples.redaction?.trim() && samples.rows?.length ? (
          <>
            <p className="asset-quality-redaction"><strong>脱敏边界：</strong>{samples.redaction?.trim() || '未声明脱敏边界，不能展示样本。'}</p>
            <div className="asset-quality-table-scroll" role="region" aria-label="失败样本表容器" tabIndex={0}>
              <table className="asset-quality-table">
                <caption>失败样本：{rule.name} · 共 {samples.rows.length} 行，均为脱敏后的演示值</caption>
                <thead>
                  <tr>{samples.columns.map((column) => <th key={column} scope="col">{column}</th>)}</tr>
                </thead>
                <tbody>
                  {samples.rows.map((row, rowIndex) => (
                    <tr key={`${rule.id}-sample-${rowIndex}`}>
                      {samples.columns.map((column, columnIndex) => <td key={`${column}-${columnIndex}`}>{row[columnIndex] ?? MISSING_ASSET_VALUE}</td>)}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <p className="asset-quality-sample-note">{samples.note?.trim() || '仅展示脱敏演示样本。'}</p>
          </>
        ) : (
          <DataStatePanel
            state="empty"
            title="失败样本"
            reason={samples.collected ? '样本未标记脱敏或脱敏边界未声明，不能展示失败行。' : (samples.note?.trim() || '该结果没有失败样本')}
          />
        )}
      </section>
      <div className="asset-quality-failure-foot">
        <BlockEvidence evidence={result.evidence} summary="失败结果证据" />
      </div>
    </article>
  );
}

/**
 * 资产质量页签（路线图 5.1.3 / 7.1）：
 * 质量分解释、规则清单、失败样本、趋势与漂移、六维度覆盖、事故闭环。
 * 页面只做展示与证据，不提供任何修复、回填或 Ack 操作。
 */
export function AssetQuality({ assetId, assetName, quality, state, reason, recordEvidence, onRetry }: AssetQualityProps) {
  const idBase = `asset-quality-${assetId}`;
  const resultByRule = useMemo(() => {
    const map = new Map<string, QualityCheckResult>();
    for (const result of quality?.results ?? []) {
      if (result?.ruleId) map.set(result.ruleId, result);
    }
    return map;
  }, [quality]);
  const ruleByID = useMemo(() => {
    const map = new Map<string, QualityRule>();
    for (const rule of quality?.rules ?? []) {
      if (rule?.id) map.set(rule.id, rule);
    }
    return map;
  }, [quality]);
  const dimensionRows = useMemo(() => buildQualityDimensionMatrix(quality?.dimensions), [quality]);

  if (!quality) {
    return (
      <section className="asset-quality" aria-label={`${assetName} 质量页签`}>
        <DataStatePanel state={state} title="资产质量" reason={reason} />
        {recordEvidence && <EvidenceDetail evidence={recordEvidence} summary="质量接口证据" />}
        {onRetry && (
          <button type="button" className="secondary-action" onClick={onRetry}>
            <RefreshCw size={14} aria-hidden="true" />重新加载质量数据
          </button>
        )}
      </section>
    );
  }

  const scoreDisplay = describeQualityScore(quality.score);
  const scoreState = describeQualityScoreState(quality.score?.scoreState);
  const trendAvailability = describeQualityTrendAvailability(quality.trend);
  const drift = describeQualityDrift(quality.drift);
  const failureResults = quality.results.filter((result) => result.status === 'fail' || result.status === 'warn');
  const trendRates = (quality.trend?.points ?? [])
    .map((point) => point.passRate)
    .filter((value): value is number => typeof value === 'number' && Number.isFinite(value));
  const coverage = quality.coverage;

  return (
    <section className="asset-quality" aria-label={`${assetName} 质量页签`}>
      <section className="asset-quality-score-card" aria-labelledby={`${idBase}-score-heading`}>
        <header className="asset-quality-block-head">
          <div>
            <span className="asset-quality-eyebrow">QUALITY SCORE</span>
            <h2 id={`${idBase}-score-heading`}>质量分与推导证据</h2>
          </div>
          <BlockEvidence evidence={quality.score?.scoreEvidence} summary="质量分证据" />
        </header>
        <div className="asset-quality-score-body">
          <div className={cx('asset-quality-score-value', scoreDisplay.hasScore ? 'scored' : 'unscored')}>
            {scoreDisplay.hasScore
              ? <><strong>{scoreDisplay.label}</strong><small>/ 100</small></>
              : <strong>{scoreDisplay.label}</strong>}
            <StatusPill description={scoreState} />
            {scoreDisplay.hasScore && <span className="asset-quality-estimate">isEstimate · 估算值</span>}
          </div>
          <Facts facts={[
            ['公式', <code className="asset-quality-formula">{quality.score?.scoreFormula?.trim() || '公式未采集'}</code>],
            ['参与规则', `${quality.score?.evaluatedRuleCount ?? 0} 条已执行 / ${quality.score?.enabledRuleCount ?? 0} 条启用（规则总数 ${quality.rules.length}）`],
            ['状态权重', (quality.score?.weights ?? []).map((weight) => `${describeQualityResultStatus(weight.status).label} ${weight.weight}（${weight.ruleCount}）`).join(' · ') || MISSING_ASSET_VALUE],
            ['分数来源', quality.score?.source?.trim() || MISSING_ASSET_VALUE],
            ['是否估算', quality.score?.isEstimate ? '是 · 由规则结果加权推导' : '否'],
            ['未运行规则', `${quality.score?.notRunRuleCount ?? 0} 条${quality.score?.partial ? ' · 分数只覆盖已执行规则' : ''}`],
          ]} />
        </div>
        <p className={cx('asset-quality-score-hint', scoreDisplay.hasScore ? 'scored' : 'unscored')}>{scoreDisplay.detail}</p>
        <p className="asset-quality-demo-note">演示数据 · 未执行任何处理动作。</p>
      </section>

      <section className="asset-quality-block" aria-labelledby={`${idBase}-coverage-heading`}>
        <header className="asset-quality-block-head">
          <div>
            <h2 id={`${idBase}-coverage-heading`}>覆盖率与事故概况</h2>
            <p>规则覆盖率回答“有多少规则在运行”，不代表数据质量已经合格。</p>
          </div>
          <BlockEvidence evidence={quality.evidence} summary="资产质量证据" />
        </header>
        <Facts facts={[
          ['规则总数 / 启用', `${coverage.ruleCount} / ${coverage.enabledRuleCount}`],
          ['已执行 / 未运行', `${coverage.evaluatedRuleCount} / ${coverage.notRunRuleCount}`],
          ['通过 / 警告 / 失败', `${coverage.passingRuleCount} / ${coverage.warningRuleCount} / ${coverage.failedRuleCount}`],
          ['未处理事故 / 未 Ack', `${coverage.openIncidentCount} / ${coverage.unacknowledgedIncidentCount}`],
          ['连续失败次数', `${coverage.consecutiveFailures} 次`],
          ['最近恢复时间', coverage.lastRecoveredAt ? formatProfileDate(coverage.lastRecoveredAt) : '尚未恢复'],
          ['受影响数据产品', coverage.affectedProducts?.length
            ? <ul className="asset-quality-product-list">{coverage.affectedProducts.map((product) => (
              <li key={product.id}>{product.businessName?.trim() || product.id}（<code>{product.id}</code>）· {product.reason}</li>
            ))}</ul>
            : '无'],
        ]} />
      </section>

      <section className="asset-quality-block" aria-labelledby={`${idBase}-rules-heading`}>
        <header className="asset-quality-block-head">
          <div>
            <h2 id={`${idBase}-rules-heading`}>质量规则清单</h2>
            <p>每条规则带检查范围、调度、阈值比较方式与最近一次执行结果；未运行显示为“未运行”。</p>
          </div>
          <BlockEvidence evidence={quality.rules[0]?.evidence ?? quality.evidence} summary="规则清单证据" />
        </header>
        {quality.rules.length ? (
          <div className="asset-quality-table-scroll" role="region" aria-label="质量规则清单表容器" tabIndex={0}>
            <table className="asset-quality-table">
              <caption>{assetName} · 共 {quality.rules.length} 条质量规则；最近结果来自演示执行记录</caption>
              <thead>
                <tr>
                  <th scope="col">规则 / 维度</th>
                  <th scope="col">表达式</th>
                  <th scope="col">检查范围</th>
                  <th scope="col">Owner</th>
                  <th scope="col">启用状态</th>
                  <th scope="col">调度频率</th>
                  <th scope="col">最近执行</th>
                  <th scope="col">耗时</th>
                  <th scope="col">数据窗口</th>
                  <th scope="col">阈值 / 比较方式</th>
                  <th scope="col">实际值 / 期望值</th>
                  <th scope="col">结果状态</th>
                </tr>
              </thead>
              <tbody>
                {quality.rules.map((rule) => {
                  const result = resultByRule.get(rule.id);
                  const status = describeQualityResultStatus(result?.status ?? 'not-run');
                  return (
                    <tr key={rule.id} className={cx(result?.status === 'fail' && 'failing', result?.status === 'warn' && 'warning')}>
                      <th scope="row">
                        <strong>{rule.name}</strong>
                        <small>{describeQualityDimension(rule.dimension).label} · {rule.id}</small>
                      </th>
                      <td><code>{rule.expression?.trim() || MISSING_ASSET_VALUE}</code></td>
                      <td>{describeQualityRuleScope(rule.scope)}</td>
                      <td>{rule.owner?.trim() || MISSING_ASSET_VALUE}</td>
                      <td><span className={cx('asset-quality-enabled', rule.enabled ? 'enabled' : 'disabled')}>{rule.enabled ? '启用' : '停用'}</span></td>
                      <td>{rule.schedule?.trim() || MISSING_ASSET_VALUE}</td>
                      <td>{result?.status === 'not-run' ? '未运行' : (result ? formatProfileDate(result.executedAt) : MISSING_ASSET_VALUE)}</td>
                      <td>{result && result.durationMs > 0 ? `${result.durationMs} ms` : (result?.status === 'not-run' ? '未运行' : MISSING_ASSET_VALUE)}</td>
                      <td>{result?.dataWindow?.trim() || MISSING_ASSET_VALUE}</td>
                      <td>
                        <span className="asset-quality-threshold">
                          <strong>{describeQualityComparison(rule.threshold?.comparison).label}</strong>
                          <small>{formatQualityThreshold(rule.threshold)}</small>
                        </span>
                      </td>
                      <td>{formatQualityValue(result?.actualValue, rule.threshold?.unit)} / {formatQualityValue(result?.expectedValue, rule.threshold?.unit)}</td>
                      <td><StatusPill description={status} /></td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="not-collected" title="质量规则清单" reason="该资产没有任何质量规则；这是覆盖率缺口，不能据此判断数据质量。" />
        )}
      </section>

      <section className="asset-quality-block" aria-labelledby={`${idBase}-failures-heading`}>
        <header className="asset-quality-block-head">
          <div>
            <h2 id={`${idBase}-failures-heading`}>失败规则与脱敏样本</h2>
            <p>失败样本仅用于说明失败行结构；样本值已脱敏，不包含真实客户标识或支付凭据。</p>
          </div>
        </header>
        {failureResults.length ? failureResults.map((result) => {
          const rule = ruleByID.get(result.ruleId);
          return rule
            ? <FailureResultCard key={result.id} rule={rule} result={result} idBase={idBase} />
            : <DataStatePanel key={result.id} state="not-collected" title="失败规则" reason={`结果 ${result.ruleId} 找不到对应的规则定义`} />;
        }) : (
          <DataStatePanel state="empty" title="失败规则详情" reason="当前没有 fail 或 warn 结果，因此没有失败样本。" />
        )}
      </section>

      <section className="asset-quality-block" aria-labelledby={`${idBase}-trend-heading`}>
        <header className="asset-quality-block-head">
          <div>
            <h2 id={`${idBase}-trend-heading`}>规则结果趋势与漂移</h2>
            <p>{describeQualityTrendWindow(quality.trend)}</p>
          </div>
          <BlockEvidence evidence={quality.trend?.evidence} summary="趋势证据" />
        </header>
        <div className="asset-quality-trend">
          <div className="asset-quality-trend-visual">
            <div className="asset-quality-trend-state">
              <StatusPill description={{ label: trendAvailability.label, tone: trendAvailability.tone }} />
              <small>{quality.trend?.availableSamples ?? 0} / {quality.trend?.minSamples ?? 0} 个可用窗口</small>
            </div>
            {trendAvailability.canChart
              ? <Sparkline values={trendRates} color="#70f5d2" />
              : <div className="asset-quality-insufficient" role="note" aria-label={`趋势状态：${trendAvailability.label}`}>
                <strong>{trendAvailability.label}</strong>
                <p>{trendAvailability.note || '没有足够窗口，不能绘制确定趋势曲线。'}</p>
              </div>}
          </div>
          <div className="asset-quality-drift">
            <div className="asset-quality-drift-head">
              <h3>当前窗口 vs 历史基线</h3>
              <StatusPill description={drift} />
            </div>
            <Facts facts={[
              ['指标', quality.drift?.metric?.trim() || MISSING_ASSET_VALUE],
              ['当前窗口', formatQualityRate(quality.drift?.currentValue)],
              ['历史基线', formatQualityRate(quality.drift?.baselineValue)],
              ['偏差', typeof quality.drift?.deviationPoints === 'number' && Number.isFinite(quality.drift.deviationPoints)
                ? `${quality.drift.deviationPoints.toFixed(1)} 个百分点`
                : '不做结论'],
              ['样本要求', `${quality.drift?.availableSamples ?? 0} / ${quality.drift?.minSamples ?? 0} 个窗口 · 阈值 ${quality.drift?.thresholdPoints ?? 0} 个百分点`],
            ]} />
            <p className={cx('asset-quality-drift-note', quality.drift?.state === 'insufficient-samples' && 'insufficient')}>
              {drift.conclusion}{quality.drift?.note?.trim() ? ` · ${quality.drift.note}` : ''}
            </p>
            <BlockEvidence evidence={quality.drift?.evidence} summary="漂移证据" />
          </div>
        </div>
        {quality.trend?.points?.length ? (
          <div className="asset-quality-table-scroll" role="region" aria-label="趋势数据表容器" tabIndex={0}>
            <table className="asset-quality-table">
              <caption>趋势数据表：{describeQualityTrendWindow(quality.trend)}</caption>
              <thead>
                <tr>
                  <th scope="col">窗口</th>
                  <th scope="col">通过率</th>
                  <th scope="col">失败规则</th>
                  <th scope="col">警告规则</th>
                  <th scope="col">已执行规则</th>
                  <th scope="col">未运行规则</th>
                </tr>
              </thead>
              <tbody>
                {quality.trend.points.map((point, index) => (
                  <tr key={`${point.label}-${index}`}>
                    <th scope="row">{point.label || MISSING_ASSET_VALUE}<small>{formatProfileDate(point.windowStart)}</small></th>
                    <td>{formatQualityRate(point.passRate)}</td>
                    <td>{point.failedRules}</td>
                    <td>{point.warningRules}</td>
                    <td>{point.evaluatedRules}</td>
                    <td>{point.notRunRules}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <DataStatePanel state="not-collected" title="趋势数据" reason={quality.trend?.note?.trim() || '没有可用的规则结果窗口'} />
        )}
      </section>

      <section className="asset-quality-block" aria-labelledby={`${idBase}-matrix-heading`}>
        <header className="asset-quality-block-head">
          <div>
            <h2 id={`${idBase}-matrix-heading`}>六维度覆盖矩阵</h2>
            <p>完整性、唯一性、非空、有效性、一致性、及时性；缺失维度会明确标记，不会从矩阵中消失。</p>
          </div>
          <BlockEvidence evidence={quality.evidence} summary="维度矩阵证据" />
        </header>
        <div className="asset-quality-table-scroll" role="region" aria-label="六维度覆盖矩阵容器" tabIndex={0}>
          <table className="asset-quality-table asset-quality-matrix">
            <caption>{assetName} · 六维度规则覆盖</caption>
            <thead>
              <tr>
                <th scope="col">维度</th>
                <th scope="col">规则数</th>
                <th scope="col">启用规则</th>
                <th scope="col">覆盖状态</th>
                <th scope="col">说明</th>
              </tr>
            </thead>
            <tbody>
              {dimensionRows.map((row) => (
                <tr key={row.dimension} className={cx(row.missing && 'missing')}>
                  <th scope="row">{row.label}</th>
                  <td>{row.ruleCount}</td>
                  <td>{row.enabledRuleCount}</td>
                  <td><StatusPill description={{ label: row.covered ? '有规则' : '缺失', tone: row.covered ? 'positive' : 'neutral' }} /></td>
                  <td>{row.note}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {!quality.dimensions?.length && (
          <DataStatePanel state="not-collected" title="六维度覆盖矩阵" reason="接口没有返回维度覆盖矩阵，上表按全部缺失展示。" />
        )}
      </section>

      <section className="asset-quality-block" aria-labelledby={`${idBase}-incidents-heading`}>
        <header className="asset-quality-block-head">
          <div>
            <h2 id={`${idBase}-incidents-heading`}>质量事故与闭环</h2>
            <p>只展示事故证据、影响范围、时间线与建议动作；不提供 Ack、修复、回填或回滚操作。</p>
          </div>
          <div className="asset-quality-head-side">
            <BlockEvidence evidence={quality.evidence} summary="事故列表证据" />
            <p className="asset-quality-demo-note">演示数据，未执行任何处理动作。</p>
          </div>
        </header>
        {quality.incidents.length ? quality.incidents.map((incident) => (
          <IncidentCard key={incident.id} incident={incident} idBase={idBase} />
        )) : (
          <DataStatePanel state="empty" title="质量事故" reason="该资产当前没有质量事故记录。" />
        )}
      </section>
    </section>
  );
}
