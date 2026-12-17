package remoteManager

import (
	"fmt"
	"strings"

	"github.com/sdslabs/beastv4/core/config"
	"github.com/sdslabs/beastv4/pkg/cr"
)

func checkerCommand(name string, checkerConfig cr.CheckerConfig) string {
	args := append([]string{"docker"}, cr.CheckerRunArgs(name, checkerConfig)...)
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellQuote(arg)
	}
	return fmt.Sprintf("timeout -k 5 %d %s", int(checkerConfig.Timeout.Seconds()), strings.Join(quoted, " "))
}

func RunCheckerRemote(server config.AvailableServer, checkerConfig cr.CheckerConfig) (cr.ExecResult, error) {
	name := cr.NewCheckerName(checkerConfig.InstanceID)
	result, err := RunCommandOnServerWithExit(server, checkerCommand(name, checkerConfig))
	if err != nil {
		return result, err
	}

	if result.ExitCode == cr.CheckerTimeoutExitCode || result.ExitCode == 137 {
		result.ExitCode = cr.CheckerTimeoutExitCode
		if _, err := RunCommandOnServerWithExit(server, "docker rm -f "+shellQuote(name)); err != nil {
			return result, fmt.Errorf("failed to remove timed out checker %s: %w", name, err)
		}
		return result, nil
	}
	return result, cr.CheckerStartError(result)
}
