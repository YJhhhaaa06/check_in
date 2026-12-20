import type {
  ChatMessage,
  ChatThreadResponse,
  ContractShare,
  ConversationItem,
  ConversationsResponse,
  Friend,
  FriendRequest,
  FriendRequests,
  GoalInput,
  Ledger,
  MutualView,
  PendingApprovals,
  QuotedMessage,
  SharedView,
  SupervisedItem,
  ThreadDetail,
  Threads,
} from '../api'
import {
  addDays,
  budgetCheck,
  budgetView,
  buildContractView,
  buildSharedView,
  contractMutualOf,
  covers,
  effectiveEnd,
  friendList,
  getState,
  isMutualActiveToday,
  moneyText,
  mutualCurrentView,
  mutualView,
  newToken,
  nextId,
  nowSec,
  peakMonthlyUsage,
  persistState,
  resetDemo,
  shareRows,
  submissionStateOf,
  threadDetail,
  threadsView,
  todayStr,
  userView,
  type ContractRec,
  type DemoState,
  type FriendRec,
  type GoalVersion,
  type MutualInviteRec,
  type MutualRec,
  type SettlementRec,
} from './state'

const DEMO = import.meta.env.VITE_DEMO === '1'

export function isDemo(): boolean {
  return DEMO
}

export { resetDemo }

const PLACEHOLDER_IMAGE =
  'data:image/svg+xml;utf8,' +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="480" height="270"><rect width="480" height="270" fill="#f4f4f5"/><text x="240" y="140" text-anchor="middle" font-family="sans-serif" font-size="18" fill="#a1a1aa">演示承诺图片</text></svg>',
  )

export function demoPledgeImageUrl(contractId: number, version?: number): string {
  const s = getState()
  const c = s.contracts.find((x) => x.id === contractId)
  const pledge = c?.pledge
  if (pledge?.image && (version === undefined || pledge.version === version)) return pledge.image
  return PLACEHOLDER_IMAGE
}

export function demoNotificationPledgeImageUrl(notificationId: number): string {
  const s = getState()
  const n = s.notifications.find((x) => x.id === notificationId)
  if (!n?.contractId) return PLACEHOLDER_IMAGE
  const c = s.contracts.find((x) => x.id === n.contractId)
  return c?.pledge?.image ?? PLACEHOLDER_IMAGE
}

class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

function match(path: string, pattern: string): Record<string, string> | null {
  const p = path.split('/').filter(Boolean)
  const q = pattern.split('/').filter(Boolean)
  if (p.length !== q.length) return null
  const params: Record<string, string> = {}
  for (let i = 0; i < q.length; i++) {
    const seg = q[i]
    if (seg.startsWith(':')) params[seg.slice(1)] = decodeURIComponent(p[i])
    else if (seg !== p[i]) return null
  }
  return params
}

function requireAuth(s: DemoState): void {
  if (!s.authenticated) throw new ApiError(401, '请先登录')
}

function meOf(s: DemoState) {
  return s.authenticated
    ? { authenticated: true, account: s.user.account, name: s.user.name }
    : { authenticated: false, account: '', name: '' }
}

function findMyContract(s: DemoState, id: number): ContractRec {
  requireAuth(s)
  const c = s.contracts.find((x) => x.id === id && x.ownerId === s.user.id)
  if (!c) throw new ApiError(404, '合约不存在')
  return c
}

function findSharedContract(s: DemoState, id: number): ContractRec {
  requireAuth(s)
  const c = s.contracts.find((x) => x.id === id)
  if (!c) throw new ApiError(404, '合约不存在')
  if (c.ownerId !== s.user.id && !c.sharedWith.includes(s.user.id)) {
    throw new ApiError(403, '无权查看该合约')
  }
  return c
}

function newGoalKey(): string {
  return newToken().slice(0, 12)
}

function nextGoalId(s: DemoState): number {
  let max = 0
  for (const c of s.contracts) {
    for (const g of c.goals) if (g.id > max) max = g.id
  }
  return max + 1
}

function hasMutualFor(s: DemoState, contractId: number): boolean {
  return s.mutuals.some(
    (m) =>
      (m.contractAId === contractId || m.contractBId === contractId) && m.status === 'active',
  )
}

function goalNameOf(c: ContractRec, key: string, date: string): string {
  const onDay = c.goals.find((g) => g.key === key && covers(g, date))
  if (onDay) return onDay.name
  return c.goals.find((g) => g.key === key)?.name ?? key
}

function ledgerOf(c: ContractRec): Ledger {
  const entries = [...c.ledger].sort((a, b) => (a.date < b.date ? 1 : -1))
  return { entries, total: entries.reduce((sum, e) => sum + e.amount, 0) }
}

function endMutualForContract(s: DemoState, contractId: number, end: string): void {
  for (const m of s.mutuals) {
    if (m.status !== 'active') continue
    if (m.contractAId !== contractId && m.contractBId !== contractId) continue
    m.status = 'ended'
    m.effectiveTo = end
  }
}

function peerInfo(s: DemoState, peerId: number) {
  const f = s.friends.find((x) => x.id === peerId)
  const u = userView(s, peerId)
  return { id: peerId, account: u.account, name: u.name, isFriend: !!f }
}

function quoteOf(s: DemoState, id: number): QuotedMessage | null {
  const m = s.chats.find((x) => x.id === id)
  if (!m) return null
  return {
    id: m.id,
    senderId: m.senderId,
    content: m.recalled ? '' : m.content,
    recalled: m.recalled,
  }
}

function toChatMessage(s: DemoState, m: DemoState['chats'][number]): ChatMessage {
  const out: ChatMessage = {
    id: m.id,
    senderId: m.senderId,
    content: m.recalled ? '' : m.content,
    quoted: m.quotedId ? quoteOf(s, m.quotedId) : null,
    recalled: m.recalled,
    createdAt: m.createdAt,
  }
  if (m.clientMsgId) out.clientMsgId = m.clientMsgId
  return out
}

