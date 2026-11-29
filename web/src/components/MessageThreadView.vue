<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type MessageItem, type ThreadDetail } from '../api'

const props = defineProps<{ detail: ThreadDetail }>()
const emit = defineEmits<{ back: []; confirm: [number]; openContract: [number] }>()

// 勾上「重要」只看违约与逃逸动作，取消后回到完整时间线
const importantOnly = ref(false)

const days = computed(() =>
  props.detail.days
    .map((d) => ({
      ...d,
      items: d.items.filter((i) => !importantOnly.value || i.severity === 'critical'),
    }))
    .filter((d) => d.items.length > 0),
)

function dayLabel(day: string) {
  const pad = (n: number) => String(n).padStart(2, '0')
  const key = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  const now = new Date()
  if (day === key(now)) return '今天'
  if (day === key(new Date(now.getTime() - 86400000))) return '昨天'
  return day.slice(5)
}

function timeText(ts: number) {
  const d = new Date(ts * 1000)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

// critical 用左侧红条标记；圆点只表示未读的普通 / 提醒消息
function dot(item: MessageItem) {
  if (item.read || item.severity === 'critical') return 'bg-transparent'
  if (item.severity === 'warn') return 'bg-amber-400'
  return 'bg-zinc-400'
}

// 被移出监督者后已失去合约访问权，只有这条通知和附带的资料图片还能看
function canOpenContract(item: MessageItem) {
  return !!item.contractId && item.type !== 'contract_supervisor_removed'
}

function openContract(item: MessageItem) {
  if (!canOpenContract(item) || !item.contractId) return
  emit('openContract', item.contractId)
}
</script>

<template>
  <section class="space-y-5">
    <div class="flex items-center gap-3">
      <button type="button" class="shrink-0 text-sm text-zinc-500 hover:text-zinc-900" @click="emit('back')">
        ← 返回
      </button>
      <div class="min-w-0 flex-1">
        <p class="truncate text-base font-semibold tracking-tight">
          {{ detail.peerName || '系统通知' }}
        </p>
        <p v-if="detail.peerAccount" class="truncate text-xs text-zinc-400">
          {{ detail.peerAccount }}
        </p>
      </div>
    </div>

    <button
      type="button"
      class="flex items-center gap-2 rounded-full border px-3 py-1.5 text-xs transition"
      :class="importantOnly ? 'border-red-300 bg-red-50 text-red-600' : 'border-zinc-200 bg-white text-zinc-500'"
      @click="importantOnly = !importantOnly"
    >
      <span
        class="flex h-3 w-3 items-center justify-center rounded-[3px] border text-[9px] leading-none"
        :class="importantOnly ? 'border-red-500 bg-red-500 text-white' : 'border-zinc-300 text-transparent'"
      >
        ✓
      </span>
      重要
      <span
        v-if="detail.criticalUnread > 0"
        class="rounded-full bg-red-500 px-1.5 py-0.5 text-[10px] leading-none text-white"
      >
        {{ detail.criticalUnread }}
      </span>
    </button>

    <p
      v-if="!days.length"
      class="rounded-xl bg-white px-4 py-6 text-center text-sm text-zinc-400"
    >
      {{ importantOnly ? '这个会话里没有违约或逃逸动作。' : '还没有消息。' }}
    </p>

    <div v-for="d in days" :key="d.day" class="space-y-2">
      <div class="flex items-baseline justify-between gap-3">
        <span class="shrink-0 text-xs font-medium text-zinc-500">{{ dayLabel(d.day) }}</span>
        <span
          v-if="d.summary && !importantOnly"
          class="min-w-0 text-right text-xs leading-relaxed text-zinc-400"
        >
          {{ d.summary }}
        </span>
      </div>

      <div class="space-y-2">
        <div
          v-for="item in d.items"
          :key="item.id"
          class="rounded-xl bg-white px-4 py-3"
          :class="item.severity === 'critical' ? 'border-l-2 border-red-500' : ''"
        >
          <div class="flex items-start gap-2">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full" :class="dot(item)" />
            <button
              type="button"
              class="min-w-0 flex-1 text-left"
              :class="canOpenContract(item) ? 'transition hover:text-zinc-900' : 'cursor-default'"
              :disabled="!canOpenContract(item)"
              @click="openContract(item)"
            >
              <span class="block text-sm leading-relaxed text-zinc-700">{{ item.body }}</span>
              <img
                v-if="item.pledgeVersion"
                :src="api.notificationPledgeImageUrl(item.id)"
                alt="承诺资料图片"
                class="mt-2 max-h-56 w-full rounded-lg object-cover"
              />
            </button>
          </div>
          <div class="mt-1 flex items-center justify-between gap-3 pl-4">
            <span class="text-xs text-zinc-400">{{ timeText(item.createdAt) }}</span>
            <button
              v-if="item.severity === 'critical' && !item.read"
              type="button"
              class="text-xs font-medium text-red-600 transition hover:text-red-700"
              @click="emit('confirm', item.id)"
            >
              知道了
            </button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
