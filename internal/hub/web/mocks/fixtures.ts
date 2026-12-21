import type {
  HubState,
  ImportCandidate,
  PackageInfo,
  PageSettings,
  ProjectView,
  UsageView,
} from '../src/types/api';

export function createInitialSettings(): PageSettings {
  return { lang: 'vi', theme: 'auto' };
}

export function createInitialHubState(): HubState {
  const now = Date.now();
  const hour = 3600 * 1000;
  return {
    registry: 'C:\\Users\\demo\\AppData\\Roaming\\vsp\\sap-systems.json',
    keepassxcPaired: true,
    credcacheSupported: true,
    wincredSupported: true,
    credcache: {
      'btp-dev': new Date(now + 6 * hour).toISOString(),
    },
    wincred: {
      's4-pub-dev': true,
      'ecc-qa': false,
    },
    systems: [
      {
        id: 'btp-dev',
        name: 'BTP ABAP Trial / Dev',
        kind: 'btp',
        url: 'https://dev-abap.abap.eu10.hana.ondemand.com',
        client: '100',
        language: 'EN',
        user: 'dev@example.com',
        auth: 'keepassxc',
        credentialCacheHours: 8,
        readOnly: false,
        allowedPackages: ['ZDEMO*', '$TMP'],
        blockFreeSQL: true,
        enableTransports: true,
        allowTransportableEdits: false,
        projects: ['D:\\Projects\\SAP-Sales-RAP'],
        notes: 'Development tenant for RAP services',
      },
      {
        id: 's4-pub-dev',
        name: 'S/4HANA Cloud Dev',
        kind: 's4-public',
        url: 'https://my401234-api.s4hana.cloud.sap',
        client: '100',
        language: 'EN',
        user: 'CB9980000123',
        auth: 'wincred',
        readOnly: false,
        allowedPackages: ['*'],
        blockFreeSQL: true,
        enableTransports: true,
        allowTransportableEdits: true,
        notes: 'Wildcard write access — review before production rollout',
      },
      {
        id: 's4-priv-prd',
        name: 'S/4HANA Private Production',
        kind: 's4-private',
        url: 'https://s4prd.internal.corp:44300',
        client: '500',
        language: 'EN',
        user: 'PRD_AUDIT',
        auth: 'sso',
        readOnly: true,
        blockFreeSQL: true,
        notes: 'Production read-only inspection',
      },
      {
        id: 'ecc-qa',
        name: 'ECC Quality Assurance',
        kind: 'legacy',
        url: 'https://eccqa.internal.corp:8443',
        client: '300',
        language: 'JA',
        user: 'DEVELOPER01',
        auth: 'wincred',
        insecure: false,
        readOnly: false,
        allowedPackages: ['ZFI*'],
        guiLogonEntry: 'ECC QA (300)',
        notes: 'Internal TLS cert; password not yet saved',
      },
      {
        id: 'onprem-sandbox',
        name: 'ABAP 2023 Sandbox',
        kind: 'onprem',
        url: 'https://s4sbx.internal.corp:44301',
        client: '200',
        language: 'EN',
        user: 'SBX_USER',
        auth: 'keepassxc',
        credentialCacheHours: 4,
        readOnly: false,
        allowedPackages: ['ZSBX*', '$TMP'],
        blockFreeSQL: true,
        guiLogonEntry: 'S4 Sandbox',
      },
      {
        id: 'gui-only-hr',
        name: 'HR Legacy (GUI only)',
        kind: 'legacy',
        client: '400',
        auth: 'keepassxc',
        readOnly: true,
        guiLogonEntry: 'HR PRD GUI',
        disabled: true,
        notes: 'No ADT available; SAP GUI scripting only',
      },
    ],
    status: {
      'btp-dev': {
        at: new Date(now - 25 * 60 * 1000).toISOString(),
        ok: true,
        message: 'ADT discovery OK (200)',
      },
      's4-priv-prd': {
        at: new Date(now - 2 * hour).toISOString(),
        ok: true,
        message: 'ADT discovery OK (200)',
      },
      'ecc-qa': {
        at: new Date(now - 50 * 60 * 1000).toISOString(),
        ok: false,
        message: 'Get "https://eccqa.internal.corp:8443/sap/bc/adt/discovery": tls: failed to verify certificate: x509: certificate signed by unknown authority',
      },
    },
  };
}

export const MOCK_PACKAGES: PackageInfo[] = [
  { name: '$TMP', description: 'Local objects' },
  { name: 'ZDEMO', description: 'Demo root package' },
  { name: 'ZDEMO_RAP', description: 'RAP Sales Order demo' },
  { name: 'ZDEMO_FI', description: 'Finance extensions' },
  { name: 'ZFI_CORE', description: 'Finance core enhancements' },
  { name: 'ZFI_REPORT', description: 'Finance analytical reports' },
  { name: 'ZMM_PO', description: 'Purchase order extensions' },
  { name: 'ZRAP_FUN_PF908', description: 'PF908 RAP function package' },
  { name: 'ZSBX_TEST', description: 'Sandbox test package' },
];

