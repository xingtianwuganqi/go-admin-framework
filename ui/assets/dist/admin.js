/* Go Admin Framework — progressive enhancement.
 * No inline scripts, no eval, no third-party origins.
 */
(function () {
  "use strict";

  function onReady(fn) {
    if (document.readyState === "loading") {
      document.addEventListener("DOMContentLoaded", fn);
    } else {
      fn();
    }
  }

  onReady(function () {
    if (window.htmx) {
      // Only explicit, local requests; no eval and no script tag processing.
      window.htmx.config.selfRequestsOnly = true;
      window.htmx.config.allowEval = false;
      window.htmx.config.allowScriptTags = false;
      window.htmx.config.historyCacheSize = 0;
      window.htmx.config.includeIndicatorStyles = false;
      // Swap validation/conflict fragments (422/409); never swap other errors.
      window.htmx.config.responseHandling = [
        { code: "204", swap: false },
        { code: "422", swap: true },
        { code: "409", swap: true },
        { code: "[23]..", swap: true },
        { code: "[45]..", swap: false, error: true }
      ];
      window.htmx.config.globalViewTransitions = false;
    }

    var body = document.body;
    var toggles = document.querySelectorAll("[data-drawer-toggle]");
    for (var i = 0; i < toggles.length; i++) {
      toggles[i].addEventListener("click", function () {
        body.classList.toggle("nav-open");
        var open = body.classList.contains("nav-open");
        this.setAttribute("aria-expanded", open ? "true" : "false");
      });
    }
    var scrim = document.querySelector(".nav-scrim");
    if (scrim) {
      scrim.addEventListener("click", function () {
        body.classList.remove("nav-open");
      });
    }
    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape") {
        body.classList.remove("nav-open");
        for (var j = 0; j < toggles.length; j++) {
          toggles[j].setAttribute("aria-expanded", "false");
        }
      }
    });

    // Prevent accidental double submission of ordinary forms.
    document.addEventListener("submit", function (event) {
      var submitter = event.submitter;
      if (!submitter || submitter.hasAttribute("data-no-disable")) {
        return;
      }
      window.setTimeout(function () {
        if (submitter && !submitter.disabled) {
          submitter.disabled = true;
          submitter.setAttribute("aria-disabled", "true");
        }
      }, 0);
    });

    // Keep focus visible after HTMX swaps (accessibility requirement).
    document.body.addEventListener("htmx:afterSwap", function (event) {
      var target = event.detail && event.detail.elt;
      if (!target || !target.querySelector) {
        return;
      }
      var focusTarget = target.querySelector("[data-autofocus]") || target.querySelector("h1") || target;
      if (focusTarget && typeof focusTarget.focus === "function") {
        if (!focusTarget.hasAttribute("tabindex") && focusTarget.tagName !== "H1") {
          focusTarget.setAttribute("tabindex", "-1");
        }
        focusTarget.focus({ preventScroll: false });
      }
    });

    function showHTMXError(message) {
      var box = document.getElementById("admin-htmx-error");
      if (!box) {
        return;
      }
      box.textContent = message;
      box.hidden = false;
    }

    document.body.addEventListener("htmx:responseError", function (event) {
      var xhr = event.detail && event.detail.xhr;
      if (!xhr) {
        return;
      }
      if (xhr.status === 401) {
        return; // HX-Redirect handles expired sessions.
      }
      var requestID = xhr.getResponseHeader("X-Request-ID") || "";
      var suffix = requestID ? " Request ID: " + requestID : "";
      showHTMXError("The request failed (" + xhr.status + ")." + suffix);
    });

    document.body.addEventListener("htmx:sendError", function () {
      showHTMXError("Network error. Check your connection and try again.");
    });

    document.body.addEventListener("htmx:beforeRequest", function (event) {
      var elt = event.detail && event.detail.elt;
      if (elt && elt.setAttribute) {
        elt.setAttribute("aria-busy", "true");
      }
    });
    document.body.addEventListener("htmx:afterRequest", function (event) {
      var elt = event.detail && event.detail.elt;
      if (elt && elt.removeAttribute) {
        elt.removeAttribute("aria-busy");
      }
    });
  });
})();

/* Confirmation for destructive forms. Kept in the external asset for CSP. */
(function () {
  "use strict";
  document.addEventListener("submit", function (event) {
    var form = event.target;
    if (!form || !form.getAttribute) {
      return;
    }
    var message = form.getAttribute("data-confirm");
    if (message && !window.confirm(message)) {
      event.preventDefault();
    }
  });
})();
