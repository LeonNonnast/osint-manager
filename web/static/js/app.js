/*
 * OSINT Case Manager — minimal client-side enhancements.
 *
 * The page is intentionally written so that it works without any
 * JavaScript: every form is a plain HTML form that POSTs and the
 * server re-renders the page (or fragment) on success. This file
 * adds small progressive enhancements that activate only when
 * htmx has loaded. htmx itself ships as a separate vendored
 * library, not as part of this codebase.
 *
 * Current scope:
 *   - Auto-dismiss success notices after a short delay.
 *   - Confirm destructive actions (archive, deny).
 *   - Allow pressing Ctrl+Enter inside a textarea to submit the
 *     enclosing form.
 */
(function () {
  'use strict';

  function ready(fn) {
    if (document.readyState !== 'loading') fn();
    else document.addEventListener('DOMContentLoaded', fn);
  }

  ready(function () {
    // Auto-dismiss success notices after 4s.
    var notices = document.querySelectorAll('.alert.success');
    notices.forEach(function (n) {
      setTimeout(function () { n.style.opacity = '0'; }, 4000);
    });

    // Confirm destructive actions.
    document.querySelectorAll('form[data-confirm]').forEach(function (form) {
      form.addEventListener('submit', function (e) {
        var msg = form.getAttribute('data-confirm') || 'Are you sure?';
        if (!window.confirm(msg)) {
          e.preventDefault();
        }
      });
    });

    // Ctrl+Enter submits the enclosing form from any textarea.
    document.querySelectorAll('textarea[data-submit-on-ctrl-enter]').forEach(function (ta) {
      ta.addEventListener('keydown', function (e) {
        if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
          e.preventDefault();
          var form = ta.closest('form');
          if (form) form.requestSubmit ? form.requestSubmit() : form.submit();
        }
      });
    });
  });
})();
