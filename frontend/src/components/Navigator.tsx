import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import {
  ArrowUpFromLine,
  ChevronDown,
  ChevronRight,
  Copy,
  GitBranch,
  Lock,
  MoreHorizontal,
  Play,
  Plus,
  Search,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import { relativeTime, splitDuration, statusMeta } from "../lib/format";
import type { ListItem, Log, RequestDiff } from "../lib/types";
import { useStore } from "../store";
import { ActorTag, cx, IconButton, MethodBadge, Tip, UnderlineTabs } from "./Primitives";
import { NavigatorEmptyState, Spinner } from "./VisualStates";

interface Group {
  name: string;
  items: ListItem[];
}

function groupByModule(items: ListItem[]): Group[] {
  const map = new Map<string, ListItem[]>();
  for (const item of items) {
    const i = item.id.lastIndexOf("/");
    const mod = i > 0 ? item.id.slice(0, i) : "";
    const list = map.get(mod) ?? [];
    list.push(item);
    map.set(mod, list);
  }
  return [...map.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, list]) => ({ name, items: list.sort((x, y) => x.id.localeCompare(y.id)) }));
}

export function Navigator() {
  const {
    apis,
    history,
    selectedId,
    snapshotId,
    agentIds,
    loadingApiId,
    loadingSnapshotId,
    sidebarTab,
    sidebarQuery,
    selectApi,
    newDraft,
    duplicateApi,
    copyCurl,
    openSnapshot,
    rerunSnapshot,
    copyLogCurl,
    set,
  } = useStore(
    useShallow((s) => ({
      apis: s.apis,
      history: s.history,
      selectedId: s.selectedId,
      snapshotId: s.snapshot?.id ?? null,
      agentIds: s.agentIds,
      loadingApiId: s.loadingApiId,
      loadingSnapshotId: s.loadingSnapshotId,
      sidebarTab: s.sidebarTab,
      sidebarQuery: s.sidebarQuery,
      selectApi: s.selectApi,
      newDraft: s.newDraft,
      duplicateApi: s.duplicateApi,
      copyCurl: s.copyCurl,
      openSnapshot: s.openSnapshot,
      rerunSnapshot: s.rerunSnapshot,
      copyLogCurl: s.copyLogCurl,
      set: s.set,
    })),
  );

  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 10_000);
    return () => window.clearInterval(id);
  }, []);

  const query = sidebarQuery.trim().toLowerCase();

  const filteredApis = useMemo(() => {
    if (!query) return apis;
    return apis.filter(
      (a) =>
        a.id.toLowerCase().includes(query) ||
        a.name.toLowerCase().includes(query) ||
        a.method.toLowerCase().includes(query) ||
        a.url.toLowerCase().includes(query),
    );
  }, [apis, query]);

  const groups = useMemo(() => groupByModule(filteredApis), [filteredApis]);

  const filteredHistory = useMemo(() => {
    if (!query) return history;
    return history.filter(
      (h) =>
        h.api_id.toLowerCase().includes(query) ||
        (h.derived_from ?? "").toLowerCase().includes(query) ||
        h.method.toLowerCase().includes(query) ||
        h.url.toLowerCase().includes(query) ||
        h.actor.toLowerCase().includes(query),
    );
  }, [history, query]);

  const agentUnseenCount = agentIds.length;

  return (
    <aside className="flex h-full w-[252px] shrink-0 flex-col border-r border-line bg-chrome">
      {/* Underline Tab Bar + New Button */}
      <div className="flex h-[44px] shrink-0 items-center justify-between gap-2 border-b border-line-subtle px-2.5">
        <UnderlineTabs
          compact
          value={sidebarTab}
          onChange={(tab) => set({ sidebarTab: tab })}
          items={[
            { id: "endpoints", label: "Endpoints", badge: apis.length },
            {
              id: "activity",
              label: "Activity",
              badge: history.length,
              indicator: agentUnseenCount > 0,
            },
          ]}
        />
        <Tip label="New request (⌘N)">
          <IconButton size="xs" variant="secondary" onClick={newDraft}>
            <Plus className="h-3.5 w-3.5" strokeWidth={2.1} />
          </IconButton>
        </Tip>
      </div>

      {/* Integrated Filter Input */}
      <div className="mx-2 mb-1 mt-2 flex h-[30px] shrink-0 items-center gap-2 rounded-md bg-muted/50 px-2 focus-within:bg-muted/80">
        <Search className="h-3.5 w-3.5 shrink-0 text-ink3" strokeWidth={1.85} />
        <input
          value={sidebarQuery}
          onChange={(e) => set({ sidebarQuery: e.target.value })}
          placeholder={sidebarTab === "endpoints" ? "Filter endpoints…" : "Filter activity…"}
          spellCheck={false}
          className="h-full w-full min-w-0 bg-transparent text-base text-ink placeholder:text-ink3"
        />
        {sidebarQuery && (
          <button
            type="button"
            onClick={() => set({ sidebarQuery: "" })}
            className="text-ink3 hover:text-ink"
            title="Clear filter"
          >
            <X className="h-3 w-3" />
          </button>
        )}
      </div>

      {/* List Body */}
      <div data-handoff-scroll="navigator" className="scroll min-h-0 flex-1 overflow-y-auto py-1.5">
        {sidebarTab === "endpoints" ? (
          groups.length === 0 ? (
            <NavigatorEmptyState
              mode="endpoints"
              filtered={Boolean(query)}
              onNew={newDraft}
              onClearFilter={() => set({ sidebarQuery: "" })}
            />
          ) : (
            <div className="space-y-1">
              {groups.map((group) => {
                const isCollapsed = group.name !== "" && Boolean(collapsed[group.name]) && !query;
                return (
                  <div key={group.name || "_root"}>
                    {group.name !== "" && (
                      <button
                        type="button"
                        onClick={() =>
                          setCollapsed((prev) => ({ ...prev, [group.name]: !prev[group.name] }))
                        }
                        className="motion group mx-1.5 mt-1 flex h-[28px] w-[calc(100%-12px)] items-center gap-1.5 rounded-md px-1.5 text-left text-ink3 hover:text-ink2"
                      >
                        {isCollapsed ? (
                          <ChevronRight className="h-3 w-3 shrink-0 text-ink3" />
                        ) : (
                          <ChevronDown className="h-3 w-3 shrink-0 text-ink3" />
                        )}
                        <span className="truncate text-sm font-medium">{group.name}</span>
                      </button>
                    )}

                    {!isCollapsed && (
                      <div>
                        {group.items.map((item) => {
                          const active = item.id === selectedId;
                          const action = item.id.slice(item.id.lastIndexOf("/") + 1);
                          const hasAgentDot = agentIds.includes(item.id);
                          const sMeta = statusMeta(item.last_status);

                          return (
                            <div
                              key={item.id}
                              role="button"
                              tabIndex={0}
                              onClick={() => void selectApi(item.id)}
                              onKeyDown={(e) => {
                                if (e.key === "Enter") void selectApi(item.id);
                              }}
                              title={`${item.name && item.name !== item.id ? `${item.name} (${item.id})\n` : `${item.id}\n`}${item.method} ${item.url}`}
                              className={cx(
                                "motion group relative mx-1.5 flex h-[30px] cursor-default items-center gap-2 rounded-md pr-1.5",
                                group.name ? "pl-[22px]" : "pl-2",
                                active ? "bg-muted/70 text-ink" : "text-ink2 hover:bg-subtle hover:text-ink",
                              )}
                            >
                              {item.protocol === "sse" || item.protocol === "ws" || item.protocol === "grpc" ? (
                                <span
                                  className={cx(
                                    "mono w-[34px] shrink-0 text-left text-xs font-semibold",
                                    item.protocol === "ws"
                                      ? "text-emerald"
                                      : item.protocol === "grpc"
                                        ? "text-violet"
                                        : "text-amber",
                                  )}
                                >
                                  {item.protocol === "grpc" ? "gRPC" : item.protocol.toUpperCase()}
                                </span>
                              ) : (
                                <MethodBadge
                                  method={item.method}
                                  short
                                  className="w-[34px] shrink-0 text-left text-xs"
                                />
                              )}
                              <span
                                className={cx(
                                  "min-w-0 flex-1 truncate text-base",
                                  active ? "font-medium text-ink" : "font-normal",
                                )}
                              >
                                {item.name && item.name !== item.id ? item.name : action}
                              </span>

                              <div className="flex shrink-0 items-center gap-1">
                                {loadingApiId === item.id && <Spinner className="h-3 w-3 text-accent-text" />}
                                {hasAgentDot && loadingApiId !== item.id && (
                                  <span
                                    title="Updated by AI agent"
                                    className="inline-flex h-4 w-4 items-center justify-center rounded bg-violet-soft text-violet"
                                  >
                                    <Sparkles className="h-2.5 w-2.5" />
                                  </span>
                                )}
                                {item.last_status >= 400 && loadingApiId !== item.id && (
                                  <span className={cx("mono text-xs font-medium group-hover:hidden", sMeta.textClass)}>
                                    {item.last_status}
                                  </span>
                                )}

                                <DropdownMenu.Root>
                                  <DropdownMenu.Trigger asChild>
                                    <button
                                      type="button"
                                      onClick={(e) => e.stopPropagation()}
                                      className="hidden h-5 w-5 items-center justify-center rounded text-ink3 hover:bg-muted hover:text-ink group-hover:flex"
                                      title="Endpoint actions"
                                    >
                                      <MoreHorizontal className="h-3.5 w-3.5" />
                                    </button>
                                  </DropdownMenu.Trigger>
                                  <DropdownMenu.Portal>
                                    <DropdownMenu.Content
                                      align="end"
                                      sideOffset={4}
                                      className="popover-surface floating-pop z-50 min-w-[185px] rounded-lg p-1"
                                      onClick={(e) => e.stopPropagation()}
                                    >
                                      <DropdownMenu.Item
                                        onSelect={() => void duplicateApi(item.id)}
                                        className="motion flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-base text-ink outline-none data-[highlighted]:bg-subtle"
                                      >
                                        <Copy className="h-3.5 w-3.5 text-ink3" />
                                        <span>Duplicate…</span>
                                      </DropdownMenu.Item>
                                      <DropdownMenu.Item
                                        onSelect={() => void copyCurl(false, item.id)}
                                        className="motion flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-base text-ink outline-none data-[highlighted]:bg-subtle"
                                      >
                                        <ArrowUpFromLine className="h-3.5 w-3.5 text-ink3" />
                                        <span>Export as cURL ({"{{vars}}"})</span>
                                      </DropdownMenu.Item>
                                      <DropdownMenu.Item
                                        onSelect={() => void copyCurl(true, item.id)}
                                        className="motion flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-base text-ink2 outline-none data-[highlighted]:bg-subtle data-[highlighted]:text-ink"
                                      >
                                        <ArrowUpFromLine className="h-3.5 w-3.5 text-ink3" />
                                        <span>Export as cURL (resolved)</span>
                                      </DropdownMenu.Item>
                                      <DropdownMenu.Separator className="my-1 h-px bg-line" />
                                      <DropdownMenu.Item
                                        onSelect={() => set({ confirmDeleteId: item.id })}
                                        className="motion flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-base text-rose outline-none data-[highlighted]:bg-rose-soft"
                                      >
                                        <Trash2 className="h-3.5 w-3.5" />
                                        <span>Delete…</span>
                                      </DropdownMenu.Item>
                                    </DropdownMenu.Content>
                                  </DropdownMenu.Portal>
                                </DropdownMenu.Root>
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )
        ) : filteredHistory.length === 0 ? (
          <NavigatorEmptyState
            mode="activity"
            filtered={Boolean(query)}
            onNew={newDraft}
            onClearFilter={() => set({ sidebarQuery: "" })}
          />
        ) : (
          <div className="divide-y divide-line-subtle">
            {filteredHistory.map((log) => (
              <ActivityRow
                key={log.id}
                log={log}
                now={now}
                active={snapshotId === log.id}
                loading={loadingSnapshotId === log.id}
                onClick={() => void openSnapshot(log.id)}
                onRerun={() => void rerunSnapshot(log.id)}
                onCopyCurl={(reveal) => void copyLogCurl(log.id, reveal)}
              />
            ))}
          </div>
        )}
      </div>
    </aside>
  );
}

function shortUrlLabel(raw: string): string {
  if (!raw) return "Adhoc";
  try {
    const u = new URL(raw);
    const path = u.pathname && u.pathname !== "/" ? u.pathname : "";
    return path ? `${u.host}${path}` : u.host;
  } catch {
    return raw.replace(/^https?:\/\//, "");
  }
}

function diffLabels(diff?: RequestDiff): string[] {
  if (!diff) return [];
  const out: string[] = [];
  if (diff.method) out.push("method");
  if (diff.host) out.push("host");
  if (diff.path) out.push("path");
  if (diff.query && diff.query.length > 0) out.push("query");
  if (diff.headers && diff.headers.length > 0) out.push("header");
  if (diff.body) out.push("body");
  if (diff.auth) out.push("auth");
  return out;
}

function ActivityRow({
  log,
  now,
  active,
  loading,
  onClick,
  onRerun,
  onCopyCurl,
}: {
  log: Log;
  now: number;
  active: boolean;
  loading: boolean;
  onClick: () => void;
  onRerun: () => void;
  onCopyCurl: (reveal: boolean) => void;
}) {
  const isAdhoc = !log.api_id || log.api_id === "_adhoc";
  const name = isAdhoc ? shortUrlLabel(log.url) : log.api_id.slice(log.api_id.lastIndexOf("/") + 1);
  const dur = splitDuration(log.duration_ms);
  const sMeta = statusMeta(log.status);
  const labels = diffLabels(log.request_diff);

  return (
    <div
      role="button"
      tabIndex={0}
      onClick={onClick}
      onKeyDown={(e) => {
        if (e.key === "Enter") onClick();
      }}
      title={`#${log.id} · ${log.method} ${log.url}`}
      className={cx(
        "motion group relative mx-1.5 flex w-[calc(100%-12px)] cursor-default flex-col gap-0.5 rounded-md px-2 py-1.5 text-left",
        active ? "bg-muted/70" : "hover:bg-subtle",
      )}
    >
      <div className="flex items-center gap-1.5">
        <MethodBadge method={log.method} short className="w-[34px] shrink-0 text-xs" />
        <span className="min-w-0 flex-1 truncate text-base text-ink">{name}</span>
        {log.has_secrets && (
          <span title="Contains masked secrets (stored encrypted)" className="shrink-0 text-ink3">
            <Lock className="h-2.5 w-2.5" />
          </span>
        )}
        {loading ? (
          <Spinner className="h-3 w-3 text-accent-text" />
        ) : (
          <span className={cx("mono text-xs font-medium group-hover:hidden", sMeta.textClass)}>
            {log.status || (log.error ? "ERR" : "—")}
          </span>
        )}
        <DropdownMenu.Root>
          <DropdownMenu.Trigger asChild>
            <button
              type="button"
              onClick={(e) => e.stopPropagation()}
              className="hidden h-5 w-5 items-center justify-center rounded text-ink3 hover:bg-muted hover:text-ink group-hover:flex"
              title="Run actions"
            >
              <MoreHorizontal className="h-3.5 w-3.5" />
            </button>
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content
              align="end"
              sideOffset={4}
              className="popover-surface floating-pop z-50 min-w-[185px] rounded-lg p-1"
              onClick={(e) => e.stopPropagation()}
            >
              <DropdownMenu.Item
                onSelect={onRerun}
                className="motion flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-base text-ink outline-none data-[highlighted]:bg-subtle"
              >
                <Play className="h-3.5 w-3.5 text-ink3" />
                <span>Rerun #{log.id}</span>
              </DropdownMenu.Item>
              <DropdownMenu.Item
                onSelect={() => onCopyCurl(false)}
                className="motion flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-base text-ink outline-none data-[highlighted]:bg-subtle"
              >
                <ArrowUpFromLine className="h-3.5 w-3.5 text-ink3" />
                <span>Copy cURL (masked)</span>
              </DropdownMenu.Item>
              {log.has_secrets && (
                <DropdownMenu.Item
                  onSelect={() => onCopyCurl(true)}
                  className="motion flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-base text-ink2 outline-none data-[highlighted]:bg-subtle data-[highlighted]:text-ink"
                >
                  <Lock className="h-3.5 w-3.5 text-ink3" />
                  <span>Copy cURL (with secrets)</span>
                </DropdownMenu.Item>
              )}
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>
      </div>

      {log.derived_from && (
        <div className="flex items-center gap-1.5 pl-[40px] text-xs text-ink3">
          {log.derived_from && (
            <span className="inline-flex min-w-0 items-center gap-1 truncate text-violet">
              <GitBranch className="h-2.5 w-2.5 shrink-0" />
              <span className="mono truncate">{log.derived_from}</span>
              {labels.length > 0 && (
                <span className="shrink-0 text-ink3">({labels.join(", ")})</span>
              )}
            </span>
          )}
        </div>
      )}

      <div className="flex items-center gap-1.5 pl-[40px] text-xs tabular-nums text-ink3">
        {log.actor && log.actor !== "human" && <ActorTag actor={log.actor} size="xs" />}
        <span className="truncate">{relativeTime(log.ts, now)}</span>
        <span aria-hidden>·</span>
        <span className="shrink-0">
          {dur.num}
          {dur.unit}
        </span>
        {log.env && log.env !== "default" && (
          <>
            <span aria-hidden>·</span>
            <span className="truncate">{log.env}</span>
          </>
        )}
      </div>
    </div>
  );
}
