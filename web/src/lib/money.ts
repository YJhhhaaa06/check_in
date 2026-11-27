/** 金额一律以「分」在前后端传输与计算，只在展示时转成元。 */
export function yuan(cents: number): string {
  const v = (cents / 100).toFixed(2)
  return v.endsWith('.00') ? v.slice(0, -3) : v
}
