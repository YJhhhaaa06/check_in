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
const startDate = ref(todayLocal())
const daysInput = ref<number | string>(30)
const initialInput = ref<number | string>(700)
const strict = ref(false)
const goals = ref<{ name: string; quota: number | string }[]>([{ name: '', quota: 30 }])
const error = ref('')
const submitting = ref(false)

const cents = (v: number | string) => Math.round(Number(v) * 100) || 0
const initialCents = computed(() => cents(initialInput.value))
const dailySum = computed(() => goals.value.reduce((s, g) => s + cents(g.quota), 0))
const hasBudget = computed(() => !!props.budgetInfo && props.budgetInfo.monthlyBudget > 0)
const dailyLimit = computed(() => props.budgetInfo?.dailyLimit ?? 0)
const overDaily = computed(() => hasBudget.value && dailySum.value > dailyLimit.value)

// 一个合约的总额度：初始额度 + 每日额度合计 × 周期天数
const totalQuota = computed(() => {
  const n = Math.round(Number(daysInput.value))
  if (!n || n < 1) return initialCents.value
  return initialCents.value + n * dailySum.value
})

// 按自然月展开，服务端就是这么校验的，这里先算给用户看
const monthPreview = computed(() => {
  const days = Math.round(Number(daysInput.value))
  if (!days || days < 1) return []
  const start = new Date(startDate.value + 'T00:00:00')
  if (Number.isNaN(start.getTime())) return []
  const end = new Date(start)
  end.setDate(end.getDate() + days - 1)

  const now = new Date()
  const currentKey = `${now.getFullYear()}-${now.getMonth()}`
  const limit = props.budgetInfo?.monthlyBudget ?? 0
  const usedNow = props.budgetInfo?.usedThisMonth ?? 0

  const out: { key: string; label: string; usage: number; over: boolean }[] = []
  const cursor = new Date(start.getFullYear(), start.getMonth(), 1)
  while (cursor <= end) {
    const next = new Date(cursor.getFullYear(), cursor.getMonth() + 1, 1)
    const monthEnd = new Date(next.getTime() - 86400000)
    const from = cursor < start ? start : cursor
    const to = monthEnd > end ? end : monthEnd
    const covered = Math.round((to.getTime() - from.getTime()) / 86400000) + 1
    const isStartMonth =
      cursor.getFullYear() === start.getFullYear() && cursor.getMonth() === start.getMonth()
    const usage = (isStartMonth ? initialCents.value : 0) + covered * dailySum.value
    const key = `${cursor.getFullYear()}-${cursor.getMonth()}`
    const used = key === currentKey ? usedNow : 0
    out.push({
      key,
      label: `${cursor.getFullYear()} 年 ${cursor.getMonth() + 1} 月`,
      usage,
      over: limit > 0 && usage + used > limit,
    })
    cursor.setMonth(cursor.getMonth() + 1)
  }
  return out
})

const overMonth = computed(() => monthPreview.value.find((m) => m.over) ?? null)
const invalidGoals = computed(
  () => goals.value.length === 0 || goals.value.some((g) => !g.name.trim() || cents(g.quota) <= 0),
)
const canSubmit = computed(
  () =>
    !!title.value.trim() &&
    hasBudget.value &&
    !overDaily.value &&
    !overMonth.value &&
    !invalidGoals.value,
)

function addGoal() {
  if (goals.value.length >= 12) return
  goals.value.push({ name: '', quota: 10 })
}

function removeGoal(i: number) {
  if (goals.value.length <= 1) return
  goals.value.splice(i, 1)
}

