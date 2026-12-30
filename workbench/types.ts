import type { Ref } from 'vue'

export type Status = '等待中' | '超时' | '已停止' | '进行中' | '待确认' | '已完成' | '失败' | '已归档'
export type OpenerInfo = { key: string; label: string }
export type ServicePhase = 'stopped' | 'starting' | 'running' | 'restarting' | 'failed'
export type ServiceHealthStatus = 'unknown' | 'healthy' | 'unhealthy'
export type ServiceInfo = {
  readySeconds?: number; restartCount?: number; portConflict?: number; conflictPID?: number
  phase?: ServicePhase | string
  healthStatus?: ServiceHealthStatus | string
  healthDetail?: string
  healthAt?: number
  restartAt?: number
  lastErrorLine?: string
  conflictName?: string
  conflictTaskID?: string
  pid: number
  status: string
  seconds: number
  ports: number[] | null
  cpu: number
  memory: number
  error: string
}
export type ServiceTask = {
  DependsOn?: string[]; HealthURL?: string; AutoRestart?: boolean; MaxRestarts?: number
  Dir?: string
  Command?: string
  ReadyTimeoutSec?: number
  ErrorCount?: number
  ID: string
  Name: string
  Service: boolean
  Favorite: boolean
  HasLog?: boolean
  HasError?: boolean
  Info: ServiceInfo
}
export type DesktopProjectMeta = {
  Group?: string
  LastUsed?: number
  Dir?: string
  Opener?: string
  RuntimeSummary?: string
}
export type ShellSlotMeta = {
  Slot: number
  Shell: string
  Running: boolean
  LastCmd?: string
  WorktreeDir?: string
}
export type DesktopSnapshot = {
  Revision?: number
  Shells?: ShellOption[]; ShellKind?: string; Projects?: Record<string, DesktopProjectMeta>
  ShellSlots?: ShellSlotMeta[]
  Health?: string
  Pinned?: boolean
  Dark?: boolean
  WorktreeDir?: string
  Console?: string
  Slot?: number
  Output?: string
  ShellRunning?: boolean
  ShellSeq?: number
  ShellTruncated?: boolean
  Tasks: Record<string, ServiceTask[]>
  Watch: string
  Watch2?: string
  Log: string | null
  Log2?: string | null
  LogSeq?: number
  LogSeq2?: number
  LogTruncated?: boolean
  LogTruncated2?: boolean
  Error: string
}
export type LogStreamKind = 'stdout' | 'stderr' | 'system'
export type LogLevelKind = 'info' | 'warn' | 'error'
export type LogEntry = {
  id: number
  atMs: number
  stream: LogStreamKind
  level: LogLevelKind
  raw: string
  taskId?: string
  projectId?: string
  taskName?: string
  continuation?: boolean
}
export type LogSnapshotEvent = {
  entries: LogEntry[]
  truncated?: boolean
  lastId: number
}
export type LogAppendEvent = {
  entries: LogEntry[]
  lastId: number
}
export type LogResetEvent = {
  taskId: string
}
export type DockPlacement = 'auto' | 'bottom' | 'right'
export type DockMode = 'log' | 'terminal' | 'split-term'
export type LogTab = {
  id: string
  projectId?: string
  label: string
}
export type LogTabItem = LogTab & {
  projectName: string
  running: boolean
  failed: boolean
  phase: string
  errorCount: number
  ports: number[]
}
export type ServiceAction = { op: string; project: string; task: string; group?: string }
export type DesktopExtra = {
  Text?: string
  Opener?: string
  Slot?: number
  Group?: string
  SkipDeps?: boolean
  ForceLog?: boolean
}
export type ProjectEnvFile = {
  name: string
  path?: string
  content?: string
  entries?: { key: string; value: string; secret?: boolean }[]
}
export type ProjectSort = 'manual' | 'recent' | 'name' | 'running'
export type ServiceOverviewExtras = {
  projectMeta: Ref<DesktopSnapshot['Projects']>
  projectSort: Ref<ProjectSort>
  projectGitStatuses: Ref<Record<string, GitRemoteStatus>>
  pendingTasks: Ref<Set<string>>
  taskPendingOp: Ref<Record<string, string>>
  isTaskPending: (taskID: string, projectID?: string) => boolean
  isProjectPending: (projectID: string) => boolean
  isGroupPending: (group: string) => boolean
  isGlobalPending: Ref<boolean>
  focusedProjectID: Ref<string>
  reorderProjects: (ids: string[]) => Promise<boolean>
  openServiceLog: (projectID: string, taskID: string, opts?: { focus?: boolean; split?: boolean }) => void
  openAllLogs: () => void
  refreshBranches: (force?: boolean) => Promise<void>
}
export type Project = { ID: string; Name: string; Group?: string; LastUsed?: number; FixedContext?: string; DefaultModels?: Record<string, string>; DefaultEfforts?: Record<string, string> }
export type Model = {
  ContextWindow?: number; ContextSize?: number
  InputModalities?: string[]
  ServiceTiers?: { ID: string }[]
  AdditionalSpeedTiers?: string[]
  Model: string
  DefaultReasoningEffort?: string
  IsDefault?: boolean
  SupportedReasoningEfforts: { ReasoningEffort: string }[]
}
export type ActivityFile = { Path:string; Kind:'add'|'delete'|'update'|'move'; Patch:string; Added:number; Deleted:number; Limited?:boolean }
export type Activity = { ID:string; Kind:'read'|'image'|'edit'|'command'|'tool'|'search'|'approval'|'stage'|'reply'|'commentary'; Title:string; Status:'running'|'done'|'failed'|'waiting'; Detail:string; StartedAt:number; Millis:number; Files?:ActivityFile[] }
export type AgentTask = { Step:string; Status:'pending'|'inProgress'|'completed'|'skipped'|'failed' }
export type Verification = { Status:'passed'|'failed'|'unverified'; Command?:string; ExitCode?:number; Hint?:string }
export type Upload={Name:string; Text?:string; ID?:string; Size?:number; Source?:number}
export type Message = { UploadedFiles?:Upload[]; AttachedFiles?:string[]; At?:number; Millis?:number; LocalMillis?:number; Verification?:Verification; Tasks?:AgentTask[]; Activities?:Activity[]; ImageIDs?:string[]; Subtasks?:number[]; Context?: boolean; Unfinished?:boolean; Maintenance?: boolean; Steer?:boolean; BeforeReply?:string; HadTasks?:boolean; Fallback?:string; Role?:string; Done?:boolean; Label: string; Body: string; User: boolean }
// 优先使用结构化标记，旧消息兼容带文件名和清理标记的引导标签。
export function isSteer(m?:Message) {
  return !!m?.User && (m.Steer === true || m.Label==='你 · 引导' || m.Label?.startsWith('你 · 引导 · ') || m.Label?.startsWith('你 · 引导（图片已清理）'))
}
export type Stat = {
  Agent: string
  Model: string
  Stage: string
  At: number
  Millis: number
  FirstTextMillis?: number
  OutputMillis?: number
  StreamTokens?: number
  USD: number | null
  Failed: boolean
  Project: string
  Session: number
  ContextSize: number
  ContextUsed: number
  ContextParts?: {System:number; Chat:number; Tools:number; Attachments:number; BuiltinTools?:number; OrvixTools?:number; OtherMCP?:number}
  Tokens: null | {
    inputTokens: number
    outputTokens: number
    cachedInputTokens: number
    reasoningOutputTokens: number
    totalTokens: number
  }
}
export type Quota = { Agent: string; Name: string; Remaining: number; Reset: number; WindowMins?: number }
export type QuotaProviderStatus = { Checking?: boolean; UpdatedAt?: number; Error?: string }
export type Change = { Blocked?: string; Path: string; Kind: string; Added: number; Removed: number; Counted: boolean; Binary: boolean; Undone: boolean }
export type GitHistoryCommit = {
  ID:string; Short:string; Parents:string[]|null; Refs:string; Author:string; Date:string; Subject:string
}

