import { AlertTriangle, Gauge, ShieldCheck } from 'lucide-react';
import type { DataState, EvidenceMeta, SLI } from '../../types';
import { cx } from '../../utils';
import {
  describeErrorBudget,
  describeSLICompleteness,
  describeSLIStatus,
  describeSLIValue,
} from '../../incidentCenter';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

export interface SloPanelProps {
  items: SLI[];
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
}

/**
 * 服务等级指标与错误预算（路线图 5.3.5）。
 *
 * 每张卡片都必须给出公式、数据来源、统计窗口与排除条件；四项缺一即按未采集展示，
 * 不显示当前值。burn rate 与预计耗尽时间必须带口径，样本不足、零消耗与已耗尽
 * 都不外推（文案由 incidentCenter.describeErrorBudget 统一给出）。
 */
export function SloPanel({ items, state, reason, evidence }: SloPanelProps) {
  if (state !== 'collected' || items.length === 0) {
    return (
      <section className="panel incidents-block" aria-label="服务等级指标（SLI）">
        <header className="incidents-block-head">
          <h2>服务等级指标（SLI）与错误预算</h2>
          {evidence ? <EvidenceBadge evidence={evidence} /> : null}
        </header>
        <DataStatePanel state={state} title="SLI" reason={reason || '没有采集到任何 SLI 定义'} />
      </section>
    );
  }
  return (
    <section className="panel incidents-block" aria-label="服务等级指标（SLI）与错误预算">
      <header className="incidents-block-head">
        <div>
          <h2>服务等级指标（SLI）与错误预算</h2>
          <p>公式、数据来源、统计窗口与排除条件缺一不可；错误预算的空值必须由说明解释，不能当作 0 或充足。</p>
        </div>
        {evidence ? (
          <div className="incidents-block-evidence">
            <EvidenceBadge evidence={evidence} compact={false} />
            <EvidenceDetail evidence={evidence} summary="SLI 证据口径" />
          </div>
        ) : null}
      </header>
      <div className="incidents-slo-grid">
        {items.map((sli) => <SloCard key={sli.id} sli={sli} />)}
      </div>
    </section>
  );
}

/** 单条 SLI 卡片：四要素、当前值 / 目标、错误预算与证据。 */
export function SloCard({ sli }: { sli: SLI }) {
  const completeness = describeSLICompleteness(sli);
  const status = completeness.complete ? describeSLIStatus(sli.status) : describeSLIStatus('not-collected');
  const budget = describeErrorBudget(sli.errorBudget);
  return (
    <article className="incidents-slo-card" aria-label={`${sli.name}：${status.label}`}>
      <header className="incidents-slo-head">
        <div>
          <span className="incidents-slo-direction">{sli.directionLabel || '方向未登记'}</span>
          <h3>{sli.name || '未命名 SLI'}</h3>
        </div>
        <span className={cx('incidents-chip', status.tone)}>{status.label}</span>
      </header>
      <dl className="incidents-slo-facts">
        <div>
          <dt>公式</dt>
          <dd>{sli.formula ? <code>{sli.formula}</code> : <span className="incidents-missing">未登记</span>}</dd>
        </div>
        <div>
          <dt>数据来源</dt>
          <dd>{sli.source || <span className="incidents-missing">未登记</span>}</dd>
        </div>
        <div>
          <dt>统计窗口</dt>
          <dd>{sli.window || <span className="incidents-missing">未登记</span>}</dd>
        </div>
        <div>
          <dt>排除条件</dt>
          <dd>{sli.exclusions || <span className="incidents-missing">未登记</span>}</dd>
        </div>
        <div>
          <dt>当前 / 目标</dt>
          <dd className="incidents-slo-value">{describeSLIValue(sli)}</dd>
        </div>
      </dl>

      {completeness.complete ? (
        <div className="incidents-budget" aria-label={`${sli.name} 错误预算`}>
          <div className="incidents-budget-head">
            <Gauge size={14} aria-hidden="true" />
            <span>错误预算 · {budget.stateLabel}</span>
            <span className={cx('incidents-chip', budget.tone)}>{budget.tone === 'critical' ? '需要处理' : budget.tone === 'warning' ? '需要关注' : budget.tone === 'pending' ? '证据不足' : '可控'}</span>
          </div>
          <ul>
            <li>{budget.remainingText}</li>
            <li>burn rate：{budget.burnRateText}</li>
            <li>{budget.exhaustionText}</li>
          </ul>
          <p className="incidents-budget-note">{budget.note}</p>
          {sli.errorBudget ? (
            <p className="incidents-basis">
              口径：{sli.errorBudget.burnRateFormula}；窗口 {sli.errorBudget.burnRateWindow || '未声明'}；采样 {sli.errorBudget.availableSamples} / 最低 {sli.errorBudget.minSamples}
            </p>
          ) : null}
        </div>
      ) : (
        <DataStatePanel
          state="not-collected"
          title={`${sli.name} 定义`}
          reason={`${completeness.text}。${sli.note ? `${sli.note} ` : ''}补齐四要素前不展示当前值，也不计算错误预算。`}
        />
      )}

      <footer className="incidents-card-foot">
        <EvidenceBadge evidence={sli.evidence} />
        <EvidenceDetail evidence={sli.evidence} summary="SLI 证据" />
      </footer>
    </article>
  );
}

/** SLI 说明条：固定声明四要素要求与演示边界。 */
export function SloBoundaryNote() {
  return (
    <p className="incidents-inline-note" role="note">
      <ShieldCheck size={14} aria-hidden="true" />
      SLI 必须同时具备公式、数据来源、统计窗口与排除条件；缺失时状态强制为未采集。错误预算的 burn rate 与预计耗尽时间只在样本充足且 burn rate &gt; 1 时给出。
    </p>
  );
}

/** 未配置 / 失败 / 待发送的通告条，供告警区复用。 */
export function IncidentWarningNote({ children }: { children: React.ReactNode }) {
  return (
    <p className="incidents-inline-note warning" role="note">
      <AlertTriangle size={14} aria-hidden="true" />
      {children}
    </p>
  );
}

export default SloPanel;
