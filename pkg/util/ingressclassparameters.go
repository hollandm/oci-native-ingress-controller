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
	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	networkingv1 "k8s.io/api/networking/v1"
)

// IngressClassReferencesParameters reports whether an IngressClass references
// the supplied namespaced IngressClassParameters object.
func IngressClassReferencesParameters(ingressClass *networkingv1.IngressClass, parameters *v1beta1.IngressClassParameters) bool {
	if ingressClass == nil || parameters == nil || ingressClass.Spec.Parameters == nil {
		return false
	}

	reference := ingressClass.Spec.Parameters
	if reference.Name != parameters.Name {
		return false
	}
	namespace := ""
	if reference.Namespace != nil {
		namespace = *reference.Namespace
	}
	return namespace == parameters.Namespace
}

// IngressBelongsToClass mirrors the controller's explicit and default
// IngressClass selection rules.
func IngressBelongsToClass(ingress *networkingv1.Ingress, ingressClass *networkingv1.IngressClass) bool {
	if ingress == nil || ingressClass == nil {
		return false
	}
	if ingress.Spec.IngressClassName != nil {
		return *ingress.Spec.IngressClassName == ingressClass.Name
	}
	return ingressClass.Annotations[IngressClassIsDefault] == "true"
}
