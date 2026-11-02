<template>
  <Transition
      enter-active-class="transition duration-500 ease-out"
      enter-from-class="opacity-0 translate-y-4"
      enter-to-class="opacity-100 translate-y-0"
      leave-active-class="transition duration-300 ease-in"
      leave-from-class="opacity-100 translate-y-0"
      leave-to-class="opacity-0 translate-y-4"
  >
    <!-- embedded=true：作为「设置 → 房间管理」页内嵌内容，不再使用全屏浮层 -->
    <div
        v-if="embedded || adminStore.showDashboard"
        :class="embedded
          ? 'w-full'
          : 'fixed inset-0 z-[120] flex items-center justify-center p-4 bg-scrim/45 backdrop-blur-md'"
    >
      <div
          class="admin-readable"
          :class="embedded
            ? 'flex w-full flex-col overflow-hidden rounded-xl border border-line bg-canvas/30'
            : 'w-full max-w-5xl h-[90vh] bg-medical-50 shadow-2xl border border-medical-200 flex flex-col chamfer-br overflow-hidden'"
      >
        
        <!-- Header -->
        <div
            :class="embedded
              ? 'flex flex-shrink-0 items-center justify-between border-b border-line bg-surface px-4 py-3'
              : 'p-4 md:p-6 bg-surface border-b border-medical-200 flex justify-between items-center flex-shrink-0'"
        >
          <div>
            <h2
                :class="embedded
                  ? 'flex items-center gap-2 text-sm font-bold text-title'
                  : 'text-2xl font-black font-mono text-medical-900 flex items-center gap-3'"
            >
              <Settings :class="embedded ? 'w-4 h-4 text-accent' : 'w-6 h-6 text-accent animate-spin-slow'" /> 管理终端
            </h2>
            <p
                v-if="!embedded"
                class="text-[14px] font-mono text-medical-400 mt-1 uppercase tracking-[0.2em]"
            >修改会同步给所有成员</p>
            <p
                v-else
                class="mt-1 font-mono text-[14px] uppercase tracking-[0.16em] text-subtle"
            >修改会同步给所有成员</p>
          </div>
          <div v-if="!embedded" class="flex items-center gap-4">
            <button @click="adminStore.showDashboard = false" class="p-2 bg-medical-100 hover:bg-medical-200 text-medical-900 transition-colors">
              <X class="w-6 h-6" />
            </button>
          </div>
        </div>

        <!-- Content Area -->
        <div
            :class="embedded
              ? 'space-y-6 p-3 md:p-4'
              : 'flex-1 overflow-y-auto p-4 md:p-6 space-y-6 custom-scroll bg-medical-50/50'"
        >
          
          <div class="grid grid-cols-1 xl:grid-cols-2 gap-5">
            
            <!-- Left Column: Playback & Parameters (7 cols) -->
            <div class="space-y-5">
              
              <!-- Section: Playback Mastery -->
              <div class="bg-surface border border-medical-200 shadow-sm overflow-hidden chamfer-br">
                <div class="p-3 bg-deep text-on-deep flex items-center justify-between">
                  <div class="flex items-center gap-2">
                    <PlayCircle class="w-4 h-4 text-accent" />
                    <span class="admin-section-title text-sm font-bold">播放核心</span>
                  </div>
                  <span class="text-[14px] font-mono opacity-60">{{ playerStore.isPaused ? '已暂停' : '播放中' }}</span>
                </div>
                <div class="p-4 space-y-4">
                  <!-- Control Grid -->
                  <div class="grid grid-cols-2 gap-3">
                    <button @click="execPlayerAction('PAUSE')" class="flex flex-col items-center justify-center p-4 bg-medical-50 border border-medical-200 hover:border-accent hover:text-accent transition-all group">
                      <Pause v-if="!playerStore.isPaused" class="w-6 h-6 mb-2 group-hover:scale-110 transition-transform" />
                      <Play v-else class="w-6 h-6 mb-2 group-hover:scale-110 transition-transform" />
                      <span class="text-[14px] font-bold font-mono">{{ playerStore.isPaused ? '恢复' : '暂停' }}</span>
                    </button>
                    <button @click="execPlayerAction('PREVIOUS')" class="flex flex-col items-center justify-center p-4 bg-medical-50 border border-medical-200 hover:border-accent hover:text-accent transition-all group">
                      <SkipBack class="w-6 h-6 mb-2 group-hover:scale-110 transition-transform" />
                      <span class="text-[14px] font-bold font-mono">上一首</span>
                    </button>
                    <button @click="execPlayerAction('SKIP')" class="flex flex-col items-center justify-center p-4 bg-medical-50 border border-medical-200 hover:border-accent hover:text-accent transition-all group">
                      <SkipForward class="w-6 h-6 mb-2 group-hover:scale-110 transition-transform" />
                      <span class="text-[14px] font-bold font-mono">切歌</span>
                    </button>
                    <button @click="execPlayerAction('SHUFFLE')" class="flex flex-col items-center justify-center p-4 bg-medical-50 border border-medical-200 hover:border-accent hover:text-accent transition-all group">
                      <ListOrdered v-if="playerStore.playMode === 'SEQUENTIAL'" class="w-6 h-6 mb-2 group-hover:scale-110 transition-transform" />
                      <Shuffle v-else-if="playerStore.playMode === 'SHUFFLE'" class="w-6 h-6 mb-2 group-hover:scale-110 transition-transform" />
                      <Repeat1 v-else class="w-6 h-6 mb-2 group-hover:scale-110 transition-transform" />
                      <span class="text-[14px] font-bold font-mono">{{ playerStore.playMode === 'SEQUENTIAL' ? '顺序' : playerStore.playMode === 'SHUFFLE' ? '随机' : '单曲循环' }}</span>
                    </button>
                  </div>

                  <!-- Playback Core Settings (Shuffle & Vote Skip) -->
                  <div class="space-y-3 p-3 bg-medical-50 border border-medical-100 rounded-sm">
                    <!-- Shuffle Controls -->
                    <div v-if="playerStore.isShuffle" class="grid grid-cols-2 gap-3 pb-3 border-b border-medical-100">
                      <div class="flex items-center justify-between">
                        <div class="flex flex-col">
                          <span class="text-[14px] font-bold text-medical-800">{{ playerStore.isFairShuffle ? '公平模式' : '全部随机' }}</span>
                          <span class="text-[14px] text-medical-400 font-mono uppercase">算法类型</span>
                        </div>
                        <button @click="execPlayerAction('TOGGLE_FAIR_SHUFFLE')" class="admin-switch" role="switch" aria-label="公平随机模式" :aria-checked="playerStore.isFairShuffle">
                          <span class="admin-switch-track" :class="{ 'is-on': playerStore.isFairShuffle }"><span class="admin-switch-knob"></span></span>
                        </button>
                      </div>
                      <div class="flex items-center justify-between border-l border-medical-100 pl-3">
                        <div class="flex flex-col">
                          <span class="text-[14px] font-bold text-medical-800">{{ playerStore.allowOfflineShuffle ? '含离线' : '仅在线' }}</span>
                          <span class="text-[14px] text-medical-400 font-mono uppercase">曲库范围</span>
                        </div>
                        <button @click="execPlayerAction('TOGGLE_ALLOW_OFFLINE')" class="admin-switch" role="switch" aria-label="随机包含离线成员歌曲" :aria-checked="playerStore.allowOfflineShuffle">
                          <span class="admin-switch-track" :class="{ 'is-on': playerStore.allowOfflineShuffle }"><span class="admin-switch-knob"></span></span>
                        </button>
                      </div>
                    </div>

                    <!-- Vote Skip Controls (Always Visible) -->
                    <div class="space-y-3">
                      <div class="flex items-center justify-between">
                        <div class="flex flex-col">
                          <span class="text-[14px] font-bold text-medical-800">投票切歌模式</span>
                          <span class="text-[14px] text-medical-400 font-mono uppercase">投票切歌</span>
                        </div>
                        <button @click="updateInstantConfig({ voteSkipEnabled: !playerStore.config.voteSkipEnabled })" class="admin-switch" role="switch" aria-label="投票切歌模式" :aria-checked="playerStore.config.voteSkipEnabled">
                          <span class="admin-switch-track" :class="{ 'is-on': playerStore.config.voteSkipEnabled }"><span class="admin-switch-knob"></span></span>
                        </button>
                      </div>
                      <div v-if="playerStore.config.voteSkipEnabled" class="grid grid-cols-2 gap-3 pt-1 border-t border-medical-100">
                        <div class="space-y-1">
                          <label class="block text-[14px] font-bold text-medical-400 uppercase">比例 (0.1-1.0)</label>
                          <input 
                            :value="playerStore.config.voteSkipThreshold" 
                            @change="e => updateInstantConfig({ voteSkipThreshold: parseFloat(e.target.value) })"
                            type="number" step="0.1" min="0.1" max="1.0" 
                            class="w-full bg-canvas border border-medical-200 px-2 py-1 text-[14px] outline-none focus:border-accent"
                          />
                        </div>
                        <div class="space-y-1">
                          <label class="block text-[14px] font-bold text-medical-400 uppercase">等待时间 (秒)</label>
                          <input 
                            :value="playerStore.config.voteSkipWaitTime" 
                            @change="e => updateInstantConfig({ voteSkipWaitTime: parseInt(e.target.value) })"
                            type="number" min="0" 
                            class="w-full bg-canvas border border-medical-200 px-2 py-1 text-[14px] outline-none focus:border-accent"
                          />
                        </div>
                      </div>
                    </div>
                  </div>

                  <!-- Permission Locks -->
                  <div class="grid grid-cols-2 gap-2">
                    <button v-for="lock in locks" :key="lock.key" @click="toggleLock(lock.key, !lock.value)" class="flex items-center justify-center gap-2 py-2 px-1 border transition-all text-[14px] font-bold font-mono" :class="lock.value ? 'bg-red-500/10 border-red-500/30 text-red-500' : 'bg-surface border-medical-200 text-medical-400 hover:border-accent hover:text-accent'">
                      <Lock v-if="lock.value" class="w-3 h-3" />
                      <Unlock v-else class="w-3 h-3" />
                      {{ lock.cnLabel }}
                    </button>
                  </div>
                </div>
              </div>

              <!-- Section: Private Radio -->
              <div class="bg-surface border border-medical-200 shadow-sm overflow-hidden chamfer-br">
                <div class="p-3 bg-deep text-on-deep flex items-center gap-2">
                  <Radio class="w-4 h-4" />
                  <span class="admin-section-title text-sm font-bold">私人电台</span>
                </div>
                <div class="p-4 space-y-4">
                  <!-- 模式开关（两个开关都是"点选开启、再点关闭"；全关即整体关闭，无需独立"关闭"按钮） -->
                  <div class="space-y-1">
                    <span class="text-[14px] font-bold text-medical-400 font-mono uppercase">模式 · 开关</span>
                    <div class="grid grid-cols-2 gap-1 p-1 bg-medical-50 border border-medical-100">
                      <button @click="setPrivateDjMode(privateDj.mode === 'FM' ? 'OFF' : 'FM')"
                              class="py-1.5 text-[14px] font-bold transition-colors"
                              :class="privateDj.mode === 'FM' ? 'bg-accent text-white' : 'text-medical-500 hover:bg-medical-200'">私人FM</button>
                      <button @click="setPrivateDjMode(privateDj.mode === 'DJ' ? 'OFF' : 'DJ')"
                              class="py-1.5 text-[14px] font-bold transition-colors"
                              :class="privateDj.mode === 'DJ' ? 'bg-accent text-white' : 'text-medical-500 hover:bg-medical-200'">私人DJ</button>
                    </div>
                    <p class="text-[14px] text-medical-400">点选即开启，再点已选中的模式即关闭；私人DJ模式=先播语音再播歌；加入队列功能固定为私人FM</p>
                  </div>

                  <!-- 三个功能开关 -->
                  <div class="space-y-2">
                    <div v-for="sw in privateDjSwitches" :key="sw.field" class="flex items-center justify-between p-2 bg-medical-50 border border-medical-100">
                      <div class="flex flex-col">
                        <span class="text-[14px] font-bold text-medical-800">{{ sw.label }}</span>
                        <span class="text-[14px] text-medical-400 font-mono uppercase">{{ sw.hint }}</span>
                      </div>
                      <button @click="togglePrivateDjSwitch(sw.field)"
                              class="admin-switch"
                              role="switch"
                              :aria-label="sw.label + '开关'"
                              :aria-checked="privateDj[sw.field]"
                              :disabled="privateDj.mode === 'OFF'">
                        <span class="admin-switch-track" :class="{ 'is-on': privateDj[sw.field] }">
                          <span class="admin-switch-knob"></span>
                        </span>
                      </button>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Section: System Parameters -->
              <div class="bg-surface border border-medical-200 shadow-sm overflow-hidden chamfer-br">
                <div class="p-3 bg-deep text-on-deep flex items-center gap-2">
                  <Sliders class="w-4 h-4" />
                  <span class="admin-section-title text-sm font-bold">系统参数</span>
                </div>
                <div class="p-4 space-y-4">
                  <div class="grid grid-cols-2 gap-x-4 gap-y-3">
                  <div v-for="(val, key) in systemFields" :key="key" class="space-y-1">
                      <label class="block text-[14px] font-bold text-medical-400 font-mono uppercase">{{ key }}</label>
                      <input v-model.number="configProxy[val.field]" type="number" class="w-full bg-medical-50 border border-medical-200 px-2 py-1.5 text-sm outline-none focus:border-accent font-mono" />
                    </div>
                  </div>

                  <button @click="saveSystemConfig" class="w-full bg-strong text-on-strong py-2 text-sm font-bold hover:bg-accent hover:text-white transition-colors flex items-center justify-center gap-2">
                    <Save class="w-4 h-4" /> 应用并保存所有更改
                  </button>
                </div>
              </div>
            </div>

            <!-- Right Column: Environment & Danger Zone (5 cols) -->
            <div class="space-y-5">
              
              <!-- Section: Room Environment -->
              <div class="bg-surface border border-medical-200 shadow-sm overflow-hidden chamfer-br">
                <div class="p-3 bg-deep text-on-deep flex items-center gap-2">
                  <Globe class="w-4 h-4" />
                  <span class="admin-section-title text-sm font-bold">环境配置</span>
                </div>
                <div class="p-4 space-y-4">
                  <!-- Password -->
                  <div class="space-y-2">
                    <label class="block text-[14px] font-bold text-medical-400 uppercase font-mono">房间进入密码</label>
                    <div class="flex gap-2">
                      <input v-model="roomPassword" placeholder="留空则设为公开" class="flex-1 bg-medical-50 border border-medical-200 px-3 py-1.5 text-sm outline-none focus:border-accent" />
                      <button @click="updateRoomPassword" class="bg-strong text-on-strong px-3 py-1.5 text-[14px] font-bold hover:bg-accent hover:text-white">设置</button>
                    </div>
                  </div>
                  <!-- Toggles -->
                  <div class="grid grid-cols-2 gap-3">
                    <div class="p-3 bg-medical-50 border border-medical-100 flex flex-col items-center gap-2 rounded-sm">
                      <span class="text-[14px] font-bold text-medical-400 uppercase font-mono">直播推流</span>
                      <button @click="toggleStream" class="admin-switch" role="switch" aria-label="直播推流" :aria-checked="playerStore.streamActive">
                        <span class="admin-switch-track is-wide" :class="{ 'is-on': playerStore.streamActive }"><span class="admin-switch-knob"></span></span>
                      </button>
                    </div>
                    <div class="p-3 bg-medical-50 border border-medical-100 flex flex-col gap-2 rounded-sm">
                      <span class="text-[14px] font-bold text-medical-400 uppercase font-mono text-center">数据清理</span>
                      <div class="flex flex-col gap-1 w-full">
                        <button @click="clearData('QUEUE')" class="w-full py-1 border border-medical-200 text-[14px] font-bold hover:bg-red-50 hover:text-red-500 transition-all">清理播放队列</button>
                        <button @click="clearData('OFFLINE')" class="w-full py-1 border border-medical-200 text-[14px] font-bold hover:bg-red-50 hover:text-red-500 transition-all">清理不在线成员歌曲</button>
                        <button @click="clearData('CHAT')" class="w-full py-1 border border-medical-200 text-[14px] font-bold hover:bg-red-50 hover:text-red-500 transition-all">清理聊天记录</button>
                      </div>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Section: Credentials -->
              <div class="bg-surface border border-medical-200 shadow-sm overflow-hidden chamfer-br">
                <div class="p-3 bg-deep text-on-deep flex items-center gap-2">
                  <Database class="w-4 h-4" />
                  <span class="admin-section-title text-sm font-bold">平台凭据</span>
                </div>
                <div class="p-4 space-y-4">
                   <div v-for="plat in platforms" :key="plat.id" class="space-y-2 border-b border-medical-50 pb-3 last:border-0 last:pb-0">
                    <div class="flex justify-between items-center">
                      <span class="text-[14px] font-bold text-medical-600 font-mono">{{ plat.name }} // {{ plat.tokenName }}</span>
                      <button 
                        @click="togglePlatform(plat.id)"
                        class="admin-switch"
                        role="switch"
                        :aria-label="plat.name + '平台启用'"
                        :aria-checked="playerStore.config[`${plat.id}Enabled`]"
                      >
                        <span class="admin-switch-track" :class="{ 'is-on': playerStore.config[`${plat.id}Enabled`] }">
                          <span class="admin-switch-knob"></span>
                        </span>
                      </button>
                    </div>
                    <div class="flex gap-2">
                      <input 
                        type="password"
                        v-model="plat.value" 
                        :placeholder="'输入新 ' + plat.tokenName + '...'" 
                        class="flex-1 bg-medical-50 border border-medical-200 px-3 py-2 text-[14px] outline-none focus:border-accent font-mono"
                      />
                      <button @click="updateCookie(plat.id, plat.value)" class="bg-strong text-on-strong px-3 font-bold text-[14px] hover:bg-accent hover:text-white transition-colors">更新</button>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Danger Zone -->
              <div class="p-4 bg-red-500/10 border border-red-500/25 chamfer-br flex flex-col gap-3">
                <h4 class="text-red-600 admin-section-title flex items-center gap-2">
                  <AlertTriangle class="w-4 h-4" /> 危险区域
                </h4>
                <button @click="handleReset" class="w-full py-2 bg-red-600 text-white font-bold text-[14px] hover:bg-red-700 transition-all uppercase tracking-widest shadow-sm">
                  全系统重置 (慎用)
                </button>
              </div>
            </div>
          </div>

        </div>

        <!-- Footer -->
        <div
            :class="embedded
              ? 'flex items-center justify-between border-t border-line bg-surface px-4 py-2 text-[14px] font-mono text-subtle'
              : 'p-3 bg-medical-100 border-t border-medical-200 flex justify-between items-center text-[14px] font-mono text-medical-400'"
        >
          <span class="flex items-center gap-1"><ShieldCheck class="w-3 h-3 text-green-500" /> 管理员已验证</span>
          <span>设置会对所有成员生效</span>
        </div>
      </div>
    </div>
  </Transition>
