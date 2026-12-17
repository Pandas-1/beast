package cr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	CheckerTimeoutExitCode = 124 //if checker runs out oftime
	checkerEntryPoint      = "/check/check.sh"
	checkerMemory          = "256m"
	checkerCPU             = "0.5"
	CheckerPidsLimit       = "128"
	checkerOutputLimit     = 64 * 1024
)

type CheckerConfig struct {
	ImageID      string
	InstanceID   string
	Network      string
	PIDContainer string
	Timeout      time.Duration
}

func NewCheckerName(instanceID string) string {
	return fmt.Sprintf("beast-checker-%s-%s", instanceID, uuid.New().String()[:8])
}

// this gonna gimme the args to run the checker container safely
func CheckerRunArgs(name string, config CheckerConfig) []string {
	args := []string{
		"run", "--rm", "--pull", "never",
		"--name", name,
		"--network", config.Network,
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--read-only", "--tmpfs", "/tmp",
		"--memory", checkerMemory,
		"--cpus", checkerCPU,
		"--pids-limit", CheckerPidsLimit,
		"--log-driver", "none",
		"--label", "beast.instance=true",
		"--label", "beast.instance.id=" + config.InstanceID,
		"--label", "beast.checker=true",
	}
	if config.PIDContainer != "" {
		args = append(args, "--pid", "container:"+config.PIDContainer,
			"--cap-add", "SYS_PTRACE",
			"--cap-add", "DAC_READ_SEARCH",
		)
	}
	return append(args, "--entrypoint", checkerEntryPoint, config.ImageID)
}

func CheckerStartError(result ExecResult) error {
	switch result.ExitCode {
	case 125, 126, 127: // docker failed?? command not executable, command not found
		return fmt.Errorf("checker could not run (exit code %d): %s", result.ExitCode, result.Output)
	default:
		return nil
	}
}

// my clanker said  i need limited buffer in checker output cuz we dont want checker output to fill beast memory, idk ask clod
type limitedbuffer struct {
	buffer bytes.Buffer
}

func (b *limitedbuffer) Write(data []byte) (int, error) {
	if space := checkerOutputLimit - b.buffer.Len(); space > 0 {
		b.buffer.Write(data[:min(space, len(data))])
	}
	return len(data), nil
}

func RunChecker(config CheckerConfig) (ExecResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), config.Timeout)
	defer cancel()

	name := NewCheckerName(config.InstanceID)
	output := &limitedbuffer{}
	cmd := exec.CommandContext(ctx, "docker", CheckerRunArgs(name, config)...)
	cmd.Env = dockerCommandEnv()
	cmd.Stdout = output
	cmd.Stderr = output

	err := cmd.Run()
	result := ExecResult{Output: strings.TrimSpace(output.buffer.String())}
	if err == nil {
		return result, nil
	}
	if ctx.Err() != nil {
		result.ExitCode = CheckerTimeoutExitCode
		if out, err := newDockerCmd("rm", "-f", name).CombinedOutput(); err != nil {
			return result, fmt.Errorf("failed to remove timed out checker %s: %w: %s", name, err, out)
		}
		return result, nil
	}

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		result.ExitCode = 1
		return result, fmt.Errorf("failed to start checker %w", err)
	}
	result.ExitCode = exitErr.ExitCode()
	return result, CheckerStartError(result)
}
