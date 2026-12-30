// Package vultr is vultr cloud specific implementation
package vultr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/asaskevich/govalidator"
	"github.com/vultr/govultr/v3"
	"github.com/vultr/metadata"
	"go.yaml.in/yaml/v3"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	cloudprovider "k8s.io/cloud-provider"
	"k8s.io/klog/v2"
)

const (
	annoVultrReservedIP = "service.beta.kubernetes.io/vultr-loadbalancer-reserved-ip"

	// annoVultrLoadBalancerLabel is used to set custom labels for load balancers
	annoVultrLoadBalancerLabel = "service.beta.kubernetes.io/vultr-loadbalancer-label"

	// annoVultrLoadBalancerID is used to identify individual Vultr load balancers, this is managed by the CCM
	annoVultrLoadBalancerID = "service.beta.kubernetes.io/vultr-loadbalancer-id"

	// annoVultrLoadBalancerCreate defaults to true and is to specify whether or not to create a VLB for the svc
	annoVultrLoadBalancerCreate = "service.beta.kubernetes.io/vultr-loadbalancer-create"

	// annoVultrLBProtocol is the annotation used to specify
	// which protocol should be used for a Load Balancer.
	// Note that if annoVultrLBHTTPSPorts is defined then this will be overridden to HTTPS
	annoVultrLBProtocol = "service.beta.kubernetes.io/vultr-loadbalancer-protocol"

	// annoVultrLBHTTPSPorts is the annotation used to specify
	// which ports should be used for HTTPS.
	// You can pass in a comma separated list: 443,8443
	annoVultrLBHTTPSPorts = "service.beta.kubernetes.io/vultr-loadbalancer-https-ports"

	// annoVultrLBSSLPassthrough is the annotation used to specify
	// whether or not you do not wish to have SSL termination on the load balancer
	// default is false to enable set to true
	annoVultrLBSSLPassthrough = "service.beta.kubernetes.io/vultr-loadbalancer-ssl-pass-through" //nolint

	// annoVultrLBSSL is the annotation used to specify
	// which TLS secret you want to be used for your load balancers SSL
	annoVultrLBSSL = "service.beta.kubernetes.io/vultr-loadbalancer-ssl"

	// annoVultrLBAUTOSSL is the annotation used to specify
	// which kubernetes secret containing the domain zone and sub domain
	// you want to be used for your load balancers Auto SSL
	annoVultrLBAutoSSL = "service.beta.kubernetes.io/vultr-loadbalancer-auto-ssl"

	// annoVultrLBBackendProtocol backend protocol
	annoVultrLBBackendProtocol = "service.beta.kubernetes.io/vultr-loadbalancer-backend-protocol"

	// annoVultrHostname is the hostname used for VLB to prevent hairpinning
	annoVultrHostname = "service.beta.kubernetes.io/vultr-loadbalancer-hostname"

	// annoVultrUseCNAME publishes the Vultr-managed DNS name instead of IP addresses.
	annoVultrUseCNAME = "service.beta.kubernetes.io/vultr-loadbalancer-use-cname"

	annoVultrHealthCheckPath               = "service.beta.kubernetes.io/vultr-loadbalancer-healthcheck-path"
	annoVultrHealthCheckProtocol           = "service.beta.kubernetes.io/vultr-loadbalancer-healthcheck-protocol"
	annoVultrHealthCheckPort               = "service.beta.kubernetes.io/vultr-loadbalancer-healthcheck-port"
	annoVultrHealthCheckInterval           = "service.beta.kubernetes.io/vultr-loadbalancer-healthcheck-check-interval"
	annoVultrHealthCheckResponseTimeout    = "service.beta.kubernetes.io/vultr-loadbalancer-healthcheck-response-timeout"
	annoVultrHealthCheckUnhealthyThreshold = "service.beta.kubernetes.io/vultr-loadbalancer-healthcheck-unhealthy-threshold"
	annoVultrHealthCheckHealthyThreshold   = "service.beta.kubernetes.io/vultr-loadbalancer-healthcheck-healthy-threshold"

	annoVultrAlgorithm     = "service.beta.kubernetes.io/vultr-loadbalancer-algorithm"
	annoVultrSSLRedirect   = "service.beta.kubernetes.io/vultr-loadbalancer-ssl-redirect"
	annoVultrProxyProtocol = "service.beta.kubernetes.io/vultr-loadbalancer-proxy-protocol"
	annoVultrLBHTTP2       = "service.beta.kubernetes.io/vultr-loadbalancer-http2"
	annoVultrLBHTTP3       = "service.beta.kubernetes.io/vultr-loadbalancer-http3"
	annoVultrLBTimeout     = "service.beta.kubernetes.io/vultr-loadbalancer-timeout"

	annoVultrStickySessionEnabled    = "service.beta.kubernetes.io/vultr-loadbalancer-sticky-session-enabled"
	annoVultrStickySessionCookieName = "service.beta.kubernetes.io/vultr-loadbalancer-sticky-session-cookie-name"

	annoVultrFirewallRules   = "service.beta.kubernetes.io/vultr-loadbalancer-firewall-rules"
	annoVultrFirewallRulesCM = "service.beta.kubernetes.io/vultr-loadbalancer-firewall-rules-cm"
	firewallRulesCMKey       = "firewallRules"
	annoVultrPrivateNetwork  = "service.beta.kubernetes.io/vultr-loadbalancer-private-network"
	annoVultrVPC             = "service.beta.kubernetes.io/vultr-loadbalancer-vpc"

	annoVultrNodeCount = "service.beta.kubernetes.io/vultr-loadbalancer-node-count"

	// annoVultrLBSSLLastUpdatedTime is used to keep track of when a SVC is updated due to the SSL secret being updated
	annoVultrLBSSLLastUpdatedTime = "service.beta.kubernetes.io/vultr-loadbalancer-ssl-last-updated"

	// Supported Protocols
	protocolHTTP  = "http"
	protocolHTTPS = "https"
	protocolTCP   = "tcp"
	protocolUDP   = "udp"

	healthCheckInterval  = 15
	healthCheckResponse  = 5
	healthCheckUnhealthy = 5
	healthCheckHealthy   = 5

	defaultLBTimeout = 600

	syncTimeout = 10

	lbStatusActive = "active"

	// lbMissingMessage is the API error text for an unknown load balancer ID in
	// lower case, also matched by terraform-provider-vultr.
	lbMissingMessage = "load balancer subscription id not found"
)

const (
	logLevelError = 2
	logLevelDebug = 3
	logLevelTrace = 4
)

var errLbNotFound = fmt.Errorf("loadbalancer not found")
var _ cloudprovider.LoadBalancer = &loadbalancers{}

type loadbalancers struct {
	client *govultr.Client
	zone   string

	kubeClient kubernetes.Interface
}

