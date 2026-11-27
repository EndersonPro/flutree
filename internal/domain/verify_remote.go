package domain

// VerifyRemoteSchema is the schema identifier of the verify-remote JSON output.
const VerifyRemoteSchema = "flutree.verify_remote/v1"

// Step names and statuses of a verify-remote run.
const (
	VerifyStepCopy    = "copy"
	VerifyStepPubGet  = "pub_get"
	VerifyStepAnalyze = "analyze"

	VerifyStatusPassed  = "passed"
	VerifyStatusFailed  = "failed"
	VerifyStatusSkipped = "skipped"

	// VerifyKindNetwork and VerifyKindCredentials classify a failed step whose
	// output points at the network or at git credentials.
	VerifyKindNetwork     = "network"
	VerifyKindCredentials = "credentials"
	VerifyKindInterrupted = "interrupted"
)

// VerifyRemoteInput selects the workspace to verify.
type VerifyRemoteInput struct {
	Name    string
	Analyze bool
}

// VerifyCommandResult is the outcome of one external command.
type VerifyCommandResult struct {
	// Command is the command line that ran, for reports.
	Command string
	// Output is the combined stdout and stderr (possibly truncated to its tail).
	Output string
	// ExitCode is the process exit code, or -1 when it did not run to the end.
	ExitCode int
	// Err is nil when the command succeeded.
	Err error
}

// VerifyRemoteStep is one stage of the verification.
type VerifyRemoteStep struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Command string `json:"command,omitempty"`
	// ExitCode is set for steps that ran a command.
	ExitCode *int `json:"exit_code,omitempty"`
	// OutputTail is the bounded tail of the tool output, URL credentials redacted.
	OutputTail      string `json:"output_tail,omitempty"`
	OutputTruncated bool   `json:"output_truncated,omitempty"`
	Message         string `json:"message,omitempty"`
	// Kind classifies a failure: network, credentials or interrupted.
	Kind string `json:"kind,omitempty"`
}

// VerifyRemoteIntegrity is the proof that the workspace was left untouched:
// `git status --porcelain` and the bytes of every pubspec_overrides.yaml are
// compared before and after.
type VerifyRemoteIntegrity struct {
	Unchanged bool `json:"unchanged"`
	// Checked lists the worktrees that were compared.
	Checked     []string `json:"checked"`
	Differences []string `json:"differences,omitempty"`
}

// VerifyRemoteResult is the report of `flutree verify-remote`.
type VerifyRemoteResult struct {
	Schema    string             `json:"schema"`
	Workspace string             `json:"workspace"`
	Root      string             `json:"root"`
	Tool      PubTool            `json:"tool,omitempty"`
	Analyze   bool               `json:"analyze"`
	OK        bool               `json:"ok"`
	Steps     []VerifyRemoteStep `json:"steps"`
	// Warnings lists path dependencies that point outside the repository and
	// other caveats of the temporary copy.
	Warnings []string `json:"warnings,omitempty"`
	// TempDir is the temporary copy used; TempDirRemoved says it is gone.
	TempDir        string                `json:"temp_dir,omitempty"`
	TempDirRemoved bool                  `json:"temp_dir_removed"`
	Worktree       VerifyRemoteIntegrity `json:"worktree"`
}
