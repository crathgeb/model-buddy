package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/engine"
	"github.com/crathgeb/model-buddy/internal/harness"
)

func TestCLIFreshInstallAndRefreshRenewsCatalog(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := runCLI(args, strings.NewReader(""), &stdout, &stderr, deps)
		return code, stdout.String(), stderr.String()
	}

	// No config and no catalogs: pick works from what discovery returns.
	code, out, errOut := run("pick", "--lane", "hard", "--json")
	var res engine.PickResult
	if code != exitOK || json.Unmarshal([]byte(out), &res) != nil {
		t.Fatalf("pick exit=%d stderr=%s", code, errOut)
	}
	if res.Harness != harness.AgyHarnessID || res.Model != "gemini-4-neon" || res.Effort != "high" {
		t.Fatalf("want the first model antigravity lists, got %+v", res)
	}

	code, out, _ = run("status", "--json")
	if code != exitOK || !strings.Contains(out, `lane \"hard\" has no saved models`) {
		t.Fatalf("status must mention starting lanes: exit=%d %s", code, out)
	}
	if _, err := os.Stat(deps.paths.ConfigFile()); !os.IsNotExist(err) {
		t.Fatalf("pick and status must not write config.yaml")
	}

	// _refresh renews a catalog that is old.
	if err := harness.SaveModelCatalog(deps.paths, harness.AgyHarnessID, now.Add(-2*time.Hour), []harness.ModelSpec{{ID: "old"}}, nil); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run("_refresh", "--harness", "antigravity"); code != exitOK {
		t.Fatalf("_refresh exit=%d stderr=%s", code, errOut)
	}
	cat, err := harness.LoadModelCatalog(deps.paths, harness.AgyHarnessID)
	if err != nil || cat == nil || !cat.FetchedAt.Equal(now) || len(cat.Models) != 4 {
		t.Fatalf("catalog was not renewed: %+v, %v", cat, err)
	}
}
