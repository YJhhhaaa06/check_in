export const STATE_LABELS: Record<string, string> = {
  active: '进行中',
  due: '待对账',
  overdue: '已逾期',
  missing: '未提交',
  defaulted: '未提交违约',
  settled: '已结算',
  abandoned: '已和平退出',
  failed: '已认输',
  archived: '已归档',
}

export function stateLabel(state: string): string {
  return STATE_LABELS[state] ?? state
}

export function stateHint(state: string): string {
  switch (state) {
    case 'due':
      return '请提交账单对账'
    case 'overdue':
      return '已逾期，尽快提交；监督者暂不可见'
    case 'missing':
      return '监督者已能看到你尚未提交，这还不是违约'
    case 'defaulted':
      return '已超过 14 天，视为未提交违约'
    case 'abandoned':
      return '合约已和平退出，历史记录保留'
    case 'failed':
      return '合约已按手记主动认输，打卡继续，但不再解锁额度'
    default:
      return ''
  }
}

export function stateTone(state: string): string {
  if (state === 'defaulted' || state === 'failed') return 'text-red-600'
  if (state === 'missing' || state === 'overdue') return 'text-amber-600'
  if (state === 'abandoned') return 'text-zinc-500'
  return 'text-zinc-900'
}
