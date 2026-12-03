import { useCallback, useEffect, useMemo, useState } from 'react';
import { RefreshCw } from 'lucide-react';
import type { Pipeline, PipelineRunDetail, PipelineRunHealth, PipelineRunSummary, RecordEnvelope, RunRequest, RunRequestInput, RunRequestKind, RunStatus } from '../../types';
import { useResource } from '../../useResource';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { cx } from '../../utils';
import { describeRunsTabHint } from '../../pipelineTabs';
import {
  describeBackfillStatus,
  describeFailureStreak,
  describeLastSuccess,
  describeNextRun,
  describeRunRow,
  describeRunsLast24h,
  describeSuccessRate,
  filterRuns,
  resolveRunSelection,
  summarizeRunCollection,
} from '../../pipelineRuns';
import { RunDetail } from './RunDetail';
import { RunRequestDialog } from './RunRequestDialog';

const STATUS_FILTERS: ReadonlyArray<{ id: 'all' | RunStatus; label: string }> = [
  { id: 'all', label: '全部' },
  { id: 'succeeded', label: '成功' },
  { id: 'running', label: '运行中' },
  { id: 'failed', label: '失败' },
  { id: 'cancelled', label: '已取消' },
  { id: 'queued', label: '排队中' },
  { id: 'skipped', label: '已跳过' },
];

export interface PipelineRunsProps {
  pipeline: Pipeline;
  /** 把运行条数提示回传给页签；未接入 / 未采集时不返回提示。 */
  onRunsHint?: (hint: string | undefined) => void;
}

/**
 * 数据链路 · 运行历史页签。
 * 数据全部来自独立 GET：运行摘要、运行列表、选中运行的详情；
 * 重跑 / 回填入口只打开确认对话框，POST 只登记待审批申请，绝不执行。
 */
