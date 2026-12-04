import { useCallback, useId, useState } from 'react';
import { AlertTriangle, RefreshCw, ShieldAlert } from 'lucide-react';
import type {
  BackpressureState,
  CheckpointHistory,
  ConsumerLag,
  DataState,
  DeadLetterRecords,
  EvidenceMeta,
  ExactlyOnceCoverage,
  Pipeline,
  RecordEnvelope,
  ReplayImpact,
  ReplayRequest,
  ReplayRequestInput,
  SavepointState,
  SourceProgress,
  StateSizeTrend,
  StreamingBlock,
  StreamingCorrectness as StreamingCorrectnessPayload,
  WatermarkState,
} from '../../types';
import { useResource } from '../../useResource';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import {
  buildStateSizeRows,
  describeBackpressureLevel,
  describeBlockAvailability,
  describeCheckpointStatus,
  describeCheckpointStreak,
  describeDeadLetter,
  describeExactlyOnceVerdict,
  describeLagTrend,
  describeOperationalState,
  describeRestoreDrill,
  describeSkewRatio,
  describeSourceType,
  describeStateSizeTrend,
  formatLagCount,
  formatStateSize,
  summarizeBackpressure,
  summarizeLag,
  summarizeReplayImpact,
  summarizeSavepoints,
  summarizeSourceProgress,
  summarizeStreamingAvailability,
  summarizeWatermark,
} from '../../streamingCorrectness';
import { formatRunTimestamp } from '../../pipelineRuns';
import { ReplayRequestDialog } from './ReplayRequestDialog';

export interface StreamingCorrectnessProps {
  pipeline: Pipeline;
}

/**
 * 数据链路 · 流处理正确性页签（路线图 5.3.2）。
 * 数据全部来自独立 GET：聚合区块与重放影响都不进入 2 秒 SSE 快照。
 * 每个区块独立展示 collected 标记、证据与未采集原因；重放只登记待审批申请，绝不执行。
 */
export function StreamingCorrectness({ pipeline }: StreamingCorrectnessProps) {
  const encodedId = encodeURIComponent(pipeline.id);
  const streaming = useResource<StreamingCorrectnessPayload>(`/api/v1/pipelines/${encodedId}/streaming`, { shape: 'record' });
  const replay = useResource<ReplayImpact>(`/api/v1/pipelines/${encodedId}/streaming/replay`, { shape: 'record' });
  const [dialogOpen, setDialogOpen] = useState(false);

  const submitReplay = useCallback(async (input: ReplayRequestInput): Promise<ReplayRequest> => {
    const response = await fetch(`/api/v1/pipelines/${encodedId}/streaming/replay-requests`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(input),
      signal: AbortSignal.timeout(8000),
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const record = payload as RecordEnvelope<ReplayRequest> | null;
      const declaredReason = record && typeof record.reason === 'string' ? record.reason.trim() : '';
      const declaredError = payload && typeof payload === 'object' && typeof (payload as { error?: unknown }).error === 'string'
        ? (payload as { error: string }).error
        : '';
      throw new Error(declaredReason || declaredError || `重放申请提交失败（HTTP ${response.status}）`);
    }
    const record = payload as RecordEnvelope<ReplayRequest> | null;
    if (!record || record.value === null || record.value === undefined) {
      throw new Error('控制面返回了空的重放申请，未登记任何动作');
    }
    return record.value;
  }, [encodedId]);

  const refresh = useCallback(() => {
    void streaming.reload();
    void replay.reload();
  }, [replay, streaming]);

  return (
    <>
      <StreamingCorrectnessView
        pipeline={pipeline}
        correctness={streaming.record}
        state={streaming.state}
        reason={streaming.reason}
        evidence={streaming.evidence}
        replay={replay.record}
        replayState={replay.state}
        replayReason={replay.reason}
        onRefresh={refresh}
        onRequestReplay={() => setDialogOpen(true)}
      />
      {dialogOpen && replay.record && (
        <ReplayRequestDialog
          pipeline={pipeline}
          impact={replay.record}
          savepoints={streaming.record?.savepoints.value ?? null}
          onSubmit={submitReplay}
          onClose={() => setDialogOpen(false)}
        />
      )}
    </>
  );
}

