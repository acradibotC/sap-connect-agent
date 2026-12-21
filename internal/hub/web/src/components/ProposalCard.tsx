import { useState } from 'react';
import { Button, ObjectStatus, Panel, Title } from '@ui5/webcomponents-react';
import { useI18n } from '../i18n';
import { kb, typeName } from '../lib/format';
import type { NamingRule, ProposalView, ScopeView } from '../types/api';

interface ProposalCardProps {
  proposal: ProposalView;
  scopes: ScopeView[];
  onDecide: (proposal: ProposalView, accept: boolean) => Promise<void>;
}

export function ProposalCard({ proposal: p, scopes, onDecide }: ProposalCardProps) {
  const { L } = useI18n();
  const [busy, setBusy] = useState(false);

  const scopeTitle = (id: string) => scopes.find((s) => s.id === id)?.title || id;
  const formatRule = (r: NamingRule) =>
    r.sameAs
      ? L('cùng tên với ') + typeName(r.sameAs, L)
      : `${r.example || ''}   ${r.pattern || ''}`;

  const handleClick = async (accept: boolean) => {
    setBusy(true);
    try {
      await onDecide(p, accept);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="hubProposalCard">
      <Title level="H5" wrappingType="Normal">
        {p.title || p.id}
      </Title>

      <div className="hubColGapTight hubProposalBody">
        {p.naming && (
          <>
            <ObjectStatus state="None">
              {L('Đặt tên ') + typeName(p.naming.type, L) + ' · ' + scopeTitle(p.naming.scope)}
            </ObjectStatus>
            {p.current && (
              <ObjectStatus state="Negative" className="hubMono">
                {'− ' + formatRule(p.current)}
              </ObjectStatus>
            )}
            <ObjectStatus state="Positive" className="hubMono">
              {'+ ' + formatRule(p.naming)}
            </ObjectStatus>
            {p.naming.note && <ObjectStatus state="None">{p.naming.note}</ObjectStatus>}
          </>
        )}

        {p.exception && (
          <>
            <ObjectStatus state="None">
              {L('Giữ nguyên tên · ') + scopeTitle(p.exception.scope)}
            </ObjectStatus>
            <ObjectStatus state="Positive" className="hubMono">
              {'+ ' + p.exception.name}
            </ObjectStatus>
          </>
        )}

        {p.text && (
          <>
            <ObjectStatus state="None">
              {p.text.file + (p.text.section && !p.text.old ? ' · ' + p.text.section : '')}
            </ObjectStatus>
            {p.text.old && <ObjectStatus state="Negative">{'− ' + p.text.old}</ObjectStatus>}
            {p.text.new && <ObjectStatus state="Positive">{'+ ' + p.text.new}</ObjectStatus>}
          </>
        )}

        {p.skill && (
          <>
            <ObjectStatus state="None">
              {'Skill ' +
                p.skill.name +
                (p.replaces ? L(' · thay skill đang có') : L(' · skill mới'))}
            </ObjectStatus>
            <Panel headerText={L('Xem nội dung')} collapsed>
              <pre className="hubPre">{p.skill.content}</pre>
            </Panel>
          </>
        )}

        {p.template && (
          <>
            <ObjectStatus state="None">
              {'Template ' +
                p.template.name +
                (p.replaces
                  ? L(' · thay file đang có (bản cũ giữ trong .old)')
                  : L(' · file mới'))}
            </ObjectStatus>
            {p.template.copyFrom ? (
              <ObjectStatus state="Positive">
                {L('+ Sao chép từ ') + p.template.copyFrom + (p.size ? ` (${kb(p.size)})` : '')}
              </ObjectStatus>
            ) : (
              <Panel headerText={L('Xem nội dung')} collapsed>
                <pre className="hubPre">{p.template.content || ''}</pre>
              </Panel>
            )}
          </>
        )}

        {p.reason && <ObjectStatus state="None">{L('Lý do: ') + p.reason}</ObjectStatus>}
        {p.problem && (
          <ObjectStatus state="Negative">{L('Không áp dụng được: ') + p.problem}</ObjectStatus>
        )}
      </div>

      <div className="hubRowGap">
        <Button
          design="Positive"
          icon="accept"
          disabled={busy || !!p.problem}
          onClick={() => void handleClick(true)}
        >
          {L('Duyệt')}
        </Button>
        <Button
          design="Negative"
          icon="decline"
          disabled={busy}
          onClick={() => void handleClick(false)}
        >
          {L('Từ chối')}
        </Button>
      </div>
    </div>
  );
}
