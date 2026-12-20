package messages

import (
	"time"

	"github.com/whoamijas0n/lazyscale/internal/domain"
)

// SnapshotMsg delivers a newly fetched aggregate snapshot to the TUI.
type SnapshotMsg struct {
	Snapshot *domain.Snapshot
	Err      error
}

// TickMsg triggers periodic background polling.
type TickMsg struct {
	At time.Time
}

// SpinnerDelayMsg activates the spinner only if an async op still runs past 200ms.
type SpinnerDelayMsg struct {
	OpID int
}

// PingDoneMsg carries live Tailscale ping results.
type PingDoneMsg struct {
	Target  string
	Results []domain.PingResult
	Err     error
}

// NetCheckDoneMsg carries netcheck output.
type NetCheckDoneMsg struct {
	Result *domain.NetCheckResult
	Err    error
}

// ActionDoneMsg notifies the status bar of a completed action.
type ActionDoneMsg struct {
	Summary       string
	Err           error
	TriggerReload bool
}

// SSHFinishedMsg is emitted when tea.ExecProcess returns from an interactive SSH/pct session.
type SSHFinishedMsg struct {
	Target string
	Err    error
}

// PolicyDiffReadyMsg opens the severe diff-confirmation modal before pushing HuJSON changes.
type PolicyDiffReadyMsg struct {
	Title      string
	Diff       domain.PolicyDiff
	ETag       string
	Validation string
	Err        error
}

// OperationPlanReadyMsg opens the severe diff-confirmation modal before executing a Proxmox op.
type OperationPlanReadyMsg struct {
	Plan    domain.OperationPlan
	ApplyFn func() (domain.OperationResult, error)
	Err     error
}

// AuthKeyCreatedMsg delivers a newly created Tailscale/Headscale auth key.
type AuthKeyCreatedMsg struct {
	Key *domain.AuthKeyResult
	Err error
}