// LBIDValidationError represents an error that occurs during load balancer ID validation
// and indicates whether the annotation should be updated
type LBIDValidationError struct {
	Message      string
	ShouldUpdate bool
}

func (e *LBIDValidationError) Error() string {
	return e.Message
}

func newLoadbalancers(client *govultr.Client, zone string) cloudprovider.LoadBalancer {
	client.OnRequestCompleted(recordAPIStatus)
	return &loadbalancers{client: client, zone: zone}
}

func (l *loadbalancers) GetLoadBalancer(ctx context.Context, _ string, service *v1.Service) (status *v1.LoadBalancerStatus, exists bool, err error) {
	lb, err := l.getVultrLB(ctx, service)
	if err != nil {
		if err == errLbNotFound {
			return nil, false, nil
		}
		return nil, false, err
	}

	ingress, err := l.buildLoadBalancerIngress(service, lb)
	if err != nil {
		return nil, true, err
	}

	return &v1.LoadBalancerStatus{
		Ingress: ingress,
	}, true, nil
}

func (l *loadbalancers) GetLoadBalancerName(_ context.Context, _ string, service *v1.Service) string {
	if label, ok := service.Annotations[annoVultrLoadBalancerLabel]; ok {
		return label
	}
	return getDefaultLBName(service)
}

func getDefaultLBName(service *v1.Service) string {
	return cloudprovider.DefaultLoadBalancerName(service)
}

func (l *loadbalancers) EnsureLoadBalancer(ctx context.Context, clusterName string, service *v1.Service, nodes []*v1.Node) (*v1.LoadBalancerStatus, error) {
	// Check if creation is disabled
	if create, ok := service.Annotations[annoVultrLoadBalancerCreate]; ok {
		if strings.EqualFold(create, "false") {
			return nil, cloudprovider.ImplementedElsewhere
		}
	}

	lb, err := l.getVultrLB(ctx, service)
	if err != nil {
		if id, ok := service.Annotations[annoVultrLoadBalancerID]; ok && err == errLbNotFound {
			// LoadBalancer has ID but cannot be found
			return nil, fmt.Errorf("load balancer ID %q for service '%s/%s' not found", id, service.Namespace, service.Name)
		}
		if err == errLbNotFound {
			// Load balancer doesn't exist, create new one
			return l.createNewLoadBalancer(ctx, clusterName, service, nodes)
		}
		return nil, err
	}

	// Load balancer exists
	klog.Infof("Load balancer exists for cluster %q", clusterName)
	klog.Infof("Found load balancer: %q", lb.Label)

	// Set and validate the Vultr VLB ID annotation
	if setErr := l.setAndValidateLBIDAnnotation(ctx, service, lb.ID); setErr != nil {
		return nil, setErr
	}

	if lb.Status != lbStatusActive {
		return nil, fmt.Errorf("load-balancer is not yet active - current status: %s", lb.Status)
	}

	if updateErr := l.updateLoadBalancerWithLB(ctx, clusterName, service, nodes, lb); updateErr != nil {
		if isLBActivating(updateErr) {
			ingress, ingressErr := l.buildLoadBalancerIngress(service, lb)
			if ingressErr != nil {
				return nil, ingressErr
			}
			if len(ingress) > 0 {
				klog.V(2).Infof("LB %s update deferred: nodes still activating; returning current ingress and retrying in background", lb.ID)
				l.retryLBUpdateAsync(ctx, lb.ID, clusterName, service, nodes)
				return &v1.LoadBalancerStatus{Ingress: ingress}, nil
			}
		}
		return nil, updateErr
	}

	ingress, err := l.buildLoadBalancerIngress(service, lb)
	if err != nil {
		return nil, err
	}
	return &v1.LoadBalancerStatus{
		Ingress: ingress,
	}, nil
}

func (l *loadbalancers) UpdateLoadBalancer(ctx context.Context, clusterName string, service *v1.Service, nodes []*v1.Node) error {
	klog.V(3).Info("Called UpdateLoadBalancers")

	// Single call to get the load balancer
	lb, err := l.getVultrLB(ctx, service)
	if err != nil {
		return err
	}

	return l.updateLoadBalancerWithLB(ctx, clusterName, service, nodes, lb)
}

func (l *loadbalancers) updateLoadBalancerWithLB(ctx context.Context, _ string, service *v1.Service, nodes []*v1.Node, lb *govultr.LoadBalancer) error {
	// Set the Vultr VLB ID annotation if not present
	if _, ok := service.Annotations[annoVultrLoadBalancerID]; !ok {
		if err := l.GetKubeClient(); err != nil {
			return fmt.Errorf("failed to get kubeclient to update service: %s", err)
		}

		// Use patch to atomically set the annotation
		patchData := map[string]interface{}{
			"metadata": map[string]interface{}{
				"annotations": map[string]string{
					annoVultrLoadBalancerID: lb.ID,
				},
			},
		}

		patchBytes, err := json.Marshal(patchData)
		if err != nil {
			return fmt.Errorf("failed to marshal patch: %w", err)
		}

		_, err = l.kubeClient.CoreV1().Services(service.Namespace).
			Patch(ctx, service.Name, types.StrategicMergePatchType, patchBytes, metav1.PatchOptions{})
		if err != nil {
			return fmt.Errorf("failed to annotate service with loadbalancer ID %q: %s", lb.ID, err)
		}
	}

	lbReq, err := l.buildLoadBalancerRequest(ctx, service, nodes)
	if err != nil {
		return fmt.Errorf("failed to create load balancer request: %s", err)
	}
	sharedLB := hasSharedLoadBalancerLabel(service)
	if sharedLB {
		lbReq.ForwardingRules = nil
	}

	if err := l.client.LoadBalancer.Update(ctx, lb.ID, lbReq); err != nil {
		return fmt.Errorf("failed to update LB: %s", err)
	}

	if sharedLB {
		if err := l.reconcileSharedForwardingRules(ctx, lb.ID, service); err != nil {
			return fmt.Errorf("failed to reconcile shared LB forwarding rules: %s", err)
		}
	}

	return nil
}

func (l *loadbalancers) EnsureLoadBalancerDeleted(ctx context.Context, _ string, service *v1.Service) error {
	lb, err := l.getVultrLB(ctx, service)
	if err != nil {
		if err == errLbNotFound {
			return nil // Already deleted or doesn't exist
		}
		return err
	}

	if hasSharedLoadBalancerLabel(service) {
		referenced, referenceErr := l.sharedLoadBalancerStillReferenced(ctx, service, lb.ID)
		if referenceErr != nil {
			return referenceErr
		}

		if referenced {
			return l.deleteServiceForwardingRules(ctx, lb.ID, service)
		}
	}

	err = l.client.LoadBalancer.Delete(ctx, lb.ID)
	if err != nil {
		return err
	}

	return nil
}

func hasSharedLoadBalancerLabel(service *v1.Service) bool {
	label, ok := service.Annotations[annoVultrLoadBalancerLabel]
	return ok && label != ""
}

