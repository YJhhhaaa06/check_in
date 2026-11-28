<script setup lang="ts">
import type { NotificationItem } from '../api'

defineProps<{ items: NotificationItem[] }>()
const emit = defineEmits<{ openFriends: []; openContract: [number] }>()

function timeText(ts: number) {
  const d = new Date(ts * 1000)
  const diff = (Date.now() - d.getTime()) / 1000
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  return d.toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })
}

function actionable(item: NotificationItem) {
  if (item.type === 'friend_request' || item.type === 'friend_accepted') return true
  return (
    (item.type === 'contract_shared' || item.type === 'contract_settled') && !!item.contractId
  )
}

function open(item: NotificationItem) {
  if (item.type === 'friend_request' || item.type === 'friend_accepted') {
    emit('openFriends')
    return
  }
  if ((item.type === 'contract_shared' || item.type === 'contract_settled') && item.contractId) {
    emit('openContract', item.contractId)
  }
}
</script>

<template>
  <section class="space-y-5">
    <div>
      <h2 class="text-base font-semibold tracking-tight">通知</h2>
      <p class="mt-1 text-xs leading-relaxed text-zinc-500">
        好友申请、被分享与对账结果会出现在这里。
      </p>
    </div>

    <p
      v-if="!items.length"
      class="rounded-xl bg-white px-4 py-6 text-center text-sm text-zinc-400"
    >
      还没有通知。
    </p>
    <div v-else class="space-y-2">
      <button
        v-for="item in items"
        :key="item.id"
        type="button"
        class="flex w-full items-start gap-3 rounded-xl bg-white px-4 py-3 text-left disabled:opacity-100"
        :class="actionable(item) ? 'transition hover:ring-1 hover:ring-zinc-300' : 'cursor-default'"
        :disabled="!actionable(item)"
        @click="open(item)"
      >
        <span
          class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full"
          :class="item.read ? 'bg-transparent' : 'bg-red-500'"
        />
        <span class="min-w-0 flex-1">
          <span class="block text-sm leading-relaxed text-zinc-700">{{ item.body }}</span>
          <span class="mt-1 block text-xs text-zinc-400">{{ timeText(item.createdAt) }}</span>
        </span>
      </button>
    </div>
  </section>
</template>