</template>

<script setup>
import { ref, computed, watch } from 'vue';
import { useAdminStore } from '../stores/admin';
import { usePlayerStore } from '../stores/player';
import { adminApi } from '../api/admin';
import { useToast } from '../composables/useToast';
import {
  Settings, X, Pause, Play, SkipForward, ListOrdered, Repeat1, Shuffle,
  Lock, Unlock, ShieldAlert, Save, AlertTriangle, SkipBack,
  PlayCircle, Database, Globe, Sliders, ShieldCheck, Radio
} from 'lucide-vue-next';

const adminStore = useAdminStore();
const playerStore = usePlayerStore();
const { success, error, warning } = useToast();

defineProps({
  // true：作为设置页内的房间管理内容渲染；false：保留原全屏管理终端浮层
  embedded: { type: Boolean, default: false }
});

const roomPassword = ref('');

// Config Proxy for editing
const configProxy = ref({ ...playerStore.config });

const systemFields = {
  '队列最大长度': { field: 'maxQueueSize' },
  '历史记录容量': { field: 'maxHistorySize' },
  '用户点歌上限': { field: 'maxUserSongs' },
  '导入单次上限': { field: 'maxPlaylistImportSize' },
  '聊天记录容量': { field: 'maxChatHistorySize' },
  '发言频率限制(ms)': { field: 'minChatIntervalMs' },
  'B站时长上限(分钟)': { field: 'bilibiliMaxDurationMinutes' }
};

