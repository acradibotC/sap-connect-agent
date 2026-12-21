import { useCallback, useEffect, useRef, useState } from 'react';
import {
  BusyIndicator,
  Button,
  MessageStrip,
  ProgressIndicator,
  SegmentedButton,
  SegmentedButtonItem,
  Table,
  TableCell,
  TableHeaderCell,
  TableHeaderRow,
  TableRow,
  Text,
  Title,
} from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';
import { allTok, dec, modelName, shortTok, tok, usd } from '../lib/format';
import type { UsageView } from '../types/api';

interface ProjectUsageTabProps {
  projectDir: string;
  active: boolean;
}

type Period = '7' | '30' | 'all';

export function ProjectUsageTab({ projectDir, active }: ProjectUsageTabProps) {
  const { L, locale } = useI18n();
  const [days, setDays] = useState<Period>('30');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [usage, setUsage] = useState<UsageView | null>(null);
  const seqRef = useRef(0);

  const loadUsage = useCallback(
    async (period: Period) => {
      if (!projectDir) return;
      const seq = ++seqRef.current;
      setLoading(true);
      setError('');
      try {
        const u = await apiClient.getUsage(projectDir, period);
        if (seq !== seqRef.current) return;
        setUsage(u);
      } catch (err) {
        if (seq !== seqRef.current) return;
        setError(err instanceof Error ? err.message : String(err));
        setUsage(null);
      } finally {
        if (seq === seqRef.current) setLoading(false);
      }
    },
    [projectDir],
  );

  useEffect(() => {
    if (active && projectDir) {
      void loadUsage(days);
    }
  }, [active, projectDir, days, loadUsage]);

  const maxDayCost = usage
    ? Math.max(...usage.byDay.map((d) => d.cost), 1e-9)
    : 1;

  return (
    <div className="hubColGap">
      <div className="hubRowBetween hubWrap">
        <Text>{L('Phiên Claude Code chạy trong thư mục dự án và thư mục con')}</Text>
        <div className="hubRowGap">
          <SegmentedButton
            onSelectionChange={(e) => {
              const k = e.detail.selectedItems[0]?.dataset.key as Period | undefined;
              if (k) setDays(k);
            }}
          >
            <SegmentedButtonItem data-key="7" selected={days === '7'}>
              {L('7 ngày')}
            </SegmentedButtonItem>
            <SegmentedButtonItem data-key="30" selected={days === '30'}>
              {L('30 ngày')}
            </SegmentedButtonItem>
            <SegmentedButtonItem data-key="all" selected={days === 'all'}>
              {L('Tất cả')}
            </SegmentedButtonItem>
          </SegmentedButton>
          <Button
            icon="refresh"
            design="Transparent"
            tooltip={L('Tính lại')}
            onClick={() => void loadUsage(days)}
          />
        </div>
      </div>

      {loading && (
        <div className="hubCenterPad">
          <BusyIndicator active text={L('Đang đọc lịch sử các phiên')} />
        </div>
      )}

      {!loading && error && (
        <MessageStrip design="Negative" hideCloseButton>
          {error}
        </MessageStrip>
      )}

      {!loading && !error && usage && usage.sessionCount === 0 && (
        <MessageStrip design="Information" hideCloseButton>
          {L('Chưa có phiên Claude nào trong khoảng này.')}
        </MessageStrip>
      )}

      {!loading && !error && usage && usage.sessionCount > 0 && (
        <div className="hubColGap">
          <div className="hubKpiGrid">
            {(() => {
              const [totalVal, totalScale] = shortTok(allTok(usage.total), locale, L);
              const [outVal, outScale] = shortTok(usage.total.out, locale, L);
              const [cacheVal, cacheScale] = shortTok(usage.total.cacheRead, locale, L);
              return (
                <>
                  <div className="hubKpiCard">
                    <Text className="hubKpiLabel">{L('Token tổng')}</Text>
                    <div className="hubKpiValue">
                      {totalVal}
                      {totalScale && <span className="hubKpiUnit"> {totalScale}</span>}
                    </div>
                  </div>
                  <div className="hubKpiCard">
                    <Text className="hubKpiLabel">{L('Token đầu ra')}</Text>
                    <div className="hubKpiValue">
                      {outVal}
                      {outScale && <span className="hubKpiUnit"> {outScale}</span>}
                    </div>
                  </div>
                  <div className="hubKpiCard">
                    <Text className="hubKpiLabel">{L('Đọc từ cache')}</Text>
                    <div className="hubKpiValue">
                      {cacheVal}
                      {cacheScale && <span className="hubKpiUnit"> {cacheScale}</span>}
                    </div>
                  </div>
                  <div className="hubKpiCard">
                    <Text className="hubKpiLabel">{L('Chi phí ước tính')}</Text>
                    <div className="hubKpiValue">
                      {dec(Math.round(usage.total.cost), 0, locale)}
                      <span className="hubKpiUnit"> USD</span>
                    </div>
                  </div>
                  <div className="hubKpiCard">
                    <Text className="hubKpiLabel">{L('Số phiên')}</Text>
                    <div className="hubKpiValue">{usage.sessionCount}</div>
                  </div>
                </>
              );
            })()}
          </div>

          <Title level="H5">{L('Theo model')}</Title>
          <div className="hubTableScroll">
            <Table
              headerRow={
                <TableHeaderRow>
                  <TableHeaderCell>{L('Model')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Vào')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Ra')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Đọc cache')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Ghi cache')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Chi phí')}</TableHeaderCell>
                </TableHeaderRow>
              }
            >
              {usage.models.map((m) => (
                <TableRow key={m.model}>
                  <TableCell>{modelName(m.model)}</TableCell>
                  <TableCell horizontalAlign="Right">{tok(m.in, locale, L)}</TableCell>
                  <TableCell horizontalAlign="Right">{tok(m.out, locale, L)}</TableCell>
                  <TableCell horizontalAlign="Right">{tok(m.cacheRead, locale, L)}</TableCell>
                  <TableCell horizontalAlign="Right">{tok(m.cacheWrite, locale, L)}</TableCell>
                  <TableCell horizontalAlign="Right">
                    {m.unpriced ? L('chưa có giá') : usd(m.cost, locale)}
                  </TableCell>
                </TableRow>
              ))}
            </Table>
          </div>

          <Title level="H5">{L('Theo ngày')}</Title>
          <div className="hubColGapTight">
            {usage.byDay.slice(-31).map((d) => (
              <div key={d.day} className="hubDayRow">
                <Text className="hubDayLabel">
                  {d.day.slice(5).split('-').reverse().join('/')}
                </Text>
                <ProgressIndicator
                  value={Math.max(1, Math.round((100 * d.cost) / maxDayCost))}
                  displayValue={`${usd(d.cost, locale)} · ${tok(allTok(d), locale, L)} token`}
                  valueState="Information"
                  style={{ flex: 1, minWidth: 0, maxWidth: '32rem' }}
                />
              </div>
            ))}
          </div>

          <Title level="H5">{L('Theo phiên')}</Title>
          <div className="hubTableScroll">
            <Table
              headerRow={
                <TableHeaderRow>
                  <TableHeaderCell>{L('Phiên')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Lần cuối')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Token')}</TableHeaderCell>
                  <TableHeaderCell horizontalAlign="Right">{L('Chi phí')}</TableHeaderCell>
                </TableHeaderRow>
              }
            >
              {usage.sessions.map((s) => (
                <TableRow key={s.id}>
                  <TableCell>
                    <div className="hubColGapTight">
                      <Text>{s.title || s.id.slice(0, 8)}</Text>
                      <Text className="hubHint">
                        {s.source + ' · ' + s.models.map(modelName).join(', ')}
                      </Text>
                    </div>
                  </TableCell>
                  <TableCell horizontalAlign="Right">{s.last}</TableCell>
                  <TableCell horizontalAlign="Right">{tok(allTok(s), locale, L)}</TableCell>
                  <TableCell horizontalAlign="Right">{usd(s.cost, locale)}</TableCell>
                </TableRow>
              ))}
            </Table>
          </div>

          <Text className="hubHint">
            {L('Tính lúc ') +
              usage.scanned +
              L(' từ ') +
              usage.files +
              L(' file lịch sử') +
              (usage.sessionCount > usage.sessions.length
                ? L('; bảng chỉ hiện ') + usage.sessions.length + L(' phiên gần nhất.')
                : '.')}
          </Text>
        </div>
      )}

      <Text className="hubHint">
        {L(
          'Chi phí là ước tính theo giá API niêm yết. Dùng tài khoản Claude thì không bị tính tiền theo token: lượt dùng trừ vào hạn mức của gói. Các lệnh gọi nền của Claude Code không ghi trong lịch sử phiên, nên số thật cao hơn một chút.',
        )}
      </Text>
    </div>
  );
}
