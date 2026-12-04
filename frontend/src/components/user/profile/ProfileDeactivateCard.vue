<template>
  <div class="card border-red-200 dark:border-red-900/50">
    <div class="border-b border-red-100 px-3 py-2 dark:border-red-900/40">
      <h2 class="text-lg font-medium text-red-700 dark:text-red-300">
        {{ t('profile.deactivate.cardTitle') }}
      </h2>
    </div>
    <div class="px-3 py-2">
      <p class="text-sm text-gray-600 dark:text-gray-400">
        {{ t('profile.deactivate.cardDescription') }}
      </p>
      <div class="mt-3">
        <button type="button" class="btn btn-danger" @click="showDialog = true">
          {{ t('profile.deactivate.action') }}
        </button>
      </div>
    </div>

    <ProfileDeactivateDialog v-if="showDialog" @close="showDialog = false" />
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ProfileDeactivateDialog from './ProfileDeactivateDialog.vue'

const { t } = useI18n()
const showDialog = ref(false)
</script>
