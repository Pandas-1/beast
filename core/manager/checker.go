package manager

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/sdslabs/beastv4/core"
	"github.com/sdslabs/beastv4/core/cache"
	cfg "github.com/sdslabs/beastv4/core/config"
	"github.com/sdslabs/beastv4/core/database"
	"github.com/sdslabs/beastv4/pkg/cr"
	"github.com/sdslabs/beastv4/pkg/remoteManager"
)

func loadStagedConfig(challengeName string) (cfg.BeastChallengeConfig, error) {
	var config cfg.BeastChallengeConfig
	configFile := filepath.Join(core.BEAST_GLOBAL_DIR, core.BEAST_STAGING_DIR, challengeName, core.CHALLENGE_CONFIG_FILE_NAME)
	if _, err := toml.DecodeFile(configFile, &config); err != nil {
		return config, fmt.Errorf("failed to load challenge config: %w", err)
	}
	return config, nil
}

func RunChallengeChecker(challenge *database.Challenge, instance *cache.Instance) (cr.ExecResult, error) {
	config, err := loadStagedConfig(challenge.Name)
	if err != nil {
		return cr.ExecResult{ExitCode: 1}, err
	}
	checker := config.Challenge.Checker
	if checker == nil || challenge.CheckerImageId == "" {
		return cr.ExecResult{ExitCode: 1},
		fmt.Errorf("%s challenge config did not contain checker image id", challenge.Name)
	}

	network, err := CheckerNetwork(instance)
	if err != nil {
		return cr.ExecResult{ExitCode: 1}, err
	}
	checkerConfig := cr.CheckerConfig{
		ImageID: challenge.CheckerImageId,
		InstanceID: instance.InstanceID,
		Network: network,
		Timeout: time.Duration(checker.TimeoutSeconds()) * time.Second,
	}
	if checker.SharePID{
		checkerConfig.PIDContainer = instance.ContainerID
	}
	if cfg.Cfg.UseLocalDockerDaemon(instance.ServerDeployed){
		return cr.RunChecker(checkerConfig)
	}
	return remoteManager.RunCheckerRemote(cfg.Cfg.AvailableServers[instance.ServerDeployed], checkerConfig)

}

func CheckerNetwork(instance *cache.Instance)(string, error) {
	if instance.DeploymentType != core.DEPLOYMENT_TYPES["docker_compose"] {
		return "container:" + instance.ContainerID, nil
	}
	if cfg.Cfg.UseLocalDockerDaemon(instance.ServerDeployed){
		return cr.GetSingleInternalNetworkForContainer(instance.ContainerID, core.HYDRA_NETWORK_NAME)
	}
	server := cfg.Cfg.AvailableServers[instance.ServerDeployed]
	return remoteManager.GetSingleInternalNetworkForContainerRemote(server, instance.ContainerID, core.HYDRA_NETWORK_NAME)
}
