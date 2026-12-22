# CLAUDE.md

**sap-connect-agent (SCA-M)**: the program `sca-m` is a Go MCP server and command line for SAP ABAP Development Tools (ADT), with a hub that serves several SAP systems and the `sap-connect` plugin for Claude Code. Built on vibing-steampunk (MIT); module `github.com/acradibotC/sap-connect-agent`.

> **Where things are written down:** CLAUDE.md = what an agent needs in every session. [README.md](README.md) = what the product does and how to run it. [docs/tools.md](docs/tools.md) and [docs/cli.md](docs/cli.md) = generated lists of tools and commands. [docs/dev-notes.md](docs/dev-notes.md) = technical background by area.

---

## Build & Test

```bash
go build -o sca-m ./cmd/sca-m               # Build
go test ./...                            # Unit tests
go test -tags=integration -v ./pkg/adt/  # Integration (needs SAP)
cd internal/hub/web && npm run build     # The management page (output in dist/, which is committed)
```

Key flags: `--read-only`, `--allowed-packages "Z*"`, `--block-free-sql`, `--enable-transports`

The working copy uses CRLF line endings on Windows; the repository stores LF.

---

## Codebase

```
cmd/sca-m/              CLI entry + commands (devops_*.go per command family); hub.go = `sca-m hub`
internal/mcp/
  handlers_*.go       Domain handlers (read, edit, debug, graph, ...)
  handlers_universal.go  The SAP tool: route functions, tried in order
  tools_*.go          The standalone tools: not offered any more, kept as the catalogue the safety tests read (schemas, classification)
  help/*.txt          Help topics (embedded)
  readonly_classes_test.go  READ/MUTATE/EXECUTE classification of every tool and action
internal/hub/         The hub: one MCP server for every SAP system
  server.go           The tools SAP, SAP_GUI, sap_systems, sap_test, sap_manage
  ui*.go, web/        The management page (React + UI5 Web Components; web/dist is embedded)
  projects.go, chat.go, project_files.go   Project rules, proposals, the project chat
  templates.go        A project's document templates and the notes on their sheets
  xlsx*.go            Excel design documents to Markdown and back
pkg/
  adt/                ADT client (HTTP, CSRF, sessions, all SAP ops), one file per domain:
    client.go           Client, NewClient*, keep-alive, cookies, Language, Safety
    package_guard.go    package allowlist (safety gate, used by checkMutation)
    search.go  objects_read.go  package_read.go  ddic_read.go  query_sql.go  system_info.go
    lock.go  create.go  delete.go  object_urls.go  table_create.go  smartform.go  ...
    debugger.go         ADT debugger requests and parsers (no ZADT_VSP needed)
    git_import.go       abapGit zip import / conditional delete (via ZADT_VSP)
  graph/              Dependency graph engine; adtsource/ = what the graph is read from on SAP
  keepassxc/  wincred/   Where passwords come from
  datacluster/        EXPORT data cluster parser (BALDAT, INDX, STXL)
  sapcompress/        SAP LZH and LZC decoders
  temse/  itf/        TemSe spool → lines; SAPscript ITF → Markdown
  ctxcomp/            Context compression (dep resolution for read)
  abaplint/           ABAP lexer + parser + lint rules
  dsl/  cache/  scripting/   Fluent API and YAML workflows; caches; Lua
claude-plugin/sap-connect/   The plugin: commands, hooks, skills (bin/ is built, not committed)
src/ + embedded/abap/ ZADT_VSP ABAP sources (embedded/ is generated from src/; CI fails on drift)
```

| Task | Files |
|------|-------|
| Add an operation | a handler in `handlers_*.go` and a route of the `SAP` tool (see below) |
| Add ADT operation | the domain file in `pkg/adt/`; `package_guard.go` when mutating |
| Change help text | `internal/mcp/help/<topic>.txt`, then regenerate the help golden |
| Change the hub's tools | `internal/hub/server.go` |
| Change the management page | `internal/hub/web/src`, then `npm run build` and commit `dist/` |
| Change a skill | `claude-plugin/sap-connect/skills/<name>/SKILL.md` |
| Touch SSO auth | `pkg/adt/sso*.go`, `cmd/vsp-sso/`, `cmd/sca-m/sso.go` |
| Add graph feature | `pkg/graph/`, `pkg/graph/adtsource/` |
| Add lint rule | `pkg/abaplint/rules.go` |
| Change ZADT_VSP | `src/`, then regenerate `embedded/abap/`; keep the guard tests in `embedded/abap/*_test.go` pinning every refusal |

