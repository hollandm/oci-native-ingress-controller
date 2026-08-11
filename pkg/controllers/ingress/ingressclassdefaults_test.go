/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package ingress

import (
	"sort"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"
)

const listenerDefaultsTestController = "oci.oraclecloud.com/native-ingress-controller"

func TestIngressClassDefaultsUpdateEnqueuesAffectedIngresses(t *testing.T) {
	className := "public"
	withoutParameters := listenerDefaultsIngressClass(className, "parameters-a", false)
	withoutParameters.Spec.Parameters = nil
	ingresses := []*networkingv1.Ingress{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "explicit", Namespace: "application"},
			Spec:       networkingv1.IngressSpec{IngressClassName: &className},
		},
		{ObjectMeta: metav1.ObjectMeta{Name: "classless", Namespace: "application"}},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "unrelated", Namespace: "application"},
			Spec:       networkingv1.IngressSpec{IngressClassName: stringPointer("other")},
		},
	}

	tests := []struct {
		name     string
		oldClass *networkingv1.IngressClass
		newClass *networkingv1.IngressClass
		wantKeys []string
	}{
		{
			name:     "parameter reference change",
			oldClass: listenerDefaultsIngressClass(className, "parameters-a", false),
			newClass: listenerDefaultsIngressClass(className, "parameters-b", false),
			wantKeys: []string{"application/explicit"},
		},
		{
			name:     "parameter reference removed",
			oldClass: listenerDefaultsIngressClass(className, "parameters-a", false),
			newClass: withoutParameters,
			wantKeys: []string{"application/explicit"},
		},
		{
			name:     "default membership removed uses old class state",
			oldClass: listenerDefaultsIngressClass(className, "parameters-a", true),
			newClass: listenerDefaultsIngressClass(className, "parameters-a", false),
			wantKeys: []string{"application/classless"},
		},
		{
			name:     "default membership added uses new class state",
			oldClass: listenerDefaultsIngressClass(className, "parameters-a", false),
			newClass: listenerDefaultsIngressClass(className, "parameters-a", true),
			wantKeys: []string{"application/classless"},
		},
		{
			name:     "unrelated update",
			oldClass: listenerDefaultsIngressClass(className, "parameters-a", false),
			newClass: listenerDefaultsIngressClass(className, "parameters-a", false),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			controller := newListenerDefaultsUpdateController(t, ingresses)
			defer controller.queue.ShutDown()
			test.newClass.ResourceVersion = "2"

			controller.ingressClassDefaultsUpdate(test.oldClass, test.newClass)

			if got := drainIngressQueue(controller.queue); !stringSlicesEqual(got, test.wantKeys) {
				t.Fatalf("queued Ingresses = %v, want %v", got, test.wantKeys)
			}
		})
	}
}

func newListenerDefaultsUpdateController(t *testing.T, ingresses []*networkingv1.Ingress) *Controller {
	t.Helper()
	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, ingress := range ingresses {
		if err := indexer.Add(ingress); err != nil {
			t.Fatalf("add Ingress to indexer: %v", err)
		}
	}
	return &Controller{
		controllerClass: listenerDefaultsTestController,
		ingressLister:   networkinglisters.NewIngressLister(indexer),
		queue:           workqueue.NewRateLimitingQueue(workqueue.DefaultControllerRateLimiter()),
	}
}

func listenerDefaultsIngressClass(name, parametersName string, isDefault bool) *networkingv1.IngressClass {
	namespace := "application"
	return &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{
			Name:            name,
			ResourceVersion: "1",
			Annotations: map[string]string{
				"ingressclass.kubernetes.io/is-default-class": stringFromBool(isDefault),
			},
		},
		Spec: networkingv1.IngressClassSpec{
			Controller: listenerDefaultsTestController,
			Parameters: &networkingv1.IngressClassParametersReference{Name: parametersName, Namespace: &namespace},
		},
	}
}

func drainIngressQueue(queue workqueue.RateLimitingInterface) []string {
	keys := make([]string, 0, queue.Len())
	for queue.Len() > 0 {
		item, shutdown := queue.Get()
		if shutdown {
			break
		}
		keys = append(keys, item.(string))
		queue.Done(item)
		queue.Forget(item)
	}
	sort.Strings(keys)
	return keys
}

func stringSlicesEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	sort.Strings(right)
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func stringPointer(value string) *string {
	return &value
}

func stringFromBool(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
