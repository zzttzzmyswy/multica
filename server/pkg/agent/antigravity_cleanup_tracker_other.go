//go:build !linux && !darwin

package agent

import "os/exec"

func newAntigravityProcessTracker(cmd *exec.Cmd) piProcessTracker {
	return &antigravityGroupProcessTracker{cmd: cmd, gone: waitProcessGroupGone}
}
