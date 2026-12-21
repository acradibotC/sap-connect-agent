import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register } from 'claude-code'

import type { PanelData, ProposalRow, SystemRow } from '../types'

// The pane reads and changes what the sap-connect management page shows,
// through that page's own API on 127.0.0.1. The address and its key come from
// the plugin's sap_manage tool, which starts the page when it is not running.

const PANE = 'sap-panel'
const SERVERS = ['plugin:sap-connect:sap', 'sap'] as const

const empty: PanelData = {
  url: '', project: '', projectName: '', cwd: '', systems: [], proposals: [],
  usage: '', message: '', busy: '', updated: '',
}
const data = atom({ plugin: 'sap-connect', key: 'data' } as const, empty, { shape: 'panel-1' })

type Page = { base: string; key: string; url: string }
let page: Page | undefined

type Api = EngineInterface

// One lookup at a time: the pane asks several things at once, and each
// would otherwise call sap_manage on its own.
let opening: Promise<Page> | undefined

async function openPage($: Api): Promise<Page> {
  if (page) return page
  if (!opening) opening = lookUpPage($).finally(() => (opening = undefined))
  return opening
}

async function lookUpPage($: Api): Promise<Page> {
  let last = 'the sap-connect plugin is not connected'
  for (const server of SERVERS) {
    try {
      const res = await $.mcp.call(server, 'sap_manage')
      const text = res.content.map(c => ('text' in c ? c.text : '')).join('')
      const m = /(http:\/\/127\.0\.0\.1:\d+)\/#k=([0-9a-f]+)/.exec(text)
      if (res.isError || !m) {
        last = text || 'sap_manage gave no address'
        continue
      }
      const found: Page = { base: m[1]!, key: m[2]!, url: `${m[1]!.replace("127.0.0.1", "localhost")}/#k=${m[2]}` }
      page = found
      return found
    } catch (err) {
      last = String(err)
    }
  }
  throw new Error(last)
}

// A refused or reset connection means the request never reached a page: the
// hub that served the address this pane kept has ended (a reconnect, a new
// session). Only such an answer is retried, so a write is never sent twice.
const unreachable = (err: unknown) => /ECONNREFUSED|ECONNRESET|Unable to connect|connection refused/i.test(String(err))

async function api($: Api, method: string, path: string, retried = false): Promise<any> {
  const p = await openPage($)
  let res
  try {
    res = await $.http.fetch(p.base + path, {
      method,
      headers: { 'X-Hub-Key': p.key, 'Content-Type': 'application/json' },
      timeoutMs: path.startsWith('/api/test') ? 180_000 : 30_000,
    })
  } catch (err) {
    if (!unreachable(err)) throw err
    if (page === p) page = undefined // ask sap_manage for the page as it runs now
    if (!retried) return api($, method, path, true)
    throw new Error('the management page cannot be reached; reconnect the sap server in /mcp, then press Reload')
  }
  let body: any = {}
  try {
    body = JSON.parse(res.text)
  } catch {}
  if (res.status === 401 || res.status === 403) {
    if (page === p) page = undefined // the page restarted with a new key; the request was refused, not run
    if (!retried) return api($, method, path, true)
  }
  if (!res.ok) throw new Error(body.error || `HTTP ${res.status}`)
  return body
}

const when = (at: string) => {
  const d = new Date(at)
  const p = (n: number) => String(n).padStart(2, '0')
  return isNaN(+d) ? '' : `${p(d.getHours())}:${p(d.getMinutes())} ${p(d.getDate())}/${p(d.getMonth() + 1)}`
}

// How each kind of system is shown: an icon, its family and its name.
const KINDS: Record<string, { icon: string; cloud: boolean; label: string }> = {
  btp: { icon: '☁️', cloud: true, label: 'BTP ABAP' },
  's4-public': { icon: '☁️', cloud: true, label: 'S/4HANA Public Cloud' },
  's4-private': { icon: '☁️', cloud: true, label: 'S/4HANA Private Cloud' },
  onprem: { icon: '🏢', cloud: false, label: 'On-premise' },
  legacy: { icon: '🏛️', cloud: false, label: 'Legacy system (ECC)' },
}
const kindOf = (k: string) => KINDS[k] ?? { icon: '🔷', cloud: false, label: k || 'Unknown' }

