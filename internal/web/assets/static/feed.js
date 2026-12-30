// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// feed.js shows the state of the page's live stream in the live bar. It ends a
// stream that stays silent for data-feed-timeout milliseconds, and htmx then
// connects again. It gives each reconnect the same time to answer. It also asks
// htmx to start over after a first connection that failed or a reconnect that
// got no answer. htmx doesn't do that by itself.
(function () {
  "use strict";

  const feed = document.querySelector("[data-feed]");

  // A paused page and a signed-out page have no stream.
  if (!feed) {
    return;
  }

  const timeout = Number(feed.dataset.feedTimeout);

  // silence is the timer that runs out when gpsu sends nothing.
  let silence;

  function show(state) {
    // An unchanged value stays untouched. A screen reader could repeat it.
    if (feed.dataset.feed !== state) {
      feed.dataset.feed = state;
    }
  }

  // expect gives the connection's next answer or message its time to come. htmx
  // connects again after a canceled stream. It gives up after an aborted request.
  function expect(connection) {
    clearTimeout(silence);
    silence = setTimeout(function () {
      if (connection.reader) {
        connection.reader.cancel();
      } else {
        connection.abortController.abort();
      }
    }, timeout);
  }

  // expectReconnect waits until htmx sends the reconnect's request, and then
  // expects its answer. htmx waits up to 78 seconds first and fires no event when
  // it sends the request. It holds delayCanceller only during that wait.
  function expectReconnect(connection) {
    clearTimeout(silence);
    silence = setTimeout(function () {
      if (connection.delayCanceller) {
        expectReconnect(connection);
      } else {
        expect(connection);
      }
    }, 1000);
  }

  function isStream(element) {
    return element instanceof Element && element.hasAttribute("hx-sse:connect");
  }

  // retry starts over with a first connection. The stream's hx-trigger waits
  // before it.
  function retry(stream) {
    show("reconnecting");
    htmx.trigger(stream, "reconnect");
  }

  document.addEventListener("htmx:sse:before:connection", function (event) {
    if (event.detail.connection.attempt > 0) {
      show("reconnecting");
      expectReconnect(event.detail.connection);
    }
  });

  // htmx gave up on the stream while it was still on the page.
  document.addEventListener("htmx:sse:close", function (event) {
    if (event.detail.reason === "ended") {
      retry(event.target);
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

  // The network failed before the first answer, or the answer took too long.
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
