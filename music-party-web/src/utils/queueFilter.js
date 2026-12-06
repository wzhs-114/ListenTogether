// 队列筛选纯函数：按歌名、歌手、点歌人昵称做大小写不敏感的即时过滤。
// 队列少于 QUEUE_FILTER_MIN_LENGTH 首时不提供筛选，调用方据此决定是否显示筛选框。

export const QUEUE_FILTER_MIN_LENGTH = 4;
export const FM_PLATFORM = 'netease-fm';
export const FM_DISPLAY_LABEL = '私人电台';

export function normalizeQueueFilterTerm(term) {
  if (typeof term !== 'string') return '';
  return term.trim().toLowerCase();
}

export function queueItemFilterText(item, resolveName) {
  const music = item?.music ?? {};
  const artists = Array.isArray(music.artists) ? music.artists.filter(Boolean).join(' / ') : '';
  const enqueuedBy = item?.enqueuedBy ?? {};
  const requester = typeof resolveName === 'function'
    ? resolveName(enqueuedBy.token, enqueuedBy.name)
    : enqueuedBy.name;
  // 电台条目在队列行里显示「私人电台」而不是点歌人，筛选必须把这个界面标签一并纳入，
  // 否则用户照着界面上看到的文字输入却搜不到。
  const parts = [music.name, artists, requester];
  if (music.platform === FM_PLATFORM) parts.push(FM_DISPLAY_LABEL);
  return parts.filter(Boolean).join('\n');
}

export function queueItemMatchesFilter(item, term, resolveName) {
  const needle = normalizeQueueFilterTerm(term);
  if (!needle) return true;
  return queueItemFilterText(item, resolveName).toLowerCase().includes(needle);
}

export function filterQueueItems(items, term, resolveName) {
  const list = Array.isArray(items) ? items : [];
  const needle = normalizeQueueFilterTerm(term);
  if (!needle) return list;
  return list.filter(item => queueItemMatchesFilter(item, needle, resolveName));
}
