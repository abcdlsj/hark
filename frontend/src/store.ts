import { create } from "zustand";
import { api, onAccountStatus, onAccountUIPrefs, onEvent, onStreamEvent } from "./lib/bridge";
import { emptyApi } from "./lib/types";
import type {
  AccountStatus,
  AccountUIPrefs,
  Api,
  Bootstrap,
  ListItem,
  Log,
  Protocol,
  RequestSnapshot,
  RunView,
  StreamEvent,
  VarItem,
} from "./lib/types";

export type SidebarTab = "endpoints" | "activity";
export type ComposerTab = "params" | "headers" | "body" | "auth";
export type InspectorTab = "pretty" | "raw" | "headers" | "timing";
export type ToastTone = "neutral" | "success" | "warn" | "error";

export interface ToastItem {
  id: number;
  text: string;
  tone: ToastTone;
  action?: { label: string; run: () => void };
}

const stored = <T,>(key: string, fallback: T): T => {
  try {
    const raw = localStorage.getItem(`hark.v2:${key}`);
    return raw ? (JSON.parse(raw) as T) : fallback;
  } catch {
    return fallback;
  }
};

const persist = (key: string, value: unknown): void => {
  try {
    localStorage.setItem(`hark.v2:${key}`, JSON.stringify(value));
  } catch {
    /* storage may be unavailable in restricted webviews */
  }
};

interface State {
  booted: boolean;
  bootError: string | null;
  platform: string;
  workspace: string;
  root: string;
  env: string;
  environments: string[];
  vars: VarItem[];
  apis: ListItem[];
  history: Log[];
  lastSyncedAt: number;

  editor: Api | null;
  selectedId: string | null;
  dirty: boolean;
  savePopoverOpen: boolean;

  run: RunView | null;
  // runCache keeps the last response per API so switching away and back shows
  // it again instead of an empty inspector. Keyed by view.api_id.
  runCache: Record<string, RunView>;
  running: boolean;
  runStartedAt: number | null;
  saving: boolean;
  savingVar: boolean;
  importingCurl: boolean;
  switchingEnv: boolean;
  loadingApiId: string | null;
  loadingSnapshotId: number | null;
  snapshot: Log | null;
  revealedSnapshotReq: RequestSnapshot | null;
  revealingSnapshot: boolean;
  savingSnapshot: boolean;
  agentIds: string[];

  sidebarOpen: boolean;
  sidebarTab: SidebarTab;
  sidebarQuery: string;
  layout: "split" | "stack";
  splitRatio: number;
  stackRatio: number;
  responseWrap: boolean;
  theme: "light" | "dark";
  composerTab: ComposerTab;
  inspectorTab: InspectorTab;

  paletteOpen: boolean;
  envMenuOpen: boolean;
  varsOpen: boolean;
  varFocus: string | null;
  curlModalOpen: boolean;
  curlExportOpen: boolean;
  httpModalOpen: boolean;
  settingsOpen: boolean;
  confirmDeleteId: string | null;
  toast: ToastItem | null;

  streamSessionId: string | null;
  streamProtocol: Protocol | null;
  streamActive: boolean;
  streamEvents: StreamEvent[];

  accountStatus: AccountStatus;
  accountBusy: boolean;

