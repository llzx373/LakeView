import { useId } from 'react';
import type { TaskDAG, TaskDAGNode, TaskRun } from '../../types';
import { DataStatePanel } from '../Evidence';
import { cx } from '../../utils';
import {
  buildDagLevels,
  dagAriaSummary,
  describeCriticalPath,
  describeRunStatus,
  formatRunDuration,
  formatRunTimestamp,
  layoutDag,
  summarizeDag,
} from '../../pipelineRuns';

function truncate(value: string, max = 18): string {
  const trimmed = value?.trim() || '';
  return trimmed.length > max ? `${trimmed.slice(0, max - 1)}…` : trimmed;
}

function levelLabel(node: TaskDAGNode): string {
  return node.level >= 0 ? `第 ${node.level + 1} 层` : '层级未知（依赖环）';
}

function taskDetail(tasks: TaskRun[] | undefined, taskId: string): TaskRun | undefined {
  return tasks?.find((task) => task.taskId === taskId);
}

export interface RunDagProps {
  dag?: TaskDAG | null;
  runId?: string;
  /** 完整任务实例，用于等价表格展示尝试次数、输入输出与跳过/失败说明。 */
  tasks?: TaskRun[];
}

/**
 * 任务 DAG：图形 + 等价表格（路线图 12.5）。
 * 图形用于理解依赖与关键路径，表格用于核对依赖、状态、耗时与失败/跳过原因；
 * 空任务、缺依赖与依赖环都会显式降级，而不是画一张看似正常的图。
 */
export function RunDag({ dag, runId, tasks }: RunDagProps) {
  const reactId = useId();
  const svgId = `run-dag-${reactId.replace(/[^a-zA-Z0-9_-]/g, '')}`;
  const summary = summarizeDag(dag);
  const critical = describeCriticalPath(dag);
  const levels = buildDagLevels(dag?.nodes ?? []);
  const layout = layoutDag(dag);
  const nodes = dag?.nodes ?? [];

  return (
    <section className="run-block run-dag" aria-label="任务 DAG">
      <header className="run-block-head">
        <div>
          <span>TASK DAG</span>
          <h3>任务依赖图</h3>
        </div>
        <span className={cx('run-status-pill', summary.tone)}><i aria-hidden="true" />{summary.label}</span>
      </header>
      <p className="run-dag-critical">{critical.text}</p>
      {summary.degraded && <p className="run-dag-degraded" role="note">{summary.note}</p>}

      {!summary.canRenderGraph && (
        <DataStatePanel
          state={summary.state === 'empty' ? 'empty' : 'not-collected'}
          title="任务 DAG"
          reason={summary.note}
        />
      )}

      {summary.canRenderGraph && (
        <div className="run-dag-scroll">
          <svg
            className="run-dag-graphic"
            role="img"
            aria-labelledby={`${svgId}-title ${svgId}-desc`}
            viewBox={`0 0 ${layout.width} ${layout.height}`}
            width={layout.width}
            height={layout.height}
          >
            <title id={`${svgId}-title`}>任务依赖图</title>
            <desc id={`${svgId}-desc`}>{dagAriaSummary(dag, runId)}</desc>
            <defs>
              <marker id={`${svgId}-arrow`} viewBox="0 0 8 8" refX="7" refY="4" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
                <path d="M 0 0 L 8 4 L 0 8 z" className="run-dag-arrowhead" />
              </marker>
            </defs>
            {layout.edges.map((edge) => (
              <path
                key={`${edge.from}-${edge.to}`}
                className={cx('run-dag-edge', edge.critical && 'critical')}
                data-edge={`${edge.from}->${edge.to}`}
                d={`M ${edge.x1} ${edge.y1} C ${edge.x1 + 24} ${edge.y1}, ${edge.x2 - 24} ${edge.y2}, ${edge.x2} ${edge.y2}`}
                markerEnd={`url(#${svgId}-arrow)`}
              />
            ))}
            {layout.nodes.map((node) => (
              <g
                key={node.taskId}
                className={cx('run-dag-node', node.status, node.critical && 'critical')}
                transform={`translate(${node.x} ${node.y})`}
                data-task-id={node.taskId}
              >
                <rect width={node.width} height={node.height} rx="8" />
                <text x="10" y="20" className="run-dag-node-name">{truncate(node.name)}</text>
                <text x="10" y="38" className="run-dag-node-meta">
                  {describeRunStatus(node.status).label} · {formatRunDuration(node.durationMs)}{node.critical ? ' · 关键' : ''}
                </text>
              </g>
            ))}
          </svg>
        </div>
      )}

      {nodes.length > 0 && (
        <div className="run-dag-table-scroll">
          <table className="run-dag-table">
            <caption>任务 DAG 等价表格：层级、依赖、状态、耗时、尝试、关键路径与输入输出</caption>
            <thead>
              <tr>
                <th scope="col">任务</th>
                <th scope="col">层级</th>
                <th scope="col">依赖</th>
                <th scope="col">状态</th>
                <th scope="col">时间</th>
                <th scope="col">耗时</th>
                <th scope="col">尝试</th>
                <th scope="col">关键路径</th>
                <th scope="col">输入 → 输出</th>
                <th scope="col">说明</th>
              </tr>
            </thead>
            <tbody>
              {nodes.map((node) => {
                const task = taskDetail(tasks, node.taskId);
                const note = task?.skipReason?.trim()
                  || (task?.failureLog?.length ? `失败日志 ${task.failureLog.length} 行` : '');
                return (
                  <tr key={node.taskId} className={cx(node.critical && 'critical')}>
                    <th scope="row"><span>{node.name}</span><code>{node.taskId}</code></th>
                    <td>{levelLabel(node)}</td>
                    <td>{node.dependsOn?.length ? node.dependsOn.join('、') : '无'}</td>
                    <td>{describeRunStatus(node.status).label}</td>
                    <td>{task
                      ? `${formatRunTimestamp(task.startedAt)} → ${task.finishedAt ? formatRunTimestamp(task.finishedAt) : task.status === 'running' ? '未结束' : '未开始'}`
                      : '未记录'}</td>
                    <td>{formatRunDuration(node.durationMs)}</td>
                    <td>{task ? `${task.attempt} 次` : '未记录'}</td>
                    <td>{node.critical ? '是' : '否'}</td>
                    <td className="run-dag-io">
                      {task
                        ? <><code>{task.input?.trim() || '未记录'}</code><span aria-hidden="true"> → </span><code>{task.output?.trim() || '未记录'}</code></>
                        : '未记录'}
                    </td>
                    <td>{note || '—'}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {(dag?.missingDependencies?.length ?? 0) > 0 && dag && (
        <div className="run-dag-gaps" role="note">
          <strong>缺失依赖</strong>
          <ul>
            {dag.missingDependencies.map((gap) => (
              <li key={`${gap.taskId}-${gap.missingDependency}`}>
                任务 <code>{gap.taskId}</code> 依赖的 <code>{gap.missingDependency}</code> 不在任务实例中
              </li>
            ))}
          </ul>
        </div>
      )}

      <ul className="run-dag-levels" aria-label="DAG 层级">
        {levels.map((level) => (
          <li key={`level-${level.level}`}>
            <span>{level.level >= 0 ? `第 ${level.level + 1} 层` : '层级未知'}</span>
            <strong>{level.tasks.length} 个任务</strong>
            <small>{level.tasks.map((task) => task.name).join('、')}</small>
          </li>
        ))}
      </ul>
    </section>
  );
}

export default RunDag;
