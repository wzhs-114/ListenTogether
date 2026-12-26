<script setup>
import { ref, onMounted, onUnmounted, reactive, computed, nextTick } from 'vue';
import { Link2, ArrowRight, ShieldCheck, SlidersHorizontal, Settings, Activity, ExternalLink } from 'lucide-vue-next';
import brandMark from '../../../music-party-web/public/icons/listen-together.svg';
import { LoadConfig, SaveConfig, StartServices, StopServices, RestartServices, GetServiceStatuses, OpenPlayer, BeginNeteaseLogin, PollNeteaseLogin, CancelNeteaseLogin, CheckNeteaseAccount, LogoutNetease, GetShareAddresses, StartRemoteRoom, StopRemoteRoom, GetRemoteRoomState, JoinRemoteRoom, BeginBilibiliLogin, GetBilibiliLoginState, CancelBilibiliLogin, GetVaultStatus, ImportLegacyCredentials } from './wailsjs/go/main/App';
import ThemeSwitch from './components/ThemeSwitch.vue';
import LauncherDialog from './components/LauncherDialog.vue';
import StatusNotes from './components/StatusNotes.vue';
import '../../../music-party-web/src/assets/coast/coast.css';
import AdvancedSettings from './components/AdvancedSettings.vue';
import NetworkPanel from './components/NetworkPanel.vue';
import { CheckRemoteNetwork, CheckForUpdate, GetUpdateVersion, CancelUpdate } from './wailsjs/go/main/App';
import { EventsOn, ClipboardGetText, ClipboardSetText, BrowserOpenURL } from './wailsjs/runtime';

