import { AlertTriangle, Trophy } from 'lucide-react';
import type { DataState, QueryLeaderboard } from '../../types';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { formatRunDuration, formatRunTimestamp } from '../../pipelineRuns';
import { describeQueryLeaderboard, describeQuerySourceApp, describeQueryStatus, formatQueryBytes } from '../../queryWorkload';

export interface QueryLeaderboardCardsProps {
  leaderboard: QueryLeaderboard | null;
  state: DataState;
  reason: string;
  onSelectQuery: (queryId: string) => void;
}

/**
 * 慢查询 / 失败查询 / 高扫描查询排行榜（路线图 5.2.2）。
 * 每个榜单都显式展示窗口、样本数与排序依据；样本不足时只陈列证据、不排名。
 */
export function QueryLeaderboardCards({ leaderboard, state, reason, onSelectQuery }: QueryLeaderboardCardsProps) {
  if (!leaderboard) {
    return (
      <section className="panel query-leaderboards" aria-label="查询排行榜">
        <header className="query-block-head">
          <div>
            <span>QUERY LEADERBOARDS</span>
            <h3>查询排行榜</h3>
            <p>慢查询、失败查询与高扫描查询；样本不足时不提供确定性排名</p>
          </div>
        </header>
        <DataStatePanel state={state} reason={reason} title="查询排行榜" />
      </section>
    );
  }
  const lists = [leaderboard.slow, leaderboard.failed, leaderboard.highScan];
  return (
    <section className="panel query-leaderboards" aria-label="查询排行榜">
      <header className="query-block-head">
        <div>
          <span>QUERY LEADERBOARDS</span>
          <h3>查询排行榜 · {leaderboard.windowLabel}</h3>
          <p>每个榜单展示窗口、样本数与排序依据；样本少于 {leaderboard.minimumSample} 条时不给确定性排名</p>
        </div>
        <div className="query-block-actions">
          <EvidenceBadge evidence={leaderboard.evidence} />
          <EvidenceDetail evidence={leaderboard.evidence} summary="排行榜证据" />
        </div>
      </header>
      <p className="query-block-note">{leaderboard.note}</p>
      <div className="query-leaderboard-grid">
        {lists.map((list) => {
          const summary = describeQueryLeaderboard(list);
          return (
            <article className="query-leaderboard-card" key={list.kind} aria-label={`${list.title}排行榜`}>
              <header className="query-leaderboard-head">
                <div>
                  <span className="query-leaderboard-eyebrow"><Trophy size={13} aria-hidden="true" />{list.windowLabel}</span>
                  <h4>{list.title}</h4>
                </div>
                <div className="query-block-actions">
                  <EvidenceBadge evidence={list.evidence} />
                  <EvidenceDetail evidence={list.evidence} summary={`${list.title}证据`} />
                  <span className={cx('query-pill', summary.tone)}>{summary.shortLabel}</span>
                </div>
              </header>
              <dl className="query-leaderboard-facts">
                <div><dt>样本</dt><dd>{summary.sampleText}</dd></div>
                <div><dt>排序依据</dt><dd>{summary.basisText}</dd></div>
              </dl>
              {summary.insufficientSample && (
                <p className="query-leaderboard-insufficient" role="note">
                  <AlertTriangle size={14} aria-hidden="true" />
                  <span><strong>样本不足：</strong>{summary.reasonText || '当前窗口样本不足，不提供确定性排名'}</span>
                </p>
              )}
              {list.items.length === 0 ? (
                <DataStatePanel state="empty" title={`${list.title}样本`} reason={summary.reasonText || '当前窗口没有匹配样本'} />
              ) : (
                <ol className="query-leaderboard-list">
                  {list.items.map((item) => {
                    const status = describeQueryStatus(item.status);
                    const app = describeQuerySourceApp(item.sourceApp);
                    return (
                      <li key={item.queryId} className={cx('query-leaderboard-item', status.tone)}>
                        <span className="query-leaderboard-rank" aria-label={item.rank > 0 ? `第 ${item.rank} 名` : '未排名'}>
                          {item.rank > 0 ? `#${item.rank}` : '—'}
                        </span>
                        <div className="query-leaderboard-item-body">
                          <button type="button" className="query-id-link" onClick={() => onSelectQuery(item.queryId)}>
                            {item.queryId}
                          </button>
                          <small>
                            {item.submittedBy} · {item.role} · {app.label} · {item.warehouse}
                          </small>
                          <small>
                            耗时 {formatRunDuration(item.durationMs)} · 扫描 {formatQueryBytes(item.scannedBytes)}
                            {item.startedAt ? ` · ${formatRunTimestamp(item.startedAt)}` : ''}
                          </small>
                          {item.failureNote && <small className="query-leaderboard-failure">{item.failureNote}</small>}
                        </div>
                        <span className={cx('query-pill', status.tone)}>{status.label}</span>
                      </li>
                    );
                  })}
                </ol>
              )}
            </article>
          );
        })}
      </div>
    </section>
  );
}
