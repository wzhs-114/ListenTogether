<script setup>
import { computed, ref } from 'vue';
import { CheckCircle2, AlertCircle, CircleDashed, Copy } from 'lucide-vue-next';
import { ClipboardSetText } from '../wailsjs/runtime';

const props=defineProps({network:{type:Object,required:true},remote:{type:Object,required:true}});
const routes=[
 ['default','邀请服务','默认网络 · 443'],['proxy','邀请服务','系统代理 · 443'],
 ['region1','隧道节点 1','TCP · 7844'],['region2','隧道节点 2','TCP · 7844']
];
const rows=computed(()=>routes.map(([id,name,path])=>({
 id,name,path,check:props.network.checks.find(c=>c.id===id)
})));
const limited=computed(()=>props.remote.phase==='error' && props.remote.message.includes('HTTP 429'));
const summary=computed(()=>{
 const {busy,error,checks}=props.network;
 if(error)return ['检测未完成',error];
 if(busy)return ['正在检查网络连接…',checks.length?'下方保留上次结果，完成后更新。':'正在检查邀请服务和两个隧道节点。'];
 const [normal,proxy,...edges]=rows.value.map(r=>r.check);
 if((proxy||normal)?.issue)return proxy?['系统代理连接失败','请确认代理工具正在运行，或检查 Windows 手动代理设置。']:['邀请服务连接失败','请检查网络，也可以开启系统代理后重新检测。'];
 if(edges.every(c=>c?.issue))return ['隧道节点均未连通','使用 TUN 时可尝试关闭 TUN，保留系统代理，或查看下方分流规则。'];
 if(limited.value)return ['网络可达，申请限制仍需确认',proxy?'已检测到系统代理，申请时会自动使用。请稍后再试，连通不代表限流解除。':'可检查 Windows 系统代理后重新检测。连通不代表限流解除。'];
 if(edges.some(c=>c?.issue))return ['部分隧道节点可达','仍可尝试开启远程房间，网络可能不稳定。'];
 return [proxy?'系统代理与隧道节点可达':'邀请服务与隧道节点可达',proxy?'申请链接自动使用系统代理。隧道沿用当前网络路由，无需专门开启 TUN。':'申请链接将使用默认网络。连接正常不代表一定能申请到链接。'];
});
const rules=['DST-PORT,7844,DIRECT','DOMAIN-SUFFIX,argotunnel.com,DIRECT'];
const copied=ref('');
async function copy(text){
 try{if(await ClipboardSetText(text)===false)throw new Error();copied.value=text;}
 catch{copied.value='error';}
}
</script>
<template>
 <section class="net">
  <div role="status" class="net-summary">
   <h3>{{ summary[0] }}</h3>
   <p class="help">{{ summary[1] }}</p>
  </div>
  <div class="net-table" :aria-busy="network.busy">
   <div v-for="r in rows" :key="r.id" class="net-row">
    <span>{{ r.name }}</span><span class="help">{{ r.path }}</span>
    <span v-if="!r.check" class="text-muted"><CircleDashed/>{{ network.checks.length && r.id==='proxy'?'未使用':network.busy?'检测中':'未检测' }}</span>
    <span v-else-if="r.check.issue" class="text-danger-ink"><AlertCircle/>{{ r.check.issue }}</span>
    <span v-else class="text-live-ink"><CheckCircle2/>{{ r.check.ms }} ms</span>
   </div>
  </div>
  <p v-if="remote.phase==='error'" class="help">上次开房 · {{ remote.message }}</p>
  <details>
   <summary>代理设置与端口分流</summary>
   <p class="help">开启 Windows 手动代理后，重新检测即可。代理例外规则仍生效。若 7844 连接失败，可切换节点，或在兼容的代理工具中把以下直连规则放到最前面。无需改房间端口或路由器。第一条影响所有发往 7844 的连接。</p>
   <div v-for="rule in rules" :key="rule" class="group-head">
    <code class="select-all">{{ rule }}</code>
    <button class="quiet" @click="copy(rule)"><Copy :size="13"/>{{ copied===rule?'已复制':'复制' }}</button>
   </div>
   <button class="small" @click="copy(rules.join('\n'))">{{ copied.includes('\n')?'已复制全部':'复制全部规则' }}</button>
   <span v-if="copied==='error'" role="alert">复制失败，请手动选择规则。</span>
  </details>
 </section>
</template>
<style scoped>
.net { display:grid;gap:14px;font-size:13px; }
.net-summary { min-height:58px; }
.net-summary h3 { font-size:16px;margin-bottom:4px; }
.net-table { border:1px solid rgb(var(--mp-line));border-radius:13px;overflow:hidden; }
.net-row { display:grid;grid-template-columns:1fr 1.25fr 1fr;align-items:center;min-height:41px;padding:0 14px;font-variant-numeric:tabular-nums; }
.net-row + .net-row {border-top:1px solid rgb(var(--mp-line));}
.net-row span:last-child { display:flex;align-items:center;justify-content:flex-end;gap:6px; }
.net-row svg {width:15px;height:15px;}
details {border-top:1px solid rgb(var(--mp-line));padding-top:10px;}
summary {cursor:pointer;font-weight:600;}
details p,details button.small {margin-top:10px;}
</style>
