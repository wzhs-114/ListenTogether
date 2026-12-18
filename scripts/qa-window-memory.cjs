// Only the synthetic loopback provider is used. No profile or account is needed.
const {launchRoom} = require('./qa-webui-room.cjs');
const {spawn,execFileSync} = require('node:child_process');
const path = require('node:path');
const bin=path.resolve(__dirname,'../launcher/bin/ffmpeg.exe');
function fixtureData(args) {
    return execFileSync(bin,['-loglevel','error','-f','lavfi','-i',...args,'pipe:1'],
        {windowsHide:true,maxBuffer:1<<20}).toString('base64');
}
const cover='data:image/png;base64,'+fixtureData(['color=c=0x944028:s=640x640','-frames:v','1','-threads','1','-c:v','png','-f','image2pipe']);
function fixture(u,res){
    let data;
    if (u.pathname==='/song/detail')data={songs:[{id:101,name:'背景测试',ar:[{name:'QA'}],dt:55000,al:{picUrl:cover}}]};
    else if (u.pathname.startsWith('/song/url'))data={data:[{id:101,url:"https://qa-audio.example.invalid/101.wav"}]};
    else return false;
    res.setHeader('Content-Type','application/json');
    res.end(JSON.stringify({code:200,...data}));
    return true;
}
async function run(role,control) {
    const room=role==='player'?await launchRoom({fixture}):null;
    try {
        if (room) {
            const peer=await room.newPeer('测试','memory-peer');
            peer.send('/app/enqueue',{platform:'netease',musicId:'101'});
            await peer.state(s=>s.nowPlaying?.music.id==='101'&&!s.isLoading);
        }
        console.log(role,control?'control':'policy');
        const child=spawn(process.argv[2],['-test.v','-test.run','^TestHiddenMemoryPolicy$','-test.timeout','45s'],{
            cwd:path.resolve(__dirname,'../launcher'),windowsHide:true,stdio:'inherit',
            env:{...process.env,MUSICPARTY_TEST_MEMORY:role,MUSICPARTY_MEMORY_CONTROL:control?'1':'0',
                 MUSICPARTY_QA_ROOM:room?.baseUrl||''}});
        await new Promise((resolve,reject)=>{
            child.once('error',reject);
            child.once('exit',code=>code===0?resolve():reject(Error('WebView test exited '+code)));
        });
    } finally { await room?.close(); }
}
(async()=>{
    for (const role of process.argv[3]?[process.argv[3]]:['launcher','player']) {
        if (!process.argv[4])await run(role,true);
        await run(role,false);
    }
})().catch(e=>{console.error(e);process.exitCode=1});
