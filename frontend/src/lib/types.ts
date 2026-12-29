// Wire types mirroring the Go models bound by Wails. Field names stay
// snake_case so they match the serialized Go structs directly.

export interface KV {
  key: string;
  value: string;
  enabled?: boolean | null;
}

export interface Body {
  type: string;
  content: string;
}

export interface Auth {
  type: string;
  token?: string;
  username?: string;
  password?: string;
}

export interface Meta {
  updated_by?: string;
  updated_at?: string;
}

export type Protocol = "http" | "sse" | "ws" | "grpc";

export interface Api {
  id: string;
  name: string;
  protocol?: Protocol | "";
  method: string;
  url: string;
  headers?: KV[];
  query?: KV[];
  body: Body;
  auth: Auth;
  /** cURL --resolve entries: host:port:addr[,addr] */
  resolve?: string[];
  meta: Meta;
}

export interface ListItem {
  id: string;
  name: string;
  protocol?: Protocol | "";
  method: string;
  url: string;
  last_status: number;
  updated_by: string;
  updated_at: string;
}

export interface StreamEvent {
  session_id: string;
  seq: number;
  kind: "connected" | "event" | "recv" | "sent" | "closed" | "error";
  event_type?: string;
  event_id?: string;
  data: string;
  size: number;
  elapsed_ms: number;
  timestamp: string;
}

export interface ImportHTTPOut {
  imported: string[];
}

export interface StreamStartOut {
  session_id: string;
  protocol: Protocol;
}

export interface VarItem {
  key: string;
  value: string;
  scope: string;
  secret: boolean;
}

export interface Timings {
  dns_ms: number;
  tcp_ms: number;
  tls_ms: number;
  ttfb_ms: number;
  download_ms: number;
}

export interface FieldChange {
  key?: string;
  kind: "added" | "removed" | "changed";
  from?: string;
  to?: string;
}

export interface RequestDiff {
  method?: FieldChange;
  host?: FieldChange;
  path?: FieldChange;
  query?: FieldChange[];
  headers?: FieldChange[];
  body?: FieldChange;
  auth?: FieldChange;
}

export interface RequestSnapshot {
  method: string;
  url: string;
  query?: KV[];
  headers?: KV[];
  body: Body;
  auth: Auth;
  insecure?: boolean;
}

export interface RunView {
  log_id: number;
  api_id: string;
  derived_from?: string;
  request_diff?: RequestDiff;
  has_secrets?: boolean;
  method: string;
  url: string;
  env: string;
  actor: string;
  status: number;
  status_text: string;
  duration_ms: number;
  size: number;
  timings: Timings;
  request_headers?: Record<string, string[]>;
  response_headers?: Record<string, string[]>;
  body: string;
  truncated: boolean;
  error?: string;
  started_at: string;
}

export interface Log {
  id: number;
  ts: string;
  actor: string;
  env: string;
  api_id: string;
  derived_from?: string;
  request_diff?: RequestDiff;
  request_snapshot?: RequestSnapshot;
  has_secrets?: boolean;
  method: string;
  url: string;
  status: number;
  duration_ms: number;
  size: number;
  timings: Timings;
  request_headers?: Record<string, string[]>;
  response_headers?: Record<string, string[]>;
  response_preview?: string;
  error?: string;
}

export interface Bootstrap {
  workspace: string;
  root: string;
  env: string;
  environments: string[];
  apis: ListItem[];
  vars: VarItem[];
  history: Log[];
  guide: string;
  platform: string;
}

export interface ParseOut {
  api: Api;
  warnings?: string[];
  replaced?: string[];
  new_token?: string;
}

export interface SaveOut {
  id: string;
  replaced?: string[];
  new_token?: string;
}

export interface RunRequest {
  api: Api;
  env?: string;
  actor?: string;
}

export const emptyApi = (id = ""): Api => ({
  id,
  name: "",
  method: "GET",
  url: "",
  headers: [],
  query: [],
  body: { type: "none", content: "" },
  auth: { type: "none" },
  meta: {},
});

export const isEnabled = (kv: KV): boolean => kv.enabled !== false;

export type UpdateState =
  | "idle"
  | "checking"
  | "available"
  | "downloading"
  | "verifying"
  | "ready_to_restart"
  | "flushing"
  | "installing"
  | "error";

export interface UpdateStatus {
  current: string;
  latest?: string;
  available: boolean;
  state: UpdateState;
  progress: number;
  can_apply: boolean;
  release_url?: string;
  notes?: string;
  error?: string;
}

export interface UpdateHandoffPayload {
  schema_version: number;
  from_version: string;
  to_version: string;
  created_at_ms: number;
  ttl_ms: number;
  app_state: Record<string, unknown>;
}

export interface AccountUserInfo {
  id: string;
  email: string;
  displayName: string;
  plan?: string;
  isOwner?: boolean;
}

export interface AccountSessionInfo {
  id: string;
  appId: string;
  deviceId: string;
  deviceName: string;
  platform: string;
  appVersion?: string;
  createdAt?: number;
  lastSeenAt: number;
  isCurrent?: boolean;
}

export interface PendingDeviceFlow {
  userCode: string;
  verificationUri: string;
  qrSvg?: string;
  expiresAt: number;
  expiresIn: number;
  interval: number;
}

export interface AccountStatus {
  configured: boolean;
  serverUrl: string;
  signedIn: boolean;
  vaultUnlocked: boolean;
  syncing: boolean;
  syncPaused: boolean;
  includeSecrets: boolean;
  deviceId: string;
  deviceName: string;
  user?: AccountUserInfo | null;
  session?: AccountSessionInfo | null;
  sessions?: AccountSessionInfo[];
  lastSyncedAt?: number;
  lastRevision?: number;
  lastError?: string;
  authError?: string;
  pendingDevice?: PendingDeviceFlow | null;
}

export interface AccountUIPrefs {
  theme?: "light" | "dark";
  layout?: "split" | "stack";
  splitRatio?: number;
  stackRatio?: number;
  responseWrap?: boolean;
  sidebarOpen?: boolean;
}
