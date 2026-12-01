// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration_test

import (
	"os"
	"path/filepath"
	"time"

	"github.com/digitalocean/go-libvirt"
	iri "github.com/ironcore-dev/ironcore/iri/apis/machine/v1alpha1"
	irimeta "github.com/ironcore-dev/ironcore/iri/apis/meta/v1alpha1"
	"github.com/ironcore-dev/libvirt-provider/internal/host"
	libvirtutils "github.com/ironcore-dev/libvirt-provider/internal/libvirt/utils"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("UpdateMachinePower", func() {
	It("should update machine power state", func(ctx SpecContext) {
		ignitionData := []byte("urjhikmnbdjfkknhhdddeee")
		By("creating a machine")
		createResp, err := machineClient.CreateMachine(ctx, &iri.CreateMachineRequest{
			Machine: &iri.Machine{
				Metadata: &irimeta.ObjectMetadata{
					Labels: map[string]string{
						"machinepoolletv1alpha1.MachineUIDLabel": "foobar",
					},
				},
				Spec: &iri.MachineSpec{
					Power:             iri.Power_POWER_ON,
					Class:             machineClassx3xlarge,
					IgnitionData:      ignitionData,
					Volumes:           nil,
					NetworkInterfaces: nil,
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(createResp).NotTo(BeNil())

		DeferCleanup(cleanupMachine(createResp.Machine.Metadata.Id))

		By("ensuring domain and domain XML is created for machine")
		var domain libvirt.Domain
		Eventually(func() error {
			domain, err = libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(createResp.Machine.Metadata.Id))
			return err
		}).Should(Succeed())
		domainXMLData, err := libvirtConn.DomainGetXMLDesc(domain, 0)
		Expect(err).NotTo(HaveOccurred())
		Expect(domainXMLData).NotTo(BeEmpty())

		By("ensuring domain for machine is in running state")
		Eventually(func(g Gomega) libvirt.DomainState {
			domainState, _, err := libvirtConn.DomainGetState(domain, 0)
			g.Expect(err).NotTo(HaveOccurred())
			return libvirt.DomainState(domainState)
		}).Should(Equal(libvirt.DomainRunning))

		By("ensuring machine is in running state")
		Eventually(func(g Gomega) bool {
			listResp, err := machineClient.ListMachines(ctx, &iri.ListMachinesRequest{
				Filter: &iri.MachineFilter{
					Id: createResp.Machine.Metadata.Id,
				},
			})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(listResp.Machines).NotTo(BeEmpty())
			g.Expect(listResp.Machines).Should(HaveLen(1))

			machineStatus := listResp.Machines[0].Status
			return machineStatus.State == iri.MachineState_MACHINE_RUNNING
		}).Should(BeTrue())

		By("updating power state of machine")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: createResp.Machine.Metadata.Id,
			Power:     iri.Power_POWER_OFF,
		})
		Expect(err).NotTo(HaveOccurred())

		By("ensuring the desired power state is stored")
		Eventually(func(g Gomega) *iri.MachineSpec {
			listResp, err := machineClient.ListMachines(ctx, &iri.ListMachinesRequest{
				Filter: &iri.MachineFilter{
					Id: createResp.Machine.Metadata.Id,
				},
			})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(listResp.Machines).NotTo(BeEmpty())
			g.Expect(listResp.Machines).Should(HaveLen(1))
			return listResp.Machines[0].Spec
		}).Should(SatisfyAll(
			HaveField("Power", Equal(iri.Power_POWER_OFF)),
		))

		By("ensuring the domain is not destroyed during the grace period")
		Consistently(func(g Gomega) {
			expectIRIPowerTestDomainRunning(g, createResp.Machine.Metadata.Id, domain.ID)
		}).WithTimeout(5 * time.Second).WithPolling(250 * time.Millisecond).Should(Succeed())

		By("ensuring the domain actually stops and reports a restartable shutdown")
		Eventually(func(g Gomega) {
			_, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(createResp.Machine.Metadata.Id))
			g.Expect(libvirt.IsNotFound(err)).To(BeTrue())
		}).Within(2 * gracefulShutdownTimeout).ProbeEvery(probeEveryInterval).Should(Succeed())
		waitForIRIMachineState(ctx, createResp.Machine.Metadata.Id, iri.MachineState_MACHINE_SUSPENDED)

		By("ensuring the machine remains off instead of being recreated")
		Consistently(func(g Gomega) {
			_, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(createResp.Machine.Metadata.Id))
			g.Expect(libvirt.IsNotFound(err)).To(BeTrue())
		}).Should(Succeed())

		By("powering the same machine back on")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: createResp.Machine.Metadata.Id,
			Power:     iri.Power_POWER_ON,
		})
		Expect(err).NotTo(HaveOccurred())

		Eventually(func(g Gomega) libvirt.DomainState {
			domain, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(createResp.Machine.Metadata.Id))
			g.Expect(err).NotTo(HaveOccurred())
			domainState, _, err := libvirtConn.DomainGetState(domain, 0)
			g.Expect(err).NotTo(HaveOccurred())
			return libvirt.DomainState(domainState)
		}).Should(Equal(libvirt.DomainRunning))
		waitForIRIMachineState(ctx, createResp.Machine.Metadata.Id, iri.MachineState_MACHINE_RUNNING)
	})

	It("powers off a cooperating guest before the forced-shutdown deadline", func(ctx SpecContext) {
		By("creating a machine with a bootable guest OS")
		createResp, err := machineClient.CreateMachine(ctx, &iri.CreateMachineRequest{
			Machine: &iri.Machine{
				Metadata: &irimeta.ObjectMetadata{},
				Spec: &iri.MachineSpec{
					Power:        iri.Power_POWER_ON,
					Class:        machineClassx3xlarge,
					IgnitionData: []byte(`{"ignition":{"version":"3.3.0"}}`),
					Volumes: []*iri.Volume{{
						Name:   "rootdisk",
						Device: "oda",
						LocalDisk: &iri.LocalDisk{
							Image: &iri.ImageSpec{Image: osImage},
						},
					}},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		machineID := createResp.Machine.Metadata.Id
		DeferCleanup(cleanupMachine(machineID))

		// The OS image is large and may not be cached. Allow its initial pull
		// to complete before applying the guest-boot readiness checks below.
		Eventually(func(g Gomega) {
			domain, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
			g.Expect(err).NotTo(HaveOccurred())
			state, _, err := libvirtConn.DomainGetState(domain, 0)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(libvirt.DomainState(state)).To(Equal(libvirt.DomainRunning))
		}).WithTimeout(15 * time.Minute).WithPolling(5 * time.Second).Should(Succeed())
		waitForIRIMachineState(ctx, machineID, iri.MachineState_MACHINE_RUNNING)

		By("waiting for the guest OS login prompt and ACPI handler")
		consoleLogPath := filepath.Join(
			tempDir,
			"libvirt-provider",
			host.DefaultMachinesDir,
			machineID,
			host.DefaultMachineLogsDir,
			host.DefaultMachineConsoleLogFile,
		)
		Eventually(func(g Gomega) {
			consoleLog, err := os.ReadFile(consoleLogPath)
			g.Expect(err).NotTo(HaveOccurred())
			if len(consoleLog) > 3000 {
				// Keep boot failures actionable instead of having Gomega truncate
				// everything after the early kernel messages.
				consoleLog = consoleLog[len(consoleLog)-3000:]
			}
			g.Expect(string(consoleLog)).To(ContainSubstring("login:"))
		}).WithTimeout(5 * time.Minute).ProbeEvery(probeEveryInterval).Should(Succeed())

		By("requesting power off")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_OFF,
		})
		Expect(err).NotTo(HaveOccurred())

		By("observing shutdown without waiting for forced fallback")
		Eventually(func(g Gomega) {
			_, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
			g.Expect(libvirt.IsNotFound(err)).To(BeTrue())
		}).Within(gracefulShutdownTimeout - 2*probeEveryInterval).ProbeEvery(probeEveryInterval).Should(Succeed())
		waitForIRIMachineState(ctx, machineID, iri.MachineState_MACHINE_SUSPENDED)
	})

	It("cancels a pending power off even when image preparation is blocked", func(ctx SpecContext) {
		By("creating a running machine without a guest OS that can power itself off")
		createResp, err := machineClient.CreateMachine(ctx, &iri.CreateMachineRequest{
			Machine: &iri.Machine{
				Metadata: &irimeta.ObjectMetadata{},
				Spec: &iri.MachineSpec{
					Power: iri.Power_POWER_ON,
					Class: machineClassx2medium,
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		machineID := createResp.Machine.Metadata.Id
		DeferCleanup(cleanupMachine(machineID))

		var domain libvirt.Domain
		Eventually(func(g Gomega) {
			domain, err = libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
			g.Expect(err).NotTo(HaveOccurred())
			state, _, err := libvirtConn.DomainGetState(domain, 0)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(libvirt.DomainState(state)).To(Equal(libvirt.DomainRunning))
		}).Should(Succeed())

		By("requesting power off and waiting for graceful shutdown to begin")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_OFF,
		})
		Expect(err).NotTo(HaveOccurred())
		waitForIRIMachineState(ctx, machineID, iri.MachineState_MACHINE_TERMINATING)

		By("adding an image whose preparation blocks powered-on reconciliation")
		_, err = machineClient.AttachVolume(ctx, &iri.AttachVolumeRequest{
			MachineId: machineID,
			Volume: &iri.Volume{
				Name:   "unavailable-image",
				Device: "odb",
				LocalDisk: &iri.LocalDisk{
					Image: &iri.ImageSpec{Image: "example.invalid/libvirt-provider/unavailable:latest"},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())

		By("requesting power on before the forced-shutdown deadline")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_ON,
		})
		Expect(err).NotTo(HaveOccurred())

		By("ensuring the stale timeout cannot replace the original domain")
		Consistently(func(g Gomega) {
			expectIRIPowerTestDomainRunning(g, machineID, domain.ID)
		}).WithTimeout(gracefulShutdownTimeout + 10*time.Second).WithPolling(probeEveryInterval).Should(Succeed())

		By("ensuring a second power off gets a fresh grace period")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_OFF,
		})
		Expect(err).NotTo(HaveOccurred())
		Consistently(func(g Gomega) {
			expectIRIPowerTestDomainRunning(g, machineID, domain.ID)
		}).WithTimeout(5 * time.Second).WithPolling(250 * time.Millisecond).Should(Succeed())
	})
})

func expectIRIPowerTestDomainRunning(g Gomega, machineID string, domainID int32) {
	domain, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(domain.ID).To(Equal(domainID), "the original domain must not be destroyed and recreated")

	state, _, err := libvirtConn.DomainGetState(domain, 0)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(libvirt.DomainState(state)).To(Equal(libvirt.DomainRunning))
}

func waitForIRIMachineState(ctx SpecContext, machineID string, state iri.MachineState) {
	Eventually(func(g Gomega) {
		listResp, err := machineClient.ListMachines(ctx, &iri.ListMachinesRequest{
			Filter: &iri.MachineFilter{Id: machineID},
		})
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(listResp.Machines).To(HaveLen(1))
		g.Expect(listResp.Machines[0].Status.State).To(Equal(state))
	}).Should(Succeed())
}