const norm = (p: string) => p.replace(/\//g, '\\').replace(/\\+$/, '').toLowerCase()
const within = (dir: string, root: string) => {
  const d = norm(dir), r = norm(root)
  return d === r || d.startsWith(r + '\\')
}

const tok = (n: number) =>
  n >= 1e9 ? (n / 1e9).toLocaleString('en-US', { maximumFractionDigits: 2 }) + ' bn'
  : n >= 1e6 ? (n / 1e6).toLocaleString('en-US', { maximumFractionDigits: 1 }) + ' M'
  : n >= 1e4 ? Math.round(n / 1e3).toLocaleString('en-US') + ' K'
  : n.toLocaleString('en-US')
const usd = (c: number) => '~$' + c.toLocaleString('en-US', { maximumFractionDigits: c >= 100 ? 0 : c >= 1 ? 2 : 4 })

function summary(p: any): string {
  if (p.naming) return `Naming ${p.naming.type}: ${p.naming.sameAs ? 'same name as ' + p.naming.sameAs : p.naming.example}`
  if (p.exception) return `Keep the name ${p.exception.name}`
  if (p.text) return `${p.text.file}: ${p.text.old ? '− ' + p.text.old + ' ' : ''}${p.text.new ? '+ ' + p.text.new : ''}`
  if (p.skill) return `Skill ${p.skill.name}${p.replaces ? ' (replaces the current one)' : ''}`
  if (p.template) return `Template ${p.template.name}${p.replaces ? ' (replaces the current one)' : ''}`
  return ''
}

async function refresh($: Api, message = ''): Promise<void> {
  await update($, data, d => ({ ...d, busy: 'Loading', message }))
  try {
    const cwd = await $.session.cwd()
    // A hub older than plugin 0.1.5 serves a page without projects: the pane
    // still shows the connections and says how to get the rest.
    let old = false
    const [state, projects] = await Promise.all([
      api($, 'GET', '/api/state'),
      api($, 'GET', '/api/projects').catch(err => {
        if (!/404/.test(String(err))) throw err
        old = true
        return []
      }),
    ])
    const proj = (projects as any[]).filter(p => within(cwd, p.dir)).sort((a, b) => b.dir.length - a.dir.length)[0]
    const systems: SystemRow[] = (state.systems as any[])
      .filter(s => !s.projects?.length || s.projects.some((p: string) => within(cwd, p)))
      .map(s => {
        const st = state.status?.[s.id]
        return {
          id: s.id, name: s.name || '', kind: s.kind || '', client: s.client || '',
          hasADT: !!s.url, gui: s.guiLogonEntry || '', disabled: !!s.disabled, readOnly: !!s.readOnly,
          test: st ? (st.ok ? 'ok' : 'bad') : '', testText: st ? `${st.ok ? '✅ OK' : '❌ Failed'} ${when(st.at)}` : 'Not tested yet',
        }
      })
    let proposals: ProposalRow[] = [], usage = ''
    if (proj) {
      const dir = encodeURIComponent(proj.dir)
      const [pv, uv] = await Promise.all([
        api($, 'GET', `/api/project?dir=${dir}`),
        api($, 'GET', `/api/project/usage?dir=${dir}&days=30`).catch(() => null),
      ])
      proposals = (pv.proposals as any[]).map(p => ({ id: p.id, hash: p.hash, title: p.title || p.id, what: summary(p), problem: p.problem || '' }))
      if (uv && uv.sessionCount) {
        const t = uv.total
        usage = `Last 30 days: ${tok(t.in + t.out + t.cacheRead + t.cacheWrite)} tokens · ${usd(t.cost)} (estimate) · ${uv.sessionCount} sessions`
      }
    }
    const p = await openPage($)
    await update($, data, d => ({
      ...d, url: p.url, cwd, project: proj?.dir ?? '', projectName: proj?.name ?? '', systems, proposals, usage,
      busy: '', message: old ? 'The sap server of this session is an older version without projects. Reconnect the sap server in /mcp (or start a new session), then press Reload.' : d.message, updated: new Date().toLocaleTimeString('en-US', { hour: '2-digit', minute: '2-digit' }),
    }))
    $.ui.status(proposals.length ? `SAP · ${proposals.length} proposal${proposals.length === 1 ? '' : 's'} to review` : undefined)
  } catch (err) {
    await update($, data, d => ({ ...d, busy: '', message: 'Cannot read the management page: ' + (err as Error).message }))
  }
}

async function act($: Api, busy: string, method: string, path: string, done: string): Promise<void> {
  await update($, data, d => ({ ...d, busy, message: '' }))
  try {
    await api($, method, path)
    await refresh($, done)
  } catch (err) {
    await refresh($, '✗ ' + (err as Error).message)
  }
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    await $.command.register({ name: 'sap-panel', description: 'Open the SAP pane: connections, project proposals, token use' })
    void refresh($)
    return next(e)
  })

  on('command.run', { command: 'sap-panel' }, async $ => {
    await $.ui.open({ id: PANE, title: 'SAP' })
    void refresh($)
    return { text: 'SAP pane opened.' }
  })

  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    const { Box, Text, Button, Link, Input } = $.ui.resolve(e)
    const d = await read($, data)
    const enc = encodeURIComponent
    return (
      <Box flexDirection="column" gap={1}>
        <Box flexDirection="row" gap={1} flexWrap="wrap" alignItems="center">
          <Text weight="semibold">{d.projectName ? `Project ${d.projectName}` : 'SAP'}</Text>
          <Button key="reload" label="⟳ Reload" variant="secondary" onPress={() => refresh($)} />
          {d.url && <Link key="full" href={d.url} label="Open the full page" />}
        </Box>
        {d.busy && <Text dimColor>{d.busy}…</Text>}
        {d.message && <Text color={d.message.startsWith('✗') || d.message.startsWith('Cannot') ? 'red' : undefined}>{d.message}</Text>}

        {d.systems.length === 0 && <Text weight="semibold">Connections</Text>}
        {d.systems.length === 0 && <Text dimColor>This project has no SAP system yet. Add one on the full page.</Text>}
        {[true, false].map(cloud => {
          const group = d.systems.filter(s => kindOf(s.kind).cloud === cloud)
          if (group.length === 0) return null
          return (
            <Box key={cloud ? 'g-cloud' : 'g-onprem'} flexDirection="column" gap={1}>
              <Text weight="semibold">{cloud ? '☁️  Cloud' : '🏢  On-premise'} ({group.length})</Text>
              {group.map(s => {
                const k = kindOf(s.kind)
                return (
                  <Box key={'s-' + s.id} flexDirection="column" gap={1} borderStyle="round" borderColor={s.test === 'bad' ? 'red' : undefined} borderDimColor={s.test !== 'bad'} paddingX={1}>
                    <Box flexDirection="row" gap={1} flexWrap="wrap" alignItems="center">
                      <Text>{k.icon}</Text>
                      <Text mono bold dimColor={s.disabled}>{s.id}</Text>
                      <Text dimColor>{k.label}{s.client ? ' · client ' + s.client : ''}</Text>
                    </Box>
                    <Box flexDirection="row" gap={2} flexWrap="wrap">
                      <Text color={s.disabled ? undefined : 'green'} dimColor={s.disabled}>{s.disabled ? '○ Off' : '● On'}</Text>
                      {s.hasADT && <Text color={s.readOnly ? 'yellow' : undefined}>{s.readOnly ? '🔒 Read only' : '✏️ Writes allowed'}</Text>}
                      <Text dimColor>{[s.hasADT ? 'ADT' : '', s.gui ? '🖥️ SAP GUI' : ''].filter(Boolean).join(' + ')}</Text>
                      <Text color={s.test === 'ok' ? 'green' : s.test === 'bad' ? 'red' : undefined} dimColor={!s.test}>{s.testText}</Text>
                    </Box>
                    <Box flexDirection="row" gap={1} flexWrap="wrap">
                      {s.hasADT && !s.disabled && <Button key={'t-' + s.id} label="🔌 Test connection" variant="secondary" onPress={() => act($, `Logging on to ${s.id} (KeePassXC may ask for access)`, 'POST', `/api/test?id=${enc(s.id)}`, `Tested ${s.id}.`)} />}
                      <Button key={'p-' + s.id} label={s.disabled ? '▶ Switch on' : '⏸ Switch off'} variant="secondary" onPress={() => act($, '', 'POST', `/api/toggle?id=${enc(s.id)}&field=disabled&on=${!s.disabled}`, s.disabled ? `Switched ${s.id} on.` : `Switched ${s.id} off.`)} />
                      {s.hasADT && <Button key={'r-' + s.id} label={s.readOnly ? '✏️ Allow writes' : '🔒 Make read only'} variant="secondary" onPress={() => act($, '', 'POST', `/api/toggle?id=${enc(s.id)}&field=readOnly&on=${!s.readOnly}`, s.readOnly ? `${s.id}: writes allowed again.` : `${s.id}: read only.`)} />}
                    </Box>
                  </Box>
                )
              })}
            </Box>
          )
        })}

        <Text weight="semibold">📝  Proposals to review{d.proposals.length ? ' (' + d.proposals.length + ')' : ''}</Text>
        {!d.project && d.cwd && !d.message.startsWith('The sap server') && (
          <Box flexDirection="column">
            <Text dimColor>This folder is not on the project list.</Text>
            <Button key="addp" label="Add this folder as a project" onPress={() => act($, '', 'POST', `/api/projects?dir=${enc(d.cwd)}`, 'Project added.')} />
          </Box>
        )}
        {d.project && d.proposals.length === 0 && <Text dimColor>No proposal.</Text>}
        {d.proposals.map(p => (
          <Box key={'pr-' + p.id} flexDirection="column" gap={1} borderStyle="round" borderColor="yellow" paddingX={1}>
            <Text bold>{p.title}</Text>
            {p.what && <Text dimColor maxLines={3}>{p.what}</Text>}
            {p.problem && <Text color="red">Cannot be applied: {p.problem}</Text>}
            <Box flexDirection="row" gap={1}>
              {!p.problem && <Button key={'y-' + p.id} label="✔ Approve" variant="primary" onPress={() => act($, '', 'POST', `/api/project/proposal?dir=${enc(d.project)}&id=${enc(p.id)}&hash=${p.hash}&accept=true`, `Approved: ${p.title}.`)} />}
              <Button key={'n-' + p.id} label="✖ Decline" variant="secondary" onPress={() => act($, '', 'POST', `/api/project/proposal?dir=${enc(d.project)}&id=${enc(p.id)}&hash=${p.hash}&accept=false`, `Declined: ${p.title}.`)} />
            </Box>
          </Box>
        ))}
        {d.project && (
          <Input
            key="ask"
            label="Ask Claude to draft a rule"
            placeholder="e.g. new value helps must end in _VH"
            submitLabel="Put in the prompt"
            onSubmit={value => {
              if (!value.trim()) return
              $.prompt.fill({
                text: `Draft a rule proposal for the project ${d.project} as the sap-connect skill says (Project rules); do not edit the rule files directly: ${value.trim()}`,
              }).catch(() => undefined)
            }}
          />
        )}

        {d.usage && <Text dimColor>📊 {d.usage}</Text>}
        {d.updated && <Text dimColor size="caption">Updated {d.updated}</Text>}
      </Box>
    )
  })
}