async function fileToDataUrl(file: File): Promise<string> {
  const raw = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(new ApiError(400, '读取图片失败'))
    reader.readAsDataURL(file)
  })
  if (file.size <= 200 * 1024) return raw
  try {
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image()
      el.onload = () => resolve(el)
      el.onerror = () => reject(new Error('图片解析失败'))
      el.src = raw
    })
    const max = 900
    const scale = Math.min(1, max / Math.max(img.width, img.height))
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.width * scale))
    canvas.height = Math.max(1, Math.round(img.height * scale))
    const ctx = canvas.getContext('2d')
    if (!ctx) return raw
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    return canvas.toDataURL('image/jpeg', 0.82)
  } catch {
    return raw
  }
}

// ---------- 路由处理 ----------

async function route(
  method: string,
  path: string,
  _query: URLSearchParams,
  body: unknown,
): Promise<unknown> {
  const s = getState()
  const today = todayStr()

  // ----- 认证 -----
  if (method === 'GET' && path === '/api/auth/me') return meOf(s)

  if (method === 'POST' && path === '/api/auth/register') {
    const b = body as { account?: string; password?: string } | undefined
    const account = (b?.account ?? '').trim()
    if (!account) throw new ApiError(400, '账号不能为空')
    if ((b?.password ?? '').length < 8) throw new ApiError(400, '密码至少 8 位')
    s.authenticated = true
    s.user.account = account
    return meOf(s)
  }

  if (method === 'POST' && path === '/api/auth/login') {
    const b = body as { account?: string; password?: string } | undefined
    const account = (b?.account ?? '').trim()
    if (!account) throw new ApiError(400, '请输入账号')
    if ((b?.password ?? '').length < 8) {
      throw new ApiError(400, '账号或密码错误（演示环境输入任意 8 位以上密码即可）')
    }
    s.authenticated = true
    s.user.account = account
    return meOf(s)
  }

  if (method === 'POST' && path === '/api/auth/logout') {
    s.authenticated = false
    return { ok: true }
  }

  if (method === 'POST' && path === '/api/auth/password') {
    requireAuth(s)
    const b = body as { currentPassword?: string; newPassword?: string } | undefined
    if ((b?.newPassword ?? '').length < 8) throw new ApiError(400, '新密码至少 8 位')
    return meOf(s)
  }

  if (method === 'PATCH' && path === '/api/auth/me') {
    requireAuth(s)
    const b = body as { name?: string } | undefined
    const name = (b?.name ?? '').trim()
    if (!name) throw new ApiError(400, '昵称不能为空')
    if ([...name].length > 24) throw new ApiError(400, '昵称最多 24 个字符')
    s.user.name = name
    return meOf(s)
  }

  // ----- 预算 -----
  if (method === 'GET' && path === '/api/budget') {
    requireAuth(s)
    return budgetView(s)
  }

  if (method === 'PUT' && path === '/api/budget') {
    requireAuth(s)
    const b = body as { monthlyBudget?: number } | undefined
    const amount = Math.round(b?.monthlyBudget ?? 0)
    if (amount <= 0) throw new ApiError(400, '每月可花额度必须大于 0')
    const { peak, label } = peakMonthlyUsage(s)
    if (amount < peak) {
      throw new ApiError(400, `${label}已经承诺了 ¥${moneyText(peak)}，每月可花不能低于它`)
    }
    s.budget = amount
    return budgetView(s)
  }

  // ----- 合约列表与创建 -----
  if (method === 'GET' && path === '/api/contracts') {
    if (!s.authenticated) return []
    const list = s.contracts
      .filter((c) => c.ownerId === s.user.id)
      .sort((a, b) => (a.startDate < b.startDate ? 1 : a.startDate > b.startDate ? -1 : b.id - a.id))
    return list.map((c) => buildContractView(s, c))
  }

  if (method === 'POST' && path === '/api/contracts') {
    requireAuth(s)
    const b = body as
      | {
          title?: string
          initialQuota?: number
          periodDays?: number
          startDate?: string
          strict?: boolean
          goals?: GoalInput[]
        }
      | undefined
    const title = (b?.title ?? '').trim()
    if (!title || [...title].length > 128) throw new ApiError(400, '合约名不能为空，且不超过 128 字')
    const initialQuota = Math.round(b?.initialQuota ?? 0)
    if (initialQuota < 0) throw new ApiError(400, '初始额度不能为负数')
    const periodDays = Math.round(b?.periodDays ?? 0)
    if (periodDays < 1 || periodDays > 90) throw new ApiError(400, '周期天数需在 1–90 之间')
    const startDate = b?.startDate ?? ''
    if (!/^\d{4}-\d{2}-\d{2}$/.test(startDate)) {
      throw new ApiError(400, '起始日期格式应为 YYYY-MM-DD')
    }
    if (startDate < today) throw new ApiError(400, '起始日不能早于今天')
    const rawGoals = b?.goals ?? []
    if (!rawGoals.length) throw new ApiError(400, '至少要有一个目标')
    if (rawGoals.length > 12) throw new ApiError(400, '一个合约最多 12 个目标')

    let gid = nextGoalId(s)
    const goals: GoalVersion[] = []
    for (const rg of rawGoals) {
      const name = (rg.name ?? '').trim()
      if (!name) throw new ApiError(400, '目标名不能为空')
      if ([...name].length > 64) throw new ApiError(400, '目标名不能超过 64 字')
      const quota = Math.round(rg.dailyQuota ?? 0)
      if (quota <= 0) throw new ApiError(400, '每个目标的每日额度必须大于 0')
      goals.push({ id: gid++, key: newGoalKey(), name, quota, from: startDate })
    }
    const end = addDays(startDate, periodDays - 1)
    for (const c of s.contracts) {
      if (c.ownerId !== s.user.id) continue
      const cEnd = c.abandonedOn ?? addDays(c.startDate, c.periodDays - 1)
      if (c.startDate <= end && cEnd >= startDate) {
        throw new ApiError(400, `同一时间只能有一个合约，「${c.title}」占着 ${c.startDate} 至 ${cEnd}`)
      }
    }
    const msg = budgetCheck(s, null, initialQuota, startDate, end, goals)
    if (msg) throw new ApiError(400, msg)

    const rec: ContractRec = {
      id: nextId(s),
      ownerId: s.user.id,
      title,
      periodDays,
      startDate,
      initialQuota,
      status: 'active',
      strict: !!b?.strict,
      extensionUsed: false,
      goals,
      checkins: [],
      ledger: [],
      sharedWith: [],
      createdAt: nowSec(),
    }
    s.contracts.unshift(rec)
    return buildContractView(s, rec)
  }

  // ----- 合约详情 -----
  {
    const params = match(path, '/api/contracts/:id')
    if (params && method === 'GET') {
      return buildContractView(s, findMyContract(s, Number(params.id)))
    }
    if (params && method === 'PATCH') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改规则')
      const b = body as { title?: string } | undefined
      const title = (b?.title ?? '').trim()
      if (!title || [...title].length > 128) throw new ApiError(400, '合约名不能为空，且不超过 128 字')
      c.title = title
      return buildContractView(s, c)
    }
  }

  // ----- 承诺资料 -----
  {
    const params = match(path, '/api/contracts/:id/pledge')
    if (params && method === 'PUT') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改承诺资料')
      const form = body
      if (!(form instanceof FormData)) throw new ApiError(400, '请求格式错误')
      const text = String(form.get('text') ?? '').trim()
      if ([...text].length > 500) throw new ApiError(400, '承诺内容最多 500 字')
      const removeImage = form.get('removeImage') === 'true'
      const file = form.get('image')
      let image = removeImage ? undefined : c.pledge?.image
      if (file instanceof File && file.size > 0) {
        if (file.size > 5 * 1024 * 1024) throw new ApiError(400, '图片不能超过 5MB')
        image = await fileToDataUrl(file)
      }
      if (!text && !image) throw new ApiError(400, '请填写承诺内容或上传图片')
      const version = (c.pledge?.version ?? 0) + 1
      c.pledge = { version, text, updatedAt: today }
      if (image) c.pledge.image = image
      return buildContractView(s, c)
    }
  }

  // ----- 目标规则 -----
  {
    const params = match(path, '/api/contracts/:id/goals')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改规则')
      const b = body as GoalInput | undefined
      const name = (b?.name ?? '').trim()
      if (!name) throw new ApiError(400, '目标名不能为空')
      if ([...name].length > 64) throw new ApiError(400, '目标名不能超过 64 字')
      const quota = Math.round(b?.dailyQuota ?? 0)
      if (quota <= 0) throw new ApiError(400, '每日额度必须大于 0')
      const keys = new Set(c.goals.map((g) => g.key))
      if (keys.size >= 12) throw new ApiError(400, '一个合约最多 12 个目标')
      const tomorrow = addDays(today, 1)
      const end = addDays(c.startDate, c.periodDays - 1)
      if (tomorrow > end) throw new ApiError(400, '合约剩余天数不足，无法新增目标')
      const nextGoals: GoalVersion[] = [
        ...c.goals,
        { id: nextGoalId(s), key: newGoalKey(), name, quota, from: tomorrow },
      ]
      const msg = budgetCheck(s, c.id, c.initialQuota, c.startDate, end, nextGoals)
      if (msg) throw new ApiError(400, msg)
      c.goals = nextGoals
      return buildContractView(s, c)
    }
  }

  {
    const params = match(path, '/api/contracts/:id/goals/:key')
    if (params && method === 'PATCH') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改规则')
      const key = params.key
      if (!c.goals.some((g) => g.key === key)) throw new ApiError(404, '目标不存在')
      const b = body as GoalInput | undefined
      const name = (b?.name ?? '').trim()
      if (!name) throw new ApiError(400, '目标名不能为空')
      if ([...name].length > 64) throw new ApiError(400, '目标名不能超过 64 字')
      const quota = Math.round(b?.dailyQuota ?? 0)
      if (quota <= 0) throw new ApiError(400, '每日额度必须大于 0')
      const tomorrow = addDays(today, 1)
      const end = addDays(c.startDate, c.periodDays - 1)
      if (tomorrow > end) throw new ApiError(400, '合约剩余天数不足，无法修改目标')
      const kept: GoalVersion[] = []
      for (const g of c.goals) {
        if (g.key !== key) {
          kept.push(g)
          continue
        }
        if (g.from > today) continue // 还没生效的待生效版本直接替换
        if (!g.to || g.to > today) kept.push({ ...g, to: today })
        else kept.push(g)
      }
      kept.push({ id: nextGoalId(s), key, name, quota, from: tomorrow })
      const msg = budgetCheck(s, c.id, c.initialQuota, c.startDate, end, kept)
      if (msg) throw new ApiError(400, msg)
      c.goals = kept
      return buildContractView(s, c)
    }
    if (params && method === 'DELETE') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改规则')
      const key = params.key
      if (!c.goals.some((g) => g.key === key)) throw new ApiError(404, '目标不存在')
      const activeKeys = new Set<string>()
      const nextGoals: GoalVersion[] = []
      for (const g of c.goals) {
        if (g.key !== key) {
          nextGoals.push(g)
          if (covers(g, today) || covers(g, addDays(today, 1))) activeKeys.add(g.key)
          continue
        }
        if (g.from > today) continue
        if (!g.to || g.to > today) nextGoals.push({ ...g, to: today })
        else nextGoals.push(g)
      }
      if (activeKeys.size === 0) throw new ApiError(400, '至少保留一个目标')
      c.goals = nextGoals
      return buildContractView(s, c)
    }
  }

  // ----- 严格模式 / 延期 / 退出 / 认输 -----
  {
    const params = match(path, '/api/contracts/:id/strict')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改规则')
      const b = body as { enabled?: boolean } | undefined
      if (!b?.enabled) throw new ApiError(409, '严格模式不能直接关闭，只能和平退出合约')
      c.strict = true
      return buildContractView(s, c)
    }
  }

  {
    const params = match(path, '/api/contracts/:id/extension')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '当前状态不能延期')
      if (c.extensionUsed) throw new ApiError(409, '延期机会已用完')
      const end = effectiveEnd(c)
      const due = c.extendedDueDate ?? end
      const state = submissionStateOf(c.status, end, due, today)
      if (state !== 'due' && state !== 'overdue') throw new ApiError(409, '当前不在可延期阶段')
      c.extensionUsed = true
      c.extendedDueDate = addDays(due, 7)
      return buildContractView(s, c)
    }
  }

  {
    const params = match(path, '/api/contracts/:id/abandon')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      const end = addDays(c.startDate, c.periodDays - 1)
      if (c.status === 'active') {
        if (today < c.startDate) throw new ApiError(400, '合约还没开始，不能退出')
        c.status = 'abandoned'
        c.abandonedOn = today
        endMutualForContract(s, c.id, today)
        return buildContractView(s, c)
      }
      if (c.status === 'failed' && !c.abandonedOn && today <= end) {
        c.abandonedOn = today
        return buildContractView(s, c)
      }
      throw new ApiError(409, '当前合约状态不能退出')
    }
  }

  {
    const params = match(path, '/api/contracts/:id/concede')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '只有进行中的合约可以认输')
      const v = buildContractView(s, c)
      if (v.ledgerTotal <= v.finalCeiling) {
        throw new ApiError(400, '按当前手记还追得回，不需要认输')
      }
      c.status = 'failed'
      c.failedOn = today
      c.failedSpent = v.ledgerTotal
      c.failedUnlocked = v.unlocked
      c.failedTotalQuota = v.totalQuota
      c.failedCeiling = v.finalCeiling
      return buildContractView(s, c)
    }
  }

  // ----- 打卡 -----
  {
    const params = match(path, '/api/contracts/:id/checkins')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active' && c.status !== 'failed') {
        throw new ApiError(409, '合约已结束，不能打卡')
      }
      const end = addDays(c.startDate, c.periodDays - 1)
      if (today < c.startDate || today > end) throw new ApiError(400, '今天不在合约周期内')
      const b = body as { goalKeys?: string[] } | undefined
      const keys = b?.goalKeys ?? []
      const mutual = isMutualActiveToday(s, c)
      for (const key of keys) {
        const g = c.goals.find((x) => x.key === key && covers(x, today))
        if (!g) throw new ApiError(400, '目标今天不生效')
        const existing = c.checkins.find((x) => x.date === today && x.goalKey === key)
        if (existing && (existing.status === 'approved' || existing.status === 'pending')) continue
        if (existing) {
          existing.status = mutual && c.status !== 'failed' ? 'pending' : 'approved'
          existing.quota = g.quota
          existing.resubmitCount += 1
          existing.createdAt = nowSec()
        } else {
          c.checkins.push({
            id: nextId(s),
            date: today,
            goalKey: key,
            quota: g.quota,
            status: mutual && c.status !== 'failed' ? 'pending' : 'approved',
            resubmitCount: 0,
            createdAt: nowSec(),
          })
        }
      }
      return buildContractView(s, c)
    }
  }

  {
    const params = match(path, '/api/contracts/:id/checkins/:key')
    if (params && method === 'DELETE') {
      const c = findMyContract(s, Number(params.id))
      const idx = c.checkins.findIndex((x) => x.date === today && x.goalKey === params.key)
      if (idx >= 0) {
        const ck = c.checkins[idx]
        if (ck.status === 'approved' && isMutualActiveToday(s, c)) {
          throw new ApiError(409, '互相监督下已确认的打卡不可撤回')
        }
        if (ck.status === 'approved' || ck.status === 'pending') c.checkins.splice(idx, 1)
      }
      return buildContractView(s, c)
    }
  }

  // ----- 手记 -----
  {
    const params = match(path, '/api/contracts/:id/ledger')
    if (params && method === 'GET') {
      const c = findMyContract(s, Number(params.id))
      return ledgerOf(c)
    }
  }

  {
    const params = match(path, '/api/contracts/:id/ledger/:date')
    if (params && (method === 'PUT' || method === 'DELETE')) {
      const c = findMyContract(s, Number(params.id))
      const end = addDays(c.startDate, c.periodDays - 1)
      const editable = c.status === 'active' && c.startDate <= today && today <= end
      if (!editable) throw new ApiError(409, '当前合约不能修改手记')
      const date = params.date
      if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) throw new ApiError(400, '日期格式错误')
      if (date < c.startDate || date > today || date > end) {
        throw new ApiError(400, '只能记录合约周期内且不晚于今天的支出')
      }
      if (method === 'PUT') {
        const b = body as { amount?: number } | undefined
        const amount = Math.round(b?.amount ?? 0)
        if (amount <= 0) throw new ApiError(400, '金额必须大于 0')
        const existing = c.ledger.find((e) => e.date === date)
        if (existing) existing.amount = amount
        else c.ledger.push({ date, amount })
      } else {
        c.ledger = c.ledger.filter((e) => e.date !== date)
      }
      return ledgerOf(c)
    }
  }

  // ----- 对账 -----
  {
    const params = match(path, '/api/contracts/:id/settlement')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (c.status === 'settled') throw new ApiError(409, '合约已结算，不能重复对账')
      if (c.status === 'failed') throw new ApiError(409, '合约已认输，不需要对账')
      const start = c.startDate
      const end = effectiveEnd(c)
      if (c.status === 'abandoned' && c.abandonedOn && today <= end) {
        throw new ApiError(400, '今天仍是合约最后一天，明天可提交最终对账')
      }
      if (today < start) throw new ApiError(400, '合约还没开始，不能对账')
      const provisional = c.status === 'active' && today <= end
      const cutoff = provisional ? today : end
      const b = body as { dailyTotals?: { date: string; amount: number }[] } | undefined
      let total = 0
      for (const d of b?.dailyTotals ?? []) {
        if (!/^\d{4}-\d{2}-\d{2}$/.test(d.date) || !(d.amount > 0)) continue
        if (d.date < start || d.date > cutoff) continue
        total += Math.round(d.amount)
      }
      const v = buildContractView(s, c)
      const over = Math.max(0, total - v.unlocked)
      const base: SettlementRec = {
        totalSpent: total,
        unlocked: v.unlocked,
        over,
        earned: v.earned,
        possible: v.possible,
        completionRate: v.completionRate,
        fullDays: v.fullDays,
        elapsed: v.elapsed,
        verdict: '',
        threshold: 60,
        provisional,
        finalCeiling: v.finalCeiling,
        lost: v.lost,
        recoverable: total <= v.finalCeiling,
      }
      if (provisional) return base

      const overspent = total > v.unlocked
      const lowCompletion = v.completionRate < 60
      const verdict =
        overspent && lowCompletion
          ? 'both'
          : overspent
            ? 'overspend'
            : lowCompletion
              ? 'low_completion'
              : 'pass'
      c.settlement = { ...base, verdict, provisional: false, recoverable: !overspent }
      c.settled = true
      c.verdict = verdict
      if (c.status !== 'abandoned') c.status = 'settled'
      for (const ck of c.checkins) {
        if (ck.status === 'pending') ck.status = 'expired'
      }
      endMutualForContract(s, c.id, end)
      // 真实后端会通知监督者；演示环境里当前用户是合约所有者，无需通知自己
      return c.settlement
    }
    if (params && method === 'GET') {
      const c = findMyContract(s, Number(params.id))
      if (!c.settlement) throw new ApiError(404, '尚未对账')
      const v = buildContractView(s, c)
      return {
        ...c.settlement,
        elapsed: v.elapsed,
        fullDays: v.fullDays,
        earned: v.earned,
        possible: v.possible,
        threshold: 60,
        finalCeiling: c.settlement.unlocked,
        lost: v.lost,
        recoverable: c.settlement.over === 0,
      }
    }
  }

  // ----- 只读分享链接 -----
  {
    const params = match(path, '/api/contracts/:id/supervisor')
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (!c.shareToken) c.shareToken = newToken()
      return { token: c.shareToken }
    }
  }

  {
    const params = match(path, '/api/share/:token')
    if (params && method === 'GET') {
      const c = s.contracts.find((x) => x.shareToken === params.token)
      if (!c) throw new ApiError(404, '链接无效或已失效')
      return buildSharedView(s, c, 0)
    }
  }

  // ----- 监督者分享 -----
  {
    const params = match(path, '/api/contracts/:id/shares')
    if (params && method === 'GET') {
      const c = findMyContract(s, Number(params.id))
      return shareRows(s, c) as ContractShare[]
    }
    if (params && method === 'POST') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改监督者')
      const b = body as { userId?: number } | undefined
      const fid = Number(b?.userId)
      if (!s.friends.some((f) => f.id === fid)) throw new ApiError(404, '好友不存在')
      if (!c.sharedWith.includes(fid)) c.sharedWith.push(fid)
      return { ok: true }
    }
  }

  {
    const params = match(path, '/api/contracts/:id/shares/:userId')
    if (params && method === 'DELETE') {
      const c = findMyContract(s, Number(params.id))
      if (c.status !== 'active') throw new ApiError(409, '合约已结束，不能修改监督者')
      const uid = Number(params.userId)
      c.sharedWith = c.sharedWith.filter((x) => x !== uid)
      return { ok: true }
    }
  }

  // ----- 我监督的 -----
  if (method === 'GET' && path === '/api/supervised') {
    requireAuth(s)
    const list: SupervisedItem[] = s.contracts
      .filter((c) => c.ownerId !== s.user.id && c.sharedWith.includes(s.user.id))
      .map((c) => {
        const owner = userView(s, c.ownerId)
        const end = effectiveEnd(c)
        const due = c.extensionUsed && c.extendedDueDate && !c.abandonedOn ? c.extendedDueDate : end
        const rel = contractMutualOf(s, c, s.user.id)
        const item: SupervisedItem = {
          id: c.id,
          title: c.title,
          status: c.status,
          startDate: c.startDate,
          periodDays: c.periodDays,
          ownerAccount: owner.account,
          ownerName: owner.name,
          submissionState: submissionStateOf(c.status, end, due, today),
          deadline: due,
        }
        if (rel) item.mutual = true
        const pending = c.checkins.filter((x) => x.status === 'pending').length
        if (pending > 0) item.pendingApprovals = pending
        return item
      })
    return list
  }

  {
    const params = match(path, '/api/supervised/:id')
    if (params && method === 'GET') {
      const c = findSharedContract(s, Number(params.id))
      return buildSharedView(s, c, s.user.id) as SharedView
    }
  }

  // ----- 通知 -----
  if (method === 'GET' && path === '/api/messages') {
    requireAuth(s)
    return threadsView(s) as Threads
  }

  {
    const params = match(path, '/api/messages/:peerId/read')
    if (params && method === 'POST') {
      requireAuth(s)
      const peerId = Number(params.peerId)
      for (const n of s.notifications) if (n.peerId === peerId) n.read = true
      return { ok: true }
    }
  }

  {
    const params = match(path, '/api/messages/:peerId')
    if (params && method === 'GET') {
      requireAuth(s)
      return threadDetail(s, Number(params.peerId)) as ThreadDetail
    }
  }

  {
    const params = match(path, '/api/notifications/:id/read')
    if (params && method === 'POST') {
      requireAuth(s)
      const n = s.notifications.find((x) => x.id === Number(params.id))
      if (!n) throw new ApiError(404, '通知不存在')
      n.read = true
      return { ok: true }
    }
  }

  // ----- 私聊会话 -----
  if (method === 'GET' && path === '/api/conversations') {
    requireAuth(s)
    const byPeer = new Map<number, DemoState['chats']>()
    for (const m of s.chats) {
      const arr = byPeer.get(m.peerId)
      if (arr) arr.push(m)
      else byPeer.set(m.peerId, [m])
    }
    const conversations: ConversationItem[] = []
    let unreadTotal = 0
    for (const [peerId, list] of byPeer) {
      list.sort((a, b) => a.id - b.id)
      const last = list[list.length - 1]
      const readUpTo = s.chatRead[peerId] ?? 0
      const unread = list.filter((m) => m.senderId === peerId && m.id > readUpTo).length
      unreadTotal += unread
      conversations.push({
        conversationId: peerId,
        peer: peerInfo(s, peerId),
        lastMessage: toChatMessage(s, last),
        unread,
      })
    }
    conversations.sort((a, b) => b.lastMessage.createdAt - a.lastMessage.createdAt)
    return { conversations, unreadTotal } as ConversationsResponse
  }

  {
    const params = match(path, '/api/conversations/:peerId/messages')
    if (params && method === 'GET') {
      requireAuth(s)
      const peerId = Number(params.peerId)
      const beforeRaw = _query.get('before')
      const limitRaw = _query.get('limit')
      const before = beforeRaw ? Number(beforeRaw) : 0
      const limit = limitRaw && Number(limitRaw) > 0 ? Number(limitRaw) : 30
      const all = s.chats.filter((m) => m.peerId === peerId).sort((a, b) => a.id - b.id)
      const pool = before ? all.filter((m) => m.id < before) : all
      const hasMore = pool.length > limit
      const page = pool.slice(-limit)
      const res: ChatThreadResponse = {
        conversationId: peerId,
        peer: peerInfo(s, peerId),
        messages: page.map((m) => toChatMessage(s, m)),
        hasMore,
      }
      return res
    }
    if (params && method === 'POST') {
      requireAuth(s)
      const peerId = Number(params.peerId)
      const peer = peerInfo(s, peerId)
      if (!peer.isFriend) throw new ApiError(409, '你们已不是好友，无法发送消息')
      const b = body as
        | { content?: string; quoteMessageId?: number; clientMsgId?: string }
        | undefined
      const content = (b?.content ?? '').trim()
      if (!content) throw new ApiError(400, '消息内容不能为空')
      if ([...content].length > 2000) throw new ApiError(400, '消息过长（最多 2000 字）')
      if (b?.clientMsgId) {
        const dup = s.chats.find(
          (m) => m.peerId === peerId && m.senderId === s.user.id && m.clientMsgId === b.clientMsgId,
        )
        if (dup) return { message: toChatMessage(s, dup) }
      }
      let quotedId: number | undefined
      if (b?.quoteMessageId) {
        const q = s.chats.find((m) => m.id === b.quoteMessageId && m.peerId === peerId)
        if (!q) throw new ApiError(404, '引用的消息不存在')
        if (q.recalled) throw new ApiError(400, '引用的消息已撤回')
        quotedId = q.id
      }
      const rec: DemoState['chats'][number] = {
        id: nextId(s),
        peerId,
        senderId: s.user.id,
        content,
        recalled: false,
        createdAt: nowSec(),
      }
      if (quotedId !== undefined) rec.quotedId = quotedId
      if (b?.clientMsgId) rec.clientMsgId = b.clientMsgId
      s.chats.push(rec)
      return { message: toChatMessage(s, rec) }
    }
  }

  {
    const params = match(path, '/api/conversations/:peerId/read')
    if (params && method === 'POST') {
      requireAuth(s)
      const peerId = Number(params.peerId)
      let maxId = 0
      for (const m of s.chats) if (m.peerId === peerId && m.id > maxId) maxId = m.id
      s.chatRead[peerId] = maxId
      return { ok: true }
    }
  }

  {
    const params = match(path, '/api/conversations/:peerId/messages/:messageId/recall')
    if (params && method === 'POST') {
      requireAuth(s)
      const peerId = Number(params.peerId)
      const messageId = Number(params.messageId)
      const m = s.chats.find((x) => x.id === messageId && x.peerId === peerId)
      if (!m) throw new ApiError(404, '消息不存在')
      if (m.senderId !== s.user.id) throw new ApiError(403, '只能撤回自己的消息')
      if (m.recalled) throw new ApiError(409, '消息已撤回')
      if (nowSec() - m.createdAt > 120) throw new ApiError(400, '超过 2 分钟的消息不能撤回')
      m.recalled = true
      m.content = ''
      return { message: toChatMessage(s, m) }
    }
  }

  // ----- 好友 -----
  if (method === 'GET' && path === '/api/friends') {
    requireAuth(s)
    return friendList(s)
  }

  if (method === 'GET' && path === '/api/friends/requests') {
    requireAuth(s)
    return {
      incoming: s.friendRequests.incoming,
      outgoing: s.friendRequests.outgoing,
    } as FriendRequests
  }

  if (method === 'POST' && path === '/api/friends/requests') {
    requireAuth(s)
    const b = body as { account?: string } | undefined
    const account = (b?.account ?? '').trim()
    if (!account) throw new ApiError(400, '请输入对方账号')
    if (account === s.user.account) throw new ApiError(400, '不能添加自己为好友')
    if (s.friends.some((f) => f.account === account)) throw new ApiError(400, '你们已经是好友')
    if (s.friendRequests.outgoing.some((r) => r.user.account === account)) {
      throw new ApiError(409, '已发送过好友申请，等待对方接受')
    }
    const req: FriendRequest = {
      id: nextId(s),
      user: { id: nextId(s), account, name: account.split('@')[0] || account },
      createdAt: today,
    }
    s.friendRequests.outgoing.push(req)
    return req
  }

  {
    const params = match(path, '/api/friends/requests/:id/accept')
    if (params && method === 'POST') {
      requireAuth(s)
      const id = Number(params.id)
      const idx = s.friendRequests.incoming.findIndex((r) => r.id === id)
      if (idx < 0) throw new ApiError(404, '好友申请不存在')
      const req = s.friendRequests.incoming[idx]
      s.friendRequests.incoming.splice(idx, 1)
      const friend: FriendRec = { id: req.user.id, account: req.user.account, name: req.user.name }
      s.friends.push(friend)
      return { id: friend.id, account: friend.account, name: friend.name } as Friend
    }
  }

  {
    const params = match(path, '/api/friends/requests/:id/decline')
    if (params && method === 'POST') {
      requireAuth(s)
      const id = Number(params.id)
      s.friendRequests.incoming = s.friendRequests.incoming.filter((r) => r.id !== id)
      return { ok: true }
    }
  }

  {
    const params = match(path, '/api/friends/:id/remark')
    if (params && method === 'PUT') {
      requireAuth(s)
      const f = s.friends.find((x) => x.id === Number(params.id))
      if (!f) throw new ApiError(404, '好友不存在')
      const b = body as { remark?: string } | undefined
      const remark = (b?.remark ?? '').trim()
      if (!remark) throw new ApiError(400, '备注不能为空')
      if ([...remark].length > 24) throw new ApiError(400, '备注最多 24 个字符')
      f.remark = remark
      return { remark }
    }
    if (params && method === 'DELETE') {
      requireAuth(s)
      const f = s.friends.find((x) => x.id === Number(params.id))
      if (!f) throw new ApiError(404, '好友不存在')
      delete f.remark
      return { ok: true }
    }
  }

  {
    const params = match(path, '/api/friends/:id')
    if (params && method === 'DELETE') {
      requireAuth(s)
      const id = Number(params.id)
      if (!s.friends.some((f) => f.id === id)) throw new ApiError(404, '好友不存在')
      s.friends = s.friends.filter((f) => f.id !== id)
      for (const c of s.contracts) c.sharedWith = c.sharedWith.filter((x) => x !== id)
      for (const m of s.mutuals) {
        if (
          m.status === 'active' &&
          ((m.userAId === s.user.id && m.userBId === id) ||
            (m.userBId === s.user.id && m.userAId === id))
        ) {
          m.status = 'ended'
          m.effectiveTo = today
        }
      }
      return { ok: true }
    }
  }

  if (method === 'POST' && path === '/api/friends/invites') {
    requireAuth(s)
    const token = newToken()
    const expiresAt = nowSec() + 7 * 86400
    s.friendInvites.push({ token, ownerId: s.user.id, expiresAt, used: false })
    return { token, expiresAt }
  }

  {
    const params = match(path, '/api/friends/invites/:token/accept')
    if (params && method === 'POST') {
      requireAuth(s)
      const inv = s.friendInvites.find((x) => x.token === params.token)
      if (!inv || inv.used || inv.expiresAt < nowSec()) throw new ApiError(404, '邀请链接无效或已过期')
      inv.used = true
      const owner = userView(s, inv.ownerId)
      return { id: owner.id, account: owner.account, name: owner.name } as Friend
    }
  }

  {
    const params = match(path, '/api/friends/invites/:token')
    if (params && method === 'GET') {
      const inv = s.friendInvites.find((x) => x.token === params.token)
      if (!inv || inv.used || inv.expiresAt < nowSec()) throw new ApiError(404, '邀请链接无效或已过期')
      const owner = userView(s, inv.ownerId)
      return { account: owner.account, name: owner.name, expiresAt: inv.expiresAt }
    }
  }

  // ----- 互相监督 -----
  if (method === 'GET' && path === '/api/mutual') {
    requireAuth(s)
    return mutualView(s) as MutualView
  }

  if (method === 'POST' && path === '/api/mutual/invites') {
    requireAuth(s)
    const b = body as { friendId?: number } | undefined
    const friendId = Number(b?.friendId)
    const friend = s.friends.find((f) => f.id === friendId)
    if (!friend) throw new ApiError(404, '好友不存在')
    const myContract = s.contracts.find(
      (c) =>
        c.ownerId === s.user.id &&
        c.status === 'active' &&
        c.strict &&
        !hasMutualFor(s, c.id),
    )
    if (!myContract) {
      throw new ApiError(400, '需要有一个开启严格模式且未绑定互相监督的进行中合约')
    }
    const other = s.contracts.find(
      (c) =>
        c.ownerId === friendId &&
        c.status === 'active' &&
        c.strict &&
        !hasMutualFor(s, c.id),
    )
    if (!other) throw new ApiError(400, '对方当前没有可互相监督的严格模式合约')
    const dup = s.mutualInvites.find(
      (i) => i.status === 'pending' && i.fromUserId === s.user.id && i.toUserId === friendId,
    )
    if (dup) throw new ApiError(409, '已向对方发出邀请，等待接受')
    const inv: MutualInviteRec = {
      id: nextId(s),
      fromUserId: s.user.id,
      toUserId: friendId,
      myContractId: myContract.id,
      otherContractId: other.id,
      status: 'pending',
      createdAt: nowSec(),
    }
    s.mutualInvites.push(inv)
    return { id: inv.id, status: 'pending' }
  }

  {
    const params = match(path, '/api/mutual/invites/:id/accept')
    if (params && method === 'POST') {
      requireAuth(s)
      const inv = s.mutualInvites.find((i) => i.id === Number(params.id) && i.toUserId === s.user.id)
      if (!inv || inv.status !== 'pending') throw new ApiError(404, '邀请不存在或已处理')
      inv.status = 'accepted'
      const rel: MutualRec = {
        id: nextId(s),
        contractAId: inv.otherContractId,
        contractBId: inv.myContractId,
        userAId: inv.fromUserId,
        userBId: inv.toUserId,
        status: 'active',
        invitedBy: inv.fromUserId,
        effectiveFrom: addDays(today, 1),
        createdAt: nowSec(),
      }
      s.mutuals.push(rel)
      return { ok: true, effectiveFrom: rel.effectiveFrom }
    }
  }

  {
    const params = match(path, '/api/mutual/invites/:id/decline')
    if (params && method === 'POST') {
      requireAuth(s)
      const inv = s.mutualInvites.find((i) => i.id === Number(params.id) && i.toUserId === s.user.id)
      if (!inv || inv.status !== 'pending') throw new ApiError(404, '邀请不存在或已处理')
      inv.status = 'declined'
      return { ok: true }
    }
  }

  {
    const params = match(path, '/api/mutual/invites/:id')
    if (params && method === 'DELETE') {
      requireAuth(s)
      const inv = s.mutualInvites.find((i) => i.id === Number(params.id) && i.fromUserId === s.user.id)
      if (!inv || inv.status !== 'pending') throw new ApiError(404, '邀请不存在或已处理')
      inv.status = 'cancelled'
      return { ok: true }
    }
  }

  if (method === 'POST' && path === '/api/mutual/end') {
    requireAuth(s)
    const current = mutualCurrentView(s)
    if (!current) throw new ApiError(404, '当前没有互相监督关系')
    const rel = s.mutuals.find((m) => m.id === current.id)
    if (!rel) throw new ApiError(404, '当前没有互相监督关系')
    rel.status = 'ended'
    rel.effectiveTo = today
    return { ok: true, effectiveTo: today }
  }

  if (method === 'GET' && path === '/api/mutual/pending') {
    requireAuth(s)
    const current = mutualCurrentView(s)
    const groups: PendingApprovals['groups'] = []
    if (current) {
      const partnerContract = s.contracts.find((c) => c.id === current.partnerContractId)
      if (partnerContract) {
        const pending = partnerContract.checkins.filter((c) => c.status === 'pending')
        const dates = [...new Set(pending.map((p) => p.date))]
        for (const date of dates) {
          groups.push({
            contractId: partnerContract.id,
            contractTitle: partnerContract.title,
            owner: current.partner,
            date,
            lastConfirmDate: today,
            items: pending
              .filter((p) => p.date === date)
              .map((p) => ({
                id: p.id,
                goalKey: p.goalKey,
                goalName: goalNameOf(partnerContract, p.goalKey, p.date),
                quota: p.quota,
                resubmitCount: p.resubmitCount,
                submittedAt: p.createdAt,
              })),
          })
        }
      }
    }
    const res: PendingApprovals = {
      groups,
      total: groups.reduce((n, g) => n + g.items.length, 0),
    }
    return res
  }

  if (method === 'POST' && path === '/api/mutual/checkins/decisions') {
    requireAuth(s)
    const b = body as { items?: { id: number; decision: 'approved' | 'rejected' }[] } | undefined
    let approved = 0
    let rejected = 0
    for (const it of b?.items ?? []) {
      for (const c of s.contracts) {
        if (c.ownerId === s.user.id) continue
        if (!c.sharedWith.includes(s.user.id)) continue
        const ck = c.checkins.find((x) => x.id === it.id && x.status === 'pending')
        if (!ck) continue
        if (it.decision === 'approved') {
          ck.status = 'approved'
          approved++
        } else {
          ck.status = 'rejected'
          rejected++
        }
      }
    }
    return { ok: true, approved, rejected }
  }

  // 未匹配到的接口按 404 处理
  throw new ApiError(404, `演示环境未实现该接口：${method} ${path}`)
}

