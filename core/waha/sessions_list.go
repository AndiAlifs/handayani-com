package waha

import "net/http"

// ListSessions is the cheapest authenticated reachability probe: unlike
// GetSession it succeeds against a healthy WAHA that has no session yet, which
// is exactly the state a "test this connection" check needs to report as OK.
func (c *Client) ListSessions() ([]SessionInfo, error) {
	var out []SessionInfo
	err := c.do(http.MethodGet, "/api/sessions", nil, &out)
	return out, err
}