func (l *loadbalancers) reconcileSharedForwardingRules(ctx context.Context, lbID string, service *v1.Service) error {
	desiredRules, err := buildForwardingRules(service)
	if err != nil {
		return err
	}

	existingRules, err := l.listForwardingRules(ctx, lbID)
	if err != nil {
		return err
	}

	existingByFrontend := map[string]govultr.ForwardingRule{}
	for _, rule := range existingRules {
		existingByFrontend[forwardingRuleFrontendKey(rule)] = rule
	}

	for _, desired := range desiredRules {
		existing, ok := existingByFrontend[forwardingRuleFrontendKey(desired)]
		if !ok {
			if _, _, err := l.client.LoadBalancer.CreateForwardingRule(ctx, lbID, &desired); err != nil { //nolint:bodyclose
				return err
			}
			continue
		}

		if forwardingRulesEqual(existing, desired) {
			continue
		}

		if err := l.client.LoadBalancer.DeleteForwardingRule(ctx, lbID, existing.RuleID); err != nil {
			return err
		}
		if _, _, err := l.client.LoadBalancer.CreateForwardingRule(ctx, lbID, &desired); err != nil { //nolint:bodyclose
			return err
		}
	}

	return nil
}

func (l *loadbalancers) deleteServiceForwardingRules(ctx context.Context, lbID string, service *v1.Service) error {
	desiredRules, err := buildForwardingRules(service)
	if err != nil {
		return err
	}

	serviceRuleFrontends := map[string]struct{}{}
	for _, rule := range desiredRules {
		serviceRuleFrontends[forwardingRuleFrontendKey(rule)] = struct{}{}
	}

	existingRules, err := l.listForwardingRules(ctx, lbID)
	if err != nil {
		return err
	}

	for _, rule := range existingRules {
		if _, ok := serviceRuleFrontends[forwardingRuleFrontendKey(rule)]; !ok {
			continue
		}

		if err := l.client.LoadBalancer.DeleteForwardingRule(ctx, lbID, rule.RuleID); err != nil {
			return err
		}
	}

	return nil
}

func (l *loadbalancers) listForwardingRules(ctx context.Context, lbID string) ([]govultr.ForwardingRule, error) {
	listOptions := &govultr.ListOptions{PerPage: 25}
	var rules []govultr.ForwardingRule

	for {
		pageRules, meta, resp, err := l.client.LoadBalancer.ListForwardingRules(ctx, lbID, listOptions)
		if resp != nil {
			if closeErr := resp.Body.Close(); closeErr != nil {
				return nil, closeErr
			}
		}
		if err != nil {
			return nil, err
		}

		rules = append(rules, pageRules...)
		if meta == nil || meta.Links == nil || meta.Links.Next == "" {
			break
		}
		listOptions.Cursor = meta.Links.Next
	}

	return rules, nil
}

func forwardingRuleFrontendKey(rule govultr.ForwardingRule) string {
	return fmt.Sprintf("%s/%d", strings.ToLower(rule.FrontendProtocol), rule.FrontendPort)
}

func forwardingRulesEqual(a, b govultr.ForwardingRule) bool {
	return strings.EqualFold(a.FrontendProtocol, b.FrontendProtocol) &&
		a.FrontendPort == b.FrontendPort &&
		strings.EqualFold(a.BackendProtocol, b.BackendProtocol) &&
		a.BackendPort == b.BackendPort
}

func (l *loadbalancers) sharedLoadBalancerStillReferenced(ctx context.Context, service *v1.Service, lbID string) (bool, error) {
	label := service.Annotations[annoVultrLoadBalancerLabel]
	if err := l.GetKubeClient(); err != nil {
		return false, fmt.Errorf("failed to get kubeclient: %s", err)
	}

	services, err := l.kubeClient.CoreV1().Services(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, fmt.Errorf("failed to list services referencing shared load balancer label %q: %s", label, err)
	}

	for i := range services.Items {
		candidate := &services.Items[i]
		if sameService(candidate, service) {
			continue
		}

		if candidate.Annotations[annoVultrLoadBalancerLabel] == label {
			return true, nil
		}

		if strings.TrimSpace(candidate.Annotations[annoVultrLoadBalancerID]) == lbID && candidate.Annotations[annoVultrLoadBalancerLabel] != "" {
			return true, nil
		}
	}

	return false, nil
}

func sameService(a, b *v1.Service) bool {
	if a.UID != "" && b.UID != "" {
		return a.UID == b.UID
	}

	return a.Namespace == b.Namespace && a.Name == b.Name
}

func (l *loadbalancers) createNewLoadBalancer(ctx context.Context, clusterName string, service *v1.Service, nodes []*v1.Node) (*v1.LoadBalancerStatus, error) {
	klog.Infof("Load balancer for cluster %q doesn't exist, creating", clusterName)
	lbReq, err := l.buildLoadBalancerRequest(ctx, service, nodes)
	if err != nil {
		return nil, err
	}
	lbReq.Region = l.zone
	// A reservation can only be attached at creation. Never fall back to a dynamic IP.
	if value, ok := service.Annotations[annoVultrReservedIP]; ok {
		id := strings.TrimSpace(value)
		if !govalidator.IsUUID(id) {
			return nil, fmt.Errorf("%s must contain a reserved IPv4 subscription UUID", annoVultrReservedIP)
		}
		lbReq.ReservedIPV4 = id
	}
	lb, _, err := l.client.LoadBalancer.Create(ctx, lbReq) //nolint:bodyclose
	if err != nil {
		return nil, fmt.Errorf("failed to create load-balancer: %s", err)
	}
	klog.Infof("Created load balancer %q", lb.ID)
	// Set and validate the Vultr VLB ID annotation
	if setErr := l.setAndValidateLBIDAnnotation(ctx, service, lb.ID); setErr != nil {
		return nil, setErr
	}
	if lb.Status != lbStatusActive {
		return nil, fmt.Errorf("load-balancer is not yet active - current status: %s", lb.Status)
	}

	ingress, err := l.buildLoadBalancerIngress(service, lb)
	if err != nil {
		return nil, err
	}
	return &v1.LoadBalancerStatus{
		Ingress: ingress,
	}, nil
}

