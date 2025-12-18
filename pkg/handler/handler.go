package handler

// Handler interface and implementation
// TODO: Implement AuthN, AuthZ, Transform handlers here

import (
	"context"

	"github.com/arvindh123/mproxy-v2/pkg/plugin"
)

// Example handler
type AuthNHandler struct{}

func (h *AuthNHandler) Name() string {
	return "authn"
}

func (h *AuthNHandler) HandleInbound(ctx context.Context, msg *plugin.Message) (*plugin.Message, error) {
	// TODO: Implement authentication logic
	// 1. Extract credentials from msg.Headers or msg.Payload
	// 2. Verify with authentication service
	// 3. Add user info to msg.Metadata
	// 4. Return msg or nil to reject
	return msg, nil
}

func (h *AuthNHandler) HandleOutbound(ctx context.Context, msg *plugin.Message) (*plugin.Message, error) {
	// Usually no processing needed for outbound in authn
	return msg, nil
}
