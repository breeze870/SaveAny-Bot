import { expect, test } from '@playwright/test'

test('upstream merge-forward and private history switches persist independently', async ({ page }) => {
  await page.goto('/users')
  const edit = async () => {
    await page.locator('tr', { hasText: '10001' }).getByRole('button', { name: 'Edit', exact: true }).click()
    await expect(page.getByRole('dialog')).toBeVisible()
  }
  const merge = page.getByRole('checkbox', { name: 'Merge forwards' })
  const history = page.getByRole('checkbox', { name: 'Skip previously downloaded files' })
  const save = async () => {
    await page.getByRole('dialog').getByRole('button', { name: 'Save', exact: true }).click()
    await expect(page.getByRole('dialog')).not.toBeVisible()
  }
  await edit()
  await expect(merge).not.toBeChecked()
  await page.locator('#user-conflict').click()
  await page.getByRole('option', { name: 'Always skip', exact: true }).click()
  await expect(history).not.toBeChecked()
  await history.check()
  await merge.check()
  await save()
  await page.reload()
  await edit()
  await expect(merge).toBeChecked()
  await expect(history).toBeChecked()
  await merge.uncheck()
  await save()
  await page.reload()
  await edit()
  await expect(merge).not.toBeChecked()
  await expect(history).toBeChecked()
  await history.uncheck()
  await save()
})
