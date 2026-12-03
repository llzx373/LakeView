import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { contrastRatio } from './designAccessibility.ts';

function cssFiles(directory: string): string[] {
  return readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    const path = join(directory, entry.name);
    return entry.isDirectory() ? cssFiles(path) : entry.name.endsWith('.css') ? [path] : [];
  });
}

const sourceDirectory = fileURLToPath(new URL('.', import.meta.url));
const styles = readFileSync(join(sourceDirectory, 'styles.css'), 'utf8');
const heliosTheme = readFileSync(join(sourceDirectory, 'themes/helios/theme.css'), 'utf8');
const heliosTokens = readFileSync(join(sourceDirectory, 'themes/helios/tokens.css'), 'utf8');
const pipelineExplorerStyles = readFileSync(join(sourceDirectory, 'components/PipelineExplorer.css'), 'utf8');
const pipelineTopologyStyles = readFileSync(join(sourceDirectory, 'components/PipelineTopology.css'), 'utf8');
const federationStyles = readFileSync(join(sourceDirectory, 'components/federation/Federation.css'), 'utf8');

function token(css: string, name: string) {
  const match = css.match(new RegExp(`${name}:\\s*(#[0-9a-fA-F]{6})`));
  assert.ok(match, `Missing token ${name}`);
  return match[1];
}

test('所有 CSS 文字尺寸不低于 12px', () => {
  const undersized: string[] = [];
  for (const path of cssFiles(sourceDirectory)) {
    const css = readFileSync(path, 'utf8');
    for (const match of css.matchAll(/font-size:\s*(\d+(?:\.\d+)?)px/g)) {
      if (Number(match[1]) < 12) undersized.push(`${path}: ${match[0]}`);
    }
  }
  assert.deepEqual(undersized, []);
});

test('两套主题的辅助文字令牌满足小字对比度要求', () => {
  assert.ok(contrastRatio(token(styles, '--muted'), '#0c1219') >= 4.5);
  assert.ok(contrastRatio(token(styles, '--dim'), '#0c1219') >= 4.5);
  assert.ok(contrastRatio(token(heliosTokens, '--muted'), '#ffffff') >= 4.5);
  assert.ok(contrastRatio(token(heliosTokens, '--dim'), '#ffffff') >= 4.5);
});

test('双主题拓扑辅助文字满足小字对比度要求', () => {
  const eclipse = pipelineTopologyStyles.match(/\.pipeline-topology-panel \{([^}]+)\}/);
  const helios = pipelineExplorerStyles.match(/\[data-theme='helios'\] \.pipeline-explorer \{([^}]+)\}/);
  assert.ok(eclipse && helios);
  assert.ok(contrastRatio(token(eclipse[1], '--topology-muted'), '#0d171e') >= 4.5);
  assert.ok(contrastRatio(token(eclipse[1], '--topology-dim'), '#0d171e') >= 4.5);
  assert.ok(contrastRatio(token(helios[1], '--topology-muted'), '#ffffff') >= 4.5);
  assert.ok(contrastRatio(token(helios[1], '--topology-dim'), '#ffffff') >= 4.5);
});

test('Helios 普通内容卡使用标准材料而功能层保留玻璃', () => {
  const panel = heliosTheme.match(/\[data-theme='helios'\] \.panel \{([^}]+)\}/);
  assert.ok(panel);
  assert.match(panel[1], /background: var\(--content-surface\)/);
  assert.match(panel[1], /border: 1px solid var\(--content-border\)/);
  assert.doesNotMatch(panel[1], /backdrop-filter/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.app-header \{[^}]*backdrop-filter/);
});

test('Helios 主操作渐变两端均适合白色文字', () => {
  const block = heliosTheme.match(/\[data-theme='helios'\] \.primary-action \{([^}]+)\}/);
  assert.ok(block);
  const colors = block[1].match(/linear-gradient\(135deg, (#[0-9a-fA-F]{6}), (#[0-9a-fA-F]{6})\)/);
  assert.ok(colors);
  assert.ok(contrastRatio('#ffffff', colors[1]) >= 4.5);
  assert.ok(contrastRatio('#ffffff', colors[2]) >= 4.5);
});

test('审查中的关键文字统一使用可访问的语义令牌', () => {
  for (const css of [styles, heliosTheme]) {
    assert.match(css, /\.nav-item small \{[^}]*color: var\(--muted\)/);
    assert.match(css, /\.panel-title > div:first-child > span \{[^}]*color: var\(--muted\)/);
    assert.match(css, /\.data-table-head \{[^}]*color: var\(--muted\)/);
    assert.match(css, /\.chart-label \{[^}]*fill: var\(--muted\)/);
  }
});

test('集群网格按实际卡片数量和可用宽度填充', () => {
  assert.match(styles, /\.service-card-grid \{[^}]*grid-template-columns: repeat\(auto-fit, minmax\(260px, 1fr\)\)/);
  assert.doesNotMatch(styles, /\.service-card-grid \{[^}]*grid-template-columns: repeat\(4, 1fr\)/);
});

test('联邦双界身份色在双主题内容表面满足小字对比度', () => {
  assert.ok(contrastRatio(token(federationStyles, '--fed-remote'), '#0d171e') >= 4.5);
  assert.ok(contrastRatio(token(federationStyles, '--fed-local'), '#0d171e') >= 4.5);
  assert.ok(contrastRatio(token(federationStyles, '--fed-sync'), '#0d171e') >= 4.5);
  const helios = federationStyles.match(/\[data-theme='helios'\] \.federation-page \{([^}]+)\}/);
  assert.ok(helios);
  assert.ok(contrastRatio(token(helios[1], '--fed-remote'), '#ffffff') >= 4.5);
  assert.ok(contrastRatio(token(helios[1], '--fed-local'), '#ffffff') >= 4.5);
  assert.ok(contrastRatio(token(helios[1], '--fed-sync'), '#ffffff') >= 4.5);
});

test('联邦内容使用标准材料并保留透明度、对比度和强制颜色降级', () => {
  const panel = federationStyles.match(/\.federation-page \.panel \{([^}]+)\}/);
  assert.ok(panel);
  assert.match(panel[1], /background: var\(--content-surface\)/);
  assert.doesNotMatch(panel[1], /backdrop-filter/);
  assert.match(federationStyles, /@media \(prefers-reduced-transparency: reduce\)/);
  assert.match(federationStyles, /@media \(prefers-contrast: more\)/);
  assert.match(federationStyles, /@media \(forced-colors: active\)/);
});

