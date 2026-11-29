<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, type BudgetInfo, type Contract, type Me, type NotificationItem } from './api'
import { stateLabel, stateTone } from './lib/state'
import AuthModal from './components/AuthModal.vue'
import BudgetCard from './components/BudgetCard.vue'
import BudgetModal from './components/BudgetModal.vue'
import ContractForm from './components/ContractForm.vue'
import ContractDetail from './components/ContractDetail.vue'
import FriendInviteView from './components/FriendInviteView.vue'
import FriendsView from './components/FriendsView.vue'
import NotificationsView from './components/NotificationsView.vue'
import SupervisedList from './components/SupervisedList.vue'
import SuperviseView from './components/SuperviseView.vue'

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
const tab = ref<'main' | 'friends' | 'supervised' | 'notifications'>('main')
const supervisedId = ref<number | null>(null)
const notifications = ref<NotificationItem[]>([])
const unread = ref(0)
const criticalUnread = ref(0)
const showBudget = ref(false)
const creating = ref(false)
const loading = ref(true)
const error = ref('')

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

async function loadNotifications() {
  if (!me.value?.authenticated) {
    notifications.value = []
    unread.value = 0
    criticalUnread.value = 0
    return
  }
  try {
    const n = await api.listNotifications()
    notifications.value = n.items
    unread.value = n.unreadCount
    criticalUnread.value = n.criticalUnread
  } catch {
    notifications.value = []
    unread.value = 0
    criticalUnread.value = 0
  }
}

async function openNotifications() {
  tab.value = 'notifications'
  await loadNotifications()
  if (unread.value > 0) {
    try {
      await api.markNotificationsRead()
    } catch {
      // 保留未读数，下次进入再试
    }
    // critical 不在批量已读范围内，要重新拉一次才知道徽标还剩几条
    await loadNotifications()
  }
}

async function confirmNotification(id: number) {
  try {
    await api.markNotificationRead(id)
  } catch {
    return
  }
  await loadNotifications()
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
    await loadBudget()
    void loadNotifications()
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

function openContract(id: number) {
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
  authMode.value = null
  tab.value = 'main'
  supervisedId.value = null
  creating.value = false
  showBudget.value = false
  void load()
}

async function logout() {
  error.value = ''
  try {
    await api.logout()
    tab.value = 'main'
    supervisedId.value = null
    creating.value = false
    showBudget.value = false
    await load()
  } catch (e) {
    error.value = (e as Error).message
  }
}

onMounted(() => {
  if (!shareToken.value && !inviteToken.value) load()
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
      <header class="mb-8">
        <div class="flex items-start justify-between gap-4">
          <div>
            <h1 class="text-lg font-semibold tracking-tight">打卡</h1>
            <p class="mt-1 text-sm text-zinc-500">你的自律，是你消费的许可证</p>
          </div>
          <button
            v-if="me && !me.authenticated"
            type="button"
            class="shrink-0 rounded-full border border-zinc-300 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:border-zinc-900"
            @click="authMode = 'login'"
          >
            登录 / 注册
          </button>
        </div>
        <div
          v-if="me && me.authenticated"
          class="mt-4 flex items-center justify-between gap-3 border-t border-zinc-200 pt-3"
        >
          <span class="min-w-0 truncate text-xs text-zinc-400" :title="me.account">
            {{ me.account }}
          </span>
          <div class="flex shrink-0 items-center gap-3">
            <button
              type="button"
              class="text-xs text-zinc-500 underline underline-offset-2 hover:text-zinc-900"
              @click="authMode = 'password'"
            >
              修改密码
            </button>
            <button
              type="button"
              class="text-xs text-zinc-500 underline underline-offset-2 hover:text-zinc-900"
              @click="logout"
            >
              退出
            </button>
          </div>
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
          :class="tab === 'notifications' ? 'bg-white text-zinc-900 shadow-sm' : 'text-zinc-500'"
          @click="openNotifications"
        >
          <span class="inline-flex items-center gap-1">
            通知
            <span
              v-if="unread > 0"
              class="rounded-full px-1.5 py-0.5 text-[10px] leading-none text-white"
              :class="criticalUnread > 0 ? 'bg-red-600' : 'bg-red-500'"
            >
              {{ unread > 99 ? '99+' : unread }}
            </span>
          </span>
        </button>
      </nav>

      <template v-if="tab === 'main'">
        <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>
        <p v-else-if="error" class="text-sm text-red-600">{{ error }}</p>

        <div v-else class="space-y-5">
          <BudgetCard :budget="budget" @edit="showBudget = true" />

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
            :budget-info="budget"
            @updated="onUpdated"
            @open-friends="tab = 'friends'"
            @create-new="creating = true"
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
      <FriendsView v-else-if="tab === 'friends'" />
      <SupervisedList v-else-if="tab === 'supervised'" @open="(id) => (supervisedId = id)" />
      <NotificationsView
        v-else
        :items="notifications"
        @open-friends="tab = 'friends'"
        @open-contract="openContract"
        @confirm="confirmNotification"
      />
    </div>

    <BudgetModal
      v-if="showBudget"
      :budget="budget"
      @close="showBudget = false"
      @saved="onBudgetSaved"
    />

    <AuthModal
      v-if="authMode"
      :mode="authMode"
      @close="authMode = null"
      @done="onAuthDone"
    />
  </div>
</template>
