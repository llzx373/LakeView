import { AlertTriangle, BookOpen, CheckCircle2, CircleDashed, Clock3, ListChecks, ShieldCheck, UserCheck, Users } from 'lucide-react';
import type { DataState, IncidentDetail, IncidentEvidenceLink } from '../../types';
import { cx } from '../../utils';
import {
  ACK_LOCAL_NOTICE,
  describeEvidenceConfidence,
  describeEvidenceKind,
  describeIncidentAck,
  describeIncidentAckStatus,
  describeIncidentMTTR,
  describeIncidentSeverity,
  describeIncidentStatus,
  describeRecurrence,
  describeTimelineEvent,
  formatIncidentTime,
  groupIncidentEvidenceLinks,
} from '../../incidentCenter';
import { EvidenceBadge, EvidenceDetail, DataStatePanel } from '../Evidence';

export interface IncidentDetailPanelProps {
  detail: IncidentDetail | null;
  state: DataState;
  reason: string;
  onRequestAck: () => void;
}

/**
 * 事故详情（路线图 5.3.5）：时间线（发现 → 告警通知 → Ack → 处理 → 缓解 → 恢复 → 复盘）、
 * 影响面、关联证据（区分已关联证据与仅同时段）、Runbook、根因、行动项、复发与 MTTR。
 *
 * 时间线使用有序列表 `<ol>`，屏幕阅读器按发生顺序朗读；每个节点都带执行人与证据。
 * Ack 按钮只在事故未解决且尚未 Ack 时出现，且标注「本地登记 · 未同步外部告警系统」。
 */
