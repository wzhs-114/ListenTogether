// Real production bundle, loopback Spring room, controlled provider and silent media.
const {chromium}=require('../.tools/qa/node_modules/playwright-core');
const {launchRoom}=require('./qa-webui-room.cjs');
const assert=require('node:assert/strict');
const fs=require('node:fs'),path=require('node:path');
const out=path.resolve(__dirname,'../.tools/qa/fast29');
fs.mkdirSync(out,{recursive:true});
const offsets=[];
let queries=0,indexes=0,requestedKeyword;
const trackIds=Array.from({length:1200},(_,i)=>({id:i+1}));
const titles={101:'潮汐以北',102:'雾中信号',103:'缓慢公转',104:'一盏灯的距离',1197:'回声尽头'};
const track=(id,name)=>({id,name:name||titles[id]||'沿途 · '+id,ar:[{name:'Low Tide Atlas'}],dt:120000,
  al:{picUrl:'https://p1.music.126.net/qa-cover-'+id+'.png'}});
function fixture(u,res){
  const param=k=>u.searchParams.get(k);
  let data;
  switch(u.pathname){
    case '/user/playlist':
      data={playlist:[{id:99,name:'海边的晚风',trackCount:1200,coverImgUrl:track(1).al.picUrl},
        {id:100,name:'林间小路',trackCount:150,coverImgUrl:track(2).al.picUrl}]};break;
    case '/playlist/track/all':{
      const start=Number(param('offset'));
      offsets.push(start);
      const ids=param('id')==='100'?trackIds.slice(0,150):trackIds;
      data={songs:ids.slice(start,start+Number(param('limit'))).map(t=>track(t.id))};break;
    }
    case '/playlist/detail': {
      indexes++;
      const count=param('id')==='100'?150:1200;
      data={playlist:{trackIds:trackIds.slice(0,count),trackCount:count,
        tracks:trackIds.slice(0,Math.min(150,count)).map(t=>track(t.id))}};
      break;
    }
    case '/search':
      requestedKeyword=param('keywords');
      queries++;
      data={result:{songs:[track(9000,requestedKeyword+'（歌单外）'),
        ...(requestedKeyword==='回声尽头'?[track(1197)]:[])]}};break;
    case '/song/detail': {
      const id=Number(param('ids')||param('id'));
      data={songs:[track(id)]};break;
    }
    case '/lyric':data={
      lrc:{lyric:'[00:00.00]我们沿着海岸走\n[00:12.00]把灯留给回程的船\n[00:24.00]等夜色漫过海岸\n[01:10.00]潮声替我们数着时间\n[01:25.00]远处还有一盏灯'},
      tlyric:{lyric:'[00:00.00]We follow the shoreline\n[00:12.00]Leave the lights for boats coming home\n[00:24.00]Let the night wash over the shore\n[01:10.00]The tide counts time for us\n[01:25.00]A light is still on in the distance'}};break;
    default:return false;
  }
  res.setHeader('Content-Type','application/json');
  res.end(JSON.stringify({code:200,...data}));
  return true;
}
function silence(){
  const b=Buffer.alloc(44+120*16000);
  b.write('RIFF');b.writeUInt32LE(b.length-8,4);b.write('WAVEfmt ',8);b.writeUInt32LE(16,16);
  b.writeUInt16LE(1,20);b.writeUInt16LE(1,22);b.writeUInt32LE(8000,24);b.writeUInt32LE(16000,28);
  b.writeUInt16LE(2,32);b.writeUInt16LE(16,34);b.write('data',36);b.writeUInt32LE(b.length-44,40);
  return b;
}
async function verify(browser,room){
  const page=await browser.newPage({viewport:{width:1366,height:768},colorScheme:'dark'});
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  page.setDefaultTimeout(7000);
  const shot=async name=>{
    await page.waitForTimeout(340);
    await page.screenshot({path:path.join(out,name+'.png')});
  };
  const button=name=>page.getByRole('button',{name,exact:true});
  await page.addInitScript(()=>{
    localStorage.setItem('mp_bindings',JSON.stringify({netease:'17'}));
    localStorage.setItem('mp_auto_lite_mode','false');
  });
  const cover=process.env.MUSICPARTY_QA_COVER||path.resolve(__dirname,'../music-party-web/public/icons/icon-512.png');
  await page.route('**/*',route=>{
    const u=new URL(route.request().url());
    if(u.origin===room.baseUrl) return route.continue();
    if(u.hostname==='p1.music.126.net')return route.fulfill({path:cover,headers:{'Access-Control-Allow-Origin':'*'}});
    if(u.hostname==='qa-audio.example.invalid') {
      const data=silence();
      const range=/bytes=(\d+)-(\d*)/.exec(route.request().headers().range||'');
      if (!range) return route.fulfill({contentType:'audio/wav',headers:{'Accept-Ranges':'bytes'},body:data});
      const start=Number(range[1]),end=range[2]?Math.min(data.length-1,Number(range[2])):data.length-1;
      return route.fulfill({status:206,contentType:'audio/wav',headers:{
        'Accept-Ranges':'bytes','Content-Range':'bytes '+start+'-'+end+'/'+data.length},body:data.subarray(start,end+1)});
    }
    return route.abort();
  });
  await page.goto(room.baseUrl);
  await page.locator('#entry-password').waitFor();
  await shot('entry-night');
  await page.emulateMedia({colorScheme:'light'});
  await shot('entry-dawn');
  await page.locator('#entry-password').fill(room.room);
  await page.locator('#entry-name').fill('阿澜');
  await button('推门进入听歌房').click();
  await page.getByRole('button',{name:/[1-9]\d* 人在线/}).waitFor();
  const peer=await room.newPeer('小满','qa-lookup');
  peer.send('/app/enqueue',{platform:'netease',musicId:'101'});
  const state=await peer.state(s=>s.nowPlaying?.music.id==='101'&&!s.isLoading);
  await page.locator('.cover-caption #tutorial-source').waitFor();
  await page.waitForFunction(()=>!document.querySelector('audio').paused);
  await room.api('/api/admin/player/action',{action:'SEEK',playbackId:state.playbackId,positionMs:28000});
  for(const id of [102,103,104]){
    await page.waitForTimeout(1060);
    peer.send('/app/enqueue',{platform:'netease',musicId:String(id)});
  }
  await page.getByText('等夜色漫过海岸',{exact:true}).waitFor();
  await page.locator('.room-toasts > div').first().waitFor({state:'detached'});
  await page.waitForFunction(()=>document.querySelector('.room-toasts')?.childElementCount===0);
  assert.equal(await page.locator('.queue-row').first().evaluate(el=>getComputedStyle(el).borderStyle),'none','healthy queue entry has no error border');
  await shot('room-day');
  await button('打开设置').click();
  await shot('settings');
  const tint=page.getByLabel('跟随封面取色',{exact:true});
  await tint.uncheck();
  assert.equal(await page.locator('.cover-tint').count(),0);
  assert.equal(await page.evaluate(()=>localStorage.getItem('mp_cover_tint')),'false');
  await tint.check();
  for(const [tab,label] of [['播放与同步','复制播放诊断'],['歌词','显示歌词译文（双语）'],['个人账号','网易云账号']]){
    await button(tab).click();
    await page.getByText(label,{exact:true}).waitFor();
  }
  await button('外观').click();
  await button('深色').click();
  await button('关闭设置').click();
  await shot('room-night');
  await page.locator('#tutorial-search').click();
  await page.getByText('海边的晚风',{exact:true}).first().click();
  await page.getByText('沿途 · 1',{exact:true}).waitFor();
  const start=Date.now();
  await page.getByLabel('在当前歌单内搜索歌名或歌手').fill('回声尽头');
  await page.getByText('回声尽头',{exact:true}).waitFor();
  const elapsed=Date.now()-start;
  await button('继续搜索剩余曲目').waitFor();
  assert.equal(await page.getByText('回声尽头（歌单外）').count(),0);
  await shot('quick-search');
  assert.deepEqual(offsets,[0]);
  assert.equal(requestedKeyword,'回声尽头');
  assert.equal(queries,1);assert.equal(indexes,1);
  console.log('PASS 1197/1200 in '+elapsed+' ms including debounce, detail offsets '+JSON.stringify(offsets)+', 1 ID index, 1 search, unrelated hit excluded');
  await button('点歌 回声尽头').click();
  await page.locator('.queue-row').filter({hasText:'回声尽头'}).waitFor();
  await button('清空歌单内搜索').click();
  await page.getByText('沿途 · 1',{exact:true}).waitFor();
  assert.equal(await page.locator('.picker-results').getByText('回声尽头',{exact:true}).count(),0);
  assert.equal(await page.locator('.queue-row').filter({hasText:'回声尽头'}).count(),1);
  await page.waitForFunction(()=>document.querySelector('.room-toasts')?.childElementCount===0);
  const field=page.getByLabel('在当前歌单内搜索歌名或歌手');
  const results=page.locator('.picker-results');
  const absent='一首不存在的歌';
  const missStart=Date.now();
  await field.fill(absent);
  await results.getByText('快搜暂未找到，仍有曲目未核对').waitFor();
  const missMs=Date.now()-missStart;
  await shot('partial-miss');
  assert.deepEqual(offsets,[0]);
  assert.equal(queries,2);
  assert.equal(await results.getByText(absent+'（歌单外）').count(),0);
  console.log('PASS incomplete index miss in '+missMs+' ms, offsets '+JSON.stringify(offsets));
  await field.fill('缓慢公转');
  await results.getByText('缓慢公转',{exact:true}).waitFor();
  assert.deepEqual(offsets,[0],'use local titles even when ranked search misses');
  await field.fill('沿途 · 1199');
  await results.getByText('快搜暂未找到，仍有曲目未核对').waitFor();
  assert.deepEqual(offsets,[0]);
  await button('继续搜索剩余曲目').click();
  await results.getByText('沿途 · 1199',{exact:true}).waitFor();
  await results.getByText(/已查完整张歌单/).waitFor();
  assert.deepEqual(offsets,Array.from({length:25},(_,i)=>i*50));
  console.log('PASS manual scan finds unranked song 1199 and completes');
  await page.getByText('林间小路',{exact:true}).first().click();
  await results.getByText('沿途 · 1',{exact:true}).waitFor();
  const before={indexes,queries,pages:offsets.length};
  const fullStart=Date.now();
  await field.fill(absent);
  await results.getByText('当前歌单中没有匹配的歌曲').waitFor();
  const fullMs=Date.now()-fullStart;
  await shot('complete-miss');
  assert.equal(await button('继续搜索剩余曲目').count(),0);
  const warm=Date.now();
  await field.fill('沿途 · 149');
  await results.getByText('沿途 · 149',{exact:true}).waitFor();
  assert.deepEqual({indexes,queries,pages:offsets.length},{...before,indexes:before.indexes+1});
  console.log('PASS complete index miss in '+fullMs+' ms, warm hit in '+(Date.now()-warm)+' ms, no global search or extra pages');
  await button('网易云音乐').click();
  await page.getByLabel('搜索关键词').waitFor();
  await button('点过的赞').click();
  await page.getByText('你还没点过房间赞',{exact:true}).waitFor();
  await button('关闭搜索').click();
  await page.waitForFunction(()=>document.querySelector('.room-toasts')?.childElementCount===0);
  for(const [width,height] of [[1024,650],[900,560],[768,660],[390,844],[1366,768]]){
    await page.setViewportSize({width,height});
    await shot('room-'+width);
    assert.equal(await page.locator('#tutorial-source').count(),1);
    if(width>=768)await page.locator('.cover-caption #tutorial-source').waitFor();
    if(width===390){
      await button('打开设置').click();
      assert(await page.locator('.preferences-rail nav').evaluate(el=>el.scrollWidth<=el.clientWidth+1));
      await shot('mobile-settings');
      await button('歌词').click();
      await page.getByLabel('显示歌词译文',{exact:true}).waitFor();
      await button('关闭设置').click();
      await page.locator('#tutorial-search').click();
      await button('网易云音乐').click();
      await page.getByText('海边的晚风',{exact:true}).first().click();
      await page.getByLabel('在当前歌单内搜索歌名或歌手').fill('回声尽头');
      await page.locator('.picker-results').getByText('回声尽头',{exact:true}).waitFor();
      await shot('mobile-search');
      const pagesBeforeMiss=offsets.length;
      await field.fill(absent);
      await results.getByText('快搜暂未找到，仍有曲目未核对').waitFor();
      await shot('mobile-miss');
      assert.equal(offsets.length,pagesBeforeMiss);
      assert(await button('继续搜索剩余曲目').isVisible());
      await button('关闭搜索').click();
    }
    if(width<1024){
      const chat=await button('打开房间聊天').boundingBox();
      const bar=await page.locator('.player-standard').boundingBox();
      assert(chat.y+chat.height<=bar.y,'chat above transport '+width);
    }
    assert(await page.locator('.player-standard').evaluate(el=>el.scrollWidth<=el.clientWidth+1),'controls fit '+width);
  }
  await page.locator('.cover-caption #tutorial-source').waitFor();
  await page.locator('#tutorial-immersive').click();
  await page.locator('.player-immersive #tutorial-source').waitFor();
  await page.waitForTimeout(780);
  await shot('immersive');
  await page.locator('#tutorial-immersive-exit').click();
  await page.locator('.cover-caption #tutorial-source').waitFor();
  assert.deepEqual(errors,[]);
  console.log('PASS settings, clearing search, responsive controls and original immersive roundtrip');
}
(async()=>{
  let browser,room;
  try {
    room=await launchRoom({fixture});
    browser=await chromium.launch({channel:'chrome',headless:true,args:['--mute-audio','--autoplay-policy=no-user-gesture-required']});
    await verify(browser,room);
  } finally {
    if(browser)await browser.close();
    if(room)await room.close();
  }
})().catch(e=>{ console.error(e);process.exitCode=1; });
