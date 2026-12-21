import { expect, test } from '@playwright/test'

test('confirming a bulk clear removes only completed download records from the list', async ({ page }) => {
  const items = [
    { task_id: 'download', title: 'Completed movie', type: 'directlinks', status: 'completed' },
    { task_id: 'running', title: 'Running movie', type: 'directlinks', status: 'running' },
    { task_id: 'upload', title: 'Completed upload', type: 'upload', status: 'completed' },
  ].map((item) => ({ ...item, path: 'test', created_at: '2026-12-21T06:00:00Z' }))
  let cleared = false
  let requests = 0
  await page.route('**/api/v1/tasks?*', async (route) => {
    const visible = items.filter((item) => !cleared || item.task_id !== 'download')
    await route.fulfill({ json: { tasks: visible, total: visible.length } })
  })
  await page.route('**/api/v1/tasks/clear-completed-downloads', async (route) => {
    expect(route.request().method()).toBe('POST')
    requests++
    cleared = true
    await route.fulfill({ json: { deleted: 1 } })
  })
  await page.goto('/tasks')
  const clear = page.locator('#main-content').getByRole('button', { name: 'Clear completed downloads' })
  const dialog = page.getByRole('alertdialog', { name: 'Clear completed download records?' })
  const row = (title: string) => page.locator('.task-table tbody tr', { hasText: title })
  await expect(row('Completed movie')).toBeVisible()

  await clear.click()
  await expect(dialog).toContainText('deduplication history')
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).not.toBeVisible()
  await expect(row('Completed movie')).toBeVisible()
  expect(requests).toBe(0)

  await clear.click()
  await dialog.getByRole('button', { name: 'Clear completed downloads' }).click()
  await expect(row('Completed movie')).toHaveCount(0)
  await expect(row('Running movie')).toBeVisible()
  await expect(row('Completed upload')).toBeVisible()
  expect(requests).toBe(1)
})
