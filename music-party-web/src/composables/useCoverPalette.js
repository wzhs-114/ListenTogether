// src/composables/useCoverPalette.js
//
// 封面「场景取色」加载器（浏览器侧）。
//
// 纯算法在 ../utils/scenePalette.js（无 DOM，可 node:test 覆盖）；本文件只负责：
//   1. 正常封面 URL 优先；加载/CORS/取色失败时回退到同源已知曲目代理 URL。
//   2. 单张图片 8s 超时；必须 decode 完成后才交付新场景。
//   3. 场景缓存 LRU <= 64（模块级共享），并发请求去重（同一 URL 只加载一次）。
//   4. 请求版本护栏：快速切歌时，旧请求晚到不得覆盖新场景。
//   5. 切歌期间保留旧 scene/src（调用方继续显示旧封面），新图就绪后再替换。
//   6. 失败/缺图回退主题默认场景（跟随个人浅色/深色），绝不永久保留上一首封面。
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
import { loadCoverImage } from '../utils/coverLoader.js';
import {
    cloneOfficialColors,
    createOfficialCoverColorsLoader,
    isOfficialCoverColorsUrl
} from '../utils/officialCoverColors.js';

const MAX_CACHE_ENTRIES = 64;

// 模块级缓存：跨组件实例/切歌复用；只缓存成功取色的场景（失败不缓存，允许重试）
const sceneCache = createSceneCache(MAX_CACHE_ENTRIES);
const inflight = new Map(); // url -> Promise<{ scene, src }>
// 官方分区颜色：独立的 GET header 读取 + 解析 LRU，绝不参与/阻塞封面图片加载。
const officialColorsLoader = createOfficialCoverColorsLoader({ limit: MAX_CACHE_ENTRIES });

let samplingCanvas = null;
let samplingContext = null;

