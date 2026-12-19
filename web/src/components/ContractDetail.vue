<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type BudgetInfo, type Contract, type DayCell, type Goal, type SettlementResult } from '../api'
import { yuan } from '../lib/money'
import { stateHint, stateLabel, stateTone } from '../lib/state'
import EditContractModal from './EditContractModal.vue'
import LedgerCard from './LedgerCard.vue'
import PledgeCard from './PledgeCard.vue'
import SettlementPanel from './SettlementPanel.vue'
import SharePanel from './SharePanel.vue'

const props = defineProps<{
  contract: Contract
  authenticated: boolean
  budgetInfo: BudgetInfo | null
}>()
const emit = defineEmits<{ updated: [Contract]; openFriends: []; createNew: [] }>()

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

const state = computed(() => props.contract.submissionState)
const todayCell = computed(() => props.contract.calendar.find((d) => d.isToday))
const isEditable = computed(() => props.contract.status === 'active')
const isConceded = computed(() => props.contract.status === 'failed')
const isExited = computed(() => isConceded.value && !!props.contract.abandonedOn)
const isAfterExit = computed(
  () => isExited.value && localDate() > (props.contract.abandonedOn ?? ''),
)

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
const unchecked = computed(() => activeGoals.value.filter((g) => !g.checkedToday))
const checkedCount = computed(() => activeGoals.value.filter((g) => g.checkedToday).length)
const allChecked = computed(
  () => activeGoals.value.length > 0 && unchecked.value.length === 0,
)
const dailyQuota = computed(() => activeGoals.value.reduce((s, g) => s + g.dailyQuota, 0))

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
  if (d.isToday) return 'bg-white text-zinc-900 ring-2 ring-inset ring-zinc-900'
  if (d.partial) return 'bg-zinc-400 text-white'
  if (d.missed) return 'bg-red-50 text-red-500'
  return 'bg-zinc-100 text-zinc-400'
}

