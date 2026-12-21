---
name: excel-spec-writer
description: Write or update an Excel design document (BD, DD, 基本設計書, 概要設計書, 詳細設計書, 仕様書) in the customer's own format, from an existing workbook as the template. Use it when the user wants a new BD or DD like an existing one, a new version of one, or changes in its text, tables, permission matrices or flow charts. You write only the text; a program cuts the lines, draws the borders and lays out the flow. Not for ordinary spreadsheets.
---

# Writing an Excel design document from a template

Do not build the workbook with a script of your own, and do not edit the template file.

1. Read the template (skill `excel-spec-reader`): `"${CLAUDE_PLUGIN_ROOT}/bin/sca-m.exe" hub excel "<template.xlsx>"`.
2. Agree with the user which sheets the new document has: the notes of the project on the template say when each is needed (skill `sap-design-docs`). Make a work folder in the project, or where the user says, and put into it the `.md` files of the sheets the new document shall have. Only these sheets will be in the result. Copy a file and change it when most of it stays; write it new when most of it is new. Keep the file name (`11_x.md` is made like sheet 11 of the template); for a second sheet like it use `11b_y.md`.
3. Change the text. The notation is the one you read:
   - First line `# sheet name` (at most 31 characters). `> Header block: label = value / ...`: change the values. `> Page footer:` and `> Page header:` hold what is printed on each page, often the old function and date: change the words, keep the codes such as `&L`, `&P`.
   - A paragraph or heading ends with `[n]`: the place in the template whose look it takes. It is not a line number of the new document: never invent or renumber one. For a new paragraph repeat the `[n]` of a similar one: same level, same kind. The same `[n]` may be used many times. Empty rows below `[n]` in the template come along.
   - A table record starts with its place. A new record repeats that of a similar one. The number of columns is that of the template: put a further role into an existing column, and tell the user. Write a new line in a cell as `<br>`, a `|` as `｜`. Do not cut long sentences yourself.
   - `◆` in front of a paragraph or cell makes it yellow. Use it as the customer does, for what changed in this version. In a document for a new function leave all `◆` out: then no yellow of the template is left either, also not in titles and drawings.
   - Blocks may be left out, repeated and put in another order.
4. A flow (`### Drawing [a-b]` with arrows): list the elements from top to bottom in the order they happen, each as `- [name] (column: ...) {decision}`: the column when the flow has columns, `{decision}` only where the way parts, `  - explained:` for the box beside it (lines parted by ` / `), `  - full text:` when the text is longer than its name. Give each arrow under `Arrows:` as `- [from] → (label) [to]`, with exactly the names of the elements, each name once. Keep the names of elements short, above all of decisions. `Columns (lanes):` may have more or fewer columns than the template; the last one is for the explanations. Drawings with pictures are kept as they are: leave them out, or tell the user to change them in Excel.
5. Write the workbook, under a new name:

   ```
   "${CLAUDE_PLUGIN_ROOT}/bin/sca-m.exe" hub excel-write "<template.xlsx>" "<work folder>" "<new.xlsx>"
   ```

   It says per sheet what was kept, changed and added, and after `!` what came out otherwise than written and which sheets the text names although they are not in the workbook. Correct the text and write again under another name, or tell the user.
6. Look at the result once: `hub excel "<new.xlsx>" --pictures 1,2` and read the pages with flows and with tables you changed (needs Excel). Check for texts of the template's old function that should be gone.

Tell the user: which sheets are in the result, what you assumed, what they must still do in Excel (screenshots, drawings with pictures), and that formulas in moved rows became values. Never invent facts of the project: mark what is open as 要確認.

The template often belongs to a customer: do not send it anywhere, and keep the work folder and the result out of public repositories.

## What the tool does by itself, and what the cover needs

- Every sheet gets line numbers with a line between the rows in column A, and a closed frame at its end. A form with empty ruled rows (the change history) keeps them. Do not write empty rows or lines for it.
- Cover: write it like any other sheet. Its contents list names the sheets of the new workbook, one per line in the template's rows; a row left over is `(empty)` with its `[n]`. Names in the list become links.
- Texts that stand apart in one row outside a table are parted by ` | `: keep the bars, each text stays in its place.
- "sheets the project's notes want in every document are missing": add them, or have the user agree to leave them out.
