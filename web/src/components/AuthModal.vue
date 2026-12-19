<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api, type Me } from '../api'
import { lockScroll, unlockScroll } from '../lib/scroll'

type Mode = 'login' | 'register' | 'password'

const props = defineProps<{ mode: Mode }>()
const emit = defineEmits<{ close: []; done: [Me] }>()

const active = ref<Mode>(props.mode)
const account = ref('')
const password = ref('')
const confirm = ref('')
const currentPassword = ref('')
const newPassword = ref('')
const newConfirm = ref('')
const error = ref('')
const success = ref('')
const submitting = ref(false)
const accountInput = ref<HTMLInputElement | null>(null)

watch(
  () => props.mode,
  (m) => {
    active.value = m
    error.value = ''
    success.value = ''
  },
)

const title = computed(() => {
  if (active.value === 'register') return '注册账号'
  if (active.value === 'password') return '修改密码'
  return '登录'
})

const subtitle = computed(() =>
  active.value === 'password' ? '修改后其他设备会退出登录' : '登录后数据可跨设备使用',
)

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}

onMounted(() => {
  lockScroll()
  window.addEventListener('keydown', onKey)
  accountInput.value?.focus()
})

onBeforeUnmount(() => {
  unlockScroll()
  window.removeEventListener('keydown', onKey)
})

function close() {
  emit('close')
}

function switchMode(m: 'login' | 'register') {
  active.value = m
  error.value = ''
  success.value = ''
  password.value = ''
  confirm.value = ''
}

async function submit() {
  if (submitting.value) return
  error.value = ''
  success.value = ''
  submitting.value = true
  try {
    if (active.value === 'login') {
      const me = await api.login(account.value.trim(), password.value)
      emit('done', me)
      return
    }
    if (active.value === 'register') {
      if (password.value !== confirm.value) {
        error.value = '两次密码不一致'
        return
      }
      const me = await api.register(account.value.trim(), password.value)
      emit('done', me)
      return
    }
    if (newPassword.value !== newConfirm.value) {
      error.value = '两次新密码不一致'
      return
    }
    await api.changePassword(currentPassword.value, newPassword.value)
    success.value = '密码已修改，其他设备已退出登录'
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/30 px-5 py-8"
    @click.self="close"
  >
    <div
      role="dialog"
      aria-modal="true"
      class="w-full max-w-sm rounded-2xl bg-white p-6 shadow-xl"
    >
      <div class="mb-5 flex items-start justify-between gap-4">
        <div>
          <h2 class="text-lg font-semibold tracking-tight">{{ title }}</h2>
          <p class="mt-1 text-xs text-zinc-400">{{ subtitle }}</p>
        </div>
        <button
          type="button"
          class="text-xl leading-none text-zinc-400 hover:text-zinc-900"
          aria-label="关闭"
          @click="close"
        >
          ×
        </button>
      </div>

      <div v-if="active !== 'password'" class="mb-5 flex rounded-lg bg-zinc-100 p-1">
        <button
          type="button"
          class="flex-1 rounded-md py-2 text-sm font-medium transition"
          :class="active === 'login' ? 'bg-white text-zinc-900 shadow-sm' : 'text-zinc-500'"
          @click="switchMode('login')"
        >
          登录
        </button>
        <button
          type="button"
          class="flex-1 rounded-md py-2 text-sm font-medium transition"
          :class="active === 'register' ? 'bg-white text-zinc-900 shadow-sm' : 'text-zinc-500'"
          @click="switchMode('register')"
        >
          注册
        </button>
      </div>

      <form class="space-y-4" @submit.prevent="submit">
        <template v-if="active !== 'password'">
          <div>
            <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="auth-account">
              账号
            </label>
            <input
              id="auth-account"
              ref="accountInput"
              v-model="account"
              type="text"
              autocomplete="username"
              placeholder="you@example.com"
              class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
            />
          </div>
          <div>
            <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="auth-password">
              密码
            </label>
            <input
              id="auth-password"
              v-model="password"
              type="password"
              :autocomplete="active === 'login' ? 'current-password' : 'new-password'"
              placeholder="至少 8 位"
              class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
            />
          </div>
          <div v-if="active === 'register'">
            <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="auth-confirm">
              确认密码
            </label>
            <input
              id="auth-confirm"
              v-model="confirm"
              type="password"
              autocomplete="new-password"
              class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
            />
          </div>
        </template>

        <template v-else>
          <div>
            <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="auth-current">
              当前密码
            </label>
            <input
              id="auth-current"
              v-model="currentPassword"
              type="password"
              autocomplete="current-password"
              class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
            />
          </div>
          <div>
            <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="auth-new">
              新密码
            </label>
            <input
              id="auth-new"
              v-model="newPassword"
              type="password"
              autocomplete="new-password"
              placeholder="至少 8 位"
              class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
            />
          </div>
          <div>
            <label class="mb-1.5 block text-sm font-medium text-zinc-700" for="auth-new-confirm">
              确认新密码
            </label>
            <input
              id="auth-new-confirm"
              v-model="newConfirm"
              type="password"
              autocomplete="new-password"
              class="w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-base outline-none focus:border-zinc-900"
            />
          </div>
        </template>

        <p
          v-if="active === 'register'"
          class="rounded-lg bg-zinc-50 px-3 py-2 text-xs leading-relaxed text-zinc-500"
        >
          仅用于登录和好友查找，不会发送邮件。忘记密码无法找回。
        </p>

        <p v-if="error" class="text-sm text-red-600">{{ error }}</p>
        <p v-if="success" class="text-sm text-emerald-600">{{ success }}</p>

        <button
          v-if="success"
          type="button"
          class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white"
          @click="close"
        >
          完成
        </button>
        <button
          v-else
          type="submit"
          :disabled="submitting"
          class="w-full rounded-xl bg-zinc-900 py-3.5 text-base font-medium text-white transition disabled:opacity-30"
        >
          {{
            submitting
              ? '处理中…'
              : active === 'login'
                ? '登录'
                : active === 'register'
                  ? '注册'
                  : '修改密码'
          }}
        </button>
      </form>
    </div>
  </div>
</template>