const config = reactive({ serverIp:'0.0.0.0', serverPort:'8080', baseUrl:'http://localhost:8080', adminPassword:'', authorName:'Vzhs', backWords:'Vzhs', neteaseCookie:'', neteaseQuality:'exhigh', neteaseEnabled:true, neteaseApiPort:'3000', biliCookie:'', bilibiliEnabled:true, queueMaxSize:1000, queueHistorySize:50, queueMaxUserSongs:100, maxPlaylistImportSize:100, chatMaxHistorySize:1000, chatMinIntervalMs:1000, chatMaxMessageLength:200, cacheMaxSize:'1GB', authRateLimitEnabled:true, authMaxAttempts:5, authWindowSeconds:60, authBlockDuration:300, autoStart:false, openOnStart:true });
const logs=ref([]), logContainer=ref(null), activeTab=ref('');
const serviceStatuses=reactive({NETEASE_API:false,JAVA_SERVER:false,API_READY:false,JAVA_READY:false});
const remote=reactive({phase:'off',url:'',message:'远程房间未开启',running:false});
const remoteHint=computed(()=>{
 if(remote.phase!=='error')return remote.message;
 if(remote.stage==='edge')return '已分配链接，但隧道连接失败。请检测 7844 端口。';
 if(remote.message.includes('HTTP 429'))return '申请受限（HTTP 429）。建议等 15 分钟，或检查代理。';
 if(remote.stage==='invite' && remote.proxy)return '通过系统代理申请失败，请检测代理连接。';
 return remote.message;
});
const network=reactive({busy:false, error:'', checks:[], time:''});
async function checkNetwork(){
 if(network.busy)return;
 network.busy=true;network.error='';
 try{
  const result=await CheckRemoteNetwork();
  network.checks=result.checks;
  network.time=new Date().toLocaleTimeString('zh-CN',{hour12:false});
 }catch(e){network.error=String(e?.message||e||'检测失败，请重试');}
 finally{network.busy=false;}
}
function showNetwork(){openPanel('network');checkNetwork();}
const updates=reactive({version:'',mode:'auto',busy:false,status:'',message:'',failure:''});
let updateRun=0;
async function checkUpdates(download=false){
 if(updates.busy||!updates.version)return;
 const id=++updateRun;
 updates.busy=true;updates.failure='';
 try{
  const {status,version}=await CheckForUpdate(download);
  if(id!==updateRun)return;
  updates.status=status;
  updates.message={
   available:'发现新版本 v'+version,
   ready:'v'+version+' 已校验，退出启动器后安装',
   current:'当前已是最新版本',
   full:'v'+version+' 需要下载完整包'
  }[status];
 }catch(e){if(id===updateRun)updates.failure=String(e?.message||e);}
 finally{if(id===updateRun)updates.busy=false;}
}
async function initUpdates(){
 if(typeof window.go?.main?.App?.GetUpdateVersion!=='function')return;
 updates.version=await GetUpdateVersion();
 if(!updates.version)return;
 const mode=localStorage.getItem('listen-update-mode');
 if(['manual','notify','auto'].includes(mode))updates.mode=mode;
 if(updates.mode!=='manual')checkUpdates(updates.mode==='auto');
}
async function changeUpdates(){
 ++updateRun;
 updates.busy=true;
 try{
  await CancelUpdate();
  localStorage.setItem('listen-update-mode',updates.mode);
  updates.status=updates.message=updates.failure='';
 }catch{updates.failure='更新设置未能保存。';}
 finally{updates.busy=false;}
}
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
const joinUrl=ref(''), joinInput=ref(null), joinError=ref('');
const passwordSaved=ref(false), startingLocal=ref(false);
const vaultStatus=ref(null);
const side = ref('guest');
const visibleError=computed(()=>error.value || vaultStatus.value?.credentialWarning || '');
const canImportLegacy=()=>typeof window.go?.main?.App?.ImportLegacyCredentials==='function';
const guestProfile=computed(()=>[
 vaultStatus.value?.preferredNickname && '常用称呼：'+vaultStatus.value.preferredNickname,
 vaultStatus.value?.hasPersonalAccount && '已保存个人红心账号',
].filter(Boolean).join(' · '));
async function refreshVault(announce=false){
 if(typeof window.go?.main?.App?.GetVaultStatus!=='function')return;
 vaultStatus.value=await GetVaultStatus();
 if(announce && vaultStatus.value.autoImportedFrom && !vaultStatus.value.credentialWarning){
  notice.value=(config.neteaseCookie || bili.configured || vaultStatus.value.hasPersonalAccount)
   ? '已自动继承旧版账号口令与配置，今后更新版本将自动沿用本机口令仓，无需重新扫码。'
   : '已自动继承旧版本机设置，今后更新版本将自动沿用。';
 }
}
const onLauncherFocus=()=>{refreshVault().catch(report);};
async function importLegacy(){
 if(busy.value || qrVisible.value || !canImportLegacy())return;
 busy.value='选择旧版文件夹';
 try{
  const result=await ImportLegacyCredentials();
  if(result.cancelled)return;
  error.value='';notice.value=result.summary;
  if(result.configImported){
   Object.assign(config,await LoadConfig());fatal.value=false;
   passwordSaved.value=!!config.adminPassword;account.value=null;
   biliDraft.value='';clearBiliCookie.value=false;showCookie.value=false;
   if(!result.restartRequired)rememberEndpoint();
   await refreshAddresses();
  }
  restartRequired.value ||= result.restartRequired;
  await refreshVault();await refreshStatus();
 }catch(e){report(e);}finally{busy.value='';}
}
// Unsaved edits in settings must not relabel a listening endpoint.
const endpoint=reactive({ip:config.serverIp,port:config.serverPort});
function rememberEndpoint(){endpoint.ip=config.serverIp;endpoint.port=config.serverPort;}
const hosting=computed(()=>isRunning.value || remote.running);
const locked=computed(()=>!!busy.value || fatal.value || qrVisible.value);
const serviceBadge=computed(()=>isJavaReady.value ? '本机服务已就绪 · 端口 ' + endpoint.port
 : startingLocal.value || isRunning.value ? '正在启动服务…' : '本机服务未启动');
