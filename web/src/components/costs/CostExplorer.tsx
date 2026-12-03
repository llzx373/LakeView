import { useCallback, useMemo, useState } from 'react';
import { RefreshCw } from 'lucide-react';
import type { Budget, CostAnomaly, CostBasisFilter, CostGroupBy, CostSummary, UnitEconomics } from '../../types';
import { useResource } from '../../useResource';
import { costBasisFilterLabel, describeBasisFilter } from '../../costLedger';
import { DataStatePanel } from '../Evidence';
import {
  BudgetPanel,
  CostAnomalyPanel,
  CostBasisTotals,
  CostBreakdownPanel,
  CostDimensionPanel,
  CostDisclosure,
  UnitEconomicsPanel,
} from './CostPanels';

const DAY_MS = 24 * 60 * 60 * 1000;
const BASIS_OPTIONS: readonly CostBasisFilter[] = ['all', 'actual-billing', 'estimate', 'forecast'];

function costUrl(path: string, params: Record<string, string>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value.trim()) search.set(key, value);
  }
  return `${path}?${search.toString()}`;
}

/**
 * 成本与预算页签（步骤 14 / 路线图 5.2.3）。
 *
 * 数据来源全部是按需 GET（/api/v1/costs、/costs/budgets、/costs/units、/costs/anomalies），
 * 不读取 SSE 快照。口径切换只改变查询参数，不在前端把不同口径相加：
 *  - 成本汇总与维度归集随口径切换重新请求；
 *  - 预算始终同时展示实际账单与估算（同一周期的两种视图）；
 *  - 单位经济性与异常固定使用估算口径，并在卡片上写明。
 */
