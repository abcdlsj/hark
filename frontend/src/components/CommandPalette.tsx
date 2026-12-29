import * as Dialog from "@radix-ui/react-dialog";
import { CornerDownLeft, Search } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import type { ListItem } from "../lib/types";
import { checkForUpdatesManual } from "../lib/useAutoUpdate";
import { useStore } from "../store";
import { cx, Kbd, MethodBadge } from "./Primitives";

interface CommandItem {
  id: string;
  label: string;
  hint?: string;
  method?: string;
  run: () => void;
}

function scoreMatch(text: string, query: string): number {
  if (!query) return 1;
  const hay = text.toLowerCase();
  const needle = query.toLowerCase().replace(/\s+/g, "");
  const at = hay.indexOf(needle);
  if (at >= 0) return 1000 - at;
  let i = 0;
  let gaps = 0;
  let last = -1;
  for (const ch of needle) {
    const next = hay.indexOf(ch, i);
    if (next < 0) return 0;
    if (last >= 0) gaps += next - last - 1;
    last = next;
    i = next + 1;
  }
  return 100 - gaps;
}

export function CommandPalette() {
  const {
    paletteOpen,
    hasEditor,
    apis,
    environments,
    env,
    layout,
    theme,
    set,
    selectApi,
    newDraft,
    closeEditor,
    sendRequest,
    saveEditor,
    copyCurl,
    copyGuide,
    openVars,
    switchEnv,
    reloadWorkspace,
    pruneHistory,
    toggleTheme,
    accountSignedIn,
    accountVaultUnlocked,
    syncAccountNow,
  } = useStore(
    useShallow((s) => ({
      paletteOpen: s.paletteOpen,
      hasEditor: Boolean(s.editor),
      apis: s.apis,
      environments: s.environments,
      env: s.env,
      layout: s.layout,
      theme: s.theme,
      set: s.set,
      selectApi: s.selectApi,
      newDraft: s.newDraft,
      closeEditor: s.closeEditor,
      sendRequest: s.sendRequest,
      saveEditor: s.saveEditor,
      copyCurl: s.copyCurl,
      copyGuide: s.copyGuide,
      openVars: s.openVars,
      switchEnv: s.switchEnv,
      reloadWorkspace: s.reloadWorkspace,
      pruneHistory: s.pruneHistory,
      toggleTheme: s.toggleTheme,
      accountSignedIn: s.accountStatus.signedIn,
      accountVaultUnlocked: s.accountStatus.vaultUnlocked,
      syncAccountNow: s.syncAccountNow,
    })),
  );

  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);

  useEffect(() => {
    if (paletteOpen) {
      setQuery("");
      setActive(0);
    }
  }, [paletteOpen]);

  const commands = useMemo<CommandItem[]>(() => {
    const list: CommandItem[] = [
      {
        id: "new",
        label: "New request",
        hint: "⌘N",
        run: () => {
          newDraft();
          set({ paletteOpen: false });
        },
      },
      {
        id: "import-curl",
        label: "Import cURL command…",
        run: () => {
          set({ paletteOpen: false, curlModalOpen: true });
        },
      },
      {
        id: "http-collection",
        label: "Import / Export plain-text .http collection…",
        run: () => {
          set({ paletteOpen: false, httpModalOpen: true });
        },
      },
      {
        id: "vars",
        label: "Manage variables & OS keychain…",
        run: () => {
          set({ paletteOpen: false });
          openVars();
        },
      },
      {
        id: "guide",
        label: "Copy AI agent CLI guide",
        run: () => {
          set({ paletteOpen: false });
          void copyGuide();
        },
      },
      {
        id: "overview",
        label: "Go to workspace overview",
        run: () => {
          closeEditor();
          set({ paletteOpen: false });
        },
      },
      {
        id: "layout",
        label: layout === "split" ? "Switch to stacked layout" : "Switch to side-by-side layout",
        run: () => {
          set({ layout: layout === "split" ? "stack" : "split", paletteOpen: false });
        },
      },
      {
        id: "theme",
        label: theme === "dark" ? "Switch to light mode" : "Switch to dark mode",
        run: () => {
          toggleTheme();
          set({ paletteOpen: false });
        },
      },
      {
        id: "settings",
        label: "Open settings",
        run: () => set({ paletteOpen: false, settingsOpen: true }),
      },
      {
        id: "reload",
        label: "Reload workspace from disk",
        run: () => {
          set({ paletteOpen: false });
          void reloadWorkspace();
        },
      },
      {
        id: "trim",
        label: "Trim history to 500 runs",
        run: () => {
          set({ paletteOpen: false });
          void pruneHistory(500);
        },
      },
      {
        id: "check-updates",
        label: "Check for updates…",
        run: () => {
          set({ paletteOpen: false });
          void checkForUpdatesManual();
        },
      },
    ];

    if (hasEditor) {
      list.unshift(
        {
          id: "send",
          label: "Send current request",
          hint: "⌘↵",
          run: () => {
            set({ paletteOpen: false });
            void sendRequest();
          },
        },
        {
          id: "save",
          label: "Save current request",
          hint: "⌘S",
          run: () => {
            set({ paletteOpen: false });
            void saveEditor();
          },
        },
        {
          id: "curl",
          label: "Export current request as cURL",
          hint: "⌘⇧C",
          run: () => {
            set({ paletteOpen: false });
            void copyCurl(false);
          },
        },
        {
          id: "curl-resolved",
          label: "Export current request as cURL (resolved values)",
          run: () => {
            set({ paletteOpen: false });
            void copyCurl(true);
          },
        },
        {
          id: "curl-preview",
          label: "Preview current request as cURL…",
          run: () => {
            set({ paletteOpen: false, curlExportOpen: true });
          },
        },
      );
    }

    for (const name of environments) {
      list.push({
        id: `env:${name}`,
        label: `Switch environment → ${name}`,
        hint: name === env ? "active" : undefined,
        run: () => {
          set({ paletteOpen: false });
          void switchEnv(name);
        },
      });
    }

    if (accountSignedIn && accountVaultUnlocked) {
      list.push({
        id: "account-sync",
        label: "Sync account now",
        run: () => {
          set({ paletteOpen: false });
          void syncAccountNow();
        },
      });
    }

    return list;
  }, [
    hasEditor,
    environments,
    env,
    layout,
    theme,
    closeEditor,
    copyCurl,
    copyGuide,
    newDraft,
    openVars,
    pruneHistory,
    reloadWorkspace,
    saveEditor,
    sendRequest,
    set,
    switchEnv,
    toggleTheme,
    accountSignedIn,
    accountVaultUnlocked,
    syncAccountNow,
  ]);

  const results = useMemo(() => {
    const actionsOnly = query.startsWith(">");
    const term = actionsOnly ? query.slice(1) : query;

    const apiHits: CommandItem[] = actionsOnly
      ? []
      : apis
          .map((item: ListItem) => ({ item, score: scoreMatch(`${item.id} ${item.name}`, term) }))
          .filter((r) => r.score > 0)
          .sort((a, b) => b.score - a.score)
          .map(({ item }) => ({
            id: `api:${item.id}`,
            label: item.name && item.name !== item.id ? `${item.name} · ${item.id}` : item.id,
            method: item.method,
            run: () => {
              set({ paletteOpen: false });
              void selectApi(item.id);
            },
          }));

    const cmdHits = commands
      .map((cmd) => ({ cmd, score: scoreMatch(cmd.label, term) }))
      .filter((r) => r.score > 0)
      .sort((a, b) => b.score - a.score)
      .map(({ cmd }) => cmd);

    return [...apiHits, ...cmdHits].slice(0, 10);
  }, [apis, commands, query, selectApi, set]);

  useEffect(() => {
    setActive(0);
  }, [query]);

  const onKeyDown = (event: React.KeyboardEvent) => {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setActive((i) => Math.min(results.length - 1, i + 1));
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      setActive((i) => Math.max(0, i - 1));
    } else if (event.key === "Enter") {
      event.preventDefault();
      results[active]?.run();
    }
  };

  return (
    <Dialog.Root open={paletteOpen} onOpenChange={(open) => set({ paletteOpen: open })}>
      <Dialog.Portal>
        <Dialog.Overlay className="dialog-overlay fixed inset-0 z-40 bg-black/35" />
        <Dialog.Content
          className="modal-surface dialog-content fixed left-1/2 top-[15%] z-50 w-[92vw] max-w-[540px] -translate-x-1/2 overflow-hidden rounded-[10px]"
          onOpenAutoFocus={(e) => e.preventDefault()}
        >
          <Dialog.Title className="sr-only">Command palette</Dialog.Title>
          <div className="flex h-[44px] items-center gap-2.5 border-b border-line px-3.5">
            <Search className="h-4 w-4 shrink-0 text-ink3" strokeWidth={1.85} />
            <input
              autoFocus
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={onKeyDown}
              placeholder="Search endpoints or type > for actions…"
              className="h-full w-full bg-transparent text-base text-ink placeholder:text-ink3"
            />
          </div>

          <div className="scroll max-h-[320px] overflow-y-auto p-1.5">
            {results.length === 0 ? (
              <div className="px-3 py-6 text-center text-base text-ink3">No matching endpoints or commands.</div>
            ) : (
              results.map((result, index) => (
                <button
                  key={result.id}
                  type="button"
                  title={result.label}
                  onMouseEnter={() => setActive(index)}
                  onClick={() => result.run()}
                  className={cx(
                    "motion flex h-[34px] w-full items-center gap-2.5 rounded-md px-2.5 text-left text-base",
                    index === active ? "bg-subtle text-ink" : "text-ink2 hover:bg-subtle/60",
                  )}
                >
                  {result.method ? (
                    <MethodBadge method={result.method} short />
                  ) : (
                    <span className="flex w-[38px] shrink-0 items-center justify-center text-ink3">
                      <CornerDownLeft className={cx("h-3.5 w-3.5", index !== active && "opacity-40")} />
                    </span>
                  )}
                  <span className={cx("min-w-0 flex-1 truncate", index === active && "font-medium")}>
                    {result.label}
                  </span>
                  {result.hint && (
                    <span className="mono shrink-0 text-xs text-ink3">{result.hint}</span>
                  )}
                </button>
              ))
            )}
          </div>

          <div className="flex h-[30px] items-center gap-4 border-t border-line bg-chrome px-3.5 text-xs text-ink3">
            <span className="inline-flex items-center gap-1">
              <Kbd>↑</Kbd>
              <Kbd>↓</Kbd> navigate
            </span>
            <span className="inline-flex items-center gap-1">
              <Kbd>↵</Kbd> select
            </span>
            <span className="inline-flex items-center gap-1">
              <Kbd>&gt;</Kbd> actions only
            </span>
            <span className="ml-auto inline-flex items-center gap-1">
              <Kbd>esc</Kbd> close
            </span>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
