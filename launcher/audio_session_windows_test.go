package main

import "testing"

func TestAudioScope(t *testing.T) {
	tree := map[uint32]audioParent{2: {1, true}, 3: {2, true}, 4: {8, true}, 5: {1, false}, 6: {5, true}, 7: {7, true}, 9: {1, true}, 10: {1, true}}
	start := func(pid uint32) (int64, bool) {
		if pid == 9 {
			return 0, true
		} // stale PID from before this player
		return int64(pid), pid != 10
	}
	for pid := uint32(0); pid <= 10; pid++ {
		if ownsPlayerAudio(1, pid, tree, start) != (pid >= 1 && pid <= 3) {
			t.Errorf("unexpected ownership of %d", pid)
		}
	}
}
