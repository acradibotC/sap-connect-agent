import {
  Button,
  Card,
  CardHeader,
  Icon,
  List,
  ListItemCustom,
  MessageStrip,
  ObjectStatus,
  Tag,
  Text,
  Title,
} from '@ui5/webcomponents-react';
import { useI18n } from '../i18n';
import { allowsAnyPackageWrite, fmtTime, kindOf } from '../lib/format';
import type { HubState, System, SystemStatus } from '../types/api';

interface OverviewViewProps {
  hubState: HubState;
  onSelectSystem: (systemId: string) => void;
  onEditSystem: (system: System) => void;
  onTestSystem: (system: System) => void;
  onShowError: (message: string, title: string, onRetry?: () => void) => void;
  testingId: string | null;
}

interface AttentionItem {
  key: string;
  system: System;
  reason: string;
  state: 'Negative' | 'Critical' | 'Information';
  icon: string;
  action: 'test' | 'edit' | 'open';
}

export function OverviewView({
  hubState,
  onSelectSystem,
  onEditSystem,
  onTestSystem,
  onShowError,
  testingId,
}: OverviewViewProps) {
  const { L, locale } = useI18n();
  const { systems, status, wincred } = hubState;

  const activeCount = systems.filter((s) => !s.disabled).length;
  const offCount = systems.filter((s) => !!s.disabled).length;
  const readOnlyCount = systems.filter((s) => !!s.url && !!s.readOnly).length;

  let testOk = 0;
  let testFailed = 0;
  let neverTested = 0;
  for (const s of systems) {
    const st = status[s.id];
    if (!st) neverTested++;
    else if (st.ok) testOk++;
    else testFailed++;
  }

  const attention: AttentionItem[] = [];
  for (const s of systems) {
    const st = status[s.id];
    if (st && !st.ok) {
      attention.push({
        key: `${s.id}-failed`,
        system: s,
        reason: L('Lỗi · ') + fmtTime(st.at, locale),
        state: 'Negative',
        icon: 'error',
        action: 'test',
      });
    }
    if (s.auth === 'wincred' && s.url && !wincred?.[s.id]) {
      attention.push({
        key: `${s.id}-wincred`,
        system: s,
        reason: L('Mật khẩu: chưa lưu (bấm Sửa để nhập)'),
        state: 'Critical',
        icon: 'key',
        action: 'edit',
      });
    }
    if (allowsAnyPackageWrite(s)) {
      attention.push({
        key: `${s.id}-wildcard`,
        system: s,
        reason: L('Ghi mọi package (*)'),
        state: 'Critical',
        icon: 'edit',
        action: 'edit',
      });
    }
    if (!st && s.url && !s.disabled) {
      attention.push({
        key: `${s.id}-untested`,
        system: s,
        reason: L('Chưa thử kết nối'),
        state: 'Information',
        icon: 'question-mark',
        action: 'test',
      });
    }
  }

  const latestTests: Array<{ system: System; st: SystemStatus }> = systems
    .filter((s) => !!status[s.id])
    .map((s) => ({ system: s, st: status[s.id] }))
    .sort((a, b) => new Date(b.st.at).getTime() - new Date(a.st.at).getTime());

  return (
    <div className="hubPage hubColGap">
      <Title level="H3">{L('Tổng quan')}</Title>

      <div className="hubOverviewKpiGrid">
        <div className="hubKpiCard">
          <Text className="hubKpiLabel">{L('Tổng hệ thống')}</Text>
          <div className="hubKpiValue">{systems.length}</div>
          <div className="hubRowGap hubWrap">
            <Tag design="Positive">
              {L('Hoạt động')}: {activeCount}
            </Tag>
            <Tag design="Neutral">
              {L('Đang tắt')}: {offCount}
            </Tag>
            <Tag design="Information">
              {L('Chỉ đọc')}: {readOnlyCount}
            </Tag>
          </div>
        </div>

        <div className="hubKpiCard">
          <Text className="hubKpiLabel">{L('Kết nối OK')}</Text>
          <div className="hubKpiValue hubKpiPositive">{testOk}</div>
          <Text className="hubHint">{L('Kết nối')}</Text>
        </div>

        <div className="hubKpiCard">
          <Text className="hubKpiLabel">{L('Kết nối lỗi')}</Text>
          <div className={`hubKpiValue ${testFailed > 0 ? 'hubKpiNegative' : ''}`}>
            {testFailed}
          </div>
          <Text className="hubHint">{L('Cần chú ý')}</Text>
        </div>

        <div className="hubKpiCard">
          <Text className="hubKpiLabel">{L('Chưa thử')}</Text>
          <div className="hubKpiValue">{neverTested}</div>
          <Text className="hubHint">{L('Chưa thử kết nối')}</Text>
        </div>
      </div>

      <div className="hubOverviewColumns">
        <Card
          header={
            <CardHeader
              titleText={L('Cần chú ý')}
              additionalText={String(attention.length)}
              avatar={<Icon name="alert" />}
            />
          }
        >
          <div className="hubCardBody">
            {attention.length === 0 ? (
              <MessageStrip design="Positive" hideCloseButton>
                {L('Mọi thứ đều ổn. Không có mục nào cần chú ý.')}
              </MessageStrip>
            ) : (
              <List>
                {attention.map((item) => (
                  <ListItemCustom key={item.key}>
                    <div className="hubAttentionRow">
                      <div
                        className="hubAttentionMain"
                        onClick={() => onSelectSystem(item.system.id)}
                      >
                        <div className="hubRowGap">
                          <Title level="H6">{item.system.id}</Title>
                          <Text className="hubHint">
                            {kindOf(item.system.kind, L).label}
                          </Text>
                        </div>
                        <ObjectStatus
                          state={item.state}
                          icon={<Icon name={item.icon} mode="Decorative" />}
                        >
                          {item.reason}
                        </ObjectStatus>
                      </div>
                      <div className="hubRowGap">
                        {item.action === 'test' && item.system.url && !item.system.disabled && (
                          <Button
                            design="Transparent"
                            icon="connected"
                            disabled={testingId === item.system.id}
                            onClick={() => onTestSystem(item.system)}
                          >
                            {L('Thử kết nối')}
                          </Button>
                        )}
                        {item.action === 'edit' && (
                          <Button
                            design="Transparent"
                            icon="edit"
                            onClick={() => onEditSystem(item.system)}
                          >
                            {L('Sửa')}
                          </Button>
                        )}
                        <Button
                          design="Transparent"
                          icon="navigation-right-arrow"
                          tooltip={L('Mở chi tiết')}
                          onClick={() => onSelectSystem(item.system.id)}
                        />
                      </div>
                    </div>
                  </ListItemCustom>
                ))}
              </List>
            )}
          </div>
        </Card>

        <Card
          header={
            <CardHeader
              titleText={L('Các lần thử gần nhất')}
              additionalText={String(latestTests.length)}
              avatar={<Icon name="history" />}
            />
          }
        >
          <div className="hubCardBody">
            {latestTests.length === 0 ? (
              <MessageStrip design="Information" hideCloseButton>
                {L('Chưa có lần thử kết nối nào.')}
              </MessageStrip>
            ) : (
              <List>
                {latestTests.map(({ system, st }) => (
                  <ListItemCustom key={system.id}>
                    <div className="hubAttentionRow">
                      <div
                        className="hubAttentionMain"
                        onClick={() => onSelectSystem(system.id)}
                      >
                        <div className="hubRowGap">
                          <Title level="H6">{system.id}</Title>
                          <Text className="hubHint">{fmtTime(st.at, locale)}</Text>
                        </div>
                        <ObjectStatus
                          state={st.ok ? 'Positive' : 'Negative'}
                          icon={
                            <Icon
                              name={st.ok ? 'sys-enter-2' : 'error'}
                              mode="Decorative"
                            />
                          }
                          interactive={!st.ok}
                          onClick={
                            !st.ok
                              ? (e) => {
                                  e.stopPropagation();
                                  onShowError(
                                    st.message,
                                    L('Lần thử ') + system.id + L(' bị lỗi'),
                                    () => onTestSystem(system),
                                  );
                                }
                              : undefined
                          }
                        >
                          {st.ok
                            ? L('Kết nối được · ') + fmtTime(st.at, locale)
                            : L('Lỗi · ') + fmtTime(st.at, locale) + L(' · xem chi tiết')}
                        </ObjectStatus>
                      </div>
                      <Button
                        design="Transparent"
                        icon="navigation-right-arrow"
                        tooltip={L('Mở chi tiết')}
                        onClick={() => onSelectSystem(system.id)}
                      />
                    </div>
                  </ListItemCustom>
                ))}
              </List>
            )}
          </div>
        </Card>
      </div>
    </div>
  );
}
