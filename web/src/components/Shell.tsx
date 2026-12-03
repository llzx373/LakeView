import { useEffect, useRef, useState } from 'react';
import { Bell, Check, ChevronDown, CircleHelp, Command, Moon, Palette, Search, Settings2, ShieldCheck, Sun, X } from 'lucide-react';
import type { EventItem, PageKey } from '../types';
import type { ConnectionState } from '../api';
import { useTheme } from '../theme/ThemeProvider';
import { themeOptions } from '../theme/registry';
import { cx, formatTime } from '../utils';
import { getNavScrollOptions } from '../navigationAccessibility';
import { getPageHref } from '../pageNavigation';

const navItems: Array<{ id: PageKey; label: string; code: string }> = [
  { id: 'overview', label: '全域总览', code: 'OVERVIEW' },
  { id: 'pipelines', label: '数据链路', code: 'PIPELINES' },
  { id: 'federation', label: '连接与联邦', code: 'FEDERATION' },
  { id: 'assets', label: '湖仓资产', code: 'CATALOG' },
  { id: 'infrastructure', label: '计算与存储', code: 'RUNTIME' },
  { id: 'observability', label: '运维观测', code: 'OBSERVE' },
];

export function Brand() {
  return <div className="brand">
    <div className="brand-symbol"><i /><i /><b /></div>
    <div className="brand-wordmark"><strong>Lake<span>View</span></strong><small>LAKEHOUSE INTELLIGENCE</small></div>
  </div>;
}

export function Header({ page, onNavigate, onCommand, connection, events }: { page: PageKey; onNavigate: (page: PageKey) => void; onCommand: () => void; connection: ConnectionState; events: EventItem[] }) {
  const { theme, setTheme, toggleTheme } = useTheme();
  const [now, setNow] = useState(new Date());
  const [notifications, setNotifications] = useState(false);
  const [profile, setProfile] = useState(false);
  const navRef = useRef<HTMLElement>(null);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  useEffect(() => {
    const options = getNavScrollOptions(
      window.matchMedia('(max-width: 760px)').matches,
      window.matchMedia('(prefers-reduced-motion: reduce)').matches,
    );
    if (!options) return;
    const timer = window.setTimeout(() => {
      navRef.current?.querySelector<HTMLElement>('[aria-current="page"]')?.scrollIntoView(options);
    }, 0);
    return () => window.clearTimeout(timer);
  }, [page]);
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      setNotifications(false);
      setProfile(false);
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, []);
  return <header className="app-header">
    <Brand />
    <nav className="main-nav" aria-label="主导航" ref={navRef}>
      {navItems.map((item) => <a key={item.id} href={getPageHref(item.id)} className={cx('nav-item', page === item.id && 'active')} aria-current={page === item.id ? 'page' : undefined} onClick={(event) => { if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return; event.preventDefault(); onNavigate(item.id); }}>
        <span>{item.label}</span><small>{item.code}</small>
      </a>)}
    </nav>
    <div className="header-actions">
      <button className="command-trigger" onClick={onCommand} aria-label="打开全局命令面板"><Search size={15} /><span>搜索资源</span><kbd><Command size={10} /> K</kbd></button>
      <button className="icon-button theme-quick-toggle" onClick={toggleTheme} aria-label={theme === 'helios' ? '切换到 Eclipse 暗夜主题' : '切换到 Helios Glass 日光主题'} title="切换主题">{theme === 'helios' ? <Sun size={17} /> : <Moon size={17} />}</button>
      <div className="header-divider" />
      <div className="header-clock"><strong>{formatTime(now)}</strong><span>UTC+08 · SHANGHAI</span></div>
      <div className="popover-anchor">
        <button className="icon-button notification-button" aria-label="通知" aria-expanded={notifications} aria-controls="notification-popover" onClick={() => { setNotifications(!notifications); setProfile(false); }}><Bell size={18} /><i /></button>
        {notifications && <div className="header-popover notification-popover" id="notification-popover" aria-label="系统通知">
          <div className="popover-title"><strong>系统通知</strong><button onClick={() => setNotifications(false)} aria-label="关闭通知列表"><X size={14} /></button></div>
          {events.slice(0, 3).map((event) => <div className="notification-item" key={event.id}><span className={cx('notification-icon', event.level === 'INFO' && 'success')}><ShieldCheck size={15} /></span><div><strong>{event.title}</strong><p>{event.detail}</p><small>{event.time} · {event.source}</small></div></div>)}
          {!events.length && <div className="notification-item"><span className="notification-icon"><Command size={15} /></span><div><strong>等待实时事件</strong><p>统一接口连接后，后端事件将显示在这里。</p></div></div>}
        </div>}
      </div>
      <div className="popover-anchor">
        <button className="profile-button" aria-label="账户与外观设置" aria-expanded={profile} aria-controls="profile-popover" onClick={() => { setProfile(!profile); setNotifications(false); }}><span>LV</span><ChevronDown size={12} /></button>
        {profile && <div className="header-popover profile-popover" id="profile-popover">
          <strong>Platform Operator</strong><span>本地管理员 · 工作区 LakeView</span>
          <div className="theme-menu-heading"><Palette size={14} />外观主题</div>
          <div className="theme-options" role="group" aria-label="外观主题">
            {themeOptions.map((option) => <button key={option.id} className={cx('theme-option', theme === option.id && 'selected')} onClick={() => setTheme(option.id)} aria-pressed={theme === option.id}>
              <span className={`theme-option-swatch ${option.id}`}>{option.id === 'helios' ? <Sun size={15} /> : <Moon size={15} />}</span>
              <span><strong>{option.name}</strong><small>{option.label}</small></span>
              {theme === option.id && <Check size={14} />}
            </button>)}
          </div>
          <button onClick={() => { onNavigate('infrastructure'); setProfile(false); }}><Settings2 size={14} /> 运行环境设置</button>
          <button onClick={() => setProfile(false)}><CircleHelp size={14} /> 关闭菜单</button>
        </div>}
      </div>
    </div>
    <div className={cx('connection-beacon', connection)} title={`API ${connection}`} />
  </header>;
}

export function StatusBar({ connection, runtime, lastUpdated, onCommand }: { connection: ConnectionState; runtime: string; lastUpdated: Date | null; onCommand: () => void }) {
  return <footer className="status-bar">
    <div><span className="status-brand">LV / OS</span><span>{runtime}</span></div>
    <div className="status-center"><i className={connection === 'offline' ? 'warn' : ''} />{connection === 'offline' ? '统一接口连接中断' : connection === 'connecting' ? '正在建立实时通道' : '遥测通道已建立'}</div>
    <div><span className="status-sync"><small>LAST SYNC</small>{lastUpdated?.toLocaleTimeString('zh-CN', { hour12: false }) ?? '--:--:--'}</span><button onClick={onCommand}>COMMAND <kbd>CTRL K</kbd></button></div>
  </footer>;
}
