import http, { type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import { expect, test } from '@playwright/test'

let server: Server | undefined
let fileURL = ''

test.beforeAll(async () => {
  server = http.createServer((_request, response) => {
    response.writeHead(200, { 'Content-Type': 'text/plain' })
    response.end('SaveAny-Bot UI E2E\n')
  })
  const listening = Promise.withResolvers<void>()
  server.listen(0, '127.0.0.1', listening.resolve)
  await listening.promise
  const address = server.address() as AddressInfo
  fileURL = `http://127.0.0.1:${address.port}/ui-e2e.txt`
})

test.afterAll(async () => {
  if (server) {
    const closed = Promise.withResolvers<void>()
    server.close(() => closed.resolve())
    await closed.promise
  }
})

test('creates a direct-links task from the UI', async ({ page }) => {
  await page.goto('/tasks')
  const target = `ui-${Date.now()}`

  await page.getByRole('button', { name: 'Create task' }).first().click()
  await page.locator('#task-type').click()
  await page.getByRole('option', { name: 'Direct link' }).click()
  await page.locator('#task-field-urls').fill(fileURL)
  await page.locator('#task-path').fill(target)
  await page.getByRole('dialog').getByRole('button', { name: 'Create task' }).click()

  const row = page.locator('.task-table tbody tr', { hasText: target })
  await expect(row).toBeVisible()
  await expect(row).toContainText('Completed')
})

test('uploads a local file from the UI', async ({ page }) => {
  await page.goto('/tasks')
  const target = `ui-upload-${Date.now()}`

  await page.getByRole('button', { name: 'Create task' }).first().click()
  await page.locator('#task-type').click()
  await page.getByRole('option', { name: 'Local upload' }).click()
  await page.locator('#task-upload-file').setInputFiles({
    name: 'browser-upload.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('SaveAny-Bot browser upload\n'),
  })
  await page.locator('#task-path').fill(target)
  await page.getByRole('dialog').getByRole('button', { name: 'Create task' }).click()

  const row = page.locator('.task-table tbody tr', { hasText: target })
  await expect(row).toBeVisible()
  await expect(row).toContainText('Completed')
})

test('confirms before discarding an in-progress upload', async ({ page }) => {
  await page.route('**/api/v1/uploads?*', () => {})
  await page.goto('/tasks')
  await page.getByRole('button', { name: 'Create task' }).first().click()
  const form = page.getByRole('dialog', { name: 'Create task' })
  await form.locator('#task-type').click()
  await page.getByRole('option', { name: 'Local upload' }).click()
  await form.locator('#task-upload-file').setInputFiles({
    name: 'discard.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('in progress'),
  })
  const sent = page.waitForRequest((req) => req.url().includes('/api/v1/uploads?'))
  await form.getByRole('button', { name: 'Create task' }).click()
  await sent
  const progress = form.getByRole('status')
  await expect(progress).toBeVisible()

  await form.getByRole('button', { name: 'Close' }).click()
  const discard = page.getByRole('alertdialog', { name: 'Discard this upload?' })
  await expect(discard).toBeVisible()
  await discard.getByRole('button', { name: 'Cancel' }).click()
  await expect(discard).not.toBeVisible()
  await expect(progress).toBeVisible()

  await form.getByRole('button', { name: 'Cancel' }).click()
  const aborted = page.waitForEvent('requestfailed', {
    predicate: (req) => req.url().includes('/api/v1/uploads?'),
  })
  await discard.getByRole('button', { name: 'Discard upload' }).click()
  await aborted
  await expect(form).not.toBeVisible()
})

const previewPixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aF9sAAAAASUVORK5CYII=', 'base64')

for (const width of [1280, 390]) {
  test(`expands album files on the ${width}px task list`, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 })
    const summary = {
      task_id: 'e2e-two-videos',
      type: 'tgfiles',
      title: '[tgfiles](2 files/6.00MB)',
      status: 'running',
      storage_id: 1,
      storage_name: 'test-local',
      path: 'album',
      file_count: 2,
      created_at: '2026-12-21T06:00:00Z',
      progress: { total_files: 2, total_bytes: 6 * 1024 * 1024 },
    }
    let detailsRequests = 0
    let secondComplete = false
    await page.route((url) => url.pathname === '/api/v1/tasks', (route) =>
      route.fulfill({ json: { tasks: [summary], total: 1 } }),
    )
    await page.route('**/api/v1/tasks/e2e-two-videos/files/1/thumbnail', (route) =>
      route.fulfill({ contentType: 'image/png', body: previewPixel }),
    )
    await page.route('**/api/v1/tasks/e2e-two-videos/files/2/thumbnail', (route) =>
      route.fulfill({ status: 404 }),
    )
    await page.route('**/api/v1/tasks/e2e-two-videos', (route) => {
      detailsRequests++
      return route.fulfill({
        json: {
          ...summary,
          items: [
            { index: 1, name: 'first-video.mp4', size: 2 * 1024 * 1024, downloaded_bytes: 512 * 1024, status: 'downloading', video_preview: true },
            { index: 2, name: 'second-video.mp4', size: 4 * 1024 * 1024, video_preview: true, status: secondComplete ? 'completed' : 'queued' },
          ],
        },
      })
    })
    await page.goto('/tasks')
    const table = page.locator(width === 1280 ? '.task-table-wrap' : '.task-mobile-list')
    const details = table.getByRole('button', { name: 'Details for 2 files' })
    await expect(details).toBeVisible()
    expect(detailsRequests).toBe(0)
    await details.click()
    await expect(details).toHaveAttribute('aria-expanded', 'true')
    const rows = table.locator('.task-file-details-item')
    await expect(rows).toHaveCount(2)
    await expect(rows.nth(0)).toContainText('first-video.mp4')
    await expect(rows.nth(0)).toContainText('512.00 KB / 2.00 MB')
    await expect(rows.nth(0)).toContainText('Downloading')
    await expect(rows.nth(1)).toContainText('second-video.mp4')
    await expect(rows.nth(1)).toContainText('4.00 MB')
    await expect(rows.nth(1)).toContainText('Queued')
    await expect(rows.nth(0).locator('.task-video-thumbnail img.loaded')).toBeVisible()
    await expect(rows.nth(1).locator('.task-video-thumbnail img')).toHaveCount(0)
    await expect(rows.nth(1).locator('.task-video-thumbnail svg')).toBeVisible()
    secondComplete = true
    await expect(rows.nth(1)).toContainText('Completed')
    expect(detailsRequests).toBeGreaterThan(1)
    await details.click()
    await expect(details).toHaveAttribute('aria-expanded', 'false')
    await expect(rows).toHaveCount(0)
  })
}

test('shows a native thumbnail for a single Telegram video in its task row', async ({ page }) => {
  await page.route((url) => url.pathname === '/api/v1/tasks', (route) =>
    route.fulfill({
      json: {
        tasks: [{
          task_id: 'single-tg-video', type: 'tgfiles', title: 'single-video.mp4', status: 'completed',
          storage_id: 1, storage_name: 'test-local', path: 'single-video.mp4',
          video_preview: true, created_at: '2026-12-21T06:00:00Z',
        }],
        total: 1,
      },
    }),
  )
  await page.route('**/api/v1/tasks/single-tg-video/files/1/thumbnail', (route) =>
    route.fulfill({ contentType: 'image/png', body: previewPixel }),
  )
  await page.goto('/tasks')
  const row = page.locator('.task-table-wrap tbody tr', { hasText: 'single-video.mp4' })
  await expect(row.locator('.task-video-thumbnail img.loaded')).toBeVisible()
  await expect(row.getByRole('button', { name: 'Details for 1 files' })).toHaveCount(0)
})
