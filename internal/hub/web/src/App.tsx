import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  Input,
  Menu,
  MenuItem,
  MessageStrip,
  NavigationLayout,
  ShellBar,
  SideNavigation,
  SideNavigationItem,
  Toast,
} from '@ui5/webcomponents-react';
import { apiClient, setClientLang } from './api/client';
import { getHubKey } from './api/key';
import { ConfirmDialog, type ConfirmDialogState } from './components/ConfirmDialog';
import { ErrorDialog, type ErrorDialogState } from './components/ErrorDialog';
import { SystemFormDialog } from './components/SystemFormDialog';
import { I18nContext, LANGS, LOCALES, translate } from './i18n';
import {
  applyThemeAndLang,
  loadCachedSettings,
  saveCachedSettings,
  THEME_OPTIONS,
} from './lib/theme';
import type { HubState, Lang, PageSettings, System, ThemeId } from './types/api';
import { ConnectionsView } from './views/ConnectionsView';
import { OverviewView } from './views/OverviewView';
import { ProjectsView } from './views/ProjectsView';
import { SettingsView } from './views/SettingsView';
import './App.css';

type NavPage = 'overview' | 'connections' | 'projects' | 'settings';

const EMPTY_STATE: HubState = {
  registry: '',
  systems: [],
  status: {},
  keepassxcPaired: false,
  credcache: {},
  credcacheSupported: true,
  wincred: {},
  wincredSupported: false,
};

interface StripState {
  text: string;
  design: 'Information' | 'Positive' | 'Critical' | 'Negative';
}

