// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"
)

func TestAPInet(t *testing.T) {
	t.Run("flags", func(t *testing.T) {
		g := NewWithT(t)
		opts := NewDefaultOptions()
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		opts.AddFlags(fs)
		g.Expect(fs.Lookup("network-interface-plugin-name").Usage).To(ContainSubstring(PluginNameAPInet))
		g.Expect(fs.Lookup("apinet-kubeconfig")).NotTo(BeNil())
		g.Expect(fs.Parse([]string{"--apinet-node-name=node"})).To(Succeed())
		g.Expect(opts.APInetNodeName).To(Equal("node"))
	})

	t.Run("without node name", func(t *testing.T) {
		g := NewWithT(t)
		opts := &Options{PluginName: PluginNameAPInet}
		_, _, err := opts.New(context.Background(), Deps{})
		g.Expect(err).To(MatchError(ContainSubstring("apinet-node-name")))
	})
}
