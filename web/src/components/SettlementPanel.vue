<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type Contract, type SettlementResult } from '../api'
import {
  aggregateDaily,
  guessCategory,
  parseBill,
  type BillSummary,
  type ClassifiedTxn,
} from '../lib/bill'
import { yuan } from '../lib/money'

const props = defineProps<{ contract: Contract }>()
const emit = defineEmits<{ close: []; settled: [SettlementResult] }>()

const step = ref<'upload' | 'review' | 'result'>('upload')
const loading = ref(false)
const submitting = ref(false)
const error = ref('')
const rows = ref<ClassifiedTxn[]>([])
const summary = ref<BillSummary | null>(null)
const result = ref<SettlementResult | null>(null)
const showAll = ref(false)

const CATEGORY_LABEL: Record<string, string> = {
  medical: '医疗',
  fixed: '固定支出',
  advance: '垫付',
}

const periodStart = computed(() => props.contract.startDate)
const periodEnd = computed(() => {
  if (props.contract.status === 'abandoned' && props.contract.abandonedOn) {
    return props.contract.abandonedOn
  }
  const d = new Date(props.contract.startDate + 'T00:00:00')
  d.setDate(d.getDate() + props.contract.periodDays - 1)
  return d.toISOString().slice(0, 10)
})

const classified = computed(() => rows.value.filter((r) => r.direction === '支出' && r.category !== 'none'))
const visibleRows = computed(() =>
  showAll.value ? rows.value.filter((r) => r.direction === '支出') : classified.value,
)

const countedTotal = computed(() =>
  rows.value
    .filter((r) => r.direction === '支出' && !r.excluded)
    .filter((r) => r.date >= periodStart.value && r.date <= periodEnd.value)
    .reduce((s, r) => s + r.amount, 0),
)

function toggle(r: ClassifiedTxn) {
  r.excluded = !r.excluded
}

async function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return

  loading.value = true
  error.value = ''
  try {
    const parsed = await parseBill(file)
    rows.value = parsed.txns.map((t) => {
      const category = guessCategory(t)
      return { ...t, category, excluded: category !== 'none' }
    })
    summary.value = parsed.summary
    step.value = 'review'
  } catch (err) {
    error.value = (err as Error).message
  } finally {
    loading.value = false
    input.value = ''
  }
}

async function submit() {
  if (submitting.value) return
  submitting.value = true
  error.value = ''
  try {
    const daily = aggregateDaily(rows.value).filter(
      (d) => d.date >= periodStart.value && d.date <= periodEnd.value,
    )
    const r = await api.settle(props.contract.id, daily)
    result.value = r
    step.value = 'result'
    emit('settled', r)
  } catch (err) {
    error.value = (err as Error).message
  } finally {
    submitting.value = false
  }
}

const card = computed(() => {
  const r = result.value
  if (!r) return ''
  const lines = [
    '我违约了。',
    `目标：${props.contract.title}`,
    `周期：${periodStart.value} 至 ${periodEnd.value}`,
    `完成率 ${r.completionRate}%（赚到 ¥${yuan(r.earned)} / 应赚 ¥${yuan(r.possible)}）`,
    `可花额度 ¥${yuan(r.unlocked)}，实际支出 ¥${yuan(r.totalSpent)}`,
  ]
  if (r.over > 0) lines.push(`超支 ¥${yuan(r.over)}`)
  lines.push('按约定，请你喝杯奶茶。')
  return lines.join('\n')
})

const copied = ref(false)
async function copyCard() {
  try {
    await navigator.clipboard.writeText(card.value)
    copied.value = true
    setTimeout(() => (copied.value = false), 2000)
  } catch {
    copied.value = false
  }
}
</script>

