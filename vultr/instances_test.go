package vultr

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/vultr/govultr/v3"
	v1 "k8s.io/api/core/v1"
)

func TestInstancesV2_NodeInstanceAddressesRejectsEmptyInstance(t *testing.T) {
	instances := &instancesv2{}

	for _, instance := range []*govultr.Instance{nil, {}} {
		_, err := instances.nodeInstanceAddresses(instance)
		if err == nil {
			t.Errorf("expected an error for empty instance %v", instance)
		} else if !strings.Contains(err.Error(), "instance is empty") {
			t.Errorf("expected empty instance error, got %v", err)
		}
	}
}

func TestInstancesV2_NodeBareMetalAddressesRejectsEmptyServer(t *testing.T) {
	instances := &instancesv2{}

	for _, server := range []*govultr.BareMetalServer{nil, {}} {
		_, err := instances.nodeBareMetalAddresses(server)
		if err == nil {
			t.Errorf("expected an error for empty bare metal server %v", server)
		} else if !strings.Contains(err.Error(), "baremetal is empty") {
			t.Errorf("expected empty bare metal server error, got %v", err)
		}
	}
}

func TestInstances_InstanceExistsByProviderID(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	expected := []v1.NodeAddress{
		{
			Type:    v1.NodeHostName,
			Address: "ccm-test",
		},
		{
			Type:    v1.NodeInternalIP,
			Address: "10.1.95.4",
		},
		{
			Type:    v1.NodeExternalIP,
			Address: "149.28.225.110",
		},
	}

	actual, err := instances.NodeAddressesByProviderID(context.TODO(), "vultr://576965")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("expected %+v got %+v", expected, actual)
	}
}

func TestInstances_InstanceShutdownByProviderID(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	actual, err := instances.InstanceShutdownByProviderID(context.TODO(), "vultr://576965")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if actual {
		t.Errorf("expected %+v got %+v", "false", "true")
	}
}

func TestInstances_InstanceTypeByProviderID(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	actual, err := instances.InstanceTypeByProviderID(context.TODO(), "vultr://576965")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if actual != "vc2-4c-8gb" {
		t.Errorf("expected %+v got %+v", "204", actual)
	}
}

func TestInstances_NodeAddressesByProviderID(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	expected := []v1.NodeAddress{
		{
			Type:    v1.NodeHostName,
			Address: "ccm-test",
		},
		{
			Type:    v1.NodeInternalIP,
			Address: "10.1.95.4",
		},
		{
			Type:    v1.NodeExternalIP,
			Address: "149.28.225.110",
		},
	}

	actual, err := instances.NodeAddresses(context.TODO(), "ccm-test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("expected %+v got %+v", expected, actual)
	}
}

func TestInstances_NodeAddresses(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	expected := []v1.NodeAddress{
		{
			Type:    v1.NodeHostName,
			Address: "ccm-test",
		},
		{
			Type:    v1.NodeInternalIP,
			Address: "10.1.95.4",
		},
		{
			Type:    v1.NodeExternalIP,
			Address: "149.28.225.110",
		},
	}

	actual, err := instances.NodeAddresses(context.TODO(), "ccm-test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("expected %+v got %+v", expected, actual)
	}
}

func TestInstances_InstanceType(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	actual, err := instances.InstanceType(context.TODO(), "ccm-test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if actual != "vc2-4c-8gb" {
		t.Errorf("expected %+v got %+v", "vc2-4c-8gb", actual)
	}
}

func TestInstances_InstanceID(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	actual, err := instances.InstanceID(context.TODO(), "ccm-test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if actual != "75b95d83-47e2-4c0f-b273-cc9ce2b456f8" {
		t.Errorf("expected %+v got %+v", "75b95d83-47e2-4c0f-b273-cc9ce2b456f8", actual)
	}
}

func TestInstances_CurrentNodeName(t *testing.T) {
	client := newFakeClient()
	instances := newInstances(client)

	actual, err := instances.CurrentNodeName(context.TODO(), "ccm-test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if actual != "ccm-test" {
		t.Errorf("expected %+v got %+v", "ccm-test", actual)
	}
}
