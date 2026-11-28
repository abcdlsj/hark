import { useEffect } from "react";
import { create } from "zustand";
import { api, onUpdateStatus } from "./bridge";
import type { Api, UpdateStatus } from "./types";
import { type ComposerTab, type InspectorTab, type SidebarTab, useStore } from "../store";

const SMART_AUTO_RESTART_WINDOW_MS = 8_000;
const RECENT_INPUT_GUARD_MS = 2_000;

const INITIAL_STATUS: UpdateStatus = {
  current: "",
  available: false,
  state: "idle",
  progress: 0,
  can_apply: false,
};

interface UpdateStoreState {
  status: UpdateStatus;
  flushing: boolean;
  setStatus: (status: UpdateStatus) => void;
  setFlushing: (flushing: boolean) => void;
}

export const useUpdateStore = create<UpdateStoreState>((set) => ({
  status: INITIAL_STATUS,
  flushing: false,
  setStatus: (status) => set({ status }),
  setFlushing: (flushing) => set({ flushing }),
}));

let clickedAt: number | null = null;
let lastInputAt = 0;
let committing = false;
let lastSurfacedError: string | undefined;
let handoffRestored = false;

function captureScrollPositions(): Record<string, number> {
  const scroll: Record<string, number> = {};
  document.querySelectorAll<HTMLElement>("[data-handoff-scroll]").forEach((el) => {
    const key = el.dataset.handoffScroll;
    if (key && el.scrollTop > 0) {
      scroll[key] = Math.round(el.scrollTop);
    }
  });
  return scroll;
}

function restoreScrollPositions(scroll: Record<string, unknown>) {
  requestAnimationFrame(() => {
    requestAnimationFrame(() => {
      for (const [key, val] of Object.entries(scroll)) {
        if (typeof val !== "number" || val <= 0) continue;
        const el = document.querySelector<HTMLElement>(`[data-handoff-scroll="${key}"]`);
        if (el) el.scrollTop = val;
      }
    });
  });
}

function getAutoRestartBlockers(): string[] {
  const st = useStore.getState();
  const reasons: string[] = [];
  if (st.running) {
    reasons.push("an HTTP request is in flight");
  }
  if (st.dirty) {
    reasons.push("there are unsaved request edits");
  }
  return reasons;
}

async function commitRestart(): Promise<void> {
  if (committing) return;
  committing = true;
  useUpdateStore.getState().setFlushing(true);

  try {
    const st = useStore.getState();
    // Flush named endpoint edits to disk before restarting so nothing is lost.
    if (st.dirty && st.editor && st.editor.id.trim() !== "") {
      const ok = await st.saveEditor();
      if (!ok) {
        committing = false;
        useUpdateStore.getState().setFlushing(false);
        st.notify("Update paused to protect unsaved edits", "warn");
        return;
      }
    }

    const fresh = useStore.getState();
    const appState: Record<string, unknown> = {
      workspace_root: fresh.root,
      selected_id: fresh.selectedId,
      sidebar_open: fresh.sidebarOpen,
      sidebar_tab: fresh.sidebarTab,
      sidebar_query: fresh.sidebarQuery,
      composer_tab: fresh.composerTab,
      inspector_tab: fresh.inspectorTab,
      layout: fresh.layout,
      split_ratio: fresh.splitRatio,
      stack_ratio: fresh.stackRatio,
      response_wrap: fresh.responseWrap,
      snapshot_id: fresh.snapshot?.id ?? null,
      scroll: captureScrollPositions(),
    };

    if (fresh.dirty && fresh.editor) {
      appState.draft_editor = fresh.editor;
      appState.draft_dirty = true;
    }

    await api.commitUpdateRestart(appState);
  } catch (err) {
    committing = false;
    useUpdateStore.getState().setFlushing(false);
    useStore.getState().notify(`Update paused to protect your session: ${String(err)}`, "error");
  }
}

function handleIncomingStatus(next: UpdateStatus): void {
  useUpdateStore.getState().setStatus(next);

  if (next.state === "error" && next.error && next.error !== lastSurfacedError) {
    lastSurfacedError = next.error;
    useStore.getState().notify(`Update failed: ${next.error}`, "error");
  } else if (next.state !== "error") {
    lastSurfacedError = undefined;
  }

  // Smart Restart Gate: auto-restart only if staging finished within 8s of the
  // user's click, no typing happened in the last 2s, no HTTP request is in
  // flight, and no unsaved edits exist; otherwise pause calmly at "↻ vX.Y.Z".
  if (next.state === "ready_to_restart" && !committing) {
    const withinWindow = clickedAt !== null && Date.now() - clickedAt <= SMART_AUTO_RESTART_WINDOW_MS;
    const recentlyTyped = Date.now() - lastInputAt < RECENT_INPUT_GUARD_MS;
    const blockers = getAutoRestartBlockers();

    if (withinWindow && !recentlyTyped && blockers.length === 0) {
      clickedAt = null;
      void commitRestart();
    }
  }
}

export async function triggerUpdate(): Promise<void> {
  const { status, flushing } = useUpdateStore.getState();
  if (
    flushing ||
    status.state === "downloading" ||
    status.state === "verifying" ||
    status.state === "installing"
  ) {
    return;
  }

  if (status.state === "ready_to_restart") {
    if (useStore.getState().running) {
      useStore.getState().notify("Waiting for active HTTP request to finish before restarting", "warn");
      return;
    }
    await commitRestart();
    return;
  }

  if (!status.available) return;

  if (!status.can_apply) {
    if (status.release_url) {
      void api.openExternalUrl(status.release_url).catch(() => {
        window.open(status.release_url, "_blank", "noopener,noreferrer");
      });
    }
    return;
  }

  clickedAt = Date.now();
  try {
    const next = await api.applyUpdate();
    handleIncomingStatus(next);
  } catch (err) {
    clickedAt = null;
    useStore.getState().notify(`Update failed: ${String(err)}`, "error");
  }
}

