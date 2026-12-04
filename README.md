<p align="center">
  <img src="assets/frostfall_no_bg_logo.png" alt="Frostfall logo" width="300">
</p>

# Frostfall

[![Release](https://img.shields.io/github/v/release/aquia-inc/frostfall)](https://github.com/aquia-inc/frostfall/releases)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

Accessibility testing for rendered web apps. Frostfall drives a headless browser,
runs [axe-core](https://github.com/dequelabs/axe-core) against your actual pages -
including the states behind clicks, like open modals and expanded menus - and
reports WCAG and Section 508 violations. Works as a local CLI and as a GitHub Action.

Sibling to [Emberfall](https://github.com/aquia-inc/emberfall): Emberfall smoke-tests
your HTTP APIs, Frostfall audits your UI. Same idea - a single static Go binary and
a declarative YAML config - pointed at the rendered DOM instead of the wire.

By default Frostfall **reports** violations without failing your build. Enforcement
is opt-in, and a baseline file means adopting it on a codebase with existing
violations doesn't nuke your CI on day one.

## Why Frostfall exists

If you build software for the federal government, accessibility is not a
nice-to-have. Section 508 makes it a legal requirement, agencies audit against
it, and a failed review can block your release. But when a developer sits down
to actually deal with it, the tooling landscape is genuinely confusing: a dozen
overlapping tools, most of them Node packages with different engines and
different opinions, browser extensions that only check the page you're looking
at, and Lighthouse scores that say 100 while a reviewer files findings against
the exact same page. Knowing *what to run, when, and what the output means for
your compliance posture* is a real problem, and most teams solve it with a
spreadsheet and somebody's memory.

Frostfall is our attempt to narrow that down to one tool with one workflow:

- **One binary, one config, no ecosystem to assemble.** No Node toolchain, no
  plugin matrix, no "which of the six axe wrappers do we use." Install it,
  point it at your app, get findings.
- **It tests what reviewers actually test.** Real rendered pages, including
  the states behind clicks - open modals, expanded menus, forms after a
  validation error. Most automated findings that surprise teams in a 508
  review live in those states, not on page load.
- **The output maps to how compliance work actually happens.** Existing
  violations get baselined as known debt instead of failing every build on
  day one. New violations fail loud. Fixed ones get pruned. The HTML report
  is something you can hand to a reviewer or attach to a POA&M without
  editing.
- **It fits both moments where accessibility work happens**: locally while
  you build, and in CI where it becomes a gate. Same config, same results.

What it deliberately does not claim: automated scanning covers roughly a third
to half of WCAG. No tool can verify that alt text is meaningful, that a screen
reader announces your flow sensibly, or that a human can complete your forms
with assistive technology. Frostfall exists to catch everything automation
*can* catch, continuously and early, so your manual testing time and your
reviewer's attention go to the problems that actually need a human.

We built it because we needed it on our own federal work, and Emberfall showed
us the shape a tool like this should take.

## Install

Homebrew:

```bash
brew tap aquia-inc/frostfall
brew install frostfall
```

From source:

```bash
go install github.com/aquia-inc/frostfall/cmd/frostfall@latest
```

Or download a release binary from the [releases page](https://github.com/aquia-inc/frostfall/releases).

Docker (the image bundles a pinned Chromium, so nothing else is needed).
Pass your uid so reports, screenshots, and baselines are writable on the
bind mount (the image's own user cannot write host-owned directories):

```bash
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:/work" \
  ghcr.io/aquia-inc/frostfall:v1 --serve dist --format html
# running-server mode against a server on your host needs host networking:
docker run --rm --network host --user "$(id -u):$(id -g)" -v "$PWD:/work" \
  ghcr.io/aquia-inc/frostfall:v1 --base-url http://localhost:5173
```

Frostfall needs a Chrome or Chromium. It finds your system install automatically
(GitHub Actions runners have one preinstalled); if none exists it downloads a
managed Chromium on first run. Override with `--browser-path`.

## Five-minute setup

**1. Generate a starter config** in your frontend project:

```bash
cd your-frontend-project
frostfall init
```

`init` detects your project type (Vite, Next.js, CRA, SvelteKit, Astro, or plain
static) and your package runner (yarn, pnpm, npm), and writes `.frostfall.yml`
with a matching server block and commented examples.

**2. Tell it where your app runs.** Open `.frostfall.yml` and pick exactly one
server mode:

```yaml
server:
  serve: ./dist                      # A: Frostfall serves a static build itself
  # baseUrl: http://localhost:5173   # B: scan a server you already run
  # command: yarn dev                # C: (planned) Frostfall starts the dev server
```

Mode A is best for CI - no dev server, and you scan the production bundle
instead of a dev build full of dev-only DOM. Mode B is best while developing:
keep your dev server running and point Frostfall at it. Command-line flags
`--serve` and `--base-url` override this block without editing the file.

**3. List your pages** under `tests:`. Start with a few routes:

```yaml
tests:
  - id: home          # stable name - used in output, filtering, and the baseline
    path: /
  - id: pricing
    path: /pricing
```

If your app uses a **hash router**, the route lives in the fragment - write
`path: "/#/users"`, not `/users` (a plain path would just render your root page).

**4. Run it:**

```bash
frostfall
```

That's a report - violations are printed, exit code is 0. Nothing fails until
you opt in (step 6).

**5. Add stateful tests** for the places page-load scans can't reach.
Accessibility bugs live in states: the open modal, the expanded menu, the form
after a validation error. Steps drive the page there:

```yaml
  - id: checkout-modal
    path: /cart
    scan: false                  # skip the initial page, scan only the modal
    steps:
      - click: "#open-checkout"
      - waitFor: "[role=dialog]" # wait for something that proves readiness
      - scan:
          label: modal-open
          scope: "[role=dialog]" # audit only the modal subtree
```

**6. Baseline, then enforce.** Accept the violations that already exist:

```bash
frostfall --update-baseline      # writes .frostfall-baseline.json - commit it
```

Then turn on enforcement in the config:

```yaml
defaults:
  expect:
    severity: serious            # exit 1 on NEW violations at this impact or worse
```

From now on, baselined violations are reported as known debt but never fail the
run - only new ones do. When you fix old ones, the report tells you to prune:

```
3 baselined violation(s) no longer occur — run --update-baseline to prune
```

## Config reference

Every key, with defaults. Unknown keys are an error (exit 2), not a warning -
a typo in an accessibility config means silently not scanning. `${VAR}` and
`${VAR:-default}` interpolate environment variables in any string value.

```yaml
version: 1                       # required, must be 1

name: my-app                     # optional: app identity for report headers.
                                 # When omitted, detected automatically from
                                 # GITHUB_REPOSITORY (CI), the git remote
                                 # origin (org/repo), or package.json name.

server:                          # where the app comes from - exactly one mode
  serve: ./dist                  # serve this directory on an ephemeral port
  spaFallback: true              # serve mode: unknown paths fall back to index.html
  baseUrl: http://localhost:5173 # or: scan an already-running server
  command: yarn dev              # or: spawn the dev server (planned, not yet implemented)

defaults:                        # applied to every test unless overridden
  standard: wcag21aa             # wcag2a | wcag2aa | wcag21a | wcag21aa | wcag22aa
                                 #   | section508 | best-practice
                                 # each expands to axe's cumulative tag set;
                                 # section508 = the 508 tag + WCAG 2.0 AA
  viewport: { width: 1280, height: 800 }
  waitFor: networkIdle           # page readiness: networkIdle | load | CSS selector
  settleTime: 500ms              # extra settle after waitFor (late paints, hydration)
  timeout: 30s                   # per-test budget: load + steps + scans
  rules:                         # per-rule toggles for every scan
    color-contrast: on
  keyboard: true                 # keyboard-audit every test's initial state,
                                 # discovered ones included (default off;
                                 # a test opts out with keyboard: false)
  frames: true                   # scan inside iframes (default true; see Iframes)
  expect:                        # ABSENT = report-only, always exit 0
    severity: serious            # fail on new violations at this impact or worse:
                                 #   minor | moderate | serious | critical
    maxViolations: 0             # tolerated count of failing violations (default 0)
    rules: [image-alt]           # also fail on these rule ids at ANY impact

auth:                            # optional: sign in before testing (see Auth below)
  setup:                         # a login flow, run through the normal steps
    path: /login
    steps:
      - fill: { "#email": "${A11Y_USER}" }
      - fill: { "#password": "${A11Y_PASS}" }
      - click: "button[type=submit]"
      - waitFor: "[data-testid=account-menu]"
  signedIn: "[data-testid=account-menu]"   # REQUIRED: a selector present on every
                                 # signed-in page and on no login page
  reuse: true                    # log in once, restore into every test (default)
  # storageState: .auth/state.json   # or: a Playwright storage-state file
  # attach: true                 # or: the session of your own signed-in Chrome,
                                 # with --browser-url (local runs only)
  # loginPath: /login            # optional, no default: the login URL, for clearer
                               # messages and so discovery skips it
  # allowedOrigins: ["https://login.example.com"]   # SSO providers a setup flow
                               # passes through (never excuses a test)

baseline: .frostfall-baseline.json   # known-debt file; see step 6 above

profiles:                        # named overlays for environment differences
  ci:                            # "ci" auto-applies in GitHub Actions
    server:                      # may override: server, defaults, baseline,
      serve: ./dist              # discover, auth - NEVER tests (one test list
    defaults:                    # for every environment, so coverage can't fork)
      expect:
        severity: serious

discover:                        # tuning for --discover (see Discovery below)
  maxDepth: 3                    # crawl depth from /
  maxPages: 100                  # caps pages scanned; signed in, it caps page
                                 # loads (dropped pages included)
  exclude: ["^/logout"]          # Go regexes matched against paths

tests:
  - id: home                     # required, unique; keep it stable - it is part
                                 # of every violation's baseline identity
    path: /                      # joined to the server's base URL (a leading / is
                                 # added unless the path starts with /, ? or #)
    # url: https://example.com/  # or an absolute URL (exactly one of path/url)
    scan: true                   # scan the initial state after load (default true)
    waitFor: "[data-testid=app]" # per-test readiness override
    rules:                       # per-test rule toggles (merged over defaults)
      color-contrast: off
    keyboard: true               # also run a keyboard audit on the initial
                                 # state (default false; see Keyboard audit)
    transcript: true             # also record a screen reader transcript of
                                 # the initial state (default false)
    auth: false                  # run without the configured auth: no session,
                                 # no login guard (public pages, signed-out states)
    frames: false                # keep this test's scans out of iframes
                                 # (default: defaults.frames, else true)
    expect:                      # per-test enforcement override
      severity: critical
    steps: []                    # see the step table below
```

Internationalized (IDN) hosts work in `server.baseUrl` (and `--base-url`), a
test's `url:` and `auth.allowedOrigins`. Frostfall compares them in punycode,
the form the browser uses, so messages print origins that way, as the browser
reports them: `café.example` appears as `xn--caf-dma.example`.

### Steps

Each step is one action. Deliberately small - enough to reach a state worth
scanning, not a general E2E framework.

| step | example | what it does |
|------|---------|--------------|
| `click` | `click: "#open-modal"` | wait for the selector, click it |
| `fill` | `fill: { "#email": "${TEST_EMAIL}" }` | focus, clear, type (fires input events); multiple fields run in document order |
| `press` | `press: Tab` | send a keyboard key (`Tab`, `Enter`, `Escape`, arrows...) - useful for testing keyboard reachability |
| `hover` | `hover: ".menu-trigger"` | mouse over (tooltips, hover menus) |
| `select` | `select: { "#country": "Canada" }` | choose an option in a `<select>` |
| `waitFor` | `waitFor: "[role=dialog]"` | wait for a selector, `networkIdle`, or `load` |
| `wait` | `wait: 500ms` | fixed sleep - escape hatch of last resort |
| `goto` | `goto: /settings` | navigate to another path mid-test |
| `scan` | `scan: { label: modal, scope: "[role=dialog]" }` | run the audit now; `label` names the scan point, `scope` limits it to a subtree, `rules` overrides per-scan |
| `keyboard` | `keyboard: { label: modal, scope: "[role=dialog]" }` | run a [keyboard audit](#keyboard-audit) now; `label` and `scope` as for `scan`, plus `maxTabs` and `rules` |
| `transcript` | `transcript: { label: modal, scope: "[role=dialog]" }` | record what a [screen reader would announce](#screen-reader-transcripts-and-focus-assertions) now; `label` and `scope` as for `scan` |
| `expectFocus` | `expectFocus: { within: "[role=dialog]", name: Close }` | [assert where focus is](#screen-reader-transcripts-and-focus-assertions): `within` a selector, with accessible `role` and `name`; at least one, all must hold |

A step that fails (selector never appears within the test timeout) is an
environment error (exit 3), not a violation.

`click` and `hover` work on web components whose controls live in shadow
DOM, open or closed (checked against VA.gov's `va-button`): select the
host element. A host with `display: contents` has no box to point at, so
the step fails at once; select an element inside it instead. If another
element covers the target, such as a cookie banner, a modal backdrop or an
iframe, the step waits for it to go and then fails at the test timeout,
naming the covering element (in an authenticated run, or after a `fill` or
`select`, by its built-in tag only). Steps act on the top-level document:
clicking inside an iframe's content is not supported.

If a page's results are flaky, replace `waitFor: networkIdle` with a CSS
selector that only exists when the page is genuinely ready - that is almost
always the fix.

### Keyboard audit

axe inspects the DOM; it cannot press keys. A keyboard audit does: it presses
Tab through the page until focus cycles back to where it started, then
reports what a keyboard user would hit. It is opt-in, so upgrading Frostfall
never fails a pipeline on findings nobody asked for. Turn it on for every
test, discovered ones included, with `defaults: { keyboard: true }` (a test
opts out with `keyboard: false`, and a test's own `keyboard` settings layer
over the default's `maxTabs` and `rules`); per test with `keyboard: true` (audits the
initial state); or with a `keyboard` step (audits the state the steps
reached - an open dialog, say):

```yaml
  - id: checkout
    path: /cart
    keyboard: true
    steps:
      - click: "#open-checkout"
      - waitFor: "[role=dialog]"
      - keyboard: { label: modal-open, scope: "[role=dialog]" }
```

| rule | impact | WCAG | fails when |
|------|--------|------|------------|
| `frostfall/keyboard-trap` | critical | 2.1.2 | Tab stops moving focus, or cycles through part of the page and never returns to where it began |
| `frostfall/focus-unreachable` | serious | 2.1.1 | a visible element in the tab order is never reached by Tab |
| `frostfall/focus-not-visible` | serious | 2.4.7 | nothing visibly changes around an element when it gains focus |
| `frostfall/focus-hidden` | serious | 2.4.3, 2.4.7 | focus lands on an element that is 1px or smaller, clipped, or off-screen |
| `frostfall/dialog-focus` | serious | 2.4.3 | a modal dialog is open but focus is outside it, or Tab moves focus out of it |

Findings are ordinary violations: they fingerprint, baseline, gate on
`expect`, and report to SARIF and the HTML report exactly like axe rules, and
toggle the same way (`rules: { frostfall/focus-not-visible: off }`). `scope`
limits which elements can be reported; the traversal still covers the whole
page, since focus order is a property of the whole page.

How the checks decide:

- **Visible focus** is judged from screenshots: each stop's region (the
  element, plus close-fitting wrappers where design systems draw input rings)
  is captured while focused and again after Tab moves on. A region that did not
  visibly change is re-checked on a second lap with a longer wait before it is
  reported, so focus effects that mount late (MUI's ripple inside a DataGrid
  row) are not mistaken for missing ones. Changes too faint to see - under
  about 5% in every channel - do not count as an indicator.
- **Modal dialogs** are `aria-modal="true"` elements and open modal
  `<dialog>`s, or a portal whose page siblings are all `aria-hidden`/`inert`
  (how MUI and Radix modals wall off the page). While one is open, only its
  contents count as reachable.
- **Focus guards** - the zero-size `tabindex="0"` sentinels focus traps use -
  are not expected to be reached.

An audit presses Tab once per stop, at roughly 150ms each, inside the test's
`timeout`: a page with 150 tab stops needs about 25 seconds, so raise
`defaults.timeout` (or a profile's) when auditing large pages. It leaves focus and scroll where
it found them, so steps after a `keyboard` step run against the state the
config reached. Returning focus to a dialog's trigger when it closes is
checked with [`expectFocus`](#screen-reader-transcripts-and-focus-assertions).

### Screen reader transcripts and focus assertions

A `transcript` records what a screen reader would announce, in reading order,
read from the browser's accessibility tree - the same roles, names, and
states JAWS, NVDA, and VoiceOver get:

```text
dialog "Answer history" (modal)
  heading "Answer history" (level 2)
  button "Close"
  checkbox "Remember me" (checked)
  button (no accessible name)
```

Transcripts are evidence for a reviewer, never pass/fail: they appear in the
text output, as collapsible sections in the HTML report, and in the SARIF
run's `properties.transcripts`. They are not a screen reader - no speech
rules or verbosity settings - so keep testing with a real one; they make it
quick to spot a missing name or a wrong state without launching one. A
transcript stops at 2000 lines; `scope` it to the part of the page under
review.

`expectFocus` turns focus management into a regression test. Each field set
must hold: `within` (focus is inside this selector), `role` and `name` (the
focused element's accessible role and name, as the transcript shows them).
A miss is a `frostfall/focus-expectation` violation (serious, WCAG 2.4.3)
that gates and baselines like any other, with a message saying where focus
actually is:

```yaml
  - id: delete-dialog
    path: /items
    scan: false
    steps:
      - click: "#delete"
      - waitFor: "[role=dialog]"
      - expectFocus: { label: open, within: "[role=dialog]" }   # focus moved in
      - transcript: { label: open, scope: "[role=dialog]" }
      - press: Escape
      - expectFocus: { label: closed, name: Delete }            # and came back
```

### Iframes

Scans reach into iframes. axe runs in the page and in every frame below it,
same-origin and cross-origin, nested frames included, and the results merge
into one set per scan point, so baselines, reports and `--gh-issues` treat a
violation inside a frame like any other. A finding's target names the path
to it, one selector per frame level joined with ` |> `:

```text
label at #payment-frame |> #card-number
```

The part before the first ` |> ` is the frame's element in the page; the
last part is the element inside the frame. Targets in the page itself are
unchanged, and so are their fingerprints: upgrading only adds findings for
content inside frames. A screenshot of a finding inside a frame shows the
frame's element in the page.

Turn it off for a test whose frames are out of your hands (a third-party
chat widget that only produces noise) with `frames: false`, or for every
test without a setting of its own, discovered ones included, with
`defaults: { frames: false }`. A test's own `frames` wins over the default.
To keep the top-document-only scans of earlier releases after upgrading,
pin it in the config:

```yaml
defaults: { frames: false }
```

- `scope` is a selector in the page, not inside a frame. A frame within the
  scope is scanned in full.
- A frame that cannot be reached, or does not answer within its own deadline
  (10 seconds, cut short by the test's `timeout`), is left out with a
  warning on stderr naming it, and the rest of the page is still scanned.
  The warning is not in the reports and does not change the exit code. A
  frame removed from the page mid-scan is left out the same way. In a run
  with `auth` configured the warning leaves out the error text, which can
  hold the frame's URL, and for a signed-in test it names the frame with
  attribute values dropped. A frame that hangs the page itself still uses
  up the test's `timeout`.
- A scan that left a frame out does not count as having checked the test's
  axe rules. Another, complete scan point in the same test still does, but
  a frame that is never reachable keeps every baselined axe finding of that
  test from going stale (and its issue from closing) until the frame is
  reachable again or the test sets `frames: false`.
- In a signed-in test, findings inside a frame get no screenshot: the
  picture would be the frame, often an identity provider's or a payment
  processor's.
- The Chrome Frostfall launches keeps frames of every origin in the page's
  process. Frames in a process of their own (browsers with site isolation
  on) are reached too, by attaching to them directly.
- Keyboard audits, screen reader transcripts and `expectFocus` stay in the
  page and do not enter frames yet.

## Command-line reference

```
frostfall [flags]          run the tests in the config
frostfall init             detect the project and write a starter .frostfall.yml
```

| flag | default | meaning |
|------|---------|---------|
| `--config PATH` | `.frostfall.yml`, then `frostfall.yml` | config file to use |
| `--base-url URL` | - | running-server mode: scan an already-running server (overrides the config's `server` block) |
| `--serve DIR` | - | static mode: serve DIR with the embedded file server (overrides `server`) |
| `--baseline PATH` | value of `baseline:` in config | baseline file location |
| `--update-baseline` | off | accept all current violations into the baseline and exit 0 |
| `--id REGEX` | - | run only tests whose id matches (Go regex) |
| `--path REGEX` | - | run only tests whose path matches (combines with `--id`) |
| `--discover` | off | crawl same-origin links from `/` and scan discovered pages in addition to configured tests |
| `--dry-run` | off | with `--discover`: print the discovered paths, one per line, and scan nothing |
| `--screenshots` | off locally, **on in GitHub Actions** | capture an element-cropped PNG of each new violation |
| `--no-screenshots` | off | disable screenshots even where they default on (GitHub Actions) |
| `--screenshot-dir DIR` | `frostfall-artifacts` | where screenshots are written |
| `--profile NAME` | `ci` in CI when defined, else none | apply a named profile overlay from the config; `none` forces the base config even in CI |
| `--browser-path PATH` | auto-detect | use this Chrome/Chromium binary instead of detection |
| `--browser-url URL` | - | scan with the session of a Chrome you started with `--remote-debugging-port` and signed in to: its DevTools address (`http://localhost:9222`) or `ws://` browser URL, on this machine only. Needs `auth.attach: true`; cannot be combined with `--browser-path`. See [Attach to your own Chrome](#attach-to-your-own-chrome) |
| `--format NAME` | `text` | report format: `text` (terminal), `html` (single-file report), `sarif` (GitHub code scanning), `json` (structured results), or `junit` (CI test dashboards). Text is always printed; the others are also written to `--output` |
| `--output PATH` | `frostfall-report.html` / `frostfall.sarif` / `frostfall.json` / `frostfall-junit.xml` | where to write the formatted report |
| `--gh-issues` | off | file/maintain GitHub issues for failing violations (CI; needs `GITHUB_TOKEN`, `GITHUB_REPOSITORY`) |
| `--gh-issues-dry-run` | off | print the issue actions without calling GitHub |
| `--validate` | off | check the config and exit (0 = valid, 2 = invalid) |
| `--verbose` | off | log page loads, steps, and scans to stderr |
| `--version` | - | print the frostfall and embedded axe-core versions |

In development, not yet functional: `--watch` (rescan on change).

The regex filters make the common CI split easy: a fast subset on pre-push or
PR checks, the full suite on merge - for example `--id 'smoke-.*'`.

### Exit codes

| code | meaning |
|------|---------|
| 0 | ran to completion, nothing broke the enforcement contract (report-only mode always exits 0) |
| 1 | new violations broke the configured `expect` contract |
| 2 | invalid config, including an `auth` block that is wrong (no `signedIn`, more than one of `setup`, `storageState` and `attach`, a missing or malformed storage-state file, a `url:` test off the app's origin without `auth: false`) and an unset `${VAR}`; also a `--browser-url` that is not on this machine, `--browser-url` with `--browser-path`, `--browser-url` without `auth.attach: true` or the reverse, an empty `--browser-url`, and any argument that starts with `-rod` |
| 3 | environment failure (browser, server unreachable, page load, step failure), including the auth guard (a test landed on the login page, another origin, or without the `signedIn` marker), the startup probe, a failed login flow, a `--browser-url` that nothing answers on, and an attached browser whose session could not be read from the app's own page |
| 129, 130, 131, 143 | attach mode only (`--browser-url`): the run was interrupted by SIGHUP, SIGINT (Ctrl-C), SIGQUIT or SIGTERM, and exited after closing what it had opened in the attached browser. The code is 128 plus the signal number, as a shell reports a process that signal killed; no report is written. A run without `--browser-url` keeps the default signal behavior |

Distinct codes mean CI can tell "the pages are broken" from "the tool couldn't
run".

## Output formats

`--format` picks the report written to `--output`, alongside the text summary
that always goes to stdout. The exit code is the same whatever the format.
`html` and `sarif` are covered in their own sections; `json` and `junit` are
for machines.

With auth configured, both carry the same redacted page URLs and scrubbed
selectors as every other format (see [Auth](#auth-scan-pages-behind-a-login)).
Neither ever prints a raw URL. In the GitHub Action, set `output:` next to
`format:` (its default is the HTML report's file name).

### JSON

```sh
frostfall --serve dist --format json --output frostfall.json
```

The complete result of a run, and the thing to assert against in integration
tests. Keys are camelCase, like the baseline file. Lists are `[]`, never
`null`. Tests and scan points are in run order, and violations within a scan
point are worst impact first, then rule, target, fingerprint, so equal runs
give equal files.

```json
{
  "schemaVersion": 1,
  "run": {
    "toolVersion": "1.7.0",
    "axeVersion": "4.10.3",
    "baseUrl": "http://127.0.0.1:41233",
    "standard": "wcag21aa",
    "mode": "enforcing (serious+)",
    "enforcing": true,
    "startedAt": "2026-11-16T09:30:00Z",
    "durationMs": 3716,
    "exitStatus": 1,
    "testsRun": 1,
    "totals": { "violations": 2, "new": 1, "flagged": 1, "baselined": 1, "stale": 0 }
  },
  "tests": [
    {
      "id": "home",
      "checks": ["axe", "keyboard"],
      "uncheckedRules": [],
      "scanPoints": [
        {
          "label": "initial",
          "pageUrl": "http://127.0.0.1:41233/",
          "violations": [
            {
              "ruleId": "image-alt",
              "impact": "critical",
              "tags": ["wcag2a", "wcag111", "section508"],
              "target": "#hero > img",
              "summary": "Ensure <img> elements have alternative text or a role of none or presentation",
              "help": "Images must have alternative text",
              "helpUrl": "https://dequeuniversity.com/rules/axe/4.10/image-alt?application=axeAPI",
              "fingerprint": "f784165ebae6dff8c9c1152f80ab8ba8",
              "baselined": false,
              "flagged": true
            }
          ]
        }
      ]
    }
  ],
  "stale": []
}
```

| field | meaning |
|-------|---------|
| `schemaVersion` | `1`. Bumped only when an existing field is renamed, removed, or changes meaning; new fields are additive, so ignore keys you do not know |
| `run.toolVersion`, `run.axeVersion` | the frostfall build and the embedded axe-core |
| `run.baseUrl`, `run.standard`, `run.mode`, `run.profile` | where the run pointed (redacted under auth), the conformance standard, the enforcement posture, and the profile when one applied |
| `run.enforcing` | `true` when an `expect` block (the default or a test's) can fail the build, `false` for a report-only run. A report-only run always has `exitStatus` 0 or an environment or config error |
| `run.startedAt`, `run.durationMs` | UTC start time (RFC 3339) and the run's length in milliseconds |
| `run.exitStatus` | **the pass/fail signal for scripts**: the exit code the process returns. 0 passed, 1 the gate failed on violations, 2 config error, 3 environment error. Gate on this, not on `totals.flagged` |
| `run.error` | `{ "testId", "message" }`, present only when the run stopped before it finished: an environment or config error, including one before any test ran (`testId` is then absent). Such a file has no `tests`: a run stops at the first test that cannot run, and what ran before it is not kept |
| `run.testsRun`, `run.totals` | tests run, and violation counts: all, `new` (not baselined), `flagged` (informational, see below), `baselined`, `stale` |
| `tests[].id` | the test id (tests have no separate name) |
| `tests[].checks` | the checks that ran: `axe`, `keyboard`, `expectFocus` |
| `tests[].uncheckedRules` | rules switched off, or not fully evaluated by a cut-short keyboard audit, every time their check ran. Their absence from `violations` is not a pass |
| `tests[].scanPoints[]` | one per labelled point in the test (`initial`, `step-2`, or a step's `label`); a scan, keyboard audit, and focus assertion sharing a label are one point. A clean point is listed with `"violations": []` |
| `scanPoints[].label`, `.pageUrl` | the point's label and the page URL it ran against |
| `scanPoints[].transcript` | screen reader transcript lines, when the point has one |
| `violations[].ruleId`, `.impact` | the rule (axe's, or `frostfall/...` for keyboard and focus findings) and `minor`/`moderate`/`serious`/`critical` |
| `violations[].tags` | the rule's axe tags (`wcag111`, `wcag2a`, `section508`, ...) |
| `violations[].target`, `.summary`, `.help`, `.helpUrl` | the stable selector, what is wrong, axe's remediation text, and its docs link |
| `violations[].fingerprint` | the identity the baseline matches on |
| `violations[].baselined`, `.flagged` | accepted debt; and the same informational serious-or-worse marker the text, HTML and SARIF reports use (never true when baselined). It is not the pass/fail signal: a report-only run, or one within `maxViolations`, has flagged violations and `exitStatus` 0 |
| `violations[].screenshotPath` | the element screenshot, when one was captured |
| `stale[]` | baseline entries that no longer occur: `fingerprint`, `testId`, `scanLabel`, `ruleId`, `stableTarget` (scrubbed like every other selector when auth is configured) |

When a run fails before it scans (the config does not load, the browser will
not start, the login fails), `json` and `junit` still write the report, over
whatever file was there, so an older passing report never stands in for the
failed run. The JSON then has `run.exitStatus` 2 or 3, `run.error`, and no
`tests`. If the config itself failed to load, the run has no contract to
describe: `run.mode` is `"unknown"` and `run.enforcing` is `false`, so scripts
should read `run.exitStatus`, not `enforcing`, to decide pass or fail. The
message in `run.error` is the one printed on stderr, except that with auth
configured the report's copy is redacted word by word: anything from a `?`,
or from a `#` that does not start the word, on is cut (so an id selector like
`#login` is kept), a word that still holds `=` or `@` or an unclosed bracket
becomes `[redacted]`, and selector values and URL paths are then cleaned the
way the rest of the report is. These runs still print `report written to
<path>` on stdout. The report is written in place, like the other formats: the
file keeps its mode, owner and links, a symlinked `--output` is written
through to its target, and `/dev/stdout` works. If the write fails partway,
no partial report is left to contradict the exit code: a regular file is
removed (or, behind a symlink, emptied), and a device or pipe is left alone.
In a run that fails before it scans, `text`, `html` and `sarif` leave their
file alone, and so does `--validate`. The one gap: a mistake in the flags themselves
(an unparsable flag, or an unknown `--format`) is rejected before the format
is known, so no report is written and an older file stays.

### JUnit

```sh
frostfall --serve dist --format junit --output frostfall-junit.xml
```

Standard JUnit XML for CI test dashboards: one `testsuite` per test, one
`testcase` per scan point (`name` is the scan label, `classname` the test id).

```xml
<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="frostfall" tests="2" failures="1" errors="0" time="3.716">
  <testsuite name="home" tests="2" failures="1" errors="0" skipped="0" timestamp="2026-11-16T09:30:00">
    <testcase name="initial" classname="home">
      <failure message="1 violation(s) counted against the gate" type="accessibility">image-alt (critical)
  target: #hero &gt; img
  summary: Ensure &lt;img&gt; elements have alternative text or a role of none or presentation
</failure>
      <system-out>page: http://127.0.0.1:41233/
</system-out>
    </testcase>
    <testcase name="modal" classname="home">
      <system-out>page: http://127.0.0.1:41233/
1 baselined violation(s)
</system-out>
    </testcase>
  </testsuite>
</testsuites>
```

- The file contains a `<failure>` **if and only if** the run exits 1 because
  of violations, so a dashboard is red exactly when the gate is. A testcase
  fails for the violations the exit code counts: at or above the enforced
  `severity` (or on an enforced rule), not baselined, under an enforcing
  contract. `maxViolations` is a run-level threshold: while the run's counted
  total is at or under it nothing fails, and once it is over, every testcase
  holding a counted violation fails.
- Everything else is information in the testcase's `system-out`: new
  violations in a report-only run, ones below the enforced severity, ones the
  `maxViolations` tolerance absorbs, a count of **baselined** violations, the
  page URL, and any screen reader transcript.
- An **environment error** (a test that cannot load, a login redirect) is an
  `<error>` on a testcase named `run` in that test's suite. An error before
  any test ran (browser, auth, config) goes in a suite named `run`. The run
  stops at the first such test, so the file holds only the error. (A test
  whose id is `run` shares that suite with such an error.)
- If the gate fails but no testcase can carry the failure (a negative
  `maxViolations` fails the gate even with zero violations), a `run` suite
  holds one failed testcase, `gate`, saying how many counted violations went
  over which limit.
- Text is escaped by `encoding/xml`: selectors containing `<`, `&`, quotes,
  or `]]>` are safe.

## Profiles: one config, different environments

Local runs and CI runs legitimately differ - scan a running dev server locally,
serve the production build in CI; report-only locally, enforce in CI. Profiles
express that in one file:

```yaml
server:
  baseUrl: http://localhost:5173   # local default: scan your running dev server

profiles:
  ci:
    server:
      serve: ./dist                # CI: scan the production build
    defaults:
      expect:
        severity: serious          # CI: fail on new serious+ violations
```

The `ci` profile applies automatically in GitHub Actions; use `--profile ci`
to test it locally or `--profile none` to suppress it in CI. Any other name
(`staging`, `nightly`) is available via `--profile NAME`.

A profile may override `server`, `defaults`, `baseline`, `discover`, and
`auth` - **never `tests`**. Overrides work in both directions: a profile can add
enforcement for CI, and a `local` profile under an enforcing base can relax
back to report-only with `expect: {}`. That restriction is the point: a second config file lets the
test list drift until CI silently covers less than local. With profiles, one
test list serves every environment by construction. Precedence is base config,
then profile, then command-line flags. If `profiles:` or the top level of the
config uses a YAML merge key (`<<`), profile names must be strings: quote one
that YAML would read as a number, date, boolean or null (`"2024":`), or the
config is rejected. Without a merge key such names load as they are.

A profile's `auth` replaces the top-level block as a whole, the way `server`
does; the two are never merged, so the profile restates `signedIn`, `loginPath`
and `allowedOrigins`. A profile cannot remove auth: `auth:` with no block,
`auth: null` or `auth: false` in any profile is a config error. The `ci` profile
is selected automatically in GitHub Actions, so a profile that dropped auth
would silently turn off the signed-in guard and the URL and selector
redaction for every CI run. Set `auth: false` on the tests that should run
signed out instead. See
[setup locally, storageState in CI](#setup-locally-storagestate-in-ci).

For values rather than structure, environment interpolation is often enough:
`baseUrl: ${APP_URL:-http://localhost:5173}`.

## Auth: scan pages behind a login

Most real apps put their interesting pages behind a login. Frostfall signs in
once and starts every test with that session. The smallest config that works:

```yaml
version: 1
server:
  baseUrl: http://localhost:3000
auth:
  setup:
    path: /login
    steps:
      - fill: { "#email": "${A11Y_USER}" }
      - fill: { "#password": "${A11Y_PASS}" }
      - click: "button[type=submit]"
      - waitFor: "[data-testid=account-menu]"
  signedIn: "[data-testid=account-menu]"   # on every signed-in page, on no login page
tests:
  - id: dashboard
    path: /dashboard
```

Run it with `A11Y_USER` and `A11Y_PASS` in the environment (an unset `${VAR}` fails
the run with exit 2, which matters for pull requests from forks, where secrets are
not passed). The rest of this section explains each part. A config sets exactly
one of `setup`, `storageState` and `attach` (more than one, or none, is exit 2),
and always sets `signedIn`. `attach` takes the session from a Chrome you signed
in to by hand; see [Attach to your own Chrome](#attach-to-your-own-chrome).

**`signedIn` (required).** A selector for something that exists on every
signed-in page and on no login page, such as `[data-testid=account-menu]`. After
each test's first navigation settles, Frostfall waits for it; if it is missing
the test fails as an environment error (exit 3) instead of being scanned. It is
required because a URL alone cannot tell a login page from the app: a login can
be rendered in place at the same URL, an identity provider's page lives on
another origin, and a route can be renamed. A marker in the page can. It must
be present on every page your tests load while signed in (use `auth: false` for
the ones that are public, below). The wait is up to 5 seconds, or a quarter of
`defaults.timeout` when that is under 20 seconds, so a missing session costs that
long, not the whole test timeout.

*Choosing it.* Pick a test id or element that only the signed-in app renders,
such as the account menu (`[data-testid=account-menu]`) or a piece of content
that needs the user. Do not use `main`, `nav`, `header` or a layout shell: those
render before authentication resolves, on the login page too, and the guard
would pass a login form. Frostfall checks your choice at startup; see
[the startup probe](#the-startup-probe).

**A login flow (`setup`).** Frostfall opens `setup.path`, runs the steps, and
captures what the login left behind: every cookie of the browser context
(`HttpOnly` ones included) plus the app origin's `localStorage` and
`sessionStorage`. Each test's fresh context gets that state before its first
navigation, so the page sees a signed-in session from its first request.

That is the example above; `reuse` (default `true`) is covered below.

A selector `defaults.waitFor` is ignored throughout setup (the first load and
every `goto` step use `load` instead), since it is usually something only
signed-in pages render. To wait for a page to hydrate, start the steps with an
explicit `- waitFor: "<selector>"`.

Setup steps are the interaction steps only (`click`, `fill`, `press`, `hover`,
`select`, `waitFor`, `wait`, `goto`). `scan`, `keyboard`, `transcript` and
`expectFocus` are rejected there. End the steps with a `waitFor` for something
only the signed-in app shows, so the capture happens after the login finished.

Frostfall checks that the flow worked: it must end on the app's origin, not on
the login page, with `signedIn` present. Otherwise setup fails with exit 3
instead of handing every test an empty session. A flow that finishes but leaves
no cookies or storage behind prints a `warning:` line even without `--verbose`.

With `reuse: true` the flow runs once, before the first test (and before
`--discover` crawls), and the state is restored into each test. With
`reuse: false` each test runs the flow itself inside its own context before
loading its page. That is slower and logs in once per test, so use it only
when the session cannot be shared (single-use tokens, per-session server
state). `--discover` honors it too: it logs in once per page it loads, up to
`discover.maxPages` loads, and each discovered test logs in again when it runs;
a warning at the start of the crawl says so. `reuse` only applies to `setup`.

**A storage-state file (`storageState`).** Point at a Playwright-compatible
storage-state JSON (`cookies` plus `origins[].localStorage`) captured
elsewhere, and Frostfall injects it the same way and skips the flow. This is
the path for CI when credentials should not be near this config. A relative
path resolves against the config file's directory. The file is read when the
config loads, so a missing or malformed one is a config error, and
`frostfall --validate` needs it to exist: write it first (see below). Cookies in
the file that have already expired are not sent; the browser would drop them
anyway, and the expired session then shows up as the guard below.

`loginPath` is the one optional key here: the URL a signed-out visitor lands on,
used for a clearer message when a test lands there and so that discovery skips
it (it is explained under the guard below).

```yaml
auth:
  storageState: .auth/state.json
  signedIn: "[data-testid=account-menu]"
  loginPath: /login   # optional
```

To produce the file with Playwright, log in once in a script and save the
context's state:

```js
await context.storageState({ path: '.auth/state.json' });
```

Playwright writes `cookies` and `origins[].localStorage`, which is what Frostfall
reads (it does not read `sessionStorage` or IndexedDB from the file).

#### Setup locally, storageState in CI

A config sets one of `setup`, `storageState` and `attach`, but a [profile](#profiles-one-config-different-environments)
can swap one for another: log in with the flow on a laptop and inject a file
captured by an earlier CI step, from one config and one test list.

```yaml
auth:                                # local: the login flow
  setup:
    path: /login
    steps:
      - fill: { "#email": "${A11Y_USER:-}" }
      - fill: { "#password": "${A11Y_PASS:-}" }
      - click: "button[type=submit]"
      - waitFor: "[data-testid=account-menu]"
  signedIn: "[data-testid=account-menu]"
  loginPath: /login

profiles:
  ci:
    auth:                            # CI: replaces the block above entirely
      storageState: .auth/state.json
      signedIn: "[data-testid=account-menu]"
      loginPath: /login
```

The `:-` empty defaults matter: `${VAR}` interpolation runs over the whole file
before a profile is applied, so with plain `${A11Y_USER}` a CI job that holds
only the state file would stop with exit 2 on variables for a setup flow it
never runs. The cost is local: an unset variable now fills an empty value
instead of failing the load. If the login flow then fails, its error ends by
naming the variables that were unset and filled empty (names only, never
values); a run that succeeds, or `--validate`, says nothing, since in CI they
are unset on purpose.

The selected profile's block gets every check a top-level one does, and its
errors name the profile (`profile "ci": auth.signedIn: required`). A profile
that is not selected is only checked for unknown keys and for removing auth,
like its other fields, so its `storageState` file need not exist on a laptop;
`frostfall --validate --profile ci` checks it, file included. The
literal-password warning covers every profile's `setup` steps, selected or
not.

**The guard.** On the app's origin, a test fails with exit 3 when `signedIn` is
absent. The login route is a second signal and gives a clearer message:

```
run error: test "dashboard": landed on the login page /login: the auth session was not applied or has expired
```

- **`loginPath` (optional, no default).** The path, relative to the base URL,
  that a signed-out visitor lands on. Landing there fails the test with a
  clearer message, and `--discover` never follows it. `setup.path` is not a
  default: it is often a protected page that bounces through your identity
  provider and back, which is not a login page. With a base URL of
  `http://host/app` a `loginPath` of `/login` means `/app/login`; a trailing
  slash on the base changes nothing. Hash-router routes count as part of the
  path, the same way discovery treats them, so `loginPath: "/#/login"` guards a
  HashRouter app, and a query on the hash route (`/#/login?redirect=/x`) is still
  the login route. If your login is rendered in place at the same URL as the
  app, leave it out: `signedIn` alone tells them apart.
- **No exemptions.** Every guarded test is checked the same way, including one
  whose own path is the login page. To test the login page itself, or any
  signed-out state, set `auth: false` on that test.
- **Other origins.** A test on the app's origin that ends up on any other origin
  was bounced somewhere, usually an identity provider, and fails as a redirect.
  `allowedOrigins` does not change that. The session's cookies are sent to every
  host a test loads, so with auth configured a test whose `url:` is not on the
  base URL's origin (`localhost` is not `127.0.0.1`) is a config error (exit 2)
  unless it sets `auth: false`. Only the tests a run selects (`--id`, `--path`)
  are checked. `--validate` runs the check when the base URL is known without
  starting anything (`server.baseUrl` or `--base-url`); with `serve:` the origin
  is an ephemeral port, so the check runs at scan time.
- **Later in the test.** The guard runs again before and after every `scan`,
  `keyboard`, `transcript` and `expectFocus` step, so a `goto` or click that
  walks into the login page, or a page that redirects while it is being
  checked, fails there, rather than reporting the login page's results. The
  check looks at where the page is once it is ready; an app that redirects a
  few seconds later is not caught between checks, so use a `waitFor` selector
  for those.

**Public pages and the login page: `auth: false`.** A test with `auth: false`
gets a fresh context with no session and no guard, for a public page, a
signed-out state, the login page itself, or a page on another origin. It is a
no-op without an `auth` block, and `auth: true` without one is a config error:

```yaml
tests:
  - id: pricing
    path: /pricing
    auth: false
```

Discovered tests use the configured auth. A page `--discover` finds that is not
signed in (it lands on the login page or another origin, or lacks the `signedIn`
marker) is dropped with a log line, and the crawl ends with `discover: dropped N
of M pages (not signed in)`, printed even when N is 0. The cause is one of two:
a public page, which you add as an explicit test with `auth: false`, or a
signed-in page that does not render the marker, in which case pick a marker
every signed-in page renders.

**SSO and `allowedOrigins`.** If sign-in goes through an identity provider on
another origin (Okta, Entra, Keycloak), list that origin so the setup flow may
pass through it, and so storage the provider keeps for the session is captured.
The flow must still finish back on the app, with `signedIn` present. An
Okta-style setup (the selectors are illustrative; use your provider's):

```yaml
auth:
  setup:
    path: /login
    steps:
      - click: "#sign-in-with-okta"                       # leaves the app for the provider
      - fill: { "#okta-signin-username": "${A11Y_USER}" }  # on the provider's origin
      - fill: { "#okta-signin-password": "${A11Y_PASS}" }
      - click: "#okta-signin-submit"
      - waitFor: "[data-testid=account-menu]"                # back on the app
  allowedOrigins: ["https://example.okta.com"]
  signedIn: "[data-testid=account-menu]"
```

Entries are absolute `http(s)` origins (no path); the host is lower-cased, an
internationalized host (`café.example`) written in punycode
(`xn--caf-dma.example`) as the browser reports it, and a default port dropped.
Frostfall captures the storage of the base origin and of
every allowed origin the flow visited. A setup that ends anywhere but the app's
origin fails with a message saying where it ended, which also catches a base URL
that redirects (to `https`, or to `www`): set `baseUrl` to the app's real origin.

**Timeouts.** With `reuse: false` the login flow has its own `defaults.timeout`
budget and the test's budget starts after it, so a slow login does not eat
into the test. The same holds for `--discover`, whose pages get 15 seconds
each apart from any login.

**Secrets.** Put credentials in environment variables and reference them as
`${A11Y_PASS}`. Frostfall prints a warning to stderr (it does not fail) when a
`fill` into a field whose selector contains `password`, `passwd` or
`type=password` has a literal value in the file. Setup steps are logged under
`--verbose` as the action and selector only, never the value, and error
messages never include a filled value. With auth configured, URLs in errors, logs and
reports (the report's Target line, and each result's page URL) are printed without
userinfo, query string, `;params` or fragment (a `#/hash-route` is kept), and a
path segment that looks like a secret is shown as `[redacted]`, so
`--base-url http://user:pw@host` and `setup.path: /login?token=...` cannot leak.
A path of your own is otherwise printed as written. The masking
also catches UUIDs and MongoDB ObjectIds, which look like tokens: they appear as
`[redacted]` in report URLs, and discovery skips links that contain them (it logs
how many).

For tests that use auth, axe's selectors are scrubbed before they are
fingerprinted or reported: every attribute value is dropped, whatever the
attribute, so `a[href="/dl?token=..."]` becomes `a[href]` and
`input[value="..."]` becomes `input[value]`. The selector is parsed, so quoted
values containing `]` or escaped quotes and escaped names (`button[\@click=...]`)
are handled, and nothing outside attribute brackets changes. The cost is that
elements which differ only in an attribute value share a fingerprint, and that a
signed-in test's fingerprints differ from an unauthenticated run of the same page
(so baseline entries made without auth do not carry over to it). A test with
`auth: false` is untouched, and so is a config without auth. A failing
`expectFocus` summary for such a test omits the focused field's value. The captured cookies and storage live only in memory for the run: they
are never written to disk, reports or logs. A `storageState` file is a
credential in itself; keep it out of version control (for example `.auth/` in
`.gitignore`).

**Screenshots and reports show signed-in pages.** The cookies and storage are
never written out, but what the signed-in pages display can be: element
screenshots of violations, the HTML report, and transcripts may contain account
data (names, emails, records), and a transcript records the visible values of
form fields. Screenshots are on by default under GitHub
Actions and written to `frostfall-artifacts/`, which you may then upload as a
build artifact. For a sensitive account, pass `--no-screenshots`, use a test
account with synthetic data, or do not upload the artifacts.

A failed login (a step times out, a selector is missing) stops the run with
exit 3 and a message naming the step: `auth setup: steps[1]: fill "#email": ...`.

**Credentials in CI.** The GitHub Action runs the binary in your job, so it
reads whatever environment the job has. Map secrets to variables at job level
(or workflow level) and reference them with `${...}` in the config:

```yaml
jobs:
  a11y:
    runs-on: ubuntu-latest
    env:
      A11Y_USER: ${{ secrets.A11Y_USER }}
      A11Y_PASS: ${{ secrets.A11Y_PASS }}
    steps:
      - uses: actions/checkout@v4
      - uses: aquia-inc/frostfall@v1
        with:
          base-url: https://staging.example.com
```

With the Docker image, pass the variables by name so the values stay out of the
command line and shell history:

```bash
docker run --rm --user "$(id -u):$(id -g)" -e A11Y_USER -e A11Y_PASS \
  -v "$PWD:/work" ghcr.io/aquia-inc/frostfall:v1 --base-url https://staging.example.com
```

To use a `storageState` from a CI secret, store the file's JSON in the secret
and write it to disk before the scan (and before anything that loads the config,
`--validate` included), through `env` (never interpolated into the script):

```yaml
- name: Write storage state
  env:
    FROSTFALL_STATE: ${{ secrets.FROSTFALL_STORAGE_STATE }}
  run: |
    mkdir -p .auth
    printf '%s' "$FROSTFALL_STATE" > .auth/state.json
    chmod 600 .auth/state.json
- uses: aquia-inc/frostfall@v1
```

If the secret holds the file base64-encoded, use `printf '%s' "$FROSTFALL_STATE" | base64 -d > .auth/state.json`.
For the Docker image, put the file under the directory you mount at `/work`;
the path in the config resolves against the config file as usual.

`--discover` crawls with the same session, so it sees the app and not the
login page, and it never follows what would end that session: with auth on it
skips paths that look like a logout (`/logout`, `/sign-out`, `/log_off`,
`/signoff`, matched case-insensitively) and the login page itself, on top of
your `discover.exclude`. A page that turns out to be the login page, another
origin, or unmarked when the crawl loads it is dropped rather than recorded as a
page. If the root page itself does that, the crawl fails the same way a test
does. Discovered paths become test ids in reports, baselines and issues, so with
auth on they are cleaned first, before your excludes and the login page exclusion
see them: a `?` in the path and `;params` are cut, and a hash route's query and
any nested fragment are dropped (`/#/home#access_token=...` becomes `/#/home`).
A link is skipped when its path still names a credential (`token=`,
`access_token`, `sig=`, `code=`, `password=`, `passwd=`, `key=`, `api_key`,
`apikey`, `session=`, `sessionid`, `ticket=`, `signature`, `x-amz-`, `auth=`,
`otp=`, matched case-insensitively, so a page called `/signature-pad` is skipped
too and goes in as an explicit test) or has a segment that looks like a secret: a
JWT (three base64url parts joined by dots), 32 or more hex characters, or 24 or
more base64url characters that carry a digit or mixed case and no recognizable
word (a slug like `release-notes-2024-summary` has words and is kept). The check
is a heuristic: it can miss a short or all-lowercase token, and it also skips
subtrees of opaque ids (UUIDs, ObjectIds), which is why the crawl logs how many
links it skipped (`discover: skipped N links that looked like they carry
credentials`). Without auth discovery output is unchanged.

`discover.maxPages` caps the pages scanned. Signed out that is the pages found.
Signed in it caps page loads, dropped pages included, since each load can cost a
login and a crawl whose pages keep being dropped must still stop.

### Attach to your own Chrome

This is a different thing from `--base-url`, which points Frostfall at a server
that is already running (running-server mode): attaching hands Frostfall a
browser that is already running, with you signed in.

Some logins cannot be scripted: MFA prompts, PIV or CAC smart cards,
Login.gov. Some apps are only reachable from inside an agency network. For
those, sign in by hand in a Chrome window and let Frostfall scan with that
window's session. This is for local runs; CI keeps using `setup` or
`storageState`, and the GitHub Action has no input for it.

> **Tests act on your real account.** Every test runs signed in as you. A test
> that clicks "sign out", or a `--discover` crawl that reaches a logout route the
> built-in exclusion misses, ends your own session, and an app that rotates
> refresh tokens may invalidate the one your window holds. Anything a test
> submits is submitted as you. Use a test account where you can.

**1. Start Chrome with a debugging port and a separate profile directory.**

```bash
# Linux
google-chrome --remote-debugging-port=9222 --user-data-dir="$HOME/.frostfall-chrome"

# macOS
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  --remote-debugging-port=9222 --user-data-dir="$HOME/.frostfall-chrome"
```

```powershell
# Windows (PowerShell). Start-Process finds Chrome wherever it is installed
# (Program Files, Program Files (x86), or %LOCALAPPDATA% for a per-user install).
Start-Process chrome -ArgumentList '--remote-debugging-port=9222', "--user-data-dir=$env:USERPROFILE\.frostfall-chrome"
```

The separate `--user-data-dir` is required: since Chrome 136,
`--remote-debugging-port` is ignored when Chrome runs on its default profile
directory ([Chrome's announcement](https://developer.chrome.com/blog/remote-debugging-port)).
It also keeps your everyday profile, and every site you are signed in to there,
out of reach. The directory is a profile of its own: the first time it is
empty, and it keeps your sign-ins for the next run.

*Microsoft Edge* is built on Chromium and is expected to work the same way,
separate profile directory included, but it has not been tested with Frostfall
yet:

```bash
# macOS
open -na "Microsoft Edge" --args --remote-debugging-port=9222 --user-data-dir="$HOME/.frostfall-edge"
```

```powershell
# Windows (PowerShell)
Start-Process msedge -ArgumentList '--remote-debugging-port=9222', "--user-data-dir=$env:USERPROFILE\.frostfall-edge"
```

**2. Sign in to the app in that window**, MFA and all.

**3. Configure attach and run.**

```yaml
auth:
  attach: true
  signedIn: "[data-testid=account-menu]"   # required, as for every auth source
  loginPath: /login                         # optional, as for every auth source
```

```bash
frostfall --browser-url http://localhost:9222
```

What happens: Frostfall connects to that Chrome and reads the session once,
from the browser's own profile, through one background tab that it closes
afterwards. It never navigates, closes, or reads the content of your own tabs.
(Any DevTools client, Frostfall included, can see the list of open tabs with
their addresses and titles; Frostfall compares their ids only, to know which
tabs are its own.)

- *The visit.* Chrome only reads an origin's storage, and only hands over a
  partitioned cookie, from a page on that origin, so the tab opens the app's
  base URL and each `allowedOrigins` root. Frostfall answers that request
  itself with an empty page, blocks every other request the tab makes, and
  bypasses any service worker the app registered: nothing is sent to the app,
  its code never runs, and nothing can redirect. Chrome still records the
  visit as a hidden history entry, left out of `chrome://history` and the
  address bar's suggestions, and not counted as typed (except on a host with
  no public suffix, such as `127.0.0.1` or an intranet name, that you never
  typed: there Chrome itself counts its first visit as typed so the address
  bar learns the host). The empty page has no title, so an entry you already
  have for that URL keeps its name and stays visible. Before the tab closes
  it is returned to a blank page with no history, so the origins it visited
  do not appear under "Recently closed" or in the profile's session files.
  If the app's own page cannot be opened, or its storage cannot be read, the
  run stops with exit 3 and says why, rather than scanning with part of the
  session.
- *History sync.* If that Chrome profile syncs history to a Google account,
  the hidden visit is synced like any other (Chrome's history sync does not
  leave out hidden or 404 visits). Another reason to use a dedicated profile.
- *Cookies.* Chrome is asked for the cookies it would send to the base URL
  and to each `allowedOrigins` root, so no other site's cookies are read.
  Frostfall checks them again by domain (a parent-domain cookie such as
  `.agency.gov` counts), path and `Secure` (only for an `https` origin). A
  partitioned cookie (CHIPS) is kept when its partition is that origin's own
  site, never one set while the app was embedded in another site. A cookie
  scoped to a deeper path is not sent to those URLs and is not carried over:
  for example Keycloak's `KEYCLOAK_IDENTITY` on `/realms/<realm>/`, or an app
  cookie on `/app/api` when the base URL is `/app`. If a session depends on
  one, use `setup` or `storageState`.
- *localStorage* is read from the same page. For the app's own origin a
  failure stops the run (above). For an `allowedOrigins` entry it is a
  `warning:` line naming the origin, and the run goes on without that
  origin's storage.

One line on stderr says what was taken, as counts:
`attach: using the session for https://app.agency.gov, https://login.agency.gov (5 cookies, 2 localStorage keys) from the browser at http://127.0.0.1:9222`.
From there a run is the same as with `storageState`: each test gets its own
private (incognito) context seeded with that session, and the `signedIn` guard,
the startup probe and URL and selector redaction all apply, so an expired
session stops the run with exit 3 instead of scanning the login page.

The test contexts open as windows in that Chrome while the run lasts. They may
sit behind your own window; Frostfall turns on Chrome's focus emulation in them,
so the keyboard audit and `expectFocus` see a focused page either way. Pages
present that Chrome's own user-agent, the one you signed in with. When the
tests finish, or when the run is interrupted (Ctrl-C, a closed terminal,
SIGTERM or SIGQUIT), Frostfall closes the windows and the tab it opened and
disconnects; that cleanup takes at most about 5 seconds, and a second Ctrl-C
skips it. Chrome stays open and signed in. An interrupted attached run exits
with 128 plus the signal number (130 for Ctrl-C) and writes no report.

**The rules.** `--browser-url` takes `http://localhost:PORT`,
`http://127.0.0.1:PORT`, `http://[::1]:PORT`, or the `ws://.../devtools/browser/...`
URL that `/json/version` lists as `webSocketDebuggerUrl`. Only a browser on
this machine can be attached to; any other host, or an empty value, is exit 2.
It cannot be combined with `--browser-path` (exit 2). The flag and
`attach: true` go together, in the auth block in effect after the profile:
either one without the other is exit 2, except that `--validate` checks an
`attach: true` config without the flag. An endpoint nothing answers on is exit
3, with a message that says how to start Chrome. Frostfall refuses any argument
that starts with `-rod` (exit 2): the go-rod library reads such arguments as
its own debug options, and one of those logs every cookie the browser holds.

**Is remote debugging allowed?** Managed Chrome can turn it off with the
[`RemoteDebuggingAllowed`](https://chromeenterprise.google/policies/#RemoteDebuggingAllowed)
policy. Start Chrome as in step 1 and open
[http://localhost:9222/json/version](http://localhost:9222/json/version) in any
browser. If it returns JSON, remote debugging is allowed. If nothing answers,
check `chrome://policy` (`edge://policy` in Edge) in that window, or ask
whoever manages your browser.

**Troubleshooting.**

- *The port never opens.* If a Chrome is already running on that
  `--user-data-dir`, the new command hands its window to that one, which was not
  started with the port, and exits. Close every window of that profile (or use
  another directory) and start it again. The exit 3 message says this too.
- *Private windows are disabled.* Each test runs in a private (incognito)
  context, so a policy that disables incognito or InPrivate
  (`IncognitoModeAvailability`) may stop the run from creating them. This is
  expected but not verified.

**Security.** While that Chrome runs with the debugging port open, any program
on this machine can control it, signed-in session included, with no password.
Chrome listens on localhost only by default; do not add
`--remote-debugging-address`. Use the dedicated profile only for scanning, and
close that Chrome when you are done. The `ws://` URL contains the browser's id,
which is as good as a key to it, so Frostfall prints only `ws://host:port` in
errors, `--verbose` logs and reports.

**What does not carry over.** `sessionStorage` belongs to a single tab, and
Frostfall does not read your tabs, so an app that keeps its session only in
`sessionStorage` (MSAL configured with `cacheLocation: "sessionStorage"`, for
example) starts every test signed out, and the guard stops the run with exit 3.
Use `setup` for such an app, or switch it to `localStorage`. IndexedDB is not
read either. A `Secure` session cookie on an app served over plain
`http://localhost` is not taken, and neither is a cookie scoped below the base
URL's path (see Cookies above); such an app starts signed out too, so serve it
over https or use `setup`.

**Attach locally, storageState in CI.** A profile can switch the auth source,
so one config attaches on a laptop and injects a state file in CI:

```yaml
auth:                                # local: your own signed-in Chrome
  attach: true
  signedIn: "[data-testid=account-menu]"

profiles:
  ci:
    auth:                            # CI: replaces the block above entirely
      storageState: .auth/state.json
      signedIn: "[data-testid=account-menu]"
```

Locally, run `frostfall --browser-url http://localhost:9222`. In GitHub Actions
the `ci` profile applies on its own and no browser URL is involved; passing
`--browser-url` while the `ci` profile is active is exit 2, because that block
does not attach.

### The startup probe

Before anything is scanned, Frostfall loads these pages in fresh contexts with no
session and no storage: the base URL, `loginPath` (when set), the setup page (in
setup mode), and the first explicit test that uses auth. With `attach: true`
the contexts are private ones in the attached Chrome, so your own session plays
no part in the probe. They load in parallel
with `load` readiness whatever `defaults.waitFor` is (waiting for the network to
go idle would run out the timeout on an identity provider's page that keeps a
request open), and the marker is waited for the same way the guard waits for it.
If `signedIn` matches on any of them, the run stops with exit 3 and says which
page.

Two things print a `warning:` instead of failing: a probed page that lands off
the app's origin (the root bouncing to your identity provider, say), where the
marker could not be checked, shown as one line however many pages bounced; and,
if no probed page loaded on the app's origin at all, that the marker could not be
verified as absent when signed out. A page that lands off the app's origin and
then fails to settle is still just that warning. A base URL that cannot be loaded
warns, since a run that never loads it does not need it; any other probed page on
the app that fails to load stops the run. When every selected test says
`auth: false` and `--discover` is off, there is nothing to sign in for, and the
probe and the login flow are skipped.

## Discovery: scan pages you didn't list

```bash
frostfall --discover
```

Crawls same-origin links breadth-first from `/` and scans every page it finds,
in addition to your configured tests. Explicit tests always win on a path
collision - discovery adds breadth, your hand-written tests keep the depth.

It understands real SPAs:

- **Hash routers** (`/#/users`) are treated as distinct pages, not collapsed
  into `/`.
- **Numeric route parameters** are deduplicated by shape: a data table linking
  to `/items/1` through `/items/1000` gets one representative scan, not a
  thousand.

With `auth` configured the crawl is signed in and skips logout-like paths and
the login page (see Auth above).

Discovered pages get generated test ids (`discovered:/#/users`) and use your
defaults. Two caveats: a crawler cannot reach the states behind clicks, so keep
modals and flows as explicit step tests. And discovered ids come from your
data - if a route slug changes when your database is reseeded, baseline entries
for it go stale. Treat discovery as a scout: run it periodically, then promote
interesting pages into explicit tests with stable ids. Gate CI on explicit
tests against seeded, deterministic data.

### Dry run: list pages without scanning

```bash
frostfall --discover --dry-run
```

Crawls exactly as `--discover` does (same `discover:` options, excludes,
`maxPages`, and signed-in handling) but runs no axe scan, keyboard audit,
screenshot, baseline check or issue sync. It prints one discovered path per
line on stdout, sorted, and nothing else there; the crawl's log lines and a
summary (`discovered N page(s), M not covered by an explicit test`) go to
stderr. Exit 0 on success, 2 for a config error (including `--dry-run` without
`--discover`, or with `--update-baseline`, `--gh-issues`, `--validate`, `--format`
or `--output`, none of which a path listing can use), 3 when the server or login
is unreachable. No baseline file is read.

The "not covered" count is against every test in the config, whatever `--id` or
`--path` select. Only a test with a `path:` covers a page: a test that uses an
absolute `url:` instead never counts as covering a discovered one, the same as in
a normal `--discover` run.

The lines are `path:` values, as a discovered test uses them, so promoting a
page into an explicit test is a paste:

```yaml
tests:
  - id: pricing
    path: /pricing   # from the listing
```

To flag routes your config does not list, diff the listing against the paths
in the config in CI. This needs [mikefarah/yq](https://github.com/mikefarah/yq)
(v4 syntax; the Python `yq` wrapper uses a different one), and tests that use an
absolute `url:` instead of `path:` are not compared, so a page one of them loads
shows up as found by the crawl:

```bash
frostfall --discover --dry-run 2>/dev/null | sort > discovered.txt
yq '.tests[].path | select(. != null)' .frostfall.yml | sort > listed.txt
comm -23 discovered.txt listed.txt   # found by the crawl, not in the config
```

With `auth` configured the crawl cuts queries, `;params` and hash payloads and
leaves out credential-looking links, and the listing then fails closed: a path
is printed only if it contains none of `%`, `?`, `;`, `&` or `=`, and no `#`
other than a single `#/` that starts a hash route. Any other path is skipped,
not printed and not counted as uncovered, and stderr says how many
(`skipped N path(s) that can't be listed safely ...`). An encoded credential
(`%253Ftoken%253D...`, any number of layers deep) is skipped that way, and so
is an ordinary page whose path has a literal `%`: signed in, `/100%` is skipped,
while `//x` and `/#/app/page` still print. A segment shaped like a token is
masked as `[redacted]`, and a test's `path:` is masked the same way before
coverage is counted, so a test of that page still covers its line. A plain
secret in an ordinary segment (`/a/s3cr3t`, or after `#/`) looks like any other
path to a character rule, so it is not caught, and neither is a lookalike of
`?` or `=` (fullwidth `？` or `＝`, or the Greek question mark U+037E), which is
plain text to the rule and falls under the same residual.

A path with an unprintable character in it would not print as the one line it
is: a newline splits it, a raw 8-bit byte (a link's `%9B` decodes to a terminal
CSI byte) or invalid UTF-8 can act on the terminal, and a bidi override (U+202E,
U+061C), another format character or a line separator (U+2028, U+2029)
reorders or breaks what is shown. Such a path is skipped signed in or out.
Signed out it is the only path the listing skips, and stderr says
`skipped N path(s) with unprintable characters (a newline would split the listing)`.

## Screenshots

```bash
frostfall --screenshots
```

Captures an element-cropped PNG of each new violation into `frostfall-artifacts/`,
referenced from the report. Seeing the actual low-contrast button beats reading
a CSS selector. On by default in GitHub Actions, off locally. Add the artifacts
directory to your `.gitignore`.

## HTML report

```bash
frostfall --screenshots --format html
```

Writes `frostfall-report.html`: a self-contained single file - styling inline,
screenshots embedded - made to be attached to a ticket or handed to a reviewer
with nothing else. It opens with the run date, target, standard, profile, and
tool versions, summary cards (new / baselined / fixed / tests run), then one
triage table: severity, rule (linked to the fix documentation), page, element,
and the evidence screenshot. Failing violations sort first, baselined ones sink
to the bottom dimmed. Print-friendly for the compliance binder.

## Baseline details

Violations are matched by a fingerprint designed to survive DOM churn - all of
these are normalized away:

- hashed class names (emotion/MUI `css-*`, styled-components, CSS modules)
- generated element ids and React `useId` attribute values
- sibling reordering (`:nth-child` is dropped when anything better identifies
  the element)

With auth, a test that uses it fingerprints a selector with its attribute values
dropped (see Auth), so elements that differ only in an attribute value are one
violation there, and its fingerprints differ from an unauthenticated run's.
Tests with `auth: false` keep their exact fingerprints.

The baseline records the axe-core version it was created with. When the binary
embeds a different axe version, Frostfall warns instead of reporting phantom
"new" violations; run `--update-baseline` to realign.

## GitHub Action

To scan pages behind a login, see [Auth](#auth-scan-pages-behind-a-login) for the
minimal config and for passing credentials to the action.

```yaml
- uses: aquia-inc/frostfall@v1
  id: frostfall
  with:
    serve: ./dist
    baseline: .frostfall-baseline.json
- uses: actions/upload-artifact@v4
  if: always()
  with:
    name: frostfall-report
    path: |
      frostfall-report.html
      frostfall-artifacts/
```

The action writes the HTML report by default and exposes job outputs
(`new-violations`, `baselined-violations`, `stale-baseline-entries`,
`tests-run`, `report-file`) so downstream steps can gate:

```yaml
- if: steps.frostfall.outputs.new-violations != '0'
  run: echo "::warning::${{ steps.frostfall.outputs.new-violations }} new accessibility violations"
```

The outputs, `report-file` included, are written only when the scan completes.
A run that fails before scanning (a bad config, an unreachable server) leaves
them empty, so the examples below upload explicit file paths rather than
`steps.<id>.outputs.report-file`.

### Inputs

| input | default | meaning |
|-------|---------|---------|
| `config` | empty | path to the config file; empty looks for `.frostfall.yml`, then `frostfall.yml` |
| `serve` | - | static mode: serve this build directory (overrides the config's `server` block) |
| `base-url` | - | running-server mode: scan an already-running server (overrides the config's `server` block) |
| `baseline` | - | path to the baseline file. Empty uses the config's `baseline:`, and falls back to `.frostfall-baseline.json` when that file exists (the pickup is announced on stderr). `none` ignores any baseline file |
| `format` | `html` | report format: `text`, `html`, `sarif`, `json` or `junit` |
| `output` | per format | where to write the report. Empty uses the CLI default for the format: `frostfall-report.html`, `frostfall.sarif`, `frostfall.json` or `frostfall-junit.xml` |
| `profile` | - | config profile to apply. Empty passes no flag, so the `ci` profile still applies automatically when the config defines one. `none` forces the base config |
| `id` | - | run only tests whose id matches this Go regex |
| `path` | - | run only tests whose path matches this Go regex (combines with `id`) |
| `discover` | - | `true` crawls same-origin links from `/` and scans the pages it finds in addition to configured tests. Anything other than `true`, `false` or empty fails the step |
| `screenshots` | - | empty keeps the default, which is on in Actions. `true` forces screenshots on, `false` turns them off. Anything else fails the step |
| `gh-issues` | `false` | `true` files and maintains GitHub issues for failing violations (the workflow needs `issues: write`). Only `true`, `false` or empty are accepted; anything else fails the step |

Each input maps to the CLI flag of the same name; see the
[command-line reference](#command-line-reference). The step exits with
frostfall's own exit code. Values may not contain line breaks: a value with a
CR or LF fails the step before any scan runs, which catches the trailing newline
a YAML `|` block adds. Within a line, values are passed verbatim with no
trimming, so leading or trailing spaces stay part of the value.

### Code scanning (SARIF)

For code scanning alerts, run a step with `format: sarif` and upload the file.
With no `output`, the report is written to `frostfall.sarif`. The upload needs
`security-events: write`:

```yaml
permissions:
  contents: read
  security-events: write
steps:
  - uses: aquia-inc/frostfall@v1
    id: frostfall
    with:
      serve: ./dist
      format: sarif
  - uses: github/codeql-action/upload-sarif@v3
    if: always() && steps.frostfall.outputs.report-file != ''
    with:
      sarif_file: frostfall.sarif
```

The SARIF file and the `report-file` output are both written only when the
scan completes, and that includes a scan that finds violations and exits 1. The
upload is gated on the output rather than on the file, so a run that stopped
early (a bad config, an unreachable server) has no output and skips the upload,
and a leftover `frostfall.sarif` from an earlier run is never uploaded. The
failed run reports its own error instead of a second one from the upload step.

Violations land in the **Security tab** as code scanning alerts (scanning
rendered pages, there is no source line to annotate, so no inline PR
annotations - the alert carries the page URL and selector). Alert identity is
the violation fingerprint, so alerts stay stable across runs instead of
churning. Baselined violations are omitted from the upload: known debt opens
no alerts, and baselining an existing violation closes its alert on the next
upload. In report mode the check stays green; add an `expect` block (or a
`ci` profile) when you want red builds.

### JUnit results

`format: junit` writes `frostfall-junit.xml` for CI test dashboards. Upload it
as an artifact so it survives a failing scan:

```yaml
- uses: aquia-inc/frostfall@v1
  with:
    serve: ./dist
    format: junit
- uses: actions/upload-artifact@v4
  if: always()
  with:
    name: frostfall-junit
    path: frostfall-junit.xml
    if-no-files-found: ignore
```

### Profiles

```yaml
- uses: aquia-inc/frostfall@v1
  with:
    serve: ./dist
    profile: staging
```

Leave `profile` empty to keep the automatic behavior: in Actions the `ci`
profile applies when the config defines one. `profile: none` forces the base
config even then.

### Running a subset

On pull requests, a fast pass over the tests whose id starts with `smoke-`:

```yaml
- uses: aquia-inc/frostfall@v1
  if: github.event_name == 'pull_request'
  with:
    serve: ./dist
    id: '^smoke-'
```

`id` and `path` are unanchored Go regexes (use `^` and `$` to anchor them); both apply when both are set. Set
`screenshots: 'false'` to skip the violation screenshots that Actions
captures by default.

### Versions and runners

Pin `@v1`. The action version is the tool version - there is no separate
version input to drift. `@v1` resolves to the newest release under that major
only, and every downloaded binary is sha256-verified against the release
checksums.

The action supports Linux and macOS runners. Windows binaries ship with every
release for local use, but the action's install step does not support Windows
runners yet.

## GitHub issues from CI

```bash
frostfall --gh-issues            # in CI: needs GITHUB_TOKEN + GITHUB_REPOSITORY
frostfall --gh-issues-dry-run    # print what would be filed, no credentials needed
```

Files one issue per rule per page (not per element - the same defect on seven
table rows is one bug), labeled `frostfall`, listing the affected selectors
and the fix link. Runs are idempotent: a hidden marker in each issue body
deduplicates across CI runs, so re-running never files duplicates. The
lifecycle goes both ways - a fixed violation gets a comment and its issue
closed, a recurrence reopens the old issue instead of filing a new one, and
filtered runs (`--id`) never close issues for pages they didn't scan. The
element list follows the latest run. When more elements start failing, the
body is rewritten with the current list and a comment names just the new ones;
when elements are fixed, the body is rewritten without a comment, and a
reopened issue gets its list refreshed too. If the list is unchanged the issue
is left alone, so the run link in the body only updates when the list does.
Because the body is regenerated whenever the list changes, put your own notes
in comments, not the body. A very long list is cut off with a line saying how
many elements are not shown, and later runs compare against the full set, not
the visible part. When a scan could not reach a frame of a page, that page's
issue only gains elements, and is never closed, since the missing ones may be
unchecked rather than fixed. An issue created during such a scan lists only
what that scan saw, so the next complete scan may announce the rest once.
Issues
without the marker are never touched, so hand-filed accessibility issues are
safe. Only violations that would fail an enforcing build are filed; baselined
debt is not. The workflow needs `issues: write` permission. Filing failures
are warnings - they never break the scan.

## How it compares

| | Frostfall | pa11y / pa11y-ci | Lighthouse CI | axe CLI |
|---|---|---|---|---|
| Engine | axe-core | HTML_CodeSniffer (axe optional) | axe-core (curated subset) | axe-core |
| Runtime | Go binary + system Chrome (managed download fallback) | Node + Puppeteer Chromium download | Node + Chrome | Node + WebDriver |
| Interaction states | steps with labeled, scoped scans per journey | per-URL action scripts, one scan per URL | none (page load only) | none |
| Regression model | fingerprint baseline: grandfather existing, fail on new, prune fixed | threshold counts | score budgets | none |
| SPA discovery | hash-router aware crawl, route-shape dedup | none | none | none |
| Reports | terminal, self-contained HTML with screenshots, SARIF | CLI, JSON, CSV, HTML | HTML, JSON | CLI, JSON |
| GitHub integration | code scanning alerts with stable identity, issue filing with lifecycle | via custom glue | status checks | via custom glue |

Where the others are ahead: pa11y has a decade of production use, a dashboard
project, and HTML_CodeSniffer's per-WCAG-criterion output that some auditors
prefer; Lighthouse CI tracks performance and SEO alongside accessibility and
has first-class score budgets. If your need is a performance-plus-accessibility score
trend, run Lighthouse CI next to Frostfall - the tools coexist cleanly.
Both run axe-core; Lighthouse enables a curated subset of its rules (including
some best-practice rules), while Frostfall runs the full ruleset for the WCAG
standard you configure, with per-rule control on top.

## What this does and doesn't cover

Frostfall automates the automatable part of accessibility conformance. axe-core
is the same engine behind Lighthouse's accessibility score and most accessibility tooling,
and running it against real rendered states - including keyboard-driven ones -
catches far more than static analysis; the keyboard audit adds the tab-order
and focus checks axe cannot make. But no automated tool verifies that alt
text is meaningful, that a screen reader announces things sensibly, or that a
human can actually complete your flows with assistive technology. Use Frostfall
to catch regressions continuously; keep manual testing for what it's uniquely
good at.

## About Aquia

Frostfall is built and maintained by [Aquia](https://www.aquia.us), a
service-disabled Veteran-owned small business (SDVOSB) that has worked on
security and modernization for federal agencies and state governments since
2021. Accessibility is a daily reality in that mission space: Frostfall grew
out of Section 508 compliance work on production federal systems - the same
team that turned CISA's zero trust maturity model into a working scoring
application for the Department of Health and Human Services - and its sibling
tool [Emberfall](https://github.com/aquia-inc/emberfall) covers the API side
of the same testing story.

## License

Apache-2.0
