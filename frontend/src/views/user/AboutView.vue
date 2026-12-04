<template>
  <AppLayout>
    <div class="mx-auto max-w-4xl">
      <!-- 页头 -->
      <div class="mb-4">
        <h1 class="text-2xl font-bold tracking-tight text-gray-900 dark:text-white sm:text-3xl">
          {{ t('about.title') }}
        </h1>
        <p class="mt-1.5 text-sm text-gray-500 dark:text-dark-400">
          {{ t('about.description') }}
        </p>
      </div>

      <!-- 占位提示：正式对外信息确定后移除 -->
      <div
        class="mb-5 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm leading-6 text-amber-800 dark:border-amber-900/50 dark:bg-amber-900/20 dark:text-amber-200"
      >
        {{ t('about.placeholderNote') }}
      </div>

      <div class="space-y-5">
        <!-- 平台简介 -->
        <section
          class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm sm:p-6 dark:border-dark-700 dark:bg-dark-900"
        >
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">
            {{ t('about.introTitle') }}
          </h2>
          <p class="mt-2 text-sm leading-6 text-gray-600 dark:text-dark-300">
            {{ t('about.introBody') }}
          </p>
        </section>

        <!-- 联系方式 -->
        <section
          class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm sm:p-6 dark:border-dark-700 dark:bg-dark-900"
        >
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">
            {{ t('about.contactTitle') }}
          </h2>
          <dl class="mt-4 space-y-3 text-sm">
            <div class="flex flex-col gap-1 sm:flex-row sm:gap-4">
              <dt class="shrink-0 text-gray-500 sm:w-28 dark:text-dark-400">
                {{ t('about.contactChannelLabel') }}
              </dt>
              <dd class="min-w-0 break-all font-medium text-gray-900 dark:text-white">
                <span v-if="contactInfo">{{ contactInfo }}</span>
                <span v-else class="text-gray-400 dark:text-dark-500">
                  {{ t('about.contactEmpty') }}
                </span>
              </dd>
            </div>
          </dl>
          <p class="mt-4 text-xs leading-5 text-gray-500 dark:text-dark-400">
            {{ t('about.contactPending') }}
          </p>
        </section>

        <!-- 投诉与举报 -->
        <section
          class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm sm:p-6 dark:border-dark-700 dark:bg-dark-900"
        >
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">
            {{ t('about.complaintTitle') }}
          </h2>
          <p class="mt-2 text-sm leading-6 text-gray-600 dark:text-dark-300">
            {{ t('about.complaintBody') }}
          </p>
          <dl class="mt-4 space-y-3 text-sm">
            <div class="flex flex-col gap-1 sm:flex-row sm:gap-4">
              <dt class="shrink-0 text-gray-500 sm:w-28 dark:text-dark-400">
                {{ t('about.complaintChannelLabel') }}
              </dt>
              <dd class="min-w-0 break-all font-medium text-gray-900 dark:text-white">
                <span v-if="contactInfo">{{ contactInfo }}</span>
                <span v-else class="text-gray-400 dark:text-dark-500">
                  {{ t('about.contactEmpty') }}
                </span>
              </dd>
            </div>
            <div class="flex flex-col gap-1 sm:flex-row sm:gap-4">
              <dt class="shrink-0 text-gray-500 sm:w-28 dark:text-dark-400">
                {{ t('about.complaintSlaLabel') }}
              </dt>
              <dd class="font-medium text-gray-900 dark:text-white">
                {{ t('about.complaintSlaValue') }}
              </dd>
            </div>
          </dl>
          <p class="mt-4 text-xs leading-5 text-gray-500 dark:text-dark-400">
            {{ t('about.complaintPending') }}
          </p>
        </section>

        <!-- 备案信息 -->
        <section
          class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm sm:p-6 dark:border-dark-700 dark:bg-dark-900"
        >
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">
            {{ t('about.filingTitle') }}
          </h2>
          <dl class="mt-4 text-sm">
            <div class="flex flex-col gap-1 sm:flex-row sm:gap-4">
              <dt class="shrink-0 text-gray-500 sm:w-28 dark:text-dark-400">
                {{ t('about.filingLabel') }}
              </dt>
              <dd class="font-medium text-gray-900 dark:text-white">
                {{ t('about.filingPlaceholder') }}
              </dd>
            </div>
          </dl>
        </section>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAppStore } from '@/stores/app'

const { t } = useI18n()
const appStore = useAppStore()

// 联系方式复用管理端已可编辑的公开设置 contact_info；
// 一旦管理端填了内容，本页「联系方式」与「投诉举报渠道」自动展示，无需改代码。
const contactInfo = computed(() => (appStore.cachedPublicSettings?.contact_info || '').trim())

onMounted(() => {
  // 直链进入本页时公开设置可能尚未加载，兜底拉一次（与 ApiDocsView 同口径）
  if (!appStore.publicSettingsLoaded) {
    void appStore.fetchPublicSettings()
  }
})
</script>
