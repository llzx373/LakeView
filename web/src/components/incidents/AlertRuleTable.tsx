import type { AlertRule, DataState, EvidenceMeta } from '../../types';
import { cx } from '../../utils';
import {
  describeAlertDelivery,
  describeAlertSeverity,
  describeAlertStatus,
  describeNotificationChannel,
  describeNotificationState,
  describeSuppressions,
  formatIncidentTime,
  summarizeAlertNotifications,
} from '../../incidentCenter';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

export interface AlertRuleTableProps {
  items: AlertRule[];
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
}

/**
 * 告警规则表（路线图 5.3.5）：规则名、条件、阈值、持续时间、级别、状态、
 * 分组、抑制关系与通知送达。
 *
 * 未配置的渠道必须显式写成「渠道未配置」；通知失败必须带失败原因；
 * fired / silenced / pending 三种状态与通知送达是两件事，不能互相冒充。
 */
export function AlertRuleTable({ items, state, reason, evidence }: AlertRuleTableProps) {
  if (state !== 'collected' || items.length === 0) {
    return (
      <section className="panel incidents-block" aria-label="告警规则">
        <header className="incidents-block-head"><h2>告警规则与通知送达</h2>{evidence ? <EvidenceBadge evidence={evidence} /> : null}</header>
        <DataStatePanel state={state} title="告警规则" reason={reason || '没有采集到任何告警规则'} />
      </section>
    );
  }
  const counts = items.reduce(
    (accumulator, rule) => {
      accumulator[rule.status] = (accumulator[rule.status] ?? 0) + 1;
      const summary = summarizeAlertNotifications(rule.notifications);
      if (summary.hasFailure) accumulator.failedDelivery += 1;
      if (summary.notConfigured > 0) accumulator.notConfigured += 1;
      return accumulator;
    },
    { firing: 0, pending: 0, resolved: 0, silenced: 0, failedDelivery: 0, notConfigured: 0 } as Record<string, number>,
  );
  return (
    <section className="panel incidents-block" aria-label="告警规则">
      <header className="incidents-block-head">
        <div>
          <h2>告警规则与通知送达</h2>
          <p>
            触发 {counts.firing} · 等待持续 {counts.pending} · 已抑制 {counts.silenced} · 已恢复 {counts.resolved}
            {' · '}通知失败 {counts.failedDelivery} · 含未配置渠道 {counts.notConfigured}
          </p>
        </div>
        {evidence ? (
          <div className="incidents-block-evidence">
            <EvidenceBadge evidence={evidence} compact={false} />
            <EvidenceDetail evidence={evidence} summary="告警规则证据" />
          </div>
        ) : null}
      </header>
      <div className="incidents-table-scroll">
        <table className="incidents-table incidents-alert-table">
          <caption>告警规则：条件、阈值、持续时间、分组、抑制关系与通知送达状态（演示数据）</caption>
          <thead>
            <tr>
              <th scope="col">规则</th>
              <th scope="col">条件 / 阈值</th>
              <th scope="col">持续时间</th>
              <th scope="col">级别</th>
              <th scope="col">状态</th>
              <th scope="col">抑制关系</th>
              <th scope="col">通知渠道与送达</th>
            </tr>
          </thead>
          <tbody>
            {items.map((rule) => {
              const status = describeAlertStatus(rule.status);
              const severity = describeAlertSeverity(rule.severity);
              const suppressions = describeSuppressions(rule);
              return (
                <tr key={rule.id} className={cx('incidents-alert-row', status.status)}>
                  <th scope="row">
                    <strong>{rule.name}</strong>
                    <small><code>{rule.id}</code></small>
                    <small className="incidents-grouping">分组：{rule.groupingKeys?.length ? rule.groupingKeys.join(' · ') : '未登记'}</small>
                    <small>关联 SLI：{rule.sliIds?.length ? rule.sliIds.join(' · ') : '未登记'}</small>
                  </th>
                  <td>
                    <code className="incidents-condition">{rule.condition}</code>
                    <small>阈值 {rule.threshold || '未登记'}</small>
                  </td>
                  <td>
                    <span>{rule.for || '未登记'}</span>
                    <small>{rule.forSeconds > 0 ? `${rule.forSeconds} 秒` : '未登记秒数'}</small>
                    {rule.pendingSince ? <small>等待开始 {formatOptionalTime(rule.pendingSince)}</small> : null}
                    {rule.lastFiredAt ? <small>最近触发 {formatOptionalTime(rule.lastFiredAt)}</small> : null}
                  </td>
                  <td><span className={cx('incidents-chip', severity.tone)}>{severity.label}</span></td>
                  <td>
                    <span className={cx('incidents-chip', status.tone)}>{status.label}</span>
                    <small>{status.hint}</small>
                  </td>
                  <td>
                    {rule.silencedBy?.length ? <small className="incidents-suppression">被抑制：<br />{suppressions.silencedByText}</small> : <small>{suppressions.silencedByText}</small>}
                    {rule.suppresses?.length ? <small className="incidents-suppression">抑制下游：<br />{suppressions.suppressesText}</small> : null}
                  </td>
                  <td>
                    <ul className="incidents-notifications">
                      {(rule.notifications ?? []).map((notification) => {
                        const view = describeNotificationState(notification);
                        const configured = notification.channelConfigured !== false && view.state !== 'not-configured';
                        return (
                          <li key={notification.id} className={cx('incidents-notification', view.tone)}>
                            <span className="incidents-notification-channel">{describeNotificationChannel(notification.channel)}</span>
                            <span className={cx('incidents-chip', configured ? view.tone : 'pending')}>{view.label}</span>
                            {view.state === 'failed' ? (
                              <small className="incidents-failure-reason">
                                失败原因：{notification.failureReason || view.note}（尝试 {notification.attempts} 次）
                              </small>
                            ) : (
                              <small>{view.note}</small>
                            )}
                            {notification.deliveredAt ? <small>送达时间 {formatOptionalTime(notification.deliveredAt)}</small> : null}
                          </li>
                        );
                      })}
                      {(!rule.notifications || rule.notifications.length === 0) ? <li><small>没有登记通知渠道</small></li> : null}
                    </ul>
                    <small className="incidents-delivery-summary">汇总：{describeAlertDelivery(rule)}</small>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <p className="incidents-inline-note" role="note">
        告警状态与通知送达是两件事：触发中不代表已通知成功，被抑制也不代表问题消失；未配置渠道永远显示为「渠道未配置」。
      </p>
    </section>
  );
}

/** 时间文案：统一使用 incidentCenter 的 UTC 格式化，避免两处口径不一致。 */
function formatOptionalTime(value?: string | null): string {
  return formatIncidentTime(value);
}

export default AlertRuleTable;
