import type { Frame, Locator } from '@playwright/test';
import { T } from './env';
import { waitForUI5 } from './ui5';

/**
 * Helper chung cho Fiori Elements V4 / UI5.
 * Chiến lược selector: ID ổn định của FE (đuôi id) → role/nhãn (getByRole/getByLabel) → XPath theo nhãn.
 * LƯU Ý: chưa kiểm trên app thật; mỗi helper thử lần lượt nhiều ứng viên và báo rõ khi không tìm thấy.
 */

export type Scope = Frame | Locator;

export function escapeRe(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** Trả về locator đầu tiên (trong danh sách ứng viên) đang hiển thị; ném lỗi kèm mô tả nếu hết giờ. */
export async function firstVisible(candidates: Locator[], what: string, timeoutMs = T.action): Promise<Locator> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    for (const c of candidates) {
      const l = c.filter({ visible: true }).first(); // bỏ qua phần tử ẩn (trang trước còn trong DOM)
      try {
        if (await l.isVisible()) return l;
      } catch {
        /* selector không hợp lệ trong ngữ cảnh này → bỏ qua */
      }
    }
    await new Promise((r) => setTimeout(r, 300));
  }
  throw new Error(`Không tìm thấy "${what}" sau ${Math.round(timeoutMs / 1000)}s.`);
}

/** Như firstVisible nhưng trả về null thay vì ném lỗi. */
export async function maybeVisible(candidates: Locator[], timeoutMs = 2000): Promise<Locator | null> {
  try {
    return await firstVisible(candidates, '', timeoutMs);
  } catch {
    return null;
  }
}

