package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	testOrg     = "11111111-1111-1111-1111-111111111111"
	testAccount = "22222222-2222-2222-2222-222222222222"
)

const testClaudeCatalogJSON = `{
  "version": 2,
  "fetchedAt": 1797600000000,
  "staleAt": 1797603600000,
  "catalog": {
    "surface": "cc",
    "config": {
      "models": [
        {"id": "claude-opus-5-5", "name": "Opus 5.5", "thinking": {"type": "effort"},
         "runtime": {"family": "opus", "effort_levels": ["low", "medium", "high", "xhigh", "max"]}},
        {"id": "claude-haiku-5-5", "name": "Haiku 5.5", "thinking": {"type": "effort"},
         "runtime": {"family": "haiku", "effort_levels": ["low", "medium", "high", "xhigh", "max"]}},
        {"id": "claude-haiku-4-5", "name": "Haiku 4.5", "thinking": {"type": "none"}, "runtime": {"family": "haiku"}},
        {"id": "claude-mystery", "runtime": {"effort_levels": "changed shape"}},
        {"name": "no id"},
        "not an object"
      ],
      "provider_alias_targets": {
        "haiku": {"default": "claude-haiku-5-5"},
        "opus": {"default": "claude-opus-5-5", "per_provider": {"vertex": "claude-opus-4-6"}},
        "flat": "claude-haiku-4-5",
        "gone": {"default": "claude-not-listed"},
        "broken": 7
      }
    },
    "state": {"model": "claude-opus-5-5"}
  }
}`

func claudeCatalogName(org, account string) string {
	sum := sha256.Sum256([]byte(account))
	return org + "-" + hex.EncodeToString(sum[:])[:12] + "-cc.json"
}

// newClaudeHome creates a fake home with a signed-in account and returns an
// adapter plus its model-catalog directory.
func newClaudeHome(t *testing.T, signedIn bool) (*ClaudeCodeAdapter, string) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "cache", "model-catalog")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if signedIn {
		writeFile(t, filepath.Join(home, ".claude.json"),
			`{"oauthAccount":{"accountUuid":"`+testAccount+`","organizationUuid":"`+testOrg+`"}}`)
	}
	cc := NewClaudeCodeAdapter(testPaths(t), nil)
	cc.ClaudeSettingsPath = filepath.Join(home, ".claude", "settings.json")
	cc.Now = func() time.Time { return time.UnixMilli(1797600000000).Add(time.Hour).UTC() }
	return cc, dir
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func byID(models []ModelSpec) map[string]ModelSpec {
	out := map[string]ModelSpec{}
	for _, m := range models {
		out[m.ID] = m
	}
	return out
}

func TestClaudeCatalogModelsAliasesAndEfforts(t *testing.T) {
	cc, dir := newClaudeHome(t, true)
	writeFile(t, filepath.Join(dir, claudeCatalogName(testOrg, testAccount)), testClaudeCatalogJSON)
	cc.ExtraModels = []string{"my-extra", "opus"}

	models, _, err := cc.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	want := []string{"opus", "haiku", "flat", "gone", "claude-opus-5-5", "claude-haiku-5-5", "claude-haiku-4-5", "claude-mystery", "my-extra"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}

	all := []string{"low", "medium", "high", "xhigh", "max"}
	got := byID(models)
	for _, id := range []string{"opus", "haiku", "claude-haiku-5-5"} {
		if !reflect.DeepEqual(got[id].Efforts, all) || got[id].EffortsUnknown {
			t.Errorf("%s efforts = %v unknown=%v, want the advertised levels", id, got[id].Efforts, got[id].EffortsUnknown)
		}
	}
	for _, id := range []string{"claude-haiku-4-5", "flat"} {
		if len(got[id].Efforts) != 0 || got[id].EffortsUnknown {
			t.Errorf("%s explicitly has no effort setting, got %+v", id, got[id])
		}
	}
	for _, id := range []string{"claude-mystery", "gone", "my-extra"} {
		if len(got[id].Efforts) != 0 || !got[id].EffortsUnknown {
			t.Errorf("%s efforts must be unknown, got %+v", id, got[id])
		}
	}
	if !got["claude-opus-5-5"].Default {
		t.Errorf("the catalog's selected model must be the default")
	}

	// The user's own Claude setting wins over the catalog's selection.
	writeFile(t, cc.ClaudeSettingsPath, `{"model":"haiku"}`)
	models, _, err = cc.DiscoverModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got = byID(models)
	if !got["haiku"].Default || got["claude-opus-5-5"].Default {
		t.Errorf("configured model must be the only default: %+v", models)
	}

	// The catalog's own age is kept, and extra_models are not saved as discovered.
	saved, err := LoadModelCatalog(cc.Paths, cc.ID())
	if err != nil || saved == nil {
		t.Fatalf("LoadModelCatalog = %v, %v", saved, err)
	}
	if !saved.FetchedAt.Equal(time.UnixMilli(1797600000000)) {
		t.Errorf("FetchedAt = %v", saved.FetchedAt)
	}
	if _, ok := byID(saved.Models)["my-extra"]; ok {
		t.Errorf("extra_models must not be saved in the discovered catalog")
	}
}

