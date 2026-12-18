package generate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKavaGenesis(t *testing.T) {
	prev := ConfigTemplatesDir
	ConfigTemplatesDir = filepath.Join("..", "templates")
	t.Cleanup(func() { ConfigTemplatesDir = prev })

	read := func(file string) []byte {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	genesisPath := filepath.Join("initstate", ".kava", "config", "genesis.json")
	for _, template := range []string{"master", "v0.28"} {
		t.Run(template, func(t *testing.T) {
			out := t.TempDir()
			source := filepath.Join(ConfigTemplatesDir, "kava", template, genesisPath)
			original := read(source)
			start := time.Now()
			if err := GenerateKavaConfig(template, out, "goleveldb"); err != nil {
				t.Fatal(err)
			}
			generated := read(filepath.Join(out, "kava", genesisPath))
			if !bytes.Equal(original, read(source)) {
				t.Fatal("changed source template")
			}
			if template == "v0.28" && !bytes.Equal(generated, original) {
				t.Fatal("changed frozen v0.28 genesis")
			}
			if template == "master" {
				var doc struct {
					Time     time.Time `json:"genesis_time"`
					AppState struct {
						Community struct {
							Params map[string]json.RawMessage `json:"params"`
						} `json:"community"`
						KavaDist map[string]json.RawMessage `json:"kavadist"`
					} `json:"app_state"`
				}
				if err := json.Unmarshal(generated, &doc); err != nil {
					t.Fatal(err)
				}
				if params := doc.AppState.Community.Params; len(params) != 1 || string(params["staking_rewards_per_second"]) != `"317097.919837645865043125"` {
					t.Fatalf("expected only the staking rate in community params, got %s", params)
				}
				if doc.AppState.KavaDist == nil || len(doc.AppState.KavaDist) != 0 {
					t.Fatal("expected an empty kavadist genesis object")
				}
				if doc.Time.Before(start) || doc.Time.After(time.Now()) {
					t.Fatalf("stale genesis time %s", doc.Time)
				}
			}
			if err := GenerateKavaPruningConfig(template, out, "goleveldb"); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(generated, read(filepath.Join(out, "kava-pruning", "shared", "genesis.json"))) {
				t.Fatal("pruning and validator genesis differ")
			}
		})
	}
}
