//go:build !darwin || devmock

package selfupdate

import (
	"fmt"
	"log/slog"
	"os/exec"
)

type execProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *execProc) Release()              {}
func (p *execProc) Pid() int              { return p.cmd.Process.Pid }
func (p *execProc) Kill() error           { return p.cmd.Process.Kill() }
func (p *execProc) Done() <-chan struct{} { return p.done }

func startHandoffProcess(exe string, args []string) (handoffProc, error) {
	env, err := workerEnvironment()
	if err != nil {
		return nil, err
	}
	//nolint:gosec // G204: exe is the launcher's own path just replaced by the verified build, args are generated here (invariant 33)
	cmd := exec.Command(exe, args...)
	cmd.Env = env
	cmd.SysProcAttr = handoffProcAttr()
	handoffOutput(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start the successor launcher: %w", err)
	}
	p := &execProc{cmd: cmd, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		if err := cmd.Wait(); err != nil {
			slog.Debug("successor launcher exited", "error", err)
		}
	}()
	return p, nil
}
