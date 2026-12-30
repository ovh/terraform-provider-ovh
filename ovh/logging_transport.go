package ovh

import (
	"net/http"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/logging"
)

// The SDK logs full requests and responses, including any secrets echoed by the API.
// Mark sensitive calls on their context so concurrent requests keep their own logging.
type skipHTTPLogging struct{}

type loggingTransport struct {
	next   http.RoundTripper
	logged http.RoundTripper
}

func newLoggingTransport(next http.RoundTripper) http.RoundTripper {
	return &loggingTransport{next: next, logged: logging.NewTransport("OVH", next)}
}

func (t *loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Context().Value(skipHTTPLogging{}) == true {
		return t.next.RoundTrip(req)
	}
	return t.logged.RoundTrip(req)
}
