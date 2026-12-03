import type { PageKey } from './types';

const pageKeys: readonly PageKey[] = ['overview', 'pipelines', 'federation', 'assets', 'infrastructure', 'observability'];

export function isPageKey(value: string | null): value is PageKey {
  return value !== null && pageKeys.includes(value as PageKey);
}

export function getPageFromSearch(search: string): PageKey {
  const page = new URLSearchParams(search).get('page');
  return isPageKey(page) ? page : 'overview';
}

export function getPageHref(page: PageKey) {
  return `?page=${encodeURIComponent(page)}`;
}

export function withPageInUrl(page: PageKey, currentUrl: string) {
  const url = new URL(currentUrl);
  url.searchParams.set('page', page);
  return `${url.pathname}${url.search}${url.hash}`;
}

export function getPipelineFromSearch(search: string) {
  const pipeline = new URLSearchParams(search).get('pipeline')?.trim();
  return pipeline || undefined;
}

export function withPipelineInUrl(pipeline: string | undefined, currentUrl: string) {
  const url = new URL(currentUrl);
  if (pipeline) url.searchParams.set('pipeline', pipeline);
  else url.searchParams.delete('pipeline');
  return `${url.pathname}${url.search}${url.hash}`;
}

export function getFederationFromSearch(search: string) {
  const federation = new URLSearchParams(search).get('federation')?.trim();
  return federation || undefined;
}

export function withFederationInUrl(federation: string | undefined, currentUrl: string) {
  const url = new URL(currentUrl);
  if (federation) url.searchParams.set('federation', federation);
  else url.searchParams.delete('federation');
  return `${url.pathname}${url.search}${url.hash}`;
}

export function getAssetFromSearch(search: string) {
  const asset = new URLSearchParams(search).get('asset')?.trim();
  return asset || undefined;
}

export function withAssetInUrl(asset: string | undefined, currentUrl: string) {
  const url = new URL(currentUrl);
  if (asset) url.searchParams.set('asset', asset);
  else url.searchParams.delete('asset');
  return `${url.pathname}${url.search}${url.hash}`;
}
