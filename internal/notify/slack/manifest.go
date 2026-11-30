package slack

import (
	"encoding/json"
	"net/url"
)

// Manifest returns the Slack app manifest gatewatch needs.
func Manifest() map[string]any {
	return map[string]any{
		"display_information": map[string]any{
			"name":        "gatewatch",
			"description": "Alerts on SSH logins, sudo and what a session changes",
		},
		"features": map[string]any{
			"bot_user": map[string]any{"display_name": "gatewatch", "always_online": false},
		},
		"oauth_config": map[string]any{
			"scopes": map[string]any{"bot": []string{"chat:write", "channels:read", "groups:read"}},
		},
		"settings": map[string]any{
			"org_deploy_enabled":     false,
			"socket_mode_enabled":    false,
			"token_rotation_enabled": false,
		},
	}
}

// CreateAppURL returns the link that opens Slack's create-app page prefilled with Manifest.
func CreateAppURL() string {
	b, _ := json.Marshal(Manifest())
	return "https://api.slack.com/apps?new_app=1&manifest_json=" + url.QueryEscape(string(b))
}
