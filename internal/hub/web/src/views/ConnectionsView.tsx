import { useMemo, useState } from 'react';
import {
  BusyIndicator,
  Button,
  Icon,
  Input,
  Label,
  List,
  ListItemCustom,
  MessageStrip,
  ObjectStatus,
  SegmentedButton,
  SegmentedButtonItem,
  Switch,
  Tag,
  Text,
  Title,
} from '@ui5/webcomponents-react';
import { useI18n } from '../i18n';
import { authLabel, fmtTime, kindOf } from '../lib/format';
import type { HubState, System } from '../types/api';

interface ConnectionsViewProps {
  hubState: HubState;
  searchQuery: string;
  onSearchChange: (q: string) => void;
  selectedId: string | null;
  onSelectId: (id: string | null) => void;
  testingId: string | null;
  onReload: () => void;
  onAddSystem: () => void;
  onEditSystem: (system: System) => void;
  onDeleteSystem: (system: System) => void;
  onTestSystem: (system: System) => void;
  onToggleSystem: (system: System, field: 'disabled' | 'readOnly', nextVal: boolean) => void;
  onForgetLogon: (system: System) => void;
  onDeleteWinCred: (system: System) => void;
  onShowError: (message: string, title: string, onRetry?: () => void) => void;
}

type GroupFilter = 'all' | 'cloud' | 'onprem';

