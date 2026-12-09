package daemon

import (
	"errors"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/Eagerod/hostsfile-generator/pkg/hostsfile"
)

type DaemonHTTPRouteMonitor struct {
	ingressIp     string
	searchDomain  string
	parentGateway string
}

func NewDaemonHTTPRouteMonitor(ingressIp, searchDomain, parentGateway string) *DaemonHTTPRouteMonitor {
	return &DaemonHTTPRouteMonitor{
		ingressIp:     ingressIp,
		searchDomain:  searchDomain,
		parentGateway: parentGateway,
	}
}

func (d *DaemonHTTPRouteMonitor) Name() string {
	return "httproute"
}

func (d *DaemonHTTPRouteMonitor) ValidateResource(obj interface{}) (string, error) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return "", errors.New("failed to get httproute from provided object")
	}

	namespace := u.GetNamespace()
	name := u.GetName()
	objectId := fmt.Sprintf("gateway.networking.k8s.io/v1.httproute/%s/%s", namespace, name)

	// If parentGateway filter is configured, check parentRefs
	if d.parentGateway != "" {
		parentRefs, found, err := unstructured.NestedSlice(u.Object, "spec", "parentRefs")
		if err != nil || !found || len(parentRefs) == 0 {
			return objectId, fmt.Errorf("skipping httproute (%s) because it has no parentRefs", objectId)
		}

		matched := false
		for _, ref := range parentRefs {
			refMap, ok := ref.(map[string]interface{})
			if !ok {
				continue
			}

			refName, _, _ := unstructured.NestedString(refMap, "name")
			refNamespace, _, _ := unstructured.NestedString(refMap, "namespace")
			if refNamespace == "" {
				refNamespace = namespace
			}

			// parentGateway can be specified as "name" or "namespace/name"
			var targetNs, targetName string
			if parts := strings.Split(d.parentGateway, "/"); len(parts) == 2 {
				targetNs = parts[0]
				targetName = parts[1]
			} else {
				targetName = d.parentGateway
			}

			if targetNs != "" {
				if refNamespace == targetNs && refName == targetName {
					matched = true
					break
				}
			} else {
				if refName == targetName {
					matched = true
					break
				}
			}
		}

		if !matched {
			return objectId, fmt.Errorf("skipping httproute (%s) because it does not reference gateway %s", objectId, d.parentGateway)
		}
	}

	hostnames, found, err := unstructured.NestedStringSlice(u.Object, "spec", "hostnames")
	if err != nil || !found || len(hostnames) == 0 {
		return objectId, fmt.Errorf("skipping httproute (%s) because it has no hostnames", objectId)
	}

	return objectId, nil
}

func (d *DaemonHTTPRouteMonitor) GetResourceHostsEntry(obj interface{}) hostsfile.HostsEntry {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		panic("Failed to get HTTPRoute from pre-validated type.")
	}

	hostnamesSlice, _, err := unstructured.NestedStringSlice(u.Object, "spec", "hostnames")
	if err != nil {
		panic(fmt.Sprintf("Failed to get hostnames from HTTPRoute: %v", err))
	}

	hostnames := make([]string, 0, len(hostnamesSlice))
	for _, host := range hostnamesSlice {
		if strings.HasSuffix(host, d.searchDomain) {
			hostnames = append(hostnames, host+".")
		} else {
			hostnames = append(hostnames, host)
		}
	}

	he := hostsfile.NewHostsEntry(d.ingressIp, hostnames)
	return *he
}
