// src/composables/useSceneTransition.js
//
// 封面场景过渡（浏览器侧）：
//   1. 图片层：原生 <img> 交叉淡入。首次从占位渐变淡入；切歌保留旧图，
//      新图 decode 就绪后再约 700ms 交叉淡入；失败/无图立即回到中性占位。
//   2. 颜色层：把 scene 的 left/right/title/muted + --console-base 写到
//      document.documentElement，约 700ms RAF 逐帧插值，与图片过渡同步。
//   3. prefers-reduced-motion：图片/颜色都立即切换，不做平滑；监听变化。
//   4. 卸载时清理全部 RAF（颜色 + 图片激活）、定时器、media 监听，
//      并移除自己写入的 5 个变量；卸载后不再写 style / 激活旧层。
//
// 图层状态一律用唯一 id 定位并做不可变更新：绝不把「raw layer 对象」与
// Vue reactive proxy 做 identity 比较（那会导致新图永远不 active）。
//
// 本模块只写公共场景变量，不写全局 opacity、不强制深色、不改主题 token。
import { computed, nextTick, onScopeDispose, ref, watch } from 'vue';
import {
    THEME_FALLBACK,
    interpolateScene,
    parseRgbTriplet,
    sceneFromTheme,
    sceneToCssVars
} from '../utils/scenePalette.js';

const SCENE_VAR_NAMES = [
    '--mp-scene-left',
    '--mp-scene-right',
    '--mp-scene-title',
    '--mp-scene-muted',
    '--console-base'
];

const DEFAULT_DURATION = 700;

function now() {
    return typeof performance !== 'undefined' && typeof performance.now === 'function'
        ? performance.now()
        : Date.now();
}

function easeInOutCubic(t) {
    return t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
}

