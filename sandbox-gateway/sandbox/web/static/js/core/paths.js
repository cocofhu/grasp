/**
 * 将相对路径解析为完整 URL（基于 document.baseURI，适配反向代理子路径）。
 * 例：baseURI 为 https://example.com/acp/，apiPath("api/events") → https://example.com/acp/api/events
 */
export function apiPath(relative) {
    try {
        return new URL(relative, document.baseURI).href;
    } catch (_) {
        return '/' + relative;
    }
}

/** Use the authenticated Grasp mount for each chat WebSocket. */
export function wsURL(chatId) {
    const url = new URL('ws', document.baseURI);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') {
        throw new Error('请从 Grasp 沙箱控制台打开会话。');
    }
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    return withChatQuery(url.href, chatId);
}

/**
 * 给 URL 追加 chat 查询参数（chatId 为空时原样返回）。
 * @param {string} url
 * @param {string} [chatId]
 */
export function withChatQuery(url, chatId) {
    const id = String(chatId || '');
    if (!id) return url;
    const sep = url.includes('?') ? '&' : '?';
    return `${url}${sep}chat=${encodeURIComponent(id)}`;
}

/**
 * 带 chat 查询参数的 API 地址。
 * @param {string} relative 如 'api/models'
 * @param {string} [chatId]
 */
export function chatApiPath(relative, chatId) {
    return withChatQuery(apiPath(relative), chatId);
}
