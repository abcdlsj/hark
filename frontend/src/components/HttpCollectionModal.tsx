import { Check, Copy, FileCode2, Upload, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import { useStore } from "../store";
import { cx } from "./Primitives";

export function HttpCollectionModal() {
  const { open, set, importHttpCollection, exportHttpCollection, notify } = useStore(
    useShallow((s) => ({
      open: s.httpModalOpen,
      set: s.set,
      importHttpCollection: s.importHttpCollection,
      exportHttpCollection: s.exportHttpCollection,
      notify: s.notify,
    })),
  );

  const [tab, setTab] = useState<"import" | "export">("import");
  const [moduleName, setModuleName] = useState("imported");
  const [importText, setImportText] = useState("");
  const [exportText, setExportText] = useState("");
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!open || tab !== "export") return;
    setBusy(true);
    void exportHttpCollection("")
      .then((text) => setExportText(text))
      .catch((err) => notify(String(err), "error"))
      .finally(() => setBusy(false));
  }, [open, tab, exportHttpCollection, notify]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") set({ httpModalOpen: false });
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, set]);

  if (!open) return null;

  const handleImport = async () => {
    if (!importText.trim() || busy) return;
    setBusy(true);
    try {
      const count = await importHttpCollection(importText, moduleName.trim() || "imported");
      if (count > 0) {
        setImportText("");
        set({ httpModalOpen: false });
      }
    } finally {
      setBusy(false);
    }
  };

  const handleCopy = async () => {
    if (!exportText) return;
    await navigator.clipboard.writeText(exportText);
    setCopied(true);
    notify("Copied .http collection to clipboard", "success");
    window.setTimeout(() => setCopied(false), 1600);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/35 backdrop-blur-[2px] p-4"
      onClick={() => set({ httpModalOpen: false })}
    >
      <div
        className="popover-surface flex max-h-[82vh] w-full max-w-[600px] flex-col overflow-hidden rounded-xl text-ink"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <div className="flex items-center gap-2.5">
            <FileCode2 className="h-4 w-4 text-ink2" />
            <span className="text-[13.5px] font-semibold">Plain-Text .http Collection</span>
            <div className="ml-1 inline-flex rounded-md border border-line bg-subtle p-0.5">
              {(["import", "export"] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  onClick={() => setTab(k)}
                  className={cx(
                    "motion h-6 rounded px-2.5 text-[11.5px] font-medium",
                    tab === k ? "bg-canvas text-ink shadow-xs" : "text-ink3 hover:text-ink2",
                  )}
                >
                  {k === "import" ? "Import .http" : "Export .http"}
                </button>
              ))}
            </div>
          </div>
          <button
            type="button"
            onClick={() => set({ httpModalOpen: false })}
            className="motion inline-flex h-6 w-6 items-center justify-center rounded-md text-ink3 hover:bg-subtle hover:text-ink"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>

        <div className="scroll min-h-0 flex-1 space-y-3 overflow-y-auto p-4">
          {tab === "import" ? (
            <>
              <div className="flex items-center gap-3">
                <label className="flex items-center gap-2 text-[12px] text-ink2">
                  <span>Collection folder</span>
                  <input
                    type="text"
                    value={moduleName}
                    onChange={(e) => setModuleName(e.target.value)}
                    placeholder="imported"
                    className="mono h-7 w-[150px] rounded-md border border-line-strong bg-canvas px-2 text-[12px] text-ink focus:border-accent focus:outline-none"
                  />
                </label>
                <span className="text-[11px] text-ink3">
                  Supports ### Name, GET/POST, SSE, WS, GRPC blocks
                </span>
              </div>
              <textarea
                rows={12}
                value={importText}
                onChange={(e) => setImportText(e.target.value)}
                placeholder={"### List Users (users/list)\nGET {{base_url}}/v1/users\nAccept: application/json\n\n### Live Events\n# @protocol: sse\nGET {{base_url}}/v1/events"}
                className="mono w-full resize-none rounded-lg border border-line-strong bg-canvas p-3 text-[12px] leading-relaxed text-ink placeholder:text-ink3/70 focus:border-accent focus:outline-none"
              />
            </>
          ) : (
            <pre className="scroll mono min-h-[260px] max-h-[380px] overflow-auto whitespace-pre-wrap rounded-lg border border-line bg-canvas p-3 text-[12px] leading-relaxed text-ink">
              {busy ? "Exporting workspace…" : exportText || "# Workspace has no saved requests yet."}
            </pre>
          )}
        </div>

        <div className="flex items-center justify-between border-t border-line bg-chrome/60 px-4 py-2.5">
          <span className="text-[11px] text-ink3">
            Saved as Git-friendly YAML under collections/ (.gitignore excludes history.db)
          </span>
          {tab === "import" ? (
            <button
              type="button"
              disabled={!importText.trim() || busy}
              onClick={() => void handleImport()}
              className="motion inline-flex h-7 items-center gap-1.5 rounded-md bg-accent px-3 text-[12px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40"
            >
              <Upload className="h-3 w-3" />
              {busy ? "Importing…" : "Import to Workspace"}
            </button>
          ) : (
            <button
              type="button"
              disabled={!exportText || busy}
              onClick={() => void handleCopy()}
              className="motion inline-flex h-7 items-center gap-1.5 rounded-md bg-accent px-3 text-[12px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40"
            >
              {copied ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
              {copied ? "Copied" : "Copy .http"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
