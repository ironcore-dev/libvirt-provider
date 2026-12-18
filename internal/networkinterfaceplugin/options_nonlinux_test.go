// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package networkinterfaceplugin

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"
)

func TestInisixUnavailable(t *testing.T) {
	g := NewWithT(t)
	g.Expect(Registry).NotTo(HaveKey(PluginNameInisix))
	opts := NewDefaultOptions()
	g.Expect(opts.InisixStorePath).To(BeEmpty())
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	opts.AddFlags(fs)
	g.Expect(fs.Lookup("network-interface-plugin-name").Usage).NotTo(ContainSubstring(PluginNameInisix))
	g.Expect(fs.Lookup("inisix-store-path")).To(BeNil())
	g.Expect(fs.Lookup("inisix-dns-server")).To(BeNil())
	g.Expect(fs.Parse([]string{"--inisix-store-path=/tmp/prefixes.json"})).NotTo(Succeed())
	opts.PluginName = PluginNameInisix
	_, _, err := opts.New(context.Background(), Deps{})
	g.Expect(err).To(MatchError(`unknown network interface plugin "inisix"`))
}
