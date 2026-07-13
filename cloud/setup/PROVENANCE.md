# Vendored onboarding engine — provenance

The `/setup` page reuses the Vector RTS (Robot-To-Smartphone) Bluetooth setup
engine. We did not write the Bluetooth/CLAD/crypto engine; we vendor it and own
the shell around it.

## Upstream

**Digital Dream Labs — `vector-web-setup`** (`rts-js/`), MIT licensed.
Copyright (c) 2019-2020 Digital Dream Labs. See `vendor/LICENSE`.
Repo: https://github.com/digital-dream-labs/vector-web-setup

The public `vector.techshop82.com` onboarding page is a *browserified build of a
fork* of that repo (the escape-pod variant, proven on this robot). Its build
hardcodes the escape-pod session token and bundles all `require()` modules into
one browser-loadable file.

## What we ship (hybrid)

Two representations of the same engine, on purpose:

- **Runtime (served):** `js/rts.js` — the pre-built browserified bundle scraped
  from `vector.techshop82.com/js/rts.js`. This is what the browser actually
  loads. We use the pre-built variant because it is the one proven on this exact
  robot (right RTS version + escape-pod token baked in) and needs no Node build
  toolchain in this Go repo.
- **Reference (NOT served):** `vendor/rts-js/*.js` — the upstream un-bundled
  source files, for reading, trust, and provenance. `vendor/LICENSE` is the MIT
  license that covers both. These are not loaded by the page.

Other served runtime assets (`js/sodium.js`, `js/jquery.min.3.3.1.js`,
`js/pterm.js`, `css/*`) are likewise scraped from the same page; `sodium.js` is
stock libsodium (trusted, not read).

## What we changed (the shell, ours to own)

- `js/env/endpoints.js` — retargeted at Talos (same-origin) so the engine's
  login POST hits Talos's `/sessions`, not techshop82. No third-party call on
  the authenticate path.
- `index.html` — the scraped page with asset paths retargeted to this layout and
  the auto-loading third-party fetches (Google Fonts, techshop82 logo) removed.
  The engine (`rts.js`) is untouched.

## Deferred (documented, not done)

- Visual trim to a strict 3-step flow. The DOM `container*` wizard is kept intact
  so the sealed bundle's `setPhase()` never hits a missing element; hiding the
  OTA / terminal / settings sections is a follow-up.
- Vendoring the `images/` referenced by the page (missing images render broken
  but are non-fatal).
- The inert click-triggered OTA option URLs and ssh-key link still point at
  techshop82; they never fire on the authenticate path.
