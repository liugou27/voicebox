import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'

const ALPHABET = 'ABCDEFGHJKMNPQRSTUVWXYZ234567'

function uniqueRoom(seed: number): string {
  return Array.from({ length: 10 }, (_, i) => ALPHABET[(seed * 7 + i * 3) % ALPHABET.length]).join('')
}

async function openPeers(browser: Browser): Promise<{ a: Page; b: Page; close: () => Promise<void> }> {
  const ctxA: BrowserContext = await browser.newContext()
  const ctxB: BrowserContext = await browser.newContext()
  const a = await ctxA.newPage()
  const b = await ctxB.newPage()
  return {
    a,
    b,
    close: async () => {
      await ctxA.close()
      await ctxB.close()
    },
  }
}

async function join(page: Page, room: string, nick: string) {
  await page.goto(`/r/${room}`)
  await page.getByLabel('昵称').fill(nick)
  await page.getByRole('button', { name: '加入房间' }).click()
  await expect(page.getByTestId('room')).toHaveAttribute('data-state', 'connected')
}

async function reconnect(page: Page) {
  await expect(page.getByTestId('room')).toHaveAttribute('data-state', 'reconnecting')
  await expect(page.getByTestId('room')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 })
}

async function inboundPackets(page: Page): Promise<number> {
  return page.evaluate(async () => {
    const stats = await window.__voicebox?.getStats()
    let total = 0
    stats?.forEach((s) => {
      if (s.type === 'inbound-rtp' && s.kind === 'audio') total += s.packetsReceived
    })
    return total
  })
}

test('两个页面互相收到音频，中途加入者收到既有音频', async ({ browser }) => {
  const room = uniqueRoom(1)
  const { a, b, close } = await openPeers(browser)
  try {
    await join(a, room, '甲')
    await join(b, room, '乙')

    await expect(a.getByTestId('card')).toHaveCount(2)
    await expect(b.getByTestId('card')).toHaveCount(2)
    await expect.poll(() => inboundPackets(a), { timeout: 15_000 }).toBeGreaterThan(0)
    await expect.poll(() => inboundPackets(b), { timeout: 15_000 }).toBeGreaterThan(0)
  } finally {
    await close()
  }
})

test('信令闪断后自动重连并恢复，对方房间里没有幽灵成员', async ({ browser }) => {
  const room = uniqueRoom(2)
  const { a, b, close } = await openPeers(browser)
  try {
    await join(a, room, '甲')
    await join(b, room, '乙')
    await expect.poll(() => inboundPackets(b), { timeout: 15_000 }).toBeGreaterThan(0)

    await a.evaluate(() => window.__voicebox?.drop(4000))
    await reconnect(a)
    await expect(b.getByTestId('card')).toHaveCount(2)
    const before = await inboundPackets(b)
    await expect.poll(() => inboundPackets(b), { timeout: 15_000 }).toBeGreaterThan(before + 20)
  } finally {
    await close()
  }
})

test('刷新后重新加入：沿用 session、保留房主、没有幽灵成员', async ({ browser }) => {
  const room = uniqueRoom(3)
  const { a, b, close } = await openPeers(browser)
  try {
    await join(a, room, '甲')
    await join(b, room, '乙')

    await a.reload()
    await a.getByRole('button', { name: '加入房间' }).click()
    await expect(a.getByTestId('room')).toHaveAttribute('data-state', 'connected')

    await expect(b.getByTestId('card')).toHaveCount(2)
    await expect(a.locator('[data-testid="card"][data-self="true"]')).toHaveAttribute('data-host', 'true')
  } finally {
    await close()
  }
})

test('房主移出成员后被移出页显示已移出', async ({ browser }) => {
  const room = uniqueRoom(4)
  const { a, b, close } = await openPeers(browser)
  try {
    await join(a, room, '甲')
    await join(b, room, '乙')

    await a.locator('[data-testid="card"]:not([data-self="true"])').getByRole('button', { name: '移出' }).click()
    await expect(b.getByTestId('room')).toHaveAttribute('data-state', 'left')
    await expect(b.getByTestId('left-message')).toHaveText('你已被移出房间')
    await expect(a.getByTestId('card')).toHaveCount(1)
  } finally {
    await close()
  }
})
