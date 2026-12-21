import type { System, TokenSum } from '../types/api';

export interface KindMeta {
  label: string;
  cloud: boolean;
  icon: string;
}

export function getKinds(L: (key: string) => string): Record<string, KindMeta> {
  return {
    btp: { label: 'BTP ABAP', cloud: true, icon: 'cloud' },
    's4-public': { label: 'S/4HANA Public Cloud', cloud: true, icon: 'cloud' },
    's4-private': { label: 'S/4HANA Private Cloud', cloud: true, icon: 'cloud' },
    onprem: { label: 'On-premise', cloud: false, icon: 'building' },
    legacy: { label: L('Hệ thống cũ (ECC)'), cloud: false, icon: 'history' },
  };
}

export function kindOf(kind: string | undefined, L: (key: string) => string): KindMeta {
  const kinds = getKinds(L);
  if (kind && kinds[kind]) return kinds[kind];
  return { label: kind || L('Không rõ'), cloud: false, icon: 'it-system' };
}

export function getAuthLabels(L: (key: string) => string): Record<string, string> {
  return {
    wincred: 'Windows Credential Manager',
    keepassxc: 'KeePassXC',
    sso: L('SSO trình duyệt'),
    cookie: L('File cookie'),
  };
}

export function authLabel(auth: string | undefined, L: (key: string) => string): string {
  const map = getAuthLabels(L);
  return (auth && map[auth]) || auth || '';
}

export function typeName(t: string, L: (key: string) => string): string {
  const map: Record<string, string> = {
    DEVC: L('Package'),
    DDLS: 'CDS view',
    BDEF: 'Behavior definition',
    DDLX: 'Metadata extension',
    DCLS: 'Access control',
    SRVD: 'Service definition',
    SRVB: 'Service binding',
    SRVC: 'Consumption model',
    SAJC: 'Job catalog entry',
    SAJT: 'Job template',
    HTTP: 'HTTP service',
    SIA1: 'Business catalog',
    SIA6: 'IAM app',
    SCO1: 'Communication scenario',
    SCO3: 'Outbound service',
    CLAS: 'Class',
    INTF: 'Interface',
    PROG: 'Program',
    FUGR: 'Function group',
    DTEL: 'Data element',
    DOMA: 'Domain',
    TABL: L('Bảng, structure'),
    MSAG: 'Message class',
    APLO: 'Application log',
  };
  return map[t] || t;
}

export function plain(s: string | undefined | null): string {
  return String(s || '').replace(/\*\*|`/g, '');
}

export function fmtTime(t: string | undefined | null, locale: string): string {
  if (!t) return '';
  const d = new Date(t);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString(locale);
}

export function dec(n: number, d: number, locale: string): string {
  return n.toLocaleString(locale, { maximumFractionDigits: d });
}

export function tok(n: number, locale: string, L: (key: string) => string): string {
  if (n >= 1e9) return dec(n / 1e9, 2, locale) + L(' tỷ');
  if (n >= 1e6) return dec(n / 1e6, 1, locale) + L(' triệu');
  if (n >= 1e4) return dec(Math.round(n / 1e3), 0, locale) + L(' nghìn');
  return dec(n, 0, locale);
}

export function shortTok(
  n: number,
  locale: string,
  L: (key: string) => string,
): [string, string] {
  if (n >= 1e9) return [dec(n / 1e9, 2, locale), L('tỷ')];
  if (n >= 1e6) return [dec(n / 1e6, 1, locale), 'tr'];
  if (n >= 1e3) return [dec(n / 1e3, 0, locale), 'k'];
  return [String(n), ''];
}

export function usd(c: number, locale: string): string {
  return (
    '~$' +
    (c >= 100 ? dec(Math.round(c), 0, locale) : c >= 1 ? dec(c, 2, locale) : dec(c, 4, locale))
  );
}

export function allTok(s: Pick<TokenSum, 'in' | 'out' | 'cacheRead' | 'cacheWrite'>): number {
  return s.in + s.out + s.cacheRead + s.cacheWrite;
}

export function modelName(m: string | undefined | null): string {
  const x = /^claude-([a-z]+)-(\d+)(?:-(\d+))?/.exec(m || '');
  if (!x) return m || '?';
  return x[1][0].toUpperCase() + x[1].slice(1) + ' ' + x[2] + (x[3] ? '.' + x[3] : '');
}

export function kb(n: number): string {
  if (n < 1024) return n + ' B';
  if (n < 1048576) return Math.round(n / 1024) + ' KB';
  return (n / 1048576).toFixed(1) + ' MB';
}

export function allowsAnyPackageWrite(s: System): boolean {
  if (!s.url || s.readOnly) return false;
  if (!s.allowedPackages || s.allowedPackages.length === 0) return true;
  return s.allowedPackages.includes('*');
}