func (l *loadbalancers) buildLoadBalancerIngress(service *v1.Service, lb *govultr.LoadBalancer) ([]v1.LoadBalancerIngress, error) {
	var ingress []v1.LoadBalancerIngress
	enabledIPv6 := checkEnabledIPv6(service)

	// Check if hostname annotation is set and valid
	if hostnameAnnotation, ok := service.Annotations[annoVultrHostname]; ok && hostnameAnnotation != "" {
		if govalidator.IsDNSName(hostnameAnnotation) {
			hostname := hostnameAnnotation
			klog.Infof("setting hostname for loadbalancer to: %s", hostname)
			ingress = append(ingress, v1.LoadBalancerIngress{Hostname: hostname})
			return ingress, nil
		}
		return nil, fmt.Errorf("hostname %s is not a valid DNS name", hostnameAnnotation)
	}

	if value := service.Annotations[annoVultrUseCNAME]; value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return nil, fmt.Errorf("invalid %s value %q: %w", annoVultrUseCNAME, value, err)
		}
		if enabled {
			hostname := lb.CNAME
			if hostname == "" {
				return nil, fmt.Errorf("load balancer %s CNAME is not yet available", lb.ID)
			}
			if !govalidator.IsDNSName(hostname) {
				return nil, fmt.Errorf("load balancer %s returned invalid CNAME %q", lb.ID, hostname)
			}
			return []v1.LoadBalancerIngress{{Hostname: hostname}}, nil
		}
	}

	hostname := lb.Label
	ingress = append(ingress, v1.LoadBalancerIngress{Hostname: hostname, IP: lb.IPV4})

	if enabledIPv6 {
		ingress = append(ingress, v1.LoadBalancerIngress{Hostname: hostname, IP: lb.IPV6})
	}

	return ingress, nil
}

func (l *loadbalancers) validateLBIDConsistency(ctx context.Context, service *v1.Service, annotatedID string) error {
	// Check if the annotated ID corresponds to a valid load balancer
	annotatedLB, err := l.lbByID(ctx, annotatedID)
	if err == errLbNotFound {
		// ID in annotation doesn't exist in API - clear annotation and signal re-creation needed
		return l.clearInvalidLBIDAnnotation(ctx, service, annotatedID)
	}
	if err != nil {
		return err
	}

	// Load balancer exists - verify it matches the service
	serviceLBName := l.GetLoadBalancerName(ctx, "", service)
	if annotatedLB.Label != serviceLBName {
		return fmt.Errorf("load balancer %s (label: %s) does not match expected service name %s for service %s/%s",
			annotatedID, annotatedLB.Label, serviceLBName, service.Namespace, service.Name)
	}

	// Valid load balancer found and matches service
	return nil
}

func (l *loadbalancers) clearInvalidLBIDAnnotation(ctx context.Context, service *v1.Service, invalidID string) error {
	klog.Infof("Load balancer ID %s not found in API, clearing annotation for service %s/%s",
		invalidID, service.Namespace, service.Name)

	if err := l.GetKubeClient(); err != nil {
		return fmt.Errorf("failed to get kubeclient: %s", err)
	}

	// Use JSON patch to remove the annotation
	patchData := []map[string]interface{}{
		{
			"op":   "remove",
			"path": "/metadata/annotations/" + strings.ReplaceAll(annoVultrLoadBalancerID, "/", "~1"),
		},
	}

	patchBytes, err := json.Marshal(patchData)
	if err != nil {
		return fmt.Errorf("failed to marshal patch: %w", err)
	}

	_, err = l.kubeClient.CoreV1().Services(service.Namespace).
		Patch(ctx, service.Name, types.JSONPatchType, patchBytes, metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("failed to clear invalid load balancer ID annotation: %s", err)
	}

	// Return a special error type that signals re-creation is needed
	return &LBRecreationNeededError{
		Message: fmt.Sprintf("cleared invalid load balancer ID %q for service '%s/%s'",
			invalidID, service.Namespace, service.Name),
	}
}

// LBRecreationNeededError indicates that the load balancer annotation was cleared
// and the creation process should be restarted
type LBRecreationNeededError struct {
	Message string
}

func (e *LBRecreationNeededError) Error() string {
	return e.Message
}

func (l *loadbalancers) setAndValidateLBIDAnnotation(ctx context.Context, service *v1.Service, expectedLBID string) error {
	if err := l.GetKubeClient(); err != nil {
		return fmt.Errorf("failed to get kubeclient to update service: %s", err)
	}

	// Get current service to check existing annotation
	currentService, err := l.kubeClient.CoreV1().Services(service.Namespace).Get(ctx, service.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get service: %s", err)
	}

	// Check if annotation already has the correct value
	existingID, hasAnnotation := currentService.Annotations[annoVultrLoadBalancerID]
	if hasAnnotation && existingID == expectedLBID {
		return nil // Already correct
	}

	// The same ID with whitespace around it only needs rewriting
	if hasAnnotation && strings.TrimSpace(existingID) != expectedLBID {
		// Validate the existing ID using the original service for business logic
		if validationErr := l.validateLBIDConsistency(ctx, service, existingID); validationErr != nil {
			// Check if this is a re-creation needed error - if so, propagate it up
			var LBRecreationNeededError *LBRecreationNeededError
			if errors.As(validationErr, &LBRecreationNeededError) {
				return validationErr
			}
			// Other validation errors should also be propagated
			return validationErr
		}

		// Existing ID is valid but different from expected - this shouldn't happen
		// in normal flow, but we'll update to expected anyway
		klog.Warningf("Replacing valid but different load balancer ID %s with %s for service %s/%s",
			existingID, expectedLBID, service.Namespace, service.Name)
	}

	// Patch the annotation atomically
	patchData := map[string]interface{}{
		"metadata": map[string]interface{}{
			"annotations": map[string]string{
				annoVultrLoadBalancerID: expectedLBID,
			},
		},
	}

	patchBytes, err := json.Marshal(patchData)
	if err != nil {
		return fmt.Errorf("failed to marshal patch: %w", err)
	}

	_, err = l.kubeClient.CoreV1().Services(service.Namespace).Patch(ctx, service.Name, types.StrategicMergePatchType, patchBytes, metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("failed to patch service: %s", err)
	}

	klog.Infof("Successfully set load balancer ID annotation %s for service %s/%s", expectedLBID, service.Namespace, service.Name)
	return nil
}

func (l *loadbalancers) lbByName(ctx context.Context, lbName string) (*govultr.LoadBalancer, error) {
	listOptions := &govultr.ListOptions{
		PerPage: 25,
	}

	var matches []*govultr.LoadBalancer

	for {
		lbs, meta, resp, err := l.client.LoadBalancer.List(ctx, listOptions)
		if resp != nil {
			err = resp.Body.Close()
			if err != nil {
				return nil, err
			}
		}
		if err != nil {
			return nil, err
		}

		for i := range lbs { // Use index to avoid copying
			if lbs[i].Label == lbName {
				matches = append(matches, &lbs[i])
			}
		}

		if meta.Links.Next == "" {
			break
		}
		listOptions.Cursor = meta.Links.Next
	}

	if len(matches) == 0 {
		return nil, errLbNotFound
	}

	if len(matches) > 1 {
		var ids []string
		for i := range matches { // Use index to avoid copying
			ids = append(ids, matches[i].ID)
		}
		return nil, fmt.Errorf("multiple load balancers found with label %q: IDs %v - unique label required", lbName, ids)
	}

	return matches[0], nil
}