export interface StreamingCorrectnessViewProps {
  pipeline: Pipeline;
  correctness: StreamingCorrectnessPayload | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
  replay: ReplayImpact | null;
  replayState?: DataState;
  replayReason?: string;
  onRefresh: () => void;
  onRequestReplay: () => void;
}

/** 纯展示视图：不发起请求，便于 SSR 语义测试与后续复用。 */
export function StreamingCorrectnessView({
  pipeline,
  correctness,
  state,
  reason,
  evidence,
  replay,
  replayState = 'not-collected',
  replayReason = '',
  onRefresh,
  onRequestReplay,
}: StreamingCorrectnessViewProps) {
  const availability = summarizeStreamingAvailability(correctness);
  const operational = describeOperationalState(correctness?.operationalState);
  return (
    <div className="streaming-correctness">
      <section className="panel streaming-summary" aria-label="流处理正确性摘要">
        <header className="streaming-summary-head">
          <div>
            <span>STREAMING CORRECTNESS</span>
            <h2>流处理正确性</h2>
            <p>{pipeline.name} · 分区 lag、CDC 位点、watermark、checkpoint 与 exactly-once 覆盖均分块展示，未采集就是未采集</p>
          </div>
          <div className="streaming-summary-actions">
            {correctness && <EvidenceBadge evidence={correctness.evidence} />}
            {correctness && <EvidenceDetail evidence={correctness.evidence} summary="聚合证据" />}
            <button type="button" className="secondary-action" onClick={onRefresh}>
              <RefreshCw size={14} aria-hidden="true" />刷新
            </button>
          </div>
        </header>
        {correctness ? (
          <>
            <dl className="streaming-facts">
              <div>
                <dt>流处理形态</dt>
                <dd className={cx('streaming-value', operational.tone)}>{operational.label}</dd>
                <small>{correctness.summary?.trim() || '摘要未记录'}</small>
              </div>
              <div>
                <dt>区块采集情况</dt>
                <dd>{availability.text}</dd>
                <small>{availability.missingLabels.length ? `未采集：${availability.missingLabels.join('、')}` : '全部区块已采集'}</small>
              </div>
              <div>
                <dt>链路状态</dt>
                <dd>{correctness.pipelineStatus === 'paused' ? '已暂停' : correctness.pipelineStatus === 'failed' ? '异常' : '运行中'}</dd>
                <small>链路暂停时多数实时区块不会采集</small>
              </div>
              <div>
                <dt>Exactly-once 总判定</dt>
                <dd className={cx('streaming-value', describeExactlyOnceVerdict(correctness.exactlyOnce.value?.verdict).tone)}>
                  {describeExactlyOnceVerdict(correctness.exactlyOnce.value?.verdict).label}
                </dd>
                <small>{correctness.exactlyOnce.collected ? '配置意图与验证证据分列，详见覆盖矩阵' : correctness.exactlyOnce.reason?.trim() || '未采集'}</small>
              </div>
            </dl>
            {availability.paused && availability.missingLabels.length > 0 && (
              <p className="streaming-paused-note" role="note">
                <AlertTriangle size={15} aria-hidden="true" />
                <span><strong>链路已暂停：</strong>{availability.missingLabels.join('、')} 未采集；这些区块不能显示为 0 或“健康”，恢复后再重新采集。</span>
              </p>
            )}
            <p className="streaming-note">{correctness.note?.trim() || '演示数据 · 未连接 Kafka / Flink 运行时。'}</p>
          </>
        ) : (
          <>
            {evidence && <div className="streaming-fallback-evidence"><EvidenceBadge evidence={evidence} /><EvidenceDetail evidence={evidence} summary="流处理正确性证据" /></div>}
            <DataStatePanel state={state} reason={reason} title="流处理正确性" />
          </>
        )}
      </section>

      <BlockSection
        eyebrow="CONSUMER LAG"
        title="分区消费积压"
        hint="按分区的 offset / committed offset / lag；最大 lag 分区高亮"
        block={correctness?.consumerLag}
      >
        {(lag) => <ConsumerLagContent lag={lag} />}
      </BlockSection>

      <div className="streaming-grid">
        <BlockSection eyebrow="SOURCE POSITION" title="源位点进度" hint="CDC binlog / WAL 或 Kafka offset" block={correctness?.sourceProgress}>
          {(source) => <SourceProgressContent source={source} />}
        </BlockSection>
        <BlockSection eyebrow="EVENT TIME" title="Watermark 与 late data" hint="事件时间延迟、乱序与超过允许延迟的记录" block={correctness?.watermark}>
          {(watermark) => <WatermarkContent watermark={watermark} />}
        </BlockSection>
        <BlockSection eyebrow="RECOVERY POINTS" title="Savepoint 与恢复演练" hint="最近可恢复点、恢复演练结果与预计影响" block={correctness?.savepoints}>
          {(savepoints) => <SavepointContent savepoints={savepoints} />}
        </BlockSection>
        <BlockSection eyebrow="BACKPRESSURE" title="反压与 subtask 倾斜" hint="busy / idle 占比、最忙与最闲 subtask" block={correctness?.backpressure}>
          {(backpressure) => <BackpressureContent backpressure={backpressure} />}
        </BlockSection>
      </div>

      <BlockSection
        eyebrow="CHECKPOINT & STATE"
        title="Checkpoint 历史与状态大小"
        hint="状态、持续时间、大小、失败/超时原因与 state backend 增长"
        block={correctness?.checkpoints}
      >
        {(checkpoints) => <CheckpointContent checkpoints={checkpoints} />}
      </BlockSection>

      <BlockSection
        eyebrow="EXACTLY-ONCE COVERAGE"
        title="Exactly-once 覆盖矩阵"
        hint="逐段列出配置意图与验证证据；配置不等于已验证语义（路线图 3.3）"
        block={correctness?.exactlyOnce}
      >
        {(coverage) => <ExactlyOnceContent coverage={coverage} />}
      </BlockSection>

      <BlockSection
        eyebrow="DEAD LETTER QUEUE"
        title="DLQ 与毒消息"
        hint="计数、Schema 不兼容记录、脱敏样例与处理建议（仅建议，未执行）"
        block={correctness?.deadLetter}
      >
        {(deadLetter) => <DeadLetterContent deadLetter={deadLetter} />}
      </BlockSection>

      <section className="panel streaming-replay" aria-label="重放影响与申请">
        <header className="streaming-block-head">
          <div>
            <span>REPLAY BOUNDARY</span>
            <h3>重放影响与申请</h3>
            <p>只做影响分析并登记待审批申请；不会回退位点、恢复状态或执行任何重放</p>
          </div>
          <div className="streaming-block-actions">
            {replay && <EvidenceBadge evidence={replay.evidence} />}
            {replay && <EvidenceDetail evidence={replay.evidence} summary="重放影响证据" />}
            <button type="button" className="primary-action" onClick={onRequestReplay} disabled={!replay}>
              <span className="action-orbit"><ShieldAlert size={15} aria-hidden="true" /></span>
              <span>申请重放<small>只登记 · 不执行</small></span>
            </button>
          </div>
        </header>
        {replay ? <ReplayImpactContent impact={replay} /> : <DataStatePanel state={replayState} reason={replayReason} title="重放影响" />}
      </section>
    </div>
  );
}

