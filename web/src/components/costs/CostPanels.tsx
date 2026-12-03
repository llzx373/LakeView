import { AlertTriangle, Clock3, Database, Gauge, Receipt, ShieldCheck } from 'lucide-react';
import type { Budget, CostAnomaly, CostBasisFilter, CostBasisKind, CostGroup, CostGroupBy, CostSummary, DataState, EvidenceMeta, UnitEconomics } from '../../types';
import {
  COST_BASIS_ORDER,
  budgetStatusLabel,
  budgetStatusTone,
  computeCostShares,
  costBasisFilterLabel,
  costBasisLabel,
  costBasisNote,
  costCategoryLabel,
  costGroupByLabel,
  describeAnomalyChange,
  describeAnomalyContributor,
  describeAnomalyMethod,
  describeBasisFilter,
  describeBudgetForecast,
  describeBudgetOverage,
  describeBudgetProgress,
  describeBudgetScope,
  describeCostDelay,
  describeMixedBasis,
  describeUnitMetric,
  formatCostAmount,
  formatCostDelta,
  formatCostNumber,
  formatCostPercent,
  sharePercent,
  sortAnomalyContributors,
  sortCostGroups,
} from '../../costLedger';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

/** 每个成本区块共用的状态与证据入参。 */
export interface CostPanelState {
  state: DataState;
  reason?: string;
  evidence?: EvidenceMeta;
}

function hasCollected<T>(state: DataState, value: T | null | undefined): value is T {
  return state === 'collected' && value !== null && value !== undefined;
}

function CostBlockHeader({ title, description, evidence, delayHours, source }: {
  title: string;
  description: string;
  evidence?: EvidenceMeta;
  delayHours?: number | null;
  source?: string;
}) {
  return (
    <header className="cost-block-head">
      <div>
        <span>COST GOVERNANCE</span>
        <h2>{title}</h2>
        <p>{description}</p>
      </div>
      <div className="cost-block-meta">
        <span className="cost-delay-chip"><Clock3 size={13} aria-hidden="true" />{describeCostDelay(delayHours, source)}</span>
        <EvidenceBadge evidence={evidence} compact={false} />
        <EvidenceDetail evidence={evidence} summary="成本证据" />
      </div>
    </header>
  );
}

function CostEmpty({ state, reason, title }: { state: DataState; reason?: string; title: string }) {
  return <DataStatePanel state={state} reason={reason} title={title} className="cost-empty" />;
}

function basisColumns(filter: CostBasisFilter): CostBasisKind[] {
  return filter === 'all' ? [...COST_BASIS_ORDER] : [filter];
}

/** 顶部口径总览：按口径分别展示金额，混合时显示警示与组成说明。 */
export function CostBasisTotals({ summary, filter, className }: { summary: CostSummary; filter: CostBasisFilter; className?: string }) {
  const mixed = describeMixedBasis(summary);
  const columns = basisColumns(filter);
  return (
    <section className={cx('cost-total-panel panel', className)} aria-label="成本口径总览">
      <div className="cost-total-head">
        <div>
          <span>BASIS SEPARATION</span>
          <h2>口径总览 · {costBasisFilterLabel(filter)}</h2>
          <p>{describeBasisFilter(filter)}</p>
        </div>
        <div className="cost-block-meta">
          <span className="cost-delay-chip"><Clock3 size={13} aria-hidden="true" />{summary.delayNote}</span>
          <EvidenceBadge evidence={summary.evidence} compact={false} />
          <EvidenceDetail evidence={summary.evidence} summary="口径总览证据" />
        </div>
      </div>
      {mixed && (
        <div className="cost-mixed-warning" role="alert">
          <AlertTriangle size={16} aria-hidden="true" />
          <div>
            <strong>{mixed.warning}</strong>
            <p>{mixed.composition}</p>
          </div>
        </div>
      )}
      <div className="cost-total-grid">
        {columns.map((basis) => {
          const slice = summary.totals.find((item) => item.basis === basis);
          return (
            <div className={cx('cost-total-card', basis)} key={basis}>
              <span>{costBasisLabel(basis)}</span>
              <strong>{slice ? formatCostAmount(slice.amount, slice.currency) : '未采集'}</strong>
              <small>{slice ? `${formatCostNumber(slice.recordCount)} 条记录 · 延迟 ${slice.dataDelayHours}h` : costBasisNote(basis)}</small>
              <em>{slice ? `账单状态：${slice.billingStatus}` : '当前窗口没有该口径'}</em>
            </div>
          );
        })}
      </div>
      <p className="cost-total-foot">{summary.note}</p>
    </section>
  );
}

