// Uses isolated headless browser contexts and a synthetic room only.
// Setup: npm install --prefix .tools/qa playwright-core ws
const {chromium}=require('../.tools/qa/node_modules/playwright-core');
const {launchRoom,waitFor}=require('./qa-webui-room.cjs');
const assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path');
const {pathToFileURL}=require('node:url');
const root=path.resolve(__dirname,'..');const sleep=ms=>new Promise(r=>setTimeout(r,ms));
let browser,env,vite,entryUrl;const out=path.join(root,'.tools/real-browser-review');fs.mkdirSync(out,{recursive:true});
function silentWav(){const frames=120*8000,b=Buffer.alloc(44+frames*2);b.write('RIFF');b.writeUInt32LE(b.length-8,4);b.write('WAVEfmt ',8);b.writeUInt32LE(16,16);b.writeUInt16LE(1,20);b.writeUInt16LE(1,22);b.writeUInt32LE(8000,24);b.writeUInt32LE(16000,28);b.writeUInt16LE(2,32);b.writeUInt16LE(16,34);b.write('data',36);b.writeUInt32LE(frames*2,40);return b;}
// Go tests cover stamping the bundled HTML. Exercise the same document contract
// here, keeping the page address and initialized room identical in all cases.
async function verifyRoomEntrances(){
 const page=await browser.newPage();
 try {
  for (const [entry,title] of [['local','进入我的听歌房'],['remote','受邀加入朋友的听歌房'],['direct','进入听歌房']]) {
   await page.route(entryUrl,async route=>{
    const response=await route.fetch();
    const body=(await response.text()).replace('data-room-entry="direct"',`data-room-entry="${entry}"`);
    await route.fulfill({response,body});
   },{times:1});
   await page.goto(entryUrl);
   await page.getByRole('button',{name:'推门进入听歌房',exact:true}).waitFor();
   assert.equal(await page.locator('#entry-title').innerText(),title);
   assert.equal(await page.locator('form').getByText(/登录凭证不发给房主/).count(),entry==='remote'?1:0);
   assert.equal(await page.locator('form').getByText(/远程邀请已就绪/).count(),entry==='local'?1:0);
  }
  console.log('PASS host, invitation and direct entry render distinct copy for the same room');
 } finally {await page.close();}
}
async function openClient(name,colorScheme,{locked=false}={}){
 const c=await browser.newContext({viewport:{width:1366,height:768},colorScheme});
 await c.addInitScript(({name,room,locked})=>{
  localStorage.setItem('mp_username',locked ? '原来的房间称呼' : name);
  if(!locked) localStorage.setItem('mp_room_password',room);
  localStorage.setItem('mp_auto_lite_mode','false');
 },{name,room:env.room,locked});
 await c.addInitScript(()=>{
  window.WebSocket=new Proxy(window.WebSocket,{construct(target,args){
   const socket=new target(...args);
   if(new URL(args[0]).pathname==='/ws') window.qaRoomSocket=socket;
   return socket;
  }});
 });
 const p=await c.newPage();p.on('pageerror',e=>{console.error('PAGE ERROR',e.message)});
 await p.route('https://qa-audio.example.invalid/**',route=>{const wav=silentWav();const range=route.request().headers()['range'];if(range){const m=/bytes=(\d+)-(\d*)/.exec(range);const start=Number(m[1]),end=m[2]?Math.min(Number(m[2]),wav.length-1):wav.length-1;return route.fulfill({status:206,contentType:'audio/wav',headers:{'Accept-Ranges':'bytes','Content-Range':`bytes ${start}-${end}/${wav.length}`},body:wav.subarray(start,end+1)})}return route.fulfill({contentType:'audio/wav',headers:{'Accept-Ranges':'bytes'},body:wav})});
 await p.route('https://p1.music.126.net/qa-cover-*.png',route=>route.fulfill({contentType:'image/png',headers:{'Access-Control-Allow-Origin':'*'},body:Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLbtAAAAABJRU5ErkJggg==','base64')}));
 const roomRequests=[];
 p.on('request',req=>{const pathname=new URL(req.url()).pathname;if(pathname.startsWith('/api/')&&!pathname.startsWith('/api/auth/'))roomRequests.push(pathname);});
 await p.goto(entryUrl,{waitUntil:'networkidle'});
 const enter=p.getByRole('button',{name:'推门进入听歌房',exact:true});
 await enter.waitFor();
 const password=p.getByLabel('房间访问密码',{exact:true});
 assert.equal(await password.count(),locked ? 1 : 0,'only a locked entrance asks for a password');
 const nickname=p.getByLabel('你在房间里的称呼',{exact:true});
 assert.equal(await nickname.inputValue(),locked ? '原来的房间称呼' : name);
 if(locked){
  await password.fill('wrong-qa-password');
  await enter.click();
  await p.getByText('房间访问密码不正确，请重试。',{exact:true}).waitFor();
  assert.equal(await p.locator('.console-stage').count(),0);
  assert.equal(await p.evaluate(()=>Boolean(window.qaRoomSocket)),false);
  assert.deepEqual(roomRequests,[],'no room APIs requested before unlock');
  await password.fill(env.room);
  await nickname.fill(name);
 }
 await enter.click();
 await p.locator('.console-stage').waitFor();
 await p.getByRole('button',{name:/[1-9]\d* 人在线/}).waitFor();
 await waitFor(()=>p.evaluate(expected=>localStorage.getItem('mp_username')===expected,name),'confirmed entry name');
 await p.getByRole('button',{name:/[1-9]\d* 人在线/}).click();
 await p.getByRole('heading',{name:'在线成员',exact:true}).waitFor();
 assert.equal(await p.getByLabel('修改我的房间称呼').inputValue(),name);
 await p.getByRole('button',{name:'关闭列表',exact:true}).click();
 assert.equal((await p.locator('.room-header').boundingBox()).height,48);
 assert.equal((await p.locator('.player-standard').boundingBox()).height,64);
 return {context:c,page:p};
}
async function verifyBackgroundPlayback(normal, immersive, observer) {
 for (const {page} of [normal, immersive]) {
  await page.locator('button[title="设置"]:visible').click();
  await page.getByRole('checkbox',{name:/后台暂停画面更新/}).check();
  await page.getByRole('button',{name:'关闭设置',exact:true}).click();
 }
 const position = page => page.locator('audio').evaluate(el=>el.currentTime);
 const progress = page => page.locator('[role="slider"][aria-label="播放进度"]').getAttribute('aria-valuenow');
 async function setHidden(page, hidden) {
  // Inject the visibility signal; keep Chrome running so the media clock is observable.
  await page.evaluate(value=>{
   Object.defineProperty(document,'hidden',{configurable:true,get:()=>value});
   Object.defineProperty(document,'visibilityState',{configurable:true,get:()=>value?'hidden':'visible'});
   document.dispatchEvent(new Event('visibilitychange'));
  },hidden);
 }

 const b=immersive.page;
 await waitFor(async()=>!(await b.locator('audio').evaluate(el=>el.paused)),'playing before background');
 await b.evaluate(()=>{window.qaBackgroundAudio=document.querySelector('audio');});
 const start=await position(b);
 await setHidden(b,true);
 await b.locator('.console-stage').waitFor({state:'detached'});
 const frozen=await progress(b);
 await waitFor(async()=>await position(b)>start+1,'background audio clock advancing');
 assert.equal(await progress(b),frozen,'background display progress frozen');

 const pausedAt=observer.states.length;
 await env.api('/api/admin/player/action',{action:'PAUSE'});
 const paused=await observer.state(s=>s.isPaused,pausedAt);
 await waitFor(()=>b.locator('audio').evaluate(el=>el.paused),'background follows pause');
 await env.api('/api/admin/player/action',{action:'SEEK',playbackId:paused.playbackId,positionMs:22500});
 await waitFor(async()=>Math.abs(await position(b)-22.5)<0.15,'background follows paused seek');
 await b.evaluate(()=>{window.qaPreviousSocket=window.qaRoomSocket;window.qaRoomSocket.close();});
 await waitFor(()=>b.evaluate(()=>window.qaRoomSocket!==window.qaPreviousSocket&&window.qaRoomSocket?.readyState===WebSocket.OPEN),'background reconnects');

 observer.send('/app/enqueue',{platform:'netease',musicId:'102'});
 await sleep(1200);
 const switchedAt=observer.states.length;
 await env.api('/api/admin/player/action',{action:'SKIP'});
 await observer.state(s=>s.nowPlaying?.music.id==='102'&&!s.isLoading,switchedAt);
 await waitFor(()=>b.locator('audio').evaluate(el=>el.currentSrc.endsWith('/102.wav')),'background changes audio source');
 assert.equal(await b.locator('audio').evaluate(el=>el===window.qaBackgroundAudio),true,'same media element throughout');
 await setHidden(b,false);
 await b.locator('.immersive-root .console-stage').waitFor();
 await b.getByText('第一行',{exact:true}).waitFor();
 assert.equal(await b.evaluate(()=>localStorage.getItem('mp_immersive')),'true');

 const a=normal.page;
 await setHidden(a,true);
 await a.locator('.console-stage').waitFor({state:'detached'});
 await setHidden(a,false);
 await a.locator('.console-stage').waitFor();
 assert.equal(await a.locator('.immersive-root').count(),0);
 await a.getByRole('button',{name:'精简模式',exact:true}).click();
 await a.getByRole('button',{name:'退出精简模式'}).waitFor();
 assert.equal(await a.evaluate(()=>document.getAnimations().filter(a=>a.effect.getTiming().iterations===Infinity).length),0);
 const litePreference=a.getByRole('checkbox',{name:'后台暂停画面更新'});
 await litePreference.press('Space');
 assert.equal(await litePreference.isChecked(),false);
 await setHidden(a,true);
 await a.getByRole('button',{name:'退出精简模式'}).waitFor();
 await setHidden(a,false);
 await litePreference.press('Space');
 assert.equal(await litePreference.isChecked(),true);
 await sleep(1100);
 await a.screenshot({path:path.join(out,'static-lite.png'),fullPage:true,animations:'disabled'});
 await setHidden(a,true);
 await a.getByRole('button',{name:'退出精简模式'}).waitFor({state:'hidden'});
 await setHidden(a,false);
 await a.getByRole('button',{name:'退出精简模式'}).click();
 console.log('PASS background follows pause/seek/reconnect/skip without replacing audio; restores display mode and respects opt-out');
}

// --presence: simulate a host tunnel drop without changing Windows networking.
async function verifyPresence(host, friend, peer) {
 const page = host.page, button = page.locator('#tutorial-rename-mobile');
 const drawer = page.getByRole('dialog', {name:'在线成员'});
 const audio = p => p.locator('audio').evaluate(el => Math.round(el.currentTime * 1000));
 const state = async (label, pending) => {
  await waitFor(async () => (await button.innerText()).includes(label), label);
  await waitFor(async () => await drawer.locator('li').count() === 3 &&
   await drawer.getByText('正在重连', {exact:true}).count() === pending, 'member badges');
  assert.deepEqual(await drawer.locator('li span[title]').evaluateAll(nodes=>nodes.map(n=>n.title)), order);
  const times = await Promise.all([audio(page), audio(friend.page)]);
  console.log('presence', Date.now()-start, 'ms', label, 'audio ms', times);
  return times;
 };
 await waitFor(async () => (await button.innerText()).includes('3 人在线'), 'initial roster');
 await button.click();
 await drawer.waitFor();
 const order = await drawer.locator('li span[title]').evaluateAll(nodes=>nodes.map(n=>n.title));
 assert.deepEqual([...order].sort(), ['浏览器乙', 'QA-Observer'].sort());
 await page.evaluate(() => {
  window.qaNotices = [];
  window.qaRoomSocket.addEventListener('message', e => {
   if (/USER_(JOIN|LEAVE)|加入了派对|离开了派对/.test(e.data)) window.qaNotices.push(e.data);
  });
 });
 await waitFor(async () => (await audio(friend.page)) > 3500, 'both clients playing');
 const start = Date.now();
 const initial = await state('3 人在线', 0);
 await friend.context.setOffline(true);
 await friend.page.evaluate(() => window.qaRoomSocket.close());
 peer.close();
 await state('2 人正在重连', 2);
 fs.mkdirSync(path.join(env.runDir, 'bin'), {recursive:true});
 fs.writeFileSync(path.join(env.runDir, 'bin', 'remote-interrupted'), '1\n');
 const shot = (p, name) => p.screenshot({path:path.join(env.runDir,name+'.png'), animations:'disabled'});
 await shot(page, 'members');
 await page.getByRole('button',{name:'关闭列表'}).click();
 await shot(page, 'header');
 for (const width of [320,375,400,640]) {
  await page.setViewportSize({width,height:760});
  const right = await page.locator('.room-header button:visible').last().boundingBox();
  const brand = await page.locator('.room-header img:visible,.room-wordmark:visible,.room-brand-badge:visible').last().boundingBox();
  if (width >= 375) assert.ok(await page.locator('.room-wordmark').isVisible(), 'room name fits');
  assert.ok(right && right.x + right.width <= width, 'mobile header must fit');
  assert.ok(brand && brand.x + brand.width < (await button.boundingBox()).x, 'brand must clear member button');
  await shot(page, 'mobile-'+width);
 }
 await page.setViewportSize({width:1366,height:768});
 await page.locator('#tutorial-immersive').click();
 await page.getByRole('button',{name:'在线成员，2 人正在重连'}).click();
 await drawer.waitFor();
 await shot(page, 'immersive');
 await page.getByRole('button',{name:'关闭列表'}).click();
 await page.locator('#tutorial-immersive-exit').click();
 await button.click();
 await sleep(Math.max(0, start+19000-Date.now()));
 await state('2 人正在重连', 2);
 const returned = await env.newPeer(peer.name,peer.token);
 await state('1 人正在重连', 1);
 await sleep(Math.max(0, start+43000-Date.now()));
 const during = await state('1 人正在重连', 1);
 assert.ok(during.every((time,i) => time-initial[i] > 39000), 'buffered audio continues');
 await friend.context.setOffline(false);
 const recovered = await state('3 人在线', 0);
 assert.ok(Math.abs(recovered[0]-recovered[1]) < 1500, 'audio alignment');
 assert.equal(await page.evaluate(()=>window.qaNotices.length), 0, 'no false joins/leaves in events or chat');
 await shot(page, 'recovered');
 const left = Date.now();
 returned.close();
 await state('1 人正在重连', 1);
 await waitFor(async()=>await drawer.locator('li').count() === 2, 'confirmed departure');
 await waitFor(()=>page.evaluate(()=>window.qaNotices.some(s=>s.includes('离开了派对'))), 'chat leave');
 const elapsed = Date.now()-left;
 assert.ok(elapsed >= 9900 && elapsed < 15000, 'ordinary exit grace');
 assert.equal(await page.evaluate(()=>window.qaNotices.filter(s=>s.includes('USER_LEAVE')).length), 1);
 console.log('PASS no presence churn, ordinary leave after', elapsed, 'ms, screenshots:',env.runDir);
}

async function main(){
 env=await launchRoom();entryUrl=env.baseUrl+'/';
 if(!process.env.MUSICPARTY_QA_PRODUCTION){process.chdir(path.join(root,'music-party-web'));const {createServer}=await import(pathToFileURL(path.join(root,'music-party-web/node_modules/vite/dist/node/index.js')));
 const proxy=Object.fromEntries(['/api','/ws','/proxy','/media'].map(p=>[p,{target:env.baseUrl,changeOrigin:true,ws:p==='/ws'}]));
 vite=await createServer({root:path.join(root,'music-party-web'),configFile:path.join(root,'music-party-web/vite.config.js'),server:{host:'127.0.0.1',port:18782,strictPort:true,proxy,watch:{usePolling:true}}});await vite.listen();entryUrl='http://127.0.0.1:18782/';}
 browser=await chromium.launch({executablePath: process.env.MUSICPARTY_QA_CHROME,
  channel: process.env.MUSICPARTY_QA_CHROME ? undefined : 'chrome',headless:true,args:['--autoplay-policy=no-user-gesture-required']});
 const presence = process.argv.includes('--presence');
 await verifyRoomEntrances();
 const a=await openClient('浏览器甲',presence?'dark':'light',{locked:true}),b=await openClient('浏览器乙',presence?'light':'dark');
 const observer=await env.newPeer('QA-Observer','qa-browser-observer');observer.send('/app/enqueue',{platform:'netease',musicId:'101'});await observer.state(s=>s.nowPlaying?.music.id==='101'&&!s.isLoading);
 await a.page.getByText('第一行',{exact:true}).waitFor();await b.page.getByText('第一行',{exact:true}).waitFor();console.log('PASS two real browser clients display API original and translated lyrics');
 if(presence) return verifyPresence(a,b,observer);
 await b.page.locator('button[title="设置"]:visible').click();await b.page.getByRole('checkbox',{name:'沉浸播放',exact:true}).check();await b.page.getByRole('button',{name:'关闭设置',exact:true}).click();await sleep(250);const immersiveStage=await b.page.locator('.console-stage').boundingBox();assert.equal(immersiveStage.width,1366);assert.equal(immersiveStage.height,768);assert.equal(await b.page.evaluate(()=>localStorage.getItem('mp_immersive')),'true');assert.equal(await a.page.evaluate(()=>localStorage.getItem('mp_immersive')),null);console.log('PASS immersive setting is local to one client and fills the web page');
 const settings=a.page.locator('button[title="设置"]:visible');await settings.click();await a.page.getByRole('button',{name:'房间管理',exact:false}).click();await a.page.locator('#room-admin-password').fill(env.admin);await a.page.getByRole('button',{name:'验证并进入',exact:true}).click();await a.page.getByText('管理员已验证',{exact:true}).first().waitFor();
 await a.page.screenshot({path:path.join(out,'room-management-dark-or-light.png'),fullPage:true});
 await a.page.getByRole('button',{name:'关闭设置',exact:true}).click();await sleep(250);
 const sliderA=a.page.getByRole('slider',{name:'播放进度',exact:true}),sliderB=b.page.getByRole('slider',{name:'播放进度',exact:true});
 assert.equal(await sliderA.isEnabled(),true);assert.equal(await sliderB.isEnabled(),false);
 let sends=0;a.page.on('request',req=>{if(req.method()==='POST'&&req.url().includes('/api/admin/player/action')){try{if(req.postDataJSON()?.action==='SEEK')sends++}catch{}}});
 const box=await sliderA.boundingBox();const before=observer.states.length;await a.page.mouse.move(box.x+box.width*.15,box.y+box.height/2);await a.page.mouse.down();await a.page.mouse.move(box.x+box.width*.55,box.y+box.height/2,{steps:12});await a.page.mouse.up();
 await sleep(500);await a.page.screenshot({path:path.join(out,'after-admin-drag.png'),fullPage:true});
 await observer.state(s=>s.nowPlaying?.currentPosition>50000&&s.nowPlaying.currentPosition<80000,before);await sleep(350);assert.equal(sends,1,'one seek on release');
 await waitFor(async()=>{const x=Number(await sliderA.getAttribute('aria-valuenow')),y=Number(await sliderB.getAttribute('aria-valuenow'));return Math.abs(x-y)<1500},'browser seek sync');
 const audioTimes=await Promise.all([a,b].map(c=>c.page.locator('audio').evaluate(el=>({time:el.currentTime,ready:el.readyState}))));
 assert.ok(audioTimes.every(x=>x.ready>=1&&x.time>50&&x.time<80),JSON.stringify(audioTimes));console.log('PASS real administrator drag sends once and synchronizes actual audio in both browsers');
 await env.api('/api/admin/lock',{type:'SEEK',locked:false});await waitFor(()=>sliderB.isEnabled(),'member slider unlocked');
 const old=observer.states.length;const bb=await sliderB.boundingBox();await b.page.mouse.click(bb.x+bb.width*.35,bb.y+bb.height/2);await observer.state(s=>s.nowPlaying?.currentPosition>30000&&s.nowPlaying.currentPosition<55000,old);console.log('PASS member browser drag works only after admin unlock');
 const pausedBefore=observer.states.length;await env.api('/api/admin/player/action',{action:'PAUSE'});await observer.state(s=>s.isPaused,pausedBefore);await sleep(300);await sliderB.focus();await b.page.keyboard.press('ArrowRight');await sleep(300);assert.equal(observer.states.at(-1).isPaused,true);console.log('PASS browser keyboard seek retains pause');
 const smallBefore=observer.states.length;const state=observer.states.at(-1);const smallTarget=Math.round(state.nowPlaying.currentPosition+600);await env.api('/api/admin/player/action',{action:'SEEK',playbackId:state.playbackId,positionMs:smallTarget});await observer.state(s=>s.seekRevision>state.seekRevision,smallBefore);
 await waitFor(async()=>{const times=await Promise.all([a,b].map(c=>c.page.locator('audio').evaluate(el=>el.currentTime*1000)));return times.every(t=>Math.abs(t-smallTarget)<120)},'small deliberate seek updates actual audio');console.log('PASS 600ms deliberate seek overrides normal drift threshold in both clients');
 await a.page.screenshot({path:path.join(out,'real-room-light.png'),fullPage:true});await b.page.screenshot({path:path.join(out,'real-room-dark.png'),fullPage:true});
 assert.equal(await a.page.locator('html').getAttribute('data-theme'),'light');assert.equal(await b.page.locator('html').getAttribute('data-theme'),'dark');
 for(const [id,message] of [['103','纯音乐'],['104','暂无歌词'],['105','Original only']]){observer.send('/app/enqueue',{platform:'netease',musicId:id});await sleep(1200);const from=observer.states.length;await env.api('/api/admin/player/action',{action:'SKIP'});await observer.state(s=>s.nowPlaying?.music.id===id&&!s.isLoading,from);await a.page.getByText(message,{exact:false}).first().waitFor();await b.page.getByText(message,{exact:false}).first().waitFor();}console.log('PASS track switch, instrumental, empty lyrics and original-only lyrics in production browsers');
 if(observer.states.at(-1).isPaused){const from=observer.states.length;await env.api('/api/admin/player/action',{action:'PAUSE'});await observer.state(s=>!s.isPaused,from);}
 await verifyBackgroundPlayback(a,b,observer);
 console.log('REAL BROWSER INTEGRATION PASS');
}
main().catch(e=>{console.error(e);process.exitCode=1}).finally(async()=>{if(browser)await browser.close();if(vite)await vite.close();if(env)await env.close();});