export function createInitialImportCandidates(): ImportCandidate[] {
  return [
    {
      from: 'sap-btp-qa',
      id: 'btp-qa',
      name: 'sap-btp-qa',
      kind: 'btp',
      url: 'https://qa-abap.abap.eu10.hana.ondemand.com',
      client: '100',
      user: 'qa@example.com',
      auth: 'keepassxc',
      readOnly: true,
      blockFreeSQL: true,
      hadPassword: true,
      exists: false,
    },
    {
      from: 'sap-btp-dev',
      id: 'btp-dev',
      name: 'sap-btp-dev',
      kind: 'btp',
      url: 'https://dev-abap.abap.eu10.hana.ondemand.com',
      client: '100',
      user: 'dev@example.com',
      auth: 'keepassxc',
      readOnly: false,
      hadPassword: false,
      exists: true,
    },
    {
      from: 'sap-broken',
      id: 'broken',
      name: 'sap-broken',
      kind: 'onprem',
      url: 'ftp://invalid',
      client: '10',
      auth: 'keepassxc',
      readOnly: true,
      hadPassword: false,
      exists: false,
      problem: 'the URL must be http(s)://host[:port], without a user or password in it',
    },
  ];
}

export function createInitialProjects(): ProjectView[] {
  return [
    {
      dir: 'D:\\Projects\\SAP-Sales-RAP',
      name: 'SAP-Sales-RAP',
      hasRules: true,
      status: 'approved',
      approved: '2026-11-20',
      systems: ['btp-dev', 's4-pub-dev'],
      scopes: [
        {
          id: 'rap',
          title: 'RAP Business Objects',
          packages: ['ZDEMO*', 'ZRAP_FUN_*'],
          default: true,
          rules: [
            {
              type: 'DDLS',
              pattern: '^Z[IRC]_[A-Z0-9_]+$',
              example: 'ZI_SALES_ORDER',
              source: 'Naming Convention v2.1',
              note: 'I = Interface, R = Restricted reuse, C = Consumption',
            },
            {
              type: 'BDEF',
              sameAs: 'DDLS',
              source: 'SAP RAP Guide',
            },
            {
              type: 'CLAS',
              pattern: '^Z(BP|CL)_[A-Z0-9_]+$',
              example: 'ZBP_I_SALES_ORDER',
              source: 'Naming Convention v2.1',
            },
            {
              type: 'TABL',
              pattern: '^Z[A-Z0-9_]+_(T|D|S)$',
              example: 'ZSALES_HDR_T',
              source: 'Legacy DB Rule',
              off: true,
            },
          ],
          exceptions: ['ZCL_LEGACY_HELPER', 'ZOLD_ORDER_VIEW'],
        },
        {
          id: 'fi',
          title: 'Finance Extensions',
          packages: ['ZFI*'],
          default: false,
          rules: [
            {
              type: 'DDLS',
              pattern: '^ZFI_[IRC]_[A-Z0-9_]+$',
              example: 'ZFI_I_JOURNAL',
              source: 'FI Governance',
            },
            {
              type: 'CLAS',
              pattern: '^ZCL_FI_[A-Z0-9_]+$',
              example: 'ZCL_FI_POSTING',
              source: 'FI Governance',
            },
          ],
          exceptions: [],
        },
      ],
      guidance: [
        {
          file: 'rules.md',
          title: 'RAP Development Rules',
          items: [
            { kind: 'li', text: 'Always use **strict ( 2 );** in Behavior Definitions.' },
            { kind: 'li', text: 'Avoid direct `SELECT *` on large transactional tables.' },
            {
              kind: 'code',
              text: 'managed implementation in class zbp_i_sales_order unique;\nstrict ( 2 );',
            },
          ],
        },
        {
          file: 'docs.md',
          title: 'BD/DD Documentation Standard',
          items: [
            { kind: 'p', text: 'Keep Japanese field labels paired with Vietnamese meanings.' },
            { kind: 'row', text: 'Header · Sales Organization (販売組織 / Tổ chức bán hàng)' },
          ],
        },
      ],
      skills: [
        {
          name: 'rap-bo-scaffold',
          description: 'Scaffold a managed RAP business object following project naming rules',
          content:
            '---\nname: rap-bo-scaffold\ndescription: Scaffold a managed RAP business object following project naming rules\n---\n1. Check naming rules in .sap/naming.yaml\n2. Create table, root view, projection, behavior definition, and service binding.',
        },
      ],
      templates: [
        { name: 'BD-Template.docx', size: 48200, modified: '2026-12-01 09:30', old: 2 },
        { name: 'DD-RAP-Checklist.md', size: 3420, modified: '2026-12-10 16:45', old: 0 },
      ],
      proposals: [
        {
          id: 'vh-suffix.yaml',
          hash: 'mock-hash-vh-001',
          title: 'Thêm quy tắc đặt tên cho CDS Value Help (_VH)',
          reason: 'Thống nhất hậu tố _VH cho tất cả value help view mới.',
          naming: {
            scope: 'rap',
            type: 'DDLS',
            pattern: '^Z[IRC]_[A-Z0-9_]+(_VH)?$',
            example: 'ZI_PLANT_VH',
            note: 'Value help kết thúc bằng _VH',
          },
          current: {
            type: 'DDLS',
            pattern: '^Z[IRC]_[A-Z0-9_]+$',
            example: 'ZI_SALES_ORDER',
          },
        },
        {
          id: 'bddd-rule.yaml',
          hash: 'mock-hash-text-002',
          title: 'Bổ sung mục kiểm tra quyền DCL trong rules.md',
          reason: 'Đảm bảo mọi CDS consumption view đều có Access Control.',
          text: {
            file: 'rules.md',
            section: 'RAP Development Rules',
            new: '- Mọi Consumption view (`ZC_*`) phải có file DCL đi kèm.',
          },
        },
      ],
      history: [
        '2026-12-15 14:20 · Duyệt đề xuất: Quy tắc đặt tên lớp ZBP_/ZCL_',
        '2026-12-12 10:05 · Từ chối đề xuất: Bắt buộc hậu tố _V2 cho mọi service',
      ],
    },
    {
      dir: 'D:\\Projects\\ECC-Upgrade',
      name: 'ECC-Upgrade',
      hasRules: false,
      systems: ['ecc-qa'],
      scopes: [],
      guidance: [],
      skills: [],
      templates: [],
      proposals: [],
      history: [],
    },
  ];
}

