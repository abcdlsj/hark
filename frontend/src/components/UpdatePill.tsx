import { AlertCircle, ArrowDown, ArrowUp, Loader2, RefreshCw } from "lucide-react";
import type { ReactNode } from "react";
import type { UpdateStatus } from "../lib/types";
import { cx } from "./Primitives";

interface UpdatePillProps {
  status: UpdateStatus;
  onActivate: () => void;
}

export function isUpdatePillVisible(status: UpdateStatus): boolean {
  return (
    status.available ||
    status.state === "downloading" ||
    status.state === "verifying" ||
    status.state === "ready_to_restart" ||
    status.state === "flushing" ||
    status.state === "installing"
  );
}

/**
 * Ultra-minimal, zero-interruption update pill.
 * Completely hidden when idle or checking; shows compact progress while
 * downloading, a calm restart cue if deferred, or one-click trigger when ready.
 */
export function UpdatePill({ status, onActivate }: UpdatePillProps) {
  if (!isUpdatePillVisible(status)) return null;

  const busy =
    status.state === "downloading" ||
    status.state === "verifying" ||
    status.state === "flushing" ||
    status.state === "installing";

  const versionLabel = status.latest ?? "";
  let icon: ReactNode;
  let text: string;
  let title: string;

  switch (status.state) {
    case "downloading": {
      const pct = Math.max(0, Math.min(99, status.progress || 0));
      icon = <ArrowDown size={11} strokeWidth={2.1} aria-hidden="true" />;
      text = `${pct}%`;
      title = `Downloading v${versionLabel} (${pct}%)`;
      break;
    }
    case "verifying":
      icon = <ArrowDown size={11} strokeWidth={2.1} aria-hidden="true" />;
      text = "99%";
      title = `Verifying signature for v${versionLabel}…`;
      break;
    case "ready_to_restart":
      icon = <RefreshCw size={11} strokeWidth={2.1} aria-hidden="true" />;
      text = `v${versionLabel}`;
      title = `v${versionLabel} ready — click to save & restart cleanly`;
      break;
    case "flushing":
    case "installing":
      icon = <Loader2 size={11} strokeWidth={2.1} className="update-pill-spin" aria-hidden="true" />;
      text = "…";
      title = `Saving state & restarting into v${versionLabel}…`;
      break;
    case "error":
      icon = <AlertCircle size={11} strokeWidth={2.1} aria-hidden="true" />;
      text = `v${versionLabel}`;
      title = status.error
        ? `Update failed: ${status.error} — click to retry`
        : "Update failed — click to retry";
      break;
    default:
      icon = <ArrowUp size={11} strokeWidth={2.1} aria-hidden="true" />;
      text = `v${versionLabel}`;
      title = status.can_apply
        ? `Update to v${versionLabel} — click to download & restart`
        : `v${versionLabel} available — click to open GitHub release`;
      break;
  }

  return (
    <button
      type="button"
      className={cx(
        "update-pill mono",
        busy && "update-pill--busy",
        status.state === "ready_to_restart" && "update-pill--ready",
        status.state === "error" && "update-pill--error",
      )}
      disabled={busy}
      aria-busy={busy || undefined}
      aria-label={title}
      title={title}
      onClick={onActivate}
    >
      {icon}
      <span>{text}</span>
    </button>
  );
}
