// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"os"
	"path/filepath"
	"time"

	"github.com/digitalocean/go-libvirt"
	"github.com/ironcore-dev/libvirt-provider/api"
	libvirtutils "github.com/ironcore-dev/libvirt-provider/internal/libvirt/utils"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	utilstrings "k8s.io/utils/strings"
)

var _ = Describe("Machine Power Reconciliation", func() {
	It("powers off and on while preserving local disk contents", func() {
		machine := createPowerTestMachine(api.PowerStatePowerOn, true)
		DeferCleanup(cleanupMachine(machine.ID))

		waitForPowerTestDomainRunning(machine.ID)
		waitForPowerTestMachineState(machine.ID, api.MachineStateRunning)

		diskPath := powerTestDiskPath(machine.ID)
		Eventually(diskPath).Should(BeAnExistingFile())
		marker := []byte("preserved-across-power-cycle")
		writePowerTestDiskMarker(diskPath, marker)

		setPowerTestMachinePower(machine.ID, api.PowerStatePowerOff)
		stoppedMachine := waitForPowerTestMachineState(machine.ID, api.MachineStateSuspended)
		Expect(stoppedMachine.Spec.ShutdownAt.IsZero()).To(BeFalse(),
			"power-off should record the start of its grace period")
		waitForPowerTestDomainAbsent(machine.ID)
		Expect(readPowerTestDiskMarker(diskPath, len(marker))).To(Equal(marker))

		By("remaining off across repeated updates and reconciliation")
		setPowerTestMachinePower(machine.ID, api.PowerStatePowerOff)
		Consistently(func(g Gomega) {
			m, err := getMachine(machine.ID)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(m.Status.State).To(Equal(api.MachineStateSuspended))
			_, err = libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machine.ID))
			g.Expect(libvirt.IsNotFound(err)).To(BeTrue())
		}).WithTimeout(2 * time.Second).WithPolling(100 * time.Millisecond).Should(Succeed())

		setPowerTestMachinePower(machine.ID, api.PowerStatePowerOn)
		waitForPowerTestDomainRunning(machine.ID)
		runningMachine := waitForPowerTestMachineState(machine.ID, api.MachineStateRunning)
		Expect(runningMachine.Spec.ShutdownAt.IsZero()).To(BeTrue(),
			"power-on must clear the previous shutdown deadline")
		Expect(readPowerTestDiskMarker(diskPath, len(marker))).To(Equal(marker))
		Expect(runningMachine.Spec.Cpu).To(Equal(machine.Spec.Cpu))
		Expect(runningMachine.Spec.MemoryBytes).To(Equal(machine.Spec.MemoryBytes))
		Expect(runningMachine.Spec.Volumes).To(HaveLen(1))
		Expect(runningMachine.Spec.Volumes[0].Name).To(Equal("disk-1"))
		Expect(runningMachine.Spec.Volumes[0].LocalDisk.Size).To(Equal(machine.Spec.Volumes[0].LocalDisk.Size))
	})

	It("does not start a machine initially created with power off", func() {
		machine := createPowerTestMachine(api.PowerStatePowerOff, false)
		DeferCleanup(cleanupMachine(machine.ID))

		stoppedMachine := waitForPowerTestMachineState(machine.ID, api.MachineStateSuspended)
		Expect(stoppedMachine.Spec.ShutdownAt.IsZero()).To(BeTrue())

		Consistently(func(g Gomega) {
			m, err := getMachine(machine.ID)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(m.Status.State).To(Equal(api.MachineStateSuspended))
			_, err = libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machine.ID))
			g.Expect(libvirt.IsNotFound(err)).To(BeTrue())
		}).WithTimeout(2 * time.Second).WithPolling(100 * time.Millisecond).Should(Succeed())

		By("allowing an initially stopped machine to be started explicitly")
		setPowerTestMachinePower(machine.ID, api.PowerStatePowerOn)
		waitForPowerTestDomainRunning(machine.ID)
		waitForPowerTestMachineState(machine.ID, api.MachineStateRunning)
	})

	It("reports power off without preparing an unavailable boot image", func() {
		unavailableImage := "example.invalid/libvirt-provider/unavailable:latest"
		machine, err := createMachine(api.MachineSpec{
			Power:       api.PowerStatePowerOff,
			Cpu:         2,
			MemoryBytes: 2147483648,
			Volumes: []*api.VolumeSpec{{
				Name:   "rootdisk",
				Device: "oda",
				LocalDisk: &api.LocalDiskSpec{
					Image: &unavailableImage,
				},
			}},
		})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(cleanupMachine(machine.ID))

		stoppedMachine := waitForPowerTestMachineState(machine.ID, api.MachineStateSuspended)
		Expect(stoppedMachine.Spec.ShutdownAt.IsZero()).To(BeTrue())
		waitForPowerTestDomainAbsent(machine.ID)
	})

	It("recreates a powered-on machine after an external domain stop", func() {
		machine := createPowerTestMachine(api.PowerStatePowerOn, false)
		DeferCleanup(cleanupMachine(machine.ID))

		domain := waitForPowerTestDomainRunning(machine.ID)
		waitForPowerTestMachineState(machine.ID, api.MachineStateRunning)

		By("stopping the domain outside the provider")
		Expect(libvirtConn.DomainDestroyFlags(domain, libvirt.DomainDestroyGraceful)).To(Succeed())
		waitForPowerTestDomainAbsent(machine.ID)

		By("observing the desired PowerOn state and recreating it")
		recreatedDomain := waitForPowerTestDomainRunning(machine.ID)
		waitForPowerTestMachineState(machine.ID, api.MachineStateRunning)
		Expect(recreatedDomain.Name).To(Equal(machine.ID))
	})
})

