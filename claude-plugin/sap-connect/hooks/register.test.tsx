import { expect, test } from 'claude-code/testing'

const PANE = {
  plugin: 'sap-connect',
  component: 'Pane',
  requestId: 'sap-panel',
  props: { title: 'SAP', isFocused: false, bodyColumns: 50, placement: 'dock', scroll: { offset: 0, bodyRows: 40 }, view: {} },
} as const

const PROJECT = 'D:\\work\\demo'

// Stands for the management page: what it answers, and what it was asked.
function page(on: any, calls: string[]) {
  on('mcp.call', () => ({ value: { content: [{ type: 'text', text: 'Open http://127.0.0.1:47821/#k=abc123 in a browser.' }], isError: false } }))
  on('session.cwd', () => ({ value: PROJECT + '\\src' }))
  on('http.fetch', (_: unknown, e: { url: string; init?: { method?: string; headers?: Record<string, string> } }) => {
    const u = new URL(e.url)
    calls.push(`${e.init?.method ?? 'GET'} ${u.pathname}${u.search} key=${e.init?.headers?.['X-Hub-Key']}`)
    const json = (v: unknown) => ({ value: { status: 200, ok: true, headers: {}, text: JSON.stringify(v) } })
    switch (u.pathname) {
      case '/api/state':
        return json({
          systems: [
            { id: 'dev', name: 'Dev', kind: 'onprem', url: 'https://dev.example.local', client: '100', guiLogonEntry: 'DEV' },
            { id: 'other', name: 'Other', url: 'https://x.example', projects: ['D:\\elsewhere'] },
          ],
          status: { dev: { ok: true, at: '2026-12-17T01:00:00Z', message: 'ok' } },
        })
      case '/api/projects':
        return json([{ dir: PROJECT, name: 'demo', hasRules: true }])
      case '/api/project':
        return json({ proposals: [{ id: 'vh.yaml', hash: 'h1', title: 'Value help ends in _VH', text: { file: 'rules.md', new: '- Use _VH' } }] })
      case '/api/project/usage':
        return json({ sessionCount: 3, total: { in: 1000, out: 2000, cacheRead: 2_000_000, cacheWrite: 50_000, cost: 1.5 } })
      default:
        return json({ ok: true })
    }
  })
}

