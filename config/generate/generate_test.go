package generate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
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
			if template == "v0.28" && bytes.Contains(generated, []byte("MsgBurnUndelegate")) {
				t.Fatal("unexpected wallet unbonding message in v0.28 genesis")
			}
			var doc struct {
				Time     time.Time `json:"genesis_time"`
				AppState struct {
					Community struct {
						Params map[string]json.RawMessage `json:"params"`
					} `json:"community"`
					BEP3      map[string]json.RawMessage `json:"bep3"`
					KavaDist  map[string]json.RawMessage `json:"kavadist"`
					Incentive map[string]json.RawMessage `json:"incentive"`
					Savings   map[string]json.RawMessage `json:"savings"`
					Swap      map[string]json.RawMessage `json:"swap"`
					Committee json.RawMessage            `json:"committee"`
					EVM       json.RawMessage            `json:"evm"`
					Authz     json.RawMessage            `json:"authz"`
				} `json:"app_state"`
			}
			if err := json.Unmarshal(generated, &doc); err != nil {
				t.Fatal(err)
			}
			if template == "v0.28" && bytes.Count(doc.AppState.Committee, []byte("/kava.committee.v1beta1.TokenCommittee")) != 2 {
				t.Fatal("expected both v0.28 token committees")
			}
			if template == "v0.28" && doc.AppState.BEP3["params"] == nil {
				t.Fatal("missing v0.28 BEP3 parameters")
			}
			if template == "v0.28" && doc.AppState.Incentive["params"] == nil {
				t.Fatal("missing v0.28 incentive parameters")
			}
			if template == "v0.28" && doc.AppState.Savings["params"] == nil {
				t.Fatal("missing v0.28 savings parameters")
			}
			if template == "v0.28" {
				swap := doc.AppState.Swap
				if swap["params"] == nil || bytes.Count(swap["pool_records"], []byte(`"pool_id"`)) != 4 ||
					bytes.Count(swap["share_records"], []byte(`"depositor"`)) != 4 ||
					bytes.Count(doc.AppState.Authz, []byte("/kava.swap.v1beta1.")) != 4 {
					t.Fatal("missing v0.28 Swap parameters, pools, shares or grants")
				}
			}
			if template == "master" {
				var state struct {
					Committees json.RawMessage `json:"committees"`
				}
				if err := json.Unmarshal(doc.AppState.Committee, &state); err != nil {
					t.Fatal(err)
				}
				checkMemberCommittees(t, state.Committees)
				checkMemberCommittees(t, read(filepath.Join("genesis", "committee.committees.json")))
				if doc.AppState.BEP3 == nil || len(doc.AppState.BEP3) != 0 {
					t.Fatal("expected an empty BEP3 genesis object")
				}
				if doc.AppState.Swap == nil || len(doc.AppState.Swap) != 0 {
					t.Fatal("expected an empty Swap genesis object")
				}
				checkSwapBalances(t, generated, read(filepath.Join(ConfigTemplatesDir, "kava", "v0.28", genesisPath)))
				savings := doc.AppState.Savings
				var deposits []json.RawMessage
				if err := json.Unmarshal(savings["deposits"], &deposits); err != nil {
					t.Fatal(err)
				}
				if len(savings) != 1 || deposits == nil || len(deposits) != 0 {
					t.Fatalf("expected only empty savings deposits, got %s", savings)
				}
				if doc.AppState.Incentive == nil || len(doc.AppState.Incentive) != 0 {
					t.Fatal("expected an empty incentive genesis object")
				}
				for name, data := range map[string][]byte{
					"committees":      doc.AppState.Committee,
					"EVM":             doc.AppState.EVM,
					"committee input": read(filepath.Join("genesis", "committee.committees.json")),
					"EIP-712 input":   read(filepath.Join("genesis", "evm.params.eip712_allowed_msgs.json")),
				} {
					if bytes.Contains(data, []byte("bep3")) {
						t.Errorf("stale BEP3 reference in %s", name)
					}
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
				checkEntryAndExitMessages(t, doc.AppState.EVM, doc.AppState.Authz)
				checkEntryAndExitMessages(t, read(filepath.Join("genesis", "evm.params.eip712_allowed_msgs.json")),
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

// Only whale owned pool shares. The other two users shared its starting funds.
func checkSwapBalances(t *testing.T, master, frozen []byte) {
	t.Helper()
	const (
		swap      = "kava1mfru9azs5nua2wxcd4sq64g5nt7nn4n8s2w8cu"
		whale     = "kava173w2zz287s36ewnnkf4mjansnthnnsz7rtrxqc"
		whale2    = "kava1q0dkky0505r555etn6u2nz4h4kjcg5y8dg863a"
		devWallet = "kava1vlpsrmdyuywvaqrv7rx6xga224sqfwz3fyfhwq"
	)
	balances := func(genesis []byte) map[string]sdk.Coins {
		t.Helper()
		var doc struct {
			AppState struct {
				Bank banktypes.GenesisState `json:"bank"`
			} `json:"app_state"`
		}
		if err := json.Unmarshal(genesis, &doc); err != nil {
			t.Fatal(err)
		}
		result := make(map[string]sdk.Coins)
		for _, b := range doc.AppState.Bank.Balances {
			if _, ok := result[b.Address]; ok {
				t.Fatalf("duplicate balance for %s", b.Address)
			}
			result[b.Address] = b.Coins
		}
		return result
	}
	before, after := balances(frozen), balances(master)
	if _, ok := after[swap]; ok || len(before[swap]) != 5 {
		t.Fatal("expected Swap reserves only in v0.28")
	}
	for _, addr := range []string{whale, whale2, devWallet} {
		want := before[addr]
		if addr == whale {
			want = want.Add(before[swap]...)
		}
		if len(want) == 0 || !after[addr].IsEqual(want) {
			t.Errorf("balance for %s: got %s, want %s", addr, after[addr], want)
		}
	}
}

func checkEntryAndExitMessages(t *testing.T, signing, grants []byte) {
	t.Helper()
	for _, url := range []string{
		"/kava.bep3.v1beta1.MsgCreateAtomicSwap",
		"/kava.bep3.v1beta1.MsgClaimAtomicSwap",
		"/kava.bep3.v1beta1.MsgRefundAtomicSwap",
		"/kava.swap.v1beta1.MsgDeposit",
		"/kava.swap.v1beta1.MsgSwapExactForTokens",
		"/kava.swap.v1beta1.MsgSwapForExactTokens",
		"/kava.swap.v1beta1.MsgWithdraw",
		"/kava.liquid.v1beta1.MsgMintDerivative",
		"/kava.router.v1beta1.MsgMintDeposit",
		"/kava.router.v1beta1.MsgDelegateMintDeposit",
		"/kava.earn.v1beta1.MsgDeposit",
		"/kava.savings.v1beta1.MsgDeposit",
	} {
		if bytes.Contains(signing, []byte(url)) || bytes.Contains(grants, []byte(url)) {
			t.Errorf("retired entry in EIP-712 or Authz genesis: %s", url)
		}
	}
	for _, url := range []string{
		"/kava.liquid.v1beta1.MsgBurnDerivative",
		"/kava.liquid.v1beta1.MsgBurnUndelegate",
		"/kava.router.v1beta1.MsgWithdrawBurn",
		"/kava.router.v1beta1.MsgWithdrawBurnUndelegate",
		"/kava.earn.v1beta1.MsgWithdraw",
	} {
		if bytes.Count(signing, []byte(`"`+url+`"`)) != 1 {
			t.Errorf("expected exactly one EIP-712 exit for %s", url)
		}
	}
	if !bytes.Contains(grants, []byte("/kava.liquid.v1beta1.MsgBurnDerivative")) {
		t.Error("missing Liquid burn grant")
	}
	if bytes.Contains(grants, []byte("/kava.liquid.v1beta1.MsgBurnUndelegate")) {
		t.Error("unexpected wallet unbonding grant")
	}
}

// The testnet bootstrap uses member committee 3 to schedule upgrades.
func checkMemberCommittees(t *testing.T, data []byte) {
	t.Helper()
	var committees []struct {
		Type string `json:"@type"`
		Base struct {
			ID          string          `json:"id"`
			Permissions json.RawMessage `json:"permissions"`
		} `json:"base_committee"`
	}
	if err := json.Unmarshal(data, &committees); err != nil {
		t.Fatal(err)
	}
	if len(committees) != 3 {
		t.Fatalf("expected three member committees, got %d", len(committees))
	}
	for i, id := range []string{"1", "2", "3"} {
		c := committees[i]
		if c.Type != "/kava.committee.v1beta1.MemberCommittee" || c.Base.ID != id {
			t.Errorf("expected member committee %s, got %s with ID %s", id, c.Type, c.Base.ID)
		}
		if id == "3" && !bytes.Contains(c.Base.Permissions, []byte("/kava.committee.v1beta1.GodPermission")) {
			t.Error("missing testnet upgrade permission")
		}
	}
}