func createPowerTestMachine(power api.PowerState, withDisk bool) *api.Machine {
	spec := api.MachineSpec{
		Power:       power,
		Cpu:         2,
		MemoryBytes: 2147483648,
	}
	if withDisk {
		spec.Volumes = []*api.VolumeSpec{{
			Name:   "disk-1",
			Device: "oda",
			LocalDisk: &api.LocalDiskSpec{
				Size: 16 * 1024 * 1024,
			},
		}}
	}

	machine, err := createMachine(spec)
	Expect(err).NotTo(HaveOccurred())
	return machine
}

func setPowerTestMachinePower(machineID string, power api.PowerState) {
	Eventually(func(g Gomega) {
		machine, err := getMachine(machineID)
		g.Expect(err).NotTo(HaveOccurred())
		machine.Spec.Power = power
		_, err = updateMachine(machine)
		g.Expect(err).NotTo(HaveOccurred())
	}).Should(Succeed())
}

func waitForPowerTestMachineState(machineID string, state api.MachineState) *api.Machine {
	var machine *api.Machine
	Eventually(func(g Gomega) {
		var err error
		machine, err = getMachine(machineID)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(machine.Status.State).To(Equal(state))
	}).Should(Succeed())
	return machine
}

func waitForPowerTestDomainRunning(machineID string) libvirt.Domain {
	var domain libvirt.Domain
	Eventually(func(g Gomega) {
		var err error
		domain, err = libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
		g.Expect(err).NotTo(HaveOccurred())
		state, _, err := libvirtConn.DomainGetState(domain, 0)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(libvirt.DomainState(state)).To(Equal(libvirt.DomainRunning))
	}).Should(Succeed())
	return domain
}

func waitForPowerTestDomainAbsent(machineID string) {
	Eventually(func(g Gomega) {
		_, err := libvirtConn.DomainLookupByUUID(libvirtutils.UUIDStringToBytes(machineID))
		g.Expect(libvirt.IsNotFound(err)).To(BeTrue())
	}).Should(Succeed())
}

func powerTestDiskPath(machineID string) string {
	return filepath.Join(
		providerHost.MachineVolumeDir(
			machineID,
			utilstrings.EscapeQualifiedName("libvirt-provider.ironcore.dev/local-disk"),
			"disk-1",
		),
		"disk.raw",
	)
}

func writePowerTestDiskMarker(path string, marker []byte) {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	Expect(err).NotTo(HaveOccurred())
	defer func() {
		Expect(file.Close()).To(Succeed())
	}()

	_, err = file.WriteAt(marker, 0)
	Expect(err).NotTo(HaveOccurred())
	Expect(file.Sync()).To(Succeed())
}

func readPowerTestDiskMarker(path string, size int) []byte {
	file, err := os.Open(path)
	Expect(err).NotTo(HaveOccurred())
	defer func() {
		Expect(file.Close()).To(Succeed())
	}()

	contents := make([]byte, size)
	_, err = file.ReadAt(contents, 0)
	Expect(err).NotTo(HaveOccurred())
	return contents
}