export async function checkForUpdatesManual(): Promise<void> {
  const notify = useStore.getState().notify;
  try {
    const next = await api.checkForUpdates();
    useUpdateStore.getState().setStatus(next);
    if (next.error) {
      notify(`Update check failed: ${next.error}`, "error");
    } else if (next.available && next.latest) {
      notify(`Hark v${next.latest} is available`, "success");
    } else if (!next.current || next.current === "dev") {
      notify("Running development build — auto-update check skipped", "neutral");
    } else {
      notify(`Hark v${next.current} is up to date`, "neutral");
    }
  } catch (err) {
    notify(`Couldn't check for updates: ${String(err)}`, "error");
  }
}

async function restoreStartupHandoff(): Promise<void> {
  if (handoffRestored) return;
  handoffRestored = true;

  let handoff;
  try {
    handoff = await api.takeUpdateHandoff();
  } catch {
    return;
  }
  if (!handoff || !handoff.app_state) return;

  const s = handoff.app_state;
  const store = useStore.getState();

  if (typeof s.workspace_root === "string" && s.workspace_root && s.workspace_root !== store.root) {
    await store.switchWorkspace(s.workspace_root);
  }

  const patch: Partial<ReturnType<typeof useStore.getState>> = {};
  if (typeof s.sidebar_open === "boolean") patch.sidebarOpen = s.sidebar_open;
  if (s.sidebar_tab === "endpoints" || s.sidebar_tab === "activity") {
    patch.sidebarTab = s.sidebar_tab as SidebarTab;
  }
  if (typeof s.sidebar_query === "string") patch.sidebarQuery = s.sidebar_query;
  if (s.layout === "split" || s.layout === "stack") patch.layout = s.layout;
  if (typeof s.split_ratio === "number" && s.split_ratio >= 0.25 && s.split_ratio <= 0.75) {
    patch.splitRatio = s.split_ratio;
  }
  if (typeof s.stack_ratio === "number" && s.stack_ratio >= 0.25 && s.stack_ratio <= 0.75) {
    patch.stackRatio = s.stack_ratio;
  }
  if (typeof s.response_wrap === "boolean") patch.responseWrap = s.response_wrap;

  const composerTab =
    s.composer_tab === "params" ||
    s.composer_tab === "headers" ||
    s.composer_tab === "body" ||
    s.composer_tab === "auth"
      ? (s.composer_tab as ComposerTab)
      : undefined;
  const inspectorTab =
    s.inspector_tab === "pretty" ||
    s.inspector_tab === "raw" ||
    s.inspector_tab === "headers" ||
    s.inspector_tab === "timing"
      ? (s.inspector_tab as InspectorTab)
      : undefined;

  if (composerTab) patch.composerTab = composerTab;
  if (inspectorTab) patch.inspectorTab = inspectorTab;
  if (Object.keys(patch).length > 0) {
    useStore.getState().set(patch);
  }

  if (typeof s.selected_id === "string" && s.selected_id) {
    if (useStore.getState().apis.some((item) => item.id === s.selected_id)) {
      await useStore.getState().selectApi(s.selected_id);
      if (composerTab || inspectorTab) {
        useStore.getState().set({
          ...(composerTab ? { composerTab } : {}),
          ...(inspectorTab ? { inspectorTab } : {}),
        });
      }
    }
  }

  if (s.draft_editor && typeof s.draft_editor === "object") {
    useStore.getState().set({
      editor: s.draft_editor as Api,
      selectedId: typeof s.selected_id === "string" && s.selected_id ? s.selected_id : null,
      dirty: Boolean(s.draft_dirty),
      ...(composerTab ? { composerTab } : {}),
      ...(inspectorTab ? { inspectorTab } : {}),
    });
  }

  if (typeof s.snapshot_id === "number" && s.snapshot_id > 0) {
    await useStore.getState().openSnapshot(s.snapshot_id);
    if (inspectorTab) {
      useStore.getState().set({ inspectorTab });
    }
  }

  if (s.scroll && typeof s.scroll === "object") {
    restoreScrollPositions(s.scroll as Record<string, unknown>);
  }

  if (handoff.to_version) {
    useStore.getState().notify(`Updated to v${handoff.to_version}`, "success");
  }
}

/**
 * Mounts once at the root App component to synchronize auto-update events,
 * track recent typing for the Smart Restart Gate, and restore one-shot handoff
 * state right after boot.
 */
export function useAutoUpdateController(booted: boolean): void {
  useEffect(() => {
    const markInput = () => {
      lastInputAt = Date.now();
    };
    window.addEventListener("keydown", markInput, true);
    return () => window.removeEventListener("keydown", markInput, true);
  }, []);

  useEffect(() => {
    let active = true;
    void api
      .updateStatus()
      .then((st) => {
        if (active) handleIncomingStatus(st);
      })
      .catch(() => {});

    const unlisten = onUpdateStatus((st) => {
      if (active) handleIncomingStatus(st);
    });

    return () => {
      active = false;
      unlisten();
    };
  }, []);

  useEffect(() => {
    if (!booted) return;
    void restoreStartupHandoff();
  }, [booted]);
}

export function useEffectiveUpdateStatus(): UpdateStatus {
  const status = useUpdateStore((s) => s.status);
  const flushing = useUpdateStore((s) => s.flushing);
  return flushing ? { ...status, state: "flushing" } : status;
}