watch(() => playerStore.config, (newVal) => {
  configProxy.value = { ...newVal };
}, { deep: true });

const saveSystemConfig = async () => {
  try {
    const data = await adminApi.updateConfig(adminStore.adminPassword, configProxy.value);
    success(data.message);
  } catch (e) {
    error('配置同步失败');
  }
};

const updateInstantConfig = async (update) => {
  try {
    const data = await adminApi.updateConfig(adminStore.adminPassword, update);
    success(data.message);
  } catch (e) {
    error('配置同步失败');
  }
};

const locks = computed(() => [
  { key: 'PAUSE', cnLabel: '锁定暂停', value: playerStore.isPauseLocked },
  { key: 'SKIP', cnLabel: '锁定切歌', value: playerStore.isSkipLocked },
  { key: 'SHUFFLE', cnLabel: '锁定模式', value: playerStore.isPlayModeLocked },
  { key: 'SEEK', cnLabel: playerStore.isSeekLocked ? '进度调整：仅管理员' : '进度调整：所有成员', value: playerStore.isSeekLocked },
]);

const platforms = ref([
  { id: 'netease', name: '网易云音乐', tokenName: 'COOKIE', value: '' },
  { id: 'bilibili', name: '哔哩哔哩', tokenName: 'COOKIE', value: '' }
]);

