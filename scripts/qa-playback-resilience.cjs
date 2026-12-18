// Isolated production room with synthetic lyrics/audio and two headless clients.
// Environment: MUSICPARTY_QA_JAR points to the assembled candidate server.jar.
const { chromium } = require('../.tools/qa/node_modules/playwright-core');
const { launchRoom, waitFor } = require('./qa-webui-room.cjs');
const assert = require('node:assert/strict');
const path = require('node:path');
const { execFileSync } = require('node:child_process');

function audioFixture() {
 return execFileSync(path.join(__dirname, '../launcher/bin/ffmpeg.exe'),
  ['-loglevel', 'error', '-f', 'lavfi', '-i', 'sine=frequency=440:sample_rate=44100', '-t', '90', '-b:a', '64k', '-f', 'mp3', 'pipe:1'],
  { windowsHide: true, maxBuffer: 2 << 20 });
}

function solidCover(rgb) {
 return execFileSync(path.join(__dirname, '../launcher/bin/ffmpeg.exe'),
  ['-loglevel', 'error', '-f', 'lavfi', '-i', `color=c=0x${rgb}:s=120x120`,
   '-frames:v', '1', '-threads', '1', '-c:v', 'png', '-f', 'image2pipe', 'pipe:1'],
  { windowsHide: true });
}

