import { useRef } from 'react';
import { cx } from '../utils';

export interface TabItem {
  id: string;
  label: string;
  /** 可选计数或状态提示，显示为标签后的次要文本。 */
  hint?: string;
}

export interface TabsProps {
  items: readonly TabItem[];
  activeId: string;
  onChange: (id: string) => void;
  /** tablist 的可访问名称。 */
  label: string;
  /** 生成稳定 DOM id 的前缀，同一页面内必须唯一。 */
  idBase: string;
  className?: string;
}

export function tabId(idBase: string, id: string): string {
  return `${idBase}-tab-${id}`;
}

export function tabPanelId(idBase: string, id: string): string {
  return `${idBase}-panel-${id}`;
}

/**
 * 键盘移动规则：←/→ 循环切换，Home/End 跳到首尾。
 * 返回目标索引；非导航键返回 null，避免吞掉其他按键。
 */
export function resolveTabKey(items: readonly TabItem[], currentIndex: number, key: string): number | null {
  if (!items.length) return null;
  const current = Math.min(Math.max(currentIndex, 0), items.length - 1);
  switch (key) {
    case 'ArrowRight':
      return (current + 1) % items.length;
    case 'ArrowLeft':
      return (current - 1 + items.length) % items.length;
    case 'Home':
      return 0;
    case 'End':
      return items.length - 1;
    default:
      return null;
  }
}

/** 可访问标签页原语：role=tablist/tab、aria-selected、aria-controls 与 roving tabindex。 */
export function Tabs({ items, activeId, onChange, label, idBase, className }: TabsProps) {
  const buttons = useRef<Record<string, HTMLButtonElement | null>>({});
  const activeIndex = Math.max(0, items.findIndex((item) => item.id === activeId));
  // 无效 activeId 时仍让首个标签可被键盘聚焦，避免整个 tablist 退出 Tab 顺序。
  const focusableId = items.some((item) => item.id === activeId) ? activeId : items[0]?.id;
  const move = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    const next = resolveTabKey(items, activeIndex, event.key);
    if (next === null) return;
    event.preventDefault();
    const target = items[next];
    onChange(target.id);
    buttons.current[target.id]?.focus();
  };
  return (
    <div className={cx('tab-list', className)} role="tablist" aria-label={label} aria-orientation="horizontal">
      {items.map((item) => {
        const selected = item.id === activeId;
        return (
          <button
            key={item.id}
            ref={(element) => { buttons.current[item.id] = element; }}
            type="button"
            role="tab"
            id={tabId(idBase, item.id)}
            aria-controls={tabPanelId(idBase, item.id)}
            aria-selected={selected}
            tabIndex={item.id === focusableId ? 0 : -1}
            className={cx('tab-button', selected && 'active')}
            onClick={() => onChange(item.id)}
            onKeyDown={move}
          >
            <span>{item.label}</span>
            {item.hint && <small>{item.hint}</small>}
          </button>
        );
      })}
    </div>
  );
}

export function TabPanel({ idBase, id, active, className, children }: {
  idBase: string;
  id: string;
  active: boolean;
  className?: string;
  children?: React.ReactNode;
}) {
  return (
    <div
      role="tabpanel"
      id={tabPanelId(idBase, id)}
      aria-labelledby={tabId(idBase, id)}
      hidden={!active}
      tabIndex={0}
      className={cx('tab-panel', className)}
    >
      {children}
    </div>
  );
}
