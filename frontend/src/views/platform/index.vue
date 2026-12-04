<template>
    <div class="main" ref="dropzone" :class="{ 'is-phone': isMobile }">
        <!-- 三栏布局（PRD ui-layout-visual-redesign §3）：一级 Rail + 二级列表栏 + 主画布
             移动/平板档（docs/移动端与平板适配方案.md §4）：列表栏转抽屉，phone 档 Rail 转底部 TabBar -->
        <AppRail v-if="showRail" />
        <ListPanel v-if="showInlineList" />
        <div v-if="isRouterAlive" class="platform-route-outlet">
            <MobileTopBar v-if="!isDesktop" :show-list="!showInlineList" @open-list="openListDrawer">
                <!-- phone 档 Rail 被底部 TabBar 取代，账号/退出登录入口移到这里 -->
                <template v-if="isMobile" #actions>
                    <UserMenu compact />
                </template>
            </MobileTopBar>
            <RouterView />
        </div>
        <MobileTabBar v-if="isMobile" />
        <!-- 移动/平板档的二级列表抽屉：复用 ListPanel 本体，换容器不换内容 -->
        <t-drawer v-model:visible="listDrawerVisible" placement="left" size="300px" :header="listDrawerTitle"
            :footer="false" attach="body" class="mobile-list-drawer">
            <ListPanel disable-collapse />
        </t-drawer>
        <div class="upload-mask" v-show="ismask">
            <UploadMask></UploadMask>
        </div>
        <!-- 全局设置模态框，供所有 platform 子路由使用。
             /platform/settings 自身已由路由渲染一个实例，此处不再重复挂载，
             避免两层遮罩 + 两套监听（docs/移动端APP致命缺陷根因分析与优化方案.md §3.1）。 -->
        <Settings v-if="route.path !== '/platform/settings'" />
        <!-- 全局命令面板 (⌘K)，随 platform 路由存活 -->
        <GlobalCommandPalette />
        <!-- 全局右上角"待处理邀请"铃铛。固定定位，z-index 低于抽屉，业务页面
             右侧抽屉弹出时会自然覆盖；仅在有待处理邀请时渲染。 -->
        <GlobalInvitationBell />
        <!-- 带遮罩层的新手引导：首次进入自动开启，可从用户菜单顶部昵称旁帮助按钮重新打开 -->
        <NewUserGuide />
    </div>
</template>
<script setup lang="ts">
import AppRail from '@/components/layout/AppRail.vue'
import ListPanel from '@/components/layout/ListPanel.vue'
import MobileTabBar from '@/components/layout/MobileTabBar.vue'
import MobileTopBar from '@/components/layout/MobileTopBar.vue'
import UserMenu from '@/components/UserMenu.vue'
import { useBreakpoint } from '@/composables/useBreakpoint'
import { ref, computed, onMounted, onUnmounted, nextTick, provide, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router'
import UploadMask from '@/components/upload-mask.vue'
import Settings from '@/views/settings/Settings.vue'
import GlobalCommandPalette from '@/components/GlobalCommandPalette.vue'
import GlobalInvitationBell from '@/components/GlobalInvitationBell.vue'
import NewUserGuide from '@/components/NewUserGuide.vue'
import { useCommandPaletteStore } from '@/stores/commandPalette'
import { useChatResourcesStore } from '@/stores/chatResources'
import { useUIStore } from '@/stores/ui'
import { getKnowledgeBaseById } from '@/api/knowledge-base/index'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'

const route = useRoute();
const router = useRouter();
const commandPaletteStore = useCommandPaletteStore();
let ismask = ref(false)
const { t } = useI18n();

const isRouterAlive = ref(true)
const reloadApp = () => {
    isRouterAlive.value = false
    nextTick(() => {
        isRouterAlive.value = true
    })
}
provide('app:reload', reloadApp)

// ===== 响应式外壳（docs/移动端与平板适配方案.md §4）=====
const { isMobile, isDesktop } = useBreakpoint()
// desktop 保留左侧 Rail 与常驻列表栏；tablet 保留 Rail 但列表转抽屉；phone 用底部 TabBar
const showRail = computed(() => !isMobile.value)
const showInlineList = computed(() => isDesktop.value)

const listDrawerVisible = ref(false)
const openListDrawer = () => {
    listDrawerVisible.value = true
}

const DRAWER_TITLES: Record<string, string> = {
    chat: 'panel.historySessions',
    knowledge: 'rail.knowledgeBases',
    documents: 'rail.documents',
    agents: 'rail.agents',
    memory: 'rail.memory',
}
const listDrawerTitle = computed(() => t(DRAWER_TITLES[useUIStore().activeMode] || 'rail.chat'))

// 抽屉内选中条目（路由变化）后自动关闭
watch(() => route.fullPath, () => {
    listDrawerVisible.value = false
})

// 仅在 Wails 桌面端运行时拦截 Cmd/Ctrl+R：
// 桌面端没有浏览器地址栏，整页重载会白屏，所以用前端软刷新替代。
// 浏览器（含 Web 版 / 非 Lite 部署）里不拦截，交给浏览器做真正的整页刷新，
// 否则会出现左侧菜单、全局设置、Pinia store 等不随"刷新"一起重置的问题。
// @ts-ignore
const isWailsDesktop = typeof window !== 'undefined' && !!(window as any).runtime?.EventsOn

const handleGlobalKeyDown = (e: KeyboardEvent) => {
    if (!isWailsDesktop) return
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'r') {
        e.preventDefault()
        reloadApp()
    }
}

