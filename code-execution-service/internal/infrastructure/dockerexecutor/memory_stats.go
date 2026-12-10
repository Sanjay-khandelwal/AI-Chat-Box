package dockerexecutor

import (
	"context"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func (runner *Runner) sampleMemory(
	ctx context.Context,
	containerID string,
	maximum *atomic.Int64,
	wait *sync.WaitGroup,
) {
	defer wait.Done()
	ticker := time.NewTicker(runner.config.MemorySamplingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			command := exec.CommandContext(
				ctx,
				runner.config.Binary,
				"stats",
				"--no-stream",
				"--format",
				"{{.MemUsage}}",
				containerID,
			)
			output, err := command.Output()
			if err != nil {
				continue
			}
			used, ok := parseMemoryUsage(string(output))
			if !ok {
				continue
			}
			for current := maximum.Load(); used > current; current = maximum.Load() {
				if maximum.CompareAndSwap(current, used) {
					break
				}
			}
		}
	}
}

func parseMemoryUsage(value string) (int64, bool) {
	used, _, found := strings.Cut(strings.TrimSpace(value), " / ")
	if !found {
		return 0, false
	}
	used = strings.TrimSpace(used)
	unit := ""
	for _, candidate := range []string{"KiB", "MiB", "GiB", "TiB", "kB", "MB", "GB", "TB", "B"} {
		if strings.HasSuffix(used, candidate) {
			unit = candidate
			used = strings.TrimSpace(strings.TrimSuffix(used, candidate))
			break
		}
	}
	number, err := strconv.ParseFloat(used, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
		return 0, false
	}
	multipliers := map[string]float64{
		"B":   1,
		"kB":  1000,
		"KiB": 1024,
		"MB":  1000 * 1000,
		"MiB": 1024 * 1024,
		"GB":  1000 * 1000 * 1000,
		"GiB": 1024 * 1024 * 1024,
		"TB":  1000 * 1000 * 1000 * 1000,
		"TiB": 1024 * 1024 * 1024 * 1024,
	}
	multiplier, exists := multipliers[unit]
	if !exists || number*multiplier > math.MaxInt64 {
		return 0, false
	}
	return int64(number * multiplier), true
}
