package harness

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Claude Code keeps the model list for each signed-in account in
// ~/.claude/cache/model-catalog/<organization>-<account hash>-cc.json. The file
// is internal and undocumented, so every field is optional here and any
// surprise becomes an error that callers degrade from. It is only ever read.

const (
	claudeCatalogSuffix   = "-cc.json"
	maxClaudeCatalogBytes = 8 << 20
)

// errOtherAccount means catalogs exist, but none is known to belong to the
// signed-in account. A previously saved list may then be another account's too.
var errOtherAccount = errors.New("no Claude Code model catalog is known to belong to the signed-in account (start Claude Code once)")

type claudeCatalog struct {
	models       []ModelSpec // aliases first, then concrete models in catalog order
	defaultModel string
	fetchedAt    time.Time
}

type claudeAccount struct {
	organization string
	account      string
}

func (a claudeAccount) known() bool { return a.organization != "" || a.account != "" }

// loadClaudeCatalog reads the catalog of the signed-in account from claudeDir.
func loadClaudeCatalog(claudeDir string) (claudeCatalog, error) {
	path, err := findClaudeCatalog(filepath.Join(claudeDir, "cache", "model-catalog"), readClaudeAccount(claudeDir))
	if err != nil {
		return claudeCatalog{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return claudeCatalog{}, fmt.Errorf("read Claude Code model catalog: %w", err)
	}
	if info.Size() > maxClaudeCatalogBytes {
		return claudeCatalog{}, errors.New("Claude Code model catalog is unexpectedly large")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return claudeCatalog{}, fmt.Errorf("read Claude Code model catalog: %w", err)
	}
	return parseClaudeCatalog(raw, info.ModTime())
}

// readClaudeAccount reads only the two account identifiers from Claude Code's
// state file, which sits next to the .claude directory (or inside it when
// CLAUDE_CONFIG_DIR is used).
func readClaudeAccount(claudeDir string) claudeAccount {
	for _, path := range []string{
		filepath.Join(claudeDir, ".claude.json"),
		filepath.Join(filepath.Dir(claudeDir), ".claude.json"),
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var st struct {
			OAuthAccount struct {
				AccountUUID      string `json:"accountUuid"`
				OrganizationUUID string `json:"organizationUuid"`
			} `json:"oauthAccount"`
		}
		if json.Unmarshal(raw, &st) != nil {
			continue
		}
		return claudeAccount{
			organization: strings.TrimSpace(st.OAuthAccount.OrganizationUUID),
			account:      strings.TrimSpace(st.OAuthAccount.AccountUUID),
		}
	}
	return claudeAccount{}
}

// findClaudeCatalog picks the catalog file belonging to acct. It never falls
// back to another account's file: model access differs between accounts.
func findClaudeCatalog(dir string, acct claudeAccount) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read Claude Code model catalog: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), claudeCatalogSuffix) {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", errors.New("Claude Code has not saved a model catalog yet (start Claude Code once)")
	}

	if !acct.known() {
		if len(names) == 1 {
			return filepath.Join(dir, names[0]), nil
		}
		return "", fmt.Errorf("%w: found %d catalogs but could not tell which account is signed in", errOtherAccount, len(names))
	}

	sum := sha256.Sum256([]byte(acct.account))
	exact := acct.organization + "-" + hex.EncodeToString(sum[:])[:12] + claudeCatalogSuffix
	var matches []string
	for _, n := range names {
		if n == exact {
			return filepath.Join(dir, n), nil
		}
		// Tolerate a changed name scheme, as long as the file names the account.
		if (acct.organization != "" && strings.HasPrefix(n, acct.organization+"-")) ||
			(acct.account != "" && strings.HasPrefix(n, acct.account+"-")) {
			matches = append(matches, n)
		}
	}
	switch len(matches) {
	case 1:
		return filepath.Join(dir, matches[0]), nil
	case 0:
		return "", errOtherAccount
	default:
		return "", fmt.Errorf("%w: %d catalogs could match", errOtherAccount, len(matches))
	}
}

