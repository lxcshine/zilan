// 虚拟键盘视口跟踪（docs/移动端与平板适配方案.md §3.2）
//
// 移动端浏览器弹出键盘时 window.innerHeight 不变，只有 visualViewport 收缩。
// 此模块把「键盘占位高度」写入 :root 的 --kb-height CSS 变量，
// 供移动断点下的布局使用（如 .main 高度、输入区 bottom）。
//
// 桌面端：visualViewport 存在但值恒等（键盘为 0），且所有消费方都在
// max-width 媒体查询内，因此桌面零影响。
export function initVisualViewportTracking() {
    if (typeof window === 'undefined') return
    const vv = window.visualViewport
    if (!vv) return

    let rafId = 0
    const update = () => {
        cancelAnimationFrame(rafId)
        rafId = requestAnimationFrame(() => {
            const kb = Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop))
            document.documentElement.style.setProperty('--kb-height', `${kb}px`)
        })
    }

    vv.addEventListener('resize', update)
    vv.addEventListener('scroll', update)
    update()
}
