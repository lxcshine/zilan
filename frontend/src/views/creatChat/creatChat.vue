<template>
    <!-- 新对话态画布（PRD ui-layout-visual-redesign §7.1/§7.2）：
         品牌标识 + 知澜 Copilot 状态 Label → 中央悬浮输入框（hero）→ 底部快捷入口 → 推荐问题 -->
    <div class="dialogue-wrap">
        <div class="dialogue-answers">
            <!-- 品牌区 + 激励 Label（ima「ima copilot」对应物） -->
            <div class="hero-brand" style="--wails-draggable: drag">
                <div class="hero-brand__mark" aria-hidden="true">
                    <svg viewBox="0 0 24 24" width="28" height="24" fill="none">
                        <circle cx="12" cy="12" r="3.2" fill="currentColor" />
                        <path d="M12 5.4c4.3 0 7.8 3 7.8 6.6" stroke="currentColor" stroke-width="1.4"
                            stroke-linecap="round" opacity="0.75" />
                        <path d="M12 2.6c5.9 0 10.7 4.2 10.7 9.4" stroke="currentColor" stroke-width="1.4"
                            stroke-linecap="round" opacity="0.5" />
                    </svg>
                </div>
                <span class="hero-brand__word">{{ $t('createChat.title') }}</span>
                <span class="hero-brand__copilot">{{ $t('hero.copilotBadge') }}</span>
            </div>

            <!-- 中央悬浮输入框（hero 形态）：复用 InputField 全部能力（模型切换/@联想/附件/发送） -->
            <div class="hero-composer">
                <InputField ref="inputFieldRef" @send-msg="sendMsg"></InputField>
            </div>

            <!-- 底部快捷入口 -->
            <QuickActions @files="onQuickFiles" @prefill="onQuickPrefill" @create-kb="uiStore.openCreateKB('document')"
                @web-summary="onWebSummary" />

            <!-- 推荐问题 -->
            <div ref="sqContainerRef" class="suggested-questions-container">
                <!-- 骨架屏占位 -->
                <div v-if="sqLoading && suggestedQuestions.length === 0" class="suggested-questions-inner">
                    <div class="suggested-questions-title"><t-skeleton animation="gradient"
                            :row-col="[{ width: '120px', height: '14px' }]" /></div>
                    <div class="suggested-questions-grid">
                        <div v-for="n in 6" :key="'sq-skel-' + n" class="suggested-question-card sq-card-skeleton">
                            <t-skeleton animation="gradient"
                                :row-col="[{ width: '100%', height: '14px', type: 'rect' }]" />
                        </div>
                    </div>
                </div>
                <transition v-else appear name="sq-slide-fade" mode="out-in" @before-leave="onBeforeLeave"
                    @after-leave="onAfterLeave" @enter="onEnter" @after-enter="onQuestionsEntered">
                    <div v-if="suggestedQuestions.length > 0" :key="sqRenderKey" class="suggested-questions-inner">
                        <div class="suggested-questions-title-row">
                            <p class="suggested-questions-caption">
                                <span class="suggested-questions-title">{{ $t('chat.suggestedQuestions') }}</span>
                                <button v-if="!questionsHidden" type="button" class="suggested-questions-refresh"
                                    :disabled="sqLoading" :title="$t('chat.refreshSuggestedQuestions')"
                                    :aria-label="$t('chat.refreshSuggestedQuestions')" @click="fetchSuggestedQuestions">
                                    <t-icon :name="sqLoading ? 'loading' : 'refresh'"
                                        :class="{ 'sq-refresh-spin': sqLoading }" />
                                </button>
                                <!-- 小眼睛：用户自主隐藏/显示推荐问题，状态本地持久化 -->
                                <button type="button" class="suggested-questions-eye"
                                    :title="questionsHidden ? $t('chat.showSuggestedQuestions') : $t('chat.hideSuggestedQuestions')"
                                    :aria-label="questionsHidden ? $t('chat.showSuggestedQuestions') : $t('chat.hideSuggestedQuestions')"
                                    :aria-pressed="questionsHidden" @click="toggleQuestionsHidden">
                                    <t-icon :name="questionsHidden ? 'browse-off' : 'browse'" />
                                </button>
                            </p>
                        </div>
                        <div v-show="!questionsHidden" class="suggested-questions-grid">
                            <div v-for="(item, index) in suggestedQuestions" :key="item.question"
                                class="suggested-question-card" :class="{ 'sq-card-visible': sqCardsRevealed }"
                                :style="{ transitionDelay: sqCardsRevealed ? `${index * 50}ms` : '0ms' }"
                                @click="handleSuggestedQuestionClick(item.question)">
                                <span class="suggested-question-text">{{ item.question }}</span>
                                <span v-if="item.source === 'faq'" class="suggested-question-badge faq">FAQ</span>
                            </div>
                        </div>
                    </div>
                </transition>
            </div>
        </div>
    </div>

    <ContextualGuide tour="chat" :when="showChatContextualGuide" />

    <!-- 知识库编辑器（创建/编辑统一组件） -->
    <KnowledgeBaseEditorModal :visible="uiStore.showKBEditorModal" :mode="uiStore.kbEditorMode"
        :kb-id="uiStore.currentKBId || undefined" :initial-type="uiStore.kbEditorType"
        @update:visible="(val) => val ? null : uiStore.closeKBEditor()" @success="handleKBEditorSuccess" />

    <!-- 网页摘要：URL 输入弹窗 → 直调后端阅读管线 → 跳转摘要所在会话 -->
    <WebSummaryDialog v-model:visible="webSummaryVisible" :loading="webSummaryLoading"
        @submit="handleWebSummarySubmit" />
