import type {
  BudgetInfo,
  Contract,
  ContractShare,
  DayCell,
  DayGoal,
  DayGoals,
  Friend,
  Goal,
  MutualUser,
  MutualView,
  Pledge,
  SharedView,
  Supervisor,
  ThreadDetail,
  ThreadItem,
  Threads,
  MessageDay,
  MessageItem,
} from '../api'

// ---------- 基础类型 ----------

export interface GoalVersion {
  id: number
  key: string
  name: string
  quota: number
  from: string
  to?: string
}

export type CheckinStatus = 'approved' | 'pending' | 'rejected' | 'expired'

export interface CheckinRec {
  id: number
  date: string
  goalKey: string
  quota: number
  status: CheckinStatus
  resubmitCount: number
  createdAt: number
}

export interface LedgerRec {
  date: string
  amount: number
}

export interface PledgeRec {
  version: number
  text: string
  image?: string
  updatedAt: string
}

export interface SettlementRec {
  totalSpent: number
  unlocked: number
  over: number
  earned: number
  possible: number
  completionRate: number
  fullDays: number
  elapsed: number
  verdict: string
  threshold: number
  provisional: boolean
  finalCeiling: number
  lost: number
  recoverable: boolean
}

export interface ContractRec {
  id: number
  ownerId: number
  title: string
  periodDays: number
  startDate: string
  initialQuota: number
  status: 'active' | 'settled' | 'failed' | 'abandoned'
  strict: boolean
  extensionUsed: boolean
  extendedDueDate?: string
  abandonedOn?: string
  failedOn?: string
  failedSpent?: number
  failedUnlocked?: number
  failedTotalQuota?: number
  failedCeiling?: number
  verdict?: string
  settled?: boolean
  goals: GoalVersion[]
  checkins: CheckinRec[]
  pledge?: PledgeRec
  ledger: LedgerRec[]
  sharedWith: number[]
  shareToken?: string
  mutualId?: number
  settlement?: SettlementRec
  createdAt: number
}

export interface UserRec {
  id: number
  account: string
  name: string
}

export interface FriendRec {
  id: number
  account: string
  name: string
  remark?: string
}

export interface FriendRequestRec {
  id: number
  user: { id: number; account: string; name: string }
  createdAt: string
}

export interface NotificationRec {
  id: number
  peerId: number
  type: string
  severity: 'info' | 'warn' | 'critical'
  body: string
  contractId?: number
  pledgeVersion?: number
  createdAt: number
  read: boolean
}

export interface ChatMessageRec {
  id: number
  peerId: number
  senderId: number
  content: string
  quotedId?: number
  recalled: boolean
  createdAt: number
  clientMsgId?: string
}

export interface MutualRec {
  id: number
  contractAId: number
  contractBId: number
  userAId: number
  userBId: number
  status: 'active' | 'ended'
  invitedBy: number
  effectiveFrom?: string
  effectiveTo?: string
  createdAt: number
}

export interface MutualInviteRec {
  id: number
  fromUserId: number
  toUserId: number
  myContractId: number
  otherContractId: number
  status: 'pending' | 'accepted' | 'declined' | 'cancelled'
  createdAt: number
}

export interface DemoState {
  seedDay: string
  authenticated: boolean
  user: UserRec
  budget: number
  friends: FriendRec[]
  friendRequests: { incoming: FriendRequestRec[]; outgoing: FriendRequestRec[] }
  friendInvites: { token: string; ownerId: number; expiresAt: number; used: boolean }[]
  contracts: ContractRec[]
  notifications: NotificationRec[]
  chats: ChatMessageRec[]
  chatRead: Record<number, number>
  mutuals: MutualRec[]
  mutualInvites: MutualInviteRec[]
  seq: number
}

// ---------- 日期与金额工具 ----------

const DAY_MS = 86400000

export function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

export function fmtDate(d: Date): string {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
}

export function todayStr(): string {
  return fmtDate(new Date())
}

export function parseDate(s: string): Date {
  return new Date(s + 'T00:00:00')
}

export function addDays(s: string, n: number): string {
  const d = parseDate(s)
  d.setDate(d.getDate() + n)
  return fmtDate(d)
}

export function diffDays(a: string, b: string): number {
  return Math.round((parseDate(b).getTime() - parseDate(a).getTime()) / DAY_MS)
}

export function nowSec(): number {
  return Math.floor(Date.now() / 1000)
}

export function monthLabel(d: Date): string {
  return `${d.getFullYear()} 年 ${d.getMonth() + 1} 月`
}

export function moneyText(cents: number): string {
  const v = (cents / 100).toFixed(2)
  return v.endsWith('.00') ? v.slice(0, -3) : v
}

// ---------- 持久化 ----------

const STORAGE_KEY = 'checkin-demo-v1'

let state: DemoState | null = null

export function getState(): DemoState {
  if (!state) state = loadState()
  return state
}

function loadState(): DemoState {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw) as DemoState
      if (parsed && parsed.seedDay === todayStr() && Array.isArray(parsed.contracts)) {
        return parsed
      }
    }
  } catch {
    // 损坏的本地数据直接丢弃，回到初始演示状态
  }
  const fresh = createSeed()
  persistState(fresh)
  return fresh
}

export function persistState(next: DemoState = getState()): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    // 本地存储写满时保留内存状态，不影响当前体验
  }
}

