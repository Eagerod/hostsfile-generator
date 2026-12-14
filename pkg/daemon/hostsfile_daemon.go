package daemon

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"syscall"
	"time"

	schema "k8s.io/apimachinery/pkg/runtime/schema"
	dynamic "k8s.io/client-go/dynamic"
	dynamicinformer "k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/tools/cache"

	"github.com/Eagerod/hostsfile-generator/pkg/hostsfile"
	"github.com/Eagerod/hostsfile-generator/pkg/interrupt"
)

type DaemonResourceValidator interface {
	Name() string

	ValidateResource(obj interface{}) (string, error)
	GetResourceHostsEntry(obj interface{}) hostsfile.HostsEntry
}

type DaemonResourceMonitor interface {
	DaemonResourceValidator

	Informer(sif informers.SharedInformerFactory) cache.SharedInformer
}

type HostsFileDaemon struct {
	config         DaemonConfig
	hostsfile      hostsfile.IHostsFile
	updatesChannel chan bool
}

type IHostsFileDaemon interface {
	Run()

	Monitor(drm DaemonResourceMonitor)
	MonitorInformer(drv DaemonResourceValidator, informer cache.SharedInformer, start func(stop <-chan struct{}))

	InformerAddFunc(drv DaemonResourceValidator) func(obj interface{})
	InformerDeleteFunc(drv DaemonResourceValidator) func(obj interface{})
	InformerUpdateFunc(drv DaemonResourceValidator) func(oldObj, newObj interface{})
}

func NewHostsFileDaemon(config DaemonConfig) *HostsFileDaemon {
	hfd := HostsFileDaemon{
		config,
		hostsfile.NewConcurrentHostsFile(),
		make(chan bool, 100),
	}
	return &hfd
}

func (hfd *HostsFileDaemon) Run() {
	defer close(hfd.updatesChannel)

	serverVersion, _ := hfd.config.KubernetesClientSet.Discovery().ServerVersion()
	if serverVersion == nil {
		fmt.Fprintf(os.Stderr, "Failed to get server version\n")
		os.Exit(1)
	}

	serverMajor, _ := strconv.Atoi(serverVersion.Major)
	serverMinor, _ := strconv.Atoi(serverVersion.Minor)

	go hfd.performUpdates()

	for _, monitor := range hfd.IngressMonitors(serverMajor, serverMinor) {
		go hfd.Monitor(monitor)
	}
	go hfd.Monitor(&DaemonServiceMonitor{hfd.config.SearchDomain})

	if hfd.supportsHTTPRoutes() {
		go hfd.MonitorHTTPRoute()
	}

	go hfd.updateAfterInterval(time.Second * 60)

	interrupt.WaitForAnySignal(syscall.SIGINT, syscall.SIGTERM)
}

// IngressMonitors returns the Ingress monitors to run for this configuration.
// There are none when --ingress-ip is empty: without an Ingress frontend IP,
// every Ingress rule would produce a hosts entry with an empty IP, so Ingress
// monitoring is disabled and only Gateway-derived entries are published.
func (hfd *HostsFileDaemon) IngressMonitors(serverMajor, serverMinor int) []DaemonResourceMonitor {
	if hfd.config.IngressIp == "" {
		return nil
	}

	monitors := []DaemonResourceMonitor{
		&DaemonIngressMonitor{hfd.config.IngressIp, hfd.config.SearchDomain},
	}

	// If the server is running a newer version of k8s, don't monitor
	//   deprecated resources.
	if serverMajor == 1 && serverMinor < 22 {
		monitors = append(monitors, &DaemonBetaIngressMonitor{hfd.config.IngressIp, hfd.config.SearchDomain})
	}
	return monitors
}

func (hfd *HostsFileDaemon) Monitor(drm DaemonResourceMonitor) {
	// Resync every minute, just in case something somehow gets missed.
	informerFactory := informers.NewSharedInformerFactory(hfd.config.KubernetesClientSet, time.Minute)
	hfd.MonitorInformer(drm, drm.Informer(informerFactory), func(stop <-chan struct{}) {
		informerFactory.Start(stop)
		informerFactory.WaitForCacheSync(stop)
	})
}

func (hfd *HostsFileDaemon) supportsHTTPRoutes() bool {
	apiResourceList, err := hfd.config.KubernetesClientSet.Discovery().ServerResourcesForGroupVersion("gateway.networking.k8s.io/v1")
	if err != nil || apiResourceList == nil {
		return false
	}

	for _, resource := range apiResourceList.APIResources {
		if resource.Name == "httproutes" {
			return true
		}
	}
	return false
}

