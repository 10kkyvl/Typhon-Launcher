package account

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

func (c *Client) JSON(ctx context.Context, method, path string, in, out any) error {
	return c.sendJSON(ctx, "", method, path, in, out)
}

// JSONAs binds a multi-step operation to its original session. The token
// checked here is the one used for the request, even across a sign-in.
func (c *Client) JSONAs(ctx context.Context, expected, method, path string, in, out any) error {
	if expected == "" {
		return &Error{Code: CodeUnauthenticated, Status: http.StatusUnauthorized}
	}
	return c.sendJSON(ctx, expected, method, path, in, out)
}

func (c *Client) sendJSON(ctx context.Context, expected, method, path string, in, out any) error {
	tok, err := c.resolveToken()
	if err != nil {
		return err
	}
	if tok == "" || (expected != "" && tok != expected) {
		return &Error{Code: CodeUnauthenticated, Status: http.StatusUnauthorized}
	}

	var body io.Reader
	contentType := ""
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode %s %s body: %w", method, path, err)
		}
		body = bytes.NewReader(data)
		contentType = "application/json"
	}

	resp, err := c.do(ctx, method, path, body, contentType, c.httpClient, tok)
	if err != nil {
		return err
	}
	defer closeBody(resp)

	limited := io.LimitReader(resp.Body, maxResponseBodySize)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeError(resp.StatusCode, limited)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(limited).Decode(out); err != nil {
		return &Error{Code: CodeServer, Status: resp.StatusCode, cause: fmt.Errorf("decode %s %s response: %w", method, path, err)}
	}
	return nil
}
