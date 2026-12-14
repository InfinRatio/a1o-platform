package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/InfinRatio/a1o-platform/common/config"
)

const (
	// sandboxOutputLimit caps combined stdout+stderr captured per run.
	sandboxOutputLimit = 64 << 10
	// sandboxMemoryLimit caps Python's address space in bytes; Node gets a
	// V8 heap cap (sandboxNodeHeapMB) instead because its VM reserves far
	// more virtual memory than it commits.
	sandboxMemoryLimit = int64(512 << 20)
	sandboxNodeHeapMB  = 512
	// sandboxFileSizeBytes caps files the run may create (8 MiB).
	sandboxFileSizeBytes = int64(8 << 20)
	// sandboxProcessLimit caps processes per run so fork bombs cannot
	// exhaust the host; sandboxOpenFileLimit caps open descriptors.
	sandboxProcessLimit  = 64
	sandboxOpenFileLimit = 256
)

// Sandbox executes model code with a private filesystem, PID, user and
// IPC namespaces. Only explicitly network-enabled runs share host networking.
type Sandbox struct{}

func isolationArgs(network bool) []string {
	args := []string{"--die-with-parent", "--new-session", "--unshare-user", "--disable-userns", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--cap-drop", "ALL",
		"--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/usr/lib", "/usr/lib",
		"--ro-bind-try", "/usr/lib64", "/usr/lib64", "--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/usr/share/nodejs", "/usr/share/nodejs", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--chdir", "/tmp"}
	if network {
		for _, file := range []string{"/etc/resolv.conf", "/etc/hosts", "/etc/ssl/certs"} {
			args = append(args, "--ro-bind-try", file, file)
		}
	} else {
		args = append(args, "--unshare-net")
	}
	return args
}

func isolationReady(network bool) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bwrap", append(isolationArgs(network), "--", "/usr/bin/prlimit", "--version")...)
	cmd.Env = []string{"PATH=/usr/bin"}
	return cmd.Run() == nil
}

// Languages reports runtimes visible inside an available isolation boundary.
func (s *Sandbox) Languages() []string {
	if !isolationReady(config.ChatSandboxNetworkEnabled) {
		return nil
	}
	var languages []string
	if _, err := exec.LookPath("/usr/bin/python3"); err == nil {
		languages = append(languages, "python")
	}
	if _, err := exec.LookPath("/usr/bin/node"); err == nil {
		languages = append(languages, "javascript")
	}
	return languages
}

// Available reports whether this host can offer isolated execution.
func (s *Sandbox) Available() bool {
	return len(s.Languages()) > 0
}

// Execute runs the code and returns captured output; a non-nil error marks
// the run as failed for the model (timeout, non-zero exit, missing runtime).
func (s *Sandbox) Execute(ctx context.Context, language string, code string) (string, error) {
	bin, filename := "", ""
	switch language {
	case "python", "python3":
		bin, filename = "python3", "main.py"
	case "javascript", "js", "node":
		bin, filename = "node", "main.js"
	default:
		return "", fmt.Errorf("不支持的语言 %q", language)
	}
	if _, err := exec.LookPath("/usr/bin/" + bin); err != nil {
		return "", fmt.Errorf("%s 运行时不可用", bin)
	}
	dir, err := os.MkdirTemp("", "chat-sandbox-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, filename), []byte(code), 0600); err != nil {
		return "", err
	}

	timeout := config.ChatSandboxTimeoutSeconds
	if timeout <= 0 {
		timeout = 30
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	network := config.ChatSandboxNetworkEnabled
	wrapper, err := exec.LookPath("bwrap")
	if err != nil {
		return "", errors.New("沙箱隔离不可用，请安装 bubblewrap")
	}
	limits := []string{
		"--cpu=" + strconv.Itoa(timeout),
		"--fsize=" + strconv.Itoa(int(sandboxFileSizeBytes)),
		"--nofile=" + strconv.Itoa(sandboxOpenFileLimit),
	}
	limits = append(limits, "--nproc="+strconv.Itoa(sandboxProcessLimit))
	if bin == "python3" {
		limits = append(limits, "--as="+strconv.Itoa(int(sandboxMemoryLimit)))
	}
	args := append(isolationArgs(network), "--ro-bind", dir, "/src", "--", "/usr/bin/prlimit")
	args = append(args, limits...)
	args = append(args, "--", "/usr/bin/"+bin, "/src/"+filename)
	cmd := exec.Command(wrapper, args...)
	cmd.Env = []string{
		"PATH=/usr/bin",
		"HOME=/tmp",
		"LANG=C.UTF-8",
		"PYTHONDONTWRITEBYTECODE=1",
	}
	if bin == "node" {
		// Node runs without an address-space rlimit (V8 reserves far more
		// memory than it commits), so cap its old-space heap instead.
		cmd.Env = append(cmd.Env, fmt.Sprintf("NODE_OPTIONS=--max-old-space-size=%d", sandboxNodeHeapMB))
	}
	cmd.SysProcAttr = sandboxSysProcAttr()
	output := &limitedBuffer{limit: sandboxOutputLimit}
	cmd.Stdout = output
	cmd.Stderr = output
	// The watcher reads the pid through an atomic published after Start, so
	// it never races the Cmd's process field.
	var pid atomic.Int64
	watchProcessGroup(&pid, runCtx.Done())
	if err := cmd.Start(); err != nil {
		return output.String(), fmt.Errorf("进程启动失败: %v", err)
	}
	pid.Store(int64(cmd.Process.Pid))
	if err := cmd.Wait(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return output.String(), errors.New("代码执行超时")
		}
		return output.String(), fmt.Errorf("进程异常退出: %v", err)
	}
	if runCtx.Err() == context.Canceled || ctx.Err() == context.Canceled {
		return output.String(), errors.New("执行被取消")
	}
	return output.String(), nil
}

// sandboxContext bounds one tool call independently of the turn context.
func sandboxContext(ctx context.Context) (context.Context, context.CancelFunc) {
	seconds := config.ChatSandboxTimeoutSeconds
	if seconds <= 0 {
		seconds = 30
	}
	return context.WithTimeout(ctx, time.Duration(seconds+5)*time.Second)
}

// limitedBuffer captures at most limit bytes, discarding the rest.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	room := l.limit - l.buf.Len()
	if room <= 0 {
		return len(p), nil
	}
	if len(p) > room {
		l.buf.Write(p[:room])
	} else {
		l.buf.Write(p)
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	out := l.buf.String()
	if l.buf.Len() >= l.limit {
		out += "\n[输出超过上限，已截断]"
	}
	return out
}
