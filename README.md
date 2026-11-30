# libvirt-provider

[![REUSE status](https://api.reuse.software/badge/github.com/ironcore-dev/libvirt-provider)](https://api.reuse.software/info/github.com/ironcore-dev/libvirt-provider)
[![GitHub License](https://img.shields.io/static/v1?label=License&message=Apache-2.0&color=blue)](LICENSE)
[![PRs Welcome](https://img.shields.io/badge/PRs-welcome-brightgreen.svg)](https://makeapullrequest.com)

`libvirt-provider` is a Libvirt based provider implementation of the [ironcore](https://github.com/ironcore-dev/ironcore) `Machine` type.

Please consult the [project documentation](https://ironcore-dev.github.io/libvirt-provider/) for additional information.

### How it works
This project aims to follow the Kubernetes [Operator pattern](https://kubernetes.io/docs/concepts/extend-kubernetes/operator/)

It uses [Controllers](https://kubernetes.io/docs/concepts/architecture/controller/)
which provides a reconcile function responsible for synchronizing resources until the desired state is reached on the cluster

### Machine power
- **Off:** the provider requests a guest-agent shutdown (if configured) or an ACPI shutdown, and re-sends it until
  `--gc-vm-graceful-shutdown-timeout` expires. It then force-stops the domain and emits a `DomainDestroySucceeded` event.
- A powered-off Machine reports `Terminated`. Its disks and network interfaces are retained until deletion.
  The domain is not started while Off, including for a Machine created with Off and after a provider restart.
- Volume and network interface changes made while Off are applied at the next power On.
- **On:** the same Machine is started again with its retained disks.
- While On is desired, a guest-initiated poweroff or crash still leads to the domain being recreated.

## Licensing

Copyright 2025 SAP SE or an SAP affiliate company and IronCore contributors. Please see our [LICENSE](LICENSE) for
copyright and license information. Detailed information including third-party components and their licensing/copyright
information is available [via the REUSE tool](https://api.reuse.software/info/github.com/ironcore-dev/libvirt-provider).

<p align="center"><img alt="Bundesministerium für Wirtschaft und Energie (BMWE)-EU funding logo" src="https://apeirora.eu/assets/img/BMWK-EU.png" width="400"/></p>
