package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/acradibotC/sap-connect-agent/internal/credcache"
	"github.com/acradibotC/sap-connect-agent/pkg/adt"
	"github.com/acradibotC/sap-connect-agent/pkg/keepassxc"
	"github.com/acradibotC/sap-connect-agent/pkg/wincred"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// keepassxcWait leaves the user time to answer the prompt while staying under
// the 60s limit of the SAP request that is waiting for the logon.
const keepassxcWait = 50 * time.Second

var keepassxcCmd = &cobra.Command{
	Use:   "keepassxc",
	Short: "Use KeePassXC as the source of SAP logons",
	Long: `sca-m can take an SAP password from a running KeePassXC instead of from its
configuration. KeePassXC must be unlocked, with Settings > Browser Integration
enabled, and asks before it hands out an entry.

  1. sca-m keepassxc pair      once per database
  2. start the server with --keepassxc (or SAP_KEEPASSXC=true), --url and --user,
     and without a password

The entry is matched by its URL and user name. No command prints a password.`,
}

var keepassxcPairCmd = &cobra.Command{
	Use:   "pair",
	Short: "Pair sca-m with the open KeePassXC database",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		c, err := keepassxc.Dial(ctx)
		if err != nil {
			return err
		}
		defer c.Close()
		fmt.Fprintln(cmd.ErrOrStderr(), "KeePassXC is asking for a name for this connection: enter one (e.g. vsp) and save.")
		a, err := c.Pair()
		if err != nil {
			return err
		}
		path, err := keepassxc.Save(a)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Paired as %q. Saved to %s (no password in it).\n", a.ID, path)
		return nil
	},
}

var keepassxcStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Say whether KeePassXC is open and paired; reads no entry",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true
		a, err := keepassxc.Load()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c, err := keepassxc.Dial(ctx)
		if err != nil {
			return err
		}
		defer c.Close()
		if err := c.Test(a); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "KeePassXC is open and paired as %q.\n", a.ID)
		return nil
	},
}

func init() {
	rootCmd.Flags().Bool("keepassxc", false, "Take the SAP password from a running KeePassXC when the first request needs it (Basic, or an SAP cloud logon without a second factor; pair first with `sca-m keepassxc pair`)")
	rootCmd.Flags().Bool("wincred", false, "Take the SAP password from the Windows Credential Manager when the first request needs it (saved there by the hub's management page under system, client and user)")
	_ = viper.BindPFlag("wincred", rootCmd.Flags().Lookup("wincred"))
	rootCmd.Flags().String("keepassxc-url", "", "URL of the KeePassXC entry when it is not the SAP URL, for example the identity provider's logon page")
	_ = viper.BindPFlag("keepassxc", rootCmd.Flags().Lookup("keepassxc"))
	_ = viper.BindPFlag("keepassxc-url", rootCmd.Flags().Lookup("keepassxc-url"))
	rootCmd.Flags().Duration("credential-cache", 0, "With --keepassxc: keep the logon this long (e.g. 8h, at most 24h), encrypted to the Windows user, so a new session needs no unlocked KeePassXC; SAP refusing it drops it")
	keepassxcCmd.AddCommand(keepassxcPairCmd, keepassxcStatusCmd)
	rootCmd.AddCommand(keepassxcCmd)
}

// keepassxcRequested reports a password taken on demand from a password
// store: KeePassXC, or the Windows Credential Manager (--wincred), which
// share the rules below.
func keepassxcRequested(cmd *cobra.Command) bool {
	on, _ := cmd.Flags().GetBool("keepassxc")
	return on || viper.GetBool("KEEPASSXC") || wincredRequested(cmd)
}

func wincredRequested(cmd *cobra.Command) bool {
	on, _ := cmd.Flags().GetBool("wincred")
	return on || viper.GetBool("WINCRED")
}

