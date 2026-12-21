# Developer notes

Technical background by area. Read the part that covers the code you are changing. Check the code before trusting a statement here.

## Graph engine (`pkg/graph/`)

- Core types, dependency extraction from parsed source, and the boundary analyzer.
- SQL adapters read the cross-reference tables (`builder_sql.go`: CROSS, WBCROSSGT, WBCROSSGTX); `builder_transport.go` and `builder_config.go` add transports and customizing.
- `builder_loads.go` builds the compile-time load graph from D010INC (`sca-m loads`).
- `graph.ExtractEffects` is used by `cmd/sca-m/effects.go` and `internal/mcp/handlers_effects.go`.
- `queries_*.go` is the surface behind slim, health, impact, api-surface, rename and examples.
- `pkg/graph/adtsource` is the one ADT/SQL source both front ends (`cmd/sca-m` and `internal/mcp`) call: TADIR/TFDIR package resolution, TVARVC readers, D010INC rows, health verdicts.
- Package scanning: `adtsource.SourceKind` maps listing codes exactly; unknown listing types are reported as gaps, not skipped.
- Still duplicated between `cmd/sca-m` and `internal/mcp`: the package-level health summaries, the CROSS/WBCROSSGT reverse readers, transport data fetching.

## Debugger

- Breakpoints and the debug loop go through `/sap/bc/adt/debugger*` on a held, stateful ADT session. ZADT_VSP is not needed. A stateless client gets 403 on breakpoints; that is the session, not the SAP release.
- `pkg/adt/debugger.go` holds requests and parsers. The session that survives across MCP tool calls is in `internal/mcp/handlers_debug_session.go`.
- Breakpoint kinds: line, statement, exception, message.
- AMDP debugging also has a native ADT route (`/sap/bc/adt/amdp/debugger/*`), next to the older WebSocket route through ZADT_VSP.
- `sca-m debug ui` is a local web page; `sca-m dap` (`internal/dap`, `cmd/sca-m/dap.go`) is a Debug Adapter Protocol server for editors.
  - Sources map to objects through `adt.ParseABAPFile`; other frames become source references read from SAP.
  - On a read-only system it debugs but refuses to set variables.
  - A disconnect, the end of the stream or a signal clears the breakpoints, releases the debuggee and deletes the listener.
  - Not built: conditional breakpoints, watch/evaluate, exception breakpoints and AMDP in DAP.

## Lock handles and sessions

- **Symptom:** HTTP 423 `ExceptionResourceInvalidLockHandle` on a write after LOCK.
- **Cause:** a lock handle lives in a stateful session. `SessionType` defaults to stateless, so any stateless request between LOCK and the write (a package lookup, a CSRF probe) can end the server context and kill the handle.
- **What prevents it:**
  - session affinity for the lock window;
  - the keep-alive ticker is off by default and skips ticks inside a lock window;
  - the lock handle is optional in MCP calls, so a lock window does not span a model turn;
  - concurrent callers on one client are isolated.
- **Known gaps:** some releases still report 423 where others do not. A failed mutation can leave the SAP-side ENQUEUE behind, which users clear in SM12.

## RunReport through ZADT_VSP

The ABAP side (`src/zcl_vsp_report_service.clas.abap`) runs a report with a plain `SUBMIT ... AND RETURN`. Running a report as a background job with spool output is done from the `SAP` tool instead.

## SNC over sapnwrfc.dll (`pkg/sncrfc`)

Reaches SNC-only systems from Windows. sca-m runs it as its own transport command (`sca-m snc-serve`, `pkg/sncrfc/serve`). The SAP SDK is loaded only in a worker child (`sca-m snc-serve-worker`):

- A native logon that hangs cannot be cancelled from Go, so the supervisor kills the worker on a deadline.
- The worker's working directory is locked against file creation, because the SDK writes `dev_rfc` logs even at trace level 0.
- The worker's stdout is accepted only as well-formed frames.

`loadNative` refuses to load unless the controlled `sapnwrfc.ini` is in place and the directory refuses a test write. The supervisor starts the worker when the first request frame arrives, after sca-m has put the transport command into a kill-on-close Job Object.

`pkg/sncrfc/landscape` and `pkg/adt/landscape.go` overlap on purpose: the first resolves exactly one entry into RFC parameters and refuses anything ambiguous; the second turns entries into candidate HTTP URLs.

Writes over SNC are not supported: the allowlist, the read-only CSRF token and the absence of stateful sessions and locks on this channel were designed for reads.

## Excel design documents (`internal/hub/xlsx*.go`)

- `xlsxmd.go` reads a workbook into one Markdown text per sheet: tables are found from cell borders, lines cut over several rows are joined, line numbers come from column A. `xlsxdraw.go` reads drawings as elements and arrows.
- `xlsxwrite.go` writes a workbook from a template and those texts. A block whose text did not change is copied cell by cell; a changed one is laid out in the template's style. `finish` gives every sheet its line numbers, the line between them in column A and a closed frame. `xlsxflow.go` lays out flow charts.
- The result is read again and compared with the text asked for; differences are reported, not hidden.
- `xlsxbook.go` caches the texts beside the workbook or in the temp folder, and prints sheets as pictures through Excel when asked.
- Tests use made-up workbooks only. Customer documents never go into the repository.