</template>
<script setup lang="ts">
import { ref, watch, onMounted, nextTick, computed } from 'vue';
import ContextualGuide from '@/components/ContextualGuide.vue';
import InputField from '@/components/Input-field.vue';
import QuickActions from '@/components/chat/QuickActions.vue';
import WebSummaryDialog from '@/components/chat/WebSummaryDialog.vue';
import { createSessions } from "@/api/chat/index";
import { summarizeWebPage } from "@/api/web-reader";
import { getSuggestedQuestions } from "@/api/agent/index";
import type { SuggestedQuestion } from "@/api/agent/index";
import { useMenuStore } from '@/stores/menu';
import { useSettingsStore } from '@/stores/settings';
import { useUIStore } from '@/stores/ui';
import { useRoute, useRouter } from 'vue-router';
import { MessagePlugin } from 'tdesign-vue-next';
import { useI18n } from 'vue-i18n';
import KnowledgeBaseEditorModal from '@/views/knowledge/KnowledgeBaseEditorModal.vue';
import { useKnowledgeBaseCreationNavigation } from '@/hooks/useKnowledgeBaseCreationNavigation';

const router = useRouter();
const route = useRoute();
const usemenuStore = useMenuStore();
const settingsStore = useSettingsStore();
const uiStore = useUIStore();
const { t } = useI18n();
const { navigateToKnowledgeBaseList } = useKnowledgeBaseCreationNavigation();

const showChatContextualGuide = computed(() => {
    return route.name === 'globalCreatChat' || route.name === 'kbCreatChat';
});

// ===== 快捷入口（PRD §7.2）=====
const onQuickFiles = (files: File[]) => {
    inputFieldRef.value?.addFiles(files);
};

const onQuickPrefill = (text: string) => {
    inputFieldRef.value?.setQuery(text);
};

// ===== 网页摘要（URL 阅读管线）=====
const webSummaryVisible = ref(false);
const webSummaryLoading = ref(false);

const onWebSummary = () => {
    webSummaryVisible.value = true;
};