// processKeePassXC sets up the on-demand logon. It contacts neither KeePassXC
// nor SAP: a session that never uses this system never prompts.
func processKeePassXC(cmd *cobra.Command) error {
	if !keepassxcRequested(cmd) {
		return nil
	}
	flag := "--keepassxc"
	useWinCred := wincredRequested(cmd)
	if useWinCred {
		flag = "--wincred"
		if on, _ := cmd.Flags().GetBool("keepassxc"); on || viper.GetBool("KEEPASSXC") {
			return errors.New("--wincred and --keepassxc are two password stores: choose one")
		}
		if !wincred.Supported() {
			return errors.New("--wincred: " + wincred.ErrUnsupported.Error())
		}
		if strings.TrimSpace(cfg.Username) == "" {
			return errors.New("--wincred needs the SAP user name (--user or SAP_USER): the saved password is found by system, client and user")
		}
	}
	if cfg.Password != "" {
		return errors.New(flag + ": a password is configured as well; remove SAP_PASSWORD/--password")
	}
	saml := wantsSAMLPassword(cmd, false)
	// A cloud logon may leave the user to the entry, when there is only one.
	if !saml && strings.TrimSpace(cfg.Username) == "" {
		return errors.New("--keepassxc needs the SAP user name (--user or SAP_USER) to pick the right entry")
	}
	if interactiveLogon(cmd) || len(cfg.TransportCmd) > 0 {
		return errors.New(flag + " cannot be combined with --sso, --saml-auth, --browser-auth or --transport-cmd")
	}
	for flag, key := range map[string]string{"cookie-file": "COOKIE_FILE", "cookie-string": "COOKIE_STRING", "credential-cmd": "CREDENTIAL_CMD"} {
		if v, _ := cmd.Flags().GetString(flag); v != "" || viper.GetString(key) != "" {
			return fmt.Errorf("%s cannot be combined with --%s", "--keepassxc or --wincred", flag)
		}
	}
	entryURL, _ := cmd.Flags().GetString("keepassxc-url")
	if entryURL == "" {
		entryURL = viper.GetString("KEEPASSXC_URL")
	}
	if entryURL == "" {
		entryURL = cfg.BaseURL
	}
	source := keepassxcSource(entryURL, cfg.Username)
	if useWinCred {
		source = wincredSource(wincred.Target(cfg.BaseURL, cfg.Client, cfg.Username))
	}
	// --credential-cache: keep the logon, encrypted to the Windows user, so
	// a new session or reconnect within that time needs no unlocked
	// KeePassXC. A refusal by SAP drops it at once.
	var forget func()
	if ttl, _ := cmd.Flags().GetDuration("credential-cache"); !useWinCred && (ttl > 0 || viper.GetDuration("CREDENTIAL_CACHE") > 0) {
		if ttl <= 0 {
			ttl = viper.GetDuration("CREDENTIAL_CACHE")
		}
		if !credcache.Supported() {
			fmt.Fprintln(os.Stderr, "[keepassxc] --credential-cache: "+credcache.ErrUnsupported.Error()+"; every logon asks KeePassXC")
		} else if c, err := credcache.Open(credcache.Key(cfg.BaseURL, cfg.Client, cfg.Username, entryURL), ttl); err == nil {
			source = adt.CredentialSource(credcache.Wrap(source, c))
			forget = func() { _ = c.Forget() }
		}
	}
	if !saml {
		cfg.CredentialSource = source
		cfg.CredentialRefused = forget
		return nil
	}
	browserExec, _ := cmd.Flags().GetString("browser-exec")
	if browserExec == "" {
		browserExec = viper.GetString("BROWSER_EXEC")
	}
	// No keep-alive by default: its ping would ask for a logon on a system
	// nobody is using.
	cfg.ReauthFunc = adt.LazyPasswordReauth(cfg.BaseURL, cfg.Client, source, cfg.InsecureSkipVerify, cfg.Verbose, browserExec, forget)
	cfg.ReauthTimeout = 3 * time.Minute
	cfg.Username = "" // an identity-provider logon, not an SAP user name
	return nil
}

// wincredSource reads the password the management page saved in the Windows
// Credential Manager. It is read when SAP first asks, never at start.
func wincredSource(target string) adt.CredentialSource {
	return func(context.Context) (string, string, error) {
		u, p, err := wincred.Read(target)
		if err != nil {
			return "", "", err
		}
		return u, p, nil
	}
}

func keepassxcSource(url, user string) adt.CredentialSource {
	return func(ctx context.Context) (string, string, error) {
		a, err := keepassxc.Load()
		if err != nil {
			return "", "", err
		}
		ctx, cancel := context.WithTimeout(ctx, keepassxcWait)
		defer cancel()
		c, err := keepassxc.Dial(ctx)
		if err != nil {
			return "", "", err
		}
		defer c.Close()
		l, err := c.Login(a, url, user)
		if err != nil {
			if ctx.Err() != nil {
				return "", "", errors.New("KeePassXC: nobody answered the access prompt in time; answer it and try again")
			}
			return "", "", err
		}
		return l.Username, l.Password, nil
	}
}
