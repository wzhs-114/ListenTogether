// Two independent headless Chrome processes, a loopback room and a gated HTTP Range server.
// Same dependencies and MUSICPARTY_QA_JAR as qa-playback-resilience.cjs.
const assert = require('node:assert/strict');
const http = require('node:http');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const { setTimeout: sleep } = require('node:timers/promises');
const { chromium } = require('../.tools/qa/node_modules/playwright-core');
const { launchRoom, waitFor } = require('./qa-webui-room.cjs');

async function mediaServer() {
  const audio = execFileSync(path.join(__dirname, '../launcher/bin/ffmpeg.exe'), [
    '-loglevel', 'error', '-f', 'lavfi', '-i', 'sine=frequency=440:sample_rate=44100',
    '-t', '120', '-f', 'wav', 'pipe:1',
  ], { windowsHide: true, maxBuffer: 12 << 20 });
  // ffmpeg cannot backfill the length of a non-seekable WAV pipe.
  const data = audio.indexOf('data');
  assert(data >= 36, 'expected PCM data chunk');
  audio.writeUInt32LE(audio.length - 8, 4);
  audio.writeUInt32LE(audio.length - data - 8, data + 4);
  const gates = new Map();
  const server = http.createServer((req, res) => {
    const range = /^bytes=(\d+)-(\d*)$/.exec(req.headers.range || '');
    const start = range ? Number(range[1]) : 0;
    const end = Math.min(Number(range?.[2] || audio.length - 1), audio.length - 1);
    if (start > end) return res.writeHead(416).end();
    res.setHeader('Content-Type', 'audio/wav');
    res.setHeader('Cache-Control', 'no-store');
    res.setHeader('Accept-Ranges', 'bytes');
    res.setHeader('Content-Length', end - start + 1);
    if (range) res.setHeader('Content-Range', 'bytes ' + start + '-' + end + '/' + audio.length);
    res.writeHead(range ? 206 : 200);
    const gate = gates.get(req.url);
    if (!gate) return res.end(audio.subarray(start, end + 1));
    const split = Math.max(start, Math.min(gate.bytes, end + 1));
    if (split > start) res.write(audio.subarray(start, split));
    gate.requests++;
    gate.pending.add(() => { if (!res.destroyed) res.end(audio.subarray(split, end + 1)); });
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  return {
    url: 'http://127.0.0.1:' + server.address().port,
    hold(id, bytes = 0) {
      const key = '/A/' + id + '.wav';
      const gate = { bytes, requests: 0, pending: new Set() };
      gates.set(key, gate);
      return { gate, release() {
        gates.delete(key);
        gate.pending.forEach(finish => finish());
      } };
    },
    close() { server.close(); server.closeAllConnections(); },
  };
}

async function client(browser, name, room, media, errors) {
  const page = await browser.newPage({ viewport: { width: 1280, height: 820 } });
  page.on('pageerror', e => errors.push(e.message));
  await page.addInitScript(({ name, password }) => {
    localStorage.setItem('mp_username', name);
    localStorage.setItem('mp_room_password', password);
    localStorage.setItem('mp_tutorial_done_v1', 'true');
    window.qaEvents = [];
    const players = new Set();
    window.qaOverlaps = 0;
    for (const type of ['playing', 'seeking', 'waiting', 'pause', 'loadstart']) {
      document.addEventListener(type, e => {
        if (!(e.target instanceof HTMLAudioElement)) return;
        if (type === 'playing') {
          players.add(e.target);
          if ([...players].filter(el => !el.paused && !el.ended).length > 1) window.qaOverlaps++;
        }
        window.qaEvents.push([type, e.target.currentSrc.split('/').pop(), Math.round(e.target.currentTime * 1000)]);
      }, true);
    }
    window.WebSocket = new Proxy(WebSocket, { construct(target, args) {
      const socket = new target(...args);
      if (new URL(args[0]).pathname === '/ws') {
        window.qaSocket = socket;
        socket.addEventListener('message', e => {
          const revision = /"seekRevision":(\d+)/.exec(e.data);
          if (revision) window.qaRevision = Number(revision[1]);
        });
      }
      return socket;
    } });
  }, { name, password: room.room });
  await page.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.hostname === '127.0.0.1') return route.continue();
    if (url.hostname === 'qa-audio.example.invalid') {
      return route.fulfill({ status: 302, headers: { location: media.url + '/' + name + url.pathname } });
    }
    return route.abort();
  });
  await page.goto(room.baseUrl, { waitUntil: 'domcontentloaded' });
  await page.getByRole('button', { name: '推门进入听歌房', exact: true }).click();
  await page.locator('.console-stage').waitFor();
  await page.getByRole('button', { name: /[1-9]\d* 人在线/ }).waitFor();
  return page;
}