async function pasteInvite(){
 try {
  const text=await ClipboardGetText();
  if(text?.trim()){joinUrl.value=text.trim();joinError.value='';}
  else joinError.value='剪贴板里没有邀请链接。';
 } catch { joinError.value='读取剪贴板失败，请用 Ctrl+V 粘贴邀请链接。'; }
 joinInput.value?.focus();
}
async function openPanel(name, focusId){
 activeTab.value=name;
 await nextTick();
 if(name==='logs' && logContainer.value)logContainer.value.scrollTop=logContainer.value.scrollHeight;
 if(focusId)document.getElementById(focusId)?.focus();
}
async function startLocal(){
 startingLocal.value=true;
 try { await StartServices();rememberEndpoint(); } finally { startingLocal.value=false; }
}
let statusTimer, qrTimer, qrGeneration=0, disposeLogs, mounted=true, pollingStatus=false;
const systemUrl=computed(()=>`http://${endpoint.ip==='0.0.0.0'||endpoint.ip==='::'?'127.0.0.1':endpoint.ip.includes(':')?`[${endpoint.ip}]`:endpoint.ip}:${endpoint.port}`);
// This card manages the host playback account only. The personal likes
// account used inside the player page has its own storage and is not shown or
// logged out here.
const accountText=computed(()=>account.value?.loggedIn?`已登录 · ${account.value.nickname}`:account.value?'登录已失效，请重新扫码':config.neteaseCookie?'已保存凭证，可检查状态':'尚未登录网易云');
const canLogout=computed(()=>!!(config.neteaseCookie||account.value?.loggedIn));
const QUALITY_LABELS={standard:'标准',higher:'较高',exhigh:'极高',lossless:'无损',hires:'高解析度'};
const qualityLabel=computed(()=>QUALITY_LABELS[config.neteaseQuality]||config.neteaseQuality||'未设置');
function report(e){ error.value=String(e?.message||e||'操作失败，请重试'); }
function setBiliState(next){
 if(next.phase==='success'&&bili.phase!=='success'){
  biliDraft.value='';clearBiliCookie.value=false;showBiliCookie.value=false;
  refreshVault().catch(report);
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
  if(!document.hidden&&logContainer.value)nextTick(()=>{if(logContainer.value)logContainer.value.scrollTop=logContainer.value.scrollHeight;});
 });
 try{Object.assign(config,await LoadConfig());passwordSaved.value=!!config.adminPassword;rememberEndpoint();await refreshAddresses();await refreshStatus();if(hosting.value)side.value='host';}catch(e){fatal.value=true;report(e);}
 try{await refreshVault(true);}catch(e){report(e);}
 if(!mounted)return;
 initUpdates().catch(()=>{updates.failure='无法读取更新设置。';});
 window.addEventListener('focus',onLauncherFocus);
 document.addEventListener('visibilitychange',syncStatusTimer);
 syncStatusTimer();
});
function syncStatusTimer(event){
 clearInterval(statusTimer);
 if(document.hidden)return;
 if(event && !busy.value)refreshStatus();
 statusTimer=setInterval(()=>{if(!busy.value&&!document.hidden)refreshStatus();},2000);
}
onUnmounted(()=>{document.removeEventListener('visibilitychange',syncStatusTimer);mounted=false;qrGeneration++;clearInterval(statusTimer);clearTimeout(qrTimer);disposeLogs?.();window.removeEventListener('focus',onLauncherFocus);});
async function save(){
 const draft=biliDraft.value.trim(), replace=clearBiliCookie.value||!!draft;
 await SaveConfig({...JSON.parse(JSON.stringify(config)),biliCookie:clearBiliCookie.value?'':draft},replace);
 passwordSaved.value=!!config.adminPassword;
 if(!isRunning.value)rememberEndpoint();
 if(replace){biliDraft.value='';clearBiliCookie.value=false;}
 if(vaultStatus.value?.credentialWarning)await refreshVault();
 await refreshAddresses();
}
const saveOnly=()=>run('保存配置',async()=>{await save();if(isRunning.value)restartRequired.value=true;else notice.value='配置已保存，上一份配置已自动备份。';});
const toggleServices=()=>run(isRunning.value?'正在停止':'正在启动',async()=>{
 if(isRunning.value){await StopServices();restartRequired.value=false;}
 else{await save();await startLocal();restartRequired.value=false;await refreshStatus();notice.value=config.neteaseEnabled&&!isApiReady.value?'房间已开启；网易云暂不可用，B 站仍可点播。':'一起听已就绪，可以打开播放窗口。';}
});
const stopAll=()=>run('正在停止',async()=>{await StopServices();restartRequired.value=false;notice.value='后台服务已停止。';});
const applyRestart=()=>run('正在应用并重启',async()=>{const reopen=remote.running;await save();await RestartServices();rememberEndpoint();restartRequired.value=false;if(reopen)await StartRemoteRoom();notice.value=reopen?'新配置已应用，请在远程邀请就绪后复制新链接。':'新配置已应用。';});
const openWeb=()=>run('打开播放窗口',()=>OpenPlayer());
const copyLogs=()=>run('复制日志',async()=>{await ClipboardSetText(logs.value.map(l=>`[${l.time}] ${l.text}`).join('\n'));notice.value='日志已复制（登录凭证已隐藏）。';});
const copyAddress=(address)=>run('复制地址',async()=>{await ClipboardSetText(address);notice.value='地址已复制；对方还需要房间密码。';});
const startRemote=()=>run('正在开启远程房间',async()=>{
 if(restartRequired.value)throw new Error('请先应用并重启，再开启远程房间。');
 if(!isRunning.value){await save();await startLocal();}
 await StartRemoteRoom(); // The invitation card shows the tunnel's live message.
});
const stopRemote=()=>run('正在关闭远程房间',async()=>{await StopRemoteRoom();notice.value='远程房间已关闭，本机听歌服务继续运行。';});
async function joinRemote(){
 if (locked.value) return;
 if (!joinUrl.value) { joinError.value='请先填写邀请链接或局域网地址'; joinInput.value?.focus(); return; }
 await run('正在打开朋友的房间',async()=>{
  joinError.value='';
  try{await JoinRemoteRoom(joinUrl.value);}catch(e){joinError.value=String(e?.message||e);return;}
  notice.value='已在本机独立播放窗口打开朋友的房间页面，如有房间密码，请在播放窗口内输入。';
});if(joinError.value){await nextTick();joinInput.value?.focus();}}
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
   await save();
   if(generation!==qrGeneration||!mounted)return;
   const qr=await BeginNeteaseLogin();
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
   await refreshVault();await refreshStatus();return;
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
  await refreshVault();
 });
}
</script>

