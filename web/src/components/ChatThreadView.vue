<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { api, type ChatMessage, type ChatThreadResponse } from '../api'

const props = defineProps<{ peerId: number; onChanged: () => void }>()
const emit = defineEmits<{ back: [] }>()

const thread = ref<ChatThreadResponse | null>(null)
const messages = ref<ChatMessage[]>([])
const loading = ref(true)
const pageError = ref('')
const olderError = ref('')
const actionError = ref('')
const loadingOlder = ref(false)
const refreshing = ref(false)
const draft = ref('')
const sending = ref(false)
const pendingSend = ref<{ content: string; quoteId?: number; clientMsgId: string } | null>(null)
const quoting = ref<ChatMessage | null>(null)
const recallingId = ref<number | null>(null)
const listEl = ref<HTMLDivElement | null>(null)
const composerEl = ref<HTMLTextAreaElement | null>(null)
const now = ref(Date.now())

let ticker: ReturnType<typeof setInterval> | null = null
let pendingResync = false

const peer = computed(() => thread.value?.peer ?? null)
const isFriend = computed(() => peer.value?.isFriend ?? false)

function isMine(m: ChatMessage) {
  return !!peer.value && m.senderId !== peer.value.id
}

function senderLabel(senderId: number) {
  if (senderId === peer.value?.id) {
    return peer.value?.name || peer.value?.account || '对方'
  }
  return '我'
}

function canRecall(m: ChatMessage) {
  return isMine(m) && !m.recalled && now.value < (m.createdAt + 120) * 1000
}