test('an old hub without projects still shows the connections and says what to do', async ($, on) => {
  on('mcp.call', () => ({ value: { content: [{ type: 'text', text: 'Open http://127.0.0.1:47821/#k=abc123 in a browser.' }], isError: false } }))
  on('session.cwd', () => ({ value: PROJECT }))
  on('http.fetch', (_: unknown, e: { url: string }) => {
    const u = new URL(e.url)
    if (u.pathname === '/api/projects') return { value: { status: 404, ok: false, headers: {}, text: '404 page not found' } }
    if (u.pathname === '/api/state') return { value: { status: 200, ok: true, headers: {}, text: JSON.stringify({ systems: [{ id: 'dev', url: 'https://dev.example.local' }], status: {} }) } }
    return { value: { status: 500, ok: false, headers: {}, text: '{}' } }
  })
  on('command.register', () => ({ value: { command: 'sap-panel' } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('ui.status', () => ({ value: undefined }))
  on('session.start', (_: unknown, e: { cwd: string }) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: PROJECT, surface: 'desktop', isInteractive: true })
  await $.command.run({ command: 'sap-panel', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: /^dev$/ })).toBeTruthy()
  expect((await ui.find({ type: 'Text', text: /older version/ }))?.text).toContain('/mcp')
  expect(await ui.find({ type: 'Text', text: /not on the project list/ })).toBeFalsy()
  await ui.unmount()
})

test('the pane shows the project, its systems and its proposals, and acts on them', async ($, on) => {
  const calls: string[] = []
  page(on, calls)
  on('command.register', () => ({ value: { command: 'sap-panel' } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('ui.status', () => ({ value: undefined }))
  on('session.start', (_: unknown, e: { cwd: string }) => ({ cwd: e.cwd }))
  let filled = ''
  on('prompt.fill', (_: unknown, e: { text: string }) => {
    filled = e.text
    return { isFilled: true }
  })

  await $.session.start({ cwd: PROJECT, surface: 'desktop', isInteractive: true })
  await $.command.run({ command: 'sap-panel', args: '' } as never)

  for (const surface of ['terminal', 'desktop'] as const) {
    const ui = await $.ui.mount({ ...PANE, surface })
    expect((await ui.find({ type: 'Text', text: /Project demo/ }))?.text).toBe('Project demo')
    expect(await ui.find({ type: 'Text', text: /^dev$/ })).toBeTruthy()
    expect(await ui.find({ type: 'Text', text: /^other$/ })).toBeFalsy()
    expect((await ui.find({ type: 'Text', text: /^On-premise/ }))?.text).toBe('On-premise · client 100')
    expect((await ui.find({ type: 'Text', text: /SAP GUI/ }))?.text).toBe('ADT + 🖥️ SAP GUI')
    expect(await ui.find({ type: 'Text', text: /On-premise \(1\)/ })).toBeTruthy()
    expect(await ui.find({ type: 'Text', text: /Value help ends in _VH/ })).toBeTruthy()
    expect((await ui.find({ type: 'Text', text: /Last 30 days/ }))?.text).toContain('estimate')
    await ui.unmount()
  }

  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  await ui.press({ key: 'y-vh.yaml' })
  expect(calls).toContain('POST /api/project/proposal?dir=D%3A%5Cwork%5Cdemo&id=vh.yaml&hash=h1&accept=true key=abc123')
  await ui.press({ key: 'r-dev' })
  expect(calls).toContain('POST /api/toggle?id=dev&field=readOnly&on=true key=abc123')
  await ui.input({ key: 'ask', text: 'Interfaces start with ZIF_' })
  expect(filled).toContain(PROJECT)
  expect(filled).toContain('Interfaces start with ZIF_')
  await ui.unmount()
})

test('a page that cannot be reached is said so', async ($, on) => {
  on('mcp.call', () => ({ value: { content: [{ type: 'text', text: 'the management page is not available' }], isError: true } }))
  on('session.cwd', () => ({ value: PROJECT }))
  on('command.register', () => ({ value: { command: 'sap-panel' } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('session.start', (_: unknown, e: { cwd: string }) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: PROJECT, surface: 'desktop', isInteractive: true })
  await $.command.run({ command: 'sap-panel', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect((await ui.find({ type: 'Text', text: /^Cannot read/ }))?.text).toContain('not available')
  await ui.unmount()
})

test('a page whose hub has gone is found again at its new address', async ($, on) => {
  let manage = 0
  on('mcp.call', () => {
    manage++
    const port = manage === 1 ? 47821 : 47822
    return { value: { content: [{ type: 'text', text: `Open http://127.0.0.1:${port}/#k=abc${port} in a browser.` }], isError: false } }
  })
  on('session.cwd', () => ({ value: PROJECT }))
  on('http.fetch', (_: unknown, e: { url: string }) => {
    const u = new URL(e.url)
    if (u.port === '47821') return { deny: 'ECONNREFUSED: Unable to connect. Is the computer able to access the url?' }
    if (u.pathname === '/api/state') return { value: { status: 200, ok: true, headers: {}, text: JSON.stringify({ systems: [{ id: 'fresh', url: 'https://dev.example.local', client: '100' }], status: {} }) } }
    if (u.pathname === '/api/projects') return { value: { status: 200, ok: true, headers: {}, text: '[]' } }
    return { value: { status: 200, ok: true, headers: {}, text: '{}' } }
  })
  on('command.register', () => ({ value: { command: 'sap-panel' } }))
  on('ui.open', () => ({ value: { isPlaced: true } }))
  on('ui.status', () => ({ value: undefined }))
  on('session.start', (_: unknown, e: { cwd: string }) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: PROJECT, surface: 'desktop', isInteractive: true })
  await $.command.run({ command: 'sap-panel', args: '' } as never)
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  expect(await ui.find({ type: "Text", text: /^fresh$/ })).toBeTruthy()
  expect(await ui.find({ type: 'Text', text: /^Cannot read/ })).toBeFalsy()
  expect(manage).toBe(2)
  await ui.unmount()
})