// 私人电台/私人DJ 状态（来自 config.privateDj，服务端广播；mode 即开关：OFF=关闭/FM=私人FM/DJ=私人DJ）
const privateDj = computed(() => playerStore.config.privateDj || {
  mode: 'OFF',
  fillBlankEnabled: false, joinQueueEnabled: false, custodyEnabled: false
});

const privateDjSwitches = [
  { field: 'fillBlankEnabled', label: '填充空白', hint: '队列无有效歌曲时播FM/DJ' },
  { field: 'joinQueueEnabled', label: '加入队列', hint: '仅随机模式生效·固定私人FM' },
  { field: 'custodyEnabled', label: '播放托管', hint: '无视队列·仅播FM/DJ' },
];

const setPrivateDjMode = async (mode) => {
  // 切到 FM/DJ 视为开启，需已配置网易云 Cookie（后端同样校验，这里先给友好提示）
  if (mode !== 'OFF' && !playerStore.config.neteaseCookieConfigured) {
    error('需先配置网易云 Cookie');
    return;
  }
  try {
    const data = await adminApi.updatePrivateDj(adminStore.adminPassword, { mode });
    success(data.message);
  } catch (e) {
    error('模式切换失败');
  }
};

const togglePrivateDjSwitch = async (field) => {
  const update = { [field]: !privateDj.value[field] };
  try {
    const data = await adminApi.updatePrivateDj(adminStore.adminPassword, update);
    success(data.message);
  } catch (e) {
    error('功能开关更新失败');
  }
};

