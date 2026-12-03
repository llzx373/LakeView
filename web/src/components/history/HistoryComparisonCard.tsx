import type { HistoryComparison } from '../../types';
import { describeHistoryComparison, formatHistoryRangeLabel } from '../../historySeries';
import { cx } from '../../utils';

/**
 * 基线比较卡：前序等长窗口、环比、同比。
 * 每个比较都必须给出对比窗口的绝对时间范围与可用样本数；
 * 样本不足时只显示「样本不足」，不显示变化率（路线图 12.2）。
 */
export function HistoryComparisonCard({ comparison, unit }: { comparison: HistoryComparison; unit: string }) {
  const entries = comparison.comparisons ?? [];
  return (
    <section className="panel history-comparison" aria-label="历史基线比较">
      <header className="history-block-head">
        <div>
          <span>BASELINE COMPARISON</span>
          <h3>基线比较</h3>
          <p>
            最小样本阈值 {comparison.minimumSamples} 个原始样本；覆盖率低于 50% 时同样不判定变化率。
          </p>
        </div>
      </header>
      {entries.length === 0 ? (
        <p className="history-muted">尚未返回基线比较结果。</p>
      ) : (
        <div className="history-comparison-grid">
          {entries.map((entry) => {
            const description = describeHistoryComparison(entry, unit);
            return (
              <article key={entry.kind} className={cx('history-comparison-card', description.state)}>
                <header>
                  <span>{entry.label}</span>
                  <span className={cx('history-pill', description.tone)}>{description.label}</span>
                </header>
                <p className="history-comparison-detail">{description.detail}</p>
                <dl className="history-comparison-facts">
                  <div>
                    <dt>当前窗口</dt>
                    <dd>{formatHistoryRangeLabel(entry.current.from, entry.current.to, comparison.granularity)}</dd>
                    <dd><small>{entry.current.points} 个桶 · {entry.current.samples} 个样本</small></dd>
                  </div>
                  <div>
                    <dt>对比窗口</dt>
                    <dd>{formatHistoryRangeLabel(entry.baseline.from, entry.baseline.to, comparison.granularity)}</dd>
                    <dd><small>{entry.baseline.points} 个桶 · {entry.baseline.samples} 个样本</small></dd>
                  </div>
                </dl>
                {entry.state === 'insufficient-samples' && (
                  <p className="history-insufficient" role="note">
                    样本不足：不计算变化率，避免在数据不足时给出确定结论。
                  </p>
                )}
                {entry.reason && entry.state !== 'insufficient-samples' && (
                  <p className="history-comparison-reason">{entry.reason}</p>
                )}
              </article>
            );
          })}
        </div>
      )}
      {comparison.note && <p className="history-muted">{comparison.note}</p>}
    </section>
  );
}

export default HistoryComparisonCard;
