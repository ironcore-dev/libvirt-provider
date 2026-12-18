// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"fmt"
	"time"

	"github.com/digitalocean/go-libvirt"
	"github.com/go-logr/logr"
	"github.com/ironcore-dev/libvirt-provider/api"
)

// clearPowerOffDeadline persists cancellation before image preparation, directory
// setup, or any other operation that can return early. It also ensures a later
// power-off starts with a fresh grace period.
func (r *MachineReconciler) clearPowerOffDeadline(ctx context.Context, machine *api.Machine) (*api.Machine, error) {
	if machine.Spec.Power != api.PowerStatePowerOn || machine.Spec.ShutdownAt.IsZero() {
		return machine, nil
	}

	machine.Spec.ShutdownAt = time.Time{}
	machine, err := r.machines.Update(ctx, machine)
	if err != nil {
		return nil, fmt.Errorf("failed to clear power-off deadline: %w", err)
	}
	return machine, nil
}

// reconcileAbsentDomain applies desired power without recreating a stopped
// machine. MachineStateSuspended is exposed through the IRI as a restartable
// shutdown rather than a permanently terminated machine.
func (r *MachineReconciler) reconcileAbsentDomain(
	ctx context.Context,
	log logr.Logger,
	machine *api.Machine,
) (api.MachineState, []api.VolumeStatus, error) {
	if machine.Spec.Power == api.PowerStatePowerOff {
		return api.MachineStateSuspended, nil, nil
	}

	log.V(1).Info("Creating new domain")
	volumeStates, err := r.createDomain(ctx, log, machine)
	if err != nil {
		return "", volumeStates, err
	}

	log.V(1).Info("Created domain")
	return api.MachineStatePending, volumeStates, nil
}

// reconcilePowerOff drives a running domain towards a persistent powered-off state.
// The domain may disappear at any point during shutdown. In that case, the next
// reconciliation reports MachineStateSuspended, which the IRI exposes as a
// restartable shutdown rather than a permanently terminated machine.
func (r *MachineReconciler) reconcilePowerOff(
	log logr.Logger,
	machine *api.Machine,
	domain libvirt.Domain,
) (api.MachineState, error) {
	now := time.Now()
	if machine.Spec.ShutdownAt.IsZero() {
		machine.Spec.ShutdownAt = now

		// A guest that ignores the shutdown request emits no further lifecycle
		// event. Schedule a reconciliation so the forced fallback does not rely
		// on an unrelated machine update or resync.
		r.queue.AddAfter(machine.ID, r.gcVMGracefulShutdownTimeout)
	}

	if now.Before(machine.Spec.ShutdownAt.Add(r.gcVMGracefulShutdownTimeout)) {
		// Like machine deletion, repeat the request during the grace period:
		// guests under heavy load can miss an ACPI power-button event.
		shutdownRequested, err := r.shutdownMachine(log, machine, domain)
		switch {
		case err != nil:
			return api.MachineStateTerminating, err
		case !shutdownRequested:
			// The domain disappeared between lookup and shutdown. This is a
			// completed power-off, not a failed shutdown request.
			return api.MachineStateSuspended, nil
		default:
			return api.MachineStateTerminating, nil
		}
	}

	return api.MachineStateTerminating, r.forceShutdownMachine(log, machine, domain)
}