export function IncidentDetailPanel({ detail, state, reason, onRequestAck }: IncidentDetailPanelProps) {
  if (state !== 'collected' || !detail) {
    return (
      <section className="panel incidents-block" aria-label="事故详情">
        <h2>事故详情</h2>
        <DataStatePanel state={state} title="事故详情" reason={reason || '尚未选择事故'} />
      </section>
    );
  }
  const incident = detail.incident;
  const severity = describeIncidentSeverity(incident.severity);
  const status = describeIncidentStatus(incident.status);
  const ack = describeIncidentAck(incident.ack);
  const ackStatus = describeIncidentAckStatus(incident.ack?.status);
  const recurrence = describeRecurrence(detail.recurrence);
  const evidence = groupIncidentEvidenceLinks(detail.evidenceLinks);
  const canAck = incident.status !== 'resolved' && !incident.ack?.acknowledged;

  return (
    <section className="panel incidents-block incidents-detail" aria-label={`事故详情：${incident.title}`}>
      <header className="incidents-detail-head">
        <div>
          <span className="incidents-detail-eyebrow">INCIDENT · {incident.id}</span>
          <h2>{incident.title}</h2>
          <p>{incident.owner || '未登记 Owner'} · 发现 {formatIncidentTime(incident.detectedAt)} · {incident.resolvedAt ? `解决 ${formatIncidentTime(incident.resolvedAt)}` : '尚未解决'}</p>
        </div>
        <div className="incidents-detail-badges">
          <span className={cx('incidents-chip', severity.tone)}>{severity.label}</span>
          <span className={cx('incidents-chip', status.tone)}>{status.label}</span>
          <span className={cx('incidents-chip', ackStatus.tone)}>{ackStatus.label}</span>
        </div>
      </header>

      <dl className="incidents-detail-facts">
        <div><dt>状态机</dt><dd>{status.label}</dd><small>{status.hint}</small></div>
        <div><dt>MTTR</dt><dd>{describeIncidentMTTR(incident, detail.mttr)}</dd><small>{detail.mttr?.formula || '仅已解决事故计算 MTTR'}</small></div>
        <div><dt>复发</dt><dd className={recurrence.count > 1 ? 'incidents-recurrence warning' : undefined}>{recurrence.text}</dd><small>{detail.recurrence?.note || '没有复发说明'}</small></div>
        <div><dt>影响面</dt><dd>{incident.affectedAssetCount} 个资产 · {incident.affectedProductCount} 个数据产品 · {incident.affectedConsumerCount} 个消费者</dd><small>{detail.impact?.note || '未登记影响面说明'}</small></div>
        <div><dt>Ack</dt><dd>{ack.text}</dd><small>{incident.ack?.syncNote || '没有 Ack 记录'}</small></div>
        <div>
          <dt>关联证据</dt>
          <dd>{evidence.confirmedCount} 项已关联证据 · {evidence.temporalCount} 项仅同时段</dd>
          <small>两类关联都不构成因果证明</small>
        </div>
      </dl>

      <section className="incidents-ack-block" aria-label="事故 Ack">
        <div>
          <h3><UserCheck size={15} aria-hidden="true" />Ack 确认</h3>
          <p>{ack.text}</p>
          <p className="incidents-ack-boundary">
            <ShieldCheck size={13} aria-hidden="true" />
            {detail.ackBoundary || 'Ack 是本步骤唯一允许的状态变更，且只在本地控制面登记。'}
          </p>
        </div>
        {canAck ? (
          <button type="button" className="secondary-action incidents-ack-button" onClick={onRequestAck}>
            <UserCheck size={14} aria-hidden="true" />登记本地 Ack
            <small>本地登记 · 未同步外部告警系统</small>
          </button>
        ) : (
          <p className="incidents-ack-done" role="note">
            <CheckCircle2 size={14} aria-hidden="true" />
            {incident.status === 'resolved' ? '事故已解决：不再允许 Ack（重复或事后确认都需要新的证据记录）。' : `已 Ack：${incident.ack?.by || '操作人未记录'}，重复 Ack 会被拒绝。`}
          </p>
        )}
      </section>

      <section className="incidents-timeline-section" aria-label="事故时间线">
        <h3><Clock3 size={15} aria-hidden="true" />时间线</h3>
        <ol className="incidents-timeline" role="list">
          {(detail.timeline ?? []).map((event) => {
            const view = describeTimelineEvent(event);
            return (
              <li key={`${event.stage}-${view.timeText}`} className={cx('incidents-timeline-item', view.state)}>
                <span className="incidents-timeline-marker" aria-hidden="true">{view.state === 'done' ? <CheckCircle2 size={13} /> : <CircleDashed size={13} />}</span>
                <div className="incidents-timeline-body">
                  <div className="incidents-timeline-title">
                    <strong>{view.label}</strong>
                    <span className={cx('incidents-chip', view.state === 'done' ? 'positive' : view.state === 'current' ? 'warning' : 'neutral')}>
                      {view.state === 'done' ? '已完成' : view.state === 'current' ? '进行中' : '未开始'}
                    </span>
                  </div>
                  <p>{event.detail || '没有登记说明'}</p>
                  <small>执行人：{view.actorText} · 时间：{view.timeText}</small>
                  <EvidenceBadge evidence={event.evidence} />
                  <EvidenceDetail evidence={event.evidence} summary="节点证据" />
                </div>
              </li>
            );
          })}
        </ol>
      </section>

      <section className="incidents-impact-section" aria-label="影响面">
        <h3><Users size={15} aria-hidden="true" />影响面</h3>
        <div className="incidents-impact-grid">
          <div>
            <h4>影响资产</h4>
            {detail.impact?.assets?.length ? (
              <ul>{detail.impact.assets.map((asset) => <li key={asset.id}><strong>{asset.name}</strong><small>{asset.namespace} · {asset.note}</small></li>)}</ul>
            ) : <p className="incidents-missing">没有登记受影响资产</p>}
          </div>
          <div>
            <h4>影响数据产品</h4>
            {detail.impact?.dataProducts?.length ? (
              <ul>{detail.impact.dataProducts.map((product) => <li key={product.id}><strong>{product.businessName}</strong><small>{product.owner} · {product.reason}</small></li>)}</ul>
            ) : <p className="incidents-missing">没有登记受影响数据产品</p>}
          </div>
          <div>
            <h4>影响消费者（{detail.impact?.consumerCount ?? 0}）</h4>
            {detail.impact?.consumers?.length ? (
              <ul>{detail.impact.consumers.map((consumer) => <li key={consumer.id}><strong>{consumer.name}</strong><small>{consumer.kind} · {consumer.impact}</small></li>)}</ul>
            ) : <p className="incidents-missing">没有登记消费者</p>}
          </div>
        </div>
        {detail.impact ? (
          <div className="incidents-card-foot">
            <EvidenceBadge evidence={detail.impact.evidence} />
            <EvidenceDetail evidence={detail.impact.evidence} summary="影响面证据" />
          </div>
        ) : null}
      </section>

      <section className="incidents-evidence-section" aria-label="关联证据">
        <h3><ListChecks size={15} aria-hidden="true" />关联证据与因果置信度</h3>
        <p className="incidents-inline-note" role="note">
          <AlertTriangle size={14} aria-hidden="true" />
          {detail.evidenceBoundary || '「已关联证据」表示存在可核对的对象级引用；「仅同时段、未证实因果」只表示时间窗口重合。'}
        </p>
        <div className="incidents-evidence-groups">
          <EvidenceGroup title={evidence.confirmed.label} note={evidence.confirmed.note} tone="positive" links={evidence.confirmed.items} />
          <EvidenceGroup title={evidence.temporal.label} note={evidence.temporal.note} tone="warning" links={evidence.temporal.items} />
        </div>
      </section>

      <section className="incidents-runbook-section" aria-label="Runbook">
        <h3><BookOpen size={15} aria-hidden="true" />Runbook</h3>
        <p className="incidents-runbook-head">
          <strong>{detail.runbook?.title || '未登记 Runbook'}</strong>
          {detail.runbook?.url ? <a href={detail.runbook.url} target="_blank" rel="noreferrer">{detail.runbook.url}</a> : <span className="incidents-missing">链接未登记</span>}
        </p>
        {detail.runbook?.steps?.length ? (
          <ol className="incidents-runbook-steps" role="list">
            {detail.runbook.steps.map((step) => (
              <li key={`${step.order}-${step.title}`}>
                <span className="incidents-step-order">{step.order}</span>
                <div><strong>{step.title}</strong><p>{step.detail}</p><small>{step.executed ? '已执行' : '未执行 · 仅步骤清单'} · {step.note}</small></div>
              </li>
            ))}
          </ol>
        ) : <DataStatePanel state="not-collected" title="Runbook 步骤" reason="该事故没有登记 Runbook 步骤" />}
        <p className="incidents-inline-note" role="note">{detail.runbook?.note || 'Runbook 只提供步骤清单，不提供一键执行。'}</p>
        {detail.runbook ? (
          <div className="incidents-card-foot">
            <EvidenceBadge evidence={detail.runbook.evidence} />
            <EvidenceDetail evidence={detail.runbook.evidence} summary="Runbook 证据" />
          </div>
        ) : null}
      </section>

      <section className="incidents-rootcause-section" aria-label="根因与行动项">
        <h3>根因</h3>
        <p className="incidents-rootcause">{detail.rootCause || '没有登记根因（演示推断也必须有文字）'}</p>
        <h3>后续行动项</h3>
        {detail.actionItems?.length ? (
          <div className="incidents-table-scroll">
            <table className="incidents-table incidents-action-table">
              <caption>后续行动项：描述、Owner、截止时间与状态；所有行动项都不会在本页执行</caption>
              <thead>
                <tr><th scope="col">行动</th><th scope="col">Owner</th><th scope="col">截止时间</th><th scope="col">状态</th></tr>
              </thead>
              <tbody>
                {detail.actionItems.map((action) => (
                  <tr key={action.id}>
                    <th scope="row"><strong>{action.description}</strong><small>{action.note}</small></th>
                    <td data-label="Owner">{action.owner || '未登记 Owner'}</td>
                    <td data-label="截止时间">{formatIncidentTime(action.dueAt)}</td>
                    <td data-label="状态">
                      <span className={cx('incidents-chip', action.status === 'done' ? 'positive' : action.status === 'in-progress' ? 'warning' : 'pending')}>{action.statusLabel || action.status}</span>
                      <small>{action.executed ? '已执行' : '未执行'}</small>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <DataStatePanel state="empty" title="行动项" reason="该事故没有登记后续行动项" />}
        <p className="incidents-inline-note" role="note">{detail.actionBoundary || '行动项只登记不执行：本步骤不执行修复、回滚、重放或扩容。'}</p>
      </section>

      <section className="incidents-mttr-section" aria-label="MTTR 与复发统计">
        <div>
          <h3>MTTR</h3>
          <p className="incidents-mttr-value">{describeIncidentMTTR(incident, detail.mttr)}</p>
          <p className="incidents-mttr-formula">{detail.mttr?.formula}</p>
          <p className="incidents-mttr-note">{detail.mttr?.note}</p>
          {detail.mttr ? (
            <div className="incidents-card-foot">
              <EvidenceBadge evidence={detail.mttr.evidence} />
              <EvidenceDetail evidence={detail.mttr.evidence} summary="MTTR 证据" />
            </div>
          ) : null}
        </div>
        <div>
          <h3>复发统计</h3>
          <p className={cx('incidents-mttr-value', recurrence.count > 1 && 'warning')}>{recurrence.text}</p>
          <p className="incidents-mttr-note">{detail.recurrence?.note}</p>
          {detail.recurrence ? (
            <div className="incidents-card-foot">
              <EvidenceBadge evidence={detail.recurrence.evidence} />
              <EvidenceDetail evidence={detail.recurrence.evidence} summary="复发统计证据" />
            </div>
          ) : null}
        </div>
      </section>

      <footer className="incidents-detail-foot">
        <p className="incidents-ack-boundary"><ShieldCheck size={13} aria-hidden="true" />{ACK_LOCAL_NOTICE}：本页只有 Ack 会在本地控制面登记，其它动作一律不实现。</p>
        <EvidenceBadge evidence={detail.evidence} compact={false} />
        <EvidenceDetail evidence={detail.evidence} summary="事故证据" />
      </footer>
    </section>
  );
}

function EvidenceGroup({ title, note, tone, links }: { title: string; note: string; tone: 'positive' | 'warning'; links: IncidentEvidenceLink[] }) {
  return (
    <div className={cx('incidents-evidence-group', tone)} aria-label={title}>
      <header>
        <h4>{title}（{links.length}）</h4>
        <p>{note}</p>
      </header>
      {links.length === 0 ? (
        <p className="incidents-missing">这一类没有关联记录：空组表示没有该证据，而不是未采集。</p>
      ) : (
        <ul>
          {links.map((link) => {
            const confidence = describeEvidenceConfidence(link.confidence);
            return (
              <li key={link.id}>
                <div className="incidents-evidence-title">
                  <span className={cx('incidents-chip', 'neutral')}>{describeEvidenceKind(link.kind)}</span>
                  <strong>{link.title}</strong>
                  <span className={cx('incidents-chip', confidence.tone)}>{confidence.label}</span>
                </div>
                <p>{link.detail}</p>
                <small>对象引用 <code>{link.refId || '未登记'}</code> · 时间 {formatIncidentTime(link.at)}</small>
                <small>{confidence.note}</small>
                <EvidenceBadge evidence={link.evidence} />
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

export default IncidentDetailPanel;
