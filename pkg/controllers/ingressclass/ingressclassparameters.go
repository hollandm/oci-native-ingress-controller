/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package ingressclass

import networkingv1 "k8s.io/api/networking/v1"

// EnqueueIngressClassParametersChange schedules an IngressClass whose
// referenced parameters changed.
func (c *Controller) EnqueueIngressClassParametersChange(ingressClass *networkingv1.IngressClass) {
	if c == nil || ingressClass == nil {
		return
	}
	c.enqueueIngressClass(ingressClass)
}
