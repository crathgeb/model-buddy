(() => {
  'use strict';

  const THEME_STORAGE_KEY = 'model-buddy-theme';
  const TELEMETRY_POLL_INTERVAL_MS = 3000;

  const PAGE_TITLES = {
    harnesses: 'Harnesses',
    lanes: 'Routing Lanes',
    policy: 'Quota Policy',
    classification: 'Classification',
    simulator: 'Try It Out',
    audit: 'Audit Log'
  };

  // Built-in lane default descriptions matching internal/config/config.go DefaultDescriptionForLane.
  const DEFAULT_LANE_DESCRIPTIONS = {
    hard: 'Deep reasoning required: designing systems or data models, planning migrations or rollouts, security audits, diagnosing unexplained, intermittent or concurrency bugs, performance problems, production incidents.',
    everyday: 'Writing or changing code with a clear scope: implement or add a feature, endpoint, caching or retry logic, write tests, refactor, review code, fix an ordinary bug.',
    quick: 'Trivial, low-effort requests: say or return a greeting such as hello world, ping, spawn an agent for a simple reply, answer a simple question, find where something is, list or summarize files, run a command, fix a typo, rename, bump a version or add a comment.'
  };

  // System One catalog fallback metadata (live status fetched from /api/system-one).
  const SYSTEM_ONE_FALLBACK = [
    {
      id: 'kev',
      name: 'Kev (Qwen3.5 System One)',
      badge: 'Recommended',
      runtime: 'jaredpalmer/kev · Local Qwen3.5 (uv / MLX)',
      size: '~1.6 GB',
      latency: '~180ms · $0',
      endpoint: 'http://127.0.0.1:8009/v1/systemone'
    },
    {
      id: 'openjev',
      name: 'OpenJev',
      badge: 'Open weights',
      runtime: 'ejhshen/OpenJev · CUDA Python (Qwen3.5-4B)',
      size: '~8 GB',
      latency: '~110ms · $0',
      endpoint: 'http://127.0.0.1:8788/v1/systemone'
    },
    {
      id: 'jev-api',
      name: 'Hosted Jev API (TypeSafe AI)',
      badge: 'No download',
      runtime: 'TypeSafe AI · Hosted /v1/systemone API',
      size: '0 MB',
      latency: '~150ms · API $',
      endpoint: 'https://api.typesafe.ai/v1/systemone',
      api_key_env: 'TYPESAFE_API_KEY'
    }
  ];

  const SCENARIOS = {
    fresh: {
      'claude-main': { used: 30, daysLeft: 4.0, burst5h: 15 },
      'agy-gemini':  { used: 35, daysLeft: 4.0, burst5h: 20 },
      'agy-claude':  { used: 25, daysLeft: 4.0, burst5h: 10 },
      'codex-main':  { used: 30, daysLeft: 4.0, burst5h: 15 }
    },
    hot: {
      'claude-main': { used: 80, daysLeft: 3.5, burst5h: 30 },
      'agy-gemini':  { used: 30, daysLeft: 3.5, burst5h: 20 },
      'agy-claude':  { used: 45, daysLeft: 3.5, burst5h: 15 },
      'codex-main':  { used: 35, daysLeft: 3.5, burst5h: 15 }
    },
    resetting: {
      'claude-main': { used: 80, daysLeft: 0.3, burst5h: 25 },
      'agy-gemini':  { used: 30, daysLeft: 3.5, burst5h: 20 },
      'agy-claude':  { used: 45, daysLeft: 3.5, burst5h: 15 },
      'codex-main':  { used: 35, daysLeft: 3.5, burst5h: 15 }
    },
    burst: {
      'claude-main': { used: 40, daysLeft: 4.5, burst5h: 92 },
      'agy-gemini':  { used: 30, daysLeft: 4.5, burst5h: 15 },
      'agy-claude':  { used: 40, daysLeft: 4.5, burst5h: 10 },
      'codex-main':  { used: 35, daysLeft: 4.5, burst5h: 15 }
    }
  };

  // Clean inline SVG icon set (stroke-width 1.6-1.8, zero Unicode icon glyphs).
  const SVG_BASE = 'class="icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"';
  const ICONS = {
    sun: `<svg width="15" height="15" ${SVG_BASE}><circle cx="8" cy="8" r="2.8"/><path d="M8 1.8v1.6M8 12.6v1.6M1.8 8h1.6M12.6 8h1.6M3.6 3.6l1.1 1.1M11.3 11.3l1.1 1.1M12.4 3.6l-1.1 1.1M4.7 11.3l-1.1 1.1"/></svg>`,
    moon: `<svg width="15" height="15" ${SVG_BASE}><path d="M12.6 9.8A5.2 5.2 0 1 1 6.2 3.4a4.2 4.2 0 0 0 6.4 6.4z"/></svg>`,
    refresh: `<svg width="15" height="15" ${SVG_BASE}><path d="M13 8a5 5 0 1 1-1.3-3.4"/><path d="M13 2.8v2.5h-2.5"/></svg>`,
    chevronDown: `<svg width="14" height="14" ${SVG_BASE}><path d="M4 6l4 4 4-4"/></svg>`,
    chevronUp: `<svg width="14" height="14" ${SVG_BASE}><path d="M4 10l4-4 4 4"/></svg>`,
    x: `<svg width="12" height="12" ${SVG_BASE}><path d="M4 4l8 8M12 4l-8 8"/></svg>`,
    xMd: `<svg width="14" height="14" ${SVG_BASE}><path d="M4 4l8 8M12 4l-8 8"/></svg>`,
    check: `<svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 8.5L6.5 12L13 4.5"/></svg>`,
    checkToast: `<svg width="14" height="14" ${SVG_BASE}><path d="M3 8.5L6.5 12L13 4.5"/></svg>`,
    alert: `<svg width="14" height="14" ${SVG_BASE}><path d="M8 2.2L14 13H2L8 2.2Z"/><path d="M8 6.4v3.2"/><circle cx="8" cy="11.2" r="0.6" fill="currentColor" stroke="none"/></svg>`,
    grip: `<svg width="14" height="14" ${SVG_BASE}><circle cx="5.75" cy="4" r="0.8" fill="currentColor" stroke="none"/><circle cx="10.25" cy="4" r="0.8" fill="currentColor" stroke="none"/><circle cx="5.75" cy="8" r="0.8" fill="currentColor" stroke="none"/><circle cx="10.25" cy="8" r="0.8" fill="currentColor" stroke="none"/><circle cx="5.75" cy="12" r="0.8" fill="currentColor" stroke="none"/><circle cx="10.25" cy="12" r="0.8" fill="currentColor" stroke="none"/></svg>`,
    plus: `<svg width="13" height="13" ${SVG_BASE}><path d="M8 3.2v9.6M3.2 8h9.6"/></svg>`,
    arrowRight: `<svg width="13" height="13" ${SVG_BASE}><path d="M3.5 8h9M9 4.5L12.5 8 9 11.5"/></svg>`,
    blocked: `<svg width="14" height="14" ${SVG_BASE}><circle cx="8" cy="8" r="5.5"/><path d="M5.5 5.5l5 5"/></svg>`,
    claude: `<svg width="15" height="15" ${SVG_BASE}><path d="M8 2.2v11.6M2.2 8h11.6M3.9 3.9l8.2 8.2M12.1 3.9l-8.2 8.2"/></svg>`,
    agy: `<svg width="15" height="15" ${SVG_BASE}><path d="M8 2.4L13.4 13H2.6L8 2.4z"/><circle cx="8" cy="9.6" r="1.2" fill="currentColor" stroke="none"/></svg>`,
    codex: `<svg width="15" height="15" ${SVG_BASE}><polyline points="5.5,4.5 2.5,8 5.5,11.5"/><polyline points="10.5,4.5 13.5,8 10.5,11.5"/><line x1="8.8" y1="3.5" x2="7.2" y2="12.5"/></svg>`,
    customHarness: `<svg width="15" height="15" ${SVG_BASE}><rect x="2.5" y="3" width="11" height="10" rx="2"/><polyline points="5.2,6.5 7,8 5.2,9.5"/><line x1="8.5" y1="9.5" x2="10.8" y2="9.5"/></svg>`
  };

  const state = {
    activeNav: 'harnesses',
    loaded: false,
    saving: false,
    dirty: false,
    configPath: '~/.config/model-buddy/config.yaml',
    savedConfigJson: '',
    savedYaml: '',
    config: null,
    harnesses: [],
    expandedHarnesses: new Set(),
    refreshingHarnesses: new Set(),
    refreshingAll: false,
    setupBusyHarnesses: new Set(),
    selectedLaneId: 'hard',
    starterLanes: new Set(),
    addingLane: false,
    systemOne: { active: '', models: [] },
    sysOneBusy: new Map(),
    quotaPools: [],
    inflightCount: 0,
    sim: {
      prompt: 'Debug race condition in OAuth token refresh and redesign architecture',
      critical: false,
      running: false,
      lastCmd: '',
      pools: {
        'claude-main': { used: 80, daysLeft: 3.5, burst5h: 30 },
        'agy-gemini':  { used: 30, daysLeft: 3.5, burst5h: 20 },
        'agy-claude':  { used: 45, daysLeft: 3.5, burst5h: 15 },
        'codex-main':  { used: 35, daysLeft: 3.5, burst5h: 15 }
      }
    },
    audit: {
      loading: false,
      loaded: false,
      error: null,
      entries: [],
      total: 0,
      filtered: 0,
      summary: { by_harness: {}, by_lane: {}, fallbacks: 0, errors: 0 },
      selectedId: null,
      filters: { q: '', lane: '', harness: '' },
      confirmingClear: false,
      clearing: false
    }
  };

  let dragFromIdx = null;
  const editedDescLanes = new Set();
  let toastTimer = null;
  let termRunTimers = [];
  let simSeq = 0;
  let auditSearchTimer = null;
  let auditSeq = 0;
  let lastAuditForegroundCheckAt = 0;

  let telemetryPollTimer = null;
  let telemetryPollInFlight = false;
  let telemetrySyncEpoch = 0;
  let lastForegroundCheckAt = 0;

  /* ===================================================================
     UTILITIES
     =================================================================== */
  function esc(str) {
    return String(str ?? '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  async function apiFetch(url, options) {
    const res = await fetch(url, options);
    const text = await res.text();
    let data = null;
    try {
      data = text ? JSON.parse(text) : null;
    } catch (_) {
      data = null;
    }
    if (!res.ok) {
      const msg = (data && data.error) ? data.error : `Request failed (${res.status})`;
      throw new Error(msg);
    }
    return data;
  }

  function showToast(msg, isError) {
    const el = document.getElementById('toast');
    if (!el) return;
    el.classList.toggle('error', Boolean(isError));
    const dot = isError
      ? `<span style="color:var(--danger); display:inline-flex;">${ICONS.alert}</span>`
      : `<span style="color:var(--ok); display:inline-flex;">${ICONS.checkToast}</span>`;
    el.innerHTML = `${dot}<span>${esc(msg)}</span>`;
    el.classList.add('show');
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.remove('show'), isError ? 5500 : 2500);
  }

  function formatShellArg(arg) {
    const s = String(arg ?? '');
    if (s === '') return "''";
    if (/^[a-zA-Z0-9_./:@=-]+$/.test(s)) return s;
    return `'${s.replace(/'/g, `'\\''`)}'`;
  }

  function formatCommandLine(cmd) {
    if (!Array.isArray(cmd) || cmd.length === 0) return '';
    return cmd.map(formatShellArg).join(' ');
  }

  function highlightJson(obj) {
    return esc(JSON.stringify(obj, null, 2))
      .replace(/(&quot;[^&]+&quot;)(?=\s*:)/g, '<span class="t-key">$1</span>')
      .replace(/:\s*(&quot;[^&]*&quot;)/g, ': <span class="t-str">$1</span>');
  }

  function formatLastSynced(iso) {
    if (!iso) return 'not synced';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }

  function formatRelativeTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const diffSec = Math.floor((Date.now() - d.getTime()) / 1000);
    if (diffSec >= 0 && diffSec < 60) return `${Math.max(1, diffSec)}s ago`;
    if (diffSec >= 60 && diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
    if (diffSec >= 3600 && diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
    const now = new Date();
    const sameYear = d.getFullYear() === now.getFullYear();
    const dateStr = d.toLocaleDateString([], sameYear ? { month: 'short', day: 'numeric' } : { year: 'numeric', month: 'short', day: 'numeric' });
    const timeStr = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
    return `${dateStr} ${timeStr}`;
  }

  function formatFullTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const dateStr = d.toLocaleDateString([], { year: 'numeric', month: 'short', day: '2-digit' });
    const timeStr = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
    return `${dateStr} ${timeStr}`;
  }

  function getHarnessById(id) {
    return state.harnesses.find(h => h.id === id) || null;
  }

  function getHarnessDisplayName(id) {
    const h = getHarnessById(id);
    return h ? h.name : id;
  }

  function harnessColorVar(id) {
    if (id === 'claude-code') return 'var(--claude)';
    if (id === 'antigravity') return 'var(--agy)';
    return 'var(--pool3)';
  }

  function poolColorVar(harnessId, poolId) {
    if (harnessId === 'claude-code' || poolId === 'claude-main') return 'var(--claude)';
    if (poolId === 'agy-gemini') return 'var(--agy)';
    return 'var(--pool3)';
  }

  function poolLevelPillClass(pool) {
    if (!pool || pool.source === 'none') return 'warn';
    switch (pool.level) {
      case 'blocked':
      case 'reserve':
        return 'danger';
      case 'hot':
        return 'warn';
      case 'expiring':
      case 'cool':
      default:
        return 'ok';
    }
  }

  function isHarnessEnabled(id) {
    if (!state.config || !state.config.harnesses) return false;
    const hc = state.config.harnesses[id];
    return Boolean(hc && hc.enabled);
  }

  function setHarnessEnabled(id, enabled) {
    if (!state.config) return;
    if (!state.config.harnesses) state.config.harnesses = {};
    const existing = state.config.harnesses[id] || { enabled: false, extra_models: [] };
    state.config.harnesses[id] = {
      ...existing,
      enabled: Boolean(enabled),
      extra_models: Array.isArray(existing.extra_models) ? existing.extra_models : []
    };
  }

  function getEnabledMap() {
    const out = {};
    state.harnesses.forEach(h => {
      out[h.id] = isHarnessEnabled(h.id);
    });
    if (state.config && state.config.harnesses) {
      Object.keys(state.config.harnesses).forEach(id => {
        out[id] = Boolean(state.config.harnesses[id].enabled);
      });
    }
    return out;
  }

  function getModelMeta(harnessId, modelId) {
    const h = getHarnessById(harnessId);
    if (!h || !Array.isArray(h.models)) return null;
    return h.models.find(m => m.id === modelId) || null;
  }

  function getModelLabel(harnessId, modelId) {
    const m = getModelMeta(harnessId, modelId);
    return (m && m.label) ? m.label : modelId;
  }

  function getLaneDisplayName(laneId, fallbackName) {
    if (fallbackName) return fallbackName;
    if (state.config && Array.isArray(state.config.lanes)) {
      const found = state.config.lanes.find(l => l.id === laneId);
      if (found && found.name) return found.name;
    }
    return laneId || 'unknown';
  }

  // Models come only from discovery, observed usage or the user's config. Never
  // name a model here: use the harness's own default, else the first it lists.
  function getDefaultFallback(h) {
    if (!h || !Array.isArray(h.models) || !h.models.length) return null;
    const m = h.models.find(x => x.default) || h.models[0];
    const effort = Array.isArray(m.efforts) && m.efforts.includes('medium') ? 'medium' : '';
    return { harness: h.id, model: m.id, effort };
  }

  function getDefaultFallbackForNewLane() {
    return state.harnesses.filter(h => isHarnessEnabled(h.id)).map(getDefaultFallback).filter(Boolean);
  }

  function getDefaultSingleFallback() {
    return getDefaultFallbackForNewLane()[0] || state.harnesses.map(getDefaultFallback).find(Boolean) || null;
  }

  function effortSummary(m) {
    if (Array.isArray(m.efforts) && m.efforts.length) return m.efforts.join(' · ');
    return m.efforts_unknown ? 'Effort levels unknown' : 'Fixed effort';
  }

  function setStarterLanes(ids) {
    state.starterLanes = new Set(Array.isArray(ids) ? ids : []);
  }

  function isUneditedStarterLane(lane) {
    if (!state.starterLanes.has(lane.id) || !state.savedConfigJson) return false;
    const saved = JSON.parse(state.savedConfigJson).lanes.find(l => l.id === lane.id);
    return Boolean(saved) && JSON.stringify(saved.fallbacks) === JSON.stringify(lane.fallbacks);
  }

  // Lanes without saved models follow discovery, so re-read them after a refresh.
  async function reloadStarterLanes() {
    if (state.dirty || !state.config) return;
    if (!state.config.lanes.some(l => !(l.fallbacks || []).length || state.starterLanes.has(l.id))) return;
    try {
      const data = await apiFetch('/api/config');
      if (state.dirty) return;
      state.config = data.config;
      state.savedConfigJson = JSON.stringify(state.config);
      state.savedYaml = data.yaml || '';
      setStarterLanes(data.starter_lanes);
    } catch (_) {
      // Keep the current lanes; the next refresh tries again.
    }
  }

  /* ===================================================================
     THEME & NAVIGATION STATE
     =================================================================== */
  function applyTheme(theme, persist) {
    const next = theme === 'dark' ? 'dark' : 'light';
    document.documentElement.setAttribute('data-theme', next);
    if (persist) {
      try {
        window.localStorage.setItem(THEME_STORAGE_KEY, next);
      } catch (_) {}
    }
    document.querySelectorAll('[data-set-theme]').forEach(btn => {
      const active = btn.dataset.setTheme === next;
      btn.classList.toggle('active', active);
      btn.setAttribute('aria-pressed', String(active));
    });
    const mBtn = document.getElementById('mobileThemeBtn');
    if (mBtn) {
      mBtn.innerHTML = next === 'dark' ? ICONS.sun : ICONS.moon;
      mBtn.title = next === 'dark' ? 'Switch to Stone Light theme' : 'Switch to Soft Dark theme';
      mBtn.setAttribute('aria-label', mBtn.title);
    }
  }

  function initTheme() {
    let initial = 'light';
    try {
      const saved = window.localStorage.getItem(THEME_STORAGE_KEY);
      if (saved === 'light' || saved === 'dark') {
        initial = saved;
      } else if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
        initial = 'dark';
      }
    } catch (_) {}
    applyTheme(initial, false);
  }

  function setMobileNavOpen(open) {
    const sb = document.getElementById('appSidebar');
    const bd = document.getElementById('navBackdrop');
    const btn = document.getElementById('mobileMenuBtn');
    if (!sb || !bd || !btn) return;
    sb.classList.toggle('open', open);
    bd.classList.toggle('open', open);
    btn.setAttribute('aria-expanded', String(open));
    document.body.style.overflow = open ? 'hidden' : '';
  }

  function syncDirty() {
    const dirty = state.config ? (JSON.stringify(state.config) !== state.savedConfigJson) : false;
    state.dirty = dirty;
    const saveBar = document.getElementById('saveBar');
    if (saveBar) saveBar.classList.toggle('show', dirty);
    const dot = document.getElementById('sidebarStatusDot');
    if (dot) dot.classList.toggle('dirty', dirty);
    const txt = document.getElementById('sidebarStatusText');
    if (txt) txt.textContent = dirty ? 'Unsaved changes' : 'All changes saved';
    const mDot = document.getElementById('mobileDirtyDot');
    if (mDot) mDot.classList.toggle('hidden', !dirty);
  }

  function renderNavCounts() {
    const enabledCount = state.harnesses.filter(h => isHarnessEnabled(h.id)).length;
    const hBadge = document.getElementById('navHarnessCount');
    if (hBadge) hBadge.textContent = `${enabledCount} on`;

    const lBadge = document.getElementById('navLaneCount');
    if (lBadge) lBadge.textContent = String(state.config && Array.isArray(state.config.lanes) ? state.config.lanes.length : 0);

    const aBadge = document.getElementById('navAuditCount');
    if (aBadge) aBadge.textContent = String(state.audit.total || 0);
  }

  function markChanged() {
    syncDirty();
    renderNavCounts();
  }

  function navigateTo(navId) {
    if (!PAGE_TITLES[navId]) return;
    state.activeNav = navId;
    document.querySelectorAll('[data-nav]').forEach(btn => {
      const isAct = btn.dataset.nav === navId;
      btn.classList.toggle('active', isAct);
      if (isAct) btn.setAttribute('aria-current', 'page');
      else btn.removeAttribute('aria-current');
    });
    document.querySelectorAll('.page').forEach(p => {
      p.classList.toggle('hidden', p.id !== `page-${navId}`);
    });
    const mt = document.getElementById('mobilePageTitle');
    if (mt) mt.textContent = PAGE_TITLES[navId];
    setMobileNavOpen(false);

    if (navId === 'classification') {
      refreshSystemOneStatus();
    } else if (navId === 'audit') {
      fetchAuditLog(false);
    }
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }

  /* ===================================================================
     TELEMETRY POLLING & HARNESS API ACTIONS
     =================================================================== */
  function isHarnessAwaitingTelemetry(h) {
    if (!h || !h.setup || h.setup.installed !== true) return false;
    const pools = Array.isArray(h.pools) ? h.pools : [];
    return pools.some(p => p && p.source === 'none');
  }

  function hasAnyHarnessAwaitingTelemetry() {
    return state.harnesses.some(isHarnessAwaitingTelemetry);
  }

  function harnessReceivedLiveTelemetry(prevH, nextH) {
    if (!prevH || !nextH) return false;
    const prevPools = Array.isArray(prevH.pools) ? prevH.pools : [];
    const nextPools = Array.isArray(nextH.pools) ? nextH.pools : [];
    const prevNonePoolIds = new Set(
      prevPools.filter(p => p && p.source === 'none').map(p => p.pool_id)
    );
    if (prevNonePoolIds.size === 0) return false;
    return nextPools.some(p => p && prevNonePoolIds.has(p.pool_id) && p.source && p.source !== 'none');
  }

  function harnessRenderSignature(harnesses) {
    if (!Array.isArray(harnesses)) return '[]';
    return JSON.stringify(harnesses.map(h => ({
      id: h.id || '',
      name: h.name || '',
      source_label: h.source_label || '',
      discovery_cmd: h.discovery_cmd || '',
      last_synced: h.last_synced || '',
      warnings: Array.isArray(h.warnings) ? h.warnings : [],
      setup: h.setup ? {
        supported: Boolean(h.setup.supported),
        installed: Boolean(h.setup.installed),
        action_label: h.setup.action_label || '',
        description: h.setup.description || ''
      } : null,
      models: Array.isArray(h.models) ? h.models : [],
      pools: (Array.isArray(h.pools) ? h.pools : []).map(p => ({
        pool_id: p.pool_id || '',
        pool_label: p.pool_label || '',
        source: p.source || '',
        level: p.level || '',
        label: p.label || '',
        stale: Boolean(p.stale),
        inflight_count: Number(p.inflight_count || 0),
        effective_weekly_pct: Math.round(Number(p.effective_weekly_pct || 0)),
        effective_burst_5h_pct: Math.round(Number(p.effective_burst_5h_pct || 0)),
        days_left: Number(p.days_left ?? 7.0).toFixed(1),
        elapsed_pct: Math.round(Number(p.elapsed_frac || 0.08) * 100),
        fetched_at: p.fetched_at || ''
      }))
    })));
  }

  function stopTelemetryPolling() {
    if (telemetryPollTimer !== null) {
      clearInterval(telemetryPollTimer);
      telemetryPollTimer = null;
    }
  }

  function syncTelemetryPolling() {
    if (!state.loaded || document.visibilityState === 'hidden' || !hasAnyHarnessAwaitingTelemetry()) {
      stopTelemetryPolling();
      return;
    }
    if (telemetryPollTimer === null) {
      telemetryPollTimer = setInterval(() => {
        if (document.visibilityState === 'hidden') {
          stopTelemetryPolling();
          return;
        }
        pollLiveTelemetry();
      }, TELEMETRY_POLL_INTERVAL_MS);
    }
  }

  async function pollLiveTelemetry() {
    if (!state.loaded || telemetryPollInFlight || document.visibilityState === 'hidden') return;
    if (state.setupBusyHarnesses.size > 0 || state.refreshingHarnesses.size > 0 || state.refreshingAll) return;

    telemetryPollInFlight = true;
    const epoch = telemetrySyncEpoch;

    try {
      const [hData, qData] = await Promise.all([
        apiFetch('/api/harnesses'),
        apiFetch('/api/quota')
      ]);

      if (epoch !== telemetrySyncEpoch) return;
      if (state.setupBusyHarnesses.size > 0 || state.refreshingHarnesses.size > 0 || state.refreshingAll) return;

      const nextHarnesses = Array.isArray(hData && hData.harnesses) ? hData.harnesses : null;
      if (qData) {
        state.quotaPools = Array.isArray(qData.pools) ? qData.pools : [];
        state.inflightCount = Number(qData.inflight_count || 0);
      }

      if (nextHarnesses) {
        const newlyLiveNames = [];
        nextHarnesses.forEach(nextH => {
          const prevH = state.harnesses.find(h => h.id === nextH.id);
          if (harnessReceivedLiveTelemetry(prevH, nextH)) {
            newlyLiveNames.push(nextH.name || nextH.id);
          }
        });

        const changed = harnessRenderSignature(state.harnesses) !== harnessRenderSignature(nextHarnesses);
        if (changed) {
          state.harnesses = nextHarnesses;
          renderHarnesses();
        }

        if (newlyLiveNames.length > 0) {
          showToast(`Live telemetry received for ${newlyLiveNames.join(', ')}`);
        }
      }
    } catch (_) {
      // Background polling fails silently; retry on next tick or foreground focus.
    } finally {
      telemetryPollInFlight = false;
      syncTelemetryPolling();
    }
  }

  function triggerForegroundTelemetryCheck() {
    if (!state.loaded || document.visibilityState === 'hidden') return;
    syncTelemetryPolling();
    if (state.activeNav !== 'harnesses' && !hasAnyHarnessAwaitingTelemetry()) return;
    const now = Date.now();
    if (now - lastForegroundCheckAt < 400) return;
    lastForegroundCheckAt = now;
    pollLiveTelemetry();
  }

  async function refreshHarness(harnessId, silentToast) {
    if (state.refreshingHarnesses.has(harnessId)) return;
    telemetrySyncEpoch++;
    state.refreshingHarnesses.add(harnessId);
    renderHarnesses();

    try {
      const updated = await apiFetch(`/api/harnesses/${encodeURIComponent(harnessId)}/refresh`, {
        method: 'POST'
      });
      telemetrySyncEpoch++;
      const idx = state.harnesses.findIndex(h => h.id === harnessId);
      if (idx >= 0) state.harnesses[idx] = updated;
      else state.harnesses.push(updated);

      try {
        const qData = await apiFetch('/api/quota');
        state.quotaPools = Array.isArray(qData.pools) ? qData.pools : [];
        state.inflightCount = Number(qData.inflight_count || 0);
      } catch (_) {}

      await reloadStarterLanes();

      if (!silentToast) {
        const failed = (updated.warnings || []).some(w => w.includes('failed'));
        if (failed) showToast(`Could not fully refresh ${updated.name}. See the warnings on its card.`, true);
        else showToast(`Refreshed live models & quota for ${updated.name}`);
      }
      renderAll();
    } catch (err) {
      showToast(`Refresh failed: ${err.message}`, true);
    } finally {
      state.refreshingHarnesses.delete(harnessId);
      renderHarnesses();
      syncTelemetryPolling();
    }
  }

  async function refreshAllHarnesses() {
    if (state.refreshingAll || state.harnesses.length === 0) return;
    const btn = document.getElementById('refreshAllBtn');
    state.refreshingAll = true;
    if (btn) {
      btn.disabled = true;
      btn.classList.add('is-refreshing');
    }
    try {
      await Promise.all(state.harnesses.map(h => refreshHarness(h.id, true)));
      const failed = state.harnesses.filter(h => (h.warnings || []).some(w => w.includes('failed')));
      if (failed.length) showToast(`Could not fully refresh ${failed.map(h => h.name).join(', ')}. See the warnings on each card.`, true);
      else showToast('Refreshed live models & quota for all harnesses');
    } finally {
      state.refreshingAll = false;
      if (btn) {
        btn.disabled = false;
        btn.classList.remove('is-refreshing');
      }
    }
  }

  async function setupHarnessTelemetry(harnessId) {
    if (state.setupBusyHarnesses.has(harnessId)) return;
    telemetrySyncEpoch++;
    state.setupBusyHarnesses.add(harnessId);
    renderHarnesses();

    try {
      const data = await apiFetch(`/api/harnesses/${encodeURIComponent(harnessId)}/setup`, {
        method: 'POST'
      });
      telemetrySyncEpoch++;
      if (data && data.harness) {
        const idx = state.harnesses.findIndex(h => h.id === harnessId);
        if (idx >= 0) state.harnesses[idx] = data.harness;
        else state.harnesses.push(data.harness);
      }

      const name = (data && data.harness && data.harness.name) || getHarnessDisplayName(harnessId);
      const setupRes = (data && data.setup) || {};
      let msg;
      if (setupRes.action === 'already_installed') {
        msg = `${name} telemetry shim is already installed`;
      } else {
        const notes = [];
        if (setupRes.backup_path) notes.push('backup saved');
        if (setupRes.chained_upstream) notes.push('chained existing statusLine');
        msg = `${name} telemetry shim installed${notes.length ? ` (${notes.join(', ')})` : ''}`;
      }
      showToast(msg);
      renderHarnesses();
    } catch (err) {
      showToast(`Telemetry setup failed: ${err.message}`, true);
    } finally {
      state.setupBusyHarnesses.delete(harnessId);
      renderHarnesses();
      syncTelemetryPolling();
    }
  }

  async function uninstallHarnessTelemetry(harnessId) {
    if (state.setupBusyHarnesses.has(harnessId)) return;
    telemetrySyncEpoch++;
    state.setupBusyHarnesses.add(harnessId);
    renderHarnesses();

    try {
      const data = await apiFetch(`/api/harnesses/${encodeURIComponent(harnessId)}/setup`, {
        method: 'DELETE'
      });
      telemetrySyncEpoch++;
      if (data && data.harness) {
        const idx = state.harnesses.findIndex(h => h.id === harnessId);
        if (idx >= 0) state.harnesses[idx] = data.harness;
        else state.harnesses.push(data.harness);
      }

      const name = (data && data.harness && data.harness.name) || getHarnessDisplayName(harnessId);
      const setupRes = (data && data.setup) || {};
      const msg = setupRes.restored_upstream
        ? `${name} telemetry shim uninstalled (restored previous statusLine)`
        : `${name} telemetry shim uninstalled`;
      showToast(msg);
      renderHarnesses();
    } catch (err) {
      showToast(`Telemetry uninstall failed: ${err.message}`, true);
    } finally {
      state.setupBusyHarnesses.delete(harnessId);
      renderHarnesses();
      syncTelemetryPolling();
    }
  }

  /* ===================================================================
     SYSTEM ONE LIFECYCLE API
     =================================================================== */
  function syncSavedSystemOneSlice(nextSysOne) {
    if (!state.savedConfigJson) return;
    try {
      const savedObj = JSON.parse(state.savedConfigJson);
      if (savedObj && savedObj.classifier) {
        savedObj.classifier.system_one = { ...nextSysOne };
        state.savedConfigJson = JSON.stringify(savedObj);
      }
    } catch (_) {}
  }

  function applySystemOneStatus(data, syncSaved) {
    if (!data || !Array.isArray(data.models)) return;
    state.systemOne = {
      active: data.active || '',
      models: data.models
    };
    if (state.config && state.config.classifier) {
      const prev = state.config.classifier.system_one || {};
      const activeObj = data.models.find(m => m.id === data.active) || null;
      const updated = {
        ...prev,
        active_model: data.active || '',
        endpoint: activeObj && activeObj.endpoint ? activeObj.endpoint : (data.active ? (prev.endpoint || '') : ''),
        api_key_env: activeObj && activeObj.api_key_env ? activeObj.api_key_env : (prev.api_key_env || 'TYPESAFE_API_KEY')
      };
      state.config.classifier.system_one = updated;
      if (syncSaved) {
        syncSavedSystemOneSlice(updated);
        syncDirty();
      }
    }
  }

  async function refreshSystemOneStatus() {
    try {
      const data = await apiFetch('/api/system-one');
      applySystemOneStatus(data, true);
      renderClassifier();
    } catch (_) {}
  }

  async function installSystemOneModel(id, opts) {
    if (state.sysOneBusy.has(id)) return;
    state.sysOneBusy.set(id, id === 'jev-api' ? 'configuring' : 'installing');
    renderClassifier();
    try {
      const data = await apiFetch(`/api/system-one/${encodeURIComponent(id)}/install`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(opts || {})
      });
      applySystemOneStatus(data, true);
      const modelObj = (data.models || []).find(m => m.id === id);
      const label = modelObj ? modelObj.name : id;
      if (id === 'jev-api' && modelObj && !modelObj.healthy) {
        const keyEnv = modelObj.api_key_env || 'TYPESAFE_API_KEY';
        showToast(`${label} configured (export ${keyEnv} to enable)`);
      } else {
        showToast(`${label} installed and active`);
      }
      renderClassifier();
    } catch (err) {
      showToast(`System One install failed: ${err.message}`, true);
    } finally {
      state.sysOneBusy.delete(id);
      renderClassifier();
    }
  }

  async function startSystemOneModel(id, activate) {
    if (state.sysOneBusy.has(id)) return;
    state.sysOneBusy.set(id, 'starting');
    renderClassifier();
    try {
      const data = await apiFetch(`/api/system-one/${encodeURIComponent(id)}/start`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ activate: Boolean(activate) })
      });
      applySystemOneStatus(data, true);
      const modelObj = (data.models || []).find(m => m.id === id);
      const label = modelObj ? modelObj.name : id;
      showToast(activate ? `${label} is now active` : `${label} started`);
      renderClassifier();
    } catch (err) {
      showToast(`System One start failed: ${err.message}`, true);
    } finally {
      state.sysOneBusy.delete(id);
      renderClassifier();
    }
  }

  async function removeSystemOneModel(id) {
    if (state.sysOneBusy.has(id)) return;
    state.sysOneBusy.set(id, 'removing');
    renderClassifier();
    try {
      const data = await apiFetch(`/api/system-one/${encodeURIComponent(id)}`, {
        method: 'DELETE'
      });
      applySystemOneStatus(data, true);
      const modelObj = (data.models || []).find(m => m.id === id);
      showToast(`Removed ${modelObj ? modelObj.name : id}`);
      renderClassifier();
    } catch (err) {
      showToast(`System One remove failed: ${err.message}`, true);
    } finally {
      state.sysOneBusy.delete(id);
      renderClassifier();
    }
  }

  /* ===================================================================
     SAVE / DISCARD CONFIG
     =================================================================== */
  async function saveConfig() {
    if (!state.config || state.saving) return;
    const saveBtn = document.getElementById('saveBtn');
    state.saving = true;
    if (saveBtn) {
      saveBtn.disabled = true;
      saveBtn.textContent = 'Saving...';
    }

    try {
      const data = await apiFetch('/api/config', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(state.config)
      });
      state.config = data.config;
      editedDescLanes.clear();
      state.savedConfigJson = JSON.stringify(state.config);
      state.savedYaml = data.yaml || '';
      setStarterLanes(data.starter_lanes);
      syncDirty();
      renderAll();
      showToast(`Configuration saved to ${state.configPath}`);
    } catch (err) {
      showToast(`Save failed: ${err.message}`, true);
    } finally {
      state.saving = false;
      if (saveBtn) {
        saveBtn.disabled = false;
        saveBtn.textContent = 'Save changes';
      }
    }
  }

  function discardConfig() {
    if (!state.savedConfigJson) return;
    state.config = JSON.parse(state.savedConfigJson);
    editedDescLanes.clear();
    state.addingLane = false;
    syncDirty();
    renderAll();
    showToast('Unsaved changes discarded');
  }

  /* ===================================================================
     PAGE A: HARNESSES
     =================================================================== */
  function renderHarnesses() {
    const grid = document.getElementById('harnessGrid');
    if (!grid) return;

    if (!state.loaded) {
      grid.innerHTML = `<div class="card card-pad" style="color:var(--text-3);">Loading harnesses...</div>`;
      return;
    }

    if (state.harnesses.length === 0) {
      grid.innerHTML = `<div class="card card-pad" style="color:var(--text-3);">No harnesses registered.</div>`;
      return;
    }

    grid.innerHTML = state.harnesses.map(h => {
      const enabled = isHarnessEnabled(h.id);
      const isRefreshing = state.refreshingHarnesses.has(h.id);
      const isSetupBusy = state.setupBusyHarnesses.has(h.id);
      const isExpanded = state.expandedHarnesses.has(h.id);
      const setup = h.setup && h.setup.supported ? h.setup : null;
      const pools = Array.isArray(h.pools) ? h.pools : [];
      const models = Array.isArray(h.models) ? h.models : [];
      const warnings = Array.isArray(h.warnings) ? h.warnings : [];

      const poolsHtml = pools.map(p => {
        const noTelemetry = p.source === 'none';
        const usedPct = Math.max(0, Math.min(100, Math.round(Number(p.effective_weekly_pct || 0))));
        const burstPct = Math.max(0, Math.min(100, Math.round(Number(p.effective_burst_5h_pct || 0))));
        const daysLeft = Number(p.days_left ?? 7.0);
        const elapsedPct = Math.max(0, Math.min(100, Math.round(Number(p.elapsed_frac || 0.08) * 100)));
        const pillCls = poolLevelPillClass(p);
        const pillText = noTelemetry ? 'No telemetry' : (p.stale ? `${p.label} · stale` : p.label);
        const barColor = poolColorVar(h.id, p.pool_id);
        const leftMeta = noTelemetry
          ? '0% used · telemetry not yet recorded'
          : `${usedPct}% used · resets in ${daysLeft.toFixed(1)}d`;
        const rightMeta = p.inflight_count > 0
          ? `5h burst ${burstPct}% · ${p.inflight_count} in-flight`
          : `5h burst ${burstPct}%`;

        return `
          <div class="pool-item">
            <div class="pool-head">
              <span class="pool-name">${esc(p.pool_label || p.pool_id)}</span>
              <span class="pill ${pillCls}">${esc(pillText)}</span>
            </div>
            <div class="meter-bar" role="meter" aria-label="${esc(p.pool_label || p.pool_id)} weekly quota usage" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${usedPct}">
              <div class="meter-fill" style="width:${usedPct}%; background:${barColor};"></div>
              <div class="meter-pace" style="left:${elapsedPct}%;" title="Expected weekly pace"></div>
            </div>
            <div class="pool-foot num">
              <span>${esc(leftMeta)}</span>
              <span>${esc(rightMeta)}</span>
            </div>
          </div>
        `;
      }).join('');

      const warningsHtml = warnings.length
        ? `<div class="harness-warnings">${warnings.map(w => `
            <div class="harness-warning-line">${ICONS.alert}<span>${esc(w)}</span></div>
          `).join('')}</div>`
        : '';

      const modelsDrawerHtml = isExpanded
        ? `<div class="models-drawer">
            ${models.length
              ? models.map(m => `
                  <div class="model-line">
                    <span style="font-weight:500;">${esc(m.label || m.id)}</span>
                    <span class="model-efforts">${esc(effortSummary(m))}</span>
                  </div>
                `).join('')
              : `<div class="model-empty">No models discovered yet. Click Refresh to query <span class="mono">${esc(h.discovery_cmd || h.id)}</span>.</div>`}
          </div>`
        : '';

      let telemetryFooterHtml = `<span style="font-size:12.5px; color:var(--text-3);">Built-in telemetry</span>`;
      if (setup) {
        if (!setup.installed) {
          const label = isSetupBusy ? 'Setting up...' : (setup.action_label || 'Set up telemetry');
          telemetryFooterHtml = `
            <button type="button" class="btn ghost sm" data-setup-install="${esc(h.id)}" ${isSetupBusy ? 'disabled' : ''} title="${esc(setup.description || 'Set up telemetry shim')}">
              <span class="telemetry-dot" style="background:var(--warn);"></span>
              <span>${esc(label)}</span>
            </button>
          `;
        } else {
          const awaiting = isHarnessAwaitingTelemetry(h);
          const uninstallLabel = isSetupBusy ? 'Uninstalling...' : (setup.action_label || 'Uninstall shim');
          const statusEl = awaiting
            ? `<span class="telemetry-listening" aria-live="polite"><span class="listening-dot" aria-hidden="true"></span><span>Listening for live telemetry...</span></span>`
            : `<span style="display:inline-flex; align-items:center; gap:6px; font-size:12.5px; color:var(--text-2);"><span class="telemetry-dot" style="background:var(--ok);"></span><span>Telemetry active</span></span>`;
          telemetryFooterHtml = `
            <div class="harness-telemetry-area">
              ${statusEl}
              <button type="button" class="btn ghost sm" data-setup-uninstall="${esc(h.id)}" ${isSetupBusy ? 'disabled' : ''} title="${esc(setup.description || 'Uninstall telemetry shim')}">${esc(uninstallLabel)}</button>
            </div>
          `;
        }
      }

      const lastSyncedText = h.last_synced ? `last synced ${formatLastSynced(h.last_synced)}` : 'not synced yet';
      const refreshTitle = isRefreshing
        ? `Refreshing models & quota for ${h.name}...`
        : `Refresh models & quota (${lastSyncedText})`;

      return `
        <section class="card harness-card ${enabled ? '' : 'disabled'}" aria-label="${esc(h.name)} harness">
          <div class="harness-top">
            <div class="harness-id">
              <span class="harness-dot" style="background:${harnessColorVar(h.id)};"></span>
              <div style="min-width:0;">
                <div class="harness-name">${esc(h.name)}</div>
                <div class="harness-meta">${esc(h.source_label || h.discovery_cmd || h.id)}</div>
              </div>
            </div>
            <div class="harness-controls">
              <button type="button" class="btn ghost icon-only${isRefreshing ? ' is-refreshing' : ''}" data-refresh="${esc(h.id)}" ${isRefreshing ? 'disabled' : ''} title="${esc(refreshTitle)}" aria-label="${esc(refreshTitle)}">
                ${ICONS.refresh}
              </button>
              <label class="toggle" title="Enable or disable ${esc(h.name)}">
                <input type="checkbox" data-toggle="${esc(h.id)}" ${enabled ? 'checked' : ''} aria-label="Enable ${esc(h.name)}" />
                <span class="toggle-track"></span>
              </label>
            </div>
          </div>

          <div class="pool-list">${poolsHtml}</div>
          ${warningsHtml}

          <div class="harness-bottom">
            ${modelsDrawerHtml}
            <div class="harness-footer">
              <button type="button" class="disclosure-btn" data-expand="${esc(h.id)}" aria-expanded="${isExpanded}">
                <span class="num">${models.length} model${models.length === 1 ? '' : 's'} ${h.models_stale ? 'cached · stale' : 'discovered'}</span>
                ${ICONS.chevronDown}
              </button>
              ${telemetryFooterHtml}
            </div>
          </div>
        </section>
      `;
    }).join('');

    grid.querySelectorAll('[data-toggle]').forEach(el => {
      el.onchange = () => {
        setHarnessEnabled(el.dataset.toggle, el.checked);
        markChanged();
        renderHarnesses();
      };
    });

    grid.querySelectorAll('[data-expand]').forEach(el => {
      el.onclick = () => {
        const id = el.dataset.expand;
        if (state.expandedHarnesses.has(id)) state.expandedHarnesses.delete(id);
        else state.expandedHarnesses.add(id);
        renderHarnesses();
      };
    });

    grid.querySelectorAll('[data-refresh]').forEach(el => {
      el.onclick = () => refreshHarness(el.dataset.refresh, false);
    });

    grid.querySelectorAll('[data-setup-install]').forEach(el => {
      el.onclick = () => setupHarnessTelemetry(el.dataset.setupInstall);
    });

    grid.querySelectorAll('[data-setup-uninstall]').forEach(el => {
      el.onclick = () => uninstallHarnessTelemetry(el.dataset.setupUninstall);
    });
  }

  /* ===================================================================
     PAGE B: ROUTING LANES (UNIFIED MASTER / DETAIL)
     =================================================================== */
  function commitNewLane(rawName) {
    const trimmed = (rawName || '').trim();
    if (!trimmed || !state.config) return;
    let baseId = trimmed.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'custom-lane';
    if (baseId.length > 58) baseId = baseId.slice(0, 58).replace(/-+$/, '') || 'custom-lane';
    let id = baseId;
    let n = 2;
    while (state.config.lanes.some(l => l.id === id)) {
      id = `${baseId}-${n++}`;
    }
    state.config.lanes.push({
      id,
      name: trimmed,
      description: '',
      default: false,
      reserve_ttl: '10m',
      tags: [id],
      fallbacks: getDefaultFallbackForNewLane()
    });
    state.addingLane = false;
    state.selectedLaneId = id;
    markChanged();
    renderLanes();
    renderClassifier();
    renderAuditFilters();
  }

  function renderLanes() {
    const master = document.getElementById('laneMaster');
    const detail = document.getElementById('laneEditorCard');
    if (!master || !detail) return;

    if (!state.config || !Array.isArray(state.config.lanes) || state.config.lanes.length === 0) {
      master.innerHTML = '';
      detail.innerHTML = `<div style="padding:24px; color:var(--text-3);">Loading routing lanes...</div>`;
      return;
    }

    const lanes = state.config.lanes;
    if (!lanes.some(l => l.id === state.selectedLaneId)) {
      state.selectedLaneId = lanes[0].id;
    }

    const masterItemsHtml = lanes.map(l => {
      const isActive = l.id === state.selectedLaneId;
      const tags = Array.isArray(l.tags) ? l.tags : [];
      const fbs = Array.isArray(l.fallbacks) ? l.fallbacks : [];
      const first = fbs[0];
      const primaryLabel = first ? getModelLabel(first.harness, first.model) : 'Unconfigured';
      const moreCount = Math.max(0, fbs.length - 1);
      const isDefaultFallback = l.id === state.config.default_lane;

      return `
        <button type="button" class="lane-master-item ${isActive ? 'active' : ''}" data-lane="${esc(l.id)}" aria-current="${isActive ? 'true' : 'false'}">
          <div class="lane-master-top">
            <span class="lane-master-name">${esc(l.name)}</span>
            ${isDefaultFallback ? `<span class="pill neutral" style="font-size:10.5px; padding:1px 7px;">Fallback</span>` : ''}
          </div>
          <div class="lane-master-primary">${esc(primaryLabel)}${moreCount ? ` → +${moreCount}` : ''}</div>
          <div class="lane-master-meta num">${tags.length} tag${tags.length === 1 ? '' : 's'} · ${fbs.length} choice${fbs.length === 1 ? '' : 's'}</div>
        </button>
      `;
    }).join('');

    const footerHtml = state.addingLane
      ? `
        <form class="inline-add-box" id="newLaneForm">
          <input type="text" class="input-clean" id="newLaneInput" placeholder="e.g. Frontend, Migrations..." aria-label="New custom lane name" autocomplete="off" />
          <div style="display:flex; gap:6px;">
            <button type="submit" class="btn primary sm" style="flex:1;">Create</button>
            <button type="button" class="btn ghost sm" id="cancelLaneBtn" style="flex:1;">Cancel</button>
          </div>
        </form>
      `
      : `<button type="button" class="btn sm" id="startAddLane" style="width:100%;">${ICONS.plus}<span>Add custom lane</span></button>`;

    master.innerHTML = `
      <div class="lanes-master-head">
        <span>Lanes</span>
        <span class="num">${lanes.length}</span>
      </div>
      <div class="lanes-master-list">${masterItemsHtml}</div>
      <div class="lanes-master-foot">${footerHtml}</div>
    `;

    master.querySelectorAll('[data-lane]').forEach(b => {
      b.onclick = () => {
        state.selectedLaneId = b.dataset.lane;
        renderLanes();
      };
    });

    if (state.addingLane) {
      const inp = document.getElementById('newLaneInput');
      setTimeout(() => inp && inp.focus(), 0);
      document.getElementById('newLaneForm').onsubmit = e => {
        e.preventDefault();
        commitNewLane(inp.value);
      };
      inp.onkeydown = e => {
        if (e.key === 'Escape') {
          e.preventDefault();
          state.addingLane = false;
          renderLanes();
        }
      };
      document.getElementById('cancelLaneBtn').onclick = () => {
        state.addingLane = false;
        renderLanes();
      };
    } else {
      document.getElementById('startAddLane').onclick = () => {
        state.addingLane = true;
        renderLanes();
      };
    }

    // Detail pane for selected lane
    const lane = lanes.find(l => l.id === state.selectedLaneId);
    if (!Array.isArray(lane.tags)) lane.tags = [];
    if (!Array.isArray(lane.fallbacks)) lane.fallbacks = [];

    const isCustom = !lane.default && lanes.length > 1;
    const isDefaultFallback = lane.id === state.config.default_lane;
    const displayedDesc = (typeof lane.description === 'string' && lane.description.trim() !== '')
      ? lane.description
      : (editedDescLanes.has(lane.id) ? (lane.description || '') : (DEFAULT_LANE_DESCRIPTIONS[lane.id] || ''));

    const descPlaceholder = DEFAULT_LANE_DESCRIPTIONS[lane.id]
      ? 'Leave blank to use built-in default, or describe what tasks belong in this lane...'
      : 'Describe what kind of tasks belong in this lane...';

    // Known harnesses (registered + any referenced in fallbacks)
    const knownHarnesses = state.harnesses.slice();
    lane.fallbacks.forEach(fb => {
      if (!knownHarnesses.some(h => h.id === fb.harness)) {
        knownHarnesses.push({ id: fb.harness, name: fb.harness, models: [] });
      }
    });

    const fbCardsHtml = lane.fallbacks.map((fb, idx) => {
      const hObj = knownHarnesses.find(h => h.id === fb.harness) || { id: fb.harness, name: fb.harness, models: [] };
      const catalogModels = Array.isArray(hObj.models) ? hObj.models : [];
      const modelList = catalogModels.slice();
      if (fb.model && !modelList.some(m => m.id === fb.model)) {
        modelList.unshift({
          id: fb.model,
          label: `${fb.model} (configured)`,
          efforts: [],
          efforts_unknown: true
        });
      }
      const mObj = modelList.find(m => m.id === fb.model) || { efforts: [] };
      const efforts = Array.isArray(mObj.efforts) ? mObj.efforts.slice() : [];
      if (fb.effort && !efforts.includes(fb.effort)) efforts.push(fb.effort);
      const effortOptions = efforts.map(e => ({ value: e, label: `${e[0].toUpperCase() + e.slice(1)} effort` }));
      if (!fb.effort || mObj.efforts_unknown) {
        const noEffort = !mObj.efforts_unknown && efforts.length === 0;
        effortOptions.unshift({ value: '', label: noEffort ? 'Fixed effort' : 'Default effort' });
      }
      const isFirst = idx === 0;
      const isLast = idx === lane.fallbacks.length - 1;

      return `
        <div class="fb-card" draggable="true" data-fbidx="${idx}">
          <span class="fb-grip" title="Drag to reorder" aria-hidden="true">${ICONS.grip}</span>
          <span class="fb-rank num">${idx + 1}</span>
          <select class="select-clean" data-fbh="${idx}" aria-label="Fallback #${idx + 1} harness">
            ${knownHarnesses.map(x => `<option value="${esc(x.id)}" ${x.id === fb.harness ? 'selected' : ''}>${esc(x.name)}</option>`).join('')}
          </select>
          <select class="select-clean" data-fbm="${idx}" aria-label="Fallback #${idx + 1} model">
            ${modelList.map(x => `<option value="${esc(x.id)}" ${x.id === fb.model ? 'selected' : ''}>${esc(x.label || x.id)}</option>`).join('')}
          </select>
          <select class="select-clean" data-fbe="${idx}" aria-label="Fallback #${idx + 1} effort" ${effortOptions.length > 1 ? '' : 'disabled'}>
            ${effortOptions.map(o => `<option value="${esc(o.value)}" ${o.value === (fb.effort || '') ? 'selected' : ''}>${esc(o.label)}</option>`).join('')}
          </select>
          <div class="fb-btns">
            <button type="button" class="btn ghost icon-only" data-up="${idx}" ${isFirst ? 'disabled' : ''} title="Move up" aria-label="Move fallback #${idx + 1} up">${ICONS.chevronUp}</button>
            <button type="button" class="btn ghost icon-only" data-down="${idx}" ${isLast ? 'disabled' : ''} title="Move down" aria-label="Move fallback #${idx + 1} down">${ICONS.chevronDown}</button>
            ${lane.fallbacks.length > 1
              ? `<button type="button" class="btn ghost icon-only" data-rmfb="${idx}" title="Remove fallback" aria-label="Remove fallback #${idx + 1}">${ICONS.x}</button>`
              : ''}
          </div>
        </div>
      `;
    }).join('');

    let fallbackNotice = '';
    if (lane.fallbacks.length === 0) {
      fallbackNotice = `<div class="harness-warnings" style="margin-bottom:12px;"><div class="harness-warning-line">${ICONS.alert}<span>No models chosen, and none could be discovered. Check the Harnesses page, then add a fallback choice.</span></div></div>`;
    } else if (isUneditedStarterLane(lane)) {
      fallbackNotice = `<div class="harness-warnings" style="margin-bottom:12px;"><div class="harness-warning-line">${ICONS.alert}<span>Starting choices: each harness’s own default model. Pick the models you want for this lane. Saving keeps what is shown.</span></div></div>`;
    }

    detail.innerHTML = `
      <div class="lane-editor-head">
        <div style="min-width:0; flex:1;">
          <input class="lane-title-input" id="laneNameField" value="${esc(lane.name)}" aria-label="Lane name" />
          <textarea class="lane-desc-input" id="laneDescField" rows="2" placeholder="${esc(descPlaceholder)}" aria-label="Lane description">${esc(displayedDesc)}</textarea>
          <div class="lane-desc-hint">Guides System One &amp; Harness LLM classifiers when deciding what work belongs in this lane.</div>
        </div>
        ${isCustom
          ? `<button type="button" class="btn danger-ghost sm" id="deleteLaneBtn">Delete lane</button>`
          : `<span class="pill neutral">${isDefaultFallback ? 'Default fallback lane' : 'Built-in lane'}</span>`}
      </div>

      <div class="editor-section">
        <div class="section-label"><h3>When to pick this lane (Tags)</h3><span>Press Enter to add</span></div>
        <p class="section-help">Incoming task prompts matching these keywords route into <strong>${esc(lane.name)}</strong>.</p>
        <div class="tags-well">
          ${lane.tags.map((t, i) => `<span class="tag">${esc(t)}<button type="button" data-rmtag="${i}" aria-label="Remove tag ${esc(t)}">${ICONS.x}</button></span>`).join('')}
          <input class="tag-input" id="addTagField" type="text" placeholder="Add keyword..." aria-label="Add classification keyword" />
        </div>
      </div>

      <div class="editor-section">
        <div class="section-label"><h3>Model fallback order</h3><span>Drag or use arrows to reorder</span></div>
        <p class="section-help">Tries <strong>#1</strong> first. If its harness is off or its quota pool is running hot, automatically steps down the list.</p>
        ${fallbackNotice}
        <div class="fallback-cards" id="fbList">${fbCardsHtml}</div>
        <button type="button" class="btn ghost sm" id="addFbBtn" style="margin-top:12px;">${ICONS.plus}<span>Add fallback choice</span></button>
      </div>
    `;

    document.getElementById('laneNameField').onchange = e => {
      if (e.target.value.trim()) {
        lane.name = e.target.value.trim();
        markChanged();
        renderLanes();
        renderClassifier();
        renderAuditFilters();
      }
    };

    document.getElementById('laneDescField').oninput = e => {
      lane.description = e.target.value;
      editedDescLanes.add(lane.id);
      markChanged();
    };

    const delBtn = document.getElementById('deleteLaneBtn');
    if (delBtn) {
      delBtn.onclick = () => {
        state.config.lanes = state.config.lanes.filter(l => l.id !== lane.id);
        if (state.config.default_lane === lane.id && state.config.lanes.length > 0) {
          state.config.default_lane = state.config.lanes[0].id;
        }
        state.selectedLaneId = state.config.lanes[0].id;
        markChanged();
        renderLanes();
        renderClassifier();
        renderAuditFilters();
      };
    }

    detail.querySelectorAll('[data-rmtag]').forEach(b => {
      b.onclick = () => {
        lane.tags.splice(Number(b.dataset.rmtag), 1);
        markChanged();
        renderLanes();
        renderClassifier();
      };
    });

    document.getElementById('addTagField').onkeydown = e => {
      if (e.key === 'Enter' && e.target.value.trim()) {
        e.preventDefault();
        const t = e.target.value.trim().toLowerCase();
        if (!lane.tags.includes(t)) lane.tags.push(t);
        markChanged();
        renderLanes();
        renderClassifier();
        setTimeout(() => document.getElementById('addTagField')?.focus(), 0);
      }
    };

    detail.querySelectorAll('[data-fbh]').forEach(s => {
      s.onchange = () => {
        const idx = Number(s.dataset.fbh);
        const next = getDefaultFallback(getHarnessById(s.value));
        if (next) {
          lane.fallbacks[idx] = next;
          markChanged();
        } else {
          showToast(`No models discovered for ${getHarnessDisplayName(s.value)}. Refresh it on the Harnesses page.`, true);
        }
        renderLanes();
      };
    });

    detail.querySelectorAll('[data-fbm]').forEach(s => {
      s.onchange = () => {
        const idx = Number(s.dataset.fbm);
        const fb = lane.fallbacks[idx];
        fb.model = s.value;
        const m = getModelMeta(fb.harness, fb.model);
        const efforts = m && Array.isArray(m.efforts) ? m.efforts : [];
        if (efforts.length === 0) fb.effort = '';
        else if (!efforts.includes(fb.effort)) fb.effort = efforts.includes('medium') ? 'medium' : '';
        markChanged();
        renderLanes();
      };
    });

    detail.querySelectorAll('[data-fbe]').forEach(s => {
      s.onchange = () => {
        lane.fallbacks[Number(s.dataset.fbe)].effort = s.value;
        markChanged();
      };
    });

    detail.querySelectorAll('[data-up]').forEach(b => {
      b.onclick = () => {
        const i = Number(b.dataset.up);
        if (i <= 0) return;
        [lane.fallbacks[i - 1], lane.fallbacks[i]] = [lane.fallbacks[i], lane.fallbacks[i - 1]];
        markChanged();
        renderLanes();
        setTimeout(() => {
          const target = detail.querySelector(`[data-up="${i - 1}"]`);
          if (target && !target.disabled) target.focus();
          else detail.querySelector(`[data-down="${i - 1}"]`)?.focus();
        }, 0);
      };
    });

    detail.querySelectorAll('[data-down]').forEach(b => {
      b.onclick = () => {
        const i = Number(b.dataset.down);
        if (i >= lane.fallbacks.length - 1) return;
        [lane.fallbacks[i + 1], lane.fallbacks[i]] = [lane.fallbacks[i], lane.fallbacks[i + 1]];
        markChanged();
        renderLanes();
        setTimeout(() => {
          const target = detail.querySelector(`[data-down="${i + 1}"]`);
          if (target && !target.disabled) target.focus();
          else detail.querySelector(`[data-up="${i + 1}"]`)?.focus();
        }, 0);
      };
    });

    detail.querySelectorAll('[data-rmfb]').forEach(b => {
      b.onclick = () => {
        lane.fallbacks.splice(Number(b.dataset.rmfb), 1);
        markChanged();
        renderLanes();
      };
    });

    document.getElementById('addFbBtn').onclick = () => {
      const next = getDefaultSingleFallback();
      if (!next) {
        showToast('No models discovered yet. Refresh a harness on the Harnesses page.', true);
        return;
      }
      lane.fallbacks.push(next);
      markChanged();
      renderLanes();
    };

    detail.querySelectorAll('.fb-card').forEach(row => {
      row.ondragstart = e => {
        dragFromIdx = Number(row.dataset.fbidx);
        row.classList.add('dragging');
        if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
      };
      row.ondragend = () => {
        row.classList.remove('dragging');
        detail.querySelectorAll('.drag-over').forEach(x => x.classList.remove('drag-over'));
        dragFromIdx = null;
      };
      row.ondragover = e => {
        if (dragFromIdx === null) return;
        e.preventDefault();
        row.classList.add('drag-over');
      };
      row.ondragleave = () => row.classList.remove('drag-over');
      row.ondrop = e => {
        e.preventDefault();
        row.classList.remove('drag-over');
        const to = Number(row.dataset.fbidx);
        if (dragFromIdx === null || dragFromIdx === to) return;
        const [item] = lane.fallbacks.splice(dragFromIdx, 1);
        lane.fallbacks.splice(to, 0, item);
        markChanged();
        renderLanes();
      };
    });
  }

  /* ===================================================================
     PAGE C: QUOTA POLICY
     =================================================================== */
  function renderPolicy() {
    if (!state.config) return;
    const currentPolicy = state.config.quota_policy || 'smart';

    const policies = [
      {
        id: 'spread',
        title: 'Spread Load',
        desc: 'Share work across harnesses early so no single subscription runs hot mid-week.',
        rule: 'Shifts routine tasks to #2 as soon as a pool runs ahead of weekly pace (>1.15×) or hits 75% 5h burst. Critical tasks keep #1 until 95%.',
        zones: { primary: 52, spill: 43, stop: 5 },
        zoneLabel: 'Spills early when >1.15× pace',
        spillLegend: '#2 when hot'
      },
      {
        id: 'smart',
        title: 'Smart Pace',
        recommended: true,
        desc: 'Use your #1 choice freely for most of the week, then save the final ~25% for Critical tasks.',
        rule: 'Shifts routine tasks to #2 only when a pool is both ahead of pace AND ≥75% weekly used. Critical tasks keep #1 until 95%.',
        zones: { primary: 75, spill: 20, stop: 5 },
        zoneLabel: 'Spills routine at ≥75% + hot',
        spillLegend: 'Critical only (75–95%)'
      },
      {
        id: 'quality',
        title: 'Quality First',
        desc: 'Stay on your top-ranked model as long as possible, even if you burn through quota faster.',
        rule: 'Keeps using #1 through mid-week spikes and only steps down once weekly usage reaches 90% (or 5h burst hits 90%).',
        zones: { primary: 90, spill: 5, stop: 5 },
        zoneLabel: 'Stays on #1 until 90%',
        spillLegend: 'Step down (90%)'
      }
    ];

    const grid = document.getElementById('policyGrid');
    if (grid) {
      grid.innerHTML = policies.map(p => {
        const isSel = currentPolicy === p.id;
        return `
          <button type="button" class="policy-row-card ${isSel ? 'selected' : ''}" data-pol="${p.id}" role="radio" aria-checked="${isSel}">
            <span class="policy-radio" aria-hidden="true">${isSel ? ICONS.check : ''}</span>

            <div class="policy-copy">
              <div class="policy-title-row">
                <span class="policy-name">${esc(p.title)}</span>
                ${isSel ? `<span class="pill active-solid">Selected</span>` : ''}
                ${p.recommended ? `<span class="pill ok">Recommended</span>` : ''}
              </div>
              <p class="policy-desc">${esc(p.desc)}</p>
              <div class="policy-rule-line">${esc(p.rule)}</div>
            </div>

            <div class="policy-zone-box" aria-hidden="true">
              <div class="zone-header">
                <span>0%</span>
                <span>${esc(p.zoneLabel)}</span>
                <span>100%</span>
              </div>
              <div class="zone-bar">
                <div class="zone-seg primary" style="width:${p.zones.primary}%;"></div>
                <div class="zone-seg spill" style="width:${p.zones.spill}%;"></div>
                <div class="zone-seg stop" style="width:${p.zones.stop}%;"></div>
              </div>
              <div class="zone-legend">
                <span class="zone-legend-item"><span class="zone-swatch" style="background:var(--ok);"></span>#1 Model</span>
                <span class="zone-legend-item"><span class="zone-swatch" style="background:var(--warn);"></span>${esc(p.spillLegend)}</span>
                <span class="zone-legend-item"><span class="zone-swatch" style="background:var(--danger);"></span>95%</span>
              </div>
            </div>
          </button>
        `;
      }).join('');

      grid.querySelectorAll('[data-pol]').forEach(b => {
        b.onclick = () => {
          state.config.quota_policy = b.dataset.pol;
          markChanged();
          renderPolicy();
        };
      });
    }

    const matrix = document.getElementById('policyMatrixTable');
    if (matrix) {
      const c = id => currentPolicy === id ? 'col-active' : '';
      matrix.innerHTML = `
        <thead>
          <tr>
            <th>Pool Condition</th>
            <th class="${c('spread')}">Spread Load${currentPolicy === 'spread' ? ' (Active)' : ''}</th>
            <th class="${c('smart')}">Smart Pace${currentPolicy === 'smart' ? ' (Active)' : ''}</th>
            <th class="${c('quality')}">Quality First${currentPolicy === 'quality' ? ' (Active)' : ''}</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td><strong>On pace</strong> or resetting in &lt;24h</td>
            <td class="${c('spread')}">Use #1</td>
            <td class="${c('smart')}">Use #1</td>
            <td class="${c('quality')}">Use #1</td>
          </tr>
          <tr>
            <td><strong>Ahead of pace</strong> (&gt;1.15×) or 5h burst ≥75%</td>
            <td class="${c('spread')}">Step to #2 <span style="color:var(--text-3);">(Critical → #1)</span></td>
            <td class="${c('smart')}">Use #1</td>
            <td class="${c('quality')}">Use #1</td>
          </tr>
          <tr>
            <td><strong>Running hot &amp; ≥75% weekly</strong></td>
            <td class="${c('spread')}">Step to #2 <span style="color:var(--text-3);">(Critical → #1)</span></td>
            <td class="${c('smart')}">Step to #2 <span style="color:var(--text-3);">(Critical → #1)</span></td>
            <td class="${c('quality')}">Use #1</td>
          </tr>
          <tr>
            <td><strong>≥90% weekly used</strong></td>
            <td class="${c('spread')}">Step to #2 <span style="color:var(--text-3);">(Critical → #1)</span></td>
            <td class="${c('smart')}">Step to #2 <span style="color:var(--text-3);">(Critical → #1)</span></td>
            <td class="${c('quality')}">Step to #2</td>
          </tr>
          <tr>
            <td><strong>≥95% weekly</strong> or <strong>≥90% 5h burst</strong></td>
            <td class="${c('spread')}">Hard skip <span style="color:var(--text-3);">(even Critical)</span></td>
            <td class="${c('smart')}">Hard skip <span style="color:var(--text-3);">(even Critical)</span></td>
            <td class="${c('quality')}">Hard skip <span style="color:var(--text-3);">(even Critical)</span></td>
          </tr>
        </tbody>
      `;
    }
  }

  /* ===================================================================
     PAGE D: CLASSIFICATION
     =================================================================== */
  function renderClassifier() {
    if (!state.config) return;
    const mode = (state.config.classifier && state.config.classifier.mode) || 'deterministic';
    const sysOneCfg = (state.config.classifier && state.config.classifier.system_one) || { active_model: '', endpoint: '', api_key_env: 'TYPESAFE_API_KEY' };
    const llmCfg = (state.config.classifier && state.config.classifier.llm) || { harness: '', model: '', effort: '' };

    const sysModels = (state.systemOne && Array.isArray(state.systemOne.models) && state.systemOne.models.length > 0)
      ? state.systemOne.models
      : SYSTEM_ONE_FALLBACK.map(m => ({
          ...m,
          installed: false,
          active: sysOneCfg.active_model === m.id,
          healthy: false
        }));
    const activeSysId = (state.systemOne && state.systemOne.active) || sysOneCfg.active_model || '';
    const activeSysObj = sysModels.find(m => m.id === activeSysId) || null;

    let sysOneStatusText = 'Setup needed';
    let sysOneStatusColor = 'var(--warn)';
    if (activeSysObj && activeSysObj.installed) {
      const shortName = activeSysObj.name.split(' ')[0];
      if (activeSysObj.healthy) {
        sysOneStatusText = activeSysObj.id === 'jev-api' ? `${shortName} healthy` : `${shortName} running`;
        sysOneStatusColor = 'var(--ok)';
      } else {
        sysOneStatusText = activeSysObj.id === 'jev-api' ? `${shortName} needs key` : `${shortName} stopped`;
      }
    }

    const llmOptions = [];
    state.harnesses.forEach(h => {
      (h.models || []).forEach(m => {
        llmOptions.push({
          key: `${h.id}||${m.id}`,
          label: `${h.name} · ${m.label || m.id}`,
          short: m.label || m.id,
          harness: h.id,
          model: m.id,
          efforts: Array.isArray(m.efforts) ? m.efforts : []
        });
      });
    });
    const currentLlmKey = `${llmCfg.harness}||${llmCfg.model}`;
    if (llmCfg.harness && llmCfg.model && !llmOptions.some(o => o.key === currentLlmKey)) {
      llmOptions.unshift({
        key: currentLlmKey,
        label: `${getHarnessDisplayName(llmCfg.harness)} · ${llmCfg.model}`,
        short: llmCfg.model,
        harness: llmCfg.harness,
        model: llmCfg.model,
        efforts: llmCfg.effort ? [llmCfg.effort] : []
      });
    }
    const activeLlm = llmOptions.find(o => o.key === currentLlmKey) || null;

    const totalTags = (state.config.lanes || []).reduce((acc, l) => acc + (Array.isArray(l.tags) ? l.tags.length : 0), 0);

    const modes = [
      {
        id: 'deterministic',
        title: 'Fast Rules',
        desc: 'Matches incoming prompts directly against your lane keywords in pure Go with zero external calls.',
        rule: 'Best when scripts or agents pass clear task keywords and you want sub-millisecond, zero-cost routing.',
        speed: '~1 ms',
        cost: '$0 · Built-in',
        statusColor: 'var(--ok)',
        statusText: `${totalTags} tag${totalTags === 1 ? '' : 's'} synced`
      },
      {
        id: 'system_one',
        title: 'System One',
        desc: 'Uses a lightweight decision model (local Kev / OpenJev or Hosted Jev API) to understand intent and synonyms.',
        rule: 'Reads both lane descriptions and tags to classify natural-language prompts without burning harness LLM quota.',
        speed: '~110–180 ms',
        cost: '$0 local · API opt.',
        statusColor: sysOneStatusColor,
        statusText: sysOneStatusText
      },
      {
        id: 'llm',
        title: 'Harness LLM',
        desc: 'Asks a fast model from one of your enabled harnesses to classify messy or ambiguous prompts.',
        rule: 'No extra local downloads needed—reuses a fast model already discovered on your Harnesses page.',
        speed: '~1–2 s',
        cost: 'Uses harness quota',
        statusColor: activeLlm ? 'var(--agy)' : 'var(--warn)',
        statusText: activeLlm ? activeLlm.short : 'Select model'
      }
    ];

    function buildDrawerHtml(modeId) {
      if (modeId === 'deterministic') {
        return `
          <div class="cls-drawer">
            <div class="cls-drawer-head">
              <span class="cls-drawer-title">Active tag index (synced from Routing Lanes)</span>
              <button type="button" class="btn ghost sm" id="jumpToLanesBtn">
                <span>Edit tags in Routing Lanes</span>
                ${ICONS.arrowRight}
              </button>
            </div>
            <div class="tag-sync-list">
              ${(state.config.lanes || []).map(l => `
                <div class="tag-sync-row">
                  <strong style="min-width:140px;">${esc(l.name)}</strong>
                  <div style="display:flex; flex-wrap:wrap; gap:5px;">
                    ${Array.isArray(l.tags) && l.tags.length
                      ? l.tags.map(t => `<span class="pill neutral">${esc(t)}</span>`).join('')
                      : `<span style="color:var(--text-3); font-size:12px;">No tags</span>`}
                  </div>
                </div>
              `).join('')}
            </div>
          </div>
        `;
      }

      if (modeId === 'system_one') {
        return `
          <div class="cls-drawer">
            <div class="cls-drawer-head">
              <span class="cls-drawer-title">System One models &amp; installation</span>
              <span style="font-size:12px; color:var(--text-3);">Install, start, or switch your active classifier model</span>
            </div>
            <div class="sysone-list">
              ${sysModels.map(m => {
                const busyAction = state.sysOneBusy.get(m.id) || '';
                const isBusy = busyAction !== '';
                const installed = Boolean(m.installed);
                const isActive = Boolean(m.active) || (activeSysId !== '' && activeSysId === m.id);
                const healthy = Boolean(m.healthy);
                const isHosted = m.id === 'jev-api';

                let statusPill = `<span class="pill neutral">Not installed</span>`;
                if (installed) {
                  if (healthy) {
                    statusPill = `<span class="pill ok">${isHosted ? 'Healthy' : 'Running'}</span>`;
                  } else {
                    statusPill = `<span class="pill warn">${isHosted ? 'Needs API key' : 'Stopped'}</span>`;
                  }
                }

                let actionsHtml = '';
                if (isBusy) {
                  const busyLabels = {
                    installing: 'Installing & downloading...',
                    configuring: 'Configuring...',
                    starting: 'Starting...',
                    removing: 'Removing...'
                  };
                  actionsHtml = `<button type="button" class="btn sm" disabled>${esc(busyLabels[busyAction] || 'Working...')}</button>`;
                } else if (!installed) {
                  actionsHtml = `<button type="button" class="btn primary sm" data-sys-install="${esc(m.id)}">${isHosted ? 'Configure API' : 'Install'}</button>`;
                } else if (isActive) {
                  actionsHtml = `
                    ${!healthy && !isHosted ? `<button type="button" class="btn primary sm" data-sys-start="${esc(m.id)}">Start</button>` : ''}
                    <span class="pill ${healthy ? 'ok' : 'warn'}">Active</span>
                    <button type="button" class="btn danger-ghost sm" data-sys-remove="${esc(m.id)}">Remove</button>
                  `;
                } else {
                  actionsHtml = `
                    <button type="button" class="btn sm" data-sys-use="${esc(m.id)}">${!healthy && !isHosted ? 'Start &amp; Use' : 'Use this'}</button>
                    <button type="button" class="btn danger-ghost sm" data-sys-remove="${esc(m.id)}">Remove</button>
                  `;
                }

                const keyMeta = (isHosted && m.api_key_env)
                  ? ` · Key env: <strong class="mono">${esc(m.api_key_env)}</strong>`
                  : '';

                return `
                  <div class="sysone-row ${isActive && installed ? 'active-row' : ''}">
                    <div style="min-width:0;">
                      <div style="display:flex; align-items:center; gap:7px; flex-wrap:wrap; font-weight:600; font-size:13.5px;">
                        <span>${esc(m.name)}</span>
                        <span class="pill neutral" style="font-size:11px;">${esc(m.badge)}</span>
                        ${statusPill}
                      </div>
                      <div style="font-size:12px; color:var(--text-3); margin-top:3px;" class="num">
                        ${esc(m.runtime)} · ${esc(m.latency)} · Download: <strong>${esc(m.size)}</strong>${keyMeta}
                      </div>
                    </div>
                    <div class="sysone-actions">${actionsHtml}</div>
                  </div>
                `;
              }).join('')}
            </div>
          </div>
        `;
      }

      return `
        <div class="cls-drawer">
          <div style="display:flex; flex-wrap:wrap; align-items:center; justify-content:space-between; gap:14px;">
            <div>
              <div class="cls-drawer-title" style="margin-bottom:3px;">Fast classifier model</div>
              <div style="font-size:12.5px; color:var(--text-2);">Pick a low-latency model from one of your discovered harnesses (${Number(llmCfg.timeout_ms || 4000)}ms timeout).</div>
            </div>
            <select class="select-clean" id="llmSelect" style="width:280px;" aria-label="Harness LLM classifier model">
              ${activeLlm ? '' : `<option value="" selected disabled>${llmOptions.length ? 'Choose a model' : 'No models discovered'}</option>`}
              ${llmOptions.map(o => `<option value="${esc(o.key)}" ${o.key === currentLlmKey ? 'selected' : ''}>${esc(o.label)}</option>`).join('')}
            </select>
          </div>
        </div>
      `;
    }

    const grid = document.getElementById('classifierGrid');
    if (grid) {
      grid.innerHTML = modes.map(m => {
        const isSel = mode === m.id;
        return `
          <div class="cls-card ${isSel ? 'selected' : ''}">
            <button type="button" class="cls-card-trigger" data-cls="${m.id}" role="radio" aria-checked="${isSel}">
              <span class="policy-radio" aria-hidden="true">${isSel ? ICONS.check : ''}</span>

              <div class="policy-copy">
                <div class="policy-title-row">
                  <span class="policy-name">${esc(m.title)}</span>
                  ${isSel ? `<span class="pill active-solid">Selected</span>` : ''}
                </div>
                <p class="policy-desc">${esc(m.desc)}</p>
                <div class="policy-rule-line">${esc(m.rule)}</div>
              </div>

              <div class="cls-metrics-box" aria-hidden="true">
                <div class="cls-metrics-top num">
                  <span>${esc(m.speed)}</span>
                  <span style="color:var(--text-2); font-weight:500;">${esc(m.cost)}</span>
                </div>
                <div class="cls-metrics-sub">
                  <span style="display:inline-flex; align-items:center; gap:5px;">
                    <span style="width:7px; height:7px; border-radius:999px; background:${m.statusColor}; display:inline-block;"></span>
                    ${esc(m.statusText)}
                  </span>
                </div>
              </div>
            </button>
            ${isSel ? buildDrawerHtml(m.id) : ''}
          </div>
        `;
      }).join('');

      grid.querySelectorAll('[data-cls]').forEach(b => {
        b.onclick = () => {
          state.config.classifier.mode = b.dataset.cls;
          markChanged();
          renderClassifier();
          if (b.dataset.cls === 'system_one') {
            refreshSystemOneStatus();
          }
        };
      });

      document.getElementById('jumpToLanesBtn')?.addEventListener('click', () => navigateTo('lanes'));

      const llmSel = document.getElementById('llmSelect');
      if (llmSel) {
        llmSel.onchange = () => {
          const picked = llmOptions.find(o => o.key === llmSel.value);
          if (!picked) return;
          state.config.classifier.llm = {
            ...llmCfg,
            harness: picked.harness,
            model: picked.model,
            effort: picked.efforts.includes('low') ? 'low' : ''
          };
          markChanged();
          renderClassifier();
        };
      }

      grid.querySelectorAll('[data-sys-install]').forEach(b => {
        b.onclick = () => {
          const id = b.dataset.sysInstall;
          const opts = {};
          if (id === 'jev-api') {
            opts.api_key_env = sysOneCfg.api_key_env || 'TYPESAFE_API_KEY';
          }
          installSystemOneModel(id, opts);
        };
      });
      grid.querySelectorAll('[data-sys-start]').forEach(b => {
        b.onclick = () => startSystemOneModel(b.dataset.sysStart, false);
      });
      grid.querySelectorAll('[data-sys-use]').forEach(b => {
        b.onclick = () => startSystemOneModel(b.dataset.sysUse, true);
      });
      grid.querySelectorAll('[data-sys-remove]').forEach(b => {
        b.onclick = () => removeSystemOneModel(b.dataset.sysRemove);
      });
    }

    const clsMatrix = document.getElementById('clsMatrixTable');
    if (clsMatrix) {
      const c = id => mode === id ? 'col-active' : '';
      clsMatrix.innerHTML = `
        <thead>
          <tr>
            <th>Attribute</th>
            <th class="${c('deterministic')}">Fast Rules${mode === 'deterministic' ? ' (Active)' : ''}</th>
            <th class="${c('system_one')}">System One${mode === 'system_one' ? ' (Active)' : ''}</th>
            <th class="${c('llm')}">Harness LLM${mode === 'llm' ? ' (Active)' : ''}</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td><strong>Typical latency</strong></td>
            <td class="${c('deterministic')}">~1 ms</td>
            <td class="${c('system_one')}">~110–180 ms</td>
            <td class="${c('llm')}">~1–2 s</td>
          </tr>
          <tr>
            <td><strong>Uses subscription quota?</strong></td>
            <td class="${c('deterministic')}">No ($0)</td>
            <td class="${c('system_one')}">No ($0 local / API opt.)</td>
            <td class="${c('llm')}">Yes (fast model)</td>
          </tr>
          <tr>
            <td><strong>Signals used</strong></td>
            <td class="${c('deterministic')}">Exact lane tags &amp; flags</td>
            <td class="${c('system_one')}">Lane descriptions + tags</td>
            <td class="${c('llm')}">Lane descriptions + tags</td>
          </tr>
          <tr>
            <td><strong>Setup required</strong></td>
            <td class="${c('deterministic')}">None (built-in)</td>
            <td class="${c('system_one')}">One-click model install or API key</td>
            <td class="${c('llm')}">Uses enabled harness</td>
          </tr>
        </tbody>
      `;
    }
  }

  /* ===================================================================
     PAGE E: TRY IT OUT (REAL POST /api/simulate IN EMBEDDED TERMINAL)
     =================================================================== */
  function syncSimSliders() {
    const pC = state.sim.pools['claude-main'];
    const pAG = state.sim.pools['agy-gemini'];
    const pAC = state.sim.pools['agy-claude'];
    const pCodex = state.sim.pools['codex-main'];
    document.getElementById('vClaude').textContent = `${pC.used}% · ${pC.daysLeft.toFixed(1)}d`;
    document.getElementById('vAgyG').textContent = `${pAG.used}% · ${pAG.daysLeft.toFixed(1)}d`;
    document.getElementById('vAgyC').textContent = `${pAC.used}% · ${pAC.daysLeft.toFixed(1)}d`;
    const vCodex = document.getElementById('vCodex');
    if (vCodex) vCodex.textContent = `${pCodex.used}% · ${pCodex.daysLeft.toFixed(1)}d`;
    document.getElementById('sClaude').value = pC.used;
    document.getElementById('sAgyG').value = pAG.used;
    document.getElementById('sAgyC').value = pAC.used;
    const sCodex = document.getElementById('sCodex');
    if (sCodex) sCodex.value = pCodex.used;
  }

  async function runInEmbeddedTerminal() {
    if (!state.config) return;

    termRunTimers.forEach(clearTimeout);
    termRunTimers = [];

    const seq = ++simSeq;
    const shell = document.getElementById('termShell');
    const placeholder = document.getElementById('termPlaceholder');
    const body = document.getElementById('termBody');
    const pill = document.getElementById('termStatusPill');
    const goBtn = document.getElementById('runGoBtn');

    placeholder.classList.add('hidden');
    shell.classList.remove('hidden');

    body.querySelectorAll('.idle-cursor-line').forEach(n => n.remove());

    const pC = state.sim.pools['claude-main'];
    const pAG = state.sim.pools['agy-gemini'];
    const pAC = state.sim.pools['agy-claude'];
    const pCodex = state.sim.pools['codex-main'];
    const policy = state.config.quota_policy || 'smart';
    const clsMode = (state.config.classifier && state.config.classifier.mode) || 'deterministic';
    const promptArg = (state.sim.prompt || '').replace(/"/g, '\\"');
    const simCmdLine = `model-buddy pick --simulate --policy ${policy}${state.sim.critical ? ' --critical' : ''} --prompt "${promptArg}"`;

    const runEl = document.createElement('div');
    runEl.className = 't-run';
    runEl.innerHTML =
      `<div><span class="t-prompt">➜</span> <span class="t-cmd">${esc(simCmdLine)}</span></div>` +
      `<div><span class="t-muted">[quota]    claude-main=${pC.used}% (${pC.daysLeft.toFixed(1)}d, 5h:${pC.burst5h}%) · agy-gemini=${pAG.used}% (${pAG.daysLeft.toFixed(1)}d, 5h:${pAG.burst5h}%) · agy-claude=${pAC.used}% (${pAC.daysLeft.toFixed(1)}d, 5h:${pAC.burst5h}%) · codex-main=${pCodex.used}% (${pCodex.daysLeft.toFixed(1)}d, 5h:${pCodex.burst5h}%)</span></div>`;
    body.appendChild(runEl);
    body.scrollTop = body.scrollHeight;

    pill.className = 'term-status-pill run';
    pill.textContent = 'Running...';
    state.sim.running = true;
    if (goBtn) goBtn.disabled = true;

    shell.scrollIntoView({ behavior: 'smooth', block: 'nearest' });

    const payload = {
      prompt: state.sim.prompt,
      critical: state.sim.critical,
      policy,
      classifier: clsMode,
      default_lane: state.config.default_lane,
      llm: state.config.classifier.llm,
      system_one: state.config.classifier.system_one,
      lanes: state.config.lanes,
      enabled: getEnabledMap(),
      pools: {
        'claude-main': { used: pC.used, days_left: pC.daysLeft, burst_5h: pC.burst5h },
        'agy-gemini':  { used: pAG.used, days_left: pAG.daysLeft, burst_5h: pAG.burst5h },
        'agy-claude':  { used: pAC.used, days_left: pAC.daysLeft, burst_5h: pAC.burst5h },
        'codex-main':  { used: pCodex.used, days_left: pCodex.daysLeft, burst_5h: pCodex.burst5h }
      }
    };

    const startedAt = performance.now();
    try {
      const res = await apiFetch('/api/simulate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      if (seq !== simSeq) return;

      const elapsedMs = Math.max(1, Math.round(performance.now() - startedAt));
      const blocked = Boolean(res.error) || !res.harness;
      const matched = Array.isArray(res.matched_tags) ? res.matched_tags : [];
      const skipped = Array.isArray(res.skipped) ? res.skipped : [];
      const fallbacks = Array.isArray(res.fallbacks) ? res.fallbacks : [];
      const warnings = Array.isArray(res.warnings) ? res.warnings : [];
      const cmdStr = formatCommandLine(res.command);
      state.sim.lastCmd = cmdStr || simCmdLine;

      const lines = [];
      lines.push(
        `<span class="t-muted">[classify]</span> mode=<span class="t-str">${esc(res.classifier || clsMode)}</span>  lane=<span class="t-cmd">${esc(res.lane || 'unknown')}</span>  matched=[${esc(matched.join(', ') || 'default')}]  <span class="t-muted">(${elapsedMs}ms)</span>`
      );
      if (res.classifier_fallback_reason) {
        lines.push(`<span class="t-warn">[fallback]</span> <span class="t-muted">${esc(res.classifier_fallback_reason)}</span>`);
      }

      skipped.forEach(s => {
        const target = `${s.harness}/${s.model}${s.effort ? ` (${s.effort})` : ''}`;
        lines.push(`<span class="t-muted">[evaluate]</span> #${s.rank} ${esc(target).padEnd(36)} <span class="t-warn">→ SKIP</span>  <span class="t-muted">(${esc(s.reason)})</span>`);
      });

      if (!blocked) {
        const chosenRank = skipped.length + 1;
        const chosenTarget = `${res.harness}/${res.model}${res.effort ? ` (${res.effort})` : ''}`;
        const simPool = state.sim.pools[res.quota_pool];
        const poolNote = simPool
          ? `${res.quota_pool} ${simPool.used}% weekly, ${simPool.burst5h}% 5h`
          : (res.quota_pool || 'ok');
        lines.push(`<span class="t-muted">[evaluate]</span> #${chosenRank} ${esc(chosenTarget).padEnd(36)} <span class="t-ok">→ PICK</span>  <span class="t-muted">(${esc(poolNote)})</span>`);

        fallbacks.forEach((fb, i) => {
          const target = `${fb.harness}/${fb.model}${fb.effort ? ` (${fb.effort})` : ''}`;
          lines.push(`<span class="t-muted">[evaluate]</span> #${chosenRank + 1 + i} ${esc(target).padEnd(36)} <span class="t-muted">· standby</span>`);
        });
      }

      warnings.forEach(w => {
        lines.push(`<span class="t-warn">[warn]</span>     <span class="t-muted">${esc(w)}</span>`);
      });

      const cliPayload = { ...res };
      const yamlPreview = cliPayload.yaml || state.savedYaml || '';
      delete cliPayload.yaml;

      if (!blocked) {
        lines.push(`\n<span class="t-ok">✓ Dispatch command:</span> <span class="t-cmd">${esc(cmdStr)}</span>`);
        if (res.reason) {
          lines.push(`<span class="t-muted">  ${esc(res.reason)}</span>`);
        }
        lines.push(highlightJson(cliPayload));
      } else {
        lines.push(`\n<span class="t-err">✗ Error: ${esc(res.error || 'no_eligible_fallback')}</span>`);
        if (res.reason) {
          lines.push(`<span class="t-muted">${esc(res.reason)}</span>`);
        }
      }

      if (yamlPreview) {
        lines.push(
          `<details class="term-yaml-details"><summary>Preview generated config (${esc(state.configPath)})</summary><pre class="term-yaml-pre">${esc(yamlPreview)}</pre></details>`
        );
      }

      lines.forEach((html, idx) => {
        const t = setTimeout(() => {
          if (seq !== simSeq) return;
          const div = document.createElement('div');
          div.innerHTML = html;
          runEl.appendChild(div);
          body.scrollTop = body.scrollHeight;

          if (idx === lines.length - 1) {
            pill.className = `term-status-pill ${blocked ? 'err' : 'ok'}`;
            pill.textContent = blocked ? `Exit 1 · Blocked` : `Exit 0 · ${elapsedMs}ms`;
            const cursorLine = document.createElement('div');
            cursorLine.className = 'idle-cursor-line';
            cursorLine.style.marginTop = '10px';
            cursorLine.innerHTML = `<span class="t-prompt">➜</span> <span class="term-cursor"></span>`;
            body.appendChild(cursorLine);
            body.scrollTop = body.scrollHeight;
          }
        }, idx * 45);
        termRunTimers.push(t);
      });
    } catch (err) {
      if (seq !== simSeq) return;
      const errDiv = document.createElement('div');
      errDiv.innerHTML = `\n<span class="t-err">✗ Simulation request failed:</span> <span class="t-muted">${esc(err.message || 'Unknown error')}</span>`;
      runEl.appendChild(errDiv);
      pill.className = 'term-status-pill err';
      pill.textContent = 'Exit 1 · Error';
      const cursorLine = document.createElement('div');
      cursorLine.className = 'idle-cursor-line';
      cursorLine.style.marginTop = '10px';
      cursorLine.innerHTML = `<span class="t-prompt">➜</span> <span class="term-cursor"></span>`;
      body.appendChild(cursorLine);
      body.scrollTop = body.scrollHeight;
    } finally {
      if (seq === simSeq) {
        state.sim.running = false;
        if (goBtn) goBtn.disabled = false;
      }
    }
  }

  /* ===================================================================
     PAGE F: AUDIT LOG (FULL-WIDTH DATA TABLE + PUSH-OVER INSPECTOR)
     =================================================================== */
  function scheduleAuditFetch() {
    if (auditSearchTimer) {
      clearTimeout(auditSearchTimer);
      auditSearchTimer = null;
    }
    auditSearchTimer = setTimeout(() => {
      auditSearchTimer = null;
      fetchAuditLog(false);
    }, 150);
  }

  async function fetchAuditLog(silent) {
    const seq = ++auditSeq;
    if (!silent) {
      state.audit.loading = true;
      renderAuditHeadActions();
    }

    const params = new URLSearchParams();
    params.set('limit', '100');
    if (state.audit.filters.lane) params.set('lane', state.audit.filters.lane);
    if (state.audit.filters.harness) params.set('harness', state.audit.filters.harness);
    if (state.audit.filters.q.trim()) params.set('q', state.audit.filters.q.trim());

    try {
      const data = await apiFetch(`/api/audit?${params.toString()}`);
      if (seq !== auditSeq) return;
      const entries = Array.isArray(data && data.entries) ? data.entries : [];
      state.audit.entries = entries;
      state.audit.total = Number((data && data.total) || 0);
      state.audit.filtered = Number((data && data.filtered) || 0);
      state.audit.summary = (data && data.summary) || { by_harness: {}, by_lane: {}, fallbacks: 0, errors: 0 };
      state.audit.error = null;
      state.audit.loaded = true;
      state.audit.loading = false;

      if (state.audit.selectedId && !entries.some(e => e.id === state.audit.selectedId)) {
        state.audit.selectedId = null;
      }
      renderNavCounts();
      renderAuditFilters();
      renderAuditHeadActions();
      renderAuditLog();
    } catch (err) {
      if (seq !== auditSeq) return;
      state.audit.loading = false;
      state.audit.loaded = true;
      state.audit.error = err.message || 'Failed to load audit log';
      renderAuditHeadActions();
      renderAuditLog();
    }
  }

  async function clearAuditLog() {
    if (state.audit.clearing) return;
    state.audit.clearing = true;
    renderAuditHeadActions();
    try {
      await apiFetch('/api/audit', { method: 'DELETE' });
      state.audit.confirmingClear = false;
      state.audit.selectedId = null;
      showToast('Audit log cleared');
      await fetchAuditLog(false);
    } catch (err) {
      showToast(`Clear failed: ${err.message}`, true);
    } finally {
      state.audit.clearing = false;
      renderAuditHeadActions();
    }
  }

  function triggerForegroundAuditRefresh() {
    if (!state.loaded || document.visibilityState === 'hidden' || state.activeNav !== 'audit') return;
    const now = Date.now();
    if (now - lastAuditForegroundCheckAt < 400) return;
    lastAuditForegroundCheckAt = now;
    fetchAuditLog(true);
  }

  function renderAuditFilters() {
    const laneSel = document.getElementById('auditLaneFilter');
    const harnessSel = document.getElementById('auditHarnessFilter');
    if (!laneSel || !harnessSel) return;

    const summary = state.audit.summary || { by_harness: {}, by_lane: {} };
    const laneMap = new Map();
    if (state.config && Array.isArray(state.config.lanes)) {
      state.config.lanes.forEach(l => laneMap.set(l.id, l.name || l.id));
    }
    Object.keys(summary.by_lane || {}).sort().forEach(id => {
      if (!laneMap.has(id)) laneMap.set(id, id);
    });
    const curLane = state.audit.filters.lane;
    laneSel.innerHTML = `<option value="">All lanes</option>` + Array.from(laneMap.entries()).map(([id, name]) =>
      `<option value="${esc(id)}" ${id === curLane ? 'selected' : ''}>${esc(name)}</option>`
    ).join('');

    const harnessMap = new Map();
    state.harnesses.forEach(h => harnessMap.set(h.id, h.name || h.id));
    Object.keys(summary.by_harness || {}).sort().forEach(id => {
      if (!harnessMap.has(id)) harnessMap.set(id, id);
    });
    const curHarness = state.audit.filters.harness;
    harnessSel.innerHTML = `<option value="">All harnesses</option>` + Array.from(harnessMap.entries()).map(([id, name]) =>
      `<option value="${esc(id)}" ${id === curHarness ? 'selected' : ''}>${esc(name)}</option>`
    ).join('');
  }

  function renderAuditHeadActions() {
    const box = document.getElementById('auditHeadActions');
    if (!box) return;
    if (state.audit.confirmingClear) {
      box.innerHTML = `
        <span style="font-size:12.5px; color:var(--text-2);">Clear all entries?</span>
        <button type="button" class="btn danger-solid sm" id="auditConfirmClear" ${state.audit.clearing ? 'disabled' : ''}>${state.audit.clearing ? 'Clearing...' : 'Yes, clear'}</button>
        <button type="button" class="btn ghost sm" id="auditCancelClear" ${state.audit.clearing ? 'disabled' : ''}>Cancel</button>
      `;
      document.getElementById('auditConfirmClear').onclick = () => clearAuditLog();
      document.getElementById('auditCancelClear').onclick = () => {
        state.audit.confirmingClear = false;
        renderAuditHeadActions();
      };
    } else {
      box.innerHTML = `
        <button type="button" class="btn sm${state.audit.loading ? ' is-refreshing' : ''}" id="auditRefreshBtn" ${state.audit.loading ? 'disabled' : ''}>
          ${ICONS.refresh}
          <span>Refresh</span>
        </button>
        <button type="button" class="btn danger-ghost sm" id="auditClearBtn" ${state.audit.total === 0 || state.audit.clearing ? 'disabled' : ''}>Clear log</button>
      `;
      document.getElementById('auditRefreshBtn').onclick = () => fetchAuditLog(false);
      document.getElementById('auditClearBtn').onclick = () => {
        state.audit.confirmingClear = true;
        renderAuditHeadActions();
      };
    }
  }

  function harnessIconHtml(harnessId, isErr) {
    if (isErr || !harnessId) {
      return `<span class="h-icon err" title="Blocked">${ICONS.blocked}</span>`;
    }
    if (harnessId === 'claude-code') {
      return `<span class="h-icon claude" title="Claude Code">${ICONS.claude}</span>`;
    }
    if (harnessId === 'antigravity') {
      return `<span class="h-icon agy" title="Antigravity">${ICONS.agy}</span>`;
    }
    if (harnessId === 'codex') {
      return `<span class="h-icon pool3" title="Codex CLI">${ICONS.codex}</span>`;
    }
    return `<span class="h-icon pool3" title="${esc(getHarnessDisplayName(harnessId))}">${ICONS.customHarness}</span>`;
  }

  function formatClassifierCell(entry) {
    const raw = (entry.classifier || 'deterministic').toLowerCase();
    const tags = Array.isArray(entry.matched_tags) ? entry.matched_tags : [];
    const fallbackNote = entry.classifier_fallback_reason ? 'fallback · fast rules' : '';

    if (raw === 'explicit') {
      return { dot: 'explicit', label: 'Explicit', sub: entry.explicit_lane ? `--lane ${entry.explicit_lane}` : 'explicit lane' };
    }
    if (raw.startsWith('system_one')) {
      return { dot: 'sysone', label: 'System One', sub: tags.length ? tags.slice(0, 2).join(', ') : 'semantic match' };
    }
    if (raw.startsWith('llm')) {
      return { dot: 'llm', label: 'Harness LLM', sub: tags.length ? tags.slice(0, 2).join(', ') : 'LLM classification' };
    }
    const sub = fallbackNote || (tags.length ? tags.slice(0, 2).join(', ') : 'default lane');
    return { dot: 'rules', label: 'Fast Rules', sub };
  }

  function buildAuditRequestFlags(entry) {
    const flags = [];
    if (entry.explicit_lane) flags.push(`--lane ${entry.explicit_lane}`);
    if (Array.isArray(entry.explicit_tags) && entry.explicit_tags.length) {
      flags.push(`--tags ${entry.explicit_tags.join(',')}`);
    }
    if (Array.isArray(entry.harness_filter) && entry.harness_filter.length) {
      entry.harness_filter.forEach(h => flags.push(`--harness ${h}`));
    }
    if (Array.isArray(entry.exclude_filter) && entry.exclude_filter.length) {
      entry.exclude_filter.forEach(x => flags.push(`--exclude ${x}`));
    }
    if (entry.critical) flags.push('--critical');
    if (entry.reserve) flags.push('--reserve');
    if (entry.fresh) flags.push('--fresh');
    return flags;
  }

  function auditErrorKind(err) {
    const s = String(err || '').toLowerCase();
    if (!s || s.includes('no_eligible_fallback')) return 'no_fallback';
    if (s.includes('unknown lane')) return 'lane';
    if (s.includes('unknown harness')) return 'harness';
    return 'other';
  }

  function auditErrorLabel(err, inspector) {
    switch (auditErrorKind(err)) {
      case 'no_fallback': return inspector ? 'Blocked · No fallback' : 'No fallback';
      case 'lane': return 'Invalid lane';
      default: return 'Request error';
    }
  }

  function auditErrorSubtitle(err) {
    switch (auditErrorKind(err)) {
      case 'no_fallback': return 'All pools busy';
      case 'lane': return 'Lane not found';
      case 'harness': return 'Harness not found';
      default: return 'Request failed';
    }
  }

  function renderAuditInspector(entry) {
    const ws = document.getElementById('auditWorkspace');
    const panel = document.getElementById('auditInspector');
    if (!ws || !panel) return;

    if (!entry) {
      ws.classList.remove('has-inspector');
      panel.innerHTML = '';
      return;
    }

    ws.classList.add('has-inspector');
    const isErr = Boolean(entry.error) || !entry.harness;
    const cls = formatClassifierCell(entry);
    const effText = entry.effort ? `${entry.effort[0].toUpperCase() + entry.effort.slice(1)} reasoning` : 'Fixed effort';
    const harnessName = getHarnessDisplayName(entry.harness);
    const modelLabel = getModelLabel(entry.harness, entry.model);
    const laneName = getLaneDisplayName(entry.lane, entry.lane_name);
    const cmdLine = formatCommandLine(entry.command);
    const matchedTags = Array.isArray(entry.matched_tags) ? entry.matched_tags : [];
    const reqFlags = buildAuditRequestFlags(entry);
    const skipped = Array.isArray(entry.skipped) ? entry.skipped : [];
    const warnings = Array.isArray(entry.warnings) ? entry.warnings : [];
    const snap = entry.pool_snapshot || null;
    const poolColor = poolColorVar(entry.harness, (snap && snap.pool_id) || entry.quota_pool);

    const laneSuffix = entry.forced_fallback
      ? ' (Forced fallback)'
      : (skipped.length > 0 ? ` (Fallback #${skipped.length + 1})` : '');

    let snapHtml = '';
    if (snap) {
      const noTel = snap.source === 'none';
      const weekly = Math.max(0, Math.min(100, Math.round(Number(snap.effective_weekly_pct ?? snap.weekly_used_pct ?? 0))));
      const burst = Math.max(0, Math.min(100, Math.round(Number(snap.effective_burst_5h_pct ?? snap.burst_5h_pct ?? 0))));
      const days = Number(snap.days_left ?? 7.0).toFixed(1);
      const pillCls = poolLevelPillClass(snap);
      const statusLabel = noTel ? 'No telemetry' : (snap.stale ? `${snap.label || snap.level} · stale` : (snap.label || snap.level || 'OK'));
      const leftText = noTel ? 'No telemetry' : `${weekly}% weekly · ${days}d left`;
      const rightText = snap.inflight_count > 0 ? `5h ${burst}% · ${snap.inflight_count} in-flight` : `5h burst ${burst}%`;

      snapHtml = `
        <div>
          <div class="inspector-section-title">Pool Snapshot at Dispatch</div>
          <div class="pool-item" style="border:1px solid var(--border);">
            <div class="pool-head" style="margin-bottom:7px;">
              <span class="pool-name">${esc(snap.pool_label || snap.pool_id)}</span>
              <span class="pill ${pillCls}">${esc(statusLabel)}</span>
            </div>
            <div class="meter-bar" style="margin-bottom:6px;">
              <div class="meter-fill" style="width:${weekly}%; background:${poolColor};"></div>
            </div>
            <div class="pool-foot num">
              <span>${esc(leftText)}</span>
              <span>${esc(rightText)}</span>
            </div>
          </div>
        </div>
      `;
    }

    panel.innerHTML = `
      <div class="audit-inspector-card">
        <div class="inspector-head">
          <div style="min-width:0;">
            <div class="mono" style="font-size:12px; font-weight:600; color:var(--text);">${esc(entry.id)}</div>
            <div style="font-size:11.5px; color:var(--text-3);" class="num">${esc(formatFullTime(entry.timestamp))} · ${Number(entry.duration_ms || 0)}ms</div>
          </div>
          <button type="button" class="btn ghost icon-only" id="closeInspectorBtn" title="Close details (Esc)" aria-label="Close inspector">${ICONS.xMd}</button>
        </div>

        <div class="inspector-body">
          <div style="display:flex; align-items:center; justify-content:space-between; gap:10px; flex-wrap:wrap;">
            <div class="model-cell">
              ${harnessIconHtml(entry.harness, isErr)}
              <div style="min-width:0;">
                <div style="font-size:14.5px; font-weight:600; ${isErr ? 'color:var(--danger);' : ''}">${isErr ? esc(auditErrorLabel(entry.error, true)) : esc(modelLabel)}</div>
                <div style="font-size:12px; color:var(--text-3);">${isErr ? esc(entry.error || auditErrorSubtitle(entry.error)) : `${esc(harnessName)} · ${esc(effText)}`}</div>
              </div>
            </div>
            <div style="display:flex; gap:6px; flex-wrap:wrap;">
              ${entry.critical ? `<span class="pill warn">Critical</span>` : ''}
              ${entry.forced_fallback ? `<span class="pill danger">Forced</span>` : ''}
            </div>
          </div>

          <div>
            <div class="inspector-section-title">Prompt</div>
            <div class="inspector-prompt-box">
              ${entry.prompt ? esc(entry.prompt) : `<span style="color:var(--text-3);">(no prompt text provided)</span>`}
              ${entry.prompt_truncated ? ` <span class="pill warn" style="font-size:10.5px; margin-left:4px;">truncated</span>` : ''}
            </div>
          </div>

          <div>
            <div class="inspector-section-title">Decision</div>
            <div style="font-size:13px; color:var(--text-2); line-height:1.5;">${esc(entry.reason || entry.error || '—')}</div>
          </div>

          <div>
            <div class="inspector-section-title">Routing Details</div>
            <div class="inspector-kv-list">
              <div class="inspector-kv-row">
                <span>Lane</span>
                <strong>${esc(laneName + laneSuffix)}</strong>
              </div>
              <div class="inspector-kv-row">
                <span>Classification</span>
                <strong style="display:inline-flex; align-items:center; gap:6px;"><span class="cls-dot ${cls.dot}"></span>${esc(cls.label)}</strong>
              </div>
              ${entry.classifier_fallback_reason ? `
                <div class="inspector-kv-row">
                  <span>Classifier fallback</span>
                  <strong style="color:var(--warn); font-weight:500;">${esc(entry.classifier_fallback_reason)}</strong>
                </div>
              ` : ''}
              <div class="inspector-kv-row">
                <span>${matchedTags.length ? 'Matched tags' : 'Classifier source'}</span>
                <strong>${esc(matchedTags.length ? matchedTags.join(', ') : cls.sub)}</strong>
              </div>
              ${reqFlags.length ? `
                <div class="inspector-kv-row">
                  <span>Request flags</span>
                  <strong class="mono" style="font-size:11.5px;">${esc(reqFlags.join(' '))}</strong>
                </div>
              ` : ''}
              <div class="inspector-kv-row">
                <span>Quota policy</span>
                <strong>${esc(entry.quota_policy || '—')}</strong>
              </div>
              ${entry.reservation_id ? `
                <div class="inspector-kv-row">
                  <span>Reservation</span>
                  <strong class="mono" style="font-size:12px;">${esc(entry.reservation_id)}</strong>
                </div>
              ` : ''}
            </div>
          </div>

          ${snapHtml}

          ${skipped.length ? `
            <div>
              <div class="inspector-section-title">Skipped Fallbacks</div>
              <div style="display:flex; flex-direction:column; gap:6px;">
                ${skipped.map(s => `
                  <div style="padding:8px 11px; border-radius:8px; background:var(--bg-subtle); border:1px solid var(--border); font-size:12.5px;">
                    <div style="font-weight:600;">#${s.rank} ${esc(getHarnessDisplayName(s.harness))} · ${esc(getModelLabel(s.harness, s.model))}</div>
                    <div style="color:var(--warn); font-size:12px; margin-top:2px;">${esc(s.reason)}</div>
                  </div>
                `).join('')}
              </div>
            </div>
          ` : ''}

          ${warnings.length ? `
            <div>
              <div class="inspector-section-title">Warnings</div>
              <div class="harness-warnings">
                ${warnings.map(w => `<div class="harness-warning-line">${ICONS.alert}<span>${esc(w)}</span></div>`).join('')}
              </div>
            </div>
          ` : ''}

          ${cmdLine ? `
            <div>
              <div class="inspector-section-title">CLI Command</div>
              <div class="audit-cmd-box mono">
                <span>${esc(cmdLine)}</span>
                <button type="button" class="btn sm" id="copyInspectorCmd">Copy</button>
              </div>
            </div>
          ` : ''}

          <details class="inspector-raw-details">
            <summary>Raw audit entry JSON</summary>
            <pre class="inspector-raw-pre mono">${esc(JSON.stringify(entry, null, 2))}</pre>
          </details>
        </div>
      </div>
    `;

    document.getElementById('closeInspectorBtn').onclick = () => {
      state.audit.selectedId = null;
      renderAuditLog();
    };
    document.getElementById('copyInspectorCmd')?.addEventListener('click', () => {
      navigator.clipboard?.writeText(cmdLine).catch(() => {});
      showToast(`Copied: ${cmdLine}`);
    });
  }

  function renderAuditLog() {
    const list = document.getElementById('auditList');
    const countLabel = document.getElementById('auditCountLabel');
    if (!list || !countLabel) return;

    const hasFilters = Boolean(state.audit.filters.q.trim() || state.audit.filters.lane || state.audit.filters.harness);
    if (hasFilters && state.audit.filtered !== state.audit.total) {
      countLabel.textContent = `${state.audit.filtered} of ${state.audit.total} matching`;
    } else {
      countLabel.textContent = `${state.audit.total} ${state.audit.total === 1 ? 'entry' : 'entries'}`;
    }

    if (state.audit.error) {
      renderAuditInspector(null);
      list.innerHTML = `<div class="audit-empty"><strong style="color:var(--danger);">Failed to load audit log</strong><span>${esc(state.audit.error)}</span></div>`;
      return;
    }

    if (!state.audit.loaded && state.audit.loading) {
      renderAuditInspector(null);
      list.innerHTML = `<div class="audit-empty">Loading request audit log...</div>`;
      return;
    }

    const entries = Array.isArray(state.audit.entries) ? state.audit.entries : [];
    const selectedEntry = entries.find(e => e.id === state.audit.selectedId) || null;
    if (state.audit.selectedId && !selectedEntry) state.audit.selectedId = null;
    renderAuditInspector(selectedEntry);

    if (state.audit.total === 0) {
      list.innerHTML = `
        <div class="audit-empty">
          <strong style="color:var(--text);">No pick requests logged yet</strong>
          <span style="max-width:56ch;">Every real <span class="mono">model-buddy pick</span> invocation is recorded here with its prompt, chosen model, quota snapshot, and skipped fallbacks. Try It Out simulations are never logged.</span>
          <div class="audit-empty-cmd mono">model-buddy pick --prompt "Debug race condition in OAuth token refresh" --json</div>
        </div>
      `;
      return;
    }

    if (entries.length === 0) {
      list.innerHTML = `
        <div class="audit-empty">
          <span>No matching audit entries for your current filters.</span>
          <button type="button" class="btn sm" id="auditResetFiltersBtn">Reset filters</button>
        </div>
      `;
      document.getElementById('auditResetFiltersBtn').onclick = () => {
        state.audit.filters = { q: '', lane: '', harness: '' };
        const s = document.getElementById('auditSearch');
        if (s) s.value = '';
        fetchAuditLog(false);
      };
      return;
    }

    const hasInsp = Boolean(selectedEntry);
    const rowsHtml = entries.map(e => {
      const isSelected = state.audit.selectedId === e.id;
      const isErr = Boolean(e.error) || !e.harness;
      const effKey = (e.effort || 'fixed').toLowerCase();
      const effText = e.effort ? `${e.effort[0].toUpperCase() + e.effort.slice(1)} reasoning` : 'Fixed';
      const cls = formatClassifierCell(e);
      const cmdLine = formatCommandLine(e.command);
      const modelLabel = getModelLabel(e.harness, e.model);
      const laneName = getLaneDisplayName(e.lane, e.lane_name);
      const skippedCount = Array.isArray(e.skipped) ? e.skipped.length : 0;

      let laneSub = `<div class="lane-cell-flag" style="color:var(--text-3);">Primary</div>`;
      if (e.critical) {
        laneSub = `<div class="lane-cell-flag" style="color:var(--warn);">● Critical</div>`;
      } else if (e.forced_fallback) {
        laneSub = `<div class="lane-cell-flag" style="color:var(--danger);">↪ Forced</div>`;
      } else if (skippedCount > 0) {
        laneSub = `<div class="lane-cell-flag" style="color:var(--text-3);">↪ Fallback #${skippedCount + 1}</div>`;
      }

      const promptHtml = e.prompt
        ? `<div class="cell-prompt" title="${esc(e.prompt)}">${esc(e.prompt)}</div>`
        : `<div class="cell-prompt muted">${esc(e.explicit_lane ? `Explicit lane: ${e.explicit_lane}` : '(no prompt)')}</div>`;

      return `
        <tr class="audit-tr ${isSelected ? 'selected' : ''}" data-audit-id="${esc(e.id)}" tabindex="0" role="button" aria-selected="${isSelected}">
          <td>
            ${promptHtml}
            <div class="cell-cmd mono">${isErr ? `<span style="color:var(--danger);">${esc(e.error || 'blocked')}</span>` : esc(cmdLine)}</div>
          </td>
          <td>
            <div class="model-cell">
              ${harnessIconHtml(e.harness, isErr)}
              <div style="min-width:0;">
                <div class="model-name" style="${isErr ? 'color:var(--danger);' : ''}">${isErr ? esc(auditErrorLabel(e.error, false)) : esc(modelLabel)}</div>
                <div class="model-sub">
                  ${isErr
                    ? `<span>${esc(auditErrorSubtitle(e.error))}</span>`
                    : `<span class="effort-dot ${esc(effKey)}"></span><span>${esc(effText)}</span>`}
                </div>
              </div>
            </div>
          </td>
          <td>
            <div class="lane-cell-main" title="${esc(laneName)}">${esc(laneName)}</div>
            ${laneSub}
          </td>
          <td>
            <div class="cls-cell-main">
              <span class="cls-dot ${cls.dot}"></span>
              <span>${esc(cls.label)}</span>
            </div>
            <div class="cls-cell-sub" title="${esc(cls.sub)}">${esc(cls.sub)}</div>
          </td>
          <td class="col-decision">
            <div class="reason-cell" title="${esc(e.reason || e.error || '')}">${esc(e.reason || e.error || '—')}</div>
          </td>
          <td class="num">
            <div class="time-cell-main" title="${esc(formatFullTime(e.timestamp))}">${esc(formatRelativeTime(e.timestamp))}</div>
            <div class="time-cell-sub">${Number(e.duration_ms || 0)}ms</div>
          </td>
        </tr>
      `;
    }).join('');

    const colsHtml = hasInsp
      ? `<colgroup><col style="width:39%;" /><col style="width:23%;" /><col style="width:12%;" /><col style="width:16%;" /><col class="col-decision" style="width:0%;" /><col style="width:10%;" /></colgroup>`
      : `<colgroup><col style="width:31%;" /><col style="width:18%;" /><col style="width:10%;" /><col style="width:13%;" /><col class="col-decision" style="width:20%;" /><col style="width:8%;" /></colgroup>`;

    list.innerHTML = `
      <table class="audit-table">
        ${colsHtml}
        <thead>
          <tr>
            <th>Prompt / Command</th>
            <th>Model &amp; Reasoning</th>
            <th>Lane</th>
            <th>Classification</th>
            <th class="col-decision">Decision</th>
            <th>Time</th>
          </tr>
        </thead>
        <tbody>${rowsHtml}</tbody>
      </table>
    `;

    list.querySelectorAll('.audit-tr').forEach(tr => {
      const select = () => {
        const id = tr.dataset.auditId;
        state.audit.selectedId = state.audit.selectedId === id ? null : id;
        renderAuditLog();
      };
      tr.onclick = select;
      tr.onkeydown = e => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          select();
        }
      };
    });
  }

  function renderAll() {
    renderNavCounts();
    renderHarnesses();
    renderLanes();
    renderPolicy();
    renderClassifier();
    syncSimSliders();
    renderAuditFilters();
    renderAuditHeadActions();
    if (state.activeNav === 'audit' || state.audit.loaded) {
      renderAuditLog();
    }
  }

  /* ===================================================================
     GLOBAL EVENT WIRING
     =================================================================== */
  function wireEvents() {
    document.getElementById('mobileMenuBtn')?.addEventListener('click', () => {
      const sb = document.getElementById('appSidebar');
      setMobileNavOpen(!sb.classList.contains('open'));
    });
    document.getElementById('mobileCloseBtn')?.addEventListener('click', () => setMobileNavOpen(false));
    document.getElementById('navBackdrop')?.addEventListener('click', () => setMobileNavOpen(false));

    document.querySelectorAll('[data-nav]').forEach(btn => {
      btn.onclick = () => navigateTo(btn.dataset.nav);
    });

    document.querySelectorAll('[data-set-theme]').forEach(btn => {
      btn.onclick = () => applyTheme(btn.dataset.setTheme, true);
    });
    document.getElementById('mobileThemeBtn')?.addEventListener('click', () => {
      const cur = document.documentElement.getAttribute('data-theme') || 'light';
      applyTheme(cur === 'dark' ? 'light' : 'dark', true);
    });

    document.getElementById('saveBtn')?.addEventListener('click', saveConfig);
    document.getElementById('discardBtn')?.addEventListener('click', discardConfig);
    document.getElementById('refreshAllBtn')?.addEventListener('click', refreshAllHarnesses);

    // Progressive disclosure: Routing Lanes "Read how it works"
    const setDiagramOpen = open => {
      const panel = document.getElementById('lanesDiagramPanel');
      const btn = document.getElementById('toggleHowItWorks');
      const lbl = document.getElementById('toggleHowItWorksLabel');
      panel.classList.toggle('hidden', !open);
      btn.setAttribute('aria-expanded', String(open));
      lbl.textContent = open ? 'Hide how it works' : 'Read how it works';
    };
    document.getElementById('toggleHowItWorks')?.addEventListener('click', () => {
      setDiagramOpen(document.getElementById('lanesDiagramPanel').classList.contains('hidden'));
    });
    document.getElementById('closeHowItWorks')?.addEventListener('click', () => setDiagramOpen(false));

    // Progressive disclosure: Quota Policy "Read how pacing works"
    const setPolicyGuideOpen = open => {
      const panel = document.getElementById('policyGuidePanel');
      const btn = document.getElementById('togglePolicyGuide');
      const lbl = document.getElementById('togglePolicyGuideLabel');
      const footLbl = document.getElementById('openPolicyGuideFooterLabel');
      panel.classList.toggle('hidden', !open);
      btn.setAttribute('aria-expanded', String(open));
      lbl.textContent = open ? 'Hide how pacing works' : 'Read how pacing works';
      if (footLbl) footLbl.textContent = open ? 'Hide comparison' : 'Compare rules';
    };
    document.getElementById('togglePolicyGuide')?.addEventListener('click', () => {
      setPolicyGuideOpen(document.getElementById('policyGuidePanel').classList.contains('hidden'));
    });
    document.getElementById('closePolicyGuide')?.addEventListener('click', () => setPolicyGuideOpen(false));
    document.getElementById('openPolicyGuideFooter')?.addEventListener('click', () => {
      const opening = document.getElementById('policyGuidePanel').classList.contains('hidden');
      setPolicyGuideOpen(opening);
      if (opening) document.getElementById('policyGuidePanel').scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    });

    // Progressive disclosure: Classification "Read how classification works"
    const setClsGuideOpen = open => {
      const panel = document.getElementById('clsGuidePanel');
      const btn = document.getElementById('toggleClsGuide');
      const lbl = document.getElementById('toggleClsGuideLabel');
      const footLbl = document.getElementById('openClsGuideFooterLabel');
      panel.classList.toggle('hidden', !open);
      btn.setAttribute('aria-expanded', String(open));
      lbl.textContent = open ? 'Hide how classification works' : 'Read how classification works';
      if (footLbl) footLbl.textContent = open ? 'Hide comparison' : 'Compare modes';
    };
    document.getElementById('toggleClsGuide')?.addEventListener('click', () => {
      setClsGuideOpen(document.getElementById('clsGuidePanel').classList.contains('hidden'));
    });
    document.getElementById('closeClsGuide')?.addEventListener('click', () => setClsGuideOpen(false));
    document.getElementById('openClsGuideFooter')?.addEventListener('click', () => {
      const opening = document.getElementById('clsGuidePanel').classList.contains('hidden');
      setClsGuideOpen(opening);
      if (opening) document.getElementById('clsGuidePanel').scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    });

    // Simulator & Embedded Terminal
    const simPrompt = document.getElementById('simPrompt');
    if (simPrompt) {
      simPrompt.oninput = e => { state.sim.prompt = e.target.value; };
      simPrompt.onkeydown = e => {
        if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
          e.preventDefault();
          runInEmbeddedTerminal();
        }
      };
    }

    document.querySelectorAll('[data-sample]').forEach(b => {
      b.onclick = () => {
        state.sim.prompt = b.dataset.sample;
        if (simPrompt) simPrompt.value = state.sim.prompt;
        document.querySelectorAll('[data-sample]').forEach(x => x.classList.toggle('active', x === b));
      };
    });

    document.querySelectorAll('[data-scen]').forEach(b => {
      b.onclick = () => {
        const sc = SCENARIOS[b.dataset.scen];
        if (!sc) return;
        Object.keys(sc).forEach(k => { state.sim.pools[k] = { ...sc[k] }; });
        document.querySelectorAll('[data-scen]').forEach(x => x.classList.toggle('active', x === b));
        syncSimSliders();
      };
    });

    document.getElementById('simCritical')?.addEventListener('change', e => {
      state.sim.critical = e.target.checked;
    });
    document.getElementById('sClaude')?.addEventListener('input', e => {
      state.sim.pools['claude-main'].used = Number(e.target.value);
      syncSimSliders();
    });
    document.getElementById('sAgyG')?.addEventListener('input', e => {
      state.sim.pools['agy-gemini'].used = Number(e.target.value);
      syncSimSliders();
    });
    document.getElementById('sAgyC')?.addEventListener('input', e => {
      state.sim.pools['agy-claude'].used = Number(e.target.value);
      syncSimSliders();
    });
    document.getElementById('sCodex')?.addEventListener('input', e => {
      state.sim.pools['codex-main'].used = Number(e.target.value);
      syncSimSliders();
    });

    document.getElementById('runGoBtn')?.addEventListener('click', runInEmbeddedTerminal);
    document.getElementById('openTermQuickBtn')?.addEventListener('click', runInEmbeddedTerminal);
    document.getElementById('termRerunBtn')?.addEventListener('click', runInEmbeddedTerminal);
    document.getElementById('termCopyBtn')?.addEventListener('click', () => {
      if (state.sim.lastCmd) {
        navigator.clipboard?.writeText(state.sim.lastCmd).catch(() => {});
        showToast('Copied command to clipboard');
      }
    });
    document.getElementById('termClearBtn')?.addEventListener('click', () => {
      document.getElementById('termBody').innerHTML = `<div class="idle-cursor-line"><span class="t-prompt">➜</span> <span class="term-cursor"></span></div>`;
      const pill = document.getElementById('termStatusPill');
      pill.className = 'term-status-pill ok';
      pill.textContent = 'Cleared';
    });
    document.getElementById('termCloseBtn')?.addEventListener('click', () => {
      document.getElementById('termShell').classList.add('hidden');
      document.getElementById('termPlaceholder').classList.remove('hidden');
    });

    // Audit Log filters & keyboard navigation
    document.getElementById('auditSearch')?.addEventListener('input', e => {
      state.audit.filters.q = e.target.value;
      scheduleAuditFetch();
    });
    document.getElementById('auditLaneFilter')?.addEventListener('change', e => {
      state.audit.filters.lane = e.target.value;
      fetchAuditLog(false);
    });
    document.getElementById('auditHarnessFilter')?.addEventListener('change', e => {
      state.audit.filters.harness = e.target.value;
      fetchAuditLog(false);
    });

    document.addEventListener('keydown', e => {
      if (e.key === 'Escape') {
        const sb = document.getElementById('appSidebar');
        if (sb && sb.classList.contains('open')) {
          setMobileNavOpen(false);
        } else if (state.activeNav === 'audit' && state.audit.selectedId) {
          state.audit.selectedId = null;
          renderAuditLog();
        }
      }
    });

    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'hidden') {
        stopTelemetryPolling();
      } else {
        triggerForegroundTelemetryCheck();
        triggerForegroundAuditRefresh();
      }
    });

    window.addEventListener('focus', () => {
      triggerForegroundTelemetryCheck();
      triggerForegroundAuditRefresh();
    });

    window.addEventListener('pagehide', stopTelemetryPolling);
  }

  /* ===================================================================
     BOOTSTRAP
     =================================================================== */
  // ---- Self-update indicator (sidebar footer) -------------------------
  const UPDATE_POLL_INTERVAL_MS = 250;
  const UPDATE_POLL_TIMEOUT_MS = 30000;
  const RELEASE_TAG_BASE = 'https://github.com/crathgeb/model-buddy/releases/tag/';
  const updateState = { phase: 'idle', current: '', latest: '' };

  function isSemver(v) {
    return /^\d+\.\d+\.\d+$/.test(String(v || ''));
  }

  function renderVersionLabel(version) {
    const el = document.getElementById('sidebarVersion');
    if (!el) return;
    const v = String(version || '').replace(/^v/, '');
    if (!v) return;
    updateState.current = v;
    if (isSemver(v)) {
      el.textContent = `v${v}`;
      el.href = RELEASE_TAG_BASE + `v${v}`;
      el.title = `model-buddy v${v} release`;
    } else {
      el.textContent = v;
      el.removeAttribute('href');
    }
    el.classList.remove('hidden');
  }

  function setUpdateCard(phase, opts) {
    const card = document.getElementById('updateCard');
    if (!card) return;
    const o = opts || {};
    updateState.phase = phase;
    const title = document.getElementById('updateCardTitle');
    const msg = document.getElementById('updateCardMsg');
    const action = document.getElementById('updateActionBtn');
    const reload = document.getElementById('updateReloadBtn');
    const notes = document.getElementById('updateNotesLink');
    const latest = updateState.latest;

    card.classList.toggle('hidden', phase === 'idle');
    card.classList.toggle('error', phase === 'error');
    card.classList.toggle('ready', phase === 'ready');
    if (notes && o.releaseUrl) notes.href = o.releaseUrl;

    const busy = phase === 'updating' || phase === 'waiting';
    action.disabled = busy;
    action.classList.toggle('busy', busy);
    action.classList.toggle('hidden', phase === 'ready');
    reload.classList.toggle('hidden', phase !== 'ready');

    if (phase === 'available') {
      title.textContent = `v${latest} available`;
      action.textContent = 'Update & Restart';
    } else if (phase === 'updating') {
      title.textContent = `v${latest} available`;
      action.textContent = 'Updating…';
    } else if (phase === 'waiting') {
      title.textContent = `v${latest} available`;
      action.textContent = 'Waiting for restart…';
    } else if (phase === 'restart') {
      title.textContent = `v${latest} installed`;
      action.textContent = 'Restart';
    } else if (phase === 'ready') {
      title.textContent = `v${latest} ready`;
    } else if (phase === 'error') {
      title.textContent = `v${latest} available`;
      action.textContent = 'Retry';
    }
    if (o.message) {
      msg.textContent = o.message;
      msg.classList.remove('hidden');
    } else {
      msg.textContent = '';
      msg.classList.add('hidden');
    }
  }

  async function checkForUpdate() {
    try {
      const info = await apiFetch('/api/update');
      if (!info || info.update_available !== true || !isSemver(info.latest_version)) return;
      if (updateState.phase !== 'idle') return;
      updateState.latest = info.latest_version;
      setUpdateCard('available', { releaseUrl: info.release_url });
    } catch (_) {
      // Offline or lookup failure: show nothing extra.
    }
  }

  async function loadVersion() {
    try {
      const info = await apiFetch('/api/version');
      if (!info) return;
      renderVersionLabel(info.version);
      const phase = updateState.phase;
      if (info.restart_required === true && ['idle', 'available', 'restart'].includes(phase)) {
        updateState.latest = info.installed_version;
        setUpdateCard('restart', {
          message: `This server still runs v${updateState.current}, so it may show outdated data.`,
          releaseUrl: `${RELEASE_TAG_BASE}v${info.installed_version}`
        });
      } else if (phase === 'restart') {
        setUpdateCard('ready', { message: 'Reload when ready. Unsaved edits are kept until you do.' });
      }
    } catch (_) {
      // Version label is optional.
    }
  }

  async function waitForRestart(target) {
    const deadline = Date.now() + UPDATE_POLL_TIMEOUT_MS;
    while (Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, UPDATE_POLL_INTERVAL_MS));
      try {
        const info = await apiFetch('/api/version');
        if (info && String(info.version).replace(/^v/, '') === target) return true;
      } catch (_) {
        // Server is restarting; keep polling.
      }
    }
    return false;
  }

  async function startUpdate() {
    if (updateState.phase === 'updating' || updateState.phase === 'waiting') return;
    const target = updateState.latest;
    setUpdateCard('updating');
    try {
      const res = await apiFetch('/api/update', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ version: target })
      });
      if (res && res.status === 'up_to_date') {
        setUpdateCard('ready', { message: 'Already running this version.' });
        return;
      }
    } catch (err) {
      setUpdateCard('error', { message: err.message || 'Update failed.' });
      return;
    }
    setUpdateCard('waiting');
    const ok = await waitForRestart(target);
    if (ok) {
      setUpdateCard('ready', { message: 'Reload when ready. Unsaved edits are kept until you do.' });
      loadVersion();
    } else {
      setUpdateCard('error', { message: 'Timed out waiting for restart. Restart model-buddy manually, then reload.' });
    }
  }

  function wireUpdateCard() {
    const action = document.getElementById('updateActionBtn');
    const reload = document.getElementById('updateReloadBtn');
    if (action) action.addEventListener('click', startUpdate);
    if (reload) reload.addEventListener('click', () => window.location.reload());
    // The binary may be upgraded while this tab stays open.
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') loadVersion();
    });
  }

  async function init() {
    initTheme();
    wireEvents();
    wireUpdateCard();
    loadVersion().then(checkForUpdate);
    renderHarnesses();

    try {
      const [cfgData, hData, qData, sysOneData, auditData] = await Promise.all([
        apiFetch('/api/config'),
        apiFetch('/api/harnesses'),
        apiFetch('/api/quota'),
        apiFetch('/api/system-one'),
        apiFetch('/api/audit?limit=1').catch(() => null)
      ]);

      state.config = cfgData.config;
      state.configPath = cfgData.config_path || state.configPath;
      state.savedConfigJson = JSON.stringify(state.config);
      state.savedYaml = cfgData.yaml || '';
      setStarterLanes(cfgData.starter_lanes);
      state.harnesses = Array.isArray(hData.harnesses) ? hData.harnesses : [];
      state.quotaPools = Array.isArray(qData.pools) ? qData.pools : [];
      state.inflightCount = Number(qData.inflight_count || 0);
      applySystemOneStatus(sysOneData, true);

      if (auditData) {
        state.audit.total = Number(auditData.total || 0);
        state.audit.summary = auditData.summary || state.audit.summary;
      }

      if (state.config && Array.isArray(state.config.lanes) && state.config.lanes.length > 0) {
        state.selectedLaneId = state.config.lanes[0].id;
      }

      state.loaded = true;
      syncDirty();
      renderAll();
      syncTelemetryPolling();
    } catch (err) {
      showToast(`Failed to load UI state: ${err.message}`, true);
    }
  }

  init();
})();
