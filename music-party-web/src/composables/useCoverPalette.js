// src/composables/useCoverPalette.js
//
// 封面「场景取色」加载器（浏览器侧）。
//
// 纯算法在 ../utils/scenePalette.js（无 DOM，可 node:test 覆盖）；本文件只负责：
//   1. 正常封面 URL 优先；加载/CORS/取色失败时回退到同源已知曲目代理 URL。
//   2. 单张图片 8s 超时；必须 decode 完成后才交付新场景。
//   3. 场景缓存 LRU <= 64（模块级共享），并发请求去重（同一 URL 只加载一次）。
//   4. 请求版本护栏：快速切歌时，旧请求晚到不得覆盖新场景；每次尝试持有
//      AbortController，切歌/刷新/卸载会中止旧的图片请求。
//   5. 切歌期间保留旧 scene/src（调用方继续显示旧封面），新图就绪后再替换。
//   6. 失败/缺图回退主题默认场景（跟随个人浅色/深色），绝不永久保留上一首封面。
//   7. 失败后只做一次有界自动恢复，之后保持明确 failed + 手动刷新入口；
//      手动刷新真发起新尝试：对同源项目代理追加本项目 refresh nonce 破浏览器
//      缓存，绕过旧 inflight，并对官方颜色按单 URL 失效；第三方签名封面 URL
//      绝不追加参数。预 decode 成功但展示层 <img> 再次失败时只处理当前目标层，
//      并进入一次有界恢复。
//
// 本文件不写 document 根变量、不做 700ms RAF 动画；这些由 CenterConsole 集成阶段统一处理。
// 对外输出 scene（left/right/title/muted + 对比度）与 src（实际可展示的图片地址）。
//
// 兼容：继续导出 palette（右底色 {r,g,b} | null），旧 CenterConsole 无需改动即可工作。
import { computed, onScopeDispose, ref, watch } from 'vue';
import {
    SCENE_SAMPLE_GRID,
    THEME_FALLBACK,
    buildScene,
    createSceneCache,
    parseRgbTriplet,
    sampleCoverRegions,
    sceneFromTheme,
    sceneToCssVars
} from '../utils/scenePalette.js';
import { loadCoverImage, nextCoverRefreshNonce } from '../utils/coverLoader.js';
import {
    cloneOfficialColors,
    createOfficialCoverColorsLoader,
    isOfficialCoverColorsUrl
} from '../utils/officialCoverColors.js';

const MAX_CACHE_ENTRIES = 64;
const DEFAULT_AUTO_RETRY_DELAY_MS = 1200;

/** 本项目同源封面代理（netease/bilibili）才允许追加 refresh nonce。 */
const REFRESHABLE_PROXY_PATTERN = /^\/api\/music\/cover\/(?:netease|bilibili)\/[A-Za-z0-9_-]+$/;

// 模块级缓存：跨组件实例/切歌复用；只缓存成功取色的场景（失败不缓存，允许重试）
const sceneCache = createSceneCache(MAX_CACHE_ENTRIES);
const inflight = new Map(); // canonical cacheKey -> Promise<{ scene, src }>
// 官方分区颜色：独立的 GET header 读取 + 解析 LRU，绝不参与/阻塞封面图片加载。
const officialColorsLoader = createOfficialCoverColorsLoader({ limit: MAX_CACHE_ENTRIES });

let samplingCanvas = null;
let samplingContext = null;

function normalizeSource(value) {
    return typeof value === 'string' ? value.trim() : '';
}

function isRefreshableProxyUrl(url) {
    return typeof url === 'string' && REFRESHABLE_PROXY_PATTERN.test(url.trim());
}

/**
 * 只有本项目同源代理才追加 nonce；调用方保证该 URL 来自 getCoverProxyUrl，
 * 第三方签名 CDN URL 永远原样请求。
 */
function withRefreshNonce(url) {
    const separator = url.includes('?') ? '&' : '?';
    return `${url}${separator}__mp_refresh=${nextCoverRefreshNonce()}`;
}

function readCssRgb(name, fallback) {
    if (typeof document === 'undefined' || !document.documentElement) return fallback;
    const raw = getComputedStyle(document.documentElement).getPropertyValue(name);
    return parseRgbTriplet(raw) || fallback;
}

/** 读取当前主题 token，生成缺图/失败时的默认场景。 */
function resolveThemeScene() {
    return sceneFromTheme({
        bg: readCssRgb('--mp-bg', THEME_FALLBACK.light.bg),
        title: readCssRgb('--mp-title', THEME_FALLBACK.light.title),
        muted: readCssRgb('--mp-muted', THEME_FALLBACK.light.muted)
    });
}