function prefersReducedMotion() {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false;
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

function readCssRgb(name, fallback) {
    if (typeof document === 'undefined' || !document.documentElement) return fallback;
    const raw = getComputedStyle(document.documentElement).getPropertyValue(name);
    return parseRgbTriplet(raw) || fallback;
}

/** 当前个人主题的默认场景（缺图/失败时使用）。 */
function currentThemeScene() {
    return sceneFromTheme({
        bg: readCssRgb('--mp-bg', THEME_FALLBACK.light.bg),
        title: readCssRgb('--mp-title', THEME_FALLBACK.light.title),
        muted: readCssRgb('--mp-muted', THEME_FALLBACK.light.muted)
    });
}

/**
 * @param {{ scene: import('vue').Ref<object|null>, src: import('vue').Ref<string>, status: import('vue').Ref<string> }} source
 * @param {{ duration?: number }} [options]
 */
export function useSceneTransition({ scene, src, status }, options = {}) {
    const duration = Number(options.duration) > 0 ? Number(options.duration) : DEFAULT_DURATION;
    const layers = ref([]);
    const reducedMotion = ref(prefersReducedMotion());
    const animatedScene = ref(null);
    const hasSettledLayer = computed(() => layers.value.some((layer) => layer.settled));

    let layerSeq = 0;
    let layerVersion = 0;          // 每次 pushLayer（含 existing/空 src）递增
    let targetLayerId = null;      // 当前目标图层 id（唯一权威，不靠数组尾）
    let cleanupTimer = null;
    let rafId = null;              // 颜色 RAF
    const pendingLayerRafs = new Set(); // 图片激活 RAF（可多个，全部可取消）
    let disposed = false;
    let targetScene = null;
    let mediaQuery = null;
    let onMotionChange = null;

    // 初始占位：已有 scene 用 scene，否则用当前主题默认（首次渐变起点）
    const initialScene = scene.value || currentThemeScene();
    animatedScene.value = initialScene;
    targetScene = scene.value || initialScene;
    applyVars(initialScene);

    function applyVars(next) {
        if (disposed || typeof document === 'undefined' || !next) return;
        const vars = sceneToCssVars(next);
        for (const name of SCENE_VAR_NAMES) {
            if (vars[name]) document.documentElement.style.setProperty(name, vars[name]);
        }
    }

    function removeVars() {
        if (typeof document === 'undefined') return;
        for (const name of SCENE_VAR_NAMES) document.documentElement.style.removeProperty(name);
    }

    function cancelColorRaf() {
        if (rafId) {
            cancelAnimationFrame(rafId);
            rafId = null;
        }
    }

    function cancelLayerRafs() {
        for (const id of pendingLayerRafs) cancelAnimationFrame(id);
        pendingLayerRafs.clear();
    }

    function clearLayerTimer() {
        if (cleanupTimer) {
            clearTimeout(cleanupTimer);
            cleanupTimer = null;
        }
    }

    /** 只保留当前 active 图层，并标记为 settled。 */
    function settleActiveLayers(version) {
        if (disposed || version !== layerVersion) return;
        layers.value = layers.value
            .filter((layer) => layer.active)
            .map((layer) => ({ ...layer, settled: true }));
    }

    function scheduleSettle(version) {
        clearLayerTimer();
        if (reducedMotion.value) {
            settleActiveLayers(version);
            return;
        }
        cleanupTimer = setTimeout(() => {
            cleanupTimer = null;
            settleActiveLayers(version);
        }, duration + 60);
    }

    function scheduleActivation(version, layerId) {
        nextTick(() => {
            if (disposed || version !== layerVersion || targetLayerId !== layerId) return;
            const raf = requestAnimationFrame(() => {
                pendingLayerRafs.delete(raf);
                if (disposed || version !== layerVersion || targetLayerId !== layerId) return;
                layers.value = layers.value.map((layer) => (
                    layer.id === layerId ? { ...layer, active: true } : layer
                ));
                scheduleSettle(version);
            });
            pendingLayerRafs.add(raf);
        });
    }

    function pushLayer(nextSrc) {
        const version = ++layerVersion;
        cancelLayerRafs();
        clearLayerTimer();

        if (!nextSrc) {
            targetLayerId = null;
            layers.value = [];
            return;
        }

        const existing = layers.value.find((layer) => layer.src === nextSrc);
        if (existing) {
            // A→B→A：把 A 重排到数组末尾（当前目标/最高 z），并收敛其他层
            targetLayerId = existing.id;
            layers.value = [
                ...layers.value
                    .filter((layer) => layer.id !== existing.id)
                    .map((layer) => ({ ...layer, active: false })),
                { ...existing, active: true, settled: true }
            ];
            if (reducedMotion.value) {
                layers.value = layers.value.filter((layer) => layer.id === targetLayerId);
            } else {
                scheduleSettle(version);
            }
            return;
        }

        const layer = { id: ++layerSeq, src: nextSrc, active: false, settled: false };
        targetLayerId = layer.id;
        layers.value = [
            ...layers.value.map((item) => ({ ...item, active: false })),
            layer
        ];

        if (reducedMotion.value) {
            layers.value = [{ ...layer, active: true, settled: true }];
            return;
        }

        // 先以 opacity:0 进入 DOM，再按版本/目标 id 激活，触发 CSS 过渡
        scheduleActivation(version, layer.id);
    }

    function snapTo(next) {
        cancelColorRaf();
        if (disposed || !next) return;
        animatedScene.value = next;
        applyVars(next);
    }

    function animateTo(next) {
        if (disposed || !next) return;
        if (next === animatedScene.value) {
            applyVars(next);
            return;
        }
        if (reducedMotion.value || !animatedScene.value) {
            snapTo(next);
            return;
        }

        cancelColorRaf();
        const from = animatedScene.value;
        const start = now();
        const step = (timestamp) => {
            if (disposed) {
                rafId = null;
                return;
            }
            const t = Math.min(1, (timestamp - start) / duration);
            const value = interpolateScene(from, next, easeInOutCubic(t));
            animatedScene.value = value;
            applyVars(value);
            if (t < 1) {
                rafId = requestAnimationFrame(step);
            } else {
                rafId = null;
                animatedScene.value = next;
                applyVars(next);
            }
        };
        rafId = requestAnimationFrame(step);
    }

    function handleMotionChange() {
        if (disposed) return;
        reducedMotion.value = mediaQuery ? mediaQuery.matches : false;
        if (!reducedMotion.value) return;

        // 切到减少动态：立刻落到最新颜色，并把图片层收敛到「当前目标层」
        layerVersion += 1;
        cancelLayerRafs();
        clearLayerTimer();
        if (targetScene) snapTo(targetScene);

        const target = targetLayerId != null
            ? layers.value.find((layer) => layer.id === targetLayerId)
            : null;
        layers.value = target ? [{ ...target, active: true, settled: true }] : [];
    }

    watch(src, (value) => pushLayer(value), { immediate: true });

    watch(status, (value) => {
        if (value !== 'failed') return;
        layerVersion += 1;
        cancelLayerRafs();
        clearLayerTimer();
        targetLayerId = null;
        layers.value = [];
    });

    watch(scene, (next, previous) => {
        if (!next) return;
        targetScene = next;
        // A theme flip changes the text immediately. Do not leave a light wash
        // behind the new light text while the cover transition catches up.
        if (next.roomTheme && previous?.roomTheme && next.roomTheme !== previous.roomTheme) snapTo(next);
        else animateTo(next);
    }, { immediate: true });

    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
        mediaQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
        reducedMotion.value = mediaQuery.matches;
        onMotionChange = handleMotionChange;
        if (typeof mediaQuery.addEventListener === 'function') {
            mediaQuery.addEventListener('change', onMotionChange);
        } else if (typeof mediaQuery.addListener === 'function') {
            mediaQuery.addListener(onMotionChange);
        }
    }

    onScopeDispose(() => {
        disposed = true;
        layerVersion += 1;
        cancelColorRaf();
        cancelLayerRafs();
        clearLayerTimer();
        if (mediaQuery && onMotionChange) {
            if (typeof mediaQuery.removeEventListener === 'function') {
                mediaQuery.removeEventListener('change', onMotionChange);
            } else if (typeof mediaQuery.removeListener === 'function') {
                mediaQuery.removeListener(onMotionChange);
            }
        }
        mediaQuery = null;
        onMotionChange = null;
        removeVars();
    });

    return { layers, reducedMotion, hasSettledLayer, animatedScene };
}
