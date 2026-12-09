//go:build linux

package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func describeRemainingProcesses(pids []int) string {
	parts := make([]string, 0, len(pids))
	for _, pid := range pids {
		cmd := readLinuxProcessSummary(pid)
		if cmd != "" {
			parts = append(parts, fmt.Sprintf("pid=%d (%s)", pid, cmd))
		} else {
			parts = append(parts, fmt.Sprintf("pid=%d", pid))
		}
	}
	return strings.Join(parts, ", ")
}

func readLinuxProcessSummary(pid int) string {
	pidStr := strconv.Itoa(pid)
	if data, err := os.ReadFile(filepath.Join("/proc", pidStr, "cmdline")); err == nil {
		text := strings.TrimSpace(strings.ReplaceAll(string(data), "\x00", " "))
		if text != "" {
			if len(text) > 120 {
				text = text[:120] + "..."
			}
			return text
		}
	}
	if data, err := os.ReadFile(filepath.Join("/proc", pidStr, "comm")); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}