export function PipelineRuns({ pipeline, onRunsHint }: PipelineRunsProps) {
  const encodedId = encodeURIComponent(pipeline.id);
  const healthResource = useResource<PipelineRunHealth>(`/api/v1/pipelines/${encodedId}/runs/summary`, { shape: 'record' });
  const listResource = useResource<PipelineRunSummary>(`/api/v1/pipelines/${encodedId}/runs?limit=50`, { shape: 'collection' });
  const [statusFilter, setStatusFilter] = useState<'all' | RunStatus>('all');
  const [selectedRunId, setSelectedRunId] = useState<string | undefined>(undefined);
  const [dialogKind, setDialogKind] = useState<RunRequestKind | null>(null);

  const runs = useMemo(() => listResource.data ?? [], [listResource.data]);
  const visibleRuns = useMemo(() => filterRuns(runs, statusFilter), [runs, statusFilter]);
  const selection = resolveRunSelection(visibleRuns, selectedRunId);
  useEffect(() => {
    if (selection !== selectedRunId) setSelectedRunId(selection);
  }, [selection, selectedRunId]);

  const detailResource = useResource<PipelineRunDetail>(
    selection ? `/api/v1/runs/${encodeURIComponent(selection)}` : null,
    { shape: 'record' },
  );

  const health = healthResource.record;
  const streak = describeFailureStreak(health?.consecutiveFailures ?? null);
  const successRate = describeSuccessRate(health);
  const runningCount = runs.filter((run) => run.status === 'running').length;
  const hint = health
    ? describeRunsTabHint({ totalRuns: health.totalRuns, runningCount, available: true })
    : listResource.state === 'collected'
      ? describeRunsTabHint({ totalRuns: runs.length, runningCount })
      : undefined;
  useEffect(() => {
    onRunsHint?.(hint);
  }, [hint, onRunsHint]);

  const counts = useMemo(() => {
    const byStatus: Record<string, number> = { all: runs.length };
    for (const filter of STATUS_FILTERS) {
      if (filter.id === 'all') continue;
      byStatus[filter.id] = runs.filter((run) => run.status === filter.id).length;
    }
    return byStatus;
  }, [runs]);

  const submitRequest = useCallback(async (input: RunRequestInput): Promise<RunRequest> => {
    const response = await fetch(`/api/v1/pipelines/${encodedId}/runs/requests`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(input),
      signal: AbortSignal.timeout(8000),
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const record = payload as RecordEnvelope<RunRequest> | null;
      const declaredReason = record && typeof record.reason === 'string' ? record.reason.trim() : '';
      const declaredError = payload && typeof payload === 'object' && typeof (payload as { error?: unknown }).error === 'string'
        ? (payload as { error: string }).error
        : '';
      throw new Error(declaredReason || declaredError || `申请提交失败（HTTP ${response.status}）`);
    }
    const record = payload as RecordEnvelope<RunRequest> | null;
    if (!record || record.value === null || record.value === undefined) {
      throw new Error('控制面返回了空的运行申请，未登记任何动作');
    }
    return record.value;
  }, [encodedId]);

  const collection = summarizeRunCollection(listResource.state, visibleRuns.length);
  const listState = listResource.state === 'collected' && visibleRuns.length === 0 ? 'empty' : listResource.state;
  const lastBackfill = health?.lastBackfill ?? null;

  return (
    <div className="pipeline-runs">
      <section className="panel pipeline-runs-health" aria-label="运行健康摘要">
        <header className="pipeline-runs-health-head">
          <div>
            <span>RUN HEALTH</span>
            <h2>运行健康摘要</h2>
            <p>{pipeline.name} · 成功率与连续失败均来自运行历史，没有样本时显示未采集</p>
          </div>
          <div className="pipeline-runs-health-actions">
            {health && <EvidenceBadge evidence={health.evidence} />}
            {health && <EvidenceDetail evidence={health.evidence} summary="摘要证据" />}
            <button type="button" className="secondary-action" onClick={() => { void healthResource.reload(); void listResource.reload(); }}>
              <RefreshCw size={14} aria-hidden="true" />刷新
            </button>
          </div>
        </header>
        {health ? (
          <>
            <dl className="run-health-grid">
              <div>
                <dt>最近成功</dt>
                <dd>{describeLastSuccess(health.lastSuccessAt)}</dd>
              </div>
              <div>
                <dt>连续失败</dt>
                <dd className={cx('run-health-value', streak.tone)}>{streak.text}</dd>
                <small>{streak.detail}</small>
              </div>
              <div>
                <dt>下次运行</dt>
                <dd>{describeNextRun(health.nextRunAt, health.scheduleState)}</dd>
              </div>
              <div>
                <dt>成功率</dt>
                <dd className={cx('run-health-value', successRate.tone)}>{successRate.text}</dd>
                <small>{successRate.detail}</small>
              </div>
              <div>
                <dt>最近 24 小时</dt>
                <dd>{describeRunsLast24h(health)}</dd>
              </div>
              <div>
                <dt>历史运行总数</dt>
                <dd>{Number.isFinite(health.totalRuns) ? `${health.totalRuns} 次` : '未采集'}</dd>
                <small>列表最多展示最近 50 次</small>
              </div>
              <div>
                <dt>最近回填</dt>
                <dd>{lastBackfill ? describeBackfillStatus(lastBackfill.status).label : '无回填记录'}</dd>
                <small>
                  {lastBackfill
                    ? `${lastBackfill.backfillId} · 进度 ${Number.isFinite(lastBackfill.progressPercent) ? `${lastBackfill.progressPercent.toFixed(1)}%` : '未采集'}`
                    : '该链路没有已采集的回填记录'}
                </small>
              </div>
            </dl>
            <p className="run-health-note">{health.note?.trim() || '基于内置演示运行历史聚合。'}</p>
          </>
        ) : (
          <DataStatePanel state={healthResource.state} reason={healthResource.reason} title="运行健康摘要" />
        )}
      </section>

      <div className="pipeline-runs-grid">
        <section className="panel pipeline-runs-list" aria-label="运行列表">
          <header className="pipeline-runs-list-head">
            <div>
              <span>RUN HISTORY</span>
              <h2>运行历史</h2>
              <p>最近 50 次运行 · 新→旧 · 状态筛选只影响列表与详情选择</p>
            </div>
            <div className="pipeline-runs-list-actions">
              <EvidenceBadge evidence={listResource.evidence} />
              <EvidenceDetail evidence={listResource.evidence} summary="列表证据" />
              <button type="button" className="secondary-action" onClick={() => void listResource.reload()}>
                <RefreshCw size={14} aria-hidden="true" />刷新列表
              </button>
            </div>
          </header>
          <div className="filter-tabs" role="group" aria-label="按运行状态筛选">
            {STATUS_FILTERS.map((filter) => (
              <button
                key={filter.id}
                type="button"
                className={cx(statusFilter === filter.id && 'active')}
                aria-pressed={statusFilter === filter.id}
                onClick={() => setStatusFilter(filter.id)}
              >
                {filter.label}<span>{counts[filter.id] ?? 0}</span>
              </button>
            ))}
          </div>
          {collection.showList ? (
            <div className="pipeline-run-table-scroll">
              <table className="pipeline-run-table">
                <caption>运行列表：Run ID、触发方式、状态、开始时间、耗时、处理行数、Attempt 与失败摘要</caption>
                <thead>
                  <tr>
                    <th scope="col">Run ID</th>
                    <th scope="col">触发</th>
                    <th scope="col">状态</th>
                    <th scope="col">开始时间</th>
                    <th scope="col">耗时</th>
                    <th scope="col">处理行数</th>
                    <th scope="col">Attempt</th>
                    <th scope="col">失败摘要</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleRuns.map((run) => {
                    const row = describeRunRow(run);
                    const selected = run.runId === selection;
                    return (
                      <tr key={run.runId} className={cx(selected && 'selected')}>
                        <th scope="row">
                          <button
                            type="button"
                            className="run-row-select"
                            aria-pressed={selected}
                            aria-label={`查看运行 ${run.runId}`}
                            onClick={() => setSelectedRunId(run.runId)}
                          >
                            {run.runId}
                          </button>
                        </th>
                        <td>{row.trigger.label}</td>
                        <td><span className={cx('run-status-pill', row.status.tone)}><i aria-hidden="true" />{row.status.label}</span></td>
                        <td>{row.startedAt}</td>
                        <td>{row.duration}</td>
                        <td>{row.rows}</td>
                        <td>{row.attempts}</td>
                        <td className="run-failure-cell">{row.failure}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          ) : (
            <DataStatePanel state={listState} reason={listResource.reason || collection.hint} title="运行列表" />
          )}
          <p className="pipeline-runs-note">「重跑」「回填」入口只登记待审批申请，不会触发任何执行动作。</p>
        </section>

        <RunDetail
          detail={detailResource.record}
          state={detailResource.state}
          reason={detailResource.reason}
          evidence={detailResource.evidence}
          onRetry={() => void detailResource.reload()}
          onRequest={(kind) => setDialogKind(kind)}
        />
      </div>

      {dialogKind && (
        <RunRequestDialog
          pipelineId={pipeline.id}
          pipelineName={pipeline.name}
          kind={dialogKind}
          run={detailResource.record}
          onSubmit={submitRequest}
          onClose={() => setDialogKind(null)}
        />
      )}
    </div>
  );
}

export default PipelineRuns;
