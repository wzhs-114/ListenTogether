//go:build windows

package main

import "errors"

type guideState struct {
	root, note string
	done       bool
	err        error
}

// Never start, close or modify another program. After discovery, pin this
// directory even if the user opens another copy while closing the first one.
func checkGuide(root string, manifest release) guideState {
	if root == "" {
		paths, err := runningLaunchers()
		if err != nil {
			return guideState{note: "暂时无法查看运行中的程序，正在重试。也可以手动选择。"}
		}
		found := findInstalls(paths, nil, manifest)
		switch len(found) {
		case 0:
			if len(paths) != 0 {
				return guideState{note: "检测到同名程序，但版本或文件不匹配。请确认更新包适用的版本。"}
			}
			return guideState{}
		case 1:
			if found[0].current {
				return guideState{root: found[0].root, done: true}
			}
			root = found[0].root
		default:
			return guideState{note: "有多份一起听正在运行。请只保留要更新的那一份。"}
		}
	}
	err := requireStopped(root)
	if errors.Is(err, errRunning) {
		return guideState{root: root}
	}
	return guideState{root: root, done: true, err: err}
}

func (s guideState) page() panel {
	if s.root != "" {
		return panel{title: "已找到一起听，请退出旧版", line: "关闭播放窗口和启动器后，这里会自动继续。", detail: s.root, secondary: "更换位置"}
	}
	return panel{title: "请像平时一样打开一起听", line: "保持这个窗口打开，我们会自动找到旧版。", detail: s.note, secondary: "手动选择"}
}

func guideInstall(root string, manifest release) (string, error) {
	state := guideState{root: root}
	samples := make(chan guideState, 1)
	busy := false
	result := showPanel(state.page(), func() (panel, bool) {
		select {
		case next := <-samples:
			busy = false
			state = next
		default:
		}
		if !state.done && !busy {
			busy = true
			go func(dir string) { samples <- checkGuide(dir, manifest) }(state.root)
		}
		return state.page(), state.done
	})
	switch result {
	case dialogYes:
		return state.root, state.err
	case dialogNo:
		return "", errChooseAnother
	default:
		return "", nil
	}
}