func TestClaudeCatalogAccountSelection(t *testing.T) {
	exact := claudeCatalogName(testOrg, testAccount)
	other := claudeCatalogName("33333333-3333-3333-3333-333333333333", "someone-else")
	sameOrg := claudeCatalogName(testOrg, "colleague")
	sameOrg2 := claudeCatalogName(testOrg, "colleague-2")

	cases := []struct {
		name     string
		signedIn bool
		files    []string
		want     string
	}{
		{"exact match among several accounts", true, []string{other, sameOrg, exact}, exact},
		{"file named after the account", true, []string{other, testAccount + "-cc.json"}, testAccount + "-cc.json"},
		{"only another account's file", true, []string{other}, ""},
		{"ambiguous files in the same organization", true, []string{sameOrg, sameOrg2}, ""},
		{"unknown account, single file", false, []string{other}, other},
		{"unknown account, several files", false, []string{other, exact}, ""},
		{"no files", true, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cc, dir := newClaudeHome(t, tc.signedIn)
			for _, f := range append(tc.files, "published-abc.json", strings.TrimSuffix(exact, ".json")+".badges.json") {
				writeFile(t, filepath.Join(dir, f), testClaudeCatalogJSON)
			}
			got, err := findClaudeCatalog(dir, readClaudeAccount(cc.claudeDir()))
			if tc.want == "" {
				if err == nil {
					t.Fatalf("got %q, want an error", got)
				}
				return
			}
			if err != nil || filepath.Base(got) != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestClaudeAccountSwitchDropsSavedModels(t *testing.T) {
	cc, dir := newClaudeHome(t, true)
	file := filepath.Join(dir, claudeCatalogName(testOrg, testAccount))
	writeFile(t, file, testClaudeCatalogJSON)
	resolve := func() Catalog {
		return ResolveCatalog(context.Background(), cc.Paths, cc, CatalogAuto, cc.now())
	}
	if cat := resolve(); !cat.Complete {
		t.Fatalf("setup: %+v", cat)
	}

	// Same account, catalog file gone: the saved models are still its own.
	if err := os.Rename(file, file+".bak"); err != nil {
		t.Fatal(err)
	}
	if cat := resolve(); !cat.Stale || len(cat.Models) == 0 {
		t.Fatalf("want saved models marked stale, got %+v", cat)
	}

	// Only another account's catalog is present: the saved models may be too.
	writeFile(t, filepath.Join(dir, claudeCatalogName("33333333-3333-3333-3333-333333333333", "other")), testClaudeCatalogJSON)
	if cat := resolve(); len(cat.Models) != 0 || cat.Complete || len(cat.Warnings) != 1 {
		t.Fatalf("another account's models must not be shown: %+v", cat)
	}
}

func TestClaudeCatalogDegradesToObservedModels(t *testing.T) {
	for name, body := range map[string]string{
		"missing":       "",
		"invalid json":  "{",
		"other shape":   `{"catalog":{"config":{"models":{"a":1}}}}`,
		"no models":     `{"catalog":{"config":{"models":[]}}}`,
		"renamed field": `{"catalog":{"config":{"entries":[{"id":"x"}]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			cc, dir := newClaudeHome(t, true)
			if body != "" {
				writeFile(t, filepath.Join(dir, claudeCatalogName(testOrg, testAccount)), body)
			}
			writeFile(t, cc.ClaudeSettingsPath, `{"model":"default","modelSettings":{"from-settings":{}}}`)
			cc.ExtraModels = []string{"from-config"}
			if err := SaveUsageCache(cc.Paths, UsageCache{HarnessID: cc.ID(), ObservedModelID: "from-usage"}); err != nil {
				t.Fatal(err)
			}

			cat := ResolveCatalog(context.Background(), cc.Paths, cc, CatalogAuto, cc.now())
			var ids []string
			for _, m := range cat.Models {
				ids = append(ids, m.ID)
				if !m.EffortsUnknown || len(m.Efforts) != 0 {
					t.Errorf("%s: efforts must be unknown, got %+v", m.ID, m)
				}
			}
			if want := []string{"from-usage", "from-settings", "from-config"}; !reflect.DeepEqual(ids, want) {
				t.Fatalf("ids = %v, want %v", ids, want)
			}
			if cat.Complete || len(cat.Warnings) != 1 || !strings.Contains(cat.Warnings[0], "model discovery failed") {
				t.Fatalf("want an incomplete catalog with one warning, got %+v", cat)
			}
			if m, ok := cat.DefaultModel(); !ok || m.ID != "from-usage" {
				t.Errorf("default = %+v, want the model last used", m)
			}
			if saved, _ := LoadModelCatalog(cc.Paths, cc.ID()); saved != nil {
				t.Errorf("an observed-only list must not be saved as a catalog")
			}
		})
	}
}

func TestResolveCatalogCacheRules(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	saved := []ModelSpec{{ID: "saved", Label: "Saved", PoolID: CodexPoolID, Efforts: []string{"low"}}}

	newCodex := func(t *testing.T, rpcErr error) (*CodexAdapter, *int, *int) {
		calls, spawns := 0, 0
		c := NewCodexAdapter(testPaths(t), nil)
		c.SessionsDir = t.TempDir()
		c.Now = func() time.Time { return now }
		c.SpawnRefresh = func(string) error { spawns++; return nil }
		c.RPCCall = func(context.Context, string, any) (json.RawMessage, error) {
			calls++
			return json.RawMessage(`{"data":[{"model":"live","isDefault":true}]}`), rpcErr
		}
		return c, &calls, &spawns
	}
	save := func(t *testing.T, c *CodexAdapter, age time.Duration) {
		if err := SaveModelCatalog(c.Paths, c.ID(), now.Add(-age), saved, nil); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("fresh cache is used without discovery", func(t *testing.T) {
		c, calls, _ := newCodex(t, nil)
		save(t, c, 10*time.Minute)
		cat := ResolveCatalog(ctx, c.Paths, c, CatalogAuto, now)
		if *calls != 0 || !cat.Complete || cat.Stale || cat.Models[0].ID != "saved" {
			t.Fatalf("calls=%d cat=%+v", *calls, cat)
		}
	})
	t.Run("old cache is rediscovered", func(t *testing.T) {
		c, calls, _ := newCodex(t, nil)
		save(t, c, 2*time.Hour)
		cat := ResolveCatalog(ctx, c.Paths, c, CatalogAuto, now)
		if *calls != 1 || cat.Models[0].ID != "live" || !cat.Models[0].EffortsUnknown || !cat.Models[0].Default {
			t.Fatalf("calls=%d cat=%+v", *calls, cat)
		}
	})
	t.Run("old cache is refreshed in the background for picks", func(t *testing.T) {
		c, calls, spawns := newCodex(t, nil)
		save(t, c, 2*time.Hour)
		cat := ResolveCatalog(ctx, c.Paths, c, CatalogSWR, now)
		if *calls != 0 || *spawns != 1 || cat.Models[0].ID != "saved" {
			t.Fatalf("calls=%d spawns=%d cat=%+v", *calls, *spawns, cat)
		}
	})
	t.Run("failed refresh keeps real models marked stale", func(t *testing.T) {
		c, _, _ := newCodex(t, errors.New("offline"))
		save(t, c, 2*time.Hour)
		cat := ResolveCatalog(ctx, c.Paths, c, CatalogRefresh, now)
		if !cat.Stale || !cat.Complete || cat.Models[0].ID != "saved" || len(cat.Warnings) != 1 || !strings.Contains(cat.Warnings[0], "offline") {
			t.Fatalf("cat=%+v", cat)
		}
	})
	t.Run("very old cache is stale", func(t *testing.T) {
		c, _, _ := newCodex(t, nil)
		save(t, c, 8*24*time.Hour)
		if cat := ResolveCatalog(ctx, c.Paths, c, CatalogCached, now); !cat.Stale || len(cat.Warnings) != 1 {
			t.Fatalf("cat=%+v", cat)
		}
	})
	t.Run("failure without a cache is empty, never a guess", func(t *testing.T) {
		c, _, _ := newCodex(t, errors.New("offline"))
		cat := ResolveCatalog(ctx, c.Paths, c, CatalogAuto, now)
		if len(cat.Models) != 0 || cat.Complete || len(cat.Warnings) != 1 {
			t.Fatalf("cat=%+v", cat)
		}
		if _, ok := cat.DefaultModel(); ok {
			t.Fatal("an empty catalog has no default model")
		}
	})
	t.Run("cached mode never discovers", func(t *testing.T) {
		c, calls, _ := newCodex(t, nil)
		if cat := ResolveCatalog(ctx, c.Paths, c, CatalogCached, now); *calls != 0 || len(cat.Models) != 0 {
			t.Fatalf("calls=%d cat=%+v", *calls, cat)
		}
	})
}

// v0.3.0 and older saved compiled-in models in this file without a version.
func TestOldCatalogFilesAreNotTrusted(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	c := NewCodexAdapter(testPaths(t), nil)
	c.SessionsDir = t.TempDir()
	c.Now = func() time.Time { return now }
	old := map[string]any{
		"harness_id": "codex",
		"fetched_at": now.Add(-time.Minute),
		"models":     []map[string]any{{"id": "gpt-5.3-codex", "label": "GPT-5.3 Codex", "pool_id": CodexPoolID, "efforts": []string{"low"}}},
	}
	for name, version := range map[string]any{"no version": nil, "older": 1, "newer": CatalogFormatVersion + 1} {
		t.Run(name, func(t *testing.T) {
			delete(old, "format_version")
			if version != nil {
				old["format_version"] = version
			}
			if err := store.AtomicWriteJSON(c.Paths.ModelsFile(c.ID()), old, store.FilePerm); err != nil {
				t.Fatal(err)
			}
			if got, err := LoadModelCatalog(c.Paths, c.ID()); got != nil || err != nil {
				t.Fatalf("LoadModelCatalog = %+v, %v; want nil, nil", got, err)
			}
			c.RPCCall = func(context.Context, string, any) (json.RawMessage, error) { return nil, errors.New("offline") }
			for _, mode := range []CatalogMode{CatalogAuto, CatalogSWR, CatalogCached, CatalogRefresh} {
				if cat := ResolveCatalog(context.Background(), c.Paths, c, mode, now); len(cat.Models) != 0 {
					t.Fatalf("mode %d served an untrusted catalog: %+v", mode, cat.Models)
				}
			}
		})
	}
}
