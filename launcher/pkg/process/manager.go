package process

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
)

type ServiceManager struct {
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	mu         sync.RWMutex
	statuses   map[string]bool
	LogChannel chan string
	// Observers are set before starting processes and must not block.
	OnOutput func(name, line string)
	OnExit   func(name string)
	once     sync.Once
}

func NewServiceManager() *ServiceManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &ServiceManager{ctx: ctx, cancel: cancel, statuses: make(map[string]bool), LogChannel: make(chan string, 100)}
}
func (m *ServiceManager) emit(s string) {
	select {
	case m.LogChannel <- s:
	default:
	}
}
func (m *ServiceManager) StartProcess(name, command, dir string, env []string, args ...string) error {
	cmd := exec.CommandContext(m.ctx, command, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	prepareCommand(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("无法读取 %s 输出", name)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("无法读取 %s 错误输出", name)
	}
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 %s，请检查配套文件是否完整", name)
	}
	m.setStatus(name, true)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		var readers sync.WaitGroup
		readers.Add(2)
		go func() { defer readers.Done(); m.captureOutput(name, stdout) }()
		go func() { defer readers.Done(); m.captureOutput(name, stderr) }()
		readers.Wait()
		err := cmd.Wait()
		m.setStatus(name, false)
		if m.OnExit != nil {
			m.OnExit(name)
		}
		if err != nil && m.ctx.Err() == nil {
			m.emit(fmt.Sprintf("[ERROR] %s 异常退出，请查看前面的错误提示", name))
		} else {
			m.emit(fmt.Sprintf("[SYSTEM] %s 已停止", name))
		}
	}()
	return nil
}
func (m *ServiceManager) setStatus(name string, alive bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.statuses[name] = alive
}
func (m *ServiceManager) GetStatuses() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r := map[string]bool{"NETEASE_API": false, "JAVA_SERVER": false}
	for k, v := range m.statuses {
		r[k] = v
	}
	return r
}
func (m *ServiceManager) captureOutput(name string, r io.Reader) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), 1024*1024)
	for s.Scan() {
		if m.OnOutput != nil {
			m.OnOutput(name, s.Text())
		}
		m.emit(fmt.Sprintf("[%s] %s", name, s.Text()))
	}
}
func (m *ServiceManager) StopAll() {
	m.once.Do(func() { m.cancel(); m.wg.Wait(); close(m.LogChannel) })
}
