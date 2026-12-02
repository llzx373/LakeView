import type { PageKey } from './types';

const pageKeys: readonly PageKey[] = ['overview', 'pipelines', 'assets', 'infrastructure', 'observability'];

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
