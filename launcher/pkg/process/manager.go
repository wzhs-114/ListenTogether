package process

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

type childRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type ServiceManager struct {
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	mu         sync.RWMutex
	children   map[string]*childRun
	LogChannel chan string
	// Observers are set before starting processes and must not block.
	OnOutput    func(name, line string)
	OnExit      func(name string)
	OnLifecycle func(string)
	once        sync.Once
}

func NewServiceManager() *ServiceManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &ServiceManager{ctx: ctx, cancel: cancel, children: make(map[string]*childRun), LogChannel: make(chan string, 100)}
}
func (m *ServiceManager) emit(s string) {
	select {
	case m.LogChannel <- s:
	default:
	}
}
func (m *ServiceManager) StartProcess(name, command, dir string, env []string, args ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil || m.children[name] != nil {
		return fmt.Errorf("服务已关闭或 %s 已在运行", name)
	}
	ctx, cancel := context.WithCancel(m.ctx)
	started := false
	defer func() {
		if !started {
			cancel()
		}
	}()
	cmd := exec.CommandContext(ctx, command, args...)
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
	started = true
	start := time.Now()
	run := &childRun{cancel: cancel, done: make(chan struct{})}
	m.children[name] = run
	if m.OnLifecycle != nil {
		m.OnLifecycle(name + " 进程已启动")
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		var readers sync.WaitGroup
		readers.Add(2)
		go func() { defer readers.Done(); m.captureOutput(name, stdout) }()
		go func() { defer readers.Done(); m.captureOutput(name, stderr) }()
		readers.Wait()
		err := cmd.Wait()
		requested := ctx.Err() != nil
		cancel()
		m.mu.Lock()
		delete(m.children, name)
		m.mu.Unlock()
		defer close(run.done)
		if m.OnExit != nil {
			m.OnExit(name)
		}
		code := cmd.ProcessState.ExitCode()
		if m.OnLifecycle != nil {
			m.OnLifecycle(fmt.Sprintf("%s 退出：code=%d，运行=%s，已请求停止=%t", name, code, time.Since(start).Round(time.Second), requested))
		}
		elapsed := time.Since(start).Round(time.Second)
		if err != nil && !requested {
			m.emit(fmt.Sprintf("[ERROR] %s 异常退出（退出码 %d，运行 %s）", name, code, elapsed))
		} else {
			m.emit(fmt.Sprintf("[SYSTEM] %s 已停止（退出码 %d，运行 %s，请求停止=%t）", name, code, elapsed, requested))
		}
	}()
	return nil
}

// StopProcess rolls back a failed component without stopping an existing room.
func (m *ServiceManager) StopProcess(name string) {
	m.mu.RLock()
	r := m.children[name]
	m.mu.RUnlock()
	if r != nil {
		r.cancel()
		<-r.done
	}
}
func (m *ServiceManager) GetStatuses() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r := map[string]bool{"NETEASE_API": false, "JAVA_SERVER": false}
	for k := range m.children {
		r[k] = true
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
	m.once.Do(func() { m.mu.Lock(); m.cancel(); m.mu.Unlock(); m.wg.Wait(); close(m.LogChannel) })
}
