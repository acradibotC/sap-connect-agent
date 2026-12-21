import type { Frame, Page } from '@playwright/test';
import { APP_ID, LOGIN_HOST_PATTERNS, T } from './env';

/** Session expired: say how to fix it. */
export class SessionExpiredError extends Error {
  constructor(url: string) {
    super(
      `Session expired or not logged on (the browser is on the logon page ${new URL(url).host}). ` +
        'Run: npx playwright test --project=setup',
    );
    this.name = 'SessionExpiredError';
  }
}

export function isLoginUrl(url: string): boolean {
  return LOGIN_HOST_PATTERNS.some((re) => re.test(url));
}

/** Ném SessionExpiredError nếu trang (hoặc một frame) đang ở trang đăng nhập IAS. */
export function assertNotLoginPage(page: Page): void {
  const urls = [page.url(), ...page.frames().map((f) => f.url())];
  const login = urls.find((u) => isLoginUrl(u));
  if (login) throw new SessionExpiredError(login);
}

/** The app has rendered: stable Fiori Elements ids start with "<APP_ID>::". */
const APP_MARKER = `[id^="${APP_ID}::"], [id*="${APP_ID}::"]`;

/** Tìm frame chứa app (Work Zone chạy app trong iframe; nếu không có iframe thì dùng main frame). */
export async function findAppFrame(page: Page): Promise<Frame | null> {
  // Ưu tiên frame có URL của app, sau đó mọi frame.
  const frames = [...page.frames()].sort((a, b) => score(b) - score(a));
  for (const f of frames) {
    try {
      const ok = await f.evaluate((sel) => !!document.querySelector(sel), APP_MARKER);
      if (ok) return f;
    } catch {
      /* frame đang điều hướng / đã tách */
    }
  }
  return null;

  function score(f: Frame): number {
    const u = f.url();
    if (u.toLowerCase().includes(APP_ID.toLowerCase())) return 2;
    if (f !== page.mainFrame()) return 1;
    return 0;
  }
}

/** Chờ app tải xong và trả về frame của app. Phát hiện trang đăng nhập → SessionExpiredError. */
export async function getAppFrame(page: Page, timeoutMs = T.appLoad): Promise<Frame> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    assertNotLoginPage(page);
    const f = await findAppFrame(page);
    if (f) {
      await waitForUI5(f);
      return f;
    }
    await page.waitForTimeout(1000);
  }
  assertNotLoginPage(page);
  throw new Error(`App ${APP_ID} not found in the page or its iframes after ${Math.round(timeoutMs / 1000)}s (URL: ${page.url()}).`);
}

/**
 * Chờ UI5 rảnh: dùng sap/ui/test/RecordReplay.waitForUI5 (XHR, timer, rendering),
 * rồi chờ thêm cho tới khi không còn busy indicator hiển thị.
 * Không ném lỗi khi hết giờ chờ RecordReplay (app có thể có polling), chỉ ném nếu busy indicator không tắt.
 */
export async function waitForUI5(frame: Frame, timeoutMs = T.ui5Idle): Promise<void> {
  await frame
    .evaluate(async (timeout) => {
      const w = window as any;
      if (!w.sap?.ui?.require) return;
      await new Promise<void>((resolve) => {
        const done = () => resolve();
        const guard = setTimeout(done, timeout + 2000);
        try {
          w.sap.ui.require(
            ['sap/ui/test/RecordReplay'],
            (RR: any) => {
              Promise.resolve(RR.waitForUI5({ timeout, interval: 300 }))
                .catch(() => undefined)
                .then(() => {
                  clearTimeout(guard);
                  done();
                });
            },
            () => {
              clearTimeout(guard);
              done();
            },
          );
        } catch {
          clearTimeout(guard);
          done();
        }
      });
    }, Math.min(timeoutMs, 30_000))
    .catch(() => undefined);

  await frame.waitForFunction(
    () => {
      const sel = '.sapUiLocalBusyIndicator, #sapUiBusyIndicator, .sapMBusyDialog, .sapUiLocalBusy';
      const els = Array.from(document.querySelectorAll<HTMLElement>(sel));
      return !els.some((e) => {
        const st = window.getComputedStyle(e);
        return e.offsetParent !== null && st.visibility !== 'hidden' && st.display !== 'none' && e.getClientRects().length > 0;
      });
    },
    undefined,
    { timeout: timeoutMs, polling: 300 },
  );
}

/** Ngôn ngữ UI5 hiện hành (vd "ja", "en"). */
export async function getUi5Language(frame: Frame): Promise<string> {
  return frame.evaluate(() => {
    const w = window as any;
    try {
      const L = w.sap?.ui?.require?.('sap/base/i18n/Localization');
      if (L?.getLanguage) return String(L.getLanguage());
    } catch {
      /* ignore */
    }
    try {
      return String(w.sap.ui.getCore().getConfiguration().getLanguage());
    } catch {
      return document.documentElement.lang || '';
    }
  });
}

export interface Ui5Message {
  type: string;
  message: string;
  description: string;
  target: string;
  code: string;
}

/** Đọc toàn bộ message trong message model của UI5 (sap/ui/core/Messaging hoặc MessageManager). */
export async function readUi5Messages(frame: Frame): Promise<Ui5Message[]> {
  return frame.evaluate(() => {
    const w = window as any;
    let mm: any;
    try {
      mm = w.sap?.ui?.require?.('sap/ui/core/Messaging');
    } catch {
      /* ignore */
    }
    if (!mm) {
      try {
        mm = w.sap.ui.getCore().getMessageManager();
      } catch {
        mm = undefined;
      }
    }
    const data: any[] = mm?.getMessageModel?.()?.getData?.() ?? [];
    return data.map((m: any) => {
      const targets: string[] = typeof m.getTargets === 'function' ? m.getTargets() : [m.target];
      return {
        type: String(typeof m.getType === 'function' ? m.getType() : m.type ?? ''),
        message: String(typeof m.getMessage === 'function' ? m.getMessage() : m.message ?? ''),
        description: String(typeof m.getDescription === 'function' ? m.getDescription() ?? '' : m.description ?? ''),
        target: (targets || []).filter(Boolean).join(','),
        code: String(typeof m.getCode === 'function' ? m.getCode() ?? '' : m.code ?? ''),
      };
    });
  });
}

export interface ScreenMessages {
  strips: string[];
  toasts: string[];
  dialogs: { title: string; text: string }[];
}

/** Đọc message strip, toast và hộp thoại đang hiển thị (văn bản nguyên văn). */
export async function readScreenMessages(frame: Frame): Promise<ScreenMessages> {
  return frame.evaluate(() => {
    const vis = (e: Element) => (e as HTMLElement).offsetParent !== null || e.getClientRects().length > 0;
    const txt = (e: Element | null) => (e?.textContent || '').replace(/\s+/g, ' ').trim();
    const strips = Array.from(document.querySelectorAll('.sapMMsgStrip')).filter(vis).map(txt).filter(Boolean);
    const toasts = Array.from(document.querySelectorAll('.sapMMessageToast')).filter(vis).map(txt).filter(Boolean);
    const dialogs = Array.from(document.querySelectorAll('[role="dialog"], [role="alertdialog"]'))
      .filter(vis)
      .map((d) => ({
        title: txt(d.querySelector('.sapMDialogTitle, .sapMTitle, header')),
        text: txt(d.querySelector('.sapMDialogSection, section, .sapMDialogScrollCont')) || txt(d),
      }));
    return { strips, toasts, dialogs };
  });
}