export type Review = ReviewRound & {
  ForkPath?: string; ForkBranch?: string
  Git?: {Branch:string; Clean:boolean; Branches:string[]; Recent:GitHistoryCommit[]|null; Stamp:string; Version?:string; CanCommit:boolean}
  Skipped?: number
  Before?: string | null
  After?: string | null
  Project: string
  Session: number
  Mode: string
  Files: Change[] | null
  Path: string
  Token: string
  Busy: boolean
  Message: string
  Patch: string
  At: number
}
export type Relay={Effort?:string;FallbackID?:string;Rotate?:boolean;KeyCount?:number;ExtraKeys?:string[];ID:string;Name:string;Model:string;Base:string;Protocol:string}
export type NativeChild = { ID:string; Role:string; Model?:string; Status?:string; Unavailable:boolean; Steps?:{At:string; Title:string; Detail:string}[] }
export type Session = {
  ClaudeChildren?: NativeChild[]
  Suggestion?: string
  Verification?: Verification
  RelayID?:string
  AwaitingInput?:boolean
  Interaction?: {Agent?:string; TurnPermission:boolean; FileChange?:{Files:ActivityFile[]|null; Total:number}; Questions: {ID:string; Header:string; Question:string; IsOther:boolean; Multi?:boolean; Options:{Label:string; Description:string}[]|null}[]|null}
  CallMillis?: number
  InstanceTokens?: Record<string,number>; Profile?:string; ClaudeProfile?:string; Started?:number; LastActivityAt?:number; Diagnosis?:string; FailedAgent?:string
  Pinned?: boolean; LastMessageAt?: number
  TreeIssue?: string; TreeWaiting?: boolean; TreeApplied?: boolean
  Finish?: {At:number;Millis:number;Checking:boolean}; TreeApplying?: boolean
  Automation?: {Mode:'auto'|'read'; Fast:boolean; Isolated:boolean}
  DevelopmentMode?: string; Parallel?: {Auto?:boolean;Path:string;Branch:string;Base:string;Start:string}
  WorktreeDir?: string; Compactions?: { Window?:number; At: number; Before: number; After: number; Saved: number }[]
  Activities?: Activity[]
  Tasks?: AgentTask[]
  Follows?: FollowItem[] | null
  ForkOf?: number
  AgyChild?: string
  ParentID?: number
  SubTask?: string
  ActiveSubtasks?: number[]
  PlanID?: string
  Steps?: { Text: string; Done: boolean }[]
  ClaudeEffort?: string
  AgyEffort?: string
  AgyProfile?: string
  Native?: boolean
  ReviewCount?: number
  HasReview?: boolean
  Second: string
  ClaudeModel: string
  AgyModel: string
  Today?: {Start:number; Calls:number; Known:number; Tokens:number; HasUSD:boolean; USD:number}
  Stats?: Stat[]
  Detached?: boolean
  ID: number
  Project: string
  Title: string
  Status: Status
  Lead: string
  Helper: string
  Model: string
  Effort: string
  Write: boolean
  SendID: number
  CanSteer?: boolean
  SharedFile?: string
  SteerID?: number
  SteerError?: string
  ApprovalID: string
  Actual: string
  Progress: string
  Partial: string
  PartialBefore?: number
  Approval: string
  Messages: Message[] | null
  HistoryKey?: string
  HistoryCount?: number
}
// 已保存 CLI 会话在发送前的待生效原位切换目标，发送前可无损撤销且不被 SSE 快照覆盖。
export type PendingSwitch = {
  lead: 'Codex' | 'Claude Code' | 'Antigravity'
  profile?: string
  claudeProfile?: string
  agyProfile?: string
}
// 记录原位切换前的草稿模型与权限状态，取消或切回原账号时原样恢复。
export type SwitchDraftBackup = {
  model: string
  effort: string
  claude: string
  ce: string
  agy: string
  ae: string
  write: boolean
  readOnly?: boolean
  review?: boolean
  acceptEdits?: boolean
  fullFor?: string
  fast?: boolean
}
export type Draft = {
  readOnly?: boolean
  acceptEdits?:boolean
  review?: boolean
  fullFor?: string
  plan?: boolean
  pendingSwitch?: PendingSwitch
  switchBackup?: SwitchDraftBackup
  selectedCollaborators?: string[]
  dismissedCollaborators?: string[]
  ce: string
  ae: string
  images: string[]
  uploadStatus?:string
  files: (string | Upload)[]
  image?: string
  fast?: boolean
  loading?: boolean
  claude: string
  agy: string
  text: string
  model: string
  effort: string
  write: boolean
}
export type Profile = {
  ConfigHome?:string
  Claude?:boolean
  Name:string; Home:string; Label:string; Color:string; Role:string; Model:string; Effort:string
  Disabled:boolean; Limit:number; Timeout:number
}
// 账号便携模板与原生对话框返回结构，与后端 agent_transfer.go 保持一致。
export type ProfileTemplate = {
  Version: number
  Provider: string
  Label: string
  Color: string
  Model: string
  Effort: string
  Role: string
  Limit: number
  Timeout: number
}
export type DialogResult = {
  Kind: string
  Folder: string
  Error: string
  Template?: ProfileTemplate | null
  Canceled: boolean
}
export type Health = {
  QuotaUpdatedAt?: number
  Plan?: string; CheckedAt?: number; Windows?: { Label: string; Remaining: number; ResetsAt: number; WindowMins?: number }[]
  Login: string; Quota: string; Checking: boolean; Authenticating?: boolean; Checked: string
  AuthMode?: 'chatgpt' | 'apikey' | 'custom' | ''
  Provider?: string
  ServiceHost?: string
  BaseURL?: string
  DefaultModel?: string
  DefaultEffort?: string
  DefaultFast?: boolean
  EnvBinding?: string
  EnvKeySaved?: boolean
  Managed?: boolean
}
// Codex API Key / 第三方 Responses 中转站提交参数（仅临时进内存，绝不落盘到快照）。
export type CodexProviderInput = {
  ConfirmedHTTP?: string
  EnvBinding?: string
  Independent?: boolean
  ResourceHome?: string
  Profile?: string
  Label?: string
  Color?: string
  BaseURL?: string
  ProviderName?: string
  Key?: string
  Model?: string
  Effort?: string
}

