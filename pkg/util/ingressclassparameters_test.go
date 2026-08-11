/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package util

import (
	"testing"

	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestIngressClassReferencesParameters(t *testing.T) {
	namespace := "application"
	ingressClass := &networkingv1.IngressClass{
		Spec: networkingv1.IngressClassSpec{
			Parameters: &networkingv1.IngressClassParametersReference{
				Name:      "public",
				Namespace: &namespace,
			},
		},
	}

	if !IngressClassReferencesParameters(ingressClass, &v1beta1.IngressClassParameters{
		ObjectMeta: metav1.ObjectMeta{Name: "public", Namespace: namespace},
	}) {
		t.Fatal("expected IngressClassParameters reference to match")
	}
	if IngressClassReferencesParameters(ingressClass, &v1beta1.IngressClassParameters{
		ObjectMeta: metav1.ObjectMeta{Name: "public", Namespace: "other"},
	}) {
		t.Fatal("reference matched parameters from another namespace")
	}
	if IngressClassReferencesParameters(nil, &v1beta1.IngressClassParameters{}) ||
		IngressClassReferencesParameters(ingressClass, nil) ||
		IngressClassReferencesParameters(&networkingv1.IngressClass{}, &v1beta1.IngressClassParameters{}) {
		t.Fatal("nil or missing references must not match")
	}
}

func TestIngressBelongsToClass(t *testing.T) {
	className := "public"
	otherClassName := "other"
	ingressClass := &networkingv1.IngressClass{
		ObjectMeta: metav1.ObjectMeta{
			Name:        className,
			Annotations: map[string]string{IngressClassIsDefault: "true"},
		},
	}

	if !IngressBelongsToClass(&networkingv1.Ingress{Spec: networkingv1.IngressSpec{IngressClassName: &className}}, ingressClass) {
		t.Fatal("explicit IngressClass reference did not match")
	}
	if IngressBelongsToClass(&networkingv1.Ingress{Spec: networkingv1.IngressSpec{IngressClassName: &otherClassName}}, ingressClass) {
		t.Fatal("different explicit IngressClass reference matched")
	}
	if !IngressBelongsToClass(&networkingv1.Ingress{}, ingressClass) {
		t.Fatal("default IngressClass did not match an unclassified Ingress")
	}
	if IngressBelongsToClass(nil, ingressClass) || IngressBelongsToClass(&networkingv1.Ingress{}, nil) {
		t.Fatal("nil inputs must not match")
	}
}
