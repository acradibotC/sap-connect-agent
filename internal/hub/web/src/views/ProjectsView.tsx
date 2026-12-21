import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  Icon,
  Input,
  Label,
  List,
  ListItemStandard,
  MessageStrip,
  ObjectStatus,
  Option,
  Panel,
  Select,
  Switch,
  Tab,
  TabContainer,
  Table,
  TableCell,
  TableHeaderCell,
  TableHeaderRow,
  TableRow,
  Text,
  Title,
} from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { AddProjectDialog } from '../components/AddProjectDialog';
import { FilePreviewPane } from '../components/FilePreviewPane';
import { ProjectFileTree } from '../components/ProjectFileTree';
import type { ConfirmDialogState } from '../components/ConfirmDialog';
import { ProposalCard } from '../components/ProposalCard';
import { TemplatesTab } from '../components/TemplatesTab';
import { useI18n } from '../i18n';
import { plain, typeName } from '../lib/format';
import type { NamingVerdict, ProjectInfo, ProjectView, ProposalView } from '../types/api';
import { ProjectChatPanel } from './ProjectChatPanel';
import { ProjectUsageTab } from './ProjectUsageTab';

// The chat column's width is dragged by the user and kept in this browser.
const CHAT_WIDTH_KEY = 'hubChatWidth';
const CHAT_MIN = 300;
const TREE_HIDDEN_KEY = 'hubTreeHidden';

interface ProjectsViewProps {
  onToast: (message: string) => void;
  onError: (message: string) => void;
  onConfirm: (confirm: ConfirmDialogState) => void;
}

