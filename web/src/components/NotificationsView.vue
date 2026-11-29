<script setup lang="ts">
import { computed } from 'vue'
import type { NotificationItem } from '../api'

const props = defineProps<{ items: NotificationItem[] }>()
const emit = defineEmits<{ openFriends: []; openContract: [number]; confirm: [number] }>()

// 未确认的 critical 单独置顶，其余沿用服务端的时间倒序
function isPending(item: NotificationItem) {
  return item.severity === 'critical' && !item.read
}

const pending = computed(() => props.items.filter(isPending))
const rest = computed(() => props.items.filter((i) => !isPending(i)))

function timeText(ts: number) {
  const d = new Date(ts * 1000)
  const diff = (Date.now() - d.getTime()) / 1000
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  return d.toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })
}

function actionable(item: NotificationItem) {
  if (item.type.startsWith('friend_')) return true
  return item.type.startsWith('contract_') && !!item.contractId
}

function open(item: NotificationItem) {
  if (item.type.startsWith('friend_')) {
    emit('openFriends')
    return
  }
  if (item.type.startsWith('contract_') && item.contractId) {
    emit('openContract', item.contractId)
  }
}

// 圆点只表示未读，严重级别用颜色区分；已读的 critical 靠正文自述
function marker(item: NotificationItem) {
  if (item.read) return 'bg-transparent'
  if (item.severity === 'critical') return 'bg-red-500'
  if (item.severity === 'warn') return 'bg-amber-400'
  return 'bg-zinc-400'
}
</script>

<template>
  <section class="space-y-5">
    <div>
      <h2 class="text-base font-semibold tracking-tight">通知</h2>
      <p class="mt-1 text-xs leading-relaxed text-zinc-500">
        违约与逃逸动作会置顶，需要逐条确认；同一天同一合约的规则改动合并成一条。
      </p>
    </div>

    <div v-if="pending.length" class="space-y-2">
      <p class="text-xs font-medium text-red-600">需确认 · {{ pending.length }}</p>
      <div v-for="item in pending" :key="item.id" class="rounded-xl border border-red-200 bg-white">
        <button
          type="button"
          class="flex w-full items-start gap-3 px-4 py-3 text-left disabled:opacity-100"
          :class="actionable(item) ? 'transition hover:bg-zinc-50' : 'cursor-default'"
          :disabled="!actionable(item)"
          @click="open(item)"
        >
          <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-red-500" />
          <span class="min-w-0 flex-1">
            <span class="block whitespace-pre-line text-sm leading-relaxed text-zinc-800">
              {{ item.body }}
            </span>
            <span class="mt-1 block text-xs text-zinc-400">{{ timeText(item.createdAt) }}</span>
          </span>
        </button>
        <div class="flex justify-end border-t border-red-100 px-4 py-2">
          <button
            type="button"
            class="text-xs font-medium text-red-600 transition hover:text-red-700"
            @click="emit('confirm', item.id)"
          >
            知道了
          </button>
        </div>
      </div>
    </div>

    <p
      v-if="!items.length"
      class="rounded-xl bg-white px-4 py-6 text-center text-sm text-zinc-400"
    >
      还没有通知。
    </p>
    <div v-else-if="rest.length" class="space-y-2">
      <button
        v-for="item in rest"
        :key="item.id"
        type="button"
        class="flex w-full items-start gap-3 rounded-xl bg-white px-4 py-3 text-left disabled:opacity-100"
        :class="actionable(item) ? 'transition hover:ring-1 hover:ring-zinc-300' : 'cursor-default'"
        :disabled="!actionable(item)"
        @click="open(item)"
      >
        <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full" :class="marker(item)" />
        <span class="min-w-0 flex-1">
          <span class="block whitespace-pre-line text-sm leading-relaxed text-zinc-700">
            {{ item.body }}
          </span>
          <span class="mt-1 block text-xs text-zinc-400">{{ timeText(item.createdAt) }}</span>
        </span>
      </button>
    </div>
  </section>
</template>
