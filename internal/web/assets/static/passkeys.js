// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// passkeys.js runs the WebAuthn ceremony of each form marked with
// data-passkey="register" or data-passkey="authenticate". The form's submit
// first posts to its data-passkey-begin path for the ceremony's options. The
// browser then makes or uses the passkey. Its answer goes in the form's
// hidden response field, and the form submits as usual. The server decides
// what the page shows next. When the server forbids the ceremony with 403,
// the form submits without an answer. The server's page then says why. One
// reason is a page that expired. Any other failure to begin shows the form's
// element marked data-passkey-error. So does a ceremony that fails in the
// browser. A browser without WebAuthn hides every element marked
// data-passkey-needs.
(function () {
  "use strict";

  const browser = window.SimpleWebAuthnBrowser;

  if (!browser || !browser.browserSupportsWebAuthn()) {
    document.addEventListener("DOMContentLoaded", function () {
      for (const element of document.querySelectorAll("[data-passkey-needs]")) {
        element.hidden = true;
      }
    });

    return;
  }

  document.addEventListener("submit", async function (event) {
    const form = event.target;
    const kind = form.dataset.passkey;

    if (kind !== "register" && kind !== "authenticate") {
      return;
    }

    event.preventDefault();

    const failed = form.querySelector("[data-passkey-error]");

    if (failed) {
      failed.hidden = true;
    }

    try {
      const begin = await fetch(form.dataset.passkeyBegin, {
        method: "POST",
        credentials: "same-origin",
        headers: { "X-Csrf-Token": form.elements._csrf.value },
      });

      if (begin.status === 403) {
        form.submit();

        return;
      }

      if (!begin.ok) {
        throw new Error("begin: " + begin.status);
      }

      const optionsJSON = await begin.json();
      const answer = kind === "register"
        ? await browser.startRegistration({ optionsJSON: optionsJSON })
        : await browser.startAuthentication({ optionsJSON: optionsJSON });

      form.elements.response.value = JSON.stringify(answer);
      form.submit();
    } catch (error) {
      if (failed) {
        failed.hidden = false;
      }
    }
  });
})();