// 提交后：创建会话 → 直调后端抓取+摘要接口（后端把正文入会话临时知识库并持久化问答消息）
// → 跳转到该会话展示摘要。不设 firstQuery，避免聊天页自动重发问题。
const handleWebSummarySubmit = async ({ url, focus }: { url: string; focus: string }) => {
    if (webSummaryLoading.value) return;
    webSummaryLoading.value = true;
    try {
        const sessionData: any = {
            agent_config: {
                enabled: true,
                max_iterations: settingsStore.agentConfig.maxIterations,
                temperature: settingsStore.agentConfig.temperature,
                knowledge_bases: settingsStore.settings.selectedKnowledgeBases || [],
                knowledge_ids: settingsStore.settings.selectedFiles || [],
                allowed_tools: settingsStore.agentConfig.allowedTools
            }
        };
        const res = await createSessions(sessionData);
        const sessionId = res.data?.id;
        if (!sessionId) {
            MessagePlugin.error(t('createChat.messages.createFailed'));
            return;
        }

        await summarizeWebPage({ url, session_id: sessionId, focus: focus || undefined });

        const now = new Date().toISOString();
        usemenuStore.updataMenuChildren({
            title: t('quickActions.webSummary'),
            path: `chat/${sessionId}`,
            id: sessionId,
            isMore: false,
            isNoTitle: true,
            created_at: now,
            updated_at: now
        });
        usemenuStore.changeIsFirstSession(false);
        webSummaryVisible.value = false;
        router.push(`/platform/chat/${sessionId}`);
    } catch (err: any) {
        console.error('[WebSummary] Failed:', err);
        MessagePlugin.error(err?.message || t('quickActions.webSummaryFailed'));
    } finally {
        webSummaryLoading.value = false;
    }
};

// ===== 推荐问题 =====
const suggestedQuestions = ref<SuggestedQuestion[]>([]);
const sqLoading = ref(true);

// 推荐问题显隐（用户自主控制，跨页面共享，持久化到本地）
const SQ_HIDDEN_KEY = 'zilan_suggested_questions_hidden';
const questionsHidden = ref(localStorage.getItem(SQ_HIDDEN_KEY) === 'true');
const toggleQuestionsHidden = () => {
    questionsHidden.value = !questionsHidden.value;
    localStorage.setItem(SQ_HIDDEN_KEY, String(questionsHidden.value));
};
const sqCardsRevealed = ref(false);
const sqRenderKey = ref(0);
const sqContainerRef = ref<HTMLElement | null>(null);
let suggestedQuestionsFetchId = 0;
let debounceTimer: ReturnType<typeof setTimeout> | null = null;

// --- 高度平滑过渡钩子 ---
const onBeforeLeave = () => {
    const c = sqContainerRef.value;
    if (!c) return;
    c.style.height = c.offsetHeight + 'px';
    c.style.overflow = 'hidden';
};

const onAfterLeave = () => {
    const c = sqContainerRef.value;
    if (!c) return;
    if (suggestedQuestions.value.length === 0) {
        requestAnimationFrame(() => { c.style.height = '0px'; });
        c.addEventListener('transitionend', () => {
            c.style.height = '';
            c.style.overflow = '';
        }, { once: true });
    }
};

const onEnter = (el: Element) => {
    const c = sqContainerRef.value;
    if (!c) return;
    const startHeight = c.offsetHeight;
    c.style.height = 'auto';
    c.style.overflow = 'hidden';
    const targetHeight = c.offsetHeight;
    c.style.height = startHeight + 'px';
    requestAnimationFrame(() => {
        c.style.height = targetHeight + 'px';
    });
};

const onQuestionsEntered = () => {
    const c = sqContainerRef.value;
    if (c) {
        c.style.height = '';
        c.style.overflow = '';
    }
    nextTick(() => { sqCardsRevealed.value = true; });
};

const fetchSuggestedQuestions = async () => {
    const fetchId = ++suggestedQuestionsFetchId;
    sqLoading.value = true;
    try {
        const agentId = settingsStore.selectedAgentId;
        if (!agentId) return;
        const res = await getSuggestedQuestions(agentId, settingsStore.getSuggestedQuestionsParams());
        if (fetchId === suggestedQuestionsFetchId) {
            sqCardsRevealed.value = false;
            sqRenderKey.value++;
            suggestedQuestions.value = res?.data?.questions || [];
        }
    } catch (err) {
        console.warn('[SuggestedQuestions] Failed to fetch:', err);
        if (fetchId === suggestedQuestionsFetchId) {
            suggestedQuestions.value = [];
        }
    } finally {
        if (fetchId === suggestedQuestionsFetchId) {
            sqLoading.value = false;
        }
    }
};

