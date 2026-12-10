/* bases theme
   Preference is server-injected via data-theme-pref on <html>:
     "dark"  — always dark
     "light" — always light
     absent / "auto" — follow prefers-color-scheme

   The no-flash inline snippet in each <head> applies the resolved
   theme before first paint. This file wires up interactive controls
   and exposes window.basesTheme for the settings page. */

(function () {
  const root = document.documentElement;
  const mq = window.matchMedia('(prefers-color-scheme: dark)');

  function resolveTheme(pref) {
    if (pref === 'dark')  return 'dark';
    if (pref === 'light') return 'light';
    return mq.matches ? 'dark' : 'light';
  }

  function applyTheme(theme, animate) {
    if (animate) root.classList.add('theme-transitioning');
    if (theme === 'dark') {
      root.setAttribute('data-theme', 'dark');
    } else {
      root.removeAttribute('data-theme');
    }
    if (animate) setTimeout(() => root.classList.remove('theme-transitioning'), 300);
  }

  // Re-resolve when OS preference changes — only matters in auto mode
  mq.addEventListener('change', function (e) {
    const pref = root.getAttribute('data-theme-pref');
    if (!pref || pref === 'auto') {
      applyTheme(e.matches ? 'dark' : 'light', true);
    }
  });

  // Public API used by the settings page
  window.basesTheme = {
    setPref: function (pref) {
      if (!pref || pref === 'auto') {
        root.removeAttribute('data-theme-pref');
      } else {
        root.setAttribute('data-theme-pref', pref);
      }
      applyTheme(resolveTheme(pref), true);
    },
    getPref: function () {
      return root.getAttribute('data-theme-pref') || 'auto';
    }
  };

  // Legacy header toggle button — acts as a temporary light/dark override
  document.addEventListener('DOMContentLoaded', function () {
    document.querySelectorAll('[data-theme-toggle]').forEach(function (btn) {
      btn.addEventListener('click', function () {
        const isDark = root.getAttribute('data-theme') === 'dark';
        window.basesTheme.setPref(isDark ? 'light' : 'dark');
      });
    });

    // Settings page: intercept theme-option button clicks for instant visual
    // feedback and fire-and-forget server persistence.
    const hints = {
      auto:  'Following system preference',
      light: 'Always light, regardless of OS setting',
      dark:  'Always dark, regardless of OS setting',
    };

    document.querySelectorAll('.theme-picker .theme-option').forEach(function (btn) {
      btn.addEventListener('click', function (e) {
        e.preventDefault();
        const pref = btn.value; // 'auto', 'light', or 'dark'

        // Apply theme visually.
        window.basesTheme.setPref(pref === 'auto' ? null : pref);

        // Update active class and hint text.
        document.querySelectorAll('.theme-picker .theme-option').forEach(function (b) {
          const isActive = b.value === pref;
          b.classList.toggle('active', isActive);
          b.setAttribute('aria-pressed', isActive ? 'true' : 'false');
        });
        const hint = btn.closest('.setting-row').querySelector('.setting-hint');
        if (hint) hint.textContent = hints[pref] || hints.auto;

        // Update OS indicator.
        const osIndicator = document.getElementById('osIndicator');
        const osIndicatorText = document.getElementById('osIndicatorText');
        if (osIndicator && osIndicatorText) {
          const scheme = mq.matches ? 'dark' : 'light';
          osIndicatorText.textContent = 'OS: ' + scheme;
          osIndicator.setAttribute('data-scheme', scheme);
        }

        // Persist to server — fire-and-forget (failures silently ignored;
        // next full page load reflects server state).
        fetch('/settings', {
          method: 'POST',
          body: new URLSearchParams({ theme: pref }),
        });
      });
    });

    // Initialise OS indicator on settings page.
    const osIndicator = document.getElementById('osIndicator');
    const osIndicatorText = document.getElementById('osIndicatorText');
    if (osIndicator && osIndicatorText) {
      const scheme = mq.matches ? 'dark' : 'light';
      osIndicatorText.textContent = 'OS: ' + scheme;
      osIndicator.setAttribute('data-scheme', scheme);
      mq.addEventListener('change', function (e) {
        osIndicatorText.textContent = 'OS: ' + (e.matches ? 'dark' : 'light');
        osIndicator.setAttribute('data-scheme', e.matches ? 'dark' : 'light');
      });
    }
  });
})();
