//go:build !linux

package agent

import (
	"fmt"
	"strings"
)

func describeRemainingProcesses(pids []int) string {
	parts := make([]string, 0, len(pids))
	for _, pid := range pids {
		parts = append(parts, fmt.Sprintf("pid=%d", pid))
	}
	return strings.Join(parts, ", ")
}
