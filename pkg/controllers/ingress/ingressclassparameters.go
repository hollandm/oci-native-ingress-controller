/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package ingress

import networkingv1 "k8s.io/api/networking/v1"

// EnqueueIngressClassParametersChange schedules an Ingress whose effective
// listener defaults may have changed.
func (c *Controller) EnqueueIngressClassParametersChange(ingress *networkingv1.Ingress) {
	if c == nil || ingress == nil {
		return
	}
	c.enqueueIngress(ingress)
}
