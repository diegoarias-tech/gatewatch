package slack

import (
	"fmt"

	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

const inviteHint = "invite the gatewatch app to the channel"

// APIError is a call Slack refused, carrying its error code, Slack's own explanation and what to do about it.
type APIError struct {
	Method string
	Code   string
	Detail string
}

func (e *APIError) Error() string {
	why := hint(e.Code)
	if why == "" {
		why = e.Detail
	}
	if why == "" {
		why = "unexpected Slack error"
	}
	return fmt.Sprintf("slack %s: %s: %s", e.Method, e.Code, why)
}

// Unwrap lets callers match notify.ErrNotInChannel with errors.Is.
func (e *APIError) Unwrap() error {
	if e.Code == "not_in_channel" {
		return notify.ErrNotInChannel
	}
	return nil
}

func hint(code string) string {
	switch code {
	case "not_in_channel":
		return inviteHint
	case "channel_not_found":
		return "check the channel ID, and invite the app if the channel is private"
	case "is_archived", "channel_is_archived":
		return "the channel is archived; pick another one"
	case "invalid_auth", "not_authed", "token_revoked", "token_expired", "account_inactive", "invalid_token":
		return "the bot token is invalid or revoked; reinstall the app and replace the token"
	case "missing_scope":
		return "the app lacks a scope; reinstall it from the gatewatch manifest"
	case "no_service", "no_service_id", "no_team", "team_disabled":
		return "the webhook URL was revoked; create a new one"
	case "message_not_found", "cant_update_message":
		return "the message to edit was deleted or is too old to edit"
	case "msg_too_long", "invalid_blocks", "invalid_payload", "invalid_attachments":
		return "Slack rejected the message layout; please report this as a gatewatch bug"
	case "ratelimited", "rate_limited":
		return "Slack is rate limiting; retry later"
	default:
		return ""
	}
}