export function createMockUsage(days: number): UsageView {
  const factor = days === 7 ? 0.35 : days === 30 ? 1 : 2.4;
  const scale = (n: number) => Math.round(n * factor);
  const scaleCost = (n: number) => Number((n * factor).toFixed(4));
  const sonnet = {
    model: 'claude-sonnet-4-6',
    in: scale(185000),
    out: scale(42000),
    cacheRead: scale(1420000),
    cacheWrite: scale(210000),
    cost: scaleCost(2.41),
  };
  const opus = {
    model: 'claude-opus-4-6',
    in: scale(52000),
    out: scale(18000),
    cacheRead: scale(480000),
    cacheWrite: scale(64000),
    cost: scaleCost(1.35),
  };
  const total = {
    in: sonnet.in + opus.in,
    out: sonnet.out + opus.out,
    cacheRead: sonnet.cacheRead + opus.cacheRead,
    cacheWrite: sonnet.cacheWrite + opus.cacheWrite,
    cost: Number((sonnet.cost + opus.cost).toFixed(4)),
  };
  const byDay = [
    { day: '2026-12-12', in: scale(30000), out: scale(8000), cacheRead: scale(240000), cacheWrite: scale(40000), cost: scaleCost(0.45) },
    { day: '2026-12-14', in: scale(62000), out: scale(15000), cacheRead: scale(510000), cacheWrite: scale(72000), cost: scaleCost(0.98) },
    { day: '2026-12-16', in: scale(84000), out: scale(21000), cacheRead: scale(670000), cacheWrite: scale(96000), cost: scaleCost(1.34) },
    { day: '2026-12-18', in: scale(61000), out: scale(16000), cacheRead: scale(480000), cacheWrite: scale(66000), cost: scaleCost(0.99) },
  ];
  return {
    days,
    total,
    models: [sonnet, opus],
    byDay,
    sessions: [
      {
        id: 'a1b2c3d4-1111-2222-3333-444455556666',
        title: 'Review RAP naming rules',
        source: 'Khung chat trang này',
        first: '2026-12-18',
        last: '2026-12-18 10:15',
        models: ['claude-sonnet-4-6'],
        in: scale(61000),
        out: scale(16000),
        cacheRead: scale(480000),
        cacheWrite: scale(66000),
        cost: scaleCost(0.99),
      },
      {
        id: 'f9e8d7c6-7777-8888-9999-000011112222',
        title: 'Generate BD/DD for Sales Order',
        source: 'Terminal',
        first: '2026-12-16',
        last: '2026-12-16 17:40',
        models: ['claude-opus-4-6', 'claude-sonnet-4-6'],
        in: scale(176000),
        out: scale(44000),
        cacheRead: scale(1420000),
        cacheWrite: scale(208000),
        cost: scaleCost(2.77),
      },
    ],
    sessionCount: days === 7 ? 2 : days === 30 ? 5 : 12,
    files: days === 7 ? 3 : days === 30 ? 8 : 19,
    scanned: '2026-12-18 11:00',
  };
}
