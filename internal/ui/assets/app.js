(() => {
  'use strict';

  const STEPS = ['Harnesses', 'Routing Lanes', 'Quota Policy', 'Decision Making', 'Try It Out', 'Audit Log'];

  // Consistent 1.75px-stroke inline SVG icon library (zero Unicode icon glyphs)
  const SVG_ATTR = 'class="icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"';
  const ICONS = {
    refresh: `<svg width="13" height="13" ${SVG_ATTR}><path d="M13.2 8a5.2 5.2 0 1 1-1.4-3.55"/><path d="M13.2 2.8v2.6h-2.6"/></svg>`,
    grip: `<svg width="14" height="14" ${SVG_ATTR}><circle cx="5.75" cy="4" r="0.75" fill="currentColor" stroke="none"/><circle cx="10.25" cy="4" r="0.75" fill="currentColor" stroke="none"/><circle cx="5.75" cy="8" r="0.75" fill="currentColor" stroke="none"/><circle cx="10.25" cy="8" r="0.75" fill="currentColor" stroke="none"/><circle cx="5.75" cy="12" r="0.75" fill="currentColor" stroke="none"/><circle cx="10.25" cy="12" r="0.75" fill="currentColor" stroke="none"/></svg>`,
    x: `<svg width="12" height="12" ${SVG_ATTR}><path d="M4 4l8 8M12 4l-8 8"/></svg>`,
    plus: `<svg width="13" height="13" ${SVG_ATTR}><path d="M8 3.2v9.6M3.2 8h9.6"/></svg>`,
    arrowLeft: `<svg width="14" height="14" ${SVG_ATTR}><path d="M12.5 8H3.5M7 4.5L3.5 8 7 11.5"/></svg>`,
    arrowRight: `<svg width="14" height="14" ${SVG_ATTR}><path d="M3.5 8h9M9 4.5L12.5 8 9 11.5"/></svg>`,
    check: `<svg width="14" height="14" ${SVG_ATTR}><path d="M3 8.5L6.5 12L13 4.5"/></svg>`,
    alert: `<svg width="14" height="14" ${SVG_ATTR}><path d="M8 2.2L14 13H2L8 2.2Z"/><path d="M8 6.4v3.2"/><circle cx="8" cy="11.2" r="0.6" fill="currentColor" stroke="none"/></svg>`,
    chevronUp: `<svg width="13" height="13" ${SVG_ATTR}><path d="M4 10l4-4 4 4"/></svg>`,
    chevronDown: `<svg width="13" height="13" ${SVG_ATTR}><path d="M4 6l4 4 4-4"/></svg>`,
    terminal: `<svg width="13" height="13" ${SVG_ATTR}><path d="M3 5l3.5 3L3 11"/><path d="M8.5 11H13"/></svg>`,
    trash: `<svg width="13" height="13" ${SVG_ATTR}><path d="M2.8 4.2h10.4"/><path d="M6 4.2V2.8h4v1.4"/><path d="M4.3 4.2l.6 9h6.2l.6-9"/></svg>`,
    list: `<svg width="15" height="15" ${SVG_ATTR}><path d="M3 4.2h10M3 8h10M3 11.8h6.5"/></svg>`
  };

  // System One catalog fallback metadata (live status fetched from /api/system-one)
  const SYSTEM_ONE_MODELS = [
    {
      id: 'kev',
      name: 'Kev (Qwen3.5 System One)',
      badge: 'Recommended',
      badgeCls: 'ok',
      runtime: 'jaredpalmer/kev · Local Qwen3.5 (uv / MLX)',
      size: '~1.6 GB',
      latency: '~180ms · $0',
      endpoint: 'http://127.0.0.1:8009/v1/systemone'
    },
    {
      id: 'openjev',
      name: 'OpenJev',
      badge: 'Open weights',
      badgeCls: 'muted',
      runtime: 'ejhshen/OpenJev · CUDA Python (Qwen3.5-4B)',
      size: '~8 GB',
      latency: '~110ms · $0',
      endpoint: 'http://127.0.0.1:8788/v1/systemone'
    },
    {
      id: 'jev-api',
      name: 'Hosted Jev API (TypeSafe AI)',
      badge: 'No download',
      badgeCls: 'pool3',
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
      'agy-claude':  { used: 25, daysLeft: 4.0, burst5h: 10 }
    },
    hot: {
      'claude-main': { used: 80, daysLeft: 3.5, burst5h: 30 },
      'agy-gemini':  { used: 30, daysLeft: 3.5, burst5h: 20 },
      'agy-claude':  { used: 45, daysLeft: 3.5, burst5h: 15 }
    },
    resetting: {
      'claude-main': { used: 80, daysLeft: 0.3, burst5h: 25 },
      'agy-gemini':  { used: 30, daysLeft: 3.5, burst5h: 20 },
      'agy-claude':  { used: 45, daysLeft: 3.5, burst5h: 15 }
    },
    burst: {
      'claude-main': { used: 40, daysLeft: 4.5, burst5h: 92 },
      'agy-gemini':  { used: 30, daysLeft: 4.5, burst5h: 15 },
      'agy-claude':  { used: 40, daysLeft: 4.5, burst5h: 10 }
    }
  };

  const state = {
    step: 0,
    dirty: false,
    saving: false,
    loaded: false,
    addingLane: false,
    selectedLaneId: 'hard',
    configPath: '~/.config/model-buddy/config.yaml',
    savedYaml: '',
    config: null,
    harnesses: [],
    refreshingHarnesses: new Set(),
    setupBusyHarnesses: new Set(),
    systemOne: { active: '', models: [] },
    sysOneBusy: new Map(),
    quotaPools: [],
    inflightCount: 0,
    sim: {
      prompt: 'Debug race condition in OAuth token refresh and redesign architecture',
      critical: false,
      pools: {
        'claude-main': { used: 80, daysLeft: 3.5, burst5h: 30 },
        'agy-gemini':  { used: 30, daysLeft: 3.5, burst5h: 20 },
        'agy-claude':  { used: 45, daysLeft: 3.5, burst5h: 15 }
      },
      loading: false,
      result: null,
      error: null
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
  let toastTimer = null;
  let simTimer = null;
  let simSeq = 0;
  let auditSearchTimer = null;
  let auditSeq = 0;
  let lastAuditForegroundCheckAt = 0;

  const TELEMETRY_POLL_INTERVAL_MS = 3000;
  let telemetryPollTimer = null;
  let telemetryPollInFlight = false;
  let telemetrySyncEpoch = 0;
  let lastForegroundCheckAt = 0;

  function escHtml(str) {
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

  function markDirty() {
    state.dirty = true;
    document.getElementById('dirtyIndicator').classList.add('show');
  }

  function clearDirty() {
    state.dirty = false;
    document.getElementById('dirtyIndicator').classList.remove('show');
  }

  function showToast(msg, isError) {
    const t = document.getElementById('toast');
    t.classList.toggle('error', Boolean(isError));
    const iconSpan = isError
      ? `<span class="toast-danger">${ICONS.alert}</span>`
      : `<span class="toast-accent">${ICONS.check}</span>`;
    t.innerHTML = `${iconSpan}<span>${escHtml(msg)}</span>`;
    t.classList.add('show');
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.remove('show'), isError ? 6000 : 2400);
  }

  function getHarnessById(id) {
    return state.harnesses.find(h => h.id === id) || null;
  }

  function getHarnessDisplayName(id) {
    const h = getHarnessById(id);
    return h ? h.name : id;
  }

  function harnessSwatchClass(id) {
    if (id === 'claude-code') return 'claude';
    if (id === 'antigravity') return 'agy';
    return 'pool3';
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

  function formatLastSynced(iso) {
    if (!iso) return 'not synced';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }

  function isHarnessEnabled(id) {
    if (!state.config || !state.config.harnesses) return false;
    const hc = state.config.harnesses[id];
    return Boolean(hc && hc.enabled);
  }

  function setHarnessEnabled(id, enabled) {
    if (!state.config.harnesses) state.config.harnesses = {};
    const existing = state.config.harnesses[id] || { enabled: false, extra_models: [] };
    state.config.harnesses[id] = {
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
    return m && m.label ? m.label : modelId;
  }

  function getDefaultFallbackForNewLane() {
    const fallbacks = [];
    const cc = getHarnessById('claude-code');
    const agy = getHarnessById('antigravity');

    if (cc && cc.models && cc.models.length) {
      const m = cc.models.find(x => x.id === 'sonnet') || cc.models[0];
      const eff = m.efforts && m.efforts.includes('medium')
        ? 'medium'
        : (m.efforts && m.efforts[0]) || '';
      fallbacks.push({ harness: cc.id, model: m.id, effort: eff });
    }
    if (agy && agy.models && agy.models.length) {
      const m = agy.models.find(x => x.id === 'gemini-4-carbon') || agy.models[0];
      const eff = m.efforts && m.efforts.includes('medium')
        ? 'medium'
        : (m.efforts && m.efforts[0]) || '';
      fallbacks.push({ harness: agy.id, model: m.id, effort: eff });
    }
    if (fallbacks.length === 0) {
      fallbacks.push({ harness: 'claude-code', model: 'sonnet', effort: 'medium' });
    }
    return fallbacks;
  }

  function getDefaultSingleFallback() {
    const preferred = state.harnesses.find(h => isHarnessEnabled(h.id) && h.models && h.models.length)
      || state.harnesses.find(h => h.models && h.models.length);
    if (preferred) {
      const m = preferred.models[0];
      const eff = m.efforts && m.efforts.length
        ? m.efforts[Math.min(1, m.efforts.length - 1)]
        : '';
      return { harness: preferred.id, model: m.id, effort: eff };
    }
    return { harness: 'antigravity', model: 'gemini-4-carbon', effort: 'medium' };
  }

  // --- Simulation API ---
  function scheduleSimulate(immediate) {
    if (!state.config) return;
    if (simTimer) {
      clearTimeout(simTimer);
      simTimer = null;
    }
    if (immediate) {
      runSimulate();
      return;
    }
    simTimer = setTimeout(() => {
      simTimer = null;
      runSimulate();
    }, 65);
  }

  async function runSimulate() {
    if (!state.config) return;
    const seq = ++simSeq;
    state.sim.loading = true;

    const pC = state.sim.pools['claude-main'];
    const pAG = state.sim.pools['agy-gemini'];
    const pAC = state.sim.pools['agy-claude'];

    const payload = {
      prompt: state.sim.prompt,
      critical: state.sim.critical,
      policy: state.config.quota_policy,
      classifier: state.config.classifier.mode,
      default_lane: state.config.default_lane,
      llm: state.config.classifier.llm,
      system_one: state.config.classifier.system_one,
      lanes: state.config.lanes,
      enabled: getEnabledMap(),
      pools: {
        'claude-main': { used: pC.used, days_left: pC.daysLeft, burst_5h: pC.burst5h },
        'agy-gemini':  { used: pAG.used, days_left: pAG.daysLeft, burst_5h: pAG.burst5h },
        'agy-claude':  { used: pAC.used, days_left: pAC.daysLeft, burst_5h: pAC.burst5h }
      }
    };

    try {
      const data = await apiFetch('/api/simulate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      if (seq !== simSeq) return;
      state.sim.loading = false;
      state.sim.result = data;
      state.sim.error = null;
      renderTryItOut();
    } catch (err) {
      if (seq !== simSeq) return;
      state.sim.loading = false;
      state.sim.error = err.message || 'Simulation failed';
      renderTryItOut();
    }
  }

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
        weekly_reset_at: p.weekly_reset_at || '',
        burst_5h_reset_at: p.burst_5h_reset_at || '',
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
    if (state.setupBusyHarnesses.size > 0 || state.refreshingHarnesses.size > 0) return;

    telemetryPollInFlight = true;
    const epoch = telemetrySyncEpoch;

    try {
      const [hData, qData] = await Promise.all([
        apiFetch('/api/harnesses'),
        apiFetch('/api/quota')
      ]);

      if (epoch !== telemetrySyncEpoch) return;
      if (state.setupBusyHarnesses.size > 0 || state.refreshingHarnesses.size > 0) return;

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
      // Background polling fails silently; retry on next tick or foreground check.
    } finally {
      telemetryPollInFlight = false;
      syncTelemetryPolling();
    }
  }

  function triggerForegroundTelemetryCheck() {
    if (!state.loaded || document.visibilityState === 'hidden') return;
    syncTelemetryPolling();
    if (state.step !== 0 && !hasAnyHarnessAwaitingTelemetry()) return;
    const now = Date.now();
    if (now - lastForegroundCheckAt < 400) return;
    lastForegroundCheckAt = now;
    pollLiveTelemetry();
  }

  async function refreshHarness(harnessId) {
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
      if (idx >= 0) {
        state.harnesses[idx] = updated;
      } else {
        state.harnesses.push(updated);
      }

      // Sync live quota summary alongside the harness refresh.
      try {
        const qData = await apiFetch('/api/quota');
        state.quotaPools = Array.isArray(qData.pools) ? qData.pools : [];
        state.inflightCount = Number(qData.inflight_count || 0);
      } catch (_) {}

      showToast(`Refreshed live models & quota for ${updated.name}`);
      renderAll();
      scheduleSimulate(true);
    } catch (err) {
      showToast(`Refresh failed: ${err.message}`, true);
    } finally {
      state.refreshingHarnesses.delete(harnessId);
      renderHarnesses();
      syncTelemetryPolling();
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
        if (idx >= 0) {
          state.harnesses[idx] = data.harness;
        } else {
          state.harnesses.push(data.harness);
        }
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
        const suffix = notes.length ? ` (${notes.join(', ')})` : '';
        msg = `${name} telemetry shim installed${suffix}`;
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
        if (idx >= 0) {
          state.harnesses[idx] = data.harness;
        } else {
          state.harnesses.push(data.harness);
        }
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

  function sysOneBadgeClass(id) {
    switch (id) {
      case 'kev': return 'ok';
      case 'jev-api': return 'pool3';
      default: return 'muted';
    }
  }

  function applySystemOneStatus(data) {
    if (!data || !Array.isArray(data.models)) return;
    state.systemOne = {
      active: data.active || '',
      models: data.models
    };
    if (state.config && state.config.classifier) {
      const prev = state.config.classifier.system_one || {};
      const activeObj = data.models.find(m => m.id === data.active) || null;
      state.config.classifier.system_one = {
        ...prev,
        active_model: data.active || '',
        endpoint: activeObj && activeObj.endpoint ? activeObj.endpoint : (data.active ? (prev.endpoint || '') : ''),
        api_key_env: activeObj && activeObj.api_key_env ? activeObj.api_key_env : (prev.api_key_env || 'TYPESAFE_API_KEY')
      };
    }
  }

  async function refreshSystemOneStatus() {
    try {
      const data = await apiFetch('/api/system-one');
      applySystemOneStatus(data);
      renderDecisionPage();
    } catch (_) {}
  }

  async function installSystemOneModel(id, opts) {
    if (state.sysOneBusy.has(id)) return;
    state.sysOneBusy.set(id, id === 'jev-api' ? 'configuring' : 'installing');
    renderDecisionPage();
    try {
      const payload = opts || {};
      const data = await apiFetch(`/api/system-one/${encodeURIComponent(id)}/install`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      applySystemOneStatus(data);
      const modelObj = (data.models || []).find(m => m.id === id);
      const label = modelObj ? modelObj.name : id;
      if (id === 'jev-api' && modelObj && !modelObj.healthy) {
        const keyEnv = modelObj.api_key_env || 'TYPESAFE_API_KEY';
        showToast(`${label} configured (export ${keyEnv} to enable)`);
      } else {
        showToast(`${label} installed and running`);
      }
      renderDecisionPage();
      scheduleSimulate(true);
    } catch (err) {
      showToast(`System One install failed: ${err.message}`, true);
    } finally {
      state.sysOneBusy.delete(id);
      renderDecisionPage();
    }
  }

  async function startSystemOneModel(id, activate) {
    if (state.sysOneBusy.has(id)) return;
    state.sysOneBusy.set(id, 'starting');
    renderDecisionPage();
    try {
      const data = await apiFetch(`/api/system-one/${encodeURIComponent(id)}/start`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ activate: Boolean(activate) })
      });
      applySystemOneStatus(data);
      const modelObj = (data.models || []).find(m => m.id === id);
      const label = modelObj ? modelObj.name : id;
      showToast(activate ? `${label} is now active` : `${label} started`);
      renderDecisionPage();
      scheduleSimulate(true);
    } catch (err) {
      showToast(`System One start failed: ${err.message}`, true);
    } finally {
      state.sysOneBusy.delete(id);
      renderDecisionPage();
    }
  }

  async function removeSystemOneModel(id) {
    if (state.sysOneBusy.has(id)) return;
    state.sysOneBusy.set(id, 'removing');
    renderDecisionPage();
    try {
      const data = await apiFetch(`/api/system-one/${encodeURIComponent(id)}`, {
        method: 'DELETE'
      });
      applySystemOneStatus(data);
      const modelObj = (data.models || []).find(m => m.id === id);
      showToast(`Removed ${modelObj ? modelObj.name : id}`);
      renderDecisionPage();
      scheduleSimulate(true);
    } catch (err) {
      showToast(`System One remove failed: ${err.message}`, true);
    } finally {
      state.sysOneBusy.delete(id);
      renderDecisionPage();
    }
  }

  async function triggerSave() {
    if (!state.config || state.saving) return;
    const saveBtn = document.getElementById('saveBtn');
    state.saving = true;
    saveBtn.disabled = true;

    try {
      const data = await apiFetch('/api/config', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(state.config)
      });
      state.config = data.config;
      state.savedYaml = data.yaml || '';
      clearDirty();
      renderAll();
      scheduleSimulate(true);
      showToast(`Configuration saved to ${state.configPath}`);
    } catch (err) {
      showToast(`Save failed: ${err.message}`, true);
    } finally {
      state.saving = false;
      saveBtn.disabled = false;
    }
  }

  // --- Renderers ---
  function renderNavigation() {
    document.querySelectorAll('.step-tab').forEach(btn => {
      const isActive = Number(btn.dataset.step) === state.step;
      btn.classList.toggle('active', isActive);
      if (isActive) btn.setAttribute('aria-current', 'step');
      else btn.removeAttribute('aria-current');
    });
    document.querySelectorAll('.wizard-page').forEach(pg => {
      pg.classList.toggle('hidden', Number(pg.dataset.page) !== state.step);
    });

    const prevBtn = document.getElementById('prevBtn');
    prevBtn.disabled = state.step === 0;
    prevBtn.innerHTML = `${ICONS.arrowLeft}<span>Back</span>`;

    document.getElementById('stepCounter').textContent =
      `Step 0${state.step + 1} of 0${STEPS.length}`;

    const nextBtn = document.getElementById('nextBtn');
    if (state.step === STEPS.length - 1) {
      nextBtn.innerHTML = `<span>Save &amp; Finish</span>${ICONS.check}`;
    } else {
      nextBtn.innerHTML = `<span>Next: ${escHtml(STEPS[state.step + 1])}</span>${ICONS.arrowRight}`;
    }
  }

  function renderHarnesses() {
    const grid = document.getElementById('harnessGrid');
    if (!state.loaded) {
      grid.innerHTML = `<div class="panel" style="padding:18px; color:var(--muted);">Loading harnesses...</div>`;
      return;
    }
    grid.innerHTML = '';

    state.harnesses.forEach(h => {
      const enabled = isHarnessEnabled(h.id);
      const isRefreshing = state.refreshingHarnesses.has(h.id);
      const isSetupBusy = state.setupBusyHarnesses.has(h.id);
      const setup = h.setup && h.setup.supported ? h.setup : null;
      const card = document.createElement('section');
      card.className = 'harness-panel' + (enabled ? '' : ' off');
      card.setAttribute('aria-label', `${h.name} harness configuration`);

      const pools = Array.isArray(h.pools) ? h.pools : [];
      const poolsHtml = pools.map(p => {
        const noTelemetry = p.source === 'none';
        const usedPct = Math.round(Number(p.effective_weekly_pct || 0));
        const burstPct = Math.round(Number(p.effective_burst_5h_pct || 0));
        const daysLeft = Number(p.days_left ?? 7.0);
        const elapsedPct = Math.round(Number(p.elapsed_frac || 0.08) * 100);
        const pillCls = poolLevelPillClass(p);
        const pillText = noTelemetry ? 'No telemetry' : (p.stale ? `${p.label} · stale` : p.label);
        const color = poolColorVar(h.id, p.pool_id);
        const leftMeta = noTelemetry
          ? '0% used · telemetry not yet recorded'
          : `${usedPct}% used · resets in ${daysLeft.toFixed(1)}d`;
        const rightMeta = p.inflight_count > 0
          ? `5h burst: ${burstPct}% · ${p.inflight_count} in-flight`
          : `5h burst: ${burstPct}%`;

        return `
          <div class="pool-band">
            <div class="quota-row">
              <span class="quota-pool-name">${escHtml(p.pool_label || p.pool_id)}</span>
              <span class="pill ${pillCls}">${escHtml(pillText)}</span>
            </div>
            <div class="meter" role="meter" aria-label="${escHtml(p.pool_label || p.pool_id)} weekly quota usage" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${usedPct}">
              <div class="meter-fill" style="width:${usedPct}%; background:${color};"></div>
              <div class="meter-tick" style="left:${elapsedPct}%;" title="Elapsed time in 7d window"></div>
            </div>
            <div class="quota-row quota-meta">
              <span>${escHtml(leftMeta)}</span>
              <span>${escHtml(rightMeta)}</span>
            </div>
          </div>
        `;
      }).join('');

      const warnings = Array.isArray(h.warnings) ? h.warnings : [];
      let warningsHtml = '';
      let setupBandHtml = '';

      if (setup && !setup.installed) {
        const installLabel = isSetupBusy ? 'Setting up...' : (setup.action_label || 'Set up telemetry');
        const installBtnHtml = `<button type="button" class="btn-accent-outline harness-setup-btn" data-setup-install="${escHtml(h.id)}" ${isSetupBusy ? 'disabled' : ''} title="${escHtml(setup.description || 'Set up telemetry shim')}" aria-label="Set up telemetry for ${escHtml(h.name)}">${ICONS.terminal}<span>${escHtml(installLabel)}</span></button>`;
        if (warnings.length) {
          warningsHtml = `
            <div class="harness-warnings has-action">
              <div class="harness-warnings-list">
                ${warnings.map(w => `<div class="harness-warning-line">${escHtml(w)}</div>`).join('')}
              </div>
              ${installBtnHtml}
            </div>
          `;
        } else {
          setupBandHtml = `
            <div class="harness-setup-band">
              <span class="harness-setup-note">Telemetry shim not installed</span>
              ${installBtnHtml}
            </div>
          `;
        }
      } else {
        if (warnings.length) {
          warningsHtml = `<div class="harness-warnings">${warnings.map(w => `<div class="harness-warning-line">${escHtml(w)}</div>`).join('')}</div>`;
        }
        if (setup && setup.installed) {
          const uninstallLabel = isSetupBusy ? 'Uninstalling...' : (setup.action_label || 'Uninstall shim');
          const awaitingTelemetry = isHarnessAwaitingTelemetry(h);
          const listeningHtml = awaitingTelemetry
            ? `<span class="harness-setup-listening" aria-live="polite"><span class="listening-dot" aria-hidden="true"></span><span>Listening for live telemetry...</span></span>`
            : '';
          setupBandHtml = `
            <div class="harness-setup-band">
              <div class="harness-setup-status">
                <span class="pill ok">${ICONS.check}<span>Telemetry shim installed</span></span>
                ${listeningHtml}
              </div>
              <button type="button" class="btn-secondary harness-setup-btn" data-setup-uninstall="${escHtml(h.id)}" ${isSetupBusy ? 'disabled' : ''} title="${escHtml(setup.description || 'Uninstall telemetry shim')}" aria-label="Uninstall telemetry shim for ${escHtml(h.name)}">${ICONS.x}<span>${escHtml(uninstallLabel)}</span></button>
            </div>
          `;
        }
      }

      const models = Array.isArray(h.models) ? h.models : [];
      const modelsHtml = models.length
        ? models.map(m => `
            <div class="model-row">
              <span class="model-label">${escHtml(m.label || m.id)}</span>
              <span class="effort-list">${m.efforts && m.efforts.length ? escHtml(m.efforts.join(' · ')) : 'fixed'}</span>
            </div>
          `).join('')
        : `<div class="model-empty">No models discovered yet. Click Refresh to query <code>${escHtml(h.discovery_cmd)}</code>.</div>`;

      const lastSyncedText = h.last_synced
        ? `last synced ${formatLastSynced(h.last_synced)}`
        : 'not synced yet';
      const refreshTitle = isRefreshing
        ? `Refreshing models & quota for ${h.name}...`
        : `Refresh models & quota (${lastSyncedText})`;
      const refreshAriaLabel = isRefreshing
        ? `Refreshing models and quota for ${h.name}`
        : `Refresh models and quota for ${h.name}`;

      card.innerHTML = `
        <div class="harness-head">
          <div class="harness-ident">
            <span class="swatch ${harnessSwatchClass(h.id)}" aria-hidden="true"></span>
            <div>
              <div class="harness-title">${escHtml(h.name)}</div>
              <div class="harness-source">${escHtml(h.source_label)}</div>
            </div>
          </div>
          <div class="harness-head-actions">
            <button type="button" class="harness-refresh-btn${isRefreshing ? ' is-refreshing' : ''}" data-refresh="${escHtml(h.id)}" ${isRefreshing ? 'disabled' : ''} aria-label="${escHtml(refreshAriaLabel)}" title="${escHtml(refreshTitle)}">${ICONS.refresh}</button>
            <label class="switch" title="Enable or disable ${escHtml(h.name)}">
              <input type="checkbox" data-htoggle="${escHtml(h.id)}" ${enabled ? 'checked' : ''} aria-label="Enable ${escHtml(h.name)}" />
              <span class="slider-toggle"></span>
            </label>
          </div>
        </div>
        ${poolsHtml}
        ${warningsHtml}
        ${setupBandHtml}
        <div class="discovered-band">
          <div class="model-list">${modelsHtml}</div>
        </div>
      `;
      grid.appendChild(card);
    });

    grid.querySelectorAll('[data-htoggle]').forEach(inp => {
      inp.onchange = () => {
        setHarnessEnabled(inp.dataset.htoggle, inp.checked);
        markDirty();
        renderAll();
        scheduleSimulate(true);
      };
    });

    grid.querySelectorAll('[data-refresh]').forEach(btn => {
      btn.onclick = () => {
        refreshHarness(btn.dataset.refresh);
      };
    });

    grid.querySelectorAll('[data-setup-install]').forEach(btn => {
      btn.onclick = () => {
        setupHarnessTelemetry(btn.dataset.setupInstall);
      };
    });

    grid.querySelectorAll('[data-setup-uninstall]').forEach(btn => {
      btn.onclick = () => {
        uninstallHarnessTelemetry(btn.dataset.setupUninstall);
      };
    });
  }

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
      default: false,
      reserve_ttl: '10m',
      tags: [id],
      fallbacks: getDefaultFallbackForNewLane()
    });
    state.addingLane = false;
    state.selectedLaneId = id;
    markDirty();
    renderAll();
    scheduleSimulate(true);
  }

  function renderLanes() {
    const master = document.getElementById('laneMaster');
    const detail = document.getElementById('laneDetail');
    if (!state.config || !Array.isArray(state.config.lanes) || state.config.lanes.length === 0) {
      master.innerHTML = '';
      detail.innerHTML = '';
      return;
    }

    const lanes = state.config.lanes;
    if (!lanes.find(l => l.id === state.selectedLaneId)) {
      state.selectedLaneId = lanes[0].id;
    }

    const masterItemsHtml = lanes.map(l => {
      const isActive = l.id === state.selectedLaneId;
      const tags = Array.isArray(l.tags) ? l.tags : [];
      const fbs = Array.isArray(l.fallbacks) ? l.fallbacks : [];
      return `
      <button type="button" class="master-item ${isActive ? 'active' : ''}" data-selectlane="${escHtml(l.id)}" aria-current="${isActive ? 'true' : 'false'}">
        <div class="master-name">
          <span>${escHtml(l.name)}</span>
          ${isActive ? '<span class="master-active-dot" aria-hidden="true"></span>' : ''}
        </div>
        <div class="master-meta">${tags.length} tag${tags.length === 1 ? '' : 's'} · ${fbs.length} fallback${fbs.length === 1 ? '' : 's'}</div>
      </button>
    `;
    }).join('');

    const addLaneAreaHtml = state.addingLane
      ? `
        <form class="inline-add-lane" id="inlineAddLaneForm">
          <input type="text" id="newLaneNameInput" placeholder="e.g. Frontend, Migrations..." aria-label="New custom lane name" autocomplete="off" />
          <div class="inline-add-actions">
            <button type="submit" class="btn-accent-outline" id="confirmAddLaneBtn">${ICONS.check}<span>Add</span></button>
            <button type="button" class="btn-secondary" id="cancelAddLaneBtn">${ICONS.x}<span>Cancel</span></button>
          </div>
        </form>
      `
      : `<button type="button" class="btn-ghost-dashed" id="addLaneBtn">${ICONS.plus}<span>Add Custom Lane</span></button>`;

    master.innerHTML = `
      <div class="master-head">Lanes (<span class="tabular">${lanes.length}</span>)</div>
      <div class="master-list">${masterItemsHtml}</div>
      <div class="master-footer">${addLaneAreaHtml}</div>
    `;

    master.querySelectorAll('[data-selectlane]').forEach(btn => {
      btn.onclick = () => {
        state.selectedLaneId = btn.dataset.selectlane;
        renderLanes();
      };
    });

    if (state.addingLane) {
      const form = document.getElementById('inlineAddLaneForm');
      const inp = document.getElementById('newLaneNameInput');
      const cancelBtn = document.getElementById('cancelAddLaneBtn');
      setTimeout(() => inp && inp.focus(), 0);
      form.onsubmit = e => {
        e.preventDefault();
        commitNewLane(inp.value);
      };
      inp.onkeydown = e => {
        if (e.key === 'Escape') {
          e.preventDefault();
          state.addingLane = false;
          renderLanes();
          setTimeout(() => {
            const addBtn = document.getElementById('addLaneBtn');
            if (addBtn) addBtn.focus();
          }, 0);
        }
      };
      cancelBtn.onclick = () => {
        state.addingLane = false;
        renderLanes();
        setTimeout(() => {
          const addBtn = document.getElementById('addLaneBtn');
          if (addBtn) addBtn.focus();
        }, 0);
      };
    } else {
      document.getElementById('addLaneBtn').onclick = () => {
        state.addingLane = true;
        renderLanes();
      };
    }

    // Detail Pane for selected lane
    const lane = lanes.find(l => l.id === state.selectedLaneId);
    if (!Array.isArray(lane.tags)) lane.tags = [];
    if (!Array.isArray(lane.fallbacks)) lane.fallbacks = [];

    const isCustom = !lane.default && lanes.length > 1;

    const tagsHtml = lane.tags.map((t, ti) =>
      `<span class="tag-chip"><span>${escHtml(t)}</span><button type="button" title="Remove tag ${escHtml(t)}" aria-label="Remove tag ${escHtml(t)}" data-rmtag="${ti}">${ICONS.x}</button></span>`
    ).join('');

    // Build available harnesses list (registered harnesses + any referenced in fallbacks).
    const knownHarnesses = state.harnesses.slice();
    lane.fallbacks.forEach(fb => {
      if (!knownHarnesses.some(h => h.id === fb.harness)) {
        knownHarnesses.push({ id: fb.harness, name: fb.harness, models: [] });
      }
    });

    const fbRowsHtml = lane.fallbacks.map((fb, idx) => {
      const ord = idx === 0 ? '1st' : idx === 1 ? '2nd' : idx === 2 ? '3rd' : (idx + 1) + 'th';
      const harnessOpts = knownHarnesses.map(h =>
        `<option value="${escHtml(h.id)}" ${h.id === fb.harness ? 'selected' : ''}>${escHtml(h.name)}</option>`
      ).join('');

      const hObj = knownHarnesses.find(h => h.id === fb.harness) || { id: fb.harness, models: [] };
      const catalogModels = Array.isArray(hObj.models) ? hObj.models : [];
      const hasCurrentModel = catalogModels.some(m => m.id === fb.model);
      const modelOptionsList = catalogModels.slice();
      if (!hasCurrentModel && fb.model) {
        modelOptionsList.unshift({
          id: fb.model,
          label: `${fb.model} (configured)`,
          efforts: fb.effort ? [fb.effort] : []
        });
      }

      const modelOpts = modelOptionsList.map(m =>
        `<option value="${escHtml(m.id)}" ${m.id === fb.model ? 'selected' : ''}>${escHtml(m.label || m.id)}</option>`
      ).join('');

      const mObj = modelOptionsList.find(m => m.id === fb.model) || { efforts: [] };
      const efforts = Array.isArray(mObj.efforts) ? mObj.efforts.slice() : [];
      if (fb.effort && efforts.length > 0 && !efforts.includes(fb.effort)) {
        efforts.push(fb.effort);
      }
      const effortOpts = efforts.length
        ? efforts.map(e => `<option value="${escHtml(e)}" ${e === fb.effort ? 'selected' : ''}>Effort: ${escHtml(e)}</option>`).join('')
        : `<option value="">Effort: fixed</option>`;

      const isFirst = idx === 0;
      const isLast = idx === lane.fallbacks.length - 1;

      return `
        <div class="fb-row" draggable="true" data-idx="${idx}">
          <span class="drag-handle" title="Drag to reorder" aria-hidden="true">${ICONS.grip}</span>
          <span class="rank-pill">${ord}</span>
          <select class="ap-select" data-fb-harness="${idx}" aria-label="Fallback ${ord} harness">${harnessOpts}</select>
          <select class="ap-select" data-fb-model="${idx}" aria-label="Fallback ${ord} model">${modelOpts}</select>
          <select class="ap-select" data-fb-effort="${idx}" aria-label="Fallback ${ord} effort level" ${efforts.length ? '' : 'disabled'}>${effortOpts}</select>
          <div class="fb-actions">
            <button type="button" class="icon-btn" data-move-up="${idx}" title="Move up" aria-label="Move ${ord} fallback up" ${isFirst ? 'disabled' : ''}>${ICONS.chevronUp}</button>
            <button type="button" class="icon-btn" data-move-down="${idx}" title="Move down" aria-label="Move ${ord} fallback down" ${isLast ? 'disabled' : ''}>${ICONS.chevronDown}</button>
            ${lane.fallbacks.length > 1
              ? `<button type="button" class="icon-btn danger" title="Remove fallback" aria-label="Remove ${ord} fallback" data-rmfb="${idx}">${ICONS.x}</button>`
              : ''}
          </div>
        </div>
      `;
    }).join('');

    detail.innerHTML = `
      <div class="detail-head">
        <input class="lane-name-input" id="laneNameInput" value="${escHtml(lane.name)}" aria-label="Lane name" />
        ${isCustom
          ? `<button type="button" class="btn-secondary" id="delLaneBtn" aria-label="Delete lane ${escHtml(lane.name)}">${ICONS.x}<span>Delete lane</span></button>`
          : `<span class="pill muted mono">Default lane</span>`}
      </div>

      <div class="detail-band">
        <div class="sub-label">
          <span>Classification Tags</span>
          <span class="sub-hint">Type keyword + Enter</span>
        </div>
        <div class="tags-box">
          ${tagsHtml}
          <input class="tag-input" id="addTagInput" type="text" placeholder="Add tag..." aria-label="Add classification tag" />
        </div>
      </div>

      <div class="detail-band">
        <div class="sub-label">
          <span>Fallback Order (Top to Bottom)</span>
          <span class="sub-hint">Drag handle or use up/down controls</span>
        </div>
        <div class="fallback-stack" id="fbStack">
          <div class="fb-list">${fbRowsHtml}</div>
          <button type="button" class="btn-ghost-dashed" id="addFbBtn">${ICONS.plus}<span>Add fallback option</span></button>
        </div>
      </div>
    `;

    document.getElementById('laneNameInput').onchange = e => {
      if (e.target.value.trim()) {
        lane.name = e.target.value.trim();
        markDirty();
        renderAll();
        scheduleSimulate(true);
      }
    };

    const delLaneBtn = document.getElementById('delLaneBtn');
    if (delLaneBtn) {
      delLaneBtn.onclick = () => {
        state.config.lanes = state.config.lanes.filter(l => l.id !== lane.id);
        if (state.config.default_lane === lane.id && state.config.lanes.length > 0) {
          state.config.default_lane = state.config.lanes[0].id;
        }
        state.selectedLaneId = state.config.lanes[0].id;
        markDirty();
        renderAll();
        scheduleSimulate(true);
      };
    }

    detail.querySelectorAll('[data-rmtag]').forEach(btn => {
      btn.onclick = () => {
        lane.tags.splice(Number(btn.dataset.rmtag), 1);
        markDirty();
        renderAll();
        scheduleSimulate(true);
      };
    });

    document.getElementById('addTagInput').onkeydown = e => {
      if (e.key === 'Enter' && e.target.value.trim()) {
        e.preventDefault();
        const val = e.target.value.trim().toLowerCase();
        if (!lane.tags.includes(val)) lane.tags.push(val);
        markDirty();
        renderAll();
        scheduleSimulate(true);
        setTimeout(() => {
          const inp = document.getElementById('addTagInput');
          if (inp) inp.focus();
        }, 0);
      }
    };

    // Cascade Harness -> Model -> Effort
    detail.querySelectorAll('[data-fb-harness]').forEach(sel => {
      sel.onchange = () => {
        const idx = Number(sel.dataset.fbHarness);
        const newH = sel.value;
        const hObj = getHarnessById(newH);
        const firstModel = hObj && hObj.models && hObj.models.length ? hObj.models[0] : null;
        if (firstModel) {
          const eff = firstModel.efforts && firstModel.efforts.length
            ? firstModel.efforts[Math.min(1, firstModel.efforts.length - 1)]
            : '';
          lane.fallbacks[idx] = { harness: newH, model: firstModel.id, effort: eff };
        } else {
          lane.fallbacks[idx] = { harness: newH, model: lane.fallbacks[idx].model || 'default', effort: '' };
        }
        markDirty();
        renderAll();
        scheduleSimulate(true);
      };
    });

    detail.querySelectorAll('[data-fb-model]').forEach(sel => {
      sel.onchange = () => {
        const idx = Number(sel.dataset.fbModel);
        const fb = lane.fallbacks[idx];
        fb.model = sel.value;
        const m = getModelMeta(fb.harness, sel.value);
        const efforts = m && Array.isArray(m.efforts) ? m.efforts : [];
        if (efforts.length === 0) {
          fb.effort = '';
        } else if (!efforts.includes(fb.effort)) {
          fb.effort = efforts[Math.min(1, efforts.length - 1)];
        }
        markDirty();
        renderAll();
        scheduleSimulate(true);
      };
    });

    detail.querySelectorAll('[data-fb-effort]').forEach(sel => {
      sel.onchange = () => {
        lane.fallbacks[Number(sel.dataset.fbEffort)].effort = sel.value;
        markDirty();
        renderAll();
        scheduleSimulate(true);
      };
    });

    // Keyboard Move Up / Move Down
    detail.querySelectorAll('[data-move-up]').forEach(btn => {
      btn.onclick = () => {
        const idx = Number(btn.dataset.moveUp);
        if (idx <= 0) return;
        const [moved] = lane.fallbacks.splice(idx, 1);
        lane.fallbacks.splice(idx - 1, 0, moved);
        markDirty();
        renderAll();
        scheduleSimulate(true);
        setTimeout(() => {
          const target = document.querySelector(`[data-move-up="${idx - 1}"]`);
          if (target && !target.disabled) target.focus();
          else {
            const down = document.querySelector(`[data-move-down="${idx - 1}"]`);
            if (down) down.focus();
          }
        }, 0);
      };
    });

    detail.querySelectorAll('[data-move-down]').forEach(btn => {
      btn.onclick = () => {
        const idx = Number(btn.dataset.moveDown);
        if (idx >= lane.fallbacks.length - 1) return;
        const [moved] = lane.fallbacks.splice(idx, 1);
        lane.fallbacks.splice(idx + 1, 0, moved);
        markDirty();
        renderAll();
        scheduleSimulate(true);
        setTimeout(() => {
          const target = document.querySelector(`[data-move-down="${idx + 1}"]`);
          if (target && !target.disabled) target.focus();
          else {
            const up = document.querySelector(`[data-move-up="${idx + 1}"]`);
            if (up) up.focus();
          }
        }, 0);
      };
    });

    detail.querySelectorAll('[data-rmfb]').forEach(btn => {
      btn.onclick = () => {
        lane.fallbacks.splice(Number(btn.dataset.rmfb), 1);
        markDirty();
        renderAll();
        scheduleSimulate(true);
      };
    });

    document.getElementById('addFbBtn').onclick = () => {
      lane.fallbacks.push(getDefaultSingleFallback());
      markDirty();
      renderAll();
      scheduleSimulate(true);
    };

    // Vertical Drag-and-Drop Reordering
    const fbStack = document.getElementById('fbStack');
    fbStack.querySelectorAll('.fb-row').forEach(row => {
      row.addEventListener('dragstart', e => {
        dragFromIdx = Number(row.dataset.idx);
        row.classList.add('dragging');
        e.dataTransfer.effectAllowed = 'move';
      });
      row.addEventListener('dragend', () => {
        row.classList.remove('dragging');
        fbStack.querySelectorAll('.drag-over').forEach(x => x.classList.remove('drag-over'));
        dragFromIdx = null;
      });
      row.addEventListener('dragover', e => {
        if (dragFromIdx === null) return;
        e.preventDefault();
        row.classList.add('drag-over');
      });
      row.addEventListener('dragleave', () => row.classList.remove('drag-over'));
      row.addEventListener('drop', e => {
        e.preventDefault();
        row.classList.remove('drag-over');
        const toIdx = Number(row.dataset.idx);
        if (dragFromIdx === null || dragFromIdx === toIdx) return;
        const [moved] = lane.fallbacks.splice(dragFromIdx, 1);
        lane.fallbacks.splice(toIdx, 0, moved);
        markDirty();
        renderAll();
        scheduleSimulate(true);
      });
    });
  }

  function renderPolicyPage() {
    if (!state.config) return;
    document.querySelectorAll('#policyCards .choice-card').forEach(card => {
      const selected = card.dataset.policy === state.config.quota_policy;
      card.classList.toggle('selected', selected);
      card.setAttribute('aria-pressed', String(selected));
    });
  }

  function renderDecisionPage() {
    if (!state.config) return;
    const mode = state.config.classifier.mode || 'deterministic';

    document.querySelectorAll('#classifierCards .choice-card').forEach(card => {
      const selected = card.dataset.cls === mode;
      card.classList.toggle('selected', selected);
      card.setAttribute('aria-pressed', String(selected));
    });

    document.getElementById('clsPanelDet').classList.toggle('hidden', mode !== 'deterministic');
    document.getElementById('clsPanelSysOne').classList.toggle('hidden', mode !== 'system_one');
    document.getElementById('clsPanelLlm').classList.toggle('hidden', mode !== 'llm');

    // Fast Rules Tag Index
    const list = document.getElementById('tagSummaryList');
    list.innerHTML = state.config.lanes.map(l => `
      <div class="tag-index-row">
        <span class="tag-index-lane">${escHtml(l.name)}</span>
        <div class="tag-index-chips">
          ${l.tags && l.tags.length
            ? l.tags.map(t => `<span class="pill muted mono">${escHtml(t)}</span>`).join('')
            : `<span class="pill muted">no tags</span>`}
        </div>
      </div>
    `).join('');

    // Harness LLM Classifier selector
    const llmSel = document.getElementById('llmClsModel');
    const llmCfg = state.config.classifier.llm || { harness: 'antigravity', model: 'gemini-4-hydrogen', effort: 'low' };
    const currentKey = `${llmCfg.harness}||${llmCfg.model}`;
    const opts = [];
    state.harnesses.forEach(h => {
      (h.models || []).forEach(m => {
        opts.push({
          key: `${h.id}||${m.id}`,
          label: `${h.name} · ${m.label || m.id}`,
          harness: h.id,
          model: m.id,
          efforts: Array.isArray(m.efforts) ? m.efforts : []
        });
      });
    });
    if (llmCfg.harness && llmCfg.model && !opts.some(o => o.key === currentKey)) {
      opts.unshift({
        key: currentKey,
        label: `${getHarnessDisplayName(llmCfg.harness)} · ${llmCfg.model}`,
        harness: llmCfg.harness,
        model: llmCfg.model,
        efforts: llmCfg.effort ? [llmCfg.effort] : []
      });
    }
    llmSel.innerHTML = opts.map(o =>
      `<option value="${escHtml(o.key)}" ${o.key === currentKey ? 'selected' : ''}>${escHtml(o.label)}</option>`
    ).join('');
    llmSel.onchange = () => {
      const picked = opts.find(o => o.key === llmSel.value);
      if (!picked) return;
      state.config.classifier.llm = {
        ...llmCfg,
        harness: picked.harness,
        model: picked.model,
        effort: picked.efforts.includes('low') ? 'low' : (picked.efforts[0] || '')
      };
      markDirty();
      scheduleSimulate(true);
    };

    // System One model list wired to /api/system-one endpoints
    const sysOneCfg = state.config.classifier.system_one || { active_model: '', endpoint: '', api_key_env: 'TYPESAFE_API_KEY' };
    const models = (state.systemOne && Array.isArray(state.systemOne.models) && state.systemOne.models.length > 0)
      ? state.systemOne.models
      : SYSTEM_ONE_MODELS.map(m => ({
          ...m,
          installed: false,
          active: sysOneCfg.active_model === m.id,
          healthy: false
        }));
    const activeId = (state.systemOne && state.systemOne.active) || sysOneCfg.active_model || '';
    const pill = document.getElementById('sysOneStatusPill');
    if (activeId) {
      const activeObj = models.find(m => m.id === activeId);
      const activeName = activeObj ? activeObj.name : activeId;
      if (activeObj && activeObj.installed && activeObj.healthy) {
        pill.className = 'pill ok';
        pill.textContent = `Active: ${activeName} · Running`;
      } else if (activeObj && activeObj.installed) {
        pill.className = 'pill warn';
        const stateLabel = activeObj.id === 'jev-api' ? 'Needs API Key' : 'Stopped';
        pill.textContent = `Active: ${activeName} · ${stateLabel}`;
      } else {
        pill.className = 'pill warn';
        pill.textContent = `Configured: ${activeName} · Not installed`;
      }
    } else {
      pill.className = 'pill warn';
      pill.textContent = 'None installed — choose one below';
    }

    const installList = document.getElementById('sysOneInstallList');
    installList.innerHTML = models.map(m => {
      const busyAction = state.sysOneBusy.get(m.id) || '';
      const isBusy = busyAction !== '';
      const installed = Boolean(m.installed);
      const isActive = Boolean(m.active) || (activeId !== '' && activeId === m.id);
      const healthy = Boolean(m.healthy);
      const isHosted = m.id === 'jev-api';
      const badgeCls = m.badgeCls || sysOneBadgeClass(m.id);

      let healthPillHtml = '';
      if (installed) {
        if (healthy) {
          const okLabel = isHosted ? 'Healthy' : 'Running';
          healthPillHtml = `<span class="pill ok mono">${escHtml(okLabel)}</span>`;
        } else {
          const warnLabel = isHosted ? 'Needs API Key' : 'Installed · Stopped';
          healthPillHtml = `<span class="pill warn mono">${escHtml(warnLabel)}</span>`;
        }
      }

      let actionHtml = '';
      if (isBusy) {
        const busyLabels = {
          installing: 'Installing & downloading...',
          configuring: 'Configuring...',
          starting: 'Starting...',
          removing: 'Removing...'
        };
        const busyText = busyLabels[busyAction] || 'Working...';
        actionHtml = `<button type="button" class="btn-accent-outline" disabled>${escHtml(busyText)}</button>`;
      } else if (isActive && installed) {
        const startBtn = (!healthy && !isHosted)
          ? `<button type="button" class="btn-accent-outline" data-sys-start="${escHtml(m.id)}">Start</button>`
          : '';
        actionHtml = `
          <div class="sysone-actions">
            ${startBtn}
            <span class="pill ${healthy ? 'ok' : 'warn'}">Active</span>
            <button type="button" class="btn-secondary" data-sys-remove="${escHtml(m.id)}">Remove</button>
          </div>
        `;
      } else if (installed) {
        const useLabel = (!healthy && !isHosted) ? 'Start & Use' : 'Use This';
        actionHtml = `
          <div class="sysone-actions">
            <button type="button" class="btn-accent-outline" data-sys-use="${escHtml(m.id)}">${escHtml(useLabel)}</button>
            <button type="button" class="btn-secondary" data-sys-remove="${escHtml(m.id)}">Remove</button>
          </div>
        `;
      } else {
        const btnLabel = isHosted ? 'Configure API' : 'Install';
        actionHtml = `<button type="button" class="btn-accent-outline" data-sys-install="${escHtml(m.id)}">${btnLabel}</button>`;
      }

      const extraMeta = (isHosted && m.api_key_env)
        ? ` · Key env: <strong class="mono">${escHtml(m.api_key_env)}</strong>`
        : '';

      return `
        <div class="sysone-row ${isActive ? 'active-installed' : ''}">
          <div>
            <div class="sysone-title-row">
              <span>${escHtml(m.name)}</span>
              <span class="pill ${badgeCls}">${escHtml(m.badge)}</span>
              <span class="pill muted mono">${escHtml(m.latency)}</span>
              ${healthPillHtml}
            </div>
            <div class="sysone-meta">${escHtml(m.runtime)} · Download: <strong class="mono">${escHtml(m.size)}</strong>${extraMeta}</div>
          </div>
          ${actionHtml}
        </div>
      `;
    }).join('');

    installList.querySelectorAll('[data-sys-install]').forEach(btn => {
      btn.onclick = () => {
        const id = btn.dataset.sysInstall;
        const opts = {};
        if (id === 'jev-api') {
          opts.api_key_env = (state.config.classifier.system_one && state.config.classifier.system_one.api_key_env) || 'TYPESAFE_API_KEY';
        }
        installSystemOneModel(id, opts);
      };
    });

    installList.querySelectorAll('[data-sys-start]').forEach(btn => {
      btn.onclick = () => {
        startSystemOneModel(btn.dataset.sysStart, false);
      };
    });

    installList.querySelectorAll('[data-sys-use]').forEach(btn => {
      btn.onclick = () => {
        startSystemOneModel(btn.dataset.sysUse, true);
      };
    });

    installList.querySelectorAll('[data-sys-remove]').forEach(btn => {
      btn.onclick = () => {
        removeSystemOneModel(btn.dataset.sysRemove);
      };
    });
  }

  function syncSliderFill(id, val) {
    const el = document.getElementById(id);
    if (el) {
      el.value = val;
      el.style.setProperty('--val', `${val}%`);
    }
  }

  function renderTryItOut() {
    const pC = state.sim.pools['claude-main'];
    const pAG = state.sim.pools['agy-gemini'];
    const pAC = state.sim.pools['agy-claude'];

    document.getElementById('lblSimClaude').textContent = `${pC.used}% · ${pC.daysLeft.toFixed(1)}d left`;
    document.getElementById('lblSimAgyGemini').textContent = `${pAG.used}% · ${pAG.daysLeft.toFixed(1)}d left`;
    document.getElementById('lblSimAgyClaude').textContent = `${pAC.used}% · ${pAC.daysLeft.toFixed(1)}d left`;

    syncSliderFill('simClaudeUsed', pC.used);
    syncSliderFill('simAgyGeminiUsed', pAG.used);
    syncSliderFill('simAgyClaudeUsed', pAC.used);

    const box = document.getElementById('resultBox');
    const hood = document.getElementById('underHood');

    if (state.sim.error) {
      box.innerHTML = `
        <div class="routing-slip">
          <div class="slip-main">
            <div class="slip-eyebrow danger">Simulation Error</div>
            <div class="slip-dispatch" style="color:var(--danger);">Unable to simulate</div>
            <p class="slip-why">${escHtml(state.sim.error)}</p>
          </div>
          <div class="slip-telemetry">
            <div class="slip-telemetry-head">Routing Telemetry</div>
            <div class="telemetry-row"><span class="telemetry-key">STATUS</span><span class="telemetry-val danger">ERROR</span></div>
          </div>
        </div>
      `;
      return;
    }

    const res = state.sim.result;
    if (!res) {
      box.innerHTML = `
        <div class="routing-slip">
          <div class="slip-main">
            <div class="slip-eyebrow">Evaluating</div>
            <div class="slip-dispatch">Running live simulation...</div>
          </div>
          <div class="slip-telemetry">
            <div class="slip-telemetry-head">Routing Telemetry</div>
            <div class="telemetry-row"><span class="telemetry-key">STATUS</span><span class="telemetry-val">PENDING</span></div>
          </div>
        </div>
      `;
      return;
    }

    const clsMode = state.config ? state.config.classifier.mode : 'deterministic';
    const clsLabelMap = {
      deterministic: 'Fast Rules',
      system_one: 'System One',
      llm: 'Harness LLM',
      explicit: 'Explicit Lane'
    };
    const clsLabel = clsLabelMap[res.classifier] || clsLabelMap[clsMode] || 'Fast Rules';
    const laneObj = state.config && state.config.lanes
      ? state.config.lanes.find(l => l.id === res.lane)
      : null;
    const laneDisplayName = laneObj ? laneObj.name : (res.lane || 'unknown');

    const matchedTags = Array.isArray(res.matched_tags) ? res.matched_tags : [];
    const matchPills = matchedTags.length
      ? matchedTags.map(t => `<span class="pill accent mono">${escHtml(t)}</span>`).join('')
      : `<span class="pill muted mono">default lane</span>`;

    const fallbackNote = res.classifier_fallback_reason
      ? `<span class="pill warn mono" title="${escHtml(res.classifier_fallback_reason)}">fallback: fast rules</span>`
      : '';

    const blocked = Boolean(res.error) || !res.harness;
    if (blocked) {
      box.innerHTML = `
        <div class="routing-slip">
          <div class="slip-main">
            <div class="slip-classify">
              <span>Classified via <strong>${escHtml(clsLabel)}</strong></span>
              ${ICONS.arrowRight}
              <span class="pill ok">${escHtml(laneDisplayName)}</span>
              <span>tags:</span>
              ${matchPills}
              ${fallbackNote}
            </div>
            <div class="slip-eyebrow danger">Dispatch Blocked</div>
            <div class="slip-dispatch" style="color:var(--danger);">No eligible fallback</div>
            <p class="slip-why">${escHtml(res.reason || 'Go back to Step 01 and enable at least one harness to evaluate routing decisions.')}</p>
          </div>
          <div class="slip-telemetry">
            <div class="slip-telemetry-head">Routing Telemetry</div>
            <div class="telemetry-row"><span class="telemetry-key">LANE</span><span class="telemetry-val">${escHtml(res.lane || '—')}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">POOL</span><span class="telemetry-val danger">none</span></div>
            <div class="telemetry-row"><span class="telemetry-key">USAGE</span><span class="telemetry-val">—</span></div>
            <div class="telemetry-row"><span class="telemetry-key">BURST 5H</span><span class="telemetry-val">—</span></div>
            <div class="telemetry-row"><span class="telemetry-key">CRITICAL</span><span class="telemetry-val ${state.sim.critical ? 'accent' : ''}">${state.sim.critical ? 'YES' : 'NO'}</span></div>
          </div>
        </div>
      `;
    } else {
      const harnessName = getHarnessDisplayName(res.harness);
      const modelLabel = getModelLabel(res.harness, res.model);
      const pillCls = harnessSwatchClass(res.harness);

      const skipped = Array.isArray(res.skipped) ? res.skipped : [];
      const traceHtml = skipped.length
        ? `<div class="slip-trace">
            ${skipped.map(s => `
              <div class="slip-trace-line">
                <span class="slip-trace-tag">SKIP #${s.rank}</span>
                <span>${escHtml(getHarnessDisplayName(s.harness))} · ${escHtml(getModelLabel(s.harness, s.model))} — ${escHtml(s.reason)}</span>
              </div>
            `).join('')}
          </div>`
        : '';

      const warnings = Array.isArray(res.warnings) ? res.warnings : [];
      const warnHtml = warnings.length
        ? `<div class="slip-trace">
            ${warnings.map(w => `
              <div class="slip-trace-line">
                <span class="slip-trace-tag">WARN</span>
                <span>${escHtml(w)}</span>
              </div>
            `).join('')}
          </div>`
        : '';

      const simPool = state.sim.pools[res.quota_pool] || { used: 0, daysLeft: 7.0, burst5h: 0 };
      const usageTone = simPool.used >= 90 ? 'danger' : (simPool.used >= 75 ? 'warn' : 'ok');
      const burstTone = simPool.burst5h >= 90 ? 'danger' : (simPool.burst5h >= 75 ? 'warn' : '');

      box.innerHTML = `
        <div class="routing-slip">
          <div class="slip-main">
            <div class="slip-classify">
              <span>Classified via <strong>${escHtml(clsLabel)}</strong></span>
              ${ICONS.arrowRight}
              <span class="pill ok">${escHtml(laneDisplayName)}</span>
              <span>tags:</span>
              ${matchPills}
              ${fallbackNote}
            </div>
            <div class="slip-eyebrow">Recommended Dispatch</div>
            <div class="slip-dispatch">
              <span class="pill ${pillCls}">${escHtml(harnessName)}</span>
              <span>${escHtml(modelLabel)}</span>
              ${res.effort ? `<span class="pill pool3 mono">effort: ${escHtml(res.effort)}</span>` : ''}
            </div>
            <p class="slip-why">${escHtml(res.reason)}</p>
            ${traceHtml}
            ${warnHtml}
          </div>
          <div class="slip-telemetry">
            <div class="slip-telemetry-head">Routing Telemetry</div>
            <div class="telemetry-row"><span class="telemetry-key">LANE</span><span class="telemetry-val">${escHtml(res.lane)}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">POOL</span><span class="telemetry-val">${escHtml(res.quota_pool)}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">USAGE</span><span class="telemetry-val ${usageTone}">${simPool.used}% · ${simPool.daysLeft.toFixed(1)}d</span></div>
            <div class="telemetry-row"><span class="telemetry-key">BURST 5H</span><span class="telemetry-val ${burstTone}">${simPool.burst5h}%</span></div>
            <div class="telemetry-row"><span class="telemetry-key">CRITICAL</span><span class="telemetry-val ${state.sim.critical ? 'accent' : ''}">${state.sim.critical ? 'YES' : 'NO'}</span></div>
          </div>
        </div>
      `;
    }

    // Separate CLI JSON from YAML preview
    const cliResult = { ...res };
    const yamlPreview = cliResult.yaml || state.savedYaml || '';
    delete cliResult.yaml;

    hood.textContent =
      `# CLI output (model-buddy pick --prompt "..." --json)\n` +
      JSON.stringify(cliResult, null, 2) +
      `\n\n# Generated config (${state.configPath})\n` +
      yamlPreview;
  }

  // --- Step 06: Audit Log ---
  function formatAuditShortTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const now = new Date();
    const sameDay = d.getFullYear() === now.getFullYear() &&
      d.getMonth() === now.getMonth() &&
      d.getDate() === now.getDate();
    const timeStr = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
    if (sameDay) return timeStr;
    const dateStr = d.toLocaleDateString([], { month: 'short', day: '2-digit' });
    return `${dateStr} · ${timeStr}`;
  }

  function formatAuditFullTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    const dateStr = d.toLocaleDateString([], { year: 'numeric', month: 'short', day: '2-digit' });
    const timeStr = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
    return `${dateStr} ${timeStr}`;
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

  function getLaneDisplayName(laneId, fallbackName) {
    if (fallbackName) return fallbackName;
    if (state.config && Array.isArray(state.config.lanes)) {
      const found = state.config.lanes.find(l => l.id === laneId);
      if (found && found.name) return found.name;
    }
    return laneId || 'unknown';
  }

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
      renderAuditToolbar();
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

      if (entries.length === 0) {
        state.audit.selectedId = null;
      } else if (!entries.some(e => e.id === state.audit.selectedId)) {
        state.audit.selectedId = entries[0].id;
      }
      renderAuditPage();
    } catch (err) {
      if (seq !== auditSeq) return;
      state.audit.loading = false;
      state.audit.loaded = true;
      state.audit.error = err.message || 'Failed to load audit log';
      renderAuditPage();
    }
  }

  async function clearAuditLog() {
    if (state.audit.clearing) return;
    state.audit.clearing = true;
    renderAuditToolbar();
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
      renderAuditToolbar();
    }
  }

  function triggerForegroundAuditRefresh() {
    if (!state.loaded || document.visibilityState === 'hidden' || state.step !== 5) return;
    const now = Date.now();
    if (now - lastAuditForegroundCheckAt < 400) return;
    lastAuditForegroundCheckAt = now;
    fetchAuditLog(true);
  }

  function renderAuditToolbar() {
    const summaryBand = document.getElementById('auditSummaryBand');
    const laneSel = document.getElementById('auditLaneFilter');
    const harnessSel = document.getElementById('auditHarnessFilter');
    const refreshBtn = document.getElementById('auditRefreshBtn');
    const clearArea = document.getElementById('auditClearArea');
    if (!summaryBand || !laneSel || !harnessSel || !refreshBtn || !clearArea) return;

    const summary = state.audit.summary || { by_harness: {}, by_lane: {}, fallbacks: 0, errors: 0 };
    const byHarness = summary.by_harness || {};
    const byLane = summary.by_lane || {};

    const totalText = `${state.audit.total} request${state.audit.total === 1 ? '' : 's'}`;
    const filteredNote = (state.audit.filters.q.trim() || state.audit.filters.lane || state.audit.filters.harness)
      ? `<span class="pill accent mono">${state.audit.filtered} matching</span>`
      : '';
    const fallbackPill = summary.fallbacks > 0
      ? `<span class="pill warn mono">${summary.fallbacks} fallback${summary.fallbacks === 1 ? '' : 's'}</span>`
      : '';
    const errorPill = summary.errors > 0
      ? `<span class="pill danger mono">${summary.errors} error${summary.errors === 1 ? '' : 's'}</span>`
      : '';

    const harnessPills = Object.keys(byHarness).sort().map(hID =>
      `<span class="pill ${harnessSwatchClass(hID)} mono">${escHtml(getHarnessDisplayName(hID))}: ${byHarness[hID]}</span>`
    ).join('');

    const lanePills = Object.keys(byLane).sort().map(lID =>
      `<span class="pill muted mono">${escHtml(lID)}: ${byLane[lID]}</span>`
    ).join('');

    summaryBand.innerHTML = `
      <div class="audit-summary-group">
        <span class="audit-total-label">${escHtml(totalText)}</span>
        ${filteredNote}
        ${fallbackPill}
        ${errorPill}
      </div>
      <div class="audit-summary-group">
        ${harnessPills}
        ${lanePills}
      </div>
    `;

    // Sync Lane <select> options (configured lanes + any historical lanes in summary).
    const laneMap = new Map();
    if (state.config && Array.isArray(state.config.lanes)) {
      state.config.lanes.forEach(l => laneMap.set(l.id, l.name || l.id));
    }
    Object.keys(byLane).sort().forEach(lID => {
      if (!laneMap.has(lID)) laneMap.set(lID, lID);
    });
    const curLane = state.audit.filters.lane;
    laneSel.innerHTML = `<option value="">All lanes</option>` + Array.from(laneMap.entries()).map(([id, name]) =>
      `<option value="${escHtml(id)}" ${id === curLane ? 'selected' : ''}>${escHtml(name)}</option>`
    ).join('');

    // Sync Harness <select> options (discovered harnesses + any historical harnesses in summary).
    const harnessMap = new Map();
    state.harnesses.forEach(h => harnessMap.set(h.id, h.name || h.id));
    Object.keys(byHarness).sort().forEach(hID => {
      if (!harnessMap.has(hID)) harnessMap.set(hID, hID);
    });
    const curHarness = state.audit.filters.harness;
    harnessSel.innerHTML = `<option value="">All harnesses</option>` + Array.from(harnessMap.entries()).map(([id, name]) =>
      `<option value="${escHtml(id)}" ${id === curHarness ? 'selected' : ''}>${escHtml(name)}</option>`
    ).join('');

    refreshBtn.classList.toggle('is-refreshing', state.audit.loading);
    refreshBtn.disabled = state.audit.loading;

    // Inline two-step Clear confirmation (never window.confirm()).
    if (state.audit.confirmingClear) {
      clearArea.innerHTML = `
        <button type="button" class="btn-danger-outline" id="auditConfirmClearBtn" ${state.audit.clearing ? 'disabled' : ''}>${ICONS.trash}<span>${state.audit.clearing ? 'Clearing...' : 'Confirm Clear'}</span></button>
        <button type="button" class="btn-secondary" id="auditCancelClearBtn" ${state.audit.clearing ? 'disabled' : ''}>${ICONS.x}<span>Cancel</span></button>
      `;
      document.getElementById('auditConfirmClearBtn').onclick = () => clearAuditLog();
      document.getElementById('auditCancelClearBtn').onclick = () => {
        state.audit.confirmingClear = false;
        renderAuditToolbar();
      };
    } else {
      clearArea.innerHTML = `
        <button type="button" class="btn-secondary" id="auditStartClearBtn" ${state.audit.total === 0 || state.audit.clearing ? 'disabled' : ''}>${ICONS.trash}<span>Clear</span></button>
      `;
      document.getElementById('auditStartClearBtn').onclick = () => {
        state.audit.confirmingClear = true;
        renderAuditToolbar();
      };
    }
  }

  function renderAuditDetailSlip(entry) {
    const clsLabelMap = {
      deterministic: 'Fast Rules',
      system_one: 'System One',
      llm: 'Harness LLM',
      explicit: 'Explicit Lane'
    };
    const clsLabel = clsLabelMap[entry.classifier] || entry.classifier || 'Fast Rules';
    const laneDisplayName = getLaneDisplayName(entry.lane, entry.lane_name);

    const matchedTags = Array.isArray(entry.matched_tags) ? entry.matched_tags : [];
    const matchPills = matchedTags.length
      ? matchedTags.map(t => `<span class="pill accent mono">${escHtml(t)}</span>`).join('')
      : `<span class="pill muted mono">${entry.explicit_lane ? 'explicit lane' : 'default lane'}</span>`;

    const fallbackNote = entry.classifier_fallback_reason
      ? `<span class="pill warn mono" title="${escHtml(entry.classifier_fallback_reason)}">fallback: fast rules</span>`
      : '';

    // Request flag chips
    const reqFlags = [];
    if (entry.explicit_lane) reqFlags.push(`--lane ${entry.explicit_lane}`);
    if (Array.isArray(entry.explicit_tags) && entry.explicit_tags.length) {
      reqFlags.push(`--tags ${entry.explicit_tags.join(',')}`);
    }
    if (Array.isArray(entry.harness_filter) && entry.harness_filter.length) {
      entry.harness_filter.forEach(h => reqFlags.push(`--harness ${h}`));
    }
    if (Array.isArray(entry.exclude_filter) && entry.exclude_filter.length) {
      entry.exclude_filter.forEach(x => reqFlags.push(`--exclude ${x}`));
    }
    if (entry.critical) reqFlags.push('--critical');
    if (entry.reserve) reqFlags.push('--reserve');
    if (entry.fresh) reqFlags.push('--fresh');

    const reqFlagsHtml = reqFlags.length
      ? `<div class="audit-req-flags">${reqFlags.map(f => `<span class="pill ${f === '--critical' ? 'accent' : 'muted'} mono">${escHtml(f)}</span>`).join('')}</div>`
      : '';

    const promptHtml = entry.prompt
      ? `<p class="audit-req-prompt">${escHtml(entry.prompt)}${entry.prompt_truncated ? ' <span class="pill warn mono">truncated</span>' : ''}</p>`
      : `<p class="audit-req-prompt muted">(no prompt text provided)</p>`;

    const skipped = Array.isArray(entry.skipped) ? entry.skipped : [];
    const traceHtml = skipped.length
      ? `<div class="slip-trace">
          ${skipped.map(s => `
            <div class="slip-trace-line">
              <span class="slip-trace-tag">SKIP #${s.rank}</span>
              <span>${escHtml(getHarnessDisplayName(s.harness))} · ${escHtml(getModelLabel(s.harness, s.model))} — ${escHtml(s.reason)}</span>
            </div>
          `).join('')}
        </div>`
      : '';

    const warnings = Array.isArray(entry.warnings) ? entry.warnings : [];
    const warnHtml = warnings.length
      ? `<div class="slip-trace">
          ${warnings.map(w => `
            <div class="slip-trace-line">
              <span class="slip-trace-tag">WARN</span>
              <span>${escHtml(w)}</span>
            </div>
          `).join('')}
        </div>`
      : '';

    const isError = Boolean(entry.error) || !entry.harness;
    let mainDecisionHtml;
    if (isError) {
      mainDecisionHtml = `
        <div class="slip-eyebrow danger">Dispatch Blocked</div>
        <div class="slip-dispatch" style="color:var(--danger);">No eligible fallback</div>
        <p class="slip-why">${escHtml(entry.error || entry.reason || 'Dispatch failed before selecting a candidate.')}</p>
      `;
    } else {
      const harnessName = getHarnessDisplayName(entry.harness);
      const modelLabel = getModelLabel(entry.harness, entry.model);
      const pillCls = harnessSwatchClass(entry.harness);
      const eyebrow = entry.forced_fallback
        ? `<div class="slip-eyebrow" style="color:var(--warn);">Forced Fallback Dispatch</div>`
        : `<div class="slip-eyebrow">Recorded Dispatch</div>`;

      mainDecisionHtml = `
        ${eyebrow}
        <div class="slip-dispatch">
          <span class="pill ${pillCls}">${escHtml(harnessName)}</span>
          <span>${escHtml(modelLabel)}</span>
          ${entry.effort ? `<span class="pill pool3 mono">effort: ${escHtml(entry.effort)}</span>` : ''}
        </div>
        <p class="slip-why">${escHtml(entry.reason || '')}</p>
      `;
    }

    // Telemetry strip values
    const snap = entry.pool_snapshot || null;
    let usageText = '—';
    let usageTone = '';
    let burstText = '—';
    let burstTone = '';
    let inflightText = '—';
    if (snap) {
      if (snap.source === 'none') {
        usageText = 'no telemetry';
        usageTone = 'warn';
        burstText = '—';
      } else {
        const effW = Math.round(Number(snap.effective_weekly_pct ?? snap.weekly_used_pct ?? 0));
        const days = Number(snap.days_left ?? 7.0).toFixed(1);
        usageText = `${effW}% · ${days}d${snap.stale ? ' (stale)' : ''}`;
        usageTone = snap.level === 'blocked' ? 'danger' : (snap.level === 'reserve' || snap.level === 'hot' ? 'warn' : 'ok');

        const effB = Math.round(Number(snap.effective_burst_5h_pct ?? snap.burst_5h_pct ?? 0));
        burstText = `${effB}%`;
        burstTone = effB >= 90 ? 'danger' : (effB >= 75 ? 'warn' : '');
      }
      inflightText = String(Number(snap.inflight_count || 0));
    }

    const reservedVal = entry.reserved
      ? (entry.reservation_id ? `YES (${entry.reservation_id.slice(0, 12)})` : 'YES')
      : 'NO';

    const cmdLine = formatCommandLine(entry.command);
    const rawReadout =
      (cmdLine ? `# CLI command\n${cmdLine}\n\n` : '') +
      `# Audit entry JSON\n` +
      JSON.stringify(entry, null, 2);

    return `
      <div class="audit-req-band">
        <div class="sub-label">
          <span>Request Input</span>
          <span class="mono" style="text-transform:none; letter-spacing:0;">${escHtml(entry.id)}</span>
        </div>
        ${promptHtml}
        ${reqFlagsHtml}
      </div>

      <div class="result-band">
        <div class="routing-slip">
          <div class="slip-main">
            <div class="slip-classify">
              <span>Classified via <strong>${escHtml(clsLabel)}</strong></span>
              ${ICONS.arrowRight}
              <span class="pill ${entry.lane ? 'ok' : 'muted'}">${escHtml(laneDisplayName)}</span>
              <span>tags:</span>
              ${matchPills}
              ${fallbackNote}
            </div>
            ${mainDecisionHtml}
            ${traceHtml}
            ${warnHtml}
          </div>
          <div class="slip-telemetry">
            <div class="slip-telemetry-head">Decision Telemetry</div>
            <div class="telemetry-row"><span class="telemetry-key">TIME</span><span class="telemetry-val" title="${escHtml(entry.timestamp || '')}">${escHtml(formatAuditFullTime(entry.timestamp))}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">LATENCY</span><span class="telemetry-val">${escHtml(String(Number(entry.duration_ms || 0)))}ms</span></div>
            <div class="telemetry-row"><span class="telemetry-key">POLICY</span><span class="telemetry-val">${escHtml(entry.quota_policy || '—')}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">LANE</span><span class="telemetry-val">${escHtml(entry.lane || '—')}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">POOL</span><span class="telemetry-val ${isError ? 'danger' : ''}">${escHtml(entry.quota_pool || (snap && snap.pool_id) || '—')}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">USAGE</span><span class="telemetry-val ${usageTone}">${escHtml(usageText)}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">BURST 5H</span><span class="telemetry-val ${burstTone}">${escHtml(burstText)}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">IN-FLIGHT</span><span class="telemetry-val">${escHtml(inflightText)}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">CRITICAL</span><span class="telemetry-val ${entry.critical ? 'accent' : ''}">${entry.critical ? 'YES' : 'NO'}</span></div>
            <div class="telemetry-row"><span class="telemetry-key">RESERVED</span><span class="telemetry-val ${entry.reserved ? 'ok' : ''}" title="${escHtml(entry.reservation_id || '')}">${escHtml(reservedVal)}</span></div>
          </div>
        </div>
      </div>

      <div class="hood-band">
        <details class="hood-details">
          <summary>
            <svg class="icon chevron-icon" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 6l4 4 4-4"/></svg>
            <span>Raw audit entry JSON &amp; CLI command</span>
          </summary>
          <pre>${escHtml(rawReadout)}</pre>
        </details>
      </div>
    `;
  }

  function renderAuditPage() {
    renderAuditToolbar();

    const container = document.getElementById('auditContent');
    if (!container) return;

    if (state.audit.error) {
      container.innerHTML = `
        <div class="panel audit-empty-panel">
          <h3 class="audit-empty-title" style="color:var(--danger);">${ICONS.alert}<span>Failed to load audit log</span></h3>
          <p class="audit-empty-desc">${escHtml(state.audit.error)}</p>
        </div>
      `;
      return;
    }

    if (!state.audit.loaded && state.audit.loading) {
      container.innerHTML = `
        <div class="panel audit-empty-panel">
          <p class="audit-empty-desc">Loading request audit log...</p>
        </div>
      `;
      return;
    }

    if (state.audit.total === 0) {
      container.innerHTML = `
        <div class="panel audit-empty-panel">
          <h3 class="audit-empty-title">${ICONS.list}<span>No pick requests logged yet</span></h3>
          <p class="audit-empty-desc">Every real <code>model-buddy pick</code> invocation is recorded here with its prompt, chosen harness/model/effort, decision-time quota snapshot, and skipped fallbacks. Step 05 <strong>Try It Out</strong> simulations run purely in memory and are never logged.</p>
          <div class="audit-empty-cmd">model-buddy pick --prompt "Debug race condition in OAuth token refresh" --json</div>
        </div>
      `;
      return;
    }

    const entries = state.audit.entries || [];
    if (entries.length === 0) {
      container.innerHTML = `
        <div class="panel audit-empty-panel">
          <h3 class="audit-empty-title">${ICONS.list}<span>No matching audit entries</span></h3>
          <p class="audit-empty-desc">None of the ${state.audit.total} logged requests match your current search or filter criteria.</p>
          <button type="button" class="btn-secondary" id="auditResetFiltersBtn">${ICONS.x}<span>Reset filters</span></button>
        </div>
      `;
      document.getElementById('auditResetFiltersBtn').onclick = () => {
        state.audit.filters = { q: '', lane: '', harness: '' };
        const searchInp = document.getElementById('auditSearch');
        if (searchInp) searchInp.value = '';
        fetchAuditLog(false);
      };
      return;
    }

    const selected = entries.find(e => e.id === state.audit.selectedId) || entries[0];
    state.audit.selectedId = selected.id;

    const masterRowsHtml = entries.map(e => {
      const isActive = e.id === selected.id;
      const isError = Boolean(e.error) || !e.harness;
      const isForced = !isError && Boolean(e.forced_fallback);
      const isFallback = !isError && !isForced && Array.isArray(e.skipped) && e.skipped.length > 0;

      const statusPills = [];
      if (isError) statusPills.push(`<span class="pill danger mono">ERROR</span>`);
      if (isForced) statusPills.push(`<span class="pill danger mono">FORCED</span>`);
      if (isFallback) statusPills.push(`<span class="pill warn mono">FALLBACK</span>`);
      if (e.critical) statusPills.push(`<span class="pill accent mono">CRITICAL</span>`);

      const promptText = e.prompt
        ? `<div class="audit-row-prompt">${escHtml(e.prompt)}</div>`
        : `<div class="audit-row-prompt muted">${escHtml(e.explicit_lane ? `Explicit lane: ${e.explicit_lane}` : '(no prompt)')}</div>`;

      const footTarget = isError
        ? `<span class="pill danger mono">Blocked</span>`
        : `<span class="pill ${harnessSwatchClass(e.harness)}">${escHtml(getHarnessDisplayName(e.harness))}</span>
           <span class="audit-row-model">${escHtml(getModelLabel(e.harness, e.model))}${e.effort ? ` · ${escHtml(e.effort)}` : ''}</span>`;

      return `
        <button type="button" class="master-item audit-row ${isActive ? 'active' : ''}" data-selectaudit="${escHtml(e.id)}" aria-current="${isActive ? 'true' : 'false'}">
          <div class="audit-row-top">
            <span class="audit-row-time" title="${escHtml(e.timestamp || '')}">${escHtml(formatAuditShortTime(e.timestamp))}</span>
            <div class="audit-row-flags">
              ${statusPills.join('')}
              ${isActive ? '<span class="master-active-dot" aria-hidden="true"></span>' : ''}
            </div>
          </div>
          ${promptText}
          <div class="audit-row-foot">
            ${e.lane ? `<span class="pill muted mono">${escHtml(e.lane)}</span>` : ''}
            ${footTarget}
          </div>
        </button>
      `;
    }).join('');

    const countLabel = state.audit.filtered !== state.audit.total
      ? `${entries.length} of ${state.audit.filtered} matching`
      : `${entries.length} of ${state.audit.total}`;

    container.innerHTML = `
      <div class="md-layout">
        <aside class="master-pane" id="auditMaster" aria-label="Logged pick requests">
          <div class="master-head">Requests (<span class="tabular">${escHtml(countLabel)}</span>)</div>
          <div class="master-list audit-master-list">${masterRowsHtml}</div>
        </aside>
        <div class="detail-pane" id="auditDetail" aria-label="Selected audit request details">
          ${renderAuditDetailSlip(selected)}
        </div>
      </div>
    `;

    container.querySelectorAll('[data-selectaudit]').forEach(btn => {
      btn.onclick = () => {
        state.audit.selectedId = btn.dataset.selectaudit;
        renderAuditPage();
      };
    });
  }

  function renderAll() {
    renderNavigation();
    renderHarnesses();
    renderLanes();
    renderPolicyPage();
    renderDecisionPage();
    renderTryItOut();
    if (state.step === 5 || state.audit.loaded) {
      renderAuditPage();
    }
  }

  // --- Wire Global Controls ---
  document.querySelectorAll('.step-tab').forEach(btn => {
    btn.onclick = () => {
      state.step = Number(btn.dataset.step);
      renderNavigation();
      if (state.step === 3) {
        refreshSystemOneStatus();
      } else if (state.step === 4) {
        scheduleSimulate(true);
      } else if (state.step === 5) {
        fetchAuditLog(false);
      }
      window.scrollTo({ top: 0, behavior: 'smooth' });
    };
  });

  document.getElementById('prevBtn').onclick = () => {
    if (state.step > 0) {
      state.step--;
      renderNavigation();
      if (state.step === 3) {
        refreshSystemOneStatus();
      } else if (state.step === 4) {
        scheduleSimulate(true);
      } else if (state.step === 5) {
        fetchAuditLog(false);
      }
      window.scrollTo({ top: 0, behavior: 'smooth' });
    }
  };

  document.getElementById('nextBtn').onclick = () => {
    if (state.step < STEPS.length - 1) {
      state.step++;
      renderNavigation();
      if (state.step === 3) {
        refreshSystemOneStatus();
      } else if (state.step === 4) {
        scheduleSimulate(true);
      } else if (state.step === 5) {
        fetchAuditLog(false);
      }
      window.scrollTo({ top: 0, behavior: 'smooth' });
    } else {
      triggerSave();
    }
  };

  document.getElementById('auditSearch').oninput = e => {
    state.audit.filters.q = e.target.value;
    scheduleAuditFetch();
  };

  document.getElementById('auditLaneFilter').onchange = e => {
    state.audit.filters.lane = e.target.value;
    fetchAuditLog(false);
  };

  document.getElementById('auditHarnessFilter').onchange = e => {
    state.audit.filters.harness = e.target.value;
    fetchAuditLog(false);
  };

  document.getElementById('auditRefreshBtn').onclick = () => {
    fetchAuditLog(false);
  };

  document.getElementById('saveBtn').onclick = triggerSave;

  document.querySelectorAll('#policyCards .choice-card').forEach(c => {
    c.onclick = () => {
      if (!state.config) return;
      state.config.quota_policy = c.dataset.policy;
      markDirty();
      renderPolicyPage();
      scheduleSimulate(true);
    };
  });

  document.querySelectorAll('#classifierCards .choice-card').forEach(c => {
    c.onclick = () => {
      if (!state.config) return;
      state.config.classifier.mode = c.dataset.cls;
      markDirty();
      renderDecisionPage();
      scheduleSimulate(true);
    };
  });

  document.getElementById('testPrompt').oninput = e => {
    state.sim.prompt = e.target.value;
    scheduleSimulate(false);
  };

  document.querySelectorAll('#samplePrompts .chip-btn').forEach(btn => {
    btn.onclick = () => {
      state.sim.prompt = btn.dataset.prompt;
      document.getElementById('testPrompt').value = btn.dataset.prompt;
      scheduleSimulate(true);
    };
  });

  document.querySelectorAll('#scenarioRow .chip-btn').forEach(btn => {
    btn.onclick = () => {
      document.querySelectorAll('#scenarioRow .chip-btn').forEach(b => {
        b.classList.remove('active');
        b.setAttribute('aria-pressed', 'false');
      });
      btn.classList.add('active');
      btn.setAttribute('aria-pressed', 'true');
      const s = SCENARIOS[btn.dataset.scen];
      Object.keys(s).forEach(k => Object.assign(state.sim.pools[k], s[k]));
      renderTryItOut();
      scheduleSimulate(true);
    };
  });

  document.getElementById('simClaudeUsed').oninput = e => {
    state.sim.pools['claude-main'].used = Number(e.target.value);
    renderTryItOut();
    scheduleSimulate(false);
  };

  document.getElementById('simAgyGeminiUsed').oninput = e => {
    state.sim.pools['agy-gemini'].used = Number(e.target.value);
    renderTryItOut();
    scheduleSimulate(false);
  };

  document.getElementById('simAgyClaudeUsed').oninput = e => {
    state.sim.pools['agy-claude'].used = Number(e.target.value);
    renderTryItOut();
    scheduleSimulate(false);
  };

  document.getElementById('simCritical').onchange = e => {
    state.sim.critical = e.target.checked;
    scheduleSimulate(true);
  };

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

  // --- Bootstrap ---
  async function init() {
    renderNavigation();
    renderHarnesses();

    try {
      const [cfgData, hData, qData, sysOneData] = await Promise.all([
        apiFetch('/api/config'),
        apiFetch('/api/harnesses'),
        apiFetch('/api/quota'),
        apiFetch('/api/system-one')
      ]);

      state.config = cfgData.config;
      state.configPath = cfgData.config_path || state.configPath;
      state.savedYaml = cfgData.yaml || '';
      state.harnesses = Array.isArray(hData.harnesses) ? hData.harnesses : [];
      state.quotaPools = Array.isArray(qData.pools) ? qData.pools : [];
      state.inflightCount = Number(qData.inflight_count || 0);
      applySystemOneStatus(sysOneData);
      if (state.config && Array.isArray(state.config.lanes) && state.config.lanes.length > 0) {
        state.selectedLaneId = state.config.lanes[0].id;
      }
      state.loaded = true;
      renderAll();
      syncTelemetryPolling();
      await runSimulate();
    } catch (err) {
      showToast(`Failed to load UI state: ${err.message}`, true);
    }
  }

  init();
})();
