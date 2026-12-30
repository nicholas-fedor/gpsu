// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// feed.js shows the state of the page's live stream in the live bar. It ends a
// stream that stays silent for data-feed-timeout milliseconds, and htmx then
// connects again. It also asks htmx to repeat a first connection that failed.
// htmx doesn't do that by itself.
(function () {
  "use strict";

  const feed = document.querySelector("[data-feed]");

  // A paused page and a signed-out page have no stream.
  if (!feed) {
    return;
  }

  const timeout = Number(feed.dataset.feedTimeout);

  // silence is the timer that runs out when no message comes.
  let silence;

  function show(state) {
    // An unchanged value stays untouched. A screen reader could repeat it.
    if (feed.dataset.feed !== state) {
      feed.dataset.feed = state;
    }
  }

  // expect gives the connection's next message its time to come.
  function expect(connection) {
    clearTimeout(silence);
    silence = setTimeout(function () {
      connection.reader?.cancel();
    }, timeout);
  }

  function isStream(element) {
    return element instanceof Element && element.hasAttribute("hx-sse:connect");
  }

  // retry repeats the first connection. The stream's hx-trigger waits before it.
  function retry(stream) {
    show("reconnecting");
    htmx.trigger(stream, "reconnect");
  }

  document.addEventListener("htmx:sse:before:connection", function (event) {
    if (event.detail.connection.attempt > 0) {
      show("reconnecting");
    }
  });

  // An open connection isn't live yet. The server can still fail to draw the
  // first message.
  document.addEventListener("htmx:sse:after:connection", function (event) {
    expect(event.detail.connection);
  });

  document.addEventListener("htmx:sse:after:message", function (event) {
    show("live");
    expect(event.detail.connection);
  });

  // The network failed before the first answer.
  document.addEventListener("htmx:error", function (event) {
    if (isStream(event.target)) {
      retry(event.target);
    }
  });

  // gpsu is stopping, or a proxy in front of it can't reach it. The answer's
  // error page would replace this one.
  document.addEventListener("htmx:before:response", function (event) {
    if (isStream(event.target) && event.detail.ctx.response.status >= 500) {
      event.preventDefault();
      retry(event.target);
    }
  });
})();
