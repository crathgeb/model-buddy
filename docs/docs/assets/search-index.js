// Offline search index for model-buddy documentation. Generated from the HTML pages.
window.MODEL_BUDDY_DOCS_INDEX = [
  {
    "url": "index.html",
    "anchor": "",
    "title": "Overview & Architecture",
    "pageTitle": "Overview & Architecture",
    "section": "Getting Started",
    "keywords": "model-buddy (harness, model, effort)",
    "body": "Getting Started Overview & Architecture model-buddy is a single-binary Go CLI and local web UI. Before you launch a coding task, it returns a (harness, model, effort) choice based on your routing lanes and how much subscription quota you..."
  },
  {
    "url": "index.html",
    "anchor": "what-it-solves",
    "title": "What it solves",
    "pageTitle": "Overview & Architecture",
    "section": "Getting Started",
    "keywords": "model-buddy status pick release",
    "body": "If you use several coding tools (Claude Code, Antigravity, Codex CLI, or your own shell CLI), each has its own weekly cap, 5-hour burst window, and model list. Agents tend to spend the flagship weekly pool on trivial edits, or hit the..."
  },
  {
    "url": "index.html",
    "anchor": "four-step-pipeline",
    "title": "How a pick works",
    "pageTitle": "Overview & Architecture",
    "section": "Getting Started",
    "keywords": "model-buddy pick --lane --tags spread smart quality json text env flags audit.jsonl release model-buddy",
    "body": "Every model-buddy pick runs the same four steps on your machine: Classify. Use --lane if given. Otherwise map the prompt and --tags to a lane with a classifier . Check pools. Read the weekly and 5-hour usage for each harness, plus active..."
  },
  {
    "url": "index.html",
    "anchor": "design-guarantees",
    "title": "What to expect",
    "pageTitle": "Overview & Architecture",
    "section": "Getting Started",
    "keywords": "pick status record release yaml.v3 x/sys config.yaml <model-id> <raw-model-id>",
    "body": "Offline picks. pick , status , record , and release never check for updates or call out to the network. Cached data keeps a pick under about 5ms (see Harnesses & Discovery ). Live model discovery. Models are read from your installed..."
  },
  {
    "url": "index.html",
    "anchor": "explore-the-docs",
    "title": "Next steps",
    "pageTitle": "Overview & Architecture",
    "section": "Getting Started",
    "keywords": "config.yaml",
    "body": "Getting Started Installation & Quickstart Install the binary, open the web UI, and run a first pick and release. Reference CLI Reference Subcommands, flags, output formats, and exit codes. Reference Configuration File locations and the..."
  },
  {
    "url": "quickstart.html",
    "anchor": "",
    "title": "Installation & Quickstart",
    "pageTitle": "Installation & Quickstart",
    "section": "Getting Started",
    "keywords": "",
    "body": "Getting Started Installation & Quickstart Install the binary on macOS or Linux, connect your harnesses, and run a first pick and release."
  },
  {
    "url": "quickstart.html",
    "anchor": "install",
    "title": "Install model-buddy",
    "pageTitle": "Installation & Quickstart",
    "section": "Getting Started",
    "keywords": "amd64 arm64 $INSTALL_DIR /usr/local/bin ~/.local/bin PATH $ model-buddy version",
    "body": "Prebuilt binaries are available for macOS and Linux ( amd64 and arm64 ) with SHA-256 checksum verification. You can also build from source with Go 1.25+. One-line installer Build from source (Go 1.25+) Downloads the latest release,..."
  },
  {
    "url": "quickstart.html",
    "anchor": "self-updating",
    "title": "Updating",
    "pageTitle": "Installation & Quickstart",
    "section": "Getting Started",
    "keywords": "model-buddy update version --json update brew update brew upgrade ui model-buddy ui",
    "body": "model-buddy update finds the latest release through GitHub's release redirect (no REST API rate limits), verifies the SHA-256 checksum, confirms the new binary reports the target version via version --json , and replaces the old one..."
  },
  {
    "url": "quickstart.html",
    "anchor": "first-time-setup",
    "title": "First-time setup",
    "pageTitle": "Installation & Quickstart",
    "section": "Getting Started",
    "keywords": "http://127.0.0.1:4317 spread smart quality $ model-buddy ui agy statusLine status pick --reserve release",
    "body": "1 Open the web UI The UI runs at http://127.0.0.1:4317 . Use it to review discovered models, set each lane's fallbacks, choose a quota policy ( spread , smart , or quality ), and test decisions in Try It Out . bash Copy $ model-buddy ui 2..."
  },
  {
    "url": "quickstart.html",
    "anchor": "starting-lanes",
    "title": "Before you save any models",
    "pageTitle": "Installation & Quickstart",
    "section": "Getting Started",
    "keywords": "fallbacks: [] hard everyday quick model-buddy config.yaml pick no_eligible_fallback model-buddy status model-buddy pick",
    "body": "The default config has empty fallbacks: [] for the hard , everyday , and quick lanes. Until you choose models, model-buddy builds temporary starter fallbacks at runtime from each enabled harness's own default model. Nothing is written to..."
  },
  {
    "url": "agent-integration.html",
    "anchor": "",
    "title": "Agent Plugin & Skills",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "plugin/ model-buddy",
    "body": "Getting Started Agent Plugin & Skills The plugin/ directory in the repository holds a CLI-first skill that tells coding agents when and how to call model-buddy ."
  },
  {
    "url": "agent-integration.html",
    "anchor": "install-plugin",
    "title": "Install for your agent host",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "model-buddy PATH plugin plugin/skills/model-buddy",
    "body": "Install the model-buddy binary and put it on your PATH first, then add the plugin or skill for your host: Claude Code Antigravity (agy) Codex / Agent Skills Add the marketplace repository, then install the plugin: bash Copy $ claude plugin..."
  },
  {
    "url": "agent-integration.html",
    "anchor": "recommended-workflow",
    "title": "Recommended agent workflow",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "plugin/skills/model-buddy/SKILL.md",
    "body": "The skill ( plugin/skills/model-buddy/SKILL.md ) asks agents to follow four rules."
  },
  {
    "url": "agent-integration.html",
    "anchor": "warm-cache-with-status",
    "title": "1. Run status before pick when you need both",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "model-buddy status --json pick",
    "body": "If an agent wants a quota overview and a decision, run model-buddy status --json first. It refreshes the quota cache, so the following pick reuses fresh data instead of refreshing again."
  },
  {
    "url": "agent-integration.html",
    "anchor": "reserve-vs-advisory",
    "title": "2. Use --reserve only when launching work",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "--reserve --lane lanes[].id status --json",
    "body": "Pass --reserve when you are about to start a sub-agent or CLI task. The reservation holds headroom for a short time, so a burst of parallel sub-agents does not pile onto one pool. Leave it off for advisory questions such as \"which model..."
  },
  {
    "url": "agent-integration.html",
    "anchor": "inspect-fields",
    "title": "3. Respect fallbacks and surface diagnostics",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "pick --json reason skipped forced_fallback --critical warnings classifier_fallback_reason --start",
    "body": "Read these fields from pick --json before launching work. Fields What to do reason , skipped , forced_fallback These explain why a higher-ranked candidate was bypassed. Do not switch back to a throttled primary model. If the task really..."
  },
  {
    "url": "agent-integration.html",
    "anchor": "release-immediately",
    "title": "4. Release reservations when the task ends",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "reserved true reservation_id release",
    "body": "When reserved is true and reservation_id is non-empty, release it as soon as the sub-agent succeeds or fails. Otherwise the headroom stays held until the TTL expires. release is idempotent and exits 0 even if the reservation already..."
  },
  {
    "url": "agent-integration.html",
    "anchor": "command-shape-tip",
    "title": "Command-shape tip for \"Always Allow\"",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "model-buddy eval \"$(...)\" && || ; echo $? Bash(model-buddy:*)",
    "body": "Keep commands prefix-matchable Call model-buddy as a standalone command with literal arguments. Avoid eval \"$(...)\" , command substitution, pipes, and chains such as && , || , or ; echo $? . Then hosts like Claude Code can auto-approve..."
  },
  {
    "url": "agent-integration.html",
    "anchor": "shell-scripting",
    "title": "Shell scripting with --format env and --format flags",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "--format env --format flags",
    "body": "In CI scripts, Makefiles, and wrapper scripts, --format env and --format flags print POSIX shell-safe output you can use directly. --format env --format flags bash Copy # Exports all 8 MODEL_BUDDY_* variables eval \"$(model-buddy pick..."
  },
  {
    "url": "agent-integration.html",
    "anchor": "validating-the-skill",
    "title": "Validating the skill",
    "pageTitle": "Agent Plugin & Skills",
    "section": "Getting Started",
    "keywords": "~/.config/model-buddy/",
    "body": "To test the bundled skill in an isolated sandbox that leaves your real ~/.config/model-buddy/ and state directory alone: bash Copy $ claude plugin eval ./plugin --allow-tools \"Bash(model-buddy:*)\""
  },
  {
    "url": "harnesses.html",
    "anchor": "",
    "title": "Harnesses & Discovery",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "model-buddy model-buddy ui",
    "body": "Core Concepts Harnesses & Discovery A harness is a CLI that model-buddy asks for models and quota readings. Claude Code, Antigravity, and Codex CLI are built in. Anything else can be a custom shell adapter. Harnesses overview in..."
  },
  {
    "url": "harnesses.html",
    "anchor": "adapter-overview",
    "title": "Built-in and custom adapters",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "claude-code antigravity codex codex: { enabled: true } config.yaml type: custom claude statusLine agy agy usage --json account/rateLimits/read <custom-id> usage_cmd",
    "body": "claude-code and antigravity are enabled by default. Enable codex with codex: { enabled: true } in config.yaml or in the Web UI. Other tools use type: custom . ID Binary Quota from claude-code claude statusLine shim antigravity agy agy..."
  },
  {
    "url": "harnesses.html",
    "anchor": "claude-code",
    "title": "Claude Code",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "",
    "body": ""
  },
  {
    "url": "harnesses.html",
    "anchor": "claude-discovery",
    "title": "Model discovery",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "model-buddy oauthAccount ~/.claude.json runtime.effort_levels provider_alias_targets thinking.type: \"none\" catalog.state.model model ~/.claude/settings.json extra_models",
    "body": "model-buddy reads (never writes) the catalog at ~/.claude/cache/model-catalog/<organizationUuid>-<sha256(accountUuid)[:12]>-cc.json , matching oauthAccount in ~/.claude.json . Another account's catalog is never used; if the account changed..."
  },
  {
    "url": "harnesses.html",
    "anchor": "claude-telemetry",
    "title": "Telemetry shim",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "rate_limits.five_hour rate_limits.seven_day statusLine.command ~/.claude/settings.json settings.json.model-buddy.bak 0600 claude-statusline.sh 0755 model-buddy _shim claude-statusline usage/claude-code.json resets_at 0% stale: true source: \"none\"",
    "body": "The shim reads rate_limits.five_hour and rate_limits.seven_day from your statusLine.command input without breaking it: bash Copy $ model-buddy setup claude-code # install, chaining any existing statusLine $ model-buddy setup claude-code..."
  },
  {
    "url": "harnesses.html",
    "anchor": "antigravity",
    "title": "Antigravity",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "agy agy models -low -medium -high -xhigh -max --model <raw-id> agy usage --json gemini-* agy-gemini 3p-* agy-claude agy-<slug>",
    "body": "agy runs with a 10-second timeout. In agy models , effort-suffixed IDs ( -low , -medium , -high , -xhigh , -max ) are grouped under one model; the command gets --model <raw-id> . In agy usage --json , gemini-* buckets become pool..."
  },
  {
    "url": "harnesses.html",
    "anchor": "codex",
    "title": "Codex CLI",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "model/list result.nextCursor hidden: true codex-main account/rateLimits/read windowDurationMins 1440 rate_limits ~/.codex/sessions/**/*.jsonl source: \"codex-jsonl\" usage/codex.json source: \"none\" stale: true model-buddy setup codex",
    "body": "model/list pages via result.nextCursor , skips hidden: true , and assigns pool codex-main . In account/rateLimits/read , windowDurationMins under 1440 is the 5-hour burst, otherwise weekly. If the call fails, it tries in order: The newest..."
  },
  {
    "url": "harnesses.html",
    "anchor": "custom-harness",
    "title": "Custom shell harness",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "type: custom harnesses ~/.config/model-buddy/config.yaml discover_cmd usage_cmd sh -c timeout_ms 10000 pools",
    "body": "Add type: custom under harnesses in ~/.config/model-buddy/config.yaml . discover_cmd and usage_cmd run via sh -c and stop after timeout_ms (default 10000 ). usage_cmd may print a pools wrapper, an array, or one pool object. config.yaml..."
  },
  {
    "url": "harnesses.html",
    "anchor": "catalog-caching-and-drift",
    "title": "Caching and model drift",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "",
    "body": ""
  },
  {
    "url": "harnesses.html",
    "anchor": "usage-cache",
    "title": "Quota readings: 60s fresh, 30m background refresh",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "model-buddy _refresh --harness <id> pick refresh-<harness>.lock _refresh",
    "body": "Antigravity, Codex, and custom harnesses cache snapshots in ~/.local/state/model-buddy/usage/<harness>.json . Up to 60s: served from cache. 60s to 30m: served at once (under 5ms) while a detached model-buddy _refresh --harness <id> runs...."
  },
  {
    "url": "harnesses.html",
    "anchor": "model-catalog-cache",
    "title": "Model lists: 1 hour fresh, 7 days stale",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "extra_models format_version 1h status pick _refresh 7d stale: true",
    "body": "Discovered catalogs (without extra_models ) are saved to ~/.local/state/model-buddy/models/<harness>.json with a format_version . After 1h , status and the Web UI rediscover within 5s; pick refreshes asynchronously via _refresh . After 7d..."
  },
  {
    "url": "harnesses.html",
    "anchor": "drift-validation",
    "title": "Drift validation and extra_models",
    "pageTitle": "Harnesses & Discovery",
    "section": "Core Concepts",
    "keywords": "pick harnesses.<id>.extra_models skipped[] warnings[] extra_models",
    "body": "With a complete discovered catalog, pick checks each lane fallback against it and harnesses.<id>.extra_models . Missing or renamed models are skipped, listed in skipped[] , and add a non-fatal warnings[] entry. Without a complete catalog,..."
  },
  {
    "url": "routing-lanes.html",
    "anchor": "",
    "title": "Routing Lanes",
    "pageTitle": "Routing Lanes",
    "section": "Core Concepts",
    "keywords": "(harness, model, effort) pick model-buddy ui",
    "body": "Core Concepts Routing Lanes A lane maps a kind of task to an ordered list of (harness, model, effort) candidates. pick classifies the prompt into a lane, then walks its list. Routing Lanes editor in model-buddy ui : Edit lanes, tags, and..."
  },
  {
    "url": "routing-lanes.html",
    "anchor": "builtin-lanes",
    "title": "Built-in lanes and default_lane",
    "pageTitle": "Routing Lanes",
    "section": "Core Concepts",
    "keywords": "default_lane everyday reserve_ttl hard 15m architecture debug race condition security root-cause 8m feature tests refactor",
    "body": "Three lanes ship by default. A prompt matching no tags goes to default_lane ( everyday ). Lane reserve_ttl Work and example tags hard 15m Design, migrations, audits, races, incidents ( architecture , debug , race condition , security ,..."
  },
  {
    "url": "routing-lanes.html",
    "anchor": "lane-schema",
    "title": "Lane schema",
    "pageTitle": "Routing Lanes",
    "section": "Core Concepts",
    "keywords": "id ^[a-z0-9][a-z0-9-]{0,63}$ name status description reserve_ttl 15m 8m 2m 10m tags fallbacks { harness, model, effort } []",
    "body": "Lane tags are the single source of truth for all classifiers . yaml Copy default_lane : everyday lanes : - id : hard name : Hard / Deep Work description : \"Deep reasoning: system design, security audits, concurrency bugs.\" reserve_ttl :..."
  },
  {
    "url": "routing-lanes.html",
    "anchor": "starter-lanes",
    "title": "Starter lanes (empty fallbacks)",
    "pageTitle": "Routing Lanes",
    "section": "Core Concepts",
    "keywords": "fallbacks: [] high hard low quick medium model-buddy ui config.yaml",
    "body": "A lane with fallbacks: [] gets a starter ladder at pick time, never saved. It uses each enabled harness's default model (or the first model in a complete catalog) with effort high for hard , low for quick , medium otherwise, if the model..."
  },
  {
    "url": "routing-lanes.html",
    "anchor": "cascading-fallbacks",
    "title": "Fallback ladders and custom lanes",
    "pageTitle": "Routing Lanes",
    "section": "Core Concepts",
    "keywords": "pick fallbacks #1 --harness --exclude extra_models lanes config.yaml",
    "body": "pick walks fallbacks from rank #1 . A candidate must have an enabled harness, pass --harness / --exclude , exist in a complete catalog or extra_models ( drift validation ), and not be skipped by the pacing rules . The first to pass wins...."
  },
  {
    "url": "routing-lanes.html",
    "anchor": "explicit-lane-matching",
    "title": "Explicit --lane matching",
    "pageTitle": "Routing Lanes",
    "section": "Core Concepts",
    "keywords": "--lane <id> classifier: \"explicit\"",
    "body": "--lane <id> skips the classifier. An exact case-insensitive ID match reports classifier: \"explicit\" . Otherwise a soft keyword match on names, tags, and descriptions is tried, with a warning naming the lane. No match exits 2 and lists lane..."
  },
  {
    "url": "routing-lanes.html",
    "anchor": "caller-filters",
    "title": "Caller filters: --harness and --exclude",
    "pageTitle": "Routing Lanes",
    "section": "Core Concepts",
    "keywords": "pick no_eligible_fallback --harness",
    "body": "bash Copy # Only antigravity or codex candidates $ model-buddy pick --prompt \"Add pagination tests\" --harness antigravity --harness codex --json # Exclude one harness:model pair, or a whole ID $ model-buddy pick --lane hard --exclude..."
  },
  {
    "url": "quota-pacing.html",
    "anchor": "",
    "title": "Quota Pacing & Reservations",
    "pageTitle": "Quota Pacing & Reservations",
    "section": "Core Concepts",
    "keywords": "pick model-buddy ui spread smart quality",
    "body": "Core Concepts Quota Pacing & Reservations pick compares weekly quota used with how much of the 7-day window has passed, guards the 5-hour burst limit, and uses short reservations so parallel sub-agents spread out. Quota Policy in..."
  },
  {
    "url": "quota-pacing.html",
    "anchor": "option-c-constants",
    "title": "Pacing thresholds",
    "pageTitle": "Quota Pacing & Reservations",
    "section": "Core Concepts",
    "keywords": "7d 0.08 1.15 effective_used / elapsed_frac 75% smart spread 90% quality reserve 95% --critical hot 24h",
    "body": "Setting Value Meaning Weekly window 7d Minimum elapsed fraction 0.08 (~13.4h) stops early-week spikes Hot pace 1.15 effective_used / elapsed_frac above this is ahead of pace Smart reserve 75% weekly While hot, smart and spread hold back..."
  },
  {
    "url": "quota-pacing.html",
    "anchor": "pool-evaluation-formula",
    "title": "Pool levels",
    "pageTitle": "Quota Pacing & Reservations",
    "section": "Core Concepts",
    "keywords": "weekly_reset_at burst_5h_reset_at 0% effWeekly >= 95% effBurst >= 90% daysLeft <= 1.0 pace <= 1.0 effWeekly >= 75% pace > 1.15 effBurst >= 75%",
    "body": "Windows past weekly_reset_at or burst_5h_reset_at reset to 0% . With n active reservations: formula Copy effWeekly = clamp(weekly_used_pct + n * 1.5, 0, 100) effBurst = clamp(burst_5h_pct + n * 4.0, 0, 100) daysLeft = max(0,..."
  },
  {
    "url": "quota-pacing.html",
    "anchor": "should-skip-truth-table",
    "title": "Policy truth table",
    "pageTitle": "Quota Pacing & Reservations",
    "section": "Core Concepts",
    "keywords": "quota_policy --critical spread smart quality effWeekly >= 90% source == \"none\" stale == true",
    "body": "Level, quota_policy , and --critical decide whether a candidate is skipped: Level spread smart (default) quality blocked Skip always, even with --critical reserve Skip; allow if --critical Skip; allow if --critical Skip if effWeekly >= 90%..."
  },
  {
    "url": "quota-pacing.html",
    "anchor": "forced-fallback",
    "title": "Forced fallback and no_eligible_fallback",
    "pageTitle": "Quota Pacing & Reservations",
    "section": "Core Concepts",
    "keywords": "pick forced_fallback: true no_eligible_fallback",
    "body": "If every eligible candidate was skipped only for quota pressure, pick returns the first one with forced_fallback: true (exit 0 ). It never overrides disabled harnesses, filters, or drift skips: if nothing is eligible before quota checks,..."
  },
  {
    "url": "quota-pacing.html",
    "anchor": "inflight-reservations",
    "title": "In-flight reservations",
    "pageTitle": "Quota Pacing & Reservations",
    "section": "Core Concepts",
    "keywords": "--reserve inflight.lock hard 15m everyday 8m quick 2m record 10m lane.reserve_ttl --ttl <dur> pick --reserve fetched_at",
    "body": "Telemetry lags dispatches, so parallel sub-agents can pick the same pool. --reserve records a short entry in ~/.local/state/model-buddy/inflight.json , guarded by a file lock on inflight.lock . Later picks spill to fallbacks as effective..."
  },
  {
    "url": "classifiers.html",
    "anchor": "",
    "title": "Classifiers",
    "pageTitle": "Classifiers",
    "section": "Core Concepts",
    "keywords": "--lane",
    "body": "Core Concepts Classifiers Without --lane , a classifier maps your prompt to a routing lane. If a model-based classifier fails, Fast Rules take over. Classification page."
  },
  {
    "url": "classifiers.html",
    "anchor": "precedence",
    "title": "Precedence and fallback",
    "pageTitle": "Classifiers",
    "section": "Core Concepts",
    "keywords": "--lane <id> classifier: \"explicit\" classifier.mode deterministic system_one llm classifier: \"deterministic\" classifier_fallback_reason",
    "body": "--lane <id> skips classification ( classifier: \"explicit\" ). Otherwise classifier.mode runs ( deterministic , system_one , llm ). If system_one or llm times out, errors, is unconfigured, or returns an unknown lane, Fast Rules run instead...."
  },
  {
    "url": "classifiers.html",
    "anchor": "fast-rules",
    "title": "Fast Rules (deterministic)",
    "pageTitle": "Classifiers",
    "section": "Core Concepts",
    "keywords": "--tags ^[a-z0-9]+$ \\b<tag>\\b api rapid \"race condition\" \"root-cause\" lanes matched_tags: []",
    "body": "The default: about 1 ms, offline. It matches lane tags against the prompt and --tags . Tag shape How it matches Single word ( ^[a-z0-9]+$ ) ASCII word boundaries ( \\b<tag>\\b ): api skips rapid . Multi-word or hyphenated ( \"race condition\"..."
  },
  {
    "url": "classifiers.html",
    "anchor": "system-one",
    "title": "System One (system_one)",
    "pageTitle": "Classifiers",
    "section": "Core Concepts",
    "keywords": "/v1/systemone start.sh stop.sh server.pid server.log jaredpalmer/kev http://127.0.0.1:8009/v1/systemone git uv uv sync --extra serve jaredpalmer/kev-0.8b GET /v1/models ejhshen/OpenJev http://127.0.0.1:8788/v1/systemone",
    "body": "A small classifier model over the TypeSafe /v1/systemone protocol, about 110 to 180 ms per call. Local models run as daemons ( start.sh , stop.sh , server.pid , server.log ). Pick one: kev (recommended, local) openjev (CUDA or remote)..."
  },
  {
    "url": "classifiers.html",
    "anchor": "systemone-wire-protocol",
    "title": "Wire protocol",
    "pageTitle": "Classifiers",
    "section": "Core Concepts",
    "keywords": "POST state Authorization: Bearer criteria lanes",
    "body": "A POST with a 6000 ms default timeout. state is capped at 4000 UTF-8 runes. Authorization: Bearer is sent only to non-loopback endpoints. json Copy // Request to POST /v1/systemone { \"state\" : \"Debug race condition in OAuth token refresh..."
  },
  {
    "url": "classifiers.html",
    "anchor": "harness-llm",
    "title": "Harness LLM (llm)",
    "pageTitle": "Classifiers",
    "section": "Core Concepts",
    "keywords": "agy -p --output-format json claude -p --output-format json",
    "body": "About 1 to 2 s, using an existing harness subscription. A fast model of your choice runs non-interactively (4000 ms default timeout): agy -p --output-format json claude -p --output-format json codex exec --ephemeral --skip-git-repo-check..."
  },
  {
    "url": "cli.html",
    "anchor": "",
    "title": "CLI",
    "pageTitle": "CLI",
    "section": "Reference",
    "keywords": "",
    "body": "Reference CLI Reference Subcommands, flags, output formats, and exit codes."
  },
  {
    "url": "cli.html",
    "anchor": "pick",
    "title": "model-buddy pick",
    "pageTitle": "CLI",
    "section": "Reference",
    "keywords": "(harness, model, effort) --prompt <str|-> \"\" 65536 --lane <id> --tags <t1,t2> --harness <id> --exclude <id|id:model> harness:model --critical false blocked --reserve inflight.json",
    "body": "Returns a (harness, model, effort) choice using your lanes and quota pacing . Flag Default Description --prompt <str|-> \"\" Task text. - reads stdin (max 64 KiB, 65536 bytes; excess truncated with a warning). --lane <id> \"\" Lane ID; skips..."
  },
  {
    "url": "cli.html",
    "anchor": "output-formats",
    "title": "Output formats (json, text, env, flags)",
    "pageTitle": "CLI",
    "section": "Reference",
    "keywords": "text eval --model <raw-model-id>",
    "body": "text (default) prints a short labeled summary. --format json --format env --format flags json Copy { \"harness\" : \"antigravity\" , \"model\" : \"<model-id>\" , \"effort\" : \"high\" , \"quota_pool\" : \"agy-gemini\" , \"lane\" : \"hard\" , \"matched_tags\" :..."
  },
  {
    "url": "cli.html",
    "anchor": "pickresult-fields",
    "title": "JSON fields",
    "pageTitle": "CLI",
    "section": "Reference",
    "keywords": "harness model effort string \"\" quota_pool claude-main agy-gemini codex-main lane matched_tags string[] classifier classifier_fallback_reason",
    "body": "Field Type Description harness , model , effort string Selected tuple. effort is \"\" if the model has none. quota_pool string Pool backing the model ( claude-main , agy-gemini , codex-main ). lane , matched_tags string , string[] Resolved..."
  },
  {
    "url": "cli.html",
    "anchor": "status",
    "title": "model-buddy status",
    "pageTitle": "CLI",
    "section": "Reference",
    "keywords": "--json config_path quota_policy classifier_mode inflight_count lanes[] id name pick --lane harnesses[] enabled source_label discovery_cmd model_count",
    "body": "Shows policy, classifier mode, reservations, lanes, models, pool pace, and warnings. bash Copy $ model-buddy status [--refresh] [--json] [--config <path>] With --json : config_path , quota_policy , classifier_mode , inflight_count lanes[]..."
  },
  {
    "url": "cli.html",
    "anchor": "other-subcommands",
    "title": "Other subcommands",
    "pageTitle": "CLI",
    "section": "Reference",
    "keywords": "model-buddy ui --port 4317 --host 127.0.0.1 --no-open --config <path> model-buddy setup antigravity [--json] codex [--json] model-buddy record reservation_id model-buddy release <reservation_id> [--json] model-buddy update --check",
    "body": "Command Flags and behavior model-buddy ui --port 4317 , --host 127.0.0.1 , --no-open , --config <path> . Serves the Web UI and local HTTP API . model-buddy setup claude-code [--uninstall] [--settings <path>] [--json] antigravity [--json]..."
  },
  {
    "url": "cli.html",
    "anchor": "exit-codes",
    "title": "Exit codes",
    "pageTitle": "CLI",
    "section": "Reference",
    "keywords": "release forced_fallback: true update config.yaml { \"error\": \"...\" } --json --format --lane --harness no_eligible_fallback",
    "body": "Code Meaning 0 Success, including idempotent release and forced_fallback: true . 1 Runtime, network ( update ), or filesystem error, including permission errors reading config.yaml . JSON mode also prints { \"error\": \"...\" } . 2 Invalid..."
  },
  {
    "url": "configuration.html",
    "anchor": "",
    "title": "Config",
    "pageTitle": "Config",
    "section": "Reference",
    "keywords": "config.yaml",
    "body": "Reference Configuration ( config.yaml ) model-buddy follows the XDG Base Directory spec and works before any config file exists."
  },
  {
    "url": "configuration.html",
    "anchor": "xdg-filesystem-layout",
    "title": "XDG filesystem layout",
    "pageTitle": "Config",
    "section": "Reference",
    "keywords": "XDG_CONFIG_HOME XDG_STATE_HOME ~/.config/model-buddy/config.yaml 0700 0600 ~/.local/state/model-buddy/audit.jsonl 0755 inflight.json audit.jsonl pick",
    "body": "XDG_CONFIG_HOME and XDG_STATE_HOME are honored. Purpose Default path Mode (dir/file) User configuration ~/.config/model-buddy/config.yaml 0700 / 0600 Quota and model caches ~/.local/state/model-buddy/{usage,models}/<harness>.json 0700 /..."
  },
  {
    "url": "configuration.html",
    "anchor": "annotated-config",
    "title": "Annotated config.yaml",
    "pageTitle": "Config",
    "section": "Reference",
    "keywords": "config.yaml fallbacks",
    "body": "Without a config.yaml , defaults apply (no models). Empty fallbacks use starter lanes . yaml Copy schema_version : 1 harnesses : claude-code : enabled : true extra_models : [] # optional manual model IDs appended to discovered catalog..."
  },
  {
    "url": "configuration.html",
    "anchor": "validation-and-defaults",
    "title": "Validation rules and defaults",
    "pageTitle": "Config",
    "section": "Reference",
    "keywords": "400 schema_version harnesses.<id>.type \"\" \"custom\" timeout_ms 10000 model_flag --model effort_flag --effort default_pool <id>-main quota_policy",
    "body": "Invalid config: CLI exit 2 , HTTP 400 . Key Rule schema_version Defaults to 1 ; other values are invalid. harnesses.<id>.type \"\" (built-in) or \"custom\" . Custom defaults: timeout_ms 10000 , model_flag --model , effort_flag --effort ,..."
  },
  {
    "url": "configuration.html",
    "anchor": "atomic-writes",
    "title": "Atomic writes",
    "pageTitle": "Config",
    "section": "Reference",
    "keywords": "",
    "body": "Temp file, fsync, rename (see layout )."
  },
  {
    "url": "configuration.html",
    "anchor": "audit-log",
    "title": "Request audit log (audit.jsonl)",
    "pageTitle": "Config",
    "section": "Reference",
    "keywords": "pick no_eligible_fallback audit.jsonl audit.lock prompt_truncated: true id aud_<hex> duration_ms pool_snapshot",
    "body": "Every real pick (including no_eligible_fallback ) appends one JSON line to audit.jsonl under a lock on audit.lock . Keeps the newest 1,000 entries. Prompts are cut at 2,000 UTF-8 runes ( prompt_truncated: true ). Entries hold id (..."
  },
  {
    "url": "web-ui.html",
    "anchor": "",
    "title": "Web UI & Local HTTP API",
    "pageTitle": "Web UI & Local HTTP API",
    "section": "Reference",
    "keywords": "model-buddy ui",
    "body": "Reference Web UI & Local HTTP API model-buddy ui serves a web app embedded in the binary: edit config, watch quota, try prompts, read the audit log. The same server exposes the API below."
  },
  {
    "url": "web-ui.html",
    "anchor": "launching-ui",
    "title": "Launching the Web UI",
    "pageTitle": "Web UI & Local HTTP API",
    "section": "Reference",
    "keywords": "",
    "body": "bash Copy $ model-buddy ui # binds 127.0.0.1:4317 and opens browser $ model-buddy ui --port 4400 --no-open # custom port, no browser $ model-buddy ui --host 127.0.0.1 --config ./c.yaml"
  },
  {
    "url": "web-ui.html",
    "anchor": "six-pages",
    "title": "The six pages",
    "pageTitle": "Web UI & Local HTTP API",
    "section": "Reference",
    "keywords": "<= 960px statusLine 3s spread smart quality --critical Cmd+Enter Ctrl+Enter POST /api/simulate inflight.json audit.jsonl 396px",
    "body": "The sidebar groups Configure and Inspect & Test (a drawer at <= 960px ). A Discard / Save changes bar appears only with unsaved edits. Page What it does Harnesses Quota pools, per-card or global refresh, discovered models, Claude Code..."
  },
  {
    "url": "web-ui.html",
    "anchor": "security-model",
    "title": "Security model",
    "pageTitle": "Web UI & Local HTTP API",
    "section": "Reference",
    "keywords": "127.0.0.1:4317 --host PUT POST DELETE PATCH Origin http://127.0.0.1:<port> http://localhost:<port> http://[::1]:<port> 403 1 MiB POST /api/update",
    "body": "Binds to 127.0.0.1:4317 ; non-loopback hosts need --host . Mutating requests ( PUT , POST , DELETE , PATCH ) with an Origin header must match http://127.0.0.1:<port> , http://localhost:<port> , http://[::1]:<port> , or the bound host;..."
  },
  {
    "url": "web-ui.html",
    "anchor": "in-ui-self-update",
    "title": "Self-update and restart",
    "pageTitle": "Web UI & Local HTTP API",
    "section": "Reference",
    "keywords": "GET /api/update update-check.json POST /api/update { \"version\": \"X.Y.Z\" } 202",
    "body": "When GET /api/update reports a newer release (cached 6 hours in update-check.json ), an Update & Restart card appears. It calls POST /api/update with { \"version\": \"X.Y.Z\" } . The server verifies the SHA-256 checksum, swaps the binary under..."
  },
  {
    "url": "web-ui.html",
    "anchor": "local-http-api",
    "title": "Local HTTP API",
    "pageTitle": "Web UI & Local HTTP API",
    "section": "Reference",
    "keywords": "GET / GET /assets/* GET /api/config config config_path yaml starter_lanes PUT /api/config 400 GET /api/harnesses models_stale pools[] setup POST /api/harnesses/{id}/refresh",
    "body": "Method & path Description GET / & GET /assets/* Embedded HTML, CSS, and JS. GET /api/config config , config_path , yaml , starter_lanes . PUT /api/config Validates and saves; errors return 400 . GET /api/harnesses Adapters with models,..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "",
    "title": "Troubleshooting & FAQ",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "",
    "body": "Reference Troubleshooting & FAQ Symptoms and fixes, then a short FAQ."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "missing-claude-telemetry",
    "title": "Missing Claude Code telemetry (source: \"none\")",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "source: \"none\" 0% statusLine $ model-buddy setup claude-code rate_limits",
    "body": "Symptom: a telemetry warning, or the pool shows source: \"none\" and 0% . Fix: install the statusLine shim (or click Set up telemetry on the Harnesses page). Your existing statusLine is kept. bash Copy $ model-buddy setup claude-code Then..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "system-one-stopped",
    "title": "System One daemon stopped (connection refused)",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "classifier: \"deterministic\" classifier_fallback_reason connection refused",
    "body": "Symptom: classifier: \"deterministic\" with a classifier_fallback_reason of connection refused , usually after a reboot. Fix: restart the daemon (or click Start under Classification ). bash Copy $ model-buddy setup system-one kev --start If..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "catalog-drift",
    "title": "Model catalog drift warnings",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "warnings[] extra_models model-buddy status --refresh harnesses.<id>.extra_models",
    "body": "Symptom: warnings[] says a fallback model is not in the catalog or extra_models . Fix: Run model-buddy status --refresh . If the model was renamed or retired, choose a current one under Routing Lanes and save. If it is valid but..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "exit-code-3",
    "title": "Exit code 3 (no_eligible_fallback)",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "model-buddy pick no_eligible_fallback --harness --exclude model-buddy status --json fallbacks: [] model-buddy setup antigravity codex",
    "body": "Symptom: model-buddy pick exits 3 and prints no_eligible_fallback . Cause 1: all candidates were filtered by a disabled harness, --harness , --exclude , or catalog drift. Check model-buddy status --json . Cause 2: fallbacks: [] and no..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "stale-snapshots",
    "title": "Stale quota snapshots",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "stale: true",
    "body": "Symptom: a pool shows stale: true . bash Copy $ model-buddy status --refresh --json # refresh catalogs and quota now $ model-buddy pick --prompt \"...\" --fresh --json # skip the usage cache for this pick Claude Code quota goes stale after 6..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "sandbox-permissions",
    "title": "Permission error reading config.yaml (exit code 1)",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "read config: permission denied operation not permitted ~/.config/model-buddy/ ~/.local/state/model-buddy/ XDG_CONFIG_HOME XDG_STATE_HOME --config <path>",
    "body": "Symptom: in a sandbox, exit 1 with read config: permission denied or operation not permitted . Fix: allow read/write on ~/.config/model-buddy/ and ~/.local/state/model-buddy/ , or run outside the sandbox. For tests and CI, point..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "custom-harness-debugging",
    "title": "Debugging custom shell harnesses",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "type: custom discover_cmd usage_cmd timeout_ms 10000 warnings[] model-buddy status --refresh --json { \"models\": [...] } { \"pools\": [...] }",
    "body": "If a type: custom harness fails discovery or quota reads: Run discover_cmd and usage_cmd directly. Each must exit 0 and print only valid JSON within timeout_ms (default 10000 ). Read warnings[] from model-buddy status --refresh --json ...."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "uninstall-shim",
    "title": "Uninstalling the Claude Code telemetry shim",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "statusLine ~/.claude/settings.json.model-buddy.bak",
    "body": "Restores your original statusLine from ~/.local/state/model-buddy/shims/claude-statusline-upstream.txt : bash Copy $ model-buddy setup claude-code --uninstall Or click Uninstall shim in the UI. A backup stays at..."
  },
  {
    "url": "troubleshooting.html",
    "anchor": "faq",
    "title": "FAQ",
    "pageTitle": "Troubleshooting & FAQ",
    "section": "Reference",
    "keywords": "pick status record release jev-api openjev --endpoint llm",
    "body": "Does model-buddy proxy my prompts or send data anywhere? No. pick , status , record , and release work offline by default. A prompt leaves your machine only with a remote classifier: jev-api , a remote openjev --endpoint , or llm mode via..."
  }
];
