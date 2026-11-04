// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"context"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"

	networkingv1alpha1 "github.com/ironcore-dev/ironcore/api/networking/v1alpha1"
	utilcertificate "github.com/ironcore-dev/ironcore/utils/certificate"
	"github.com/ironcore-dev/ironcore/utils/client/config"
	"github.com/ironcore-dev/libvirt-provider/internal/plugins/networkinterface/apinet"
	"github.com/ironcore-dev/provider-utils/plugin"
	"github.com/spf13/pflag"
	certificatesv1 "k8s.io/api/certificates/v1"
)

const (
	apinetFieldOwner     = "networking.ironcore.dev/libvirt-provider"
	apinetMachineIDLabel = "libvirt-provider.ironcore.dev/machine-id"
)

func init() {
	Registry[PluginNameAPInet] = Registration{
		AddFlags: func(o *Options, fs *pflag.FlagSet) {
			fs.StringVar(&o.APInetNodeName, "apinet-node-name", "", "APInet node name")
			o.GetConfigOptions.BindFlags(fs, config.WithNamePrefix("apinet-"))
		},
		New: (*Options).newAPInet,
	}
}

func (o *Options) newAPInet(ctx context.Context, deps Deps) (plugin.NetworkInterface, config.Controller, error) {
	if o.APInetNodeName == "" {
		return nil, nil, fmt.Errorf("must specify apinet-node-name")
	}

	getter, err := config.NewGetter(config.GetterOptions{
		Name:       "libvirt-provider-apinet-plugin",
		SignerName: certificatesv1.KubeAPIServerClientSignerName,
		Template: &x509.CertificateRequest{
			Subject: pkix.Name{
				CommonName:   networkingv1alpha1.NetworkPluginUserNamePrefix + o.APInetNodeName,
				Organization: []string{networkingv1alpha1.NetworkPluginsGroup},
			},
		},
		GetUsages: utilcertificate.DefaultKubeAPIServerClientGetUsages,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("error creating getter: %w", err)
	}

	cfg, configCtrl, err := getter.GetConfig(ctx, &o.GetConfigOptions)
	if err != nil {
		return nil, nil, fmt.Errorf("error getting apinet config: %w", err)
	}

	p, err := apinet.New(apinet.Options{
		NodeName:       o.APInetNodeName,
		RestConfig:     cfg,
		FieldOwner:     apinetFieldOwner,
		MachineIDLabel: apinetMachineIDLabel,
		MachineExists:  deps.MachineExists,
		EnqueueMachine: deps.EnqueueMachine,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("error creating apinet plugin: %w", err)
	}
	return p, configCtrl, nil
}