/** 成本类别分解：条形图 + 等价数据表；不在图表中合并口径。 */
export function CostBreakdownPanel({ summary, filter, state, reason, evidence }: {
  summary: CostSummary | null;
  filter: CostBasisFilter;
  state: DataState;
  reason?: string;
  evidence?: EvidenceMeta;
}) {
  if (!hasCollected(state, summary)) {
    return <section className="panel cost-block"><CostBlockHeader title="成本类别分解" description="按成本类别查看金额与占比" evidence={evidence} /><CostEmpty state={state} reason={reason} title="成本类别分解" /></section>;
  }
  const columns = basisColumns(filter);
  const rows = summary.groups.map((group) => ({ group, shares: columns.map((basis) => computeCostShares(summary.groups, basis).find((item) => item.key === group.key)?.share ?? null) }));
  const totals = columns.map((basis) => summary.totals.find((item) => item.basis === basis));
  const max = Math.max(1, ...summary.groups.flatMap((group) => columns.map((basis) => {
    const slice = group.amounts.find((item) => item.basis === basis);
    return slice ? slice.amount : 0;
  })));
  return (
    <section className="panel cost-block" aria-label="成本类别分解">
      <CostBlockHeader title="成本类别分解" description="全部成本类别分别按实际账单 / 估算 / 预测展示，不在图表中合并口径" evidence={summary.evidence} delayHours={summary.dataDelayHours} source={summary.source} />
      <div className="cost-bars" aria-hidden="true">
        {summary.groups.slice(0, 10).map((group) => (
          <div className="cost-bar-row" key={group.key}>
            <span className="cost-bar-label">{group.label}</span>
            <div className="cost-bar-series">
              {columns.map((basis) => {
                const slice = group.amounts.find((item) => item.basis === basis);
                const width = slice ? Math.max(1, Math.round(slice.amount / max * 100)) : 0;
                return <div className={cx('cost-bar-track', basis)} key={basis}><i style={{ width: `${width}%` }} /></div>;
              })}
            </div>
            <span className="cost-bar-values">{columns.map((basis) => {
              const slice = group.amounts.find((item) => item.basis === basis);
              return <b key={basis}>{slice ? formatCostAmount(slice.amount, slice.currency) : '—'}</b>;
            })}</span>
          </div>
        ))}
      </div>
      <div className="cost-bar-legend" aria-hidden="true">
        {columns.map((basis) => <span key={basis}><i className={cx('cost-legend-dot', basis)} />{costBasisLabel(basis)}</span>)}
      </div>
      <p className="cost-note">金额单位 {summary.currency} · 占比按同一口径计算；条形图只表达同一口径内的相对长度，数据表为等价明细。禁止把不同口径拼成一根条形或一个合计。</p>
      <div className="cost-table-scroll">
        <table className="cost-table" aria-label="成本类别分解数据表（图形等价数据表）">
          <thead>
            <tr>
              <th scope="col">成本类别</th>
              {columns.map((basis) => <th scope="col" key={basis}>{costBasisLabel(basis)}</th>)}
              <th scope="col">记录数</th>
              <th scope="col">数据延迟</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(({ group, shares }) => (
              <tr key={group.key}>
                <th scope="row">{group.label}</th>
                {columns.map((basis, index) => {
                  const slice = group.amounts.find((item) => item.basis === basis);
                  return (
                    <td key={basis} data-basis={basis}>
                      <strong>{slice ? formatCostAmount(slice.amount, slice.currency) : '—'}</strong>
                      <small>{slice ? `占比 ${formatCostPercent(shares[index])}` : '无该口径'}</small>
                    </td>
                  );
                })}
                <td>{formatCostNumber(group.recordCount)}</td>
                <td>{group.dataDelayHours}h</td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr>
              <th scope="row">合计（按口径分别列示）</th>
              {columns.map((basis, index) => <td key={basis}><strong>{totals[index] ? formatCostAmount(totals[index].amount, totals[index].currency) : '—'}</strong><small>禁止跨口径相加</small></td>)}
              <td>{formatCostNumber(summary.recordCount)}</td>
              <td>{summary.dataDelayHours}h</td>
            </tr>
          </tfoot>
        </table>
      </div>
      <p className="cost-note">{summary.mixedBasisNote || summary.note}</p>
    </section>
  );
}

/** 维度归集：维度切换、金额排序与下钻明细。 */
export function CostDimensionPanel({ summary, filter, state, reason, evidence, groupBy, onGroupByChange, sortDirection, onToggleSort, expandedKey, onToggleGroup }: {
  summary: CostSummary | null;
  filter: CostBasisFilter;
  state: DataState;
  reason?: string;
  evidence?: EvidenceMeta;
  groupBy: CostGroupBy;
  onGroupByChange: (groupBy: CostGroupBy) => void;
  sortDirection: 'asc' | 'desc';
  onToggleSort: () => void;
  expandedKey: string | null;
  onToggleGroup: (key: string) => void;
}) {
  const dimensions: CostGroupBy[] = ['category', 'project', 'environment', 'domain', 'owner', 'pipeline', 'asset'];
  const columns = basisColumns(filter);
  const groups = summary ? sortCostGroups(summary.groups, filter, sortDirection) : [];
  const shares = summary ? computeCostShares(groups, filter === 'all' ? 'estimate' : filter) : [];
  const shareOf = (key: string) => shares.find((item) => item.key === key)?.share ?? null;
  return (
    <section className="panel cost-block" aria-label="成本维度归集">
      <CostBlockHeader title="维度归集" description="按项目、环境、数据域、Owner、Pipeline 与表归集；可下钻到原始成本记录" evidence={summary?.evidence ?? evidence} delayHours={summary?.dataDelayHours} source={summary?.source} />
      <div className="cost-controls">
        <div className="filter-tabs" role="group" aria-label="成本归集维度">
          {dimensions.map((dimension) => (
            <button key={dimension} type="button" className={groupBy === dimension ? 'active' : ''} aria-pressed={groupBy === dimension} onClick={() => onGroupByChange(dimension)}>
              {costGroupByLabel(dimension)}
            </button>
          ))}
        </div>
        <button type="button" className="secondary-action cost-sort-button" onClick={onToggleSort} aria-label={`金额排序：当前${sortDirection === 'desc' ? '降序' : '升序'}，点击切换`}>
          <Database size={14} aria-hidden="true" />{sortDirection === 'desc' ? '金额降序' : '金额升序'}
        </button>
      </div>
      {!hasCollected(state, summary) ? <CostEmpty state={state} reason={reason} title="成本维度归集" /> : (
        <>
          <p className="cost-note">{summary.mixedBasis ? '维度表按口径分列，排序使用估算口径；禁止跨口径相加。' : `排序与占比均使用${costBasisLabel(filter)}口径。`} 当前 {summary?.groups.length ?? 0} 个分组；金额单位 {summary.currency}。</p>
          <div className="cost-table-scroll">
            <table className="cost-table cost-dimension-table" aria-label={`成本${costGroupByLabel(groupBy)}归集数据表`}>
              <thead>
                <tr>
                  <th scope="col">{costGroupByLabel(groupBy)}</th>
                  {columns.map((basis) => <th scope="col" key={basis}>{costBasisLabel(basis)}</th>)}
                  {filter !== 'all' && <th scope="col">占比</th>}
                  <th scope="col">记录数</th>
                  <th scope="col">明细</th>
                </tr>
              </thead>
              <tbody>
                {groups.map((group) => (
                  <tr key={group.key}>
                    <th scope="row"><span className="cost-group-name">{group.label}</span><small>{group.key}</small></th>
                    {columns.map((basis) => {
                      const slice = group.amounts.find((item) => item.basis === basis);
                      return <td key={basis}><strong>{slice ? formatCostAmount(slice.amount, slice.currency) : '—'}</strong></td>;
                    })}
                    {filter !== 'all' && <td>{formatCostPercent(shareOf(group.key))}</td>}
                    <td>{formatCostNumber(group.recordCount)}</td>
                    <td>
                      <button type="button" className="cost-drill-button" aria-expanded={expandedKey === group.key} onClick={() => onToggleGroup(group.key)}>
                        {expandedKey === group.key ? '收起明细' : '查看明细'}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {groups.filter((group) => group.key === expandedKey).map((group) => (
            <CostDetailTable group={group} key={group.key} />
          ))}
        </>
      )}
    </section>
  );
}

function CostDetailTable({ group }: { group: CostGroup }) {
  return (
    <div className="cost-detail" aria-label={`${group.label} 成本明细`}>
      <h3>{group.label} · 明细</h3>
      {group.detailTruncated && <p className="cost-note">{group.detailNote}</p>}
      <div className="cost-table-scroll">
        <table className="cost-table" aria-label={`${group.label} 原始成本记录表`}>
          <thead>
            <tr><th scope="col">时间窗口</th><th scope="col">类别</th><th scope="col">口径</th><th scope="col">金额</th><th scope="col">环境 / 项目</th><th scope="col">Owner</th><th scope="col">Pipeline / 资产</th><th scope="col">延迟</th></tr>
          </thead>
          <tbody>
            {group.detail.map((record) => (
              <tr key={record.id}>
                <td>{record.windowLabel}</td>
                <th scope="row">{record.categoryLabel}</th>
                <td>{record.basisLabel}</td>
                <td>{formatCostAmount(record.amount, record.currency)}</td>
                <td>{record.attribution.environment} / {record.attribution.project}</td>
                <td>{record.attribution.owner}</td>
                <td>{record.attribution.pipelineId || '—'} / {record.attribution.assetId || '—'}</td>
                <td>{record.dataDelayHours}h</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

/** 预算卡：实际与估算消耗分列、预测超支与配额 / 硬限制。 */
export function BudgetPanel({ items, state, reason, evidence, filter }: { items: Budget[] | null; state: DataState; reason?: string; evidence?: EvidenceMeta; filter: CostBasisFilter }) {
  return (
    <section className="panel cost-block" aria-label="成本预算">
      <CostBlockHeader title="预算与超支预测" description="已消耗按实际账单与估算分别展示；预测超支时间由线性外推规则给出，不是机器学习" evidence={evidence} delayHours={72} source="内置成本演示数据" />
      <p className="cost-note">当前查询口径：{costBasisFilterLabel(filter)}。预算始终分别列示实际账单与估算已消耗，二者不可相加；口径切换不会隐藏另一种视图。</p>
      {!hasCollected(state, items) ? <CostEmpty state={state} reason={reason} title="成本预算" /> : (
        <div className="cost-budget-grid">
          {items.map((budget) => <BudgetCard budget={budget} key={budget.id} />)}
        </div>
      )}
    </section>
  );
}

function ProgressBar({ value, label, tone }: { value: number; label: string; tone: string }) {
  const width = Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  return (
    <div className={cx('cost-progress', tone)} role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(width)}>
      <i style={{ width: `${width}%` }} />
      <span>{formatCostPercent(value)}</span>
    </div>
  );
}

function BudgetCard({ budget }: { budget: Budget }) {
  const progress = describeBudgetProgress(budget);
  const forecast = describeBudgetForecast(budget);
  const overage = describeBudgetOverage(budget);
  const tone = budgetStatusTone(budget.status);
  return (
    <article className={cx('cost-budget-card', tone)} aria-label={`预算 ${budget.name}`}>
      <header>
        <div>
          <span>{describeBudgetScope(budget)}</span>
          <h3>{budget.name}</h3>
        </div>
        <span className={cx('cost-status-pill', tone)}><ShieldCheck size={12} aria-hidden="true" />{budget.statusLabel || budgetStatusLabel(budget.status)}</span>
      </header>
      <dl className="cost-budget-facts">
        <div><dt>限额</dt><dd>{formatCostAmount(budget.limitAmount, budget.currency)}</dd></div>
        <div><dt>周期</dt><dd>{budget.periodLabel}</dd></div>
        <div><dt>硬限制</dt><dd>{budget.hardLimit ? '已开启' : '未开启'}</dd></div>
        <div><dt>配额强制</dt><dd>{budget.quotaEnforced ? '已强制' : '未强制'}</dd></div>
      </dl>
      <div className="cost-budget-progress">
        <div>
          <span>实际账单已消耗</span>
          <ProgressBar value={budget.progressActual} label={`${budget.name} 实际账单消耗进度`} tone={tone} />
          <small>{progress.actual}</small>
        </div>
        <div>
          <span>估算已消耗</span>
          <ProgressBar value={budget.progressEstimate} label={`${budget.name} 估算消耗进度`} tone={tone} />
          <small>{progress.estimate}</small>
        </div>
      </div>
      <p className="cost-budget-warning"><AlertTriangle size={13} aria-hidden="true" />{progress.note}</p>
      <div className="cost-budget-forecast">
        <div><span>预测周期末</span><strong>{forecast.text}</strong></div>
        <div><span>预测超支</span><strong className={forecast.overageAt ? 'danger' : 'healthy'}>{overage}</strong></div>
      </div>
      <p className="cost-note">{forecast.detail} {budget.forecastMethod}</p>
      <p className="cost-note">{budget.statusReason}</p>
      <footer>
        <span>{budget.delayNote}</span>
        <EvidenceBadge evidence={budget.evidence} />
        <EvidenceDetail evidence={budget.evidence} summary="预算证据" />
      </footer>
    </article>
  );
}

/** 单位经济性：四个指标 + 分子分母口径 + not-applicable。 */
export function UnitEconomicsPanel({ economics, state, reason, evidence, window, onWindowChange, filter }: {
  economics: UnitEconomics | null;
  state: DataState;
  reason?: string;
  evidence?: EvidenceMeta;
  window: string;
  onWindowChange: (window: string) => void;
  filter: CostBasisFilter;
}) {
  return (
    <section className="panel cost-block" aria-label="单位经济性">
      <CostBlockHeader title="单位经济性" description="每百万事件 / 每次成功运行 / 每张核心表 / 每个消费者的成本；分母为 0 时明确返回不适用" evidence={economics?.evidence ?? evidence} delayHours={economics?.dataDelayHours} source={economics?.source} />
      <p className="cost-note">当前查询口径：{costBasisFilterLabel(filter)}。单位经济性的分子固定使用估算口径，避免把实际账单与估算相加；切换口径只改变上方成本汇总。</p>
      <div className="filter-tabs cost-window-switch" role="group" aria-label="单位经济性时间窗口">
        {['24h', '7d', '30d'].map((item) => <button type="button" key={item} className={window === item ? 'active' : ''} aria-pressed={window === item} onClick={() => onWindowChange(item)}>{item === '24h' ? '最近 24 小时' : item === '7d' ? '最近 7 天' : '最近 30 天'}</button>)}
      </div>
      {!hasCollected(state, economics) ? <CostEmpty state={state} reason={reason} title="单位经济性" /> : (
        <>
          <p className="cost-note">{economics.note}</p>
          <div className="cost-unit-grid">
            {economics.metrics.map((metric) => {
              const description = describeUnitMetric(metric);
              return (
                <article className={cx('cost-unit-card', description.state)} key={metric.id} aria-label={`单位经济性 ${metric.label}`}>
                  <header><span>{metric.label}</span><Gauge size={16} aria-hidden="true" /></header>
                  <strong>{description.value}</strong>
                  <em>{description.state === 'not-applicable' ? 'NOT-APPLICABLE' : 'ESTIMATE BASIS'}</em>
                  <p>{description.detail}</p>
                  <dl>
                    <div><dt>分母</dt><dd>{formatCostNumber(metric.denominator)} {metric.denominatorUnit}</dd></div>
                    <div><dt>分母口径</dt><dd>{metric.denominatorLabel}</dd></div>
                    <div><dt>分子口径</dt><dd>{metric.numeratorBasisLabel} · {metric.numeratorCategoryLabels.join(' / ')}</dd></div>
                    <div><dt>窗口</dt><dd>{metric.window}</dd></div>
                  </dl>
                  <small>{metric.denominatorSource}</small>
                  <footer><EvidenceBadge evidence={metric.evidence} /><EvidenceDetail evidence={metric.evidence} summary="单位成本证据" /></footer>
                </article>
              );
            })}
          </div>
        </>
      )}
    </section>
  );
}

/** 成本异常：规则 / 阈值判定、贡献者与样本不足标记。 */
export function CostAnomalyPanel({ items, state, reason, evidence, window, onWindowChange, filter }: {
  items: CostAnomaly[] | null;
  state: DataState;
  reason?: string;
  evidence?: EvidenceMeta;
  window: string;
  onWindowChange: (window: string) => void;
  filter: CostBasisFilter;
}) {
  const maxDelay = items?.length ? Math.max(...items.map((item) => item.dataDelayHours)) : undefined;
  return (
    <section className="panel cost-block" aria-label="成本异常">
      <CostBlockHeader title="成本异常" description="按环比阈值与最小增额规则判定；样本不足时只给观察值，不生成确定结论" evidence={evidence} delayHours={maxDelay} source="内置成本演示数据" />
      <p className="cost-note">当前查询口径：{costBasisFilterLabel(filter)}。异常判定固定使用估算口径，并明确标注「规则判定 · 非机器学习」。</p>
      <div className="filter-tabs cost-window-switch" role="group" aria-label="成本异常时间窗口">
        {['24h', '7d', '30d'].map((item) => <button type="button" key={item} className={window === item ? 'active' : ''} aria-pressed={window === item} onClick={() => onWindowChange(item)}>{item === '24h' ? '最近 24 小时' : item === '7d' ? '最近 7 天' : '最近 30 天'}</button>)}
      </div>
      {!hasCollected(state, items) ? <CostEmpty state={state} reason={reason} title="成本异常" /> : (
        <div className="cost-anomaly-list">
          {items.map((anomaly) => <AnomalyCard anomaly={anomaly} key={anomaly.id} />)}
        </div>
      )}
    </section>
  );
}

function AnomalyCard({ anomaly }: { anomaly: CostAnomaly }) {
  const contributors = sortAnomalyContributors(anomaly.contributors);
  return (
    <article className={cx('cost-anomaly-card', anomaly.sampleSufficient ? 'confirmed' : 'insufficient')} aria-label={`成本异常 ${anomaly.categoryLabel}`}>
      <header>
        <div>
          <span>{anomaly.windowLabel} · {costCategoryLabel(anomaly.category)}</span>
          <h3>{describeAnomalyChange(anomaly)}</h3>
        </div>
        <div className="cost-anomaly-tags">
          <span className="cost-rule-pill"><Receipt size={12} aria-hidden="true" />规则判定 · 非机器学习</span>
          <span className={cx('cost-status-pill', anomaly.sampleSufficient ? 'warning' : 'neutral')}>{anomaly.sampleSufficient ? `样本 ${anomaly.sampleSize} 天` : '样本不足'}</span>
        </div>
      </header>
      {!anomaly.sampleSufficient && <p className="cost-anomaly-insufficient"><AlertTriangle size={14} aria-hidden="true" />{anomaly.conclusion}</p>}
      <p className="cost-note">{describeAnomalyMethod(anomaly)}</p>
      <p className="cost-note">{anomaly.rule}</p>
      <p className="cost-note">{anomaly.note}</p>
      <div className="cost-table-scroll">
        <table className="cost-table" aria-label={`${anomaly.categoryLabel} 成本异常贡献者`}>
          <thead><tr><th scope="col">贡献者</th><th scope="col">当前</th><th scope="col">基线</th><th scope="col">增额</th><th scope="col">占比</th></tr></thead>
          <tbody>
            {contributors.length ? contributors.map((contributor) => (
              <tr key={contributor.key}>
                <th scope="row">{describeAnomalyContributor(contributor)}</th>
                <td>{formatCostAmount(contributor.currentAmount, contributor.currency)}</td>
                <td>{formatCostAmount(contributor.baselineAmount, contributor.currency)}</td>
                <td>{formatCostDelta(contributor.delta, contributor.currency)}</td>
                <td>{sharePercent(contributor.share, 100) === null ? '不适用' : formatCostPercent(contributor.share)}</td>
              </tr>
            )) : <tr><td colSpan={5}>没有可列示的贡献者</td></tr>}
          </tbody>
        </table>
      </div>
      <footer>
        <span>{anomaly.delayNote}</span>
        <EvidenceBadge evidence={anomaly.evidence} />
        <EvidenceDetail evidence={anomaly.evidence} summary="异常证据" />
      </footer>
    </article>
  );
}

/** 延迟与非实时声明：页面级统一披露。 */
export function CostDisclosure({ summary }: { summary?: CostSummary | null }) {
  return (
    <section className="cost-disclosure" role="note" aria-label="成本数据延迟披露">
      <Clock3 size={15} aria-hidden="true" />
      <div>
        <strong>成本不是实时遥测</strong>
        <p>{summary?.telemetryNote || '实际账单口径最长延迟 72 小时；估算与预测也会滞后。所有金额都带来源、窗口与口径证据。'}</p>
        <small>{summary ? `当前视图：${summary.windowLabel} · 最大延迟 ${summary.dataDelayHours} 小时 · 来源 ${summary.source}` : '来源：内置成本演示数据'}</small>
      </div>
    </section>
  );
}
