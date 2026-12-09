package transcode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const stderrLimit = 64 << 10

type outputTail struct {
	data []byte
	// truncated 表示曾丢弃过开头的输出，此时第一行可能不完整。
	truncated bool
}

func (tail *outputTail) Write(data []byte) (int, error) {
	length := len(data)
	if length >= stderrLimit {
		tail.truncated = tail.truncated || length > stderrLimit || len(tail.data) > 0
		tail.data = append(tail.data[:0], data[length-stderrLimit:]...)
	} else {
		if excess := len(tail.data) + length - stderrLimit; excess > 0 {
			tail.data = tail.data[:copy(tail.data, tail.data[excess:])]
			tail.truncated = true
		}
		tail.data = append(tail.data, data...)
	}
	return length, nil
}

var logAddress = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s\x00-\x20'"<>]+|\?[^\s\x00-\x20'"<>]+`)

func (tail *outputTail) text() string {
	data := tail.data
	// 只在确实丢过开头、且后面还有完整内容时才去掉残缺的第一行，整段只有一行时保留。
	if tail.truncated {
		if _, after, found := bytes.Cut(data, []byte{'\n'}); found && len(after) > 0 {
			data = after
		}
	}
	return strings.TrimSpace(logAddress.ReplaceAllString(strings.ToValidUTF8(string(data), ""), "[redacted]"))
}

type Process struct {
	cmd      *exec.Cmd
	group    processGroup
	stdin    io.WriteCloser
	done     chan struct{}
	stopOnce sync.Once
	mu       sync.Mutex
	exited   bool
	stopping atomic.Bool
	fallback bool
	err      error
}

func startProcess(program string, args []string, dir string, input io.Reader, output io.Writer, finish func(error, time.Duration, bool, string) bool) (*Process, error) {
	cmd := exec.Command(program, args...)
	cmd.Dir, cmd.Stdout = dir, output
	var tail outputTail
	cmd.Stderr = &tail
	process := &Process{cmd: cmd, done: make(chan struct{})}
	if input == nil {
		var err error
		if process.stdin, err = cmd.StdinPipe(); err != nil {
			return nil, err
		}
	} else {
		cmd.Stdin = input
	}
	setupProcess(cmd)
	started := time.Now()
	if err := cmd.Start(); err != nil {
		if process.stdin != nil {
			_ = process.stdin.Close()
		}
		return nil, err
	}
	process.group = attachGroup(cmd)
	go func() {
		process.err = cmd.Wait()
		process.mu.Lock()
		process.exited = true
		process.group.release()
		process.mu.Unlock()
		if finish != nil {
			process.fallback = finish(process.err, time.Since(started), process.stopping.Load(), tail.text())
		}
		close(process.done)
	}()
	return process, nil
}

func (process *Process) Done() <-chan struct{} { return process.done }

func (process *Process) Err() error {
	<-process.done
	return process.err
}

func (process *Process) Fallback() bool {
	<-process.done
	return process.fallback
}

func (process *Process) Pause(paused bool) {
	process.mu.Lock()
	defer process.mu.Unlock()
	if !process.exited {
		process.group.pause(process.cmd, paused)
	}
}

func (process *Process) Stop() {
	process.stopOnce.Do(func() {
		process.mu.Lock()
		if process.exited {
			process.mu.Unlock()
			<-process.done
			return
		}
		process.stopping.Store(true)
		process.group.pause(process.cmd, false)
		process.group.stop(process.cmd, process.stdin)
		process.mu.Unlock()
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-process.done:
		case <-timer.C:
			process.mu.Lock()
			if !process.exited {
				process.group.kill(process.cmd)
			}
			process.mu.Unlock()
			<-process.done
		}
	})
}

func probeCommand(ctx context.Context, ffmpeg string, args []string, input []byte) ([]byte, bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var output bytes.Buffer
	process, err := startProcess(ffmpeg, args, "", bytes.NewReader(input), &output, nil)
	if err != nil {
		return nil, false
	}
	select {
	case <-process.Done():
		return output.Bytes(), process.Err() == nil
	case <-ctx.Done():
		process.Stop()
		return nil, false
	}
}

func reportExit(err error, duration time.Duration, stopped bool, diagnostic string) {
	if err != nil && !stopped && !errors.Is(err, context.Canceled) {
		slog.Warn("ffmpeg exited unexpectedly", "elapsed", duration.Round(time.Millisecond), "detail", diagnostic)
	}
}