export function resetDemo(): void {
  try {
    localStorage.removeItem(STORAGE_KEY)
  } catch {
    // 忽略
  }
  state = null
}

export function nextId(s: DemoState): number {
  s.seq += 1
  return s.seq
}

export function newToken(): string {
  const bytes = new Uint8Array(8)
  if (globalThis.crypto?.getRandomValues) {
    globalThis.crypto.getRandomValues(bytes)
  } else {
    for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256)
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

// ---------- 初始演示数据 ----------

function atHour(date: string, hour: number): number {
  return Math.floor(parseDate(date).getTime() / 1000) + hour * 3600
}

export function createSeed(): DemoState {
  const today = todayStr()
  const d = (n: number) => addDays(today, n)
  const now = nowSec()
  const start = d(-9)
  const historyStart = d(-45)
  const partnerStart = d(-9)
  const chenStart = d(-5)

  const word = { id: 1, key: 'g_word', name: '背单词 30 分钟', quota: 3000, from: start }
  const run = { id: 2, key: 'g_run', name: '跑步 3 公里', quota: 2000, from: start }
  const sleep = { id: 3, key: 'g_sleep', name: '23:30 前睡觉', quota: 1000, from: start }

  // 过去 9 天的打卡：制造少量断签，让完成率、断签损失和日历都有内容
  const checkins: CheckinRec[] = []
  let ckId = 1
  const addCk = (date: string, g: GoalVersion, status: CheckinStatus = 'approved') => {
    checkins.push({
      id: ckId++,
      date,
      goalKey: g.key,
      quota: g.quota,
      status,
      resubmitCount: 0,
      createdAt: atHour(date, 21),
    })
  }
  const plan: string[][] = [
    ['g_word', 'g_run', 'g_sleep'],
    ['g_word', 'g_run', 'g_sleep'],
    ['g_word', 'g_run'],
    ['g_word', 'g_run', 'g_sleep'],
    ['g_word'],
    ['g_word', 'g_run', 'g_sleep'],
    ['g_word', 'g_run', 'g_sleep'],
    ['g_word', 'g_sleep'],
    ['g_word', 'g_run', 'g_sleep'],
  ]
  plan.forEach((keys, i) => {
    const date = addDays(start, i)
    for (const g of [word, run, sleep]) {
      if (keys.includes(g.key)) addCk(date, g)
    }
  })

  // 历史合约：30 天前结束，已对账（超支违约）
  const hWord = { id: 11, key: 'h_word', name: '背单词 20 分钟', quota: 2000, from: historyStart }
  const hRun = { id: 12, key: 'h_run', name: '跑步 2 公里', quota: 1000, from: historyStart }
  const historyCheckins: CheckinRec[] = []
  for (let i = 0; i < 30; i++) {
    const date = addDays(historyStart, i)
    if (i % 10 === 7) continue
    historyCheckins.push({
      id: ckId++,
      date,
      goalKey: hWord.key,
      quota: hWord.quota,
      status: 'approved',
      resubmitCount: 0,
      createdAt: atHour(date, 21),
    })
    if (i % 10 !== 4) {
      historyCheckins.push({
        id: ckId++,
        date,
        goalKey: hRun.key,
        quota: hRun.quota,
        status: 'approved',
        resubmitCount: 0,
        createdAt: atHour(date, 21),
      })
    }
  }

  // 伙伴林小雨的合约：今天有 2 项待我确认的打卡
  const pEarly = { id: 21, key: 'p_early', name: '早起 7:00', quota: 2500, from: partnerStart }
  const pTea = { id: 22, key: 'p_tea', name: '不喝奶茶', quota: 1500, from: partnerStart }
  const partnerCheckins: CheckinRec[] = []
  for (let i = 0; i < 9; i++) {
    const date = addDays(partnerStart, i)
    if (i === 5) continue
    partnerCheckins.push({
      id: ckId++,
      date,
      goalKey: pEarly.key,
      quota: pEarly.quota,
      status: 'approved',
      resubmitCount: 0,
      createdAt: atHour(date, 22),
    })
    if (i !== 2 && i !== 7) {
      partnerCheckins.push({
        id: ckId++,
        date,
        goalKey: pTea.key,
        quota: pTea.quota,
        status: 'approved',
        resubmitCount: 0,
        createdAt: atHour(date, 22),
      })
    }
  }
  partnerCheckins.push({
    id: 2001,
    date: today,
    goalKey: pEarly.key,
    quota: pEarly.quota,
    status: 'pending',
    resubmitCount: 0,
    createdAt: now - 1800,
  })
  partnerCheckins.push({
    id: 2002,
    date: today,
    goalKey: pTea.key,
    quota: pTea.quota,
    status: 'pending',
    resubmitCount: 0,
    createdAt: now - 1700,
  })

  // 好友陈默的合约
  const cQuestion = { id: 31, key: 'c_q', name: '刷题 50 道', quota: 2000, from: chenStart }
  const cReview = { id: 32, key: 'c_r', name: '复盘错题', quota: 1000, from: chenStart }
  const chenCheckins: CheckinRec[] = []
  for (let i = 0; i < 5; i++) {
    const date = addDays(chenStart, i)
    for (const g of [cQuestion, cReview]) {
      chenCheckins.push({
        id: ckId++,
        date,
        goalKey: g.key,
        quota: g.quota,
        status: 'approved',
        resubmitCount: 0,
        createdAt: atHour(date, 22),
      })
    }
  }

  const contracts: ContractRec[] = [
    {
      id: 1,
      ownerId: 1,
      title: '12 月自律挑战',
      periodDays: 30,
      startDate: start,
      initialQuota: 30000,
      status: 'active',
      strict: true,
      extensionUsed: false,
      goals: [word, run, sleep],
      checkins,
      pledge: {
        version: 1,
        text: '每天进步一点点，把自律变成花钱的底气。\n这个月不再冲动消费。',
        updatedAt: start,
      },
      ledger: [
        { date: d(-8), amount: 6800 },
        { date: d(-6), amount: 12500 },
        { date: d(-5), amount: 4300 },
        { date: d(-3), amount: 9800 },
        { date: d(-1), amount: 8600 },
      ],
      sharedWith: [2, 3],
      mutualId: 1,
      createdAt: atHour(start, 9),
    },
    {
      id: 2,
      ownerId: 1,
      title: '11 月自律实验',
      periodDays: 30,
      startDate: historyStart,
      initialQuota: 20000,
      status: 'settled',
      strict: false,
      extensionUsed: false,
      settled: true,
      verdict: 'overspend',
      goals: [hWord, hRun],
      checkins: historyCheckins,
      ledger: [],
      sharedWith: [],
      createdAt: atHour(historyStart, 9),
      settlement: {
        totalSpent: 123600,
        unlocked: 98000,
        over: 25600,
        earned: 78000,
        possible: 90000,
        completionRate: 87,
        fullDays: 24,
        elapsed: 30,
        verdict: 'overspend',
        threshold: 60,
        provisional: false,
        finalCeiling: 98000,
        lost: 12000,
        recoverable: false,
      },
    },
    {
      id: 101,
      ownerId: 2,
      title: '12 月早睡早起',
      periodDays: 30,
      startDate: partnerStart,
      initialQuota: 20000,
      status: 'active',
      strict: true,
      extensionUsed: false,
      goals: [pEarly, pTea],
      checkins: partnerCheckins,
      pledge: { version: 1, text: '早睡早起，做一个情绪稳定的人。', updatedAt: partnerStart },
      ledger: [],
      sharedWith: [1],
      mutualId: 1,
      createdAt: atHour(partnerStart, 9),
    },
    {
      id: 102,
      ownerId: 3,
      title: '备考冲刺 30 天',
      periodDays: 30,
      startDate: chenStart,
      initialQuota: 10000,
      status: 'active',
      strict: true,
      extensionUsed: false,
      goals: [cQuestion, cReview],
      checkins: chenCheckins,
      ledger: [],
      sharedWith: [1],
      createdAt: atHour(chenStart, 9),
    },
  ]

  const notifications: NotificationRec[] = [
    {
      id: 1,
      peerId: 2,
      type: 'mutual_pending',
      severity: 'warn',
      body: '林小雨 提交了今天的 2 项打卡，等待你确认。',
      contractId: 101,
      createdAt: now - 1800,
      read: false,
    },
    {
      id: 2,
      peerId: 2,
      type: 'mutual_started',
      severity: 'info',
      body: '林小雨 与你开始了互相监督，自 ' + d(-5) + ' 起双方打卡需对方确认。',
      contractId: 1,
      createdAt: atHour(d(-5), 10),
      read: true,
    },
    {
      id: 3,
      peerId: 2,
      type: 'checkin_approved',
      severity: 'info',
      body: '林小雨 确认了你的打卡「背单词 30 分钟」。',
      contractId: 1,
      createdAt: atHour(d(-1), 22),
      read: true,
    },
    {
      id: 4,
      peerId: 0,
      type: 'contract_settled',
      severity: 'critical',
      body: '「11 月自律实验」已完成对账：超支违约。实际支出 ¥1236，可花额度 ¥980，超支 ¥256。',
      contractId: 2,
      createdAt: atHour(d(-15), 9),
      read: false,
    },
    {
      id: 5,
      peerId: 0,
      type: 'strict_enabled',
      severity: 'info',
      body: '你开启了严格模式：合约「12 月自律挑战」。',
      contractId: 1,
      createdAt: atHour(start, 9),
      read: true,
    },
  ]

  const chats: ChatMessageRec[] = [
    {
      id: 1,
      peerId: 2,
      senderId: 2,
      content: '互相监督生效啦，今天别忘打卡～',
      recalled: false,
      createdAt: now - 7200,
    },
    {
      id: 2,
      peerId: 2,
      senderId: 1,
      content: '收到，今天单词已经背完了',
      recalled: false,
      createdAt: now - 7100,
    },
    {
      id: 3,
      peerId: 2,
      senderId: 2,
      content: '那我今晚检查你的打卡 👀',
      recalled: false,
      createdAt: now - 7000,
    },
    {
      id: 4,
      peerId: 2,
      senderId: 2,
      content: '对了，我的两项打卡提交了，你记得帮我确认一下',
      recalled: false,
      createdAt: now - 1800,
    },
    {
      id: 5,
      peerId: 3,
      senderId: 3,
      content: '周末一起自习吗？',
      recalled: false,
      createdAt: now - 90000,
    },
    {
      id: 6,
      peerId: 3,
      senderId: 1,
      content: '好呀，老地方',
      recalled: false,
      createdAt: now - 89000,
    },
  ]

  return {
    seedDay: today,
    authenticated: true,
    user: { id: 1, account: 'ache@demo.app', name: '阿澈' },
    budget: 300000,
    friends: [
      { id: 2, account: 'lin@demo.app', name: '林小雨', remark: '小雨' },
      { id: 3, account: 'chen@demo.app', name: '陈默' },
      { id: 4, account: 'zhou@demo.app', name: '周舟', remark: '室友' },
    ],
    friendRequests: {
      incoming: [
        { id: 501, user: { id: 5, account: 'su@demo.app', name: '苏晚' }, createdAt: d(-1) },
      ],
      outgoing: [],
    },
    friendInvites: [],
    contracts,
    notifications,
    chats,
    chatRead: { 2: 3, 3: 6 },
    mutuals: [
      {
        id: 1,
        contractAId: 1,
        contractBId: 101,
        userAId: 1,
        userBId: 2,
        status: 'active',
        invitedBy: 1,
        effectiveFrom: d(-5),
        createdAt: atHour(d(-6), 20),
      },
    ],
    mutualInvites: [],
    seq: 1000,
  }
}

// ---------- 用户与好友 ----------

export function userView(s: DemoState, id: number): MutualUser {
  if (id === s.user.id) return { id, account: s.user.account, name: s.user.name }
  const f = s.friends.find((x) => x.id === id)
  if (f) return { id: f.id, account: f.account, name: f.remark || f.name || f.account }
  const req = s.friendRequests.incoming.find((x) => x.user.id === id)
  if (req) return { id: req.user.id, account: req.user.account, name: req.user.name }
  return { id, account: '', name: '' }
}

export function friendList(s: DemoState): Friend[] {
  return s.friends.map((f) => ({ id: f.id, account: f.account, name: f.name, remark: f.remark }))
}

// ---------- 合约统计（与后端 ComputeStats 同口径） ----------

export interface ContractStats {
  totalQuota: number
  dailyUnlock: number
  unlocked: number
  lost: number
  earned: number
  possible: number
  completionRate: number
  fullDays: number
  elapsed: number
  finishedDays: number
  todayEarned: number
  todayPending: number
  todayPossible: number
  pendingCount: number
  finalCeiling: number
  calendar: DayCell[]
  goalDone: Record<string, number>
  goalPast: Record<string, number>
  todayStatus: Record<string, string>
}

export function covers(g: GoalVersion, day: string): boolean {
  return day >= g.from && (!g.to || day <= g.to)
}

export function effectiveEnd(c: ContractRec): string {
  const end = addDays(c.startDate, c.periodDays - 1)
  if (c.status === 'abandoned' && c.abandonedOn && c.abandonedOn < end) return c.abandonedOn
  return end
}

export function computeStats(c: ContractRec, today = todayStr()): ContractStats {
  const start = c.startDate
  const end = effectiveEnd(c)
  const approvedByDay = new Map<string, Map<string, number>>()
  const pendingByDay = new Map<string, number>()
  const todayStatus: Record<string, string> = {}
  let pendingCount = 0
  let todayPending = 0

  for (const ck of c.checkins) {
    if (ck.status === 'approved') {
      let m = approvedByDay.get(ck.date)
      if (!m) {
        m = new Map()
        approvedByDay.set(ck.date, m)
      }
      m.set(ck.goalKey, ck.quota)
    } else if (ck.status === 'pending') {
      pendingByDay.set(ck.date, (pendingByDay.get(ck.date) ?? 0) + ck.quota)
      pendingCount++
      if (ck.date === today) todayPending += ck.quota
    }
    if (ck.date === today) todayStatus[ck.goalKey] = ck.status
  }

  const calendar: DayCell[] = []
  const goalDone: Record<string, number> = {}
  const goalPast: Record<string, number> = {}
  let totalQuota = 0
  let unlocked = 0
  let lost = 0
  let earnedSum = 0
  let possibleSum = 0
  let fullDays = 0
  let elapsed = 0
  let finishedDays = 0
  let todayEarned = 0
  let todayPossible = 0
  let dailyUnlock = 0

  const days = diffDays(start, end) + 1
  for (let i = 0; i < days; i++) {
    const day = addDays(start, i)
    let possible = 0
    for (const g of c.goals) {
      if (covers(g, day)) possible += g.quota
    }
    const approved = approvedByDay.get(day)
    let earned = 0
    if (approved) {
      for (const q of approved.values()) earned += q
    }
    const future = day > today
    const isToday = day === today
    const finished = !future && !isToday

    const cell: DayCell = {
      date: day,
      earned,
      possible,
      isToday,
      isFuture: future,
      done: false,
      partial: false,
      missed: false,
    }
    if (possible > 0 && earned >= possible) {
      cell.done = true
      fullDays++
    } else if (earned > 0) {
      cell.partial = true
    } else if (finished && possible > 0) {
      cell.missed = true
    }
    const pending = pendingByDay.get(day) ?? 0
    if (pending > 0) {
      cell.pending = pending
      cell.missed = false
    }

    totalQuota += possible
    unlocked += earned
    if (!future) elapsed++
    if (finished) {
      finishedDays++
      possibleSum += possible
      earnedSum += earned
      if (possible > earned) lost += possible - earned
      for (const g of c.goals) {
        if (!covers(g, day)) continue
        goalPast[g.key] = (goalPast[g.key] ?? 0) + 1
        if ((approved?.get(g.key) ?? 0) > 0) {
          goalDone[g.key] = (goalDone[g.key] ?? 0) + 1
        }
      }
    }
    if (isToday) {
      todayEarned = earned
      todayPossible = possible
      dailyUnlock = 0
      for (const g of c.goals) {
        if (covers(g, day)) dailyUnlock += g.quota
      }
    }
    calendar.push(cell)
  }

  totalQuota += c.initialQuota
  unlocked += c.initialQuota
  const completionRate =
    possibleSum > 0 ? Math.round((earnedSum / possibleSum) * 100) : 100

  let finalUnlocked = unlocked
  let finalCeiling = totalQuota - lost
  let finalLost = lost
  if (c.status === 'failed' && c.failedOn) {
    finalUnlocked = c.failedUnlocked ?? 0
    finalCeiling = c.failedCeiling ?? 0
    finalLost = totalQuota - finalCeiling
  }

  return {
    totalQuota,
    dailyUnlock,
    unlocked: finalUnlocked,
    lost: finalLost,
    earned: earnedSum,
    possible: possibleSum,
    completionRate,
    fullDays,
    elapsed,
    finishedDays,
    todayEarned,
    todayPending,
    todayPossible,
    pendingCount,
    finalCeiling,
    calendar,
    goalDone,
    goalPast,
    todayStatus,
  }
}

export function submissionStateOf(
  status: ContractRec['status'],
  end: string,
  due: string,
  today = todayStr(),
): string {
  if (status === 'settled') return 'settled'
  if (status === 'abandoned') return 'abandoned'
  if (status === 'failed') return 'failed'
  if (today < end) return 'active'
  const days = diffDays(due, today)
  if (days < 3) return 'due'
  if (days < 7) return 'overdue'
  if (days < 14) return 'missing'
  return 'defaulted'
}

function buildGoalViews(
  c: ContractRec,
  st: ContractStats,
  end: string,
  today: string,
): Goal[] {
  const ref = today < c.startDate ? c.startDate : today > end ? end : today
  const next = addDays(ref, 1)
  const nextValid = next <= end

  const order: string[] = []
  const byKey: Record<string, { last?: GoalVersion; today?: GoalVersion; next?: GoalVersion }> = {}
  for (const g of c.goals) {
    if (!byKey[g.key]) {
      byKey[g.key] = {}
      order.push(g.key)
    }
    const a = byKey[g.key]
    a.last = g
    if (covers(g, ref)) a.today = g
    if (nextValid && covers(g, next)) a.next = g
  }

  const list: Goal[] = []
  for (const key of order) {
    const a = byKey[key]
    if (!a.today && !a.next) continue
    const g: Goal = {
      key,
      name: a.last?.name ?? '',
      dailyQuota: 0,
      activeToday: false,
      checkedToday: false,
      doneDays: st.goalDone[key] ?? 0,
      pastDays: st.goalPast[key] ?? 0,
      endsToday: false,
    }
    if (a.today) {
      g.activeToday = true
      g.dailyQuota = a.today.quota
      const status = today === ref ? (st.todayStatus[key] ?? '') : ''
      if (status) g.todayStatus = status
      g.checkedToday = status === 'approved'
    }
    if (!a.today && a.next) {
      g.pendingFrom = next
      g.pendingQuota = a.next.quota
    } else if (a.today && !a.next && nextValid) {
      g.endsToday = true
    } else if (a.today && a.next && a.next.id !== a.today.id) {
      g.pendingFrom = next
      g.pendingQuota = a.next.quota
    }
    list.push(g)
  }
  return list
}

export function contractMutualOf(s: DemoState, c: ContractRec, viewerId: number) {
  const today = todayStr()
  const rel = [...s.mutuals]
    .reverse()
    .find(
      (m) =>
        (m.contractAId === c.id || m.contractBId === c.id) &&
        (m.status === 'active' ||
          (m.status === 'ended' && !!m.effectiveTo && m.effectiveTo >= today)),
    )
  if (!rel) return undefined
  const partnerId = rel.userAId === viewerId ? rel.userBId : rel.userAId
  const partner = userView(s, partnerId)
  return {
    id: rel.id,
    status: rel.status,
    partner,
    effectiveFrom: rel.effectiveFrom,
    effectiveTo: rel.effectiveTo,
  }
}

export function buildContractView(s: DemoState, c: ContractRec): Contract {
  const today = todayStr()
  const end = effectiveEnd(c)
  const dueDate = c.extensionUsed && c.extendedDueDate && !c.abandonedOn ? c.extendedDueDate : end
  const st = computeStats(c, today)
  const goals = buildGoalViews(c, st, end, today)
  const ledgerTotal = c.ledger.reduce((sum, e) => sum + e.amount, 0)
  const pledge: Pledge | undefined = c.pledge
    ? {
        version: c.pledge.version,
        text: c.pledge.text,
        hasImage: !!c.pledge.image,
        updatedAt: c.pledge.updatedAt,
      }
    : undefined
  const supervisors: Supervisor[] = c.sharedWith.map((id) => {
    const u = userView(s, id)
    return { id: u.id, account: u.account, name: u.name }
  })

  const view: Contract = {
    id: c.id,
    title: c.title,
    periodDays: c.periodDays,
    startDate: c.startDate,
    initialQuota: c.initialQuota,
    totalQuota: st.totalQuota,
    dailyUnlock: st.dailyUnlock,
    status: c.status,
    strict: c.strict,
    deadline: dueDate,
    extensionUsed: c.extensionUsed,
    submissionState: submissionStateOf(c.status, end, dueDate, today),
    unlocked: st.unlocked,
    cap: st.totalQuota,
    lost: st.lost,
    earned: st.earned,
    possible: st.possible,
    completionRate: st.completionRate,
    fullDays: st.fullDays,
    elapsed: st.elapsed,
    finishedDays: st.finishedDays,
    todayEarned: st.todayEarned,
    todayPending: st.todayPending,
    todayPossible: st.todayPossible,
    pendingCount: st.pendingCount,
    ledgerTotal,
    finalCeiling: st.finalCeiling,
    goals,
    calendar: st.calendar,
    supervisors,
  }
  if (c.abandonedOn) view.abandonedOn = c.abandonedOn
  if (c.failedOn) view.failedOn = c.failedOn
  if (c.failedSpent !== undefined) view.failedSpent = c.failedSpent
  if (c.failedUnlocked !== undefined) view.failedUnlocked = c.failedUnlocked
  if (c.failedTotalQuota !== undefined) view.failedTotalQuota = c.failedTotalQuota
  if (c.failedCeiling !== undefined) view.failedCeiling = c.failedCeiling
  if (c.settled) view.settled = true
  if (c.verdict) view.verdict = c.verdict
  if (pledge) view.pledge = pledge
  const mutual = contractMutualOf(s, c, s.user.id)
  if (mutual) view.mutual = mutual
  return view
}

export function buildSharedView(s: DemoState, c: ContractRec, viewerId: number): SharedView {
  const v = buildContractView(s, c)
  const owner = userView(s, c.ownerId)
  const today = todayStr()
  const mutual = contractMutualOf(s, c, viewerId)

  const dayGoals: DayGoals[] = []
  for (const cell of v.calendar) {
    if (cell.date > today) continue
    const goals: DayGoal[] = []
    for (const g of c.goals) {
      if (!covers(g, cell.date)) continue
      const ck = c.checkins.find((x) => x.date === cell.date && x.goalKey === g.key)
      let status = 'todo'
      if (ck) status = ck.status
      else if (cell.date < today) status = 'missed'
      const item: DayGoal = {
        key: g.key,
        name: g.name,
        quota: g.quota,
        status,
      }
      if (ck) {
        item.checkinId = ck.id
        if (ck.resubmitCount) item.resubmitCount = ck.resubmitCount
        item.canDecide = ck.status === 'pending' && c.ownerId !== viewerId
      }
      goals.push(item)
    }
    dayGoals.push({ date: cell.date, goals })
  }

  const pendingApprovals = c.checkins.filter((x) => x.status === 'pending').length
  const totalSpent = c.settlement?.totalSpent ?? 0
  const settledUnlocked = c.settlement?.unlocked ?? v.unlocked
  const over = c.settlement ? Math.max(0, c.settlement.totalSpent - c.settlement.unlocked) : 0

  const out: SharedView = {
    title: c.title,
    startDate: c.startDate,
    periodDays: c.periodDays,
    fullDays: v.fullDays,
    elapsed: v.elapsed,
    completionRate: v.completionRate,
    unlocked: c.settlement ? settledUnlocked : v.unlocked,
    cap: v.cap,
    totalQuota: v.totalQuota,
    earned: v.earned,
    possible: v.possible,
    todayEarned: v.todayEarned,
    todayPending: v.todayPending,
    todayPossible: v.todayPossible,
    goals: v.goals,
    status: c.status,
    strict: c.strict,
    deadline: v.deadline,
    submissionState: v.submissionState,
    verdict: c.verdict ?? '',
    totalSpent,
    over,
    threshold: 60,
    calendar: v.calendar,
    ownerAccount: owner.account,
    ownerName: owner.name,
    mutual: !!mutual,
    pendingApprovals,
    dayGoals,
  }
  if (c.abandonedOn) out.abandonedOn = c.abandonedOn
  if (c.failedOn) out.failedOn = c.failedOn
  if (c.failedSpent !== undefined) out.failedSpent = c.failedSpent
  if (c.failedUnlocked !== undefined) out.failedUnlocked = c.failedUnlocked
  if (c.failedTotalQuota !== undefined) out.failedTotalQuota = c.failedTotalQuota
  if (c.failedCeiling !== undefined) out.failedCeiling = c.failedCeiling
  return out
}

// ---------- 预算 ----------

function goalQuotaSum(c: ContractRec, from: string, to: string): number {
  if (to < from) return 0
  let total = 0
  for (const g of c.goals) {
    const s = g.from > from ? g.from : from
    const e = g.to && g.to < to ? g.to : to
    if (e >= s) total += g.quota * (diffDays(s, e) + 1)
  }
  return total
}

export function contractUsageInMonth(
  c: ContractRec,
  from: string,
  to: string,
): number {
  let end = addDays(c.startDate, c.periodDays - 1)
  if (c.status === 'abandoned' && c.abandonedOn && c.abandonedOn < end) end = c.abandonedOn
  if (c.status === 'failed' && c.failedOn && c.failedOn < end) end = c.failedOn
  const f = c.startDate > from ? c.startDate : from
  const t = end < to ? end : to
  if (t < f) return 0
  let total = goalQuotaSum(c, f, t)
  if (c.startDate >= f && c.startDate <= t) total += c.initialQuota
  return total
}

export function usageInMonth(
  s: DemoState,
  excludeId: number | null,
  from: string,
  to: string,
): number {
  let total = 0
  for (const c of s.contracts) {
    if (c.ownerId !== s.user.id) continue
    if (excludeId !== null && c.id === excludeId) continue
    total += contractUsageInMonth(c, from, to)
  }
  return total
}

export function budgetView(s: DemoState): BudgetInfo {
  const now = new Date()
  const from = fmtDate(new Date(now.getFullYear(), now.getMonth(), 1))
  const to = fmtDate(new Date(now.getFullYear(), now.getMonth() + 1, 0))
  const used = usageInMonth(s, null, from, to)
  const remaining = Math.max(0, s.budget - used)
  return {
    monthlyBudget: s.budget,
    dailyLimit: Math.floor(s.budget / 30),
    usedThisMonth: used,
    remaining,
    month: monthLabel(now),
    daysInMonth: new Date(now.getFullYear(), now.getMonth() + 1, 0).getDate(),
  }
}

export function peakMonthlyUsage(s: DemoState): { peak: number; label: string } {
  const mine = s.contracts.filter((c) => c.ownerId === s.user.id)
  if (!mine.length) return { peak: 0, label: monthLabel(new Date()) }
  let minStart = mine[0].startDate
  let maxEnd = effectiveEnd(mine[0])
  for (const c of mine) {
    if (c.startDate < minStart) minStart = c.startDate
    const end = effectiveEnd(c)
    if (end > maxEnd) maxEnd = end
  }
  let peak = 0
  let label = monthLabel(parseDate(minStart))
  const cursor = new Date(parseDate(minStart))
  cursor.setDate(1)
  while (fmtDate(cursor) <= maxEnd) {
    const from = fmtDate(cursor)
    const to = fmtDate(new Date(cursor.getFullYear(), cursor.getMonth() + 1, 0))
    const used = usageInMonth(s, null, from, to)
    if (used > peak) {
      peak = used
      label = monthLabel(cursor)
    }
    cursor.setMonth(cursor.getMonth() + 1)
  }
  return { peak, label }
}

export function budgetCheck(
  s: DemoState,
  contractId: number | null,
  initial: number,
  start: string,
  end: string,
  newGoals: GoalVersion[],
): string {
  if (s.budget <= 0) return '请先设置每月可花额度'
  const cursor = new Date(parseDate(start))
  cursor.setDate(1)
  const endDate = parseDate(end)
  while (cursor <= endDate) {
    const from = fmtDate(cursor)
    const to = fmtDate(new Date(cursor.getFullYear(), cursor.getMonth() + 1, 0))
    const others = usageInMonth(s, contractId, from, to)
    const fake: ContractRec = {
      id: -1,
      ownerId: s.user.id,
      title: '',
      periodDays: diffDays(start, end) + 1,
      startDate: start,
      initialQuota: initial,
      status: 'active',
      strict: false,
      extensionUsed: false,
      goals: newGoals,
      checkins: [],
      ledger: [],
      sharedWith: [],
      createdAt: 0,
    }
    const need = contractUsageInMonth(fake, from, to)
    if (others + need > s.budget) {
      const rest = Math.max(0, s.budget - others)
      const delta = Math.max(0, need)
      return `${monthLabel(cursor)}的额度只剩 ¥${moneyText(rest)}，这次要多占 ¥${moneyText(delta)}；把每月可花提到 ¥${moneyText(others + need)}，或把每日额度降下来`
    }
    cursor.setMonth(cursor.getMonth() + 1)
  }
  return ''
}

// ---------- 分享列表 ----------

export function shareRows(s: DemoState, c: ContractRec): ContractShare[] {
  const rel = s.mutuals.find(
    (m) => (m.contractAId === c.id || m.contractBId === c.id) && m.status === 'active',
  )
  const partnerId = rel ? (rel.userAId === s.user.id ? rel.userBId : rel.userAId) : null
  return s.friends.map((f) => ({
    id: f.id,
    account: f.account,
    name: f.name,
    shared: c.sharedWith.includes(f.id),
    mutual: partnerId === f.id,
  }))
}

// ---------- 通知与会话 ----------

export function threadsView(s: DemoState): Threads {
  const byPeer = new Map<number, NotificationRec[]>()
  for (const n of s.notifications) {
    const arr = byPeer.get(n.peerId)
    if (arr) arr.push(n)
    else byPeer.set(n.peerId, [n])
  }
  const threads: ThreadItem[] = []
  let unreadThreads = 0
  let criticalUnread = 0
  for (const [peerId, items] of byPeer) {
    items.sort((a, b) => b.createdAt - a.createdAt)
    const latest = items[0]
    const unread = items.filter((i) => !i.read).length
    const crit = items.filter((i) => !i.read && i.severity === 'critical').length
    if (unread > 0) unreadThreads++
    criticalUnread += crit
    const u = peerId === 0 ? { id: 0, account: '', name: '系统通知' } : userView(s, peerId)
    threads.push({
      peerId,
      peerAccount: u.account,
      peerName: u.name,
      preview: latest.body,
      previewSeverity: latest.severity,
      previewAt: latest.createdAt,
      unread,
      criticalUnread: crit,
    })
  }
  threads.sort((a, b) => b.previewAt - a.previewAt)
  return { threads, unreadThreads, criticalUnread }
}

export function threadDetail(s: DemoState, peerId: number): ThreadDetail {
  const items = s.notifications.filter((n) => n.peerId === peerId)
  const u = peerId === 0 ? { id: 0, account: '', name: '系统通知' } : userView(s, peerId)
  const dayMap = new Map<string, MessageItem[]>()
  for (const n of items) {
    const day = fmtDate(new Date(n.createdAt * 1000))
    const item: MessageItem = {
      id: n.id,
      type: n.type,
      severity: n.severity,
      body: n.body,
      createdAt: n.createdAt,
      read: n.read,
    }
    if (n.contractId) item.contractId = n.contractId
    if (n.pledgeVersion) item.pledgeVersion = n.pledgeVersion
    const arr = dayMap.get(day)
    if (arr) arr.push(item)
    else dayMap.set(day, [item])
  }
  const days: MessageDay[] = [...dayMap.entries()]
    .sort((a, b) => (a[0] < b[0] ? 1 : -1))
    .map(([day, list]) => ({
      day,
      items: list.sort((a, b) => b.createdAt - a.createdAt),
    }))
  const criticalUnread = items.filter((i) => !i.read && i.severity === 'critical').length
  return {
    peerId,
    peerAccount: u.account,
    peerName: u.name,
    criticalUnread,
    days,
  }
}

export function pushNotification(
  s: DemoState,
  payload: {
    peerId: number
    type: string
    severity: NotificationRec['severity']
    body: string
    contractId?: number
    pledgeVersion?: number
  },
): void {
  const n: NotificationRec = {
    id: nextId(s),
    peerId: payload.peerId,
    type: payload.type,
    severity: payload.severity,
    body: payload.body,
    createdAt: nowSec(),
    read: false,
  }
  if (payload.contractId !== undefined) n.contractId = payload.contractId
  if (payload.pledgeVersion !== undefined) n.pledgeVersion = payload.pledgeVersion
  s.notifications.unshift(n)
}

export function mutualCurrentView(s: DemoState): MutualView['current'] {
  const today = todayStr()
  const rel = [...s.mutuals]
    .reverse()
    .find(
      (m) =>
        (m.userAId === s.user.id || m.userBId === s.user.id) &&
        (m.status === 'active' ||
          (m.status === 'ended' && !!m.effectiveTo && m.effectiveTo >= today)),
    )
  if (!rel) return undefined
  const isA = rel.userAId === s.user.id
  const partnerId = isA ? rel.userBId : rel.userAId
  const myContractId = isA ? rel.contractAId : rel.contractBId
  const partnerContractId = isA ? rel.contractBId : rel.contractAId
  const myContract = s.contracts.find((c) => c.id === myContractId)
  const partnerContract = s.contracts.find((c) => c.id === partnerContractId)
  if (!myContract || !partnerContract) return undefined
  const pendingForPartner = myContract.checkins.filter((c) => c.status === 'pending').length
  const pendingForMe = partnerContract.checkins.filter((c) => c.status === 'pending').length
  return {
    id: rel.id,
    status: rel.status,
    partner: userView(s, partnerId),
    partnerContractId,
    partnerContractTitle: partnerContract.title,
    partnerContractStatus: partnerContract.status,
    effectiveFrom: rel.effectiveFrom,
    effectiveTo: rel.effectiveTo,
    pendingForMe,
    pendingForPartner,
  }
}

export function mutualView(s: DemoState): MutualView {
  const incoming = s.mutualInvites
    .filter((i) => i.status === 'pending' && i.toUserId === s.user.id)
    .map((i) => {
      const myContract = s.contracts.find((c) => c.id === i.myContractId)
      const otherContract = s.contracts.find((c) => c.id === i.otherContractId)
      return {
        id: i.id,
        direction: 'incoming' as const,
        user: userView(s, i.fromUserId),
        myContractId: i.myContractId,
        myContractTitle: myContract?.title ?? '',
        otherContractId: i.otherContractId,
        otherContractTitle: otherContract?.title ?? '',
        createdAt: i.createdAt,
      }
    })
  const outgoing = s.mutualInvites
    .filter((i) => i.status === 'pending' && i.fromUserId === s.user.id)
    .map((i) => {
      const myContract = s.contracts.find((c) => c.id === i.myContractId)
      const otherContract = s.contracts.find((c) => c.id === i.otherContractId)
      return {
        id: i.id,
        direction: 'outgoing' as const,
        user: userView(s, i.toUserId),
        myContractId: i.myContractId,
        myContractTitle: myContract?.title ?? '',
        otherContractId: i.otherContractId,
        otherContractTitle: otherContract?.title ?? '',
        createdAt: i.createdAt,
      }
    })
  const current = mutualCurrentView(s)
  return {
    incoming,
    outgoing,
    current,
    pendingForMe: current?.pendingForMe ?? 0,
  }
}

export function isMutualActiveToday(s: DemoState, c: ContractRec): boolean {
  if (c.status === 'failed') return false
  const today = todayStr()
  const rel = s.mutuals.find(
    (m) => (m.contractAId === c.id || m.contractBId === c.id) && m.status === 'active',
  )
  if (!rel) return false
  if (rel.effectiveFrom && today < rel.effectiveFrom) return false
  return !rel.effectiveTo || today <= rel.effectiveTo
}
