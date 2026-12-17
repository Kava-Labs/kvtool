package generate

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/otiai10/copy"
)

var (
	// ConfigTemplatesDir is the absolute path to the config templates directory.
	// It's set at build time using an -X flag. eg -ldflags "-X github.com/kava-labs/kvtool/config/generate.ConfigTemplatesDir=/home/user1/kvtool/config/templates"
	ConfigTemplatesDir string
)

func GenerateDefaultConfig(generatedConfigDir, kavaDbBackend string) error {
	if err := GenerateKavaConfig("v0.10", generatedConfigDir, kavaDbBackend); err != nil {
		return err
	}
	if err := GenerateBnbConfig(generatedConfigDir); err != nil {
		return err
	}
	if err := GenerateDeputyConfig(generatedConfigDir); err != nil {
		return err
	}
	return nil
}

func GenerateKavaConfig(kavaConfigTemplate, generatedConfigDir, dbBackend string) error {
	// copy templates into generated config folder
	err := copy.Copy(filepath.Join(ConfigTemplatesDir, "kava", kavaConfigTemplate), filepath.Join(generatedConfigDir, "kava"))
	if err != nil {
		return err
	}

	// put together final compose file
	if err := overwriteMergeYAML(
		filepath.Join(ConfigTemplatesDir, "kava", kavaConfigTemplate, "docker-compose.yaml"),
		filepath.Join(generatedConfigDir, "docker-compose.yaml"),
	); err != nil {
		return err
	}

	configDir := filepath.Join(generatedConfigDir, "kava", "initstate", ".kava", "config")
	if kavaConfigTemplate == "master" {
		// Block 1 uses genesis time. A stale timestamp would pay years of
		// Community rewards at block 2 and exhaust the local test balance.
		if err := setGenesisTime(filepath.Join(configDir, "genesis.json"), time.Now().UTC()); err != nil {
			return fmt.Errorf("set local Kava genesis time: %w", err)
		}
	}
	return changeConfigTomlDbBackend(filepath.Join(configDir, "config.toml"), dbBackend)
}

func setGenesisTime(file string, now time.Time) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	// Preserve all application values, including numbers larger than 2^53.
	var genesis map[string]json.RawMessage
	if err := json.Unmarshal(data, &genesis); err != nil {
		return err
	}
	if _, ok := genesis["genesis_time"]; !ok {
		return fmt.Errorf("missing genesis_time in %s", file)
	}
	genesis["genesis_time"], err = now.MarshalJSON()
	if err != nil {
		return err
	}
	data, err = json.MarshalIndent(genesis, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0644)
}

func GenerateBnbConfig(generatedConfigDir string) error {
	// copy templates into generated config folder
	err := copy.Copy(filepath.Join(ConfigTemplatesDir, "binance/v0.8"), filepath.Join(generatedConfigDir, "binance"))
	if err != nil {
		return err
	}

	// put together final compose file
	err = overwriteMergeYAML(
		filepath.Join(ConfigTemplatesDir, "binance/v0.8/docker-compose.yaml"),
		filepath.Join(generatedConfigDir, "docker-compose.yaml"),
	)
	return err
}

func GenerateDeputyConfig(generatedConfigDir string) error {
	// copy templates into generated config folder
	err := copy.Copy(filepath.Join(ConfigTemplatesDir, "deputy"), filepath.Join(generatedConfigDir, "deputy"))
	if err != nil {
		return err
	}

	// put together final compose file
	err = overwriteMergeYAML(
		filepath.Join(ConfigTemplatesDir, "deputy/docker-compose.yaml"),
		filepath.Join(generatedConfigDir, "docker-compose.yaml"),
	)
	return err
}

func GenerateGethConfig(generatedConfigDir string) error {
	// copy templates into generated config folder
	err := copy.Copy(filepath.Join(ConfigTemplatesDir, "geth"), filepath.Join(generatedConfigDir, "geth"))
	if err != nil {
		return err
	}

	// put together final compose file
	err = overwriteMergeYAML(
		filepath.Join(ConfigTemplatesDir, "geth", "docker-compose.yaml"),
		filepath.Join(generatedConfigDir, "docker-compose.yaml"),
	)
	return err
}

// GenerateIbcConfigs calls all necessary generation funcs for setting up the ibcchain & relayer
func GenerateIbcConfigs(generatedConfigDir string) error {
	if err := GenerateIbcChainConfig(generatedConfigDir); err != nil {
		return err
	}
	return GenerateRelayerConfig(generatedConfigDir)
}

