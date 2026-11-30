package system

import (
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// UnitName is the systemd unit gatewatch runs as.
const UnitName = "gatewatch.service"

//go:embed gatewatch.service
var unitFile string

// UnitFile returns the hardened systemd unit, the same file the packages ship.
func UnitFile() string { return unitFile }

// CredentialsDropIn returns the drop-in that passes the Slack secret named secret by LoadCredential=.
func CredentialsDropIn(credentialDir, secret string) string {
	return fmt.Sprintf("[Service]\nLoadCredential=%s:%s/%s\n", secret, credentialDir, secret)
}

// EnvironmentDropIn returns the drop-in that sets env in the service's environment, in key order.
func EnvironmentDropIn(env map[string]string) string {
	var b strings.Builder
	b.WriteString("[Service]\n")
	for _, k := range slices.Sorted(maps.Keys(env)) {
		fmt.Fprintf(&b, "Environment=%s=%s\n", k, env[k])
	}
	return b.String()
}
