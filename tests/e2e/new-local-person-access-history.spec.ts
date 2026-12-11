import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { expect, request as apiRequest, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { HostedActor, origin, signIn } from './composed-medigap-local-support';

type AccessPage = components['schemas']['HealthAccessLogPage'];
const markerPattern = /LOCAL_ACCESS_[0-9A-F]{8}_\d{3}/g;

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['E2E_LOCAL_PERSON_ACCESS_HISTORY'] !== '1' ||
    process.env['E2E_REAL_API'] !== '1' ||
    !origin,
  'Opt-in browser acceptance requires a disposable native API and loopback Vite UI',
);

// Fixture-only insert: audit.access_event is append-only. These rows are synthetic,
// belong to the newly created person, and are written only to dbtest's isolated DB.
function seedSyntheticAccessHistory(tenantId: string, personId: string, run: string) {
  const manifest = JSON.parse(
    readFileSync('tmp/composed-browser-fixture/runtime.secret.json', 'utf8'),
  ) as { adminURL: string };
  const adminURL = new URL(manifest.adminURL);
  if (
    adminURL.hostname !== '127.0.0.1' ||
    adminURL.port !== '56432' ||
    adminURL.pathname === '/postgres' ||
    !/^[-0-9a-f]{36}$/.test(tenantId) ||
    !/^[-0-9a-f]{36}$/.test(personId) ||
    !/^[0-9A-F]{8}$/.test(run)
  )
    throw new Error('Disposable local audit fixture boundary failed');
  const sql = `
    INSERT INTO audit.access_event
      (id, occurred_at, tenant_id, actor_id, person_id, resource_type, resource_id,
       access_type, data_classification, purpose_code, reason_text, outcome)
    SELECT ('${run}-0000-4000-8000-' || lpad(to_hex(104-g), 12, '0'))::uuid,
           ('2026-01-01 00:00:00+00'::timestamptz
              - LEAST(g, 95) * interval '1 second'),
           '${tenantId}'::uuid, '${randomUUID()}'::uuid, '${personId}'::uuid,
           'health_case', '${personId}'::uuid, 'VIEW', 'HEALTH', 'CLAIM_REVIEW',
           'LOCAL_ACCESS_${run}_' || lpad(g::text, 3, '0'),
           CASE WHEN g IN (3, 102) THEN 'DENIED' ELSE 'SUCCESS' END
      FROM generate_series(0, 104) AS g;
  `;
  const psql = 'C:\\Program Files\\PostgreSQL\\18\\bin\\psql.exe';
  execFileSync(psql, [manifest.adminURL, '-v', 'ON_ERROR_STOP=1', '-q', '-c', sql], {
    windowsHide: true,
    stdio: 'pipe',
  });
}

