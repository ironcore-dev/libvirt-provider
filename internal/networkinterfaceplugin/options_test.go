// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"context"
	"errors"
	"testing"

	"github.com/ironcore-dev/ironcore/utils/client/config"
	"github.com/ironcore-dev/provider-utils/plugin"
	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"
)

func TestOptions(t *testing.T) {
	t.Run("defaults to apinet", func(t *testing.T) {
		g := NewWithT(t)
		opts := NewDefaultOptions()
		opts.AddFlags(pflag.NewFlagSet("test", pflag.ContinueOnError))
		g.Expect(opts.PluginName).To(Equal(PluginNameAPInet))
	})

	t.Run("plugin name flag", func(t *testing.T) {
		g := NewWithT(t)
		opts := NewDefaultOptions()
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		opts.AddFlags(fs)
		g.Expect(fs.Parse([]string{"--network-interface-plugin-name=isolated"})).To(Succeed())
		g.Expect(opts.PluginName).To(Equal(PluginNameIsolated))
	})

	t.Run("unknown plugin", func(t *testing.T) {
		g := NewWithT(t)
		opts := &Options{PluginName: "unknown"}
		_, _, err := opts.New(context.Background(), Deps{})
		g.Expect(err).To(MatchError(`unknown network interface plugin "unknown"`))
	})
}

func TestRegistry(t *testing.T) {
	g := NewWithT(t)
	original := Registry
	t.Cleanup(func() { Registry = original })

	constructorErr := errors.New("constructor failed")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var constructorOptions *Options
	var constructorContext context.Context
	var constructorDeps Deps
	Registry = map[string]Registration{
		"zeta": {
			SetDefaults: func(o *Options) { o.APInetNodeName = "default-node" },
			AddFlags: func(o *Options, fs *pflag.FlagSet) {
				fs.StringVar(&o.APInetNodeName, "test-node-name", o.APInetNodeName, "Test node name")
			},
			New: func(o *Options, ctx context.Context, deps Deps) (plugin.NetworkInterface, config.Controller, error) {
				constructorOptions, constructorContext, constructorDeps = o, ctx, deps
				return nil, nil, constructorErr
			},
		},
		"alpha": {
			New: func(_ *Options, _ context.Context, _ Deps) (plugin.NetworkInterface, config.Controller, error) {
				return nil, nil, nil
			},
		},
	}

	opts := NewDefaultOptions()
	g.Expect(opts.APInetNodeName).To(Equal("default-node"))
	g.Expect(opts.InisixStorePath).To(BeEmpty())
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	opts.AddFlags(fs)
	g.Expect(fs.Lookup("network-interface-plugin-name").Usage).To(Equal(
		"Name of the network interface plugin to use. Available: [alpha zeta]"))
	g.Expect(fs.Lookup("apinet-node-name")).To(BeNil())
	g.Expect(fs.Lookup("inisix-store-path")).To(BeNil())
	g.Expect(fs.Lookup("inisix-dns-server")).To(BeNil())
	g.Expect(fs.Parse([]string{"--network-interface-plugin-name=zeta", "--test-node-name=node"})).To(Succeed())
	g.Expect(opts.APInetNodeName).To(Equal("node"))

	var enqueuedMachineID string
	p, configCtrl, err := opts.New(ctx, Deps{
		MachineExists:  func(machineID string) (bool, error) { return machineID == "machine", nil },
		EnqueueMachine: func(machineID string) { enqueuedMachineID = machineID },
	})
	g.Expect(p).To(BeNil())
	g.Expect(configCtrl).To(BeNil())
	g.Expect(err).To(BeIdenticalTo(constructorErr))
	g.Expect(constructorOptions).To(BeIdenticalTo(opts))
	g.Expect(constructorContext).To(BeIdenticalTo(ctx))
	exists, err := constructorDeps.MachineExists("machine")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(exists).To(BeTrue())
	constructorDeps.EnqueueMachine("machine")
	g.Expect(enqueuedMachineID).To(Equal("machine"))

	// Plugins omitted from the registry cannot be selected.
	opts.PluginName = PluginNameIsolated
	_, _, err = opts.New(ctx, Deps{})
	g.Expect(err).To(MatchError(`unknown network interface plugin "isolated"`))
}
