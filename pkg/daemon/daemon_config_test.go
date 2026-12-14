package daemon

import (
	"bytes"
	"log"
	"testing"

	"github.com/stretchr/testify/assert"
)

// captureLogOutput redirects the standard logger into buf for the duration of
// the test.
func captureLogOutput(buf *bytes.Buffer) func() {
	prev := log.Writer()
	log.SetOutput(buf)
	return func() { log.SetOutput(prev) }
}

func TestResolveGatewayIpFallsBackToIngressIp(t *testing.T) {
	// Empty gateway IP falls back to the ingress IP (with a warning).
	var buf bytes.Buffer
	restore := captureLogOutput(&buf)
	defer restore()

	assert.Equal(t, "192.168.1.1", resolveGatewayIp("192.168.1.1", ""))
	assert.Contains(t, buf.String(), "--gateway-ip is empty")
}

func TestResolveGatewayIpUsesGatewayIp(t *testing.T) {
	// Gateway IP set explicitly: no fallback, no warning.
	var buf bytes.Buffer
	restore := captureLogOutput(&buf)
	defer restore()

	assert.Equal(t, "192.168.2.2", resolveGatewayIp("192.168.1.1", "192.168.2.2"))
	assert.NotContains(t, buf.String(), "--gateway-ip is empty")
}

func TestNewDaemonConfigGatewayOnly(t *testing.T) {
	// Gateway-only: ingress IP is no longer strictly required.
	restore := captureLogOutput(&bytes.Buffer{})
	defer restore()

	dc, err := NewDaemonConfig("", "192.168.2.2", "internal.aleemhaji.com", "1.2.3.4", "token", "pihole", "")
	assert.NoError(t, err)
	assert.Equal(t, "192.168.2.2", dc.GatewayIp)
	assert.Equal(t, "", dc.IngressIp)
}

func TestNewDaemonConfigRequiresAtLeastOneIp(t *testing.T) {
	_, err := NewDaemonConfig("", "", "internal.aleemhaji.com", "1.2.3.4", "token", "pihole", "")
	assert.EqualError(t, err, "at least one of --ingress-ip or --gateway-ip must be provided")
}