export type AgyAccountDetails = Partial<NonNullable<Packet['AgyCatalog']>> & { Limits?:Quota[]; Loading:boolean; ModelError:string; QuotaError:string }
export type AgyAccount={Details?:AgyAccountDetails;ID:string;Label:string;Model:string;Effort:string;SignedIn?:boolean;Default?:boolean;PickerHidden?:boolean;Checking?:boolean;CheckError?:string}
export type SecretRequest = { ID:string; Mode:'https'|'file'; Reason:string; URL:string; Method:string; Auth:string; Body:string }
export type Packet = {
  SecretHosts?:Record<string,string>
  SecretRequests?:Record<number,SecretRequest>
  SecretNames?:string[]; SecretError?:string; SecretSeq?:number
  AgyAccounts?:AgyAccount[];AgyCurrent?:string;AgyProfileError?:string
 RelayModels?:string[]; Relays?:Relay[]; RelaySeq?:number;RelayNotice?:string;RelayError?:string;RelayBusy?:boolean
 InstanceReady?:boolean; Catalogs?:Record<string,{Models:Model[]|null; Error:string}>
 Configs?:Profile[]; Health?:Record<string,Health>; CLIDefaults?:Record<string,{Model?:string; Effort?:string; Fast?:boolean}>; Running?:Record<string,number>
 Changed?:number; ChangeError?:string; ProfileError?:string; ClaudeError?:string
 CodexProviderBusy?:boolean; CodexProviderSeq?:number; CodexProviderNotice?:string; CodexProviderModels?:string[]
  DailyBuckets?: DailyBucket[] | null
  WeekTokens?: number[]
  TotalTokens?: number
  CLIUpdate?:boolean;CLIBusy?:string; CLIMessage?:string; CLIAgent?:string; CLISeq?:number; CLICanceled?:boolean
  Diagnostics?: CLIDiagnostic[] | null
  Diagnosing?: boolean
  Dark?: boolean
  Openers?: OpenerInfo[]
  HasFork?: boolean
  MissingCLI?: string[]
  MentionFiles?: string[]
  MentionDirs?: string[]
  MentionProject?: string
  MentionQuery?: string
  Review?: Review | null
  Stars?: string[]
  AgyPreview?: boolean
  AgyCatalog?: {Models: string[]; Efforts: Record<string, string[] | null>; DefaultModel?: string; DefaultEffort?: string; Image: boolean; Auto: boolean; AcceptEdits?:boolean}
  AgyError?: string; AgyChecking?: boolean; AgyNeedsLogin?: boolean
  Limits?: Quota[]
  ProfileLimits?: Record<string,Quota[]>
  QuotaStatus?: Record<string,QuotaProviderStatus>
  Rows?: Stat[]
  Checking?: boolean
  Limit?: number
  TreeFailed?: number
  TreeSetup?: { ID:number; Seq:number; Stage:string }
  ProcessedSend: number
  FailedFollow?: number
  State: { LogDraft?: string; Projects: Project[]; Select: string }
  Selected: number
  Chats: Session[]
  Models: Model[] | null
  Notice: string
  ModelError: string
}

