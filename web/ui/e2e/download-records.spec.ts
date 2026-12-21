import { expect, test } from '@playwright/test'

test('reads task records and download history from the console without changing either', async ({ page }) => {
  const base = '/api/v1/download-records'
  const reads: string[] = []
  await page.route((url) => url.pathname.startsWith(base), (route) => {
    const req = route.request()
    const url = new URL(req.url())
    reads.push(req.method() + ' ' + url.pathname + url.search)
    const task = {
      task_id: 'superseded-task-1', title: 'Archive task', type: 'tgfiles',
      status: 'partial', storage_name: 'Test storage', path: '/archive',
      created_at: '2026-12-21T06:00:00Z',
    }
    if (url.pathname === base + '/tasks') {
      const tasks = url.searchParams.get('offset') === '0' ? [task] : [{ ...task, task_id: 'older-task', title: 'Older task' }]
      return route.fulfill({ json: { tasks, total: 51 } })
    }
    if (url.pathname === base + '/tasks/superseded-task-1') {
      return route.fulfill({
        json: {
          ...task,
          items: [
            { index: 1, name: 'one.mp4', status: 'completed', source_chat_id: '-9007199254740993123', source_message_id: 81 },
            { index: 2, name: 'two.mp4', status: 'failed' },
          ],
        },
      })
    }
    if (url.pathname === base + '/history') {
      const receipts = url.searchParams.get('offset') === '0'
        ? [{ key: 'tg-media:dedup:1', path: '/files/saved-one.mp4' }]
        : []
      return route.fulfill({ json: { receipts, total: 51 } })
    }
    return route.fulfill({ status: 404 })
  })
  await page.goto('/')
  await page.getByRole('link', { name: 'Download records' }).click()
  await expect(page).toHaveURL('/download-records')
  await expect(page.getByRole('heading', { name: 'Download records' })).toBeVisible()
  const taskTab = page.getByRole('tab', { name: 'Task records' })
  await expect(taskTab).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByText('Archive task')).toBeVisible()
  await page.getByRole('button', { name: 'View files' }).click()
  await expect(page.getByText('one.mp4')).toBeVisible()
  await expect(page.getByText('-9007199254740993123')).toBeVisible()
  await expect(page.getByText('81', { exact: true })).toBeVisible()
  await expect(page.getByText('two.mp4')).toBeVisible()
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByText('Older task')).toBeVisible()
  await expect(page.getByText('Page 2 of 2 · 51 records')).toBeVisible()

  await taskTab.focus()
  await taskTab.press('ArrowRight')
  const historyTab = page.getByRole('tab', { name: 'Download history' })
  await expect(historyTab).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByText('/files/saved-one.mp4')).toBeVisible()
  await expect(page.getByText('tg-media:dedup:1')).toBeVisible()
  await expect(page.getByText('Created at')).toHaveCount(0)
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByText('No download history')).toBeVisible()
  await page.getByRole('button', { name: 'Previous' }).click()
  await expect(page.getByText('/files/saved-one.mp4')).toBeVisible()
  await expect(page.getByRole('button', { name: /delete|clear|edit/i })).toHaveCount(0)
  expect(reads.every((request) => request.startsWith('GET '))).toBe(true)
  expect(reads).toContain('GET /api/v1/download-records/tasks?limit=50&offset=50')
  expect(reads).toContain('GET /api/v1/download-records/history?limit=50&offset=50')
})
