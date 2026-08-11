/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package routingpolicy

import (
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/workqueue"
)

const routingDefaultsTestController = "oci.oraclecloud.com/native-ingress-controller"

func TestIngressClassDefaultsUpdateEnqueuesRoutingPolicy(t *testing.T) {
	tests := []struct {
		name        string
		oldClass    *networkingv1.IngressClass
		newClass    *networkingv1.IngressClass
		wantEnqueue bool
	}{
		{
			name:        "parameter reference change",
			oldClass:    routingDefaultsIngressClass("parameters-a", false, routingDefaultsTestController),
			newClass:    routingDefaultsIngressClass("parameters-b", false, routingDefaultsTestController),
			wantEnqueue: true,
		},
		{
			name:        "default membership change",
			oldClass:    routingDefaultsIngressClass("parameters-a", false, routingDefaultsTestController),
			newClass:    routingDefaultsIngressClass("parameters-a", true, routingDefaultsTestController),
			wantEnqueue: true,
		},
		{
			name:     "unrelated update",
			oldClass: routingDefaultsIngressClass("parameters-a", false, routingDefaultsTestController),
			newClass: routingDefaultsIngressClass("parameters-a", false, routingDefaultsTestController),
		},
		{
			name:     "unmanaged class",
			oldClass: routingDefaultsIngressClass("parameters-a", false, "example.com/other-controller"),
			newClass: routingDefaultsIngressClass("parameters-b", false, "example.com/other-controller"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			queue := workqueue.NewRateLimitingQueue(workqueue.DefaultControllerRateLimiter())
			defer queue.ShutDown()
			controller := &Controller{controllerClass: routingDefaultsTestController, queue: queue}
			test.newClass.ResourceVersion = "2"

			controller.ingressClassDefaultsUpdate(test.oldClass, test.newClass)

			if got := queue.Len(); got != boolAsInt(test.wantEnqueue) {
				t.Fatalf("queue length = %d, want %d", got, boolAsInt(test.wantEnqueue))
			}
			if test.wantEnqueue {
				item, shutdown := queue.Get()
				if shutdown || item != "public" {
					t.Fatalf("queued key = %v, shutdown = %t; want public", item, shutdown)
				}
				queue.Done(item)
				queue.Forget(item)
			}
		})
	}
}

func routingDefaultsIngressClass(parametersName string, isDefault bool, controller string) *networkingv1.IngressClass {
	namespace := "application"
	return &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "public",
			ResourceVersion: "1",
			Annotations: map[string]string{
				"ingressclass.kubernetes.io/is-default-class": routingBoolString(isDefault),
			},
		},
		Spec: networkingv1.IngressClassSpec{
			Controller: controller,
			Parameters: &networkingv1.IngressClassParametersReference{Name: parametersName, Namespace: &namespace},
		},
	}
}

func boolAsInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func routingBoolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