test('双主题具备增强对比度、强制颜色和透明度降级路径', () => {
  assert.match(styles, /@media \(prefers-reduced-transparency: reduce\)/);
  assert.match(styles, /@media \(prefers-contrast: more\)/);
  assert.match(styles, /@media \(forced-colors: active\)/);
  assert.match(heliosTheme, /@media \(prefers-reduced-transparency: reduce\)/);
  assert.match(styles, /:root\[data-theme='helios'\] \{ --muted: #43516a/);
  assert.match(styles, /:focus-visible \{ outline: 3px solid Highlight; \}/);
});

test('资产工作区在紧凑屏使用可收缩布局与横向滚动容器', () => {
  assert.match(styles, /\.asset-overview-grid \{[^}]*grid-template-columns: repeat\(auto-fit, minmax\(270px, 1fr\)\)/);
  assert.match(styles, /@media \(max-width: 1020px\) \{[\s\S]*?\.asset-overview-grid \{ grid-template-columns: 1fr; \}/);
  assert.match(styles, /\.asset-sample-scroll \{[^}]*max-width: 100%[^}]*overflow-x: auto/);
  assert.match(styles, /\.asset-query pre \{[^}]*overflow-wrap: anywhere[^}]*white-space: pre-wrap/);
  assert.match(styles, /\.asset-workspace \{ display: flex; flex-direction: column; gap: 18px; min-width: 0; \}/);
  assert.match(styles, /@media \(prefers-reduced-motion: reduce\) \{[^}]*\.asset-workspace/);
});

test('资产页在 Helios 主题使用内容表面与语义令牌', () => {
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-block \{[^}]*background: var\(--content-surface\)[^}]*border-color: var\(--content-border\)/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-facts dd[^{]*\{[^}]*color: var\(--content-text\)/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-sample-table td \{ color: var\(--content-text\); \}/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-status-pill\.positive \{ color: var\(--helios-success\)/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-query pre \{[^}]*background: var\(--content-raised\)/);
});

test('Schema 页签在紧凑屏可横向滚动，并保留双主题与降级路径', () => {
  assert.match(styles, /\.asset-schema-scroll \{[^}]*max-width: 100%[^}]*overflow-x: auto/);
  assert.match(styles, /@media \(max-width: 1020px\) \{[\s\S]*?\.asset-schema-summary \{ grid-template-columns: 1fr; \}/);
  assert.match(styles, /@media \(prefers-reduced-motion: reduce\) \{[\s\S]*?\.asset-schema-toggle/);
  assert.match(styles, /@media \(forced-colors: active\) \{[\s\S]*?\.asset-schema-scroll/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-schema-request \{ border-color: var\(--content-border\); background: var\(--content-raised\); \}/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-schema-table caption/);
  assert.match(heliosTheme, /\[data-theme='helios'\] \.asset-schema-entry/);
});

test('普通中性文字不再保留低于 AA 的硬编码颜色', () => {
  const isNeutral = (hex: string) => {
    const values = [1, 3, 5].map((offset) => Number.parseInt(hex.slice(offset, offset + 2), 16));
    return (Math.max(...values) - Math.min(...values)) / 255 < .45;
  };
  const audit = (css: string, background: string, exclusions: string[]) => css.split('\n').flatMap((line, index) => {
    if (exclusions.some((selector) => line.includes(selector))) return [];
    return [...line.matchAll(/(?<![-a-z])(?:color|fill):\s*(#[0-9a-fA-F]{6})/g)]
      .filter((match) => isNeutral(match[1]) && contrastRatio(match[1], background) < 4.5)
      .map((match) => `${index + 1}: ${match[1]}`);
  });
  assert.deepEqual(audit(styles, '#0c1219', ['.builder-launch', '.builder-steps > div.done', '.theme-option-swatch.helios']), []);
  assert.deepEqual(audit(heliosTheme.split("[data-theme='helios'] .helios-solar-panel")[0], '#ffffff', ['.primary-action']), []);
});