// 项目设置完整数据结构（仅按需从后端加载，不随常规广播传输）。
export type RuntimeInstall = { home: string; version: string }
export type RuntimeCatalog = {
  java: RuntimeInstall[]
  node: RuntimeInstall[]
  systemJava: RuntimeInstall
  systemNode: RuntimeInstall
}
export type RuntimePlan = {
  javaProject: boolean
  nodeProject: boolean
  java: RuntimeInstall
  javaSource: string
  javaSpec: string
  node: RuntimeInstall
  nodeSource: string
  nodeSpec: string
}
export type ProjectTaskEdit = {
  dependsOn?: string[]; healthURL?: string; autoRestart?: boolean; maxRestarts?: number
  dir?: string
  env?: string
  readyTimeoutSec?: number
  id: string
  name: string
  command: string
  service: boolean
  followTree: boolean
  favorite: boolean
  isScript?: boolean
}
export type ProjectDetail = {
  group?: string; fixedContext?: string; defaultModels?: Record<string, string>; defaultEfforts?: Record<string, string>
  id: string
  name: string
  dir: string
  env: string
  opener: string
  runtime: { java: string; node: string; manager: string }
  favorites?: Record<string, boolean>
  scripts?: Record<string, { id: string; name: string; command: string; service: boolean; followTree?: boolean }>
  tasks: ProjectTaskEdit[]
}
export type ProjectSettingsPayload = {
  rules?: ProjectRuleFile[]
  project: ProjectDetail
  hasRunning: boolean
  runningTasks?: Record<string, boolean>
  openers: OpenerInfo[]
  runtimes: RuntimeCatalog
  plan: RuntimePlan
}
export type EnvRow = { key: string; value: string; secret: boolean; revealed: boolean }
export const contextIcons = {
  wrap: 'M2 3h12M2 7h9a3 3 0 0 1 0 6H7m2-2-2 2 2 2M2 11h2',
  clock: 'M14 8a6 6 0 1 1-12 0 6 6 0 1 1 12 0M8 4v4l3 2',
  start: 'M4 2.5 13 8 4 13.5Z',
  restart: 'M2 2v4h4M2.5 6A5.8 5.8 0 1 1 2.6 10',
  folder: 'M1.5 4a1 1 0 0 1 1-1H6l1.6 2h5.9a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1Z',
  copy: 'M5.5 5.5H14V14H5.5ZM10.5 3V2H2v8.5h1',
  editor: 'm4.5 4.5-3 3.5 3 3.5m7-7 3 3.5-3 3.5M9.5 2 6.5 14',
  hide: 'm2 2 12 12M4 5Q2 6 1 8q4 6 10 4M6.5 4Q12 3 15 8l-2 2M6 6a2.8 2.8 0 0 0 4 4',
  settings: 'M2 5h3m4 0h5M2 11h6m4 0h2M9 5a2 2 0 1 1-4 0 2 2 0 1 1 4 0Zm3 6a2 2 0 1 1-4 0 2 2 0 1 1 4 0Z',
  stop: 'M3 3h10v10H3Z',
  terminal: 'M2 4l4 4-4 4m6 0h6',
  git: 'M4 5v6m0-2c5 0 8 0 8-4M2 3a2 2 0 1 0 4 0 2 2 0 1 0-4 0M2 13a2 2 0 1 0 4 0 2 2 0 1 0-4 0M10 3a2 2 0 1 0 4 0 2 2 0 1 0-4 0',
  open: 'M9 2h5v5m0-5L7 9M6 3H2v11h11v-4',
  check: 'M2 8l4 4 8-8',
  split: 'M1.5 3h13v10h-13ZM8 3v10',
  trash: 'M2 4h12M6 4V2h4v2M4 4l1 10h6l1-10M7 7v4m2-4v4',
  edit: 'M2 14l1-4L11 2l3 3-8 8ZM9 4l3 3',
  archive: 'M2 2h12v3H2ZM3 5v9h10V5M6 8h4',
  undo: 'M2 7l4-4M2 7l4 4M2 7h8a4 4 0 0 1 0 8',
  close: 'M3 3l10 10M3 13L13 3',
  link: 'M7 5l2-2a3 3 0 0 1 4 4l-2 2M5 7L3 9a3 3 0 0 0 4 4l2-2M6 10l4-4',
  download: 'M8 2v8M4 6l4 4 4-4M2 11v3h12v-3',
  search: 'M11 6.5a4.5 4.5 0 1 1-9 0 4.5 4.5 0 1 1 9 0Zm-1 3.5 4 4',
  plus: 'M8 2v12M2 8h12',
  move: 'M2 8h12M9 3l5 5-5 5',
  cut: 'M5 5l9 9M5 11l9-9M6 4a2 2 0 1 1-4 0 2 2 0 1 1 4 0M6 12a2 2 0 1 1-4 0 2 2 0 1 1 4 0',
  paste: 'M5 3H3v11h10V3h-2M6 1.5h4v3H6ZM6 8h4m-4 3h3',
  select: 'M2 5V2h3m6 0h3v3m0 6v3h-3m-6 0H2v-3M5 5h6v6H5Z',
  lock: 'M3 7h10v7H3ZM5 7V5a3 3 0 0 1 6 0v2M8 10v1',
  grid: 'M2 2h5v5H2ZM9 2h5v5H9ZM2 9h5v5H2ZM9 9h5v5H9Z',
  flag: 'M3 15V2h10l-2 3 2 3H3',
  filter: 'M1 2h14l-5.5 6v5l-3 1V8Z',
  chat: 'M2 2h12v10H7l-4 2v-2H2Z',
  compress: 'M2 6h4V2M2 2l4 4m8 4h-4v4m4 0-4-4',
} as const

