<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, type DayCell, type DayGoal, type SharedView } from '../api'
import { yuan } from '../lib/money'
import { stateLabel, stateTone } from '../lib/state'
import PledgeCard from './PledgeCard.vue'

const props = defineProps<{ token?: string; contractId?: number; showBack?: boolean }>()
const emit = defineEmits<{ back: [] }>()

const data = ref<SharedView | null>(null)
const loading = ref(true)
const error = ref('')
const actionError = ref('')
const selectedDate = ref('')
const deciding = ref(false)

function localDate() {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const today = localDate()

// 默认优先落在有待审批的日期上，其次今天，再次合约最后一天。
function defaultDate(v: SharedView) {
  const days = v.dayGoals ?? []
  const pendingDays = days.filter((d) => d.goals.some((g) => g.canDecide))
  if (pendingDays.length) return pendingDays[pendingDays.length - 1].date
  if (days.some((d) => d.date === today)) return today
  return days.length ? days[days.length - 1].date : today
}

async function fetchView() {
  if (props.token) return api.getShared(props.token)
  if (props.contractId) return api.getSupervised(props.contractId)
  throw new Error('缺少监督参数')
}

async function reload(silent = false) {
  try {
    const v = await fetchView()
    data.value = v
    if (!silent) error.value = ''
    const days = v.dayGoals ?? []
    if (!selectedDate.value || !days.some((d) => d.date === selectedDate.value)) {
      selectedDate.value = defaultDate(v)
    }
  } catch (e) {
    if (silent) actionError.value = (e as Error).message
    else error.value = (e as Error).message
  }
}

onMounted(async () => {
  await reload(false)
  loading.value = false
})

const settled = computed(
  () =>
    !!data.value?.verdict ||
    data.value?.submissionState === 'settled' ||
    data.value?.status === 'settled',
)
const conceded = computed(() => data.value?.status === 'failed')
const verdictText = computed(() => {
  const v = data.value?.verdict
  if (!v) return ''
  switch (v) {
    case 'pass':
      return '通过'
    case 'overspend':
      return '超支违约'
    case 'low_completion':
      return '完成率违约'
    case 'both':
      return '两项都违约'
    default:
      return v
  }
})
const verdictFailed = computed(() => settled.value && data.value?.verdict !== 'pass')
const stateClass = computed(() => {
  if (!data.value) return 'text-zinc-900'
  if (conceded.value) return 'text-red-600'
  if (settled.value && data.value.verdict !== 'pass') return 'text-red-600'
  return stateTone(data.value.submissionState)
})
const selectedDay = computed(
  () => data.value?.dayGoals?.find((d) => d.date === selectedDate.value) ?? null,
)
const decidableGoals = computed(
  () => (selectedDay.value?.goals ?? []).filter((g) => g.canDecide && g.checkinId),
)
const totalPending = computed(() => data.value?.pendingApprovals ?? 0)
const hasPendingCells = computed(() => !!data.value?.calendar.some((d) => d.pending))

function supervisorHint(state: string, exited = false) {
  if (state === 'missing') return '已超过 7 天未提交对账'
  if (state === 'defaulted') return '已超过 14 天未提交，视为违约'
  if (state === 'abandoned') return '合约已和平退出，历史记录保留'
  if (state === 'failed') {
    return exited ? '合约已主动认输并提前退出，不再打卡' : '合约已主动认输，打卡继续，但不再解锁额度'
  }
  return ''
}

function cellClass(d: DayCell, selected: boolean) {
  let cls = 'relative flex aspect-square items-center justify-center rounded-lg text-xs tabular-nums transition'
  if (d.done) cls += ' bg-zinc-900 text-white'
  else if (d.pending) cls += ' bg-amber-100 text-amber-700'
  else if (d.isToday) cls += ' bg-white text-zinc-900 ring-2 ring-inset ring-zinc-900'
  else if (d.partial) cls += ' bg-zinc-400 text-white'
  else if (d.missed) cls += ' bg-red-50 text-red-500'
  else cls += ' bg-zinc-100 text-zinc-400'
  if (selected) cls += ' z-10 outline outline-2 outline-offset-2 outline-zinc-900'
  return cls
}

function dayGoalStatusLabel(status: string) {
  switch (status) {
    case 'approved':
      return '已通过'
    case 'pending':
      return '待确认'
    case 'rejected':
      return '已驳回'
    case 'expired':
      return '已失效'
    case 'todo':
      return '未提交'
    case 'missed':
      return '未完成'
    default:
      return ''
  }
}

function dayGoalBadgeClass(status: string) {
  switch (status) {
    case 'approved':
      return 'bg-zinc-900 text-white'
    case 'pending':
      return 'bg-amber-100 text-amber-700'
    case 'rejected':
      return 'bg-red-100 text-red-600'
    case 'missed':
      return 'bg-red-50 text-red-500'
    default:
      return 'bg-zinc-100 text-zinc-500'
  }
}

function selectDate(date: string) {
  actionError.value = ''
  selectedDate.value = date
}

async function decide(g: DayGoal, decision: 'approved' | 'rejected') {
  if (!g.checkinId || deciding.value) return
  actionError.value = ''
  deciding.value = true
  try {
    await api.decideCheckins([{ id: g.checkinId, decision }])
    await reload(true)
  } catch (e) {
    actionError.value = (e as Error).message
    await reload(true)
  } finally {
    deciding.value = false
  }
}

async function approveAll() {
  if (deciding.value || !decidableGoals.value.length) return
  actionError.value = ''
  deciding.value = true
  try {
    await api.decideCheckins(
      decidableGoals.value.map((g) => ({ id: g.checkinId as number, decision: 'approved' as const })),
    )
    await reload(true)
  } catch (e) {
    actionError.value = (e as Error).message
    await reload(true)
  } finally {
    deciding.value = false
  }
}
</script>

<template>
  <div class="min-h-screen bg-zinc-50 text-zinc-900">
    <div class="mx-auto max-w-md px-5 pb-20 pt-10">
      <button
        v-if="showBack"
        type="button"
        class="mb-6 text-xs text-zinc-500 underline underline-offset-2 hover:text-zinc-900"
        @click="emit('back')"
      >
        ← 返回
      </button>

      <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>
      <p v-else-if="error" class="text-sm text-red-600">{{ error }}</p>

      <template v-else-if="data">
        <header class="mb-8">
          <p class="text-xs text-zinc-400">你正在监督</p>
          <h1 class="mt-1 text-lg font-semibold tracking-tight">{{ data.title }}</h1>
          <div class="mt-2 flex flex-wrap items-center gap-1.5">
            <span
              v-if="data.strict && data.status === 'active'"
              class="rounded-full bg-zinc-900 px-2 py-0.5 text-[10px] font-medium text-white"
            >
              严格模式
            </span>
            <span
              v-if="data.mutual"
              class="rounded-full border border-zinc-300 bg-white px-2 py-0.5 text-[10px] font-medium text-zinc-600"
            >
              互相监督
            </span>
            <span
              v-if="totalPending > 0"
              class="rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-medium text-amber-700"
            >
              {{ totalPending }} 项待审批
            </span>
          </div>
          <p v-if="data.ownerAccount" class="mt-1 text-xs text-zinc-400">
            由 {{ data.ownerName || data.ownerAccount }} 分享
          </p>
          <p class="mt-1 text-xs text-zinc-400">
            {{ data.startDate }} 起，共 {{ data.periodDays }} 天
          </p>
        </header>

        <div class="rounded-2xl bg-white p-6 text-center">
          <p class="text-xs text-zinc-400">
            {{ conceded ? '合约结果' : settled ? '对账结果' : '当前状态' }}
          </p>
          <p class="mt-2 text-2xl font-semibold" :class="stateClass">
            {{ conceded ? '已认输' : settled ? verdictText : stateLabel(data.submissionState) }}
          </p>
          <p
            v-if="conceded && data.failedOn"
            class="mt-2 text-xs text-zinc-400"
          >
            认输于 {{ data.failedOn }}
          </p>
          <p
            v-if="data.abandonedOn"
            class="mt-2 text-xs text-zinc-400"
          >
            {{ data.status === 'abandoned' ? '退出于' : '提前退出于' }} {{ data.abandonedOn }}
          </p>
          <p v-else-if="data.deadline && !conceded" class="mt-2 text-xs text-zinc-400">
            提交截止 {{ data.deadline }}
          </p>

          <p v-if="conceded" class="mt-3 text-sm text-zinc-500">
            手记支出 ¥{{ yuan(data.failedSpent ?? 0) }} · 最终可解锁上限
            ¥{{ yuan(data.failedCeiling ?? 0) }}
          </p>
          <p
            v-if="conceded && (data.failedSpent ?? 0) > (data.failedCeiling ?? 0)"
            class="mt-1 text-sm text-zinc-500"
          >
            超出上限
            <span class="font-medium text-red-600">
              ¥{{ yuan((data.failedSpent ?? 0) - (data.failedCeiling ?? 0)) }}
            </span>
          </p>
          <p v-if="verdictFailed && data.over > 0" class="mt-3 text-sm text-zinc-500">
            超出可花额度 <span class="font-medium text-red-600">¥{{ yuan(data.over) }}</span>
          </p>
          <p
            v-if="!settled && supervisorHint(data.submissionState, !!data.abandonedOn)"
            class="mt-3 text-sm text-zinc-500"
          >
            {{ supervisorHint(data.submissionState, !!data.abandonedOn) }}
          </p>

          <p class="mt-2 text-xs text-zinc-400">
            总额度 ¥{{ yuan(data.totalQuota) }} · 已解锁 ¥{{ yuan(data.unlocked) }}
          </p>

          <p class="mt-3 text-sm leading-relaxed text-zinc-500">
            已赚到 ¥{{ yuan(data.earned) }} / 应赚 ¥{{ yuan(data.possible) }}， 完成率
            <span
              class="font-medium"
              :class="data.completionRate < data.threshold ? 'text-red-600' : 'text-zinc-900'"
            >
              {{ data.completionRate }}%
            </span>
          </p>
        </div>

        <PledgeCard
          v-if="data.pledge"
          class="mt-4"
          :contract-id="contractId ?? 0"
          :pledge="data.pledge"
          :token="token"
        />
        <p
          v-else-if="data.pledgeWithdrawn"
          class="mt-4 rounded-xl bg-white px-4 py-3 text-xs leading-relaxed text-zinc-400"
        >
          承诺资料已随和平退出收回，不再展示当前版本。
        </p>

        <div v-if="selectedDay" class="mt-7">
          <div class="mb-3 flex items-center justify-between gap-3">
            <h2 class="text-sm font-medium text-zinc-700">
              {{ selectedDate === today ? '今天的目标' : `${selectedDate} 的目标` }}
            </h2>
            <span v-if="decidableGoals.length" class="shrink-0 text-xs text-amber-600">
              {{ decidableGoals.length }} 项待审批
            </span>
          </div>
          <p
            v-if="actionError"
            class="mb-2 rounded-lg bg-red-50 px-3 py-2 text-xs text-red-600"
          >
            {{ actionError }}
          </p>
          <p v-if="!selectedDay.goals.length" class="rounded-xl bg-white px-4 py-4 text-xs text-zinc-400">
            当天没有目标。
          </p>
          <div v-else class="space-y-2">
            <div
              v-for="g in selectedDay.goals"
              :key="g.key"
              class="rounded-xl bg-white px-4 py-3"
            >
              <div class="flex items-center justify-between gap-3">
                <div class="min-w-0">
                  <p class="truncate text-sm text-zinc-800">{{ g.name }}</p>
                  <p class="mt-0.5 text-xs text-zinc-400">
                    每天 ¥{{ yuan(g.quota) }}
                    <span v-if="g.resubmitCount" class="text-amber-600">
                      · 重新提交 {{ g.resubmitCount }} 次
                    </span>
                  </p>
                </div>
                <span
                  v-if="dayGoalStatusLabel(g.status)"
                  class="shrink-0 rounded-full px-2 py-0.5 text-[11px]"
                  :class="dayGoalBadgeClass(g.status)"
                >
                  {{ dayGoalStatusLabel(g.status) }}
                </span>
              </div>
              <div v-if="g.canDecide" class="mt-3 flex gap-2">
                <button
                  type="button"
                  class="flex-1 rounded-lg border border-zinc-200 py-2 text-xs font-medium text-zinc-600 disabled:opacity-40"
                  :disabled="deciding"
                  @click="decide(g, 'rejected')"
                >
                  驳回
                </button>
                <button
                  type="button"
                  class="flex-1 rounded-lg bg-zinc-900 py-2 text-xs font-medium text-white disabled:opacity-40"
                  :disabled="deciding"
                  @click="decide(g, 'approved')"
                >
                  同意
                </button>
              </div>
            </div>
          </div>
          <button
            v-if="decidableGoals.length > 1"
            type="button"
            class="mt-3 w-full rounded-xl border border-zinc-300 bg-white py-2.5 text-xs font-medium text-zinc-700 disabled:opacity-40"
            :disabled="deciding"
            @click="approveAll"
          >
            {{ deciding ? '处理中…' : `全部同意（${decidableGoals.length} 项）` }}
          </button>
        </div>

        <div class="mt-7">
          <div class="mb-3 flex items-center justify-between">
            <h2 class="text-sm font-medium text-zinc-700">打卡日历</h2>
            <span class="text-xs text-zinc-400">不能补卡</span>
          </div>
          <div class="grid grid-cols-7 gap-1.5">
            <button
              v-for="d in data.calendar"
              :key="d.date"
              type="button"
              :aria-label="d.date"
              :aria-pressed="d.date === selectedDate"
              :class="cellClass(d, d.date === selectedDate)"
              @click="selectDate(d.date)"
            >
              {{ Number(d.date.slice(8, 10)) }}
            </button>
          </div>
          <p class="mt-3 text-xs leading-relaxed text-zinc-400">
            <template v-if="hasPendingCells">浅黄色为待确认；</template>点日期查看当天目标。
          </p>
        </div>

        <p class="mt-8 text-xs leading-relaxed text-zinc-400">
          这里只显示完成情况和违约结果。消费明细、每一笔花在哪里，不会展示给任何人，包括你。
        </p>
      </template>
    </div>
  </div>
</template>
