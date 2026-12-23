/* ERP Design System (ADR-0085): the few behaviours plain CSS cannot do. No
   dependencies, no eval, no inline handlers or styles (the workspace's
   Content Security Policy refuses them): it is loaded as a file with the
   response's nonce. Every page works without it; it adds the theme switch,
   the navigation rail, the side bar's module and colour remembered, the search's
   shortcut, in-page tabs, dialogs, select-all, menus that close and chart
   tooltips. Icons are drawn by the server (ds.Icon), not here. */
(function () {
  'use strict';
  var root = document.documentElement;

  /* What the person chose on this browser: a preference, never business data. */
  function stored(key) { try { return window.localStorage.getItem(key); } catch (e) { return null; } }
  function store(key, value) { try { window.localStorage.setItem(key, value); } catch (e) { /* storage refused: the choice lasts for this page */ } }

  /* Before the page is drawn, so it never flashes in the other theme. */
  if (stored('erp-theme') === 'dark') root.setAttribute('data-theme', 'dark');
  if (stored('erp-nav') === 'rail') root.setAttribute('data-nav', 'rail');

  var tip;
  function showTip(text, x, y) {
    if (!tip) { tip = document.createElement('div'); tip.className = 'erp-chart-tip'; tip.setAttribute('role', 'status'); document.body.appendChild(tip); }
    tip.textContent = text; tip.hidden = false;
    var w = tip.offsetWidth, h = tip.offsetHeight, vw = root.clientWidth;
    var left = x + 12; if (left + w > vw - 4) left = x - w - 12; if (left < 4) left = 4;
    var top = y - h - 8; if (top < 4) top = y + 16;
    tip.style.left = left + 'px'; tip.style.top = top + 'px';
  }
  function hideTip() { if (tip) tip.hidden = true; }
  function tipTarget(node) { return node && node.closest ? node.closest('[data-tip]') : null; }

  function setTheme(dark) {
    root.setAttribute('data-theme', dark ? 'dark' : 'light');
    store('erp-theme', dark ? 'dark' : 'light');
    sync();
  }

  /* The side navigation is beside the page from 900px; below, the toggle is
     a plain link to it (the stylesheet shows it over the page). */
  function wide() { return window.matchMedia('(min-width: 900px)').matches; }
  function setRail(rail) {
    if (rail) root.setAttribute('data-nav', 'rail'); else root.removeAttribute('data-nav');
    store('erp-nav', rail ? 'rail' : 'full');
    sync();
  }

  /* The switches say what is chosen. */
  function sync() {
    var dark = root.getAttribute('data-theme') === 'dark', rail = root.getAttribute('data-nav') === 'rail', i;
    var themes = document.querySelectorAll('[data-erp-theme]');
    for (i = 0; i < themes.length; i++) { themes[i].hidden = false; themes[i].setAttribute('aria-pressed', dark ? 'true' : 'false'); }
    var navs = document.querySelectorAll('[data-erp-nav]');
    for (i = 0; i < navs.length; i++) navs[i].setAttribute('aria-expanded', rail ? 'false' : 'true');
  }

  function closeMenus(except) {
    var menus = document.querySelectorAll('details.erp-menu[open]');
    for (var k = 0; k < menus.length; k++) if (!except || !menus[k].contains(except)) menus[k].removeAttribute('open');
    return menus;
  }

  function click(e) {
    var theme = e.target.closest('[data-erp-theme]');
    if (theme) setTheme(root.getAttribute('data-theme') !== 'dark');
    var nav = e.target.closest('[data-erp-nav]');
    if (nav && wide()) { e.preventDefault(); setRail(root.getAttribute('data-nav') !== 'rail'); }
    var tab = e.target.closest('[data-erp-tabs] .erp-tab');
    if (tab && !tab.disabled) {
      var tabs = tab.parentNode.querySelectorAll('.erp-tab');
      for (var i = 0; i < tabs.length; i++) {
        var on = tabs[i] === tab; tabs[i].setAttribute('aria-selected', on ? 'true' : 'false');
        var panel = document.getElementById(tabs[i].getAttribute('aria-controls') || ''); if (panel) panel.hidden = !on;
      }
    }
    var opener = e.target.closest('[data-erp-open]');
    if (opener) { var d = document.getElementById(opener.getAttribute('data-erp-open')); if (d && d.showModal) d.showModal(); }
    var closer = e.target.closest('[data-erp-close]');
    if (closer) { var dlg = closer.closest('dialog'); if (dlg) dlg.close(); }
    var all = e.target.closest('[data-erp-select-all]');
    if (all) {
      var rows = all.closest('table').querySelectorAll('tbody tr');
      for (var j = 0; j < rows.length; j++) { var box = rows[j].querySelector('.erp-cell-check input'); if (box) { box.checked = all.checked; rows[j].setAttribute('aria-selected', all.checked ? 'true' : 'false'); } }
    }
    var rowBox = e.target.closest('tbody .erp-cell-check input');
    if (rowBox) rowBox.closest('tr').setAttribute('aria-selected', rowBox.checked ? 'true' : 'false');
    closeMenus(e.target);
  }

  document.addEventListener('pointermove', function (e) { var t = tipTarget(e.target); if (t) showTip(t.getAttribute('data-tip'), e.clientX, e.clientY); else hideTip(); });
  document.addEventListener('pointerleave', hideTip);
  document.addEventListener('focusin', function (e) { var t = tipTarget(e.target); if (t) { var r = t.getBoundingClientRect(); showTip(t.getAttribute('data-tip'), r.left + r.width / 2, r.top + 8); } });
  document.addEventListener('focusout', hideTip);
  document.addEventListener('click', click);
  /* The header's search: "/" (outside a field) or Ctrl/Cmd+K goes to it. */
  function typing(t) { return t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)); }
  document.addEventListener('keydown', function (e) {
    var find = document.querySelector('.erp-shell-search input');
    if (find && ((e.key === '/' && !typing(e.target) && !e.ctrlKey && !e.metaKey && !e.altKey) ||
        ((e.ctrlKey || e.metaKey) && !e.altKey && (e.key === 'k' || e.key === 'K')))) {
      e.preventDefault(); find.focus(); find.select(); return;
    }
    if (e.key !== 'Escape') return;
    var menus = closeMenus(null);
    for (var k = 0; k < menus.length; k++) { var s = menus[k].querySelector('summary'); if (s) s.focus(); }
  });

  /* The side bar's modules (details sharing a name, one open at a time
     without script): each summary says whether its module is open, and the
     module last opened on this browser opens again on a page of no module
     (the home page); a page of a module opens its own (the server). */
  var MODULES = 'details[name="erp-nav-module"]';
  function modules() {
    var all = document.querySelectorAll(MODULES), i, open = false, s;
    for (i = 0; i < all.length; i++) open = open || all[i].open;
    var kept = stored('erp-nav-module');
    for (i = 0; i < all.length; i++) {
      if (!open && kept && all[i].getAttribute('data-erp-module') === kept) all[i].open = true;
      s = all[i].querySelector('summary'); if (s) s.setAttribute('aria-expanded', all[i].open ? 'true' : 'false');
    }
  }
  document.addEventListener('toggle', function (e) {
    var d = e.target;
    if (!d.matches || !d.matches(MODULES)) return;
    var s = d.querySelector('summary'); if (s) s.setAttribute('aria-expanded', d.open ? 'true' : 'false');
    if (d.open) store('erp-nav-module', d.getAttribute('data-erp-module') || '');
    else if (stored('erp-nav-module') === d.getAttribute('data-erp-module') && !document.querySelector(MODULES + '[open]')) store('erp-nav-module', '');
  }, true);

  /* The side bar's colour, the person's (the fragment of their
     preferences gives it): kept on this browser so the next page has it
     before the fragment comes; the default is no attribute. */
  function sidebar(value) {
    var shell = document.querySelector('.erp-shell');
    if (!shell || !value) return;
    if (value === 'indigo') shell.removeAttribute('data-erp-sidebar'); else shell.setAttribute('data-erp-sidebar', value);
  }
  document.addEventListener('htmx:afterSettle', function () {
    var q = document.querySelector('[data-erp-sidebar-value]');
    if (!q) return;
    var v = q.getAttribute('data-erp-sidebar-value');
    store('erp-sidebar', v); sidebar(v);
  });

  function ready() { sync(); modules(); sidebar(stored('erp-sidebar')); }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', ready); else ready();
  /* htmx swaps a fragment in: its switches say what is chosen too. */
  document.addEventListener('htmx:afterSwap', sync);
})();
