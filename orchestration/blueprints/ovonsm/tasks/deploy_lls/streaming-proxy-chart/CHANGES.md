# Changes from upstream gdn-streaming chart

This chart is a modified copy of the upstream `gdn-streaming` Helm chart
(`your-registry.example.com/your-org/gdn-streaming:2.0.0`).

The following changes were made for compatibility with Dante deployments:

## deployment.yaml

- **imagePullSecrets**: Added `{{- with .Values.imagePullSecrets }}` block to
  the pod spec so that Dante can inject NGC image pull secrets (`ngc-container-pull`).
  The upstream chart did not support `imagePullSecrets`.

## values.yaml

- **tolerations**: Added a default toleration for the `node-group=rpvm:NoSchedule`
  taint so pods can schedule on RPVM nodes out of the box.

- **imagePullSecrets**: Added the `imagePullSecrets: []` field (not present upstream)
  to support the new `imagePullSecrets` block in `deployment.yaml`.

- **nodeSelector**: Changed default from `node-type: compute` to `{}` (empty) since
  RPVM nodes do not carry the `node-type=compute` label.

- **availabilityZones**: Changed default from `enabled: true` / `zones: ["us-west-2a"]`
  to `enabled: false` / `zones: []` so pods are not pinned to a specific AZ.

- **loadBalancerService**: Removed -- the LoadBalancer service is created externally
  by Dante (or `install.sh`) before the Helm install, allowing the LB hostname to be
  discovered and injected as `env.lbDns`.
