// Production room, synthetic provider and the same in-page chrome as the native player.
// Optional local square covers replace the two generated swatches. No real accounts or audio.
const {chromium} = require('../.tools/qa/node_modules/playwright-core');
const {launchRoom} = require('./qa-webui-room.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs'), path = require('node:path');
const {execFileSync}=require('node:child_process');
const silence=execFileSync(path.resolve(__dirname,'../launcher/bin/ffmpeg.exe'),
    ['-loglevel','error','-f','lavfi','-i','anullsrc=r=8000:cl=mono','-t','120','-b:a','8k','-f','mp3','pipe:1'],
    {windowsHide:true});
function fixture(u,res) {
    const id=Number(u.searchParams.get('ids')||u.searchParams.get('id'));
    const album=JSON.parse(process.env.QA_ALBUMS || '{}')[id];
    let data;
    if (u.pathname==='/song/detail' && album) {
        data={songs:[{id,name:album.name,ar:[{name:album.artist}],dt:120000,
            al:{picUrl:'https://p1.music.126.net/qa-cover-'+id+'.png'}}]};
    } else if(u.pathname==='/lyric') {
        data=album?.lyric ? {lrc:{lyric:album.lyric},tlyric:{lyric:album.translation || ""}} : {nolyric:true};
    } else return false;
    res.setHeader('Content-Type','application/json');
    res.end(JSON.stringify({code:200,...data}));
    return true;
}
const out = path.resolve(__dirname, '../.tools/qa/gutter31');
fs.mkdirSync(out, {recursive:true});
const chrome = fs.readFileSync(process.env.QA_CHROME || path.join(__dirname,'../launcher/playerchrome.go'),'utf8')
    .split('const playerChromeScript = '+String.fromCharCode(96))[1].split(String.fromCharCode(96))[0];
