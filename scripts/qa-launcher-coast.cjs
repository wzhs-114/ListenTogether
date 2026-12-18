// Build launcher/frontend first. Browser serves only that dist, with a synthetic Wails bridge.
const {chromium} = require('../.tools/qa/node_modules/playwright-core');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const dist = path.resolve(__dirname,'../launcher/frontend/dist');
const shots = path.resolve(__dirname,'../.tools/qa/tint30/launcher');
fs.mkdirSync(shots,{recursive:true});
async function check(browser) {
  const page = await browser.newPage({ timezoneId:'Asia/Shanghai',viewport:{width:1280,height:720},colorScheme:'dark',reducedMotion:'reduce' });
  const errors = [];
  page.on('pageerror',e=>errors.push(e.message));
  page.setDefaultTimeout(4800);
  await page.route('**/*', route=>{
    const url = new URL(route.request().url());
    const file = path.resolve(dist,'.'+(url.pathname==='/'?'/index.html':url.pathname));
    if(url.origin!=='http://localhost' || !file.startsWith(dist+path.sep) || !fs.existsSync(file)) return route.abort();
    return route.fulfill({path:file});
  });
  await page.addInitScript(()=>{
    const empty = async()=>({});
    let running=false;
    window.qaCalls=[];
    window.qaPolls=0;
    window.runtime = {EventsOnMultiple:()=>()=>{}, ClipboardGetText:async()=>'http://127.0.0.1:8765/'};
    window.go = {main:{App:{LoadConfig:empty,GetVaultStatus:empty,GetShareAddresses:async()=>[],
      GetServiceStatuses:async()=>{
        window.qaPolls++;
        return {JAVA_SERVER:running,JAVA_READY:running,NETEASE_API:running,API_READY:running};
      },
      GetRemoteRoomState:empty,GetBilibiliLoginState:empty,
      JoinRemoteRoom:async url=>window.qaCalls.push(url),
      SaveConfig:async config=>window.qaCalls.push(config.adminPassword?'save':'empty'),
      StartServices:async()=>{running=true;window.qaCalls.push('start');},
      OpenPlayer:async()=>window.qaCalls.push('player'),
      StopServices:async()=>{running=false;window.qaCalls.push('stop');}}}};
  });
  const shot = name=>page.screenshot({path:path.join(shots,name+'.png'),animations:'disabled'});
  const theme = async expected=>assert.equal(await page.locator('html').getAttribute('data-theme'),expected);
  const button = name=>page.getByRole('button',{name,exact:true});
  const menu = page.locator('[aria-controls="day-menu"]');
  await page.clock.install({time:new Date('2026-07-08T06:59:50+08:00')});
  await page.clock.pauseAt(new Date('2026-07-08T06:59:58+08:00'));
  await page.goto('http://localhost/');
  await page.locator('#invite-url').waitFor();
  await theme('dark');
  await shot('launcher-night');
  await page.clock.runFor(2100);
  await theme('light');
  await shot('launcher-dawn');
  await button('粘贴').click();
  const value=await page.locator('#invite-url').inputValue();
  assert.equal(value,'http://127.0.0.1:8765/');
  await menu.click();
  await button('预览日落').click();
  await theme('dark');
  await page.clock.runFor(6100);
  await theme('light');
  await page.clock.fastForward(new Date('2026-07-08T18:59:59+08:00').getTime()-await page.evaluate(()=>Date.now()));
  await theme('light');
  await page.clock.runFor(1100);
  await theme('dark');
  assert.equal(await page.locator('#invite-url').inputValue(),value);
  await button('加入房间').click();
  assert.deepEqual(await page.evaluate(()=>window.qaCalls),[value]);
  console.log('PASS 07:00 and 19:00, temporary preview and retained invitation');
  await menu.click();
  await button('固定晨光').click();
  await page.reload();
  await page.locator('#invite-url').waitFor();
  await theme('light');
  await menu.click();
  await button('跟随系统').click();
  await theme('dark');
  await button('我来开房').click();
  await shot('host');
  await page.setViewportSize({width:960,height:600});
  await shot('host-small');
  assert(await page.locator('.host').evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await button('启动本机听歌房').scrollIntoViewIfNeeded();
  for (const title of ['接口与音质','高级设置']) {
    await button(title).click();
    await page.getByRole('dialog').waitFor();
    await shot(title==='接口与音质'?'sources':'launcher-settings');
    await page.keyboard.press('Escape');
    await page.getByRole('dialog').waitFor({state:'detached'});
  }
  await page.locator('#host-password').fill('test-only');
  await button('启动本机听歌房').click();
  await button('停止一起听').waitFor();
  await page.locator('.host-actions').getByRole('button',{name:'打开播放窗口'}).click();
  await button('停止一起听').click();
  await button('启动本机听歌房').waitFor();
  assert.deepEqual(await page.evaluate(()=>window.qaCalls),['save','start','player','stop']);
  const polls=await page.evaluate(()=>{
    Object.defineProperty(document,'hidden',{configurable:true,value:true});
    document.dispatchEvent(new Event('visibilitychange'));
    return window.qaPolls;
  });
  await page.clock.runFor(6100);
  assert.equal(await page.evaluate(()=>window.qaPolls),polls);
  await page.evaluate(()=>{
    delete document.hidden;
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await page.clock.runFor(2100);
  assert.equal(await page.evaluate(()=>window.qaPolls),polls+2,'one immediate update, then one regular poll');
  console.log('PASS launcher polling stops while hidden and resumes once on return');
  assert.deepEqual(errors,[]);
  console.log('PASS persisted manual choice, system mode, host and both settings panels');
}
(async()=>{
  const browser=await chromium.launch({headless:true,channel:'chrome',args:['--mute-audio','--disable-background-networking']});
  try {await check(browser);} finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