// 防抖包装，切换知识库/文件时300ms内不重复请求
const debouncedFetch = () => {
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => { fetchSuggestedQuestions(); }, 300);
};

// 监听 Agent / 知识库 / 文件 / 标签 / MCP / Skill @mention
watch(
    () => ({
        agentId: settingsStore.selectedAgentId,
        kbs: settingsStore.settings.selectedKnowledgeBases,
        files: settingsStore.settings.selectedFiles,
        tags: settingsStore.settings.selectedTags,
        mcps: settingsStore.settings.selectedMCPServices,
        skills: settingsStore.settings.selectedSkills,
    }),
    debouncedFetch,
    { deep: true },
);

onMounted(() => { fetchSuggestedQuestions(); });

const inputFieldRef = ref();

const handleSuggestedQuestionClick = (question: string) => {
    inputFieldRef.value?.triggerSend(question);
};

const sendMsg = (value: string, modelId: string, mentionedItems: any[], imageFiles: any[] = [], attachmentFiles: any[] = []) => {
    createNewSession(value, modelId, mentionedItems, imageFiles, attachmentFiles);
}

async function createNewSession(value: string, modelId: string, mentionedItems: any[] = [], imageFiles: any[] = [], attachmentFiles: any[] = []) {
    const selectedKbs = settingsStore.settings.selectedKnowledgeBases || [];
    const selectedFiles = settingsStore.settings.selectedFiles || [];

    // 构建 session 数据，包含 Agent 配置
    const sessionData: any = {};

    // 添加 Agent 配置（知识库信息在 agent_config 中）
    sessionData.agent_config = {
        enabled: true,
        max_iterations: settingsStore.agentConfig.maxIterations,
        temperature: settingsStore.agentConfig.temperature,
        knowledge_bases: selectedKbs,  // 所有选中的知识库
        knowledge_ids: selectedFiles,  // 所有选中的普通知识/文件
        allowed_tools: settingsStore.agentConfig.allowedTools
    };

    try {
        const res = await createSessions(sessionData);
        if (res.data && res.data.id) {
            await navigateToSession(res.data.id, value, modelId, mentionedItems, imageFiles, attachmentFiles);
        } else {
            console.error('[createChat] Failed to create session');
            MessagePlugin.error(t('createChat.messages.createFailed'));
        }
    } catch (error) {
        console.error('[createChat] Create session error:', error);
        MessagePlugin.error(t('createChat.messages.createError'));
    }
}

const navigateToSession = async (sessionId: string, value: string, modelId: string, mentionedItems: any[], imageFiles: any[] = [], attachmentFiles: any[] = []) => {
    const now = new Date().toISOString();
    let obj = {
        title: t('createChat.newSessionTitle'),
        path: `chat/${sessionId}`,
        id: sessionId,
        isMore: false,
        isNoTitle: true,
        created_at: now,
        updated_at: now
    };
    usemenuStore.updataMenuChildren(obj);
    usemenuStore.changeIsFirstSession(true);
    usemenuStore.changeFirstQuery(value, mentionedItems, modelId, imageFiles, attachmentFiles);
    router.push(`/platform/chat/${sessionId}`);
}

const handleKBEditorSuccess = (kbId: string) => {
    navigateToKnowledgeBaseList(kbId)
}

</script>
<style lang="less" scoped>
.dialogue-wrap {
    flex: 1;
    display: flex;
    justify-content: center;
    align-items: center;
    overflow-y: auto;
}

.dialogue-answers {
    display: flex;
    flex-flow: column;
    align-items: center;
    width: 100%;
    max-width: var(--app-hero-input-max, 720px);
    gap: 24px;
    // hero 垂直中心上移，为快捷区与推荐问题留出视觉重心
    margin-top: -6vh;
    padding: 24px 16px 32px;

    :deep(.answers-input) {
        position: static;
        transform: translateX(0);
    }
}

