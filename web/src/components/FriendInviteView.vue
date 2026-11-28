<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type Friend, type FriendInviteInfo, type Me } from '../api'
import AuthModal from './AuthModal.vue'

const props = defineProps<{ token: string }>()

const info = ref<FriendInviteInfo | null>(null)
const me = ref<Me | null>(null)
const loading = ref(true)
const error = ref('')
const authMode = ref<'login' | 'register' | null>(null)
const accepting = ref(false)
const acceptedFriend = ref<Friend | null>(null)

onMounted(async () => {
  try {
    info.value = await api.getFriendInvite(props.token)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
  try {
    me.value = await api.me()
  } catch {
    me.value = null
  }
})

function onAuthDone(user: Me) {
  me.value = user
  authMode.value = null
}

async function accept() {
  if (!me.value?.authenticated) {
    authMode.value = 'login'
    return
  }
  if (accepting.value) return
  error.value = ''
  accepting.value = true
  try {
    acceptedFriend.value = await api.acceptFriendInvite(props.token)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    accepting.value = false
  }
}

function home() {
  window.location.href = '/'
}

function dateText(ts: number) {
  return new Date(ts * 1000).toLocaleDateString('zh-CN', {
    year: 'numeric',
    month: 'long',
    day: 'numeric',
  })
}
</script>

<template>
  <div class="min-h-screen bg-zinc-50 text-zinc-900">
    <div class="mx-auto max-w-md px-5 pb-20 pt-10">
      <p v-if="loading" class="text-sm text-zinc-500">加载中…</p>

      <div v-else-if="error && !info" class="space-y-4">
        <p class="text-sm text-red-600">{{ error }}</p>
        <button type="button" class="text-xs text-zinc-500 underline" @click="home">
          回到首页
        </button>
      </div>

      <template v-else-if="info">
        <header class="mb-8">
          <p class="text-xs text-zinc-400">好友邀请</p>
          <h1 class="mt-1 text-lg font-semibold tracking-tight">
            {{ info.name || info.account }} 邀请你成为好友
          </h1>
          <p class="mt-1 text-xs text-zinc-400">{{ info.account }}</p>
        </header>

        <div v-if="acceptedFriend" class="space-y-4 rounded-2xl bg-white p-6 text-center">
          <p class="text-sm text-zinc-500">你们已经是好友</p>
          <p class="text-lg font-semibold">
            {{ acceptedFriend.name || acceptedFriend.account }}
          </p>
          <p class="text-xs leading-relaxed text-zinc-400">
            接受后，你可以在「好友」里管理关系，也可以看到 TA 分享给你的合约。
          </p>
          <button
            type="button"
            class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white"
            @click="home"
          >
            回到首页
          </button>
        </div>

        <div v-else class="space-y-4 rounded-2xl bg-white p-6">
          <p class="text-sm leading-relaxed text-zinc-500">
            接受邀请后，你们会成为好友。链接一次性有效，有效期至
            <span class="font-medium text-zinc-700">{{ dateText(info.expiresAt) }}</span>。
          </p>
          <p v-if="error" class="text-sm text-red-600">{{ error }}</p>
          <button
            type="button"
            class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white disabled:opacity-30"
            :disabled="accepting"
            @click="accept"
          >
            {{
              accepting
                ? '处理中…'
                : me?.authenticated
                  ? '接受邀请'
                  : '登录 / 注册后接受'
            }}
          </button>
          <button type="button" class="w-full text-xs text-zinc-400 underline" @click="home">
            回到首页
          </button>
        </div>
      </template>
    </div>

    <AuthModal
      v-if="authMode"
      :mode="authMode"
      @close="authMode = null"
      @done="onAuthDone"
    />
  </div>
</template>
