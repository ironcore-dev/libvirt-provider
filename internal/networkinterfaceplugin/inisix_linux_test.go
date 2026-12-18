// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"net/netip"
	"testing"

	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"
)

func TestInisix(t *testing.T) {
	t.Run("defaults and store path flag", func(t *testing.T) {
		g := NewWithT(t)
		opts := NewDefaultOptions()
		g.Expect(opts.InisixStorePath).To(Equal("/var/lib/inisix/prefixes.json"))
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		opts.AddFlags(fs)
		g.Expect(fs.Lookup("network-interface-plugin-name").Usage).To(ContainSubstring(PluginNameInisix))
		g.Expect(fs.Parse([]string{"--inisix-store-path=/tmp/prefixes.json"})).To(Succeed())
		g.Expect(opts.InisixStorePath).To(Equal("/tmp/prefixes.json"))
	})

	t.Run("dns server flag accumulates", func(t *testing.T) {
		g := NewWithT(t)
		opts := NewDefaultOptions()
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		opts.AddFlags(fs)
		g.Expect(fs.Parse([]string{"--inisix-dns-server=2001:db8::1", "--inisix-dns-server=2001:db8::2"})).To(Succeed())
		g.Expect(opts.InisixDnsServers).To(Equal([]netip.Addr{
			netip.MustParseAddr("2001:db8::1"),
			netip.MustParseAddr("2001:db8::2"),
		}))
	})

	t.Run("dns server flag rejects non-IPv6", func(t *testing.T) {
		for _, v := range []string{"192.0.2.1", "::ffff:192.0.2.1", "fe80::1%eth0", "nope"} {
			g := NewWithT(t)
			opts := NewDefaultOptions()
			fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
			opts.AddFlags(fs)
			g.Expect(fs.Parse([]string{"--inisix-dns-server=" + v})).NotTo(Succeed(), v)
		}
	})
}