/** Phần tử form (FormElement) chứa nhãn – dùng cho trường có 2 ô (số + đơn vị). */
function formElementByLabel(scope: Scope, label: string): Locator {
  const l = label.replace(/"/g, '');
  return scope.locator(
    `xpath=.//label[normalize-space(.)="${l}" or normalize-space(.)="${l}:" or normalize-space(.)="${l}："]` +
      `/ancestor::*[contains(@class,"sapUiFormCLElement") or contains(@class,"sapUiFormElement") or contains(@class,"sapUiAFLayoutItem") or contains(@class,"sapUiRGLContainerCont")][1]`,
  );
}

/** Ô nhập của một trường theo nhãn (JA). */
export async function fieldInput(scope: Scope, label: string, timeoutMs = T.action): Promise<Locator> {
  const inputs = scope.locator('input, textarea');
  return firstVisible(
    [
      scope.getByLabel(label, { exact: true }).and(inputs),
      scope.getByLabel(`${label}:`, { exact: true }).and(inputs),
      formElementByLabel(scope, label).locator('input, textarea'),
      scope.getByLabel(label).and(inputs),
    ],
    `ô nhập "${label}"`,
    timeoutMs,
  );
}

/** Gõ giá trị vào ô (xóa trước), Tab để UI5 kiểm tra, rồi chờ UI5. */
export async function typeInto(frame: Frame, input: Locator, value: string): Promise<void> {
  await input.scrollIntoViewIfNeeded();
  await input.click();
  await input.fill('');
  if (value !== '') await input.fill(value);
  await input.press('Tab');
  await waitForUI5(frame);
}

export async function fillField(frame: Frame, scope: Scope, label: string, value: string): Promise<void> {
  const input = await fieldInput(scope, label);
  await typeInto(frame, input, value);
}

/**
 * Trường số kèm đơn vị (vd 総重量 [số + 重量単位]): tìm FormElement theo nhãn, ô 1 = số, ô 2 = đơn vị.
 * Nếu FormElement chỉ có 1 ô thì dùng nhãn đơn vị riêng (unitLabel).
 */
export async function fillQuantityWithUnit(
  frame: Frame,
  scope: Scope,
  label: string,
  value: string,
  unit: string | undefined,
  unitLabel?: string,
): Promise<void> {
  const container = await maybeVisible([formElementByLabel(scope, label)], 5000);
  const byName = scope.getByRole('textbox', { name: label, exact: true });
  // Phiên bản UI5 này: ô số + ô đơn vị cùng accessible name = nhãn → dùng role textbox khi không tìm thấy FormElement
  const useName = !container || (await container.locator('input:visible').count()) === 0;
  if (useName && (await byName.count()) > 0) {
    const n = await byName.count();
    await typeInto(frame, byName.nth(0), value);
    if (unit !== undefined) {
      if (n >= 2) {
        const u = byName.nth(1);
        if (await u.isEditable()) await typeInto(frame, u, unit);
      } else if (unitLabel) {
        await fillField(frame, scope, unitLabel, unit);
      }
    }
    return;
  }
  if (container) {
    const inputs = container.locator('input:visible');
    const n = await inputs.count();
    await typeInto(frame, inputs.nth(0), value);
    if (unit !== undefined) {
      if (n >= 2) {
        const u = inputs.nth(1);
        if (await u.isEditable()) await typeInto(frame, u, unit);
      } else if (unitLabel) {
        await fillField(frame, scope, unitLabel, unit);
      }
    }
    return;
  }
  await fillField(frame, scope, label, value);
  if (unit !== undefined && unitLabel) await fillField(frame, scope, unitLabel, unit);
}

/** Bấm nút theo nhãn (exact) trong phạm vi, có thể kèm ID FE ưu tiên. */
export async function clickButton(frame: Frame, scope: Scope, name: string | RegExp, idSuffixes: string[] = []): Promise<void> {
  const cands: Locator[] = idSuffixes.map((s) => scope.locator(`[id$="${s}"]`));
  cands.push(scope.getByRole('button', { name, exact: typeof name === 'string' }));
  const btn = await firstVisible(cands, `nút "${String(name)}"`);
  await btn.scrollIntoViewIfNeeded();
  await btn.click();
  await waitForUI5(frame);
}

/** Chuyển tới section (tab) hoặc sub-section (mục trong menu ▾ của tab) trên object page. */
export async function gotoSection(frame: Frame, name: string, navName: string | RegExp = /セクション|Sections/): Promise<void> {
  const re = new RegExp(`^\\s*${escapeRe(name)}`);
  const nav = frame.getByRole('navigation', { name: navName });
  const tab = await maybeVisible([nav.getByRole('tab', { name: re }), frame.locator('.sapUxAPAnchorBar').getByRole('button', { name: re })], 5000);
  if (tab) {
    await tab.click();
    await waitForUI5(frame);
    return;
  }
  // Sub-section: mở menu ▾ của từng tab có mũi tên
  const tabs = nav.getByRole('tab');
  const n = await tabs.count();
  for (let i = 0; i < n; i++) {
    const t = tabs.nth(i);
    const arrow = t.locator('[aria-hidden]').last();
    if ((await t.locator('[role=separator], .sapUxAPAnchorBarButtonSeparator').count()) === 0 && (await arrow.count()) === 0) continue;
    if ((await t.locator('[aria-hidden]').count()) === 0) continue;
    await arrow.click();
    const item = frame.getByRole('menuitem', { name: re }).first();
    if (await item.isVisible().catch(() => false)) {
      await item.click();
      await waitForUI5(frame);
      return;
    }
    await arrow.click().catch(() => {});
  }
  throw new Error(`Section or sub-section "${name}" not found.`);
}

/** Hộp thoại đang mở chứa đoạn chữ (tiêu đề hoặc nội dung). */
export function dialogWithText(frame: Frame, text: string | RegExp): Locator {
  return frame.locator('[role="dialog"]:visible, [role="alertdialog"]:visible').filter({ hasText: text });
}

/** Hộp thoại mới nhất đang mở. */
export function topDialog(frame: Frame): Locator {
  return frame.locator('[role="dialog"]:visible, [role="alertdialog"]:visible').last();
}

/** Đóng hộp thoại bằng nút 閉じる / OK / キャンセル. */
export async function closeDialog(frame: Frame, dialog: Locator): Promise<void> {
  const btn = await firstVisible(
    [
      dialog.getByRole('button', { name: '閉じる', exact: true }),
      dialog.getByRole('button', { name: 'OK', exact: true }),
      dialog.getByRole('button', { name: 'Close', exact: true }),
      dialog.getByRole('button', { name: 'キャンセル', exact: true }),
    ],
    'nút đóng hộp thoại',
    T.dialog,
  );
  await btn.click();
  await waitForUI5(frame);
}

// ---------------------------------------------------------------------------
// Value help
// ---------------------------------------------------------------------------

/**
 * Chọn giá trị qua value help: F4 mở hộp thoại 「選択: …」, tìm search, bấm dòng có rowText.
 * Nếu không mở được hộp thoại (chỉ có gợi ý typeahead) thì gõ search và chọn trong popover gợi ý.
 */
export async function pickFromValueHelp(frame: Frame, input: Locator, search: string, rowText?: string | RegExp): Promise<void> {
  const target = rowText ?? search;
  const dialogsBefore = await frame.locator('[role="dialog"]:visible').count();
  await input.scrollIntoViewIfNeeded();
  await input.click();
  await input.press('F4');
  await waitForUI5(frame);

  let vh: Locator | null = null;
  const deadline = Date.now() + 10_000;
  while (Date.now() < deadline) {
    const n = await frame.locator('[role="dialog"]:visible').count();
    if (n > dialogsBefore) {
      vh = frame.locator('[role="dialog"]:visible').last();
      break;
    }
    await new Promise((r) => setTimeout(r, 300));
  }

  if (vh) {
    const searchBox = await maybeVisible(
      [vh.getByRole('searchbox'), vh.locator('input[type="search"]'), vh.getByPlaceholder(/検索|Search/)],
      5000,
    );
    if (searchBox && search) {
      await searchBox.fill(search);
      await searchBox.press('Enter');
      await waitForUI5(frame);
    }
    const row = await firstVisible(
      [
        vh.locator('tbody tr, [role="row"]').filter({ hasText: target }),
        vh.locator('[role="option"], li').filter({ hasText: target }),
      ],
      `dòng "${String(target)}" trong value help`,
      T.dialog,
    );
    // Bấm vào ô chữ (không bấm checkbox) để chọn
    const cell = row.locator('td, [role="gridcell"]').filter({ hasText: target }).first();
    if (await cell.isVisible().catch(() => false)) await cell.click();
    else await row.click();
    await waitForUI5(frame);
    // Value help nhiều lựa chọn: cần bấm OK / 選択
    if (await vh.isVisible().catch(() => false)) {
      const ok = await maybeVisible(
        [vh.getByRole('button', { name: 'OK', exact: true }), vh.getByRole('button', { name: '選択', exact: true })],
        3000,
      );
      if (ok) {
        await ok.click();
        await waitForUI5(frame);
      }
    }
    return;
  }

  // Fallback: typeahead (gõ chữ tìm kiếm, hoặc chính rowText nếu là chuỗi)
  await input.fill(search || (typeof target === 'string' ? target : ''));
  await waitForUI5(frame);
  const suggestion = await maybeVisible(
    [
      frame.locator('.sapMPopover:visible, .sapMSuggestionsPopover:visible, [role="listbox"]:visible').locator('tr, li, [role="option"]').filter({ hasText: target }),
    ],
    10_000,
  );
  if (suggestion) {
    await suggestion.click();
  } else {
    await input.press('Enter');
  }
  await input.press('Tab');
  await waitForUI5(frame);
}

// ---------------------------------------------------------------------------
// Bảng (Fiori Elements ResponsiveTable)
// ---------------------------------------------------------------------------

/** Bảng con theo navigation property (ID FE `fe::table::<nav>::LineItem`), dự phòng theo tiêu đề. */
export async function tableByNav(frame: Frame, navProp: string, title: string): Promise<Locator> {
  return firstVisible(
    [
      frame.locator(`[id$="fe::table::${navProp}::LineItem"]`),
      frame.locator(`[id*="fe::table::${navProp}::LineItem"]`).filter({ has: frame.locator('table') }),
      frame.locator('.sapUiMdcTable').filter({ has: frame.getByRole('heading', { name: new RegExp(`^\\s*${escapeRe(title)}`) }) }),
    ],
    `bảng ${title} (${navProp})`,
  );
}

/** Các dòng dữ liệu của ResponsiveTable. */
export function tableRows(table: Locator): Locator {
  return table.locator('tbody tr.sapMListTblRow, tbody tr.sapMLIB:not(.sapMListTblSubRow)');
}

/**
 * Dòng có chữ hoặc giá trị ô nhập khớp pattern (ô ở chế độ sửa không có textContent nên phải đọc value).
 * Trả về null nếu không có.
 */
export async function rowByContent(table: Locator, pattern: RegExp, timeoutMs = 10_000): Promise<Locator | null> {
  const rows = tableRows(table);
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const n = await rows.count();
    for (let i = 0; i < n; i++) {
      const content = await rows
        .nth(i)
        .evaluate((tr) => {
          const vals = Array.from(tr.querySelectorAll('input')).map((x) => (x as HTMLInputElement).value);
          return `${tr.textContent || ''} ${vals.join(' ')}`;
        })
        .catch(() => '');
      if (pattern.test(content)) return rows.nth(i);
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  return null;
}

/** Bấm 「作成」 trên thanh công cụ của bảng. */
export async function clickTableCreate(frame: Frame, table: Locator): Promise<void> {
  const btn = await firstVisible(
    [table.locator('[id$="StandardAction::Create"]'), table.getByRole('button', { name: '作成', exact: true })],
    'nút 作成 của bảng',
  );
  await btn.scrollIntoViewIfNeeded();
  await btn.click();
  await waitForUI5(frame);
}

/**
 * Các ô nhập trong cột (theo tiêu đề cột) của một dòng.
 * Hỗ trợ cột "pop-in" (ResponsiveTable dồn cột vào dòng phụ khi hẹp).
 */
export async function cellInputs(table: Locator, row: Locator, header: string): Promise<Locator> {
  const idx = await table.evaluate((el, h) => {
    const norm = (s: string) => s.replace(/[\s:：*]/g, '');
    const ths = Array.from(el.querySelectorAll('thead th'));
    return ths.findIndex((th) => {
      const t = norm(th.textContent || '');
      return t === norm(h) || t.startsWith(norm(h));
    });
  }, header);
  if (idx >= 0) {
    const cell = row.locator(':scope > td').nth(idx);
    if ((await cell.count()) > 0) return cell.locator('input, textarea');
  }
  // Pop-in: dòng phụ ngay sau dòng chính
  const sub = row.locator('xpath=following-sibling::tr[1][contains(@class,"sapMListTblSubRow")]');
  const popin = sub.locator('.sapMListTblSubCntRow').filter({ has: sub.locator('.sapMListTblSubCntHdr', { hasText: header }) });
  if ((await popin.count()) > 0) return popin.first().locator('input, textarea');
  // Phiên bản UI5 này: ô pop-in có aria-label = tên cột (trong dòng chính hoặc dòng phụ ngay sau)
  const inRow = row.getByRole("textbox", { name: header, exact: true });
  if ((await inRow.count()) > 0) return inRow;
  const inSub = row.locator("xpath=following-sibling::tr[1]").getByRole("textbox", { name: header, exact: true });
  if ((await inSub.count()) > 0) return inSub;
  throw new Error(`Không thấy cột "${header}" trong bảng (cột có thể bị ẩn trong cài đặt bảng).`);
}

/** Gõ vào ô (input đầu tiên) của cột. */
export async function fillCell(frame: Frame, table: Locator, row: Locator, header: string, value: string): Promise<void> {
  const inputs = await cellInputs(table, row, header);
  await typeInto(frame, inputs.first(), value);
}

/** Ô số + ô đơn vị trong cùng một cột (vd 最高温度 [số][単位]). */
export async function fillCellWithUnit(
  frame: Frame,
  table: Locator,
  row: Locator,
  header: string,
  value: string,
  unitPick?: { search: string; rowText: string | RegExp },
): Promise<void> {
  const inputs = await cellInputs(table, row, header);
  await typeInto(frame, inputs.nth(0), value);
  if (unitPick && (await inputs.count()) >= 2) {
    await pickFromValueHelp(frame, inputs.nth(1), unitPick.search, unitPick.rowText);
  }
}
