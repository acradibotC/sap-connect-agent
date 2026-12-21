---
name: sap-connect
description: How to work on SAP systems through the sap-connect plugin - choosing the system, ADT first and SAP GUI only as a fallback, logon through KeePassXC, and who changes connections. Read before the first call of the `SAP` or `SAP_GUI` tool of the `sap` server in a session, or when a SAP call fails on logon or permissions.
---

# Working on SAP through sap-connect

## Which system
- Every `SAP` call names `system`. The tool's description lists the systems of this project; `sap_systems` gives the current list with permissions and the last test.
- Use only the systems listed. When the user names a system that is not there, say so; do not reach for another MCP server or a script to get to it.

## Which channel
1. **ADT** (the `SAP` tool) for everything it can do: reading, searching, editing, activating, unit tests, ATC, transports.
2. **SAP GUI** (the `SAP_GUI` tool) only for what ADT cannot do (SPRO, SM30, Smart Forms, a transaction with no ADT editor) and only on a system whose entry names an SAP Logon entry. Say before switching, and why.
   - Call `SAP_GUI(system, action="help")` once per session first: it lists the actions and the rules of the SAP GUI server.
   - Start with `sap_connect` (the hub opens the system's own SAP Logon entry) or `sap_connect_existing`. The hub then checks the session's client and refuses a session of another client.
   - The user logs on in SAP GUI when SAP asks; never type a password there. Saves are confirmed by the user in a dialog: a "declined" answer means no, do not try another way.
   - A read-only system runs SAP GUI read-only. Use another SAP GUI server only if the user asks.
3. A system marked "no ADT; SAP GUI only" has no ADT channel at all.

## Released objects (ABAP Cloud, Clean Core)
- Before writing code that uses an SAP table, class, function module or CDS view on BTP or S/4HANA Cloud, ask `SAP(action="analyze", params={"type": "released_api", "names": ["MARA"]})`: whether it is released there and what replaces it. Do not answer from memory.
- Looking for something to use: `released_search` with English words. Checking existing code: `released_check` with a package, an object or source.
- The answers come from SAP's published lists. Confirm the finished code with ATC on the system.

## Logon
- Passwords come from KeePassXC when a system first needs one. If the answer says KeePassXC is locked, did not answer, or the request was denied, tell the user to unlock it or press Allow, then retry once. Never ask the user for a password and never look for one.
- A refused logon is not retried by the server, to avoid locking the user: report it and stop using that system until the user has fixed the KeePassXC entry and reconnected (`/mcp`).

## Project rules
- A project may keep its own rules in `.sap/`. When `.sap/naming.yaml` is there, read it before naming a new object: pick the scope by package.
- After a create, the server adds a "Naming reminder" to the answer when the name breaks an approved rule. It does not block. Tell the user and let them decide; do not rename or delete the object on your own.

- Rules change by proposal. When the user states or corrects a rule that holds for the whole project, write one small file per change to `.sap/proposals/<short-name>.yaml`; never edit `naming.yaml`, `rules.md` or `docs.md` for it. The user accepts or declines it on the project tab of the management page (`sap_manage`). `.sap/history.md` lists past decisions: do not propose a declined change again unasked.
- A proposal has a `title` (in the user's language), an optional `reason`, and exactly one of:

```yaml
title: Value helps end in _VH
reason: Stated by the user on 2026-01-31
naming:                  # adds the rule, or replaces the one for this type
  scope: std             # a scope id from naming.yaml
  type: DDLS             # four-character object type
  pattern: "^ZI_.*_VH$"  # Go regexp, {variables} from naming.yaml allowed; or same_as: DDLS instead
  example: ZI_PLANT_VH   # must match the pattern
  source: "..."          # optional, and note: "..."
```
```yaml
exception: {scope: std, name: ZCL_OLD}   # keep this name as it is
```
```yaml
text:                    # in rules.md or docs.md
  file: rules.md
  section: Code          # heading without its number; new text goes at its end
  new: "- One short rule."
  # old: "exact text"    # instead of section: replaces this text, or removes it when new is empty
```
```yaml
skill:                   # creates or replaces .claude/skills/<name>/SKILL.md
  name: bd-dd-writing    # lower-case letters, digits and -
  content: |
    ---
    name: bd-dd-writing
    description: When Claude should use it.
    ---
    The steps.
```
```yaml
template:                # creates or replaces .sap/templates/<name>; the old file is kept in .sap/templates/.old
  name: BD.xlsx
  copy_from: .sap/inbox/BD.xlsx   # a file of the project, copied as it is; or content: | for a text file
```
- The project tab also has a chat that runs Claude Code with the same limits (read the project, write proposals only). Files attached there are in `.sap/inbox/`, an Excel file `x.xlsx` with `x.xlsx.txt` (the list of its sheets, and how to read them) and one Markdown file per sheet in `x.xlsx.sheets/`: read the list first, then only the sheets you need.
- A project without rules: draft `.sap/naming.yaml` with `status: draft` and, if useful, `rules.md` and `docs.md`, and show them to the user. Set `status: approved` only when the user says so. Shape of `naming.yaml`: `status`, `approved`, `systems`, `ignore_packages`, `default` (a scope id), `variables`, `scopes.<id>` with `title`, `packages`, `rules` (each one line, `- {type: DDLS, pattern: "...", example: ..., source: "...", note: "..."}`) and `exceptions`, and `generated` (names never checked).

## Permissions and connections
- Read-only systems and package limits are enforced by the server. A refusal is the user's decision: report it, do not work around it.
- Connections are added and changed by the user on the management page (`/sap manage`). Do not edit the connection list, the status file or the KeePassXC pairing file, by any tool.
