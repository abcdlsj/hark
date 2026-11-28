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
  let label: string;
  let title: string;

  switch (status.state) {
    case "downloading": {
      const pct = Math.max(0, Math.min(99, status.progress || 0));
      label = `↓ ${pct}%`;
      title = `Downloading v${versionLabel} (${pct}%)`;
      break;
    }
    case "verifying":
      label = "↓ 99%";
      title = `Verifying signature for v${versionLabel}…`;
      break;
    case "ready_to_restart":
      label = `↻ v${versionLabel}`;
      title = `v${versionLabel} ready — click to save & restart cleanly`;
      break;
    case "flushing":
    case "installing":
      label = "↻ …";
      title = `Saving state & restarting into v${versionLabel}…`;
      break;
    case "error":
      label = `↑ v${versionLabel} !`;
      title = status.error
        ? `Update failed: ${status.error} — click to retry`
        : "Update failed — click to retry";
      break;
    default:
      label = `↑ v${versionLabel}`;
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
      {label}
    </button>
  );
}
