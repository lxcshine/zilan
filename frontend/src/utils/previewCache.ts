/**
 * 文档预览 Blob 内存缓存。
 *
 * 背景：文档预览组件在切换「预览/全文/分块」或关闭抽屉后会被销毁重建，
 * 组件内部的去重标记随之丢失，导致每次进入预览都重新走一遍下载。
 *
 * 这里提供模块级的缓存：
 * - 以 sourceKey（knowledge:<id> / attachment:<sessionId>:<attachmentId>）为键缓存原始 Blob；
 * - 同一 key 的并发请求共享同一个 in-flight Promise，避免重复网络请求；
 * - 下载失败时移除 in-flight 记录，允许用户重试；
 * - 采用近似 LRU + 容量上限（条数 + 总字节数）淘汰，避免大文件长期占用内存。
 */

export type PreviewProgressHandler = (event: any) => void;

interface PreviewCacheOptions {
  maxEntries: number;
  maxBytes: number;
}

const options: PreviewCacheOptions = {
  maxEntries: 8,
  maxBytes: 128 * 1024 * 1024,
};

/** key -> Blob，Map 的插入顺序即访问顺序（命中时删掉再重插实现 LRU） */
const blobCache = new Map<string, Blob>();
let totalBytes = 0;

interface InflightEntry {
  promise: Promise<Blob>;
  listeners: Set<PreviewProgressHandler>;
}
const inflight = new Map<string, InflightEntry>();

function evictIfNeeded() {
  while (blobCache.size > options.maxEntries) {
    const oldestKey = blobCache.keys().next().value as string | undefined;
    if (!oldestKey) break;
    const oldest = blobCache.get(oldestKey);
    if (oldest) totalBytes -= oldest.size;
    blobCache.delete(oldestKey);
  }
  while (totalBytes > options.maxBytes && blobCache.size > 1) {
    const oldestKey = blobCache.keys().next().value as string | undefined;
    if (!oldestKey) break;
    const oldest = blobCache.get(oldestKey);
    if (oldest) totalBytes -= oldest.size;
    blobCache.delete(oldestKey);
  }
}

/** 读取缓存；命中时刷新 LRU 顺序。 */
export function getCachedPreviewBlob(key: string): Blob | undefined {
  if (!key) return undefined;
  const blob = blobCache.get(key);
  if (!blob) return undefined;
  blobCache.delete(key);
  blobCache.set(key, blob);
  return blob;
}

/** 写入缓存；单个文件超过总容量上限时不缓存（避免立即被淘汰或挤掉其他文件）。 */
export function setCachedPreviewBlob(key: string, blob: Blob) {
  if (!key || !blob) return;
  if (blob.size > options.maxBytes) return;
  const existing = blobCache.get(key);
  if (existing) {
    totalBytes -= existing.size;
    blobCache.delete(key);
  }
  blobCache.set(key, blob);
  totalBytes += blob.size;
  evictIfNeeded();
}

/**
 * 通过缓存加载预览 Blob：
 * - 命中缓存直接返回（不发起请求）；
 * - 已有同一 key 的请求在进行中，则复用该 Promise，并把进度回调挂到该请求上；
 * - 否则调用 loader 发起下载，成功后写入缓存。
 *
 * @param key      预览源标识
 * @param loader   实际下载函数，接收进度回调
 * @param onProgress 可选的进度回调（多实例共享同一下载时会都会被通知）
 */
export async function loadPreviewCached(
  key: string,
  loader: (onProgress?: PreviewProgressHandler) => Promise<Blob>,
  onProgress?: PreviewProgressHandler,
): Promise<Blob> {
  const cached = getCachedPreviewBlob(key);
  if (cached) return cached;

  const pending = inflight.get(key);
  if (pending) {
    if (onProgress) pending.listeners.add(onProgress);
    try {
      return await pending.promise;
    } finally {
      if (onProgress) pending.listeners.delete(onProgress);
    }
  }

  const listeners = new Set<PreviewProgressHandler>();
  if (onProgress) listeners.add(onProgress);

  // 把同一个进度事件广播给所有等待该下载的预览实例
  const emitProgress: PreviewProgressHandler = (event) => {
    listeners.forEach((listener) => {
      try {
        listener(event);
      } catch {
        /* 单个监听器异常不影响其他监听器 */
      }
    });
  };

  const promise = (async () => {
    try {
      const blob = await loader(emitProgress);
      setCachedPreviewBlob(key, blob);
      return blob;
    } finally {
      // 成功或失败都清掉 in-flight 记录：失败后用户可以再次触发重试。
      // 用 listeners 集合做身份判断，避免误删后续新请求的记录。
      if (inflight.get(key)?.listeners === listeners) {
        inflight.delete(key);
      }
    }
  })();

  inflight.set(key, { promise, listeners });
  return promise;
}

/** 清除指定 key（或全部）的预览缓存。 */
export function clearPreviewCache(key?: string) {
  if (key) {
    const blob = blobCache.get(key);
    if (blob) {
      totalBytes -= blob.size;
      blobCache.delete(key);
    }
    return;
  }
  blobCache.clear();
  inflight.clear();
  totalBytes = 0;
}
