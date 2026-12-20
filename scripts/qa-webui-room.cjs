// Isolated integration check: synthetic provider, room, credentials and WebSocket peers.
// Setup: npm install --prefix .tools/qa ws
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const {spawn, spawnSync} = require('node:child_process');
const assert = require('node:assert/strict');
const WebSocket = require('../.tools/qa/node_modules/ws');
const root=path.resolve(__dirname,'..');
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
const admin='qa-admin-local-only', room='qa-room-local-only';
const runDir=fs.mkdtempSync(path.join(root,'.tools','qa-room-'));
const javaHome=(process.env.JAVA_HOME||fs.readFileSync(path.join(root,'.tools/java-home.txt'),'utf8')).trim();
const jar=path.resolve(process.env.MUSICPARTY_QA_JAR||path.join(root,'launcher/bin/server.jar'));
let child;const peers=[];let appPort;let provider;let mockBili=false;
async function waitFor(fn,label,ms=15000){const end=Date.now()+ms;while(Date.now()<end){const v=await fn();if(v)return v;await sleep(70);}throw Error('Timed out: '+label);}
async function api(endpoint,body,pwd=admin){
 const response=await fetch(`http://127.0.0.1:${appPort}${endpoint}`,{method:body===undefined?'GET':'POST',headers:{'Content-Type':'application/json','X-Admin-Password':pwd},body:body===undefined?undefined:JSON.stringify(body)});
 const text=await response.text();let data;try{data=JSON.parse(text);}catch{data=text;}return {status:response.status,data};
}
class Peer{
 constructor(name,token){this.name=name;this.token=token;this.states=[];this.events=[];this.frames=[];this.buffer='';}
 async connect(){
  this.ws=new WebSocket(`ws://127.0.0.1:${appPort}/ws`,['v12.stomp']);
  this.ws.on('error',e=>{this.error=e});
  this.ws.on('message',data=>{this.buffer+=data.toString();let end;while((end=this.buffer.indexOf('\0'))>=0){const raw=this.buffer.slice(0,end).replace(/^\n+/,'');this.buffer=this.buffer.slice(end+1);const split=raw.indexOf('\n\n');if(split<0)continue;const head=raw.slice(0,split).split('\n');const type=head.shift();const headers=Object.fromEntries(head.map(x=>{const i=x.indexOf(':');return[x.slice(0,i),x.slice(i+1)]}));let body;try{body=JSON.parse(raw.slice(split+2));}catch{body=raw.slice(split+2)};this.frames.push({type,headers,body});if(type==='CONNECTED')this.connected=true;if(type==='MESSAGE'){if(body&&Object.hasOwn(body,'isPaused'))this.states.push(body);else this.events.push(body);}}});
  await waitFor(()=>this.ws.readyState===1,'websocket open');
  this.frame('CONNECT',{'accept-version':'1.2',host:'127.0.0.1','heart-beat':'0,0','user-name':this.name,'user-token':this.token,'room-password':room});
  await waitFor(()=>this.connected,'STOMP connected');
  ['/topic/player/state','/user/queue/events','/app/user/me'].forEach((d,i)=>this.frame('SUBSCRIBE',{id:'s'+i,destination:d,ack:'auto'}));
  this.send('/app/player/resync');await this.state(()=>true);return this;
 }
 frame(type,headers,body=''){this.ws.send(type+'\n'+Object.entries(headers).map(([k,v])=>k+':'+v).join('\n')+'\n\n'+body+'\0');}
 send(destination,data={}){this.frame('SEND',{destination,'content-type':'application/json'},JSON.stringify(data));}
 state(predicate,from=0){return waitFor(()=>this.states.slice(from).find(predicate),'player state');}
 close(){if(this.ws)this.ws.terminate();}
}
async function freePort(){const s=http.createServer();await new Promise(r=>s.listen(0,'127.0.0.1',r));const p=s.address().port;await new Promise(r=>s.close(r));return p;}
async function start(){
 child=spawn(path.join(javaHome,'bin/java.exe'),['-jar',jar,'--app.tunnel-interruption-file=bin/remote-interrupted','--server.address=127.0.0.1',`--server.port=${appPort}`,'--logging.level.root=WARN',...(mockBili?['--app.music-api.bilibili.base-url=http://127.0.0.1:'+provider.address().port]:[]),'--logging.level.org.thornex.musicparty=INFO','--app.music-api.private-dj.mode=OFF',`--app.music-api.queue.persistence-file=${path.join(runDir,'queue.json')}`,'--app.music-api.queue.persistence-interval-ms=500'],{cwd:runDir,windowsHide:true,env:{...process.env,ADMIN_PASSWORD:admin,NETEASE_COOKIE:'MUSIC_U=synthetic-qa-only',NETEASE_API_URL:`http://127.0.0.1:${provider.address().port}`,BILIBILI_ENABLED:String(mockBili),BILIBILI_COOKIE:mockBili?'buvid3=fixture;bili_ticket=fixture':''}});
 const out=fs.createWriteStream(path.join(runDir,'server.log'),{flags:'a'});child.stdout.pipe(out);child.stderr.pipe(out);
 await waitFor(async()=>{if(child.exitCode!==null)throw Error('Java exited: '+child.exitCode);try{return(await api('/api/auth/status')).status===200}catch{return false}},'backend HTTP',45000);
}
async function stop(){for(const p of peers)p.close();peers.length=0;if(child&&child.exitCode===null){spawnSync('taskkill',['/PID',String(child.pid),'/T','/F'],{windowsHide:true,stdio:'ignore'});await waitFor(()=>child.exitCode!==null,'Java stop',8000);}child=undefined;}
async function launchRoom({fixture,bilibili=false}={}){
 mockBili=bilibili;
 provider=http.createServer((req,res)=>{const u=new URL(req.url,'http://localhost');if(fixture?.(u,res,provider.address().port))return;const id=u.searchParams.get('ids')||u.searchParams.get('id')||'101';let data;
 if(u.pathname==='/song/detail')data={songs:[{id:Number(id),name:'Synthetic '+id,ar:[{name:'QA Artist'}],dt:120000,al:{picUrl:'https://p1.music.126.net/qa-cover-'+id+'.png'}}]};
 else if(u.pathname.startsWith('/song/url'))data={data:[{id:Number(id),url:'https://qa-audio.example.invalid/'+id+'.wav'}]};
 else if(u.pathname==='/lyric'&&id==='103')data={nolyric:true};
 else if(u.pathname==='/lyric'&&id==='104')data={lrc:{lyric:''},tlyric:{lyric:''}};
 else if(u.pathname==='/lyric'&&id==='105')data={lrc:{lyric:'[00:00.00]Original only'}};
 else if(u.pathname==='/lyric')data={lrc:{lyric:'[00:00.00]First line\n[00:10.00]Second line'},tlyric:{lyric:'[00:00.00]第一行\n[00:10.00]第二行'}};
 else if(u.pathname==='/user/account')data={profile:{nickname:'Synthetic QA'}};else data={code:200,result:{songs:[]}};
 res.setHeader('Content-Type','application/json');res.end(JSON.stringify(data));});
 await new Promise(r=>provider.listen(0,'127.0.0.1',r));appPort=await freePort();try {await start();await api('/api/auth/setup',{password:room});} catch(e){await closeRoom();throw e;}
 return {baseUrl:`http://127.0.0.1:${appPort}`,admin,room,runDir,api,
  newPeer:async(name,token)=>{const p=await new Peer(name,token).connect();peers.push(p);return p;},
  close:closeRoom
 };
}
async function closeRoom(){await stop();if(provider)await new Promise(r=>{provider.close(r);provider.closeAllConnections()});provider=undefined;}
async function main(){
 await launchRoom();
 const a=await new Peer('QA-A','qa-token-a').connect(),b=await new Peer('QA-B','qa-token-b').connect(),guest=await new Peer('游客','qa-token-guest').connect();peers.push(a,b,guest);
 assert.equal(a.states.at(-1).isSeekLocked,true,'seek locked by default');
 const lyric=await api('/api/music/lyrics/netease/101');assert.equal(lyric.status,200);assert(lyric.data.original.includes('First line'));assert(lyric.data.translated.includes('第一行'));
 const old=await api('/api/music/lyric/netease/101');assert.equal(typeof old.data,'string');assert(old.data.includes('First line'));
 a.send('/app/enqueue',{platform:'netease',musicId:'101'});let s=await a.state(s=>s.nowPlaying?.music.id==='101'&&!s.isLoading);await b.state(s=>s.playbackId===a.states.at(-1).playbackId);
 const id=s.playbackId;assert(id,'playbackId supplied');
 let at=a.events.length;a.send('/app/control/seek',{playbackId:id,positionMs:25000});await waitFor(()=>a.events.slice(at).some(e=>JSON.stringify(e).includes('SEEK_LOCKED')),'member seek denied');
 assert.equal((await api('/api/admin/player/action',{action:'SEEK',playbackId:id,positionMs:25000},'wrong')).status,403);
 let ia=a.states.length,ib=b.states.length;assert.equal((await api('/api/admin/player/action',{action:'SEEK',playbackId:id,positionMs:25000})).status,200);
 const near=p=>p.nowPlaying?.currentPosition>=25000&&p.nowPlaying.currentPosition<28000;await Promise.all([a.state(near,ia),b.state(near,ib)]);console.log('PASS admin seek synchronizes two independent clients; members denied by default');
 await sleep(1100);await api('/api/admin/player/action',{action:'PAUSE'});await a.state(s=>s.isPaused);await api('/api/admin/player/action',{action:'SEEK',playbackId:id,positionMs:42000});s=await a.state(s=>s.isPaused&&s.nowPlaying?.currentPosition===42000);await sleep(300);a.send('/app/player/resync');await sleep(100);assert.equal(a.states.at(-1).nowPlaying.currentPosition,42000);console.log('PASS paused seek retains pause and position');
 await api('/api/admin/lock',{type:'SEEK',locked:false});await a.state(s=>s.isSeekLocked===false);ia=a.states.length;ib=b.states.length;a.send('/app/control/seek',{playbackId:id,positionMs:60000});await Promise.all([a.state(s=>s.nowPlaying?.currentPosition===60000,ia),b.state(s=>s.nowPlaying?.currentPosition===60000,ib)]);
 at=guest.events.length;guest.send('/app/control/seek',{playbackId:id,positionMs:80000});await waitFor(()=>guest.events.slice(at).some(e=>JSON.stringify(e).includes('SEEK_GUEST')),'guest seek denied');
 assert.equal((await api('/api/admin/player/action',{action:'SEEK',playbackId:id,positionMs:-1})).status,400);
 assert.equal((await api('/api/admin/player/action',{action:'SEEK',playbackId:'stale',positionMs:1000})).status,400);console.log('PASS unlocked member seek; guest, wrong password, stale and invalid requests rejected');
 // A reconnecting client receives the authoritative paused position.
 b.close();const reconnected=await new Peer('QA-B','qa-token-b').connect();peers.push(reconnected);assert.equal(reconnected.states.at(-1).nowPlaying.currentPosition,60000);
 a.send('/app/enqueue',{platform:'netease',musicId:'102'});await sleep(1200);await api('/api/admin/player/action',{action:'SKIP'});s=await a.state(s=>s.nowPlaying?.music.id==='102'&&!s.isLoading);assert.notEqual(s.playbackId,id);assert.equal((await api('/api/admin/player/action',{action:'SEEK',playbackId:id,positionMs:1000})).status,400);
 await sleep(900);await stop();await start();const c=await new Peer('QA-C','qa-token-c').connect();peers.push(c);assert.equal(c.states.at(-1).isSeekLocked,false);console.log('PASS song switch invalidates old ID, reconnect state and permission persistence');
 console.log('INTEGRATION PASS; synthetic logs: '+runDir);
}
module.exports={launchRoom,Peer,waitFor};
if(require.main===module)main().catch(e=>{console.error(e);process.exitCode=1;}).finally(async()=>{await stop();if(provider)await new Promise(r=>provider.close(r));});