func (hfd *HostsFileDaemon) MonitorHTTPRoute() {
	dynamicClient, err := dynamic.NewForConfig(hfd.config.RestConfig)
	if err != nil {
		log.Printf("Failed to create dynamic client for HTTPRoutes: %v\n", err)
		return
	}

	gvr := schema.GroupVersionResource{
		Group:    "gateway.networking.k8s.io",
		Version:  "v1",
		Resource: "httproutes",
	}

	dynFactory := dynamicinformer.NewDynamicSharedInformerFactory(dynamicClient, time.Minute)
	informer := dynFactory.ForResource(gvr).Informer()

	dhrm := NewDaemonHTTPRouteMonitor(hfd.config.GatewayIp, hfd.config.SearchDomain, hfd.config.Gateway)
	hfd.MonitorInformer(dhrm, informer, func(stop <-chan struct{}) {
		dynFactory.Start(stop)
		dynFactory.WaitForCacheSync(stop)
	})
}

func (hfd *HostsFileDaemon) MonitorInformer(drv DaemonResourceValidator, informer cache.SharedInformer, start func(stop <-chan struct{})) {
	informer.AddEventHandler(
		cache.ResourceEventHandlerFuncs{
			AddFunc:    hfd.InformerAddFunc(drv),
			DeleteFunc: hfd.InformerDeleteFunc(drv),
			UpdateFunc: hfd.InformerUpdateFunc(drv),
		},
	)

	stop := make(chan struct{})
	start(stop)
}

func (hfd *HostsFileDaemon) InformerAddFunc(drv DaemonResourceValidator) func(obj interface{}) {
	return func(obj interface{}) {
		objectId, err := drv.ValidateResource(obj)
		if err != nil {
			return
		}

		if hfd.hostsfile.SetHostsEntry(objectId, drv.GetResourceHostsEntry(obj)) {
			log.Printf("Creating entry for %s: %s\n", drv.Name(), objectId)
			hfd.updatesChannel <- true
		}
	}
}

func (hfd *HostsFileDaemon) InformerDeleteFunc(drv DaemonResourceValidator) func(obj interface{}) {
	return func(obj interface{}) {
		objectId, err := drv.ValidateResource(obj)
		if err != nil {
			return
		}

		if hfd.hostsfile.RemoveHostsEntry(objectId) {
			log.Printf("Remove entry for %s: %s\n", drv.Name(), objectId)
			hfd.updatesChannel <- true
		}
	}
}

func (hfd *HostsFileDaemon) InformerUpdateFunc(drv DaemonResourceValidator) func(oldObj, newObj interface{}) {
	return func(oldObj, newObj interface{}) {
		objectId, err := drv.ValidateResource(newObj)
		if err != nil {
			if objectId != "" && hfd.hostsfile.RemoveHostsEntry(objectId) {
				log.Printf("Removing outdated entry %s: %s\n", drv.Name(), objectId)
				hfd.updatesChannel <- true
			}
			return
		}

		if hfd.hostsfile.SetHostsEntry(objectId, drv.GetResourceHostsEntry(newObj)) {
			log.Printf("Updating entry for %s: %s\n", drv.Name(), objectId)
			hfd.updatesChannel <- true
		}
	}
}

func (hfd *HostsFileDaemon) performUpdates() {
	lastUpdate := time.Now()
	for range hfd.updatesChannel {
		// Check the length of the channel before doing anything.
		// If there are more items in it, just let the next iteration
		//    handle the update.
		if len(hfd.updatesChannel) >= 1 {
			continue
		}

		hostsfile := hfd.hostsfile.String()
		// If the last update was more than 60 seconds ago, write this one
		//   immediately
		if time.Since(lastUpdate).Minutes() >= 1 {
			log.Println("Last update was more than 1 minute ago. Updating immediately.")
			err := WriteHostsFileAndRestartPihole(hfd.config.RestConfig, hfd.config.KubernetesClientSet, hfd.config.PiholePodName, hostsfile)
			if err != nil {
				log.Fatal(err)
			}
			lastUpdate = time.Now()
			continue
		}

		// Wait 3 seconds.
		log.Println("Waiting 1 seconds before attempting hostsfile update.")
		time.Sleep(time.Second * 1)
		if len(hfd.updatesChannel) >= 1 {
			log.Println("Aborting hostsfile update. Newer hostsfile is pending.")
			continue
		}

		err := WriteHostsFileAndRestartPihole(hfd.config.RestConfig, hfd.config.KubernetesClientSet, hfd.config.PiholePodName, hostsfile)
		if err != nil {
			log.Fatal(err)
		}
		lastUpdate = time.Now()
	}
}

func (hfd *HostsFileDaemon) updateAfterInterval(delay time.Duration) {
	time.Sleep(delay)
	log.Println("Forcing update to ensure consistency")
	hfd.updatesChannel <- true
}
