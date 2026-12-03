import { AlertTriangle, CheckCircle2, CircleDashed, MinusCircle } from 'lucide-react';
import type { FederationHealthStatus, FederationOrigin, FederationStatus } from '../../types';
import { getFederationStatusLabel, getOriginLabel } from '../../federation';
import { cx } from '../../utils';

export function OriginBadge({ origin, compact = false }: { origin: FederationOrigin; compact?: boolean }) {
  return <span className={cx('federation-origin-badge', origin, compact && 'compact')}><CircleDashed size={12} />{compact ? origin === 'demo' ? 'DEMO' : origin === 'configuration' ? 'CONFIG' : origin === 'runtime' ? 'RUNTIME' : 'LOCAL' : getOriginLabel(origin)}</span>;
}

export function FederationStatusBadge({ status }: { status: FederationStatus }) {
  return <span className={cx('federation-status-badge', status)}>{status === 'healthy' ? <CheckCircle2 size={12} /> : status === 'warning' || status === 'error' ? <AlertTriangle size={12} /> : <CircleDashed size={12} />}{getFederationStatusLabel(status)}</span>;
}

export function HealthStatus({ status }: { status: FederationHealthStatus }) {
  const label = status === 'healthy' ? '正常' : status === 'warning' ? '复核' : status === 'error' ? '错误' : status === 'not-applicable' ? '不适用' : '未采集';
  return <span className={cx('health-status', status)}>{status === 'healthy' ? <CheckCircle2 size={13} /> : status === 'not-applicable' ? <MinusCircle size={13} /> : status === 'unverified' ? <CircleDashed size={13} /> : <AlertTriangle size={13} />}{label}</span>;
}