func (l *loadbalancers) lbByID(ctx context.Context, lbID string) (*govultr.LoadBalancer, error) {
	// The ID comes from an annotation. One that needs escaping ("%zz", "?x") would fail or address another URL.
	lbID = strings.TrimSpace(lbID)
	if lbID == "" || url.PathEscape(lbID) != lbID {
		return nil, fmt.Errorf("invalid load balancer ID %q: correct the Service annotation %s", lbID, annoVultrLoadBalancerID)
	}

	callCtx, status := withAPIStatus(ctx)
	vlb, _, err := l.client.LoadBalancer.Get(callCtx, lbID) //nolint:bodyclose
	if err != nil {
		// Either signal alone can come from a gateway while the load balancer is still running.
		if *status == http.StatusNotFound && strings.Contains(strings.ToLower(err.Error()), lbMissingMessage) {
			return nil, errLbNotFound
		}
		return nil, fmt.Errorf("failed to get load balancer %q: %w", lbID, err)
	}

	return vlb, nil
}

func (l *loadbalancers) getVultrLB(ctx context.Context, service *v1.Service) (*govultr.LoadBalancer, error) {
	if id, ok := service.Annotations[annoVultrLoadBalancerID]; ok {
		return l.lbByID(ctx, id)
	}

	return l.findLoadBalancerByName(ctx, service)
}

func (l *loadbalancers) findLoadBalancerByName(ctx context.Context, service *v1.Service) (*govultr.LoadBalancer, error) {
	defaultLBName := getDefaultLBName(service)
	if lb, err := l.lbByName(ctx, defaultLBName); err != errLbNotFound {
		return lb, err
	}

	lbName := l.GetLoadBalancerName(ctx, "", service)
	return l.lbByName(ctx, lbName)
}
func (l *loadbalancers) buildLoadBalancerRequest(ctx context.Context, service *v1.Service, nodes []*v1.Node) (*govultr.LoadBalancerReq, error) {
	stickySession, err := buildStickySession(service)
	if err != nil {
		return nil, err
	}

	healthCheck, err := buildHealthChecks(service)
	if err != nil {
		return nil, err
	}

	rules, err := buildForwardingRules(service)
	if err != nil {
		return nil, err
	}

	instances, err := buildInstanceList(nodes)
	if err != nil {
		return nil, err
	}

	timeout, err := getTimeout(service)
	if err != nil {
		return nil, err
	}

	var ssl *govultr.SSL
	if secretName, ok := service.Annotations[annoVultrLBSSL]; ok {
		ssl, err = l.GetSSL(service, secretName)
		if err != nil {
			return nil, err
		}
		SecretWatcher.AddService(service, secretName)
	} else {
		ssl = nil
	}

	var autoSSL *govultr.AutoSSL
	if secretName, ok := service.Annotations[annoVultrLBAutoSSL]; ok {
		autoSSL, err = l.GetAutoSSL(service, secretName)
		if err != nil {
			return nil, err
		}
		SecretWatcher.AddService(service, secretName)
	} else {
		autoSSL = nil
	}

	firewallRules, err := l.buildFirewallRules(ctx, service)
	if err != nil {
		return nil, err
	}
	vpc, err := getVPC(service)
	if err != nil {
		return nil, err
	}

	// Default to 3 nodes for high availability. A single-node VLB is a SPOF
	// for all ingress traffic to the cluster. Customers who want a single-node
	// LB for dev/test can set the annotation to "1".
	nodeC := 3

	if count, ok := service.Annotations[annoVultrNodeCount]; ok {
		nodeC, err = strconv.Atoi(count)
		if err != nil {
			return nil, err
		}

		if nodeC&1 == 0 {
			return nil, fmt.Errorf("%s must be odd", annoVultrNodeCount)
		}
	}

	name := l.GetLoadBalancerName(context.Background(), "", service)

	return &govultr.LoadBalancerReq{
		Label:              name,                                             // will always be set
		Instances:          instances,                                        // will always be set
		HealthCheck:        healthCheck,                                      // will always be set
		StickySessions:     stickySession,                                    // need to check
		ForwardingRules:    rules,                                            // all always be set
		SSL:                ssl,                                              // will always be set
		AutoSSL:            autoSSL,                                          // need to check
		SSLRedirect:        govultr.BoolToBoolPtr(getSSLRedirect(service)),   // need to check
		HTTP2:              govultr.BoolToBoolPtr(getHTTP2(service)),         // need to check
		HTTP3:              govultr.BoolToBoolPtr(getHTTP3(service)),         // need to check
		ProxyProtocol:      govultr.BoolToBoolPtr(getProxyProtocol(service)), // need to check
		BalancingAlgorithm: getAlgorithm(service),                            // will always be set
		FirewallRules:      firewallRules,                                    // need to check
		Timeout:            timeout,                                          // need to check
		VPC:                govultr.StringToStringPtr(vpc),                   // need to check
		Nodes:              nodeC,                                            // need to check
	}, nil
}

// getAlgorithm returns the algorithm to be used for load balancer service
// defaults to round_robin if no algorithm is provided.
func getAlgorithm(service *v1.Service) string {
	algo := service.Annotations[annoVultrAlgorithm]
	if algo == "least_connections" {
		return "leastconn"
	}

	return "roundrobin"
}

// getSSLRedirect returns if traffic should be redirected to https
// default to false if not specified
func getSSLRedirect(service *v1.Service) bool {
	redirect, ok := service.Annotations[annoVultrSSLRedirect]
	if !ok {
		return false
	}

	redirectBool, err := strconv.ParseBool(redirect)
	if err != nil {
		return false
	}

	return redirectBool
}

func buildStickySession(service *v1.Service) (*govultr.StickySessions, error) {
	enabled := getStickySessionEnabled(service)

	if enabled == "off" {
		return &govultr.StickySessions{
			CookieName: "",
		}, nil
	}

	cookieName, err := getCookieName(service)
	if err != nil {
		return nil, err
	}

	return &govultr.StickySessions{
		CookieName: cookieName,
	}, nil
}

// getStickySessionEnabled returns whether or not sticky sessions should be enabled
// default is off
func getStickySessionEnabled(service *v1.Service) string {
	enabled, ok := service.Annotations[annoVultrStickySessionEnabled]
	if !ok {
		return "off"
	}

	switch enabled {
	case "on":
		return "on"
	default:
		return "off"
	}
}

// getCookieName returns the cookie name for loadbalancer sticky sessions
func getCookieName(service *v1.Service) (string, error) {
	name, ok := service.Annotations[annoVultrStickySessionCookieName]
	if !ok || name == "" {
		return "", fmt.Errorf("sticky session cookie name name not supplied but is required")
	}

	return name, nil
}

