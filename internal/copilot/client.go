package copilot

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
)

func Headers(token string) http.Header {
	h := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}, "User-Agent": {"GitHubCopilotChat/0.38.2"},
		"Editor-Version": {"vscode/1.110.1"}, "Editor-Plugin-Version": {"copilot-chat/0.38.2"},
		"Copilot-Integration-Id": {"vscode-chat"}, "X-Github-Api-Version": {"2025-10-01"}}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	return h
}
func Do(clientSource *http.Client, ctx context.Context, method, address string, body []byte, h http.Header) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header = h.Clone()
	client := *clientSource
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(request)
}
func ReadResponse(response *http.Response, limit int64) ([]byte, error) {
	defer response.Body.Close()
	b, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("upstream response exceeds limit")
	}
	return b, err
}