export function ProjectsView({ onToast, onError, onConfirm }: ProjectsViewProps) {
  const { L } = useI18n();
  const [projects, setProjects] = useState<ProjectInfo[]>([]);
  const [selectedDir, setSelectedDir] = useState('');
  const [project, setProject] = useState<ProjectView | null>(null);
  const [scopeId, setScopeId] = useState('');
  const [activeTab, setActiveTab] = useState('props');
  const [addOpen, setAddOpen] = useState(false);
  const [chatBusy, setChatBusy] = useState(false);
  const [openFile, setOpenFile] = useState('');
  const [treeHidden, setTreeHidden] = useState(() => localStorage.getItem(TREE_HIDDEN_KEY) === '1');
  const showTree = (on: boolean) => {
    setTreeHidden(!on);
    localStorage.setItem(TREE_HIDDEN_KEY, on ? '0' : '1');
  };
  // Bumped when files change outside the tree (an upload, a delete from the chat).
  const [treeRefresh, setTreeRefresh] = useState(0);
  // deleteAttachment asks, then deletes a file attached in .sap/inbox; true
  // when it was deleted. The tree and the chat's attachment list both use it.
  const deleteAttachment = (path: string) =>
    new Promise<boolean>((resolve) => {
      const dir = project?.dir;
      if (!dir) return resolve(false);
      const name = path.split('/').pop() ?? path;
      onConfirm({
        title: L('Xóa file đính kèm'),
        message:
          name +
          ' — ' +
          L('Xóa file này khỏi .sap/inbox? Bản chữ và ảnh tạo từ file Excel cũng bị xóa. Không khôi phục được; muốn dùng lại thì đính kèm lại.'),
        confirmLabel: L('Xóa'),
        confirmDesign: 'Negative',
        onConfirm: async () => {
          try {
            const res = await apiClient.deleteAttachment(dir, path);
            if (res.deleted.includes(openFile)) {
              setOpenFile('');
              setActiveTab('props');
            }
            setTreeRefresh((n) => n + 1);
            onToast(L('Đã xóa ') + name);
            resolve(true);
          } catch (err) {
            onToast(err instanceof Error ? err.message : String(err));
            resolve(false);
          }
        },
      });
    });
  const [chatWidth, setChatWidth] = useState(() => {
    const saved = Number(localStorage.getItem(CHAT_WIDTH_KEY));
    return saved >= CHAT_MIN ? saved : 420;
  });
  const [splitHeight, setSplitHeight] = useState(560);
  const splitRef = useRef<HTMLDivElement>(null);
  const [decidedMap, setDecidedMap] = useState<Record<string, string>>({});

  // Try an object name controls
  const [tryPkg, setTryPkg] = useState('');
  const [tryType, setTryType] = useState('');
  const [tryName, setTryName] = useState('');
  const [verdict, setVerdict] = useState<NamingVerdict | null>(null);
  const [verdictErr, setVerdictErr] = useState('');
  const trySeqRef = useRef(0);

  const loadProject = useCallback(
    async (dir: string): Promise<ProjectView | null> => {
      if (!dir) {
        setProject(null);
        return null;
      }
      try {
        const pj = await apiClient.getProject(dir);
        setProject(pj);
        return pj;
      } catch (err) {
        onError(err instanceof Error ? err.message : String(err));
        setProject(null);
        return null;
      }
    },
    [onError],
  );

  const loadProjects = useCallback(
    async (preferDir?: string) => {
      try {
        const list = await apiClient.listProjects();
        setProjects(list);
        const candidate = preferDir ?? selectedDir;
        const nextDir = list.some((p) => p.dir === candidate)
          ? candidate
          : list[0]?.dir || '';
        setSelectedDir(nextDir);
        await loadProject(nextDir);
      } catch (err) {
        onError(err instanceof Error ? err.message : String(err));
      }
    },
    [selectedDir, loadProject, onError],
  );

  useEffect(() => {
    void loadProjects();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const allTypes = useMemo(() => {
    if (!project) return [];
    return [...new Set(project.scopes.flatMap((s) => s.rules.map((r) => r.type)))];
  }, [project]);

  useEffect(() => {
    if (!project) return;
    if (project.scopes.length > 0 && !project.scopes.some((s) => s.id === scopeId)) {
      setScopeId(project.scopes[0].id);
    }
    if (allTypes.length > 0 && !allTypes.includes(tryType)) {
      setTryType(allTypes.includes('DDLS') ? 'DDLS' : allTypes[0]);
    }
  }, [project, scopeId, allTypes, tryType]);

  // Debounced name check matching ui5.html (200ms)
  useEffect(() => {
    if (!project || !selectedDir) return;
    const trimmed = tryName.trim();
    if (!trimmed) {
      setVerdict(null);
      setVerdictErr('');
      return;
    }
    const timer = setTimeout(async () => {
      const seq = ++trySeqRef.current;
      try {
        const v = await apiClient.checkName(selectedDir, tryPkg, tryType, trimmed);
        if (seq !== trySeqRef.current) return;
        setVerdict(v);
        setVerdictErr('');
      } catch (err) {
        if (seq !== trySeqRef.current) return;
        setVerdict(null);
        setVerdictErr(err instanceof Error ? err.message : String(err));
      }
    }, 200);
    return () => clearTimeout(timer);
  }, [project, selectedDir, tryPkg, tryType, tryName]);

  const handleToggleRule = async (scope: string, type: string, currentlyOff: boolean) => {
    if (!selectedDir) return;
    try {
      await apiClient.setRuleOn(selectedDir, scope, type, currentlyOff);
      onToast(
        (currentlyOff ? L('Đã bật') : L('Đã tắt')) + L(' quy tắc ') + typeName(type, L),
      );
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    }
    await loadProject(selectedDir);
  };

  const handleDecideProposal = async (p: ProposalView, accept: boolean) => {
    if (!selectedDir) return;
    try {
      await apiClient.decideProposal(selectedDir, p.id, p.hash, accept);
      setDecidedMap((prev) => ({
        ...prev,
        [p.id]: accept ? L('Đã duyệt') : L('Đã từ chối'),
      }));
      onToast((accept ? L('Đã duyệt: ') : L('Đã từ chối: ')) + p.title);
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    }
    await loadProject(selectedDir);
  };

  const handleDropProject = () => {
    if (!project) return;
    onConfirm({
      title: L('Bỏ khỏi danh sách'),
      message:
        L('Bỏ ') +
        project.name +
        L(' khỏi danh sách? File quy tắc trong thư mục dự án vẫn giữ nguyên.'),
      confirmLabel: L('Bỏ khỏi danh sách'),
      confirmDesign: 'Negative',
      onConfirm: async () => {
        try {
          await apiClient.removeProject(project.dir);
          onToast(L('Đã bỏ khỏi danh sách'));
        } catch (err) {
          onError(err instanceof Error ? err.message : String(err));
        }
        await loadProjects('');
      },
    });
  };

  const currentScope = project?.scopes.find((s) => s.id === scopeId) || null;

  const skipWhy: Record<string, string> = {
    local: L('Package cục bộ ($), không kiểm tra.'),
    ignored: L('Package này được bỏ qua, không kiểm tra.'),
    generated: L('Object tự sinh, không kiểm tra.'),
    exception: L('Tên cũ được giữ nguyên.'),
    off: L('Quy tắc này đang tắt.'),
    none: L('Chưa có quy tắc cho loại này.'),
  };

  const renderVerdict = () => {
    if (verdictErr) {
      return <ObjectStatus state="Negative">{verdictErr}</ObjectStatus>;
    }
    if (!tryName.trim() || !verdict) {
      return (
        <ObjectStatus state="None">
          {L('Nhập tên để kiểm tra theo quy tắc của package.')}
        </ObjectStatus>
      );
    }
    if (verdict.result === 'ok') {
      return (
        <ObjectStatus
          state="Positive"
          icon={<Icon name="sys-enter-2" mode="Decorative" />}
        >
          {L('Đúng quy tắc · ') + (verdict.title || '')}
        </ObjectStatus>
      );
    }
    if (verdict.result === 'bad') {
      return (
        <ObjectStatus state="Negative" icon={<Icon name="error" mode="Decorative" />}>
          {L('Sai quy tắc · tên mẫu: ') +
            (verdict.example || '') +
            ' · ' +
            (verdict.title || '')}
        </ObjectStatus>
      );
    }
    return (
      <ObjectStatus
        state="Information"
        icon={<Icon name="information" mode="Decorative" />}
      >
        {(skipWhy[verdict.why || ''] || L('Không kiểm tra.')) +
          (verdict.title ? ' · ' + verdict.title : '')}
      </ObjectStatus>
    );
  };

  // The split fills the window below its top edge, so the chat input stays in view.
  useLayoutEffect(() => {
    const fit = () => {
      const el = splitRef.current;
      if (!el) return;
      const top = el.getBoundingClientRect().top;
      setSplitHeight(Math.max(420, Math.floor(window.innerHeight - top - 16)));
    };
    fit();
    window.addEventListener('resize', fit);
    return () => window.removeEventListener('resize', fit);
  }, [project, projects.length]);

  const startResize = (e: React.PointerEvent<HTMLDivElement>) => {
    const box = splitRef.current?.getBoundingClientRect();
    if (!box) return;
    e.preventDefault();
    const handle = e.currentTarget;
    handle.setPointerCapture(e.pointerId);
    handle.classList.add('dragging');
    let width = chatWidth;
    const move = (ev: PointerEvent) => {
      width = Math.round(Math.min(Math.max(box.right - ev.clientX, CHAT_MIN), box.width * 0.65));
      setChatWidth(width);
    };
    const up = () => {
      handle.classList.remove('dragging');
      handle.removeEventListener('pointermove', move);
      handle.removeEventListener('pointerup', up);
      localStorage.setItem(CHAT_WIDTH_KEY, String(width));
    };
    handle.addEventListener('pointermove', move);
    handle.addEventListener('pointerup', up);
  };

  return (
    <div className="hubPage hubColGap">
      <div className="hubRowBetween hubWrap">
        <div className="hubRowGap hubWrap">
          <Title level="H3">{L('Dự án')}</Title>
          {projects.length > 0 && (
            <Select
              style={{ width: '16rem' }}
              onChange={(e) => {
                const next = e.detail.selectedOption?.dataset.dir || '';
                if (!next || next === selectedDir) return;
                if (chatBusy) {
                  onToast(L('Claude đang trả lời: bấm Dừng trước khi đổi dự án.'));
                  return;
                }
                setDecidedMap({});
                setSelectedDir(next);
                void loadProject(next);
              }}
            >
              {projects.map((p) => (
                <Option key={p.dir} data-dir={p.dir} selected={p.dir === selectedDir}>
                  {p.name}
                </Option>
              ))}
            </Select>
          )}
          {project?.status && (
            <ObjectStatus
              inverted
              state={project.status === 'approved' ? 'Positive' : 'Critical'}
            >
              {project.status === 'approved'
                ? L('Đã duyệt') +
                  (project.approved
                    ? ' ' + project.approved.slice(0, 10).split('-').reverse().join('/')
                    : '')
                : L('Chưa duyệt')}
            </ObjectStatus>
          )}
          {project?.systems.map((sys) => (
            <ObjectStatus key={sys} inverted state="None">
              {sys}
            </ObjectStatus>
          ))}
        </div>

        <div className="hubRowGap hubWrap">
          {project && (
            <Button icon="refresh" design="Transparent" onClick={() => void loadProjects()}>
              {L('Tải lại')}
            </Button>
          )}
          <Button icon="add-folder" design="Emphasized" onClick={() => setAddOpen(true)}>
            {L('Thêm dự án')}
          </Button>
          {project && (
            <Button icon="less" design="Transparent" onClick={handleDropProject}>
              {L('Bỏ khỏi danh sách')}
            </Button>
          )}
        </div>
      </div>

      {project && <Text className="hubHint hubMono">{project.dir}</Text>}

      {project?.problem && (
        <MessageStrip design="Negative" hideCloseButton>
          {L('File quy tắc có lỗi: ') + project.problem}
        </MessageStrip>
      )}

      {!project && (
        <MessageStrip design="Information" hideCloseButton>
          {L('Chưa có dự án nào. Bấm "Thêm dự án" để chọn thư mục.')}
        </MessageStrip>
      )}

      {project && (
        <div className="hubProjectSplit" ref={splitRef} style={{ height: splitHeight }}>
          {treeHidden ? (
            <button
              type="button"
              className="hubTreeRail"
              title={L('Hiện cây thư mục')}
              onClick={() => showTree(true)}
            >
              <Icon name="folder" />
            </button>
          ) : (
            <ProjectFileTree
              projectDir={project.dir}
              selectedPath={openFile}
              onHide={() => showTree(false)}
              refresh={treeRefresh}
              onDelete={deleteAttachment}
              onOpen={(p) => {
                setOpenFile(p);
                setActiveTab('file');
              }}
            />
          )}
          <div className="hubProjectMain">
            <TabContainer
              tabLayout="Inline"
              overflowMode="End"
              style={{ width: '100%', maxWidth: '100%' }}
              onTabSelect={(e) => {
                const k = e.detail.tab.dataset.key;
                if (k) setActiveTab(k);
              }}
            >
              {openFile && (
                <Tab
                  data-key="file"
                  text={openFile.split('/').pop() || openFile}
                  selected={activeTab === 'file'}
                >
                  <FilePreviewPane
                    projectDir={project.dir}
                    path={openFile}
                    onClose={() => {
                      setOpenFile('');
                      setActiveTab('props');
                    }}
                  />
                </Tab>
              )}
              <Tab
                data-key="props"
                text={L('Đề xuất')}
                additionalText={
                  project.proposals.length ? String(project.proposals.length) : ''
                }
                selected={activeTab === 'props'}
              >
                <div className="hubTabPad hubColGap">
                  {project.proposals.length === 0 ? (
                    <MessageStrip design="Information" hideCloseButton>
                      {L(
                        'Không có đề xuất nào. Nói với Claude ở khung chat để thêm hoặc sửa quy tắc, skill, template.',
                      )}
                    </MessageStrip>
                  ) : (
                    project.proposals.map((p) => (
                      <ProposalCard
                        key={p.id}
                        proposal={p}
                        scopes={project.scopes}
                        onDecide={handleDecideProposal}
                      />
                    ))
                  )}
                </div>
              </Tab>

              <Tab
                data-key="name"
                text={L('Đặt tên')}
                selected={activeTab === 'name'}
              >
                <div className="hubTabPad hubColGap">
                  <Title level="H5">{L('Thử tên object')}</Title>
                  <div className="hubRowGap hubWrap hubAlignEnd">
                    <div className="hubColGapTight">
                      <Label>{L('Package')}</Label>
                      <Input
                        value={tryPkg}
                        placeholder="ZRAP_FUN_PF908"
                        onInput={(e) => setTryPkg(e.target.value)}
                      />
                    </div>
                    <div className="hubColGapTight">
                      <Label>{L('Loại')}</Label>
                      <Select
                        onChange={(e) => {
                          const k = e.detail.selectedOption?.dataset.key;
                          if (k) setTryType(k);
                        }}
                      >
                        {allTypes.map((t) => (
                          <Option key={t} data-key={t} selected={t === tryType}>
                            {`${typeName(t, L)} (${t})`}
                          </Option>
                        ))}
                      </Select>
                    </div>
                    <div className="hubColGapTight">
                      <Label>{L('Tên object')}</Label>
                      <Input
                        value={tryName}
                        placeholder="vd: ZI_SALES"
                        onInput={(e) => setTryName(e.target.value)}
                      />
                    </div>
                  </div>

                  <div>{renderVerdict()}</div>

                  <div className="hubRowBetween hubWrap">
                    <Title level="H5">{L('Quy tắc đặt tên')}</Title>
                    {project.scopes.length > 0 && (
                      <div className="hubRowGap">
                        <Label>{L('Áp dụng cho')}</Label>
                        <Select
                          onChange={(e) => {
                            const k = e.detail.selectedOption?.dataset.key;
                            if (k) setScopeId(k);
                          }}
                        >
                          {project.scopes.map((s) => (
                            <Option key={s.id} data-key={s.id} selected={s.id === scopeId}>
                              {s.title || s.id}
                            </Option>
                          ))}
                        </Select>
                      </div>
                    )}
                  </div>

                  {!currentScope ? (
                    <Text>
                      {L('Dự án chưa có quy tắc đặt tên. Nhờ Claude soạn ở khung chat.')}
                    </Text>
                  ) : (
                    <>
                      <Text className="hubHint">
                        {'Package: ' +
                          (currentScope.packages || []).join(', ') +
                          (currentScope.default
                            ? L(', và mọi package chưa có bộ riêng')
                            : '')}
                      </Text>

                      <div className="hubTableScroll">
                        <Table
                          headerRow={
                            <TableHeaderRow>
                              <TableHeaderCell width="5rem">{L('Dùng')}</TableHeaderCell>
                              <TableHeaderCell>{L('Loại object')}</TableHeaderCell>
                              <TableHeaderCell>{L('Tên mẫu')}</TableHeaderCell>
                              <TableHeaderCell>{L('Nguồn')}</TableHeaderCell>
                            </TableHeaderRow>
                          }
                        >
                          {currentScope.rules.map((r) => (
                            <TableRow key={r.type}>
                              <TableCell>
                                <Switch
                                  checked={!r.off}
                                  onChange={() =>
                                    void handleToggleRule(currentScope.id, r.type, !!r.off)
                                  }
                                />
                              </TableCell>
                              <TableCell>
                                <div className="hubColGapTight">
                                  <Text>{typeName(r.type, L)}</Text>
                                  <Text className="hubMono hubHint">{r.type}</Text>
                                </div>
                              </TableCell>
                              <TableCell>
                                <div className="hubColGapTight" title={r.pattern}>
                                  <Text className={r.sameAs ? '' : 'hubMono'}>
                                    {r.sameAs
                                      ? L('Cùng tên với ') + typeName(r.sameAs, L)
                                      : r.example || r.pattern || ''}
                                  </Text>
                                  {r.note && <Text className="hubHint">{r.note}</Text>}
                                </div>
                              </TableCell>
                              <TableCell>{r.source || ''}</TableCell>
                            </TableRow>
                          ))}
                        </Table>
                      </div>

                      {currentScope.exceptions && currentScope.exceptions.length > 0 && (
                        <Panel
                          collapsed
                          headerText={
                            L('Tên cũ được giữ nguyên (') +
                            currentScope.exceptions.length +
                            ' object)'
                          }
                        >
                          <pre className="hubPre">{currentScope.exceptions.join('\n')}</pre>
                        </Panel>
                      )}
                    </>
                  )}
                </div>
              </Tab>

              <Tab
                data-key="guide"
                text={L('Hướng dẫn')}
                selected={activeTab === 'guide'}
              >
                <div className="hubTabPad hubColGap">
                  <Text>
                    {L(
                      'Claude đọc các mục này khi làm việc trong dự án. Muốn sửa: nói với Claude ở khung chat.',
                    )}
                  </Text>
                  {project.guidance.length === 0 ? (
                    <Text className="hubHint">{L('Chưa có rules.md hay docs.md.')}</Text>
                  ) : (
                    project.guidance.map((g, idx) => (
                      <Panel
                        key={`${g.file}-${g.title}-${idx}`}
                        headerText={`${plain(g.title)}   ·   ${g.file}`}
                      >
                        <div className="hubColGapTight">
                          {g.items.map((item, i) =>
                            item.kind === 'code' ? (
                              <pre key={i} className="hubPre">
                                {item.text}
                              </pre>
                            ) : (
                              <Text key={i}>
                                {(item.kind === 'li' || item.kind === 'row' ? '• ' : '') +
                                  plain(item.text)}
                              </Text>
                            ),
                          )}
                        </div>
                      </Panel>
                    ))
                  )}
                </div>
              </Tab>

              <Tab
                data-key="skill"
                text={L('Skill')}
                selected={activeTab === 'skill'}
              >
                <div className="hubTabPad hubColGap">
                  <Text>
                    {L(
                      'Skill là cách làm một việc cụ thể, Claude tự dùng khi gặp việc đó. Nằm trong .claude\\skills của dự án.',
                    )}
                  </Text>
                  {project.skills.length === 0 ? (
                    <Text className="hubHint">{L('Dự án chưa có skill riêng.')}</Text>
                  ) : (
                    project.skills.map((s) => (
                      <Panel
                        key={s.name}
                        collapsed
                        headerText={`${s.name} — ${s.description || ''}`}
                      >
                        <pre className="hubPre">{s.content}</pre>
                      </Panel>
                    ))
                  )}
                </div>
              </Tab>

              <Tab
                data-key="tpl"
                text={L('Template')}
                selected={activeTab === 'tpl'}
              >
                <TemplatesTab
                  project={project}
                  onReload={() => loadProject(project.dir)}
                  onToast={onToast}
                  onError={onError}
                  onConfirm={onConfirm}
                />
              </Tab>

              <Tab
                data-key="usage"
                text={L('Sử dụng')}
                selected={activeTab === 'usage'}
              >
                <div className="hubTabPad">
                  <ProjectUsageTab
                    projectDir={project.dir}
                    active={activeTab === 'usage'}
                  />
                </div>
              </Tab>

              <Tab
                data-key="hist"
                text={L('Lịch sử')}
                selected={activeTab === 'hist'}
              >
                <div className="hubTabPad">
                  <List noDataText={L('Chưa có thay đổi nào qua trang này.')}>
                    {project.history.map((h, i) => (
                      <ListItemStandard key={i} icon="history">
                        {h}
                      </ListItemStandard>
                    ))}
                  </List>
                </div>
              </Tab>
            </TabContainer>
          </div>

          <div
            className="hubSplitter"
            role="separator"
            aria-orientation="vertical"
            title={L('Kéo để đổi độ rộng khung chat')}
            onPointerDown={startResize}
            onDoubleClick={() => {
              setChatWidth(420);
              localStorage.setItem(CHAT_WIDTH_KEY, '420');
            }}
          />
          <div className="hubChatCol" style={{ width: chatWidth }}>
            <ProjectChatPanel
              project={project}
              decidedMap={decidedMap}
              onBusyChange={setChatBusy}
              onReloadProject={() => loadProject(selectedDir)}
              onDecideProposal={handleDecideProposal}
              onDeleteAttachment={deleteAttachment}
              onFilesChanged={() => setTreeRefresh((n) => n + 1)}
            />
          </div>
        </div>
      )}

      <AddProjectDialog
        open={addOpen}
        onToast={onToast}
        onClose={() => setAddOpen(false)}
        onAdded={async (dir) => {
          setDecidedMap({});
          await loadProjects(dir);
        }}
      />
    </div>
  );
}
