import { Database } from 'lucide-react';
import { cx } from '../utils';

const logos: Record<string, string> = {
  flink: '/logos/flink.svg',
  starrocks: '/logos/starrocks.svg',
  rustfs: '/logos/rustfs.svg',
};

export default function ServiceLogo({ serviceId, size = 32, className }: { serviceId: string; size?: number; className?: string }) {
  const source = logos[serviceId];
  if (!source) return <Database size={size} className={className} aria-hidden="true" />;
  return <img className={cx('service-logo-image', className)} src={source} width={size} height={size} alt="" aria-hidden="true" draggable={false} />;
}