function normalizeSource(value) {
    return typeof value === 'string' ? value.trim() : '';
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

async function loadScene(url) {
    const cached = sceneCache.get(url);
    if (cached) {
        // 颜色已缓存，但仍需 decode 图片用于展示；decode/加载失败则视为本次失败
        await loadCoverImage(url);
        return { scene: cached, src: url };
    }
    const img = await loadCoverImage(url);
    const scene = sampleSceneFromImage(img);
    // sceneCache 只存纯图场景（不含官方 metadata）：同一 primary URL 可能被不同歌曲/
    // 平台复用，官方色绝不能随 URL 缓存携带。
    sceneCache.set(url, scene);
    return { scene, src: url };
}

/** 同一 URL 的并发加载只执行一次；失败/成功后从 inflight 移除。 */
function getSceneTask(url) {
    const existing = inflight.get(url);
    if (existing) return existing;
    const task = loadScene(url).finally(() => {
        inflight.delete(url);
    });
    inflight.set(url, task);
    return task;
}

/**
 * @param {import('vue').Ref<string>|import('vue').ComputedRef<string>} primarySource 正常封面 URL
 * @param {import('vue').Ref<string>|import('vue').ComputedRef<string>} fallbackSource 同源代理 URL
 * @returns {{
 *   palette: import('vue').Ref<{r:number,g:number,b:number}|null>, // 兼容旧调用方：右底色
 *   scene: import('vue').Ref<object|null>,   // { left,right,title,muted,base,source,neutral,contrast,... }
 *   src: import('vue').Ref<string>,          // 已 decode、可展示的封面地址（失败/缺图为 ''）
 *   status: import('vue').Ref<'idle'|'loading'|'ok'|'failed'>,
 *   ready: import('vue').ComputedRef<boolean>, // 当前 scene/src 是否已对应当前曲目
 *   tokenVars: import('vue').ComputedRef<Record<string,string>>, // 4 个 RGB 变量 + --console-base
 *   isNeutral: import('vue').ComputedRef<boolean>
 * }}
 */
export function useCoverPalette(primarySource, fallbackSource) {
    const palette = ref(null);
    const scene = ref(null);
    const src = ref('');
    const status = ref('idle');
    let requestToken = 0;

    const ready = computed(() => status.value !== 'loading');
    const tokenVars = computed(() => (scene.value ? sceneToCssVars(scene.value) : {}));
    const isNeutral = computed(() => !!scene.value?.neutral);

    function applyThemeScene(nextStatus) {
        scene.value = resolveThemeScene();
        src.value = '';
        palette.value = null;
        status.value = nextStatus;
    }

    async function resolveSources(primary, fallback, token) {
        const urls = [];
        for (const value of [primary, fallback]) {
            const url = normalizeSource(value);
            if (url && !urls.includes(url)) urls.push(url);
        }

        if (urls.length === 0) {
            if (token !== requestToken) return;
            applyThemeScene('idle');
            return;
        }

        status.value = 'loading';
        let result = null;
        for (const url of urls) {
            try {
                const candidate = await getSceneTask(url);
                if (token !== requestToken) return; // 旧请求晚到：丢弃
                result = candidate;
                break;
            } catch (e) {
                if (token !== requestToken) return;
                // 继续尝试下一个来源（通常是同源代理）
            }
        }

        if (token !== requestToken) return;
        if (result) {
            // 官方色只按「当前曲目 proxyUrl」从 loader 取，并附到本次交付的 scene 副本；
            // 不写回 sceneCache，避免同一 primary URL 被其他歌曲/平台复用时串色。
            const fallbackUrl = normalizeSource(fallback);
            const official = isOfficialCoverColorsUrl(fallbackUrl)
                ? officialColorsLoader.get(fallbackUrl)
                : null;
            const deliveredScene = official
                ? { ...result.scene, officialColors: cloneOfficialColors(official) }
                : result.scene;
            scene.value = deliveredScene;
            src.value = result.src;
            palette.value = deliveredScene.right;
            status.value = 'ok';
        } else {
            // 失败必须回退「当前曲目」的默认场景，不能保留上一首封面
            applyThemeScene('failed');
        }
    }

    /**
     * 官方分区颜色：独立同源 GET 读 header，失败/超时/迟到都不影响当前封面。
     * 仅当 token 与当前曲目、同源网易云代理都仍匹配时，才把只读副本补给当前 scene；
     * 不向任何 sceneCache 写入官方 metadata。
     */
    function startOfficialColorsLookup(proxyUrl, token) {
        if (!isOfficialCoverColorsUrl(proxyUrl)) return;
        officialColorsLoader.request(proxyUrl).then((colors) => {
            if (!colors || token !== requestToken) return;
            if (normalizeSource(fallbackSource.value) !== proxyUrl) return;
            if (status.value !== 'ok' || !scene.value) return;
            if (scene.value.officialColors) return;
            scene.value = { ...scene.value, officialColors: cloneOfficialColors(colors) };
        });
    }

    watch([primarySource, fallbackSource], ([primary, fallback]) => {
        const token = ++requestToken;
        const hasSource = !!(normalizeSource(primary) || normalizeSource(fallback));
        if (!hasSource) {
            applyThemeScene('idle');
            return;
        }
        // 保留旧 scene/src，等新图 decode + 取色完成后再交付（切歌期间显示旧封面）
        status.value = 'loading';
        startOfficialColorsLookup(normalizeSource(fallback), token);
        resolveSources(primary, fallback, token);
    }, { immediate: true });

    // 主题切换：缺图/失败场景跟随个人主题；有封面的场景与主题无关。
    let themeObserver = null;
    if (typeof MutationObserver !== 'undefined' && typeof document !== 'undefined') {
        themeObserver = new MutationObserver(() => {
            const hasSource = !!(normalizeSource(primarySource.value) || normalizeSource(fallbackSource.value));
            if (status.value === 'failed' || (!hasSource && status.value === 'idle')) {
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
        if (themeObserver) {
            themeObserver.disconnect();
            themeObserver = null;
        }
    });

    return { palette, scene, src, status, ready, tokenVars, isNeutral };
}
