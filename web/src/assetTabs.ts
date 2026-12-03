import type { AssetProfile } from './types';
import type { TabItem } from './components/Tabs';

/**
 * 资产页签注册表。本步骤只注册「概览」一个页签；
 * 路线图 7.2 / 12.6 禁止为尚未实现的能力建立空导航，
 * 因此后续步骤（04 Schema、05 血缘、06 质量、11 快照、13 权限、20 使用热度、21 语义）
 * 必须在实现对应能力时，才把新页签追加到 ASSET_TABS，并同步补齐测试。
 */
export const ASSET_TABS: readonly TabItem[] = [
  { id: 'overview', label: '概览' },
];

export const DEFAULT_ASSET_TAB = 'overview';

/**
 * 返回当前可用页签。概览页签用画像字段数作为提示；
 * 尚未采集到画像时不添加任何计数，避免把 0 当作已采集。
 */
export function buildAssetTabs(profile?: AssetProfile | null): readonly TabItem[] {
  return ASSET_TABS.map((tab) => {
    if (tab.id !== DEFAULT_ASSET_TAB) return tab;
    const fieldCount = profile?.fieldGuide?.fieldCount;
    return typeof fieldCount === 'number' && Number.isFinite(fieldCount) && fieldCount > 0
      ? { ...tab, hint: `${fieldCount} 字段` }
      : tab;
  });
}

/** URL 或本地状态里的页签 id 必须回落到已实现页签，不能渲染不存在的空面板。 */
export function resolveAssetTab(id?: string | null, tabs: readonly TabItem[] = ASSET_TABS): string {
  const requested = id?.trim();
  if (requested && tabs.some((tab) => tab.id === requested)) return requested;
  return tabs[0]?.id ?? DEFAULT_ASSET_TAB;
}

/** 判断某个页签 id 是否已经实现并可展示。 */
export function isAssetTabId(id?: string | null, tabs: readonly TabItem[] = ASSET_TABS): boolean {
  const requested = id?.trim();
  return Boolean(requested) && tabs.some((tab) => tab.id === requested);
}
