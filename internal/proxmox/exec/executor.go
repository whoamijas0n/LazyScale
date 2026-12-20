package pveexec

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/whoamijas0n/lazyscale/internal/domain"
)

// IsLocalPVEHost returns true when running directly on a Proxmox VE hypervisor node.
func IsLocalPVEHost() bool {
	if _, err := os.Stat("/etc/pve"); err != nil {
		return false
	}
	if _, err := exec.LookPath("pct"); err == nil {
		return true
	}
	if _, err := exec.LookPath("qm"); err == nil {
		return true
	}
	return false
}

// LocalExecutor runs validated commands directly on the local Proxmox host without invoking a shell.
type LocalExecutor struct{}

func NewLocalExecutor() *LocalExecutor { return &LocalExecutor{} }
func (e *LocalExecutor) Target() string { return "local-pve" }
func (e *LocalExecutor) IsLocal() bool  { return true }

func (e *LocalExecutor) Run(ctx context.Context, name string, args ...string) (domain.ExecResult, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := domain.ExecResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, fmt.Errorf("local exec %s: %w (%s)", name, err, strings.TrimSpace(res.Stderr))
	}
	return res, nil
}

func (e *LocalExecutor) ReadFile(_ context.Context, path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (e *LocalExecutor) WriteFile(_ context.Context, path string, content string, mode uint32) error {
	if mode == 0 {
		mode = 0o640
	}
	return os.WriteFile(path, []byte(content), os.FileMode(mode))
}

// SSHExecutor runs strictly quoted commands on a remote Proxmox host (e.g., from a dedicated Admin LXC).
type SSHExecutor struct {
	Host         string
	Port         int
	IdentityFile string
}

func NewSSHExecutor(host string, port int, identityFile string) *SSHExecutor {
	if port <= 0 {
		port = 22
	}
	return &SSHExecutor{
		Host:         strings.TrimSpace(host),
		Port:         port,
		IdentityFile: strings.TrimSpace(identityFile),
	}
}

func (e *SSHExecutor) Target() string { return e.Host }
func (e *SSHExecutor) IsLocal() bool  { return false }

func (e *SSHExecutor) baseArgs() []string {
	args := []string{
		"-o", "ConnectTimeout=5",
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-p", strconv.Itoa(e.Port),
	}
	if e.IdentityFile != "" {
		args = append(args, "-i", e.IdentityFile)
	}
	args = append(args, e.Host, "--")
	return args
}

func (e *SSHExecutor) Run(ctx context.Context, name string, args ...string) (domain.ExecResult, error) {
	if e.Host == "" {
		return domain.ExecResult{}, fmt.Errorf("ssh host not configured")
	}
	remoteParts := make([]string, 0, len(args)+1)
	remoteParts = append(remoteParts, ShellQuote(name))
	for _, a := range args {
		remoteParts = append(remoteParts, ShellQuote(a))
	}
	sshArgs := append(e.baseArgs(), strings.Join(remoteParts, " "))
	cmd := exec.CommandContext(ctx, "ssh", sshArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := domain.ExecResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, fmt.Errorf("ssh %s (%s): %w (%s)", e.Host, name, err, strings.TrimSpace(res.Stderr))
	}
	return res, nil
}

func (e *SSHExecutor) ReadFile(ctx context.Context, path string) (string, error) {
	res, err := e.Run(ctx, "cat", "--", path)
	if err != nil {
		return "", err
	}
	return res.Stdout, nil
}

func (e *SSHExecutor) WriteFile(ctx context.Context, path string, content string, mode uint32) error {
	if e.Host == "" {
		return fmt.Errorf("ssh host not configured")
	}
	if mode == 0 {
		mode = 0o640
	}
	// Stream file contents via stdin to avoid leaking content or quoting bugs in CLI args.
	remoteCmd := fmt.Sprintf("cat > %s && chmod %04o %s", ShellQuote(path), mode, ShellQuote(path))
	sshArgs := append(e.baseArgs(), remoteCmd)
	cmd := exec.CommandContext(ctx, "ssh", sshArgs...)
	cmd.Stdin = strings.NewReader(content)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ssh write %s: %w (%s)", path, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ShellQuote safely single-quotes an arbitrary argument for POSIX shells.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
