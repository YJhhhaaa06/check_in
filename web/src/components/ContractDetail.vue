<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type BudgetInfo, type Contract, type DayCell, type SettlementResult } from '../api'
import { yuan } from '../lib/money'
import { stateHint, stateLabel, stateTone } from '../lib/state'
import EditContractModal from './EditContractModal.vue'
import SettlementPanel from './SettlementPanel.vue'
import SharePanel from './SharePanel.vue'

const props = defineProps<{
  contract: Contract
  authenticated: boolean
  budgetInfo: BudgetInfo | null
}>()
const emit = defineEmits<{ updated: [Contract]; openFriends: [] }>()

const submitting = ref(false)
const error = ref('')
const showSettlement = ref(false)
const showEdit = ref(false)
const extending = ref(false)
const strictBusy = ref(false)
const shareUrl = ref('')
const shareCopied = ref(false)

const state = computed(() => props.contract.submissionState)
const isEditable = computed(() => props.contract.status === 'active')
const showStateBanner = computed(() =>
  ['due', 'overdue', 'missing', 'defaulted'].includes(state.value),
)
const canExtend = computed(
  () => !props.contract.extensionUsed && (state.value === 'due' || state.value === 'overdue'),
)
const settlementLabel = computed(() => (showStateBanner.value ? '提交对账' : '月末对账'))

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
  // 结算后合约状态变为 settled，保留页面让用户看到结果卡片；同时刷新合约与预算
  showSettlement.value = true
  try {
    const c = await api.getContract(props.contract.id)
    emit('updated', c)
  } catch {
    // 保留当前视图
  }
}

function onEdited(c: Contract) {
  showEdit.value = false
  emit('updated', c)
}

const pct = computed(() =>
  props.contract.cap > 0
    ? Math.min(100, Math.round((props.contract.unlocked / props.contract.cap) * 100))
    : 0,
)

const todayCell = computed(() => props.contract.calendar.find((d) => d.isToday))
const canCheckin = computed(
  () => props.contract.status === 'active' && !!todayCell.value && !todayCell.value.checked,
)

function cellClass(d: DayCell) {
  if (d.checked) return 'bg-zinc-900 text-white'
  if (d.isToday) return 'bg-white text-zinc-900 ring-2 ring-inset ring-zinc-900'
  if (d.missed) return 'bg-red-50 text-red-500'
  return 'bg-zinc-100 text-zinc-400'
}

async function checkin() {
  if (submitting.value) return
  error.value = ''
  submitting.value = true
  try {
    const c = await api.checkin(props.contract.id)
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

async function toggleStrict() {
  if (strictBusy.value) return
  if (
    props.contract.strict &&
    !window.confirm('退出严格模式会被监督者看到，确认退出？')
  ) {
    return
  }
  error.value = ''
  strictBusy.value = true
  try {
    const c = await api.setStrict(props.contract.id, !props.contract.strict)
    emit('updated', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    strictBusy.value = false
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
    <div>
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <p class="truncate text-sm text-zinc-500">{{ contract.title }}</p>
          <span
            v-if="contract.strict"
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
    </div>

    <div v-if="showStateBanner" class="rounded-xl bg-white px-4 py-3">
      <div class="flex items-center justify-between gap-3">
        <span class="text-sm font-medium" :class="stateTone(state)">{{ stateLabel(state) }}</span>
        <span class="shrink-0 text-xs text-zinc-400">
          截止 {{ contract.deadline }}<span v-if="contract.extensionUsed">（已延期）</span>
        </span>
      </div>
      <p class="mt-1 text-xs leading-relaxed text-zinc-500">{{ stateHint(state) }}</p>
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

    <div class="grid grid-cols-3 gap-3">
      <div class="rounded-xl bg-white px-3 py-3 text-center">
        <div class="text-xl font-semibold tabular-nums">{{ contract.checkinDays }}</div>
        <div class="mt-1 text-xs text-zinc-500">已打卡</div>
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
            修改目标或预算会通知监督者；退出也会被看到。
            <span v-if="!authenticated">登录并分享给好友后，变更才会通知到人。</span>
          </p>
        </div>
        <button
          type="button"
          class="shrink-0 rounded-lg px-3 py-1.5 text-xs font-medium disabled:opacity-30"
          :class="
            contract.strict
              ? 'border border-zinc-200 text-zinc-600'
              : 'bg-zinc-900 text-white'
          "
          :disabled="strictBusy"
          @click="toggleStrict"
        >
          {{ strictBusy ? '处理中…' : contract.strict ? '退出' : '开启' }}
        </button>
      </div>
    </div>

    <button
      :disabled="!canCheckin || submitting"
      class="w-full rounded-xl bg-zinc-900 py-4 text-base font-medium text-white transition disabled:opacity-25"
      @click="checkin"
    >
      {{
        submitting
          ? '打卡中…'
          : canCheckin
            ? `打卡，解锁 ¥${yuan(contract.dailyUnlock)}`
            : contract.status !== 'active'
              ? '合约已结算'
              : todayCell && todayCell.checked
                ? '今天已打卡'
                : '今天不在周期内'
      }}
    </button>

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
      <p class="mt-3 text-xs leading-relaxed text-zinc-400">
        空格是被浪费掉的日子。每空一天，你少解锁 ¥{{ yuan(contract.dailyUnlock) }}。
      </p>
    </div>

    <button
      class="w-full rounded-xl border border-zinc-300 bg-white py-3.5 text-sm font-medium text-zinc-700"
      @click="showSettlement = true"
    >
      {{ settlementLabel }}
    </button>

    <SharePanel
      v-if="authenticated"
      :contract-id="contract.id"
      @open-friends="emit('openFriends')"
    />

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
  </section>

  <EditContractModal
    v-if="showEdit"
    :contract="contract"
    :budget-info="budgetInfo"
    @close="showEdit = false"
    @updated="onEdited"
  />
</template>
