package vultr

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/vultr/govultr/v3"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	annoReverseV4 = "service.beta.kubernetes.io/vultr-loadbalancer-rdns-ipv4"
	annoReverseV6 = "service.beta.kubernetes.io/vultr-loadbalancer-rdns-ipv6"
)

func ptrName(s string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
}

func ptrTarget(s string) (string, error) {
	name := ptrName(s)
	if len(validation.IsDNS1123Subdomain(name)) != 0 || !strings.Contains(name, ".") {
		return "", fmt.Errorf("invalid PTR hostname %q", s)
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return "", fmt.Errorf("PTR target %q must be a hostname", s)
	}
	return name, nil
}

// A bare hostname selects the primary address. A suffix selects the low 64 bits in the LB's /64.
func ipv6PTRs(primary, value string) ([]govultr.LBReverseIPV6, error) {
	base, err := netip.ParseAddr(primary)
	if err != nil || !base.Is6() || base.Is4In6() {
		return nil, fmt.Errorf("%s requires an assigned IPv6 address", annoReverseV6)
	}
	seen := make(map[netip.Addr]bool)
	var records []govultr.LBReverseIPV6
	for _, item := range strings.Split(value, ";") {
		addr := base
		host := item
		if suffix, target, ok := strings.Cut(item, ","); ok {
			host = target
			suffix = strings.TrimSpace(suffix)
			low, err := netip.ParseAddr("::" + suffix)
			if suffix == "" || err != nil || low.Zone() != "" || strings.Count(suffix, ":") > 3 || strings.Contains(suffix, ".") {
				return nil, fmt.Errorf("invalid IPv6 PTR suffix %q", suffix)
			}
			ip, bits := base.As16(), low.As16()
			copy(ip[8:], bits[8:])
			addr = netip.AddrFrom16(ip)
		}
		if seen[addr] {
			return nil, fmt.Errorf("duplicate PTR for %s", addr)
		}
		seen[addr] = true
		name, err := ptrTarget(host)
		if err != nil {
			return nil, err
		}
		records = append(records, govultr.LBReverseIPV6{IP: addr.String(), Domain: name})
	}
	return records, nil
}

func hasPTR(s *v1.Service) bool {
	return s.Annotations[annoReverseV4] != "" || s.Annotations[annoReverseV6] != ""
}

// Only one Service should write PTRs on a shared LB. Refuse competing owners rather than alternating writes.
func (l *loadbalancers) checkPTROwner(ctx context.Context, s *v1.Service, id string) error {
	if !hasSharedLoadBalancerLabel(s) {
		return nil
	}
	if err := l.GetKubeClient(); err != nil {
		return err
	}
	services, err := l.kubeClient.CoreV1().Services(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	for i := range services.Items {
		other := &services.Items[i]
		if sameService(s, other) || !hasPTR(other) || other.Spec.Type != v1.ServiceTypeLoadBalancer {
			continue
		}
		if strings.TrimSpace(other.Annotations[annoVultrLoadBalancerID]) == id || other.Annotations[annoVultrLoadBalancerLabel] == s.Annotations[annoVultrLoadBalancerLabel] {
			return fmt.Errorf("shared load balancer PTR records already requested by %s/%s", other.Namespace, other.Name)
		}
	}
	return nil
}

func (l *loadbalancers) reconcileReverseDNS(ctx context.Context, s *v1.Service, lb *govultr.LoadBalancer) error {
	if !hasPTR(s) {
		return nil
	}
	var v4 string
	var v6 []govultr.LBReverseIPV6
	var err error
	if value := s.Annotations[annoReverseV4]; value != "" {
		v4, err = ptrTarget(value)
		if err != nil {
			return fmt.Errorf("%s: %w", annoReverseV4, err)
		}
	}
	if value := s.Annotations[annoReverseV6]; value != "" {
		v6, err = ipv6PTRs(lb.IPV6, value)
		if err != nil {
			return fmt.Errorf("%s: %w", annoReverseV6, err)
		}
	}
	if ownerErr := l.checkPTROwner(ctx, s, lb.ID); ownerErr != nil {
		return ownerErr
	}
	api := l.client.LoadBalancer
	current, _, err := api.GetReverseDNS(ctx, lb.ID) //nolint:bodyclose
	if err != nil {
		return fmt.Errorf("read load balancer reverse DNS: %w", err)
	}
	if current.IPV4 == nil && current.IPV6 == nil {
		return fmt.Errorf("missing reverse DNS data for load balancer %s", lb.ID)
	}
	if v4 != "" && (len(current.IPV4) == 0 || ptrName(current.IPV4[0]) != v4) {
		if err := api.UpdateReverseIPV4(ctx, lb.ID, v4); err != nil {
			return fmt.Errorf("update IPv4 PTR: %w", err)
		}
	}
	existing := make(map[string]string)
	for _, record := range current.IPV6 {
		if ip, err := netip.ParseAddr(record.IP); err == nil {
			existing[ip.String()] = ptrName(record.Domain)
		}
	}
	var changes []govultr.LBReverseIPV6
	for _, record := range v6 {
		if existing[record.IP] != record.Domain {
			changes = append(changes, record)
		}
	}
	if len(changes) > 0 {
		if err := api.AddReverseIPV6(ctx, lb.ID, changes); err != nil {
			return fmt.Errorf("update IPv6 PTRs: %w", err)
		}
	}
	return nil
}
