---
name: sap-design-docs
description: The way between requirements, BD (基本設計書), DD (詳細設計書) and ABAP code in a project - write a BD from requirements, a DD from a BD, code from a DD, or a DD or BD from existing code (reverse documentation), and keep them in step after a change. Use it when the user asks to generate or update a BD or DD, to code from a design document, or to document existing SAP objects. Follows the project's own templates and the notes on their sheets.
---

# BD, DD and code

Reading and writing the Excel files is in the skills `excel-spec-reader` and `excel-spec-writer`; working on SAP in `sap-connect`. This one says in what order, and what must agree.

## 1. Before writing anything

1. Templates of the project: `.sap/templates/*.xlsx`. Convert the one of the kind needed (`hub excel`); below the list of sheets stand the project's notes: what each sheet is for and when a new document needs it. They decide, not the number of sheets in the template. No template: ask for one; the user adds it on the project tab of the management page (`sap_manage`), tab Templates.
2. Project rules: `.sap/naming.yaml`, `rules.md`, `docs.md`, when they are there.
3. The source: requirements, BD, DD or code. Read all of what the task covers. List what is missing or contradicts itself, and ask when it changes the design.
4. **Agree on the sheets first.** Show a short table and wait for the user's yes: sheet to write, made like which sheet of the template, why (always / one per object, with the object / needed because ...), and which sheets are left out. For "one per object" count the objects of this function, not those of the template. The cover and the change history are always in. A sheet the notes mark "in every document" is left out only when the user says so; when the source has nothing for it, propose the sheet with 対象外 (not applicable) in it.

## 2. From, to

| From → to | How |
|---|---|
| Requirements → BD | What and why, in the customer's words: screens, items, roles, states, flows, interfaces. No class or method names unless the template has them. |
| BD → DD | For every item, state, role and step of the BD say which object does it. Names by the project's rules. Keep a list "BD place → DD sheet" and check that nothing of the BD is left over. |
| DD → code | Read the DD sheet by sheet, objects others depend on first (tables, CDS, behaviour, classes, service). Read existing objects on the system before changing them. Create in the package and transport the user names. Syntax check, activate, unit tests for the rules and error cases of the DD. Where the DD cannot be built as written, stop and say so: change the DD with the user, do not silently code something else. |
| Code → DD | Read the active source (the `SAP` tool, or files the user gives), its tables, CDS and texts. Describe what the code does, not what it should do. Take names, types, lengths and signatures from the source, never from memory. Report dead code, unreachable branches and differences from comments as findings, apart from the document. |
| Code or DD → BD | One level up: group by what the user of the function sees. Reasons are not in the code: mark them 要確認 or ask. |

## 3. Large documents

- Work sheet by sheet: read the sources of one sheet, write its `.md`, go on. Do not hold the whole document in one answer.
- Lists that follow from the source (fields, parameters, texts) are complete or say what is left out. Count them against the source.
- Independent sheets of one kind (ten classes) may go to subagents, one per group, each with the template sheet, its notes and its sources. Read what they wrote before it goes in.

## 4. Before handing over

1. Write the workbook and settle its messages, also "names sheets that are not in this workbook".
2. Compare with the source once more: every object, item, state and message on one side is on the other. Name what is not.
3. Look at the pictures of the pages with flows and new tables.
4. Tell the user: sheets written, assumptions, every 要確認, what differs between document and code.

Where the files go: where the user says, else `docs/design/` of the project. A changed document is a new file with the next version, with the change in its history sheet and `◆` on what changed; the old file stays. The documents belong to the customer: they go nowhere else.
