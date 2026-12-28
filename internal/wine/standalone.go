package wine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Keep an inherited Wine shell from selecting another prefix or server.
func (m *Manager) wineEnv(b Bottle) []string {
	env := os.Environ()
	clean := env[:0]
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "WINEPREFIX", "WINELOADER", "WINESERVER", "WINEDLLPATH", "WINEARCH", "CX_BOTTLE":
			continue
		}
		clean = append(clean, kv)
	}
	return append(clean, "WINEPREFIX="+b.Path, "WINESERVER="+m.rt.WineServer, "WINELOADER="+m.rt.Wine)
}

func (m *Manager) command(ctx context.Context, b Bottle, c Cmd, wait bool) (*exec.Cmd, error) {
	if m.rt.Wine == "" {
		//nolint:gosec // G204: local CrossOver executable and an argument vector.
		return exec.CommandContext(ctx, m.rt.CxStart, cxstartArgs(b, c, wait)...), nil
	}
	if !filepath.IsAbs(b.Path) {
		return nil, fmt.Errorf("wine: missing absolute prefix for %s", b.Name)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Detached games have their own lifetime. Closing Typhon must not kill Wine.
	if !wait {
		ctx = context.WithoutCancel(ctx)
	}
	//nolint:gosec // G204: local Wine executable, no shell.
	cmd := exec.CommandContext(ctx, m.rt.Wine, append([]string{c.Path}, c.Args...)...)
	cmd.Env = m.wineEnv(b)
	if c.WorkDir != "" {
		table, err := drives(b.Path)
		if err != nil {
			return nil, err
		}
		dir, ok := table.toNative(c.WorkDir)
		if !ok || len(c.WorkDir) < 3 || c.WorkDir[2] != '\\' {
			return nil, fmt.Errorf("%w: %s", ErrNoDriveForPath, c.WorkDir)
		}
		cmd.Dir = dir
		cmd.Env = append(cmd.Env, "PWD="+dir)
	}
	if c.DLLOverrides != "" {
		cmd.Env = append(cmd.Env, "WINEDLLOVERRIDES="+c.DLLOverrides)
	}
	if c.DebugMessages != "" {
		cmd.Env = append(cmd.Env, "WINEDEBUG="+c.DebugMessages)
	}
	return cmd, nil
}

// A guarded installer needs drive_c and dosdevices before it can stage its bridge.
func (m *Manager) initPrefix(ctx context.Context, path string) error {
	if err := os.MkdirAll(m.BottlesDir, 0700); err != nil {
		return fmt.Errorf("wine: create prefix root: %w", err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		return fmt.Errorf("wine: reserve prefix: %w", err)
	}
	b := Bottle{Path: path, Name: filepath.Base(path)}
	cmd, err := m.command(ctx, b, Cmd{Path: "wineboot.exe", Args: []string{"-i"}}, true)
	if err != nil {
		return cleanupFailedBottle(path, err)
	}
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if stopErr := m.Kill(b); stopErr != nil {
			return fmt.Errorf("%w: wineboot: %w: %w", ErrTreeNotStopped, err, stopErr)
		}
		return cleanupFailedBottle(path, fmt.Errorf("wineboot: %w", err))
	}
	for _, name := range []string{"drive_c", "dosdevices"} {
		info, err := os.Lstat(filepath.Join(path, name))
		if err != nil || !info.IsDir() {
			return cleanupFailedBottle(path, fmt.Errorf("wineboot: missing %s", name))
		}
	}
	return nil
}
