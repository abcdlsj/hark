import { ArrowDownLeft, ArrowUpRight, Radio, Search, Send, Square, Trash2, Zap } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import type { StreamEvent } from "../lib/types";
import { resolveEditorProtocol, useStore } from "../store";
import { cx } from "./Primitives";

function formatMaybeJson(raw: string): { text: string; isJson: boolean } {
  const trimmed = raw.trim();
  if (!trimmed || (trimmed[0] !== "{" && trimmed[0] !== "[")) {
    return { text: raw, isJson: false };
  }
  try {
    return { text: JSON.stringify(JSON.parse(trimmed), null, 2), isJson: true };
  } catch {
    return { text: raw, isJson: false };
  }
}

function formatElapsed(ms: number): string {
  if (ms < 1000) return `+${Math.round(ms)}ms`;
  return `+${(ms / 1000).toFixed(2)}s`;
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  return `${(bytes / 1024).toFixed(1)} KB`;
}

function EventRow({ evt, expanded, onToggle }: { evt: StreamEvent; expanded: boolean; onToggle: () => void }) {
  const formatted = useMemo(() => formatMaybeJson(evt.data), [evt.data]);
  const preview = useMemo(() => evt.data.replace(/\s+/g, " ").trim(), [evt.data]);

  const badge = (() => {
    switch (evt.kind) {
      case "sent":
        return { icon: ArrowUpRight, label: "SENT", cls: "text-accent-text bg-accent-soft" };
      case "recv":
        return { icon: ArrowDownLeft, label: evt.event_type === "binary" ? "BIN" : "RECV", cls: "text-emerald bg-emerald-soft" };
      case "event":
        return { icon: Zap, label: evt.event_type || "EVENT", cls: "text-amber bg-amber-soft" };
      case "connected":
        return { icon: Radio, label: "OPEN", cls: "text-emerald bg-emerald-soft" };
      case "error":
        return { icon: Radio, label: "ERR", cls: "text-rose bg-rose-soft" };
      default:
        return { icon: Radio, label: "END", cls: "text-ink3 bg-subtle" };
    }
  })();

  const Icon = badge.icon;

  return (
    <div className="border-b border-line/70 last:border-b-0">
      <button
        type="button"
        onClick={onToggle}
        className="motion flex w-full items-center gap-2.5 px-3.5 py-2 text-left hover:bg-subtle/60"
      >
        <span className={cx("mono inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wider shrink-0", badge.cls)}>
          <Icon className="h-2.5 w-2.5" />
          {badge.label}
        </span>
        {evt.event_id && (
          <span className="mono text-[10px] text-ink3 shrink-0">#{evt.event_id}</span>
        )}
        <span className="mono min-w-0 flex-1 truncate text-[12px] text-ink">
          {preview || "—"}
        </span>
        <span className="mono text-[10.5px] text-ink3 shrink-0">{formatSize(evt.size)}</span>
        <span className="mono text-[10.5px] text-ink3 w-[58px] text-right shrink-0">
          {formatElapsed(evt.elapsed_ms)}
        </span>
      </button>

      {expanded && (
        <div className="border-t border-line/50 bg-subtle/40 px-4 py-2.5">
          <pre className="scroll mono max-h-[260px] overflow-auto whitespace-pre-wrap break-all text-[11.5px] leading-relaxed text-ink">
            {formatted.text || "(empty frame)"}
          </pre>
        </div>
      )}
    </div>
  );
}

