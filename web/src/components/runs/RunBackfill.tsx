import { Undo2 } from 'lucide-react';
import type { Backfill } from '../../types';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import {
  describeBackfillGuard,
  describeBackfillProgress,
  describeBackfillStatus,
  describeBackfillWindow,
  formatRunRows,
} from '../../pipelineRuns';

export interface RunBackfillPanelProps {
  backfill?: Backfill | null;
  onRequestBackfill?: () => void;
}

/**
 * 回填面板：窗口、输入参数、进度、覆盖分区、重复写入防护与预计影响。
 * 没有回填记录时必须说明“不等于没有回填历史”，不能显示一张空进度条冒充已完成。
 */
export function RunBackfillPanel({ backfill, onRequestBackfill }: RunBackfillPanelProps) {
  if (!backfill) {
    return (
      <section className="run-block run-backfill" aria-label="回填记录">
        <header className="run-block-head">
          <div><span>BACKFILL</span><h3>回填</h3></div>
        </header>
        <DataStatePanel state="not-collected" title="回填记录" reason="该运行没有关联回填记录；这不等于没有回填历史" />
        {onRequestBackfill && (
          <button type="button" className="secondary-action" onClick={onRequestBackfill}><Undo2 size={14} aria-hidden="true" />提交回填申请</button>
        )}
      </section>
    );
  }
  const status = describeBackfillStatus(backfill.status);
  const progress = describeBackfillProgress(backfill);
  const parameters = Object.entries(backfill.inputParameters ?? {});
  const covered = backfill.coveredPartitions ?? [];
  const pending = backfill.pendingPartitions ?? [];
  return (
    <section className="run-block run-backfill" aria-label="回填记录">
      <header className="run-block-head">
        <div>
          <span>BACKFILL</span>
          <h3>回填 · <code>{backfill.backfillId}</code></h3>
        </div>
        <span className={cx('run-status-pill', status.tone)}><i aria-hidden="true" />{status.label}</span>
      </header>
      <dl className="run-facts run-backfill-facts">
        <div><dt>时间窗口</dt><dd>{describeBackfillWindow(backfill)}</dd></div>
        <div><dt>进度</dt><dd>{progress.text}</dd><small>{progress.detail}</small></div>
        <div><dt>预计影响行数</dt><dd>{formatRunRows(backfill.estimatedAffectedRows)}</dd></div>
        <div><dt>状态说明</dt><dd>{status.hint}</dd></div>
      </dl>
      <div
        className="run-progress"
        role="progressbar"
        aria-label={`回填进度：${progress.text}`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={progress.percent === null ? undefined : Math.round(progress.percent)}
      >
        <i style={{ width: `${progress.percent ?? 0}%` }} />
      </div>

      <div className="run-backfill-section">
        <h4>输入参数</h4>
        {parameters.length === 0
          ? <p className="run-muted">未记录输入参数</p>
          : <dl className="run-parameter-list">{parameters.map(([key, value]) => <div key={key}><dt>{key}</dt><dd><code>{value}</code></dd></div>)}</dl>}
      </div>

      <div className="run-backfill-section">
        <h4>覆盖分区 <small>{covered.length} 个已覆盖 · {pending.length} 个待处理</small></h4>
        {covered.length === 0
          ? <p className="run-muted">尚未覆盖任何分区</p>
          : <ul className="run-partition-list" aria-label="已覆盖分区">{covered.map((partition) => <li key={partition}><code>{partition}</code></li>)}</ul>}
        {pending.length > 0 && (
          <details className="run-partition-pending">
            <summary>查看 {pending.length} 个待处理分区</summary>
            <ul className="run-partition-list">{pending.map((partition) => <li key={partition}><code>{partition}</code></li>)}</ul>
          </details>
        )}
      </div>

      <div className="run-backfill-section">
        <h4>重复写入防护</h4>
        <p>{describeBackfillGuard(backfill)}</p>
        <p className="run-muted">{backfill.guard.description}</p>
      </div>

      <p className="run-backfill-note">{backfill.note}</p>
      <div className="run-backfill-actions">
        <EvidenceBadge evidence={backfill.evidence} />
        <EvidenceDetail evidence={backfill.evidence} summary="回填证据" />
        {onRequestBackfill && (
          <button type="button" className="secondary-action" onClick={onRequestBackfill}><Undo2 size={14} aria-hidden="true" />提交回填申请</button>
        )}
      </div>
    </section>
  );
}

export default RunBackfillPanel;