---

## Adding an operation

The server offers one tool, `SAP(action, target, params)`. The standalone tools and the `focused`/`expert` modes are not offered any more; their definitions stay in `tools_*.go` because the safety tests take parameter schemas and classifications from them.

1. Handler in `handlers_*.go`:
```go
func (s *Server) handleX(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
    name, _ := req.GetArguments()["name"].(string)
    result, err := s.adtClient.Method(ctx, name)
    if err != nil { return newToolResultError(err.Error()), nil }
    return mcp.NewToolResultText(format(result)), nil
}
```
2. Route it: a case in the matching `route*Action` function, or a new one added to the list in `handleUniversalTool` and to `routeTable` in `readonly_invariant_test.go`.
3. Describe it in `internal/mcp/help/<action>.txt`.
4. Classify the action in `internal/mcp/readonly_classes_test.go` as READ, MUTATE or EXECUTE. The read-only invariant test fails with "classify me" otherwise.
5. Run `go test ./internal/mcp -run 'TestToolRegistryGolden|TestHelpGolden' -update-tools-golden -update-help-golden` and commit the golden diff.

**Safety gates come before any write.** Read-only, operation filters and free SQL are refused before anything is sent. With `--allowed-packages`, `checkMutation` may first send a read to resolve an existing object's package. It never writes before the gate has passed.

---

## Releasing the plugin

The plugin is published through a separate marketplace repository, not from this one.

1. Bump `version` in `claude-plugin/sap-connect/.claude-plugin/plugin.json` and `claude-plugin/.claude-plugin/marketplace.json`.
2. Build from a clean checkout: `go build -trimpath -ldflags "-s -w -X main.Version=sap-connect-<version> -X main.Commit=<sha>" -o <marketplace>/sap-connect/bin/sca-m.exe ./cmd/sca-m`.
3. Copy the plugin's changed files, scan the result for customer identifiers, `claude plugin validate`, commit and push the marketplace.

This repository is public: run the checks under Security before every push.

---

## Working against a live SAP system

- **Use only the dedicated test user, and print it first.** A `.vsp.json` in the working directory beats environment variables. Run live CLI checks from an empty scratch directory and confirm the user with `sca-m config show` before the first request.
- **Pin the target with `--expect SID.CLIENT/USER`** (or `SAP_EXPECT`). A wrong user is then refused before any logon, and a wrong system or client before anything else is sent.
- **Stop at the first 401. Don't retry.** A wrong password for a real user counts against `login/fails_to_user_lock`, and one sweep locks the account for a day. After that, even the correct password returns 401.
- **To provoke a failure, use these in order:**
  1. a client-side refusal (`--block-free-sql`, `--disallowed-ops`);
  2. an `httptest` server that returns 403;
  3. an object that doesn't exist;
  4. an unresolvable hostname;
  5. a user that doesn't exist, for a few requests only.

  Never a real user with a wrong password.
- **Throwaway objects go in `$TMP` or a `$ZVSP_*` scratch package.** End every live run with proof that nothing is left: search by prefix, read each object back (404), and confirm no ENQUEUE locks remain.
- **After testing a branch's ZADT_VSP, reinstall main's.**
- **sca-m never runs a transport import.** Adding a request to the import queue is allowed. The import stays a human step in STMS.
- **Connections of the hub are changed only by the user** on the management page. Do not edit the registry or the KeePassXC pairing file.

## Common Issues