export function ConnectionsView({
  hubState,
  searchQuery,
  onSearchChange,
  selectedId,
  onSelectId,
  testingId,
  onReload,
  onAddSystem,
  onEditSystem,
  onDeleteSystem,
  onTestSystem,
  onToggleSystem,
  onForgetLogon,
  onDeleteWinCred,
  onShowError,
}: ConnectionsViewProps) {
  const { L, locale } = useI18n();
  const [groupFilter, setGroupFilter] = useState<GroupFilter>('all');

  const filtered = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return hubState.systems.filter((s) => {
      const meta = kindOf(s.kind, L);
      if (groupFilter === 'cloud' && !meta.cloud) return false;
      if (groupFilter === 'onprem' && meta.cloud) return false;
      if (!q) return true;
      const haystack = [s.id, s.name, s.url, s.notes, s.guiLogonEntry, meta.label, s.client]
        .filter(Boolean)
        .join(' ')
        .toLowerCase();
      return haystack.includes(q);
    });
  }, [hubState.systems, searchQuery, groupFilter, L]);

  const cloudSystems = useMemo(
    () => filtered.filter((s) => kindOf(s.kind, L).cloud),
    [filtered, L],
  );
  const onpremSystems = useMemo(
    () => filtered.filter((s) => !kindOf(s.kind, L).cloud),
    [filtered, L],
  );

  const selectedSystem = useMemo(
    () => hubState.systems.find((s) => s.id === selectedId) || null,
    [hubState.systems, selectedId],
  );

  const renderGroupList = (title: string, icon: string, group: System[], isCloud: boolean) => {
    if (group.length === 0) return null;
    return (
      <div className="hubGroupSection">
        <div className="hubRowGap hubGroupHeader">
          <Icon name={icon} mode="Decorative" />
          <Title level="H5">
            {title} ({group.length})
          </Title>
        </div>
        <List>
          {group.map((s) => {
            const st = hubState.status[s.id];
            const meta = kindOf(s.kind, L);
            const active = selectedSystem?.id === s.id;
            const secondLine = [
              meta.label,
              s.client ? `client ${s.client}` : '',
              s.name && s.name !== s.id ? s.name : '',
            ]
              .filter(Boolean)
              .join(' · ');
            return (
              <ListItemCustom
                key={s.id}
                selected={active}
                onClick={() => onSelectId(s.id)}
                className={`hubSystemRow ${isCloud ? 'cloud' : 'onprem'} ${s.disabled ? 'off' : ''} ${st && !st.ok ? 'bad' : ''}`}
              >
                <div className="hubSystemRowInner">
                  <div className="hubSystemRowMain">
                    <div className="hubSystemRowLine1">
                      <Icon
                        name={meta.icon}
                        mode="Decorative"
                        style={{ flexShrink: 0 }}
                      />
                      <span className="hubSystemRowName" title={s.id}>
                        {s.id}
                      </span>
                      <Tag
                        design={s.disabled ? 'Neutral' : 'Positive'}
                        wrappingType="None"
                        style={{ flexShrink: 0 }}
                      >
                        {s.disabled ? L('Đang tắt') : L('Đang bật')}
                      </Tag>
                    </div>
                    <div className="hubEllipsis hubHint" title={secondLine}>
                      {secondLine}
                    </div>
                    <div className="hubSystemRowLine3">
                      {st ? (
                        <ObjectStatus
                          state={st.ok ? 'Positive' : 'Negative'}
                          icon={
                            <Icon
                              name={st.ok ? 'sys-enter-2' : 'error'}
                              mode="Decorative"
                            />
                          }
                          className="hubEllipsisStatus"
                        >
                          {st.ok ? L('Kết nối OK') : L('Kết nối lỗi')}
                        </ObjectStatus>
                      ) : (
                        <ObjectStatus state="None" className="hubEllipsisStatus">
                          {L('Chưa thử kết nối')}
                        </ObjectStatus>
                      )}
                    </div>
                  </div>
                  <Icon
                    name="slim-arrow-right"
                    mode="Decorative"
                    style={{ flexShrink: 0 }}
                  />
                </div>
              </ListItemCustom>
            );
          })}
        </List>
      </div>
    );
  };

  const renderDetail = (s: System) => {
    const st = hubState.status[s.id];
    const meta = kindOf(s.kind, L);
    const kept = hubState.credcache?.[s.id];
    const wincredSaved = !!hubState.wincred?.[s.id];
    const isTesting = testingId === s.id;

    return (
      <div className="hubDetailPane">
        <div className="hubDetailHeader">
          <div>
            <div className="hubRowGap">
              <Icon name={meta.icon} mode="Decorative" />
              <Title level="H3">{s.id}</Title>
              <Tag design={s.disabled ? 'Neutral' : 'Positive'}>
                {s.disabled ? L('Đang tắt') : L('Đang bật')}
              </Tag>
            </div>
            <Text className="hubHint">
              {[
                s.name && s.name !== s.id ? s.name : '',
                meta.label,
                s.client ? `client ${s.client}` : '',
              ]
                .filter(Boolean)
                .join(' · ')}
            </Text>
          </div>
          <Button
            design="Transparent"
            icon="decline"
            tooltip={L('Đóng')}
            onClick={() => onSelectId(null)}
          />
        </div>

        <div className="hubDetailActions">
          <BusyIndicator active={isTesting} size="S">
            <Button
              design="Emphasized"
              icon="connected"
              disabled={!s.url || !!s.disabled || isTesting}
              onClick={() => onTestSystem(s)}
            >
              {L('Thử kết nối')}
            </Button>
          </BusyIndicator>
          <Button icon="edit" onClick={() => onEditSystem(s)}>
            {L('Sửa')}
          </Button>
          <Button
            design="Negative"
            icon="delete"
            onClick={() => onDeleteSystem(s)}
          >
            {L('Xóa khỏi danh sách')}
          </Button>
        </div>

        <div className="hubSwitchRow">
          <div className="hubSwitchItem">
            <Switch
              checked={!s.disabled}
              tooltip={L('Hoạt động')}
              onChange={(e) => onToggleSystem(s, 'disabled', !e.target.checked)}
            />
            <Label>{L('Hoạt động')}</Label>
          </div>
          <div className="hubSwitchItem">
            <Switch
              checked={!!s.readOnly}
              disabled={!s.url}
              tooltip={L('Chỉ đọc')}
              onChange={(e) => onToggleSystem(s, 'readOnly', e.target.checked)}
            />
            <Label>{L('Chỉ đọc')}</Label>
          </div>
        </div>

        <div className="hubDetailBlock">
          <Title level="H5">{L('Thông tin kết nối')}</Title>
          {s.url && <Text className="hubMono">{s.url.replace(/^https?:\/\//, '')}</Text>}
          {s.user && (
            <Text>
              {L('User SAP / email')}: <span className="hubMono">{s.user}</span>
            </Text>
          )}
          {s.notes && <Text>{s.notes}</Text>}
        </div>

        <div className="hubDetailBlock">
          <Title level="H5">{L('Quyền và bảo mật')}</Title>
          <div className="hubChips">
            {s.url ? (
              <>
                <ObjectStatus inverted state="None">
                  ADT
                </ObjectStatus>
                <ObjectStatus
                  inverted
                  state="None"
                  icon={<Icon name="key" mode="Decorative" />}
                >
                  {authLabel(s.auth, L)}
                </ObjectStatus>
              </>
            ) : (
              <ObjectStatus inverted state="Information">
                {L('Chỉ SAP GUI')}
              </ObjectStatus>
            )}
            {s.guiLogonEntry && (
              <ObjectStatus
                inverted
                state="Information"
                icon={<Icon name="laptop" mode="Decorative" />}
              >
                {'SAP GUI: ' + s.guiLogonEntry}
              </ObjectStatus>
            )}
            {s.url && (
              <>
                {s.readOnly ? (
                  <ObjectStatus
                    inverted
                    state="Information"
                    icon={<Icon name="locked" mode="Decorative" />}
                  >
                    {L('Chỉ đọc')}
                  </ObjectStatus>
                ) : s.allowedPackages && s.allowedPackages.length > 0 ? (
                  <ObjectStatus
                    inverted
                    state={s.allowedPackages.includes('*') ? 'Critical' : 'None'}
                    icon={<Icon name="edit" mode="Decorative" />}
                  >
                    {L('Ghi: ') + s.allowedPackages.join(', ')}
                  </ObjectStatus>
                ) : (
                  <ObjectStatus
                    inverted
                    state="Critical"
                    icon={<Icon name="edit" mode="Decorative" />}
                  >
                    {L('Ghi: mọi package')}
                  </ObjectStatus>
                )}
                {s.allowTransportableEdits && (
                  <ObjectStatus inverted state="None">
                    {L('Sửa object có transport')}
                  </ObjectStatus>
                )}
                {s.enableTransports && (
                  <ObjectStatus
                    inverted
                    state="None"
                    icon={<Icon name="shipping-status" mode="Decorative" />}
                  >
                    {L('Transport')}
                  </ObjectStatus>
                )}
                {s.blockFreeSQL && (
                  <ObjectStatus inverted state="Positive">
                    {L('Chặn SQL')}
                  </ObjectStatus>
                )}
              </>
            )}
            <ObjectStatus
              inverted
              state="None"
              icon={<Icon name="folder" mode="Decorative" />}
            >
              {s.projects && s.projects.length > 0
                ? s.projects.length + L(' dự án')
                : L('Mọi dự án')}
            </ObjectStatus>
          </div>
        </div>

        <div className="hubDetailBlock">
          <Title level="H5">{L('Thử kết nối')}</Title>
          {st ? (
            <ObjectStatus
              state={st.ok ? 'Positive' : 'Negative'}
              icon={<Icon name={st.ok ? 'sys-enter-2' : 'error'} mode="Decorative" />}
              interactive={!st.ok}
              onClick={
                !st.ok
                  ? () =>
                      onShowError(
                        st.message,
                        L('Lần thử ') + s.id + L(' bị lỗi'),
                        () => onTestSystem(s),
                      )
                  : undefined
              }
            >
              {(st.ok ? L('Kết nối được · ') : L('Lỗi · ')) +
                fmtTime(st.at, locale) +
                (st.ok ? '' : L(' · xem chi tiết'))}
            </ObjectStatus>
          ) : (
            <ObjectStatus
              state="None"
              icon={<Icon name="question-mark" mode="Decorative" />}
            >
              {L('Chưa thử kết nối')}
            </ObjectStatus>
          )}
        </div>

        {kept ? (
          <div className="hubDetailBlock">
            <div className="hubRowGap hubWrap">
              <ObjectStatus
                state="Positive"
                icon={<Icon name="key" mode="Decorative" />}
              >
                {L('Nhớ đăng nhập tới ') + fmtTime(kept, locale)}
              </ObjectStatus>
              <Button
                design="Transparent"
                icon="reset"
                onClick={() => onForgetLogon(s)}
              >
                {L('Quên đăng nhập')}
              </Button>
            </div>
          </div>
        ) : s.auth === 'keepassxc' && (s.credentialCacheHours || 0) > 0 ? (
          <div className="hubDetailBlock">
            <ObjectStatus state="None" icon={<Icon name="key" mode="Decorative" />}>
              {L('Nhớ đăng nhập ') + s.credentialCacheHours + L(' giờ · chưa lưu')}
            </ObjectStatus>
          </div>
        ) : null}

        {s.auth === 'wincred' && s.url && (
          <div className="hubDetailBlock">
            <div className="hubRowGap hubWrap">
              <ObjectStatus
                state={wincredSaved ? 'Positive' : 'Critical'}
                icon={<Icon name="key" mode="Decorative" />}
              >
                {wincredSaved
                  ? L('Mật khẩu: đã lưu trong Windows')
                  : L('Mật khẩu: chưa lưu (bấm Sửa để nhập)')}
              </ObjectStatus>
              {wincredSaved && (
                <Button
                  design="Transparent"
                  icon="reset"
                  onClick={() => onDeleteWinCred(s)}
                >
                  {L('Xóa mật khẩu đã lưu')}
                </Button>
              )}
            </div>
          </div>
        )}
      </div>
    );
  };

  return (
    <div className="hubConnectionsRoot">
      <div className="hubConnectionsToolbar">
        <Title level="H3">{L('Kết nối')}</Title>
        <div className="hubRowGap hubWrap">
          <Input
            value={searchQuery}
            placeholder={L('Lọc theo tên, mã, URL…')}
            showClearIcon
            style={{ width: '16rem' }}
            onInput={(e) => onSearchChange(e.target.value)}
          />
          <SegmentedButton
            onSelectionChange={(e) => {
              const key = e.detail.selectedItems[0]?.dataset.key as GroupFilter | undefined;
              if (key) setGroupFilter(key);
            }}
          >
            <SegmentedButtonItem data-key="all" selected={groupFilter === 'all'}>
              {L('Tất cả')}
            </SegmentedButtonItem>
            <SegmentedButtonItem data-key="cloud" selected={groupFilter === 'cloud'}>
              {L('Cloud')}
            </SegmentedButtonItem>
            <SegmentedButtonItem data-key="onprem" selected={groupFilter === 'onprem'}>
              {L('On-premise')}
            </SegmentedButtonItem>
          </SegmentedButton>
          <Button icon="refresh" design="Transparent" onClick={onReload}>
            {L('Tải lại')}
          </Button>
          <Button icon="add" design="Emphasized" onClick={onAddSystem}>
            {L('Thêm hệ thống')}
          </Button>
        </div>
      </div>

      {hubState.systems.length === 0 ? (
        <div className="hubPage">
          <MessageStrip design="Information" hideCloseButton>
            {L('Chưa có hệ thống nào. Bấm "Thêm hệ thống" để thêm.')}
          </MessageStrip>
        </div>
      ) : (
        <div className="hubConnSplit">
          <div className={`hubConnListCol ${selectedSystem ? 'withDetail' : ''}`}>
            {filtered.length === 0 ? (
              <MessageStrip design="Information" hideCloseButton>
                {L('Không có hệ thống nào khớp bộ lọc.')}
              </MessageStrip>
            ) : (
              <>
                {renderGroupList(L('Cloud'), 'cloud', cloudSystems, true)}
                {renderGroupList(L('On-premise'), 'building', onpremSystems, false)}
              </>
            )}
          </div>
          {selectedSystem && (
            <div className="hubConnDetailCol">{renderDetail(selectedSystem)}</div>
          )}
        </div>
      )}

      <div className="hubRegistryFoot">
        <Text className="hubHint">
          {L('Danh sách lưu tại ') +
            (hubState.registry || '') +
            L(
              '. Không có mật khẩu nào được lưu ở đây: mật khẩu lấy từ KeePassXC hoặc Windows Credential Manager khi cần.',
            )}
        </Text>
      </div>
    </div>
  );
}
