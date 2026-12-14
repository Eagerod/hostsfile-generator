package cmd

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Eagerod/hostsfile-generator/pkg/daemon"
)

var VersionBuild string = "unstable-dev"

func Run() error {
	ip := flag.String("ingress-ip", "", "IP address of the NGINX Ingress Controller. At least one of --ingress-ip/--gateway-ip is required.")
	gatewayIp := flag.String("gateway-ip", "", "IP address of the Gateway frontend. Falls back to --ingress-ip when empty.")
	searchDomain := flag.String("search-domain", "", "Search domain to append to bare hostnames.")
	gateway := flag.String("gateway", "", "Gateway name (or namespace/name) to filter HTTPRoutes.")
	version := flag.Bool("v", false, "Print the version and exit.")

	flag.Parse()

	if *version == true {
		fmt.Println(VersionBuild)
		return nil
	}

	if (*ip == "" && *gatewayIp == "") || *searchDomain == "" {
		flag.Usage()
		return errors.New("Invalid configuration")
	}

	// If running in the cluster, pull the service account token, else, pull
	//   the values from an environment variable.
	daemonConfig, err := daemon.NewDaemonConfigInCluster(*ip, *gatewayIp, *searchDomain, *gateway)
	if err != nil {
		serverIp := os.Getenv("SERVER_IP")
		sat := os.Getenv("SERVICE_ACCOUNT_TOKEN")
		piholePodName := os.Getenv("PIHOLE_POD_NAME")

		daemonConfig, err = daemon.NewDaemonConfig(*ip, *gatewayIp, *searchDomain, serverIp, sat, piholePodName, *gateway)
		if err != nil {
			return err
		}
	}

	d := daemon.NewHostsFileDaemon(*daemonConfig)
	d.Run()
	return nil
}
