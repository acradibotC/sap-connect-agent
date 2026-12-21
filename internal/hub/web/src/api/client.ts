import { translate } from '../i18n';
import type {
  ChatEvent,
  ChatModel,
  HubState,
  ImportCandidate,
  ImportResult,
  Lang,
  NamingVerdict,
  PackagesResponse,
  PageSettings,
  PingResponse,
  ProjectInfo,
  ProjectView,
  FolderListing,
  FilePreview,
  System,
  SystemStatus,
  TemplateDetail,
  UploadResponse,
  UsageView,
} from '../types/api';
import { getHubKey } from './key';

export type FetchLike = typeof fetch;

export interface ApiClientOptions {
  getKey: () => string;
  getLang?: () => Lang;
  fetchImpl?: FetchLike;
}

export class ApiClient {
  private readonly getKey: () => string;
  private readonly getLang: () => Lang;
  private readonly fetchImpl: FetchLike;

  constructor(options: ApiClientOptions) {
    this.getKey = options.getKey;
    this.getLang = options.getLang ?? (() => 'vi');
    this.fetchImpl = options.fetchImpl ?? ((...args) => fetch(...args));
  }

  private t(key: string): string {
    return translate(this.getLang(), key);
  }

  async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const res = await this.fetchImpl(path, {
      method,
      headers: {
        'X-Hub-Key': this.getKey(),
        'Content-Type': 'application/json',
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const data = (await res.json().catch(() => ({}))) as { error?: string } & T;
    if (!res.ok) {
      const msg =
        data?.error ||
        (res.status === 401
          ? this.t('Thiếu khóa truy cập: mở lại trang từ /sap-connect:sap manage.')
          : this.t('Lỗi ') + res.status);
      throw new Error(msg);
    }
    return data;
  }

  ping(): Promise<PingResponse> {
    return this.request<PingResponse>('GET', '/api/ping');
  }

  getState(): Promise<HubState> {
    return this.request<HubState>('GET', '/api/state');
  }

  saveSystem(system: System, prevId?: string): Promise<{ ok: boolean }> {
    const query = prevId ? '?prev=' + encodeURIComponent(prevId) : '';
    return this.request<{ ok: boolean }>('POST', '/api/system' + query, system);
  }

  deleteSystem(id: string): Promise<{ ok: boolean }> {
    return this.request<{ ok: boolean }>('DELETE', '/api/system?id=' + encodeURIComponent(id));
  }

  testSystem(id: string): Promise<SystemStatus> {
    return this.request<SystemStatus>('POST', '/api/test?id=' + encodeURIComponent(id));
  }

  searchPackages(id: string, q: string): Promise<PackagesResponse> {
    const qs = new URLSearchParams({ id, q });
    return this.request<PackagesResponse>('GET', '/api/packages?' + qs.toString());
  }

  toggleSystem(id: string, field: 'disabled' | 'readOnly', on: boolean): Promise<System> {
    const qs = new URLSearchParams({ id, field, on: String(on) });
    return this.request<System>('POST', '/api/toggle?' + qs.toString());
  }

  forgetCredential(id: string): Promise<{ ok: boolean }> {
    return this.request<{ ok: boolean }>(
      'POST',
      '/api/credcache/forget?id=' + encodeURIComponent(id),
    );
  }

  setWinCred(id: string, password: string): Promise<{ ok: boolean }> {
    return this.request<{ ok: boolean }>('POST', '/api/wincred?id=' + encodeURIComponent(id), {
      password,
    });
  }

  deleteWinCred(id: string): Promise<{ ok: boolean }> {
    return this.request<{ ok: boolean }>('DELETE', '/api/wincred?id=' + encodeURIComponent(id));
  }

  listImport(): Promise<ImportCandidate[]> {
    return this.request<ImportCandidate[]>('GET', '/api/import');
  }

  doImport(from: string[]): Promise<ImportResult> {
    return this.request<ImportResult>('POST', '/api/import', { from });
  }

  getSettings(): Promise<PageSettings> {
    return this.request<PageSettings>('GET', '/api/settings');
  }

  saveSettings(settings: PageSettings): Promise<PageSettings> {
    return this.request<PageSettings>('POST', '/api/settings', settings);
  }

  listProjects(): Promise<ProjectInfo[]> {
    return this.request<ProjectInfo[]>('GET', '/api/projects');
  }

  addProject(dir: string): Promise<{ dir: string }> {
    const qs = new URLSearchParams({ dir });
    return this.request<{ dir: string }>('POST', '/api/projects?' + qs.toString());
  }

  // deleteAttachment deletes a file attached in .sap/inbox (and the text copy
  // of a workbook).
  deleteAttachment(dir: string, path: string): Promise<{ deleted: string[] }> {
    const qs = new URLSearchParams({ dir, path });
    return this.request<{ deleted: string[] }>('DELETE', '/api/project/inbox?' + qs.toString());
  }

  getTemplate(dir: string, name: string): Promise<TemplateDetail> {
    return this.request<TemplateDetail>('GET', '/api/project/template?' + new URLSearchParams({ dir, name }).toString());
  }

  // uploadTemplate saves a sample document; one of the same name goes to .old.
  async uploadTemplate(dir: string, file: File): Promise<void> {
    const qs = new URLSearchParams({ dir, name: file.name });
    const res = await this.fetchImpl('/api/project/template?' + qs.toString(), {
      method: 'POST',
      headers: { 'X-Hub-Key': this.getKey() },
      body: file,
    });
    if (!res.ok) {
      const data = (await res.json().catch(() => ({}))) as { error?: string };
      throw new Error(data?.error || this.t('Lỗi ') + res.status);
    }
  }

  saveTemplateNotes(dir: string, d: TemplateDetail): Promise<{ ok: boolean }> {
    const qs = new URLSearchParams({ dir, name: d.name });
    return this.request<{ ok: boolean }>('PUT', '/api/project/template?' + qs.toString(), {
      kind: d.kind,
      note: d.note,
      sheets: d.sheets.map(({ sheet, use, note }) => ({ sheet, use, note })),
    });
  }

  retireTemplate(dir: string, name: string): Promise<{ ok: boolean }> {
    return this.request<{ ok: boolean }>('DELETE', '/api/project/template?' + new URLSearchParams({ dir, name }).toString());
  }

  // suggestTemplateNotes lets Claude draft the notes; nothing is saved.
  async suggestTemplateNotes(dir: string, name: string, model: string, lang: string, signal: AbortSignal): Promise<TemplateDetail> {
    const qs = new URLSearchParams({ dir, name, model, lang });
    const res = await this.fetchImpl('/api/project/template/suggest?' + qs.toString(), {
      method: 'POST',
      signal,
      headers: { 'X-Hub-Key': this.getKey() },
    });
    const data = (await res.json().catch(() => ({}))) as { error?: string } & TemplateDetail;
    if (!res.ok) throw new Error(data.error || this.t('Lỗi ') + res.status);
    return data;
  }

  removeProject(dir: string): Promise<{ ok: boolean }> {
    const qs = new URLSearchParams({ dir });
    return this.request<{ ok: boolean }>('DELETE', '/api/projects?' + qs.toString());
  }

  pickFolder(start: string, title: string): Promise<{ dir: string }> {
    const qs = new URLSearchParams({ start, title });
    return this.request<{ dir: string }>('POST', '/api/pickfolder?' + qs.toString());
  }

  getProject(dir: string): Promise<ProjectView> {
    const qs = new URLSearchParams({ dir });
    return this.request<ProjectView>('GET', '/api/project?' + qs.toString());
  }

  listFiles(dir: string, path: string): Promise<FolderListing> {
    const qs = new URLSearchParams({ dir, path });
    return this.request<FolderListing>('GET', '/api/project/files?' + qs.toString());
  }

  readFile(dir: string, path: string): Promise<FilePreview> {
    const qs = new URLSearchParams({ dir, path });
    return this.request<FilePreview>('GET', '/api/project/file?' + qs.toString());
  }

  checkName(
    dir: string,
    pkg: string,
    type: string,
    name: string,
  ): Promise<NamingVerdict> {
    const qs = new URLSearchParams({ dir, package: pkg, type, name });
    return this.request<NamingVerdict>('GET', '/api/project/check?' + qs.toString());
  }

  setRuleOn(dir: string, scope: string, type: string, on: boolean): Promise<{ ok: boolean }> {
    const qs = new URLSearchParams({ dir, scope, type, on: String(on) });
    return this.request<{ ok: boolean }>('POST', '/api/project/rule?' + qs.toString());
  }

  getUsage(dir: string, days: '7' | '30' | 'all'): Promise<UsageView> {
    const qs = new URLSearchParams({ dir, days });
    return this.request<UsageView>('GET', '/api/project/usage?' + qs.toString());
  }

  decideProposal(
    dir: string,
    id: string,
    hash: string,
    accept: boolean,
  ): Promise<{ ok: boolean }> {
    const qs = new URLSearchParams({ dir, id, hash, accept: String(accept) });
    return this.request<{ ok: boolean }>('POST', '/api/project/proposal?' + qs.toString());
  }

  async uploadFile(dir: string, file: File): Promise<UploadResponse> {
    const qs = new URLSearchParams({ dir, name: file.name });
    const res = await this.fetchImpl('/api/project/upload?' + qs.toString(), {
      method: 'POST',
      headers: {
        'X-Hub-Key': this.getKey(),
      },
      body: file,
    });
    const data = (await res.json().catch(() => ({}))) as { error?: string } & UploadResponse;
    if (!res.ok) {
      throw new Error(data?.error || this.t('Lỗi ') + res.status);
    }
    return data;
  }

  async streamChat(
    dir: string,
    payload: { message: string; session: string; model: ChatModel },
    onEvent: (event: ChatEvent) => void,
    signal?: AbortSignal,
  ): Promise<void> {
    const qs = new URLSearchParams({ dir });
    const res = await this.fetchImpl('/api/project/chat?' + qs.toString(), {
      method: 'POST',
      signal,
      headers: {
        'X-Hub-Key': this.getKey(),
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(payload),
    });
    await this.readEvents(res, onEvent);
  }

  // checkSheets compares the doubtful sheets of an attached workbook with
  // pictures of them: Excel prints them, Claude looks.
  async checkSheets(
    dir: string,
    path: string,
    model: string,
    lang: string,
    onEvent: (event: ChatEvent) => void,
    signal?: AbortSignal,
  ): Promise<void> {
    const qs = new URLSearchParams({ dir, path, model, lang });
    const res = await this.fetchImpl('/api/project/sheetcheck?' + qs.toString(), {
      method: 'POST',
      signal,
      headers: { 'X-Hub-Key': this.getKey() },
    });
    await this.readEvents(res, onEvent);
  }

  private async readEvents(res: Response, onEvent: (event: ChatEvent) => void): Promise<void> {
    if (!res.ok) {
      const data = (await res.json().catch(() => ({}))) as { error?: string };
      throw new Error(data?.error || this.t('Lỗi ') + res.status);
    }
    if (!res.body) return;
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      let idx: number;
      while ((idx = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, idx);
        buf = buf.slice(idx + 1);
        if (!line.trim()) continue;
        onEvent(JSON.parse(line) as ChatEvent);
      }
    }
    if (buf.trim()) {
      onEvent(JSON.parse(buf) as ChatEvent);
    }
  }
}

let currentLang: Lang = 'vi';

export function setClientLang(lang: Lang): void {
  currentLang = lang;
}

export const apiClient = new ApiClient({
  getKey: getHubKey,
  getLang: () => currentLang,
});
