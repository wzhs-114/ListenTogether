// Run with the built release JAR (MUSICPARTY_QA_JAR), on loopback only.
// Trigger faults after successful enqueue, not before the song reaches the queue.
const assert = require('node:assert/strict');
const {launchRoom,waitFor} = require('./qa-webui-room.cjs');
const attempts=new Map(), fallback=new Set();
let secondMedia=false, slowMedia=false;
function fixture(u,res,port) {
 const id=u.searchParams.get('id'), bv=u.searchParams.get('bvid');
 const send=obj=>{res.setHeader('Content-Type','application/json');res.end(JSON.stringify(obj));return true;};
 if(u.pathname==='/search' && u.searchParams.get('keywords')==='slow')return true;
 if(u.pathname==='/song/url/v1'){
  const n=(attempts.get(id)||0)+1;attempts.set(id,n);if(n<2)return false;
  if(id==='202'||id==='205'){res.writeHead(204);res.end();return true;}
  if(id==='203')return send({data:[{url:null}]});
  if(id==='204')return true; // silent primary: leave time to use the secondary
 }
 if(u.pathname==='/song/url'){
  fallback.add(id);if(id==='205'){res.writeHead(204);res.end();return true;}
 }
 if(u.pathname==='/x/web-interface/view')return send({code:0,data:{cid:77,title:bv,duration:120,owner:{name:'QA'},pic:''}});
 if(u.pathname==='/x/player/playurl')return send({code:0,data:{dash:{audio:[{id:30280,baseUrl:'http://127.0.0.1:'+port+'/media/'+bv}]}}});
 if(u.pathname==='/media/BVqa101'){slowMedia=true;return true;}
 if(u.pathname==='/media/BVqa102'){secondMedia=true;res.end('fixture');return true;}
 return false;
}

(async()=>{
 const r=await launchRoom({bilibili:true,fixture});
 try {
  const peers=await Promise.all([r.newPeer('QA-A','qa-a'),r.newPeer('QA-B','qa-b')]);
  const [a]=peers;
  const add=(id,platform='netease')=>a.send('/app/enqueue',{platform,musicId:id});
  async function queued(id){await waitFor(async()=>{
   const from=a.states.length;a.send('/app/player/resync');
   return (await a.state(()=>true,from)).queue.some(q=>q.music.id===id);
  },'queued '+id);}
  const playing=id=>Promise.all(peers.map(p=>p.state(s=>s.nowPlaying?.music.id===id&&!s.isLoading)));
  const skip=async()=>assert.equal((await r.api('/api/admin/player/action',{action:'SKIP'})).status,200);
  add('101');await playing('101');
  // Unrelated search timeout and media stall must leave ordinary playback live.
  const search=r.api('/api/search/netease/slow');add('BVqa101','bilibili');await waitFor(()=>slowMedia,'first Bili media');add('BVqa102','bilibili');await queued('BVqa102');
  for(const id of ['202','203','204','205']){
   add(id);await queued(id);if(id==='205'){add('303');await queued('303');}await new Promise(r=>setTimeout(r,1100));await skip();
   if(id!=='205'){
    const states=await playing(id);assert(fallback.has(id));assert(states.every(s=>s.nowPlaying.music.url.startsWith('https://')));
   }else{
    await waitFor(()=>fallback.has(id),'second empty response');await playing('303');
   }
  }
  const response=await search;assert.equal(response.status,502);assert.match(response.data.message,/超时/);
  await waitFor(()=>secondMedia,'following Bili download without releasing the stalled request',30000);
  console.log('PASS: two clients recovered on primary 204/null/delay, skipped double-empty automatically; search bounded; stalled Bili download released its slot.');
 }finally{await r.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
