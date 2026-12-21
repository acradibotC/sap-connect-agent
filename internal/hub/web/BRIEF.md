# Brief: the SAP Manager dashboard (React + UI5 Web Components)

You are building a new frontend for the hub's management page ("SAP Manager"). Work only inside `internal/hub/web/`. The Go side that serves your build is done (`internal/hub/web.go`); do not change Go files, `internal/hub/ui5.html` or `internal/hub/ui.html`.

## What exists today

- `internal/hub/ui5.html` (~1100 lines, OpenUI5 from a CDN) is the current page. **It is the functional spec**: every feature, text, check and error message there must exist in the new page. Read it fully before starting.
- The page talks to the local hub through a JSON API on the same origin. Routes and handlers: `internal/hub/ui.go` (systems, test, packages, toggle, credcache, wincred, import, settings), `internal/hub/ui_projects.go` (projects, rules, check, chat, upload, usage, proposals), `internal/hub/ui_settings.go`, `internal/hub/pickfolder.go`, `internal/hub/chat.go` (chat streams NDJSON/SSE-like events: read how ui5.html consumes it).
- Every `/api/*` call needs header `X-Hub-Key: <key>`. The key arrives in the address fragment `#k=<key>`; read it the way ui5.html does. Errors come back as `{"error": "..."}` with a non-2xx status.

## What to build

A dashboard with navigation on the left, in **React 19 + TypeScript + Vite 6 + `@ui5/webcomponents-react` v2** (Fiori Horizon theme, light and dark, following the theme setting the page already has). Node on this machine is 20.12: pick versions that run on it.

Layout:
- **ShellBar** on top: "SAP Manager", the hub build (from `/api/ping`), KeePassXC paired/not paired, a search over systems.
- **SideNavigation** on the left, collapsible: Overview, Connections, Projects, Import from Claude settings, Settings. Language (Vietnamese, English, Japanese) and theme at the bottom.
- **Overview**: cards with counts (systems active / off / read only; last test OK / failed / never tested), a list "needs attention" (never tested, last test failed, writes allowed in any package `*`, no password saved for a Windows Credential Manager system), and the latest tests with their time.
- **Connections**: systems grouped as in ui5.html (cloud / on-premise), filterable; selecting one opens its details beside the list (FlexibleColumnLayout or a split view). Every action of ui5.html: test, active and read-only switches, edit (same dialog fields and checks, including the Windows password field that posts to `/api/wincred` and is never part of the system object), remove, forget logon, delete saved password, allowed packages picked from the system.
- **Projects**: everything the Projects tab has today: list, add (with the Browse button calling `POST /api/pickfolder`), remove, rules with their switches, the name check, the chat with proposals to accept or decline, file upload, token usage by period.
- **Import** and **Settings**: as today.

Texts: keep the existing Vietnamese → [English, Japanese] dictionary from ui5.html (move it to a module; Vietnamese is the key and the default).

## Rules (do not break)

1. **No network outside the page's origin.** No CDN, no web fonts from the internet, no analytics. Everything is bundled. The page is served with CSP `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self' data:; img-src 'self' data:; connect-src 'self'`: no inline scripts, no `eval`.
2. **Passwords**: never stored in state that outlives the dialog, never in localStorage/sessionStorage, never logged, never put in a URL. Clear the field after sending.
3. The key `#k=` is read once as ui5.html does; never log it or send it anywhere but the `X-Hub-Key` header.
4. Vite `base` is `/next/`; the build goes to `internal/hub/web/dist/` and **the built `dist/` is committed** (the Go build embeds it; CI has no Node). `dist/index.html` must exist after the build.
5. Do not start the real hub and do not call any SAP system. Develop against mocks: a small mock layer (fixtures shaped like the real JSON, read from the Go handlers) enabled only in `npm run dev`.
6. Commit locally on the current branch `feat/hub-dashboard` in small commits with English messages. **Never push.** Do not touch files outside `internal/hub/web/`.

## Done when

- `npm ci && npm run build` in `internal/hub/web` passes and writes `dist/`; `npm test` (Vitest: the API client sends the key and turns `{"error"}` into an exception; the dictionary has all three languages for every key) passes.
- From the repo root, `go build ./cmd/vsp` and `go test ./internal/hub` pass.
- Every feature of ui5.html is reachable in the new page (list them in `internal/hub/web/README.md` as a checklist with where each one lives).
- Your final answer lists: what was built, what is missing or differs from ui5.html, the commands you ran and their results, and any question you have.
