import type { FederationPlanDraft } from './types';

export type FederationDraftErrors = Partial<Record<'intent' | 'name' | 'endpoint' | 'database', string>>;

export function createFederationDraft(): FederationPlanDraft {
  return {
    intent: '',
    kind: 'catalog',
    provider: 'iceberg-rest',
    name: '',
    endpoint: '',
    database: 's3://warehouse/lakeview',
    access: 'read-only',
    excludeSensitive: true,
  };
}

export function applyIntentHints(draft: FederationPlanDraft): FederationPlanDraft {
  const intent = draft.intent.toLowerCase();
  const next = { ...draft };
  if (/oracle|dblink/.test(intent)) {
    next.kind = 'fdw';
    next.provider = 'oracle';
    if (next.database === 's3://warehouse/lakeview') next.database = '';
  } else if (/postgres|postgresql|fdw/.test(intent)) {
    next.kind = 'fdw';
    next.provider = 'postgres';
    if (next.database === 's3://warehouse/lakeview') next.database = '';
  } else if (/iceberg|catalog|glue|目录/.test(intent)) {
    next.kind = 'catalog';
    next.provider = 'iceberg-rest';
  }
  if (/只读|read.only/.test(intent)) next.access = 'read-only';
  if (/读写|可写|read.write/.test(intent)) next.access = 'read-write';
  if (/敏感|脱敏|pii|sensitive/.test(intent)) next.excludeSensitive = true;
  return next;
}

export function validateFederationDraft(draft: FederationPlanDraft): FederationDraftErrors {
  const errors: FederationDraftErrors = {};
  const intent = draft.intent.trim();
  const endpoint = draft.endpoint.trim();
  const database = draft.database.trim();
  if (!intent) errors.intent = '请描述要接入的系统、范围和访问目标。';
  else if (intent.length > 1000) errors.intent = '接入目标不能超过 1000 个字符。';
  if (!/^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(draft.name.trim())) errors.name = '以字母开头，只使用字母、数字和下划线，最长 64 字符。';
  if (!endpoint) errors.endpoint = '请填写远端端点。';
  else if (endpoint.length > 240 || /[\r\n]/.test(endpoint)) errors.endpoint = '端点不能换行，且不能超过 240 个字符。';
  if (!database) errors.database = draft.provider === 'iceberg-rest' ? '请填写 Iceberg Warehouse。' : '请填写数据库或目标 Schema。';
  else if (database.length > 240 || /[\r\n]/.test(database)) errors.database = '此字段不能换行，且不能超过 240 个字符。';
  return errors;
}

export function changeFederationKind(draft: FederationPlanDraft, kind: FederationPlanDraft['kind']): FederationPlanDraft {
  return {
    ...draft,
    kind,
    provider: kind === 'catalog' ? 'iceberg-rest' : 'postgres',
    database: kind === 'catalog' && !draft.database ? 's3://warehouse/lakeview' : kind === 'fdw' && draft.database === 's3://warehouse/lakeview' ? '' : draft.database,
  };
}