export function CostExplorer() {
  const [basis, setBasis] = useState<CostBasisFilter>('all');
  const [groupBy, setGroupBy] = useState<CostGroupBy>('project');
  const [sortDirection, setSortDirection] = useState<'asc' | 'desc'>('desc');
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
  const [unitWindow, setUnitWindow] = useState('7d');
  const [anomalyWindow, setAnomalyWindow] = useState('7d');
  // 锚点时间固定在挂载时，避免每次渲染都生成新的查询窗口。
  const [anchor] = useState(() => Date.now());

  const range = useMemo(() => {
    if (basis === 'forecast') {
      return { from: new Date(anchor).toISOString(), to: new Date(anchor + 30 * DAY_MS).toISOString() };
    }
    if (basis === 'all') {
      return { from: new Date(anchor - 30 * DAY_MS).toISOString(), to: new Date(anchor + 30 * DAY_MS).toISOString() };
    }
    return { from: new Date(anchor - 30 * DAY_MS).toISOString(), to: new Date(anchor).toISOString() };
  }, [anchor, basis]);

  const categoryUrl = useMemo(() => costUrl('/api/v1/costs', { groupBy: 'category', basis, ...range }), [basis, range]);
  const dimensionUrl = useMemo(() => (groupBy === 'category' ? null : costUrl('/api/v1/costs', { groupBy, basis, ...range })), [basis, groupBy, range]);
  const unitsUrl = useMemo(() => costUrl('/api/v1/costs/units', { window: unitWindow }), [unitWindow]);
  const anomaliesUrl = useMemo(() => costUrl('/api/v1/costs/anomalies', { window: anomalyWindow }), [anomalyWindow]);

  const category = useResource<CostSummary>(categoryUrl, { shape: 'record' });
  const dimension = useResource<CostSummary>(dimensionUrl, { shape: 'record' });
  const budgets = useResource<Budget>('/api/v1/costs/budgets');
  const units = useResource<UnitEconomics>(unitsUrl, { shape: 'record' });
  const anomalies = useResource<CostAnomaly>(anomaliesUrl);

  const refresh = useCallback(() => {
    void category.reload();
    void dimension.reload();
    void budgets.reload();
    void units.reload();
    void anomalies.reload();
  }, [category.reload, dimension.reload, budgets.reload, units.reload, anomalies.reload]);

  const dimensionSummary = groupBy === 'category' ? category.record : dimension.record;
  const dimensionState = groupBy === 'category' ? category.state : dimension.state;
  const dimensionReason = groupBy === 'category' ? category.reason : dimension.reason;
  const dimensionEvidence = groupBy === 'category' ? category.evidence : dimension.evidence;
  const categorySummary = category.record;

  const changeGroupBy = useCallback((next: CostGroupBy) => {
    setGroupBy(next);
    setExpandedKey(null);
  }, []);
  const toggleGroup = useCallback((key: string) => {
    setExpandedKey((current) => (current === key ? null : key));
  }, []);

  return (
    <div className="cost-explorer" aria-label="成本与预算">
      <section className="panel cost-basis-panel" aria-label="成本口径切换">
        <div className="cost-basis-head">
          <div>
            <span>COST BASIS CONTROL</span>
            <h2>成本口径</h2>
            <p>三种口径严格分离：切换只改变查询口径，不会把估算与账单相加。</p>
          </div>
          <div className="cost-basis-actions">
            <span className="cost-live-warning"><i aria-hidden="true" />非实时 · 成本数据</span>
            <button type="button" className="secondary-action" onClick={refresh}><RefreshCw size={14} aria-hidden="true" />刷新成本数据</button>
          </div>
        </div>
        <div className="cost-basis-switch" role="group" aria-label="成本口径切换">
          {BASIS_OPTIONS.map((option) => (
            <button
              key={option}
              type="button"
              className={basis === option ? 'active' : ''}
              aria-pressed={basis === option}
              onClick={() => { setBasis(option); setExpandedKey(null); }}
            >
              <strong>{costBasisFilterLabel(option)}</strong>
              <small>{option === 'all' ? '分别列示 · 禁止相加' : option === 'actual-billing' ? '最长 72h 延迟' : option === 'estimate' ? '非账单估算' : '线性外推'}</small>
            </button>
          ))}
        </div>
        <p className="cost-basis-note">{describeBasisFilter(basis)}</p>
        <p className="cost-basis-note">口径切换影响成本汇总与维度归集；预算始终同时展示实际账单与估算，单位经济性与异常固定使用估算口径。所有区块都披露数据延迟与来源。</p>
      </section>

      {categorySummary ? (
        <CostBasisTotals summary={categorySummary} filter={basis} />
      ) : (
        <section className="panel cost-block"><h2>口径总览</h2><DataStatePanel state={category.state} reason={category.reason} title="成本口径总览" /></section>
      )}

      <CostBreakdownPanel summary={categorySummary} filter={basis} state={category.state} reason={category.reason} evidence={category.evidence} />

      <CostDimensionPanel
        summary={dimensionSummary}
        filter={basis}
        state={dimensionState}
        reason={dimensionReason}
        evidence={dimensionEvidence}
        groupBy={groupBy}
        onGroupByChange={changeGroupBy}
        sortDirection={sortDirection}
        onToggleSort={() => setSortDirection((current) => (current === 'desc' ? 'asc' : 'desc'))}
        expandedKey={expandedKey}
        onToggleGroup={toggleGroup}
      />

      <BudgetPanel items={budgets.data} state={budgets.state} reason={budgets.reason} evidence={budgets.evidence} filter={basis} />

      <UnitEconomicsPanel
        economics={units.record}
        state={units.state}
        reason={units.reason}
        evidence={units.evidence}
        window={unitWindow}
        onWindowChange={setUnitWindow}
        filter={basis}
      />

      <CostAnomalyPanel
        items={anomalies.data}
        state={anomalies.state}
        reason={anomalies.reason}
        evidence={anomalies.evidence}
        window={anomalyWindow}
        onWindowChange={setAnomalyWindow}
        filter={basis}
      />

      <CostDisclosure summary={categorySummary} />
    </div>
  );
}

export default CostExplorer;
