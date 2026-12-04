import { ArrowUpRight, ShieldCheck } from 'lucide-react';
import type { GovernanceGroup, GovernanceSnapshot } from '../types';
import {
  buildGovernanceApiUrl,
  defaultGovernanceFilters,
  pickGovernanceHighlights,
  sortGovernanceGroups,
  type GovernanceHighlight,
} from '../governance';
import { useResource } from '../useResource';
import { cx } from '../utils';

/**
 * 首屏「治理与风险」摘要条。
 *
 * 默认主题（Helios）的总览首屏是太阳系视图，完整治理面板在首屏下方很远处，
 * 容易被误认为「没有治理入口」。这里在首屏提供六项关键指标，并链接到完整面板
 * （`#governance`）与对应明细页；数据仍来自同一个 `/api/v1/governance`，
 * 未采集只显示状态标签，不会显示 0。
 */
export function GovernanceHighlightsView({ groups, href = '#governance', className }: {
  groups?: readonly GovernanceGroup[] | null;
  href?: string;
  className?: string;
}) {
  const highlights = pickGovernanceHighlights(groups);
  if (!highlights.length) {
    return (
      <section className={cx('governance-highlights', 'is-empty', className)} aria-label="治理与风险摘要" id="governance-highlights">
        <header className="governance-highlights-head">
          <span className="governance-highlights-eyebrow">GOVERNANCE &amp; RISK</span>
          <h2>治理与风险</h2>
          <small>治理指标尚未采集：完整面板见页面下方「治理与风险」区域。</small>
        </header>
      </section>
    );
  }
  const metricCount = (groups ?? []).reduce((sum, group) => sum + (group.metrics?.length ?? 0), 0);
  return (
    <section className={cx('governance-highlights', className)} aria-label="治理与风险摘要" id="governance-highlights">
      <header className="governance-highlights-head">
        <div>
          <span className="governance-highlights-eyebrow">GOVERNANCE &amp; RISK</span>
          <h2>治理与风险</h2>
          <small>{highlights.length} 项关键指标 · 共 {(groups ?? []).length} 组 {metricCount} 项 · 未采集与空集合严格区分</small>
        </div>
        <a className="governance-highlights-link" href={href}>
          <ShieldCheck size={14} aria-hidden="true" />
          查看全部治理指标
          <ArrowUpRight size={13} aria-hidden="true" />
        </a>
      </header>
      <ul className="governance-highlights-grid">
        {highlights.map((item: GovernanceHighlight) => (
          <li key={item.metricId} className={cx('governance-highlight', `tone-${item.tone}`)}>
            <span className="governance-highlight-label">{item.label}</span>
            <span className="governance-highlight-value">
              <strong>{item.valueText}</strong>
              {item.unit && <small>{item.unit}</small>}
            </span>
            <span className={cx('governance-highlight-state', `tone-${item.tone}`)}>{item.stateLabel}</span>
            <a className="governance-highlight-drilldown" href={item.href} aria-label={`${item.label}：${item.drilldownLabel}`}>
              {item.drilldownLabel}
              <ArrowUpRight size={12} aria-hidden="true" />
            </a>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** 首屏摘要的数据容器：与完整面板共用同一接口与默认筛选。 */
export default function GovernanceHighlights({ variant = 'eclipse', className }: { variant?: 'eclipse' | 'helios'; className?: string }) {
  const url = buildGovernanceApiUrl(defaultGovernanceFilters(), null);
  const resource = useResource<GovernanceSnapshot>(url, { shape: 'record' });
  const groups = resource.record ? sortGovernanceGroups(resource.record.groups) : null;
  return <GovernanceHighlightsView groups={groups} href="#governance" className={cx(`governance-highlights-${variant}`, className)} />;
}
