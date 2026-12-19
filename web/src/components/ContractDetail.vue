<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type Contract, type DayCell, type Goal, type SettlementResult } from '../api'
import { yuan } from '../lib/money'
import { stateHint, stateLabel, stateTone } from '../lib/state'
import EditContractModal from './EditContractModal.vue'
import LedgerCard from './LedgerCard.vue'
import MutualPanel from './MutualPanel.vue'
import PledgeCard from './PledgeCard.vue'
import SettlementPanel from './SettlementPanel.vue'
import SharePanel from './SharePanel.vue'
import SheetModal from './SheetModal.vue'

type MenuView = 'root' | 'ledger' | 'pledge' | 'supervisors' | 'mutual' | 'strict'

const props = defineProps<{
  contract: Contract
  authenticated: boolean
}>()
const emit = defineEmits<{
  updated: [Contract]
  openFriends: []
  createNew: []
  openSupervised: [number]
}>()

const submitting = ref(false)
const error = ref('')
const showSettlement = ref(false)
const showEdit = ref(false)
const extending = ref(false)
const strictBusy = ref(false)
const showAbandon = ref(false)
const abandonReason = ref('')
const abandoning = ref(false)
const showConcede = ref(false)
const conceding = ref(false)
const shareUrl = ref('')
const shareCopied = ref(false)
const showMenu = ref(false)
const menuView = ref<MenuView>('root')

const state = computed(() => props.contract.submissionState)
const todayCell = computed(() => props.contract.calendar.find((d) => d.isToday))
const isEditable = computed(() => props.contract.status === 'active')
const isConceded = computed(() => props.contract.status === 'failed')
const isExited = computed(() => isConceded.value && !!props.contract.abandonedOn)
const isAfterExit = computed(
  () => isExited.value && localDate() > (props.contract.abandonedOn ?? ''),
)
const periodEndDate = computed(() => contractPeriodEnd())
const ledgerVisible = computed(() => {
  const today = localDate()
  const editable =
    props.contract.status === 'active' &&
    props.contract.startDate <= today &&
    today <= contractPeriodEnd()
  return editable || props.contract.ledgerTotal > 0
})
const menuTitle = computed(() => {
  switch (menuView.value) {
    case 'ledger':
      return '手记'
    case 'pledge':
      return '承诺资料'
    case 'supervisors':
      return props.authenticated ? '监督者' : '只读链接'
    case 'mutual':
      return '互相监督'
    case 'strict':
      return '严格模式'
    default:
      return ''
  }
})