  boot: () => Promise<void>;
  reloadWorkspace: () => Promise<void>;
  applyBootstrap: (b: Bootstrap) => void;
  selectApi: (id: string) => Promise<void>;
  closeEditor: () => void;
  newDraft: () => void;
  duplicateApi: (id: string) => Promise<void>;
  patchEditor: (fn: (doc: Api) => Api) => void;
  saveEditor: (overrideId?: string, overrideName?: string) => Promise<boolean>;
  deleteApi: (id: string) => Promise<void>;
  sendRequest: () => Promise<void>;
  cancelRequest: () => Promise<void>;
  switchEnv: (name: string) => Promise<void>;
  refreshVars: () => Promise<void>;
  openVars: (focusKey?: string) => void;
  saveVar: (scope: string, key: string, value: string, secret: boolean) => Promise<void>;
  openSnapshot: (logId: number) => Promise<void>;
  closeSnapshot: () => void;
  revealSnapshotSecrets: () => Promise<void>;
  hideSnapshotSecrets: () => void;
  applySnapshotToEditor: (logOverride?: Log) => void;
  rerunSnapshot: (logId?: number) => Promise<void>;
  saveSnapshotAsApi: (logId: number, apiId: string, name?: string) => Promise<boolean>;
  copyLogCurl: (logId: number, reveal?: boolean) => Promise<void>;
  markSeen: (id: string) => void;
  copyCurl: (resolve: boolean, id?: string) => Promise<void>;
  importCurl: (raw: string) => Promise<boolean>;
  importHttpCollection: (raw: string, module?: string) => Promise<number>;
  exportHttpCollection: (prefix?: string) => Promise<string>;
  startStream: () => Promise<void>;
  sendStreamMessage: (payload: string) => Promise<boolean>;
  stopStream: () => Promise<void>;
  clearStreamEvents: () => void;
  switchWorkspace: (path?: string) => Promise<void>;
  pruneHistory: (keep?: number) => Promise<void>;
  copyGuide: () => Promise<void>;
  toggleTheme: () => void;
  applyRemoteUIPrefs: (prefs: AccountUIPrefs) => void;
  refreshAccountStatus: (remote?: boolean) => Promise<void>;
  connectAccountServer: (serverUrl: string) => Promise<boolean>;
  disconnectAccountServer: () => Promise<void>;
  startAccountBrowserSignIn: () => Promise<void>;
  startAccountDeviceSignIn: () => Promise<void>;
  cancelAccountAuth: () => Promise<void>;
  loginAccountWithRecoveryKey: (email: string, recoveryKey: string) => Promise<boolean>;
  unlockAccountVault: (recoveryKey: string) => Promise<boolean>;
  signOutAccount: () => Promise<void>;
  setAccountSyncPaused: (paused: boolean) => Promise<void>;
  setAccountIncludeSecrets: (include: boolean) => Promise<void>;
  syncAccountNow: () => Promise<void>;
  set: (patch: Partial<State>) => void;
  notify: (text: string, tone?: ToastTone, action?: ToastItem["action"]) => void;
  dismissToast: () => void;
}

let toastSeq = 1;
let selectSeq = 0;
let runSeq = 0;
// While StartStream is in flight the new session id is unknown: the old
// session's "closed" would otherwise stop the button, and the new session's
// early events (e.g. a fast "error") would be dropped. Buffer and replay them.
let streamStarting = false;
let streamStartSeq = 0;
let pendingStreamEvents: StreamEvent[] = [];
let stopRequestedWhileStarting = false;
const RUN_CACHE_LIMIT = 8;

/** Remember the newest response for an API, dropping the oldest bodies. */
const cacheRun = (cache: Record<string, RunView>, view: RunView): Record<string, RunView> => {
  const key = view.api_id || "_adhoc";
  const next: Record<string, RunView> = {};
  for (const [k, v] of Object.entries(cache)) if (k !== key) next[k] = v;
  next[key] = view;
  const keys = Object.keys(next);
  while (keys.length > RUN_CACHE_LIMIT) delete next[keys.shift()!];
  return next;
};
let historySyncTimer: number | null = null;
let ratioPersistTimer: number | null = null;
let uiPrefsSyncTimer: number | null = null;
let suppressUIPrefsSync = false;

const emptyAccountStatus: AccountStatus = {
  configured: false,
  serverUrl: "",
  signedIn: false,
  vaultUnlocked: false,
  syncing: false,
  syncPaused: false,
  includeSecrets: false,
  deviceId: "",
  deviceName: "",
};

const snapshotUIPrefs = (state: Pick<State, "theme" | "layout" | "splitRatio" | "stackRatio" | "responseWrap" | "sidebarOpen">): AccountUIPrefs => ({
  theme: state.theme,
  layout: state.layout,
  splitRatio: state.splitRatio,
  stackRatio: state.stackRatio,
  responseWrap: state.responseWrap,
  sidebarOpen: state.sidebarOpen,
});

const scheduleUIPrefsSync = (prefs: AccountUIPrefs) => {
  if (suppressUIPrefsSync) return;
  if (uiPrefsSyncTimer !== null) window.clearTimeout(uiPrefsSyncTimer);
  uiPrefsSyncTimer = window.setTimeout(() => {
    uiPrefsSyncTimer = null;
    void api.syncUIPrefs(prefs);
  }, 300);
};

export const resolveEditorProtocol = (doc?: Pick<Api, "protocol" | "url"> | null): Protocol => {
  const p = doc?.protocol;
  if (p === "sse" || p === "ws" || p === "grpc") return p;
  const u = (doc?.url ?? "").trim().toLowerCase();
  if (u.startsWith("ws://") || u.startsWith("wss://")) return "ws";
  if (u.startsWith("grpc://") || u.startsWith("grpcs://")) return "grpc";
  return "http";
};

