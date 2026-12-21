---
description: SAP connections of this project - list, test one, or open the management page
argument-hint: "[test <system> | manage]"
---

The user typed `/sap $ARGUMENTS`. Use the tools of the `sap` MCP server (sap_systems, sap_test, sap_manage); do not read or edit the connection files yourself.

- No argument: call `sap_systems`. Answer with a short table: id, system and client, how it is reached (ADT, SAP GUI), logon, what Claude may write, and the last test with its time. Then one line on what needs attention, if anything (never tested, last test failed, writes allowed in any package).
- `test <system>`: say first that KeePassXC may ask for access and the user should press Allow, then call `sap_test`. Report the result in one or two lines; on failure, say what to fix, from the message.
- `manage`: call `sap_manage`, then open the address it returns in the browser pane (it carries a one-time key, so do not paste it anywhere else). Tell the user that connections are added and changed there, that passwords stay in KeePassXC, and that a new system shows in the SAP tool's list after the MCP server reconnects (`/mcp`).
- Anything else: say which of the three forms exist.
