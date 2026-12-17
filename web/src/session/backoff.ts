const BASE_SECONDS = [1, 2, 4, 8, 10]

export const MAX_ATTEMPTS = 5

/** 第 attempt 次重连（从 0 起）的等待秒数，带 ±25% 抖动，避免服务重启时集中重连。 */
export function backoffSeconds(attempt: number, random: () => number = Math.random): number {
  const base = BASE_SECONDS[Math.min(attempt, BASE_SECONDS.length - 1)]
  return base * (0.75 + 0.5 * random())
}

/** 这些关闭码表示服务端关闭、网络中断、媒体失败或入房超时，需要自动重连。 */
export function shouldReconnect(code: number): boolean {
  return code === 1001 || code === 1006 || code === 4000 || code === 4008
}
