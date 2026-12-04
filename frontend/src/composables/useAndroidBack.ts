// Android 返回键 / 边缘手势返回的统一处理（docs/移动端APP致命缺陷根因分析与优化方案.md §3.2）
//
// 返回优先级（与文档一致）：
//   1. 弹层 / 设置二级页 / 模型面板（useBackStack 消费）
//   2. 软键盘（收起并停在这一页）
//   3. 非 Tab 根页 → router.back()
//   4. Tab 根页 → 2s 内双击退出 App（首次给提示）
//
// Web 端不安装任何监听（isNativeApp 守卫），行为零变化（G2）。
import type { Router } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import i18n from '@/i18n'
import { consumeBack } from './useBackStack'
import { exitNativeApp, hideNativeKeyboard, isNativeApp, onNativeBack } from './useNativeBridge'

// Tab 根页：在这些页面上按返回不做事，只累计「双击退出」
const ROOT_TAB_PATHS = [
    '/platform/creatChat',
    '/platform/knowledge-bases',
    '/platform/documents',
    '/platform/settings',
]

const EXIT_WINDOW_MS = 2000

function isRootTab(path: string): boolean {
    return ROOT_TAB_PATHS.some((root) => path === root || path === `${root}/`)
}

function isKeyboardVisible(): boolean {
    const vv = typeof window !== 'undefined' ? window.visualViewport : null
    if (!vv) return false
    return window.innerHeight - vv.height - vv.offsetTop > 120
}

function blurActiveInput(): boolean {
    const el = document.activeElement as HTMLElement | null
    if (!el) return false
    const tag = el.tagName
    if (tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable) {
        el.blur()
        return true
    }
    return false
}

function showExitHint(): void {
    const locale = String((i18n.global as any).locale?.value ?? 'zh-CN')
    const text = locale.startsWith('zh') ? '再按一次退出应用' : 'Press back again to exit'
    MessagePlugin.info(text)
}

let installed = false

/** 安装返回处理（幂等）。必须在原生壳内调用一次，Web 端自动跳过。 */
export function installAndroidBack(router: Router): void {
    if (installed || !isNativeApp()) return
    installed = true

    let lastBackAt = 0

    const handleBack = () => {
        // 1) 弹层 / 设置二级页
        if (consumeBack()) return

        // 2) 键盘：只收键盘，不离开当前页
        if (isKeyboardVisible()) {
            blurActiveInput()
            hideNativeKeyboard()
            return
        }

        // 3) 非 Tab 根页：回上一页（历史深度不足时兜底回问答首页）
        const route = router.currentRoute.value
        if (!isRootTab(route.path)) {
            const position = (router.options.history.state as any)?.position
            if (typeof position === 'number' && position > 0) {
                router.back()
            } else {
                router.replace('/platform/creatChat')
            }
            return
        }

        // 4) Tab 根页：双击退出
        const now = Date.now()
        if (now - lastBackAt < EXIT_WINDOW_MS) {
            exitNativeApp()
            return
        }
        lastBackAt = now
        showExitHint()
    }

    void onNativeBack(handleBack)
}
