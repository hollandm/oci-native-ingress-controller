/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package ingressclassparameters

import (
	"reflect"
	"sort"
	"testing"

	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	"github.com/oracle/oci-native-ingress-controller/pkg/util"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	"k8s.io/client-go/tools/cache"
)

const testControllerClass = "oci.oraclecloud.com/native-ingress-controller"

type enqueueRecorder struct {
	ingresses       []string
	ingressClasses  []string
	routingPolicies []string
}

func (r *enqueueRecorder) reset() {
	r.ingresses = nil
	r.ingressClasses = nil
	r.routingPolicies = nil
}

func TestEventHandlerFansOutParameterEvents(t *testing.T) {
	handler, recorder := newTestEventHandler(t)
	parameters := &v1beta1.IngressClassParameters{ObjectMeta: metav1.ObjectMeta{
		Name: "public", Namespace: "application", ResourceVersion: "2",
	}}

	tests := []struct {
		name   string
		notify func()
	}{
		{name: "add", notify: func() { handler.OnAdd(parameters, false) }},
		{name: "update", notify: func() {
			oldParameters := parameters.DeepCopy()
			oldParameters.ResourceVersion = "1"
			handler.OnUpdate(oldParameters, parameters)
		}},
		{name: "delete", notify: func() { handler.OnDelete(parameters) }},
		{name: "delete tombstone", notify: func() {
			handler.OnDelete(cache.DeletedFinalStateUnknown{Key: "application/public", Obj: parameters})
		}},
		{name: "delete pointer tombstone", notify: func() {
			handler.OnDelete(&cache.DeletedFinalStateUnknown{Key: "application/public", Obj: parameters})
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder.reset()
			test.notify()

			assertNames(t, recorder.ingressClasses, []string{"public", "secondary"})
			assertNames(t, recorder.routingPolicies, []string{"public", "secondary"})
			assertNames(t, recorder.ingresses, []string{
				"application/default-ingress",
				"application/public-ingress",
				"application/secondary-ingress",
			})
		})
	}
}

func TestEventHandlerIgnoresUnaffectedParametersAndResyncs(t *testing.T) {
	handler, recorder := newTestEventHandler(t)
	handler.OnAdd(&v1beta1.IngressClassParameters{ObjectMeta: metav1.ObjectMeta{
		Name: "unrelated", Namespace: "application",
	}}, false)
	assertRecorderEmpty(t, recorder)

	parameters := &v1beta1.IngressClassParameters{ObjectMeta: metav1.ObjectMeta{
		Name: "public", Namespace: "application", ResourceVersion: "1",
	}}
	handler.OnUpdate(parameters, parameters.DeepCopy())
	assertRecorderEmpty(t, recorder)
}

func TestEventHandlerQueuesClassControllersWhenNoIngressesExist(t *testing.T) {
	namespace := "application"
	ingressClass := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{Name: "public"},
		Spec: networkingv1.IngressClassSpec{
			Controller: testControllerClass,
			Parameters: parametersReference("public", namespace),
		},
	}
	recorder := &enqueueRecorder{}
	handler := NewEventHandler(
		testControllerClass,
		newIngressClassLister(t, []runtime.Object{ingressClass}),
		newIngressLister(t, nil),
		func(ingress *networkingv1.Ingress) {
			recorder.ingresses = append(recorder.ingresses, ingress.Namespace+"/"+ingress.Name)
		},
		func(ingressClass *networkingv1.IngressClass) {
			recorder.ingressClasses = append(recorder.ingressClasses, ingressClass.Name)
		},
		func(ingressClass *networkingv1.IngressClass) {
			recorder.routingPolicies = append(recorder.routingPolicies, ingressClass.Name)
		},
	)

	handler.OnUpdate(
		&v1beta1.IngressClassParameters{ObjectMeta: metav1.ObjectMeta{Name: "public", Namespace: namespace, ResourceVersion: "1"}},
		&v1beta1.IngressClassParameters{ObjectMeta: metav1.ObjectMeta{Name: "public", Namespace: namespace, ResourceVersion: "2"}},
	)

	assertNames(t, recorder.ingressClasses, []string{"public"})
	assertNames(t, recorder.routingPolicies, []string{"public"})
	assertNames(t, recorder.ingresses, nil)
}

