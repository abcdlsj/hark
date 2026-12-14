package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/abcdlsj/hark/internal/core/httpx"
	"github.com/abcdlsj/hark/internal/core/ipc"
	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/ops"
	"github.com/abcdlsj/hark/internal/core/workspace"
	"github.com/spf13/cobra"
)

func guideCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "guide",
		Short: "Print the collaboration guide for agents",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return execute(ipc.Request{Cmd: ipc.CmdGuide})
		},
	}
}

func lsCmd() *cobra.Command {
	var prefix string
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List saved APIs",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return execute(ipc.Request{Cmd: ipc.CmdLs, Args: mustMarshal(ipc.LsArgs{Prefix: prefix})})
		},
	}
	cmd.Flags().StringVar(&prefix, "prefix", "", "only APIs under this collection directory")
	return cmd
}

func showCmd() *cobra.Command {
	var asCurl bool
	cmd := &cobra.Command{
		Use:   "show <api_id>",
		Short: "Show one API, or export it as cURL",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return execute(ipc.Request{Cmd: ipc.CmdShow, Args: mustMarshal(ipc.ShowArgs{ID: args[0], Curl: asCurl})})
		},
	}
	cmd.Flags().BoolVar(&asCurl, "curl", false, "print a cURL command that keeps {{placeholders}}")
	return cmd
}

func saveCmd() *cobra.Command {
	var (
		curlFlag  string
		fromStdin bool
		name      string
		autoVar   bool
		env       string
	)
	cmd := &cobra.Command{
		Use:   "save <api_id>",
		Short: "Save an API from a cURL command",
		Long: "Save an API from a cURL command.\n\n" +
			"Prefer --stdin with a heredoc: shell quoting inside a long cURL command is\n" +
			"the single most common source of broken saves.",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			curl := curlFlag
			if fromStdin {
				raw, err := io.ReadAll(os.Stdin)
				if err != nil {
					return err
				}
				curl = string(raw)
			}
			if strings.TrimSpace(curl) == "" {
				return fmt.Errorf("pass --curl '<command>' or --stdin")
			}
			return execute(ipc.Request{Cmd: ipc.CmdSave, Args: mustMarshal(ipc.SaveArgs{
				ID: args[0], Name: name, Curl: curl, AutoVar: autoVar, Env: env, Caller: resolveCaller(),
			})})
		},
	}
	cmd.Flags().StringVar(&curlFlag, "curl", "", "cURL command to import")
	cmd.Flags().BoolVar(&fromStdin, "stdin", false, "read the cURL command from stdin")
	cmd.Flags().StringVar(&name, "name", "", "human title for the API")
	cmd.Flags().BoolVar(&autoVar, "auto-var", true, "fold hard-coded environment URLs into {{placeholders}}")
	cmd.Flags().StringVarP(&env, "env", "e", "", "environment used for auto-var")
	return cmd
}

func importHTTPCmd() *cobra.Command {
	var module string
	cmd := &cobra.Command{
		Use:   "import-http <file.http>",
		Short: "Import a Git-friendly .http / .rest collection into collections/",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			apis, err := httpx.Parse(string(raw), module)
			if err != nil {
				return err
			}
			root, err := workspace.Resolve(flagWorkspace)
			if err != nil {
				return err
			}
			o, err := ops.New(root, nil, nil)
			if err != nil {
				return err
			}
			defer o.Close()
			for i := range apis {
				if _, err := o.Save(ops.SaveParams{ID: apis[i].ID, API: &apis[i]}); err != nil {
					return err
				}
				fmt.Println(apis[i].ID)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&module, "module", "imported", "default collection folder when requests have no explicit ID")
	return cmd
}

func exportHTTPCmd() *cobra.Command {
	var prefix string
	cmd := &cobra.Command{
		Use:   "export-http",
		Short: "Export saved APIs as a Git-friendly .http plain-text document",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			root, err := workspace.Resolve(flagWorkspace)
			if err != nil {
				return err
			}
			o, err := ops.New(root, nil, nil)
			if err != nil {
				return err
			}
			defer o.Close()
			items, err := o.List(prefix)
			if err != nil {
				return err
			}
			apis := make([]model.API, 0, len(items))
			for _, it := range items {
				if a, err := o.Show(it.ID); err == nil {
					apis = append(apis, *a)
				}
			}
			fmt.Print(httpx.Export(apis))
			return nil
		},
	}
	cmd.Flags().StringVar(&prefix, "prefix", "", "only export APIs under this collection prefix")
	return cmd
}