export type ContextMenuItem =
  | { divider: true }
  | {
      divider?: false
      label: string
      icon?: keyof typeof contextIcons
      shortcut?: string
      danger?: boolean
      disabled?: boolean
      checked?: boolean
      run: () => void
    }
export type ContextMenuState = {
  open: boolean
  x: number
  y: number
  title: string
  items: ContextMenuItem[]
}

export type WorkbenchCmd = {
  SnapshotOwners?:number[]
  SecretName?:string
  SecretLabel?:string
  AllowSecretFile?:boolean
  SecretResponse?:boolean
  SaveSecret?:boolean
  BindSecret?:boolean
  Force?: boolean
  AgyAccount?:Partial<AgyAccount>
 Relay?:Partial<Relay>&{Key?:string;ExtraKeys?:string[]}
  CodexProvider?:CodexProviderInput
  Answers?:string[]
 Config?:Profile
  FollowID?: number
  QueuedID?: number
  NextPermission?: string
  Action: string
  Desktop?: {
    Op: string
    Project?: string
    Task?: string
    Group?: string
    SkipDeps?: boolean
    ForceLog?: boolean
    Watch?: string
    Watch2?: string
    LogSeq?: number
    LogSeq2?: number
    Shell?: string
    ShellSeq?: number
    Line?: string
    WorktreeDir?: string
    Console?: string
    Slot?: number
    Text?: string
    Opener?: string
  }
  Index?: number
  ForkID?: number
  PlanID?: string
  ID: number
  KeepSelection?: boolean
  AllowSwitch?: boolean
  Text?: string
  Request?: object
  ApprovalID?: string
  Resolution?: {Stamp:string; Results:Record<string,string[]>}
  SendID?: number
  IDs?: number[]
  Review?: ReviewRound & { Paths?: string[]; Project: string; Mode: string; Path: string; Token: string; Op?:string; Stamp?:string; Subject?:string; FileOnly?:boolean; Detail?:string }
}

