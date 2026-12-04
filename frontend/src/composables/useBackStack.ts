// 返回优先级栈（docs/移动端APP致命缺陷根因分析与优化方案.md §4.2）
//
// 语义：后注册先消费（LIFO）。弹层 / 设置二级页 / 模型面板等在挂载时 push，
// 卸载时自动移除，保证「关了弹层不会再吃掉一次返回」。
//
// 处理器返回值：
// - 返回 false：表示本次未消费（例如弹层当前没打开），继续询问下一层；
// - 其它（含 undefined）：视为已消费本次返回。
import { getCurrentInstance, onUnmounted } from 'vue'

export type BackHandler = () => boolean | void

type Unsubscribe = () => void

const handlers: BackHandler[] = []

/** 注册一个返回处理器，返回注销函数（可重复调用，幂等）。 */
export function pushBackHandler(handler: BackHandler): Unsubscribe {
    handlers.push(handler)
    let active = true
    return () => {
        if (!active) return
        active = false
        const index = handlers.lastIndexOf(handler)
        if (index >= 0) handlers.splice(index, 1)
    }
}

/** 当前是否有可消费的处理器（用于判断是否还有「上一层」）。 */
export function hasBackHandler(): boolean {
    return handlers.length > 0
}

/**
 * 消费一次返回。
 * @returns true = 已被处理器消费；false = 栈内无有效处理器，交给上层逻辑。
 */
export function consumeBack(): boolean {
    // 倒序遍历但不移除：返回 false 只表示「当前无弹层」，处理器仍然有效，
    // 后续返回还需再次询问（组件卸载时才通过注销函数移除）。
    for (let i = handlers.length - 1; i >= 0; i--) {
        try {
            if (handlers[i]() !== false) return true
        } catch (err) {
            // 单个处理器异常不能阻断返回链，继续询问下一层
            console.error('[Zilan] back handler error:', err)
        }
    }
    return false
}

/** 组件内使用：自动在卸载时注销。 */
export function useBackHandler(handler: BackHandler): void {
    const unregister = pushBackHandler(handler)
    if (getCurrentInstance()) onUnmounted(unregister)
}
