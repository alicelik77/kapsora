import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic download failure and recovery only');

for (const width of [1440, 390]) {
  test(`export byte failure has a usable retry at ${width}px`, async ({ page }, info) => {
    await page.setViewportSize({ width, height: 900 });
    const errors: string[] = [];
    page.on('pageerror', (error) => errors.push(error.message));
    // These three responses are synthetic, in-browser fixtures. No export is created and
    // no download audit is posted to a real backend. Other requests use the existing MSW demo.
    await page.addInitScript(() => {
      const originalFetch = window.fetch.bind(window);
      const exportId = 'aaaaaaaa-1111-4111-8111-111111111111';
      const documentId = 'bbbbbbbb-1111-4111-8111-111111111111';
      let attempts = 0;
      window.fetch = async (input, init) => {
        const request = new Request(input, init);
        const path = new URL(request.url).pathname;
        if (path === '/api/v1/exports' && request.method === 'GET') {
          return Response.json({
            items: [
              {
                id: exportId,
                kind: 'SETTLEMENTS',
                format: 'CSV',
                status: 'READY',
                parameters: {},
                documentId,
                rowCount: 1,
                downloadCount: 0,
                requestedBy: 'cccccccc-1111-4111-8111-111111111111',
                requestedAt: '2026-11-10T04:00:00Z',
                createdAt: '2026-11-10T04:00:00Z',
                expiresAt: '2099-11-10T04:00:00Z',
                rowVersion: 1,
              },
            ],
          });
        }
        if (path === `/api/v1/exports/${exportId}/download` && request.method === 'POST') {
          return Response.json({
            url: `/api/v1/documents/${documentId}/bytes`,
            watermark: 'SYNTHETIC-DOWNLOAD-CHECK',
            expiresAt: '2099-11-10T04:00:00Z',
            downloadCount: 1,
          });
        }
        if (path === `/api/v1/documents/${documentId}/bytes`) {
          attempts += 1;
          if (attempts === 1)
            return Response.json(
              {
                type: 'about:blank',
                title: 'Unavailable',
                status: 503,
                code: 'SERVICE_UNAVAILABLE',
              },
              { status: 503 },
            );
          return new Response('synthetic,value\nexample,1\n', {
            headers: { 'Content-Type': 'text/csv' },
          });
        }
        return originalFetch(request);
      };
    });
    await page.goto('/billing/exports');
    await signIn(page, 'financial.reviewer');
    const row = page.getByTestId('export-row').first();
    await expect(row).toBeVisible();
    await row.getByTestId('download-export').click();
    await page.locator('select[name="purpose"]').selectOption('AUDIT');
    await page.getByTestId('download-confirm').click();
    await expect(row.getByRole('alert')).toContainText('Dosya indirilemedi.');
    await expect(row.getByTestId('export-watermark')).toHaveCount(0);
    await expect(row.getByTestId('download-export')).toBeEnabled();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width + 1,
    );
    await page.screenshot({ path: info.outputPath('download-failed.png'), fullPage: true });
    await row.getByTestId('download-retry').click();
    await expect(page.locator('select[name="purpose"]')).toHaveValue('AUDIT');
    const downloaded = page.waitForEvent('download');
    await page.getByTestId('download-confirm').click();
    const file = await downloaded;
    expect(await file.failure()).toBeNull();
    const stream = await file.createReadStream();
    expect(stream).not.toBeNull();
    const chunks: Buffer[] = [];
    for await (const chunk of stream!) chunks.push(Buffer.from(chunk));
    expect(Buffer.concat(chunks).toString()).toBe('synthetic,value\nexample,1\n');
    await expect(row.getByTestId('export-watermark')).toContainText('SYNTHETIC-DOWNLOAD-CHECK');
    await expect(row.getByRole('alert')).toHaveCount(0);
    expect(errors).toEqual([]);
    await page.screenshot({ path: info.outputPath('download-recovered.png'), fullPage: true });
  });
}