<template>
  <section class="space-y-6">
    <div class="flex items-center justify-between">
      <h2 class="text-sm font-medium text-zinc-700">
        {{ contract.status === 'abandoned' ? '最终对账' : '月末对账' }}
      </h2>
      <button class="text-xs text-zinc-400" @click="emit('close')">返回</button>
    </div>

    <!-- 上传 -->
    <template v-if="step === 'upload'">
      <div class="rounded-2xl border border-dashed border-zinc-300 bg-white px-5 py-10 text-center">
        <p class="text-sm text-zinc-600">选择微信支付导出的账单文件</p>
        <p class="mt-2 text-xs leading-relaxed text-zinc-400">
          账单在微信「我 → 服务 → 钱包 → 账单 → 常见问题 → 下载账单」申请，<br />
          文件会发到你的邮箱。
        </p>
        <label
          class="mt-6 inline-block cursor-pointer rounded-xl bg-zinc-900 px-6 py-3 text-sm font-medium text-white"
        >
          {{ loading ? '解析中…' : '选择文件' }}
          <input type="file" accept=".xlsx,.xls,.csv" class="hidden" @change="onFile" />
        </label>
      </div>
      <p v-if="error" class="text-sm text-red-600">{{ error }}</p>
    </template>

    <!-- 复核 -->
    <template v-else-if="step === 'review'">
      <div class="rounded-2xl bg-white p-5">
        <div class="flex items-baseline justify-between">
          <span class="text-sm text-zinc-500">账单总支出</span>
          <span class="text-sm text-zinc-400">¥{{ yuan(summary?.expense ?? 0) }}</span>
        </div>
        <div class="mt-3 flex items-baseline justify-between">
          <span class="text-sm text-zinc-700">计入对账</span>
          <span class="text-2xl font-semibold tabular-nums">¥{{ yuan(countedTotal) }}</span>
        </div>
        <p class="mt-3 text-xs leading-relaxed text-zinc-400">
          只统计 {{ periodStart }} 至 {{ periodEnd }} 之间的支出。明细不会离开你的浏览器，只有每日总额会上传。
        </p>
      </div>

      <div>
        <div class="mb-2 flex items-center justify-between">
          <span class="text-sm font-medium text-zinc-700">可剔除的支出</span>
          <span class="text-xs text-zinc-400">默认已剔除，可点选恢复</span>
        </div>

        <div v-if="classified.length === 0" class="rounded-xl bg-white px-4 py-4 text-sm text-zinc-400">
          没有识别到需要剔除的支出。
        </div>

        <ul v-else class="space-y-2">
          <li
            v-for="r in classified"
            :key="r.time + r.amount"
            class="flex cursor-pointer items-start gap-3 rounded-xl bg-white px-4 py-3"
            @click="toggle(r)"
          >
            <span
              class="mt-0.5 flex h-4 w-4 flex-none items-center justify-center rounded border text-[10px]"
              :class="r.excluded ? 'border-zinc-900 bg-zinc-900 text-white' : 'border-zinc-300 text-transparent'"
            >
              ✓
            </span>
            <span class="min-w-0 flex-1">
              <span class="block truncate text-sm text-zinc-800">
                {{ r.product || r.counterparty }}
              </span>
              <span class="mt-0.5 block text-xs text-zinc-400">
                {{ r.date }} · {{ CATEGORY_LABEL[r.category] }}
              </span>
            </span>
            <span class="text-sm tabular-nums text-zinc-500">¥{{ yuan(r.amount) }}</span>
          </li>
        </ul>

        <button class="mt-3 text-xs text-zinc-400 underline" @click="showAll = !showAll">
          {{ showAll ? '只看可剔除项' : '查看全部支出' }}
        </button>

        <ul v-if="showAll" class="mt-3 max-h-72 space-y-1 overflow-y-auto">
          <li
            v-for="r in visibleRows"
            :key="'all-' + r.time + r.amount"
            class="flex items-start justify-between gap-3 rounded-lg px-4 py-2 text-xs"
            :class="r.excluded ? 'bg-zinc-100 text-zinc-400 line-through' : 'bg-white text-zinc-600'"
          >
            <span class="min-w-0 flex-1 truncate">{{ r.date }} · {{ r.product || r.counterparty }}</span>
            <span class="tabular-nums">¥{{ yuan(r.amount) }}</span>
          </li>
        </ul>
      </div>

      <p v-if="error" class="text-sm text-red-600">{{ error }}</p>

      <button
        :disabled="submitting"
        class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white disabled:opacity-30"
        @click="submit"
      >
        {{ submitting ? '对账中…' : '提交对账' }}
      </button>
    </template>

    <!-- 结果 -->
    <template v-else-if="step === 'result' && result">
      <div class="rounded-2xl bg-white p-6 text-center">
        <p class="text-xs text-zinc-400">对账结果</p>
        <p
          class="mt-2 text-2xl font-semibold"
          :class="result.verdict === 'pass' ? 'text-zinc-900' : 'text-red-600'"
        >
          {{ result.verdict === 'pass' ? '通过' : '违约' }}
        </p>
        <p class="mt-3 text-sm leading-relaxed text-zinc-500">
          <template v-if="result.over > 0">
            你花了 ¥{{ yuan(result.totalSpent) }}，但只挣到 ¥{{ yuan(result.unlocked) }} 的许可，
            多花了 <span class="font-medium text-red-600">¥{{ yuan(result.over) }}</span>。
          </template>
          <template v-else>
            你花了 ¥{{ yuan(result.totalSpent) }}，额度是 ¥{{ yuan(result.unlocked) }}，没有超支。
          </template>
        </p>
        <p class="mt-2 text-sm leading-relaxed text-zinc-500">
          赚到 ¥{{ yuan(result.earned) }} / 应赚 ¥{{ yuan(result.possible) }}，
          完成率 <span class="font-medium" :class="result.completionRate < result.threshold ? 'text-red-600' : 'text-zinc-900'">{{ result.completionRate }}%</span>，
          阈值 {{ result.threshold }}%。
        </p>
      </div>

      <div v-if="result.verdict !== 'pass'" class="rounded-2xl bg-zinc-900 p-5 text-white">
        <p class="text-xs text-zinc-400">发给监督者</p>
        <pre class="mt-3 whitespace-pre-wrap text-sm leading-relaxed">{{ card }}</pre>
        <button
          class="mt-4 w-full rounded-xl bg-white py-3 text-sm font-medium text-zinc-900"
          @click="copyCard"
        >
          {{ copied ? '已复制' : '复制这段话' }}
        </button>
      </div>

      <button class="w-full text-xs text-zinc-400 underline" @click="emit('close')">返回合约</button>
    </template>
  </section>
</template>