func buildHealthChecks(service *v1.Service) (*govultr.HealthCheck, error) {
	healthCheckProtocol, err := getHealthCheckProtocol(service)
	if err != nil {
		return nil, err
	}

	port, err := getHealthCheckPort(service)
	if err != nil {
		return nil, err
	}

	path := getHealthCheckPath(service)

	interval, err := getHealthCheckInterval(service)
	if err != nil {
		return nil, err
	}

	response, err := getHealthCheckResponse(service)
	if err != nil {
		return nil, err
	}

	unhealthy, err := getHealthCheckUnhealthy(service)
	if err != nil {
		return nil, err
	}

	healthy, err := getHealthCheckHealthy(service)
	if err != nil {
		return nil, err
	}

	return &govultr.HealthCheck{
		Protocol:           healthCheckProtocol,
		Port:               port,
		Path:               path,
		CheckInterval:      interval,
		ResponseTimeout:    response,
		UnhealthyThreshold: unhealthy,
		HealthyThreshold:   healthy,
	}, nil
}

// getHealthCheckProtocol returns the protocol for a health check
// default is TCP
func getHealthCheckProtocol(service *v1.Service) (string, error) {
	protocol := service.Annotations[annoVultrHealthCheckProtocol]

	// add in https
	protocol = strings.ToLower(protocol)
	if protocol == "" {
		if getHealthCheckPath(service) != "" {
			return protocolHTTP, nil
		}
		return protocolTCP, nil
	}

	if protocol != protocolHTTP && protocol != protocolTCP && protocol != protocolUDP {
		return "", fmt.Errorf("invalid protocol : %s given in the annotation : %s", protocol, annoVultrHealthCheckProtocol)
	}

	return protocol, nil
}

// getHealthCheckPath returns the path for a health check
func getHealthCheckPath(service *v1.Service) string {
	path, ok := service.Annotations[annoVultrHealthCheckPath]
	if !ok {
		return ""
	}

	return path
}

func getHealthCheckPort(service *v1.Service) (int, error) {
	if len(service.Spec.Ports) == 0 {
		return 0, fmt.Errorf("service %s/%s has no ports", service.Namespace, service.Name)
	}
	port, ok := service.Annotations[annoVultrHealthCheckPort]
	if !ok {
		return int(service.Spec.Ports[0].NodePort), nil
	}

	portInt, err := strconv.Atoi(port)
	if err != nil {
		return 0, err
	}

	for _, v := range service.Spec.Ports {
		if int(v.Port) == portInt {
			if v.NodePort == 0 {
				return 0, fmt.Errorf("health check port %d has no NodePort for service %s/%s", portInt, service.Namespace, service.Name)
			}
			return int(v.NodePort), nil
		}
	}

	return 0, fmt.Errorf("provided health check port %d does not exist for service %s/%s", portInt, service.Namespace, service.Name)
}

func getHealthCheckInterval(service *v1.Service) (int, error) {
	interval, ok := service.Annotations[annoVultrHealthCheckInterval]
	if !ok {
		return healthCheckInterval, nil
	}

	intervalInt, err := strconv.Atoi(interval)
	if err != nil {
		return 0, fmt.Errorf("failed to retrieve health check interval %s - %s", annoVultrHealthCheckInterval, err)
	}

	return intervalInt, err
}

func getHealthCheckResponse(service *v1.Service) (int, error) {
	response, ok := service.Annotations[annoVultrHealthCheckResponseTimeout]
	if !ok {
		return healthCheckResponse, nil
	}

	responseInt, err := strconv.Atoi(response)
	if err != nil {
		return 0, fmt.Errorf("failed to retrieve health check response timeout %s - %s", annoVultrHealthCheckResponseTimeout, err)
	}

	return responseInt, err
}

func getHealthCheckUnhealthy(service *v1.Service) (int, error) {
	unhealthy, ok := service.Annotations[annoVultrHealthCheckUnhealthyThreshold]
	if !ok {
		return healthCheckUnhealthy, nil
	}

	unhealthyInt, err := strconv.Atoi(unhealthy)
	if err != nil {
		return 0, fmt.Errorf("failed to retrieve health check unhealthy threshold %s - %s", annoVultrHealthCheckUnhealthyThreshold, err)
	}

	return unhealthyInt, err
}

func getHealthCheckHealthy(service *v1.Service) (int, error) {
	healthy, ok := service.Annotations[annoVultrHealthCheckHealthyThreshold]
	if !ok {
		return healthCheckHealthy, nil
	}

	healthyInt, err := strconv.Atoi(healthy)
	if err != nil {
		return 0, fmt.Errorf("failed to retrieve health check healthy threshold %s - %s", annoVultrHealthCheckHealthyThreshold, err)
	}

	return healthyInt, err
}

// buildInstanceList create list of nodes to be attached to a load balancer
func buildInstanceList(nodes []*v1.Node) ([]string, error) {
	var list []string

	for _, node := range nodes {
		instanceID, err := vultrIDFromProviderID(node.Spec.ProviderID)
		if err != nil {
			return nil, fmt.Errorf("error getting the provider ID %q : %s", node.Spec.ProviderID, err)
		}

		list = append(list, instanceID)
	}

	return list, nil
}

func buildForwardingRules(service *v1.Service) ([]govultr.ForwardingRule, error) {
	var rules []govultr.ForwardingRule

	defaultProtocol := getLBProtocol(service)

	httpsPorts, err := getHTTPSPorts(service)
	if err != nil {
		return nil, err
	}

	for _, port := range service.Spec.Ports {
		// default the port
		frontendProtocol := defaultProtocol
		backendProtocol := getBackendProtocol(service)

		if httpsPorts[port.Port] {
			if getSSLPassthrough(service) {
				frontendProtocol = protocolTCP
			} else {
				frontendProtocol = protocolHTTPS
			}
		}

		switch frontendProtocol {
		case protocolUDP:
			if backendProtocol != protocolUDP {
				klog.Infof("When frontend proto is udp, backend default is udp, %q is out of supported range, setting backend to udp", backendProtocol)
				backendProtocol = protocolUDP
			}
		case protocolTCP:
			if backendProtocol != protocolTCP {
				klog.Infof("When frontend proto is tcp, backend default is tcp, %q is out of supported range, setting backend to tcp", backendProtocol)
				backendProtocol = protocolTCP
			}
		case protocolHTTP:
			if backendProtocol != protocolHTTP && backendProtocol != protocolHTTPS {
				klog.Infof("When frontend proto is http, backend default is http, %q is out of supported range, setting backend to http", backendProtocol)
				backendProtocol = protocolHTTP // http is default
			}
		case protocolHTTPS:
			if backendProtocol != protocolHTTP && backendProtocol != protocolHTTPS {
				klog.Infof("When frontend proto is https, backend default is https, %q is out of supported range, setting backend to https", backendProtocol)
				backendProtocol = protocolHTTPS // https is default
			}
		}

		// unset backend should be same as frontend
		if backendProtocol == "" {
			backendProtocol = frontendProtocol
		}
		klog.Infof("Frontend: %q, Backend: %q", frontendProtocol, backendProtocol)

		rule := buildForwardingRule(&port, frontendProtocol, backendProtocol)
		rules = append(rules, *rule)
	}

	return rules, nil
}

