export type SystemRow = {
  id: string
  name: string
  kind: string
  client: string
  hasADT: boolean
  gui: string
  disabled: boolean
  readOnly: boolean
  test: string // "ok", "bad" or "" when never tested
  testText: string
}

export type ProposalRow = { id: string; hash: string; title: string; what: string; problem: string }

export type PanelData = {
  url: string // the management page, with its key
  project: string // folder of the project, "" when the folder is not on the page's list
  projectName: string
  cwd: string
  systems: SystemRow[]
  proposals: ProposalRow[]
  usage: string // one line on token use, "" when none
  message: string // the last action's outcome or an error
  busy: string // what is running now, "" when idle
  updated: string
}

declare module 'claude-code' {
  interface PluginState {
    'sap-connect': { data: Shaped<PanelData> }
  }
}
