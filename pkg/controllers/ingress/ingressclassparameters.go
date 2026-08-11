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
	"fmt"
	"reflect"

	"github.com/oracle/oci-native-ingress-controller/pkg/util"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/labels"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
)

// EnqueueIngressClassParametersChange schedules an Ingress whose effective
// listener defaults may have changed.
func (c *Controller) EnqueueIngressClassParametersChange(ingress *networkingv1.Ingress) {
	if c == nil || ingress == nil {
		return
	}
	c.enqueueIngress(ingress)
}

// ingressClassDefaultsUpdate reconciles Ingresses when their class starts
// referencing different parameters or changes default-class membership. Both
// the old and new class state are considered so removing a default also
// reconciles classless Ingresses that previously belonged to it.
func (c *Controller) ingressClassDefaultsUpdate(oldObj, newObj interface{}) {
	oldIngressClass, oldOK := oldObj.(*networkingv1.IngressClass)
	newIngressClass, newOK := newObj.(*networkingv1.IngressClass)
	if !oldOK || !newOK {
		utilruntime.HandleError(fmt.Errorf("expected IngressClass update event, got %T and %T", oldObj, newObj))
		return
	}

	parametersChanged := !reflect.DeepEqual(oldIngressClass.Spec.Parameters, newIngressClass.Spec.Parameters)
	defaultMembershipChanged := ingressClassIsDefault(oldIngressClass) != ingressClassIsDefault(newIngressClass)
	if !parametersChanged && !defaultMembershipChanged {
		return
	}

	ingresses, err := c.ingressLister.List(labels.Everything())
	if err != nil {
		utilruntime.HandleError(fmt.Errorf("unable to list Ingresses after IngressClass %s changed: %w", newIngressClass.Name, err))
		return
	}

	oldManaged := oldIngressClass.Spec.Controller == c.controllerClass
	newManaged := newIngressClass.Spec.Controller == c.controllerClass
	for _, ingress := range ingresses {
		affectedByParameters := parametersChanged &&
			((oldManaged && util.IngressBelongsToClass(ingress, oldIngressClass)) ||
				(newManaged && util.IngressBelongsToClass(ingress, newIngressClass)))
		affectedByDefaultMembership := defaultMembershipChanged && ingress.Spec.IngressClassName == nil &&
			((oldManaged && ingressClassIsDefault(oldIngressClass)) ||
				(newManaged && ingressClassIsDefault(newIngressClass)))
		if affectedByParameters || affectedByDefaultMembership {
			c.enqueueIngress(ingress)
		}
	}
}

func ingressClassIsDefault(ingressClass *networkingv1.IngressClass) bool {
	return ingressClass != nil && ingressClass.Annotations[util.IngressClassIsDefault] == "true"
}