func buildForwardingRule(port *v1.ServicePort, protocol, backendProtocol string) *govultr.ForwardingRule {
	var rule govultr.ForwardingRule

	rule.FrontendProtocol = protocol
	rule.BackendProtocol = backendProtocol

	klog.V(logLevel).Infof("Rule: %+v\n", rule) //nolint

	rule.FrontendPort = int(port.Port)
	rule.BackendPort = int(port.NodePort)

	return &rule
}

func getLBProtocol(service *v1.Service) string {
	protocol, ok := service.Annotations[annoVultrLBProtocol]
	if !ok {
		return protocolTCP
	}

	return protocol
}

func getHTTPSPorts(service *v1.Service) (map[int32]bool, error) {
	ports, ok := service.Annotations[annoVultrLBHTTPSPorts]
	if !ok {
		return nil, nil
	}

	portStrings := strings.Split(ports, ",")
	portInt := map[int32]bool{}

	for _, port := range portStrings {
		p, err := strconv.Atoi(port)
		if err != nil {
			return nil, err
		}
		portInt[int32(p)] = true //nolint could cause integer overflow if p > 32-bits
	}
	return portInt, nil
}

func (l *loadbalancers) GetSSL(service *v1.Service, secretName string) (*govultr.SSL, error) {
	if err := l.GetKubeClient(); err != nil {
		return nil, err
	}

	secret, err := l.kubeClient.CoreV1().Secrets(service.Namespace).Get(context.Background(), secretName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}

	cert := string(secret.Data[v1.TLSCertKey])
	cert = strings.TrimSpace(cert)

	key := string(secret.Data[v1.TLSPrivateKeyKey])
	key = strings.TrimSpace(key)

	ssl := govultr.SSL{
		PrivateKey:  key,
		Certificate: cert,
	}
	return &ssl, nil
}

func (l *loadbalancers) GetAutoSSL(service *v1.Service, secretName string) (*govultr.AutoSSL, error) {
	if err := l.GetKubeClient(); err != nil {
		return nil, err
	}

	secret, err := l.kubeClient.CoreV1().Secrets(service.Namespace).Get(context.Background(), secretName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}

	domainZone := string(secret.Data["domainZone"])
	domainZone = strings.TrimSpace(domainZone)

	subDomain := string(secret.Data["subDomain"])
	subDomain = strings.TrimSpace(subDomain)

	autoSSL := govultr.AutoSSL{
		DomainZone: domainZone,
		DomainSub:  subDomain,
	}
	return &autoSSL, nil
}

func (l *loadbalancers) GetKubeClient() error {
	if l.kubeClient != nil {
		return nil
	}

	var (
		kubeConfig *rest.Config
		err        error
		config     string
	)

	// If no kubeconfig was passed in or set then we want to default to an empty string
	// This will have `clientcmd.BuildConfigFromFlags` default to `restclient.InClusterConfig()` which was existing behavior
	if Options.KubeconfigFlag == nil || Options.KubeconfigFlag.Value.String() == "" {
		config = ""
	} else {
		config = Options.KubeconfigFlag.Value.String()
	}

	kubeConfig, err = clientcmd.BuildConfigFromFlags("", config)
	if err != nil {
		return err
	}

	l.kubeClient, err = kubernetes.NewForConfig(kubeConfig)
	if err != nil {
		return err
	}

	return nil
}

func getSSLPassthrough(service *v1.Service) bool {
	passThrough, ok := service.Annotations[annoVultrLBSSLPassthrough]
	if !ok {
		return false
	}

	pass, err := strconv.ParseBool(passThrough)
	if err != nil {
		return false
	}
	return pass
}

func getProxyProtocol(service *v1.Service) bool {
	proxy, ok := service.Annotations[annoVultrProxyProtocol]
	if !ok {
		return false
	}

	pass, err := strconv.ParseBool(proxy)
	if err != nil {
		return false
	}

	return pass
}

func getHTTP2(service *v1.Service) bool {
	http2, ok := service.Annotations[annoVultrLBHTTP2]
	if !ok {
		return false
	}

	protocolHTTP2, err := strconv.ParseBool(http2)
	if err != nil {
		return false
	}

	return protocolHTTP2
}

func getHTTP3(service *v1.Service) bool {
	http3, ok := service.Annotations[annoVultrLBHTTP3]
	if !ok {
		return false
	}

	protocolHTTP3, err := strconv.ParseBool(http3)
	if err != nil {
		return false
	}

	return protocolHTTP3
}

func getTimeout(service *v1.Service) (int, error) {
	lbtimeout, ok := service.Annotations[annoVultrLBTimeout]
	if !ok {
		return defaultLBTimeout, nil
	}

	timeout, err := strconv.Atoi(lbtimeout)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout value: %v", err)
	}
	return timeout, nil
}

func (l *loadbalancers) buildFirewallRules(ctx context.Context, service *v1.Service) ([]govultr.LBFirewallRule, error) {
	lbFWRules := []govultr.LBFirewallRule{}
	if _, ok := service.Annotations[annoVultrFirewallRulesCM]; ok {
		return l.getFirewallRulesFromConfigMap(ctx, service)
	}

	fwRules := getFirewallRules(service)
	if fwRules == "" {
		return lbFWRules, nil
	}

	for _, v := range strings.Split(fwRules, ";") {
		fwRule := govultr.LBFirewallRule{}

		rules := strings.Split(v, ",")
		if len(rules) != 2 { //nolint
			return nil, fmt.Errorf("loadbalancer fw rules : %s invalid configuration", rules)
		}

		source := rules[0]
		ipType := "v4"
		if source != "cloudflare" {
			ip, _, err := net.ParseCIDR(source)
			if err != nil {
				return nil, fmt.Errorf("loadbalancer fw rules : source %s is invalid", source)
			}

			if ip.To4() == nil {
				ipType = "v6"
			}
		}

		port, err := strconv.Atoi(rules[1])
		if err != nil {
			return nil, fmt.Errorf("loadbalancer fw rules : port %d is invalid", port)
		}

		fwRule.Source = source
		fwRule.IPType = ipType
		fwRule.Port = port
		lbFWRules = append(lbFWRules, fwRule)
	}
	return lbFWRules, nil
}

func getFirewallRules(service *v1.Service) string {
	fwRules, ok := service.Annotations[annoVultrFirewallRules]
	if !ok {
		return ""
	}

	return fwRules
}