// ⌘/Ctrl + B：折叠/展开二级列表栏（PRD ui-layout-visual-redesign §3.3）。
// 在输入控件内也不拦截（Ctrl+B 浏览器无默认行为，安全）。
const handleToggleListbarKey = (e: KeyboardEvent) => {
    // 仅 desktop 保留 Ctrl+B 折叠（docs §4.3）；移动/平板档列表栏为抽屉，无折叠概念
    if (!isDesktop.value) return
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'b') {
        e.preventDefault()
        useUIStore().toggleSidebar()
    }
}

// 用于跟踪拖拽进入/离开的计数器，解决子元素触发 dragleave 的问题
let dragCounter = 0;

// 获取当前知识库ID
const getCurrentKbId = (): string | null => {
    return (route.params as any)?.kbId as string || null
}

const CHAT_DROP_ROUTE_NAMES = new Set(['chat', 'globalCreatChat', 'kbCreatChat']);

const isChatDropRoute = () => {
    return CHAT_DROP_ROUTE_NAMES.has(String(route.name || ''));
}

const collectDroppedFiles = async (event: DragEvent): Promise<File[]> => {
    const dataTransferFiles = event.dataTransfer?.files ? Array.from(event.dataTransfer.files) : [];
    if (dataTransferFiles.length > 0) {
        return dataTransferFiles;
    }

    const dataTransferItems = event.dataTransfer?.items ? Array.from(event.dataTransfer.items) : [];
    if (dataTransferItems.length === 0) {
        return [];
    }

    const files = await Promise.all(dataTransferItems.map(item => new Promise<File | null>((resolve) => {
        const fileEntry = (item as any).webkitGetAsEntry?.();
        if (fileEntry?.isFile && typeof fileEntry.file === 'function') {
            fileEntry.file((file: File) => resolve(file), () => resolve(null));
            return;
        }
        resolve(null);
    })));

    return files.filter((file): file is File => file instanceof File);
}

// 检查知识库初始化状态
const checkKnowledgeBaseInitialization = async (): Promise<boolean> => {
    const currentKbId = getCurrentKbId();
    
    if (!currentKbId) {
        MessagePlugin.error(t('knowledgeBase.missingId'));
        return false;
    }
    
    try {
        const kbResponse = await getKnowledgeBaseById(currentKbId);
        const kb = kbResponse.data;
        
        if (!kb.summary_model_id) {
            MessagePlugin.warning(t('knowledgeBase.notInitialized'));
            return false;
        }
        const strategy = kb.indexing_strategy;
        const needsEmbedding = !strategy || strategy.vector_enabled || strategy.keyword_enabled;
        if (needsEmbedding && !kb.embedding_model_id) {
            MessagePlugin.warning(t('knowledgeBase.notInitialized'));
            return false;
        }
        return true;
    } catch (error) {
        MessagePlugin.error(t('knowledgeBase.getInfoFailed'));
        return false;
    }
}


// isFileDrag distinguishes an OS file drag (the only thing the global upload
// drop zone cares about) from an in-app element drag such as the wiki
// folder/page drag-and-drop. Element drags carry only "text/*" types, never
// "Files", so we bail out and let the originating component handle the drop.
const isFileDrag = (event: DragEvent): boolean => {
    const types = event.dataTransfer?.types
    if (!types) return false
    return Array.from(types).includes('Files')
}

// 全局拖拽事件处理
const handleGlobalDragEnter = (event: DragEvent) => {
    if (!isFileDrag(event)) return;
    event.preventDefault();
    dragCounter++;
    if (event.dataTransfer) {
        event.dataTransfer.effectAllowed = 'all';
    }
    ismask.value = true;
}

const handleGlobalDragOver = (event: DragEvent) => {
    if (!isFileDrag(event)) return;
    event.preventDefault();
    if (event.dataTransfer) {
        event.dataTransfer.dropEffect = 'copy';
    }
}

const handleGlobalDragLeave = (event: DragEvent) => {
    if (!isFileDrag(event)) return;
    event.preventDefault();
    dragCounter--;
    if (dragCounter === 0) {
        ismask.value = false;
    }
}

