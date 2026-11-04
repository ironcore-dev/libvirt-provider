// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"context"

	"github.com/ironcore-dev/ironcore/utils/client/config"
	"github.com/ironcore-dev/libvirt-provider/internal/plugins/networkinterface/isolated"
	"github.com/ironcore-dev/provider-utils/plugin"
)

func init() {
	Registry[PluginNameIsolated] = Registration{
		New: func(_ *Options, _ context.Context, _ Deps) (plugin.NetworkInterface, config.Controller, error) {
			return isolated.New(), nil, nil
		},
	}
}
