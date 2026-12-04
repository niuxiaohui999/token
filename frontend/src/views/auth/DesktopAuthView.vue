<template>
  <AuthLayout>
    <div class="space-y-5">
      <div class="text-center">
        <h2 class="text-xl font-semibold text-gray-900 dark:text-white">
          {{ t('desktopAuth.title', { app: appName }) }}
        </h2>
        <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">
          {{ t('desktopAuth.subtitle') }}
        </p>
      </div>

      <!-- 参数非法：不渲染授权按钮，避免把用户带进死路 -->
      <div
        v-if="!paramsValid"
        class="rounded-lg border border-red-200 bg-red-50 p-3 text-sm text-red-700 dark:border-red-900/40 dark:bg-red-900/20 dark:text-red-300"
      >
        {{ t('desktopAuth.invalidRequest') }}
      </div>

      <template v-else>
        <!-- 未登录：先引导登录，登录后自动回到本页（redirect 带全量 query） -->
        <div v-if="!authStore.isAuthenticated" class="space-y-4">
          <p class="text-sm text-gray-600 dark:text-dark-300">
            {{ t('desktopAuth.signInHint') }}
          </p>
          <button
            type="button"
            class="btn btn-primary w-full"
            @click="goLogin"
          >
            {{ t('desktopAuth.signInToContinue') }}
          </button>
        </div>

        <!-- 已登录：展示账号 / 余额 / 权限，确认后签发 -->
        <template v-else>
          <div class="rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-800/60">
            <div class="flex items-center justify-between gap-3 text-sm">
              <span class="shrink-0 text-gray-500 dark:text-dark-400">{{ t('desktopAuth.account') }}</span>
              <span class="flex min-w-0 items-center gap-2">
                <span class="truncate font-medium text-gray-900 dark:text-white">{{ authStore.user?.email || '-' }}</span>
                <button
                  type="button"
                  class="shrink-0 whitespace-nowrap text-xs text-primary-600 hover:underline disabled:opacity-60 dark:text-primary-400"
                  :disabled="switching"
                  @click="switchAccount"
                >
                  {{ switching ? t('desktopAuth.switching') : t('desktopAuth.switchAccount') }}
                </button>
              </span>
            </div>
            <div class="mt-2 flex items-center justify-between text-sm">
              <span class="text-gray-500 dark:text-dark-400">{{ t('desktopAuth.balance') }}</span>
              <span class="font-medium text-gray-900 dark:text-white">{{ balanceText }}</span>
            </div>
          </div>

          <div class="space-y-2">
            <p class="text-sm font-medium text-gray-700 dark:text-dark-200">
              {{ t('desktopAuth.scopesTitle') }}
            </p>
            <ul class="space-y-1.5 text-sm text-gray-600 dark:text-dark-300">
              <li class="flex gap-2"><span class="text-primary-500">·</span>{{ t('desktopAuth.scopeBalance') }}</li>
              <li class="flex gap-2"><span class="text-primary-500">·</span>{{ t('desktopAuth.scopeModels') }}</li>
              <li class="flex gap-2"><span class="text-primary-500">·</span>{{ t('desktopAuth.scopeKey') }}</li>
            </ul>
          </div>

          <p class="text-xs text-gray-500 dark:text-dark-400">
            {{ t('desktopAuth.securityNote') }}
          </p>

          <div
            v-if="errorMsg"
            class="rounded-lg border border-red-200 bg-red-50 p-3 text-sm text-red-700 dark:border-red-900/40 dark:bg-red-900/20 dark:text-red-300"
          >
            {{ errorMsg }}
          </div>

          <div class="flex gap-3">
            <button
              type="button"
              class="btn btn-secondary flex-1"
              :disabled="submitting"
              @click="deny"
            >
              {{ t('desktopAuth.deny') }}
            </button>
            <button
              type="button"
              class="btn btn-primary flex-1"
              :disabled="submitting"
              @click="approve"
            >
              {{ submitting ? t('desktopAuth.approving') : t('desktopAuth.approve') }}
            </button>
          </div>
        </template>
      </template>
    </div>
  </AuthLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import { useAuthStore } from '@/stores/auth'
import { authorizeDesktop } from '@/api/desktop'

// 桌面 Agent 授权确认页（迁移 254）。
// 参数：app_name / device_id / redirect_uri / state，全部来自桌面程序打开浏览器时的 query。
// 本页不需要登录也能打开（未登录先引导登录，登录后 redirect 回到本页继续授权）。

const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const { t } = useI18n()

const appName = computed(() => {
  const raw = String(route.query.app_name || '').trim()
  return raw || 'Desktop Agent'
})
const deviceId = computed(() => String(route.query.device_id || '').trim())
const redirectUri = computed(() => String(route.query.redirect_uri || '').trim())
const state = computed(() => String(route.query.state || '').trim())

const submitting = ref(false)
const switching = ref(false)
const errorMsg = ref('')

// 切换账号：先登出（清本地 token + 吊销 refresh token），再带 redirect 回登录页。
// 登录成功后路由守卫会原路回到本授权页，query 里的 app_name/device_id/redirect_uri/state 全部保留，
// 因此桌面端不需要感知「用户换了账号」——它只会在回调里收到新账号签发的新 Key。
const switchAccount = async () => {
  if (switching.value) return
  switching.value = true
  try {
    await authStore.logout()
  } finally {
    await router.push({ path: '/login', query: { redirect: route.fullPath } })
    switching.value = false
  }
}

const paramsValid = computed(() => {
  if (!/^[A-Za-z0-9._-]{1,64}$/.test(deviceId.value)) return false
  if (!/^http:\/\/(127\.0\.0\.1|localhost|\[::1\]):\d{1,5}(\/|$)/i.test(redirectUri.value)) return false
  return true
})

const balanceText = computed(() => {
  const value = authStore.user?.balance
  return typeof value === 'number' ? `$${value.toFixed(4)}` : '-'
})

const goLogin = () => {
  router.push({ path: '/login', query: { redirect: route.fullPath } })
}

function withQuery(base: string, extra: Record<string, string>): string {
  try {
    const u = new URL(base)
    Object.entries(extra).forEach(([k, v]) => {
      if (v) u.searchParams.set(k, v)
    })
    return u.toString()
  } catch {
    return base
  }
}

const approve = async () => {
  if (submitting.value) return
  submitting.value = true
  errorMsg.value = ''
  try {
    const res = await authorizeDesktop({
      app_name: appName.value,
      device_id: deviceId.value,
      redirect_uri: redirectUri.value,
      state: state.value
    })
    // 回跳本地 127.0.0.1:<port>，桌面程序据此换 Key
    window.location.href = res.redirect_url
  } catch (error: any) {
    errorMsg.value = error?.message || t('desktopAuth.failed')
    submitting.value = false
  }
}

const deny = () => {
  window.location.href = withQuery(redirectUri.value, { error: 'access_denied', state: state.value })
}

onMounted(() => {
  // 登录态可能来自 localStorage 的过期快照，这里不做额外请求：
  // 后端 consent 会用 JWT 再校验一次，失效时返回 401，本页提示重新登录即可。
})
</script>
