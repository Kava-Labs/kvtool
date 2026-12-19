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
			var doc struct {
				Time     time.Time `json:"genesis_time"`
				AppState struct {
					Community struct {
						Params map[string]json.RawMessage `json:"params"`
					} `json:"community"`
					KavaDist  map[string]json.RawMessage `json:"kavadist"`
					Incentive map[string]json.RawMessage `json:"incentive"`
					Committee json.RawMessage            `json:"committee"`
					EVM       json.RawMessage            `json:"evm"`
					Authz     json.RawMessage            `json:"authz"`
				} `json:"app_state"`
			}
			if err := json.Unmarshal(generated, &doc); err != nil {
				t.Fatal(err)
			}
			if template == "v0.28" && doc.AppState.Incentive["params"] == nil {
				t.Fatal("missing v0.28 incentive parameters")
			}
			if template == "master" {
				if doc.AppState.Incentive == nil || len(doc.AppState.Incentive) != 0 {
					t.Fatal("expected an empty incentive genesis object")
				}
				for name, data := range map[string][]byte{
					"committees":      doc.AppState.Committee,
					"EVM":             doc.AppState.EVM,
					"committee input": read(filepath.Join("genesis", "committee.committees.json")),
					"EIP-712 input":   read(filepath.Join("genesis", "evm.params.eip712_allowed_msgs.json")),
				} {
					if bytes.Contains(data, []byte("incentive")) {
						t.Errorf("stale incentive reference in %s", name)
					}
				}
				if params := doc.AppState.Community.Params; len(params) != 1 || string(params["staking_rewards_per_second"]) != `"317097.919837645865043125"` {
					t.Fatalf("expected only the staking rate in community params, got %s", params)
				}
				if doc.AppState.KavaDist == nil || len(doc.AppState.KavaDist) != 0 {
					t.Fatal("expected an empty kavadist genesis object")
				}
				checkLiquidMessages(t, doc.AppState.EVM, doc.AppState.Authz)
				checkLiquidMessages(t, read(filepath.Join("genesis", "evm.params.eip712_allowed_msgs.json")),
					read(filepath.Join("genesis", "authz.authorization.json")))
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

func checkLiquidMessages(t *testing.T, signing, grants []byte) {
	t.Helper()
	for _, url := range []string{
		"/kava.liquid.v1beta1.MsgMintDerivative",
		"/kava.router.v1beta1.MsgMintDeposit",
		"/kava.router.v1beta1.MsgDelegateMintDeposit",
	} {
		if bytes.Contains(signing, []byte(url)) || bytes.Contains(grants, []byte(url)) {
			t.Errorf("retired entry in EIP-712 or Authz genesis: %s", url)
		}
	}
	for _, url := range []string{
		"/kava.liquid.v1beta1.MsgBurnDerivative",
		"/kava.router.v1beta1.MsgWithdrawBurn",
		"/kava.router.v1beta1.MsgWithdrawBurnUndelegate",
	} {
		if !bytes.Contains(signing, []byte(`"`+url+`"`)) {
			t.Errorf("missing EIP-712 exit: %s", url)
		}
	}
	if !bytes.Contains(grants, []byte("/kava.liquid.v1beta1.MsgBurnDerivative")) {
		t.Error("missing Liquid burn grant")
	}
}
