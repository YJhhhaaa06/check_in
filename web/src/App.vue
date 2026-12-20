<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  api,
  type BudgetInfo,
  type Contract,
  type ConversationItem,
  type Friend,
  type Me,
  type MessageCreatedEvent,
  type MessageRecalledEvent,
  type ThreadDetail,
  type ThreadItem,
} from './api'
import { stateLabel, stateTone } from './lib/state'
import { resetDemo } from './demo'
import AuthModal from './components/AuthModal.vue'
import BudgetModal from './components/BudgetModal.vue'
import ChatThreadView from './components/ChatThreadView.vue'
import ChatsView from './components/ChatsView.vue'
import ContractForm from './components/ContractForm.vue'
import ContractDetail from './components/ContractDetail.vue'
import FriendInviteView from './components/FriendInviteView.vue'
import FriendsView from './components/FriendsView.vue'
import MessagesView from './components/MessagesView.vue'
import MessageThreadView from './components/MessageThreadView.vue'
import NicknameModal from './components/NicknameModal.vue'
import SupervisedList from './components/SupervisedList.vue'
import SuperviseView from './components/SuperviseView.vue'
import UserMenu from './components/UserMenu.vue'

// 没有路由库：/s/{token} 是监督者只读页，/f/{token} 是好友邀请页，其余走主流程
const shareMatch = window.location.pathname.match(/^\/s\/([^/]+)$/)
const shareToken = ref<string | null>(shareMatch ? shareMatch[1] : null)
const inviteMatch = window.location.pathname.match(/^\/f\/([^/]+)$/)
const inviteToken = ref<string | null>(inviteMatch ? inviteMatch[1] : null)

const contracts = ref<Contract[]>([])
const current = ref<Contract | null>(null)
const me = ref<Me | null>(null)
const budget = ref<BudgetInfo | null>(null)
const authMode = ref<'login' | 'register' | 'password' | null>(null)
const tab = ref<'main' | 'friends' | 'supervised' | 'chats'>('main')
const supervisedId = ref<number | null>(null)
const threads = ref<ThreadItem[]>([])
const unreadThreads = ref(0)
const criticalUnread = ref(0)
const threadPeerId = ref<number | null>(null)
const thread = ref<ThreadDetail | null>(null)
const notificationsOpen = ref(false)
const conversations = ref<ConversationItem[]>([])
const chatUnreadTotal = ref(0)
const chatLoading = ref(false)
const chatListError = ref('')
const activeChatPeerId = ref<number | null>(null)
const envelopeEl = ref<HTMLButtonElement | null>(null)
const notificationCloseEl = ref<HTMLButtonElement | null>(null)
const chatThreadRef = ref<InstanceType<typeof ChatThreadView> | null>(null)
let conversationRequestSeq = 0
let eventSource: EventSource | null = null
let sseHadError = false
let eventReconnectTimer: ReturnType<typeof setTimeout> | null = null
let eventReconnectDelay = 3000
const showBudget = ref(false)
const showNickname = ref(false)
const showUserMenu = ref(false)
const creating = ref(false)
const loading = ref(true)
const error = ref('')
const demoMode = import.meta.env.VITE_DEMO === '1'

// 同一时间只有一个合约，其余都是历史
const history = computed(() =>
  contracts.value.filter((c) => c.id !== current.value?.id),
)

async function loadBudget() {
  try {
    budget.value = await api.getBudget()
  } catch {
    // 保留旧值；首次失败时预算卡会提示设置
  }
}

async function loadThreads() {
  if (!me.value?.authenticated) {
    threads.value = []
    unreadThreads.value = 0
    criticalUnread.value = 0
    return
  }
  try {
    const t = await api.listThreads()
    threads.value = t.threads
    unreadThreads.value = t.unreadThreads
    criticalUnread.value = t.criticalUnread
  } catch {
    threads.value = []
    unreadThreads.value = 0
    criticalUnread.value = 0
  }
}

