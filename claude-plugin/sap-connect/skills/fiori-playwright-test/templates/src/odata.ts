import type { Frame } from '@playwright/test';
import { APP_ID } from './env';

/**
 * GET the app's own OData V4 service inside the page (same session, the user's cookies).
 * GET only: never write through this helper.
 * Service URL: the main model of the app's component; fallback: a URL already loaded by the page.
 */
export interface ODataResponse {
  status: number;
  url: string;
  text: string;
}

export async function odataGetRaw(frame: Frame, relPath: string, servicePathHint = ''): Promise<ODataResponse> {
  return frame.evaluate(
    async ([rel, appId, hint]) => {
      const w = window as any;
      let base = '';
      try {
        const reg =
          w.sap?.ui?.require?.('sap/ui/core/ComponentRegistry') ??
          w.sap?.ui?.require?.('sap/ui/core/Component')?.registry ??
          w.sap?.ui?.core?.Component?.registry;
        const comps: any[] = reg?.filter ? reg.filter((c: any) => c?.getManifestEntry?.('/sap.app/id') === appId) : [];
        const model = comps[0]?.getModel?.();
        base = (model?.getServiceUrl?.() ?? model?.sServiceUrl ?? '') as string;
      } catch {
        /* ignore */
      }
      if (!base && hint) {
        const hit = performance.getEntriesByType('resource').map((r) => r.name).find((n) => n.includes(hint));
        if (hit) base = hit.slice(0, hit.indexOf(hint) + hint.length);
      }
      if (!base) throw new Error(`OData service URL of ${appId} not found (component not loaded?).`);
      const url = new URL(rel, new URL(base, location.href)).toString();
      const res = await fetch(url, { method: 'GET', credentials: 'include', headers: { Accept: 'application/json' } });
      return { status: res.status, url, text: await res.text() };
    },
    [relPath, APP_ID, servicePathHint] as const,
  );
}

export async function odataGet<T = any>(frame: Frame, relPath: string, servicePathHint = ''): Promise<T> {
  const r = await odataGetRaw(frame, relPath, servicePathHint);
  if (r.status < 200 || r.status >= 300) throw new Error(`OData GET ${relPath} → HTTP ${r.status}: ${r.text.slice(0, 400)}`);
  return JSON.parse(r.text) as T;
}

/** Quote a string literal for $filter / keys. */
export const q = (s: string) => s.replace(/'/g, "''");
export const enc = (s: string) => encodeURIComponent(s);

/** Poll until a GET result satisfies ok() (e.g. a status set by a background job). */
export async function waitForOData<T>(frame: Frame, relPath: string, ok: (r: T) => boolean, timeoutMs = 90_000): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  let last: T | undefined;
  while (Date.now() < deadline) {
    last = await odataGet<T>(frame, relPath);
    if (ok(last)) return last;
    await new Promise((r) => setTimeout(r, 3000));
  }
  throw new Error(`OData ${relPath} did not reach the expected state in ${timeoutMs / 1000}s; last: ${JSON.stringify(last).slice(0, 400)}`);
}
