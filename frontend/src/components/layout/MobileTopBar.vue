<template>
    <!-- 移动端画布顶栏（docs/移动端与平板适配方案.md §4.4）
         桌面顶栏 DOM 完全不动；本组件只在 <1280px 渲染。 -->
    <header class="mobile-topbar">
        <button v-if="showList" type="button" class="mobile-topbar__btn" :aria-label="t('panel.historySessions')"
            @click="$emit('open-list')">
            <svg viewBox="0 0 22 22" width="20" height="20" fill="none" aria-hidden="true">
                <line x1="4" y1="6.5" x2="18" y2="6.5" stroke="currentColor" stroke-width="1.5"
                    stroke-linecap="round" />
                <line x1="4" y1="11" x2="18" y2="11" stroke="currentColor" stroke-width="1.5"
                    stroke-linecap="round" />
                <line x1="4" y1="15.5" x2="13" y2="15.5" stroke="currentColor" stroke-width="1.5"
                    stroke-linecap="round" />
            </svg>
        </button>
        <button v-else type="button" class="mobile-topbar__btn" :aria-label="t('common.back')" @click="goBack">
            <svg viewBox="0 0 22 22" width="20" height="20" fill="none" aria-hidden="true">
                <polyline points="13.5 5.5 8 11 13.5 16.5" stroke="currentColor" stroke-width="1.6" fill="none"
                    stroke-linecap="round" stroke-linejoin="round" />
            </svg>
        </button>

        <div class="mobile-topbar__title">{{ resolvedTitle }}</div>

        <div class="mobile-topbar__actions">
            <slot name="actions" />
        </div>
    </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{
    showList?: boolean
    title?: string
}>(), {
    showList: false,
    title: '',
})

defineEmits<{ (e: 'open-list'): void }>()

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const resolvedTitle = computed(() => {
    if (props.title) return props.title
    const name = String(route.name || '')
    if (name === 'globalCreatChat' || name === 'kbCreatChat') return t('menu.newChat')
    if (name === 'chat') return t('rail.chat')
    if (name === 'knowledgeBaseList' || name === 'knowledgeBaseDetail') return t('rail.knowledgeBases')
    if (name.startsWith('document')) return t('rail.documents')
    if (name === 'agentList') return t('rail.agents')
    if (name === 'memoryList') return t('rail.memory')
    if (name === 'settings') return t('menu.settings')
    if (name === 'organizationList') return t('rail.mySpaces')
    return ''
})

function goBack() {
    const historyState = window.history.state as { back?: string } | null
    if (historyState?.back) {
        router.back()
    } else {
        router.push('/platform/creatChat')
    }
}
</script>

<style lang="less" scoped>
@import '@/assets/theme/breakpoints.less';

.mobile-topbar {
    display: none;
    flex-shrink: 0;
    align-items: center;
    gap: 4px;
    height: 44px;
    padding: 0 8px;
    padding-top: var(--safe-top, env(safe-area-inset-top, 0px));
    box-sizing: content-box;
    background: var(--td-bg-color-container);
    border-bottom: 1px solid var(--td-component-stroke);
    z-index: 90;
}

.mobile-topbar__btn {
    width: 44px;
    height: 44px;
    flex-shrink: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    border: none;
    border-radius: var(--td-radius-medium);
    background: transparent;
    color: var(--td-text-color-primary);
    cursor: pointer;
    -webkit-tap-highlight-color: transparent;

    &:active {
        background: var(--td-bg-color-container-hover);
    }
}

.mobile-topbar__title {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font: var(--td-font-title-small);
    color: var(--td-text-color-primary);
}

.mobile-topbar__actions {
    flex-shrink: 0;
    display: flex;
    align-items: center;
    gap: 4px;
}

@media (max-width: @bp-tablet-landscape-max) {
    .mobile-topbar {
        display: flex;
    }
}

/* phone 横屏：压缩顶栏高度，为消息区留空间 */
@media (max-width: @bp-tablet-landscape-max) and (max-height: 480px) and (orientation: landscape) {
    .mobile-topbar {
        height: 36px;
    }

    .mobile-topbar__btn {
        width: 36px;
        height: 36px;
    }
}
</style>