async function loadConversations() {
  const seq = ++conversationRequestSeq
  if (!me.value?.authenticated) {
    conversations.value = []
    chatUnreadTotal.value = 0
    chatLoading.value = false
    chatListError.value = ''
    return
  }
  chatLoading.value = true
  chatListError.value = ''
  try {
    const res = await api.listConversations()
    if (seq !== conversationRequestSeq || !me.value?.authenticated) return
    conversations.value = res.conversations
    chatUnreadTotal.value = res.unreadTotal
  } catch (e) {
    if (seq !== conversationRequestSeq || !me.value?.authenticated) return
    chatListError.value = (e as Error).message
  } finally {
    if (seq === conversationRequestSeq) chatLoading.value = false
  }
}

async function openChats() {
  tab.value = 'chats'
  activeChatPeerId.value = null
  await loadConversations()
}

function openChatWith(friend: Friend) {
  tab.value = 'chats'
  activeChatPeerId.value = friend.id
  void loadConversations()
}

function openChatFromList(peerId: number) {
  activeChatPeerId.value = peerId
}

function closeChatThread() {
  activeChatPeerId.value = null
  void loadConversations()
}

async function openNotifications() {
  notificationsOpen.value = true
  threadPeerId.value = null
  thread.value = null
  await nextTick()
  notificationCloseEl.value?.focus()
  await loadThreads()
}

function closeNotifications() {
  notificationsOpen.value = false
  threadPeerId.value = null
  thread.value = null
  void nextTick(() => envelopeEl.value?.focus())
}

function clearEventReconnectTimer() {
  if (eventReconnectTimer !== null) {
    clearTimeout(eventReconnectTimer)
    eventReconnectTimer = null
  }
}

function disconnectEvents() {
  if (eventSource) {
    const es = eventSource
    eventSource = null
    es.close()
  }
  clearEventReconnectTimer()
  sseHadError = false
  eventReconnectDelay = 3000
}

function scheduleEventReconnect() {
  if (eventReconnectTimer !== null || !me.value?.authenticated) return
  const delay = eventReconnectDelay
  eventReconnectDelay = Math.min(eventReconnectDelay * 2, 30000)
  eventReconnectTimer = setTimeout(() => {
    eventReconnectTimer = null
    if (me.value?.authenticated) connectEvents(false)
  }, delay)
}

function syncAfterReconnect() {
  void loadThreads()
  void loadConversations()
  if (activeChatPeerId.value !== null) {
    void chatThreadRef.value?.refreshLatest()
  }
}

function connectEvents(resetBackoff = true) {
  if (eventSource) {
    const old = eventSource
    eventSource = null
    old.close()
  }
  clearEventReconnectTimer()
  if (resetBackoff) eventReconnectDelay = 3000
  if (!me.value?.authenticated) return
  const es = new EventSource('/api/events')
  eventSource = es
  es.onopen = () => {
    eventReconnectDelay = 3000
    if (sseHadError) {
      sseHadError = false
      syncAfterReconnect()
    }
  }
  es.onerror = () => {
    sseHadError = true
    // 网络错误时浏览器自动重连；被服务端拒绝（fail connection）时需手动重建。
    if (es.readyState === EventSource.CLOSED && eventSource === es) {
      eventSource = null
      es.close()
      scheduleEventReconnect()
    }
  }
  es.addEventListener('message.created', (ev) => {
    try {
      const data = JSON.parse((ev as MessageEvent).data) as MessageCreatedEvent
      if (activeChatPeerId.value !== null && activeChatPeerId.value === data.peer.id) {
        void chatThreadRef.value?.handleCreated(data.message)
      }
      void loadConversations()
    } catch {
      // 忽略格式异常的事件
    }
  })
  es.addEventListener('message.recalled', (ev) => {
    try {
      const data = JSON.parse((ev as MessageEvent).data) as MessageRecalledEvent
      if (activeChatPeerId.value !== null && activeChatPeerId.value === data.peerId) {
        chatThreadRef.value?.handleRecalled(data.messageId)
      }
      void loadConversations()
    } catch {
      // 忽略格式异常的事件
    }
  })
}

function onVisibilityChange() {
  if (document.visibilityState !== 'visible' || !me.value?.authenticated) return
  if (!eventSource || eventSource.readyState === EventSource.CLOSED) {
    connectEvents(false)
  }
  void loadThreads()
  void loadConversations()
  if (activeChatPeerId.value !== null) {
    void chatThreadRef.value?.refreshLatest()
  }
}