// ---------- 安装拦截 ----------

export function installDemo(): void {
  if (typeof window === 'undefined') return
  const w = window as unknown as { __checkinDemoInstalled?: boolean }
  if (w.__checkinDemoInstalled) return
  w.__checkinDemoInstalled = true

  const realFetch = window.fetch.bind(window)
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const rawUrl =
      typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    let url: URL
    try {
      url = new URL(rawUrl, window.location.origin)
    } catch {
      return realFetch(input, init)
    }
    if (!url.pathname.startsWith('/api/')) return realFetch(input, init)

    const method = (
      init?.method ?? (input instanceof Request ? input.method : 'GET')
    ).toUpperCase()
    let body: unknown = undefined
    if (init?.body instanceof FormData) {
      body = init.body
    } else if (typeof init?.body === 'string' && init.body) {
      try {
        body = JSON.parse(init.body)
      } catch {
        body = undefined
      }
    }

    await sleep(80)
    try {
      const data = await route(method, url.pathname, url.searchParams, body)
      if (method !== 'GET') persistState()
      return new Response(JSON.stringify(data), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    } catch (e) {
      if (e instanceof ApiError) {
        return new Response(JSON.stringify({ error: e.message }), {
          status: e.status,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response(
        JSON.stringify({ error: (e as Error).message || '演示环境处理失败' }),
        { status: 500, headers: { 'Content-Type': 'application/json' } },
      )
    }
  }

  // 静态站点没有 SSE 后端：用不报错、不重连的桩替代，避免前端反复重连
  class DemoEventSource {
    static readonly CONNECTING = 0
    static readonly OPEN = 1
    static readonly CLOSED = 2
    readonly CONNECTING = 0
    readonly OPEN = 1
    readonly CLOSED = 2
    readonly url: string
    readonly withCredentials = false
    readyState = 1
    onopen: ((ev: Event) => void) | null = null
    onerror: ((ev: Event) => void) | null = null
    onmessage: ((ev: MessageEvent) => void) | null = null
    constructor(url: string) {
      this.url = url
      setTimeout(() => {
        if (this.readyState === 1) this.onopen?.(new Event('open'))
      }, 0)
    }
    addEventListener(): void {}
    removeEventListener(): void {}
    dispatchEvent(): boolean {
      return true
    }
    close(): void {
      this.readyState = 2
    }
  }
  window.EventSource = DemoEventSource as unknown as typeof EventSource
}
