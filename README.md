# sap-connect-agent (SCA-M)

An MCP server and command line for SAP ABAP systems; the program is called `sca-m`. It talks to the ABAP Development Tools (ADT) interface that Eclipse uses, so an AI assistant can read, write, test and debug ABAP on any system with ADT enabled (7.50 and later). One Go binary, nothing to install on the SAP server for most features.

This repository is a fork of [vibing-steampunk](https://github.com/acradibotC/sap-connect-agent) (MIT), extended with a hub that serves several SAP systems at once and with the `sap-connect` plugin for Claude Code.

## What is in it

| Part | What it does | Where |
|---|---|---|
| **MCP server** | One SAP system per process, over stdio or HTTP | `sca-m` |
| **Hub** | Every SAP system of the user behind one MCP server. Connections are kept on a local page, passwords come from KeePassXC, each system runs in a child process started on first use | `sca-m hub`, `sca-m hub ui` |
| **sap-connect plugin** | The hub packaged for Claude Code, with skills and a management page | `claude-plugin/sap-connect` |
| **Command line** | The same operations from a terminal, plus analysis commands | `sca-m <command>` |
| **ZADT_VSP** | Optional ABAP package for what ADT alone cannot do (RFC over WebSocket, abapGit import, transport upload) | `src/`, `sca-m install` |

## What it can do on a system

- **Read:** source of programs, classes, interfaces, function groups, CDS, behaviour definitions, tables, packages, message classes, text elements; search and grep across packages.
- **Write:** create, edit, activate, rename, move, delete; pretty print; import from and export to files; abapGit zip export and import.
- **Check:** syntax check, ABAP Unit with coverage, ATC, a local lint, API release state for clean core.
- **Analyse:** call graphs, where-used, package boundaries, dead code, CDS dependencies, transports and change history.
- **Diagnose:** the ABAP debugger (line, statement and exception breakpoints, stepping, variables), AMDP debugging, short dumps, runtime traces, SQL traces, application log, jobs and spool.
- **Run:** reports, function modules over RFC, ABAP snippets, table queries.
- **Other:** Smart Forms, UI5 repository, texts in several languages, transports.

What a given system supports depends on its release; `sca-m compat` reports it.

## Tool modes

The server offers the same operations at three sizes. The smaller the set, the less of the model's context it takes.

| Mode | Tools | |
|---|---|---|
| `hyperfocused` (default) | 1 tool | One `SAP` tool: `SAP(action, target, params)`. `SAP(action="help")` lists the actions. |
| `focused` | 98 tools | One tool per common operation. |
| `expert` | 148 tools | Everything, including low-level and destructive operations. |

The full list is in [docs/tools.md](docs/tools.md).

## The hub and the sap-connect plugin

The hub is what the plugin runs. It gives Claude five tools:

| Tool | What it does |
|---|---|
| `SAP` | Any ADT operation on a system chosen by name |
| `SAP_GUI` | SAP GUI for Windows, for what ADT cannot do (SPRO, SM30, Smart Forms editor) |
| `sap_systems` | The systems of this project, with their permissions and last test |
| `sap_test` | Test the logon of one system |
| `sap_manage` | Open the management page |

The management page (`sca-m hub ui`, or `/sap-connect:sap manage` in Claude Code) holds:

- **Connections:** add, edit and test SAP systems; read-only and package limits per system. No password is stored; KeePassXC supplies it when a system is first used.
- **Projects:** naming rules, coding rules and documentation rules per project, changed through proposals the user accepts or declines; a chat that works under the same limits.
- **Templates:** a project's own Excel design document templates, with a note on each sheet and when a new document needs it.

Skills shipped with the plugin:

| Skill | For |
|---|---|
| `sap-connect` | Choosing the system and the channel, logon, project rules |
| `sap-smartform-builder` | Building and debugging a Smart Form from a sample |
| `fiori-playwright-test` | Regression tests for Fiori apps |
| `excel-spec-reader`, `excel-spec-writer` | Reading and writing Excel design documents (`sca-m hub excel`, `sca-m hub excel-write`) |
| `sap-design-docs` | Basic design, detail design and code, in both directions, from the project's templates |
| `sap-unit-test` | ABAP Unit: test cases from a design or from code, the test class, the run and its report |

## Build and run

```bash
go build -o sca-m ./cmd/sca-m     # build
go test ./...                  # unit tests
```

A single system, for any MCP client:

```bash
sca-m --url https://host:44300 --client 001 --user DEVELOPER --keepassxc
```

Connection settings can also come from `SAP_*` environment variables, a `.env` file, or named profiles in `.vsp.json` (`sca-m -s dev`). Command line flags win over environment variables, which win over files. Client configuration examples for several assistants are in [docs/cli-agents](docs/cli-agents/README.md).

The command line is listed in [docs/cli.md](docs/cli.md); every command has `--help`.

## Safety

Limits are checked before anything is sent to SAP.

| Flag | Effect |
|---|---|
| `--read-only` | No create, change, delete or activate |
| `--allowed-packages "Z*,$TMP"` | Writes only in these packages |
| `--block-free-sql` | No free SQL queries |
| `--allowed-ops`, `--disallowed-ops` | Allow or block kinds of operation |
| `--enable-transports`, `--allowed-transports` | Transport operations are off unless enabled |
| `--expect SID.CLIENT/USER` | Refuse to log on to any other system or user |

sca-m never imports a transport; that stays a human step in STMS.

## Logon

Basic authentication, browser single sign-on (`--sso`), SAML, cookies, KeePassXC (`--keepassxc`), the Windows Credential Manager (`--wincred`) or an external command (`--credential-cmd`). A refused logon is not retried, so a wrong password cannot lock the user.

## Documentation

| File | Content |
|---|---|
| [docs/tools.md](docs/tools.md) | Every MCP tool, by mode |
| [docs/cli.md](docs/cli.md) | Every command |
| [docs/dev-notes.md](docs/dev-notes.md) | Technical background: sessions and locks, the debugger, SNC |
| [docs/cli-agents](docs/cli-agents/README.md) | Client configuration for other assistants |
| [CLAUDE.md](CLAUDE.md) | What an agent working on this code needs to know |

## License

MIT, see [LICENSE](LICENSE) and [NOTICE](NOTICE). Based on vibing-steampunk, copyright Alice Vinogradova and contributors.
