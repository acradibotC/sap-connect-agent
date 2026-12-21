export type Lang = 'vi' | 'en' | 'ja';

export type ThemeId =
  | 'auto'
  | 'joule'
  | 'joule_dark'
  | 'horizon'
  | 'horizon_dark'
  | 'hcb'
  | 'hcw';

export type SystemKind = 'btp' | 's4-public' | 's4-private' | 'onprem' | 'legacy';

export type AuthMethod = 'wincred' | 'keepassxc' | 'sso' | 'cookie';

export interface PingResponse {
  ok: boolean;
  build: string;
}

export interface PageSettings {
  lang: Lang;
  theme: ThemeId;
}

export interface System {
  id: string;
  name: string;
  kind: SystemKind | string;
  url?: string;
  client: string;
  language?: string;
  user?: string;
  auth: AuthMethod | string;
  cookieFile?: string;
  keepassxcUrl?: string;
  credentialCacheHours?: number;
  insecure?: boolean;
  readOnly: boolean;
  allowedPackages?: string[];
  enableTransports?: boolean;
  allowTransportableEdits?: boolean;
  blockFreeSQL?: boolean;
  guiLogonEntry?: string;
  projects?: string[];
  notes?: string;
  disabled?: boolean;
}

export interface SystemStatus {
  at: string;
  ok: boolean;
  message: string;
}

export interface HubState {
  registry: string;
  systems: System[];
  status: Record<string, SystemStatus>;
  keepassxcPaired: boolean;
  credcache: Record<string, string>;
  credcacheSupported: boolean;
  wincred: Record<string, boolean>;
  wincredSupported: boolean;
}

export interface PackageInfo {
  name: string;
  description: string;
}

export interface PackagesResponse {
  packages: PackageInfo[];
  truncated: boolean;
}

export interface ImportCandidate extends System {
  from: string;
  hadPassword: boolean;
  exists: boolean;
  problem?: string;
}

export interface ImportResult {
  added: number;
}

export interface ProjectInfo {
  dir: string;
  name: string;
  hasRules: boolean;
}

export interface NamingRule {
  type: string;
  pattern?: string;
  sameAs?: string;
  example?: string;
  source?: string;
  note?: string;
  off?: boolean;
}

export interface ScopeView {
  id: string;
  title: string;
  packages: string[];
  default: boolean;
  rules: NamingRule[];
  exceptions: string[];
}

export interface GuidanceItem {
  kind: 'li' | 'p' | 'row' | 'code' | string;
  text: string;
}

export interface GuidanceSection {
  file: string;
  title: string;
  items: GuidanceItem[];
}

export interface SkillView {
  name: string;
  description: string;
  content: string;
}

export interface TemplateView {
  name: string;
  size: number;
  modified: string;
  old: number;
  kind?: TemplateKind;
  noted?: number;
  excel?: boolean;
}

export type TemplateKind = '' | 'BD' | 'DD' | 'other';
export type SheetUse = '' | 'always' | 'each' | 'ask' | 'never';

export interface TemplateSheet {
  index: number;
  sheet: string;
  hidden?: boolean;
  use: SheetUse;
  note: string;
}

export interface TemplateDetail {
  name: string;
  kind: TemplateKind;
  note: string;
  sheets: TemplateSheet[];
  gone?: string[];
  cost?: number;
}

export interface ProposalView {
  id: string;
  hash: string;
  title: string;
  reason?: string;
  naming?: NamingRule & { scope: string };
  exception?: { scope: string; name: string };
  skill?: { name: string; content: string };
  template?: { name: string; content?: string; copyFrom?: string };
  text?: { file: string; section?: string; old?: string; new?: string };
  current?: NamingRule;
  replaces?: boolean;
  size?: number;
  problem?: string;
}

export interface ProjectView extends ProjectInfo {
  status?: string;
  approved?: string;
  systems: string[];
  scopes: ScopeView[];
  problem?: string;
  guidance: GuidanceSection[];
  proposals: ProposalView[];
  skills: SkillView[];
  templates: TemplateView[];
  history: string[];
}

export interface NamingVerdict {
  result: 'ok' | 'bad' | 'skip';
  why?: 'local' | 'ignored' | 'generated' | 'exception' | 'off' | 'none' | string;
  scope?: string;
  title?: string;
  example?: string;
  note?: string;
}

export interface TokenSum {
  in: number;
  out: number;
  cacheRead: number;
  cacheWrite: number;
  cost: number;
  unpriced?: number;
}

export interface UsageModel extends TokenSum {
  model: string;
}

export interface UsageDay extends TokenSum {
  day: string;
}

export interface UsageSession extends TokenSum {
  id: string;
  title: string;
  source: string;
  first: string;
  last: string;
  models: string[];
}

export interface UsageView {
  days: number;
  total: TokenSum;
  models: UsageModel[];
  byDay: UsageDay[];
  sessions: UsageSession[];
  sessionCount: number;
  files: number;
  scanned: string;
}

export interface UploadResponse {
  path: string;
  text?: string;
  warning?: string;
  sheets?: number;
  // check names the sheets of a workbook worth comparing with their picture.
  check?: string[];
}

export interface ChatEvent {
  t: 'session' | 'text' | 'tool' | 'denied' | 'guard' | 'step' | 'sheet' | 'done' | 'error';
  text?: string;
  name?: string;
  files?: string[];
  cost?: number;
  usage?: TokenSum;
  model?: string;
}

export type ChatModel = 'sonnet' | 'opus' | 'haiku';

// One folder of a project, as GET /api/project/files answers it.
export interface FileEntry {
  name: string;
  path: string;
  dir: boolean;
  size?: number;
}

export interface FolderListing {
  path: string;
  entries: FileEntry[];
  cut?: boolean;
}

// A file of a project, as GET /api/project/file answers it.
// kind: text, image and pdf (dataUrl), sheet (sheets), document (text is
// Markdown made from a Word or PowerPoint file), binary (note says why).
export interface FilePreview {
  path: string;
  size: number;
  kind: 'text' | 'image' | 'pdf' | 'sheet' | 'document' | 'binary';
  text?: string;
  dataUrl?: string;
  sheets?: SheetGrid[];
  binary?: boolean;
  cut?: boolean;
  note?: 'tooLarge' | 'oldOffice' | 'unreadable';
}

// One sheet of a workbook or a CSV file; merges are zero-based.
export interface SheetGrid {
  name: string;
  hidden?: boolean;
  rows: string[][];
  merges?: { r: number; c: number; rs: number; cs: number }[];
  cut?: boolean;
}
