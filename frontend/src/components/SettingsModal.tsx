import * as Dialog from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { useShallow } from "zustand/react/shallow";
import { api } from "../lib/bridge";
import { checkForUpdatesManual, useEffectiveUpdateStatus } from "../lib/useAutoUpdate";
import { useStore } from "../store";
import { Button, IconButton, Kbd, cx } from "./Primitives";

const HISTORY_KEEP = [100, 500, 2000];

const formatSyncTime = (ms?: number): string => {
  if (!ms) return "Never synced";
  try {
    return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  } catch {
    return "Synced";
  }
};

export function SettingsModal() {
  const s = useStore(
    useShallow((st) => ({
      open: st.settingsOpen,
      theme: st.theme,
      layout: st.layout,
      responseWrap: st.responseWrap,
      root: st.root,
      account: st.accountStatus,
      accountBusy: st.accountBusy,
      set: st.set,
      toggleTheme: st.toggleTheme,
      switchWorkspace: st.switchWorkspace,
      pruneHistory: st.pruneHistory,
      copyGuide: st.copyGuide,
      refreshAccountStatus: st.refreshAccountStatus,
      connectAccountServer: st.connectAccountServer,
      disconnectAccountServer: st.disconnectAccountServer,
      startAccountBrowserSignIn: st.startAccountBrowserSignIn,
      startAccountDeviceSignIn: st.startAccountDeviceSignIn,
      cancelAccountAuth: st.cancelAccountAuth,
      loginAccountWithRecoveryKey: st.loginAccountWithRecoveryKey,
      unlockAccountVault: st.unlockAccountVault,
      signOutAccount: st.signOutAccount,
      setAccountSyncPaused: st.setAccountSyncPaused,
      setAccountIncludeSecrets: st.setAccountIncludeSecrets,
      syncAccountNow: st.syncAccountNow,
    })),
  );
  const update = useEffectiveUpdateStatus();
  const [keep, setKeep] = useState(500);
  const [connectOpen, setConnectOpen] = useState(false);
  const [serverInput, setServerInput] = useState("");
  const [showRecoveryLogin, setShowRecoveryLogin] = useState(false);
  const [recoveryEmail, setRecoveryEmail] = useState("");
  const [recoveryKeyInput, setRecoveryKeyInput] = useState("");
  const [unlockKeyInput, setUnlockKeyInput] = useState("");

  useEffect(() => {
    if (!s.open) {
      setConnectOpen(false);
      setRecoveryKeyInput("");
      setUnlockKeyInput("");
      return;
    }
    if (s.account.configured && s.account.signedIn) {
      void s.refreshAccountStatus(false);
    }
  }, [s.open]);

  const acc = s.account;
  const checking = update.state === "checking";
  const updateLine = update.available
    ? `Version ${update.latest} is available`
    : update.error
      ? update.error
      : "You're on the latest version";

  const handleConnectSubmit = async () => {
    const trimmed = serverInput.trim();
    if (!trimmed) return;
    const ok = await s.connectAccountServer(trimmed);
    if (ok) {
      setConnectOpen(false);
      setServerInput("");
    }
  };

  const handleRecoveryLogin = async () => {
    if (!recoveryEmail.trim() || !recoveryKeyInput.trim()) return;
    const ok = await s.loginAccountWithRecoveryKey(recoveryEmail.trim(), recoveryKeyInput.trim());
    if (ok) {
      setRecoveryKeyInput("");
      setShowRecoveryLogin(false);
    }
  };

  const handleUnlockVault = async () => {
    if (!unlockKeyInput.trim()) return;
    const ok = await s.unlockAccountVault(unlockKeyInput.trim());
    if (ok) {
      setUnlockKeyInput("");
    }
  };

  return (
    <Dialog.Root open={s.open} onOpenChange={(next) => !next && s.set({ settingsOpen: false })}>
      <Dialog.Portal>
        <Dialog.Overlay className="dialog-overlay fixed inset-0 z-40 bg-black/35" />
        <Dialog.Content className="modal-surface dialog-content fixed left-1/2 top-1/2 z-50 flex max-h-[84vh] w-[92vw] max-w-[540px] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-[12px]">
          <div className="flex h-[48px] shrink-0 items-center justify-between px-5">
            <Dialog.Title className="text-lg font-semibold text-ink">Settings</Dialog.Title>
            <IconButton size="xs" onClick={() => s.set({ settingsOpen: false })}>
              <X className="h-3.5 w-3.5" />
            </IconButton>
          </div>
          <Dialog.Description className="sr-only">Appearance, workspace, history and update preferences</Dialog.Description>

          <div className="scroll min-h-0 flex-1 space-y-8 overflow-y-auto px-5 pb-5 pt-1">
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

            {acc.configured && (
              <Section title="Account">
                <Row
                  label="Server"
                  hint={<span className="mono break-all">{acc.serverUrl}</span>}
                >
                  <Button
                    size="xs"
                    disabled={s.accountBusy}
                    onClick={() => void s.disconnectAccountServer()}
                  >
                    Disconnect
                  </Button>
                </Row>

                {!acc.signedIn ? (
                  <>
                    <Row
                      label="Session"
                      hint={
                        acc.authError
                          ? acc.authError
                          : acc.pendingDevice
                            ? "Enter this code in your browser to authorize this device"
                            : "Sign in to sync preferences, environments, and collections"
                      }
                    >
                      <div className="flex items-center gap-2">
                        {acc.pendingDevice ? (
                          <Button size="xs" onClick={() => void s.cancelAccountAuth()}>
                            Cancel
                          </Button>
                        ) : (
                          <>
                            <Button
                              size="xs"
                              variant="primary"
                              disabled={s.accountBusy}
                              onClick={() => void s.startAccountBrowserSignIn()}
                            >
                              Sign in
                            </Button>
                            <Button
                              size="xs"
                              disabled={s.accountBusy}
                              onClick={() => void s.startAccountDeviceSignIn()}
                            >
                              Device code
                            </Button>
                          </>
                        )}
                      </div>
                    </Row>

                    {acc.pendingDevice && (
                      <div className="rounded-md bg-subtle p-3">
                        <div className="flex items-center justify-between gap-4">
                          <div>
                            <div className="mono text-lg font-semibold tracking-widest text-ink">
                              {acc.pendingDevice.userCode}
                            </div>
                            <button
                              type="button"
                              onClick={() => void api.openExternalUrl(acc.pendingDevice!.verificationUri)}
                              className="mono mt-1 block break-all text-left text-xs text-ink2 underline underline-offset-2 hover:text-ink"
                            >
                              {acc.pendingDevice.verificationUri}
                            </button>
                          </div>
                          {acc.pendingDevice.qrSvg && acc.pendingDevice.qrSvg.trim().startsWith("<svg") && (
                            <img
                              alt="Device verification QR"
                              src={`data:image/svg+xml;utf8,${encodeURIComponent(acc.pendingDevice.qrSvg)}`}
                              className="h-[68px] w-[68px] shrink-0 rounded bg-white p-1"
                            />
                          )}
                        </div>
                      </div>
                    )}

                    <div className="pt-0.5">
                      <button
                        type="button"
                        onClick={() => setShowRecoveryLogin((v) => !v)}
                        className="text-xs text-ink3 hover:text-ink2"
                      >
                        {showRecoveryLogin ? "Hide recovery key sign-in" : "Sign in with recovery key…"}
                      </button>
                      {showRecoveryLogin && (
                        <div className="mt-2 flex flex-col gap-2 rounded-md bg-subtle p-3">
                          <input
                            type="email"
                            value={recoveryEmail}
                            onChange={(e) => setRecoveryEmail(e.target.value)}
                            placeholder="Email"
                            className="h-[28px] rounded border border-hairline bg-surface px-2.5 text-sm text-ink outline-none focus:border-ink3"
                          />
                          <input
                            type="password"
                            value={recoveryKeyInput}
                            onChange={(e) => setRecoveryKeyInput(e.target.value)}
                            placeholder="Recovery key"
                            className="mono h-[28px] rounded border border-hairline bg-surface px-2.5 text-sm text-ink outline-none focus:border-ink3"
                          />
                          <div className="flex justify-end">
                            <Button
                              size="xs"
                              variant="primary"
                              disabled={s.accountBusy || !recoveryEmail.trim() || !recoveryKeyInput.trim()}
                              onClick={() => void handleRecoveryLogin()}
                            >
                              Unlock & sign in
                            </Button>
                          </div>
                        </div>
                      )}
                    </div>
                  </>
                ) : (
                  <>
                    <Row
                      label={acc.user?.displayName || acc.user?.email || "Signed in"}
                      hint={
                        acc.user?.email
                          ? `${acc.user.email} · ${acc.vaultUnlocked ? "Vault unlocked" : "Vault locked"}`
                          : acc.vaultUnlocked
                            ? "Vault unlocked"
                            : "Vault locked"
                      }
                    >
                      <div className="flex items-center gap-2">
                        <Button
                          size="xs"
                          disabled={s.accountBusy}
                          onClick={() => void s.refreshAccountStatus(true)}
                        >
                          Refresh
                        </Button>
                        <Button
                          size="xs"
                          disabled={s.accountBusy}
                          onClick={() => void s.signOutAccount()}
                        >
                          Sign out
                        </Button>
                      </div>
                    </Row>

                    {!acc.vaultUnlocked && (
                      <div className="flex flex-col gap-2 rounded-md bg-subtle p-3">
                        <div className="text-xs text-ink2">
                          Enter your recovery key to decrypt synced workspace data on this device.
                        </div>
                        <div className="flex items-center gap-2">
                          <input
                            type="password"
                            value={unlockKeyInput}
                            onChange={(e) => setUnlockKeyInput(e.target.value)}
                            placeholder="Recovery key"
                            className="mono h-[28px] min-w-0 flex-1 rounded border border-hairline bg-surface px-2.5 text-sm text-ink outline-none focus:border-ink3"
                          />
                          <Button
                            size="xs"
                            variant="primary"
                            disabled={s.accountBusy || !unlockKeyInput.trim()}
                            onClick={() => void handleUnlockVault()}
                          >
                            Unlock
                          </Button>
                        </div>
                      </div>
                    )}

                    {acc.vaultUnlocked && (
                      <>
                        <Row
                          label="Sync"
                          hint={
                            acc.lastError
                              ? acc.lastError
                              : acc.syncing
                                ? "Syncing encrypted snapshot…"
                                : `${formatSyncTime(acc.lastSyncedAt)}${acc.lastRevision ? ` · r${acc.lastRevision}` : ""}`
                          }
                        >
                          <Button
                            size="xs"
                            disabled={s.accountBusy || acc.syncing}
                            onClick={() => void s.syncAccountNow()}
                          >
                            {acc.syncing ? "Syncing…" : "Sync now"}
                          </Button>
                        </Row>
                        <Row label="Pause sync" hint="Keep account signed in without pushing or pulling changes">
                          <Switch
                            checked={acc.syncPaused}
                            onChange={(v) => void s.setAccountSyncPaused(v)}
                          />
                        </Row>
                        <Row
                          label="Include keychain secrets"
                          hint="Include masked variable secret values inside encrypted snapshots"
                        >
                          <Switch
                            checked={acc.includeSecrets}
                            onChange={(v) => void s.setAccountIncludeSecrets(v)}
                          />
                        </Row>
                      </>
                    )}

                    {acc.sessions && acc.sessions.length > 0 && (
                      <div className="pt-1">
                        <div className="mb-1 text-xs text-ink3">Devices ({acc.sessions.length})</div>
                        <div className="flex flex-col gap-1">
                          {acc.sessions.map((sess) => (
                            <div
                              key={sess.id}
                              className="flex items-center justify-between text-xs text-ink2"
                            >
                              <span className="truncate">
                                {sess.deviceName || sess.deviceId}
                                <span className="text-ink3"> · {sess.platform}</span>
                              </span>
                              <span className="shrink-0 text-ink3">
                                {sess.isCurrent ? "Current" : sess.appVersion || ""}
                              </span>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}
                  </>
                )}
              </Section>
            )}

            {!acc.configured && connectOpen && (
              <Section title="Connect server">
                <div className="flex items-center gap-2">
                  <input
                    type="url"
                    value={serverInput}
                    onChange={(e) => setServerInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") void handleConnectSubmit();
                      if (e.key === "Escape") setConnectOpen(false);
                    }}
                    placeholder="https://id.example.com"
                    autoFocus
                    className="mono h-[28px] min-w-0 flex-1 rounded border border-hairline bg-surface px-2.5 text-sm text-ink outline-none focus:border-ink3"
                  />
                  <Button
                    size="xs"
                    variant="primary"
                    disabled={s.accountBusy || !serverInput.trim()}
                    onClick={() => void handleConnectSubmit()}
                  >
                    Connect
                  </Button>
                  <Button size="xs" onClick={() => setConnectOpen(false)}>
                    Cancel
                  </Button>
                </div>
              </Section>
            )}
          </div>

          <div className="flex h-[36px] shrink-0 items-center justify-between bg-chrome px-5 text-xs text-ink3">
            <div>
              {!acc.configured && !connectOpen && (
                <button
                  type="button"
                  onClick={() => setConnectOpen(true)}
                  className="text-xs text-ink3 transition-colors hover:text-ink2"
                >
                  Connect server…
                </button>
              )}
            </div>
            <div className="flex items-center gap-1.5">
              <span>Open settings</span>
              <Kbd>⌘</Kbd>
              <Kbd>,</Kbd>
            </div>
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
      <div className="flex flex-col gap-2">{children}</div>
    </section>
  );
}

function Row({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-h-[44px] items-center justify-between gap-6 py-2">
      <div className="min-w-0">
        <div className="text-base font-medium text-ink">{label}</div>
        {hint && <div className="mt-1 text-sm leading-snug text-ink3">{hint}</div>}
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
            "motion h-full rounded-[5px] px-2.5 text-sm font-medium",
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
