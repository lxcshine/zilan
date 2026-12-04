<template>
    <!-- 手机端底部标签导航（docs/移动端与平板适配方案.md §4.2）
         4 个主 Tab + 「我的」聚合；Agents / 记忆收进「我的」。
         键盘弹出时自动隐藏，避免遮挡输入区。 -->
    <nav class="mobile-tabbar" :class="{ 'is-hidden': isKeyboardOpen }" :aria-label="t('rail.ariaLabel')">
        <button v-for="tab in tabs" :key="tab.key" type="button" class="mobile-tabbar__item"
            :class="{ 'is-active': activeKey === tab.key }" :aria-label="t(tab.labelKey)"
            :aria-current="activeKey === tab.key ? 'page' : undefined" @click="go(tab)">
            <span class="mobile-tabbar__icon" v-html="tab.icon" aria-hidden="true"></span>
            <span class="mobile-tabbar__label">{{ t(tab.labelKey) }}</span>
        </button>
    </nav>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useUIStore } from '@/stores/ui'
import type { AppWorkMode } from '@/stores/ui'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const uiStore = useUIStore()

interface TabItem {
    key: string
    mode: AppWorkMode
    labelKey: string
    path: string
    icon: string
}

// 图标沿用 AppRail 的 1.2px 线框语言，尺寸放大到 22px 以适应底部导航
const tabs: TabItem[] = [
    {
        key: 'chat',
        mode: 'chat',
        labelKey: 'rail.chat',
        path: '/platform/creatChat',
        icon: `<svg viewBox="0 0 22 22" width="22" height="22" fill="none"><path d="M3.8 4.9h14.4a1.1 1.1 0 0 1 1.1 1.1v8.2a1.1 1.1 0 0 1-1.1 1.1H9l-4 3.2v-3.2H3.8a1.1 1.1 0 0 1-1.1-1.1V6a1.1 1.1 0 0 1 1.1-1.1Z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/><path d="M7.1 8.8h7.8M7.1 11.9h5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/></svg>`,
    },
    {
        key: 'knowledge',
        mode: 'knowledge',
        labelKey: 'rail.knowledgeBases',
        path: '/platform/knowledge-bases',
        icon: `<svg viewBox="0 0 22 22" width="22" height="22" fill="none"><path d="M11 4.6c-1.7-1.3-4-1.6-6.4-1.1v13.7c2.4-.5 4.7-.2 6.4 1.1 1.7-1.3 4-1.6 6.4-1.1V3.5c-2.4-.5-4.7-.2-6.4 1.1Z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/><path d="M11 4.6v13.7" stroke="currentColor" stroke-width="1.3"/></svg>`,
    },
    {
        key: 'documents',
        mode: 'documents',
        labelKey: 'rail.documents',
        path: '/platform/documents',
        icon: `<svg viewBox="0 0 22 22" width="22" height="22" fill="none"><rect x="4.6" y="3.5" width="10.1" height="13.7" rx="1.3" stroke="currentColor" stroke-width="1.3"/><path d="M8.8 18v.9a1.3 1.3 0 0 0 1.3 1.3h7.3a1.3 1.3 0 0 0 1.3-1.3V7.3a1.3 1.3 0 0 0-1.3-1.3h-.9" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/><path d="M7.1 7.1h5.1M7.1 10.2h5.1M7.1 13.3h3.3" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/></svg>`,
    },
    {
        key: 'mine',
        mode: 'memory',
        labelKey: 'rail.mine',
        path: '/platform/settings',
        icon: `<svg viewBox="0 0 22 22" width="22" height="22" fill="none"><circle cx="11" cy="7.6" r="3.5" stroke="currentColor" stroke-width="1.3"/><path d="M4.4 18.4c0-3.2 2.9-5.8 6.6-5.8s6.6 2.6 6.6 5.8" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/></svg>`,
    },
]

const routeName = computed(() => String(route.name || ''))
const routePath = computed(() => route.path || '')

const activeKey = computed(() => {
    const name = routeName.value
    const path = routePath.value
    if (name === 'globalCreatChat' || name === 'kbCreatChat' || name === 'chat' || /\/platform\/chat/.test(path)) {
        return 'chat'
    }
    if (name.startsWith('knowledgeBase')) return 'knowledge'
    if (name.startsWith('document')) return 'documents'
    if (name === 'settings' || name === 'agentList' || name === 'memoryList' || name === 'organizationList') {
        return 'mine'
    }
    return ''
})

