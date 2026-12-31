package cdp

import "context"

// Product returns what the browser says it is, such as "Chrome/159.0.0.0". The
// text comes from whatever listens at the debugging port, so bound and clean it
// before showing it.
func (c *Client) Product(ctx context.Context) (string, error) {
	var version struct {
		Product string `json:"product"`
	}
	if err := c.send(ctx, "", "Browser.getVersion", nil, &version); err != nil {
		return "", c.browserErr(err)
	}
	return version.Product, nil
}
