export const themeOptions = [
  { id: 'eclipse', name: 'Eclipse', label: '暗夜引力场', description: '深色控制台与实时数据引力场', color: '#070b10' },
  { id: 'helios', name: 'Helios Glass', label: '日光星系', description: '明亮玻璃与太阳系集群视图', color: '#f3f6fb' },
] as const;

export type ThemeId = (typeof themeOptions)[number]['id'];

export const defaultTheme: ThemeId = 'helios';

export function isThemeId(value: unknown): value is ThemeId {
  return typeof value === 'string' && themeOptions.some((theme) => theme.id === value);
}