func (l *loadbalancers) getFirewallRulesFromConfigMap(ctx context.Context, service *v1.Service) ([]govultr.LBFirewallRule, error) {
	cmName := strings.TrimSpace(service.Annotations[annoVultrFirewallRulesCM])
	if cmName == "" {
		return nil, fmt.Errorf("%s annotation must not be empty", annoVultrFirewallRulesCM)
	}

	if err := l.GetKubeClient(); err != nil {
		return nil, err
	}

	cm, err := l.kubeClient.CoreV1().ConfigMaps(service.Namespace).Get(ctx, cmName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}

	fwRulesYAML, ok := cm.Data[firewallRulesCMKey]
	if !ok {
		return nil, fmt.Errorf("configmap %s/%s is missing %q key", service.Namespace, cmName, firewallRulesCMKey)
	}

	var fwRulesConfig struct {
		FirewallRules firewallRulesByIPType `yaml:"firewallRules"`
	}
	if err := yaml.Unmarshal([]byte(fwRulesYAML), &fwRulesConfig.FirewallRules); err != nil {
		return nil, fmt.Errorf("configmap %s/%s has invalid firewall rules YAML: %w", service.Namespace, cmName, err)
	}

	if len(fwRulesConfig.FirewallRules.V4) == 0 && len(fwRulesConfig.FirewallRules.V6) == 0 {
		if err := yaml.Unmarshal([]byte(fwRulesYAML), &fwRulesConfig); err != nil {
			return nil, fmt.Errorf("configmap %s/%s has invalid firewall rules YAML: %w", service.Namespace, cmName, err)
		}
	}

	fwRules := make([]govultr.LBFirewallRule, 0, len(fwRulesConfig.FirewallRules.V4)+len(fwRulesConfig.FirewallRules.V6))
	for _, fwRule := range fwRulesConfig.FirewallRules.V4 {
		fwRule.IPType = "v4"
		if err := validateFirewallRule(fwRule); err != nil {
			return nil, err
		}
		fwRules = append(fwRules, fwRule)
	}
	for _, fwRule := range fwRulesConfig.FirewallRules.V6 {
		fwRule.IPType = "v6"
		if err := validateFirewallRule(fwRule); err != nil {
			return nil, err
		}
		fwRules = append(fwRules, fwRule)
	}

	return fwRules, nil
}

type firewallRulesByIPType struct {
	V4 []govultr.LBFirewallRule `yaml:"v4"`
	V6 []govultr.LBFirewallRule `yaml:"v6"`
}

func validateFirewallRule(fwRule govultr.LBFirewallRule) error {
	if fwRule.Source == "" {
		return fmt.Errorf("loadbalancer fw rules : source is required")
	}

	if fwRule.Source != "cloudflare" {
		ip, _, err := net.ParseCIDR(fwRule.Source)
		if err != nil {
			return fmt.Errorf("loadbalancer fw rules : source %s is invalid", fwRule.Source)
		}

		if fwRule.IPType == "v4" && ip.To4() == nil {
			return fmt.Errorf("loadbalancer fw rules : source %s is not a v4 CIDR", fwRule.Source)
		}
		if fwRule.IPType == "v6" && ip.To4() != nil {
			return fmt.Errorf("loadbalancer fw rules : source %s is not a v6 CIDR", fwRule.Source)
		}
	}

	if fwRule.IPType != "v4" && fwRule.IPType != "v6" {
		return fmt.Errorf("loadbalancer fw rules : ip_type %s is invalid", fwRule.IPType)
	}

	if fwRule.Port == 0 {
		return fmt.Errorf("loadbalancer fw rules : port is required")
	}

	return nil
}

func getVPC(service *v1.Service) (string, error) {
	var vpc string
	pn, pnOk := service.Annotations[annoVultrPrivateNetwork]
	v, vpcOk := service.Annotations[annoVultrVPC]

	if vpcOk && pnOk {
		return "", fmt.Errorf("can not use private_network and vpc annotations. Please use VPC as private network is deprecated")
	} else if pnOk {
		vpc = pn
	} else if vpcOk {
		vpc = v
	} else {
		return "", nil
	}

	if strings.EqualFold(vpc, "false") {
		return "", nil
	}

	meta := metadata.NewClient()
	m, err := meta.Metadata()
	if err != nil {
		return "", fmt.Errorf("error getting metadata for private_network: %v", err.Error())
	}

	pnID := ""
	for _, v := range m.Interfaces { //nolint
		if v.NetworkV2ID != "" {
			pnID = v.NetworkV2ID
			break
		}
	}

	return pnID, nil
}

func getBackendProtocol(service *v1.Service) string {
	proto, ok := service.Annotations[annoVultrLBBackendProtocol]
	if !ok {
		return ""
	}

	proto = strings.ToLower(proto)
	switch proto {
	case "http":
		return protocolHTTP
	case "https":
		return protocolHTTPS
	case "tcp":
		return protocolTCP
	case "udp":
		return protocolUDP
	default:
		return ""
	}
}

// checkEnabledIPv6 checks whether or not IPv6 is requested on the resource
func checkEnabledIPv6(service *v1.Service) bool {
	if family := service.Spec.IPFamilies; len(family) >= 1 {
		for _, fam := range family {
			if fam == "IPv6" {
				return true
			}
		}
	}

	if service.Spec.IPFamilyPolicy != nil {
		policy := *service.Spec.IPFamilyPolicy
		if policy == v1.IPFamilyPolicyPreferDualStack || policy == v1.IPFamilyPolicyRequireDualStack {
			return true
		}
	}

	return false
}

func isLBActivating(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "still activating") ||
		strings.Contains(msg, "activation in progress") ||
		strings.Contains(msg, "activating")
}

func (l *loadbalancers) retryLBUpdateAsync(ctx context.Context, lbID, clusterName string, service *v1.Service, nodes []*v1.Node) {
	bgCtx, cancel := context.WithTimeout(ctx, syncTimeout*time.Minute)

	go func() {
		defer cancel()

		backoffs := []time.Duration{
			2 * time.Second,
			3 * time.Second,
			5 * time.Second,
			8 * time.Second,
			13 * time.Second,
			21 * time.Second,
			34 * time.Second,
		}

		for _, d := range backoffs {
			select {
			case <-bgCtx.Done():
				klog.V(logLevelDebug).Infof("Background LB %s update canceled/expired: %v", lbID, bgCtx.Err())
				return
			case <-time.After(d):
			}

			lb, getErr := l.getVultrLB(bgCtx, service)
			if getErr != nil {
				klog.V(logLevelTrace).Infof("Background LB %s: getVultrLB failed, will retry: %v", lbID, getErr)
				continue
			}

			if err := l.updateLoadBalancerWithLB(bgCtx, clusterName, service, nodes, lb); err != nil {
				if isLBActivating(err) {
					klog.V(logLevelTrace).Infof("Background LB %s update still activating, will retry: %v", lbID, err)
					continue
				}
				klog.V(logLevelDebug).Infof("Background LB %s update stopped (non-activating error): %v", lbID, err)
				return
			}

			klog.V(logLevelError).Infof("Background LB %s update finalized after activation", lbID)
			return
		}
	}()
}
