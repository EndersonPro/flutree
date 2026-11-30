package main

import (
	"errors"
	"os"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/runtime"
)

func main() {
	state := &cliState{}
	root := newRootCmd(state)
	err := toAppError(root.Execute(), state)
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		exitPlanOnly(appErr, jsonRequested(root, os.Args[1:]))
	}
	runtime.ExitOnErrorJSON(err, jsonRequested(root, os.Args[1:]))
}
