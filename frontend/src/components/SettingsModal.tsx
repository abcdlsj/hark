import * as Dialog from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useShallow } from "zustand/react/shallow";
import { checkForUpdatesManual, useEffectiveUpdateStatus } from "../lib/useAutoUpdate";
import { useStore } from "../store";
import { Button, IconButton, Kbd, cx } from "./Primitives";

const HISTORY_KEEP = [100, 500, 2000];

export function SettingsModal() {
  const s = useStore(
    useShallow((st) => ({
      open: st.settingsOpen,
      theme: st.theme,
      layout: st.layout,
      responseWrap: st.responseWrap,
      root: st.root,
      set: st.set,
      toggleTheme: st.toggleTheme,
      switchWorkspace: st.switchWorkspace,
      pruneHistory: st.pruneHistory,
      copyGuide: st.copyGuide,
    })),
  );
  const update = useEffectiveUpdateStatus();
  const [keep, setKeep] = useState(500);

  const checking = update.state === "checking";
  const updateLine = update.available
    ? `Version ${update.latest} is available`
    : update.error
      ? update.error
      : "You're on the latest version";

  return (
    <Dialog.Root open={s.open} onOpenChange={(next) => !next && s.set({ settingsOpen: false })}>
      <Dialog.Portal>
        <Dialog.Overlay className="dialog-overlay fixed inset-0 z-40 bg-black/35" />
        <Dialog.Content className="modal-surface dialog-content fixed left-1/2 top-1/2 z-50 flex max-h-[84vh] w-[92vw] max-w-[540px] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-[12px]">
          <div className="flex h-[48px] shrink-0 items-center justify-between px-5">
            <Dialog.Title className="text-[14px] font-semibold text-ink">Settings</Dialog.Title>
            <IconButton size="xs" onClick={() => s.set({ settingsOpen: false })}>
              <X className="h-3.5 w-3.5" />
            </IconButton>
          </div>
          <Dialog.Description className="sr-only">Appearance, workspace, history and update preferences</Dialog.Description>

          <div className="scroll min-h-0 flex-1 space-y-6 overflow-y-auto px-5 pb-5 pt-1">
            <Section title="Appearance">
              <Row label="Theme">
                <Segmented
                  value={s.theme}
                  options={[
                    { id: "light", label: "Light" },
                    { id: "dark", label: "Dark" },
                  ]}
                  onChange={(v) => v !== s.theme && s.toggleTheme()}
                />
              </Row>
              <Row label="Layout" hint="Response beside or below the request">
                <Segmented
                  value={s.layout}
                  options={[
                    { id: "split", label: "Side by side" },
                    { id: "stack", label: "Stacked" },
                  ]}
                  onChange={(v) => s.set({ layout: v })}
                />
              </Row>
              <Row label="Wrap long lines" hint="In the response body">
                <Switch checked={s.responseWrap} onChange={(v) => s.set({ responseWrap: v })} />
              </Row>
            </Section>

            <Section title="Workspace">
              <Row label="Folder" hint={<span className="mono break-all">{s.root || "—"}</span>}>
                <Button size="xs" onClick={() => void s.switchWorkspace()}>
                  Open folder…
                </Button>
              </Row>
            </Section>

            <Section title="History">
              <Row label="Keep latest runs" hint="Older runs are deleted from disk">
                <div className="flex items-center gap-2">
                  <Segmented
                    value={String(keep)}
                    options={HISTORY_KEEP.map((n) => ({ id: String(n), label: String(n) }))}
                    onChange={(v) => setKeep(Number(v))}
                  />
                  <Button size="xs" onClick={() => void s.pruneHistory(keep)}>
                    Trim
                  </Button>
                </div>
              </Row>
            </Section>

            <Section title="Updates">
              <Row label={`Hark ${update.current || ""}`.trim()} hint={updateLine}>
                <Button size="xs" disabled={checking} onClick={() => void checkForUpdatesManual()}>
                  {checking ? "Checking…" : "Check now"}
                </Button>
              </Row>
            </Section>

            <Section title="Agents">
              <Row label="CLI guide" hint="Instructions an agent can follow to drive Hark from the terminal">
                <Button size="xs" onClick={() => void s.copyGuide()}>
                  Copy
                </Button>
              </Row>
            </Section>
          </div>

          <div className="flex h-[36px] shrink-0 items-center justify-end gap-1.5 bg-chrome px-5 text-[11px] text-ink3">
            <span>Open settings</span>
            <Kbd>⌘</Kbd>
            <Kbd>,</Kbd>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="eyebrow mb-1.5">{title}</h3>
      <div className="divide-y divide-line-subtle">{children}</div>
    </section>
  );
}

function Row({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-h-[44px] items-center justify-between gap-6 py-2">
      <div className="min-w-0">
        <div className="text-[12.5px] font-medium text-ink">{label}</div>
        {hint && <div className="mt-0.5 text-[11.5px] leading-snug text-ink3">{hint}</div>}
      </div>
      <div className="shrink-0">{children}</div>
    </div>
  );
}

function Segmented<T extends string>({
  value,
  options,
  onChange,
}: {
  value: T;
  options: { id: T; label: string }[];
  onChange: (id: T) => void;
}) {
  return (
    <div className="inline-flex h-[26px] items-center gap-0.5 rounded-md bg-subtle p-0.5">
      {options.map((o) => (
        <button
          key={o.id}
          type="button"
          onClick={() => onChange(o.id)}
          className={cx(
            "motion h-full rounded-[5px] px-2.5 text-[11.5px] font-medium",
            o.id === value ? "bg-elevated text-ink shadow-[0_1px_2px_rgba(0,0,0,0.08)]" : "text-ink2 hover:text-ink",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

function Switch({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      onClick={() => onChange(!checked)}
      className={cx("motion relative h-[18px] w-[30px] rounded-full", checked ? "bg-accent" : "bg-muted")}
    >
      <span
        className={cx(
          "motion absolute top-[2px] h-[14px] w-[14px] rounded-full bg-white shadow-[0_1px_2px_rgba(0,0,0,0.2)]",
          checked ? "left-[14px]" : "left-[2px]",
        )}
      />
    </button>
  );
}
