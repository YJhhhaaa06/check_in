<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type Friend, type FriendRequests } from '../api'

const emit = defineEmits<{ message: [friend: Friend] }>()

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
const editingId = ref<number | null>(null)
const remarkDraft = ref('')
const remarkSaving = ref(false)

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
  if (!window.confirm(`解除与 ${f.account} 的好友关系？聊天记录会保留，但双方不能再发消息；已分享的合约会同时失效。`)) return
  actionId.value = f.id
  error.value = ''
  notice.value = ''
  try {
    await api.removeFriend(f.id)
    if (editingId.value === f.id) cancelEditRemark()
    notice.value = `已解除与 ${f.account} 的好友关系`
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    actionId.value = null
  }
}

function startEditRemark(f: Friend) {
  editingId.value = f.id
  remarkDraft.value = f.remark ?? ''
  error.value = ''
  notice.value = ''
}

function cancelEditRemark() {
  editingId.value = null
  remarkDraft.value = ''
}

async function saveRemark(f: Friend) {
  if (remarkSaving.value) return
  const remark = remarkDraft.value.trim()
  if (!remark) {
    error.value = '备注不能为空'
    return
  }
  remarkSaving.value = true
  error.value = ''
  notice.value = ''
  try {
    await api.setFriendRemark(f.id, remark)
    editingId.value = null
    remarkDraft.value = ''
    notice.value = '备注已保存'
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    remarkSaving.value = false
  }
}

async function clearRemark(f: Friend) {
  if (remarkSaving.value) return
  remarkSaving.value = true
  error.value = ''
  notice.value = ''
  try {
    await api.clearFriendRemark(f.id)
    editingId.value = null
    remarkDraft.value = ''
    notice.value = '备注已清除'
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    remarkSaving.value = false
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
        <div v-for="f in friends" :key="f.id" class="rounded-xl bg-white px-4 py-3">
          <div class="flex items-center justify-between gap-3">
            <div class="min-w-0">
              <p class="truncate text-sm">{{ f.name || f.account }}</p>
              <p class="truncate text-xs text-zinc-400">{{ f.account }}</p>
            </div>
            <div class="flex shrink-0 items-center gap-3">
              <button
                type="button"
                class="text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900"
                @click="emit('message', f)"
              >
                发消息
              </button>
              <button
                type="button"
                class="text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900 disabled:opacity-30"
                :disabled="actionId === f.id || remarkSaving"
                @click="startEditRemark(f)"
              >
                备注
              </button>
              <button
                type="button"
                class="text-xs text-zinc-400 underline underline-offset-2 hover:text-zinc-900 disabled:opacity-30"
                :disabled="actionId === f.id"
                @click="remove(f)"
              >
                解除
              </button>
            </div>
          </div>

          <form
            v-if="editingId === f.id"
            class="mt-3 space-y-2 border-t border-zinc-100 pt-3"
            @submit.prevent="saveRemark(f)"
          >
            <div class="flex gap-2">
              <input
                v-model="remarkDraft"
                type="text"
                placeholder="备注名（最多 24 个字符）"
                :aria-label="`${f.name || f.account} 的备注`"
                class="min-w-0 flex-1 rounded-lg border border-zinc-200 bg-white px-3 py-2 text-sm outline-none focus:border-zinc-900"
              />
              <button
                type="submit"
                :disabled="remarkSaving || !remarkDraft.trim()"
                class="shrink-0 rounded-lg bg-zinc-900 px-3 text-xs font-medium text-white disabled:opacity-30"
              >
                {{ remarkSaving ? '保存中…' : '保存' }}
              </button>
            </div>
            <div class="flex items-center justify-between text-xs">
              <button
                v-if="f.remark"
                type="button"
                class="text-zinc-500 underline underline-offset-2 hover:text-zinc-900 disabled:opacity-30"
                :disabled="remarkSaving"
                @click="clearRemark(f)"
              >
                清除备注
              </button>
              <span v-else class="text-zinc-300">备注仅自己可见</span>
              <button
                type="button"
                class="px-1 text-zinc-400 underline underline-offset-2 disabled:opacity-30"
                :disabled="remarkSaving"
                @click="cancelEditRemark"
              >
                取消
              </button>
            </div>
          </form>
        </div>
      </div>
    </template>
  </section>
</template>