function localDate() {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

function contractPeriodEnd() {
  const d = new Date(props.contract.startDate + 'T00:00:00')
  d.setDate(d.getDate() + props.contract.periodDays - 1)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const canCreateNew = computed(() => {
  if (props.contract.status === 'active') return false
  // 认输后周期仍然占满；若已提前退出，次日即可开新合约。
  if (props.contract.status === 'failed') {
    if (props.contract.abandonedOn) return localDate() > props.contract.abandonedOn
    return localDate() > contractPeriodEnd()
  }
  return true
})

const canEarlyExit = computed(
  () => isConceded.value && !props.contract.abandonedOn && localDate() <= contractPeriodEnd(),
)

const hasStarted = computed(() => props.contract.startDate <= localDate())
const isExitDay = computed(
  () =>
    props.contract.status === 'abandoned' &&
    !!props.contract.abandonedOn &&
    !!todayCell.value &&
    props.contract.abandonedOn === todayCell.value.date,
)
const isRunning = computed(
  () =>
    (props.contract.status === 'active' ||
      (props.contract.status === 'failed' && !isAfterExit.value) ||
      isExitDay.value) &&
    !!todayCell.value &&
    !todayCell.value.isFuture,
)
const showStateBanner = computed(() =>
  ['due', 'overdue', 'missing', 'defaulted'].includes(state.value),
)
const stateHintText = computed(() => {
  if (state.value === 'due' && localDate() === contractPeriodEnd()) {
    return '合约今天结束；今天提交是预对账，明天可提交最终对账'
  }
  return stateHint(state.value)
})
const canExtend = computed(
  () => !props.contract.extensionUsed && (state.value === 'due' || state.value === 'overdue'),
)
const finalSettleReady = computed(() => {
  if (props.contract.status !== 'abandoned') return true
  return !isExitDay.value
})
const settlementLabel = computed(() => {
  if (props.contract.status === 'abandoned') {
    return finalSettleReady.value ? '最终对账' : '明天可提交最终对账'
  }
  if (props.contract.status === 'settled') {
    return '查看对账结果'
  }
  if (props.contract.status === 'failed') {
    return '已认输'
  }
  if (props.contract.status === 'active') {
    return localDate() <= contractPeriodEnd() ? '预对账（不判定）' : '提交对账'
  }
  return showStateBanner.value ? '提交对账' : '月末对账'
})
const verdictText = computed(() => {
  switch (props.contract.verdict) {
    case 'pass':
      return '通过'
    case 'overspend':
      return '超支违约'
    case 'low_completion':
      return '完成率违约'
    case 'both':
      return '两项都违约'
    default:
      return ''
  }
})

const pct = computed(() =>
  props.contract.cap > 0
    ? Math.min(100, Math.round((props.contract.unlocked / props.contract.cap) * 100))
    : 0,
)

const activeGoals = computed(() => props.contract.goals.filter((g) => g.activeToday))
const pendingGoals = computed(() => props.contract.goals.filter((g) => !!g.pendingFrom))
// 今天落在互相监督有效区间内（认输后不再审批）时，提交的打卡先进入待确认。
const mutualToday = computed(() => {
  if (props.contract.status === 'failed') return false
  const m = props.contract.mutual
  if (!m) return false
  const t = localDate()
  if (m.effectiveFrom && t < m.effectiveFrom) return false
  return !m.effectiveTo || t <= m.effectiveTo
})
const partnerName = computed(() => {
  const p = props.contract.mutual?.partner
  return p ? p.name || p.account : '对方'
})
const newGoals = computed(() => activeGoals.value.filter((g) => goalStatus(g) === ''))
const pendingToday = computed(
  () => activeGoals.value.filter((g) => goalStatus(g) === 'pending').length,
)
const rejectedToday = computed(
  () => activeGoals.value.filter((g) => goalStatus(g) === 'rejected').length,
)
const checkedCount = computed(
  () => activeGoals.value.filter((g) => goalStatus(g) === 'approved').length,
)
const allChecked = computed(
  () =>
    activeGoals.value.length > 0 &&
    activeGoals.value.every((g) =>
      ['approved', 'pending', 'expired'].includes(goalStatus(g)),
    ),
)
const mutualMenuHint = computed(() => {
  const m = props.contract.mutual
  if (props.contract.pendingCount > 0) return `${props.contract.pendingCount} 项待确认`
  if (!m) return '未开启'
  if (m.status === 'ended') return '今日仍有效'
  if (m.effectiveFrom && localDate() < m.effectiveFrom) return '明日生效'
  return '生效中'
})
const dailyQuota = computed(() => activeGoals.value.reduce((s, g) => s + g.dailyQuota, 0))

function goalStatus(g: Goal) {
  return g.todayStatus || (g.checkedToday ? 'approved' : '')
}

function goalDisabled(g: Goal) {
  if (!isRunning.value || submitting.value) return true
  const s = goalStatus(g)
  if (s === 'expired') return true
  // 互相监督下已确认的打卡不可撤回；自打卡的已通过目标仍可点一下撤销。
  if (mutualToday.value && s === 'approved') return true
  return false
}

function goalCircleClass(g: Goal) {
  const s = goalStatus(g)
  if (s === 'approved') return 'border-zinc-900 bg-zinc-900 text-white'
  if (s === 'pending') return 'border-amber-500 bg-amber-50 text-amber-600'
  if (s === 'rejected') return 'border-red-500 bg-red-50 text-red-600'
  if (s === 'expired') return 'border-zinc-200 bg-zinc-100 text-zinc-400'
  return 'border-zinc-300 text-transparent'
}

function goalMark(g: Goal) {
  const s = goalStatus(g)
  if (s === 'pending') return '…'
  if (s === 'rejected') return '✕'
  if (s === 'expired') return '–'
  return '✓'
}

function openMenu() {
  error.value = ''
  menuView.value = 'root'
  showMenu.value = true
}

function closeMenu() {
  showMenu.value = false
  error.value = ''
}

function onMenuEdit() {
  closeMenu()
  showEdit.value = true
}

function onMenuSettle() {
  closeMenu()
  showSettlement.value = true
}

function onMenuAbandon() {
  closeMenu()
  askAbandon()
}

function onMenuConcede() {
  closeMenu()
  askConcede()
}

function onMenuOpenFriends() {
  closeMenu()
  emit('openFriends')
}

async function invite() {
  error.value = ''
  try {
    const r = await api.createSupervisor(props.contract.id)
    shareUrl.value = `${window.location.origin}/s/${r.token}`
  } catch (e) {
    error.value = (e as Error).message
  }
}

async function copyShare() {
  try {
    await navigator.clipboard.writeText(shareUrl.value)
    shareCopied.value = true
    setTimeout(() => (shareCopied.value = false), 2000)
  } catch {
    shareCopied.value = false
  }
}

async function onSettled(_r: SettlementResult) {
  // 结算后刷新合约；和平退出的合约状态仍是 abandoned，只更新最终对账结果
  showSettlement.value = true
  try {
    const c = await api.getContract(props.contract.id)
    emit('updated', c)
  } catch {
    // 保留当前视图
  }
}

function onEdited(c: Contract) {
  // 规则编辑是连续动作，弹窗保持打开，只把最新合约回给父级
  emit('updated', c)
}

function onLedgerChanged(total: number) {
  // 手记只改本地汇总；已解锁与上限由合约视图提供
  emit('updated', { ...props.contract, ledgerTotal: total })
}

function cellClass(d: DayCell) {
  if (d.done) return 'bg-zinc-900 text-white'
  if (d.pending) {
    return d.isToday
      ? 'bg-amber-100 text-amber-700 ring-2 ring-inset ring-amber-400'
      : 'bg-amber-100 text-amber-700'
  }
  if (d.isToday) return 'bg-white text-zinc-900 ring-2 ring-inset ring-zinc-900'
  if (d.partial) return 'bg-zinc-400 text-white'
  if (d.missed) return 'bg-red-50 text-red-500'
  return 'bg-zinc-100 text-zinc-400'
}

async function toggleGoal(g: Goal) {
  if (goalDisabled(g)) return
  error.value = ''
  submitting.value = true
  try {
    const s = goalStatus(g)
    // 已通过 / 待确认点一下是撤销；被驳回或未提交点一下是提交（重交）。
    const c =
      s === 'approved' || s === 'pending'
        ? await api.cancelCheckin(props.contract.id, g.key)
        : await api.checkin(props.contract.id, [g.key])
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
}

async function checkAll() {
  if (!isRunning.value || submitting.value || !newGoals.value.length) return
  error.value = ''
  submitting.value = true
  try {
    const c = await api.checkin(
      props.contract.id,
      newGoals.value.map((g) => g.key),
    )
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
}

async function onMutualChanged() {
  try {
    const c = await api.getContract(props.contract.id)
    emit('updated', c)
  } catch {
    // 保留当前视图
  }
}

function onMutualOpenSupervised(id: number) {
  closeMenu()
  emit('openSupervised', id)
}

async function extend() {
  if (extending.value) return
  error.value = ''
  extending.value = true
  try {
    const c = await api.useExtension(props.contract.id)
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    extending.value = false
  }
}

async function enableStrict() {
  if (strictBusy.value) return
  error.value = ''
  strictBusy.value = true
  try {
    const c = await api.setStrict(props.contract.id, true)
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    strictBusy.value = false
  }
}

function askAbandon() {
  if (!hasStarted.value) return
  abandonReason.value = ''
  error.value = ''
  showAbandon.value = true
}

async function confirmAbandon() {
  if (abandoning.value) return
  error.value = ''
  abandoning.value = true
  try {
    const c = await api.abandonContract(props.contract.id, abandonReason.value.trim())
    showAbandon.value = false
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    abandoning.value = false
  }
}

function askConcede() {
  if (!isEditable.value) return
  error.value = ''
  showConcede.value = true
}

async function confirmConcede() {
  if (conceding.value) return
  error.value = ''
  conceding.value = true
  try {
    const c = await api.concedeContract(props.contract.id)
    showConcede.value = false
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    conceding.value = false
  }
}
</script>

<template>
  <SettlementPanel
    v-if="showSettlement"
    :contract="contract"
    @close="showSettlement = false"
    @settled="onSettled"
  />
  <section v-else class="space-y-7">
    <div
      v-if="showAbandon"
      class="fixed inset-0 z-50 flex items-end justify-center bg-black/30 p-4 sm:items-center"
    >
      <div class="w-full max-w-md rounded-2xl bg-white p-5">
        <h2 class="text-base font-semibold text-zinc-900">
          {{ isConceded ? '提前退出合约' : '和平退出合约' }}
        </h2>
        <p v-if="isConceded" class="mt-2 text-xs leading-relaxed text-zinc-500">
          合约会标记为提前退出：今天仍是最后一天，明天起不再打卡，次日可开新合约。
          已认输记录与冻结额度保留；不会通知监督者，承诺资料继续向监督者展示。此操作不可撤销。
        </p>
        <p v-else class="mt-2 text-xs leading-relaxed text-zinc-500">
          合约会在今天结束后终止，不能恢复。所有监督者会收到一条 critical
          通知；承诺资料不会推送，并从监督者页收回。历史打卡、完成率和已解锁额度保持冻结。
        </p>
        <textarea
          v-if="!isConceded"
          v-model="abandonReason"
          rows="3"
          maxlength="200"
          placeholder="想对监督者说的话（可选，默认：因为各种原因，我不玩了）"
          class="mt-3 w-full rounded-lg border border-zinc-200 px-3 py-2 text-sm text-zinc-800 outline-none focus:border-zinc-400"
        />
        <p v-if="error" class="mt-2 text-xs text-red-600">{{ error }}</p>
        <div class="mt-4 flex justify-end gap-3">
          <button
            type="button"
            class="text-xs text-zinc-500 disabled:opacity-40"
            :disabled="abandoning"
            @click="showAbandon = false"
          >
            取消
          </button>
          <button
            type="button"
            class="rounded-full bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-40"
            :disabled="abandoning"
            @click="confirmAbandon"
          >
            {{ abandoning ? '退出中…' : isConceded ? '确认退出' : '确认和平退出' }}
          </button>
        </div>
      </div>
    </div>

    <div
      v-if="showConcede"
      class="fixed inset-0 z-50 flex items-end justify-center bg-black/30 p-4 sm:items-center"
    >
      <div class="w-full max-w-md rounded-2xl bg-white p-5">
        <h2 class="text-base font-semibold text-zinc-900">主动认输</h2>
        <p class="mt-2 text-xs leading-relaxed text-zinc-500">
          按你的手记，即使之后每天全勤也追不回。认输后财务口径冻结，不再解锁额度；
          目标、承诺资料、监督者和延期都不能再改；打卡仍可继续到周期结束。
          所有已分享的监督者会收到一条 critical 通知，附上最新版承诺图片（如果有）。
          此操作不可撤销。
        </p>
        <div class="mt-3 space-y-1 rounded-xl bg-zinc-50 px-3 py-2 text-xs text-zinc-600">
          <div class="flex justify-between">
            <span>手记支出</span>
            <span class="tabular-nums">¥{{ yuan(contract.ledgerTotal) }}</span>
          </div>
          <div class="flex justify-between">
            <span>已解锁</span>
            <span class="tabular-nums">¥{{ yuan(contract.unlocked) }}</span>
          </div>
          <div class="flex justify-between">
            <span>最终可解锁上限</span>
            <span class="tabular-nums">¥{{ yuan(contract.finalCeiling) }}</span>
          </div>
          <div class="flex justify-between">
            <span>超出上限</span>
            <span class="tabular-nums text-red-600">
              ¥{{ yuan(Math.max(0, contract.ledgerTotal - contract.finalCeiling)) }}
            </span>
          </div>
        </div>
        <div v-if="contract.pledge" class="mt-3 rounded-xl border border-zinc-200 p-3">
          <p class="text-xs font-medium text-zinc-500">将推送的承诺资料</p>
          <p
            v-if="contract.pledge.text"
            class="mt-1 whitespace-pre-wrap text-xs leading-relaxed text-zinc-600"
          >
            {{ contract.pledge.text }}
          </p>
          <img
            v-if="contract.pledge.hasImage"
            :src="api.pledgeImageUrl(contract.id)"
            alt="承诺资料图片"
            class="mt-2 max-h-48 w-full rounded-lg object-cover"
          />
        </div>
        <p v-else class="mt-2 text-xs leading-relaxed text-zinc-400">
          还没有设置承诺资料，认输只会通知监督者，没有资料可推。
        </p>
        <p v-if="error" class="mt-2 text-xs text-red-600">{{ error }}</p>
        <div class="mt-4 flex justify-end gap-3">
          <button
            type="button"
            class="text-xs text-zinc-500 disabled:opacity-40"
            :disabled="conceding"
            @click="showConcede = false"
          >
            取消
          </button>
          <button
            type="button"
            class="rounded-full bg-red-600 px-4 py-1.5 text-xs font-medium text-white disabled:opacity-40"
            :disabled="conceding"
            @click="confirmConcede"
          >
            {{ conceding ? '认输中…' : '确认认输' }}
          </button>
        </div>
      </div>
    </div>

    <div>
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <p class="truncate text-sm text-zinc-500">{{ contract.title }}</p>
          <span
            v-if="contract.strict && contract.status === 'active'"
            class="mt-1 inline-block rounded-full bg-zinc-900 px-2 py-0.5 text-[10px] font-medium text-white"
          >
            严格模式
          </span>
        </div>
        <button
          type="button"
          class="shrink-0 rounded-full border border-zinc-200 bg-white p-1.5 text-zinc-500 transition hover:border-zinc-900 hover:text-zinc-900"
          aria-label="合约设置与更多"
          @click="openMenu"
        >
          <svg class="h-5 w-5" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
            <circle cx="5" cy="12" r="1.7"></circle>
            <circle cx="12" cy="12" r="1.7"></circle>
            <circle cx="19" cy="12" r="1.7"></circle>
          </svg>
        </button>
      </div>
      <template v-if="!isConceded">
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-5xl font-semibold tracking-tight tabular-nums">
            ¥{{ yuan(contract.unlocked) }}
          </span>
          <span class="text-sm text-zinc-400">/ ¥{{ yuan(contract.cap) }}</span>
        </div>
        <div class="mt-4 h-2 w-full overflow-hidden rounded-full bg-zinc-200">
          <div
            class="h-full rounded-full bg-zinc-900 transition-all duration-500"
            :style="{ width: pct + '%' }"
          />
        </div>
      </template>
    </div>

    <div v-if="isConceded" class="rounded-2xl bg-white px-5 py-5">
      <div class="flex items-baseline justify-between gap-3">
        <p class="text-sm font-medium text-red-600">已认输{{ isExited ? ' · 已提前退出' : '' }}</p>
        <span class="text-xs text-zinc-400">
          {{ isExited ? `退出于 ${contract.abandonedOn}` : `${contract.failedOn} 认输` }}
        </span>
      </div>
      <p class="mt-2 text-xs leading-relaxed text-zinc-500">
        <template v-if="isExited">
          已按手记认输，并于 {{ contract.abandonedOn }} 提前退出；财务口径冻结，次日起不再打卡。
        </template>
        <template v-else>已按手记认输；财务口径冻结，打卡继续但不再解锁。</template>
      </p>
      <div class="mt-4 grid grid-cols-2 gap-3 text-center">
        <div class="rounded-xl bg-zinc-50 px-3 py-3">
          <div class="text-lg font-semibold tabular-nums">
            ¥{{ yuan(contract.failedSpent ?? 0) }}
          </div>
          <div class="mt-1 text-[11px] text-zinc-500">认输时手记支出</div>
        </div>
        <div class="rounded-xl bg-zinc-50 px-3 py-3">
          <div class="text-lg font-semibold tabular-nums">
            ¥{{ yuan(contract.failedUnlocked ?? 0) }}
          </div>
          <div class="mt-1 text-[11px] text-zinc-500">认输时已解锁</div>
        </div>
        <div class="rounded-xl bg-zinc-50 px-3 py-3">
          <div class="text-lg font-semibold tabular-nums">
            ¥{{ yuan(contract.failedCeiling ?? 0) }}
          </div>
          <div class="mt-1 text-[11px] text-zinc-500">最终可解锁上限</div>
        </div>
        <div class="rounded-xl bg-red-50 px-3 py-3">
          <div class="text-lg font-semibold tabular-nums text-red-600">
            ¥{{ yuan(Math.max(0, (contract.failedSpent ?? 0) - (contract.failedCeiling ?? 0))) }}
          </div>
          <div class="mt-1 text-[11px] text-red-500">超出上限</div>
        </div>
      </div>
      <p class="mt-3 text-xs leading-relaxed text-zinc-400">
        目标、承诺资料、监督者与延期已冻结；不再需要对账。
        <template v-if="isExited">次日可开新合约。</template>
        <template v-else>周期结束后才能开新合约。</template>
      </p>
    </div>

    <div v-if="contract.status === 'abandoned'" class="rounded-xl bg-white px-4 py-3">
      <p class="text-sm font-medium text-zinc-700">已和平退出</p>
      <p class="mt-1 text-xs leading-relaxed text-zinc-500">
        退出于 {{ contract.abandonedOn }}。{{
          isExitDay ? '今天仍是最后一天，明天起终止。' : '历史记录已冻结。'
        }}
      </p>
      <p v-if="contract.settled && contract.verdict" class="mt-1 text-xs text-zinc-500">
        最终对账：{{ verdictText }}
      </p>
      <p v-else class="mt-1 text-xs text-zinc-400">最终对账 · 未提交</p>
    </div>

    <div v-if="showStateBanner" class="rounded-xl bg-white px-4 py-3">
      <div class="flex items-center justify-between gap-3">
        <span class="text-sm font-medium" :class="stateTone(state)">{{ stateLabel(state) }}</span>
        <span class="shrink-0 text-xs text-zinc-400">
          截止 {{ contract.deadline }}<span v-if="contract.extensionUsed">（已延期）</span>
        </span>
      </div>
      <p class="mt-1 text-xs leading-relaxed text-zinc-500">{{ stateHintText }}</p>
      <button
        v-if="canExtend"
        type="button"
        class="mt-3 w-full rounded-lg border border-zinc-300 py-2 text-xs font-medium text-zinc-700 disabled:opacity-30"
        :disabled="extending"
        @click="extend"
      >
        {{ extending ? '延期处理中…' : '延期 7 天（仅一次）' }}
      </button>
    </div>

    <div>
      <div class="mb-3 flex items-baseline justify-between">
        <h2 class="text-sm font-medium text-zinc-700">{{ isRunning ? '今天' : '目标' }}</h2>
        <span v-if="isRunning && !isConceded" class="text-xs text-zinc-400">
          ¥{{ yuan(contract.todayEarned) }} / ¥{{ yuan(contract.todayPossible) }}
        </span>
        <span v-else-if="isRunning && isConceded" class="text-xs text-zinc-400">
          已完成 {{ checkedCount }}/{{ activeGoals.length }}
        </span>
      </div>
      <p v-if="isRunning && mutualToday && !isConceded" class="-mt-1 mb-2 text-xs text-amber-600">
        <template v-if="pendingToday > 0">
          {{ pendingToday }} 项待 {{ partnerName }} 确认
          <template v-if="contract.todayPending">
            · ¥{{ yuan(contract.todayPending) }}
          </template>
        </template>
        <template v-else>互相监督中，打卡需 {{ partnerName }} 确认。</template>
      </p>
      <div class="space-y-2">
        <button
          v-for="g in activeGoals"
          :key="g.key"
          type="button"
          class="flex w-full items-center gap-3 rounded-xl bg-white px-4 py-3 text-left transition disabled:opacity-60"
          :disabled="goalDisabled(g)"
          @click="toggleGoal(g)"
        >
          <span
            class="flex h-5 w-5 flex-none items-center justify-center rounded-full border text-[11px]"
            :class="goalCircleClass(g)"
          >
            {{ goalMark(g) }}
          </span>
          <span class="min-w-0 flex-1">
            <span class="block truncate text-sm text-zinc-800">{{ g.name }}</span>
            <span class="mt-0.5 block text-xs text-zinc-400">
              每天 ¥{{ yuan(g.dailyQuota) }}<template v-if="isConceded">（仅记录）</template>
              <template v-if="g.pastDays > 0">
                · 已完成 {{ g.doneDays }}/{{ g.pastDays }} 天
              </template>
            </span>
          </span>
          <span class="flex shrink-0 flex-col items-end gap-0.5">
            <span v-if="g.endsToday" class="text-[11px] text-amber-600">明天起不再要求</span>
            <span
              v-if="mutualToday && goalStatus(g) === 'pending'"
              class="text-[11px] text-amber-600"
            >
              待确认
            </span>
            <span
              v-else-if="mutualToday && goalStatus(g) === 'rejected'"
              class="text-[11px] text-red-500"
            >
              已驳回 · 点按重交
            </span>
            <span v-else-if="goalStatus(g) === 'expired'" class="text-[11px] text-zinc-400">
              已失效
            </span>
          </span>
        </button>
      </div>

      <div v-if="pendingGoals.length && !isConceded" class="mt-3 rounded-xl bg-white px-4 py-3">
        <p class="text-xs font-medium text-zinc-500">明天起生效</p>
        <ul class="mt-2 space-y-1">
          <li
            v-for="g in pendingGoals"
            :key="'p-' + g.key"
            class="flex items-center justify-between gap-3 text-xs text-zinc-500"
          >
            <span class="min-w-0 truncate">{{ g.name }}</span>
            <span class="shrink-0 tabular-nums">
              <template v-if="!g.activeToday">新增 ¥{{ yuan(g.pendingQuota ?? 0) }} / 天</template>
              <template v-else>
                ¥{{ yuan(g.dailyQuota) }} → ¥{{ yuan(g.pendingQuota ?? 0) }} / 天
              </template>
            </span>
          </li>
        </ul>
      </div>

      <button
        v-if="isRunning && !allChecked && newGoals.length"
        type="button"
        :disabled="submitting"
        class="mt-3 w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
        @click="checkAll"
      >
        {{
          submitting
            ? (mutualToday ? '提交中…' : '打卡中…')
            : isConceded
              ? '全部完成（仅记录）'
              : mutualToday
                ? '全部完成，提交确认'
                : `全部完成，解锁 ¥${yuan(contract.todayPossible - contract.todayEarned)}`
        }}
      </button>
      <p v-else-if="isRunning && allChecked" class="mt-3 text-center text-xs text-zinc-400">
        <template v-if="mutualToday">
          {{ pendingToday > 0 ? `已提交，等待 ${partnerName} 确认。` : '今天已全部确认。' }}
        </template>
        <template v-else>今天已全部完成，点目标可撤销。</template>
      </p>
      <p
        v-else-if="isRunning && rejectedToday > 0"
        class="mt-3 text-center text-xs text-red-500"
      >
        有 {{ rejectedToday }} 项被驳回，点目标可重新提交。
      </p>
      <p
        v-else-if="contract.status === 'settled'"
        class="mt-3 text-center text-xs text-zinc-400"
      >
        合约已结算。
      </p>
      <p v-else-if="isConceded" class="mt-3 text-center text-xs text-zinc-400">
        {{
          isExited
            ? '已认输并提前退出，打卡记录保留。'
            : isRunning
              ? '已认输，打卡继续到周期结束。'
              : '已认输，周期已结束；打卡记录保留。'
        }}
      </p>
      <p v-else-if="!isRunning" class="mt-3 text-center text-xs text-zinc-400">
        今天不在合约周期内。
      </p>
    </div>

    <div v-if="!isConceded" class="grid grid-cols-3 gap-3">
      <div class="rounded-xl bg-white px-3 py-3 text-center">
        <div class="text-xl font-semibold tabular-nums">
          {{ contract.completionRate }}<span class="text-sm text-zinc-400">%</span>
        </div>
        <div class="mt-1 text-xs text-zinc-500">完成率</div>
      </div>
      <div class="rounded-xl bg-white px-3 py-3 text-center">
        <div class="text-xl font-semibold tabular-nums text-red-500">
          {{ yuan(contract.lost) }}
        </div>
        <div class="mt-1 text-xs text-zinc-500">断签损失</div>
      </div>
      <div class="rounded-xl bg-white px-3 py-3 text-center">
        <div class="text-xl font-semibold tabular-nums">
          {{ contract.elapsed }}/{{ contract.periodDays }}
        </div>
        <div class="mt-1 text-xs text-zinc-500">已过天数</div>
      </div>
    </div>

    <p v-if="error" class="text-center text-sm text-red-600">{{ error }}</p>

    <div>
      <div class="mb-3 flex items-center justify-between">
        <h2 class="text-sm font-medium text-zinc-700">打卡日历</h2>
        <span class="text-xs text-zinc-400">不能补卡</span>
      </div>
      <div class="grid grid-cols-7 gap-1.5">
        <div
          v-for="d in contract.calendar"
          :key="d.date"
          class="flex aspect-square items-center justify-center rounded-lg text-xs tabular-nums"
          :class="cellClass(d)"
        >
          {{ Number(d.date.slice(8, 10)) }}
        </div>
      </div>
      <p v-if="contract.pendingCount > 0" class="mt-3 text-xs leading-relaxed text-amber-600">
        浅黄色为待确认的打卡。
      </p>
      <p v-if="isConceded" class="mt-3 text-xs leading-relaxed text-zinc-400">
        认输后打卡只记录，不再解锁额度。
      </p>
      <p v-else class="mt-3 text-xs leading-relaxed text-zinc-400">
        每天最多解锁 ¥{{ yuan(dailyQuota) }}，已少解锁 ¥{{ yuan(contract.lost) }}。
      </p>
    </div>

    <button
      v-if="canCreateNew"
      class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white"
      @click="emit('createNew')"
    >
      开始新合约
    </button>
  </section>

  <EditContractModal
    v-if="showEdit"
    :contract="contract"
    @close="showEdit = false"
    @updated="onEdited"
  />

  <SheetModal v-if="showMenu" @close="closeMenu">
    <template v-if="menuView === 'root'">
      <div class="p-5">
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <h2 class="truncate text-base font-semibold">{{ contract.title }}</h2>
              <span
                v-if="contract.strict"
                class="shrink-0 rounded-full bg-zinc-900 px-2 py-0.5 text-[10px] font-medium text-white"
              >
                严格模式
              </span>
            </div>
            <p class="mt-1 text-xs text-zinc-400">
              {{ contract.startDate }} ~ {{ periodEndDate }} · {{ contract.periodDays }} 天
            </p>
            <p class="mt-0.5 text-xs text-zinc-400">
              总额度 ¥{{ yuan(contract.totalQuota) }} · 初始额度 ¥{{ yuan(contract.initialQuota) }}
            </p>
          </div>
          <button
            type="button"
            class="text-xl leading-none text-zinc-400 hover:text-zinc-900"
            aria-label="关闭"
            @click="closeMenu"
          >
            ×
          </button>
        </div>

        <div class="mt-4 divide-y divide-zinc-100 overflow-hidden rounded-2xl bg-white">
          <button
            v-if="ledgerVisible"
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-zinc-800 active:bg-zinc-50"
            @click="menuView = 'ledger'"
          >
            手记
            <span class="flex shrink-0 items-center gap-1 text-xs text-zinc-400">
              ¥{{ yuan(contract.ledgerTotal) }}
              <span class="text-zinc-300">›</span>
            </span>
          </button>
          <button
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-zinc-800 active:bg-zinc-50"
            @click="menuView = 'pledge'"
          >
            承诺资料
            <span class="flex shrink-0 items-center gap-1 text-xs text-zinc-400">
              {{ contract.pledge ? `第 ${contract.pledge.version} 版` : '未填写' }}
              <span class="text-zinc-300">›</span>
            </span>
          </button>
          <button
            v-if="authenticated || isEditable"
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-zinc-800 active:bg-zinc-50"
            @click="menuView = 'supervisors'"
          >
            {{ authenticated ? '监督者' : '只读链接' }}
            <span class="flex shrink-0 items-center gap-1 text-xs text-zinc-400">
              <template v-if="authenticated">
                {{ contract.supervisors.length ? `${contract.supervisors.length} 位` : '未分享' }}
              </template>
              <span class="text-zinc-300">›</span>
            </span>
          </button>
          <button
            v-if="authenticated && (isEditable || contract.mutual)"
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-zinc-800 active:bg-zinc-50"
            @click="menuView = 'mutual'"
          >
            互相监督
            <span class="flex shrink-0 items-center gap-1 text-xs text-zinc-400">
              {{ mutualMenuHint }}
              <span class="text-zinc-300">›</span>
            </span>
          </button>
          <button
            v-if="isEditable"
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-zinc-800 active:bg-zinc-50"
            @click="onMenuEdit"
          >
            编辑规则
            <span class="text-zinc-300">›</span>
          </button>
          <button
            v-if="isEditable"
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-zinc-800 active:bg-zinc-50"
            @click="menuView = 'strict'"
          >
            严格模式
            <span class="flex shrink-0 items-center gap-1 text-xs text-zinc-400">
              {{ contract.strict ? '已开启' : '未开启' }}
              <span class="text-zinc-300">›</span>
            </span>
          </button>
          <button
            v-if="canEarlyExit"
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-red-600 active:bg-zinc-50"
            @click="onMenuAbandon"
          >
            和平退出（提前结束）
            <span class="text-zinc-300">›</span>
          </button>
          <button
            v-if="contract.status !== 'failed'"
            type="button"
            class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-sm text-zinc-800 active:bg-zinc-50 disabled:opacity-40"
            :disabled="contract.status === 'abandoned' && !finalSettleReady"
            @click="onMenuSettle"
          >
            {{ settlementLabel }}
            <span class="text-zinc-300">›</span>
          </button>
        </div>
      </div>
    </template>

    <template v-else>
      <div
        class="sticky top-0 z-10 flex items-center gap-3 border-b border-zinc-100 bg-zinc-50/95 px-5 py-4 backdrop-blur"
      >
        <button
          type="button"
          class="shrink-0 text-sm text-zinc-500 hover:text-zinc-900"
          @click="menuView = 'root'"
        >
          ← 返回
        </button>
        <h2 class="min-w-0 flex-1 truncate text-sm font-semibold">{{ menuTitle }}</h2>
        <button
          type="button"
          class="shrink-0 text-xl leading-none text-zinc-400 hover:text-zinc-900"
          aria-label="关闭"
          @click="closeMenu"
        >
          ×
        </button>
      </div>

      <div v-if="menuView === 'ledger'" class="p-5 pt-4">
        <LedgerCard :contract="contract" @changed="onLedgerChanged" @concede="onMenuConcede" />
      </div>

      <div v-else-if="menuView === 'pledge'" class="p-5 pt-4">
        <PledgeCard
          :contract-id="contract.id"
          :pledge="contract.pledge"
          :editable="isEditable"
          @saved="(c) => emit('updated', c)"
        />
      </div>

      <div v-else-if="menuView === 'supervisors'" class="space-y-4 p-5 pt-4">
        <SharePanel
          v-if="authenticated"
          :contract-id="contract.id"
          :editable="isEditable"
          :supervisors="contract.supervisors"
          @open-friends="onMenuOpenFriends"
        />
        <div v-if="isEditable" class="rounded-xl bg-white px-4 py-4">
          <p class="text-sm font-medium text-zinc-700">免登录只读链接</p>
          <p class="mt-1 text-xs text-zinc-400">发给愿意监督你的人，无需登录即可查看。</p>
          <button
            v-if="!shareUrl"
            type="button"
            class="mt-3 rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700"
            @click="invite"
          >
            生成只读链接
          </button>
          <div v-else class="mt-2">
            <p class="break-all rounded-lg bg-zinc-50 px-3 py-2 text-xs text-zinc-700">
              {{ shareUrl }}
            </p>
            <button
              type="button"
              class="mt-2 text-xs font-medium text-zinc-900 underline underline-offset-2"
              @click="copyShare"
            >
              {{ shareCopied ? '已复制' : '复制链接' }}
            </button>
          </div>
          <p v-if="error" class="mt-2 text-xs text-red-600">{{ error }}</p>
        </div>
      </div>

      <div v-else-if="menuView === 'mutual'" class="p-5 pt-4">
        <MutualPanel
          :contract="contract"
          :authenticated="authenticated"
          @changed="onMutualChanged"
          @open-supervised="onMutualOpenSupervised"
        />
      </div>

      <div v-else-if="menuView === 'strict'" class="p-5 pt-4">
        <div class="rounded-xl bg-white px-4 py-4">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <p class="text-sm font-medium text-zinc-700">严格模式</p>
              <p class="mt-1 text-xs leading-relaxed text-zinc-400">
                <template v-if="contract.strict">
                  不能直接关闭；和平退出会结束合约并通知监督者。
                </template>
                <template v-else>开启后变更规则会通知监督者，且不能直接关闭。</template>
                <span v-if="!authenticated">登录并分享给好友后，变更才会通知到人。</span>
              </p>
            </div>
            <span v-if="contract.strict && !hasStarted" class="shrink-0 text-xs text-zinc-400">
              开始后可退出
            </span>
            <button
              v-else
              type="button"
              class="shrink-0 rounded-lg px-3 py-1.5 text-xs font-medium disabled:opacity-30"
              :class="
                contract.strict
                  ? 'border border-zinc-200 text-zinc-600'
                  : 'bg-zinc-900 text-white'
              "
              :disabled="strictBusy"
              @click="contract.strict ? onMenuAbandon() : enableStrict()"
            >
              {{ strictBusy ? '处理中…' : contract.strict ? '和平退出' : '开启' }}
            </button>
          </div>
          <button
            v-if="!contract.strict && hasStarted"
            type="button"
            class="mt-3 text-xs text-zinc-400 underline underline-offset-2"
            @click="onMenuAbandon"
          >
            和平退出合约
          </button>
          <p v-if="error" class="mt-2 text-xs text-red-600">{{ error }}</p>
        </div>
      </div>
    </template>
  </SheetModal>
</template>