const apiFromLog = (log: Log, reqOverride?: RequestSnapshot): Api => {
  const snap = reqOverride ?? log.request_snapshot;
  const draft = emptyApi(log.api_id && log.api_id !== "_adhoc" ? log.api_id : "");
  draft.name =
    log.api_id && log.api_id !== "_adhoc"
      ? log.api_id
      : log.derived_from
        ? `${log.derived_from} (run #${log.id})`
        : `Adhoc #${log.id}`;
  if (snap) {
    draft.method = snap.method || log.method || "GET";
    draft.url = snap.url || log.url || "";
    draft.query = (snap.query ?? []).map((kv) => ({ ...kv }));
    draft.headers = (snap.headers ?? []).map((kv) => ({ ...kv }));
    draft.body = snap.body ? { ...snap.body } : { type: "none", content: "" };
    draft.auth = snap.auth ? { ...snap.auth } : { type: "none" };
    return draft;
  }
  draft.method = log.method || "GET";
  draft.url = log.url || "";
  if (log.request_headers) {
    draft.headers = Object.entries(log.request_headers).flatMap(([key, vals]) =>
      vals.map((value) => ({ key, value, enabled: true })),
    );
  }
  return draft;
};

const scheduleRatioPersist = (key: string, value: number) => {
  if (ratioPersistTimer !== null) window.clearTimeout(ratioPersistTimer);
  ratioPersistTimer = window.setTimeout(() => {
    ratioPersistTimer = null;
    persist(key, value);
  }, 180);
};

