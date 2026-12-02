<script setup>
defineProps({ config: { type: Object, required: true } });
const limits = [
  ['播放队列', [['queueMaxSize','队列歌曲上限'], ['queueHistorySize','历史歌曲上限'], ['queueMaxUserSongs','每人点歌上限'], ['maxPlaylistImportSize','单次歌单导入上限']]],
  ['聊天室', [['chatMaxHistorySize','消息历史条数'], ['chatMinIntervalMs','发言间隔（毫秒）'], ['chatMaxMessageLength','消息最大长度']]],
];
</script>
<template>
  <section class="settings-group">
    <h3>启动与网络</h3>
    <label class="check"><input type="checkbox" v-model="config.openOnStart">服务就绪后自动打开播放窗口</label>
    <label class="check"><input type="checkbox" v-model="config.autoStart">打开启动器时自动启动服务</label>
    <div class="fields">
      <label>监听地址<input v-model="config.serverIp"></label>
      <label>服务端口<input v-model="config.serverPort"></label>
      <label class="col-span-2">公网访问地址（Base URL）<input v-model="config.baseUrl"></label>
      <label>管理员控制台密码<input id="admin-settings" v-model="config.adminPassword" type="password" autocomplete="new-password"></label>
      <label>网易云接口端口<input v-model="config.neteaseApiPort"></label>
    </div>
    <p class="help">监听 0.0.0.0 允许其他设备访问。公网地址用于生成直播流链接；修改网易云接口端口前请停止所有服务。</p>
  </section>
  <section class="settings-group"><h3>房间信息</h3><div class="fields">
    <label>作者名称<input v-model="config.authorName"></label>
    <label>装饰文字<input v-model="config.backWords"></label>
  </div></section>
  <section v-for="[title, fields] in limits" :key="title" class="settings-group">
    <h3>{{ title }}</h3><div class="fields">
      <label v-for="[key, label] in fields" :key="key">{{ label }}<input type="number" v-model.number="config[key]"></label>
    </div>
  </section>
  <section class="settings-group"><h3>存储与安全</h3>
    <label>音乐缓存上限<input v-model="config.cacheMaxSize"></label>
    <label class="check"><input type="checkbox" v-model="config.authRateLimitEnabled">限制登录尝试频率</label>
    <div v-if="config.authRateLimitEnabled" class="fields">
      <label>允许尝试次数<input type="number" v-model.number="config.authMaxAttempts"></label>
      <label>统计窗口（秒）<input type="number" v-model.number="config.authWindowSeconds"></label>
      <label>阻止登录时长（秒）<input type="number" v-model.number="config.authBlockDuration"></label>
    </div>
  </section>
</template>
