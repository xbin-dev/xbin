# The app's writes of mobile screens (D348)

`input-*.json` are layout prefs as other clients leave them:

- `input-shell-test.json` — `layout()` of `hack/mobile-screens.test.mjs` (web
  screens, two mobile screens, a `#mobile:` folder item, a top-level key a
  v0.3.79 shell drops);
- `input-old-save.json` — what a v0.3.79 shell PUTs after loading a layout
  with a mobile screen (`TestPrefsLayoutMobileScreensSurviveOldShell`,
  internal/obs/prefs_test.go — the legacy fixture).

`out-*.json` are what the app's writer (`MobileLayout`, XbinCore) makes of
them, case by case (`MobileLayoutTests.goldens`). The Swift test requires
the writer to produce exactly these files (`XBIN_UPDATE_GOLDENS=1 swift
test --filter MobileLayoutTests` rewrites them: review the diff);
`hack/mobile-screens-app.test.mjs` (`make js-test`) loads them into the
frozen v0.3.79 shell and the current shell and holds them to the rules of
docs/protocol/workspace.md §Mobile screens.
