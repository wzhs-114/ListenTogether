import test from 'node:test';
import assert from 'node:assert/strict';
import { bufferedAheadMs, canResumeLocalHold } from '../src/utils/localAudioBuffer.js';

const ranges = {
    length: 2,
    start: n => [0, 8][n],
    end: n => [4, 14][n],
};

test('local hold only releases when enough buffer covers the live position', () => {
    assert.equal(bufferedAheadMs(ranges, 9000), 5000);
    assert.equal(bufferedAheadMs(ranges, 5000), 0);
    assert.equal(canResumeLocalHold(ranges, 9000, 100, false), false);
    assert.equal(canResumeLocalHold(ranges, 9000, 1800, true), false);
    assert.equal(canResumeLocalHold(ranges, 9000, 1800, false), true);
    assert.equal(canResumeLocalHold(ranges, 13000, 1800, false), false);
});
