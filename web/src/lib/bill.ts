/** 账单里的一条交易 */
export interface BillTxn {
  time: string
  date: string
  type: string
  counterparty: string
  product: string
  direction: string
  amount: number
  status: string
}

export interface BillSummary {
  expense: number
  expenseCount: number
  income: number
  incomeCount: number
}

export interface ParseResult {
  txns: BillTxn[]
  summary: BillSummary
}

/** 剔除类别。none 表示计入户额度消耗 */
export type ExcludeCategory = 'none' | 'medical' | 'fixed' | 'advance'

export interface ClassifiedTxn extends BillTxn {
  category: ExcludeCategory
  excluded: boolean
}

const HEADER_MARK = '交易时间'
const MAX_HEADER_SCAN = 40

const MEDICAL_WORDS = [
  '医院', '药房', '药店', '诊所', '门诊', '挂号', '卫生服务', '医疗', '体检', '口腔',
]
const FIXED_WORDS = [
  '房租', '租房', '物业', '水电', '电费', '水费', '燃气', '宽带', '话费', '租金', '供暖',
]

/**
 * 解析微信支付账单。
 * 微信导出的 xlsx 前 17 行是说明文字，表头不在第一行，必须扫描定位。
 */
export async function parseBill(file: File): Promise<ParseResult> {
  // 按需加载，避免 xlsx 拖慢首屏
  const XLSX = await import('xlsx')

  const buf = await file.arrayBuffer()
  const wb = XLSX.read(buf, { type: 'array' })
  const sheetName = wb.SheetNames[0]
  if (!sheetName) throw new Error('文件里没有工作表')

  const ws = wb.Sheets[sheetName]
  const rows = XLSX.utils.sheet_to_json<string[]>(ws, {
    header: 1,
    raw: false,
    defval: '',
  })

  let headerIdx = -1
  for (let i = 0; i < Math.min(rows.length, MAX_HEADER_SCAN); i++) {
    const r = rows[i]
    if (r && r.some((c) => String(c).trim() === HEADER_MARK)) {
      headerIdx = i
      break
    }
  }
  if (headerIdx < 0) throw new Error('没找到表头，这不像是微信支付账单文件')

  const header = rows[headerIdx].map((c) => String(c).trim())
  const at = (name: string) => header.indexOf(name)

  const iTime = at('交易时间')
  const iType = at('交易类型')
  const iParty = at('交易对方')
  const iProduct = at('商品')
  const iDir = at('收/支')
  const iAmount = at('金额(元)')
  const iStatus = at('当前状态')

  if (iTime < 0 || iDir < 0 || iAmount < 0) {
    throw new Error('账单缺少必要列（交易时间 / 收 支 / 金额）')
  }

  const txns: BillTxn[] = []
  const summary: BillSummary = { expense: 0, expenseCount: 0, income: 0, incomeCount: 0 }

  for (let i = headerIdx + 1; i < rows.length; i++) {
    const r = rows[i]
    if (!r) continue

    const time = String(r[iTime] ?? '').trim()
    if (!/^\d{4}-\d{2}-\d{2}/.test(time)) continue

    const direction = String(r[iDir] ?? '').trim()
    const rawAmount = String(r[iAmount] ?? '').replace(/[^\d.-]/g, '')
    const amount = Number(rawAmount)
    if (!Number.isFinite(amount)) continue

    txns.push({
      time,
      date: time.slice(0, 10),
      type: iType >= 0 ? String(r[iType] ?? '').trim() : '',
      counterparty: iParty >= 0 ? String(r[iParty] ?? '').trim() : '',
      product: iProduct >= 0 ? String(r[iProduct] ?? '').trim() : '',
      direction,
      amount,
      status: iStatus >= 0 ? String(r[iStatus] ?? '').trim() : '',
    })

    if (direction === '支出') {
      summary.expense += amount
      summary.expenseCount++
    } else if (direction === '收入') {
      summary.income += amount
      summary.incomeCount++
    }
  }

  summary.expense = round2(summary.expense)
  summary.income = round2(summary.income)
  return { txns, summary }
}

/** 按关键词猜一个剔除类别，用户仍可手动改 */
export function guessCategory(t: BillTxn): ExcludeCategory {
  const text = `${t.type} ${t.counterparty} ${t.product}`
  if (MEDICAL_WORDS.some((k) => text.includes(k))) return 'medical'
  if (FIXED_WORDS.some((k) => text.includes(k))) return 'fixed'
  if (t.type.includes('转账') && t.direction === '支出') return 'advance'
  return 'none'
}

/** 把支出按天聚合，忽略被剔除的与收入的 */
export function aggregateDaily(rows: ClassifiedTxn[]): { date: string; amount: number }[] {
  const m = new Map<string, number>()
  for (const r of rows) {
    if (r.direction !== '支出' || r.excluded) continue
    m.set(r.date, round2((m.get(r.date) ?? 0) + r.amount))
  }
  return [...m.entries()]
    .map(([date, amount]) => ({ date, amount }))
    .sort((a, b) => a.date.localeCompare(b.date))
}

export function round2(v: number): number {
  return Math.round(v * 100) / 100
}
