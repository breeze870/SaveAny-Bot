import { expect, test } from '@playwright/test'

test('administrator can view acquisition logs and filter exceptions', async ({ page }) => {
  const base = { elapsed_ms: 850, time: new Date().toISOString() }
  await page.route('**/api/v1/system/logs', (route) => route.fulfill({
    json: {
      capacity: 256,
      entries: [
        { ...base, id: 'first', stage: 'storage_check', event: 'timeout', reason: 'timeout', elapsed_ms: 60000 },
        { ...base, id: 'second', stage: 'queue', event: 'queued' },
      ],
    },
  }))
  await page.goto('/system')
  await page.getByRole('button', { name: 'View logs' }).click()
  const panel = page.locator('#system-logs')
  await expect(panel.getByRole('heading', { name: 'File preparation logs' })).toBeVisible()
  await expect(panel.getByText('Check destination and duplicates')).toBeVisible()
  await expect(panel.getByText('Queued', { exact: true })).toBeVisible()
  await panel.getByRole('button', { name: 'Problems only' }).click()
  await expect(panel.getByText('Queued', { exact: true })).toHaveCount(0)
  await expect(panel.getByText('60.0 s', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Close logs' }).click()
  await expect(panel).toHaveCount(0)
})