func parseClaudeCatalog(raw []byte, modTime time.Time) (claudeCatalog, error) {
	var file struct {
		FetchedAt json.RawMessage `json:"fetchedAt"`
		Catalog   struct {
			Config struct {
				Models  []json.RawMessage `json:"models"`
				Aliases json.RawMessage   `json:"provider_alias_targets"`
			} `json:"config"`
			State json.RawMessage `json:"state"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return claudeCatalog{}, fmt.Errorf("parse Claude Code model catalog: %w", err)
	}

	var concrete []ModelSpec
	index := map[string]int{}
	for _, item := range file.Catalog.Config.Models {
		m, ok := parseClaudeModel(item)
		if !ok {
			continue
		}
		if _, dup := index[m.ID]; dup {
			continue
		}
		index[m.ID] = len(concrete)
		concrete = append(concrete, m)
	}
	if len(concrete) == 0 {
		return claudeCatalog{}, errors.New("Claude Code model catalog has an unrecognized format")
	}

	out := claudeCatalog{fetchedAt: modTime.UTC()}
	out.models = append(claudeAliases(file.Catalog.Config.Aliases, concrete, index), concrete...)

	var ms float64
	if json.Unmarshal(file.FetchedAt, &ms) == nil && ms > 0 {
		out.fetchedAt = time.UnixMilli(int64(ms)).UTC()
	}
	var state struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(file.Catalog.State, &state) == nil {
		out.defaultModel = strings.TrimSpace(state.Model)
	}
	return out, nil
}

func parseClaudeModel(raw json.RawMessage) (ModelSpec, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return ModelSpec{}, false
	}
	id := rawString(fields["id"])
	if id == "" {
		return ModelSpec{}, false
	}
	m := unknownModel(id, ClaudePoolID)
	if name := rawString(fields["name"]); name != "" {
		m.Label = name
	}

	var runtime struct {
		EffortLevels []string `json:"effort_levels"`
	}
	if json.Unmarshal(fields["runtime"], &runtime) == nil {
		if levels := cleanEfforts(runtime.EffortLevels); len(levels) > 0 {
			m.Efforts, m.EffortsUnknown = levels, false
			return m, true
		}
	}
	// Only an explicit "none" means the model has no effort setting.
	var thinking struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(fields["thinking"], &thinking) == nil && thinking.Type == "none" {
		m.EffortsUnknown = false
	}
	return m, true
}

// claudeAliases builds one entry per alias, ordered by where its target appears
// in the catalog. Targets are either a model ID or {"default": "<model ID>"}.
func claudeAliases(raw json.RawMessage, concrete []ModelSpec, index map[string]int) []ModelSpec {
	var targets map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &targets) != nil {
		return nil
	}
	type alias struct {
		spec ModelSpec
		rank int
	}
	var aliases []alias
	for _, name := range sortedMapKeys(targets) {
		id := strings.TrimSpace(name)
		if id == "" {
			continue
		}
		if _, clash := index[id]; clash {
			continue
		}
		target := rawString(targets[name])
		if target == "" {
			var obj struct {
				Default string `json:"default"`
			}
			if json.Unmarshal(targets[name], &obj) == nil {
				target = strings.TrimSpace(obj.Default)
			}
		}
		if target == "" {
			continue
		}
		a := alias{spec: unknownModel(id, ClaudePoolID), rank: len(concrete)}
		a.spec.Label = fmt.Sprintf("%s (alias for %s)", id, target)
		if i, ok := index[target]; ok {
			a.rank = i
			a.spec.Label = fmt.Sprintf("%s (alias for %s)", id, concrete[i].Label)
			a.spec.Efforts = append([]string{}, concrete[i].Efforts...)
			a.spec.EffortsUnknown = concrete[i].EffortsUnknown
		}
		aliases = append(aliases, a)
	}
	sort.SliceStable(aliases, func(i, j int) bool { return aliases[i].rank < aliases[j].rank })
	out := make([]ModelSpec, len(aliases))
	for i, a := range aliases {
		out[i] = a.spec
	}
	return out
}

func rawString(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func cleanEfforts(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, e := range in {
		e = strings.TrimSpace(e)
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}