const execPlayerAction = async (action) => {
  try {
    const data = await adminApi.playerAction(adminStore.adminPassword, action);
    success(data.message);
  } catch (e) {
    error('指令执行失败');
  }
};

const toggleLock = async (type, locked) => {
  try {
    const data = await adminApi.setLock(adminStore.adminPassword, type, locked);
    success(data.message);
  } catch (e) {
    error('锁定同步失败');
  }
};

const updateRoomPassword = async () => {
  try {
    const data = await adminApi.setRoomPassword(adminStore.adminPassword, roomPassword.value);
    success(data.message);
  } catch (e) {
    error('密码更新失败');
  }
};

const toggleStream = async () => {
  try {
    const data = await adminApi.setStream(adminStore.adminPassword, !playerStore.streamActive);
    success(data.message);
  } catch (e) {
    error('直播流控制失败');
  }
};

const clearData = async (target) => {
  const targetName = {
    'QUEUE': '播放队列',
    'OFFLINE': '不在线成员的点播歌曲',
    'CHAT': '聊天记录'
  }[target] || target;
  
  if (!confirm(`确定要清空 ${targetName} 吗?`)) return;
  try {
    const data = await adminApi.clearData(adminStore.adminPassword, target);
    warning(data.message);
  } catch (e) {
    error('清理操作失败');
  }
};

