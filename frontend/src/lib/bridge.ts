// Single boundary between the React workbench and the Go AppService bindings.
import { Browser, Events } from "@wailsio/runtime";
import { AppService } from "../../bindings/github.com/abcdlsj/hark/cmd/desktop";
import type {
  AccountStatus,
  AccountUIPrefs,
  Api,
  Bootstrap,
  ImportHTTPOut,
  ListItem,
  Log,
  ParseOut,
  PendingDeviceFlow,
  RequestSnapshot,
  RunRequest,
  RunView,
  SaveOut,
  StreamEvent,
  StreamStartOut,
  UpdateHandoffPayload,
  UpdateStatus,
  VarItem,
} from "./types";

export const api = {
  bootstrap: () => AppService.Bootstrap() as Promise<Bootstrap>,
  reload: () => AppService.Reload() as Promise<Bootstrap>,
  list: (prefix = "") => AppService.ListAPIs(prefix) as Promise<ListItem[]>,
  get: (id: string) => AppService.GetAPI(id) as Promise<Api>,
  save: (doc: Api, autoVar = true) => AppService.SaveAPI(doc as never, autoVar) as Promise<SaveOut>,
  remove: (id: string) => AppService.DeleteAPI(id),
  run: (req: RunRequest) => AppService.Run(req as never) as Promise<RunView>,
  cancel: () => AppService.CancelRun(),
  exportCurl: (doc: Api, resolve: boolean) => AppService.ExportCurlFor(doc as never, resolve),
  parseCurl: (cmd: string) => AppService.ParseCurl(cmd) as Promise<ParseOut>,
  importHttp: (content: string, module = "imported") =>
    AppService.ImportHTTP(content, module) as Promise<ImportHTTPOut>,
  exportHttp: (prefix = "") => AppService.ExportHTTP(prefix),
  startStream: (req: RunRequest) => AppService.StartStream(req as never) as Promise<StreamStartOut>,
  sendStreamMessage: (sessionId: string, payload: string) =>
    AppService.SendStreamMessage(sessionId, payload),
  stopStream: (sessionId = "") => AppService.StopStream(sessionId),
  setEnv: (name: string) => AppService.SetEnv(name),
  vars: (env = "") => AppService.Vars(env) as Promise<VarItem[]>,
  setVar: (scope: string, key: string, value: string, secret: boolean) =>
    AppService.SetVar(scope, key, value, secret),
  history: (limit = 40) => AppService.History(limit) as Promise<Log[]>,
  log: (id: number) => AppService.GetLog(id) as Promise<Log>,
  revealLog: (id: number) => AppService.RevealLogRequest(id) as Promise<RequestSnapshot>,
  rerunLog: (id: number, env = "") => AppService.RerunLog(id, env) as Promise<RunView>,
  saveLogAsApi: (logId: number, apiId: string, name = "", autoVar = true) =>
    AppService.SaveLogAsAPI(logId, apiId, name, autoVar) as Promise<SaveOut>,
  exportLogCurl: (id: number, reveal = false) => AppService.ExportLogCurl(id, reveal),
  prune: (keep: number) => AppService.PruneHistory(keep),
  guide: () => AppService.Guide(),
  useWorkspace: (path: string) => AppService.UseWorkspace(path) as Promise<Bootstrap>,
  pickWorkspace: () => AppService.PickWorkspace() as Promise<Bootstrap>,
  recents: () => AppService.RecentWorkspaces(),
  updateStatus: () => AppService.UpdateStatus() as Promise<UpdateStatus>,
  checkForUpdates: () => AppService.CheckForUpdates() as Promise<UpdateStatus>,
  applyUpdate: () => AppService.ApplyUpdate() as Promise<UpdateStatus>,
  commitUpdateRestart: (appState: Record<string, unknown>) =>
    AppService.CommitUpdateRestart(appState),
  takeUpdateHandoff: () =>
    AppService.TakeUpdateHandoff() as Promise<UpdateHandoffPayload | null>,
  accountStatus: () => AppService.AccountStatus() as Promise<AccountStatus>,
  accountConnect: (serverUrl: string) => AppService.AccountConnect(serverUrl) as Promise<AccountStatus>,
  accountDisconnect: () => AppService.AccountDisconnect() as Promise<AccountStatus>,
  accountStartBrowserSignIn: () => AppService.AccountStartBrowserSignIn() as Promise<string>,
  accountStartDeviceSignIn: () =>
    AppService.AccountStartDeviceSignIn() as Promise<PendingDeviceFlow | null>,
  accountCancelAuth: () => AppService.AccountCancelAuth(),
  accountLoginWithRecoveryKey: (email: string, recoveryKey: string) =>
    AppService.AccountLoginWithRecoveryKey(email, recoveryKey) as Promise<AccountStatus>,
  accountUnlockVault: (recoveryKey: string) =>
    AppService.AccountUnlockVault(recoveryKey) as Promise<AccountStatus>,
  accountSignOut: () => AppService.AccountSignOut() as Promise<AccountStatus>,
  accountRefreshStatus: () => AppService.AccountRefreshStatus() as Promise<AccountStatus>,
  accountSetSyncPaused: (paused: boolean) =>
    AppService.AccountSetSyncPaused(paused) as Promise<AccountStatus>,
  accountSetIncludeSecrets: (include: boolean) =>
    AppService.AccountSetIncludeSecrets(include) as Promise<AccountStatus>,
  accountSyncNow: () => AppService.AccountSyncNow() as Promise<AccountStatus>,
  loadUIPrefs: () => AppService.LoadUIPrefs() as Promise<AccountUIPrefs>,
  syncUIPrefs: (prefs: AccountUIPrefs) => AppService.SyncUIPrefs(prefs as never),
  openExternalUrl: (url: string) => Browser.OpenURL(url),
};

export type EventName =
  | "api:saved"
  | "api:deleted"
  | "run:completed"
  | "env:changed"
  | "workspace:changed";

const subscribed = new Set<string>();

export const onEvent = (name: EventName, cb: (data: Record<string, unknown>) => void): void => {
  if (subscribed.has(name)) return;
  subscribed.add(name);
  Events.On(name, (event: { data: unknown }) => {
    const data = Array.isArray(event.data) ? event.data[0] : event.data;
    cb((data ?? {}) as Record<string, unknown>);
  });
};

export const onUpdateStatus = (cb: (status: UpdateStatus) => void): (() => void) => {
  return Events.On("update:status", (event: { data: unknown }) => {
    const data = Array.isArray(event.data) ? event.data[0] : event.data;
    if (data && typeof data === "object") {
      cb(data as UpdateStatus);
    }
  });
};

export const onStreamEvent = (cb: (evt: StreamEvent) => void): (() => void) => {
  return Events.On("stream:event", (event: { data: unknown }) => {
    const data = Array.isArray(event.data) ? event.data[0] : event.data;
    if (data && typeof data === "object") {
      cb(data as StreamEvent);
    }
  });
};

export const onAccountStatus = (cb: (status: AccountStatus) => void): (() => void) => {
  return Events.On("account:status", (event: { data: unknown }) => {
    const data = Array.isArray(event.data) ? event.data[0] : event.data;
    if (data && typeof data === "object") {
      cb(data as AccountStatus);
    }
  });
};

export const onAccountUIPrefs = (cb: (prefs: AccountUIPrefs) => void): (() => void) => {
  return Events.On("account:uiprefs", (event: { data: unknown }) => {
    const data = Array.isArray(event.data) ? event.data[0] : event.data;
    if (data && typeof data === "object") {
      cb(data as AccountUIPrefs);
    }
  });
};
