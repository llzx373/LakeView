import { Filter, ListFilter, X } from 'lucide-react';
import type { DataState, EvidenceMeta, IncidentSummary } from '../../types';
import { cx } from '../../utils';
import {
  INCIDENT_SEVERITY_OPTIONS,
  INCIDENT_STATUS_OPTIONS,
  describeIncidentAckStatus,
  describeIncidentAge,
  describeIncidentFilterSummary,
  describeIncidentMTTR,
  describeIncidentSeverity,
  describeIncidentStatus,
  describeRecurrence,
  type IncidentFilters,
  summarizeIncidentBoard,
} from '../../incidentCenter';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

export interface IncidentListProps {
  items: IncidentSummary[];
  total: number;
  filters: IncidentFilters;
  onFiltersChange: (next: IncidentFilters) => void;
  selectedId: string | null;
  onSelect: (id: string) => void;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
}

/**
 * 事故列表（路线图 5.3.5）：级别、标题、Owner、状态、Ack、发现时间、是否解决与 MTTR。
 *
 * 筛选控件全部是原生 select + 清除按钮，键盘可达；筛选只做本地与服务端同一套条件，
 * 空结果用 DataStatePanel 说明原因，而不是把空集合画成「一切正常」。
 */
export function IncidentList({ items, total, filters, onFiltersChange, selectedId, onSelect, state, reason, evidence }: IncidentListProps) {
  const board = summarizeIncidentBoard(items);
  const filtering = Boolean(filters.status || filters.severity);
  return (
    <section className="panel incidents-block" aria-label="事故列表">
      <header className="incidents-block-head">
        <div>
          <h2>事故列表</h2>
          <p>
            {board.total} 起 · 未解决 {board.unresolved} · 待 Ack {board.unacknowledged} · 严重 {board.critical} · 平均 MTTR {board.averageMTTRSeconds === null ? '未采集' : describeIncidentMTTR({ status: 'resolved', mttrSeconds: board.averageMTTRSeconds }, null)}
          </p>
        </div>
        {evidence ? (
          <div className="incidents-block-evidence">
            <EvidenceBadge evidence={evidence} compact={false} />
            <EvidenceDetail evidence={evidence} summary="事故列表证据" />
          </div>
        ) : null}
      </header>

      <div className="incidents-filter-bar" role="group" aria-label="事故筛选">
        <label className="incidents-filter-field">
          <span><ListFilter size={13} aria-hidden="true" />状态</span>
          <select
            value={filters.status ?? ''}
            onChange={(event) => onFiltersChange({ ...filters, status: event.target.value as IncidentFilters['status'] })}
            aria-label="按事故状态筛选"
          >
            <option value="">全部状态</option>
            {INCIDENT_STATUS_OPTIONS.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
          </select>
        </label>
        <label className="incidents-filter-field">
          <span><Filter size={13} aria-hidden="true" />级别</span>
          <select
            value={filters.severity ?? ''}
            onChange={(event) => onFiltersChange({ ...filters, severity: event.target.value as IncidentFilters['severity'] })}
            aria-label="按事故级别筛选"
          >
            <option value="">全部级别</option>
            {INCIDENT_SEVERITY_OPTIONS.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
          </select>
        </label>
        <button
          type="button"
          className="filter-button incidents-filter-clear"
          onClick={() => onFiltersChange({ status: '', severity: '' })}
          disabled={!filtering}
        >
          <X size={13} aria-hidden="true" />清除筛选
        </button>
        <p className="incidents-filter-summary">{describeIncidentFilterSummary(filters, total, items.length)}</p>
      </div>

      {state !== 'collected' ? (
        <DataStatePanel state={state} title="事故列表" reason={reason} />
      ) : items.length === 0 ? (
        <DataStatePanel state="empty" title="事故列表" reason={reason || '当前筛选条件下没有匹配事故：过滤不会伪造记录，请调整状态或级别。'} />
      ) : (
        <div className="incidents-table-scroll">
          <table className="incidents-table incidents-list-table">
            <caption>事故列表：级别、标题、Owner、状态、Ack、发现时间、解决状态与 MTTR（演示数据）</caption>
            <thead>
              <tr>
                <th scope="col">级别</th>
                <th scope="col">标题</th>
                <th scope="col">Owner</th>
                <th scope="col">状态</th>
                <th scope="col">Ack</th>
                <th scope="col">发现时间</th>
                <th scope="col">解决 / MTTR</th>
                <th scope="col">复发</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => {
                const severity = describeIncidentSeverity(item.severity);
                const status = describeIncidentStatus(item.status);
                const ack = describeIncidentAckStatus(item.ack?.status);
                const recurrence = describeRecurrence({ count: item.recurrenceCount, lastOccurredAt: item.lastOccurredAt });
                const selected = item.id === selectedId;
                return (
                  <tr key={item.id} className={cx('incidents-list-row', selected && 'is-selected')}>
                    <td data-label="级别"><span className={cx('incidents-chip', severity.tone)}>{severity.label}</span></td>
                    <th scope="row">
                      <button
                        type="button"
                        className="incidents-row-button"
                        onClick={() => onSelect(item.id)}
                        aria-current={selected ? 'true' : undefined}
                        aria-label={`查看事故 ${item.title}（${severity.label} · ${status.label}）`}
                      >
                        {item.title}
                      </button>
                      <small><code>{item.id}</code></small>
                    </th>
                    <td data-label="Owner">{item.owner || '未登记 Owner'}</td>
                    <td data-label="状态"><span className={cx('incidents-chip', status.tone)}>{status.label}</span></td>
                    <td data-label="Ack">
                      <span className={cx('incidents-chip', item.ack?.acknowledged ? 'positive' : 'critical')}>{ack.label}</span>
                      <small>{item.ack?.acknowledged ? (item.ack.by || '操作人未记录') : '尚未确认'}</small>
                    </td>
                    <td data-label="发现时间">
                      <span>{describeIncidentAge(item.detectedAt)}</span>
                      <small>{item.resolvedAt ? `解决 ${describeIncidentAge(item.resolvedAt)}` : '未解决'}</small>
                    </td>
                    <td data-label="解决 / MTTR">
                      <span className={cx('incidents-chip', item.status === 'resolved' ? 'positive' : 'pending')}>{item.status === 'resolved' ? '已解决' : '未解决'}</span>
                      <small>MTTR {describeIncidentMTTR(item, null)}</small>
                    </td>
                    <td data-label="复发"><small className={recurrence.count > 1 ? 'incidents-recurrence warning' : 'incidents-recurrence'}>{recurrence.text}</small></td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <p className="incidents-inline-note" role="note">
        已解决不等于已确认：已解决事故仍可能没有 Ack 记录；MTTR 只在已解决且时间线自洽时展示时长。
      </p>
    </section>
  );
}

export default IncidentList;