<template>
  <div class="launcher coast h-screen flex flex-col overflow-hidden bg-canvas text-content">
    <header class="topbar" :inert="(activeTab || qrVisible || logoutConfirm) ? '' : undefined" :aria-hidden="(activeTab || qrVisible || logoutConfirm) ? 'true' : undefined">
      <div class="brand">
        <img class="brand-mark" :src="brandMark" alt="" />
        <b>ListenTogether</b><span class="brand-badge">一起听</span>
      </div>
      <nav aria-label="启动器工具">
        <button v-if="isJavaReady" class="tool" :disabled="!!busy || restartRequired" @click="openWeb"><ExternalLink :size="16" />打开播放窗口</button>
        <button class="tool" @click="openPanel('api')"><SlidersHorizontal :size="17" />接口与音质</button>
        <button class="tool" @click="openPanel('advanced')"><Settings :size="17" />高级设置</button>
        <ThemeSwitch />
      </nav>
    </header>
    <StatusNotes v-if="!activeTab && !qrVisible" :error="visibleError" :notice="notice" :restart="restartRequired" :bili-restart="bili.restartRequired" :busy="!!busy" @apply="applyRestart" />

    <main class="workspace" :inert="(activeTab || qrVisible || logoutConfirm) ? '' : undefined" :aria-hidden="(activeTab || qrVisible || logoutConfirm) ? 'true' : undefined">
      <div class="stage" :class="{ 'host-view': side === 'host' }">
        <div class="side-switch" role="group" aria-label="听歌方式">
          <button :aria-pressed="side === 'guest'" @click="side='guest'">我去赴约</button>
          <button :aria-pressed="side === 'host'" @click="side='host'">我来开房</button>
        </div>
        <section v-if="side === 'guest'" class="guest" aria-labelledby="guest-title">
          <h1 id="guest-title">加入朋友的房间</h1>
          <p>粘贴邀请链接，和朋友一起听歌。</p>
          <form id="invite" @submit.prevent="joinRemote">
            <label class="sr-only" for="invite-url">朋友发来的邀请链接</label>
            <div class="url-field">
              <Link2 :size="19" aria-hidden="true" />
              <input id="invite-url" ref="joinInput" v-model.trim="joinUrl" :disabled="locked" @input="joinError=''"
                     :aria-invalid="!!joinError" :aria-describedby="joinError ? 'invite-error' : 'invite-help'"
                     placeholder="邀请链接或局域网地址" autocomplete="off" spellcheck="false" />
              <button type="button" :disabled="locked" @click="pasteInvite">粘贴</button>
            </div>
            <p id="invite-error" v-if="joinError" class="inline-error mt-2 text-sm" role="alert">{{ joinError }}</p>
            <button type="submit" :disabled="locked" class="cta primary">{{ busy || '加入房间' }}<ArrowRight :size="19" /></button>
          </form>
          <p id="invite-help" class="guest-note"><ShieldCheck :size="16" />加入房间无需启动本机服务</p>
          <p v-if="guestProfile" class="profile">{{ guestProfile }} · 登录凭证不会发给房主</p>
        </section>
        <section v-else class="host" aria-labelledby="host-title">
          <header class="host-head">
            <h1 id="host-title">{{ hosting ? '听歌房已开启' : '在本机开房' }}</h1>
            <span class="badge" :class="{ live: isJavaReady, pending: !isJavaReady && (startingLocal || isRunning) }"><i/>{{ serviceBadge }}</span>
          </header>
          <fieldset :disabled="locked" class="host-body">
              <div class="readiness">
                <div class="source-row">
                  <div><h3>网易云房主音源 <span class="quality">{{ qualityLabel }}</span></h3><p>{{ accountText }}</p></div>
                  <div class="row-actions">
                    <button class="small" @click="beginLogin">{{ config.neteaseCookie ? '换账号' : '扫码登录' }}</button>
                    <button class="quiet" @click="checkAccount">检查状态</button>
                    <button v-if="canLogout" class="quiet" @click="logoutConfirm=true">退出账号</button>
                  </div>
                </div>
                <div class="source-row"><div><h3>哔哩哔哩房主音源</h3>
                  <p>{{ biliPending ? '正在登录，可查看进度' : bili.configured ? '已保存登录凭证' : '尚未登录 B 站' }}</p></div>
                  <button class="small" @click="beginBiliLogin">{{ biliPending ? '查看登录进度' : 'B 站扫码登录' }}</button>
                </div>
                <div class="source-row"><div><label for="host-password" v-if="!passwordSaved">管理员控制台密码</label><template v-else><h3>管理员控制台密码</h3><p>已设置管理员密码</p></template></div>
                  <input v-if="!passwordSaved" id="host-password" v-model="config.adminPassword" class="password" type="password" autocomplete="new-password" placeholder="首次开房请先设置管理员密码">
                  <button v-else class="quiet" @click="openPanel('advanced','admin-settings')">修改</button>
                </div>
              </div>
              <section class="remote" :class="{ connected: remote.running }">
                <div class="remote-top">
                  <div><h3>{{ remote.phase === 'ready' ? '● 远程邀请已就绪' : '异地一起听 · 远程邀请' }}</h3>
                    <p class="help" role="status">{{ remoteHint }}</p></div>
                  <button v-if="!remote.running" class="small" :disabled="restartRequired" @click="startRemote">{{ remote.phase === 'error' ? '重新开启远程房间' : '开启远程房间' }}</button>
                  <button v-else class="quiet" @click="stopRemote">{{ remote.phase === 'ready' ? '关闭远程房间' : '取消连接' }}</button>
                </div>
                <div v-if="remote.running && remote.url" class="link-row">
                  <code :title="remote.url">{{ remote.url }}</code>
                  <button v-if="remote.phase === 'ready'" class="small primary" :disabled="restartRequired" @click="copyAddress(remote.url)">复制远程邀请链接</button>
                </div>
                <div class="group-head">
                  <p class="help">{{ remote.running ? (remote.proxy ? '通过系统代理申请邀请链接' : '通过默认网络申请邀请链接') : '持有链接即可访问听歌页。请设置房间密码。' }}</p>
                  <button class="quiet shrink-0" @click="showNetwork"><Activity :size="14"/>网络检测</button>
                </div>
              </section>
              <div v-if="isJavaReady && shareAddresses.length" class="lan">
                <button v-for="address in shareAddresses" :key="address" class="quiet" :disabled="restartRequired" @click="copyAddress(address)">
                  {{ address === config.baseUrl ? '分享地址' : '局域网直连' }}：复制 {{ address }}
                </button>
              </div>
              <div class="host-actions">
                <button v-if="!isRunning" class="cta strong" @click="toggleServices">{{ busy || '启动本机听歌房' }}</button>
                <template v-else><button class="cta primary" :disabled="!isJavaReady || restartRequired" @click="openWeb">打开播放窗口</button>
                  <button class="stop" @click="toggleServices">停止一起听</button></template>
              </div>
          </fieldset>
        </section>
      </div>
    </main>

    <footer class="statusbar" :inert="(activeTab || qrVisible || logoutConfirm) ? '' : undefined" :aria-hidden="(activeTab || qrVisible || logoutConfirm) ? 'true' : undefined">
      <span class="indicator" :class="{ online: isApiReady, starting: serviceStatuses.NETEASE_API && !isApiReady }"><i/>网易云服务：{{ serviceStatuses.NETEASE_API ? (isApiReady ? '已运行' : '启动中') : '已停止' }}</span>
      <span class="indicator" :class="{ online: isJavaReady, starting: isRunning && !isJavaReady }"><i/>本机房间：{{ isRunning ? (isJavaReady ? '就绪' : '启动中') : '已停止' }}</span>
      <span v-if="isRunning">本机地址：<code>{{ systemUrl }}</code></span>
      <button v-if="serviceStatuses.NETEASE_API && !isRunning" class="small" :disabled="locked" @click="stopAll">停止后台服务</button>
      <button v-if="['ready','available','full'].includes(updates.status)" class="quiet shrink-0" @click="openPanel('advanced','update-mode')">{{ updates.status==='ready'?'退出时更新':'发现新版' }}</button>
      <button class="logs-trigger" @click="openPanel('logs')" title="运行状态与脱敏日志"><Activity :size="17"/>运行状态</button>
    </footer>

    <LauncherDialog v-if="activeTab==='network'" title="远程邀请 · 网络检测" @dismiss="activeTab=''">
      <NetworkPanel :remote="remote" :network="network"/>
      <template #footer>
        <span class="help mr-auto">{{ network.time ? '上次检测 '+network.time : '预计 1 至 5 秒' }} · 不申请邀请链接</span>
        <button class="primary action min-w-28" :disabled="network.busy" @click="checkNetwork">{{ network.busy?'检测中…':'重新检测' }}</button>
      </template>
    </LauncherDialog>
    <LauncherDialog v-else-if="activeTab" :key="activeTab" :title="{api:'接口与音质',advanced:'高级设置',logs:'运行状态与脱敏日志'}[activeTab]" @dismiss="activeTab=''">
      <StatusNotes :error="visibleError" :notice="notice" :restart="restartRequired" :bili-restart="bili.restartRequired" :busy="!!busy" @apply="applyRestart" />
      <template v-if="activeTab==='logs'">
        <p v-if="!logs.length" class="help">暂无日志，服务运行消息会显示在这里。</p>
        <div ref="logContainer" class="log-list" tabindex="0" aria-label="脱敏日志">
          <p v-for="log in logs" :key="log.id"><time>{{ log.time }}</time>
            <span :class="log.text.includes('ERROR') ? 'text-danger-ink' : log.text.includes('SYSTEM') ? 'text-accent-ink' : log.text.includes('DEBUG') ? 'text-sync-ink' : 'text-content'">{{ log.text }}</span></p>
        </div>
      </template>
      <section v-if="activeTab==='api' && vaultStatus" class="vault-card" aria-labelledby="vault-title">
        <div class="group-head"><h3 id="vault-title">{{ vaultStatus.shared ? '本机跨版本口令仓' : '本机口令仓 · 隔离模式' }}</h3>
          <button v-if="canImportLegacy()" class="small shrink-0" :disabled="!!busy || qrVisible" @click="importLegacy">{{ busy==='选择旧版文件夹' ? '正在选择文件夹…' : '从旧版文件夹导入…' }}</button></div>
        <p class="help">{{ vaultStatus.shared ? '房主口令和个人红心账号保存在本机用户目录，换新版或删除旧包都能沿用。' : '此实例只使用自己的配置目录，不会自动搜索旧版账号。' }}</p>
        <code class="block break-all select-all text-xs text-muted">{{ vaultStatus.vaultDir }}</code>
        <p class="help">手动导入只替换对应项目，不改旧文件。</p>
      </section>
      <fieldset v-if="activeTab!=='logs'" :disabled="locked">
        <AdvancedSettings v-if="activeTab==='advanced'" :config="config" />
        <template v-else>
          <section class="settings-group"><div class="group-head"><h3>网易云 · 房主播放账号</h3>
            <label class="check"><input v-model="config.neteaseEnabled" type="checkbox">启用音源</label></div>
            <fieldset :disabled="!config.neteaseEnabled" class="space-y-3">
              <p class="help">{{ accountText }}</p>
              <button class="small" @click="beginLogin">扫码登录网易云</button>
              <label class="check"><input v-model="showCookie" type="checkbox">显示手动 Cookie 输入</label>
              <label v-if="showCookie">账号 Cookie（仅保存在本机）<textarea v-model="config.neteaseCookie" rows="2" spellcheck="false" placeholder="用于获取高清音质和私人歌单"></textarea></label>
              <label>房主播放音质上限<select v-model="config.neteaseQuality"><option v-for="(label,key) in QUALITY_LABELS" :key="key" :value="key">{{ label }}</option></select></label>
              <div class="help space-y-1"><p>所有成员沿用房主播放账号解析的音源，不能单独设置音质。</p>
                <p>实际音质取决于房主的会员权益和歌曲版权；即使是 SVIP，也不保证每首歌都能达到所选上限。</p>
                <p>保存配置后，运行中的房间需要「应用并重启」才会使用新音质。朋友会暂时断开。</p></div>
            </fieldset>
          </section>
          <section ref="biliCard" class="settings-group"><div class="group-head"><h3>哔哩哔哩 · 房主播放账号</h3>
            <label class="check"><input v-model="config.bilibiliEnabled" type="checkbox">启用音源</label></div>
            <p role="status" :class="bili.phase==='failed' ? 'inline-error' : 'help'">{{ bili.message || (bili.configured ? '已保存登录凭证，可重新扫码换账号。' : '在 B 站官方窗口扫码确认，仅为本机房间保存凭证。') }}</p>
            <button v-if="!biliPending" class="small" @click="beginBiliLogin">{{ bili.configured ? '重新扫码 / 换账号' : 'B 站扫码登录' }}</button>
            <button v-else class="small" @click="cancelBiliLogin">取消登录</button>
            <p v-if="!config.bilibiliEnabled" class="help">当前未启用 B 站音源；启用并保存后才能在房间使用。</p>
            <button class="quiet" :aria-expanded="showBiliCookie" @click="showBiliCookie=!showBiliCookie">手动填写 Cookie</button>
            <div v-if="showBiliCookie" class="space-y-2">
              <label>新的 B 站 Cookie<input v-model="biliDraft" :disabled="biliPending || clearBiliCookie" type="password" autocomplete="off" placeholder="完整 Cookie 串（含 SESSDATA）"></label>
              <label v-if="bili.configured" class="check"><input v-model="clearBiliCookie" :disabled="biliPending" type="checkbox">保存时清除已有 B 站 Cookie</label>
              <p class="help">留空保留原有登录；填写后点「保存配置」替换凭证。</p>
            </div>
          </section>
        </template>
      </fieldset>
      <section v-if="activeTab==='advanced' && updates.version" class="settings-group">
        <div class="group-head">
          <h3>软件更新 · v{{ updates.version }}</h3>
          <button v-if="updates.status==='full'" class="small" @click="BrowserOpenURL('https://github.com/wzhs-114/ListenTogether/releases/latest')">前往下载</button>
          <button v-else-if="updates.status==='ready'" class="small" :disabled="updates.busy" @click="changeUpdates">取消本次更新</button>
          <button v-else class="small" :disabled="updates.busy" @click="checkUpdates(updates.status==='available'||updates.mode==='auto')">{{ updates.busy?'请稍候…':updates.status==='available'?'下载更新':'检查更新' }}</button>
        </div>
        <label>更新方式（立即保存）
          <select id="update-mode" v-model="updates.mode" @change="changeUpdates">
            <option value="auto">自动下载，退出时安装</option>
            <option value="notify">仅提醒有新版本</option>
            <option value="manual">手动检查</option>
          </select>
        </label>
        <p role="status" class="help">{{ updates.failure||updates.message||'从 GitHub 检查更新，不打断正在播放的房间。' }}</p>
      </section>
      <template #footer>
        <button v-if="activeTab==='api' && isJavaReady" class="tool" :disabled="!!busy || restartRequired" @click="openWeb">打开播放窗口</button>
        <button v-if="activeTab==='logs'" class="primary action" :disabled="!!busy || !logs.length" @click="copyLogs">复制日志</button>
        <button v-else class="primary action" :disabled="locked" @click="saveOnly">保存配置</button>
      </template>
    </LauncherDialog>

    <LauncherDialog v-if="qrVisible" title="扫码登录网易云" compact @dismiss="closeLogin">
      <template #close><span class="badge">房主播放账号</span></template>
      <p class="help">使用手机网易云音乐扫一扫，确认要用于房间播放的账号。</p>
      <div class="qr-pad" v-if="qrImage"><img :src="qrImage" alt="网易云登录二维码"></div>
      <p class="qr-message" :class="{ 'text-danger-ink': qrExpired }" role="status">{{ qrMessage }}</p>
      <p class="help">扫码后仍在等待？刷新会作废旧二维码，旧轮询不会再保存凭证。重新扫描同一账号也会提示结果。</p>
      <template #footer><button class="small" :disabled="!!busy && !qrPreparing" @click="closeLogin">{{ qrImage || qrPreparing ? '取消' : '关闭' }}</button>
        <button class="primary action" :disabled="!!busy" @click="beginLogin">刷新二维码</button></template>
    </LauncherDialog>
    <LauncherDialog v-if="logoutConfirm" title="退出房主播放账号？" compact @dismiss="logoutConfirm=false">
      <p>将清除本机保存的网易云凭证及其配置备份。从这个账号继承的本机收藏登录也会退出，不再自动继承。</p>
      <p class="help">独立登录的个人红心账号、聊天与队列不受影响，正在运行的房间不会中断。</p>
      <template #footer><button class="small" @click="logoutConfirm=false">取消</button><button class="stop" :disabled="locked" @click="logoutAccount">确认退出</button></template>
    </LauncherDialog>
  </div>
</template>
