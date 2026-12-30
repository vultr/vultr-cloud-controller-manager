package vultr

import (
	"testing"

	v1 "k8s.io/api/core/v1"
)

func TestHealthCheckServicePort(t *testing.T) {
	svc := lookupTestService(map[string]string{annoVultrHealthCheckPath: "/healthz"})
	svc.Spec.Ports = []v1.ServicePort{{Port: 80, NodePort: 30891}, {Port: 443, NodePort: 31247}, {Port: 10254, NodePort: 32736}}
	for port, want := range map[string]int{"": 30891, "80": 30891, "10254": 32736, "9999": 0, "invalid": 0} {
		delete(svc.Annotations, annoVultrHealthCheckPort)
		if port != "" {
			svc.Annotations[annoVultrHealthCheckPort] = port
		}
		hc, err := buildHealthChecks(svc)
		if want == 0 {
			if err == nil {
				t.Errorf("expected an error for %q", port)
			}
		} else if err != nil || hc.Port != want || hc.Protocol != "http" {
			t.Errorf("port %q: got %+v, %v; want HTTP on %d", port, hc, err, want)
		}
	}
}