func runCmd() *cobra.Command {
	var (
		curlFlag    string
		fromStdin   bool
		derivedFrom string
		env         string
		overrides   []string
	)
	cmd := &cobra.Command{
		Use:   "run [<api_id>]",
		Short: "Execute a saved API or a one-off cURL command",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			curl := curlFlag
			if fromStdin {
				raw, err := io.ReadAll(os.Stdin)
				if err != nil {
					return err
				}
				curl = string(raw)
			}
			vars, err := parseOverrides(overrides)
			if err != nil {
				return err
			}
			var id string
			if len(args) == 1 {
				id = args[0]
			}
			if id == "" && strings.TrimSpace(curl) == "" {
				return fmt.Errorf("pass an api id, --curl or --stdin")
			}
			return execute(ipc.Request{Cmd: ipc.CmdRun, Args: mustMarshal(ipc.RunArgs{
				ID: id, Curl: curl, DerivedFrom: derivedFrom,
				Env: env, Overrides: vars, Caller: resolveCaller(), JSON: flagJSON,
			})})
		},
	}
	cmd.Flags().StringVar(&curlFlag, "curl", "", "cURL command to run once")
	cmd.Flags().BoolVar(&fromStdin, "stdin", false, "read the cURL command from stdin")
	cmd.Flags().StringVar(&derivedFrom, "from", "", "base saved API ID this one-off request was derived from")
	cmd.Flags().StringVarP(&env, "env", "e", "", "environment to resolve placeholders from")
	cmd.Flags().StringArrayVarP(&overrides, "var", "v", nil, "override a placeholder: key=value (repeatable)")
	return cmd
}

func historyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "history",
		Aliases: []string{"hist"},
		Short:   "Inspect, rerun, or promote recorded request runs",
	}

	// history ls
	var (
		limit     int
		caller    string
		apiFilter string
		adhocOnly bool
	)
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List recent execution runs",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return execute(ipc.Request{Cmd: ipc.CmdHistoryLs, Args: mustMarshal(ipc.HistoryLsArgs{
				Limit: limit, Caller: caller, APIID: apiFilter, AdhocOnly: adhocOnly,
			})})
		},
	}
	ls.Flags().IntVarP(&limit, "limit", "n", 20, "maximum number of runs to return")
	ls.Flags().StringVar(&caller, "caller", "", "only runs by this caller (e.g. codex, claude, human)")
	ls.Flags().StringVar(&apiFilter, "api", "", "only runs for or derived from this API ID")
	ls.Flags().BoolVar(&adhocOnly, "adhoc", false, "only one-off ad-hoc runs")

	// history show
	var (
		asCurl bool
		reveal bool
	)
	show := &cobra.Command{
		Use:   "show <run_id>",
		Short: "Show one recorded run (sensitive values are masked by default)",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, err := parseRunID(args[0])
			if err != nil {
				return err
			}
			return execute(ipc.Request{Cmd: ipc.CmdHistoryShow, Args: mustMarshal(ipc.HistoryShowArgs{
				ID: id, Curl: asCurl, Reveal: reveal,
			})})
		},
	}
	show.Flags().BoolVar(&asCurl, "curl", false, "print the recorded request as a cURL command")
	show.Flags().BoolVar(&reveal, "reveal", false, "unmask sensitive headers, query params, and auth tokens")

	// history rerun
	var (
		rerunEnv       string
		rerunOverrides []string
	)
	rerun := &cobra.Command{
		Use:   "rerun <run_id>",
		Short: "Re-execute a recorded run with its full request",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, err := parseRunID(args[0])
			if err != nil {
				return err
			}
			vars, err := parseOverrides(rerunOverrides)
			if err != nil {
				return err
			}
			return execute(ipc.Request{Cmd: ipc.CmdHistoryRerun, Args: mustMarshal(ipc.HistoryRerunArgs{
				ID: id, Env: rerunEnv, Overrides: vars, Caller: resolveCaller(), JSON: flagJSON,
			})})
		},
	}
	rerun.Flags().StringVarP(&rerunEnv, "env", "e", "", "override environment for this rerun")
	rerun.Flags().StringArrayVarP(&rerunOverrides, "var", "v", nil, "override a placeholder: key=value (repeatable)")

	// history save
	var (
		saveName    string
		saveAutoVar bool
		saveEnv     string
	)
	save := &cobra.Command{
		Use:   "save <run_id> <api_id>",
		Short: "Promote a recorded history run to a saved API",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			id, err := parseRunID(args[0])
			if err != nil {
				return err
			}
			return execute(ipc.Request{Cmd: ipc.CmdHistorySave, Args: mustMarshal(ipc.HistorySaveArgs{
				RunID: id, APIID: args[1], Name: saveName, AutoVar: saveAutoVar, Env: saveEnv, Caller: resolveCaller(),
			})})
		},
	}
	save.Flags().StringVar(&saveName, "name", "", "human title for the saved API")
	save.Flags().BoolVar(&saveAutoVar, "auto-var", true, "fold hard-coded environment URLs into {{placeholders}}")
	save.Flags().StringVarP(&saveEnv, "env", "e", "", "environment used for auto-var")

	cmd.AddCommand(ls, show, rerun, save)
	return cmd
}

func varCmd() *cobra.Command {
	var (
		env    string
		scope  string
		secret bool
	)
	cmd := &cobra.Command{
		Use:   "var",
		Short: "Inspect or set placeholders",
	}
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List placeholder keys (secret values are masked)",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return execute(ipc.Request{Cmd: ipc.CmdVarLs, Args: mustMarshal(ipc.VarLsArgs{Env: env})})
		},
	}
	set := &cobra.Command{
		Use:   "set <key>=<value>",
		Short: "Set a placeholder value",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			key, value, ok := strings.Cut(args[0], "=")
			if !ok || strings.TrimSpace(key) == "" {
				return fmt.Errorf("expected key=value")
			}
			if scope == "" {
				scope = "global"
			}
			return execute(ipc.Request{Cmd: ipc.CmdVarSet, Args: mustMarshal(ipc.VarSetArgs{
				Key: strings.TrimSpace(key), Value: value, Scope: scope, Secret: secret,
			})})
		},
	}
	cmd.PersistentFlags().StringVarP(&env, "env", "e", "", "environment")
	set.Flags().StringVar(&scope, "scope", "", "write to this environment instead of global")
	set.Flags().BoolVar(&secret, "secret", false, "store the value in the OS keychain")
	cmd.AddCommand(ls, set)
	return cmd
}

func envCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "env",
		Short: "Inspect or switch environments",
	}
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List environments",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return execute(ipc.Request{Cmd: ipc.CmdEnvLs})
		},
	}
	use := &cobra.Command{
		Use:   "use <name>",
		Short: "Switch the current environment",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return execute(ipc.Request{Cmd: ipc.CmdEnvUse, Args: mustMarshal(ipc.EnvUseArgs{Name: args[0]})})
		},
	}
	cmd.AddCommand(ls, use)
	return cmd
}

func parseOverrides(pairs []string) (map[string]string, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("--var expects key=value, got %q", p)
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, nil
}

func parseRunID(raw string) (int64, error) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid run id %q (expected positive integer)", raw)
	}
	return id, nil
}