export function App() {
  const [settings, setSettings] = useState<PageSettings>(() => {
    const initial = loadCachedSettings();
    setClientLang(initial.lang);
    applyThemeAndLang(initial);
    return initial;
  });

  const L = useCallback((key: string) => translate(settings.lang, key), [settings.lang]);
  const i18nValue = useMemo(
    () => ({ lang: settings.lang, locale: LOCALES[settings.lang], L }),
    [settings.lang, L],
  );

  const [page, setPage] = useState<NavPage>('overview');
  const [navCollapsed, setNavCollapsed] = useState(false);
  const [hubBuild, setHubBuild] = useState('');
  const [hubState, setHubState] = useState<HubState>(EMPTY_STATE);
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedSystemId, setSelectedSystemId] = useState<string | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);

  const [strip, setStrip] = useState<StripState | null>(null);
  const [errorDialog, setErrorDialog] = useState<ErrorDialogState | null>(null);
  const [confirmDialog, setConfirmDialog] = useState<ConfirmDialogState | null>(null);
  const [formState, setFormState] = useState<{ open: boolean; system: System | null }>({
    open: false,
    system: null,
  });

  const [toastText, setToastText] = useState('');
  const [toastOpen, setToastOpen] = useState(false);

  const [langMenuOpen, setLangMenuOpen] = useState(false);
  const [themeMenuOpen, setThemeMenuOpen] = useState(false);
  const langOpenerId = 'hub-nav-lang-item';
  const themeOpenerId = 'hub-nav-theme-item';

  const initializedRef = useRef(false);

  const showToast = useCallback((text: string) => {
    setToastText(text);
    setToastOpen(true);
  }, []);

  const showError = useCallback((message: string, title?: string, onRetry?: () => void) => {
    setStrip(null);
    setErrorDialog({ message, title, onRetry });
  }, []);

  const showStrip = useCallback(
    (text: string, design: StripState['design'] = 'Information') => {
      if (!text) {
        setStrip(null);
        return;
      }
      setStrip({ text, design });
    },
    [],
  );

  useEffect(() => {
    document.title = L('Quản lý SAP');
  }, [L]);

  // Listen for OS light/dark changes when theme === 'auto'
  useEffect(() => {
    if (settings.theme !== 'auto' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const handler = () => applyThemeAndLang(settings);
    mq.addEventListener('change', handler);
    return () => mq.removeEventListener('change', handler);
  }, [settings]);

  const loadState = useCallback(async () => {
    try {
      const next = await apiClient.getState();
      setHubState({
        ...EMPTY_STATE,
        ...next,
        systems: next.systems || [],
        status: next.status || {},
        credcache: next.credcache || {},
        wincred: next.wincred || {},
      });
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err));
    }
  }, [showError]);

  useEffect(() => {
    if (initializedRef.current) return;
    initializedRef.current = true;

    const key = getHubKey();
    if (!key) {
      showError(
        L(
          'Thiếu khóa truy cập trong địa chỉ: mở trang từ lệnh /sap-connect:sap manage trong Claude.',
        ),
      );
      return;
    }

    void apiClient
      .ping()
      .then((p) => {
        if (p?.build) setHubBuild(p.build);
      })
      .catch(() => {});

    void apiClient
      .getSettings()
      .then((remote) => {
        if (remote && remote.lang && remote.theme) {
          setSettings((prev) => {
            if (prev.lang === remote.lang && prev.theme === remote.theme) return prev;
            setClientLang(remote.lang);
            saveCachedSettings(remote);
            applyThemeAndLang(remote);
            return remote;
          });
        }
      })
      .catch(() => {});

    void loadState();
  }, [L, loadState, showError]);

  const applyNewSettings = useCallback(
    async (next: PageSettings) => {
      try {
        await apiClient.saveSettings(next);
      } catch (err) {
        showError(err instanceof Error ? err.message : String(err));
        return;
      }
      setClientLang(next.lang);
      saveCachedSettings(next);
      applyThemeAndLang(next);
      setSettings(next);
      showToast(translate(next.lang, 'Đã lưu cài đặt.'));
    },
    [showError, showToast],
  );

  const runTestSystem = useCallback(
    async (s: System) => {
      setTestingId(s.id);
      showStrip(
        L('Đang đăng nhập ') + s.id + L('. Nếu KeePassXC hỏi quyền, hãy bấm Allow.'),
        'Information',
      );
      try {
        const res = await apiClient.testSystem(s.id);
        if (res.ok) {
          showStrip(s.id + L(': kết nối được.'), 'Positive');
        } else {
          showStrip('');
          showError(res.message, L('Không kết nối được ') + s.id, () => void runTestSystem(s));
        }
      } catch (err) {
        showStrip('');
        showError(
          err instanceof Error ? err.message : String(err),
          L('Không kết nối được ') + s.id,
          () => void runTestSystem(s),
        );
      } finally {
        setTestingId(null);
        await loadState();
      }
    },
    [L, loadState, showError, showStrip],
  );

  const handleToggleSystem = useCallback(
    async (s: System, field: 'disabled' | 'readOnly', nextVal: boolean) => {
      const doneMsg =
        field === 'disabled'
          ? nextVal
            ? L('Đã tắt ') + s.id
            : L('Đã bật ') + s.id
          : nextVal
            ? s.id + L(': chỉ đọc')
            : s.id + L(': được ghi lại');
      try {
        await apiClient.toggleSystem(s.id, field, nextVal);
        showToast(doneMsg);
      } catch (err) {
        showError(err instanceof Error ? err.message : String(err));
      }
      await loadState();
    },
    [L, loadState, showError, showToast],
  );

  const handleDeleteSystem = useCallback(
    (s: System) => {
      setConfirmDialog({
        title: L('Xóa khỏi danh sách'),
        message:
          L('Xóa kết nối ') +
          s.id +
          L('? Việc này chỉ xóa khỏi danh sách, không đụng tới SAP hay KeePassXC.'),
        confirmLabel: L('Xóa khỏi danh sách'),
        confirmDesign: 'Negative',
        onConfirm: async () => {
          try {
            await apiClient.deleteSystem(s.id);
            showToast(L('Đã xóa ') + s.id);
            if (selectedSystemId === s.id) setSelectedSystemId(null);
          } catch (err) {
            showError(err instanceof Error ? err.message : String(err));
          }
          await loadState();
        },
      });
    },
    [L, loadState, selectedSystemId, showError, showToast],
  );

  const handleForgetLogon = useCallback(
    async (s: System) => {
      try {
        await apiClient.forgetCredential(s.id);
        showToast(L('Đã quên đăng nhập của ') + s.id);
      } catch (err) {
        showError(err instanceof Error ? err.message : String(err), L('Quên đăng nhập'));
      }
      await loadState();
    },
    [L, loadState, showError, showToast],
  );

  const handleDeleteWinCred = useCallback(
    async (s: System) => {
      try {
        await apiClient.deleteWinCred(s.id);
        showToast(L('Đã xóa mật khẩu của ') + s.id);
      } catch (err) {
        showError(
          err instanceof Error ? err.message : String(err),
          L('Xóa mật khẩu đã lưu'),
        );
      }
      await loadState();
    },
    [L, loadState, showError, showToast],
  );

  const currentLangLabel = LANGS.find(([c]) => c === settings.lang)?.[1] || 'Tiếng Việt';
  const currentThemeKey =
    THEME_OPTIONS.find(([id]) => id === settings.theme)?.[1] || 'Joule tím – theo hệ thống';

  return (
    <I18nContext.Provider value={i18nValue}>
      <NavigationLayout
        className="hubShellLayout"
        mode={navCollapsed ? 'Collapsed' : 'Expanded'}
        header={
          <ShellBar
            primaryTitle={L('Quản lý SAP')}
            secondaryTitle={hubBuild || undefined}
            showSearchField
            logo={<span className="hubLogoSpark">✦</span>}
            startButton={
              <Button
                icon="menu2"
                tooltip={L('Thu gọn / mở rộng menu')}
                onClick={() => setNavCollapsed((v) => !v)}
              />
            }
            searchField={
              <Input
                value={searchQuery}
                placeholder={L('Tìm hệ thống…')}
                showClearIcon
                onInput={(e) => {
                  const val = e.target.value;
                  setSearchQuery(val);
                  if (val.trim() && page !== 'connections') {
                    setPage('connections');
                  }
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    setPage('connections');
                  }
                }}
              />
            }
            content={
              <span className="hubShellBadge">
                <span
                  className={`hubDot ${hubState.keepassxcPaired ? 'ok' : 'warn'}`}
                />
                {hubState.keepassxcPaired
                  ? L('KeePassXC: đã ghép')
                  : L('KeePassXC: chưa ghép (chạy sca-m keepassxc pair)')}
              </span>
            }
          />
        }
        sideContent={
          <SideNavigation
            collapsed={navCollapsed}
            onSelectionChange={(e) => {
              const target = e.detail.item.dataset.nav as NavPage | undefined;
              if (target) {
                setPage(target);
              }
            }}
            fixedItems={
              <>
                <SideNavigationItem
                  id={langOpenerId}
                  icon="globe"
                  text={`${L('Ngôn ngữ')}: ${currentLangLabel}`}
                  unselectable
                  onClick={() => setLangMenuOpen(true)}
                />
                <SideNavigationItem
                  id={themeOpenerId}
                  icon="palette"
                  text={`${L('Giao diện')}: ${L(currentThemeKey)}`}
                  unselectable
                  onClick={() => setThemeMenuOpen(true)}
                />
              </>
            }
          >
            <SideNavigationItem
              data-nav="overview"
              icon="home"
              text={L('Tổng quan')}
              selected={page === 'overview'}
            />
            <SideNavigationItem
              data-nav="connections"
              icon="connected"
              text={`${L('Kết nối')} (${hubState.systems.length})`}
              selected={page === 'connections'}
            />
            <SideNavigationItem
              data-nav="projects"
              icon="folder"
              text={L('Dự án')}
              selected={page === 'projects'}
            />
            <SideNavigationItem
              data-nav="settings"
              icon="action-settings"
              text={L('Cài đặt')}
              selected={page === 'settings'}
            />
          </SideNavigation>
        }
      >
        <div className="hubMainContent">
          {strip && (
            <div className="hubGlobalStrip">
              <MessageStrip
                design={strip.design}
                onClose={() => setStrip(null)}
              >
                {strip.text}
              </MessageStrip>
            </div>
          )}

          <div className="hubViewArea">
            {page === 'overview' && (
              <OverviewView
                hubState={hubState}
                testingId={testingId}
                onSelectSystem={(id) => {
                  setSelectedSystemId(id);
                  setPage('connections');
                }}
                onEditSystem={(sys) => setFormState({ open: true, system: sys })}
                onTestSystem={(sys) => void runTestSystem(sys)}
                onShowError={(m, t, retry) => showError(m, t, retry)}
              />
            )}

            {page === 'connections' && (
              <ConnectionsView
                hubState={hubState}
                searchQuery={searchQuery}
                onSearchChange={setSearchQuery}
                selectedId={selectedSystemId}
                onSelectId={setSelectedSystemId}
                testingId={testingId}
                onReload={() => void loadState()}
                onAddSystem={() => setFormState({ open: true, system: null })}
                onEditSystem={(sys) => setFormState({ open: true, system: sys })}
                onDeleteSystem={handleDeleteSystem}
                onTestSystem={(sys) => void runTestSystem(sys)}
                onToggleSystem={(s, field, val) => void handleToggleSystem(s, field, val)}
                onForgetLogon={(sys) => void handleForgetLogon(sys)}
                onDeleteWinCred={(sys) => void handleDeleteWinCred(sys)}
                onShowError={(m, t, retry) => showError(m, t, retry)}
              />
            )}

            {page === 'projects' && (
              <ProjectsView
                onToast={showToast}
                onError={(m) => showError(m)}
                onConfirm={setConfirmDialog}
              />
            )}


            {page === 'settings' && (
              <SettingsView
                settings={settings}
                hubBuild={hubBuild}
                onApply={applyNewSettings}
              />
            )}
          </div>
        </div>
      </NavigationLayout>

      <Menu
        opener={langOpenerId}
        open={langMenuOpen}
        onClose={() => setLangMenuOpen(false)}
        onItemClick={(e) => {
          const code = e.detail.item.dataset.lang as Lang | undefined;
          setLangMenuOpen(false);
          if (code && code !== settings.lang) {
            void applyNewSettings({ ...settings, lang: code });
          }
        }}
      >
        {LANGS.map(([code, label]) => (
          <MenuItem
            key={code}
            data-lang={code}
            text={label}
            icon={settings.lang === code ? 'accept' : undefined}
          />
        ))}
      </Menu>

      <Menu
        opener={themeOpenerId}
        open={themeMenuOpen}
        onClose={() => setThemeMenuOpen(false)}
        onItemClick={(e) => {
          const id = e.detail.item.dataset.theme as ThemeId | undefined;
          setThemeMenuOpen(false);
          if (id && id !== settings.theme) {
            void applyNewSettings({ ...settings, theme: id });
          }
        }}
      >
        {THEME_OPTIONS.map(([id, key]) => (
          <MenuItem
            key={id}
            data-theme={id}
            text={L(key)}
            icon={settings.theme === id ? 'accept' : undefined}
          />
        ))}
      </Menu>

      <SystemFormDialog
        open={formState.open}
        system={formState.system}
        hubState={hubState}
        onClose={() => setFormState({ open: false, system: null })}
        onSaved={async (msg) => {
          setFormState({ open: false, system: null });
          showToast(msg);
          await loadState();
        }}
        onWinCredError={async (title, message) => {
          setFormState({ open: false, system: null });
          await loadState();
          showError(message, title);
        }}
      />

      <ErrorDialog error={errorDialog} onClose={() => setErrorDialog(null)} />

      <ConfirmDialog confirm={confirmDialog} onClose={() => setConfirmDialog(null)} />

      <Toast open={toastOpen} onClose={() => setToastOpen(false)}>
        {toastText}
      </Toast>
    </I18nContext.Provider>
  );
}

export default App;
