import assert from 'node:assert/strict';
import test from 'node:test';
import { queuePeriodTitle } from '../src/utils/dayPeriod.js';

const cases = [
  [2, 0, '深夜的点歌单'],
  [4, 59, '深夜的点歌单'],
  [5, 0, '今早的点歌单'],
  [10, 59, '今早的点歌单'],
  [11, 0, '午间的点歌单'],
  [12, 0, '午间的点歌单'],
  [13, 59, '午间的点歌单'],
  [14, 0, '午后的点歌单'],
  [15, 30, '午后的点歌单'],
  [17, 59, '午后的点歌单'],
  [18, 0, '今晚的点歌单'],
  [20, 0, '今晚的点歌单'],
  [22, 59, '今晚的点歌单'],
  [23, 0, '深夜的点歌单'],
  [23, 30, '深夜的点歌单'],
];

for (const [hour, minute, title] of cases) {
  const time = [hour, minute].map(value => String(value).padStart(2, '0')).join(':');
  test(`queue title at local ${time}`, () => {
    assert.equal(queuePeriodTitle(new Date(2026, 0, 15, hour, minute)), title);
  });
}
