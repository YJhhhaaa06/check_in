<script setup lang="ts">
import type { ThreadItem } from '../api'

defineProps<{ threads: ThreadItem[] }>()
const emit = defineEmits<{ open: [number] }>()

function timeText(ts: number) {
  const d = new Date(ts * 1000)
  const diff = (Date.now() - d.getTime()) / 1000
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  return d.toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })
}

function displayName(t: ThreadItem) {
  return t.peerName || t.peerAccount || '系统通知'
}
</script>

<template>
  <section class="space-y-5">
    <div>
      <h2 class="text-base font-semibold tracking-tight">消息</h2>
      <p class="mt-1 text-xs leading-relaxed text-zinc-500">
        每位被监督者一个会话，规则改动不会把列表刷满；当天改了几处会在会话里汇总成一行。
      </p>
    </div>

    <p
      v-if="!threads.length"
      class="rounded-xl bg-white px-4 py-6 text-center text-sm text-zinc-400"
    >
      还没有消息。
    </p>
    <div v-else class="space-y-2">
      <button
        v-for="t in threads"
        :key="t.peerId"
        type="button"
        class="flex w-full items-start gap-3 rounded-xl bg-white px-4 py-3 text-left transition hover:ring-1 hover:ring-zinc-300"
        @click="emit('open', t.peerId)"
      >
        <span
          class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full"
          :class="t.criticalUnread > 0 ? 'bg-red-500' : t.unread > 0 ? 'bg-zinc-400' : 'bg-transparent'"
        />
        <span class="min-w-0 flex-1">
          <span class="flex items-baseline justify-between gap-3">
            <span class="truncate text-sm font-medium text-zinc-800">{{ displayName(t) }}</span>
            <span class="shrink-0 text-xs text-zinc-400">{{ timeText(t.previewAt) }}</span>
          </span>
          <span class="mt-1 flex items-center justify-between gap-3">
            <span class="truncate text-xs leading-relaxed text-zinc-500">{{ t.preview }}</span>
            <span
              v-if="t.unread > 0"
              class="shrink-0 rounded-full px-1.5 py-0.5 text-[10px] leading-none text-white"
              :class="t.criticalUnread > 0 ? 'bg-red-600' : 'bg-zinc-400'"
            >
              {{ t.unread }}
            </span>
          </span>
        </span>
      </button>
    </div>
  </section>
</template>