async function submit() {
  if (submitting.value || !canSubmit.value) return
  error.value = ''
  submitting.value = true
  try {
    const c = await api.createContract({
      title: title.value.trim(),
      initialQuota: initialCents.value,
      periodDays: Math.round(Number(daysInput.value)),
      startDate: startDate.value,
      strict: strict.value,
      goals: goals.value.map((g) => ({ name: g.name.trim(), dailyQuota: cents(g.quota) })),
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
      <label class="mb-2 block text-sm font-medium text-zinc-700">合约名</label>
      <input
        v-model="title"
        type="text"
        maxlength="128"
        placeholder="例如：11 月自律"
        class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
      />
    </div>

    <div class="grid grid-cols-2 gap-4">
      <div>
        <label class="mb-2 block text-sm font-medium text-zinc-700">起始日</label>
        <input
          v-model="startDate"
          type="date"
          class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
        />
      </div>
      <div>
        <label class="mb-2 block text-sm font-medium text-zinc-700">周期天数</label>
        <input
          v-model="daysInput"
          type="number"
          min="1"
          max="90"
          class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
        />
      </div>
    </div>

    <div>
      <div class="mb-2 flex items-baseline justify-between">
        <label class="block text-sm font-medium text-zinc-700">目标</label>
        <span class="text-xs text-zinc-400">每天合计 ¥{{ yuan(dailySum) }}</span>
      </div>
      <div class="space-y-2">
        <div v-for="(g, i) in goals" :key="i" class="flex items-center gap-2">
          <input
            v-model="g.name"
            type="text"
            maxlength="64"
            placeholder="目标名，如背单词"
            class="min-w-0 flex-1 rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
          />
          <div class="relative w-28 shrink-0">
            <input
              v-model="g.quota"
              type="number"
              min="0.01"
              step="0.01"
              class="w-full rounded-xl border border-zinc-200 bg-white px-3 py-3 pr-8 text-base outline-none focus:border-zinc-900"
            />
            <span class="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-xs text-zinc-400">
              /天
            </span>
          </div>
          <button
            v-if="goals.length > 1"
            type="button"
            class="shrink-0 text-xs text-zinc-400 hover:text-red-600"
            @click="removeGoal(i)"
          >
            删除
          </button>
        </div>
      </div>
      <button
        v-if="goals.length < 12"
        type="button"
        class="mt-2 text-xs text-zinc-500 underline underline-offset-2"
        @click="addGoal"
      >
        + 添加目标
      </button>
    </div>

    <div>
      <label class="mb-2 block text-sm font-medium text-zinc-700">初始额度（元）</label>
      <input
        v-model="initialInput"
        type="number"
        min="0"
        step="0.01"
        class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
      />
      <p class="mt-1.5 text-xs leading-relaxed text-zinc-400">
        开局就能花的部分，其余靠每天打卡赚回来。越大，打卡能解锁的就越少。
      </p>
    </div>

    <label class="flex items-start gap-3 rounded-xl border border-zinc-200 bg-white px-4 py-3">
      <input v-model="strict" type="checkbox" class="mt-1 h-4 w-4 accent-zinc-900" />
      <span>
        <span class="block text-sm font-medium text-zinc-700">严格模式</span>
        <span class="mt-1 block text-xs leading-relaxed text-zinc-500">
          开启后，增删目标、改额度、改合约名都会通知监督者；严格模式不能直接关闭，只能和平退出合约。
        </span>
      </span>
    </label>

    <p v-if="!hasBudget" class="text-xs leading-relaxed text-amber-600">
      先设置每月可花额度，才能创建合约。
      <button
        type="button"
        class="font-medium underline underline-offset-2"
        @click="emit('needBudget')"
      >
        去设置
      </button>
    </p>

    <div v-else class="space-y-3 rounded-xl bg-zinc-100 px-4 py-3 text-sm text-zinc-600">
      <div class="flex items-center justify-between">
        <span>每日解锁</span>
        <span class="font-medium" :class="overDaily ? 'text-red-600' : 'text-zinc-900'">
          ¥{{ yuan(dailySum) }}<span class="text-xs text-zinc-400"> / 上限 ¥{{ yuan(dailyLimit) }}</span>
        </span>
      </div>
      <div class="flex items-center justify-between">
        <span>合约总额度</span>
        <span class="font-medium text-zinc-900">¥{{ yuan(totalQuota) }}</span>
      </div>
      <div class="border-t border-zinc-200 pt-2">
        <div
          v-for="m in monthPreview"
          :key="m.key"
          class="flex items-center justify-between text-xs"
          :class="m.over ? 'text-red-600' : 'text-zinc-500'"
        >
          <span>{{ m.label }}</span>
          <span class="tabular-nums">¥{{ yuan(m.usage) }}</span>
        </div>
        <p v-if="overMonth" class="mt-2 text-xs leading-relaxed text-red-600">
          {{ overMonth.label }}会超出每月可花额度，降低每日额度，或把月预算调高。
        </p>
        <p v-else class="mt-2 text-xs leading-relaxed text-zinc-400">
          跨月合约按天分摊到每个自然月，初始额度只算在起始月。
        </p>
      </div>
    </div>

    <p v-if="error" class="text-sm text-red-600">{{ error }}</p>

    <button
      type="submit"
      :disabled="submitting || !canSubmit"
      class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
    >
      {{ submitting ? '创建中…' : '开始这个合约' }}
    </button>
  </form>
</template>
