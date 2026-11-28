<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type BudgetInfo, type Contract } from '../api'
import { yuan } from '../lib/money'

const props = defineProps<{ budgetInfo: BudgetInfo | null }>()
const emit = defineEmits<{ created: [Contract]; needBudget: [] }>()

// 不能用 toISOString：那是 UTC，北京时间凌晨会变成前一天
function todayLocal(): string {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const title = ref('')
const budget = ref<number | string>(3000)
const days = ref<number | string>(30)
const startDate = ref(todayLocal())
const strict = ref(false)
const error = ref('')
const submitting = ref(false)

// 与后端 newQuota 保持同一套整数运算，避免预览和实际值对不上
const preview = computed(() => {
  const b = Number(budget.value)
  const n = Math.round(Number(days.value))
  if (!b || !n || b <= 0 || n <= 0) return null
  const cents = Math.round(b * 100)
  const initial = Math.floor(cents / n) * 7
  const daily = Math.floor((cents - initial + Math.floor(n / 2)) / n)
  return { initial, daily }
})

const hasBudget = computed(
  () => !!props.budgetInfo && props.budgetInfo.monthlyBudget > 0,
)
const allocationCents = computed(() => Math.round(Number(budget.value) * 100) || 0)
const overBudget = computed(
  () =>
    !!props.budgetInfo &&
    props.budgetInfo.monthlyBudget > 0 &&
    allocationCents.value > props.budgetInfo.remaining,
)

async function submit() {
  if (submitting.value) return
  error.value = ''
  if (!hasBudget.value) {
    error.value = '请先设置月度总预算'
    emit('needBudget')
    return
  }
  if (overBudget.value) {
    error.value = '超出剩余预算'
    return
  }
  submitting.value = true
  try {
    const c = await api.createContract({
      title: title.value.trim(),
      monthlyBudget: Math.round(Number(budget.value) * 100),
      periodDays: Math.round(Number(days.value)),
      startDate: startDate.value,
      strict: strict.value,
    })
    emit('created', c)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <form class="space-y-6" @submit.prevent="submit">
    <div>
      <label class="mb-2 block text-sm font-medium text-zinc-700">你要做到什么</label>
      <input
        v-model="title"
        type="text"
        maxlength="128"
        placeholder="例如：戒外卖 / 每天背 10 个单词"
        class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
      />
    </div>

    <div class="grid grid-cols-2 gap-4">
      <div>
        <label class="mb-2 block text-sm font-medium text-zinc-700">月度预算</label>
        <input
          v-model="budget"
          type="number"
          min="1"
          step="0.01"
          class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
        />
      </div>
      <div>
        <label class="mb-2 block text-sm font-medium text-zinc-700">周期天数</label>
        <input
          v-model="days"
          type="number"
          min="1"
          max="366"
          class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
        />
      </div>
    </div>

    <div>
      <label class="mb-2 block text-sm font-medium text-zinc-700">起始日</label>
      <input
        v-model="startDate"
        type="date"
        class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
      />
    </div>

    <label class="flex items-start gap-3 rounded-xl border border-zinc-200 bg-white px-4 py-3">
      <input v-model="strict" type="checkbox" class="mt-1 h-4 w-4 accent-zinc-900" />
      <span>
        <span class="block text-sm font-medium text-zinc-700">严格模式</span>
        <span class="mt-1 block text-xs leading-relaxed text-zinc-500">
          开启后，修改目标、预算或监督者会被通知；退出严格模式也会被通知。
        </span>
      </span>
    </label>

    <p v-if="!hasBudget" class="text-xs leading-relaxed text-amber-600">
      先设置月度总预算，才能创建合约。
      <button
        type="button"
        class="font-medium underline underline-offset-2"
        @click="emit('needBudget')"
      >
        去设置
      </button>
    </p>
    <p v-else class="text-xs leading-relaxed text-zinc-500">
      月度总预算 ¥{{ yuan(budgetInfo?.monthlyBudget ?? 0) }}，已分配
      ¥{{ yuan(budgetInfo?.allocated ?? 0) }}，剩余
      ¥{{ yuan(budgetInfo?.remaining ?? 0) }}
      <span v-if="overBudget" class="font-medium text-red-600">（超出剩余预算）</span>
    </p>

    <div v-if="preview" class="rounded-xl bg-zinc-100 px-4 py-3 text-sm text-zinc-600">
      <div class="flex items-center justify-between">
        <span>开局可用</span>
        <span class="font-medium text-zinc-900">¥{{ yuan(preview.initial) }}</span>
      </div>
      <div class="mt-1 flex items-center justify-between">
        <span>每完成一天解锁</span>
        <span class="font-medium text-zinc-900">¥{{ yuan(preview.daily) }}</span>
      </div>
    </div>

    <p v-if="error" class="text-sm text-red-600">{{ error }}</p>

    <button
      type="submit"
      :disabled="submitting || !title.trim() || !hasBudget || overBudget"
      class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
    >
      {{ submitting ? '创建中…' : '开始这个合约' }}
    </button>
  </form>
</template>
