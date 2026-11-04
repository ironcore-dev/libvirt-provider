// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ironcore-dev/ironcore/utils/client/config"
	"github.com/ironcore-dev/provider-utils/plugin"
	"github.com/spf13/pflag"
)

const (
	PluginNameAPInet   = "apinet"
	PluginNameIsolated = "isolated"
	PluginNameInisix   = "inisix"
)

// Registration defines a plugin's defaults, flags, and constructor.
// SetDefaults and AddFlags are optional; New must be set.
type Registration struct {
	SetDefaults func(*Options)
	AddFlags    func(*Options, *pflag.FlagSet)
	New         func(*Options, context.Context, Deps) (plugin.NetworkInterface, config.Controller, error)
}

// Registry contains the plugins compiled into this package. Each plugin file
// registers itself during init; the registry must not be modified afterwards.
var Registry = map[string]Registration{}

// Options select and configure the network interface plugin.
type Options struct {
	PluginName string

	APInetNodeName string

	InisixStorePath  string
	InisixDnsServers []netip.Addr

	GetConfigOptions config.GetConfigOptions
}

// Deps are the provider callbacks handed to the plugin.
type Deps struct {
	// MachineExists reports whether the provider knows the machine. Optional.
	MachineExists func(machineID string) (bool, error)
	// EnqueueMachine requests a reconcile of the machine with the given ID,
	// e.g. after one of its network interfaces changed. Plugins must only
	// call it from their background process (see the start interface), not
	// during New. Optional.
	EnqueueMachine func(machineID string)
}

func registeredPluginNames() []string {
	return slices.Sorted(maps.Keys(Registry))
}

func NewDefaultOptions() *Options {
	o := &Options{PluginName: PluginNameAPInet}
	for _, name := range registeredPluginNames() {
		if setDefaults := Registry[name].SetDefaults; setDefaults != nil {
			setDefaults(o)
		}
	}
	return o
}

func (o *Options) AddFlags(fs *pflag.FlagSet) {
	names := registeredPluginNames()
	fs.StringVar(&o.PluginName, "network-interface-plugin-name", o.PluginName,
		fmt.Sprintf("Name of the network interface plugin to use. Available: [%s]", strings.Join(names, " ")))
	for _, name := range names {
		if addFlags := Registry[name].AddFlags; addFlags != nil {
			addFlags(o, fs)
		}
	}
}

// New creates the selected network interface plugin. The returned config
// controller is nil unless the plugin needs one; if set it must be started by
// the caller. Plugins that need a background process additionally implement
// the start interface the caller checks for.
func (o *Options) New(ctx context.Context, deps Deps) (plugin.NetworkInterface, config.Controller, error) {
	registration, ok := Registry[o.PluginName]
	if !ok {
		return nil, nil, fmt.Errorf("unknown network interface plugin %q", o.PluginName)
	}
	return registration.New(o, ctx, deps)
}
