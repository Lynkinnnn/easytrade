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
  username = ref(''),
  password = ref(''),
  confirmation = ref(''),
  settingUp = ref(false),
  accountMenu = ref(false)
const isOwner = computed(() => account.value?.Role === 'owner')
const setup = computed(
  () => settingUp.value || account.value?.NeedsSetup === true,
)
const signedIn = computed(() => !!account.value && !account.value.NeedsSetup)
function chooseSetup(value: boolean) {
  settingUp.value = value
  code.value = password.value = confirmation.value = error.value = ''
}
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
  username.value = ''
  chooseSetup(false)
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
  if (busy.value) return
  if (!role && setup.value && password.value !== confirmation.value) {
    error.value = '两次输入的密码不一致'
    return
  }
  busy.value = true
  error.value = ''
  try {
    if (role) {
      await request('login', { Demo: role })
    } else {
      const credentials = {
        Username: username.value.trim(),
        Password: password.value,
      }
      if (setup.value)
        await request('activate', { ...credentials, Code: code.value.trim() })
      else await request('login', credentials)
    }
    account.value = undefined
    chooseSetup(false)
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
    if (account.value?.NeedsSetup) username.value = account.value.Username ?? ''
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
      <nav v-if="signedIn" aria-label="主导航">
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
          {{ account.Username || account.Name }} <span>⌄</span>
        </button>
        <div v-if="accountMenu" class="menu">
          <button
            v-if="demo && !account.Username && !account.NeedsSetup"
            @click="login(isOwner ? 'reader' : 'owner')"
          >
            切换为{{ isOwner ? '演示观察员' : '演示维护者' }}</button
          ><button @click="logout">退出账号</button>
        </div>
      </div>
    </div>
  </header>
  <main v-if="!signedIn" class="signin panel">
    <h1>
      {{
        !ready ? '正在载入盯盘台' : setup ? '设置账号密码' : '登录 EasyTrade'
      }}
    </h1>
    <template v-if="ready">
      <p v-if="setup">
        旧版用户填写原登录码。首次开通或忘记密码时，请向维护者领取一次性设置码。
      </p>
      <form @submit.prevent="login()">
        <label v-if="setup"
          >设置码<input
            v-model="code"
            type="password"
            required
            autocomplete="off"
        /></label>
        <label
          >账号<input
            v-model="username"
            name="username"
            required
            maxlength="48"
            autocomplete="username"
            autocapitalize="none"
            :spellcheck="false"
        /></label>
        <label
          >{{ setup ? '设置密码' : '密码' }}
          <input
            v-model="password"
            name="password"
            type="password"
            required
            :autocomplete="setup ? 'new-password' : 'current-password'"
            :aria-describedby="setup ? 'password-hint' : undefined"
          />
        </label>
        <small v-if="setup" id="password-hint">密码可用 12–128 个字符。</small>
        <label v-if="setup"
          >确认密码<input
            v-model="confirmation"
            type="password"
            required
            autocomplete="new-password"
        /></label>
        <p v-if="error" class="error" role="alert">{{ error }}</p>
        <button class="primary" :disabled="busy">
          {{ busy ? '请稍候…' : setup ? '保存并登录' : '登录' }}
        </button>
      </form>
      <button
        v-if="!account?.NeedsSetup"
        class="auth-link"
        :disabled="busy"
        @click="chooseSetup(!settingUp)"
      >
        {{ setup ? '返回账号密码登录' : '首次设置或重置密码' }}
      </button>
      <button
        v-if="demo && !setup"
        class="auth-link"
        :disabled="busy"
        @click="login('owner')"
      >
        使用本地演示账号
      </button>
    </template>
  </main>
  <MarketWatch
    v-else
    :key="account?.ID"
    :review="mode === 'history'"
    @expired="leave"
  />
</template>

<style scoped>
.signin h1 {
  font-size: 1.55rem;
}
.signin form > .primary {
  width: 100%;
  margin-top: 5px;
}
.signin small {
  display: block;
  margin-top: -7px;
  color: var(--muted);
}
.auth-link {
  background: transparent;
  border: 0;
  color: var(--green);
  padding: 8px 0;
  margin: 8px 12px 0 0;
}
</style>