const read = page => page.locator('audio').evaluate(el => ({
  id: el.currentSrc.split('/').pop(), ms: Math.round(el.currentTime * 1000),
  paused: el.paused, ready: el.readyState, at: Date.now(),
}));

async function main() {
  const media = await mediaServer();
  const browsers = [], errors = [];
  let room;
  try {
    let deferUrl = false, releaseUrl;
    room = await launchRoom({ fixture(url, res) {
      if (!deferUrl || url.pathname !== '/song/url/v1' || url.searchParams.get('id') !== '104') return false;
      deferUrl = false;
      releaseUrl = () => {
        assert(!res.destroyed, 'old provider request must still be live');
        res.setHeader('Content-Type', 'application/json');
        res.end(JSON.stringify({ data: [{ url: 'https://qa-audio.example.invalid/104.wav' }] }));
      };
      return true;
    } });
    for (let i = 0; i < 2; i++) {
      browsers.push(await chromium.launch({
        executablePath: process.env.MUSICPARTY_QA_CHROME,
        channel: process.env.MUSICPARTY_QA_CHROME ? undefined : 'chrome', headless: true,
        args: ['--autoplay-policy=no-user-gesture-required', '--mute-audio'],
      }));
    }
    const pages = await Promise.all(browsers.map((browser, i) =>
      client(browser, i ? 'B' : 'A', room, media, errors)));
    const [a, b] = pages;
    console.log('Chrome', browsers[0].version(), 'A/B [source, ms, paused, readyState]');
    const host = await room.newPeer('QA observer', 'qa-sync-observer');
    const start = Date.now();
    const failures = [];
    const check = (pass, message) => { if (!pass) failures.push(message); };
    const sample = async label => {
      const pair = await Promise.all(pages.map(read));
      if (label) console.log(Date.now() - start, label, ...pair.map(s => [s.id, s.ms, s.paused, s.ready]));
      return pair;
    };
    let nextControl = 0;
    async function action(action, extra = {}) {
      // PAUSE and SKIP share the room's one-second control cooldown.
      if (action !== 'SEEK') await sleep(Math.max(0, nextControl - Date.now()));
      const from = host.states.length;
      assert.equal((await room.api('/api/admin/player/action', { action, ...extra })).status, 200);
      if (action !== 'SEEK') nextControl = Date.now() + 1050;
      return from;
    }
    const enqueue = id => host.send('/app/enqueue', { platform: 'netease', musicId: id });
    enqueue('101');
    const track = await host.state(s => s.nowPlaying?.music.id === '101' && !s.isLoading);
    await waitFor(async () => (await sample()).every(s => s.ms > 700 && !s.paused), 'initial audio');
    await Promise.all(pages.map(p => p.evaluate(() => { window.qaEvents = []; })));
    const [before] = await sample('before small seek');
    const target = before.ms + 900;
    const from = await action('SEEK', { positionMs: target, playbackId: track.playbackId });
    await host.state(s => s.seekRevision > track.seekRevision, from);
    const sent = Date.now();
    await sleep(600);
    const after = await sample('playing seek');
    const receipts = await Promise.all(pages.map(p => p.evaluate(() =>
      [window.qaRevision, window.qaEvents.filter(e => e[0] === 'seeking').length])));
    console.log('seek [revision, events]', receipts);
    check(receipts.every(([revision, count]) => revision === track.seekRevision + 1 && count === 1),
      'one media seek for each accepted revision');
    check(after.every(s => Math.abs(s.ms - target - (s.at - sent)) < 300),
      'both playing clients must apply a sub-threshold seek');
    const queue = async id => {
      const index = host.states.length;
      enqueue(id);
      await waitFor(async () => {
        host.send('/app/player/resync');
        return host.states.slice(index).some(s => s.queue?.some(q => q.music.id === id));
      }, 'queued ' + id);
    };
    const next = async id => {
      await queue(id);
      const index = await action('SKIP');
      return host.state(s => s.nowPlaying?.music.id === id && !s.isLoading, index);
    };
    const toggle = async paused => host.state(s => s.isPaused === paused, await action('PAUSE'));
    const seek = async ms => {
      const current = host.states.at(-1);
      const index = await action('SEEK', { playbackId: current.playbackId, positionMs: ms });
      await host.state(s => s.seekRevision > current.seekRevision, index);
    };
    const aligned = async id => {
      const [x, y] = await sample();
      return [x, y].every(s => s.id === id + '.wav' && !s.paused && s.ready >= 3)
        && Math.abs(x.ms - y.ms) < 450;
    };
    // Feed about four seconds of 44.1 kHz mono PCM to A only, then stop writing.
    const starve = async id => {
      const stream = media.hold(id, 354000);
      await next(id);
      await waitFor(async () => {
        const x = await read(a);
        return x.id === id + '.wav' && x.ms > 1000 && x.ready <= 2;
      }, 'played, then ran out of data on ' + id);
      await sample('starved');
      return stream;
    };

    const hold = await starve('102');
    const stalled = await sample();
    await a.getByRole('button', { name: '本机等缓冲', exact: true }).click();
    await sleep(1650);
    const held = await sample('local hold');
    assert(held[0].paused && !held[1].paused && held[1].ms - stalled[1].ms > 1300);
    assert.equal(host.states.at(-1).isPaused, false);
    await toggle(true);
    // Real pointer drag on B while A waits for local data.
    assert.equal((await room.api('/api/admin/lock', { type: 'SEEK', locked: false })).status, 200);
    const slider = b.getByRole('slider', { name: '播放进度', exact: true });
    await waitFor(() => slider.isEnabled(), 'unlocked member slider');
    const box = await slider.boundingBox();
    const previous = host.states.at(-1).seekRevision;
    const dragFrom = host.states.length;
    await b.mouse.move(box.x + box.width * 0.1, box.y + box.height / 2);
    await b.mouse.down();
    await b.mouse.move(box.x + box.width * 0.35, box.y + box.height / 2, { steps: 8 });
    await b.mouse.up();
    const dragged = await host.state(s => s.seekRevision > previous, dragFrom);
    const position = dragged.nowPlaying.currentPosition;
    assert(dragged.isPaused && Math.abs(position - 42000) < 200);
    await sleep(450);
    const paused = await sample('paused seek while held');
    assert.equal(host.states.at(-1).seekRevision, previous + 1);
    check(paused.every(s => s.paused && Math.abs(s.ms - position) < 150), 'paused seek on both media elements');
    hold.release();
    await sleep(500);
    assert((await sample('data returned during pause')).every(s => s.paused));
    await toggle(false);
    await waitFor(() => aligned('102'), 'hold released at live position');
    await sample('hold recovered');
    // The lagging browser loses its socket before two consecutive skips.
    // Release both the old media stream and the old provider response out of order.
    const old = await starve('103');
    await a.getByRole('button', { name: '本机等缓冲', exact: true }).click();
    await queue('104');
    await queue('105');
    await sleep(1600);
    await a.evaluate(() => {
      window.qaAudio = document.querySelector('audio');
      window.qaEvents = [];
      Object.defineProperty(document, 'hidden', { configurable: true, value: true });
      Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' });
      document.dispatchEvent(new Event('visibilitychange'));
      window.qaPrevious = window.qaSocket;
      window.qaSocket.close();
    });
    await a.locator('.console-stage').waitFor({ state: 'detached' });
    await waitFor(() => a.evaluate(() => window.qaPrevious.readyState === WebSocket.CLOSED), 'socket closed');
    deferUrl = true;
    const loading = await action('SKIP');
    await host.state(s => s.isLoading && !s.nowPlaying && !s.playbackId, loading);
    await waitFor(() => releaseUrl, '104 provider request');
    old.release();
    await sleep(550);
    const gap = await sample('old bytes returned during loading');
    check(gap[1].paused, 'B must stop the invalidated track while loading');
    check(gap[0].paused, 'A must not resume the old track offline');
    const late = media.hold('105');
    const index = await action('SKIP');
    const current = await host.state(s => s.nowPlaying?.music.id === '105' && !s.isLoading, index);
    await seek(5500);
    releaseUrl();
    await waitFor(() => a.evaluate(() => window.qaSocket !== window.qaPrevious &&
      window.qaSocket.readyState === WebSocket.OPEN), 'new socket');
    await waitFor(() => late.gate.requests > 0, 'A requests latest source');
    await sample('reconnected in background');
    late.release();
    await sleep(700);
    const rejoined = await sample('latest data in background');
    check(rejoined.every(s => s.id === '105.wav' && !s.paused) &&
      Math.abs(rejoined[0].ms - rejoined[1].ms) < 450, 'background rejoin at live head');
    await a.evaluate(() => {
      delete document.hidden;
      delete document.visibilityState;
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await a.locator('.console-stage').waitFor();
    const events = await a.evaluate(() => window.qaEvents);
    console.log('A since disconnect', events);
    const plays = events.filter(e => e[0] === 'playing');
    check(plays.length && plays.every(e => e[1] === '105.wav' && e[2] >= 5500),
      'no stale audio or restart at zero after hold');
    assert(await a.evaluate(() => document.querySelector('audio') === window.qaAudio));
    assert(!host.states.slice(loading).some(s => s.nowPlaying?.music.id === '104'));
    assert.equal(host.states.at(-1).playbackId, current.playbackId);
    await waitFor(() => aligned('105'), 'foreground realignment');
    await sample('foreground aligned');
    const brief = await starve('106');
    await sleep(1550);
    brief.release();
    await sleep(1100);
    await sample('natural refill');
    check(await aligned('106'), 'natural refill catches up below drift threshold');

    const long = await starve('107');
    const retries = () => a.evaluate(() => JSON.parse(localStorage.getItem('mp.audioDiagnostics.v1'))
      .filter(e => e.event === 'retry').length);
    await waitFor(async () => await retries() > 0, 'watchdog reload', 13000);
    await waitFor(() => long.gate.requests >= 2, 'reloaded stream');
    await sample('automatic retry');
    long.release();
    await waitFor(() => aligned('107'), 'automatic recovery');
    await sleep(2100);
    await sample('after verification');
    assert(await aligned('107'));
    assert.equal(await retries(), 1);
    assert(await a.evaluate(() => JSON.parse(localStorage.getItem('mp.audioDiagnostics.v1'))
      .some(e => e.event === 'success')), 'watchdog verified sustained playback');

    // Lose the control connection before metadata. Let the newest of two
    // seeks win, including a small adjustment received after reconnect.
    const slow = media.hold('108');
    await next('108');
    await waitFor(() => slow.gate.requests > 0, '108 pending');
    await a.evaluate(() => { window.qaPrevious = window.qaSocket; window.qaSocket.close(); });
    await waitFor(() => a.evaluate(() => window.qaPrevious.readyState === WebSocket.CLOSED), 'socket closed again');
    await toggle(true);
    await seek(26000);
    const revision = host.states.at(-1).seekRevision;
    await waitFor(() => a.evaluate(r => window.qaRevision === r, revision), 'paused snapshot after reconnect');
    await seek(26600);
    await waitFor(() => a.evaluate(r => window.qaRevision === r, revision + 1), 'latest seek before metadata');
    slow.release();
    await sleep(800);
    const latest = await sample('reconnected paused before metadata');
    assert(latest.every(s => s.id === '108.wav' && s.paused && Math.abs(s.ms - 26600) < 100));
    assert(!await a.evaluate(() => window.qaEvents.some(e => e[0] === 'playing' && e[1] === '108.wav')));
    await toggle(false);
    await waitFor(() => aligned('108'), 'resume paused rejoin');
    await sleep(700);
    assert((await sample('resumed')).every(s => s.ms > 27100));
    for (const page of pages) {
      assert.equal(await page.evaluate(() => window.qaOverlaps), 0, 'no concurrent audio elements');
      assert(!await page.evaluate(() => window.qaEvents.some(e => e[1] === '104.wav')), 'no late source');
    }
    assert.deepEqual(errors, []);
    assert.deepEqual(failures, []);
    console.log('PASS dual playback, real starvation, drag, late source, recovery and two reconnects');
  } finally {
    await Promise.all(browsers.map(browser => browser.close()));
    media.close();
    if (room) await room.close();
  }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
