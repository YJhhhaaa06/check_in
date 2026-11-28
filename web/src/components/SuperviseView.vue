<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, type DayCell, type SharedView } from '../api'
import { yuan } from '../lib/money'

const props = defineProps<{ token?: string; contractId?: number; showBack?: boolean }>()
const emit = defineEmits<{ back: [] }>()

const data = ref<SharedView | null>(null)
const loading = ref(true)
const error = ref('')

onMounted(async () => {
  try {
    if (props.token) {
      data.value = await api.getShared(props.token)
    } else if (props.contractId) {
      data.value = await api.getSupervised(props.contractId)
    } else {
      error.value = '缺少监督参数'
    }
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
})

const settled = computed(() => data.value?.status === 'settled')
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
const failed = computed(() => settled.value && data.value?.verdict !== 'pass')

function cellClass(d: DayCell) {
  if (d.checked) return 'bg-zinc-900 text-white'
  if (d.isToday) return 'bg-white text-zinc-900 ring-2 ring-inset ring-zinc-900'
  if (d.missed) return 'bg-red-50 text-red-500'
  return 'bg-zinc-100 text-zinc-400'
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
        ← 返回我监督的
      </button>

      <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>
      <p v-else-if="error" class="text-sm text-red-600">{{ error }}</p>

      <template v-else-if="data">
        <header class="mb-8">
          <p class="text-xs text-zinc-400">你正在监督</p>
          <h1 class="mt-1 text-lg font-semibold tracking-tight">{{ data.title }}</h1>
          <p v-if="data.ownerAccount" class="mt-1 text-xs text-zinc-400">
            由 {{ data.ownerName || data.ownerAccount }} 分享
          </p>
          <p class="mt-1 text-xs text-zinc-400">
            {{ data.startDate }} 起，共 {{ data.periodDays }} 天
          </p>
        </header>

        <div class="rounded-2xl bg-white p-6 text-center">
          <p class="text-xs text-zinc-400">{{ settled ? '对账结果' : '当前状态' }}</p>
          <p
            class="mt-2 text-2xl font-semibold"
            :class="failed ? 'text-red-600' : 'text-zinc-900'"
          >
            {{ settled ? verdictText : '进行中' }}
          </p>

          <p v-if="failed && data.over > 0" class="mt-3 text-sm text-zinc-500">
            超出可花额度 <span class="font-medium text-red-600">¥{{ yuan(data.over) }}</span>
          </p>

          <p class="mt-3 text-sm leading-relaxed text-zinc-500">
            打卡 {{ data.checkinDays }}/{{ data.elapsed }} 天，
            完成率
            <span
              class="font-medium"
              :class="data.completionRate < data.threshold ? 'text-red-600' : 'text-zinc-900'"
            >
              {{ data.completionRate }}%
            </span>
          </p>
        </div>

        <div class="mt-7">
          <div class="mb-3 flex items-center justify-between">
            <h2 class="text-sm font-medium text-zinc-700">打卡日历</h2>
            <span class="text-xs text-zinc-400">不能补卡</span>
          </div>
          <div class="grid grid-cols-7 gap-1.5">
            <div
              v-for="d in data.calendar"
              :key="d.date"
              class="flex aspect-square items-center justify-center rounded-lg text-xs tabular-nums"
              :class="cellClass(d)"
            >
              {{ Number(d.date.slice(8, 10)) }}
            </div>
          </div>
        </div>

        <p class="mt-8 text-xs leading-relaxed text-zinc-400">
          这里只显示完成情况和违约结果。消费明细、每一笔花在哪里，不会展示给任何人，包括你。
        </p>
      </template>
    </div>
  </div>
</template>