const baseline = !!process.env.QA_CHROME;
const delta = (a,b) => Math.max(...a.map((v,i)=>Math.abs(v-b[i])));
async function test() {
    let room, browser;
    try {
        room = await launchRoom({fixture});
        browser = await chromium.launch({channel:'chrome',headless:true,args:['--mute-audio','--autoplay-policy=no-user-gesture-required']});
        const page = await browser.newPage({viewport:{width:1920,height:1032},colorScheme:'dark'});
        const errors=[];
        page.on('pageerror',e=>errors.push(e.message));
        page.setDefaultTimeout(8000);
        await page.addInitScript(pwd=>{
            localStorage.setItem('mp_username','小满');
            localStorage.setItem('mp_room_password',pwd);
            window.calls=[];
            window.chrome.webview={postMessage:m=>calls.push(m)};
        },room.room);
        const maker=await browser.newPage();
        const covers=await maker.evaluate(()=>['#802124','#f2cc94'].map((color,i)=>{
            const c=document.createElement('canvas'); c.width=c.height=480;
            const ctx=c.getContext('2d');
            ctx.fillStyle=i?'#28444e':'#fff';ctx.fillRect(0,0,480,480);
            ctx.fillStyle=color;ctx.fillRect(0,i?0:268,480,i?220:212);
            return c.toDataURL().split(',')[1];
        }));
        const pixel=async img=>maker.evaluate(async data=>{
            const image=new Image();image.src='data:image/png;base64,'+data;await image.decode();
            const c=document.createElement('canvas');c.width=image.width;c.height=image.height;
            const ctx=c.getContext('2d');ctx.drawImage(image,0,0);
            const px=(x,y)=>Array.from(ctx.getImageData(x,y,1,1).data).slice(0,3);
            return {seam:[.05,.35,.71].map(r=>Math.round(c.width*r)).map(x=>[px(x,47),px(x,48)]),
                wash:px(80,205),edge:px(Math.round(c.width*.57),220)};
        },img.toString('base64'));
        await page.route('**/*',route=>{
            const url=new URL(route.request().url());
            if(url.origin===room.baseUrl)return route.continue();
            if(url.hostname==='qa-audio.example.invalid')return route.fulfill({contentType:'audio/mpeg',body:silence});
            if(url.hostname!=='p1.music.126.net')return route.abort();
            const n=url.pathname.includes('102')?1:0;
            const body=process.argv[2+n]?fs.readFileSync(process.argv[2+n]):Buffer.from(covers[n],'base64');
            return route.fulfill({contentType:'image/png',body,headers:{'Access-Control-Allow-Origin':'*'}});
        });
        await page.goto(room.baseUrl);
        await page.evaluate(chrome);
        await page.getByText('推门进入听歌房',{exact:true}).click();
        const peer=await room.newPeer('阿澜','qa-room-tint');
        const sample=async name=>{
            await page.waitForTimeout(1050);
            await page.waitForFunction(()=>document.querySelector('.room-toasts')?.childElementCount===0);
            await page.waitForFunction(()=>!document.querySelector('audio').paused);
            const shot=await page.screenshot({path:path.join(out,(baseline?'old-':'new-')+name+'.png')});
            const colors=await pixel(shot);
            const seam=Math.max(...colors.seam.map(pair=>delta(...pair)));
            console.log(name,JSON.stringify({seam,wash:colors.wash,edge:colors.edge,scene:await page.evaluate(()=>document.documentElement.style.getPropertyValue('--mp-scene-left'))}));
            if(!baseline)assert(seam<=2,name+' visible title bar seam');
            return colors.wash;
        };
        const toggle=async()=>{
            await page.getByRole('button',{name:'打开设置'}).click();
            await page.getByLabel('跟随封面取色',{exact:true}).click();
            await page.getByRole('button',{name:'关闭设置'}).click();
        };
        peer.send('/app/enqueue',{platform:'netease',musicId:'101'});
        await page.locator('.cover-caption #tutorial-source').waitFor();
        const red=await sample('red-dark');
        await page.screenshot({path:path.join(out,(baseline?'old-':'new-')+'toolbar.png'),
            clip:{x:1500,y:0,width:420,height:185}});
        await toggle();
        const off=await sample('off-dark');
        await toggle();
        const back=await sample('back-dark');
        assert(delta(red,back)<=2,'switch restores cover tint');
        if(!baseline)assert(red[0]-red[2]>10 && delta(off,red)>20,'dark color wash is visible');
        await page.emulateMedia({colorScheme:'light'});
        await sample('red-light');
        peer.send('/app/enqueue',{platform:'netease',musicId:'102'});
        await peer.state(s=>s.queue.some(q=>q.music.id==='102'));
        async function checkAlignment() {
            const metrics=await page.evaluate(()=>{
                const rect=selector=>document.querySelector(selector).getBoundingClientRect();
                const center=r=>(r.left+r.right)/2;
                const windowButton=rect('.mp-window-chrome-maximise');
                const settings=rect('.room-header button[aria-label="打开设置"]');
                const queue=rect('.room-queue');
                const tools=rect('.player-right');
                return {width:innerWidth, height:innerHeight, windowX:center(windowButton), settingsX:center(settings),
                    right:innerWidth-settings.right, queue:queue.width ? innerWidth-queue.right : null, tools:innerWidth-tools.right};
            });
            console.log('alignment',JSON.stringify(metrics));
            assert(Math.abs(metrics.windowX-metrics.settingsX)<0.5,'settings and maximise centres');
            if(metrics.width>=1024) {
                assert(metrics.queue!==null && Math.abs(metrics.queue-metrics.right)<0.5,'queue right edge');
                assert(Math.abs(metrics.tools-metrics.right)<0.5,'volume right edge');
            } else assert.equal(metrics.queue,null,'narrow windows use the queue drawer');
        }
        if(!baseline) {
            for(const [width,height] of [[1024,720],[1366,768],[2560,1440],[1920,1032]]) {
                await page.setViewportSize({width,height});
                await page.locator('.player-standard.with-caption').waitFor();
                await checkAlignment();
            }
            await page.locator('.room-queue .chat-entry').click();
            await page.getByRole('button',{name:'关闭房间聊天'}).click();
        }
        await room.api('/api/admin/player/action',{action:'SKIP'});
        await peer.state(s=>s.nowPlaying?.music.id==='102'&&!s.isLoading);
        await sample('gold-light');
        await page.emulateMedia({colorScheme:'dark'});
        const gold=await sample('gold-dark');
        if(!baseline)assert(delta(gold,red)>8,'change in hue');
        await page.locator('#tutorial-immersive').click();
        await page.locator('.player-immersive').waitFor();
        await page.waitForTimeout(900);
        assert.equal(await page.locator('.immersive-root').evaluate(el=>el.getBoundingClientRect().y),0);
        await page.locator('#tutorial-immersive-exit').click();
        await page.setViewportSize({width:1023,height:720});
        await page.locator('.room-header').waitFor();
        assert.equal(await page.locator('.room-queue').isVisible(),false);
        await page.getByRole('button',{name:'播放队列',exact:true}).click();
        await page.getByRole('button',{name:'关闭列表'}).click();
        await page.setViewportSize({width:900,height:560});
        await page.locator('.room-header').waitFor();
        await sample('small');
        if(!baseline)await checkAlignment();
        assert((await page.locator('.room-header').boundingBox()).y>=48);
        await page.locator('.mp-window-chrome-button').first().click();
        await page.locator('.mp-window-chrome').dblclick({position:{x:350,y:22}});
        await page.locator('.mp-window-chrome-close').click();
        const ops=await page.evaluate(()=>calls.filter(c=>['Wm','Wt','Q'].includes(c)));
        assert.deepEqual(ops,['Wm','Wt','Q']);
        assert.deepEqual(errors,[]);
        console.log('PASS theme, opt-out, navigation, caption actions and small layout');
    }finally{await browser?.close();await room?.close()}
}
test().catch(e=>{console.error(e.message);process.exitCode=1});