test('person access history reaches older and denied rows without duplicates on desktop and mobile', async ({
  browser,
}, info) => {
  test.setTimeout(180_000);
  const uiURL = new URL(origin);
  if (uiURL.hostname !== '127.0.0.1' || uiURL.port !== '5209')
    throw new Error('Expected the isolated Vite UI on 127.0.0.1:5209');
  const run = randomUUID().replaceAll('-', '').slice(0, 8).toUpperCase();
  const prefix = `LOCAL_ACCESS_${run}_`;
  const page = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const admin = new HostedActor(await apiRequest.newContext(), 'backoffice', true);
  try {
    await admin.login('admin.a');
    const tenants = (
      await admin.call<{ items: Array<{ id: string; code: string }> }>('GET', '/api/v1/tenants')
    ).data.items;
    const tenantId = tenants.find((item) => item.code === 'DEMO_A')?.id;
    expect(tenantId).toMatch(/^[0-9a-f-]{36}$/);
    const created = await admin.call<{ id: string }>(
      'POST',
      '/api/v1/people',
      { firstName: 'Synthetic', lastName: `AccessHistory${run}` },
      { expected: 201 },
    );
    const personId = created.data.id;
    expect(personId).toMatch(/^[0-9a-f-]{36}$/);
    seedSyntheticAccessHistory(tenantId!, personId, run);

    const endpoint = `/api/v1/health-access-log?personId=${personId}&limit=100`;
    const first = (await admin.call<AccessPage>('GET', endpoint)).data;
    expect(first.items).toHaveLength(100);
    expect(first.nextCursor).toBeTruthy();
    const second = (
      await admin.call<AccessPage>(
        'GET',
        `${endpoint}&cursor=${encodeURIComponent(first.nextCursor!)}`,
      )
    ).data;
    expect(second.items).toHaveLength(5);
    expect(second.nextCursor).toBeFalsy();
    const apiIDs = [...first.items, ...second.items].map((row) => row.id);
    expect(new Set(apiIDs).size).toBe(105);
    expect(
      [...first.items, ...second.items].filter((row) => row.outcome === 'DENIED'),
    ).toHaveLength(2);
    expect(first.items[0]?.reasonText).toBe(`${prefix}000`);
    expect(first.items.at(-1)?.reasonText).toBe(`${prefix}099`);
    expect(first.items.at(-1)?.occurredAt).toBe(second.items[0]?.occurredAt);
    expect(first.items.at(-1)!.id > second.items[0]!.id).toBe(true);
    expect(second.items.at(-1)?.reasonText).toBe(`${prefix}104`);
    expect(
      new Set([...first.items.slice(95), ...second.items].map((row) => row.occurredAt)).size,
    ).toBe(1);

    await signIn(page, 'admin.a', 'backoffice');
    await page.goto(`${origin}/people/${personId}?tab=accessLog`);
    const panel = page.getByTestId('access-log-tab');
    await expect(panel).toBeVisible();
    await expect(panel).toContainText(`${prefix}000`);
    const rows = panel.getByTestId('access-log-row');
    const markers = async () => (await panel.innerText()).match(markerPattern) ?? [];
    await expect(rows).toHaveCount(100);
    await expect.poll(async () => (await markers()).length).toBe(100);
    expect(await markers()).not.toContain(`${prefix}104`);
    await page.screenshot({ path: info.outputPath('person-access-desktop-first-viewport.png') });
    await page.screenshot({
      path: info.outputPath('person-access-desktop-first.png'),
      fullPage: true,
    });

    const older = panel.getByTestId('access-log-load-older');
    await expect(older).toBeVisible();
    await older.click();
    await expect(rows).toHaveCount(105);
    await expect.poll(async () => (await markers()).length).toBe(105);
    const visible = await markers();
    expect(new Set(visible).size).toBe(105);
    expect(visible[0]).toBe(`${prefix}000`);
    expect(visible.at(-1)).toBe(`${prefix}104`);
    await expect(panel).toContainText(`${prefix}102`);
    await expect(rows.filter({ hasText: `${prefix}102` })).toHaveAttribute(
      'data-outcome',
      'DENIED',
    );
    await expect(
      panel.locator('[data-testid="access-log-row"][data-outcome="DENIED"]'),
    ).toHaveCount(2);
    await expect(older).toHaveCount(0);
    await expect(panel.getByTestId('access-log-end')).toBeVisible();
    await page.screenshot({ path: info.outputPath('person-access-desktop-all-viewport.png') });
    await page.screenshot({
      path: info.outputPath('person-access-desktop-all.png'),
      fullPage: true,
    });

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(rows).toHaveCount(105);
    await expect(
      panel.locator('li[data-testid="access-log-row"][data-outcome="DENIED"]'),
    ).toHaveCount(2);
    await expect(panel).toContainText(`${prefix}104`);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(
      true,
    );
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath('person-access-mobile-all.png'),
    });
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await page.screenshot({ path: info.outputPath('person-access-mobile-end.png') });

    await page.setViewportSize({ width: 1440, height: 900 });
    await page.locator('button[aria-haspopup="dialog"]').click();
    await expect(page.getByRole('dialog')).toContainText('Kişinin klinik erişim geçmişi');
    await page.waitForTimeout(300);
    await page.screenshot({ path: info.outputPath('person-access-help.png') });
    await page.keyboard.press('Escape');

    await page.goto(`${origin}/security`);
    const security = page.getByTestId('health-access-log-page');
    await expect(security).toBeVisible();
    await expect(security.getByTestId('health-access-log-row')).toHaveCount(50);
    await security.getByTestId('health-access-log-next').click();
    await expect(security.getByTestId('health-access-log-row')).toHaveCount(50);
    await security.getByTestId('health-access-log-previous').click();
    await expect(security.getByTestId('health-access-log-row')).toHaveCount(50);
  } finally {
    await Promise.allSettled([admin.close(), page.close()]);
  }
});
