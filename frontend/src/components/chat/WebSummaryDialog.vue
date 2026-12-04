<template>
  <!-- 网页摘要弹窗：输入 URL（可选关注点）→ 直调后端 URL 阅读管线（Scrapling 抓取 + LLM 摘要）。
       提交后由父组件创建会话、调用接口并跳转到摘要所在会话；本组件只负责输入与校验。 -->
  <t-dialog :visible="visible" width="520px" dialog-class-name="web-summary-dialog" :on-confirm="handleSubmit"
    :on-close="handleClose"
    :confirm-btn="{ content: $t('quickActions.webSummarySubmit'), loading: loading, theme: 'primary' }"
    :cancel-btn="{ content: $t('common.cancel') }" :close-on-overlay-click="!loading"
    :close-on-esc-keydown="!loading" @update:visible="onVisibleUpdate">
    <template #header>
      <span class="web-summary-dialog-header">
        <t-icon name="internet" size="20px" class="web-summary-dialog-header-icon" aria-hidden="true" />
        <span>{{ $t('quickActions.webSummaryDialogTitle') }}</span>
      </span>
    </template>

    <p class="web-summary-tip">{{ $t('quickActions.webSummaryDialogTip') }}</p>

    <t-form ref="formRef" :data="form" :rules="formRules" label-align="top" @submit.prevent>
      <t-form-item :label="$t('quickActions.webSummaryUrlLabel')" name="url">
        <t-input v-model="form.url" :placeholder="$t('quickActions.webSummaryUrlPlaceholder')" :maxlength="2048"
          :disabled="loading" autofocus @enter="handleSubmit" />
      </t-form-item>
      <t-form-item :label="$t('quickActions.webSummaryFocusLabel')" name="focus">
        <t-input v-model="form.focus" :placeholder="$t('quickActions.webSummaryFocusPlaceholder')" :maxlength="200"
          :disabled="loading" @enter="handleSubmit" />
      </t-form-item>
    </t-form>

    <p v-if="loading" class="web-summary-progress">
      <t-icon name="loading" class="web-summary-progress-spin" />
      {{ $t('quickActions.webSummaryGenerating') }}
    </p>
  </t-dialog>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { FormInstanceFunctions, FormRule } from 'tdesign-vue-next'

const props = defineProps<{
  visible: boolean
  loading: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'submit', payload: { url: string; focus: string }): void
}>()

const { t } = useI18n()

const formRef = ref<FormInstanceFunctions | null>(null)
const form = reactive({ url: '', focus: '' })

// URL 校验：trim 后必须是 http/https 绝对地址
const isValidURL = (val: string) => /^https?:\/\/\S+$/i.test((val ?? '').trim())

const formRules: Record<string, FormRule[]> = {
  url: [
    {
      validator: (val: string) => isValidURL(val),
      message: t('quickActions.webSummaryUrlInvalid'),
      trigger: 'blur',
    },
  ],
}

watch(
  () => props.visible,
  (open) => {
    if (open) {
      form.url = ''
      form.focus = ''
      requestAnimationFrame(() => formRef.value?.clearValidate?.())
    }
  },
)

const onVisibleUpdate = (next: boolean) => {
  if (!next && props.loading) return
  emit('update:visible', next)
}

const handleClose = () => {
  if (props.loading) return
  emit('update:visible', false)
}

const handleSubmit = async () => {
  if (props.loading) return
  const url = form.url.trim()
  if (!isValidURL(url)) {
    formRef.value?.validate()
    return
  }
  emit('submit', { url, focus: form.focus.trim() })
}
</script>

<style lang="less" scoped>
.web-summary-dialog-header {
  display: inline-flex;
  align-items: center;
  gap: 8px;

  .web-summary-dialog-header-icon {
    color: var(--td-brand-color);
  }
}

.web-summary-tip {
  margin: 0 0 16px;
  font: var(--td-font-body-small);
  color: var(--td-text-color-secondary);
}

.web-summary-progress {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 12px 0 0;
  font: var(--td-font-body-small);
  color: var(--td-text-color-secondary);

  .web-summary-progress-spin {
    animation: web-summary-spin 1s linear infinite;
  }
}

@keyframes web-summary-spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
</style>

<style lang="less">
// 手机档限宽（dialog 渲染在 body 下，需全局样式）
@media (max-width: 767px) {
  .web-summary-dialog {
    width: calc(100vw - 32px) !important;
    max-width: 520px;
  }
}
</style>