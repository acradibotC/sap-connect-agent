import type { IncomingMessage, ServerResponse } from 'node:http';
import type { Plugin } from 'vite';
import type { PageSettings, System } from '../src/types/api';
import {
  createInitialHubState,
  createInitialImportCandidates,
  createInitialProjects,
  createInitialSettings,
  createMockUsage,
  MOCK_PACKAGES,
} from './fixtures';

function readBody(req: IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on('data', (c: Buffer) => chunks.push(c));
    req.on('end', () => resolve(Buffer.concat(chunks).toString('utf8')));
    req.on('error', reject);
  });
}

function sendJson(res: ServerResponse, status: number, payload: unknown): void {
  res.statusCode = status;
  res.setHeader('Content-Type', 'application/json');
  res.end(JSON.stringify(payload));
}

function globMatch(pattern: string, value: string): boolean {
  const escaped = pattern
    .toUpperCase()
    .replace(/[.+^${}()|[\]\\]/g, '\\$&')
    .replace(/\*/g, '.*')
    .replace(/\?/g, '.');
  return new RegExp(`^${escaped}$`).test(value.toUpperCase());
}

// Dev-only Vite middleware serving mock /api/* endpoints shaped like the real Go hub.
// Never included in production builds (`vite build`).
export function hubMockPlugin(): Plugin {
  return {
    name: 'hub-dev-mocks',
    apply: 'serve',
    configureServer(server) {
      const hubState = createInitialHubState();
      const candidates = createInitialImportCandidates();
      const projects = createInitialProjects();
      let settings: PageSettings = createInitialSettings();

      server.middlewares.use(async (req, res, next) => {
        if (!req.url || !req.url.startsWith('/api/')) {
          return next();
        }
        const url = new URL(req.url, 'http://localhost');
        const path = url.pathname;
        const method = (req.method || 'GET').toUpperCase();
        const q = url.searchParams;

        // Require X-Hub-Key header (just like Go hub)
        if (!req.headers['x-hub-key']) {
          return sendJson(res, 401, {
            error: 'missing or wrong key: open the address sap_manage gave',
          });
        }

        if (method === 'GET' && path === '/api/ping') {
          return sendJson(res, 200, { ok: true, build: 'dev-mock-2026.12' });
        }

        if (method === 'GET' && path === '/api/settings') {
          return sendJson(res, 200, settings);
        }

        if (method === 'POST' && path === '/api/settings') {
          const body = JSON.parse(await readBody(req)) as PageSettings;
          settings = { lang: body.lang, theme: body.theme };
          return sendJson(res, 200, settings);
        }

        if (method === 'GET' && path === '/api/state') {
          return sendJson(res, 200, hubState);
        }

        if (method === 'POST' && path === '/api/system') {
          const body = JSON.parse(await readBody(req)) as System;
          const id = (body.id || '').trim().toLowerCase();
          if (!/^[a-z0-9][a-z0-9_-]{0,39}$/.test(id)) {
            return sendJson(res, 400, {
              error: 'the id must be 1-40 lower-case letters, digits, - or _',
            });
          }
          if (!body.url && !body.guiLogonEntry) {
            return sendJson(res, 400, {
              error: 'give an ADT URL, an SAP Logon entry, or both',
            });
          }
          const normalized: System = { ...body, id, name: body.name?.trim() || id };
          const prev = (q.get('prev') || '').toLowerCase();
          const idx = hubState.systems.findIndex((s) => s.id === (prev || id));
          if (prev && idx >= 0) {
            hubState.systems[idx] = normalized;
          } else if (idx >= 0) {
            return sendJson(res, 400, { error: `two systems are called "${id}"` });
          } else {
            hubState.systems.push(normalized);
          }
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'DELETE' && path === '/api/system') {
          const id = (q.get('id') || '').toLowerCase();
          const before = hubState.systems.length;
          hubState.systems = hubState.systems.filter((s) => s.id !== id);
          if (hubState.systems.length === before) {
            return sendJson(res, 404, { error: 'system not found' });
          }
          delete hubState.credcache[id];
          delete hubState.wincred[id];
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'POST' && path === '/api/test') {
          const id = (q.get('id') || '').toLowerCase();
          const sys = hubState.systems.find((s) => s.id === id);
          if (!sys) return sendJson(res, 404, { error: 'system not found' });
          await new Promise((r) => setTimeout(r, 350));
          let ok = true;
          let message = 'ADT discovery OK (200)';
          if (sys.auth === 'wincred' && !hubState.wincred[sys.id]) {
            ok = false;
            message = 'no password is saved for this system in the Windows Credential Manager';
          } else if (sys.id === 'ecc-qa' && !sys.insecure) {
            ok = false;
            message =
              'Get "https://eccqa.internal.corp:8443/sap/bc/adt/discovery": tls: failed to verify certificate: x509: certificate signed by unknown authority';
          }
          const st = { at: new Date().toISOString(), ok, message };
          hubState.status[sys.id] = st;
          if (ok && sys.auth === 'keepassxc' && (sys.credentialCacheHours || 0) > 0) {
            hubState.credcache[sys.id] = new Date(
              Date.now() + (sys.credentialCacheHours || 1) * 3600 * 1000,
            ).toISOString();
          }
          return sendJson(res, 200, st);
        }

        if (method === 'GET' && path === '/api/packages') {
          const pattern = (q.get('q') || 'Z*').trim().toUpperCase();
          const matches = MOCK_PACKAGES.filter((p) => globMatch(pattern || 'Z*', p.name));
          return sendJson(res, 200, { packages: matches, truncated: false });
        }

        if (method === 'POST' && path === '/api/toggle') {
          const id = (q.get('id') || '').toLowerCase();
          const field = q.get('field');
          const on = q.get('on') === 'true';
          const sys = hubState.systems.find((s) => s.id === id);
          if (!sys) return sendJson(res, 404, { error: 'system not found' });
          if (field === 'disabled') sys.disabled = on;
          else if (field === 'readOnly') sys.readOnly = on;
          else return sendJson(res, 400, { error: 'field must be disabled or readOnly' });
          return sendJson(res, 200, sys);
        }

        if (method === 'POST' && path === '/api/credcache/forget') {
          const id = (q.get('id') || '').toLowerCase();
          delete hubState.credcache[id];
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'POST' && path === '/api/wincred') {
          const id = (q.get('id') || '').toLowerCase();
          const body = JSON.parse(await readBody(req)) as { password?: string };
          if (!body.password) return sendJson(res, 400, { error: 'the password is empty' });
          hubState.wincred[id] = true;
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'DELETE' && path === '/api/wincred') {
          const id = (q.get('id') || '').toLowerCase();
          hubState.wincred[id] = false;
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'GET' && path === '/api/import') {
          return sendJson(
            res,
            200,
            candidates.map((c) => ({
              ...c,
              exists: hubState.systems.some((s) => s.id === c.id),
            })),
          );
        }

        if (method === 'POST' && path === '/api/import') {
          const body = JSON.parse(await readBody(req)) as { from: string[] };
          let added = 0;
          for (const c of candidates) {
            const exists = hubState.systems.some((s) => s.id === c.id);
            if ((body.from || []).includes(c.from) && !exists && !c.problem) {
              const { from: _f, hadPassword: _h, exists: _e, problem: _p, ...sys } = c;
              hubState.systems.push(sys);
              added++;
            }
          }
          return sendJson(res, 200, { added });
        }

        if (method === 'GET' && path === '/api/projects') {
          return sendJson(
            res,
            200,
            projects.map(({ dir, name, hasRules }) => ({ dir, name, hasRules })),
          );
        }

        if (method === 'POST' && path === '/api/projects') {
          const dir = (q.get('dir') || '').trim();
          if (!dir) return sendJson(res, 400, { error: '"" is not a full folder path' });
          if (!projects.some((p) => p.dir.toLowerCase() === dir.toLowerCase())) {
            const parts = dir.replace(/[/\\]+$/, '').split(/[/\\]/);
            projects.push({
              dir,
              name: parts[parts.length - 1] || dir,
              hasRules: false,
              systems: [],
              scopes: [],
              guidance: [],
              skills: [],
              templates: [],
              proposals: [],
              history: [],
            });
          }
          return sendJson(res, 200, { dir });
        }

        if (method === 'DELETE' && path === '/api/projects') {
          const dir = (q.get('dir') || '').toLowerCase();
          const idx = projects.findIndex((p) => p.dir.toLowerCase() === dir);
          if (idx >= 0) projects.splice(idx, 1);
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'POST' && path === '/api/pickfolder') {
          return sendJson(res, 200, { dir: q.get('start') || 'D:\\Projects\\SAP-Finance-RAP' });
        }

        if (method === 'GET' && path === '/api/project') {
          const dir = (q.get('dir') || '').toLowerCase();
          const pj = projects.find((p) => p.dir.toLowerCase() === dir);
          if (!pj) return sendJson(res, 404, { error: `"${q.get('dir')}" is not on the project list` });
          return sendJson(res, 200, pj);
        }

        if (method === 'GET' && path === '/api/project/check') {
          const dir = (q.get('dir') || '').toLowerCase();
          const pj = projects.find((p) => p.dir.toLowerCase() === dir);
          if (!pj) return sendJson(res, 404, { error: 'project not found' });
          const pkg = (q.get('package') || '').trim().toUpperCase();
          const type = (q.get('type') || '').trim().toUpperCase();
          const name = (q.get('name') || '').trim().toUpperCase();
          if (pkg.startsWith('$')) return sendJson(res, 200, { result: 'skip', why: 'local' });
          const scope =
            pj.scopes.find((s) => s.packages.some((g) => globMatch(g, pkg))) ||
            pj.scopes.find((s) => s.default);
          if (!scope) return sendJson(res, 200, { result: 'skip', why: 'none' });
          if (scope.exceptions.some((e) => e.toUpperCase() === name)) {
            return sendJson(res, 200, { result: 'skip', why: 'exception', scope: scope.id, title: scope.title });
          }
          let rule = scope.rules.find((r) => r.type === type);
          if (rule?.off) {
            return sendJson(res, 200, { result: 'skip', why: 'off', scope: scope.id, title: scope.title });
          }
          if (rule?.sameAs) {
            rule = scope.rules.find((r) => r.type === rule?.sameAs);
          }
          if (!rule?.pattern) {
            return sendJson(res, 200, { result: 'skip', why: 'none', scope: scope.id, title: scope.title });
          }
          const ok = new RegExp(rule.pattern).test(name);
          return sendJson(res, 200, {
            result: ok ? 'ok' : 'bad',
            scope: scope.id,
            title: scope.title,
            example: rule.example,
            note: rule.note,
          });
        }

        if (method === 'POST' && path === '/api/project/rule') {
          const dir = (q.get('dir') || '').toLowerCase();
          const pj = projects.find((p) => p.dir.toLowerCase() === dir);
          if (!pj) return sendJson(res, 404, { error: 'project not found' });
          const sc = pj.scopes.find((s) => s.id === q.get('scope'));
          const rule = sc?.rules.find((r) => r.type === q.get('type'));
          if (rule) rule.off = q.get('on') !== 'true';
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'GET' && path === '/api/project/usage') {
          const daysRaw = q.get('days') || '30';
          const days = daysRaw === 'all' ? 0 : Number(daysRaw) || 30;
          return sendJson(res, 200, createMockUsage(days));
        }

        if (method === 'POST' && path === '/api/project/proposal') {
          const dir = (q.get('dir') || '').toLowerCase();
          const pj = projects.find((p) => p.dir.toLowerCase() === dir);
          if (!pj) return sendJson(res, 404, { error: 'project not found' });
          const id = q.get('id') || '';
          const accept = q.get('accept') === 'true';
          const idx = pj.proposals.findIndex((p) => p.id === id);
          if (idx >= 0) {
            const [prop] = pj.proposals.splice(idx, 1);
            pj.history.unshift(
              `2026-12-18 11:30 · ${accept ? 'Duyệt' : 'Từ chối'} đề xuất: ${prop.title}`,
            );
          }
          return sendJson(res, 200, { ok: true });
        }

        if (method === 'POST' && path === '/api/project/upload') {
          const name = (q.get('name') || 'file.txt').replace(/[^a-zA-Z0-9._ ()-]+/g, '_');
          await readBody(req);
          const isExcel = /\.xls[xm]$/i.test(name);
          return sendJson(res, 200, {
            path: `.sap/inbox/${name}`,
            ...(isExcel ? { text: `.sap/inbox/${name}.txt` } : {}),
          });
        }

        if (method === 'POST' && path === '/api/project/chat') {
          const dir = (q.get('dir') || '').toLowerCase();
          const pj = projects.find((p) => p.dir.toLowerCase() === dir);
          if (!pj) return sendJson(res, 404, { error: 'project not found' });
          const body = JSON.parse(await readBody(req)) as {
            message: string;
            session: string;
            model: string;
          };
          res.statusCode = 200;
          res.setHeader('Content-Type', 'application/x-ndjson');
          res.setHeader('Cache-Control', 'no-store');
          const writeEvt = (evt: unknown) => res.write(JSON.stringify(evt) + '\n');
          const session = body.session || '11112222-3333-4444-5555-666677778888';
          writeEvt({ t: 'session', text: session, model: `claude-${body.model || 'sonnet'}-4-6` });
          await new Promise((r) => setTimeout(r, 150));
          writeEvt({ t: 'tool', name: 'Read', text: '.sap/naming.yaml' });
          await new Promise((r) => setTimeout(r, 200));
          writeEvt({
            t: 'text',
            text: `Mình đã đọc bộ quy tắc hiện tại của dự án ${pj.name}. Với yêu cầu "${body.message.slice(0, 80)}", mình đã soạn một đề xuất mẫu để bạn duyệt ở khung đề xuất.`,
          });
          const newId = `mock-prop-${Date.now()}.yaml`;
          pj.proposals.push({
            id: newId,
            hash: `hash-${Date.now()}`,
            title: 'Đề xuất từ khung chat (mock)',
            reason: `Theo yêu cầu: ${body.message.slice(0, 100)}`,
            exception: { scope: pj.scopes[0]?.id || 'rap', name: 'ZCL_CHAT_EXAMPLE' },
          });
          await new Promise((r) => setTimeout(r, 150));
          writeEvt({
            t: 'done',
            model: `claude-${body.model || 'sonnet'}-4-6`,
            usage: { in: 1250, out: 340, cacheRead: 8400, cacheWrite: 520, cost: 0.0142 },
          });
          res.end();
          return;
        }

        return sendJson(res, 404, { error: `unknown mock route: ${method} ${path}` });
      });
    },
  };
}
