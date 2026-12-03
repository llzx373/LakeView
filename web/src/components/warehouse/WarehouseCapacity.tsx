import { useCallback, useMemo, useRef, useState } from 'react';
import { Layers3, RefreshCw, Server, ShieldCheck } from 'lucide-react';
import type { ResourceTimeline, WarehouseDetail, WarehouseSummary } from '../../types';
import { useResource } from '../../useResource';
import {
  describeLastActivity,
  describeQueueConcurrency,
  describeWarehouseSpec,
  formatWarehouseDuration,
  formatWarehouseNumber,
  formatWarehouseTimestamp,
  warehouseStatusLabel,
  warehouseStatusTone,
} from '../../warehouseCapacity';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';
import { WarehouseDetailPanels, WarehouseHero } from './WarehousePanels';
import { TIMELINE_RANGES, WarehouseTimelinePanel, type TimelineRangeId } from './WarehouseTimeline';

function timelineUrl(id: string, range: TimelineRangeId, anchor: number): string {
  const hours = TIMELINE_RANGES.find((item) => item.id === range)?.hours ?? 24;
  const search = new URLSearchParams({
    from: new Date(anchor - hours * 3_600_000).toISOString(),
    to: new Date(anchor).toISOString(),
  });
  return `/api/v1/warehouses/${encodeURIComponent(id)}/timeline?${search.toString()}`;
}