async function openThread(peerId: number) {
  threadPeerId.value = peerId
  try {
    await api.markThreadRead(peerId)
  } catch {
    // 标记失败就按未读展示，下次进入再试
  }
  try {
    thread.value = await api.getThread(peerId)
  } catch {
    thread.value = null
  }
  void loadThreads()
}

function closeThread() {
  threadPeerId.value = null
  thread.value = null
  void loadThreads()
}

async function confirmMessage(id: number) {
  try {
    await api.markNotificationRead(id)
    if (threadPeerId.value !== null) {
      thread.value = await api.getThread(threadPeerId.value)
    }
  } catch {
    // 保留待确认状态，下次再试
  }
  void loadThreads()
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [user, list] = await Promise.all([api.me(), api.listContracts()])
    me.value = user
    contracts.value = list
    current.value = list.find((c) => c.status === 'active') ?? list[0] ?? null
    creating.value = !current.value
    if (user.authenticated) {
      if (!eventSource || eventSource.readyState === EventSource.CLOSED) {
        connectEvents(false)
      }
    } else {
      disconnectEvents()
    }
    await loadBudget()
    void loadThreads()
    void loadConversations()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

function onCreated(c: Contract) {
  contracts.value = [c, ...contracts.value]
  current.value = c
  creating.value = false
  void loadBudget()
}

function onUpdated(c: Contract) {
  current.value = c
  contracts.value = contracts.value.map((x) => (x.id === c.id ? c : x))
  void loadBudget()
}

function onBudgetSaved(b: BudgetInfo) {
  budget.value = b
  showBudget.value = false
}

function onNicknameSaved(name: string) {
  if (me.value) me.value = { ...me.value, name }
  showNickname.value = false
}

function openBudgetFromMenu() {
  showUserMenu.value = false
  showBudget.value = true
}

function openNicknameFromMenu() {
  showUserMenu.value = false
  showNickname.value = true
}

function openPasswordFromMenu() {
  showUserMenu.value = false
  authMode.value = 'password'
}

function logoutFromMenu() {
  showUserMenu.value = false
  void logout()
}

function resetDemoData() {
  resetDemo()
  window.location.reload()
}

function openContract(id: number) {
  notificationsOpen.value = false
  const own = contracts.value.find((c) => c.id === id)
  if (own) {
    current.value = own
    creating.value = false
    tab.value = 'main'
    return
  }
  supervisedId.value = id
}

function onAuthDone(user: Me) {
  me.value = user
  disconnectEvents()
  authMode.value = null
  tab.value = 'main'
  supervisedId.value = null
  threadPeerId.value = null
  thread.value = null
  notificationsOpen.value = false
  conversationRequestSeq++
  conversations.value = []
  chatUnreadTotal.value = 0
  chatListError.value = ''
  activeChatPeerId.value = null
  creating.value = false
  showBudget.value = false
  showNickname.value = false
  showUserMenu.value = false
  if (user.authenticated) connectEvents()
  void load()
}

async function logout() {
  error.value = ''
  try {
    await api.logout()
    disconnectEvents()
    tab.value = 'main'
    supervisedId.value = null
    threadPeerId.value = null
    thread.value = null
    notificationsOpen.value = false
    conversationRequestSeq++
    conversations.value = []
    chatUnreadTotal.value = 0
    chatListError.value = ''
    activeChatPeerId.value = null
    creating.value = false
    showBudget.value = false
    showNickname.value = false
    showUserMenu.value = false
    await load()
  } catch (e) {
    error.value = (e as Error).message
  }
}

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibilityChange)
  if (!shareToken.value && !inviteToken.value) load()
})

onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onVisibilityChange)
  disconnectEvents()
})
</script>