async function toggleGoal(g: Goal) {
  if (!isRunning.value || submitting.value) return
  error.value = ''
  submitting.value = true
  try {
    const c = g.checkedToday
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
  if (!isRunning.value || submitting.value || !unchecked.value.length) return
  error.value = ''
  submitting.value = true
  try {
    const c = await api.checkin(
      props.contract.id,
      unchecked.value.map((g) => g.key),
    )
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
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
          你还没有设置承诺资料，认输只会通知监督者，没有资料可推。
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
          v-if="isEditable"
          type="button"
          class="shrink-0 text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900"
          @click="showEdit = true"
        >
          编辑规则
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
          你按手记主动认输了这份合约，并于 {{ contract.abandonedOn }} 提前退出。财务口径保持冻结，退出当天仍可打卡，次日起不再打卡。
        </template>
        <template v-else>
          你按手记主动认输了这份合约。财务口径已冻结，打卡继续到周期结束，但不再解锁额度。
        </template>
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
        <template v-if="isExited">
          目标、承诺资料、监督者与延期已冻结；不再需要对账。已退出，次日可开新合约。
        </template>
        <template v-else>
          目标、承诺资料、监督者与延期已冻结；不再需要对账。周期结束后才能开新合约。
        </template>
      </p>
      <button
        v-if="canEarlyExit"
        type="button"
        class="mt-3 w-full rounded-xl border border-zinc-300 py-2.5 text-xs font-medium text-zinc-700"
        @click="askAbandon"
      >
        和平退出（提前结束）
      </button>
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

    <LedgerCard
      :contract="contract"
      @changed="onLedgerChanged"
      @concede="askConcede"
    />

    <PledgeCard
      :contract-id="contract.id"
      :pledge="contract.pledge"
      :editable="isEditable"
      @saved="(c) => emit('updated', c)"
    />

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
      <div class="space-y-2">
        <button
          v-for="g in activeGoals"
          :key="g.key"
          type="button"
          class="flex w-full items-center gap-3 rounded-xl bg-white px-4 py-3 text-left transition disabled:opacity-60"
          :disabled="!isRunning || submitting"
          @click="toggleGoal(g)"
        >
          <span
            class="flex h-5 w-5 flex-none items-center justify-center rounded-full border text-[11px]"
            :class="
              g.checkedToday
                ? 'border-zinc-900 bg-zinc-900 text-white'
                : 'border-zinc-300 text-transparent'
            "
          >
            ✓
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
          <span v-if="g.endsToday" class="shrink-0 text-[11px] text-amber-600">
            明天起不再要求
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
        v-if="isRunning && !allChecked && activeGoals.length"
        type="button"
        :disabled="submitting"
        class="mt-3 w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
        @click="checkAll"
      >
        {{
          submitting
            ? '打卡中…'
            : isConceded
              ? '全部完成（仅记录）'
              : `全部完成，解锁 ¥${yuan(contract.todayPossible - contract.todayEarned)}`
        }}
      </button>
      <p v-else-if="isRunning && allChecked" class="mt-3 text-center text-xs text-zinc-400">
        今天已全部完成，点一下目标可以撤销。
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

    <div v-if="isEditable" class="rounded-xl bg-white px-4 py-3">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <p class="text-sm font-medium text-zinc-700">严格模式</p>
          <p class="mt-1 text-xs leading-relaxed text-zinc-400">
            <template v-if="contract.strict">
              严格模式不能直接关闭；和平退出会结束合约并通知监督者。
            </template>
            <template v-else>
              开启后，增删目标、改额度会通知监督者；开启后不能直接关闭。
            </template>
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
          @click="contract.strict ? askAbandon() : enableStrict()"
        >
          {{ strictBusy ? '处理中…' : contract.strict ? '和平退出' : '开启' }}
        </button>
      </div>
      <button
        v-if="!contract.strict && hasStarted"
        type="button"
        class="mt-3 text-xs text-zinc-400 underline underline-offset-2"
        @click="askAbandon"
      >
        和平退出合约
      </button>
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
      <p v-if="isConceded" class="mt-3 text-xs leading-relaxed text-zinc-400">
        认输后打卡只记录完成情况，不再解锁额度；判负时的断签损失已冻结。
      </p>
      <p v-else class="mt-3 text-xs leading-relaxed text-zinc-400">
        每天最多解锁 ¥{{ yuan(dailyQuota) }}，缺哪个目标就少拿它那一份。
        到目前为止少解锁 ¥{{ yuan(contract.lost) }}。
      </p>
    </div>

    <button
      v-if="contract.status !== 'failed'"
      class="w-full rounded-xl border border-zinc-300 bg-white py-3.5 text-sm font-medium text-zinc-700 disabled:opacity-40"
      :disabled="contract.status === 'abandoned' && !finalSettleReady"
      @click="showSettlement = true"
    >
      {{ settlementLabel }}
    </button>

    <button
      v-if="canCreateNew"
      class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white"
      @click="emit('createNew')"
    >
      开始新合约
    </button>

    <SharePanel
      v-if="authenticated"
      :contract-id="contract.id"
      :editable="isEditable"
      :supervisors="contract.supervisors"
      @open-friends="emit('openFriends')"
    />

    <template v-if="isEditable">
      <div v-if="!shareUrl">
        <button class="w-full text-xs text-zinc-400 underline" @click="invite">
          生成免登录只读链接
        </button>
      </div>
      <div v-else class="rounded-xl bg-white px-4 py-4">
        <p class="text-xs text-zinc-500">免登录只读链接，发给愿意监督你的人</p>
        <p class="mt-2 break-all text-xs text-zinc-700">{{ shareUrl }}</p>
        <button class="mt-3 text-xs font-medium text-zinc-900 underline" @click="copyShare">
          {{ shareCopied ? '已复制' : '复制链接' }}
        </button>
      </div>
    </template>
  </section>

  <EditContractModal
    v-if="showEdit"
    :contract="contract"
    @close="showEdit = false"
    @updated="onEdited"
  />
</template>
