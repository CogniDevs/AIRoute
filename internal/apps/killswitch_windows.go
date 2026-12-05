//go:build windows

package apps

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const killSwitchRulePrefix = "AIRoute-KillSwitch-"

func ruleNameFor(id AppID) string {
	return killSwitchRulePrefix + string(id)
}

func ruleNameV6For(id AppID) string {
	return killSwitchRulePrefix + string(id) + "-v6"
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func netshCmd(args ...string) *exec.Cmd {
	return hiddenCmd("netsh", args...)
}

func hasFirewallRule(ruleName string) bool {
	out, err := netshCmd("advfirewall", "firewall", "show", "rule", "name="+ruleName).CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), ruleName)
}

func deleteFirewallRule(ruleName string) error {
	if !hasFirewallRule(ruleName) {
		return nil
	}
	if out, err := netshCmd("advfirewall", "firewall", "delete", "rule", "name="+ruleName).CombinedOutput(); err != nil {
		return fmt.Errorf("не удалось удалить правило брандмауэра %s (требуются права администратора): %w (%s)", ruleName, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func isKillSwitchActive(id AppID) bool {
	return hasFirewallRule(ruleNameFor(id)) || hasFirewallRule(ruleNameV6For(id))
}

// ToggleKillSwitch adds or removes Windows Firewall outbound block rules for an AI app,
// preventing direct network leaks outside localhost (127.0.0.1 / ::1).
func ToggleKillSwitch(env EnvSnapshot, id AppID, enable bool) error {
	ruleName := ruleNameFor(id)
	ruleNameV6 := ruleNameV6For(id)
	// Always remove existing rules first for idempotence.
	if err := deleteFirewallRule(ruleName); err != nil {
		return err
	}
	if err := deleteFirewallRule(ruleNameV6); err != nil {
		return err
	}
	if !enable {
		return nil
	}

	exePath := resolveKillSwitchExe(env, id)
	if exePath == "" {
		return fmt.Errorf("исполняемый файл для %s не найден", id)
	}
	if !strings.HasSuffix(strings.ToLower(exePath), ".exe") {
		return fmt.Errorf("kill-switch поддерживается только для .exe-файлов (найден %s)", filepath.Base(exePath))
	}

	// Block outbound IPv4 and IPv6 traffic to non-loopback addresses so the app can only reach the local AIRoute proxy.
	// Windows Firewall allows loopback (127.0.0.1 / ::1) independently of remoteip blocks on external adapters.
	argsV4 := []string{
		"advfirewall", "firewall", "add", "rule",
		"name=" + ruleName,
		"dir=out",
		"action=block",
		"program=" + exePath,
		"remoteip=0.0.0.0-126.255.255.255,128.0.0.0-255.255.255.255",
		"enable=yes",
	}
	if out, err := netshCmd(argsV4...).CombinedOutput(); err != nil {
		return fmt.Errorf("не удалось создать правило брандмауэра (требуются права администратора): %w (%s)", err, strings.TrimSpace(string(out)))
	}

	argsV6 := []string{
		"advfirewall", "firewall", "add", "rule",
		"name=" + ruleNameV6,
		"dir=out",
		"action=block",
		"program=" + exePath,
		"remoteip=::/128,::2-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
		"enable=yes",
	}
	if out, err := netshCmd(argsV6...).CombinedOutput(); err != nil {
		_ = deleteFirewallRule(ruleName)
		return fmt.Errorf("не удалось создать IPv6-правило брандмауэра (требуются права администратора): %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func resolveKillSwitchExe(env EnvSnapshot, id AppID) string {
	switch id {
	case AppAntigravity:
		return findAntigravity(env)
	case AppCursor:
		return findCursor(env)
	case AppCodexCLI:
		return findCodexCLI(env)
	case AppClaudeCode:
		return findClaudeCode(env)
	case AppClaudeDesktop:
		return findClaudeDesktop(env)
	default:
		return ""
	}
}