<template>
  <SuperviseView v-if="shareToken" :token="shareToken" />
  <FriendInviteView v-else-if="inviteToken" :token="inviteToken" />
  <SuperviseView
    v-else-if="supervisedId"
    :contract-id="supervisedId"
    show-back
    @back="supervisedId = null"
  />
  <div v-else class="min-h-screen bg-zinc-50 text-zinc-900">
    <div class="mx-auto max-w-md px-5 pb-20 pt-10">
      <p
        v-if="demoMode"
        class="mb-4 rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-[11px] leading-relaxed text-amber-700"
      >
        演示体验版：数据保存在当前浏览器，可自由体验打卡、手记、对账与互相监督；右上角菜单可重置演示数据。
      </p>
      <header class="mb-6 flex items-center justify-between gap-4">
        <h1 class="text-lg font-semibold tracking-tight">打卡</h1>
        <div class="flex shrink-0 items-center gap-2">
          <template v-if="me && me.authenticated">
            <button
              ref="envelopeEl"
              type="button"
              class="relative rounded-full border border-zinc-300 bg-white p-2 text-zinc-600 transition hover:border-zinc-900 hover:text-zinc-900"
              aria-label="通知"
              @click="openNotifications"
            >
              <svg
                class="h-5 w-5"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                aria-hidden="true"
              >
                <rect x="3" y="5" width="18" height="14" rx="2"></rect>
                <path d="m3 7 9 6 9-6"></path>
              </svg>
              <span
                v-if="unreadThreads > 0"
                class="absolute -right-1.5 -top-1.5 min-w-[16px] rounded-full px-1 py-0.5 text-center text-[10px] leading-none text-white"
                :class="criticalUnread > 0 ? 'bg-red-600' : 'bg-zinc-500'"
              >
                {{ unreadThreads > 99 ? '99+' : unreadThreads }}
              </span>
            </button>
            <button
              type="button"
              class="rounded-full border border-zinc-300 bg-white p-2 text-zinc-600 transition hover:border-zinc-900 hover:text-zinc-900"
              aria-label="账号与设置"
              @click="showUserMenu = true"
            >
              <svg
                class="h-5 w-5"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.7"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <circle cx="12" cy="12" r="3"></circle>
                <path
                  d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"
                ></path>
              </svg>
            </button>
          </template>
          <button
            v-else-if="me && !me.authenticated"
            type="button"
            class="rounded-full border border-zinc-300 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:border-zinc-900"
            @click="authMode = 'login'"
          >
            登录 / 注册
          </button>
        </div>
      </header>

      <div
        v-if="me && !me.authenticated"
        class="mb-6 rounded-xl border border-zinc-200 bg-white px-4 py-3 text-xs leading-relaxed text-zinc-500"
      >
        当前是游客身份，换设备或清 cookie 会丢数据。
        <button
          type="button"
          class="font-medium text-zinc-900 underline underline-offset-2"
          @click="authMode = 'register'"
        >
          注册保存
        </button>
      </div>

      <nav v-if="me?.authenticated" class="mb-6 flex gap-2 rounded-xl bg-zinc-100 p-1 text-sm">
        <button
          type="button"
          class="flex-1 rounded-lg py-2 font-medium transition"
          :class="tab === 'main' ? 'bg-white text-zinc-900 shadow-sm' : 'text-zinc-500'"
          @click="tab = 'main'"
        >
          我的合约
        </button>
        <button
          type="button"
          class="flex-1 rounded-lg py-2 font-medium transition"
          :class="tab === 'friends' ? 'bg-white text-zinc-900 shadow-sm' : 'text-zinc-500'"
          @click="tab = 'friends'"
        >
          好友
        </button>
        <button
          type="button"
          class="flex-1 rounded-lg py-2 font-medium transition"
          :class="tab === 'supervised' ? 'bg-white text-zinc-900 shadow-sm' : 'text-zinc-500'"
          @click="tab = 'supervised'"
        >
          我监督的
        </button>
        <button
          type="button"
          class="flex-1 rounded-lg py-2 font-medium transition"
          :class="tab === 'chats' ? 'bg-white text-zinc-900 shadow-sm' : 'text-zinc-500'"
          @click="openChats"
        >
          <span class="inline-flex items-center gap-1">
            会话
            <span
              v-if="chatUnreadTotal > 0"
              class="rounded-full bg-red-500 px-1.5 py-0.5 text-[10px] leading-none text-white"
            >
              {{ chatUnreadTotal > 99 ? '99+' : chatUnreadTotal }}
            </span>
          </span>
        </button>
      </nav>

      <template v-if="tab === 'main'">
        <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>
        <p v-else-if="error" class="text-sm text-red-600">{{ error }}</p>

        <div v-else class="space-y-5">
          <template v-if="creating || !current">
            <ContractForm
              :budget-info="budget"
              @created="onCreated"
              @need-budget="showBudget = true"
            />
            <button
              v-if="current"
              type="button"
              class="w-full text-xs text-zinc-400 underline underline-offset-2"
              @click="creating = false"
            >
              取消
            </button>
          </template>
          <ContractDetail
            v-else
            :contract="current"
            :authenticated="!!me?.authenticated"
            @updated="onUpdated"
            @open-friends="tab = 'friends'"
            @create-new="creating = true"
            @open-supervised="(id) => (supervisedId = id)"
          />

          <div v-if="history.length" class="border-t border-zinc-200 pt-4">
            <p class="mb-2 text-xs text-zinc-400">历史合约</p>
            <div class="space-y-2">
              <button
                v-for="c in history"
                :key="c.id"
                type="button"
                class="flex w-full items-center justify-between gap-3 rounded-xl bg-white px-4 py-3 text-left transition hover:ring-1 hover:ring-zinc-300"
                @click="current = c; creating = false"
              >
                <span class="min-w-0">
                  <span class="block truncate text-sm text-zinc-800">{{ c.title }}</span>
                  <span class="mt-0.5 block text-xs text-zinc-400">
                    {{ c.startDate }} 起 {{ c.periodDays }} 天 · 解锁 ¥{{ (c.unlocked / 100).toFixed(0) }}
                  </span>
                </span>
                <span class="shrink-0 text-xs" :class="stateTone(c.submissionState)">
                  {{ stateLabel(c.submissionState) }}
                </span>
              </button>
            </div>
          </div>
        </div>
      </template>
      <FriendsView v-else-if="tab === 'friends'" @message="openChatWith" />
      <SupervisedList v-else-if="tab === 'supervised'" @open="(id) => (supervisedId = id)" />
      <template v-else-if="tab === 'chats'">
        <ChatThreadView
          v-if="activeChatPeerId !== null"
          ref="chatThreadRef"
          :key="activeChatPeerId"
          :peer-id="activeChatPeerId"
          :on-changed="loadConversations"
          @back="closeChatThread"
        />
        <ChatsView
          v-else
          :conversations="conversations"
          :loading="chatLoading"
          :error="chatListError"
          @open="openChatFromList"
          @refresh="loadConversations"
        />
      </template>
    </div>

    <div
      v-if="notificationsOpen"
      role="dialog"
      aria-modal="true"
      aria-label="通知中心"
      tabindex="-1"
      class="fixed inset-0 z-40 overflow-y-auto bg-zinc-50"
      @keydown.esc="closeNotifications"
    >
      <div class="mx-auto max-w-md px-5 pb-24 pt-6">
        <div class="mb-3 flex justify-end">
          <button
            ref="notificationCloseEl"
            type="button"
            class="text-xs text-zinc-500 underline underline-offset-2 hover:text-zinc-900"
            @click="closeNotifications"
          >
            关闭
          </button>
        </div>
        <MessageThreadView
          v-if="thread"
          :detail="thread"
          @back="closeThread"
          @confirm="confirmMessage"
          @open-contract="openContract"
        />
        <MessagesView v-else :threads="threads" @open="openThread" />
      </div>
    </div>

    <UserMenu
      v-if="showUserMenu && me?.authenticated"
      :me="me"
      :budget="budget"
      :demo="demoMode"
      @close="showUserMenu = false"
      @edit-budget="openBudgetFromMenu"
      @nickname="openNicknameFromMenu"
      @password="openPasswordFromMenu"
      @logout="logoutFromMenu"
      @reset="resetDemoData"
    />

    <BudgetModal
      v-if="showBudget"
      :budget="budget"
      @close="showBudget = false"
      @saved="onBudgetSaved"
    />

    <NicknameModal
      v-if="showNickname"
      :current-name="me?.name ?? ''"
      @close="showNickname = false"
      @saved="onNicknameSaved"
    />

    <AuthModal
      v-if="authMode"
      :mode="authMode"
      @close="authMode = null"
      @done="onAuthDone"
    />
  </div>
</template>