func newTestEventHandler(t *testing.T) (*EventHandler, *enqueueRecorder) {
	t.Helper()
	parameterNamespace := "application"
	otherNamespace := "other"
	publicClassName := "public"
	secondaryClassName := "secondary"
	otherClassName := "other"

	ingressClasses := []runtime.Object{
		&networkingv1.IngressClass{
			ObjectMeta: metav1.ObjectMeta{Name: publicClassName, Annotations: map[string]string{util.IngressClassIsDefault: "true"}},
			Spec:       networkingv1.IngressClassSpec{Controller: testControllerClass, Parameters: parametersReference("public", parameterNamespace)},
		},
		&networkingv1.IngressClass{
			ObjectMeta: metav1.ObjectMeta{Name: secondaryClassName},
			Spec:       networkingv1.IngressClassSpec{Controller: testControllerClass, Parameters: parametersReference("public", parameterNamespace)},
		},
		&networkingv1.IngressClass{
			ObjectMeta: metav1.ObjectMeta{Name: "wrong-namespace"},
			Spec:       networkingv1.IngressClassSpec{Controller: testControllerClass, Parameters: parametersReference("public", otherNamespace)},
		},
		&networkingv1.IngressClass{
			ObjectMeta: metav1.ObjectMeta{Name: otherClassName},
			Spec:       networkingv1.IngressClassSpec{Controller: "example.com/another-controller", Parameters: parametersReference("public", parameterNamespace)},
		},
	}

	ingresses := []runtime.Object{
		ingressForClass("public-ingress", parameterNamespace, &publicClassName),
		ingressForClass("secondary-ingress", parameterNamespace, &secondaryClassName),
		ingressForClass("other-ingress", parameterNamespace, &otherClassName),
		ingressForClass("default-ingress", parameterNamespace, nil),
	}

	recorder := &enqueueRecorder{}
	handler := NewEventHandler(
		testControllerClass,
		newIngressClassLister(t, ingressClasses),
		newIngressLister(t, ingresses),
		func(ingress *networkingv1.Ingress) {
			recorder.ingresses = append(recorder.ingresses, ingress.Namespace+"/"+ingress.Name)
		},
		func(ingressClass *networkingv1.IngressClass) {
			recorder.ingressClasses = append(recorder.ingressClasses, ingressClass.Name)
		},
		func(ingressClass *networkingv1.IngressClass) {
			recorder.routingPolicies = append(recorder.routingPolicies, ingressClass.Name)
		},
	)
	return handler, recorder
}

func parametersReference(name, namespace string) *networkingv1.IngressClassParametersReference {
	return &networkingv1.IngressClassParametersReference{Name: name, Namespace: &namespace}
}

func ingressForClass(name, namespace string, className *string) *networkingv1.Ingress {
	return &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       networkingv1.IngressSpec{IngressClassName: className},
	}
}

func newIngressClassLister(t *testing.T, objects []runtime.Object) networkinglisters.IngressClassLister {
	t.Helper()
	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, object := range objects {
		if err := indexer.Add(object); err != nil {
			t.Fatalf("add IngressClass to indexer: %v", err)
		}
	}
	return networkinglisters.NewIngressClassLister(indexer)
}

func newIngressLister(t *testing.T, objects []runtime.Object) networkinglisters.IngressLister {
	t.Helper()
	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, object := range objects {
		if err := indexer.Add(object); err != nil {
			t.Fatalf("add Ingress to indexer: %v", err)
		}
	}
	return networkinglisters.NewIngressLister(indexer)
}

func assertNames(t *testing.T, actual, expected []string) {
	t.Helper()
	sort.Strings(actual)
	sort.Strings(expected)
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("unexpected enqueued names: got %v, want %v", actual, expected)
	}
}

func assertRecorderEmpty(t *testing.T, recorder *enqueueRecorder) {
	t.Helper()
	if len(recorder.ingresses) != 0 || len(recorder.ingressClasses) != 0 || len(recorder.routingPolicies) != 0 {
		t.Fatalf("expected no fanout, got ingresses=%v ingressClasses=%v routingPolicies=%v",
			recorder.ingresses, recorder.ingressClasses, recorder.routingPolicies)
	}
}