export function StreamInspector() {
  const {
    editor,
    streamProtocol,
    streamActive,
    streamEvents,
    startStream,
    stopStream,
    sendStreamMessage,
    clearStreamEvents,
  } = useStore(
    useShallow((s) => ({
      editor: s.editor,
      streamProtocol: s.streamProtocol,
      streamActive: s.streamActive,
      streamEvents: s.streamEvents,
      startStream: s.startStream,
      stopStream: s.stopStream,
      sendStreamMessage: s.sendStreamMessage,
      clearStreamEvents: s.clearStreamEvents,
    })),
  );

  const proto = streamProtocol ?? resolveEditorProtocol(editor);
  const [filter, setFilter] = useState("");
  const [expandedSeq, setExpandedSeq] = useState<number | null>(null);
  const [wsDraft, setWsDraft] = useState("");
  const [sending, setSending] = useState(false);
  const listRef = useRef<HTMLDivElement>(null);

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return streamEvents;
    return streamEvents.filter(
      (e) =>
        e.data.toLowerCase().includes(q) ||
        (e.event_type ?? "").toLowerCase().includes(q) ||
        e.kind.toLowerCase().includes(q),
    );
  }, [streamEvents, filter]);

  useEffect(() => {
    const el = listRef.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
  }, [filtered.length]);

  const handleSendWs = async () => {
    const msg = wsDraft.trim();
    if (!msg || !streamActive || sending) return;
    setSending(true);
    try {
      const ok = await sendStreamMessage(msg);
      if (ok) setWsDraft("");
    } finally {
      setSending(false);
    }
  };

  return (
    <div className="flex h-full flex-col bg-canvas text-ink">
      {/* Header Bar */}
      <div className="flex h-10 shrink-0 items-center justify-between gap-3 border-b border-line bg-chrome/50 px-3.5">
        <div className="flex items-center gap-2 min-w-0">
          <span
            className={cx(
              "h-2 w-2 rounded-full shrink-0",
              streamActive ? "bg-emerald animate-pulse" : "bg-ink3/50",
            )}
          />
          <span className="mono text-[11px] font-bold uppercase tracking-wider text-ink">
            {proto.toUpperCase()}
          </span>
          <span className="text-[11.5px] text-ink3">
            {streamActive ? "Live" : "Idle"} · {streamEvents.length} frame{streamEvents.length === 1 ? "" : "s"}
          </span>
        </div>

        <div className="flex items-center gap-1.5">
          <div className="relative flex items-center">
            <Search className="pointer-events-none absolute left-2 h-3 w-3 text-ink3" />
            <input
              type="text"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder="Filter frames…"
              className="h-6 w-[148px] rounded-md border border-line bg-canvas pl-6 pr-2 text-[11.5px] text-ink placeholder:text-ink3 focus:border-accent focus:outline-none"
            />
          </div>

          <button
            type="button"
            onClick={clearStreamEvents}
            disabled={streamEvents.length === 0}
            title="Clear timeline"
            className="motion inline-flex h-6 items-center gap-1 rounded-md px-2 text-[11.5px] text-ink2 hover:bg-subtle hover:text-ink disabled:opacity-40"
          >
            <Trash2 className="h-3 w-3" />
            Clear
          </button>

          {streamActive ? (
            <button
              type="button"
              onClick={() => void stopStream()}
              className="motion inline-flex h-6 items-center gap-1 rounded-md border border-rose/35 bg-rose-soft px-2 text-[11.5px] font-medium text-rose hover:border-rose/55"
            >
              <Square className="h-2.5 w-2.5 fill-current" />
              Stop
            </button>
          ) : (
            <button
              type="button"
              onClick={() => void startStream()}
              className="motion inline-flex h-6 items-center gap-1 rounded-md border border-line-strong bg-canvas px-2 text-[11.5px] font-medium text-ink hover:bg-subtle"
            >
              <Radio className="h-3 w-3" />
              {proto === "ws" ? "Connect" : "Stream"}
            </button>
          )}
        </div>
      </div>

      {/* Event Timeline */}
      <div ref={listRef} className="scroll min-h-0 flex-1 overflow-y-auto">
        {filtered.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 px-6 text-center">
            <Radio className="h-5 w-5 text-ink3/60" />
            <div className="text-[12.5px] font-medium text-ink2">
              {streamActive
                ? "Listening for incoming frames…"
                : `Ready to ${proto === "ws" ? "connect WebSocket" : proto === "grpc" ? "invoke gRPC stream" : "subscribe SSE"}`}
            </div>
            <div className="max-w-[320px] text-[11.5px] text-ink3">
              Press{" "}
              <kbd className="kbd-font inline-flex items-center rounded border border-line bg-subtle px-1 py-[1px] text-[10px] text-ink2">
                ⌘↵
              </kbd>{" "}
              to {streamActive ? "disconnect" : "start"} · click any frame to inspect formatted JSON.
            </div>
          </div>
        ) : (
          filtered.map((evt) => (
            <EventRow
              key={`${evt.session_id}-${evt.seq}`}
              evt={evt}
              expanded={expandedSeq === evt.seq}
              onToggle={() => setExpandedSeq(expandedSeq === evt.seq ? null : evt.seq)}
            />
          ))
        )}
      </div>

      {/* WebSocket Outgoing Frame Composer */}
      {proto === "ws" && (
        <div className="shrink-0 border-t border-line bg-chrome/60 p-2.5">
          <div className="flex items-end gap-2">
            <textarea
              rows={2}
              value={wsDraft}
              onChange={(e) => setWsDraft(e.target.value)}
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                  e.preventDefault();
                  void handleSendWs();
                }
              }}
              placeholder={streamActive ? "Send text or JSON frame… (⌘↵)" : "Connect first to send WebSocket frames"}
              disabled={!streamActive}
              className="mono min-h-[48px] flex-1 resize-none rounded-md border border-line-strong bg-canvas px-2.5 py-1.5 text-[12px] text-ink placeholder:text-ink3 focus:border-accent focus:outline-none disabled:opacity-50"
            />
            <button
              type="button"
              disabled={!streamActive || !wsDraft.trim() || sending}
              onClick={() => void handleSendWs()}
              className="motion inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md bg-accent px-3 text-[12px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40"
            >
              <Send className="h-3 w-3" />
              Send
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
