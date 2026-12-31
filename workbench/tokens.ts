// 先按显示精度舍入，避免在单位边界显示 1000K 或 1000M。
export function formatCompactTokens(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0'
  const count = Math.round(value)
  if (count < 1000) return String(count)
  if (count < 999_950) return Math.round(count / 100) / 10 + 'K'
  if (count < 999_950_000) return Math.round(count / 100_000) / 10 + 'M'
  return Math.round(count / 100_000_000) / 10 + 'B'
}
