// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ironcore-dev/inisix"
	"github.com/ironcore-dev/ironcore/utils/client/config"
	"github.com/ironcore-dev/provider-utils/plugin"
	"github.com/spf13/pflag"
)

func init() {
	Registry[PluginNameInisix] = Registration{
		SetDefaults: func(o *Options) {
			o.InisixStorePath = "/var/lib/inisix/prefixes.json"
		},
		AddFlags: func(o *Options, fs *pflag.FlagSet) {
			fs.StringVar(&o.InisixStorePath, "inisix-store-path", o.InisixStorePath, "Path to prefix store of inisix")
			fs.Var((*ipv6AddrList)(&o.InisixDnsServers), "inisix-dns-server", "IPv6 address of a DNS server announced to guests by inisix, repeatable")
		},
		New: (*Options).newInisix,
	}
}

func (o *Options) newInisix(_ context.Context, _ Deps) (plugin.NetworkInterface, config.Controller, error) {
	p, err := inisix.New(o.InisixStorePath, o.InisixDnsServers)
	return p, nil, err
}

type ipv6AddrList []netip.Addr

func (a *ipv6AddrList) String() string {
	ss := make([]string, 0, len(*a))
	for _, addr := range *a {
		ss = append(ss, addr.String())
	}
	return strings.Join(ss, ",")
}

func (a *ipv6AddrList) Set(s string) error {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return fmt.Errorf("invalid IPv6 address: %w", err)
	}
	if !addr.Is6() || addr.Is4In6() || addr.Zone() != "" {
		return fmt.Errorf("invalid IPv6 address %q: must be a plain IPv6 address", s)
	}
	*a = append(*a, addr)
	return nil
}

func (a *ipv6AddrList) Type() string { return "ipv6Addr" }
