package app

import (
	"errors"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// remoteStatusError turns the error of an origin lookup into the typed
// remote_error of a status repository. It reuses the verify-remote classifier
// (network, credentials) and git's own words, with URL credentials redacted.
func remoteStatusError(err error) *domain.RemoteError {
	if !errors.Is(err, domain.ErrFetchFailed) {
		out := &domain.RemoteError{Kind: domain.RemoteErrorNoOrigin, Message: "no origin remote to ask"}
		var appErr *domain.AppError
		if errors.As(err, &appErr) {
			out.Message = domain.RedactURLCredentials(appErr.Message)
		}
		return out
	}
	detail := ""
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		detail = appErr.Hint
		if i := strings.Index(detail, "git said: "); i >= 0 {
			detail = detail[i+len("git said: "):]
		}
		if i := strings.Index(detail, ". Nothing was created"); i >= 0 {
			detail = detail[:i]
		}
	}
	out := &domain.RemoteError{Kind: domain.RemoteErrorUnreachable, Message: "origin could not be queried", Hint: strings.TrimSpace(domain.RedactURLCredentials(detail))}
	switch classifyVerifyFailure(detail) {
	case domain.VerifyKindCredentials:
		out.Kind, out.Message = domain.VerifyKindCredentials, "origin refused access"
	case domain.VerifyKindNetwork:
		out.Kind, out.Message = domain.VerifyKindNetwork, "origin is unreachable"
	}
	return out
}