export type BrowserTab = {
  public?: boolean
  id: string
  url: string
  title: string
  loading: boolean
  canGoBack: boolean
  canGoForward: boolean
}

export type BrowserConsoleEntry = {
  level: string
  text: string
  url?: string
  line?: number
  at: number
}

export type BrowserNetworkEntry = {
  id?: string
  method: string
  url: string
  status: number
  statusText?: string
  mimeType?: string
  durationMs?: number
  errorText?: string
  failed: boolean
  at: number
}

export type BrowserPickedElement = {
  chatId?: number
  url: string
  tag: string
  selector: string
  role?: string
  text?: string
  html?: string
  x: number
  y: number
  width: number
  height: number
  cancelled?: boolean
}

export type BrowserState = {
  chatId?: number
  open: boolean
  tabs: BrowserTab[]
  activeTabId: string
  agentBusy: boolean
  agentLabel?: string
  pickerActive: boolean
  consoleErrors: number
  networkErrors: number
}

export type HostNotice = {
  title?: string
  message: string
  action?: string
}

declare global {
  interface Window {
    pauseDesktop(): void
    resumeDesktop(): void
    receiveDesktop(s: DesktopSnapshot, fromSSE?: boolean, gen?: number): void
    receiveBrowserState?: (s: BrowserState) => void
    receiveBrowserPicked?: (el: BrowserPickedElement) => void
    receiveHostNotice?: (notice: HostNotice) => void
    receiveScreenshot?: (png:string, fresh:boolean) => Promise<void>
    receiveWindowState?: (maximized: boolean) => void
    receiveWindowActive?: (active: boolean) => void
    __orvixShell?: boolean
    chrome?: { webview?: { postMessage(msg: string): void } }
    workbenchCommand(cmd: WorkbenchCmd): Promise<void>
    receiveWorkspace(packet: Packet): void
    receiveDelta(id: number, text: string): void
  }
}