function getSamplingContext() {
    if (typeof document === 'undefined') return null;
    if (!samplingCanvas) {
        samplingCanvas = document.createElement('canvas');
        samplingCanvas.width = SCENE_SAMPLE_GRID;
        samplingCanvas.height = SCENE_SAMPLE_GRID;
        samplingContext = samplingCanvas.getContext('2d', { willReadFrequently: true });
    }
    return samplingContext;
}

/** 绘制 64×64 缩略图并运行纯算法；跨域污染会在这里抛错，由调用方回退代理。 */
function sampleSceneFromImage(img) {
    const ctx = getSamplingContext();
    if (!ctx) throw new Error('canvas unavailable');
    ctx.clearRect(0, 0, SCENE_SAMPLE_GRID, SCENE_SAMPLE_GRID);
    ctx.drawImage(img, 0, 0, SCENE_SAMPLE_GRID, SCENE_SAMPLE_GRID);
    const { data } = ctx.getImageData(0, 0, SCENE_SAMPLE_GRID, SCENE_SAMPLE_GRID);
    const regions = sampleCoverRegions(data, SCENE_SAMPLE_GRID, SCENE_SAMPLE_GRID);
    if (!regions.ok) throw new Error(regions.reason || 'cover image has no usable pixels');
    const scene = buildScene(regions);
    if (!scene) throw new Error('scene build failed');
    return scene;
}

/**
 * 按 canonical cacheKey 缓存取色结果；requestUrl 可带 refresh nonce。
 * force=true 时跳过场景缓存并重新采样（手动刷新/自动恢复）。
 */
async function loadScene(cacheKey, requestUrl, options = {}) {
    const cached = options.force ? null : sceneCache.get(cacheKey);
    if (cached) {
        // 颜色已缓存，但仍需 decode 图片用于展示；decode/加载失败则视为本次失败
        await loadCoverImage(requestUrl, { signal: options.signal });
        return { scene: cached, src: requestUrl };
    }
    const img = await loadCoverImage(requestUrl, { signal: options.signal });
    const scene = sampleSceneFromImage(img);
    // sceneCache 只存纯图场景（不含官方 metadata）：同一 primary URL 可能被不同歌曲/
    // 平台复用，官方色绝不能随 URL 缓存携带。
    sceneCache.set(cacheKey, scene);
    return { scene, src: requestUrl };
}

/**
 * 同一 canonical URL 的并发加载只执行一次；force 时新建尝试，不复用旧挂起任务。
 * finally 以 identity 判断，旧任务不会删除刷新后的新在途项。
 */
function getSceneTask(cacheKey, requestUrl, options = {}) {
    const existing = options.force ? null : inflight.get(cacheKey);
    if (existing) return existing;
    const task = loadScene(cacheKey, requestUrl, options).finally(() => {
        if (inflight.get(cacheKey) === task) inflight.delete(cacheKey);
    });
    inflight.set(cacheKey, task);
    return task;
}

/**
 * @param {import('vue').Ref<string>|import('vue').ComputedRef<string>} primarySource 正常封面 URL
 * @param {import('vue').Ref<string>|import('vue').ComputedRef<string>} fallbackSource 同源代理 URL
 * @param {{ autoRetryDelayMs?: number }} [options]
 * @returns {{
 *   palette: import('vue').Ref<{r:number,g:number,b:number}|null>, // 兼容旧调用方：右底色
 *   scene: import('vue').Ref<object|null>,   // { left,right,title,muted,base,source,neutral,contrast,... }
 *   currentScene: import('vue').ComputedRef<object|null>, // never retains the outgoing track's scene
 *   src: import('vue').Ref<string>,          // 已 decode、可展示的封面地址（失败/缺图为 ''）
 *   status: import('vue').Ref<'idle'|'loading'|'ok'|'failed'>,
 *   ready: import('vue').ComputedRef<boolean>, // 当前 scene/src 是否已对应当前曲目
 *   tokenVars: import('vue').ComputedRef<Record<string,string>>, // 4 个 RGB 变量 + --console-base
 *   isNeutral: import('vue').ComputedRef<boolean>,
 *   refreshing: import('vue').Ref<boolean>,
 *   refreshError: import('vue').Ref<boolean>,
 *   canRefresh: import('vue').ComputedRef<boolean>,
 *   refresh: () => void,
 *   notifyDisplayFailure: (failedSrc?: string) => void
 * }}
 */