const updateCookie = async (platform, value) => {
  if (!value) return;
  try {
    const data = await adminApi.setCookie(adminStore.adminPassword, platform, value);
    success(data.message);
  } catch (e) {
    error('凭据更新失败');
  }
};

const togglePlatform = async (platformId) => {
  const current = playerStore.config[`${platformId}Enabled`];
  const update = { [`${platformId}Enabled`]: !current };
  try {
    const data = await adminApi.updateConfig(adminStore.adminPassword, update);
    success(data.message);
  } catch (e) {
    error('平台状态切换失败');
  }
};

const handleReset = async () => {
  if (!confirm('!!! 警告 !!! \n这将重置整个系统。 \n你确定要继续吗？')) return;
  try {
    const data = await adminApi.resetSystem(adminStore.adminPassword);
    warning(data.message);
  } catch (e) {
    error('系统重置失败');
  }
};
</script>

<style scoped>
.animate-spin-slow {
  animation: spin 8s linear infinite;
}
@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
.custom-scroll::-webkit-scrollbar { width: 4px; }
.custom-scroll::-webkit-scrollbar-track { background: transparent; }
.custom-scroll::-webkit-scrollbar-thumb { @apply bg-medical-200 rounded-full; }
.custom-scroll::-webkit-scrollbar-thumb:hover { @apply bg-medical-300; }

