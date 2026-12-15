//go:build linux

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"deckhero/pkg/rootctl/verify"

	"github.com/spf13/cobra"
)

const (
	clashServiceName     = "deckhero-clash.service"
	clashServicePath     = "/etc/systemd/system/deckhero-clash.service"
	legacyPolkitRulePath = "/etc/polkit-1/rules.d/50-deckhero-service.rules"
	legacyAtomicKeepPath = "/etc/atomic-update.conf.d/deckhero.conf"
	maxRootctlBinarySize = 32 * 1024 * 1024 // 32 MB safety cap
)

func main() {
	rootCmd := newRootCmd()
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "deckhero-rootctl",
		Short:         "DeckHero SUID root privilege executor",
		SilenceUsage:  true,
		SilenceErrors: false,
	}

	rootCmd.AddCommand(
		newVersionCmd(),
		newStatusCmd(),
		newClashCmd(),
		newSelfUpgradeCmd(),
	)

	return rootCmd
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print deckhero-rootctl version",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println(verify.Version)
		},
	}
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Check whether SUID root authorization is active",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			if os.Geteuid() == 0 {
				fmt.Println("authorized")
			} else {
				fmt.Println("unauthorized")
			}
		},
	}
}

func newClashCmd() *cobra.Command {
	clashCmd := &cobra.Command{
		Use:   "clash",
		Short: "Manage system-level deckhero-clash.service",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return escalateToRoot()
		},
	}

	var userHome string
	setupCmd := &cobra.Command{
		Use:   "setup",
		Short: "Install or update deckhero-clash.service systemd unit",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdClashSetup(userHome)
		},
	}
	setupCmd.Flags().StringVar(&userHome, "home", "", "Absolute path to user home directory (e.g. /home/deck)")
	_ = setupCmd.MarkFlagRequired("home")

	clashCmd.AddCommand(
		setupCmd,
		newSystemctlSubcmd("start", "Start deckhero-clash.service"),
		newSystemctlSubcmd("stop", "Stop deckhero-clash.service"),
		newSystemctlSubcmd("restart", "Restart deckhero-clash.service"),
		newSystemctlSubcmd("enable", "Enable deckhero-clash.service on boot"),
		newSystemctlSubcmd("disable", "Disable deckhero-clash.service on boot"),
		&cobra.Command{
			Use:   "uninstall",
			Short: "Stop, disable, and remove deckhero-clash.service",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return cmdClashUninstall()
			},
		},
	)

	return clashCmd
}

func newSystemctlSubcmd(action, short string) *cobra.Command {
	return &cobra.Command{
		Use:   action,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSystemctl(action, clashServiceName)
		},
	}
}

func newSelfUpgradeCmd() *cobra.Command {
	var binPath, sigHex string
	cmd := &cobra.Command{
		Use:   "self-upgrade",
		Short: "Verify Ed25519 signature and atomically replace deckhero-rootctl with SUID root",
		Args:  cobra.NoArgs,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return escalateToRoot()
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmdSelfUpgrade(binPath, sigHex)
		},
	}
	cmd.Flags().StringVar(&binPath, "bin", "", "Path to candidate new deckhero-rootctl binary")
	cmd.Flags().StringVar(&sigHex, "sig", "", "Hex-encoded Ed25519 signature of candidate binary")
	_ = cmd.MarkFlagRequired("bin")
	_ = cmd.MarkFlagRequired("sig")
	return cmd
}

func escalateToRoot() error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("deckhero-rootctl 尚未获得 SUID root 授权 (euid=%d)", os.Geteuid())
	}
	if err := syscall.Setgid(0); err != nil {
		return fmt.Errorf("setgid(0) failed: %w", err)
	}
	if err := syscall.Setuid(0); err != nil {
		return fmt.Errorf("setuid(0) failed: %w", err)
	}
	return nil
}

