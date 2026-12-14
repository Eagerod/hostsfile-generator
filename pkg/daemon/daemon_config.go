package daemon

import (
	"errors"
	"log"
	"os"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// Everything needed to control what the daemon executes against.
type DaemonConfig struct {
	RestConfig          *rest.Config
	KubernetesClientSet *kubernetes.Clientset

	PiholePodName string
	IngressIp     string
	GatewayIp     string
	SearchDomain  string
	Gateway       string
}

// resolveGatewayIp returns the IP Gateway-derived entries (HTTPRoutes) should
// use. When --gateway-ip is empty, it intentionally falls back to --ingress-ip,
// with a warning so the divergence between ingress and gateway entries is not
// silent.
func resolveGatewayIp(ingressIp, gatewayIp string) string {
	if gatewayIp != "" {
		return gatewayIp
	}
	if ingressIp != "" {
		log.Printf("WARNING: --gateway-ip is empty; falling back to --ingress-ip for Gateway API HTTPRoute entries. Set --gateway-ip when the Gateway frontend has its own load balancer.")
	}
	return ingressIp
}

// Assumes that this is running in the same pod as the pihole.
// Uses the pod's own hostname to find the pod's name.
func NewDaemonConfigInCluster(ingressIp string, gatewayIp string, searchDomain string, gateway string) (*DaemonConfig, error) {
	if _, err := os.Stat("/var/run/secrets/kubernetes.io/serviceaccount/token"); os.IsNotExist(err) {
		return nil, errors.New("cannot find service account token. Maybe it hasn't been attached?")
	}

	config, err := rest.InClusterConfig()
	if err != nil {
		return nil, err
	}

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, err
	}

	hostname, err := os.Hostname()
	if err != nil {
		return nil, err
	}

	daemonConfig := DaemonConfig{config, clientset, hostname, ingressIp, resolveGatewayIp(ingressIp, gatewayIp), searchDomain, gateway}
	return &daemonConfig, nil
}

func NewDaemonConfig(ingressIp, gatewayIp, searchDomain, clusterIp, bearerToken, piholePodName, gateway string) (*DaemonConfig, error) {
	if ingressIp == "" && gatewayIp == "" {
		return nil, errors.New("at least one of --ingress-ip or --gateway-ip must be provided")
	}

	if clusterIp == "" {
		return nil, errors.New("kubernetes API server host must be provided")
	}

	config := &rest.Config{}
	err := rest.SetKubernetesDefaults(config)
	if err != nil {
		return nil, err
	}

	groupVersion := schema.GroupVersion{}
	url, str, err := rest.DefaultServerURL(clusterIp, "v1", groupVersion, true)
	if err != nil {
		return nil, err
	}

	config.Host = url.String()
	config.APIPath = str
	config.BearerToken = bearerToken
	config.TLSClientConfig.Insecure = true

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, err
	}

	daemonConfig := DaemonConfig{config, clientset, piholePodName, ingressIp, resolveGatewayIp(ingressIp, gatewayIp), searchDomain, gateway}
	return &daemonConfig, nil
}