function BlockSection<T>({ eyebrow, title, hint, block, children }: {
  eyebrow: string;
  title: string;
  hint?: string;
  block?: StreamingBlock<T> | null;
  children: (value: T) => React.ReactNode;
}) {
  const availability = describeBlockAvailability(block, title);
  return (
    <section className="panel streaming-block" aria-label={title}>
      <header className="streaming-block-head">
        <div>
          <span>{eyebrow}</span>
          <h3>{title}</h3>
          {hint && <p>{hint}</p>}
        </div>
        <div className="streaming-block-actions">
          {block && <EvidenceBadge evidence={block.evidence} />}
          {block && <EvidenceDetail evidence={block.evidence} summary={`${title}证据`} />}
        </div>
      </header>
      {availability.available && block?.value
        ? children(block.value)
        : <DataStatePanel state="not-collected" title={title} reason={availability.reason} />}
    </section>
  );
}

function ConsumerLagContent({ lag }: { lag: ConsumerLag }) {
  const summary = summarizeLag(lag);
  const trend = describeLagTrend(lag.lagTrend);
  return (
    <>
      <dl className="streaming-inline-facts">
        <div><dt>总 lag</dt><dd>{summary.totalText}</dd></div>
        <div><dt>最大 lag 分区</dt><dd>{summary.maxPartitionText}</dd></div>
        <div><dt>峰值 lag 时间</dt><dd>{summary.peakText}</dd></div>
        <div><dt>采集时间</dt><dd>{summary.collectedText}</dd></div>
        <div><dt>趋势</dt><dd className={cx('streaming-value', trend.tone)}>{summary.trendText}</dd></div>
      </dl>
      <div className="streaming-table-scroll">
        <table className="streaming-table">
          <caption>分区消费积压：分区 ID、当前 offset、已提交 offset、lag 与最大 lag 标记</caption>
          <thead>
            <tr>
              <th scope="col">分区</th>
              <th scope="col">Offset</th>
              <th scope="col">Committed offset</th>
              <th scope="col">Lag</th>
              <th scope="col">最大 lag 分区</th>
            </tr>
          </thead>
          <tbody>
            {(lag.partitions ?? []).map((partition) => (
              <tr key={partition.partitionId} className={cx(partition.isMaxLag && 'is-max-lag')}>
                <th scope="row">{lag.topic}-{partition.partitionId}</th>
                <td>{formatLagCount(partition.offset)}</td>
                <td>{formatLagCount(partition.committedOffset)}</td>
                <td>{formatLagCount(partition.lag)}</td>
                <td>{partition.isMaxLag ? '是' : '否'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="streaming-note">{lag.sourceLabel?.trim() || '数据来源未标注'} · {summary.note}</p>
    </>
  );
}

function SourceProgressContent({ source }: { source: SourceProgress }) {
  const summary = summarizeSourceProgress(source);
  return (
    <>
      <dl className="streaming-inline-facts">
        <div><dt>来源类型</dt><dd>{describeSourceType(source.sourceType)}</dd></div>
        <div><dt>当前位点</dt><dd><code>{summary.currentText}</code></dd></div>
        <div><dt>已消费位点</dt><dd><code>{summary.consumedText}</code></dd></div>
        <div><dt>位点延迟</dt><dd className={cx('streaming-value', summary.lagTone)}>{summary.lagText}</dd></div>
        <div><dt>来源</dt><dd>{source.sourceName || '未记录'}</dd></div>
      </dl>
      <p className="streaming-note">{source.positionSource?.trim() || '位点来源未标注'} · {summary.note}</p>
    </>
  );
}

function WatermarkContent({ watermark }: { watermark: WatermarkState }) {
  const summary = summarizeWatermark(watermark);
  return (
    <>
      <dl className="streaming-inline-facts">
        <div><dt>当前 watermark</dt><dd>{summary.watermarkText}</dd></div>
        <div><dt>事件时间延迟</dt><dd className={cx('streaming-value', summary.tone)}>{summary.lagText}</dd></div>
        <div><dt>乱序 / late data</dt><dd>{summary.lateText}</dd></div>
        <div><dt>允许最大延迟</dt><dd>{summary.thresholdText}<small>{summary.configNote}</small></dd></div>
        <div><dt>超阈值</dt><dd>{summary.exceededText}</dd></div>
      </dl>
      <p className="streaming-note">{summary.note}</p>
    </>
  );
}

function SavepointContent({ savepoints }: { savepoints: SavepointState }) {
  const summary = summarizeSavepoints(savepoints);
  const drill = describeRestoreDrill(savepoints.lastDrill);
  return (
    <>
      <dl className="streaming-inline-facts">
        <div><dt>最近 savepoint</dt><dd>{summary.latestText}</dd></div>
        <div><dt>可恢复点</dt><dd>{summary.pointsText}</dd></div>
        <div><dt>恢复演练</dt><dd className={cx('streaming-value', summary.drillTone)}>{summary.drillText}</dd><small>{summary.drillDetail}</small></div>
        <div><dt>从该点恢复</dt><dd>{summary.estimateText}</dd><small>{summary.estimateNote}</small></div>
        <div><dt>重复写入风险</dt><dd className={cx('streaming-value', summary.riskTone)}>{summary.riskText}</dd></div>
      </dl>
      <ul className="streaming-chip-list" aria-label="可恢复点清单">
        {savepoints.restorePoints.map((point) => (
          <li key={point.savepointId}>
            <code>{point.savepointId}</code>
            <small>{formatStateSize(point.sizeBytes)} · {point.trigger === 'manual' ? '手动' : point.trigger === 'periodic' ? '定期' : point.trigger || '触发方式未记录'} · {point.resumable ? '可恢复' : '不可恢复'}</small>
          </li>
        ))}
      </ul>
      <p className="streaming-note">{drill.text === '恢复演练失败' ? '最近一次恢复演练失败：恢复路径未验证，重放前必须先完成演练。' : savepoints.note?.trim() || '恢复说明未记录。'}</p>
    </>
  );
}

function BackpressureContent({ backpressure }: { backpressure: BackpressureState }) {
  const summary = summarizeBackpressure(backpressure);
  const skew = describeSkewRatio(backpressure.skewRatio);
  const level = describeBackpressureLevel(backpressure.level);
  return (
    <>
      <dl className="streaming-inline-facts">
        <div><dt>整体等级</dt><dd className={cx('streaming-value', level.tone)}>{level.label}</dd></div>
        <div><dt>Busy / Idle</dt><dd>{summary.busyText} / {summary.idleText}</dd></div>
        <div><dt>最忙 / 最闲</dt><dd>{summary.busiestText} / {summary.idlestText}</dd></div>
        <div><dt>倾斜比</dt><dd className={cx('streaming-value', skew.tone)}>{skew.text}</dd></div>
      </dl>
      <ul className="streaming-subtasks" aria-label="subtask busy 率">
        {backpressure.subtasks.map((subtask) => (
          <li key={subtask.subtaskIndex}>
            <span>subtask {subtask.subtaskIndex}</span>
            <span className="streaming-subtask-track" aria-hidden="true"><i style={{ width: `${Math.min(100, Math.max(0, subtask.busyPercent))}%` }} /></span>
            <b>{Number.isFinite(subtask.busyPercent) ? `${subtask.busyPercent.toFixed(1)}%` : '未采集'}</b>
          </li>
        ))}
      </ul>
      <p className="streaming-note">{summary.note}</p>
    </>
  );
}

function CheckpointContent({ checkpoints }: { checkpoints: CheckpointHistory }) {
  const streak = describeCheckpointStreak(checkpoints);
  const trend = describeStateSizeTrend(checkpoints.stateSizeTrend);
  const rows = buildStateSizeRows(checkpoints.stateSizeTrend);
  return (
    <>
      <dl className="streaming-inline-facts">
        <div><dt>最近 checkpoint</dt><dd><code>{checkpoints.latestCheckpointId || '未记录'}</code></dd></div>
        <div><dt>连续失败</dt><dd className={cx('streaming-value', streak.tone)}>{streak.text}</dd><small>{streak.detail}</small></div>
        <div><dt>State backend</dt><dd>{checkpoints.stateBackend || '未记录'}</dd></div>
        <div><dt>最近失败原因</dt><dd className="streaming-failure-reason">{checkpoints.lastFailureReason?.trim() || '最近没有失败记录'}</dd></div>
      </dl>
      <div className="streaming-table-scroll">
        <table className="streaming-table">
          <caption>Checkpoint 历史：ID、触发时间、持续时间、大小、状态、连续失败与原因</caption>
          <thead>
            <tr>
              <th scope="col">Checkpoint</th>
              <th scope="col">触发时间</th>
              <th scope="col">持续时间</th>
              <th scope="col">大小</th>
              <th scope="col">状态</th>
              <th scope="col">连续失败</th>
              <th scope="col">失败 / 放弃原因</th>
            </tr>
          </thead>
          <tbody>
            {checkpoints.checkpoints.map((checkpoint) => {
              const status = describeCheckpointStatus(checkpoint.status);
              return (
                <tr key={checkpoint.checkpointId} className={cx('checkpoint-row', status.tone)}>
                  <th scope="row"><code>{checkpoint.checkpointId}</code></th>
                  <td>{checkpoint.triggeredAt ? formatRunTimestamp(checkpoint.triggeredAt) : '未记录'}</td>
                  <td>{checkpoint.status === 'in-progress' ? `已用时 ${formatDurationText(checkpoint.durationMs)}` : formatDurationText(checkpoint.durationMs)}</td>
                  <td>{formatStateSize(checkpoint.sizeBytes)}</td>
                  <td><span className={cx('streaming-pill', status.tone)}>{status.label}</span></td>
                  <td>{checkpoint.consecutiveFailures > 0 ? `${checkpoint.consecutiveFailures} 次` : '0 次'}</td>
                  <td className="checkpoint-reason">{checkpoint.failureReason?.trim() || '—'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <div className="streaming-trend">
        <header className="streaming-trend-head">
          <div>
            <h4>State backend 状态大小增长</h4>
            <p>{trend.samplesText} · <span className={cx('streaming-value', trend.available ? 'info' : 'pending')}>{trend.directionText}</span>{trend.available ? ` ${trend.deltaText}（${trend.growthText}）` : ''}</p>
          </div>
          <EvidenceBadge evidence={checkpoints.stateSizeTrend.evidence} />
        </header>
        {trend.chartable && <StateSizeChart trend={checkpoints.stateSizeTrend} description={`${trend.samplesText}。${trend.available ? `${trend.directionText} ${trend.deltaText}（${trend.growthText}）。` : trend.note}`} />}
        {rows.length > 0 ? (
          <div className="streaming-table-scroll">
            <table className="streaming-table streaming-trend-table">
              <caption>State backend 状态大小等价数据表：采样序号、大小与环比</caption>
              <thead>
                <tr><th scope="col">采样</th><th scope="col">状态大小</th><th scope="col">环比</th></tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.index}><th scope="row">第 {row.index} 个采样</th><td>{row.sizeText}</td><td>{row.deltaText}</td></tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <DataStatePanel state="not-collected" title="状态大小趋势" reason="没有状态大小采样" />}
        <p className="streaming-note">{trend.note}</p>
      </div>
    </>
  );
}

function StateSizeChart({ trend, description }: { trend: StateSizeTrend; description: string }) {
  const reactId = useId();
  const svgId = `streaming-chart-${reactId.replace(/[^a-zA-Z0-9_-]/g, '')}`;
  const samples = Array.isArray(trend.samples) ? trend.samples : [];
  const values = samples.map((sample) => sample.sizeBytes).filter((value) => Number.isFinite(value) && value >= 0);
  if (values.length < 2) return null;
  const width = 480;
  const height = 140;
  const padding = 10;
  const maximum = Math.max(...values);
  const minimum = Math.min(...values);
  const span = maximum - minimum || 1;
  const points = values.map((value, index) => {
    const x = padding + (index / (values.length - 1)) * (width - padding * 2);
    const y = height - padding - ((value - minimum) / span) * (height - padding * 2);
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  });
  return (
    <div className="streaming-chart-scroll">
      <svg className="streaming-chart" role="img" aria-labelledby={`${svgId}-title ${svgId}-desc`} viewBox={`0 0 ${width} ${height}`} width={width} height={height}>
        <title id={`${svgId}-title`}>State backend 状态大小趋势图</title>
        <desc id={`${svgId}-desc`}>{description}</desc>
        <line className="streaming-chart-axis" x1={padding} y1={height - padding} x2={width - padding} y2={height - padding} />
        <polyline className="streaming-chart-line" points={points.join(' ')} fill="none" />
        {points.map((point, index) => {
          const [x, y] = point.split(',');
          return <circle key={index} className="streaming-chart-dot" cx={x} cy={y} r="2.5" />;
        })}
      </svg>
    </div>
  );
}

function ExactlyOnceContent({ coverage }: { coverage: ExactlyOnceCoverage }) {
  const verdict = describeExactlyOnceVerdict(coverage.verdict);
  return (
    <>
      <p className={cx('streaming-verdict', verdict.tone)} role="note">
        <strong>{verdict.label}</strong>
        <span>{verdict.detail}</span>
      </p>
      <div className="streaming-table-scroll">
        <table className="streaming-table streaming-eo-table">
          <caption>Exactly-once 覆盖矩阵：链路段、配置意图（CONFIG 语义）与验证证据分列</caption>
          <thead>
            <tr>
              <th scope="col">链路段</th>
              <th scope="col">配置意图</th>
              <th scope="col">验证证据</th>
              <th scope="col">结论</th>
              <th scope="col">最近验证时间</th>
            </tr>
          </thead>
          <tbody>
            {coverage.segments.map((segment) => {
              const hasConfig = Boolean(segment.configIntent?.trim());
              const segmentTone = segment.verified ? 'positive' : hasConfig ? 'warning' : 'danger';
              const segmentLabel = segment.verified ? '已验证' : hasConfig ? '仅配置' : '未验证';
              return (
                <tr key={`${segment.stage}-${segment.name}`} className={cx(segment.verified ? 'verified' : hasConfig ? 'configured-only' : 'unverified')}>
                  <th scope="row">
                    <span>{segment.stage === 'source' ? 'Source' : segment.stage === 'operator' ? 'Operator' : segment.stage === 'sink' ? 'Sink' : '未知链路段'}</span>
                    <code>{segment.name}</code>
                  </th>
                  <td>
                    <p>{segment.configIntent?.trim() || '未记录配置意图'}</p>
                    <small>{segment.configSource?.trim() || '配置来源未标注'}</small>
                  </td>
                  <td>
                    {segment.verified
                      ? <><p>{segment.verificationMethod?.trim() || '验证方式未记录'}</p><small>{segment.verificationNote?.trim() || '验证说明未记录'}</small></>
                      : <><p className="streaming-unverified">未验证</p><small>{segment.verificationNote?.trim() || '没有验证证据；配置意图不能替代验证。'}</small></>}
                  </td>
                  <td><span className={cx('streaming-pill', segmentTone)}>{segmentLabel}</span></td>
                  <td>{segment.lastVerifiedAt ? formatRunTimestamp(segment.lastVerifiedAt) : '未记录'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p className="streaming-note">{coverage.note?.trim() || '配置意图与验证证据分列（路线图 3.3）。'}</p>
    </>
  );
}

function DeadLetterContent({ deadLetter }: { deadLetter: DeadLetterRecords }) {
  const summary = describeDeadLetter(deadLetter);
  const samples = Array.isArray(deadLetter.samples) ? deadLetter.samples : [];
  return (
    <>
      <dl className="streaming-inline-facts">
        <div><dt>DLQ 主题</dt><dd><code>{deadLetter.topic || '未记录'}</code></dd></div>
        <div><dt>记录数</dt><dd>{summary.countText}</dd></div>
        <div><dt>Schema 不兼容</dt><dd>{summary.schemaText}</dd></div>
        <div><dt>最近记录时间</dt><dd>{summary.lastText}</dd></div>
        <div><dt>样例</dt><dd>{summary.sampleNote}</dd></div>
      </dl>
      {samples.length > 0 && (
        <ul className="streaming-dlq-samples" aria-label="毒消息脱敏样例">
          {samples.map((sample) => (
            <li key={sample.sampleId}>
              <header>
                <code>{sample.sampleId}</code>
                <span>{sample.failureKind || '未知失败类型'}</span>
                <small>{sample.recordedAt ? formatRunTimestamp(sample.recordedAt) : '时间未记录'}</small>
              </header>
              <pre><code>{sample.maskedMessage || '脱敏样例未记录'}</code></pre>
              <p>
                <span className={cx('streaming-pill', sample.maskApplied ? 'positive' : 'danger')}>{sample.maskApplied ? '已脱敏' : '未脱敏'}</span>
                脱敏字段：{sample.maskedFields?.length ? sample.maskedFields.join('、') : '未记录'}
              </p>
              {sample.note && <small>{sample.note}</small>}
            </li>
          ))}
        </ul>
      )}
      {samples.length > 0 && (
        <p className="streaming-note">样例已脱敏：仅保留字段名与掩码，原始值不会出现在页面中；本步骤不提供原始消息导出。</p>
      )}
      <div className="streaming-suggestions">
        <h4>处理建议<small>（仅建议，未执行）</small></h4>
        <ul>
          {deadLetter.handlingSuggestions?.length
            ? deadLetter.handlingSuggestions.map((suggestion) => <li key={suggestion}>{suggestion}</li>)
            : <li>没有处理建议。</li>}
        </ul>
      </div>
      <p className="streaming-note">{deadLetter.note?.trim() || '本轮只展示建议，未执行任何修复或重放。'}</p>
    </>
  );
}

function ReplayImpactContent({ impact }: { impact: ReplayImpact }) {
  const summary = summarizeReplayImpact(impact);
  return (
    <>
      <p className="streaming-replay-warning" role="note">
        <ShieldAlert size={16} aria-hidden="true" />
        <span><strong>{summary.executedText}</strong> · {summary.approvalText} · 本页只做影响分析，不会执行重放。</span>
      </p>
      <dl className="streaming-inline-facts">
        <div><dt>重放目标</dt><dd><code>{summary.targetText}</code></dd></div>
        <div><dt>受影响分区</dt><dd>{summary.partitionText}</dd></div>
        <div><dt>重复写入风险</dt><dd className={cx('streaming-value', summary.riskTone)}>{summary.riskText}</dd></div>
        <div><dt>输出 Snapshot</dt><dd><code>{summary.outputSnapshotText}</code></dd></div>
        <div><dt>下游资产</dt><dd>{summary.downstreamText}</dd></div>
        <div><dt>预计处理行数</dt><dd>{summary.rowsText}</dd></div>
      </dl>
      <p className="streaming-note">{impact.duplicateWriteNote?.trim() || ''}{impact.duplicateWriteNote ? ' · ' : ''}{impact.estimateNote?.trim() || ''} {summary.note}</p>
    </>
  );
}

function formatDurationText(ms?: number | null): string {
  if (typeof ms !== 'number' || !Number.isFinite(ms) || ms < 0) return '未记录';
  if (ms === 0) return '0 毫秒';
  return ms < 1000 ? `${Math.round(ms)} 毫秒` : `${(ms / 1000).toFixed(1)} 秒`;
}

export default StreamingCorrectness;