function go(tab: TabItem) {
    if (uiStore.activeMode !== tab.mode) uiStore.setActiveMode(tab.mode)
    // 已在目标页时仅同步模式，避免重复 push 产生重复历史
    if (routePath.value === tab.path) return
    // 知识库模式沿用 Rail 交互：已在库详情内则回到当前库
    if (tab.key === 'knowledge') {
        const kbId = (route.params as any)?.kbId as string | undefined
        if (kbId && routeName.value.startsWith('knowledgeBase')) {
            router.push(`/platform/knowledge-bases/${kbId}`)
            return
        }
    }
    router.push(tab.path)
}

// 键盘弹出时隐藏底栏（docs/移动端APP致命缺陷根因分析与优化方案.md §3.1 F1-1）
//
// 旧实现只靠 focusin/focusout 推断键盘状态，而 Android WebView 下「点空白收键盘」
// 「返回手势收键盘」「输入组件卸载」都不会派发 focusout，导致 isKeyboardOpen 被
// 永久钉死为 true、TabBar 再也不出现。
//
// 新实现：focusin 只负责「快速置 true」，置 false 的权力交给实测视口 + 路由变化 +
// 800ms 看门狗。即使所有 DOM 事件都失灵，也能在 1s 内自动恢复。
const isKeyboardOpen = ref(false)
let settleTimer: number | undefined

function syncFromViewport() {
    const vv = window.visualViewport
    if (!vv) return
    const kb = window.innerHeight - vv.height - vv.offsetTop
    isKeyboardOpen.value = kb > 120
}

function scheduleSettle(delay = 800) {
    window.clearTimeout(settleTimer)
    settleTimer = window.setTimeout(syncFromViewport, delay)
}

function onViewportChange() {
    window.clearTimeout(settleTimer)
    settleTimer = window.setTimeout(syncFromViewport, 120)
}

const onFocusIn = (e: FocusEvent) => {
    const el = e.target as HTMLElement | null
    if (!el) return
    const tag = el.tagName
    if (tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable) {
        isKeyboardOpen.value = true
        scheduleSettle(600)
    }
}
const onFocusOut = () => scheduleSettle(300)

// 路由变化 = 强制复位（覆盖「输入组件卸载不派发 focusout」的场景）
watch(() => route.fullPath, () => {
    isKeyboardOpen.value = false
    scheduleSettle(300)
})

onMounted(() => {
    document.addEventListener('focusin', onFocusIn)
    document.addEventListener('focusout', onFocusOut)
    window.visualViewport?.addEventListener('resize', onViewportChange)
    window.visualViewport?.addEventListener('scroll', onViewportChange)
    window.addEventListener('pagehide', syncFromViewport)
    syncFromViewport()
})
onUnmounted(() => {
    window.clearTimeout(settleTimer)
    document.removeEventListener('focusin', onFocusIn)
    document.removeEventListener('focusout', onFocusOut)
    window.visualViewport?.removeEventListener('resize', onViewportChange)
    window.visualViewport?.removeEventListener('scroll', onViewportChange)
    window.removeEventListener('pagehide', syncFromViewport)
})
</script>

<style lang="less" scoped>
@import '@/assets/theme/breakpoints.less';

.mobile-tabbar {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 200;
    display: flex;
    align-items: stretch;
    height: calc(56px + var(--safe-bottom, env(safe-area-inset-bottom, 0px)));
    padding-bottom: var(--safe-bottom, env(safe-area-inset-bottom, 0px));
    box-sizing: border-box;
    background: var(--td-bg-color-container);
    border-top: 1px solid var(--td-component-stroke);
    transition: transform 0.2s ease, opacity 0.2s ease;

    &.is-hidden {
        transform: translateY(110%);
        opacity: 0;
        pointer-events: none;
    }
}

.mobile-tabbar__item {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 3px;
    min-height: 44px;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--td-text-color-placeholder);
    cursor: pointer;
    -webkit-tap-highlight-color: transparent;
    transition: color 0.15s ease;

    &:active {
        opacity: 0.7;
    }

    &.is-active {
        color: var(--td-text-color-primary);
    }
}

.mobile-tabbar__icon {
    display: flex;
    align-items: center;
    justify-content: center;
    line-height: 0;

    :deep(svg) {
        display: block;
    }
}

.mobile-tabbar__label {
    font-size: 11px;
    line-height: 1.2;
    letter-spacing: 0.02em;
}

/* 仅在手机档显示，桌面与平板由 Rail 承担导航 */
@media (min-width: @bp-tablet-portrait-min) {
    .mobile-tabbar {
        display: none;
    }
}
</style>