function timeText(ts: number) {
  const d = new Date(ts * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  const today = new Date()
  const sameDay =
    d.getFullYear() === today.getFullYear() &&
    d.getMonth() === today.getMonth() &&
    d.getDate() === today.getDate()
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  if (sameDay) return hm
  return `${d.getMonth() + 1}/${d.getDate()} ${hm}`
}

function scrollBottom() {
  const el = listEl.value
  if (el) el.scrollTop = el.scrollHeight
}

async function markReadIfVisible() {
  if (document.visibilityState !== 'visible') return
  try {
    await api.markConversationRead(props.peerId)
  } catch {
    // 标记已读失败不阻塞阅读，下次进入再试
  }
  props.onChanged()
}

async function load() {
  loading.value = true
  pageError.value = ''
  olderError.value = ''
  actionError.value = ''
  quoting.value = null
  try {
    const data = await api.getConversationMessages(props.peerId)
    thread.value = data
    messages.value = data.messages
    await markReadIfVisible()
    loading.value = false
    await nextTick()
    scrollBottom()
    if (pendingResync) {
      pendingResync = false
      void refreshLatest()
    }
  } catch (e) {
    pageError.value = (e as Error).message
    loading.value = false
  }
}

async function refreshLatest() {
  if (refreshing.value || loading.value) {
    pendingResync = true
    return
  }
  refreshing.value = true
  actionError.value = ''
  let failed = false
  try {
    const previous = thread.value
    const data = await api.getConversationMessages(props.peerId)
    // 与本地已加载消息按 ID 合并：保留本地更新过的消息与撤回态，避免旧快照覆盖。
    const local = messages.value
    const mergedMap = new Map<number, ChatMessage>()
    for (const m of data.messages) mergedMap.set(m.id, m)
    for (const localMsg of local) {
      const respMsg = mergedMap.get(localMsg.id)
      if (!respMsg) {
        mergedMap.set(localMsg.id, localMsg)
        continue
      }
      let merged = respMsg
      if (localMsg.recalled && !respMsg.recalled) {
        merged = { ...respMsg, recalled: true, content: '' }
      }
      if (localMsg.quoted?.recalled && merged.quoted && !merged.quoted.recalled) {
        merged = { ...merged, quoted: { ...merged.quoted, content: '', recalled: true } }
      }
      mergedMap.set(localMsg.id, merged)
    }
    const merged = [...mergedMap.values()].sort((a, b) => a.id - b.id)
    const respOldest = data.messages[0]?.id
    const localHasOlder = respOldest !== undefined && local.some((m) => m.id < respOldest)
    messages.value = merged
    thread.value = {
      conversationId: data.conversationId,
      peer: data.peer,
      messages: merged,
      hasMore: localHasOlder ? (previous?.hasMore ?? false) : data.hasMore,
    }
    await markReadIfVisible()
    await nextTick()
    scrollBottom()
  } catch (e) {
    failed = true
    actionError.value = (e as Error).message
  } finally {
    refreshing.value = false
    if (!failed && pendingResync) {
      pendingResync = false
      void refreshLatest()
    }
  }
}

async function loadOlder() {
  if (loadingOlder.value || !thread.value?.hasMore || !messages.value.length) return
  loadingOlder.value = true
  olderError.value = ''
  try {
    const data = await api.getConversationMessages(props.peerId, messages.value[0].id)
    const existing = new Set(messages.value.map((m) => m.id))
    const older = data.messages.filter((m) => !existing.has(m.id))
    const el = listEl.value
    const prevHeight = el?.scrollHeight ?? 0
    const prevTop = el?.scrollTop ?? 0
    messages.value = [...older, ...messages.value]
    thread.value = { ...thread.value, hasMore: data.hasMore }
    await nextTick()
    if (el) el.scrollTop = el.scrollHeight - prevHeight + prevTop
  } catch (e) {
    olderError.value = (e as Error).message
  } finally {
    loadingOlder.value = false
  }
}

function newClientMsgId() {
  const c = globalThis.crypto as { randomUUID?: () => string } | undefined
  if (c?.randomUUID) return c.randomUUID()
  return `${Date.now()}-${Math.random().toString(36).slice(2, 12)}`.slice(0, 64)
}

async function send() {
  if (sending.value || !thread.value) return
  const content = draft.value.trim()
  if (!content) return
  if (!thread.value.peer.isFriend) {
    actionError.value = '你们已不是好友，无法发送消息'
    return
  }
  if (Array.from(content).length > 2000) {
    actionError.value = '消息过长（最多 2000 字）'
    return
  }
  sending.value = true
  actionError.value = ''
  const quoteId = quoting.value?.id
  const pending = pendingSend.value
  let clientMsgId: string
  if (pending && pending.content === content && pending.quoteId === quoteId) {
    clientMsgId = pending.clientMsgId
  } else {
    clientMsgId = newClientMsgId()
    pendingSend.value = { content, quoteId, clientMsgId }
  }
  try {
    const msg = await api.sendChatMessage(props.peerId, {
      content,
      quoteMessageId: quoteId,
      clientMsgId,
    })
    pendingSend.value = null
    if (!messages.value.some((m) => m.id === msg.id)) {
      messages.value = [...messages.value, msg]
    }
    draft.value = ''
    quoting.value = null
    await nextTick()
    scrollBottom()
    props.onChanged()
  } catch (e) {
    const message = (e as Error).message
    actionError.value = message
    if (message.includes('已不是好友') && thread.value) {
      thread.value = { ...thread.value, peer: { ...thread.value.peer, isFriend: false } }
    }
    if (message.includes('已撤回')) quoting.value = null
  } finally {
    sending.value = false
  }
}

function startQuote(m: ChatMessage) {
  quoting.value = m
  actionError.value = ''
  composerEl.value?.focus()
}

function applyRecalled(messageId: number, updated?: ChatMessage) {
  messages.value = messages.value.map((x) => {
    let next = updated && x.id === updated.id ? updated : x
    if (!updated && x.id === messageId) {
      next = { ...x, recalled: true, content: '' }
    }
    if (x.quoted && x.quoted.id === messageId) {
      next = { ...next, quoted: { ...x.quoted, content: '', recalled: true } }
    }
    return next
  })
  if (quoting.value?.id === messageId) quoting.value = null
}

async function recall(m: ChatMessage) {
  if (recallingId.value !== null) return
  recallingId.value = m.id
  actionError.value = ''
  try {
    const updated = await api.recallChatMessage(props.peerId, m.id)
    applyRecalled(updated.id, updated)
    props.onChanged()
  } catch (e) {
    actionError.value = (e as Error).message
  } finally {
    recallingId.value = null
  }
}

async function handleCreated(message: ChatMessage) {
  if (!thread.value || loading.value) {
    pendingResync = true
    return
  }
  if (messages.value.some((m) => m.id === message.id)) return
  const el = listEl.value
  const atBottom = el ? el.scrollHeight - el.scrollTop - el.clientHeight < 80 : true
  messages.value = [...messages.value, message]
  await nextTick()
  if (atBottom) scrollBottom()
  await markReadIfVisible()
}

function handleRecalled(messageId: number) {
  if (!thread.value || loading.value) {
    pendingResync = true
  }
  applyRecalled(messageId)
}

defineExpose({ handleCreated, handleRecalled, refreshLatest })

onMounted(() => {
  ticker = setInterval(() => {
    now.value = Date.now()
  }, 1000)
  void load()
})

onBeforeUnmount(() => {
  if (ticker) clearInterval(ticker)
})
</script>

<template>
  <section class="space-y-4">
    <div class="flex items-center gap-3">
      <button
        type="button"
        class="shrink-0 text-sm text-zinc-500 hover:text-zinc-900"
        @click="emit('back')"
      >
        ← 返回
      </button>
      <div v-if="peer" class="min-w-0 flex-1">
        <p class="truncate text-base font-semibold tracking-tight">{{ peer.name || peer.account }}</p>
        <p class="truncate text-xs text-zinc-400">{{ peer.account }}</p>
      </div>
      <div v-else class="min-w-0 flex-1">
        <p class="text-base font-semibold tracking-tight">会话</p>
      </div>
      <button
        v-if="thread"
        type="button"
        class="shrink-0 text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900 disabled:opacity-30"
        :disabled="loading || refreshing"
        @click="refreshLatest"
      >
        {{ refreshing ? '刷新中…' : '刷新' }}
      </button>
    </div>

    <div
      v-if="peer && !peer.isFriend"
      class="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs leading-relaxed text-amber-700"
    >
      你们已不是好友，无法发送消息；聊天记录仍会保留。
    </div>

    <p
      v-if="loading"
      class="rounded-xl bg-white px-4 py-8 text-center text-sm text-zinc-400"
    >
      加载中…
    </p>
    <div v-else-if="pageError" class="space-y-3 rounded-xl bg-white px-4 py-8 text-center">
      <p class="text-sm text-red-600">{{ pageError }}</p>
      <button
        type="button"
        class="text-xs font-medium text-zinc-900 underline underline-offset-2"
        @click="load()"
      >
        重试
      </button>
    </div>
    <template v-else-if="thread">
      <div ref="listEl" class="max-h-[55vh] min-h-[280px] space-y-3 overflow-y-auto rounded-xl bg-white p-3">
        <div v-if="thread.hasMore" class="text-center">
          <button
            type="button"
            class="text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900 disabled:opacity-30"
            :disabled="loadingOlder"
            @click="loadOlder"
          >
            {{ loadingOlder ? '加载中…' : '加载更早消息' }}
          </button>
        </div>
        <p v-if="olderError" class="text-center text-xs text-red-600">{{ olderError }}</p>
        <p v-if="!messages.length" class="py-10 text-center text-sm text-zinc-400">
          {{ isFriend ? '还没有消息，打个招呼吧。' : '还没有消息。' }}
        </p>

        <template v-for="m in messages" :key="m.id">
          <div v-if="m.recalled" class="text-center text-xs text-zinc-400">
            {{ isMine(m) ? '你撤回了一条消息' : '对方撤回了一条消息' }}
          </div>
          <div v-else class="flex flex-col" :class="isMine(m) ? 'items-end' : 'items-start'">
            <div
              class="max-w-[82%] rounded-2xl px-3 py-2"
              :class="isMine(m) ? 'bg-zinc-900 text-white' : 'bg-zinc-100 text-zinc-800'"
            >
              <div
                v-if="m.quoted"
                class="mb-1.5 rounded-lg px-2 py-1 text-xs leading-relaxed"
                :class="isMine(m) ? 'bg-white/15 text-zinc-200' : 'bg-white text-zinc-500'"
              >
                <p class="truncate font-medium">{{ senderLabel(m.quoted.senderId) }}</p>
                <p v-if="m.quoted.recalled" class="italic">原消息已撤回</p>
                <p v-else class="max-h-10 overflow-hidden break-words">{{ m.quoted.content }}</p>
              </div>
              <p class="whitespace-pre-wrap break-words text-sm leading-relaxed">{{ m.content }}</p>
            </div>
            <div class="mt-1 flex items-center gap-2 px-1 text-[11px] text-zinc-400">
              <span>{{ timeText(m.createdAt) }}</span>
              <button type="button" class="hover:text-zinc-900" @click="startQuote(m)">引用</button>
              <button
                v-if="canRecall(m)"
                type="button"
                class="hover:text-zinc-900 disabled:opacity-30"
                :disabled="recallingId === m.id"
                @click="recall(m)"
              >
                {{ recallingId === m.id ? '撤回中…' : '撤回' }}
              </button>
            </div>
          </div>
        </template>
      </div>

      <p v-if="actionError" class="text-sm text-red-600">{{ actionError }}</p>

      <form class="space-y-2 rounded-xl bg-white p-3" @submit.prevent="send">
        <div
          v-if="quoting"
          class="flex items-start justify-between gap-2 rounded-lg bg-zinc-100 px-3 py-2 text-xs text-zinc-600"
        >
          <span class="min-w-0 truncate">
            引用 {{ senderLabel(quoting.senderId) }}：{{ quoting.recalled ? '原消息已撤回' : quoting.content }}
          </span>
          <button
            type="button"
            class="shrink-0 text-zinc-400 hover:text-zinc-900"
            aria-label="取消引用"
            @click="quoting = null"
          >
            ×
          </button>
        </div>
        <textarea
          ref="composerEl"
          v-model="draft"
          rows="2"
          aria-label="消息内容"
          :disabled="!isFriend || sending"
          :placeholder="isFriend ? '输入消息，最多 2000 字' : '你们已不是好友，无法发送消息'"
          class="w-full resize-none rounded-xl border border-zinc-200 bg-white px-3 py-2 text-sm outline-none focus:border-zinc-900 disabled:bg-zinc-50 disabled:text-zinc-400"
        ></textarea>
        <div class="flex justify-end">
          <button
            type="submit"
            :disabled="!isFriend || sending || !draft.trim()"
            class="rounded-xl bg-zinc-900 px-4 py-2 text-sm font-medium text-white transition disabled:opacity-30"
          >
            {{ sending ? '发送中…' : '发送' }}
          </button>
        </div>
      </form>
    </template>
  </section>
</template>
