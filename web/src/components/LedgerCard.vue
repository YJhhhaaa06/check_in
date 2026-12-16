<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, type Contract, type Ledger } from '../api'
import { yuan } from '../lib/money'

const props = defineProps<{ contract: Contract }>()
const emit = defineEmits<{ changed: [total: number]; concede: [] }>()

const ledger = ref<Ledger | null>(null)
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const showForm = ref(false)
const formDate = ref('')
const formAmount = ref('')

function localDate() {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const today = localDate()
const entries = computed(() => ledger.value?.entries ?? [])
const total = computed(() => ledger.value?.total ?? props.contract.ledgerTotal)
const balance = computed(() => props.contract.unlocked - total.value)
const ceiling = computed(() => props.contract.finalCeiling)
const distance = computed(() => ceiling.value - total.value)
const unrecoverable = computed(() => total.value > ceiling.value)
const overdraft = computed(() => total.value > props.contract.unlocked)
const started = computed(() => props.contract.startDate <= today)
const periodEnd = computed(() => {
  const d = new Date(props.contract.startDate + 'T00:00:00')
  d.setDate(d.getDate() + props.contract.periodDays - 1)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
})
const withinPeriod = computed(() => today <= periodEnd.value)
const editable = computed(
  () => props.contract.status === 'active' && started.value && withinPeriod.value,
)
const canConcede = computed(() => editable.value && unrecoverable.value)
const visible = computed(() => editable.value || total.value > 0)

async function loadLedger() {
  const contractId = props.contract.id
  ledger.value = null
  loading.value = true
  error.value = ''
  try {
    const data = await api.getLedger(contractId)
    if (props.contract.id !== contractId) return
    ledger.value = data
    // 其它标签页可能刚改过手记，先用服务端总数校准父级视图。
    if (data.total !== props.contract.ledgerTotal) {
      emit('changed', data.total)
    }
  } catch (e) {
    if (props.contract.id === contractId) error.value = (e as Error).message
  } finally {
    if (props.contract.id === contractId) loading.value = false
  }
}

onMounted(() => {
  void loadLedger()
})

// 切换历史合约时组件会被复用，必须按新的合约重新取手记。
watch(
  () => props.contract.id,
  () => {
    void loadLedger()
  },
)

function openForm(date = today, amount = 0) {
  error.value = ''
  formDate.value = date
  formAmount.value = amount > 0 ? (amount / 100).toFixed(2) : ''
  showForm.value = true
  const existing = entries.value.find((e) => e.date === date)
  if (amount === 0 && existing) {
    formAmount.value = (existing.amount / 100).toFixed(2)
  }
}

async function save() {
  if (saving.value) return
  const value = Number(formAmount.value)
  if (!formDate.value) {
    error.value = '请选择日期'
    return
  }
  if (!Number.isFinite(value) || value <= 0) {
    error.value = '金额必须大于 0'
    return
  }
  const contractId = props.contract.id
  error.value = ''
  saving.value = true
  try {
    const data = await api.putLedgerEntry(contractId, formDate.value, Math.round(value * 100))
    if (props.contract.id !== contractId) return
    ledger.value = data
    emit('changed', data.total)
    showForm.value = false
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

async function remove(date: string) {
  if (!window.confirm(`删除 ${date} 的手记？`)) return
  const contractId = props.contract.id
  error.value = ''
  try {
    const data = await api.deleteLedgerEntry(contractId, date)
    if (props.contract.id !== contractId) return
    ledger.value = data
    emit('changed', data.total)
    if (formDate.value === date) showForm.value = false
  } catch (e) {
    error.value = (e as Error).message
  }
}
</script>

<template>
  <section v-if="visible" class="rounded-2xl bg-white p-5">
    <div class="flex items-start justify-between gap-3">
      <div class="min-w-0">
        <h2 class="text-sm font-medium text-zinc-700">手记</h2>
        <p class="mt-1 text-xs leading-relaxed text-zinc-400">
          不传账单，也能看到自己有没有花超。手记存在你的账号里，只有你能看到；只做反馈，不作为违约依据，监督者看不到。
        </p>
      </div>
      <button
        v-if="editable"
        type="button"
        class="shrink-0 rounded-full bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white"
        @click="openForm()"
      >
        记一笔
      </button>
    </div>

    <div class="mt-4 grid grid-cols-3 gap-2 text-center">
      <div>
        <div class="text-lg font-semibold tabular-nums">¥{{ yuan(contract.unlocked) }}</div>
        <div class="mt-1 text-[11px] text-zinc-500">已解锁</div>
      </div>
      <div>
        <div class="text-lg font-semibold tabular-nums">¥{{ yuan(total) }}</div>
        <div class="mt-1 text-[11px] text-zinc-500">手记支出</div>
      </div>
      <div>
        <div
          class="text-lg font-semibold tabular-nums"
          :class="balance < 0 ? 'text-red-600' : 'text-zinc-900'"
        >
          ¥{{ yuan(Math.abs(balance)) }}
        </div>
        <div class="mt-1 text-[11px] text-zinc-500">{{ balance < 0 ? '透支' : '余额' }}</div>
      </div>
    </div>

    <div
      v-if="contract.status === 'active' || contract.status === 'failed'"
      class="mt-3 rounded-xl bg-zinc-50 px-3 py-2 text-xs leading-relaxed"
    >
      <template v-if="unrecoverable">
        <span class="font-medium text-red-600">已无法追回。</span>
        按当前手记，即使之后每天全勤，最多也只能到 ¥{{ yuan(ceiling) }}，还差
        ¥{{ yuan(-distance) }}。
      </template>
      <template v-else-if="overdraft">
        <span class="font-medium text-amber-600">当前透支 ¥{{ yuan(-balance) }}。</span>
        最终可解锁上限 ¥{{ yuan(ceiling) }}，之后全勤还能补回 ¥{{ yuan(distance) }}。
      </template>
      <template v-else>
        最终可解锁上限 ¥{{ yuan(ceiling) }}；按当前支出，之后全勤还能花
        ¥{{ yuan(distance) }}。
      </template>
    </div>

    <button
      v-if="canConcede"
      type="button"
      class="mt-3 w-full rounded-xl border border-red-200 bg-red-50 py-2.5 text-xs font-medium text-red-700"
      @click="emit('concede')"
    >
      主动认输并推送承诺资料
    </button>

    <p v-if="error" class="mt-2 text-xs text-red-600">{{ error }}</p>

    <div v-if="showForm" class="mt-3 rounded-xl border border-zinc-200 p-3">
      <div class="flex gap-2">
        <input
          v-model="formDate"
          type="date"
          :min="contract.startDate"
          :max="today"
          class="min-w-0 flex-1 rounded-lg border border-zinc-200 px-2 py-1.5 text-xs text-zinc-800 outline-none focus:border-zinc-400"
        />
        <input
          v-model="formAmount"
          type="number"
          min="0.01"
          step="0.01"
          placeholder="金额（元）"
          class="min-w-0 flex-1 rounded-lg border border-zinc-200 px-2 py-1.5 text-xs text-zinc-800 outline-none focus:border-zinc-400"
        />
      </div>
      <p class="mt-1 text-[11px] leading-relaxed text-zinc-400">
        只记会被计入对账的日常支出；房租、医疗、帮朋友垫付不用记。
      </p>
      <div class="mt-2 flex justify-end gap-2">
        <button
          type="button"
          class="text-xs text-zinc-500"
          :disabled="saving"
          @click="showForm = false"
        >
          取消
        </button>
        <button
          type="button"
          class="rounded-full bg-zinc-900 px-3 py-1 text-xs font-medium text-white disabled:opacity-40"
          :disabled="saving"
          @click="save"
        >
          {{ saving ? '保存中…' : '保存' }}
        </button>
      </div>
    </div>

    <div v-if="loading" class="mt-3 text-xs text-zinc-400">加载手记…</div>
    <ul v-else-if="entries.length" class="mt-3 max-h-44 space-y-1 overflow-y-auto">
      <li
        v-for="e in entries"
        :key="e.date"
        class="flex items-center justify-between gap-3 rounded-lg px-2 py-1.5 text-xs hover:bg-zinc-50"
      >
        <button type="button" class="min-w-0 flex-1 text-left text-zinc-600" @click="openForm(e.date, e.amount)">
          {{ e.date }}
        </button>
        <span class="shrink-0 tabular-nums text-zinc-500">¥{{ yuan(e.amount) }}</span>
        <button
          v-if="editable"
          type="button"
          class="shrink-0 text-[11px] text-zinc-400 underline underline-offset-2"
          @click="remove(e.date)"
        >
          删除
        </button>
      </li>
    </ul>
    <p v-else-if="editable" class="mt-3 text-xs text-zinc-400">
      还没有手记。先记今天花了多少，就能看到余额。
    </p>
  </section>
</template>
