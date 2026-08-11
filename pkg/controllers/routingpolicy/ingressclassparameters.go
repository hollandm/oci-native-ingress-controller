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
	"fmt"

	networkingv1 "k8s.io/api/networking/v1"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/tools/cache"
)

// EnqueueIngressClassParametersChange schedules routing-policy reconciliation
// for an IngressClass whose referenced parameters changed.
func (c *Controller) EnqueueIngressClassParametersChange(ingressClass *networkingv1.IngressClass) {
	if c == nil || ingressClass == nil {
		return
	}
	key, err := cache.MetaNamespaceKeyFunc(ingressClass)
	if err != nil {
		utilruntime.HandleError(fmt.Errorf("couldn't get key for object %#v: %v", ingressClass, err))
		return
	}
	c.queue.Add(key)
}
