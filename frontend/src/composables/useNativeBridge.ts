// 原生能力统一入口（docs/移动端APP致命缺陷根因分析与优化方案.md §4.1）
//
// 设计约束：
// - Web 端零依赖：不 import 任何 @capacitor/* 包（G4）。原生插件对象由 Capacitor
//   原生层（JSExport.java）注入到 window.Capacitor.Plugins，这里只做能力探测。
// - 所有导出 API 在 Web 端均为 no-op，Web 端行为零变化（G2）。
// - 插件缺失时同样安全退化，不抛错（旧 APK 未装插件也能跑新前端）。

type Unsubscribe = () => void

function getNativeCapacitor(): any {
    if (typeof window === 'undefined') return null
    const cap = (window as any).Capacitor
    if (!cap) return null
    try {
        return typeof cap.isNativePlatform === 'function' && cap.isNativePlatform() ? cap : null
    } catch {
        return null
    }
}

/** 当前是否运行在 Capacitor 原生壳内（Web 浏览器恒为 false）。 */
export function isNativeApp(): boolean {
    return getNativeCapacitor() !== null
}

/** 取原生插件实例（未安装返回 null）。 */
export function getNativePlugin(name: string): any {
    const cap = getNativeCapacitor()
    return cap?.Plugins?.[name] ?? null
}

/**
 * 监听 Android 物理返回键 / 边缘手势返回。
 * 返回注销函数；Web 端或无 @capacitor/app 时为空实现。
 */
export async function onNativeBack(handler: () => void): Promise<Unsubscribe> {
    const app = getNativePlugin('App')
    if (!app?.addListener) return () => {}
    try {
        const handle = await app.addListener('backButton', handler)
        return () => {
            try {
                handle?.remove?.()
            } catch {
                /* noop */
            }
        }
    } catch {
        return () => {}
    }
}

/** 退出 App（仅原生有效）。 */
export function exitNativeApp(): void {
    try {
        getNativePlugin('App')?.exitApp?.()
    } catch {
        /* noop */
    }
}

/** 主动收起软键盘（仅原生有效，未安装 Keyboard 插件时静默失败）。 */
export function hideNativeKeyboard(): void {
    try {
        getNativePlugin('Keyboard')?.hide?.()
    } catch {
        /* noop */
    }
}

/**
 * 键盘显隐订阅。
 * 原生：优先使用 @capacitor/keyboard 事件；
 * 兜底：visualViewport 高度差（与 TabBar 的判定口径一致）。
 */
export function onKeyboardChange(cb: (open: boolean) => void): Unsubscribe {
    const unsubs: Unsubscribe[] = []
    const keyboard = getNativePlugin('Keyboard')

    const bindNative = (event: string, open: boolean) => {
        if (!keyboard?.addListener) return
        try {
            keyboard
                .addListener(event, () => cb(open))
                .then((h: any) => unsubs.push(() => { try { h?.remove?.() } catch { /* noop */ } }))
                .catch(() => {})
        } catch {
            /* noop */
        }
    }
    bindNative('keyboardWillShow', true)
    bindNative('keyboardWillHide', false)

    // visualViewport 兜底（Web / 插件缺失）
    const vv = typeof window !== 'undefined' ? window.visualViewport : null
    if (vv) {
        const sync = () => {
            const kb = window.innerHeight - vv.height - vv.offsetTop
            cb(kb > 120)
        }
        vv.addEventListener('resize', sync)
        unsubs.push(() => vv.removeEventListener('resize', sync))
    }

    return () => unsubs.forEach((fn) => fn())
}

/**
 * 状态栏样式跟随主题（仅原生有效）。
 * @param dark true = 深色主题（状态栏图标转白）
 */
export function setNativeStatusBarStyle(dark: boolean): void {
    const statusBar = getNativePlugin('StatusBar')
    if (!statusBar) return
    try {
        statusBar.setStyle?.({ style: dark ? 'DARK' : 'LIGHT' })
    } catch {
        /* noop */
    }
}

/** 读取安全区（原生方案 B 注入 --safe-* 后生效；方案 A 下恒为 0）。 */
export function getSafeArea(): { top: number; bottom: number; left: number; right: number } {
    if (typeof window === 'undefined') return { top: 0, bottom: 0, left: 0, right: 0 }
    const probe = document.createElement('div')
    probe.style.cssText =
        'position:fixed;left:0;top:0;visibility:hidden;pointer-events:none;' +
        'padding-top:env(safe-area-inset-top,0px);padding-bottom:env(safe-area-inset-bottom,0px);' +
        'padding-left:env(safe-area-inset-left,0px);padding-right:env(safe-area-inset-right,0px);'
    document.body.appendChild(probe)
    const cs = getComputedStyle(probe)
    const read = (v: string) => parseFloat(v) || 0
    const result = {
        top: read(cs.paddingTop),
        bottom: read(cs.paddingBottom),
        left: read(cs.paddingLeft),
        right: read(cs.paddingRight),
    }
    probe.remove()
    return result
}
