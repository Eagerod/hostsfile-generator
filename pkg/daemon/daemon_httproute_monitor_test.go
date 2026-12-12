package daemon

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/Eagerod/hostsfile-generator/pkg/hostsfile"
)

func validTestHTTPRoute() *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata": map[string]interface{}{
				"namespace": "default",
				"name":      "some-route",
			},
			"spec": map[string]interface{}{
				"parentRefs": []interface{}{
					map[string]interface{}{
						"group":     "gateway.networking.k8s.io",
						"kind":      "Gateway",
						"name":      "my-gateway",
						"namespace": "default",
					},
				},
				"hostnames": []interface{}{
					"some-route.internal.aleemhaji.com",
				},
			},
		},
	}
}

func TestDaemonConfigGatewayAndIngressIpAreSeparate(t *testing.T) {
	// When both flags are set, HTTPRoute entries carry the gateway IP while
	// Ingress entries carry the ingress IP.
	restore := captureLogOutput(&bytes.Buffer{})
	defer restore()

	dc, err := NewDaemonConfig("10.0.0.1", "10.0.0.2", "internal.aleemhaji.com", "1.2.3.4", "token", "pihole", "")
	assert.NoError(t, err)
	assert.Equal(t, "10.0.0.1", dc.IngressIp)
	assert.Equal(t, "10.0.0.2", dc.GatewayIp)

	drm := NewDaemonHTTPRouteMonitor(dc.GatewayIp, "internal.aleemhaji.com", "")
	httpEntry := drm.GetResourceHostsEntry(validTestHTTPRoute())
	assert.Contains(t, (&httpEntry).String(), "10.0.0.2")

	im := &DaemonIngressMonitor{dc.IngressIp, "internal.aleemhaji.com"}
	ingressEntry := im.GetResourceHostsEntry(validTestIngress())
	assert.Contains(t, (&ingressEntry).String(), "10.0.0.1")
}

func TestDaemonHTTPRouteMonitorName(t *testing.T) {
	drm := NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "")
	assert.Equal(t, "httproute", drm.Name())
}

func TestDaemonHTTPRouteMonitorValidateResource(t *testing.T) {
	drm := NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "")
	route := validTestHTTPRoute()

	objectId, err := drm.ValidateResource(route)
	assert.NoError(t, err)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)
}

func TestDaemonHTTPRouteMonitorValidateResourceNotUnstructured(t *testing.T) {
	drm := NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "")

	objectId, err := drm.ValidateResource("invalid-type")
	assert.Equal(t, "", objectId)
	assert.EqualError(t, err, "failed to get httproute from provided object")
}

func TestDaemonHTTPRouteMonitorValidateResourceEmptyHostnames(t *testing.T) {
	drm := NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "")
	route := validTestHTTPRoute()
	route.Object["spec"].(map[string]interface{})["hostnames"] = []interface{}{}

	objectId, err := drm.ValidateResource(route)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)
	assert.EqualError(t, err, "skipping httproute (gateway.networking.k8s.io/v1.httproute/default/some-route) because it has no hostnames")
}

func TestDaemonHTTPRouteMonitorValidateResourceMissingHostnames(t *testing.T) {
	drm := NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "")
	route := validTestHTTPRoute()
	delete(route.Object["spec"].(map[string]interface{}), "hostnames")

	objectId, err := drm.ValidateResource(route)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)
	assert.EqualError(t, err, "skipping httproute (gateway.networking.k8s.io/v1.httproute/default/some-route) because it has no hostnames")
}

func TestDaemonHTTPRouteMonitorFilterGateway(t *testing.T) {
	// Filter matching gateway name
	drm := NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "my-gateway")
	route := validTestHTTPRoute()

	objectId, err := drm.ValidateResource(route)
	assert.NoError(t, err)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)

	// Filter matching gateway namespace/name
	drm = NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "default/my-gateway")
	objectId, err = drm.ValidateResource(route)
	assert.NoError(t, err)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)

	// Filter not matching gateway name
	drm = NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "other-gateway")
	objectId, err = drm.ValidateResource(route)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)
	assert.EqualError(t, err, "skipping httproute (gateway.networking.k8s.io/v1.httproute/default/some-route) because it does not reference gateway other-gateway")

	// Filter not matching gateway namespace
	drm = NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "other-ns/my-gateway")
	objectId, err = drm.ValidateResource(route)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)
	assert.EqualError(t, err, "skipping httproute (gateway.networking.k8s.io/v1.httproute/default/some-route) because it does not reference gateway other-ns/my-gateway")

	// Filter when route has no parentRefs
	drm = NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "my-gateway")
	routeNoParents := validTestHTTPRoute()
	delete(routeNoParents.Object["spec"].(map[string]interface{}), "parentRefs")
	objectId, err = drm.ValidateResource(routeNoParents)
	assert.Equal(t, "gateway.networking.k8s.io/v1.httproute/default/some-route", objectId)
	assert.EqualError(t, err, "skipping httproute (gateway.networking.k8s.io/v1.httproute/default/some-route) because it has no parentRefs")
}

func TestDaemonHTTPRouteMonitorGetResourceHostsEntry(t *testing.T) {
	drm := NewDaemonHTTPRouteMonitor("192.168.1.1", "internal.aleemhaji.com", "")
	route := validTestHTTPRoute()

	// With searchDomain match -> appended with "."
	e := hostsfile.NewHostsEntry("192.168.1.1", []string{"some-route.internal.aleemhaji.com."})
	he := drm.GetResourceHostsEntry(route)
	assert.Equal(t, *e, he)

	// Without searchDomain match
	route.Object["spec"].(map[string]interface{})["hostnames"] = []interface{}{
		"some-route.external.com",
	}
	e = hostsfile.NewHostsEntry("192.168.1.1", []string{"some-route.external.com"})
	he = drm.GetResourceHostsEntry(route)
	assert.Equal(t, *e, he)
}