function WarehouseRoster({ items, activeId, onSelect }: {
  items: WarehouseSummary[];
  activeId: string | null;
  onSelect: (id: string) => void;
}) {
  const buttons = useRef<Record<string, HTMLButtonElement | null>>({});
  const selectAt = useCallback((index: number) => {
    if (!items.length) return;
    const bounded = (index + items.length) % items.length;
    const next = items[bounded]?.id;
    if (!next) return;
    onSelect(next);
    buttons.current[next]?.focus();
  }, [items, onSelect]);
  const currentIndex = Math.max(0, items.findIndex((item) => item.id === activeId));
  const activeWarehouse = items.find((item) => item.id === activeId) ?? null;
  return (
    <section className="panel warehouse-roster" aria-label="Warehouse 列表">
      <header className="warehouse-roster-head">
        <div>
          <span>WAREHOUSE ROSTER</span>
          <h2>Warehouse 列表</h2>
          <p>选中一个 Warehouse 查看 Auto-scale、Slot、资源联合分析、对象存储、容量三分与容量建议。</p>
        </div>
        <small>键盘：Tab 聚焦行内按钮，↑ / ↓ 切换 Warehouse，Home / End 跳到首尾。</small>
      </header>
      <div className="warehouse-table-scroll">
        <table className="warehouse-table warehouse-roster-table" aria-label="Warehouse 列表（规格、Owner、环境、状态、排队与并发）">
          <thead>
            <tr>
              <th scope="col">Warehouse</th>
              <th scope="col">规格</th>
              <th scope="col">Owner / 环境</th>
              <th scope="col">状态</th>
              <th scope="col">运行 / 排队</th>
              <th scope="col">最大并发</th>
              <th scope="col">平均排队</th>
              <th scope="col">最近活动</th>
            </tr>
          </thead>
          <tbody>
            {items.map((warehouse) => {
              const active = warehouse.id === activeId;
              const queue = describeQueueConcurrency(warehouse);
              const tone = warehouseStatusTone(warehouse.status);
              return (
                <tr key={warehouse.id} className={cx(active && 'is-selected')} aria-current={active ? 'true' : undefined}>
                  <th scope="row">
                    <button
                      type="button"
                      ref={(element) => { buttons.current[warehouse.id] = element; }}
                      className={cx('warehouse-select', active && 'active')}
                      aria-pressed={active}
                      aria-label={`选择 Warehouse ${warehouse.name}`}
                      onClick={() => onSelect(warehouse.id)}
                      onKeyDown={(event) => {
                        if (event.key === 'ArrowDown' || event.key === 'ArrowRight') {
                          event.preventDefault();
                          selectAt(currentIndex + 1);
                        } else if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') {
                          event.preventDefault();
                          selectAt(currentIndex - 1);
                        } else if (event.key === 'Home') {
                          event.preventDefault();
                          selectAt(0);
                        } else if (event.key === 'End') {
                          event.preventDefault();
                          selectAt(items.length - 1);
                        }
                      }}
                    >
                      <strong>{warehouse.name}</strong>
                      <small>{warehouse.id}</small>
                    </button>
                  </th>
                  <td>{describeWarehouseSpec(warehouse)}</td>
                  <td>{warehouse.owner}<small>{warehouse.environment}</small></td>
                  <td><span className={cx('warehouse-status-pill', tone)}>{warehouseStatusLabel(warehouse.status)}</span></td>
                  <td>
                    {formatWarehouseNumber(warehouse.runningQueries)} / {formatWarehouseNumber(warehouse.queuedQueries)}
                    {queue.queueing && <small className="warehouse-queueing">存在排队</small>}
                  </td>
                  <td>{formatWarehouseNumber(warehouse.maxConcurrency)}</td>
                  <td>{formatWarehouseDuration(warehouse.averageQueueMs)}</td>
                  <td>{formatWarehouseTimestamp(warehouse.lastActivityAt)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {activeWarehouse && (
        <p className="warehouse-note">
          已选中 {activeWarehouse.name} · {describeLastActivity(activeWarehouse)}
        </p>
      )}
    </section>
  );
}

/**
 * Warehouse 与容量页签（步骤 15 / 路线图 5.2.4）。
 *
 * 数据全部来自按需 GET（/warehouses、/warehouses/{id}、/warehouses/{id}/timeline），
 * 不读取 SSE 快照，也不把演示数据标成 runtime：
 *  - 列表给出规格、Owner、环境、状态、运行 / 排队、最大并发与平均排队；
 *  - 详情按区块展示，未采集的区块统一用 DataStatePanel 说明原因；
 *  - 容量建议只展示「仅建议、未执行」；时间线区分演示 / 会话采样 / 持久历史来源。
 */
export function WarehouseCapacity() {
  const [anchor] = useState(() => Date.now());
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [range, setRange] = useState<TimelineRangeId>('24h');
  const list = useResource<WarehouseSummary>('/api/v1/warehouses');
  const summaries = useMemo(() => list.data ?? [], [list.data]);
  const activeId = useMemo(() => {
    const requested = selectedId?.trim();
    if (requested && summaries.some((item) => item.id === requested)) return requested;
    return summaries[0]?.id ?? null;
  }, [selectedId, summaries]);
  const detail = useResource<WarehouseDetail>(activeId ? `/api/v1/warehouses/${encodeURIComponent(activeId)}` : null, { shape: 'record' });
  const timeline = useResource<ResourceTimeline>(activeId ? timelineUrl(activeId, range, anchor) : null, { shape: 'record' });

  const refresh = useCallback(() => {
    void list.reload();
    void detail.reload();
    void timeline.reload();
  }, [list.reload, detail.reload, timeline.reload]);

  const selectWarehouse = useCallback((id: string) => setSelectedId(id), []);

  return (
    <div className="warehouse-capacity" aria-label="Warehouse 与容量">
      <section className="panel warehouse-intro" aria-label="Warehouse 容量概览">
        <div className="warehouse-intro-copy">
          <span>WAREHOUSE CAPACITY</span>
          <h2>Warehouse、工作负载与容量</h2>
          <p>按 Warehouse 查看并发、排队、Auto-scale、Slot、资源联合分析、对象存储、容量三分与工作负载组配额。</p>
          <p className="warehouse-note">
            <ShieldCheck size={13} aria-hidden="true" />
            所有数值来自内置仓库容量演示数据，不是实时遥测；容量建议只生成建议，未执行任何扩缩容或规格调整。
          </p>
        </div>
        <div className="warehouse-intro-meta">
          <span className="warehouse-demo-chip"><Layers3 size={13} aria-hidden="true" />演示数据 · 非实时</span>
          <EvidenceBadge evidence={list.evidence} compact={false} />
          <EvidenceDetail evidence={list.evidence} summary="Warehouse 列表证据" />
          <button type="button" className="secondary-action" onClick={refresh}>
            <RefreshCw size={14} aria-hidden="true" />刷新 Warehouse 数据
          </button>
        </div>
      </section>

      {list.state !== 'collected' ? (
        <section className="panel warehouse-block">
          <h2>Warehouse 列表</h2>
          <DataStatePanel state={list.state} reason={list.reason} title="Warehouse 列表" />
        </section>
      ) : summaries.length === 0 ? (
        <section className="panel warehouse-block">
          <h2>Warehouse 列表</h2>
          <DataStatePanel state="empty" reason={list.reason || '当前演示域没有 Warehouse'} title="Warehouse 列表" />
        </section>
      ) : (
        <>
          <WarehouseRoster items={summaries} activeId={activeId} onSelect={selectWarehouse} />
          {detail.state !== 'collected' || !detail.record ? (
            <section className="panel warehouse-block">
              <h2>Warehouse 详情</h2>
              <DataStatePanel state={detail.state} reason={detail.reason} title="Warehouse 详情" />
            </section>
          ) : (
            <>
              <WarehouseHero detail={detail.record} />
              <WarehouseDetailPanels detail={detail.record} />
              <WarehouseTimelinePanel
                timeline={timeline.record}
                state={timeline.state}
                reason={timeline.reason}
                evidence={timeline.evidence}
                range={range}
                onRangeChange={setRange}
              />
            </>
          )}
        </>
      )}

      <section className="warehouse-disclosure" role="note" aria-label="Warehouse 数据边界">
        <Server size={15} aria-hidden="true" />
        <div>
          <strong>演示数据边界</strong>
          <p>配置容量、已用容量与可用容量始终分三行展示；资源利用率同时给出绝对量；Slot 保留四个原始值；容量建议一律「仅建议、未执行」。</p>
          <small>来源：内置仓库容量演示数据（origin=demo，observedAt 为空，isEstimate=true）</small>
        </div>
      </section>
    </div>
  );
}

export default WarehouseCapacity;
