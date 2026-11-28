<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type Friend, type FriendRequests } from '../api'

const friends = ref<Friend[]>([])
const requests = ref<FriendRequests>({ incoming: [], outgoing: [] })
const loading = ref(true)
const error = ref('')
const notice = ref('')
const account = ref('')
const submitting = ref(false)
const actionId = ref<number | null>(null)
const inviteUrl = ref('')
const inviteCopied = ref(false)
const inviteLoading = ref(false)

async function createInvite() {
  if (inviteLoading.value) return
  inviteLoading.value = true
  error.value = ''
  notice.value = ''
  try {
    const r = await api.createFriendInvite()
    inviteUrl.value = `${window.location.origin}/f/${r.token}`
    notice.value = '邀请链接已生成'
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    inviteLoading.value = false
  }
}

async function copyInvite() {
  try {
    await navigator.clipboard.writeText(inviteUrl.value)
    inviteCopied.value = true
    setTimeout(() => (inviteCopied.value = false), 2000)
  } catch {
    inviteCopied.value = false
  }
}

async function fetchAll() {
  const [f, r] = await Promise.all([api.listFriends(), api.listFriendRequests()])
  friends.value = f
  requests.value = r
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    await fetchAll()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

async function refresh() {
  try {
    await fetchAll()
  } catch (e) {
    error.value = (e as Error).message
  }
}

async function send() {
  if (submitting.value || !account.value.trim()) return
  submitting.value = true
  error.value = ''
  notice.value = ''
  try {
    await api.sendFriendRequest(account.value.trim())
    account.value = ''
    notice.value = '好友申请已发送'
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
}

async function accept(id: number) {
  if (actionId.value) return
  actionId.value = id
  error.value = ''
  notice.value = ''
  try {
    const f = await api.acceptFriendRequest(id)
    notice.value = `已添加 ${f.name || f.account} 为好友`
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    actionId.value = null
  }
}

async function decline(id: number) {
  if (actionId.value) return
  actionId.value = id
  error.value = ''
  notice.value = ''
  try {
    await api.declineFriendRequest(id)
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    actionId.value = null
  }
}

async function remove(f: Friend) {
  if (actionId.value) return
  if (!window.confirm(`解除与 ${f.account} 的好友关系？双方已分享的合约会同时失效。`)) return
  actionId.value = f.id
  error.value = ''
  notice.value = ''
  try {
    await api.removeFriend(f.id)
    notice.value = `已解除与 ${f.account} 的好友关系`
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    actionId.value = null
  }
}

onMounted(load)
</script>

<template>
  <section class="space-y-7">
    <div>
      <h2 class="text-base font-semibold tracking-tight">好友</h2>
      <p class="mt-1 text-xs leading-relaxed text-zinc-500">
        通过账号精确查找；对方接受后，才能把合约分享给 TA。
      </p>
    </div>

    <form class="space-y-3" @submit.prevent="send">
      <label class="block text-sm font-medium text-zinc-700" for="friend-account">添加好友</label>
      <div class="flex gap-2">
        <input
          id="friend-account"
          v-model="account"
          type="text"
          placeholder="friend@example.com"
          class="min-w-0 flex-1 rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
        />
        <button
          type="submit"
          :disabled="submitting || !account.trim()"
          class="shrink-0 rounded-xl bg-zinc-900 px-4 text-sm font-medium text-white transition disabled:opacity-30"
        >
          {{ submitting ? '发送中…' : '发送申请' }}
        </button>
      </div>
      <p class="text-xs text-zinc-400">账号是对方注册时填的邮箱形式，不会发送邮件。</p>
    </form>

    <p v-if="notice" class="text-sm text-emerald-600">{{ notice }}</p>
    <p v-if="error" class="text-sm text-red-600">{{ error }}</p>

    <div class="rounded-xl bg-white px-4 py-4">
      <div class="flex items-start justify-between gap-3">
        <div>
          <p class="text-sm font-medium text-zinc-700">邀请链接</p>
          <p class="mt-1 text-xs leading-relaxed text-zinc-400">
            一次性链接，7 天内有效；对方登录后打开即可加你为好友。
          </p>
        </div>
        <button
          type="button"
          class="shrink-0 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white disabled:opacity-30"
          :disabled="inviteLoading"
          @click="createInvite"
        >
          {{ inviteLoading ? '生成中…' : '生成' }}
        </button>
      </div>
      <div v-if="inviteUrl" class="mt-3">
        <p class="break-all text-xs text-zinc-700">{{ inviteUrl }}</p>
        <button
          type="button"
          class="mt-2 text-xs font-medium text-zinc-900 underline underline-offset-2"
          @click="copyInvite"
        >
          {{ inviteCopied ? '已复制' : '复制链接' }}
        </button>
      </div>
    </div>

    <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>
    <template v-else>
      <div v-if="requests.incoming.length" class="space-y-3">
        <h3 class="text-sm font-medium text-zinc-700">待处理</h3>
        <div
          v-for="r in requests.incoming"
          :key="r.id"
          class="flex items-center justify-between gap-3 rounded-xl bg-white px-4 py-3"
        >
          <div class="min-w-0">
            <p class="truncate text-sm">{{ r.user.name || r.user.account }}</p>
            <p class="truncate text-xs text-zinc-400">{{ r.user.account }}</p>
          </div>
          <div class="flex shrink-0 gap-2">
            <button
              type="button"
              class="rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white disabled:opacity-30"
              :disabled="actionId === r.id"
              @click="accept(r.id)"
            >
              接受
            </button>
            <button
              type="button"
              class="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs text-zinc-600 disabled:opacity-30"
              :disabled="actionId === r.id"
              @click="decline(r.id)"
            >
              拒绝
            </button>
          </div>
        </div>
      </div>

      <div v-if="requests.outgoing.length" class="space-y-3">
        <h3 class="text-sm font-medium text-zinc-700">等待对方接受</h3>
        <div
          v-for="r in requests.outgoing"
          :key="r.id"
          class="flex items-center justify-between gap-3 rounded-xl bg-white px-4 py-3"
        >
          <div class="min-w-0">
            <p class="truncate text-sm">{{ r.user.name || r.user.account }}</p>
            <p class="truncate text-xs text-zinc-400">{{ r.user.account }}</p>
          </div>
          <span class="shrink-0 text-xs text-zinc-400">{{ r.createdAt }}</span>
        </div>
      </div>

      <div class="space-y-3">
        <h3 class="text-sm font-medium text-zinc-700">
          我的好友 <span class="font-normal text-zinc-400">({{ friends.length }})</span>
        </h3>
        <p
          v-if="!friends.length"
          class="rounded-xl bg-white px-4 py-6 text-center text-sm text-zinc-400"
        >
          还没有好友。输入对方账号发送申请。
        </p>
        <div
          v-for="f in friends"
          :key="f.id"
          class="flex items-center justify-between gap-3 rounded-xl bg-white px-4 py-3"
        >
          <div class="min-w-0">
            <p class="truncate text-sm">{{ f.name || f.account }}</p>
            <p class="truncate text-xs text-zinc-400">{{ f.account }}</p>
          </div>
          <button
            type="button"
            class="shrink-0 text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900 disabled:opacity-30"
            :disabled="actionId === f.id"
            @click="remove(f)"
          >
            解除
          </button>
        </div>
      </div>
    </template>
  </section>
</template>
