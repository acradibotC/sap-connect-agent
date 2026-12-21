# Command line

Generated from `sca-m --help`. Every command explains itself with `sca-m <command> --help`.

| Command | What it does |
|---|---|
| `sca-m adt` | Talk to ADT directly over HTTPS |
| `sca-m adt-get` | Read an arbitrary ADT path (GET only) |
| `sca-m api-surface` | Show top standard SAP APIs used by custom code in a package |
| `sca-m applog` | Read the application log (SLG1) — who logged what, and from which program |
| `sca-m atc` | Run ATC checks |
| `sca-m boundaries` | Analyze directional package boundary crossings |
| `sca-m changelog` | Show transport-based change history for a package |
| `sca-m changes` | Group transport history by CR attribute |
| `sca-m check-abap` | Type-check an ABAP snippet on SAP without running it |
| `sca-m class-sections` | Show class structure organized by PUBLIC/PROTECTED/PRIVATE sections |
| `sca-m cluster` | Read and decode cluster tables (BALDAT, INDX, STXL, ...) — what only IMPORT could read |
| `sca-m compat` | Ask a system what it supports, and how to route each capability |
| `sca-m config` | Manage sca-m configuration files |
| `sca-m context` | Get source with compressed dependency contracts |
| `sca-m copy` | Copy objects from ZIP to SAP package |
| `sca-m cr-boundaries` | Check change request self-consistency via E070A attribute |
| `sca-m cr-config-audit` | Audit alignment between code and customizing data within a CR |
| `sca-m cr-history` | List all CRs where an object was touched |
| `sca-m dap` | Debug Adapter Protocol server on stdio, for debugging ABAP from an editor |
| `sca-m debug` | Interactive ABAP debugger |
| `sca-m deploy` | Deploy ABAP source file to SAP |
| `sca-m deps` | Analyze package dependencies and transport readiness |
| `sca-m description` | An object's short text — the title SE38 shows — read, or set without touching the source |
| `sca-m detect` | Find which port a system serves ADT on |
| `sca-m docs` | Documentation (SE61) and the IMG as Markdown: objects, activities, where a setting lives |
| `sca-m dumps` | Read runtime errors (ST22), group them, and see what was logged around one |
| `sca-m effects` | What a unit does to the world, and to its caller's transaction |
| `sca-m examples` | Find real usage examples of an ABAP object (FM, method, SUBMIT, FORM) |
| `sca-m execute` | Execute ABAP code on SAP |
| `sca-m export` | Export packages to ZIP (abapGit format) |
| `sca-m fmtest` | The Function Builder's saved test data (SE37): interface, every set's inputs, outputs, runtime |
| `sca-m git` | abapGit on the system: import an offline zip into a package, delete what it left (needs ZADT_VSP and abapGit) |
| `sca-m graph` | Call graph & dependency analysis |
| `sca-m grep` | Search source code in packages |
| `sca-m health` | Show a compact health snapshot for a package or object |
| `sca-m hub` | One MCP server for every SAP system (the sap-connect plugin) |
| `sca-m install` | Install components to SAP system |
| `sca-m jobs` | Background jobs (SM37): list them with their steps and spools, read a job log |
| `sca-m keepassxc` | Use KeePassXC as the source of SAP logons |
| `sca-m landscape` | Read the systems SAP GUI already knows about |
| `sca-m lint` | Run ABAP lint checks |
| `sca-m loads` | The compile-time load graph: what must be present for this to run |
| `sca-m lsp` | Start ABAP LSP server over stdio |
| `sca-m lua` | Run Lua scripts or interactive REPL |
| `sca-m method-signature` | Show method signature (parameters, types, visibility) |
| `sca-m parse` | Parse ABAP source and show structure |
| `sca-m query` | Query SAP table contents |
| `sca-m recover-failed-create` | Clean up a zombie object left behind by a failed CreateObject |
| `sca-m rename-preview` | Preview what references would be affected by renaming an object (read-only) |
| `sca-m rfc` | Call SAP function modules over classic RFC (SDK-free) |
| `sca-m search` | Search for ABAP objects |
| `sca-m slim` | Find dead code in a package (read-only analysis) |
| `sca-m source` | Get ABAP source code |
| `sca-m spool` | Spool requests (SP01): list them, read one, export many — over ADT, XBP when TemSe is in files |
| `sca-m sso` | Manage browser single sign-on sessions |
| `sca-m sweep` | Call everything this tool advertises, and report what did not answer |
| `sca-m system` | System information and management |
| `sca-m systems` | List configured systems |
| `sca-m test` | Run ABAP Unit tests |
| `sca-m texts` | A program's or class's text pool: selection texts, text symbols, headings — read and write |
| `sca-m tr-boundaries` | Check transport self-consistency (are all dependencies included?) |
| `sca-m trace` | SAT runtime traces: the measured call tree |
| `sca-m transport` | Transport management |
| `sca-m update` | Replace this binary with the latest GitHub release |
| `sca-m variants` | Report variants (SE38): list them, or show one with every field, its label and value |
| `sca-m w3mi` | Read binary objects out of the MIME repository (SMW0) — images, audio, any uploaded file |
| `sca-m what-package` | Look up TADIR package assignment for objects |
| `sca-m workflow` | Run YAML-defined workflows |
