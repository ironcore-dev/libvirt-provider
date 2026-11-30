// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package strategy

import (
	"github.com/ironcore-dev/libvirt-provider/api"
)

var MachineStrategy = machineStrategy{}

type machineStrategy struct{}

func (machineStrategy) PrepareForCreate(obj *api.Machine) {
	obj.Status = api.MachineStatus{State: api.MachineStatePending}
}
