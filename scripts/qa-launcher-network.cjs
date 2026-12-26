// Offline bridge. The CF subprocess and HTTPS proxy are exercised separately by Go.
const {chromium}=require('../.tools/qa/node_modules/playwright-core');
const assert=require('node:assert/strict');
const fs=require('node:fs'), path=require('node:path');
const dist=path.resolve(__dirname,'../launcher/frontend/dist');
const shots=path.resolve(__dirname,'../.tools/listen-net34');
fs.mkdirSync(shots,{recursive:true});
async function check(browser){
 const page=await browser.newPage({viewport:{width:1280,height:720},reducedMotion:'reduce'});
 const errors=[];
 page.on('pageerror',e=>errors.push(e.message));
 page.setDefaultTimeout(5000);
 await page.route('**/*',route=>{
  const u=new URL(route.request().url());
  const file=path.resolve(dist,'.'+(u.pathname==='/'?'/index.html':u.pathname));
  if(u.origin!=='http://localhost'||!file.startsWith(dist+path.sep)||!fs.existsSync(file))return route.abort();
  return route.fulfill({path:file});
 });
 await page.addInitScript(()=>{
  const empty=async()=>({});
  window.runtime={EventsOnMultiple:()=>()=>{}, ClipboardSetText:async text=>{window.copied=text;return true}};
  window.runs=0;window.starts=0;
  window.updateChecks=[];
  window.go={main:{App:{LoadConfig:empty,GetVaultStatus:empty,GetShareAddresses:async()=>[],
   GetServiceStatuses:async()=>({JAVA_SERVER:true,JAVA_READY:true,NETEASE_API:true,API_READY:true}),
   GetUpdateVersion:async()=>'1.1.0',CancelUpdate:async()=>{window.cancelled=true},
   CheckForUpdate:async download=>{window.updateChecks.push(download);return {version:'1.1.1',status:download?'ready':'available'}},
   GetBilibiliLoginState:empty,StartRemoteRoom:async()=>window.starts++,
   GetRemoteRoomState:async()=>({phase:'error',stage:'invite',message:'申请邀请链接失败：Cloudflare 暂时限制申请频率（HTTP 429）。建议 15 分钟后再试。本机播放和局域网一起听不受影响。',running:false}),
   CheckRemoteNetwork:async()=>{
    const n=++window.runs;
    if(n===2)await new Promise(resolve=>window.finish=resolve);
    return {checks:['default','proxy','region1','region2'].filter(id=>n<3||id!=='proxy').map((id,i)=>({id,ms:[0,126,45,52][i],issue:n===2&&i>1?'连接失败':''}))};
   }}}};
 });
 const button=name=>page.getByRole('button',{name,exact:true});
 const shot=name=>page.screenshot({path:path.join(shots,name+'.png'),animations:'disabled'});
 await page.goto('http://localhost/');
 await button('网络检测').waitFor();
 await page.locator('[aria-controls="day-menu"]').click();await button('固定夜色').click();
 await shot('host');
 await button('网络检测').click();
 await page.getByText('0 ms',{exact:true}).waitFor();
 await page.getByText(/网络可达，申请限制/).waitFor();
 await shot('proxy');
 const before=await button('重新检测').boundingBox();
 await button('重新检测').click();
 await page.getByText('保留上次',{exact:false}).waitFor();
 assert(await page.getByText('0 ms',{exact:true}).isVisible());
 assert.deepEqual(await button('检测中…').boundingBox(),before);
 await page.evaluate(()=>window.finish());
 await page.getByText('隧道节点均未连通').waitFor();
 await page.locator('summary').click();
 await button('复制全部规则').click();
 assert.equal(await page.evaluate(()=>window.copied),'DST-PORT,7844,DIRECT\nDOMAIN-SUFFIX,argotunnel.com,DIRECT');
 await shot('rules');
 await button('关闭').click();
 await page.locator('[aria-controls="day-menu"]').click();await button('固定晨光').click();
 await page.setViewportSize({width:960,height:600});
 await button('网络检测').click();
 await page.getByText('未使用',{exact:true}).waitFor();
 await shot('direct');
 assert.equal(await page.evaluate(()=>window.starts),0);
 await page.keyboard.press('Escape');
 await button('重新开启远程房间').click();
 assert.equal(await page.evaluate(()=>window.starts),1);
 await button('退出时更新').click();
 await page.locator('#update-mode').selectOption('manual');
 await button('检查更新').waitFor();
 assert(await page.evaluate(()=>window.cancelled));
 await page.reload();
 await button('高级设置').click();
 await page.locator('#update-mode').waitFor();
 assert.equal(await page.getByLabel('作者名称').inputValue(),'Vzhs');
 assert.equal(await page.getByLabel('装饰文字').inputValue(),'Vzhs');
 assert.equal(await page.locator('#update-mode').inputValue(),'manual');
 assert.deepEqual(await page.evaluate(()=>window.updateChecks),[]);
 await button('检查更新').click();
 await button('下载更新').click();
 await button('取消本次更新').waitFor();
 assert.deepEqual(await page.evaluate(()=>window.updateChecks),[false,true]);
 await shot('updates');
 assert.deepEqual(errors,[]);
 console.log('PASS dark, light, 429, pending refresh, blocked edge, rule copy, no proxy, manual retry');
}
(async()=>{
 const browser=await chromium.launch({headless:true,channel:'chrome',args:['--mute-audio','--disable-background-networking']});
 try{await check(browser)}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
