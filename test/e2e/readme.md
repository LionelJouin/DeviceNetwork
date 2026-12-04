# End-to-end tests

Ginkgo specs that run against a **real, running cluster** with DeviceNetwork
already deployed. 

## Requirements

- Kubernetes ≥ 1.34 with DRA (`resource.k8s.io/v1`) enabled.
- NRI enabled in the container runtime.
- A schedulable node with a **spare** interface per test:
    - **`DeviceNetwork`**: a spare interface, via `--e2e.macvlan-node-name` and
    `--e2e.macvlan-interface-name`, and on the same node an interface whose name
    is not a valid device name (`ip link add 'E2E_dummy.@' type dummy`), via
    `--e2e.unusual-interface-name`.
    - **`Macvlan`**: a spare interface, via `--e2e.macvlan-node-name` and
    `--e2e.macvlan-interface-name`.
    - **`HostDevice`**: a spare, movable interface, via `--e2e.hostdevice-node-name`
    and `--e2e.hostdevice-interface-name`.
    - **`HostDevice RDMA`**: a **hardware RDMA NIC** via `--e2e.hostdevice-node-name` (the interface is
    auto-selected as the RDMA-capable one).

## Deploy DeviceNetwork

Build the image, make it reachable by the cluster nodes, and apply the manifests:

```bash
make push-image REGISTRY=<your-registry> VERSION=<your-version>  # build + tags + pushes to your registry

kubectl apply -f ./deployment
kubectl set image daemonset/devicenetwork devicenetwork=<your-registry>/devicenetwork:<your-version>
kubectl rollout status daemonset/devicenetwork --timeout=120s
```

## Run

```bash
KUBECONFIG=/path/to/kubeconfig \
go test ./test/e2e/... -v -count=1 -ginkgo.v \
    --e2e.macvlan-node-name=<node> --e2e.macvlan-interface-name=<iface> \
    --e2e.unusual-interface-name=<iface> \
    --e2e.hostdevice-node-name=<node> --e2e.hostdevice-interface-name=<iface>
```

All four flags are required. Every spec has a label, and its `Describe` has
the label of its device type. Select specs with `-ginkgo.label-filter=`:

```bash
-ginkgo.label-filter='hostdevice-attach'    # one spec
-ginkgo.label-filter='hostdevice'           # all HostDevice specs, RDMA included
-ginkgo.label-filter='!rdma'                # everything except RDMA (no RDMA hardware)
-ginkgo.label-filter='!resilience'          # skip the specs that stop the driver
```

## Writing a spec

A spec is written with the `framework` package:

- `framework.New` gives each spec a namespace of its own and deletes it, with
  the DeviceNetworks of the spec, afterwards.
- `HostDeviceNetwork`, `MacvlanNetwork`, `ClaimTemplate` and `Pod` return typed
  objects with defaults. A spec changes the fields that make its case.
- `CreateDeviceNetwork`, `CreatePod`, `RunPod`, `DeletePod` and `ClaimStatus`
  act and wait. `RestartAgent`, `StopAgent` and `StartAgent` act on the driver.
- `PublishedDevices`, `ResourceClaims`, `PodPhase`, `Interfaces`,
  `HostInterfaces` and `Exec` observe, for use with `Eventually` and
  `Consistently`.

When a spec fails, the objects of its namespace, the DeviceNetworks, the
ResourceSlices and the logs of the driver are written to
`_output/e2e-dump/<namespace>/`.

## QEMU quick start

`make e2e` provisions Alpine + k3s in QEMU, deploys, runs the suite, and tears
down. See `hack/e2e/e2e-qemu-cluster.sh` for prerequisites and manual
`up`/`deploy`/`kubeconfig`/`down` subcommands. Arguments are passed on to
`go test`: `hack/e2e/e2e-qemu.sh -ginkgo.label-filter=macvlan`.
