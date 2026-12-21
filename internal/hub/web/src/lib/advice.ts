export interface AdviceResult {
  body: string;
  details?: string;
}

interface AdviceEntry {
  re: RegExp;
  what: string;
  action: string;
}

// Plain-word error explanations matching internal/hub/ui5.html ADVICE.
const ADVICE_ENTRIES: readonly AdviceEntry[] = [
  {
    re: /no password is saved for this system in the Windows Credential Manager/i,
    what: 'Chưa lưu mật khẩu cho hệ thống này.',
    action: 'Bấm Sửa, nhập mật khẩu vào ô Mật khẩu (Windows), rồi Lưu.',
  },
  {
    re: /KeePassXC is locked/i,
    what: 'KeePassXC đang khóa.',
    action: 'Mở KeePassXC, nhập mật khẩu để mở khóa, rồi bấm Thử lại.',
  },
  {
    re: /KeePassXC.*(denied|rejected|refused)|access.*denied.*KeePassXC/i,
    what: 'KeePassXC từ chối cho truy cập mật khẩu.',
    action: 'Thử lại và bấm Allow khi KeePassXC hỏi (đừng tích Remember).',
  },
  {
    re: /KeePassXC.*(not running|not answer|no answer|connect)/i,
    what: 'Không liên lạc được với KeePassXC.',
    action:
      'Mở KeePassXC, bật Browser Integration, rồi thử lại. Nếu chưa ghép nối, chạy lệnh sca-m keepassxc pair.',
  },
  {
    re: /no (matching )?entr|no login|not found in KeePassXC/i,
    what: 'KeePassXC không có mục đăng nhập cho hệ thống này.',
    action: 'Thêm mục trong KeePassXC với URL là URL ADT của hệ thống, rồi thử lại.',
  },
  {
    re: /\b401\b|unauthori[sz]ed|logon failed|password/i,
    what: 'SAP từ chối đăng nhập.',
    action:
      'Kiểm tra user và mật khẩu trong KeePassXC. Plugin không tự thử lại để tránh khóa tài khoản SAP.',
  },
  {
    re: /\b403\b|forbidden/i,
    what: 'SAP không cho phép thao tác này với user hiện tại.',
    action: 'Kiểm tra quyền (role) của user trên hệ thống SAP.',
  },
  {
    re: /no such host|dial tcp|connection refused|timeout|timed out|deadline exceeded|unreachable/i,
    what: 'Không kết nối được tới máy chủ SAP.',
    action: 'Kiểm tra mạng, VPN và URL ADT của hệ thống, rồi thử lại.',
  },
  {
    re: /certificate|x509|tls/i,
    what: 'Lỗi chứng chỉ TLS của máy chủ SAP.',
    action:
      'Kiểm tra URL. Với hệ thống nội bộ dùng chứng chỉ tự ký, bật "Bỏ qua kiểm tra chứng chỉ TLS" trong phần Sửa.',
  },
];

export function resolveErrorAdvice(
  text: string | undefined,
  L: (key: string) => string,
): AdviceResult {
  const raw = String(text || L('Lỗi không rõ'));
  const hit = ADVICE_ENTRIES.find((entry) => entry.re.test(raw));
  const body = hit ? `${L(hit.what)}\n\n${L(hit.action)}` : raw.split('\n')[0].slice(0, 400);
  const details = hit || raw.length > 400 ? raw : undefined;
  return { body, details };
}
