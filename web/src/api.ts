export interface DayCell {
  date: string
  checked: boolean
  missed: boolean
  isToday: boolean
  isFuture: boolean
}

export interface Contract {
  id: number
  title: string
  monthlyBudget: number
  periodDays: number
  startDate: string
  initialQuota: number
  dailyUnlock: number
  status: string
  checkinDays: number
  elapsed: number
  unlocked: number
  cap: number
  lost: number
  calendar: DayCell[]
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

export const api = {
  listContracts: () => request<Contract[]>('/api/contracts'),

  createContract: (payload: {
    title: string
    monthlyBudget: number
    periodDays: number
    startDate: string
  }) =>
    request<Contract>('/api/contracts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  checkin: (id: number) =>
    request<Contract>(`/api/contracts/${id}/checkin`, { method: 'POST' }),
}
