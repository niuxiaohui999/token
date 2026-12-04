<template>
  <div class="fixed inset-0 z-50 overflow-y-auto" @click.self="$emit('close')">
    <div class="flex min-h-full items-center justify-center p-4">
      <div class="fixed inset-0 bg-black/50 transition-opacity" @click="$emit('close')"></div>

      <div class="relative w-full max-w-md transform rounded-xl bg-white p-3 shadow-xl transition-all dark:bg-dark-800">
        <!-- Header -->
        <div class="mb-3">
          <div class="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-red-100 dark:bg-red-900/30">
            <svg class="h-6 w-6 text-red-600 dark:text-red-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v3.75m-9.303 3.376c-.866 1.5.217 3.374 1.948 3.374h14.71c1.73 0 2.813-1.874 1.948-3.374L13.949 3.378c-.866-1.5-3.032-1.5-3.898 0L2.697 16.126zM12 15.75h.007v.008H12v-.008z" />
            </svg>
          </div>
          <h3 class="mt-3 text-center text-xl font-semibold text-gray-900 dark:text-white">
            {{ t('profile.deactivate.dialogTitle') }}
          </h3>
          <p class="mt-2 text-center text-sm text-gray-500 dark:text-gray-400">
            {{ t('profile.deactivate.dialogDescription') }}
          </p>
        </div>

        <!-- Consequences -->
        <ul class="space-y-2 rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-800 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-200">
          <li class="flex gap-2">
            <span aria-hidden="true">•</span>
            <span>{{ t('profile.deactivate.consequenceAccount') }}</span>
          </li>
          <li class="flex gap-2">
            <span aria-hidden="true">•</span>
            <span>{{ t('profile.deactivate.consequenceData') }}</span>
          </li>
          <li class="flex gap-2">
            <span aria-hidden="true">•</span>
            <span>{{ t('profile.deactivate.consequenceKeys') }}</span>
          </li>
        </ul>

        <!-- Acknowledgement -->
        <label class="mt-3 flex cursor-pointer items-start gap-2 text-sm text-gray-700 dark:text-gray-300">
          <input
            v-model="acknowledged"
            type="checkbox"
            class="mt-0.5 h-4 w-4 rounded border-gray-300 text-red-600 focus:ring-red-500"
          />
          <span>{{ t('profile.deactivate.acknowledge') }}</span>
        </label>

        <!-- Actions -->
        <div class="flex justify-end gap-3 pt-5">
          <button type="button" class="btn btn-secondary" :disabled="loading" @click="$emit('close')">
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-danger"
            :disabled="loading || !acknowledged"
            @click="handleDeactivate"
          >
            {{ loading ? t('common.processing') : t('profile.deactivate.confirm') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { deactivateAccount } from '@/api/user'

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()

const loading = ref(false)
const acknowledged = ref(false)

const handleDeactivate = async () => {
  if (!acknowledged.value || loading.value) {
    return
  }

  loading.value = true
  try {
    await deactivateAccount()
    appStore.showSuccess(t('profile.deactivate.success'))
    // 账号已不可用，清掉本地登录态并回到登录页
    await authStore.logout()
    await router.push('/login')
    emit('close')
  } catch (err: any) {
    appStore.showError(err.response?.data?.message || t('profile.deactivate.failed'))
  } finally {
    loading.value = false
  }
}
</script>