export type FollowItem = {
  Helper?:string; Second?:string; FastTier?:string
  AttachedFiles?: string[]
  UploadedFiles?: Upload[]
  ImageIDs?: string[]
  ID: number; Prompt: string; Plan: boolean; Paused: boolean; Full?: boolean
  Mode?: string
  Model: string; Effort: string; ClaudeModel: string; AgyModel: string; ClaudeEffort: string; AgyEffort: string
}
export type DailyBucket = {
  Date: string; Project: string; Agent: string; Model: string
  Calls: number; Known: number; Input: number; Output: number; Cache: number; Thinking: number
  Total: number; USD: number; Costs: number; Millis: number; Failed: number; CompactSaved: number
}
export type CLIDiagnostic = {
  Agent: string; Binary: string; Installed: boolean; Path: string; Version: string
  Compatible: boolean; LoginStatus: 'unknown' | 'ready' | 'unauthenticated'
  ServiceHost?: string; AccountHint: string; CheckedAt: number; Error: string; Advice: string
}
export interface ChatActions {
  visible(id: string): Session[]
  select(s: Session): void
  create(id: string): void
  newSession(id: string): void
  canCompact(s: Session): boolean
  compact(s: Session): void
  closeDraft(s: Session): void
  forkAt(index: number): Promise<void>
  togglePalette(): void
  openGit(): void
  openCheckpoint(s: Session): void
  openSecrets(): void
  rememberPreference?(project:string,text:string): void
  sideSelection?(): (()=>void) | undefined
  resetSession(): void
  relink(id: string): void
}

