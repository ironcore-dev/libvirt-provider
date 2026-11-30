// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/digitalocean/go-libvirt"
	iriv1alpha1 "github.com/ironcore-dev/ironcore/iri/apis/machine/v1alpha1"
	"github.com/ironcore-dev/ironcore/iri/remote/machine"
	"github.com/ironcore-dev/libvirt-provider/api"
	"github.com/ironcore-dev/libvirt-provider/cmd/libvirt-provider/app"
	libvirtutils "github.com/ironcore-dev/libvirt-provider/internal/libvirt/utils"
	"github.com/ironcore-dev/libvirt-provider/internal/networkinterfaceplugin"
	"github.com/ironcore-dev/provider-utils/eventutils/recorder"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

const (
	eventuallyTimeout              = 80 * time.Second
	pollingInterval                = 50 * time.Millisecond
	gracefulShutdownTimeout        = 60 * time.Second
	resyncGarbageCollectorInterval = 5 * time.Second
	consistentlyDuration           = 1 * time.Second
	probeEveryInterval             = 2 * time.Second
	machineClassx3xlarge           = "x3-xlarge"
	machineClassx2medium           = "x2-medium"
	osImage                        = "ghcr.io/ironcore-dev/gardenlinux/gardener:2150.4.0-kvm"
	emptyDiskSize                  = 1024 * 1024 * 1024
	baseURL                        = "http://localhost:20251"
	streamingAddress               = "127.0.0.1:20251"
	healthCheckAddress             = "127.0.0.1:20252"
	metricsAddress                 = "" // disable metrics server for integration tests
	machineEventMaxEvents          = 1000
	machineEventTTL                = 10 * time.Second
	machineEventResyncInterval     = 2 * time.Second
)

var (
	machineClient      iriv1alpha1.MachineRuntimeClient
	libvirtConn        *libvirt.Libvirt
	machineClassesFile *os.File
	tempDir            string
	cephMonitors       = os.Getenv("CEPH_MONITORS")
	cephImage          = os.Getenv("CEPH_IMAGE")
	cephUsername       = os.Getenv("CEPH_USERNAME")
	cephUserkey        = os.Getenv("CEPH_USERKEY")
	appOpts            app.Options
	stopApp            context.CancelFunc
	appDone            chan error
)

func TestServer(t *testing.T) {
	SetDefaultConsistentlyPollingInterval(pollingInterval)
	SetDefaultEventuallyPollingInterval(pollingInterval)
	SetDefaultEventuallyTimeout(eventuallyTimeout)
	SetDefaultConsistentlyDuration(consistentlyDuration)

	RegisterFailHandler(Fail)
	RunSpecs(t, "App Server Suite", Label("integration"))
}

var _ = BeforeSuite(func() {
	logf.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))

	By("starting the app")

	machineClassData := []byte(`
- apiVersion: compute.ironcore.dev/v1alpha1
  kind: MachineClass
  metadata:
    name: x3-xlarge
  capabilities:
    cpu: "4"
    memory: 8Gi
- apiVersion: compute.ironcore.dev/v1alpha1
  kind: MachineClass
  metadata:
    name: x2-medium
  capabilities:
    cpu: "2"
    memory: 2Gi
`)
	var err error
	machineClassesFile, err = os.CreateTemp(GinkgoT().TempDir(), "machineclasses")
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(machineClassesFile.Name(), machineClassData, 0600)).To(Succeed())
	DeferCleanup(machineClassesFile.Close)
	DeferCleanup(os.Remove, machineClassesFile.Name())

	pluginOpts := networkinterfaceplugin.NewDefaultOptions()
	pluginOpts.PluginName = "isolated"

	tempDir = GinkgoT().TempDir()
	Expect(os.Chmod(tempDir, 0730)).Should(Succeed())

	appOpts = app.Options{
		Address:                     filepath.Join(tempDir, "test.sock"),
		BaseURL:                     baseURL,
		PathSupportedMachineClasses: machineClassesFile.Name(),
		RootDir:                     filepath.Join(tempDir, "libvirt-provider"),
		StreamingAddress:            streamingAddress,
		Servers: app.ServersOptions{
			Metrics: app.HTTPServerOptions{
				Addr: metricsAddress,
			},
			HealthCheck: app.HTTPServerOptions{
				Addr: healthCheckAddress,
			},
		},
		Libvirt: app.LibvirtOptions{
			PreferredDomainTypes:  []string{"kvm", "qemu"},
			PreferredMachineTypes: []string{"pc-q35", "pc-i440fx", "virt"},
			Qcow2Type:             "exec",
		},
		NicPlugin:                      pluginOpts,
		GCVMGracefulShutdownTimeout:    gracefulShutdownTimeout,
		ResyncIntervalGarbageCollector: resyncGarbageCollectorInterval,
		GuestAgent:                     app.GuestAgentOption(api.GuestAgentNone),
		MachineEventStore: recorder.EventStoreOptions{
			MaxEvents:      machineEventMaxEvents,
			TTL:            machineEventTTL,
			ResyncInterval: machineEventResyncInterval,
		},
	}

	startApp()
	DeferCleanup(func() { stopApp() })

	address, err := machine.GetAddressWithTimeout(3*time.Second, fmt.Sprintf("unix://%s", appOpts.Address))
	Expect(err).NotTo(HaveOccurred())

	gconn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(gconn.Close)

	machineClient = iriv1alpha1.NewMachineRuntimeClient(gconn)

	By("setting up libvirt connection for test verification")
	libvirt, err := libvirtutils.GetLibvirt(appOpts.Libvirt.Socket, appOpts.Libvirt.Address, appOpts.Libvirt.URI)
	Expect(err).NotTo(HaveOccurred())
	libvirtConn = libvirt
	DeferCleanup(libvirt.ConnectClose)
})

func startApp() {
	var srvCtx context.Context
	srvCtx, stopApp = context.WithCancel(context.Background())
	appDone = make(chan error, 1)
	done := appDone

	go func() {
		defer GinkgoRecover()
		done <- app.Run(srvCtx, appOpts)
	}()

	Eventually(func() error {
		return isSocketAvailable(appOpts.Address)
	}).WithTimeout(30 * time.Second).WithPolling(500 * time.Millisecond).Should(Succeed())
}

// restartApp stops the provider, waits until it has exited and starts it again with the same options and store.
func restartApp() {
	stopApp()
	var runErr error
	Eventually(appDone).WithTimeout(60 * time.Second).Should(Receive(&runErr))
	GinkgoWriter.Printf("Provider stopped for restart: err=%v\n", runErr)
	Expect(os.Remove(appOpts.Address)).To(Or(Succeed(), MatchError(os.ErrNotExist)))
	startApp()
}

func isSocketAvailable(socketPath string) error {
	fileInfo, err := os.Stat(socketPath)
	if err != nil {
		return err
	}
	if fileInfo.Mode()&os.ModeSocket != 0 {
		return nil
	}
	return fmt.Errorf("socket %s is not available", socketPath)
}

func cleanupMachine(machineID string) func(ctx SpecContext) {
	return func(ctx SpecContext) {
		Eventually(func(g Gomega) error {
			_, err := machineClient.DeleteMachine(ctx, &iriv1alpha1.DeleteMachineRequest{MachineId: machineID})
			if success, _ := MatchError(ContainSubstring("NotFound")).Match(err); success {
				return nil
			}
			return err
		}).WithPolling(time.Second).Should(Succeed())

		Eventually(func(g Gomega) bool {
			_, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
			return libvirt.IsNotFound(err)
		}).WithPolling(time.Second).Should(BeTrue())
	}
}