func runSystemctl(args ...string) error {
	cmd := exec.Command("/usr/bin/systemctl", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s failed: %v (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func validateUserHome(userHome string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(userHome))
	if !filepath.IsAbs(cleaned) || !strings.HasPrefix(cleaned, "/home/") || cleaned == "/home" {
		return "", fmt.Errorf("invalid user home path: %q", userHome)
	}
	rel := strings.TrimPrefix(cleaned, "/home/")
	if rel == "" || strings.Contains(rel, "/") || strings.Contains(rel, "..") {
		return "", fmt.Errorf("invalid user home path: %q", userHome)
	}
	st, err := os.Stat(cleaned)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("user home directory does not exist: %q", cleaned)
	}
	return cleaned, nil
}

func cmdClashSetup(userHome string) error {
	home, err := validateUserHome(userHome)
	if err != nil {
		return err
	}

	mihomoBin := filepath.Join(home, ".local", "share", "deckhero", "bin", "mihomo")
	configDir := filepath.Join(home, ".config", "deckhero", "clash")

	unit := fmt.Sprintf(`[Unit]
Description=DeckHero Mihomo (Clash.Meta) Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=exec
User=root
WorkingDirectory=%s
ExecStart=%s -d %s
Restart=on-failure
RestartSec=3s
LimitNOFILE=65535

# 优雅停机保证：给予 10 秒关闭连接与释放 TUN 虚拟网卡
KillMode=control-group
TimeoutStopSec=10s
SendSIGKILL=yes

[Install]
WantedBy=multi-user.target
`, configDir, mihomoBin, configDir)

	if err := os.MkdirAll(filepath.Dir(clashServicePath), 0755); err != nil {
		return fmt.Errorf("mkdir systemd dir: %w", err)
	}
	if err := os.WriteFile(clashServicePath, []byte(unit), 0644); err != nil {
		return fmt.Errorf("write systemd unit: %w", err)
	}
	return runSystemctl("daemon-reload")
}

func cmdClashUninstall() error {
	_ = runSystemctl("stop", clashServiceName)
	_ = runSystemctl("disable", clashServiceName)
	_ = os.Remove(clashServicePath)
	_ = os.Remove(legacyPolkitRulePath)
	_ = os.Remove(legacyAtomicKeepPath)
	_ = runSystemctl("daemon-reload")
	_ = runSystemctl("reset-failed")
	return nil
}

// cmdSelfUpgrade verifies the new binary with the embedded Ed25519 public key
// in memory (preventing TOCTOU swaps), writes it to a root-owned temp file, sets
// ownership root:root and mode 04755 (SUID root), and atomically replaces itself.
func cmdSelfUpgrade(newBinPath, sigHex string) error {
	f, err := os.Open(newBinPath)
	if err != nil {
		return fmt.Errorf("open candidate binary: %w", err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxRootctlBinarySize+1))
	if err != nil {
		return fmt.Errorf("read candidate binary: %w", err)
	}
	if len(data) > maxRootctlBinarySize {
		return fmt.Errorf("candidate binary exceeds %d bytes", maxRootctlBinarySize)
	}

	if err := verify.VerifyBinarySignature(data, sigHex); err != nil {
		return fmt.Errorf("refusing self-upgrade: %w", err)
	}

	selfPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve current executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(selfPath); err == nil {
		selfPath = resolved
	}

	dir := filepath.Dir(selfPath)
	tmpFile, err := os.CreateTemp(dir, ".deckhero-rootctl.upgrade-*")
	if err != nil {
		return fmt.Errorf("create temp upgrade file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write verified binary: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync verified binary: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close verified binary: %w", err)
	}

	// Order is critical: chown MUST precede chmod 04755 because Linux clears SUID on chown.
	if err := os.Chown(tmpPath, 0, 0); err != nil {
		return fmt.Errorf("chown root:root failed: %w", err)
	}
	if err := syscall.Chmod(tmpPath, 04755); err != nil {
		return fmt.Errorf("chmod 4755 failed: %w", err)
	}

	if err := os.Rename(tmpPath, selfPath); err != nil {
		return fmt.Errorf("atomic rename failed: %w", err)
	}
	cleanup = false
	return nil
}
