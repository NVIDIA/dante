# Native DPU extension image pulls

NICo's native DPU extension manager configures containerd to use
`socks5://socks.forge:1888`. The upstream NICo source requires this site
dependency but does not ship a SOCKS server component.

This image packages Ubuntu noble's `microsocks` version `1.0.3-2` on the pinned
Ubuntu 24.04 base recorded in `Dockerfile`. The installed package versions are
recorded inside the image at `/usr/share/nico-socks-packages.txt`.

`build-socks.sh` builds the image during the normal local workflow.
`attach-nico.sh` deploys it on the simulated admin network at
`192.168.49.206:1888`; the existing DNS relay at `192.168.49.1` answers
`socks.forge` with that address. The process binds only the admin address and
uses its ordinary Kubernetes pod interface for upstream connections. It has
no public Service, host port, or guest command override. Attachment teardown
restores the previously captured deployment, or removes the newly created one.

The positive selected extension tests pull the original public `busybox` and
`busybox:1.36` images. The invalid-image test must continue to fail its image
pull through this same real proxy path. Registry and tag failures must not be
converted into successful responses.