type ReviewRound = { CompareID?: string; RoundID?: string; Checkpoints?: { ID: string; At: number; Files: number; Undone: number }[] }
export type CustomPrompt = { id: string; name: string; content: string }
export type FavCommand = { id: string; label: string; command: string; project: string }
export type ProjectRuleFile = { name: string; path: string; size: number; nativeCLI: string[] }
export type ShellOption = { Key: string; Label: string; Available: boolean; Path: string }
export type ProjectFileEntry = { Name: string; Path: string; IsDir: boolean; Size: number; GitStatus?: string }
export type FilePreview = { Path: string; Content: string; Lines: number; Size: number; Truncated: boolean }
export type GitWorktree = { Path: string; Branch: string; Head: string; Bare: boolean; Detached: boolean; Locked: boolean; IsMain: boolean }
export type GitRemoteStatus = { Merging?:boolean; Branch: string; Upstream: string; Ahead: number; Behind: number; Dirty: number; Staged: number; Conflicts: string[] | null; IsRepo: boolean }
export type PRCheck = { Name: string; State: string; Conclusion: string; URL: string }
export type PRInfo = { GHAvailable: boolean; Number: number; Title: string; URL: string; State: string; Draft: boolean; ChecksSummary: string; Checks: PRCheck[] | null; Error: string }
export type GlobalSettings = {
  general: { autostart: boolean; trayResident: boolean; closeBehavior: string; startView: string; defaultOpener: string }
  appearance: { theme: string; fontSize: string; fontSans: string; fontMono: string; density: string }
  workbench: { projectSort?: ProjectSort; hiddenProjectIDs?: string[]; sidebarOpen: boolean; sidebarWidth: number; dockOpen: boolean; dockHeight: number; fileDrawerOpen: boolean; windowW: number; windowH: number; windowX: number; windowY: number; rememberLayout: boolean }
  agent: { modelOrder?:Record<string,string[]>; modelEfforts?:Record<string,string>; modelFast?:Record<string,boolean>; permissions?:Record<string,string>
    cliPaths?:Record<string,string>; defaultLead: string; defaultModels: Record<string, string>; defaultEfforts: Record<string, string>; defaultFast?: string; sendKey?: string; defaultWrite: boolean; defaultFull: boolean; steerByDefault: boolean; promptSuggestions?: boolean; uiReview: boolean; parallelLimit: number; globalInstructions: string; customPrompts: CustomPrompt[]; recentModels: Record<string, string[]> }
  context: { warn70: number; warn85: number; warn95: number; autoCompactHint: boolean; detectRuleFiles: boolean }
  usage: { defaultRange: string; dailyTokenWarn: number; monthlyUSDWarn: number; quotaLowPercent: number }
  git: { developmentMode:string; branchPrefix: string; commitTemplate: string; worktreeDir: string }
  terminal: { defaultShell: string; fontSize: number; historyLimit: number; persistHistory: boolean; favoriteCommands: FavCommand[] }
  notifications: { onApproval: boolean; onComplete: boolean; onFailure: boolean; flashTaskbar: boolean; soundEnabled: boolean }
  shortcuts: { enabled: boolean; bindings: Record<string, string> }
  privacy: { maxSessions: number; historyRetentionDays: number }
  advanced: { pollIntervalMs: number; diagnosticLevel: string }
}

// 图片、上传文本和项目文件共用同一条消息的附件数量额度。
export const maxAttachments = 100

// 内部对话归属标识，与后端保持一致，不加入项目列表。
export const standaloneChat = ':chat'

export function quoteID(file:Draft['files'][number]){
  if(typeof file==="string")return 0
  if(file.Source)return file.Source
  if(!file.Text?.startsWith('[引用对话 · '))return 0
  return Number(/^会话-(\d+)\.txt$/.exec(file.Name)?.[1]||0)
}
