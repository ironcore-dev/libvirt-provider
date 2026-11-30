// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration_test

import (
	"context"
	"path/filepath"
	"time"

	"github.com/digitalocean/go-libvirt"
	iri "github.com/ironcore-dev/ironcore/iri/apis/machine/v1alpha1"
	irimeta "github.com/ironcore-dev/ironcore/iri/apis/meta/v1alpha1"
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

		By("ensuring the correct power state")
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

		machineID := createResp.Machine.Metadata.Id

		By("ensuring the domain stops and the machine reports terminated")
		// The diskless domain ignores ACPI, so it is force-stopped after the graceful shutdown timeout.
		reasons := map[string]bool{}
		Eventually(func(g Gomega) {
			eventsResp, err := machineClient.ListEvents(ctx, &iri.ListEventsRequest{})
			g.Expect(err).NotTo(HaveOccurred())
			for _, evt := range eventsResp.Events {
				if evt.Spec.InvolvedObjectMeta.Id == machineID {
					reasons[evt.Spec.Reason] = true
				}
			}
			expectIRIMachinePoweredOff(ctx, machineID)(g)
		}).WithTimeout(gracefulShutdownTimeout + 60*time.Second).WithPolling(time.Second).Should(Succeed())

		By("ensuring graceful shutdown was attempted before the forced stop")
		Expect(reasons).To(SatisfyAll(
			HaveKey("TriggerShutdownSucceeded"),
			HaveKey("DomainDestroySucceeded"),
		))

		By("powering the machine on again")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_ON,
		})
		Expect(err).NotTo(HaveOccurred())

		By("ensuring the domain and machine are running again")
		Eventually(expectIRIMachineRunning(ctx, machineID)).WithTimeout(60 * time.Second).Should(Succeed())
	})

	It("should keep a powered-off machine stopped across a provider restart", func(ctx SpecContext) {
		By("creating a running machine")
		createResp, err := machineClient.CreateMachine(ctx, &iri.CreateMachineRequest{
			Machine: &iri.Machine{
				Metadata: &irimeta.ObjectMetadata{
					Labels: map[string]string{
						"machinepoolletv1alpha1.MachineUIDLabel": "foobar",
					},
				},
				Spec: &iri.MachineSpec{
					Power: iri.Power_POWER_ON,
					Class: machineClassx2medium,
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		machineID := createResp.Machine.Metadata.Id
		DeferCleanup(cleanupMachine(machineID))
		Eventually(expectIRIMachineRunning(ctx, machineID)).Should(Succeed())

		By("powering the machine off")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_OFF,
		})
		Expect(err).NotTo(HaveOccurred())
		Eventually(expectIRIMachinePoweredOff(ctx, machineID)).
			WithTimeout(gracefulShutdownTimeout + 60*time.Second).WithPolling(time.Second).Should(Succeed())

		By("restarting the provider with the same store")
		restartApp()

		By("ensuring the machine stays powered off after the restart")
		Eventually(expectIRIMachinePoweredOff(ctx, machineID)).WithTimeout(30 * time.Second).Should(Succeed())
		Consistently(expectIRIMachinePoweredOff(ctx, machineID)).WithTimeout(35 * time.Second).WithPolling(time.Second).Should(Succeed())

		By("powering the machine on after the restart")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_ON,
		})
		Expect(err).NotTo(HaveOccurred())
		Eventually(expectIRIMachineRunning(ctx, machineID)).WithTimeout(60 * time.Second).Should(Succeed())
	})

	It("should delete a powered-off machine without residue", func(ctx SpecContext) {
		By("creating a machine with a local disk")
		createResp, err := machineClient.CreateMachine(ctx, &iri.CreateMachineRequest{
			Machine: &iri.Machine{
				Metadata: &irimeta.ObjectMetadata{
					Labels: map[string]string{
						"machinepoolletv1alpha1.MachineUIDLabel": "foobar",
					},
				},
				Spec: &iri.MachineSpec{
					Power: iri.Power_POWER_ON,
					Class: machineClassx2medium,
					Volumes: []*iri.Volume{{
						Name:      "disk-1",
						Device:    "oda",
						LocalDisk: &iri.LocalDisk{SizeBytes: emptyDiskSize},
					}},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		machineID := createResp.Machine.Metadata.Id
		DeferCleanup(cleanupMachine(machineID))
		Eventually(expectIRIMachineRunning(ctx, machineID)).Should(Succeed())

		By("powering the machine off")
		_, err = machineClient.UpdateMachinePower(ctx, &iri.UpdateMachinePowerRequest{
			MachineId: machineID,
			Power:     iri.Power_POWER_OFF,
		})
		Expect(err).NotTo(HaveOccurred())
		Eventually(expectIRIMachinePoweredOff(ctx, machineID)).
			WithTimeout(gracefulShutdownTimeout + 60*time.Second).WithPolling(time.Second).Should(Succeed())

		By("deleting the powered-off machine")
		_, err = machineClient.DeleteMachine(ctx, &iri.DeleteMachineRequest{MachineId: machineID})
		Expect(err).NotTo(HaveOccurred())

		By("ensuring the machine is removed")
		Eventually(func(g Gomega) {
			listResp, err := machineClient.ListMachines(ctx, &iri.ListMachinesRequest{
				Filter: &iri.MachineFilter{Id: machineID},
			})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(listResp.Machines).To(BeEmpty())
		}).Within(gracefulShutdownTimeout * 2).ProbeEvery(probeEveryInterval).Should(Succeed())

		By("ensuring no domain and no machine directory remain")
		_, err = libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
		Expect(libvirt.IsNotFound(err)).To(BeTrue())
		Expect(filepath.Join(tempDir, "libvirt-provider", "machines", machineID)).NotTo(BeAnExistingFile())
	})
})

func listIRIMachine(ctx context.Context, g Gomega, machineID string) *iri.Machine {
	listResp, err := machineClient.ListMachines(ctx, &iri.ListMachinesRequest{
		Filter: &iri.MachineFilter{Id: machineID},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(listResp.Machines).To(HaveLen(1))
	return listResp.Machines[0]
}

func expectIRIMachinePoweredOff(ctx context.Context, machineID string) func(Gomega) {
	return func(g Gomega) {
		m := listIRIMachine(ctx, g, machineID)
		g.Expect(m.Spec.Power).To(Equal(iri.Power_POWER_OFF))
		g.Expect(m.Status.State).To(Equal(iri.MachineState_MACHINE_TERMINATED))

		domain, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
		if libvirt.IsNotFound(err) {
			return
		}
		g.Expect(err).NotTo(HaveOccurred())
		state, _, err := libvirtConn.DomainGetState(domain, 0)
		if libvirt.IsNotFound(err) {
			return
		}
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(libvirt.DomainState(state)).To(Equal(libvirt.DomainShutoff))
	}
}

func expectIRIMachineRunning(ctx context.Context, machineID string) func(Gomega) {
	return func(g Gomega) {
		m := listIRIMachine(ctx, g, machineID)
		g.Expect(m.Spec.Power).To(Equal(iri.Power_POWER_ON))
		g.Expect(m.Status.State).To(Equal(iri.MachineState_MACHINE_RUNNING))

		domain, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
		g.Expect(err).NotTo(HaveOccurred())
		state, _, err := libvirtConn.DomainGetState(domain, 0)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(libvirt.DomainState(state)).To(Equal(libvirt.DomainRunning))
	}
}
