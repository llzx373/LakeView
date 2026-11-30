import { useEffect, useState } from 'react';
import { Bell, ChevronDown, CircleHelp, Command, Search, Settings2, ShieldCheck, X } from 'lucide-react';
import type { PageKey } from '../types';
import type { ConnectionState } from '../api';
import { cx, formatTime } from '../utils';

const navItems: Array<{ id: PageKey; label: string; code: string }> = [
  { id: 'overview', label: '全域总览', code: 'OVERVIEW' },
  { id: 'pipelines', label: '数据链路', code: 'PIPELINES' },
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

export function Header({ page, onNavigate, onCommand, connection }: { page: PageKey; onNavigate: (page: PageKey) => void; onCommand: () => void; connection: ConnectionState }) {
  const [now, setNow] = useState(new Date());
  const [notifications, setNotifications] = useState(false);
  const [profile, setProfile] = useState(false);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  return <header className="app-header">
    <Brand />
    <nav className="main-nav" aria-label="主导航">
      {navItems.map((item) => <button key={item.id} className={cx('nav-item', page === item.id && 'active')} onClick={() => onNavigate(item.id)}>
        <span>{item.label}</span><small>{item.code}</small>
      </button>)}
    </nav>
    <div className="header-actions">
      <button className="command-trigger" onClick={onCommand} aria-label="打开全局命令面板"><Search size={15} /><span>搜索资源</span><kbd><Command size={10} /> K</kbd></button>
      <div className="header-divider" />
      <div className="header-clock"><strong>{formatTime(now)}</strong><span>UTC+08 · SHANGHAI</span></div>
      <div className="popover-anchor">
        <button className="icon-button notification-button" aria-label="通知" onClick={() => { setNotifications(!notifications); setProfile(false); }}><Bell size={18} /><i /></button>
        {notifications && <div className="header-popover notification-popover">
          <div className="popover-title"><strong>系统通知</strong><button onClick={() => setNotifications(false)}><X size={14} /></button></div>
          <div className="notification-item"><span className="notification-icon success"><ShieldCheck size={15} /></span><div><strong>全链路校验完成</strong><p>Iceberg 快照与 RustFS 对象清单一致</p><small>刚刚</small></div></div>
          <div className="notification-item"><span className="notification-icon"><Command size={15} /></span><div><strong>欢迎使用 LakeView 2026</strong><p>按 Ctrl + K 快速抵达任意资源</p><small>1 分钟前</small></div></div>
        </div>}
      </div>
      <div className="popover-anchor">
        <button className="profile-button" onClick={() => { setProfile(!profile); setNotifications(false); }}><span>LV</span><ChevronDown size={12} /></button>
        {profile && <div className="header-popover profile-popover">
          <strong>Platform Operator</strong><span>本地管理员 · 工作区 LakeView</span>
          <button onClick={() => { onNavigate('infrastructure'); setProfile(false); }}><Settings2 size={14} /> 运行环境设置</button>
          <button onClick={() => setProfile(false)}><CircleHelp size={14} /> 关闭菜单</button>
        </div>}
      </div>
    </div>
    <div className={cx('connection-beacon', connection)} title={`API ${connection}`} />
  </header>;
}

export function StatusBar({ connection, runtime, onCommand }: { connection: ConnectionState; runtime: string; onCommand: () => void }) {
  return <footer className="status-bar">
    <div><span className="status-brand">LV / OS</span><span>BUILD 2026.11</span><span className="status-separator">/</span><span>{runtime}</span></div>
    <div className="status-center"><i className={connection === 'offline' ? 'warn' : ''} />{connection === 'offline' ? '控制面未连接 · 演示数据' : connection === 'connecting' ? '正在建立实时通道' : '遥测通道已建立'}<span>·</span><span>EVENT STREAM / SSE</span></div>
    <div><span>WEBGL 2.0</span><span className="status-separator">/</span><button onClick={onCommand}>COMMAND <kbd>CTRL K</kbd></button></div>
  </footer>;
}
