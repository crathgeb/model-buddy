/* ==========================================================================
   model-buddy Documentation — Interactive Behavior (Zero Dependencies)
   - Dual Quiet Utility Theme (Soft Graphite Dark default / Stone Light)
   - Sticky Mobile Sidebar Drawer
   - Auto-generated Right "On This Page" TOC + Scroll-Spy + Anchor Copy
   - Copyable Code Blocks
   - Accessible Tabbed Panels
   - Command-Palette Search Modal (Cmd+K / Ctrl+K / '/')
   ========================================================================== */

(function () {
  'use strict';

  var THEME_KEY = 'model-buddy-docs-theme';

  /* ---------- 1. Theme Toggle & Brand Icon Sync ---------- */
  function getTheme() {
    return document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark';
  }

  function applyTheme(theme, persist) {
    var t = theme === 'light' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', t);
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) {
      meta.setAttribute('content', t === 'light' ? '#eae7e0' : '#181a1e');
    }
    var logoImg = document.querySelector('.brand-link img[data-theme-logo]');
    if (logoImg) {
      logoImg.setAttribute('src', t === 'light' ? '../assets/logo-icon-light.svg' : '../assets/logo-icon-dark.svg');
    }
    var btn = document.getElementById('theme-toggle');
    if (btn) {
      btn.setAttribute('aria-label', t === 'light' ? 'Switch to dark theme' : 'Switch to light theme');
      btn.setAttribute('title', t === 'light' ? 'Switch to dark theme' : 'Switch to light theme');
    }
    if (persist) {
      try {
        localStorage.setItem(THEME_KEY, t);
      } catch (e) {}
    }
  }

  function initTheme() {
    var saved = null;
    try {
      saved = localStorage.getItem(THEME_KEY);
    } catch (e) {}
    applyTheme(saved === 'light' ? 'light' : 'dark', false);

    var btn = document.getElementById('theme-toggle');
    if (btn) {
      btn.addEventListener('click', function () {
        applyTheme(getTheme() === 'light' ? 'dark' : 'light', true);
      });
    }
  }

  /* ---------- 2. Mobile Sidebar Drawer ---------- */
  function initDrawer() {
    var sidebar = document.getElementById('docs-sidebar');
    var backdrop = document.getElementById('nav-backdrop');
    var openBtn = document.getElementById('menu-toggle');
    var closeBtn = document.getElementById('drawer-close');
    if (!sidebar || !backdrop || !openBtn) return;

    function openDrawer() {
      sidebar.classList.add('open');
      backdrop.classList.add('open');
      document.body.classList.add('drawer-open');
      openBtn.setAttribute('aria-expanded', 'true');
      if (closeBtn) closeBtn.focus();
    }

    function closeDrawer(restoreFocus) {
      if (!sidebar.classList.contains('open')) return;
      sidebar.classList.remove('open');
      backdrop.classList.remove('open');
      document.body.classList.remove('drawer-open');
      openBtn.setAttribute('aria-expanded', 'false');
      if (restoreFocus) openBtn.focus();
    }

    openBtn.addEventListener('click', function () {
      if (sidebar.classList.contains('open')) closeDrawer(true);
      else openDrawer();
    });
    if (closeBtn) {
      closeBtn.addEventListener('click', function () { closeDrawer(true); });
    }
    backdrop.addEventListener('click', function () { closeDrawer(true); });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && sidebar.classList.contains('open')) {
        closeDrawer(true);
      }
    });
    window.addEventListener('resize', function () {
      if (window.innerWidth > 960) closeDrawer(false);
    });
  }

  /* ---------- 3. Copy Helper & Code Blocks ---------- */
  function copyText(text, onDone) {
    function fallback() {
      var ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      var ok = false;
      try { ok = document.execCommand('copy'); } catch (e) {}
      document.body.removeChild(ta);
      return ok;
    }

    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(onDone, function () {
        if (fallback()) onDone();
      });
    } else if (fallback()) {
      onDone();
    }
  }

  function initCopyButtons() {
    var buttons = document.querySelectorAll('.code-block .copy-btn');
    Array.prototype.forEach.call(buttons, function (btn) {
      btn.addEventListener('click', function () {
        var block = btn.closest('.code-block');
        if (!block) return;
        var codeEl = block.querySelector('pre code') || block.querySelector('pre');
        if (!codeEl) return;

        var raw = codeEl.getAttribute('data-copy');
        if (!raw) {
          var clone = codeEl.cloneNode(true);
          var prompts = clone.querySelectorAll('.c-p');
          Array.prototype.forEach.call(prompts, function (p) { p.remove(); });
          raw = clone.textContent.replace(/\n+$/, '');
        }

        copyText(raw, function () {
          btn.textContent = 'Copied';
          btn.classList.add('done');
          clearTimeout(btn._copyTimer);
          btn._copyTimer = setTimeout(function () {
            btn.textContent = 'Copy';
            btn.classList.remove('done');
          }, 1500);
        });
      });
    });
  }

  /* ---------- 4. Tabbed Panels ---------- */
  function initTabs() {
    var boxes = document.querySelectorAll('[data-tabs]');
    Array.prototype.forEach.call(boxes, function (box) {
      var tabs = Array.prototype.slice.call(box.querySelectorAll(':scope > .tabs-bar [role="tab"]'));
      var panels = Array.prototype.slice.call(box.querySelectorAll(':scope > [role="tabpanel"]'));
      if (!tabs.length) return;

      function activate(index, focus) {
        tabs.forEach(function (tab, i) {
          var active = i === index;
          tab.setAttribute('aria-selected', active ? 'true' : 'false');
          tab.tabIndex = active ? 0 : -1;
        });
        panels.forEach(function (panel, i) {
          panel.hidden = i !== index;
        });
        if (focus) tabs[index].focus();
      }

      tabs.forEach(function (tab, i) {
        tab.addEventListener('click', function () { activate(i, false); });
        tab.addEventListener('keydown', function (e) {
          var next = -1;
          if (e.key === 'ArrowRight') next = (i + 1) % tabs.length;
          else if (e.key === 'ArrowLeft') next = (i + tabs.length - 1) % tabs.length;
          else if (e.key === 'Home') next = 0;
          else if (e.key === 'End') next = tabs.length - 1;
          if (next >= 0) {
            e.preventDefault();
            activate(next, true);
          }
        });
      });
    });
  }

  /* ---------- 5. Auto-Generated "On This Page" TOC & Anchor Copy ---------- */
  function initTOC() {
    var article = document.querySelector('.docs-article');
    var tocList = document.getElementById('toc-list');
    var tocAside = document.querySelector('.docs-toc');
    if (!article) return;

    var headings = Array.prototype.slice.call(article.querySelectorAll('h2[id], h3[id]'));
    if (!headings.length) {
      if (tocAside) tocAside.style.display = 'none';
      return;
    }

    var linksById = {};
    headings.forEach(function (h) {
      var id = h.id;
      var text = h.textContent.trim();

      var anchor = document.createElement('button');
      anchor.type = 'button';
      anchor.className = 'anchor-link';
      anchor.textContent = '#';
      anchor.setAttribute('aria-label', 'Copy link to ' + text);
      anchor.setAttribute('title', 'Copy section link');
      anchor.addEventListener('click', function () {
        var url = window.location.origin + window.location.pathname + '#' + id;
        if (window.history && window.history.replaceState) {
          window.history.replaceState(null, '', '#' + id);
        }
        copyText(url, function () {
          anchor.textContent = '✓';
          anchor.classList.add('copied');
          clearTimeout(anchor._t);
          anchor._t = setTimeout(function () {
            anchor.textContent = '#';
            anchor.classList.remove('copied');
          }, 1400);
        });
      });
      h.appendChild(anchor);

      if (tocList) {
        var li = document.createElement('li');
        var a = document.createElement('a');
        a.href = '#' + id;
        a.textContent = text;
        if (h.tagName === 'H3') a.className = 'toc-h3';
        li.appendChild(a);
        tocList.appendChild(li);
        linksById[id] = a;
      }
    });

    if (!tocList) return;

    var activeId = headings[0].id;
    function setActive(id) {
      if (!linksById[id]) return;
      activeId = id;
      Object.keys(linksById).forEach(function (k) {
        linksById[k].classList.toggle('active', k === id);
      });
    }
    setActive(activeId);

    if ('IntersectionObserver' in window) {
      var visible = {};
      var observer = new IntersectionObserver(function (entries) {
        entries.forEach(function (entry) {
          visible[entry.target.id] = entry.isIntersecting;
        });
        for (var i = 0; i < headings.length; i++) {
          if (visible[headings[i].id]) {
            setActive(headings[i].id);
            return;
          }
        }
      }, { rootMargin: '-76px 0px -65% 0px', threshold: 0 });

      headings.forEach(function (h) { observer.observe(h); });
    }

    var scrollTick = false;
    window.addEventListener('scroll', function () {
      if (scrollTick) return;
      scrollTick = true;
      window.requestAnimationFrame(function () {
        scrollTick = false;
        var current = headings[0].id;
        for (var i = 0; i < headings.length; i++) {
          if (headings[i].getBoundingClientRect().top <= 120) current = headings[i].id;
          else break;
        }
        if (current !== activeId) setActive(current);
      });
    }, { passive: true });
  }

  /* ---------- 6. Command-Palette Search Modal (Cmd+K / '/') ---------- */
  function escapeHTML(str) {
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function escapeRegex(str) {
    return str.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }

  function highlight(text, terms) {
    var safe = escapeHTML(text);
    if (!terms.length) return safe;
    var pattern = terms.map(escapeRegex).filter(Boolean).join('|');
    if (!pattern) return safe;
    var re = new RegExp('(' + pattern + ')', 'gi');
    return safe.replace(re, '<mark>$1</mark>');
  }

  function buildSearchModal() {
    var backdrop = document.createElement('div');
    backdrop.className = 'search-backdrop';
    backdrop.id = 'search-backdrop';
    backdrop.setAttribute('role', 'dialog');
    backdrop.setAttribute('aria-modal', 'true');
    backdrop.setAttribute('aria-label', 'Search documentation');
    backdrop.innerHTML =
      '<div class="search-modal">' +
        '<div class="search-input-row">' +
          '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>' +
          '<input type="search" id="search-input" class="search-input" placeholder="Search commands, flags, config keys, concepts..." autocomplete="off" spellcheck="false" aria-label="Search documentation">' +
          '<button type="button" class="search-esc" id="search-close">Esc</button>' +
        '</div>' +
        '<div class="search-results" id="search-results" role="listbox" aria-label="Search results"></div>' +
        '<div class="search-foot">' +
          '<div class="search-hints"><span><span class="kbd">↑</span> <span class="kbd">↓</span> navigate</span><span><span class="kbd">↵</span> open</span><span><span class="kbd">Esc</span> close</span></div>' +
          '<span id="search-count"></span>' +
        '</div>' +
      '</div>';
    document.body.appendChild(backdrop);
    return backdrop;
  }

  function initSearch() {
    var trigger = document.getElementById('search-trigger');
    if (!trigger) return;

    var isMac = /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || '');
    var kbdEl = trigger.querySelector('.kbd');
    if (kbdEl && !isMac) {
      kbdEl.textContent = 'Ctrl K';
    }

    var backdrop = buildSearchModal();
    var input = document.getElementById('search-input');
    var resultsEl = document.getElementById('search-results');
    var countEl = document.getElementById('search-count');
    var closeBtn = document.getElementById('search-close');
    var activeIdx = 0;
    var currentMatches = [];
    var opener = null;

    function getIndex() {
      return Array.isArray(window.MODEL_BUDDY_DOCS_INDEX) ? window.MODEL_BUDDY_DOCS_INDEX : [];
    }

    function scoreItem(item, query, terms) {
      var titleL = (item.title || '').toLowerCase();
      var pageL = (item.pageTitle || '').toLowerCase();
      var keysL = (item.keywords || '').toLowerCase();
      var bodyL = (item.body || '').toLowerCase();
      var score = 0;

      for (var i = 0; i < terms.length; i++) {
        var t = terms[i];
        var matched = false;
        if (titleL.indexOf(t) !== -1) { score += titleL.indexOf(t) === 0 ? 18 : 12; matched = true; }
        if (keysL.indexOf(t) !== -1)  { score += 9; matched = true; }
        if (pageL.indexOf(t) !== -1)  { score += 6; matched = true; }
        if (bodyL.indexOf(t) !== -1)  { score += 3; matched = true; }
        if (!matched) return 0;
      }

      if (titleL.indexOf(query) !== -1) score += 14;
      if (keysL.indexOf(query) !== -1) score += 8;
      if (!item.anchor) score += 2;
      return score;
    }

    function renderResults(rawQuery) {
      var index = getIndex();
      var query = (rawQuery || '').trim().toLowerCase();
      var terms = query ? query.split(/\s+/).filter(Boolean) : [];

      if (!query) {
        currentMatches = index.filter(function (it) { return !it.anchor; }).slice(0, 11);
      } else {
        var scored = [];
        for (var i = 0; i < index.length; i++) {
          var s = scoreItem(index[i], query, terms);
          if (s > 0) scored.push({ item: index[i], score: s });
        }
        scored.sort(function (a, b) { return b.score - a.score; });
        currentMatches = scored.slice(0, 14).map(function (x) { return x.item; });
      }

      activeIdx = 0;
      if (!currentMatches.length) {
        resultsEl.innerHTML = '<div class="search-empty">No matching documentation sections for <strong>' + escapeHTML(rawQuery) + '</strong>.</div>';
        countEl.textContent = '0 results';
        return;
      }

      var html = currentMatches.map(function (it, idx) {
        var href = it.url + (it.anchor ? '#' + it.anchor : '');
        var meta = it.anchor ? (it.pageTitle + ' · ' + it.section) : it.section;
        return (
          '<a class="search-item' + (idx === 0 ? ' active' : '') + '" role="option" aria-selected="' + (idx === 0 ? 'true' : 'false') + '" href="' + escapeHTML(href) + '" data-idx="' + idx + '">' +
            '<div class="search-item-top">' +
              '<span class="search-item-title">' + highlight(it.title, terms) + '</span>' +
              '<span class="search-item-cat">' + escapeHTML(meta) + '</span>' +
            '</div>' +
            '<div class="search-item-snippet">' + highlight(it.body, terms) + '</div>' +
          '</a>'
        );
      }).join('');

      resultsEl.innerHTML = html;
      countEl.textContent = query
        ? (currentMatches.length + (currentMatches.length === 1 ? ' result' : ' results'))
        : 'All 11 guides';

      var links = resultsEl.querySelectorAll('.search-item');
      Array.prototype.forEach.call(links, function (el, idx) {
        el.addEventListener('mouseenter', function () { setActiveResult(idx); });
        el.addEventListener('click', function () { closeSearch(false); });
      });
    }

    function setActiveResult(idx) {
      if (!currentMatches.length) return;
      activeIdx = (idx + currentMatches.length) % currentMatches.length;
      var items = resultsEl.querySelectorAll('.search-item');
      Array.prototype.forEach.call(items, function (el, i) {
        var on = i === activeIdx;
        el.classList.toggle('active', on);
        el.setAttribute('aria-selected', on ? 'true' : 'false');
        if (on) el.scrollIntoView({ block: 'nearest' });
      });
    }

    function openSearch() {
      opener = document.activeElement;
      backdrop.classList.add('open');
      document.body.classList.add('modal-open');
      input.value = '';
      renderResults('');
      setTimeout(function () { input.focus(); }, 10);
    }

    function closeSearch(restoreFocus) {
      if (!backdrop.classList.contains('open')) return;
      backdrop.classList.remove('open');
      document.body.classList.remove('modal-open');
      if (restoreFocus && opener && typeof opener.focus === 'function') {
        opener.focus();
      }
    }

    trigger.addEventListener('click', openSearch);
    closeBtn.addEventListener('click', function () { closeSearch(true); });
    backdrop.addEventListener('click', function (e) {
      if (e.target === backdrop) closeSearch(true);
    });

    input.addEventListener('input', function () {
      renderResults(input.value);
    });

    input.addEventListener('keydown', function (e) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setActiveResult(activeIdx + 1);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setActiveResult(activeIdx - 1);
      } else if (e.key === 'Enter') {
        var active = resultsEl.querySelector('.search-item.active');
        if (active) {
          e.preventDefault();
          var href = active.getAttribute('href');
          closeSearch(false);
          window.location.href = href;
        }
      } else if (e.key === 'Escape') {
        e.preventDefault();
        closeSearch(true);
      }
    });

    document.addEventListener('keydown', function (e) {
      var tag = (e.target && e.target.tagName) ? e.target.tagName.toLowerCase() : '';
      var inField = tag === 'input' || tag === 'textarea' || tag === 'select' || (e.target && e.target.isContentEditable);

      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (backdrop.classList.contains('open')) closeSearch(true);
        else openSearch();
      } else if (e.key === '/' && !inField && !e.metaKey && !e.ctrlKey && !e.altKey) {
        e.preventDefault();
        openSearch();
      } else if (e.key === 'Escape' && backdrop.classList.contains('open')) {
        closeSearch(true);
      }
    });
  }

  /* ---------- Boot ---------- */
  document.addEventListener('DOMContentLoaded', function () {
    initTheme();
    initDrawer();
    initCopyButtons();
    initTabs();
    initTOC();
    initSearch();
  });
})();
