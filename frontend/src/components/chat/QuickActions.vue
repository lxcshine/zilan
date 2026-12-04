<template>
    <!-- 底部快捷入口（PRD §7.2）：4 个圆形 Icon 快捷组件，映射知澜真实能力 -->
    <div class="quick-actions" role="toolbar" :aria-label="t('quickActions.title')">
        <!-- 文档解读：选文件 → 注入输入框附件，进入以该文档为上下文的新对话 -->
        <input ref="fileInputRef" type="file" multiple class="quick-actions__file-input"
            @change="onFileChosen" />
        <div class="quick-actions__item-wrap">
            <button type="button" class="quick-actions__item" :aria-label="t('quickActions.docAnalyze')"
                :title="t('quickActions.docAnalyze')" @click="fileInputRef?.click()">
                <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor"
                    stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8l-6-6Z" />
                    <path d="M14 2v6h6" />
                    <circle cx="11.5" cy="14.5" r="2.5" />
                    <path d="m13.4 16.4 1.9 1.9" />
                </svg>
            </button>
            <span class="quick-actions__label">{{ t('quickActions.docAnalyze') }}</span>
        </div>

        <!-- 智能写作：模板选择后预填输入框 -->
        <div class="quick-actions__item-wrap" ref="writingWrapRef">
            <button type="button" class="quick-actions__item" :aria-label="t('quickActions.smartWriting')"
                :title="t('quickActions.smartWriting')" @click="writingMenuVisible = !writingMenuVisible">
                <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor"
                    stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M12 20h9" />
                    <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" />
                </svg>
            </button>
            <span class="quick-actions__label">{{ t('quickActions.smartWriting') }}</span>
            <transition name="qa-pop">
                <div v-if="writingMenuVisible" class="quick-actions__menu" role="menu">
                    <button v-for="tpl in writingTemplates" :key="tpl.key" type="button"
                        class="quick-actions__menu-item" role="menuitem" @click="chooseWritingTemplate(tpl)">
                        {{ t(tpl.labelKey) }}
                    </button>
                </div>
            </transition>
        </div>

        <!-- 网页摘要：打开 URL 输入弹窗，直调后端阅读管线（抓取+LLM 摘要） -->
        <div class="quick-actions__item-wrap">
            <button type="button" class="quick-actions__item" :aria-label="t('quickActions.webSummary')"
                :title="t('quickActions.webSummary')" @click="$emit('web-summary')">
                <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor"
                    stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <circle cx="12" cy="12" r="9" />
                    <path d="M3 12h18" />
                    <path d="M12 3a14 14 0 0 1 3.5 9 14 14 0 0 1-3.5 9 14 14 0 0 1-3.5-9A14 14 0 0 1 12 3Z" />
                </svg>
            </button>
            <span class="quick-actions__label">{{ t('quickActions.webSummary') }}</span>
        </div>

        <!-- 新建知识库：打开 KB 创建弹窗 -->
        <div class="quick-actions__item-wrap">
            <button type="button" class="quick-actions__item" :aria-label="t('quickActions.newKnowledgeBase')"
                :title="t('quickActions.newKnowledgeBase')" @click="$emit('create-kb')">
                <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor"
                    stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M12 7v6" />
                    <path d="M9 10h6" />
                    <path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H19a1 1 0 0 1 1 1v18a1 1 0 0 1-1 1H6.5a2.5 2.5 0 0 1 0-5H20" />
                </svg>
            </button>
            <span class="quick-actions__label">{{ t('quickActions.newKnowledgeBase') }}</span>
        </div>
    </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const emit = defineEmits<{
    (e: 'files', files: File[]): void
    (e: 'prefill', text: string): void
    (e: 'create-kb'): void
    (e: 'web-summary'): void
}>()

const fileInputRef = ref<HTMLInputElement>()
const writingMenuVisible = ref(false)
const writingWrapRef = ref<HTMLElement | null>(null)

const writingTemplates = [
    { key: 'continue', labelKey: 'quickActions.writingContinue', promptKey: 'quickActions.writingContinuePrompt' },
    { key: 'polish', labelKey: 'quickActions.writingPolish', promptKey: 'quickActions.writingPolishPrompt' },
    { key: 'summarize', labelKey: 'quickActions.writingSummarize', promptKey: 'quickActions.writingSummarizePrompt' },
    { key: 'translate', labelKey: 'quickActions.writingTranslate', promptKey: 'quickActions.writingTranslatePrompt' },
] as const

const onFileChosen = (event: Event) => {
    const input = event.target as HTMLInputElement
    if (!input.files || input.files.length === 0) return
    const files = Array.from(input.files)
    input.value = ''
    emit('files', files)
}

const chooseWritingTemplate = (tpl: (typeof writingTemplates)[number]) => {
    writingMenuVisible.value = false
    emit('prefill', t(tpl.promptKey))
}

// 点击外部关闭写作模板菜单
const onDocClick = (e: MouseEvent) => {
    if (!writingMenuVisible.value) return
    if (writingWrapRef.value && !writingWrapRef.value.contains(e.target as Node)) {
        writingMenuVisible.value = false
    }
}

onMounted(() => document.addEventListener('mousedown', onDocClick))
onBeforeUnmount(() => document.removeEventListener('mousedown', onDocClick))
</script>

<style lang="less" scoped>
.quick-actions {
    display: flex;
    align-items: flex-start;
    justify-content: center;
    gap: 24px;
}

.quick-actions__file-input {
    display: none;
}

.quick-actions__item-wrap {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
}

// 48px 圆形白卡片 + 12px caption（PRD §7.2）
.quick-actions__item {
    width: 48px;
    height: 48px;
    display: flex;
    align-items: center;
    justify-content: center;
    border: 1px solid var(--td-component-border);
    border-radius: 999px;
    background: var(--td-bg-color-container);
    color: var(--td-text-color-secondary);
    cursor: pointer;
    box-shadow: var(--td-shadow-1);
    transition: transform 0.15s ease, box-shadow 0.15s ease, color 0.15s ease, border-color 0.15s ease;

    &:hover {
        transform: translateY(-2px);
        box-shadow: var(--td-shadow-2);
        color: var(--td-brand-color);
        border-color: var(--td-brand-color);
    }

    &:focus-visible {
        outline: 2px solid var(--td-brand-color);
        outline-offset: 2px;
    }
}

.quick-actions__label {
    margin-top: 8px;
    font: var(--td-font-link-small);
    color: var(--td-text-color-placeholder);
    white-space: nowrap;
}

.quick-actions__menu {
    position: absolute;
    top: calc(100% + 8px);
    left: 50%;
    transform: translateX(-50%);
    min-width: 140px;
    padding: 6px;
    border-radius: var(--td-radius-large);
    background: var(--td-bg-color-container);
    border: 1px solid var(--td-component-border);
    box-shadow: var(--td-shadow-2);
    z-index: 30;
}

.quick-actions__menu-item {
    display: block;
    width: 100%;
    padding: 8px 12px;
    border: none;
    border-radius: var(--td-radius-small);
    background: transparent;
    color: var(--td-text-color-primary);
    font: var(--td-font-body-small);
    text-align: left;
    cursor: pointer;
    white-space: nowrap;

    &:hover {
        background: var(--td-bg-color-container-hover);
    }
}

.qa-pop-enter-active,
.qa-pop-leave-active {
    transition: opacity 0.15s ease, transform 0.15s ease;
}

.qa-pop-enter-from,
.qa-pop-leave-to {
    opacity: 0;
    transform: translateX(-50%) translateY(-4px);
}
</style>
