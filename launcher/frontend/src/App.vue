<script setup>
import { ref, onMounted, onUnmounted, reactive, computed, nextTick } from 'vue';
import { LoadConfig, SaveConfig, StartServices, StopServices, RestartServices, GetServiceStatuses, OpenPlayer, BeginNeteaseLogin, PollNeteaseLogin, CancelNeteaseLogin, CheckNeteaseAccount, LogoutNetease, GetShareAddresses, StartRemoteRoom, StopRemoteRoom, GetRemoteRoomState, JoinRemoteRoom, BeginBilibiliLogin, GetBilibiliLoginState, CancelBilibiliLogin } from './wailsjs/go/main/App';
import { EventsOn, ClipboardSetText } from './wailsjs/runtime';

const config = reactive({ serverIp:'0.0.0.0', serverPort:'8080', baseUrl:'http://localhost:8080', adminPassword:'', authorName:'ThorNex', backWords:'THORNEX', neteaseCookie:'', neteaseQuality:'exhigh', neteaseEnabled:true, neteaseApiPort:'3000', biliCookie:'', bilibiliEnabled:true, queueMaxSize:1000, queueHistorySize:50, queueMaxUserSongs:100, maxPlaylistImportSize:100, chatMaxHistorySize:1000, chatMinIntervalMs:1000, chatMaxMessageLength:200, cacheMaxSize:'1GB', authRateLimitEnabled:true, authMaxAttempts:5, authWindowSeconds:60, authBlockDuration:300, autoStart:false, openOnStart:true });
const logs=ref([]), logContainer=ref(null), activeTab=ref('basic');
const serviceStatuses=reactive({NETEASE_API:false,JAVA_SERVER:false,API_READY:false,JAVA_READY:false});
const remote=reactive({phase:'off',url:'',message:'远程房间未开启',running:false});
const isRunning=computed(()=>serviceStatuses.JAVA_SERVER);
const isJavaReady=computed(()=>serviceStatuses.JAVA_READY);
const isApiReady=computed(()=>serviceStatuses.API_READY);
const busy=ref(''), notice=ref(''), error=ref(''), fatal=ref(false), shareAddresses=ref([]);
const account=ref(null), restartRequired=ref(false), showCookie=ref(false), logoutConfirm=ref(false);
const qrVisible=ref(false), qrImage=ref(''), qrMessage=ref(''), qrExpired=ref(false), qrPreparing=ref(false);
const bili=reactive({phase:'idle',message:'',configured:false,restartRequired:false});
const biliPending=computed(()=>['opening','waiting','verifying'].includes(bili.phase));
const showBiliCookie=ref(false), biliDraft=ref(''), clearBiliCookie=ref(false);
const biliCard=ref(null);
const joinUrl=ref('');
let statusTimer, qrTimer, qrGeneration=0, disposeLogs, mounted=true, pollingStatus=false;
const systemUrl=computed(()=>`http://${config.serverIp==='0.0.0.0'||config.serverIp==='::'?'127.0.0.1':config.serverIp.includes(':')?`[${config.serverIp}]`:config.serverIp}:${config.serverPort}`);
// This card manages the host playback account only. The personal likes
// account used inside the player page has its own storage and is not shown or
// logged out here.
const accountText=computed(()=>account.value?.loggedIn?`房主播放账号：已登录 · ${account.value.nickname}`:account.value?'房主播放账号：登录已失效，请重新扫码':config.neteaseCookie?'房主播放账号：已保存登录凭证，可检查状态':'房主播放账号：尚未登录网易云');
const canLogout=computed(()=>!!(config.neteaseCookie||account.value?.loggedIn));
const QUALITY_LABELS={standard:'标准',higher:'较高',exhigh:'极高',lossless:'无损',hires:'高解析度'};
const qualityLabel=computed(()=>QUALITY_LABELS[config.neteaseQuality]||config.neteaseQuality||'未设置');
function report(e){ error.value=String(e?.message||e||'操作失败，请重试'); }
function setBiliState(next){
 if(next.phase==='success'&&bili.phase!=='success'){
  biliDraft.value='';clearBiliCookie.value=false;showBiliCookie.value=false;
 }
 Object.assign(bili,next);
}
async function refreshStatus(){
 if(pollingStatus)return;pollingStatus=true;
 try{
  const [services,room,login]=await Promise.all([GetServiceStatuses(),GetRemoteRoomState(),GetBilibiliLoginState()]);
  Object.assign(serviceStatuses,services);Object.assign(remote,room);setBiliState(login);
 }catch(e){report(e);}finally{pollingStatus=false;}
}
async function refreshAddresses(){shareAddresses.value=await GetShareAddresses();}
async function run(label,fn){if(busy.value||fatal.value)return;busy.value=label;error.value='';notice.value='';try{await fn();}catch(e){report(e);}finally{busy.value='';await refreshStatus();}}
onMounted(async()=>{
 disposeLogs=EventsOn('log',msg=>{
  logs.value.push({id:Date.now()+Math.random(),time:new Date().toLocaleTimeString(),text:msg});
  if(logs.value.length>500)logs.value.shift();
  setTimeout(()=>{if(logContainer.value)logContainer.value.scrollTop=logContainer.value.scrollHeight;},20);
 });
 try{Object.assign(config,await LoadConfig());await refreshAddresses();await refreshStatus();}catch(e){fatal.value=true;report(e);}
 statusTimer=setInterval(()=>{if(!busy.value)refreshStatus();},2000);
});
onUnmounted(()=>{mounted=false;qrGeneration++;clearInterval(statusTimer);clearTimeout(qrTimer);disposeLogs?.();});
async function save(){
 const draft=biliDraft.value.trim(), replace=clearBiliCookie.value||!!draft;
 await SaveConfig({...JSON.parse(JSON.stringify(config)),biliCookie:clearBiliCookie.value?'':draft},replace);
 if(replace){biliDraft.value='';clearBiliCookie.value=false;}
 await refreshAddresses();
}
const saveOnly=()=>run('保存配置',async()=>{await save();notice.value='配置已保存，上一份配置已自动备份。';if(isRunning.value)restartRequired.value=true;});
const toggleServices=()=>run(isRunning.value?'正在停止':'正在启动',async()=>{
 if(isRunning.value){await StopServices();restartRequired.value=false;}
 else{await save();await StartServices();restartRequired.value=false;await refreshStatus();notice.value=config.neteaseEnabled&&!isApiReady.value?'房间已开启；网易云暂不可用，B 站仍可点播。':'一起听已就绪，可以打开播放窗口。';}
});
const stopAll=()=>run('正在停止',async()=>{await StopServices();restartRequired.value=false;notice.value='后台服务已停止。';});
const applyRestart=()=>run('正在应用并重启',async()=>{const reopen=remote.running;await save();await RestartServices();restartRequired.value=false;if(reopen)await StartRemoteRoom();notice.value=reopen?'新配置已应用，远程邀请链接正在重新生成。':'新配置已应用。';});
const openWeb=()=>run('打开播放窗口',()=>OpenPlayer());
const copyLogs=()=>run('复制日志',async()=>{await ClipboardSetText(logs.value.map(l=>`[${l.time}] ${l.text}`).join('\n'));notice.value='日志已复制（登录凭证已隐藏）。';});
const copyAddress=(address)=>run('复制地址',async()=>{await ClipboardSetText(address);notice.value='地址已复制；对方还需要房间密码。';});
const startRemote=()=>run('正在开启远程房间',async()=>{
 if(restartRequired.value)throw new Error('请先应用并重启，再开启远程房间。');
 if(!isRunning.value){await save();await StartServices();}
 await StartRemoteRoom();notice.value='正在连接，邀请链接就绪后即可复制给朋友。';
});
const stopRemote=()=>run('正在关闭远程房间',async()=>{await StopRemoteRoom();notice.value='远程房间已关闭，本机听歌服务继续运行。';});
const joinRemote=()=>run('正在打开朋友的房间',async()=>{
  await JoinRemoteRoom(joinUrl.value);
  notice.value='已在本机独立播放窗口打开朋友的房间页面，请填写房间密码进入。';
});
const checkAccount=()=>run('正在检查登录',async()=>{await save();account.value=await CheckNeteaseAccount();notice.value=account.value.loggedIn?'房主播放账号有效。':'尚未登录或凭证已失效，请扫码登录。';});
function beginBiliLogin(){
 if(activeTab.value!=='api'){
  activeTab.value='api';
  nextTick(()=>biliCard.value?.scrollIntoView({block:'nearest'}));
 }
 if(biliPending.value)return;
 return run('打开 B 站登录',async()=>setBiliState(await BeginBilibiliLogin()));
}
const cancelBiliLogin=()=>run('取消 B 站登录',async()=>setBiliState(await CancelBilibiliLogin()));
async function beginLogin(){
 if(busy.value||fatal.value)return;
 logoutConfirm.value=false;
 qrVisible.value=true;qrImage.value='';qrExpired.value=false;qrMessage.value='正在准备登录二维码…';
 const generation=++qrGeneration;clearTimeout(qrTimer);
 qrPreparing.value=true;
 try{
  await run('准备扫码登录',async()=>{
   await save();const qr=await BeginNeteaseLogin();
   if(generation!==qrGeneration||!mounted)return;
   qrImage.value=qr.image;qrMessage.value='打开手机网易云音乐，扫一扫并确认登录';
   qrTimer=setTimeout(()=>pollQR(generation),2500);
  });
 }finally{
  // Only the QR preparation is cancellable while other actions stay guarded
  // by `busy`. A late result for a cancelled generation is ignored above.
  qrPreparing.value=false;
 }
 if(generation!==qrGeneration){error.value='';return;}
 if(error.value&&mounted){qrMessage.value=error.value;qrExpired.value=true;}
}
async function pollQR(generation){
 if(!mounted||generation!==qrGeneration||!qrVisible.value)return;
 try{
  const state=await PollNeteaseLogin();
  if(!mounted||generation!==qrGeneration)return;
  qrMessage.value=state.message;
  if(state.code===803){
   // The host credential was verified and persisted before Go reported 803.
   // Close the dialog for every success, including a rescan of the account
   // that is already logged in, and report the account explicitly.
   clearTimeout(qrTimer);qrGeneration++;
   const previousCookie=config.neteaseCookie;
   Object.assign(config,await LoadConfig());
   account.value=null;
   qrVisible.value=false;qrImage.value='';qrExpired.value=false;
   let verifyError=false;
   try{account.value=await CheckNeteaseAccount();}catch{verifyError=true;}
   const changed=config.neteaseCookie!==previousCookie;
   restartRequired.value=!!serviceStatuses.JAVA_SERVER&&changed;
   const parts=[state.message||'登录成功，登录凭证已保存'];
   if(account.value?.loggedIn)parts.push(`当前账号：${account.value.nickname}`);
   if(restartRequired.value)parts.push('新凭证将在“应用并重启”后用于播放。');
   if(verifyError)parts.push('账号状态暂未能验证。');
   notice.value=parts.join(' ');
   await refreshStatus();return;
  }
  if(state.code===800){
   qrExpired.value=true;qrImage.value='';qrMessage.value=state.message||'二维码已过期，请刷新';
   return;
  }
  qrTimer=setTimeout(()=>pollQR(generation),2500);
 }catch(e){if(generation===qrGeneration){qrMessage.value=String(e?.message||e);qrExpired.value=true;qrImage.value='';}}
}
async function closeLogin(){
 if(busy.value&&!qrPreparing.value)return;
 qrGeneration++;clearTimeout(qrTimer);qrVisible.value=false;qrImage.value='';qrMessage.value='';qrExpired.value=false;
 try{await CancelNeteaseLogin();}catch(e){report(e);}
}
async function logoutAccount(){
 if(busy.value||fatal.value)return;
 logoutConfirm.value=false;
 const hadCredential=!!config.neteaseCookie;
 const wasRunning=!!serviceStatuses.JAVA_SERVER;
 const hadValue=!!account.value;
 qrGeneration++;clearTimeout(qrTimer);qrVisible.value=false;qrImage.value='';qrMessage.value='';qrExpired.value=false;
 try{await CancelNeteaseLogin();}catch{}
 await run('正在退出登录',async()=>{
  const message=await LogoutNetease();
  Object.assign(config,await LoadConfig());
  account.value=null;
  restartRequired.value=wasRunning&&(hadCredential||hadValue);
  notice.value=message;
 });
}
</script>

