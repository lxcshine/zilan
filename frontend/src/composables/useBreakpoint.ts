// 响应式断点 composable（docs/移动端与平板适配方案.md §2 / §3.1）
//
// 设计要点：
// - 只用视口宽度 + 方向判定，不做 UA 检测（平板旋转本质是视口变化）；
// - 基于 matchMedia（离散档位，天然规避 resize 轮询与中间宽度抖动），
//   档位切换做 150ms 防抖（方案 §2.4）；
// - 单例共享监听器：多次调用不会重复注册，且不随组件卸载移除；
// - 桌面端（>=1280）零副作用，仅提供只读状态。
import { ref, computed, readonly } from 'vue'

export type DeviceTier = 'phone' | 'tabletPortrait' | 'tabletLandscape' | 'desktop'

export interface BreakpointState {
    device: DeviceTier
    isMobile: boolean
    isTablet: boolean
    isTabletPortrait: boolean
    isTabletLandscape: boolean
    isDesktop: boolean
    isTouch: boolean
}

interface TierQuery {
    tier: DeviceTier
    mql: MediaQueryList
}

const hasMedia = typeof window !== 'undefined' && typeof window.matchMedia === 'function'

const QUERIES: TierQuery[] = hasMedia
    ? [
          { tier: 'phone', mql: window.matchMedia('(max-width: 767px)') },
          { tier: 'tabletPortrait', mql: window.matchMedia('(min-width: 768px) and (max-width: 1023px)') },
          { tier: 'tabletLandscape', mql: window.matchMedia('(min-width: 1024px) and (max-width: 1279px)') },
          { tier: 'desktop', mql: window.matchMedia('(min-width: 1280px)') },
      ]
    : []

function resolveState(): BreakpointState {
    if (!hasMedia) {
        return {
            device: 'desktop',
            isMobile: false,
            isTablet: false,
            isTabletPortrait: false,
            isTabletLandscape: false,
            isDesktop: true,
            isTouch: false,
        }
    }
    const tier = QUERIES.find((q) => q.mql.matches)?.tier ?? 'desktop'
    return {
        device: tier,
        isMobile: tier === 'phone',
        isTablet: tier === 'tabletPortrait' || tier === 'tabletLandscape',
        isTabletPortrait: tier === 'tabletPortrait',
        isTabletLandscape: tier === 'tabletLandscape',
        isDesktop: tier === 'desktop',
        isTouch: window.matchMedia('(hover: none)').matches,
    }
}

const state = ref<BreakpointState>(resolveState())
let started = false
let debounceTimer: ReturnType<typeof setTimeout> | null = null

function start() {
    if (started || !hasMedia) return
    started = true
    const onChange = () => {
        if (debounceTimer) clearTimeout(debounceTimer)
        debounceTimer = setTimeout(() => {
            state.value = resolveState()
        }, 150)
    }
    QUERIES.forEach((q) => q.mql.addEventListener?.('change', onChange))
}

/** 当前断点档位的只读响应式状态。桌面端调用无任何副作用。 */
export function useBreakpoint() {
    start()
    return {
        // 注意：这里返回的是 Ref（组件内需 .value 读取），不要强转成裸对象
        breakpoint: readonly(state),
        isMobile: computed(() => state.value.isMobile),
        isTablet: computed(() => state.value.isTablet),
        isTabletPortrait: computed(() => state.value.isTabletPortrait),
        isTabletLandscape: computed(() => state.value.isTabletLandscape),
        isDesktop: computed(() => state.value.isDesktop),
    }
}

/** 供非组件上下文（如工具函数）读取当前档位快照。 */
export function getBreakpoint(): BreakpointState {
    return state.value
}
