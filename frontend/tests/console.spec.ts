import {test, expect, type Page} from '@playwright/test';
import {readFileSync} from 'node:fs';

const workflow = JSON.parse(readFileSync(new URL('../../workflows/ml.json', import.meta.url), 'utf8'));
// UI fixtures only. Scientific behavior is covered by the live integration suite.
const state = {
  runs: [], workers: [], policies: ['none', 'lru', 'adaptive'],
  benchmark_running: false, metadata: 'local',
  cache: {entries: [], decisions: [], stats: {}, used_bytes: 0,
    budget_bytes: 67108864, policy: 'adaptive', predictor_samples: 0},
  metrics: {experiments: 0, cache_hits: 0, computed: 0, skipped: 0,
    estimated_saved_seconds: 0, cpu_seconds: 0, throughput_per_minute: 0},
};

async function navigate(page: Page, name: string) {
  if (await page.getByRole('button', {name: 'Open navigation'}).isVisible()) {
    await page.getByRole('button', {name: 'Open navigation'}).click();
  }
  await page.locator('nav').getByRole('button', {name: new RegExp(`^${name}( W)?$`)}).click();
}

test.beforeEach(async ({page}) => {
  await page.route('**/api/**', route => {
    const path = new URL(route.request().url()).pathname;
    return route.fulfill({json: path.endsWith('/state') ? state : path.endsWith('/templates') ? [workflow] : []});
  });
});

test('pastel branding, navigation, graph and responsive layout', async ({page}, info) => {
  const errors: string[] = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.goto('/');
  await expect(page).toHaveTitle(/cachemeifyoucan/);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(page.locator('html')).toHaveCSS('background-color', 'rgb(250, 250, 248)');
  await expect(page.locator('.stat').first()).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(page.getByText('Engine connected', {exact: true})).toHaveCount(1);
  await page.screenshot({path: info.outputPath('overview.png'), fullPage: true});
  for (const name of ['Workflows', 'Experiments', 'Cache', 'Benchmarks', 'System', 'Research']) {
    await navigate(page, name);
    await expect(page.getByRole('heading', {name: name+'.', exact: true})).toBeVisible();
    if (name === 'Workflows') {
      await expect(page.locator('.science-node')).toHaveCount(workflow.nodes.length);
      await expect(page.locator('.science-node').first()).toHaveCSS('background-color', 'rgb(255, 255, 255)');
      await page.screenshot({path: info.outputPath('studio.png'), fullPage: true});
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
  expect(errors).toEqual([]);
  await expect(page.locator('body')).not.toContainText(/cachemind/i);
});

test('theme preference persists and charts follow it', async ({page}) => {
  const run = {id: 'ui-fixture', workflow, state: 'completed', created: '2026-01-01T00:00:00Z',
    finished: '2026-01-01T00:00:01Z', duration_seconds: 1, policy: 'adaptive', tasks: {}, provenance: {}};
  await page.route('**/api/state', route => route.fulfill({json: {...state, runs: [run]}}));
  await page.goto('/');
  await expect(page.locator('canvas')).toHaveCount(1);
  await page.getByRole('button', {name: 'Toggle color theme'}).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.locator('html')).toHaveCSS('background-color', 'rgb(36, 36, 43)');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.getByRole('button', {name: 'Toggle color theme'}).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(page.locator('canvas')).toHaveCount(1);
});

test('saved results download and require confirmation before removal', async ({page}) => {
  let outputs: Record<string, {checksum: string; size: number}> = {evaluate: {checksum: 'test-only', size: 7}};
  const run = {id: 'ui-fixture', workflow, state: 'completed', created: '2026-01-01T00:00:00Z',
    duration_seconds: 1, policy: 'none', tasks: {}, provenance: {}};
  let removed = false;
  await page.route('**/api/state', route => route.fulfill({json: {...state, runs: [{...run, outputs}]}}));
  await page.route('**/api/runs/ui-fixture/outputs/evaluate', route => route.fulfill({
    contentType: 'application/vnd.apache.parquet', body: 'fixture',
  }));
  await page.route('**/api/runs/ui-fixture/outputs', route => {
    expect(route.request().method()).toBe('DELETE');
    outputs = {}; removed = true;
    return route.fulfill({json: {status: 'deleted'}});
  });
  await page.goto('/');
  await page.getByRole('row').filter({hasText: workflow.name}).click();
  await expect(page.getByRole('heading', {name: 'Saved outputs'})).toBeVisible();
  const downloaded = page.waitForEvent('download');
  await page.getByRole('button', {name: /evaluate.*7 B/}).click();
  expect((await downloaded).suggestedFilename()).toBe('evaluate.parquet');
  await page.getByRole('button', {name: 'Remove saved files'}).click();
  expect(removed).toBe(false);
  await page.getByRole('button', {name: 'Keep files'}).click();
  expect(removed).toBe(false);
  await page.getByRole('button', {name: 'Remove saved files'}).click();
  await page.getByRole('button', {name: 'Remove files', exact: true}).click();
  await expect(page.getByRole('heading', {name: 'Saved outputs'})).toHaveCount(0);
  expect(removed).toBe(true);
});


test('cache storage failures are visible with a recovery action', async ({page}) => {
  await page.route('**/api/state', route => route.fulfill({json: {...state, cache: {...state.cache, storage_error: 'disk full'}}}));
  await page.goto('/');
  await navigate(page, 'Cache');
  await expect(page.getByRole('alert')).toContainText('disk full');
  await expect(page.getByRole('button', {name: 'Apply budget'})).toBeVisible();
});
