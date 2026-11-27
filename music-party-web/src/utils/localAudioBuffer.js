// Buffer only counts if it covers the requested position. An already played
// range or data past a gap cannot start this listener at the room's live head.
export function bufferedAheadMs(ranges, positionMs) {
    const seconds = positionMs / 1000;
    if (!ranges || !Number.isFinite(seconds) || seconds < 0) return 0;
    for (let i = 0; i < ranges.length; i++) {
        if (ranges.start(i) <= seconds && seconds < ranges.end(i)) {
            return (ranges.end(i) - seconds) * 1000;
        }
    }
    return 0;
}

export function canResumeLocalHold(ranges, liveMs, elapsedMs, roomPaused) {
    return !roomPaused && elapsedMs >= 1500 && bufferedAheadMs(ranges, liveMs) >= 3000;
}
