<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import MarketWatch from './MarketWatch.vue'
import { request, type User } from './model'

function currentView() {
  const view = new URL(location.href).searchParams.get('view')
  return view === 'history' || view === 'replay' ? 'history' : 'quotes'
}
const mode = ref(currentView())
const account = ref<User>(),
  demo = ref(false),
  ready = ref(false),
  busy = ref(false),
  error = ref(''),
  code = ref(''),
  accountMenu = ref(false)
const isOwner = computed(() => account.value?.Role === 'owner')
function syncView() {
  mode.value = currentView()
}
function switchMode(next: 'quotes' | 'history') {
  if (mode.value === next) return
  const url = new URL(location.href)
  url.searchParams.set('view', next)
  url.hash = ''
  window.history.pushState(null, '', url)
  syncView()
}
function leave() {
  account.value = undefined
  accountMenu.value = false
}
async function readSession() {
  try {
    account.value = await request<User>('session')
  } catch (e) {
    if ((e as { status?: number }).status === 401) {
      leave()
      return
    }
    throw e
  }
}
async function login(role?: string) {
  busy.value = true
  error.value = ''
  try {
    await request('login', role ? { Demo: role } : { Code: code.value })
    code.value = ''
    await readSession()
    accountMenu.value = false
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    busy.value = false
  }
}
async function logout() {
  if (busy.value) return
  try {
    await request('logout', {})
    leave()
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}

function esc(e: KeyboardEvent) {
  if (e.key === 'Escape') accountMenu.value = false
}
onMounted(async () => {
  window.addEventListener('popstate', syncView)
  window.addEventListener('keydown', esc)
  try {
    demo.value = (await request<{ demo: boolean }>('config')).demo
    await readSession()
    if (!account.value && demo.value) await login('owner')
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    ready.value = true
  }
})
onBeforeUnmount(() => {
  window.removeEventListener('popstate', syncView)
  window.removeEventListener('keydown', esc)
})
</script>
<template>
  <header class="bar">
    <div class="bar-inner">
      <div class="brand">
        <span class="mark" aria-hidden="true"><i></i><i></i><i></i></span
        >EasyTrade
      </div>
      <nav v-if="account" aria-label="主导航">
        <button
          :class="{ active: mode === 'quotes' }"
          :aria-current="mode === 'quotes' ? 'page' : undefined"
          @click="switchMode('quotes')"
        >
          市场行情
        </button>
        <button
          :class="{ active: mode === 'history' }"
          :aria-current="mode === 'history' ? 'page' : undefined"
          @click="switchMode('history')"
        >
          历史复盘
        </button>
      </nav>
      <div v-if="account" class="user">
        <button
          class="account"
          @click="accountMenu = !accountMenu"
          :aria-expanded="accountMenu"
        >
          {{ account.Name }} <span>⌄</span>
        </button>
        <div v-if="accountMenu" class="menu">
          <button v-if="demo" @click="login(isOwner ? 'reader' : 'owner')">
            切换为{{ isOwner ? '演示观察员' : '演示维护者' }}</button
          ><button @click="logout">退出账号</button>
        </div>
      </div>
    </div>
  </header>
  <main v-if="!account" class="signin panel">
    <h1>{{ ready ? '进入盯盘台' : '正在载入盯盘台' }}</h1>
    <p>使用维护者提供的个人登录码。</p>
    <form @submit.prevent="login()">
      <label
        >登录码<input
          v-model="code"
          type="password"
          required
          autocomplete="current-password" /></label
      ><button class="primary" :disabled="busy">登录</button>
    </form>
    <button v-if="demo" class="quiet" @click="login('owner')">
      使用本地演示账号
    </button>
    <p class="error" v-if="error">{{ error }}</p>
  </main>
  <MarketWatch
    v-else
    :key="account.ID"
    :review="mode === 'history'"
    @expired="leave"
  />
</template>