export const useStore = create<State>((set, get) => ({
  booted: false,
  bootError: null,
  platform: "darwin",
  workspace: "",
  root: "",
  env: "",
  environments: [],
  vars: [],
  apis: [],
  history: [],
  lastSyncedAt: Date.now(),

  editor: null,
  selectedId: null,
  dirty: false,
  savePopoverOpen: false,

  run: null,
  runCache: {},
  running: false,
  runStartedAt: null,
  saving: false,
  savingVar: false,
  importingCurl: false,
  switchingEnv: false,
  loadingApiId: null,
  loadingSnapshotId: null,
  snapshot: null,
  revealedSnapshotReq: null,
  revealingSnapshot: false,
  savingSnapshot: false,
  agentIds: [],

  sidebarOpen: stored("sidebar", true),
  sidebarTab: "endpoints",
  sidebarQuery: "",
  layout: stored<"split" | "stack">("layout", "split"),
  splitRatio: stored<number>("split", 0.5),
  stackRatio: stored<number>("stack", 0.48),
  responseWrap: stored<boolean>("responseWrap", false),
  theme: stored<"light" | "dark">("theme", "light"),
  composerTab: "params",
  inspectorTab: "pretty",

  paletteOpen: false,
  envMenuOpen: false,
  varsOpen: false,
  varFocus: null,
  curlModalOpen: false,
  curlExportOpen: false,
  httpModalOpen: false,
  settingsOpen: false,
  confirmDeleteId: null,
  toast: null,

  streamSessionId: null,
  streamProtocol: null,
  streamActive: false,
  streamEvents: [],

  accountStatus: emptyAccountStatus,
  accountBusy: false,

  boot: async () => {
    try {
      const [b, accStatus, savedPrefs] = await Promise.all([
        api.bootstrap(),
        api.accountStatus().catch(() => emptyAccountStatus),
        api.loadUIPrefs().catch(() => ({} as AccountUIPrefs)),
      ]);
      get().applyBootstrap(b);
      if (savedPrefs && Object.keys(savedPrefs).length > 0) {
        get().applyRemoteUIPrefs(savedPrefs);
      }
      set({
        booted: true,
        bootError: null,
        lastSyncedAt: Date.now(),
        accountStatus: accStatus ?? emptyAccountStatus,
      });

      onEvent("api:saved", (data) => {
        const actor = String(data.actor ?? "");
        const changed = data.api as Api | undefined;
        void api.list().then((apis) => {
          const unseen = new Set(get().agentIds);
          if (actor === "agent" && changed?.id && changed.id !== get().selectedId) {
            unseen.add(changed.id);
          }
          set({ apis, agentIds: [...unseen], lastSyncedAt: Date.now() });
        });
      });

      onEvent("api:deleted", () => {
        void api.list().then((apis) => set({ apis, lastSyncedAt: Date.now() }));
      });

      onEvent("run:completed", () => {
        if (historySyncTimer !== null) window.clearTimeout(historySyncTimer);
        historySyncTimer = window.setTimeout(() => {
          historySyncTimer = null;
          void Promise.all([api.history(40), api.list()]).then(([history, apis]) => {
            set({ history, apis, lastSyncedAt: Date.now() });
          });
        }, 60);
      });

      onEvent("env:changed", () => {
        void get().refreshVars();
      });

      onStreamEvent((evt) => {
        if (streamStarting) {
          pendingStreamEvents.push(evt);
          return;
        }
        const cur = get();
        if (cur.streamSessionId && evt.session_id !== cur.streamSessionId) return;
        const nextEvents = [...cur.streamEvents, evt].slice(-500);
        const ended = evt.kind === "closed" || evt.kind === "error";
        set({
          streamEvents: nextEvents,
          streamActive: ended ? false : cur.streamActive,
        });
      });

      onEvent("workspace:changed", () => {
        void get().reloadWorkspace();
      });

      onAccountStatus((st) => {
        set({ accountStatus: st });
      });

      onAccountUIPrefs((prefs) => {
        get().applyRemoteUIPrefs(prefs);
      });
    } catch (err) {
      set({ bootError: String(err), booted: true });
    }
  },

  reloadWorkspace: async () => {
    try {
      const b = await api.reload();
      get().applyBootstrap(b);
      set({ bootError: null, lastSyncedAt: Date.now() });
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  applyBootstrap: (b) => {
    const current = get();
    const stillExists = (b.apis ?? []).some((a) => a.id === current.selectedId);
    set({
      platform: b.platform || current.platform,
      workspace: b.workspace,
      root: b.root,
      env: b.env,
      environments: b.environments ?? [],
      vars: b.vars ?? [],
      apis: b.apis ?? [],
      history: b.history ?? [],
      agentIds: current.agentIds.filter((id) => (b.apis ?? []).some((a) => a.id === id)),
      editor: stillExists || !current.editor ? current.editor : null,
      selectedId: stillExists ? current.selectedId : null,
      run: stillExists ? current.run : null,
      dirty: stillExists ? current.dirty : false,
      lastSyncedAt: Date.now(),
    });
  },

  selectApi: async (id) => {
    if (id === get().selectedId && get().editor) {
      get().markSeen(id);
      return;
    }
    const seq = ++selectSeq;
    runSeq++;
    set({ loadingApiId: id });
    try {
      const doc = await api.get(id);
      if (seq !== selectSeq) return;
      set({
        editor: doc,
        selectedId: id,
        dirty: false,
        savePopoverOpen: false,
        run: get().runCache[id] ?? null,
        snapshot: null,
        loadingApiId: null,
        composerTab: (doc.query?.length ?? 0) > 0 ? "params" : doc.body?.type && doc.body.type !== "none" ? "body" : "params",
      });
      get().markSeen(id);
    } catch (err) {
      if (seq !== selectSeq) return;
      set({ loadingApiId: null });
      get().notify(String(err), "error");
    }
  },

  closeEditor: () => {
    selectSeq++;
    runSeq++;
    set({
      editor: null,
      selectedId: null,
      dirty: false,
      savePopoverOpen: false,
      run: null,
      snapshot: null,
    });
  },

  newDraft: () => {
    selectSeq++;
    runSeq++;
    set({
      editor: emptyApi(""),
      selectedId: null,
      dirty: true,
      savePopoverOpen: false,
      run: null,
      snapshot: null,
      composerTab: "params",
    });
  },

  duplicateApi: async (id) => {
    try {
      const doc = await api.get(id);
      set({
        editor: {
          ...doc,
          id: `${doc.id}-copy`,
          name: doc.name ? `${doc.name} (Copy)` : `${doc.id} (Copy)`,
          meta: {},
        },
        selectedId: null,
        dirty: true,
        savePopoverOpen: true,
        run: null,
        snapshot: null,
      });
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  patchEditor: (fn) => {
    const current = get().editor;
    if (!current) return;
    set({ editor: fn(current), dirty: true });
  },

  saveEditor: async (overrideId, overrideName) => {
    const current = get().editor;
    if (!current || get().saving) return false;

    const id = (overrideId ?? current.id).trim();
    const name = overrideName !== undefined ? overrideName : current.name;

    if (!id) {
      set({ savePopoverOpen: true });
      return false;
    }

    set({ saving: true });
    try {
      const toSave: Api = { ...current, id, name: name.trim() || id };
      const out = await api.save(toSave, true);
      const [doc, apis, vars] = await Promise.all([api.get(out.id), api.list(), api.vars("")]);
      set({
        editor: doc,
        selectedId: out.id,
        dirty: false,
        saving: false,
        savePopoverOpen: false,
        apis,
        vars,
        lastSyncedAt: Date.now(),
      });
      get().markSeen(out.id);

      if (out.new_token) {
        get().notify("Plaintext bearer token detected", "warn", {
          label: "Store in keychain",
          run: () => {
            void get()
              .saveVar("global", "api_key", out.new_token!, true)
              .then(() => get().notify("Secret saved in OS keychain", "success"));
          },
        });
      } else if (out.replaced?.length) {
        get().notify(`Saved ${out.id} · parameterized ${out.replaced.map((k) => `{{${k}}}`).join(", ")}`, "success");
      } else {
        get().notify(`Saved ${out.id}`, "success");
      }
      return true;
    } catch (err) {
      set({ saving: false });
      get().notify(String(err), "error");
      return false;
    }
  },

  deleteApi: async (id) => {
    try {
      await api.remove(id);
      const apis = await api.list();
      const isCurrent = get().selectedId === id;
      const runCache = { ...get().runCache };
      delete runCache[id];
      set({
        apis,
        runCache,
        editor: isCurrent ? null : get().editor,
        selectedId: isCurrent ? null : get().selectedId,
        dirty: isCurrent ? false : get().dirty,
        lastSyncedAt: Date.now(),
      });
      get().notify(`Deleted ${id}`, "neutral");
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  sendRequest: async () => {
    const editor = get().editor;
    if (!editor) return;
    const proto = resolveEditorProtocol(editor);
    if (proto !== "http") {
      if (get().streamActive) {
        await get().stopStream();
      } else {
        await get().startStream();
      }
      return;
    }
    if (get().running) return;
    const seq = ++runSeq;
    set({ running: true, runStartedAt: Date.now(), snapshot: null });
    try {
      const view = await api.run({ api: editor, env: get().env, actor: "human" });
      // A newer request owns the spinner now; leave it running.
      if (seq !== runSeq) return;
      set({
        run: view,
        runCache: cacheRun(get().runCache, view),
        running: false,
        runStartedAt: null,
        inspectorTab: "pretty",
        lastSyncedAt: Date.now(),
      });
    } catch (err) {
      const text = String(err);
      if (seq !== runSeq) return;
      set({ running: false, runStartedAt: null });
      if (!text.toLowerCase().includes("cancel")) {
        get().notify(text, "error");
      }
    }
  },

  cancelRequest: async () => {
    if (get().streamActive) {
      await get().stopStream();
      return;
    }
    await api.cancel();
    set({ running: false, runStartedAt: null });
  },

  startStream: async () => {
    const editor = get().editor;
    if (!editor) return;
    const proto = resolveEditorProtocol(editor);
    const startSeq = ++streamStartSeq;
    streamStarting = true;
    stopRequestedWhileStarting = false;
    pendingStreamEvents = [];
    set({
      streamEvents: [],
      streamProtocol: proto === "http" ? "sse" : proto,
      streamActive: true,
      streamSessionId: null,
      snapshot: null,
    });
    try {
      const out = await api.startStream({ api: { ...editor, protocol: proto }, env: get().env, actor: "human" });
      if (startSeq !== streamStartSeq) return;
      if (stopRequestedWhileStarting) {
        // Stop was pressed before the id arrived: close the session we just got.
        set({ streamSessionId: out.session_id, streamProtocol: out.protocol, streamActive: false });
        await api.stopStream(out.session_id).catch(() => {});
        return;
      }
      const early = pendingStreamEvents.filter((evt) => evt.session_id === out.session_id);
      const ended = early.some((evt) => evt.kind === "closed" || evt.kind === "error");
      set({
        streamSessionId: out.session_id,
        streamProtocol: out.protocol,
        streamEvents: early.slice(-500),
        streamActive: !ended,
      });
    } catch (err) {
      if (startSeq !== streamStartSeq) return;
      set({ streamActive: false });
      get().notify(String(err), "error");
    } finally {
      if (startSeq === streamStartSeq) {
        streamStarting = false;
        pendingStreamEvents = [];
      }
    }
  },

  sendStreamMessage: async (payload) => {
    const sid = get().streamSessionId;
    if (!sid || !get().streamActive) return false;
    try {
      await api.sendStreamMessage(sid, payload);
      return true;
    } catch (err) {
      get().notify(String(err), "error");
      return false;
    }
  },

  stopStream: async () => {
    if (streamStarting) {
      stopRequestedWhileStarting = true;
      set({ streamActive: false });
      return;
    }
    const sid = get().streamSessionId ?? "";
    await api.stopStream(sid);
    set({ streamActive: false });
  },

  clearStreamEvents: () => set({ streamEvents: [] }),

  importHttpCollection: async (raw, module = "imported") => {
    try {
      const out = await api.importHttp(raw, module);
      const apis = await api.list();
      set({ apis, lastSyncedAt: Date.now() });
      const count = out.imported?.length ?? 0;
      get().notify(`Imported ${count} request${count === 1 ? "" : "s"} from .http`, "success");
      if (out.imported?.[0]) {
        void get().selectApi(out.imported[0]);
      }
      return count;
    } catch (err) {
      get().notify(String(err), "error");
      return 0;
    }
  },

  exportHttpCollection: async (prefix = "") => {
    return api.exportHttp(prefix);
  },

  switchEnv: async (name) => {
    set({ switchingEnv: true });
    try {
      await api.setEnv(name);
      const [b, vars] = await Promise.all([api.reload(), api.vars("")]);
      set({
        env: b.env,
        environments: b.environments ?? [],
        vars,
        switchingEnv: false,
        lastSyncedAt: Date.now(),
      });
      get().notify(`Switched environment to ${b.env || name}`, "neutral");
    } catch (err) {
      set({ switchingEnv: false });
      get().notify(String(err), "error");
    }
  },

  refreshVars: async () => {
    try {
      const [b, vars] = await Promise.all([api.reload(), api.vars("")]);
      set({
        env: b.env,
        environments: b.environments ?? [],
        vars,
        apis: b.apis ?? [],
        lastSyncedAt: Date.now(),
      });
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  openVars: (focusKey) => set({ varsOpen: true, varFocus: focusKey ?? null }),

  saveVar: async (scope, key, value, secret) => {
    set({ savingVar: true });
    try {
      await api.setVar(scope, key, value, secret);
      const vars = await api.vars("");
      set({ vars, savingVar: false, lastSyncedAt: Date.now() });
      get().notify(`Saved variable ${key}`, "success");
    } catch (err) {
      set({ savingVar: false });
      get().notify(String(err), "error");
    }
  },

  openSnapshot: async (logId) => {
    const seq = ++selectSeq;
    set({ loadingSnapshotId: logId });
    try {
      const log = await api.log(logId);
      if (seq !== selectSeq) return;
      const { editor: currentEditor, dirty } = get();
      if (!currentEditor || !dirty) {
        const draft = apiFromLog(log);
        const isSaved =
          log.api_id &&
          log.api_id !== "_adhoc" &&
          !log.derived_from &&
          get().apis.some((a) => a.id === log.api_id);
        set({
          editor: draft,
          selectedId: isSaved ? log.api_id : null,
          dirty: false,
          snapshot: log,
          revealedSnapshotReq: null,
          run: null,
          loadingSnapshotId: null,
        });
        if (isSaved) get().markSeen(log.api_id);
        return;
      }
      set({
        snapshot: log,
        revealedSnapshotReq: null,
        run: null,
        loadingSnapshotId: null,
      });
    } catch (err) {
      if (seq !== selectSeq) return;
      set({ loadingSnapshotId: null });
      get().notify(String(err), "error");
    }
  },

  closeSnapshot: () => set({ snapshot: null, revealedSnapshotReq: null }),

  revealSnapshotSecrets: async () => {
    const log = get().snapshot;
    if (!log) return;
    set({ revealingSnapshot: true });
    try {
      const req = await api.revealLog(log.id);
      if (get().snapshot?.id !== log.id) {
        set({ revealingSnapshot: false });
        return;
      }
      const nextEditor = get().dirty ? get().editor : apiFromLog(log, req);
      set({
        revealedSnapshotReq: req,
        revealingSnapshot: false,
        editor: nextEditor,
      });
      get().notify("Unmasked secrets for this snapshot", "warn");
    } catch (err) {
      set({ revealingSnapshot: false });
      get().notify(String(err), "error");
    }
  },

  hideSnapshotSecrets: () => {
    const log = get().snapshot;
    const nextEditor = log && !get().dirty ? apiFromLog(log) : get().editor;
    set({ revealedSnapshotReq: null, editor: nextEditor });
  },

  applySnapshotToEditor: (logOverride) => {
    const log = logOverride ?? get().snapshot;
    if (!log) return;
    const req = !logOverride && get().revealedSnapshotReq ? get().revealedSnapshotReq : undefined;
    const next = apiFromLog(log, req ?? undefined);
    set({
      editor: next,
      selectedId: null,
      dirty: true,
      snapshot: null,
      revealedSnapshotReq: null,
    });
    get().notify(`Loaded run #${log.id} into editor`, "success");
  },

  rerunSnapshot: async (logId) => {
    const id = logId ?? get().snapshot?.id;
    if (!id) return;
    const seq = ++runSeq;
    set({ running: true, runStartedAt: Date.now(), snapshot: null, revealedSnapshotReq: null });
    try {
      const view = await api.rerunLog(id, get().env);
      if (seq !== runSeq) return;
      const [history, apis] = await Promise.all([api.history(40), api.list("")]);
      set({
        run: view,
        runCache: cacheRun(get().runCache, view),
        running: false,
        runStartedAt: null,
        history,
        apis,
        lastSyncedAt: Date.now(),
      });
      get().notify(`Re-ran #${id} → #${view.log_id} (${view.status || "ERR"})`, view.error ? "error" : "success");
    } catch (err) {
      if (seq !== runSeq) return;
      set({ running: false, runStartedAt: null });
      get().notify(String(err), "error");
    }
  },

  saveSnapshotAsApi: async (logId, apiId, name) => {
    const cleanId = apiId.trim();
    if (!cleanId) {
      get().notify("API ID is required (e.g. users/me)", "warn");
      return false;
    }
    set({ savingSnapshot: true });
    try {
      const out = await api.saveLogAsApi(logId, cleanId, (name ?? "").trim(), true);
      const [apis, doc] = await Promise.all([api.list(""), api.get(out.id)]);
      set({
        apis,
        editor: doc,
        selectedId: doc.id,
        dirty: false,
        snapshot: null,
        revealedSnapshotReq: null,
        savingSnapshot: false,
        sidebarTab: "endpoints",
        lastSyncedAt: Date.now(),
      });
      if (out.new_token) {
        get().notify(`Saved ${out.id} (plaintext bearer token detected — consider using {{var}})`, "warn");
      } else {
        get().notify(`Saved run #${logId} as ${out.id}`, "success");
      }
      return true;
    } catch (err) {
      set({ savingSnapshot: false });
      get().notify(String(err), "error");
      return false;
    }
  },

  copyLogCurl: async (logId, reveal = false) => {
    try {
      const curl = await api.exportLogCurl(logId, reveal);
      await navigator.clipboard.writeText(curl);
      get().notify(
        reveal ? `Copied run #${logId} cURL (with secrets)` : `Copied run #${logId} cURL (masked)`,
        reveal ? "warn" : "success",
      );
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  markSeen: (id) => {
    const current = get().agentIds;
    if (!current.includes(id)) return;
    set({ agentIds: current.filter((x) => x !== id) });
  },

  copyCurl: async (resolve, id) => {
    try {
      const target = id ? await api.get(id) : get().editor;
      if (!target) return;
      const curl = await api.exportCurl(target, resolve);
      await navigator.clipboard.writeText(curl);
      get().notify(resolve ? "Copied cURL with resolved values" : "Copied cURL", "success");
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  importCurl: async (raw) => {
    set({ importingCurl: true });
    try {
      const parsed = await api.parseCurl(raw);
      const current = get().editor;
      const doc: Api = {
        ...parsed.api,
        id: current?.id ?? "",
        name: current?.name || parsed.api.name || "",
        meta: current?.meta ?? {},
      };
      set({
        editor: doc,
        dirty: true,
        snapshot: null,
        importingCurl: false,
        composerTab: doc.body?.type && doc.body.type !== "none" ? "body" : "params",
      });
      if (parsed.new_token) {
        get().notify("Imported cURL · plaintext token detected", "warn", {
          label: "Store in keychain",
          run: () => {
            void get()
              .saveVar("global", "api_key", parsed.new_token!, true)
              .then(() => get().notify("Secret stored in OS keychain", "success"));
          },
        });
      } else {
        get().notify("Imported cURL command", "success");
      }
      return true;
    } catch (err) {
      set({ importingCurl: false });
      get().notify(String(err), "error");
      return false;
    }
  },

  switchWorkspace: async (path) => {
    try {
      const b = path ? await api.useWorkspace(path) : await api.pickWorkspace();
      if (!b?.root) return;
      set({ editor: null, selectedId: null, dirty: false, run: null, runCache: {}, snapshot: null, savePopoverOpen: false });
      get().applyBootstrap(b);
      get().notify(`Opened workspace ${b.workspace}`, "success");
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  pruneHistory: async (keep = 500) => {
    try {
      await api.prune(keep);
      const history = await api.history(40);
      set({ history, lastSyncedAt: Date.now() });
      get().notify(`Trimmed history to latest ${keep} runs`, "neutral");
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  copyGuide: async () => {
    try {
      const text = await api.guide();
      await navigator.clipboard.writeText(text);
      get().notify("Copied agent CLI guide", "success");
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  toggleTheme: () => {
    const theme = get().theme === "dark" ? "light" : "dark";
    persist("theme", theme);
    set({ theme });
  },

  applyRemoteUIPrefs: (prefs) => {
    if (!prefs) return;
    suppressUIPrefsSync = true;
    try {
      const patch: Partial<State> = {};
      if (prefs.theme === "light" || prefs.theme === "dark") {
        patch.theme = prefs.theme;
        persist("theme", prefs.theme);
      }
      if (prefs.layout === "split" || prefs.layout === "stack") {
        patch.layout = prefs.layout;
        persist("layout", prefs.layout);
      }
      if (typeof prefs.splitRatio === "number" && prefs.splitRatio >= 0.25 && prefs.splitRatio <= 0.75) {
        patch.splitRatio = prefs.splitRatio;
        persist("split", prefs.splitRatio);
      }
      if (typeof prefs.stackRatio === "number" && prefs.stackRatio >= 0.25 && prefs.stackRatio <= 0.75) {
        patch.stackRatio = prefs.stackRatio;
        persist("stack", prefs.stackRatio);
      }
      if (typeof prefs.responseWrap === "boolean") {
        patch.responseWrap = prefs.responseWrap;
        persist("responseWrap", prefs.responseWrap);
      }
      if (typeof prefs.sidebarOpen === "boolean") {
        patch.sidebarOpen = prefs.sidebarOpen;
        persist("sidebar", prefs.sidebarOpen);
      }
      if (Object.keys(patch).length > 0) set(patch);
    } finally {
      window.setTimeout(() => {
        suppressUIPrefsSync = false;
      }, 0);
    }
  },

  refreshAccountStatus: async (remote = false) => {
    try {
      const st = remote ? await api.accountRefreshStatus() : await api.accountStatus();
      set({ accountStatus: st });
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  connectAccountServer: async (serverUrl) => {
    set({ accountBusy: true });
    try {
      const st = await api.accountConnect(serverUrl);
      set({ accountStatus: st, accountBusy: false });
      get().notify(`Connected to ${st.serverUrl}`, "success");
      return true;
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
      return false;
    }
  },

  disconnectAccountServer: async () => {
    set({ accountBusy: true });
    try {
      const st = await api.accountDisconnect();
      set({ accountStatus: st, accountBusy: false });
      get().notify("Disconnected from account server", "neutral");
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
    }
  },

  startAccountBrowserSignIn: async () => {
    set({ accountBusy: true });
    try {
      await api.accountStartBrowserSignIn();
      set({ accountBusy: false });
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
    }
  },

  startAccountDeviceSignIn: async () => {
    set({ accountBusy: true });
    try {
      await api.accountStartDeviceSignIn();
      set({ accountBusy: false });
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
    }
  },

  cancelAccountAuth: async () => {
    try {
      await api.accountCancelAuth();
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  loginAccountWithRecoveryKey: async (email, recoveryKey) => {
    set({ accountBusy: true });
    try {
      const st = await api.accountLoginWithRecoveryKey(email, recoveryKey);
      set({ accountStatus: st, accountBusy: false });
      get().notify("Signed in with recovery key", "success");
      return true;
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
      return false;
    }
  },

  unlockAccountVault: async (recoveryKey) => {
    set({ accountBusy: true });
    try {
      const st = await api.accountUnlockVault(recoveryKey);
      set({ accountStatus: st, accountBusy: false });
      get().notify("Vault unlocked", "success");
      return true;
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
      return false;
    }
  },

  signOutAccount: async () => {
    set({ accountBusy: true });
    try {
      const st = await api.accountSignOut();
      set({ accountStatus: st, accountBusy: false });
      get().notify("Signed out", "neutral");
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
    }
  },

  setAccountSyncPaused: async (paused) => {
    try {
      const st = await api.accountSetSyncPaused(paused);
      set({ accountStatus: st });
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  setAccountIncludeSecrets: async (include) => {
    try {
      const st = await api.accountSetIncludeSecrets(include);
      set({ accountStatus: st });
    } catch (err) {
      get().notify(String(err), "error");
    }
  },

  syncAccountNow: async () => {
    set({ accountBusy: true });
    try {
      const st = await api.accountSyncNow();
      set({ accountStatus: st, accountBusy: false });
      get().notify("Account synced", "success");
    } catch (err) {
      set({ accountBusy: false });
      get().notify(String(err), "error");
    }
  },

  set: (patch) => set(patch),

  notify: (text, tone = "neutral", action) => set({ toast: { id: toastSeq++, text, tone, action } }),

  dismissToast: () => set({ toast: null }),
}));

useStore.subscribe((state, prev) => {
  let prefChanged = false;
  if (state.theme !== prev.theme) prefChanged = true;
  if (state.sidebarOpen !== prev.sidebarOpen) {
    persist("sidebar", state.sidebarOpen);
    prefChanged = true;
  }
  if (state.layout !== prev.layout) {
    persist("layout", state.layout);
    prefChanged = true;
  }
  if (state.splitRatio !== prev.splitRatio) {
    scheduleRatioPersist("split", state.splitRatio);
    prefChanged = true;
  }
  if (state.stackRatio !== prev.stackRatio) {
    scheduleRatioPersist("stack", state.stackRatio);
    prefChanged = true;
  }
  if (state.responseWrap !== prev.responseWrap) {
    persist("responseWrap", state.responseWrap);
    prefChanged = true;
  }
  if (prefChanged && state.booted && !suppressUIPrefsSync) {
    scheduleUIPrefsSync(snapshotUIPrefs(state));
  }
});
