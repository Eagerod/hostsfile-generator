# Hostsfile generator daemon
This tool is designed to support updating hostsfiles in a Kubernetes-hosted Pihole deployment.
The application runs continuously and monitors Kubernetes Services, Ingresses, and Gateway API `HTTPRoute` resources, pushing new hostsfiles to Pihole containers.

## Monitored Resources

- **Services**: Syncs service names to their cluster IP (if matching search domain).
- **Ingresses**: Syncs ingress hosts to the provided `--ingress-ip`. Supports `networking.k8s.io/v1` and `extensions/v1beta1`.
- **HTTPRoutes**: Syncs Gateway API `HTTPRoute` hostnames to `--gateway-ip` (falling back to `--ingress-ip`).

## Usage:

    hostsfile-daemon --ingress-ip 192.168.200.128 [--gateway-ip 192.168.200.200] --search-domain internal.aleemhaji.com [--gateway my-gateway]

### Flags

- `--ingress-ip`: IP address of the NGINX Ingress Controller. At least one of `--ingress-ip` / `--gateway-ip` is required.
- `--gateway-ip`: (Optional) IP address of the Gateway frontend, used for `HTTPRoute` entries. When empty, falls back to `--ingress-ip` (with a startup warning).
- `--search-domain`: (Required) Search domain to append to bare hostnames.
- `--gateway`: (Optional) If provided, only `HTTPRoute` resources referencing this Gateway (format: `name` or `namespace/name`) will be processed.

### Environment Variables

Required if running outside a Kubernetes pod:

    export SERVER_IP=<Kubernetes API Server Hostname>
    export SERVICE_ACCOUNT_TOKEN=<Secret>
    export PIHOLE_POD_NAME=<Some pod name>

## RBAC Permissions

The daemon requires a ServiceAccount with the following permissions:

```yaml
rules:
- apiGroups: [""]
  resources: ["services"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["networking.k8s.io", "extensions"]
  resources: ["ingresses"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["gateway.networking.k8s.io"]
  resources: ["httproutes"]
  verbs: ["get", "list", "watch"]
```