func GenerateIbcChainConfig(generatedConfigDir string) error {
	// copy templates into generated config folder
	err := copy.Copy(filepath.Join(ConfigTemplatesDir, "ibcchain", "master"), filepath.Join(generatedConfigDir, "ibcchain"))
	if err != nil {
		return err
	}

	// put together final compose file
	err = overwriteMergeYAML(
		filepath.Join(ConfigTemplatesDir, "ibcchain", "master", "docker-compose.yaml"),
		filepath.Join(generatedConfigDir, "docker-compose.yaml"),
	)
	return err
}

func AddRelayerToNetwork(generatedConfigDir string) error {
	return overwriteMergeYAML(
		filepath.Join(ConfigTemplatesDir, "relayer", "docker-compose.yaml"),
		filepath.Join(generatedConfigDir, "docker-compose.yaml"),
	)
}

func GenerateRelayerConfig(generatedConfigDir string) error {
	err := copy.Copy(
		filepath.Join(ConfigTemplatesDir, "relayer"),
		filepath.Join(generatedConfigDir, "relayer"),
		copy.Options{AddPermission: 0666},
	)
	return err
}

func GenerateKavaPruningConfig(kavaConfigTemplate, generatedConfigDir, dbBackend string) error {
	pruningTemplateDir := filepath.Join(ConfigTemplatesDir, "kava", "pruning-node")
	serviceDir := filepath.Join(generatedConfigDir, "kava-pruning")
	// copy configuration files
	if err := copy.Copy(
		filepath.Join(pruningTemplateDir, "shared"),
		filepath.Join(serviceDir, "shared"),
	); err != nil {
		return err
	}

	// Use the validator's exact genesis time when generating both nodes.
	genesis := filepath.Join(generatedConfigDir, "kava", "initstate", ".kava", "config", "genesis.json")
	if _, err := os.Stat(genesis); os.IsNotExist(err) {
		genesis = filepath.Join(ConfigTemplatesDir, "kava", kavaConfigTemplate, "initstate", ".kava", "config", "genesis.json")
	}
	if err := copy.Copy(genesis, filepath.Join(serviceDir, "shared", "genesis.json")); err != nil {
		return err
	}

	// get kava template's image tag
	image, err := extractDockerComposeImage(
		filepath.Join(ConfigTemplatesDir, "kava", kavaConfigTemplate, "docker-compose.yaml"),
	)
	if err != nil {
		return err
	}

	// read template's docker-compose file
	content, err := os.ReadFile(filepath.Join(pruningTemplateDir, "docker-compose.yaml"))
	if err != nil {
		return err
	}

	// replace image tag in template's docker-compose
	updatedDockerCompose := strings.ReplaceAll(string(content), "KAVA_IMAGE_TAG_REPLACED_BY_KVTOOL_HERE", image)

	// save docker-compose
	if err := os.WriteFile(filepath.Join(serviceDir, "docker-compose.yaml"),
		[]byte(updatedDockerCompose), 0644); err != nil {
		return err
	}

	// put together final compose file
	if err := overwriteMergeYAML(
		filepath.Join(serviceDir, "docker-compose.yaml"),
		filepath.Join(generatedConfigDir, "docker-compose.yaml"),
	); err != nil {
		return err
	}

	configTomlPath := path.Join(generatedConfigDir, "kava-pruning", "shared", "config.toml")
	return changeConfigTomlDbBackend(configTomlPath, dbBackend)
}

func extractDockerComposeImage(dockerComposeFilePath string) (string, error) {
	// read docker-compose contents
	content, err := os.ReadFile(dockerComposeFilePath)
	if err != nil {
		return "", fmt.Errorf("error opening docker-compose file (%s): %s", dockerComposeFilePath, err)
	}

	// extract image & tag
	matches := regexp.MustCompile(`image:\s*"(.*)"`).FindStringSubmatch(string(content))
	if len(matches) != 2 {
		return "", fmt.Errorf("expected exactly one line with 'image:' in %s, found %+v", dockerComposeFilePath, matches)
	}

	dockerImage := strings.TrimSpace(matches[1])
	if dockerImage == "" {
		return "", fmt.Errorf("empty image found in %s", dockerComposeFilePath)
	}

	return dockerImage, nil
}

func changeConfigTomlDbBackend(configTomlPath, db string) error {
	// load the chain's config.toml
	content, err := os.ReadFile(configTomlPath)
	if err != nil {
		return err
	}

	// replace the db_backend line with new db
	lines := strings.Split(string(content), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "db_backend =") {
			lines[i] = fmt.Sprintf("db_backend = \"%s\"", db)
			break
		}
	}

	return os.WriteFile(configTomlPath, []byte(strings.Join(lines, "\n")), 0644)
}
