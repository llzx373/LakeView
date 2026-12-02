import type { Asset } from './types';

export function getInitialAssetSelection(assets: Asset[], compact: boolean) {
  return compact ? '' : assets[0]?.id ?? '';
}
