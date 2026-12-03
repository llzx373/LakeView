import type { DataState } from './types';

/** 空状态的视觉语气，与 styles.css 中的 `.data-state-panel.<tone>` 对应。 */
export type DataStateTone = 'collected' | 'pending' | 'warning' | 'neutral' | 'error';

export interface DataStateDescription {
  state: DataState;
  label: string;
  tone: DataStateTone;
  /** 给用户的解释；collected 不显示提示语。 */
  hint: string;
}

const DESCRIPTIONS: Record<DataState, DataStateDescription> = {
  collected: { state: 'collected', label: '已采集', tone: 'collected', hint: '' },
  empty: { state: 'empty', label: '空集合', tone: 'neutral', hint: '已成功采集，但当前范围内没有匹配记录' },
  'not-collected': { state: 'not-collected', label: '未采集', tone: 'pending', hint: '该指标尚无采集结果，不能据此判断数量或健康度' },
  'not-connected': { state: 'not-connected', label: '未接入', tone: 'pending', hint: '数据源尚未接入，接入后才能判断是否存在数据' },
  'permission-denied': { state: 'permission-denied', label: '权限受限', tone: 'warning', hint: '当前身份无权读取该数据，需授权后复核，不能按空结果处理' },
  'collection-failed': { state: 'collection-failed', label: '采集失败', tone: 'error', hint: '采集过程出错，本次结果不可用，请稍后重试' },
};

/** 未知状态按“未采集”处理：不猜测，也不显示成 0。 */
export function describeDataState(state?: DataState | string | null): DataStateDescription {
  if (!state) return DESCRIPTIONS['not-collected'];
  return DESCRIPTIONS[state as DataState] ?? DESCRIPTIONS['not-collected'];
}
