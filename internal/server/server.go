// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"sync"

	"github.com/digitalocean/go-libvirt"
	"github.com/go-logr/logr"
	"github.com/google/uuid"
	iri "github.com/ironcore-dev/ironcore/iri/apis/machine/v1alpha1"
	"github.com/ironcore-dev/ironcore/iri/common/idgen"
	"github.com/ironcore-dev/libvirt-provider/api"
	libvirtutils "github.com/ironcore-dev/libvirt-provider/internal/libvirt/utils"
	"github.com/ironcore-dev/libvirt-provider/internal/mcr"
	"github.com/ironcore-dev/libvirt-provider/internal/plugins/volume"
	"github.com/ironcore-dev/libvirt-provider/internal/utils"
	claim "github.com/ironcore-dev/provider-utils/claimutils/claim"
	"github.com/ironcore-dev/provider-utils/eventutils/recorder"
	"github.com/ironcore-dev/provider-utils/requestutils"
	"github.com/ironcore-dev/provider-utils/storeutils/store"
	ctrl "sigs.k8s.io/controller-runtime"
)

var _ iri.MachineRuntimeServer = (*Server)(nil)

type Server struct {
	iri.UnimplementedMachineRuntimeServer

	baseURL *url.URL

	idGen idgen.IDGen

	machineStore store.Store[*api.Machine]
	eventStore   recorder.EventStore

	volumePlugins   *volume.PluginManager
	machineClasses  MachineClassRegistry
	resourceClaimer claim.Claimer

	execRequestCache requestutils.Cache[*iri.ExecRequest]
	activeConsoles   sync.Map
	libvirt          *libvirt.Libvirt
	consoleLibvirt   func(ctx context.Context) (*libvirtutils.Conn, error)

	enableHugepages bool

	guestAgent api.GuestAgent
}

type Options struct {
	// BaseURL is the base URL in form http(s)://host:port/path?query to produce request URLs relative to.
	BaseURL string

	Libvirt *libvirt.Libvirt

	ConsoleLibvirt func(ctx context.Context) (*libvirtutils.Conn, error)

	IDGen idgen.IDGen

	MachineStore store.Store[*api.Machine]
	EventStore   recorder.EventStore

	MachineClasses MachineClassRegistry

	VolumePlugins   *volume.PluginManager
	ResourceClaimer claim.Claimer
	EnableHugepages bool
	GuestAgent      api.GuestAgent
}

func setOptionsDefaults(o *Options) {
	if o.IDGen == nil {
		o.IDGen = utils.IdGenerateFunc(uuid.NewString)
	}
}

func New(opts Options) (*Server, error) {
	setOptionsDefaults(&opts)

	if opts.ResourceClaimer == nil {
		return nil, fmt.Errorf("ResourceClaimer is required")
	}

	if opts.ConsoleLibvirt == nil {
		return nil, fmt.Errorf("ConsoleLibvirt is required")
	}

	baseURL, err := url.ParseRequestURI(opts.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base url %q: %w", opts.BaseURL, err)
	}

	return &Server{
		baseURL:          baseURL,
		idGen:            opts.IDGen,
		libvirt:          opts.Libvirt,
		consoleLibvirt:   opts.ConsoleLibvirt,
		machineStore:     opts.MachineStore,
		eventStore:       opts.EventStore,
		resourceClaimer:  opts.ResourceClaimer,
		volumePlugins:    opts.VolumePlugins,
		machineClasses:   opts.MachineClasses,
		enableHugepages:  opts.EnableHugepages,
		guestAgent:       opts.GuestAgent,
		execRequestCache: requestutils.NewCache[*iri.ExecRequest](),
		activeConsoles:   sync.Map{},
	}, nil
}

func (s *Server) loggerFrom(ctx context.Context, keysWithValues ...interface{}) logr.Logger {
	return ctrl.LoggerFrom(ctx, keysWithValues...)
}

type MachineClassRegistry interface {
	Get(volumeClassName string) (*mcr.MachineClass, bool)
	List() []*mcr.MachineClass
}

func (s *Server) buildURL(method string, token string) string {
	return s.baseURL.ResolveReference(&url.URL{
		Path: path.Join(method, token),
	}).String()
}
