package domain

// CategoryPlanOnly is the category of the "plan only, nothing done" outcome: a
// command ran with --non-interactive but without --yes, so it printed what it
// would do and changed nothing. It is not a failure and not bad input.
const CategoryPlanOnly ErrorCategory = "plan_only"

// ExitCodePlanOnly is the process exit code of CategoryPlanOnly. It differs
// from 0 (done), 1 (failure), 2 (input error or cancelled) and 3 (sync skipped
// a repository).
const ExitCodePlanOnly = 4

// NewPlanOnlyError builds the plan-only outcome. plan is the same document the
// command prints for its plan (it travels in the JSON error envelope as
// details.plan, so an agent that only reads the envelope still gets it).
func NewPlanOnlyError(command string, plan any) *AppError {
	err := NewError(CategoryPlanOnly, ExitCodePlanOnly,
		"Plan only: nothing was changed ("+command+" ran with --non-interactive and without --yes).",
		"Show the plan to the user and, once they approve it, re-run the same command with --yes.", nil)
	if plan != nil {
		err.Details = map[string]any{"plan": plan}
	}
	return err
}
