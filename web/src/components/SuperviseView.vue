<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, type DayCell, type SharedView } from '../api'
import { yuan } from '../lib/money'
import { stateLabel, stateTone } from '../lib/state'
import PledgeCard from './PledgeCard.vue'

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

function supervisorHint(state: string, exited = false) {
  if (state === 'missing') return '已超过 7 天未提交对账'
  if (state === 'defaulted') return '已超过 14 天未提交，视为违约'
  if (state === 'abandoned') return '合约已和平退出，历史记录保留'
  if (state === 'failed') {
    return exited ? '合约已主动认输并提前退出，不再打卡' : '合约已主动认输，打卡继续，但不再解锁额度'
  }
  return ''
}

function cellClass(d: DayCell) {
  if (d.done) return 'bg-zinc-900 text-white'
  if (d.isToday) return 'bg-white text-zinc-900 ring-2 ring-inset ring-zinc-900'
  if (d.partial) return 'bg-zinc-400 text-white'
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
          <span
            v-if="data.strict && data.status === 'active'"
            class="mt-2 inline-block rounded-full bg-zinc-900 px-2 py-0.5 text-[10px] font-medium text-white"
          >
            严格模式
          </span>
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

        <div v-if="data.goals.length" class="mt-7">
          <h2 class="mb-3 text-sm font-medium text-zinc-700">目标</h2>
          <div class="space-y-2">
            <div
              v-for="g in data.goals"
              :key="g.key"
              class="rounded-xl bg-white px-4 py-3"
            >
              <div class="flex items-center justify-between gap-3">
                <span class="min-w-0 truncate text-sm text-zinc-800">{{ g.name }}</span>
                <span class="shrink-0 text-xs text-zinc-400">
                  <template v-if="!g.activeToday">¥{{ yuan(g.pendingQuota ?? 0) }} · 明天起</template>
                  <template v-else-if="g.pendingFrom">
                    ¥{{ yuan(g.dailyQuota) }} → ¥{{ yuan(g.pendingQuota ?? 0) }}
                  </template>
                  <template v-else-if="g.endsToday">明天起不再要求</template>
                  <template v-else>每天 ¥{{ yuan(g.dailyQuota) }}</template>
                </span>
              </div>
              <p v-if="g.pastDays > 0" class="mt-1 text-xs text-zinc-400">
                已完成 {{ g.doneDays }}/{{ g.pastDays }} 天
              </p>
            </div>
          </div>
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
