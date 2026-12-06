import assert from 'node:assert/strict';
import test from 'node:test';
import {
  FM_DISPLAY_LABEL,
  FM_PLATFORM,
  QUEUE_FILTER_MIN_LENGTH,
  filterQueueItems,
  normalizeQueueFilterTerm,
  queueItemFilterText,
  queueItemMatchesFilter
} from '../src/utils/queueFilter.js';

const item = (queueId, name, artists, enqueuedBy) => ({
  queueId,
  music: { name, artists },
  enqueuedBy
});

const queue = [
  item('a', '晴天', ['周杰伦'], { token: 't1', name: '小满' }),
  item('b', 'Bohemian Rhapsody', ['Queen'], { token: 't2', name: 'Ada' }),
  item('c', '夜曲', ['周杰伦', 'Live Band'], { token: 't1', name: '小满' }),
  item('d', 'Yellow', ['Coldplay'], { token: 't3', name: 'Bob' })
];

test('筛选阈值固定为 4 首', () => {
  assert.equal(QUEUE_FILTER_MIN_LENGTH, 4);
});

test('归一化：去首尾空格并转小写，非字符串返回空串', () => {
  assert.equal(normalizeQueueFilterTerm('  QueeN '), 'queen');
  assert.equal(normalizeQueueFilterTerm('   '), '');
  assert.equal(normalizeQueueFilterTerm(undefined), '');
  assert.equal(normalizeQueueFilterTerm(null), '');
  assert.equal(normalizeQueueFilterTerm(42), '');
});

test('空筛选词原样返回同一数组，不触发过滤', () => {
  assert.equal(filterQueueItems(queue, ''), queue);
  assert.equal(filterQueueItems(queue, '   '), queue);
  assert.equal(filterQueueItems(queue, undefined), queue);
});

test('按歌名匹配，大小写不敏感', () => {
  assert.deepEqual(filterQueueItems(queue, 'bohemian').map(i => i.queueId), ['b']);
  assert.deepEqual(filterQueueItems(queue, 'YELLOW').map(i => i.queueId), ['d']);
});

test('按歌手匹配，命中该歌手的全部歌曲', () => {
  assert.deepEqual(filterQueueItems(queue, ' 周杰伦 ').map(i => i.queueId), ['a', 'c']);
});

test('按点歌人昵称匹配，优先使用解析后的昵称', () => {
  const resolveName = (token, fallback) => (token === 't2' ? '阿达' : fallback);
  assert.deepEqual(filterQueueItems(queue, '阿达', resolveName).map(i => i.queueId), ['b']);
  assert.deepEqual(filterQueueItems(queue, 'ada', resolveName).map(i => i.queueId), []);
  assert.deepEqual(filterQueueItems(queue, '小满', resolveName).map(i => i.queueId), ['a', 'c']);
});

test('无解析函数时回退到队列自带昵称', () => {
  assert.equal(queueItemFilterText(queue[1]), 'Bohemian Rhapsody\nQueen\nAda');
  assert.equal(queueItemMatchesFilter(queue[1], 'ada'), true);
});

test('无命中返回空数组', () => {
  assert.deepEqual(filterQueueItems(queue, '不存在的歌'), []);
});

test('字段缺失不抛错', () => {
  const broken = [{ queueId: 'x' }, { queueId: 'y', music: {}, enqueuedBy: {} }, null];
  assert.deepEqual(filterQueueItems(broken, 'zzz'), []);
  assert.deepEqual(filterQueueItems(broken, ''), broken);
  assert.equal(queueItemMatchesFilter(null, ''), true);
  assert.equal(queueItemMatchesFilter(null, 'a'), false);
});

test('非数组输入按空队列处理', () => {
  assert.deepEqual(filterQueueItems(undefined, 'a'), []);
});

test('电台条目按界面显示的「私人电台」也能筛到', () => {
  const fm = item('fm', '私人FM', ['私人电台'], { token: 't9', name: 'AUTO_DJ' });
  fm.music.platform = FM_PLATFORM;
  assert.equal(FM_DISPLAY_LABEL, '私人电台');
  assert.deepEqual(filterQueueItems([fm], '私人电台').map(i => i.queueId), ['fm']);
  assert.deepEqual(filterQueueItems([fm], ' 私人电台 ').map(i => i.queueId), ['fm']);
});

test('电台条目仍可按歌名与点歌人昵称筛选，且不误伤普通条目', () => {
  const fm = item('fm', '私人FM', ['周杰伦'], { token: 't1', name: '小满' });
  fm.music.platform = FM_PLATFORM;
  const mixed = [fm, ...queue];
  assert.deepEqual(filterQueueItems(mixed, '私人FM').map(i => i.queueId), ['fm']);
  assert.deepEqual(filterQueueItems(mixed, '小满').map(i => i.queueId), ['fm', 'a', 'c']);
  assert.deepEqual(filterQueueItems(mixed, '电台').map(i => i.queueId), ['fm']);
  assert.equal(queueItemFilterText(queue[1]), 'Bohemian Rhapsody\nQueen\nAda');
});
