// The axis always starts at 0 and tops out at the next round number (27% gives 0–30%), never above 100%.
export function percentAxis(maxPercentage: number): { top: number; ticks: number[] } {
  const max = Math.min(100, Math.max(0, maxPercentage))
  const steps = [1, 2, 5, 10, 20, 25]
  const step = steps.find((s) => Math.ceil(max / s) <= 5 && max > 0) ?? (max > 0 ? 25 : 10)
  const top = Math.min(100, Math.max(step, Math.ceil(max / step) * step))
  const ticks: number[] = []
  for (let t = 0; t <= top + 1e-9; t += step) ticks.push(Math.round(t * 10) / 10)
  return { top, ticks }
}
