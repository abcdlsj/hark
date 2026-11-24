import * as Dialog from "@radix-ui/react-dialog";
import { ArrowUpFromLine, Check, Copy, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import { api } from "../lib/bridge";
import { useStore } from "../store";
import { Button, cx, IconButton, SwapText } from "./Primitives";
import { Spinner } from "./VisualStates";

export function CurlExportModal() {
  const { curlExportOpen, editor, env, set, notify } = useStore(
    useShallow((s) => ({
      curlExportOpen: s.curlExportOpen,
      editor: s.editor,
      env: s.env,
      set: s.set,
      notify: s.notify,
    })),
  );

  const [resolve, setResolve] = useState(false);
  const [curl, setCurl] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const preRef = useRef<HTMLPreElement>(null);

  useEffect(() => {
    if (!curlExportOpen || !editor) return;
    let cancelled = false;
    setLoading(true);
    setError(null);
    setCopied(false);

    void api
      .exportCurl(editor, resolve)
      .then((rendered) => {
        if (cancelled) return;
        setCurl(rendered);
        setLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setCurl("");
        setError(String(err));
        setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [curlExportOpen, editor, env, resolve]);

  const handleCopy = async () => {
    if (!curl) return;
    try {
      await navigator.clipboard.writeText(curl);
      setCopied(true);
      notify(resolve ? "Copied cURL with resolved values" : "Copied cURL", "success");
      window.setTimeout(() => setCopied(false), 1400);
    } catch (err) {
      notify(String(err), "error");
    }
  };

  return (
    <Dialog.Root open={curlExportOpen} onOpenChange={(open) => set({ curlExportOpen: open })}>
      <Dialog.Portal>
        <Dialog.Overlay className="dialog-overlay fixed inset-0 z-40 bg-black/35" />
        <Dialog.Content className="modal-surface dialog-content fixed left-1/2 top-1/2 z-50 w-[92vw] max-w-[600px] -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-[10px]">
          <div className="flex h-[46px] items-center justify-between border-b border-line px-4">
            <div className="flex items-center gap-2">
              <ArrowUpFromLine className="h-4 w-4 text-accent-text" strokeWidth={1.9} />
              <Dialog.Title className="text-[13.5px] font-semibold tracking-tight text-ink">
                Export as cURL
              </Dialog.Title>
            </div>
            <IconButton size="xs" onClick={() => set({ curlExportOpen: false })}>
              <X className="h-4 w-4" />
            </IconButton>
          </div>

          <div className="space-y-3 p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="inline-flex items-center rounded-md border border-line bg-chrome p-0.5 text-[11.5px]">
                <button
                  type="button"
                  onClick={() => setResolve(false)}
                  className={cx(
                    "motion rounded px-2.5 py-1 font-medium",
                    !resolve ? "bg-canvas text-ink shadow-xs" : "text-ink3 hover:text-ink",
                  )}
                >
                  With {"{{placeholders}}"}
                </button>
                <button
                  type="button"
                  onClick={() => setResolve(true)}
                  className={cx(
                    "motion rounded px-2.5 py-1 font-medium",
                    resolve ? "bg-canvas text-ink shadow-xs" : "text-ink3 hover:text-ink",
                  )}
                >
                  Resolved values
                </button>
              </div>
              {resolve && env && (
                <span className="mono text-[11px] text-ink3">
                  env: <span className="text-ink2">{env}</span>
                </span>
              )}
            </div>

            {error ? (
              <div className="select-text cursor-text break-words rounded-md border border-rose/30 bg-rose-soft p-3 mono text-[12px] text-rose">
                {error}
              </div>
            ) : (
              <div className="relative">
                <pre
                  ref={preRef}
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "a") {
                      e.preventDefault();
                      const sel = window.getSelection();
                      if (sel && preRef.current) {
                        sel.selectAllChildren(preRef.current);
                      }
                    }
                  }}
                  className="scroll select-text cursor-text max-h-[280px] min-h-[120px] overflow-auto whitespace-pre-wrap break-all rounded-md border border-line-strong bg-subtle p-3 mono text-[12px] leading-relaxed text-ink focus:border-accent"
                >
                  {loading ? "" : curl}
                </pre>
                {loading && (
                  <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
                    <Spinner className="h-4 w-4 text-ink3" />
                  </div>
                )}
              </div>
            )}

            <div className="flex items-center justify-between gap-2">
              <span className="text-[11px] text-ink3">
                {resolve
                  ? "Resolved with active environment variables and keychain values."
                  : "Safe to share: keeps {{variable}} placeholders intact."}
              </span>
              <div className="flex items-center gap-2">
                <Button size="sm" variant="ghost" onClick={() => set({ curlExportOpen: false })}>
                  Close
                </Button>
                <Button size="sm" variant="primary" onClick={() => void handleCopy()} disabled={!curl || loading}>
                  {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  <SwapText value={copied ? "Copied" : "Copy cURL"} options={["Copy cURL", "Copied"]} />
                </Button>
              </div>
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