const handleGlobalDrop = async (event: DragEvent) => {
    if (!isFileDrag(event)) return;
    event.preventDefault();
    dragCounter = 0;
    ismask.value = false;

    const droppedFiles = await collectDroppedFiles(event);
    if (droppedFiles.length === 0) {
        MessagePlugin.warning(t('knowledgeBase.dragFileNotText'));
        return;
    }

    if (isChatDropRoute()) {
        event.stopPropagation();
        window.dispatchEvent(new CustomEvent('zilan:chat-file-drop', {
            detail: { files: droppedFiles }
        }));
        return;
    }
    
    const isInitialized = await checkKnowledgeBaseInitialization();
    if (!isInitialized) {
        return;
    }

    window.dispatchEvent(new CustomEvent('zilan:knowledge-file-drop', {
        detail: { kbId: getCurrentKbId(), files: droppedFiles }
    }));
}

// 组件挂载时添加全局事件监听器
onMounted(() => {
    document.addEventListener('dragenter', handleGlobalDragEnter, true);
    document.addEventListener('dragover', handleGlobalDragOver, true);
    document.addEventListener('dragleave', handleGlobalDragLeave, true);
    document.addEventListener('drop', handleGlobalDrop, true);
    window.addEventListener('keydown', handleToggleListbarKey);
    if (isWailsDesktop) {
        window.addEventListener('keydown', handleGlobalKeyDown);
        // @ts-ignore
        window.runtime.EventsOn('app:reload', () => {
            reloadApp()
        })
    }
    // 支持通过 URL 查询参数打开全局命令面板，例如旧路径
    // /platform/knowledge-search?q=foo 重定向后携带 ?cmdk=foo
    maybeOpenCmdkFromRoute()
    // 后台预取对话输入栏资源，进入 creatChat / chat 时复用缓存
    void useChatResourcesStore().prefetchChatInput()
});

// 监听路由变化，兼容 SPA 内部跳转时的 ?cmdk= 参数
watch(() => route.query.cmdk, () => {
    maybeOpenCmdkFromRoute()
})

function maybeOpenCmdkFromRoute() {
    if (!('cmdk' in route.query)) return
    const q = String(route.query.cmdk ?? '')
    commandPaletteStore.openPalette(q)
    // 清除 query，避免回退/刷新时反复触发
    const newQuery = { ...route.query }
    delete (newQuery as any).cmdk
    router.replace({ path: route.path, query: newQuery, hash: route.hash })
}

// 组件卸载时移除全局事件监听器
onUnmounted(() => {
    document.removeEventListener('dragenter', handleGlobalDragEnter, true);
    document.removeEventListener('dragover', handleGlobalDragOver, true);
    document.removeEventListener('dragleave', handleGlobalDragLeave, true);
    document.removeEventListener('drop', handleGlobalDrop, true);
    window.removeEventListener('keydown', handleToggleListbarKey);
    if (isWailsDesktop) {
        window.removeEventListener('keydown', handleGlobalKeyDown);
        // @ts-ignore
        if (window.runtime?.EventsOff) {
            // @ts-ignore
            window.runtime.EventsOff('app:reload')
        }
    }
    dragCounter = 0;
});
</script>
<style lang="less">
.main {
    display: flex;
    align-items: stretch;
    width: 100%;
    height: 100%;
    min-width: 600px;
    min-height: 0;
    /* 统一整页背景，让左侧菜单与右侧内容区视觉连贯 */
    background: var(--td-bg-color-container);
}

/* ===== 响应式外壳（docs/移动端与平板适配方案.md §4；仅 <1280 命中，桌面零影响）===== */
@media (max-width: 767px) {

    /* 解除 H0：原 min-width:600px 会让 375/393 手机整页横向溢出 */
    .main {
        min-width: 0;
    }

    /* 为 fixed 底部 TabBar 让位，避免遮挡页面底部内容 */
    .platform-route-outlet {
        padding-bottom: calc(56px + var(--safe-bottom, env(safe-area-inset-bottom, 0px)));
    }
}

/* 抽屉内的二级列表：占满抽屉宽度，复用抽屉自带标题与关闭按钮 */
@media (max-width: 1279px) {
    .t-drawer .list-panel {
        width: 100%;
        min-width: 0;
        border-right: none;
    }

    .t-drawer .list-panel__header {
        display: none;
    }

    .t-drawer .list-panel__body {
        padding-bottom: var(--safe-bottom, env(safe-area-inset-bottom, 0px));
    }
}

/* 右侧路由区：占满剩余宽度与整列高度，并把 min-height:0 传给子页面以便内部 flex 滚动 */
.platform-route-outlet {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
}

.upload-mask {
    background-color: rgba(255, 255, 255, 0.8);
    position: fixed;
    width: 100%;
    height: 100%;
    z-index: 999;
    display: flex;
    justify-content: center;
    align-items: center;
}

img {
    -webkit-user-drag: none;
    -khtml-user-drag: none;
    -moz-user-drag: none;
    -o-user-drag: none;
    user-drag: none;
}
</style>
