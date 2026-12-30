# Load Balancers

## Overview

Kubernetes Services type `LoadBalancer` will be deployed through [Vultr Load Balancers](https://www.vultr.com/products/load-balancers/). This is provisioned by the Cloud Controller Manager. For generic info and faq please visit the [Vultr LoadBalancer Doc](https://www.vultr.com/docs/vultr-load-balancers).

Examples of `LoadBalancer` resources can be found [here](examples)

## Annotations

The Vultr CCM allows you to configure your `LoadBalancer` resource to be deployed in a specific way through annotations.

The annotations are listed below. Please note that all annotations listed below **must** be prepended with `service.beta.kubernetes.io/vultr-loadbalancer-` and are case sensitive.

| Annotation (Suffix)                | Values                            | Default                                                  | Description                                                                                                                                                                                                      |
|------------------------------------|-----------------------------------|----------------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `protocol`                         | `udp`, `tcp`, `http`, `https`     | `tcp`                                                    | This is used to specify the protocol to be used for your LoadBalancer protocol.                                                                                                                                  |
| `backend-protocol`                 | `http`, `https`, `udp`, or `tcp`  | `http`, `https`, `udp`, or `tcp` depending on `protocol` | This is used to set the backend protocol from load balancer to application(s). Note: Only certain protocols can be set here; anything out of scope will be defaulted to `protocol`                               |
| `https-ports`                      | string                            |                                                          | Defines which ports should be used for HTTPS. You can pass in a comma separated list: 443,8443                                                                                                                   |
| `ssl`                              | string                            |                                                          | The string you provide should be the name of a Kubernetes TLS Secret which store your cert + key                                                                                                                 |
| `ssl-pass-through`                 | `true`, `false`                   | `false`                                                  | If you want SSL termination to happen on your `pods` or `ingress` then this must be enabled. This is to be used with the `https-ports` annotation                                                                |
| `proxy-protocol`                   | `true`, `false`                   | `false`                                                  | Indicates whether Proxy protocol should be enabled.                                                                                                                                                              |
| `healthcheck-protocol`             | `tcp` `http`                      | `tcp`                                                    | The protocol to be used for your LoadBalancer HealthCheck                                                                                                                                                        |
| `healthcheck-path`                 | string                            | `/`                                                      | The URL path to check on the back-end during health checks                                                                                                                                                       |
| `healthcheck-port`                 | int                               | `defaults to what kubernetes defines`                    | The port that should be called for health checks                                                                                                                                                                 |
| `healthcheck-check-interval`       | int                               | `15`                                                     | Interval between health checks (in seconds)                                                                                                                                                                      |
| `healthcheck-response-timeout`     | int                               | `5`                                                      | Response timeout (in seconds)                                                                                                                                                                                    |
| `healthcheck-unhealthy-threshold`  | int                               | `5`                                                      | Number of unhealthy requests before a back-end is removed                                                                                                                                                        |
| `healthcheck-healthy-threshold`    | int                               | `5`                                                      | Number of healthy requests before a back-end is added back in                                                                                                                                                    |
| `algorithm`                        | `least_connections`, `roundrobin` | `roundrobin`                                             | Balancing algorithm                                                                                                                                                                                              |
| `ssl-redirect`                     | `true`, `false`                   | `false`                                                  | Force HTTP to HTTPS                                                                                                                                                                                              |
| `sticky-session-enabled`           | `on`, `off`                       | `off`                                                    | Enables Sticky Sessions. If enabled you must provide `sticky-session-cookie-name`                                                                                                                                |
| `sticky-session-cookie-name"`      | string                            |                                                          | Name of sticky session                                                                                                                                                                                           |
| `firewall-rules`                   | string                            |                                                          | This is used to let you define your firewall rules. They must be supplied with "ip-with-with-subnet,port" format with `;` breaking up firewall rules. Example: `0.0.0.0/0,80;0.0.0.0/0,90`                       |
| `firewall-rules-cm`                | string                            |                                                          | Name of a ConfigMap in the Service namespace containing firewall rules YAML in the `firewallRules` key. If both firewall rule annotations are set, this ConfigMap annotation is used.                              |
| ~~`private-network`~~ (deprecated) | ~~`true` or `false`~~             | ~~`false`~~                                              | **Deprecated Please use vpc**. ~~This is used to attach your load balancer to a private network. If `true` the CCM will pull the `private_network_id` that is attached to the node that the CCM is running on.~~ |
| `vpc`                              | `true` or `false`                 | `false`                                                  | This is used to attach your load balancer to a private network. If `true` the CCM will pull the `vpc_id` that is attached to the node that the CCM is running on.                                                |
| `node-count`                       | int                               | `3`                                                      | Number of LoadBalancer nodes to have. Only odd numbers are supported. Defaults to 3 for high availability; set to 1 for dev/test single-node deployments.                                                                 |
| `create`                           | `true` or `false`                 | `true`                                                   | This is used to determine whether or not to create a Vultr loadbalancer                                                                                                                                          |
| `label`                            | string                            |                                                          | Custom label for the Vultr Loadbalancer rather than the default generated name                                                                                                                                   |
| `hostname`                         | string                            |                                                          | Custom domain to be used for the load balancer. Ex: `example.vultr.com`
| `use-cname`                        | `true`, `false`                   | `false`                                                  | Publish the Vultr-managed CNAME target as the Service ingress hostname instead of IP addresses. A non-empty `hostname` annotation takes precedence.
| `timeout`                          | int                               | `600`                                                    | Load balancer connection timeout (in seconds)

### Vultr-managed CNAME

To publish the load balancer's managed DNS name in `status.loadBalancer.ingress`, add:

```yaml
metadata:
  annotations:
    service.beta.kubernetes.io/vultr-loadbalancer-use-cname: "true"
```

The Service reports a hostname such as `vlb-<id>.vultrlb.com`, with no IP entries, including for dual-stack Services. DNS determines the addresses returned for this hostname. You can point a CNAME record for your own domain at this target; this annotation does not create records in your DNS zone.

The CCM reads the `cname` returned by Vultr. If it is not yet available, reconciliation retries rather than publishing an IP fallback. A non-empty `hostname` annotation overrides `use-cname`. Remove `use-cname` or set it to `"false"` to restore the default IP-based status.

Vultr may return the CNAME before its DNS records are ready. The hostname can appear in Service status before it resolves; DNS provisioning is separate from CCM reconciliation.

### Firewall Rules ConfigMap

Use `firewall-rules-cm` when firewall rules are too large for a Service annotation. The ConfigMap must be in the same namespace as the Service and must contain a `firewallRules` key with YAML grouped by IP type:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: lb-firewall-rules
data:
  firewallRules: |
    v4:
      - source: 0.0.0.0/0
        port: 80
    v6:
      - source: "::/0"
        port: 80
```


## Reverse DNS

Set either or both annotations to manage PTR targets. For a shared load balancer, configure them on only one Service.

```yaml
metadata:
  annotations:
    service.beta.kubernetes.io/vultr-loadbalancer-rdns-ipv4: "ingress.example.com"
    service.beta.kubernetes.io/vultr-loadbalancer-rdns-ipv6: "ingress.example.com;0:0:0:42,other.example.com"
```

For IPv6, separate records with semicolons. A hostname alone selects the primary address.
Use `suffix,hostname` for another address in the same /64, with one to four hexadecimal groups for the suffix.
For example, if the primary address is `2001:db8::1`, the example also sets a PTR for `2001:db8::42`.
This does not bind additional addresses. Removing an entry or annotation stops managing it and preserves the existing record.

## Using UDP

To configure a LoadBalancer to use UDP, you must set **both** the <code>protocol</code> and <code>backend-protocol</code> annotations. If you only set <code>protocol</code> to <code>udp</code>, Vultr Load Balancers will default the backend protocol to <code>tcp</code>, which may cause issues with UDP traffic.

Here is an example Service configuration for UDP:

    ---
    apiVersion: v1
    kind: Service
    metadata:
      name: udp-service
      annotations:
        service.beta.kubernetes.io/vultr-loadbalancer-backend-protocol: "udp"
        service.beta.kubernetes.io/vultr-loadbalancer-protocol: "udp"
    spec:
      type: LoadBalancer
      ports:
        - port: 80
          protocol: UDP
      selector:
        app: udp-app

Make sure both annotations are set to <code>"udp"</code> to ensure proper UDP traffic flow from the load balancer to your backend pods.