<template>
  <div class="h-screen flex flex-col p-6 space-y-4 bg-medical-50 text-medical-900 overflow-hidden font-sans">
    <!-- 头部 -->
    <div class="flex justify-between items-end border-b-2 border-medical-900 pb-4">
      <div>
        <h1 class="text-3xl font-black tracking-tighter">MusicParty <span class="text-accent">一起听整合版</span></h1>
        <p class="text-[10px] font-mono text-medical-400 mt-1 uppercase tracking-widest">> 扫码登录 · 一键一起听</p>
      </div>
      <div class="flex items-center gap-6">
        <div v-if="isJavaReady" class="animate-in fade-in zoom-in duration-300">
           <button :disabled="!!busy || restartRequired" @click="openWeb" class="px-6 py-2 bg-accent text-white font-black text-xs chamfer-br shadow-lg hover:bg-black transition-all flex items-center gap-2">
             <span>打开播放窗口</span>
           </button>
        </div>
        <div v-else class="flex flex-col items-end">
          <span :class="isRunning ? 'text-green-600' : 'text-red-600'" class="text-xs font-black font-mono">
            {{ isRunning ? '● 在线' : '○ 离线' }}
          </span>
        </div>
      </div>
    </div>

    <div v-if="error" role="alert" class="p-3 bg-red-50 border border-red-200 text-red-700 text-sm whitespace-pre-line">{{ error }}</div>
    <div v-if="notice" role="status" class="p-3 bg-emerald-50 border border-emerald-200 text-emerald-800 text-sm">{{ notice }}</div>
    <div v-if="restartRequired || bili.restartRequired" class="flex justify-between items-center p-3 bg-amber-50 border border-amber-200 text-xs gap-4">
      <span>{{ restartRequired ? '配置已保存，需要重启一起听服务后生效。正在听歌的朋友会暂时断开。' : 'B 站凭证已保存。当前房间可以继续播放；方便时再重启以应用新凭证。' }}</span>
      <button :disabled="!!busy" @click="applyRestart" class="px-4 py-2 bg-medical-900 text-white font-bold shrink-0">应用并重启</button>
    </div>
    <!-- 主体内容 -->
    <div class="flex-1 min-h-0 flex gap-6">
      <!-- 左侧：设置 -->
      <div class="w-96 flex flex-col gap-4">
        <!-- 标签页 -->
        <div class="flex border-b border-medical-200">
          <button 
            v-for="tab in ['basic', 'api', 'advanced']" 
            :key="tab"
            @click="activeTab = tab"
            :class="activeTab === tab ? 'border-b-2 border-medical-900 font-black' : 'text-medical-400 font-bold'"
            class="px-4 py-2 text-xs uppercase transition-all"
          >
            {{ tab === 'basic' ? '基础' : tab === 'api' ? '接口' : '高级' }}
          </button>
        </div>

        <fieldset :disabled="!!busy || fatal || qrVisible" class="flex-1 min-h-0 overflow-y-auto pr-2 space-y-4 custom-scroll">
          <!-- 基础设置 -->
          <div v-if="activeTab === 'basic'" class="space-y-4">
            <div class="bg-white p-4 border border-medical-200 space-y-3">
              <div class="text-xs font-black">① 登录网易云音乐 · 房主播放账号</div>
              <p class="text-xs text-medical-500">{{ accountText }}</p>
              <div class="flex gap-2">
                <button @click="beginLogin" class="flex-1 py-2 bg-accent text-white text-sm font-bold">{{ config.neteaseCookie ? '重新扫码 / 换账号' : '扫码登录' }}</button>
                <button @click="checkAccount" class="px-3 py-2 border border-medical-200 text-xs">检查状态</button>
              </div>
              <button v-if="canLogout" @click="logoutConfirm=true" class="w-full py-2 border border-red-200 text-red-700 text-xs font-bold">退出房主播放账号</button>
              <div v-if="logoutConfirm" class="p-2 border border-amber-200 bg-amber-50 text-[11px] text-amber-900 space-y-2">
                <p>确认退出房主播放账号？将清除本机保存的网易云登录凭证及其配置备份，并退出来自该账号的本机收藏登录；聊天、队列与其他配置不受影响。正在运行的一起听不会被中断。</p>
                <div class="flex gap-2">
                  <button @click="logoutAccount" class="flex-1 py-1.5 bg-red-600 text-white font-bold">确认退出</button>
                  <button @click="logoutConfirm=false" class="flex-1 py-1.5 border border-medical-300 bg-white">取消</button>
                </div>
              </div>
              <p class="text-[11px] text-medical-400">扫码确认后自动保存，无需打开开发者工具或复制 Cookie。</p>
              <p class="text-[11px] text-medical-400">房主播放账号只用于后端播放与房主歌单；听歌页面里的本机个人收藏账号单独登录，互不覆盖。若个人收藏仍继承自房主账号，退出时会一并退出且不会自动重新继承。</p>
            </div>
            <div class="bg-white p-4 border border-medical-200 flex items-center justify-between gap-3">
              <div>
                <div class="text-xs font-black">哔哩哔哩 · 房主播放账号</div>
                <p class="mt-1 text-xs text-medical-500">{{ bili.configured ? '已保存登录凭证' : '尚未登录 B 站' }}</p>
              </div>
              <button @click="beginBiliLogin" class="shrink-0 px-3 py-2 border border-medical-300 text-xs font-bold">{{ biliPending ? '查看登录进度' : 'B 站扫码登录' }}</button>
            </div>
            <div class="bg-white p-4 border border-medical-200 space-y-3">
              <div class="flex items-center justify-between">
                <div class="text-xs font-black">音质 · 跟随房主播放账号</div>
                <span class="text-[10px] font-mono text-medical-400">上限</span>
              </div>
              <p class="text-lg font-black">{{ qualityLabel }}</p>
              <p class="text-[11px] text-medical-500">成员沿用房主统一音源：所有成员听到的音频都由房主播放账号统一解析，个人端不单独设置音质。</p>
              <p class="text-[11px] text-medical-500">修改需先“保存配置”，再点“应用并重启”才对播放生效。</p>
              <button @click="activeTab='api'" class="w-full py-2 border border-medical-300 text-xs font-bold">查看 / 调整房主播放音质</button>
            </div>
            <div class="bg-white p-4 border border-medical-200 space-y-3">
              <div class="text-xs font-black">② 邀请朋友一起听</div>
              <div class="space-y-2 p-3 bg-medical-50 border border-medical-200">
                <p class="text-xs font-bold">异地一起听</p>
                <p class="text-[11px] text-medical-500" role="status">{{ remote.message }}</p>
                <button v-if="!remote.running" :disabled="restartRequired" @click="startRemote" class="w-full py-2 bg-accent text-white text-sm font-bold">{{ remote.phase === 'error' ? '重新开启远程房间' : '开启远程房间' }}</button>
                <template v-else>
                  <p v-if="remote.url" class="text-xs break-all select-text">{{ remote.url }}</p>
                  <button v-if="remote.phase === 'ready'" :disabled="restartRequired" @click="copyAddress(remote.url)" class="w-full py-2 bg-accent text-white text-sm font-bold">复制远程邀请链接</button>
                  <button @click="stopRemote" class="w-full py-2 border border-medical-300 text-xs">{{ remote.phase === 'ready' ? '关闭远程房间' : '取消连接' }}</button>
                </template>
                <p class="text-[11px] text-medical-400">开启后，持有链接的人可访问听歌页面，请在页面设置房间密码。关闭或重开后需发送新的链接。</p>
              </div>
              <div class="space-y-2 p-3 bg-medical-50 border border-medical-200">
                <p class="text-xs font-bold">加入朋友的房间</p>
                <p class="text-[11px] text-medical-500">粘贴朋友发来的邀请链接。页面在本机打开，个人账号的点赞收藏只保存在本机，凭证不会发送给房主。</p>
                <input v-model.trim="joinUrl" placeholder="https://xxxx.trycloudflare.com" aria-label="朋友的房间邀请链接" class="w-full bg-white border border-medical-200 px-2 py-1.5 text-[11px] font-mono outline-none focus:border-medical-900" />
                <button :disabled="!joinUrl" @click="joinRemote" class="w-full py-2 bg-medical-900 text-white text-xs">加入朋友房间</button>
              </div>
              <button :disabled="!isJavaReady || restartRequired" @click="openWeb" class="w-full py-2 bg-medical-900 text-white text-xs">打开播放窗口</button>
              <p class="text-[11px] text-medical-500">本机：{{ systemUrl }}</p>
              <button v-for="address in shareAddresses" :key="address" :disabled="!isJavaReady || restartRequired" @click="copyAddress(address)" class="w-full text-left text-[11px] p-2 bg-medical-50 break-all">复制 {{ address }}</button>
              <p class="text-[11px] text-medical-400">同一网络可用局域网地址；异地使用上面的远程邀请链接。已有固定域名时，也可手动填写下方公网地址。</p>
            </div>
            <div class="bg-white p-4 border border-medical-200 shadow-sm space-y-4">
              <div class="space-y-1">
                <label class="text-[10px] font-bold text-medical-500 uppercase">监听地址</label>
                <p class="text-[9px] text-medical-400">保持 0.0.0.0 以允许所有设备访问</p>
                <input v-model="config.serverIp" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm font-mono outline-none focus:border-medical-900" />
              </div>
              <div class="space-y-1">
                <label class="text-[10px] font-bold text-medical-500 uppercase">服务端口</label>
                <input v-model="config.serverPort" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm font-mono outline-none focus:border-medical-900" />
              </div>
              <div class="space-y-1">
                <label class="text-[10px] font-bold text-medical-500 uppercase">公网访问地址 (Base URL)</label>
                <p class="text-[9px] text-medical-400">用于生成直播流链接，如 http://1.2.3.4:8080</p>
                <input v-model="config.baseUrl" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm font-mono outline-none focus:border-medical-900" />
              </div>
              <div class="space-y-1">
                <label class="text-[10px] font-bold text-medical-500 uppercase">管理员控制台密码</label>
                <input v-model="config.adminPassword" type="password" autocomplete="new-password" placeholder="请设置管理员密码" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm outline-none focus:border-medical-900" />
              </div>
            </div>
            <div class="bg-white p-4 border border-medical-200 shadow-sm space-y-4">
              <div class="space-y-1">
                <label class="text-[10px] font-bold text-medical-500 uppercase">作者名称</label>
                <input v-model="config.authorName" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm outline-none focus:border-medical-900" />
              </div>
              <div class="space-y-1">
                <label class="text-[10px] font-bold text-medical-500 uppercase">装饰文字</label>
                <input v-model="config.backWords" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm outline-none focus:border-medical-900" />
              </div>
            </div>
          </div>

          <!-- 接口设置 -->
          <div v-if="activeTab === 'api'" class="space-y-4">
            <div class="bg-white p-4 border border-medical-200 shadow-sm space-y-4">
              <div class="flex items-center justify-between border-b border-medical-100 pb-2 mb-2">
                <h3 class="text-[10px] font-black uppercase">网易云音乐 (Netease)</h3>
                <input type="checkbox" v-model="config.neteaseEnabled" class="w-4 h-4 accent-medical-900" />
              </div>
              <div class="space-y-4" :class="!config.neteaseEnabled ? 'opacity-40 grayscale pointer-events-none' : ''">
                <button @click="beginLogin" class="w-full py-2 bg-accent text-white font-bold text-sm">扫码登录网易云</button>
                <label class="flex gap-2 items-center text-xs"><input type="checkbox" v-model="showCookie" />显示手动 Cookie 输入</label>
                <div v-if="showCookie" class="space-y-1">
                  <label class="text-[10px] font-bold text-medical-500 uppercase">账号 Cookie（仅保存在本机）</label>
                  <textarea v-model="config.neteaseCookie" placeholder="用于获取高清音质和私人歌单" rows="3" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-[10px] font-mono outline-none focus:border-medical-900 resize-none"></textarea>
                </div>
                <div class="space-y-1">
                  <label class="text-[10px] font-bold text-medical-500 uppercase">房主播放音质上限</label>
                  <select v-model="config.neteaseQuality" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm outline-none focus:border-medical-900">
                    <option value="standard">标准</option>
                    <option value="higher">较高</option>
                    <option value="exhigh">极高</option>
                    <option value="lossless">无损</option>
                    <option value="hires">高解析度</option>
                  </select>
                  <p class="text-[11px] text-medical-500 leading-relaxed">这是房主播放账号的解析上限，不是每位成员的独立音质；所有成员沿用房主统一音源，个人端不单独设置。</p>
                  <p class="text-[11px] text-medical-500 leading-relaxed">选择后先点“保存配置”，再点“应用并重启”才对播放生效；正在听歌的朋友会暂时断开。</p>
                  <p class="text-[11px] text-medical-500 leading-relaxed">实际可用音质取决于房主网易云账号的会员权益与具体歌曲的版权授权；即使账号是会员／SVIP，也不保证每首歌都能达到所选上限。</p>
                </div>
              </div>
            </div>
            <div ref="biliCard" class="bg-white p-4 border border-medical-200 shadow-sm space-y-3">
              <div class="flex items-center justify-between border-b border-medical-100 pb-2 mb-2">
                <h3 class="text-xs font-black">哔哩哔哩 · 房主播放账号</h3>
                <label class="flex items-center gap-2 text-xs text-medical-700">启用音源
                  <input type="checkbox" v-model="config.bilibiliEnabled" class="w-4 h-4 accent-medical-900" />
                </label>
              </div>
              <p role="status" :class="bili.phase==='failed' ? 'text-red-700' : 'text-medical-700'" class="text-xs leading-relaxed">
                {{ bili.message || (bili.configured ? '已保存登录凭证，可重新扫码换账号。' : '在 B 站官方窗口扫码确认，仅为本机房间保存凭证。') }}
              </p>
              <button v-if="!biliPending" @click="beginBiliLogin" class="w-full min-h-11 py-2 bg-accent text-white font-bold text-sm">{{ bili.configured ? '重新扫码 / 换账号' : 'B 站扫码登录' }}</button>
              <button v-else @click="cancelBiliLogin" class="w-full min-h-11 py-2 border border-medical-300 text-sm font-bold">取消登录</button>
              <p v-if="!config.bilibiliEnabled" class="text-xs text-medical-500">当前未启用 B 站音源；启用并保存设置后才能在房间使用。</p>
              <button type="button" @click="showBiliCookie=!showBiliCookie" :aria-expanded="showBiliCookie" aria-controls="bili-cookie-manual" class="text-xs font-bold text-medical-700 underline underline-offset-2">手动填写 Cookie</button>
              <div v-if="showBiliCookie" id="bili-cookie-manual" class="space-y-2">
                <label for="bili-cookie" class="block text-xs font-bold text-medical-700">新的 B 站 Cookie</label>
                <input id="bili-cookie" v-model="biliDraft" :disabled="biliPending || clearBiliCookie" type="password" autocomplete="off" placeholder="完整 Cookie 串（含 SESSDATA）" class="w-full bg-medical-50 border border-medical-200 px-2 py-2 text-xs font-mono focus:border-medical-900" />
                <label v-if="bili.configured" class="flex items-center gap-2 text-xs"><input v-model="clearBiliCookie" :disabled="biliPending" type="checkbox" />保存时清除已有 B 站 Cookie</label>
                <p class="text-xs text-medical-500">填好后点“保存配置”。留空保留原有登录。</p>
              </div>
            </div>
          </div>

          <!-- 高级设置 -->
          <div v-if="activeTab === 'advanced'" class="space-y-4">
            <div class="bg-white p-4 border border-medical-200 space-y-3 text-xs">
              <label class="flex items-center gap-2"><input type="checkbox" v-model="config.openOnStart" />服务就绪后自动打开听歌页面</label>
              <label class="flex items-center gap-2"><input type="checkbox" v-model="config.autoStart" />打开启动器时自动启动服务</label>
              <label class="block">网易云接口端口<input v-model="config.neteaseApiPort" class="w-full mt-1 border p-2" /></label>
              <p class="text-medical-400">修改接口端口前请先停止所有服务。</p>
            </div>
            <div class="bg-white p-4 border border-medical-200 shadow-sm space-y-3">
              <h3 class="text-[10px] font-black border-b border-medical-100 pb-1 mb-2">播放队列控制</h3>
              <div class="grid grid-cols-2 gap-3">
                <div class="space-y-1">
                  <label class="text-[9px] font-bold text-medical-400 uppercase">队列最大歌曲上限</label>
                  <input v-model.number="config.queueMaxSize" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
                </div>
                <div class="space-y-1">
                  <label class="text-[9px] font-bold text-medical-400 uppercase">历史记录歌曲上限</label>
                  <input v-model.number="config.queueHistorySize" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
                </div>
                <div class="space-y-1">
                  <label class="text-[9px] font-bold text-medical-400 uppercase">单人歌曲上限</label>
                  <input v-model.number="config.queueMaxUserSongs" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
                </div>
                <div class="space-y-1">
                  <label class="text-[9px] font-bold text-medical-400 uppercase">歌单导入上限</label>
                  <input v-model.number="config.maxPlaylistImportSize" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
                </div>
              </div>
            </div>

            <div class="bg-white p-4 border border-medical-200 shadow-sm space-y-3">
              <h3 class="text-[10px] font-black border-b border-medical-100 pb-1 mb-2">聊天室限制</h3>
              <div class="grid grid-cols-2 gap-3">
                <div class="space-y-1">
                  <label class="text-[9px] font-bold text-medical-400 uppercase">消息历史条数</label>
                  <input v-model.number="config.chatMaxHistorySize" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
                </div>
                <div class="space-y-1">
                  <label class="text-[9px] font-bold text-medical-400 uppercase">发言间隔(毫秒)</label>
                  <input v-model.number="config.chatMinIntervalMs" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
                </div>
                <div class="space-y-1">
                  <label class="text-[9px] font-bold text-medical-400 uppercase">消息最大长度</label>
                  <input v-model.number="config.chatMaxMessageLength" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
                </div>
              </div>
            </div>

            <div class="bg-white p-4 border border-medical-200 shadow-sm space-y-3">
              <h3 class="text-[10px] font-black border-b border-medical-100 pb-1 mb-2">存储与安全</h3>
              <div class="space-y-1">
                <label class="text-[9px] font-bold text-medical-400 uppercase">音乐缓存上限</label>
                <input v-model="config.cacheMaxSize" class="w-full bg-medical-50 border border-medical-200 px-2 py-1 text-xs outline-none" />
              </div>
              <div class="flex items-center gap-2 pt-2">
                <input type="checkbox" v-model="config.authRateLimitEnabled" id="rateLimit" class="w-4 h-4 accent-medical-900" />
                <label for="rateLimit" class="text-[10px] font-bold text-medical-600">启用进入尝试频率限制</label>
              </div>
            </div>
          </div>
        </fieldset>

        <!-- 操作按钮 -->
        <div class="flex gap-2 text-xs">
          <button :disabled="!!busy || fatal || qrVisible" @click="saveOnly" class="flex-1 p-2 border border-medical-300 bg-white">保存配置</button>
          <button v-if="serviceStatuses.NETEASE_API && !isRunning" :disabled="!!busy || qrVisible" @click="stopAll" class="flex-1 p-2 border border-medical-300 bg-white">停止后台服务</button>
        </div>
        <button
          :disabled="!!busy || fatal || qrVisible"
          @click="toggleServices"
          :class="isRunning ? 'bg-red-600 hover:bg-red-700 shadow-red-100' : 'bg-medical-900 hover:bg-black shadow-medical-200'"
          class="w-full py-3 text-white font-black text-xl transition-all chamfer-br active:scale-95 shadow-lg"
        >
          {{ busy || (isRunning ? '停止一起听' : '启动一起听') }}
        </button>
      </div>

      <!-- 右侧：日志 -->
      <div class="flex-1 flex flex-col bg-medical-900 chamfer-br p-4 overflow-hidden border-2 border-medical-900 shadow-inner relative">
        <div class="flex justify-between items-center mb-2 border-b border-white/10 pb-2">
          <div class="flex items-center gap-4">
            <span class="text-[10px] font-mono text-white/40 uppercase tracking-widest">运行状态与日志</span>
            <button @click="copyLogs" class="text-[10px] font-bold text-accent hover:underline decoration-accent-500 underline-offset-4">复制日志</button>
          </div>
          <div class="flex gap-4">
             <div class="flex items-center gap-1.5">
               <span class="w-1.5 h-1.5 rounded-full" :class="serviceStatuses.NETEASE_API ? 'bg-green-500 shadow-[0_0_8px_#22c55e]' : 'bg-white/20'"></span>
               <span class="text-[9px] font-mono text-white/60">网易云 API</span>
             </div>
             <div class="flex items-center gap-1.5">
               <span class="w-1.5 h-1.5 rounded-full" :class="serviceStatuses.JAVA_SERVER ? 'bg-green-500 shadow-[0_0_8px_#22c55e]' : 'bg-white/20'"></span>
               <span class="text-[9px] font-mono text-white/60">后端服务</span>
             </div>
          </div>
        </div>
        <div ref="logContainer" class="flex-1 overflow-y-auto space-y-1 terminal-scroll">
          <div v-for="log in logs" :key="log.id" class="text-[11px] font-mono leading-relaxed">
            <span class="text-white/20 mr-2">[{{ log.time }}]</span>
            <span :class="{
              'text-white/80': !log.text.includes('ERROR') && !log.text.includes('SYSTEM'),
              'text-red-400 font-bold': log.text.includes('ERROR'),
              'text-accent': log.text.includes('SYSTEM'),
              'text-blue-300': log.text.includes('DEBUG')
            }">{{ log.text }}</span>
          </div>
        </div>
      </div>
    </div>

    <div v-if="qrVisible" class="fixed inset-0 z-50 bg-medical-900/50 flex items-center justify-center p-6" role="dialog" aria-modal="true" aria-labelledby="qr-title">
      <div class="bg-white p-7 w-full max-w-sm shadow-xl border border-medical-200 text-center space-y-4">
        <h2 id="qr-title" class="text-xl font-black">扫码登录网易云</h2>
        <p class="text-xs text-medical-500">使用手机网易云音乐扫码，确认你要使用的账号。</p>
        <img v-if="qrImage" :src="qrImage" alt="网易云登录二维码" class="w-60 h-60 mx-auto" />
        <div v-else class="min-h-24 flex items-center justify-center text-medical-400">{{ qrExpired ? '二维码已失效，请刷新' : busy ? '正在准备…' : '正在获取二维码…' }}</div>
        <p role="status" class="text-sm font-bold break-words whitespace-pre-line">{{ qrMessage }}</p>
        <p class="text-[11px] text-medical-500">扫码后若一直停在“等待扫码”，请先刷新二维码再扫；刷新会立即作废旧二维码，旧轮询不会再保存凭证。同一账号重新扫码也会明确提示。</p>
        <p class="text-xs text-medical-400">房主播放账号的登录凭证只保存到本机配置。会员歌曲及音质取决于该账号权益。</p>
        <div class="flex gap-3">
          <button :disabled="!!busy" @click="beginLogin" class="flex-1 p-2 bg-accent text-white font-bold">刷新二维码</button>
          <button :disabled="!!busy&&!qrPreparing" @click="closeLogin" class="flex-1 p-2 border border-medical-300">{{ qrImage||qrPreparing ? '取消' : '关闭' }}</button>
        </div>
      </div>
    </div>
    <!-- 状态栏 -->
    <div class="flex justify-between items-center px-4 py-2 bg-white border border-medical-200 text-[10px] font-mono shadow-sm">
      <div class="flex gap-6">
        <div class="flex items-center gap-2">
          <span class="text-medical-400">网易云服务:</span>
          <span :class="serviceStatuses.NETEASE_API ? 'text-green-600 font-bold' : 'text-medical-300'">
            {{ serviceStatuses.NETEASE_API ? (isApiReady ? '已运行' : '启动中') : '已停止' }}
          </span>
        </div>
        <div class="flex items-center gap-2">
          <span class="text-medical-400">后端主服务:</span>
          <span :class="serviceStatuses.JAVA_SERVER ? 'text-green-600 font-bold' : 'text-medical-300'">
            {{ serviceStatuses.JAVA_SERVER ? (isJavaReady ? '就绪' : '启动中') : '已停止' }}
          </span>
        </div>
      </div>
      <div class="flex items-center gap-4 text-medical-400">
        <span>架构: X64</span>
        <span>平台: Windows</span>
        <span class="text-medical-900 font-bold">一起听整合版</span>
      </div>
    </div>
  </div>
</template>

<style>
button:disabled { opacity: .45; cursor: not-allowed; }
input, textarea { user-select: text; }

.terminal-scroll::-webkit-scrollbar, .custom-scroll::-webkit-scrollbar {
  width: 4px;
}
.terminal-scroll::-webkit-scrollbar-track, .custom-scroll::-webkit-scrollbar-track {
  background: transparent;
}
.terminal-scroll::-webkit-scrollbar-thumb, .custom-scroll::-webkit-scrollbar-thumb {
  background: rgba(0, 0, 0, 0.1);
}
.terminal-scroll::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.1);
}

.chamfer-br {
  clip-path: polygon(0 0, 100% 0, 100% calc(100% - 15px), calc(100% - 15px) 100%, 0 100%);
}

@keyframes slide-in-from-bottom {
  from { transform: translateY(100%); opacity: 0; }
  to { transform: translateY(0); opacity: 1; }
}

.animate-in {
  animation: slide-in-from-bottom 0.4s cubic-bezier(0.16, 1, 0.3, 1);
}
</style>
