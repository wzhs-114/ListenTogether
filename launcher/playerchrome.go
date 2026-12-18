package main

// The player window is frameless, so the native caption is replaced by the
// in-page chrome below. Wails v2.12.0 only injects its JS runtime
// (window.runtime / WailsInvoke) into HTML served by the Wails AssetServer
// (pkg/assetserver/assetserver.go inserts /wails/runtime.js). The room page is
// served by the loopback gateway at http://127.0.0.1:<port>, so after a
// navigation window.runtime is gone. The same Wails frontend message protocol
// is still available through window.chrome.webview.postMessage, but Wails
// validates the sending origin first (internal/frontend/desktop/windows/
// frontend.go processMessage). The allowlist below is therefore limited to the
// player's own loopback gateway origin; the player exposes no Go bindings and
// the injected script only ever sends the fixed window messages below.
const playerChromeAllowedOrigin = "http://127.0.0.1:*"

// playerChromeScript installs the frameless window controls on the current
// document. Wails v2.12.0 calls OnDomReady on every navigationCompleted (before
// its own hasStarted guard), so this script runs once per document: the Go side
// injects it for every DOM-ready callback while the control loop still starts
// only once. The script itself is idempotent inside one document.
//
// It never reads messages, URLs or JavaScript from the page: the only window
// operations are minimise, toggle-maximise, close, drag and the eight native
// resize edges, all sent as Wails' own fixed wire strings.
const playerChromeScript = `(function () {
  'use strict';

  var CHROME_ID = 'mp-window-chrome';
  var BAR_HEIGHT = 48;
  var RESIZE_BORDER = 6;
  var existing = document.getElementById(CHROME_ID);
  if (existing && existing.getAttribute('data-mp-chrome') === 'ready') {
    if (typeof existing.syncChrome === 'function') {
      try { existing.syncChrome(); } catch (error) {}
    }
    return;
  }
  if (existing && existing.parentNode) existing.parentNode.removeChild(existing);

  function send(message) {
    try {
      if (typeof window.WailsInvoke === 'function') {
        window.WailsInvoke(message);
        return true;
      }
      if (window.chrome && window.chrome.webview &&
          typeof window.chrome.webview.postMessage === 'function') {
        window.chrome.webview.postMessage(message);
        return true;
      }
    } catch (error) {}
    return false;
  }

  var RAW_WINDOW_OPS = {
    minimise: 'Wm',
    toggleMaximise: 'Wt',
    close: 'Q'
  };

  function callWindowOp(runtimeName, rawMessage) {
    try {
      if (window.runtime && typeof window.runtime[runtimeName] === 'function') {
        window.runtime[runtimeName]();
        return true;
      }
    } catch (error) {}
    return send(rawMessage);
  }

  function runtimeHandlesResize() {
    try {
      return !!(window.WailsInvoke && window.wails && window.wails.flags &&
                window.wails.flags.enableResize);
    } catch (error) {
      return false;
    }
  }

  var ICONS = {
    minimise: '<svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">' +
      '<path d="M3.5 8.5h9"/></svg>',
    maximise: '<svg class="mp-window-chrome-icon-maximise" viewBox="0 0 16 16" aria-hidden="true" focusable="false">' +
      '<rect x="3.5" y="3.5" width="9" height="9" rx="1.5"/></svg>',
    restore: '<svg class="mp-window-chrome-icon-restore" viewBox="0 0 16 16" aria-hidden="true" focusable="false">' +
      '<path d="M6 6V4.5a1 1 0 0 1 1-1h4.5a1 1 0 0 1 1 1V9a1 1 0 0 1-1 1H10"/>' +
      '<rect x="3.5" y="6" width="6.5" height="6.5" rx="1.3"/></svg>',
    close: '<svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">' +
      '<path d="m4 4 8 8m0-8-8 8"/></svg>'
  };

  var STYLE_ID = CHROME_ID + '-style';
  var oldStyle = document.getElementById(STYLE_ID);
  if (oldStyle && oldStyle.parentNode) oldStyle.parentNode.removeChild(oldStyle);
  var style = document.createElement('style');
  style.id = STYLE_ID;
  style.textContent = [
    ':root { --mp-window-chrome-height: ' + BAR_HEIGHT + 'px; }',
    '.mp-window-chrome {',
    '  position: fixed; top: 0; left: 0; right: 0; height: ' + BAR_HEIGHT + 'px;',
    '  display: flex; align-items: stretch; justify-content: flex-end;',
    '  z-index: 2147483000; box-sizing: border-box;',
    '  font-family: system-ui, "Microsoft YaHei", "Noto Sans SC", sans-serif;',
    '  color: rgb(255 255 255 / 0.94); background: transparent;',
    '  --mp-chrome-left: 15 17 21; --mp-chrome-right: 15 17 21;',
    '  --mp-chrome-alpha: 0.55;',
    '  --mp-chrome-hover: rgb(255 255 255 / 0.16);',
    '  --mp-chrome-active: rgb(255 255 255 / 0.24);',
    '  --mp-chrome-ring: rgb(255 255 255 / 0.88);',
    '  -webkit-user-select: none; user-select: none;',
    '  --wails-draggable: drag;',
    '}',
    '.mp-window-chrome-tint {',
    '  position: absolute; inset: 0; pointer-events: none;',
    '  background: linear-gradient(90deg,',
    '    rgb(var(--mp-chrome-left) / var(--mp-chrome-alpha)),',
    '    rgb(var(--mp-chrome-right) / var(--mp-chrome-alpha)));',
    '  -webkit-mask-image: linear-gradient(to bottom, #000 0%, #000 58%, transparent 100%);',
    '  mask-image: linear-gradient(to bottom, #000 0%, #000 58%, transparent 100%);',
    '}',
    'html.mp-window-chrome-inset:has(#app .standard-room, #app .coast) .mp-window-chrome-tint { display:none; }',
    '.mp-window-chrome-controls {',
    '  position: relative; z-index: 1; display: flex; align-items: center;',
    '  gap: 2px; height: 100%; padding: 6px 8px 6px 4px; box-sizing: border-box;',
    '  --wails-draggable: none;',
    '}',
    '.mp-window-chrome-button {',
    '  -webkit-appearance: none; appearance: none; border: 0; margin: 0; padding: 0;',
    '  width: 40px; height: 36px; min-width: 36px; min-height: 36px;',
    '  display: inline-flex; align-items: center; justify-content: center;',
    '  background: transparent; color: inherit; border-radius: 8px;',
    '  cursor: default; outline: none;',
    '  transition: background-color 120ms ease, color 120ms ease;',
    '  --wails-draggable: none;',
    '}',
    '.mp-window-chrome-button:hover { background: var(--mp-chrome-hover); }',
    '.mp-window-chrome-button:active { background: var(--mp-chrome-active); }',
    '.mp-window-chrome-button:focus-visible {',
    '  outline: 2px solid var(--mp-chrome-ring); outline-offset: -2px;',
    '}',
    '.mp-window-chrome-close:hover { background: #b93445; color: #fff; }',
    '.mp-window-chrome-close:active { background: #982736; color: #fff; }',
    '.mp-window-chrome-icon { display: inline-flex; align-items: center; justify-content: center; }',
    '.mp-window-chrome-icon svg {',
    '  width: 17px; height: 17px; display: block; fill: none;',
    '  stroke: currentColor; stroke-width: 1.55; stroke-linecap: round; stroke-linejoin: round;',
    '}',
    '.mp-window-chrome-icon .mp-window-chrome-icon-restore { display: none; }',
    '.mp-window-chrome-button.is-maximised .mp-window-chrome-icon-maximise { display: none; }',
    '.mp-window-chrome-button.is-maximised .mp-window-chrome-icon-restore { display: inline-flex; }',
    'html.mp-window-chrome-inset #app {',
    '  height: 100dvh; box-sizing: border-box;',
    '  padding-top: var(--mp-window-chrome-height); overflow: hidden;',
    '}',
    /* Keep the native hit area clear, but paint the room and the welcome artwork
       all the way to the top. Older pages and the bootstrap retain the old inset. */
    'html.mp-window-chrome-inset #app:has(.standard-room, .coast) { padding-top: 0; }',
    'html.mp-window-chrome-inset #app :is(.standard-room, .coast) { padding-top: var(--mp-window-chrome-height); }',
    'html.mp-window-chrome-inset #app > .h-screen { height: 100%; }',
    'html.mp-window-chrome-inset #app [class*="100dvh"] { height: 100%; }'
  ].join('\n');
  (document.head || document.documentElement).appendChild(style);

  var bar = document.createElement('div');
  bar.id = CHROME_ID;
  bar.className = 'mp-window-chrome is-neutral';
  bar.setAttribute('data-mp-chrome', 'ready');
  bar.setAttribute('role', 'toolbar');
  bar.setAttribute('aria-label', '播放窗口控制');

  var tint = document.createElement('div');
  tint.className = 'mp-window-chrome-tint';
  tint.setAttribute('aria-hidden', 'true');

  var controls = document.createElement('div');
  controls.className = 'mp-window-chrome-controls';

  function makeButton(kind, label) {
    var button = document.createElement('button');
    button.type = 'button';
    button.className = 'mp-window-chrome-button mp-window-chrome-' + kind;
    button.setAttribute('aria-label', label);
    button.title = label;
    if (kind === 'maximise') {
      button.innerHTML = '<span class="mp-window-chrome-icon">' +
        ICONS.maximise + ICONS.restore + '</span>';
    } else {
      button.innerHTML = '<span class="mp-window-chrome-icon">' + ICONS[kind] + '</span>';
    }
    button.addEventListener('click', function (event) {
      event.preventDefault();
      event.stopPropagation();
      if (kind === 'minimise') {
        callWindowOp('WindowMinimise', RAW_WINDOW_OPS.minimise);
      } else if (kind === 'maximise') {
        callWindowOp('WindowToggleMaximise', RAW_WINDOW_OPS.toggleMaximise);
        requestAnimationFrame(syncMaximise);
      } else {
        callWindowOp('Quit', RAW_WINDOW_OPS.close);
      }
    });
    return button;
  }

  var minimiseButton = makeButton('minimise', '最小化');
  var maximiseButton = makeButton('maximise', '最大化');
  var closeButton = makeButton('close', '关闭');
  controls.appendChild(minimiseButton);
  controls.appendChild(maximiseButton);
  controls.appendChild(closeButton);
  bar.appendChild(tint);
  bar.appendChild(controls);

  var root = document.documentElement;

  function syncMaximise() {
    var maximised = false;
    try {
      maximised = window.outerWidth >= screen.availWidth - 8 &&
        window.outerHeight >= screen.availHeight - 8;
    } catch (error) {}
    maximiseButton.classList.toggle('is-maximised', maximised);
    var label = maximised ? '还原' : '最大化';
    if (maximiseButton.getAttribute('aria-label') !== label) {
      maximiseButton.setAttribute('aria-label', label);
      maximiseButton.title = label;
    }
  }

  function readTriplet(name, fallback) {
    try {
      var value = getComputedStyle(root).getPropertyValue(name);
      value = (value || '').trim();
      if (/^\d{1,3} \d{1,3} \d{1,3}$/.test(value)) return value;
    } catch (error) {}
    return fallback;
  }

  function isLightTriplet(triplet) {
    var channels = triplet.split(' ').map(function (channel) {
      var srgb = Number(channel) / 255;
      return srgb <= 0.04045 ? srgb / 12.92 : Math.pow((srgb + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2] > 0.28;
  }

  function setVar(name, value) {
    if (bar.style.getPropertyValue(name) !== value) bar.style.setProperty(name, value);
  }

  function setColor(value) {
    if (bar.style.color !== value) bar.style.color = value;
  }

  function applyContrast(lightBackground) {
    bar.classList.toggle('is-light', lightBackground);
    setVar('--mp-chrome-hover',
      lightBackground ? 'rgba(15, 17, 21, 0.10)' : 'rgba(255, 255, 255, 0.16)');
    setVar('--mp-chrome-active',
      lightBackground ? 'rgba(15, 17, 21, 0.16)' : 'rgba(255, 255, 255, 0.24)');
    setVar('--mp-chrome-ring',
      lightBackground ? 'rgba(15, 17, 21, 0.72)' : 'rgba(255, 255, 255, 0.88)');
  }

  function syncChrome() {
    if (!document.documentElement.contains(bar)) return;
    var app = document.getElementById('app');
    var appReady = !!(app && app.childElementCount > 0);
    var immersive = false;
    try {
      immersive = !!document.querySelector('.console-stage.is-immersive, .immersive-root');
    } catch (error) {}
    var mode = !appReady ? 'neutral' : (immersive ? 'immersive' : 'normal');
    bar.classList.toggle('is-neutral', mode === 'neutral');
    bar.classList.toggle('is-immersive', mode === 'immersive');
    bar.classList.toggle('is-normal', mode === 'normal');
    if (mode === 'immersive') {
      var left = readTriplet('--mp-scene-left', '15 17 21');
      var right = readTriplet('--mp-scene-right', '15 17 21');
      setVar('--mp-chrome-left', left);
      setVar('--mp-chrome-right', right);
      /* 沉浸：原生 chrome 真正透明，不再铺 48px 独立色带；按钮只叠在画布上，
         按控件区域（画布右端）的明暗选深/浅图标，保持 hover/focus 可读。 */
      setVar('--mp-chrome-alpha', '0');
      var lightControls = isLightTriplet(right);
      setColor(lightControls ? 'rgb(15, 17, 21)' : 'rgb(255, 255, 255)');
      applyContrast(lightControls);
    } else if (mode === 'normal') {
      var surface = readTriplet('--mp-surface', '255 255 255');
      var title = readTriplet('--mp-title', '17 24 39');
      setVar('--mp-chrome-left', surface);
      setVar('--mp-chrome-right', surface);
      setVar('--mp-chrome-alpha', '0.94');
      setColor('rgb(' + title + ')');
      applyContrast(isLightTriplet(surface));
    } else {
      setVar('--mp-chrome-left', '15 17 21');
      setVar('--mp-chrome-right', '15 17 21');
      setVar('--mp-chrome-alpha', '0.55');
      setColor('rgb(255 255 255)');
      applyContrast(false);
    }
    /* 正常布局保留最小顶部安全区；沉浸模式只做透明覆盖，不挤封面顶部。 */
    var inset = mode === 'normal';
    if (root.classList.contains('mp-window-chrome-inset') !== inset) {
      root.classList.toggle('mp-window-chrome-inset', inset);
    }
    syncMaximise();
  }
  bar.syncChrome = syncChrome;

  var resizeCursor = null;
  function edgeAt(x, y) {
    var width = window.innerWidth;
    var height = window.innerHeight;
    var left = x <= RESIZE_BORDER;
    var right = x >= width - RESIZE_BORDER;
    var top = y <= RESIZE_BORDER;
    var bottom = y >= height - RESIZE_BORDER;
    if (top && left) return 'nw-resize';
    if (top && right) return 'ne-resize';
    if (bottom && left) return 'sw-resize';
    if (bottom && right) return 'se-resize';
    if (top) return 'n-resize';
    if (bottom) return 's-resize';
    if (left) return 'w-resize';
    if (right) return 'e-resize';
    return null;
  }

  function setResizeCursor(cursor) {
    if (cursor === resizeCursor) return;
    resizeCursor = cursor;
    if (cursor) {
      root.style.cursor = cursor;
    } else {
      root.style.cursor = '';
    }
  }

  window.addEventListener('mousemove', function (event) {
    if (runtimeHandlesResize()) return;
    setResizeCursor(edgeAt(event.clientX, event.clientY));
  }, true);
  window.addEventListener('mouseleave', function () {
    if (runtimeHandlesResize()) return;
    setResizeCursor(null);
  }, true);
  window.addEventListener('mousedown', function (event) {
    if (event.button !== 0 || runtimeHandlesResize()) return;
    var edge = edgeAt(event.clientX, event.clientY);
    if (!edge) return;
    event.preventDefault();
    event.stopPropagation();
    send('resize:' + edge);
  }, true);

  /* The real Wails runtime handles --wails-draggable itself; only the
     navigated room page needs the fixed drag message fallback. Drag is deferred
     to the first real movement (like Wails' deferDragToMouseMove), so a
     double-click on the bar never posts WM_NCLBUTTONDOWN and therefore cannot
     trigger a second, native maximise toggle. */
  var pendingDrag = false;
  var dragStartX = 0;
  var dragStartY = 0;

  function clearPendingDrag() {
    pendingDrag = false;
  }

  bar.addEventListener('mousedown', function (event) {
    if (event.button !== 0 || event.detail !== 1) return;
    if (event.target && event.target.closest &&
        event.target.closest('.mp-window-chrome-controls')) {
      return;
    }
    if (window.WailsInvoke) return;
    pendingDrag = true;
    dragStartX = event.clientX;
    dragStartY = event.clientY;
  });

  window.addEventListener('mousemove', function (event) {
    if (!pendingDrag) return;
    if ((event.buttons & 1) === 0) {
      pendingDrag = false;
      return;
    }
    var dx = event.clientX - dragStartX;
    var dy = event.clientY - dragStartY;
    if (dx * dx + dy * dy < 9) return;
    pendingDrag = false;
    send('drag');
  }, true);
  window.addEventListener('mouseup', clearPendingDrag, true);
  window.addEventListener('blur', clearPendingDrag);

  if (!window.WailsInvoke) {
    /* Double-click the background to expand/restore, like a normal window.
       Wails handles its own window interactions on the shell page, so this
       handler only exists where the runtime is absent and cannot double-toggle. */
    bar.addEventListener('dblclick', function (event) {
      if (event.button !== 0 || event.detail !== 2) return;
      if (event.target && event.target.closest &&
          event.target.closest('.mp-window-chrome-controls')) {
        return;
      }
      event.preventDefault();
      callWindowOp('WindowToggleMaximise', RAW_WINDOW_OPS.toggleMaximise);
      requestAnimationFrame(syncMaximise);
    });
  }

  var syncScheduled = false;
  function scheduleSync() {
    if (syncScheduled) return;
    syncScheduled = true;
    requestAnimationFrame(function () {
      syncScheduled = false;
      try { syncChrome(); } catch (error) {}
    });
  }

  /* syncChrome only writes to the bar itself; those records must not schedule
     another sync or the observer would keep the window in a permanent RAF
     loop. Page mutations (including Vue mounting children into an empty #app)
     still schedule exactly one frame. */
  function isChromeMutation(record) {
    var target = record.target;
    if (!target) return false;
    try {
      if (target === bar || bar.contains(target)) return true;
      if (target === style || style.contains(target)) return true;
    } catch (error) {}
    return false;
  }

  function onMutations(records) {
    var sawPageMutation = false;
    var sawAppMount = false;
    for (var index = 0; index < records.length; index++) {
      var record = records[index];
      if (isChromeMutation(record)) continue;
      // Progress bars, lyric ticks and queue rows do not affect the caption.
      var target = record.target;
      if (target !== root && target !== document.body && target.id !== 'app' &&
          !(target.matches && target.matches('#app > .h-screen, #app > .h-screen > div[class*="100dvh"], .console-stage'))) continue;
      sawPageMutation = true;
      if (record.type === 'childList' &&
          ((record.target && record.target.id === 'app') ||
           record.target === document.body)) {
        sawAppMount = true;
      }
    }
    if (!sawPageMutation) return;
    if (sawAppMount) {
      /* Apply the Vue mount/layout replacement immediately: the safe area
         must not depend on animation-frame scheduling, which can be throttled
         in background or headless windows. Our own writes are filtered from
         this observer, so this cannot schedule itself again. */
      try { syncChrome(); } catch (error) {}
      return;
    }
    scheduleSync();
  }

  document.body.insertBefore(bar, document.body.firstChild);
  syncChrome();

  try {
    /* Root class is written only on actual change, and is not observed: style
       and data-theme carry the scene/theme transitions we need to follow. */
    new MutationObserver(onMutations).observe(root, {
      attributes: true, attributeFilter: ['style', 'data-theme']
    });
    new MutationObserver(onMutations).observe(document.body, {
      attributes: true, attributeFilter: ['class'], subtree: true,
      childList: true
    });
  } catch (error) {}
  window.addEventListener('resize', function () {
    syncMaximise();
    scheduleSync();
  });
})();`
