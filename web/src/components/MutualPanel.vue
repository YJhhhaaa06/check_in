<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  api,
  type Contract,
  type Friend,
  type MutualInvite,
  type MutualView,
} from '../api'

const props = defineProps<{
  contract: Contract
  authenticated: boolean
}>()
const emit = defineEmits<{ changed: []; openSupervised: [number] }>()

const mutual = ref<MutualView | null>(null)
const friends = ref<Friend[]>([])
const selectedFriendId = ref<number | null>(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const notice = ref('')

function localDate() {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const today = localDate()

const relation = computed(() => props.contract.mutual ?? null)
// 当前关系可能属于用户的另一份合约，必须按关系 ID 对齐后才用伙伴合约信息与待确认数量。
const current = computed(() => {
  const r = relation.value
  const c = mutual.value?.current
  return r && c && c.id === r.id ? c : null
})
const relationActive = computed(() => relation.value?.status === 'active')
const effectiveToday = computed(() => {
  const r = relation.value
  if (!r || r.status !== 'active') return false
  if (r.effectiveFrom && today < r.effectiveFrom) return false
  return !r.effectiveTo || today <= r.effectiveTo
})
const effectiveTomorrow = computed(
  () => relationActive.value && !!relation.value?.effectiveFrom && today < relation.value.effectiveFrom,
)

const myInvites = computed(() => {
  const m = mutual.value
  if (!m) return { incoming: [] as MutualInvite[], outgoing: [] as MutualInvite[] }
  return {
    incoming: m.incoming.filter((i) => i.myContractId === props.contract.id),
    outgoing: m.outgoing.filter((i) => i.myContractId === props.contract.id),
  }
})
const hasInvites = computed(
  () => myInvites.value.incoming.length > 0 || myInvites.value.outgoing.length > 0,
)
const canInvite = computed(
  () => props.contract.status === 'active' && props.contract.strict && !relation.value,
)
const showInviteForm = computed(() => canInvite.value && !hasInvites.value)
const strictMissing = computed(
  () => props.contract.status === 'active' && !props.contract.strict && !relation.value,
)

const relationBadge = computed(() => {
  const r = relation.value
  if (!r) return ''
  if (r.status === 'ended') return '已解除'
  return effectiveToday.value ? '生效中' : '明日生效'
})
const relationLine = computed(() => {
  const r = relation.value
  if (!r) return ''
  if (r.status === 'ended') return '今天仍按互相监督处理，明天起恢复自我打卡。'
  return r.effectiveFrom
    ? `自 ${r.effectiveFrom} 起，双方打卡需对方确认。`
    : '双方打卡需对方确认。'
})

async function load(silent = false) {
  if (!silent) loading.value = true
  if (!props.authenticated) {
    loading.value = false
    return
  }
  try {
    const [m, list] = await Promise.all([api.getMutual(), api.listFriends()])
    mutual.value = m
    friends.value = list
    if (!list.some((f) => f.id === selectedFriendId.value)) {
      selectedFriendId.value = list[0]?.id ?? null
    }
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

async function run(action: () => Promise<unknown>, message = '') {
  if (busy.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const result = await action()
    notice.value = typeof result === 'string' ? result : message
    await load(true)
    emit('changed')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

function invite() {
  if (selectedFriendId.value === null) return
  void run(() => api.inviteMutual(selectedFriendId.value as number), '邀请已发出，等待对方接受。')
}

function accept(inv: MutualInvite) {
  void run(async () => {
    const r = await api.acceptMutualInvite(inv.id)
    return r.effectiveFrom ? `已接受，${r.effectiveFrom} 起生效。` : '已接受。'
  })
}

function decline(inv: MutualInvite) {
  void run(() => api.declineMutualInvite(inv.id), '已拒绝邀请。')
}

function cancel(inv: MutualInvite) {
  void run(() => api.cancelMutualInvite(inv.id), '已取消邀请。')
}

function endRelation() {
  const tip = effectiveTomorrow.value
    ? '互相监督尚未生效，确定解除？'
    : '今天仍按互相监督处理，明天起双方恢复自我打卡并通知对方。确定解除？'
  if (!window.confirm(tip)) return
  void run(() => api.endMutual(), '已解除，今天仍按互相监督处理。')
}

function friendLabel(f: Friend) {
  return f.remark || f.name || f.account
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="space-y-4">
    <p v-if="loading" class="text-xs text-zinc-400">加载中…</p>

    <template v-else>
      <p v-if="error" class="rounded-lg bg-red-50 px-3 py-2 text-xs text-red-600">{{ error }}</p>
      <p v-if="notice" class="rounded-lg bg-emerald-50 px-3 py-2 text-xs text-emerald-700">
        {{ notice }}
      </p>

      <div v-if="relation" class="rounded-2xl bg-white px-4 py-4">
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <p class="truncate text-sm font-medium text-zinc-800">
              与 {{ relation.partner.name || relation.partner.account }} 互相监督
            </p>
            <p class="mt-1 text-xs leading-relaxed text-zinc-400">{{ relationLine }}</p>
            <p v-if="current?.partnerContractTitle" class="mt-1 truncate text-xs text-zinc-400">
              对方合约：{{ current.partnerContractTitle }}
            </p>
          </div>
          <span
            class="shrink-0 rounded-full px-2 py-0.5 text-[11px]"
            :class="
              relationActive
                ? 'bg-zinc-900 text-white'
                : 'bg-zinc-100 text-zinc-500'
            "
          >
            {{ relationBadge }}
          </span>
        </div>

        <div v-if="current" class="mt-3 space-y-2">
          <p
            v-if="current.pendingForPartner > 0"
            class="rounded-xl bg-amber-50 px-3 py-2 text-xs text-amber-700"
          >
            我的 {{ current.pendingForPartner }} 项打卡待对方确认
          </p>
          <button
            v-if="current.pendingForMe > 0"
            type="button"
            class="flex w-full items-center justify-between gap-3 rounded-xl bg-zinc-900 px-3 py-2.5 text-left text-xs font-medium text-white"
            @click="emit('openSupervised', current.partnerContractId)"
          >
            <span>对方的 {{ current.pendingForMe }} 项打卡待我确认</span>
            <span class="shrink-0">去审批 ›</span>
          </button>
        </div>

        <button
          v-if="relationActive"
          type="button"
          class="mt-3 w-full rounded-lg border border-zinc-200 py-2 text-xs font-medium text-red-600 disabled:opacity-40"
          :disabled="busy"
          @click="endRelation"
        >
          解除互相监督
        </button>
      </div>

      <template v-if="!relation && hasInvites">
        <div
          v-for="inv in myInvites.incoming"
          :key="'in-' + inv.id"
          class="rounded-2xl bg-white px-4 py-4"
        >
          <p class="text-sm font-medium text-zinc-800">
            {{ inv.user.name || inv.user.account }} 邀请你互相监督
          </p>
          <p class="mt-1 text-xs leading-relaxed text-zinc-400">
            对方合约「{{ inv.otherContractTitle }}」。接受后从明天起双方打卡需对方确认。
          </p>
          <div class="mt-3 flex gap-2">
            <button
              type="button"
              class="flex-1 rounded-lg bg-zinc-900 py-2 text-xs font-medium text-white disabled:opacity-40"
              :disabled="busy"
              @click="accept(inv)"
            >
              接受
            </button>
            <button
              type="button"
              class="flex-1 rounded-lg border border-zinc-200 py-2 text-xs font-medium text-zinc-600 disabled:opacity-40"
              :disabled="busy"
              @click="decline(inv)"
            >
              拒绝
            </button>
          </div>
        </div>

        <div
          v-for="inv in myInvites.outgoing"
          :key="'out-' + inv.id"
          class="flex items-center justify-between gap-3 rounded-2xl bg-white px-4 py-3"
        >
          <div class="min-w-0">
            <p class="truncate text-sm text-zinc-800">
              已邀请 {{ inv.user.name || inv.user.account }}
            </p>
            <p class="mt-0.5 text-xs text-zinc-400">等待对方接受</p>
          </div>
          <button
            type="button"
            class="shrink-0 text-xs text-zinc-500 underline underline-offset-2 disabled:opacity-40"
            :disabled="busy"
            @click="cancel(inv)"
          >
            取消邀请
          </button>
        </div>
      </template>

      <div v-if="showInviteForm" class="rounded-2xl bg-white px-4 py-4">
        <p class="text-sm font-medium text-zinc-700">邀请好友互相监督</p>
        <p class="mt-1 text-xs leading-relaxed text-zinc-400">
          双方需互为好友且都开启严格模式；接受后次日生效，打卡需对方确认。
        </p>
        <div v-if="friends.length" class="mt-3 flex gap-2">
          <select
            v-model="selectedFriendId"
            class="min-w-0 flex-1 rounded-lg border border-zinc-200 bg-white px-2 py-2 text-xs text-zinc-800 outline-none focus:border-zinc-400"
          >
            <option v-for="f in friends" :key="f.id" :value="f.id">
              {{ friendLabel(f) }}（{{ f.account }}）
            </option>
          </select>
          <button
            type="button"
            class="shrink-0 rounded-lg bg-zinc-900 px-3 py-2 text-xs font-medium text-white disabled:opacity-40"
            :disabled="busy || selectedFriendId === null"
            @click="invite"
          >
            邀请
          </button>
        </div>
        <p v-else class="mt-2 text-xs text-zinc-400">还没有好友，请先到「好友」页添加。</p>
      </div>

      <p
        v-else-if="strictMissing"
        class="rounded-xl bg-white px-4 py-3 text-xs leading-relaxed text-zinc-400"
      >
        互相监督要求合约开启严格模式。
      </p>
    </template>
  </div>
</template>