// ===== 品牌区 + 状态 Label（PRD §6.1/§7.1）=====
.hero-brand {
    display: flex;
    align-items: center;
    gap: 10px;
    color: var(--td-text-color-primary);

    .hero-brand__mark {
        display: flex;
        align-items: center;
        color: var(--td-text-color-primary);
    }

    .hero-brand__word {
        font-family: var(--app-font-family);
        font-size: 24px;
        font-weight: 500;
        letter-spacing: 0.02em;
    }

    // 激励 Label：胶囊、浅灰底、12px
    .hero-brand__copilot {
        height: 22px;
        padding: 0 10px;
        border-radius: 999px;
        background: var(--td-bg-color-secondarycontainer);
        color: var(--td-text-color-secondary);
        font-size: 12px;
        line-height: 22px;
    }
}

// ===== 中央悬浮输入框（hero 形态）=====
.hero-composer {
    width: 100%;

    // 聚焦升浮：边框 + 阴影微变（呼吸感来自阴影，不用彩色光晕）
    :deep(.rich-input-container) {
        border-radius: 18px;
        max-width: 100%;
    }
}

@import '../../components/css/suggested-questions.less';

@keyframes skeletonFadeIn {
    from {
        opacity: 0;
    }

    to {
        opacity: 1;
    }
}

.suggested-questions-container {
    max-width: 100%;
    margin: 0;
    padding: 0 16px;
    transition: height 0.35s @suggested-ease;
}

.suggested-questions-inner {
    animation: skeletonFadeIn 0.3s ease-out;
}

.sq-slide-fade-enter-active {
    transition: opacity 0.35s @suggested-ease, transform 0.35s @suggested-ease;
}

.sq-slide-fade-leave-active {
    transition: opacity 0.15s cubic-bezier(0.4, 0, 1, 1),
        transform 0.15s cubic-bezier(0.4, 0, 1, 1);
}

.sq-slide-fade-enter-from {
    opacity: 0;
    transform: translateY(10px);
}

.sq-slide-fade-leave-to {
    opacity: 0;
    transform: translateY(-4px);
}

.suggested-question-card {
    opacity: 0;
    transform: translateY(8px) scale(0.97);
    transition:
        opacity 0.35s @suggested-ease,
        transform 0.35s @suggested-ease,
        background 0.2s @suggested-ease,
        border-color 0.25s @suggested-ease,
        box-shadow 0.25s @suggested-ease;

    &.sq-card-skeleton {
        opacity: 1;
        transform: none;
    }

    &.sq-card-visible {
        opacity: 1;
        transform: translateY(0) scale(1);
    }

    &:not(.sq-card-skeleton):active {
        transform: scale(0.98);
    }

    &.sq-card-visible:active {
        transform: scale(0.98);
    }
}

/* ===== 移动/平板档首屏（docs/移动端与平板适配方案.md §5.5）=====
   1) H11：flex 居中 + overflow-y:auto 在内容超高时会裁掉顶部且滚不到，改顶部对齐；
   2) 手机竖屏空间紧，收紧间距并归零 -6vh 上移；
   3) H13：推荐问题卡片在窄屏改为整行多行展示，避免省略号截断问题文本。 */
@media (max-width: 1279px) {
    .dialogue-wrap {
        align-items: flex-start;
    }

    .dialogue-answers {
        margin-top: 0;
        gap: 16px;
        max-width: 100%;
        padding: 32px 16px 16px;
    }
}

@media (max-width: 767px) {
    .dialogue-answers {
        gap: 14px;
        padding: 24px 16px 8px;
    }

    .hero-brand {
        flex-wrap: wrap;
        justify-content: center;
    }

    .hero-brand .hero-brand__word {
        font-size: 21px;
    }

    .suggested-question-card {
        width: 100% !important;
        justify-content: flex-start;
        padding: 12px 14px;
    }

    .suggested-question-text {
        white-space: normal;
        text-overflow: clip;
        overflow: visible;
        text-align: left;
    }
}
</style>
<style lang="less">
.del-menu-popup {
    z-index: 99 !important;

    .t-popup__content {
        width: 100px;
        height: 40px;
        line-height: 30px;
        padding-left: 14px;
        cursor: pointer;
        margin-top: 4px !important;

    }
}
</style>
