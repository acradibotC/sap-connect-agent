# SAP Manager Dashboard (`internal/hub/web`)

React 19 + TypeScript + Vite 6 + `@ui5/webcomponents-react` v2 frontend for the local SAP Hub management page, served by `internal/hub/web.go` at `/next/`.

All scripts, styles, fonts, and SAP icons are bundled into `dist/` with no external CDN requests, satisfying the hub's strict CSP (`default-src 'self'; script-src 'self'; ...`).

## Commands

Run from `internal/hub/web`:

```bash
npm ci              # install exact dependencies
npm run dev         # start Vite dev server with local dev-only API mocks
npm test            # run Vitest unit tests
npm run build       # type-check and build dist/ (embedded by Go)
```

## Feature Checklist (Parity with `internal/hub/ui5.html`)

- [x] **Access key (`#k=`) & API error handling**: Read once from URL hash, sent only via `X-Hub-Key`, missing-key alert, non-2xx `{"error"}` handling — [`src/api/key.ts`](src/api/key.ts), [`src/api/client.ts`](src/api/client.ts), [`src/App.tsx`](src/App.tsx)
- [x] **Top ShellBar**: "SAP Manager" title, hub build from `GET /api/ping`, KeePassXC paired/not-paired status, global search over systems, sidebar toggle — [`src/App.tsx`](src/App.tsx)
- [x] **Collapsible SideNavigation**: Overview, Connections, Projects, Import from Claude settings, Settings, plus Language & Theme pickers pinned at bottom — [`src/App.tsx`](src/App.tsx)
- [x] **Overview dashboard**: KPI cards (active / off / read-only; last test OK / failed / never tested), Needs attention list (never tested, last test failed, wildcard `*` writes, missing Windows Credential Manager password), Latest tests with timestamps — [`src/views/OverviewView.tsx`](src/views/OverviewView.tsx)
- [x] **Connections list & split detail view**: Grouped by Cloud / On-premise, text & group filtering, 40% (min 320px) list + split detail pane with 3-line ellipsis rows, registry file footnote — [`src/views/ConnectionsView.tsx`](src/views/ConnectionsView.tsx)
- [x] **System status chips & actions**: ADT / SAP GUI badges, auth method, allowed packages / read-only / transport / SQL chips, active (`disabled`) and `readOnly` switches (`POST /api/toggle`), Test connection (`POST /api/test`), Remove (`DELETE /api/system`) — [`src/views/ConnectionsView.tsx`](src/views/ConnectionsView.tsx), [`src/App.tsx`](src/App.tsx)
- [x] **KeePassXC credential cache & Windows Credential Manager controls**: Expiry status and Forget logon (`POST /api/credcache/forget`), saved password status and Delete saved password (`DELETE /api/wincred`) — [`src/views/ConnectionsView.tsx`](src/views/ConnectionsView.tsx), [`src/App.tsx`](src/App.tsx)
- [x] **Add / Edit system dialog**: All sections and fields (`Hệ thống`, `Đăng nhập`, `Quyền của Claude`, `Khác`), auth-dependent field enabling, WinCred required-password validation, separate `POST /api/wincred` submission with immediate password clearing (never part of system JSON or persistent storage) — [`src/components/SystemFormDialog.tsx`](src/components/SystemFormDialog.tsx)
- [x] **Allowed packages picker**: Search SAP packages (`GET /api/packages`), multi-select preserving existing packages outside current results, truncation warning — [`src/components/PackagePickerDialog.tsx`](src/components/PackagePickerDialog.tsx)
- [x] **Import from Claude settings**: Candidate listing (`GET /api/import`), password-not-copied notice, multi-select import (`POST /api/import`) — [`src/views/ImportView.tsx`](src/views/ImportView.tsx)
- [x] **Projects management**: Project list & switcher (guarded while Claude chat is busy), approval & system badges, Add project (`POST /api/projects`) with Windows Browse button (`POST /api/pickfolder`), Remove project (`DELETE /api/projects`) — [`src/views/ProjectsView.tsx`](src/views/ProjectsView.tsx), [`src/components/AddProjectDialog.tsx`](src/components/AddProjectDialog.tsx)
- [x] **Project naming rules & name check**: Debounced live Try an object name check (`GET /api/project/check`) with all `skipWhy` reasons, scope selector, rules table with on/off switches (`POST /api/project/rule`), exceptions panel — [`src/views/ProjectsView.tsx`](src/views/ProjectsView.tsx)
- [x] **Project proposals**: Naming (with current vs. proposed diff), exception, text, skill, and template proposals with Approve / Decline (`POST /api/project/proposal`) in both Proposals tab and inline chat cards — [`src/components/ProposalCard.tsx`](src/components/ProposalCard.tsx), [`src/views/ProjectsView.tsx`](src/views/ProjectsView.tsx), [`src/views/ProjectChatPanel.tsx`](src/views/ProjectChatPanel.tsx)
- [x] **Project guidance, skills, templates & history**: Expandable guidance (`rules.md`, `docs.md`), skills (`.claude\skills`), templates (`.sap\templates` + `.old` count), and change history — [`src/views/ProjectsView.tsx`](src/views/ProjectsView.tsx)
- [x] **Project token usage**: 7 days / 30 days / All selector, Recount (`GET /api/project/usage`), KPI cards, By model table, By day progress bars, By session table, scanned metadata and API price disclaimer — [`src/views/ProjectUsageTab.tsx`](src/views/ProjectUsageTab.tsx)
- [x] **Project Claude chat**: Streaming NDJSON (`POST /api/project/chat`), model selector (`Sonnet`, `Opus`, `Haiku`), New chat, Stop (`AbortController`), file upload (`POST /api/project/upload`), 3 quick prompts, tool/denied/guard/error/usage steps, cumulative session usage, inline proposal cards — [`src/views/ProjectChatPanel.tsx`](src/views/ProjectChatPanel.tsx)
- [x] **Error advice dialog**: All 9 plain-word diagnostic patterns (`ADVICE`), expandable raw details, optional Retry button — [`src/lib/advice.ts`](src/lib/advice.ts), [`src/components/ErrorDialog.tsx`](src/components/ErrorDialog.tsx)
- [x] **Settings & i18n**: Full Vietnamese → `[English, Japanese]` dictionary, all 7 Fiori Horizon / Joule purple / High Contrast themes (`auto`, `joule`, `joule_dark`, `horizon`, `horizon_dark`, `hcb`, `hcw`), synced with `GET`/`POST /api/settings` and cached in `localStorage` — [`src/i18n/dictionary.ts`](src/i18n/dictionary.ts), [`src/lib/theme.ts`](src/lib/theme.ts), [`src/views/SettingsView.tsx`](src/views/SettingsView.tsx)
- [x] **Dev-only mocks**: Fixtures matching Go handlers, mounted only by Vite during `npm run dev` and excluded from `dist/` — [`mocks/fixtures.ts`](mocks/fixtures.ts), [`mocks/mockPlugin.ts`](mocks/mockPlugin.ts), [`vite.config.ts`](vite.config.ts)