1. **CSRF errors** are auto-refreshed in `http.go`.
2. **Locks and sessions:** a lock handle lives in a stateful session, and any stateless request between LOCK and the write can kill it (423). See [`docs/dev-notes.md`](docs/dev-notes.md#lock-handles-and-sessions). Check stateful vs stateless before changing transport or auth logic.
3. **Auth:** use basic auth OR cookies, never both. `HasBasicAuth()` disables `ReauthFunc`, so a stray `SAP_USER`/`SAP_PASSWORD` alongside SSO silently kills auto-refresh.
4. **Expired SSO sessions don't return 401.** ICF forwards to the IdP, and a logon page arrives under a 200. Detection is by origin and by a missing CSRF token (`http.go`).
5. **ZADT_VSP** (the APC/WebSocket bridge) is required for the WebSocket-based MCP features: RFC and RunReport over the bridge, abapGit zip import and delete, and transport upload. Classic RFC (`sca-m rfc call`, `sca-m rfc run`) and ADT debugging don't need it.
6. **Response cache** (`VSP_CACHE`, `pkg/adt/response_cache.go`):
   - It keeps GET answers and data-preview queries on the tables in `stableTables`.
   - It is emptied on any write through the client.
   - A change made by someone else inside the TTL is invisible to it.

## Security

Never commit `.env`, `cookies.txt`, `.mcp.json`, or local agent/MCP config files (all in `.gitignore`).

**Sanitize policy.** Tracked files must not contain identifiers that tie code or docs to a live SAP system, a real user or a customer's namespace. Anything that does goes under `.local/` (gitignored). Customer documents (design documents, source code) are never copied into the repository, not even as test data.

| Never in tracked files | Use instead |
|---|---|
| Real SAP usernames | `TESTUSER` |
| Real hostnames or IPs | `dev.example.local`, `prodsys-a.example` |
| Aliases of live boxes | `devsys`, `prodsys-a` |
| Live transport numbers | `TR-EXAMPLE` |
| Live change request IDs | `CR-EXAMPLE` |
| Customer namespaces | `ZDEMO_*`, `ZCL_DEMO_*`, `$ZDEMO` |
| Customer transport attributes | `Z_CR_ATTR` |
| Passwords, keys, tokens; real people tied to private systems | — |

The leak scan (`.github/ci/leakscan`) checks added lines and commit messages. Its identifier list comes from `.local/leak-identifiers.txt`; without that file it checks generic patterns only, so treat a clean result as partial. The rule of thumb: could a stranger reading this file identify the customer, the system or a live account? If yes, redact.

## Conventions

**SAP object names:** the kind prefix, then the domain token `VSP`, then the name. There is never an underscore straight after `Z`.

| Kind | Form | Ours |
|------|------|------|
| Class | `ZCL_<domain>_<name>` | `ZCL_VSP_GIT_SERVICE` |
| Interface | `ZIF_<domain>_<name>` | `ZIF_VSP_SERVICE` |
| Program / function group / FM / message class | `Z<domain>_<name>` | `ZVSP_GIT_IMPORT` |
| Package | `$ZADT_VSP` | |

A numeric bucket (`ZCL_VSP_00_AMDP_TEST`) is used only for test fixtures. Older `ZADT_CL_*` / `ZCL_ADT_*` names have `ZCL_VSP_*` successors; don't add more.

---

## Areas Requiring Care

| Area | Notes |
|------|-------|
| `pkg/adt/package_guard.go`, `checkMutation` | Safety gate. Move it in its own commit; never weaken it in a refactor |
| `internal/mcp/readonly_*_test.go` | Judges what goes on the wire, not the label: a write labelled READ that goes over WebSocket or RFC isn't caught |
| `pkg/adt/git_import.go` + `src/zcl_vsp_git_service.clas.abap` | Conditional delete: version read under the lock; sha256 decides over the stamp; dependent objects first |
| `handlers_amdp.go` | Experimental: session works, breakpoints unreliable |
| `pkg/adt/ui5.go` | Writes through the ADT filestore (upload, delete, create app) and is MCP-reachable. With `--allowed-packages` set, every UI5 mutation is refused, because app→package resolution is unimplemented |
| `pkg/datacluster/` | Reverse-engineered format. A marker or type code not seen in `testdata/` fails loudly: add the fixture first, then the code |
| `pkg/adt/sso*.go` | Under WSL the browser step must be a Windows process (PRT/WAM); needs `vsp-sso.exe` from `make sso-helper` |
| `internal/hub/xlsxwrite.go` | Writing a template back unchanged must give the same workbook, cell for cell. Check that after every change to the layout |
| `docs/cli-agents/*` | Config drift: Codex TOML differs from the Claude/Gemini JSON docs |
