package vultr

import (
	"context"
	"net/http"
)

type apiStatusKey struct{}

// withAPIStatus returns a context for one govultr call and a pointer that holds
// the HTTP status of its response, or 0 if there was none. govultr returns a nil
// response with every error, so the status is not available from the call itself.
func withAPIStatus(ctx context.Context) (callCtx context.Context, status *int) {
	status = new(int)
	return context.WithValue(ctx, apiStatusKey{}, status), status
}

// recordAPIStatus is the govultr request callback that fills in withAPIStatus.
func recordAPIStatus(req *http.Request, resp *http.Response) {
	if status, ok := req.Context().Value(apiStatusKey{}).(*int); ok && resp != nil {
		*status = resp.StatusCode
	}
}