/* ===== 可读性：统一最小字号、控件高度与 sans 正文字体 ===== */
.admin-readable {
  line-height: 1.5;
}
.admin-readable .text-\[8px\],
.admin-readable .text-\[9px\],
.admin-readable .text-\[10px\],
.admin-readable .text-\[11px\],
.admin-readable .text-\[12px\],
.admin-readable .text-sm {
  font-size: 14px !important;
  line-height: 1.5 !important;
}
.admin-readable .font-mono {
  font-family: inherit !important;
  letter-spacing: normal !important;
}
.admin-readable .uppercase {
  text-transform: none !important;
  letter-spacing: normal !important;
}
.admin-section-title {
  font-size: 16px;
  line-height: 1.4;
  font-weight: 700;
}
.admin-readable input:not([type='checkbox']):not([type='range']) {
  min-height: 36px;
}
.admin-readable button {
  min-height: 36px;
}

/* 开关：按钮提供 >=36px 点击区域，视觉轨道保持原尺寸 */
.admin-switch {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  min-height: 36px;
  padding: 0;
  border: 0;
  background: transparent;
  flex-shrink: 0;
  border-radius: 9999px;
}
.admin-switch:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.admin-switch:focus-visible {
  outline: 2px solid rgb(var(--mp-accent) / 0.65);
  outline-offset: 2px;
}
.admin-switch-track {
  position: relative;
  display: block;
  width: 32px;
  height: 16px;
  flex-shrink: 0;
  border-radius: 9999px;
  background-color: rgb(var(--mp-line-strong));
  transition: background-color 200ms ease;
}
.admin-switch-track.is-wide {
  width: 40px;
  height: 20px;
}
.admin-switch-track.is-on {
  background-color: rgb(var(--mp-accent));
}
.admin-switch-knob {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 12px;
  height: 12px;
  border-radius: 9999px;
  background-color: #fff;
  transition: transform 200ms ease;
}
.admin-switch-track.is-wide .admin-switch-knob {
  width: 16px;
  height: 16px;
}
.admin-switch-track.is-on .admin-switch-knob {
  transform: translateX(16px);
}
.admin-switch-track.is-wide.is-on .admin-switch-knob {
  transform: translateX(20px);
}
</style>
