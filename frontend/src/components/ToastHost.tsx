import { useEffect } from "react";
import { useShallow } from "zustand/react/shallow";
import { useStore } from "../store";
import { Button, cx } from "./Primitives";

export function ToastHost() {
  const { toast, dismissToast } = useStore(
    useShallow((s) => ({ toast: s.toast, dismissToast: s.dismissToast })),
  );

  useEffect(() => {
    if (!toast) return;
    const ms = toast.action || toast.tone === "error" ? 6500 : 3200;
    const id = window.setTimeout(() => dismissToast(), ms);
    return () => window.clearTimeout(id);
  }, [toast, dismissToast]);

  if (!toast) return null;

  const dotColor =
    toast.tone === "success"
      ? "bg-emerald"
      : toast.tone === "warn"
        ? "bg-amber"
        : toast.tone === "error"
          ? "bg-rose"
          : "bg-accent";

  return (
    <div
      key={toast.id}
      role="status"
      className="popover-surface anim-toast fixed bottom-9 right-3 z-50 flex w-max max-w-[min(460px,calc(100vw-24px))] items-start gap-2.5 rounded-lg py-2 pl-3 pr-2.5"
      title={toast.text}
    >
      <span className={cx("mt-[5px] h-2 w-2 shrink-0 rounded-full", dotColor)} />
      <span className="line-clamp-3 min-w-0 break-words text-[12px] font-medium text-ink [overflow-wrap:anywhere]">
        {toast.text}
      </span>
      {toast.action && (
        <Button
          size="xs"
          variant="primary"
          onClick={() => {
            toast.action?.run();
            dismissToast();
          }}
        >
          {toast.action.label}
        </Button>
      )}
    </div>
  );
}
