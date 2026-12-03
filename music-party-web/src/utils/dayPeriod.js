export function dayPeriod(date = new Date()) {
  const hour = date.getHours();
  if (hour < 5 || hour >= 23) return '深夜';
  if (hour < 11) return '今早';
  if (hour < 14) return '午间';
  if (hour < 18) return '午后';
  return '今晚';
}

export function queuePeriodTitle(date = new Date()) {
  return `${dayPeriod(date)}的点歌单`;
}
