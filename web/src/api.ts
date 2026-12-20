import { demoNotificationPledgeImageUrl, demoPledgeImageUrl, isDemo } from './demo'

export interface Goal {
  key: string
  name: string
  dailyQuota: number
  activeToday: boolean
  checkedToday: boolean
  todayStatus?: string
  doneDays: number
  pastDays: number
  pendingFrom?: string
  pendingQuota?: number
  endsToday: boolean
}

export interface DayCell {
  date: string
  earned: number
  possible: number
  isToday: boolean
  isFuture: boolean
  done: boolean
  partial: boolean
  missed: boolean
  pending?: number
}

export interface Pledge {
  version: number
  text: string
  hasImage: boolean
  updatedAt: string
}

export interface Supervisor {
  id: number
  account: string
  name: string
}

export interface MutualUser {
  id: number
  account: string
  name: string
}

export interface ContractMutual {
  id: number
  status: string
  partner: MutualUser
  effectiveFrom?: string
  effectiveTo?: string
}

export interface MutualInvite {
  id: number
  direction: 'incoming' | 'outgoing'
  user: MutualUser
  myContractId: number
  myContractTitle: string
  otherContractId: number
  otherContractTitle: string
  createdAt: number
}

export interface MutualCurrent {
  id: number
  status: string
  partner: MutualUser
  partnerContractId: number
  partnerContractTitle: string
  partnerContractStatus: string
  effectiveFrom?: string
  effectiveTo?: string
  pendingForMe: number
  pendingForPartner: number
}

export interface MutualView {
  incoming: MutualInvite[]
  outgoing: MutualInvite[]
  current?: MutualCurrent
  pendingForMe: number
}

export interface PendingApprovalItem {
  id: number
  goalKey: string
  goalName: string
  quota: number
  resubmitCount: number
  submittedAt: number
}

export interface PendingApprovalGroup {
  contractId: number
  contractTitle: string
  owner: MutualUser
  date: string
  lastConfirmDate: string
  items: PendingApprovalItem[]
}

export interface PendingApprovals {
  groups: PendingApprovalGroup[]
  total: number
}

export interface DecideResult {
  ok: boolean
  approved: number
  rejected: number
}

export interface DayGoal {
  key: string
  name: string
  quota: number
  status: string
  checkinId?: number
  resubmitCount?: number
  canDecide?: boolean
}

export interface DayGoals {
  date: string
  goals: DayGoal[]
}

export interface DecideItem {
  id: number
  decision: 'approved' | 'rejected'
}

export interface Contract {
  id: number
  title: string
  periodDays: number
  startDate: string
  initialQuota: number
  totalQuota: number
  dailyUnlock: number
  status: string
  strict: boolean
  deadline: string
  extensionUsed: boolean
  abandonedOn?: string
  failedOn?: string
  failedSpent?: number
  failedUnlocked?: number
  failedTotalQuota?: number
  failedCeiling?: number
  settled?: boolean
  verdict?: string
  submissionState: string
  unlocked: number
  cap: number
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
  ledgerTotal: number
  finalCeiling: number
  goals: Goal[]
  calendar: DayCell[]
  pledge?: Pledge
  supervisors: Supervisor[]
  mutual?: ContractMutual
}

export interface GoalInput {
  name: string
  dailyQuota: number
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'include',
    headers: { 'Content-Type': 'application/json' },
    ...init,
  })
  const data: unknown = await res.json().catch(() => ({}))
  if (!res.ok) {
    const msg = (data as { error?: string }).error
    throw new Error(msg || `请求失败（${res.status}）`)
  }
  return data as T
}

// 上传图片用 multipart，不能复用上面的 JSON 头
async function requestForm<T>(url: string, form: FormData, method = 'POST'): Promise<T> {
  const res = await fetch(url, { method, credentials: 'include', body: form })
  const data: unknown = await res.json().catch(() => ({}))
  if (!res.ok) {
    const msg = (data as { error?: string }).error
    throw new Error(msg || `请求失败（${res.status}）`)
  }
  return data as T
}

export interface Me {
  authenticated: boolean
  account: string
  name: string
}

export interface BudgetInfo {
  monthlyBudget: number
  dailyLimit: number
  usedThisMonth: number
  remaining: number
  month: string
  daysInMonth: number
}

export interface Friend {
  id: number
  account: string
  name: string
  remark?: string
}

export interface FriendRequest {
  id: number
  user: Friend
  createdAt: string
}