async function main() {
 const room = await launchRoom();
 let browser;
 try {
  browser = await chromium.launch({
   executablePath: process.env.MUSICPARTY_QA_CHROME,
   channel: process.env.MUSICPARTY_QA_CHROME ? undefined : 'chrome', headless: true,
   args: ['--autoplay-policy=no-user-gesture-required', '--mute-audio'],
  });
  const audio = audioFixture();
  const warmCover = solidCover('dc754a'), coolCover = solidCover('527ed7');
  let lyricAttempts = 0;
  const pages = [];
  for (const native of [true, false]) {
   const context = await browser.newContext({ viewport: { width: 1280, height: 820 } });
   await context.addInitScript(({ roomPassword, native }) => {
    localStorage.setItem('mp_username', native ? '测试甲' : '测试乙');
    localStorage.setItem('mp_room_password', roomPassword);
    localStorage.setItem('mp_tutorial_done_v1', 'true');
    if (native) {
     window.qaDesktopFrames = [];
     window.MusicPartyDesktopLyrics = frame => { window.qaDesktopFrames.push(frame); return true; };
    }
   }, { roomPassword: room.room, native });
   const page = await context.newPage();
   const pageErrors = [];
   page.on('pageerror', e => pageErrors.push(e.message));
   pages.push({ page, pageErrors });
   await page.route('https://qa-audio.example.invalid/**', route => {
    const request = /^bytes=(\d+)-(\d*)$/.exec(route.request().headers().range || '');
    if (!request) return route.fulfill({ contentType: 'audio/mpeg', headers: { 'Accept-Ranges': 'bytes' }, body: audio });
    const start = +request[1], end = request[2] ? Math.min(+request[2], audio.length - 1) : audio.length - 1;
    return route.fulfill({ status: 206, contentType: 'audio/mpeg',
     headers: { 'Accept-Ranges': 'bytes', 'Content-Range': `bytes ${start}-${end}/${audio.length}` },
     body: audio.subarray(start, end + 1) });
   });
   await page.route('https://p1.music.126.net/**', route => route.fulfill({
    contentType: 'image/png',
    headers: { 'Access-Control-Allow-Origin': '*' },
    body: route.request().url().includes('105.png') ? coolCover : warmCover,
   }));
   if (native) await page.route('**/api/music/lyrics/netease/101', route => {
    if (++lyricAttempts === 1) return route.fulfill({ status: 502, body: '{}' });
    return route.continue();
   });
   await page.goto(room.baseUrl, { waitUntil: 'domcontentloaded' });
   await page.getByRole('button', { name: '推门进入听歌房', exact: true }).click();
   await page.locator('.console-stage').waitFor();
   await page.getByRole('button', { name: /[1-9]\d* 人在线/ }).waitFor();
  }
  const a = pages[0].page, b = pages[1].page;
  const host = await room.newPeer('QA host', 'qa-lyrics-buffer-host');
  const play = async id => {
   const old = host.states.length;
   host.send('/app/enqueue', { platform: 'netease', musicId: id });
   if (id !== '101') {
    await host.state(s => s.queue?.some(q => q.music?.id === id), old);
    await room.api('/api/admin/player/action', { action: 'SKIP' });
   }
   await host.state(s => s.nowPlaying?.music.id === id && !s.isLoading, old);
  };
  const audioState = page => page.locator('audio').evaluate(el => ({ paused: el.paused, time: el.currentTime }));
  await play('101');
  await a.getByText('第一行', { exact: true }).waitFor();
  assert.equal(lyricAttempts, 2, 'one failed lyrics request should be retried');
  await a.locator('button[title="设置"]:visible').click();
  await a.getByRole('button', { name: '歌词', exact: true }).click();
  await a.getByRole('checkbox', { name: '在桌面置顶显示', exact: true }).check();
  await waitFor(() => a.evaluate(() => window.qaDesktopFrames.some(f => f.visible && f.text === 'First line' && f.translation === '第一行')), 'translated desktop frame');
  await waitFor(() => a.evaluate(() => window.qaDesktopFrames.some(f => f.tint && (f.tint >> 16) > (f.tint & 255))), 'warm cover reaches desktop lyrics');
  await a.getByRole('checkbox', { name: /锁定并让鼠标穿透/ }).check();
  await waitFor(() => a.evaluate(() => window.qaDesktopFrames.at(-1)?.locked), 'desktop click-through frame');
  await a.screenshot({path: path.join(__dirname, '../.tools/desktop-lyrics-settings.png'), animations: 'disabled'});
  await a.getByRole('checkbox', { name: '在桌面置顶显示', exact: true }).uncheck();
  await waitFor(() => a.evaluate(() => window.qaDesktopFrames.at(-1)?.visible === false), 'close desktop Lyrics');
  await a.getByRole('button', { name: '关闭设置', exact: true }).click();
  const desktopLyrics = a.getByRole('button', { name: '桌面歌词', exact: true });
  await desktopLyrics.click();
  await waitFor(() => a.evaluate(() => window.qaDesktopFrames.at(-1)?.visible === true), 'bottom bar enables native lyrics');
  await desktopLyrics.click();
  await waitFor(() => a.evaluate(() => window.qaDesktopFrames.at(-1)?.visible === false), 'bottom bar hides native lyrics');
  await a.locator('audio').evaluate(el => {
   Object.defineProperty(el, 'buffered', { configurable: true, value: { length: 0 } });
   el.dispatchEvent(new Event('waiting'));
  });
  await a.getByRole('button', { name: '本机等缓冲', exact: true }).click();
  await waitFor(async () => (await audioState(a)).paused, 'client A held');
  const initialB = (await audioState(b)).time;
  await waitFor(async () => (await audioState(b)).time > initialB + 1.5, 'client B keeps playing');
  assert.equal((await audioState(a)).paused, true);
  assert.equal(host.states.at(-1).isPaused, false);
  await a.getByRole('button', { name: '立即追上房间', exact: true }).waitFor();
  await a.locator('.room-position').waitFor();
  assert.match(await a.locator('.room-position').getAttribute('title'), /^房间 \d+:\d+$/);
  await a.locator('audio').evaluate(el => delete el.buffered);
  await waitFor(async () => !(await audioState(a)).paused, 'A resumes when live range is buffered');
  await waitFor(async () => Math.abs((await audioState(a)).time - (await audioState(b)).time) < 1.2, 'A catches up')
   .catch(async error => {
    const events = await a.evaluate(() => JSON.parse(localStorage.getItem('mp.audioDiagnostics.v1') || '[]')
     .filter(e => ['local-hold','local-catch-up','sync-correction','seeked'].includes(e.event)).slice(-6));
    throw new Error(error.message + ': ' + JSON.stringify({a: await audioState(a), b: await audioState(b), events}));
   });
  // Force an ineffective seek with the real AudioEngine running. The old
  // synchronizer attempted it every 200 ms and kept breaking audible playback.
  await a.locator('audio').evaluate(el => {
   const descriptor = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, 'currentTime');
   window.qaFailedSeeks = 0;
   Object.defineProperty(el, 'currentTime', {
    configurable: true,
    get: () => descriptor.get.call(el) + 6,
    set: () => { window.qaFailedSeeks++; },
   });
   window.dispatchEvent(new Event('blur'));
  });
  await waitFor(() => a.evaluate(() => window.qaFailedSeeks >= 1), 'first automatic drift correction');
  await new Promise(resolve => setTimeout(resolve, 900));
  assert.equal(await a.evaluate(() => window.qaFailedSeeks), 1, 'ineffective seek must not be spammed');
  const trace = await a.evaluate(() => JSON.parse(localStorage.getItem('mp.audioDiagnostics.v1')));
  assert(trace.some(e => e.event === 'focus-lost' && e.rateMilli === 1000));
  assert(trace.some(e => e.event === 'sync-correction'));
  await a.locator('audio').evaluate(el => delete el.currentTime);

  let failed = 0, allowed = false;
  await a.route('**/api/music/lyrics/netease/105', route => {
   if (allowed) return route.continue();
   failed++;
   return route.fulfill({ status: 502, body: '{}' });
  });
  await a.locator('button[title="设置"]:visible').click();
  await a.getByRole('button', { name: '歌词', exact: true }).click();
  await a.getByRole('checkbox', { name: '在桌面置顶显示', exact: true }).check();
  await a.getByRole('button', { name: '播放与同步', exact: true }).click();
  await a.getByRole('checkbox', { name: '后台暂停画面更新', exact: true }).check();
  await a.getByRole('button', { name: '关闭设置', exact: true }).click();
  await a.evaluate(() => {
   Object.defineProperty(document, 'visibilityState', {configurable:true,get:()=>'hidden'});
   Object.defineProperty(document, 'hidden', {configurable:true,get:()=>true});
   window.qaNewCoverFrame = window.qaDesktopFrames.length;
   document.dispatchEvent(new Event('visibilitychange'));
  });
  await a.locator('.console-stage').waitFor({state:'detached'});
  await play('105');
  await waitFor(() => a.evaluate(() => window.qaDesktopFrames.slice(window.qaNewCoverFrame)
   .some(f => f.visible && f.tint && (f.tint & 255) > (f.tint >> 16))), 'cool cover after switching tracks with stage suspended');
  await a.evaluate(() => {
   delete document.visibilityState;
   delete document.hidden;
   document.dispatchEvent(new Event('visibilitychange'));
  });
  const retry = a.getByRole('button', { name: /重试歌词/ });
  await retry.waitFor();
  assert.equal(failed, 3);
  allowed = true;
  await retry.click();
  await a.getByText('Original only', { exact: true }).waitFor();
  for (const { pageErrors } of pages) assert.deepEqual(pageErrors, []);
  console.log('PASS lyric retry, native frames with two cover colors including suspended stage, lock/hide, local buffer and bounded seeks');
 } finally {
  if (browser) await browser.close();
  await room.close();
 }
}

main().catch(error => { console.error(error.message); process.exitCode = 1; });
