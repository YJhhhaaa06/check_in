<script setup lang="ts">
import type { ConversationItem } from '../api'

defineProps<{
  conversations: ConversationItem[]
  loading: boolean
  error: string
}>()

const emit = defineEmits<{ open: [peerId: number]; refresh: [] }>()

function timeText(ts: number) {
  const d = new Date(ts * 1000)
  const diff = (Date.now() - d.getTime()) / 1000
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  return d.toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })
}

function previewText(c: ConversationItem) {
  const mine = c.lastMessage.senderId !== c.peer.id
  if (c.lastMessage.recalled) return mine ? '你撤回了一条消息' : '对方撤回了一条消息'
  const text = c.lastMessage.content.replace(/\s+/g, ' ').trim()
  return (mine ? '我：' : '') + text
}
</script>

<template>
  <section class="space-y-5">
    <div class="flex items-start justify-between gap-3">
      <div>
        <h2 class="text-base font-semibold tracking-tight">会话</h2>
        <p class="mt-1 text-xs leading-relaxed text-zinc-500">
          和好友的私聊消息；解除好友后记录仍会保留。
        </p>
      </div>
      <button
        type="button"
        class="shrink-0 text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900 disabled:opacity-30"
        :disabled="loading"
        @click="emit('refresh')"
      >
        刷新
      </button>
    </div>

    <p v-if="error" class="text-sm text-red-600">{{ error }}</p>
    <p v-if="loading && !conversations.length" class="text-sm text-zinc-500">加载中…</p>
    <p
      v-else-if="!loading && !conversations.length && !error"
      class="rounded-xl bg-white px-4 py-10 text-center text-sm text-zinc-400"
    >
      还没有会话。去好友列表点「发消息」开始聊天。
    </p>
    <div v-else-if="conversations.length" class="space-y-2">
      <button
        v-for="c in conversations"
        :key="c.peer.id"
        type="button"
        class="flex w-full items-start gap-3 rounded-xl bg-white px-4 py-3 text-left transition hover:ring-1 hover:ring-zinc-300"
        @click="emit('open', c.peer.id)"
      >
        <span class="min-w-0 flex-1">
          <span class="flex items-baseline justify-between gap-3">
            <span class="flex min-w-0 items-center gap-2">
              <span class="truncate text-sm font-medium text-zinc-800">
                {{ c.peer.name || c.peer.account }}
              </span>
              <span
                v-if="!c.peer.isFriend"
                class="shrink-0 rounded-full bg-zinc-100 px-1.5 py-0.5 text-[10px] leading-none text-zinc-400"
              >
                已不是好友
              </span>
            </span>
            <span class="shrink-0 text-xs text-zinc-400">{{ timeText(c.lastMessage.createdAt) }}</span>
          </span>
          <span class="mt-1 flex items-center justify-between gap-3">
            <span
              class="truncate text-xs leading-relaxed"
              :class="c.lastMessage.recalled ? 'italic text-zinc-400' : 'text-zinc-500'"
            >
              {{ previewText(c) }}
            </span>
            <span
              v-if="c.unread > 0"
              class="shrink-0 rounded-full bg-red-500 px-1.5 py-0.5 text-[10px] leading-none text-white"
            >
              {{ c.unread > 99 ? '99+' : c.unread }}
            </span>
          </span>
        </span>
      </button>
    </div>
  </section>
</template>