export interface FriendRequests {
  incoming: FriendRequest[]
  outgoing: FriendRequest[]
}

export interface FriendInvite {
  token: string
  expiresAt: number
}

export interface FriendInviteInfo {
  account: string
  name: string
  expiresAt: number
}

export interface ContractShare {
  id: number
  account: string
  name: string
  shared: boolean
  mutual?: boolean
}

export interface SupervisedItem {
  id: number
  title: string
  status: string
  startDate: string
  periodDays: number
  ownerAccount: string
  ownerName: string
  submissionState: string
  deadline: string
  mutual?: boolean
  pendingApprovals?: number
}

export interface MessageItem {
  id: number
  type: string
  severity: string
  body: string
  contractId?: number
  pledgeVersion?: number
  createdAt: number
  read: boolean
}

export interface MessageDay {
  day: string
  summary?: string
  items: MessageItem[]
}

export interface ThreadItem {
  peerId: number
  peerAccount: string
  peerName: string
  preview: string
  previewSeverity: string
  previewAt: number
  unread: number
  criticalUnread: number
}

export interface Threads {
  threads: ThreadItem[]
  unreadThreads: number
  criticalUnread: number
}

export interface ThreadDetail {
  peerId: number
  peerAccount: string
  peerName: string
  criticalUnread: number
  days: MessageDay[]
}

export interface ChatPeer {
  id: number
  account: string
  name: string
  isFriend: boolean
}

export interface QuotedMessage {
  id: number
  senderId: number
  content: string
  recalled: boolean
}

export interface ChatMessage {
  id: number
  senderId: number
  content: string
  quoted: QuotedMessage | null
  recalled: boolean
  clientMsgId?: string
  createdAt: number
}

export interface ConversationItem {
  conversationId: number
  peer: ChatPeer
  lastMessage: ChatMessage
  unread: number
}

export interface ConversationsResponse {
  conversations: ConversationItem[]
  unreadTotal: number
}

export interface ChatThreadResponse {
  conversationId: number
  peer: ChatPeer
  messages: ChatMessage[]
  hasMore: boolean
}

export interface MessageCreatedEvent {
  conversationId: number
  peer: ChatPeer
  message: ChatMessage
}

export interface MessageRecalledEvent {
  conversationId: number
  peerId: number
  messageId: number
  recalledAt: number
}