export function useCoverPalette(primarySource, fallbackSource, options = {}) {
    const autoRetryDelayMs = Number(options.autoRetryDelayMs) > 0
        ? Number(options.autoRetryDelayMs)
        : DEFAULT_AUTO_RETRY_DELAY_MS;

    const palette = ref(null);
    const scene = ref(null);
    const resolvedPair = ref(null); // may differ from the display scene during crossfade
    const src = ref('');
    const status = ref('idle');
    const refreshing = ref(false);
    const refreshError = ref(false);
    let requestToken = 0;
    let delivered = false;          // 当前曲目是否已成功交付过封面
    let autoRetryUsed = false;      // 本周期是否已用掉一次有界自动恢复
    let displayRecoveryUsed = false;// 展示层失败是否已用掉一次有界恢复
    let autoRetryTimer = null;
    let activeController = null;
    let officialKey = null; // 当前 scene.officialColors 对应的规范代理 URL（跨歌/平台必须失效）

    const ready = computed(() => status.value !== 'loading');
    const tokenVars = computed(() => (scene.value ? sceneToCssVars(scene.value) : {}));
    const isNeutral = computed(() => !!scene.value?.neutral);
    const currentScene = computed(() => status.value === 'ok'
        && resolvedPair.value?.primary === normalizeSource(primarySource.value)
        && resolvedPair.value?.fallback === normalizeSource(fallbackSource.value)
        ? scene.value : null);
    const hasSource = computed(() => !!(
        normalizeSource(primarySource.value) || normalizeSource(fallbackSource.value)
    ));
    const canRefresh = computed(() => (
        hasSource.value && !refreshing.value && status.value !== 'loading'
    ));

    function clearAutoRetry() {
        if (autoRetryTimer) {
            clearTimeout(autoRetryTimer);
            autoRetryTimer = null;
        }
    }

    function abortActive() {
        if (activeController) {
            try {
                activeController.abort();
            } catch (error) {
                // 中止失败不影响后续尝试
            }
            activeController = null;
        }
    }

    function applyThemeScene(nextStatus) {
        scene.value = resolveThemeScene();
        src.value = '';
        palette.value = null;
        status.value = nextStatus;
    }

    /** 手动刷新优先走同源代理（唯一允许加 nonce 的地方），再退回原始封面 URL。 */
    function buildCandidates(primary, fallback, force) {
        const candidates = [];
        const add = (cacheKey, requestUrl) => {
            if (!cacheKey || !requestUrl) return;
            if (candidates.some((item) => item.cacheKey === cacheKey)) return;
            candidates.push({ cacheKey, requestUrl });
        };
        if (force && isRefreshableProxyUrl(fallback)) {
            add(fallback, withRefreshNonce(fallback));
            add(primary, primary);
        } else {
            add(primary, primary);
            add(fallback, fallback);
        }
        return candidates;
    }

    /**
     * 官方分区颜色：独立同源 GET 读 header，失败/超时/迟到都不影响当前封面。
     * 仅当 token 与当前曲目、同源网易云代理都仍匹配时，才把只读副本补给当前 scene；
     * 刷新时按单 URL 失效并允许替换旧色；不向任何 sceneCache 写入官方 metadata。
     */
    function startOfficialColorsLookup(proxyUrl, token, force) {
        if (!isOfficialCoverColorsUrl(proxyUrl)) return;
        officialColorsLoader.request(proxyUrl, {
            refresh: force,
            signal: activeController ? activeController.signal : undefined
        }).then((colors) => {
            if (!colors || token !== requestToken) return;
            if (normalizeSource(fallbackSource.value) !== proxyUrl) return;
            if (status.value !== 'ok' || !scene.value) return;
            if (!force && scene.value.officialColors) return;
            scene.value = { ...scene.value, officialColors: cloneOfficialColors(colors) };
            officialKey = proxyUrl;
        });
    }

    /** 一次封面尝试：按候选顺序加载；失败时按有界自动恢复/明确 failed 收敛。 */
    async function runAttempt({ force = false } = {}) {
        const token = ++requestToken;
        clearAutoRetry();
        abortActive();
        const controller = typeof AbortController !== 'undefined' ? new AbortController() : null;
        if (controller) activeController = controller;

        const primary = normalizeSource(primarySource.value);
        const fallback = normalizeSource(fallbackSource.value);
        const candidates = buildCandidates(primary, fallback, force);

        refreshing.value = true;
        if (!force) refreshError.value = false;

        if (candidates.length === 0) {
            delivered = false;
            refreshing.value = false;
            if (activeController === controller) activeController = null;
            applyThemeScene('idle');
            return;
        }

        // 已交付过封面时不显示 loading 占位，旧封面继续显示到新结果就绪。
        if (!delivered) status.value = 'loading';

        startOfficialColorsLookup(fallback, token, force);

        let result = null;
        for (const candidate of candidates) {
            try {
                const candidateResult = await getSceneTask(candidate.cacheKey, candidate.requestUrl, {
                    force,
                    signal: controller ? controller.signal : undefined
                });
                if (token !== requestToken) return; // 旧尝试晚到：丢弃
                result = candidateResult;
                break;
            } catch (error) {
                if (token !== requestToken) return;
                // 继续尝试下一个来源（通常是同源代理）
            }
        }

        if (token !== requestToken) return;

        refreshing.value = false;
        if (activeController === controller) activeController = null;

        if (result) {
            delivered = true;
            autoRetryUsed = false;
            refreshError.value = false;
            // 同一首（同一规范代理）手动刷新时保留已成功的官方颜色，等新 header
            // 到达再替换；切歌/换平台时 officialKey 已失效，绝不把上一首颜色带过来。
            const canonical = isOfficialCoverColorsUrl(fallback) ? fallback : '';
            const freshOfficial = canonical ? officialColorsLoader.get(canonical) : null;
            const keptOfficial = canonical && officialKey === canonical && scene.value?.officialColors
                ? cloneOfficialColors(scene.value.officialColors)
                : null;
            const colors = freshOfficial ? cloneOfficialColors(freshOfficial) : keptOfficial;
            if (colors) officialKey = canonical;
            else officialKey = null;
            const deliveredScene = colors ? { ...result.scene, officialColors: colors } : result.scene;
            resolvedPair.value = { primary, fallback };
            scene.value = deliveredScene;
            src.value = result.src;
            palette.value = deliveredScene.right;
            status.value = 'ok';
            return;
        }

        // 全部来源失败
        if (delivered) {
            // 手动/自动刷新失败：保留当前封面与颜色，只提示可重试，不串上一首。
            refreshError.value = true;
            status.value = 'ok';
            return;
        }
        if (!autoRetryUsed) {
            // 一次有界自动恢复：期间保持 loading，避免在 loading/failed 间闪烁。
            autoRetryUsed = true;
            status.value = 'loading';
            autoRetryTimer = setTimeout(() => {
                autoRetryTimer = null;
                runAttempt({ force: true });
            }, autoRetryDelayMs);
            return;
        }
        status.value = 'failed';
        applyThemeScene('failed');
    }

    /** 用户手动刷新：真发起新尝试，不复用旧 inflight/场景缓存。 */
    function refresh() {
        if (!canRefresh.value) return;
        autoRetryUsed = false;
        displayRecoveryUsed = false;
        refreshError.value = false;
        runAttempt({ force: true });
    }

    /**
     * 展示层 <img> 报错（预 decode 成功、DOM 再次失败）。
     * 只接受当前已交付的 src；过期/淡出旧层传入的 src 不匹配时忽略。
     */
    function notifyDisplayFailure(failedSrc) {
        if (refreshing.value) return;
        if (!delivered || status.value !== 'ok') return;
        const current = normalizeSource(src.value);
        if (!current) return;
        if (failedSrc != null && normalizeSource(failedSrc) !== current) return;

        // 移除坏层，避免一直空白 active；颜色先保留到新结果就绪。
        src.value = '';
        palette.value = null;
        delivered = false;

        if (displayRecoveryUsed) {
            status.value = 'failed';
            applyThemeScene('failed');
            return;
        }
        displayRecoveryUsed = true;
        // 展示层恢复与自动恢复共用一次预算：恢复失败直接 failed，不再次自动重试。
        autoRetryUsed = true;
        status.value = 'loading';
        runAttempt({ force: true });
    }

    watch([primarySource, fallbackSource], () => {
        // 切歌/换源：撤销旧自动恢复与在途请求，旧 scene/src 保留到新结果就绪。
        delivered = false;
        autoRetryUsed = false;
        displayRecoveryUsed = false;
        refreshError.value = false;
        officialKey = null;
        runAttempt({ force: false });
    }, { immediate: true });

    // 主题切换：缺图/失败场景跟随个人主题；有封面的场景与主题无关。
    let themeObserver = null;
    if (typeof MutationObserver !== 'undefined' && typeof document !== 'undefined') {
        themeObserver = new MutationObserver(() => {
            const hasAnySource = !!(
                normalizeSource(primarySource.value) || normalizeSource(fallbackSource.value)
            );
            if (status.value === 'failed' || (!hasAnySource && status.value === 'idle')) {
                const themeScene = resolveThemeScene();
                scene.value = themeScene;
                if (status.value === 'failed') palette.value = null;
            }
        });
        themeObserver.observe(document.documentElement, {
            attributes: true,
            attributeFilter: ['data-theme']
        });
    }

    onScopeDispose(() => {
        requestToken += 1; // 使在途请求失效
        clearAutoRetry();
        abortActive();
        if (themeObserver) {
            themeObserver.disconnect();
            themeObserver = null;
        }
    });

    return {
        palette,
        scene,
        currentScene,
        src,
        status,
        ready,
        tokenVars,
        isNeutral,
        refreshing,
        refreshError,
        canRefresh,
        refresh,
        notifyDisplayFailure
    };
}
