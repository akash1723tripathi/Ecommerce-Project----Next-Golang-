package graphql

import (
	"log"

	"github.com/vektah/gqlparser/v2/gqlerror"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Error codes sent in GraphQL `extensions.code`, so clients can branch on them
// (e.g. refresh the session on UNAUTHENTICATED).
const (
	codeBadUserInput    = "BAD_USER_INPUT"
	codeUnauthenticated = "UNAUTHENTICATED"
	codeForbidden       = "FORBIDDEN"
	codeNotFound        = "NOT_FOUND"
	codeConflict        = "CONFLICT"
	// FAILED_PRECONDITION: e.g. not enough stock, or a status change the
	// order's lifecycle does not allow.
	codeFailedPrecondition = "FAILED_PRECONDITION"
	codeUnavailable        = "SERVICE_UNAVAILABLE"
	codeInternal           = "INTERNAL_SERVER_ERROR"
)

func gqlError(code, message string) *gqlerror.Error {
	return &gqlerror.Error{Message: message, Extensions: map[string]any{"code": code}}
}

func errUnauthenticated(message string) *gqlerror.Error {
	return gqlError(codeUnauthenticated, message)
}

func errForbidden() *gqlerror.Error {
	return gqlError(codeForbidden, "you do not have permission to do this")
}

func errBadInput(message string) *gqlerror.Error {
	return gqlError(codeBadUserInput, message)
}

// fromGRPC turns an error from a backend service into a client-safe GraphQL
// error. Messages of internal failures are logged, not returned.
func fromGRPC(err error) *gqlerror.Error {
	st, ok := status.FromError(err)
	if !ok {
		log.Printf("gateway: non-gRPC error: %v", err)
		return gqlError(codeInternal, "internal error")
	}
	switch st.Code() {
	case codes.InvalidArgument:
		return gqlError(codeBadUserInput, st.Message())
	case codes.Unauthenticated:
		return gqlError(codeUnauthenticated, st.Message())
	case codes.PermissionDenied:
		return gqlError(codeForbidden, st.Message())
	case codes.NotFound:
		return gqlError(codeNotFound, st.Message())
	case codes.AlreadyExists, codes.Aborted:
		return gqlError(codeConflict, st.Message())
	case codes.FailedPrecondition:
		// e.g. out of stock, or an order status change that is not allowed.
		return gqlError(codeFailedPrecondition, st.Message())
	case codes.Unavailable, codes.DeadlineExceeded:
		return gqlError(codeUnavailable, "service temporarily unavailable, please retry")
	default:
		log.Printf("gateway: backend error: %v", err)
		return gqlError(codeInternal, "internal error")
	}
}