export const api = {
  me: () => request<Me>('/api/auth/me'),

  register: (account: string, password: string) =>
    request<Me>('/api/auth/register', {
      method: 'POST',
      body: JSON.stringify({ account, password }),
    }),

  login: (account: string, password: string) =>
    request<Me>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ account, password }),
    }),

  logout: () => request<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),

  changePassword: (currentPassword: string, newPassword: string) =>
    request<Me>('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify({ currentPassword, newPassword }),
    }),

  updateMeName: (name: string) =>
    request<Me>('/api/auth/me', {
      method: 'PATCH',
      body: JSON.stringify({ name }),
    }),

  listFriends: () => request<Friend[]>('/api/friends'),

  setFriendRemark: (id: number, remark: string) =>
    request<{ remark: string }>(`/api/friends/${id}/remark`, {
      method: 'PUT',
      body: JSON.stringify({ remark }),
    }),

  clearFriendRemark: (id: number) =>
    request<{ ok: boolean }>(`/api/friends/${id}/remark`, { method: 'DELETE' }),

  listFriendRequests: () => request<FriendRequests>('/api/friends/requests'),

  sendFriendRequest: (account: string) =>
    request<FriendRequest>('/api/friends/requests', {
      method: 'POST',
      body: JSON.stringify({ account }),
    }),

  acceptFriendRequest: (id: number) =>
    request<Friend>(`/api/friends/requests/${id}/accept`, { method: 'POST' }),

  declineFriendRequest: (id: number) =>
    request<{ ok: boolean }>(`/api/friends/requests/${id}/decline`, { method: 'POST' }),

  removeFriend: (id: number) =>
    request<{ ok: boolean }>(`/api/friends/${id}`, { method: 'DELETE' }),

  createFriendInvite: () =>
    request<FriendInvite>('/api/friends/invites', { method: 'POST' }),

  getFriendInvite: (token: string) =>
    request<FriendInviteInfo>(`/api/friends/invites/${token}`),

  acceptFriendInvite: (token: string) =>
    request<Friend>(`/api/friends/invites/${token}/accept`, { method: 'POST' }),

  listContractShares: (contractId: number) =>
    request<ContractShare[]>(`/api/contracts/${contractId}/shares`),

  shareContract: (contractId: number, userId: number) =>
    request<{ ok: boolean }>(`/api/contracts/${contractId}/shares`, {
      method: 'POST',
      body: JSON.stringify({ userId }),
    }),

  unshareContract: (contractId: number, userId: number) =>
    request<{ ok: boolean }>(`/api/contracts/${contractId}/shares/${userId}`, {
      method: 'DELETE',
    }),

  listSupervised: () => request<SupervisedItem[]>('/api/supervised'),

  getSupervised: (id: number) => request<SharedView>(`/api/supervised/${id}`),

  listThreads: () => request<Threads>('/api/messages'),

  getThread: (peerId: number) => request<ThreadDetail>(`/api/messages/${peerId}`),

  markThreadRead: (peerId: number) =>
    request<{ ok: boolean }>(`/api/messages/${peerId}/read`, { method: 'POST' }),

  markNotificationRead: (id: number) =>
    request<{ ok: boolean }>(`/api/notifications/${id}/read`, { method: 'POST' }),

  listConversations: () => request<ConversationsResponse>('/api/conversations'),

  getConversationMessages: (peerId: number, before?: number, limit?: number) => {
    const params = new URLSearchParams()
    if (before) params.set('before', String(before))
    if (limit) params.set('limit', String(limit))
    const qs = params.toString()
    return request<ChatThreadResponse>(
      `/api/conversations/${peerId}/messages${qs ? `?${qs}` : ''}`,
    )
  },

  sendChatMessage: async (
    peerId: number,
    body: { content: string; quoteMessageId?: number; clientMsgId?: string },
  ) => {
    const res = await request<{ message: ChatMessage }>(
      `/api/conversations/${peerId}/messages`,
      { method: 'POST', body: JSON.stringify(body) },
    )
    return res.message
  },

  markConversationRead: (peerId: number) =>
    request<{ ok: boolean }>(`/api/conversations/${peerId}/read`, { method: 'POST' }),

  recallChatMessage: async (peerId: number, messageId: number) => {
    const res = await request<{ message: ChatMessage }>(
      `/api/conversations/${peerId}/messages/${messageId}/recall`,
      { method: 'POST' },
    )
    return res.message
  },

  listContracts: () => request<Contract[]>('/api/contracts'),

  getContract: (id: number) => request<Contract>(`/api/contracts/${id}`),

  getBudget: () => request<BudgetInfo>('/api/budget'),

  setBudget: (monthlyBudget: number) =>
    request<BudgetInfo>('/api/budget', {
      method: 'PUT',
      body: JSON.stringify({ monthlyBudget }),
    }),

  createContract: (payload: {
    title: string
    initialQuota: number
    periodDays: number
    startDate: string
    strict: boolean
    goals: GoalInput[]
  }) =>
    request<Contract>('/api/contracts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateContract: (id: number, payload: { title: string }) =>
    request<Contract>(`/api/contracts/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  savePledge: (id: number, payload: { text: string; image?: File | null; removeImage?: boolean }) => {
    const form = new FormData()
    form.append('text', payload.text)
    if (payload.image) form.append('image', payload.image)
    if (payload.removeImage) form.append('removeImage', 'true')
    return requestForm<Contract>(`/api/contracts/${id}/pledge`, form, 'PUT')
  },

  pledgeImageUrl: (id: number, version?: number) =>
    isDemo()
      ? demoPledgeImageUrl(id, version)
      : `/api/contracts/${id}/pledge/image${version ? `?version=${version}` : ''}`,

  notificationPledgeImageUrl: (id: number) =>
    isDemo() ? demoNotificationPledgeImageUrl(id) : `/api/notifications/${id}/pledge-image`,

  addGoal: (id: number, payload: GoalInput) =>
    request<Contract>(`/api/contracts/${id}/goals`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateGoal: (id: number, key: string, payload: GoalInput) =>
    request<Contract>(`/api/contracts/${id}/goals/${key}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteGoal: (id: number, key: string) =>
    request<Contract>(`/api/contracts/${id}/goals/${key}`, { method: 'DELETE' }),

  setStrict: (id: number, enabled: boolean) =>
    request<Contract>(`/api/contracts/${id}/strict`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),

  abandonContract: (id: number, reason?: string) =>
    request<Contract>(`/api/contracts/${id}/abandon`, {
      method: 'POST',
      body: JSON.stringify({ reason: reason ?? '' }),
    }),

  concedeContract: (id: number) =>
    request<Contract>(`/api/contracts/${id}/concede`, { method: 'POST' }),

  useExtension: (id: number) =>
    request<Contract>(`/api/contracts/${id}/extension`, { method: 'POST' }),

  checkin: (id: number, goalKeys: string[]) =>
    request<Contract>(`/api/contracts/${id}/checkins`, {
      method: 'POST',
      body: JSON.stringify({ goalKeys }),
    }),

  cancelCheckin: (id: number, key: string) =>
    request<Contract>(`/api/contracts/${id}/checkins/${key}`, { method: 'DELETE' }),

  getLedger: (id: number) => request<Ledger>(`/api/contracts/${id}/ledger`),

  putLedgerEntry: (id: number, date: string, amount: number) =>
    request<Ledger>(`/api/contracts/${id}/ledger/${date}`, {
      method: 'PUT',
      body: JSON.stringify({ amount }),
    }),

  deleteLedgerEntry: (id: number, date: string) =>
    request<Ledger>(`/api/contracts/${id}/ledger/${date}`, { method: 'DELETE' }),

  settle: (id: number, dailyTotals: { date: string; amount: number }[]) =>
    request<SettlementResult>(`/api/contracts/${id}/settlement`, {
      method: 'POST',
      body: JSON.stringify({ dailyTotals }),
    }),

  getSettlement: (id: number) =>
    request<SettlementResult>(`/api/contracts/${id}/settlement`),

  createSupervisor: (id: number) =>
    request<{ token: string }>(`/api/contracts/${id}/supervisor`, { method: 'POST' }),

  getShared: (token: string) => request<SharedView>(`/api/share/${token}`),

  getMutual: () => request<MutualView>('/api/mutual'),

  inviteMutual: (friendId: number) =>
    request<{ id: number; status: string }>('/api/mutual/invites', {
      method: 'POST',
      body: JSON.stringify({ friendId }),
    }),

  acceptMutualInvite: (id: number) =>
    request<{ ok: boolean; effectiveFrom?: string }>(`/api/mutual/invites/${id}/accept`, {
      method: 'POST',
    }),

  declineMutualInvite: (id: number) =>
    request<{ ok: boolean }>(`/api/mutual/invites/${id}/decline`, { method: 'POST' }),

  cancelMutualInvite: (id: number) =>
    request<{ ok: boolean }>(`/api/mutual/invites/${id}`, { method: 'DELETE' }),

  endMutual: () =>
    request<{ ok: boolean; effectiveTo?: string }>('/api/mutual/end', { method: 'POST' }),

  getPendingApprovals: () => request<PendingApprovals>('/api/mutual/pending'),

  decideCheckins: (items: DecideItem[]) =>
    request<DecideResult>('/api/mutual/checkins/decisions', {
      method: 'POST',
      body: JSON.stringify({ items }),
    }),
}

export interface SharedView {
  title: string
  startDate: string
  periodDays: number
  fullDays: number
  elapsed: number
  completionRate: number
  unlocked: number
  cap: number
  totalQuota: number
  earned: number
  possible: number
  todayEarned: number
  todayPending?: number
  todayPossible: number
  goals: Goal[]
  status: string
  strict: boolean
  deadline: string
  abandonedOn?: string
  failedOn?: string
  failedSpent?: number
  failedUnlocked?: number
  failedTotalQuota?: number
  failedCeiling?: number
  submissionState: string
  verdict: string
  totalSpent: number
  over: number
  threshold: number
  calendar: DayCell[]
  ownerAccount?: string
  ownerName?: string
  mutual?: boolean
  pendingApprovals?: number
  dayGoals?: DayGoals[]
}

export type Verdict = 'pass' | 'overspend' | 'low_completion' | 'both'

export interface LedgerEntry {
  date: string
  amount: number
}

export interface Ledger {
  entries: LedgerEntry[]
  total: number
}

export interface SettlementResult {
  totalSpent: number
  unlocked: number
  over: number
  earned: number
  possible: number
  completionRate: number
  fullDays: number
  elapsed: number
  verdict: Verdict | ''
  threshold: number
  provisional: boolean
  finalCeiling: number
  lost: number
  recoverable: boolean
}
