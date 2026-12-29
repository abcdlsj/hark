package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/abcdlsj/hark/internal/accounts"
	"github.com/abcdlsj/hark/internal/core/ops"
	"github.com/abcdlsj/hark/internal/core/workspace"
	"github.com/abcdlsj/hark/internal/idclient"
)

var errAccountUnavailable = errors.New("account manager unavailable")

func (s *AppService) CurrentOps() *ops.Ops {
	return s.ops()
}

func (s *AppService) NotifySynced(ui accounts.UIPrefs, workspaceChanged bool) {
	if s.app == nil {
		return
	}
	s.app.Event.Emit("account:uiprefs", ui)
	if workspaceChanged {
		s.app.Event.Emit("workspace:changed", map[string]any{"source": "account_sync"})
	}
}

func (s *AppService) initAccount() {
	dataDir, _ := workspace.ConfigDir()
	adapter := accounts.NewAdapter(dataDir, s)
	mgr, err := idclient.NewManager(idclient.Config{
		AppID:           "hark",
		AppName:         "Hark",
		AppVersion:      resolveAppVersion(),
		Namespace:       idclient.DefaultNamespace,
		KeychainService: "com.abcdlsj.hark.account",
		NoKeychainEnv:   "HARK_NO_KEYCHAIN",
		BuildServerURL:  buildAccountURL,
		UserAgent:       "Hark/" + resolveAppVersion(),
		OnStatus: func(st idclient.Status) {
			if s.app != nil {
				s.app.Event.Emit("account:status", st)
			}
		},
	}, adapter, idclient.WithOpenURL(func(rawURL string) error {
		if s.app != nil {
			return s.app.Browser.OpenURL(rawURL)
		}
		return nil
	}))
	if err != nil {
		return
	}
	s.accMu.Lock()
	s.accAdapter = adapter
	s.acc = mgr
	s.accMu.Unlock()
}

func (s *AppService) closeAccount() {
	s.accMu.Lock()
	mgr := s.acc
	s.acc = nil
	s.accMu.Unlock()
	if mgr != nil {
		mgr.Close()
	}
}

func (s *AppService) accountManager() *idclient.Manager {
	s.accMu.Lock()
	mgr := s.acc
	s.accMu.Unlock()
	return mgr
}

func (s *AppService) notifyAccountLocalChange() {
	if mgr := s.accountManager(); mgr != nil {
		mgr.NotifyLocalChange()
	}
}

// HandleDeepLink processes hark://account/connect?server=... launch URLs.
func (s *AppService) HandleDeepLink(rawURL string) {
	if strings.TrimSpace(rawURL) == "" {
		return
	}
	mgr := s.accountManager()
	if mgr == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	handled, st, _ := mgr.HandleDeepLink(ctx, rawURL)
	if handled && s.app != nil {
		s.app.Event.Emit("account:status", st)
	}
}

// AccountStatus returns the current account connection, auth, and sync status.
func (s *AppService) AccountStatus() idclient.Status {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}
	}
	return mgr.GetStatus()
}

// AccountConnect binds Hark to an ID server URL and persists Scheme 2 opt-in state.
func (s *AppService) AccountConnect(serverURL string) (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return mgr.ConnectServer(ctx, serverURL)
}

// AccountDisconnect clears server config, revokes session tokens best-effort, and returns to pure-local mode.
func (s *AppService) AccountDisconnect() (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return mgr.DisconnectServer(ctx)
}

// AccountStartBrowserSignIn starts the local loopback OAuth PKCE + ECDH sign-in flow and opens the browser.
func (s *AppService) AccountStartBrowserSignIn() (string, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return "", errAccountUnavailable
	}
	return mgr.StartBrowserSignIn(context.Background())
}

// AccountStartDeviceSignIn begins device-code authorization and background polling.
func (s *AppService) AccountStartDeviceSignIn() (*idclient.PendingDeviceFlow, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return nil, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return mgr.StartDeviceSignIn(ctx)
}

// AccountCancelAuth aborts any active browser or device sign-in flow.
func (s *AppService) AccountCancelAuth() {
	if mgr := s.accountManager(); mgr != nil {
		mgr.CancelAuth()
	}
}

// AccountLoginWithRecoveryKey signs in with email + Recovery Key and unlocks the MVK.
func (s *AppService) AccountLoginWithRecoveryKey(email, recoveryKey string) (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return mgr.LoginWithRecoveryKey(ctx, email, recoveryKey)
}

// AccountUnlockVault unwraps the MVK for a signed-in session using the Recovery Key.
func (s *AppService) AccountUnlockVault(recoveryKey string) (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return mgr.UnlockVault(ctx, recoveryKey)
}

// AccountSignOut signs out and wipes cached tokens & MVK while preserving the server URL.
func (s *AppService) AccountSignOut() (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return mgr.SignOut(ctx)
}

// AccountRefreshStatus queries active sessions from /v1/auth/me and triggers sync if unlocked.
func (s *AppService) AccountRefreshStatus() (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return mgr.RefreshStatus(ctx)
}

// AccountSetSyncPaused toggles sync pause while signed in.
func (s *AppService) AccountSetSyncPaused(paused bool) (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	return mgr.SetSyncPaused(paused)
}

// AccountSetIncludeSecrets toggles whether Keychain placeholder secrets are included in E2EE payloads.
func (s *AppService) AccountSetIncludeSecrets(include bool) (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	return mgr.SetIncludeSecrets(include)
}

// AccountSyncNow triggers an immediate pull/push E2EE sync cycle.
func (s *AppService) AccountSyncNow() (idclient.Status, error) {
	mgr := s.accountManager()
	if mgr == nil {
		return idclient.Status{}, errAccountUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return mgr.SyncNow(ctx)
}

// SyncUIPrefs persists desktop visual/layout preferences locally and queues account sync if enabled.
func (s *AppService) SyncUIPrefs(prefs accounts.UIPrefs) error {
	s.accMu.Lock()
	adapter := s.accAdapter
	mgr := s.acc
	s.accMu.Unlock()
	if adapter == nil {
		return nil
	}
	if err := adapter.SaveUIPrefs(prefs); err != nil {
		return err
	}
	if mgr != nil {
		mgr.NotifyLocalChange()
	}
	return nil
}

// LoadUIPrefs returns persisted synced UI preferences for hydration on launch.
func (s *AppService) LoadUIPrefs() accounts.UIPrefs {
	s.accMu.Lock()
	adapter := s.accAdapter
	s.accMu.Unlock()
	if adapter == nil {
		return accounts.UIPrefs{}
	}
	return adapter.LoadUIPrefs()
}
