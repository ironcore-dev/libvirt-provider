// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package networkinterfaceplugin

import (
	"context"
	"testing"

	"github.com/ironcore-dev/libvirt-provider/internal/plugins/networkinterface/isolated"
	. "github.com/onsi/gomega"
)

func TestIsolated(t *testing.T) {
	g := NewWithT(t)
	opts := &Options{PluginName: PluginNameIsolated}
	p, configCtrl, err := opts.New(context.Background(), Deps{})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(p).To(BeAssignableToTypeOf(&isolated.Plugin{}))
	g.Expect(configCtrl).To(BeNil())
}
