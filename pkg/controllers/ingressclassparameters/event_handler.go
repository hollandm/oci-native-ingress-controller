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
	"fmt"

	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	"github.com/oracle/oci-native-ingress-controller/pkg/util"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/labels"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	"k8s.io/client-go/tools/cache"
)

type EnqueueIngressFunc func(*networkingv1.Ingress)
type EnqueueIngressClassFunc func(*networkingv1.IngressClass)

// EventHandler maps IngressClassParameters events to the existing controllers
// that derive desired state from the referenced object.
type EventHandler struct {
	controllerClass      string
	ingressClassLister   networkinglisters.IngressClassLister
	ingressLister        networkinglisters.IngressLister
	enqueueIngress       EnqueueIngressFunc
	enqueueIngressClass  EnqueueIngressClassFunc
	enqueueRoutingPolicy EnqueueIngressClassFunc
}

func NewEventHandler(controllerClass string, ingressClassLister networkinglisters.IngressClassLister,
	ingressLister networkinglisters.IngressLister, enqueueIngress EnqueueIngressFunc,
	enqueueIngressClass EnqueueIngressClassFunc, enqueueRoutingPolicy EnqueueIngressClassFunc) *EventHandler {
	return &EventHandler{
		controllerClass:      controllerClass,
		ingressClassLister:   ingressClassLister,
		ingressLister:        ingressLister,
		enqueueIngress:       enqueueIngress,
		enqueueIngressClass:  enqueueIngressClass,
		enqueueRoutingPolicy: enqueueRoutingPolicy,
	}
}

func (h *EventHandler) OnAdd(obj interface{}, _ bool) {
	parameters, ok := parametersFromObject(obj)
	if !ok {
		utilruntime.HandleError(fmt.Errorf("expected IngressClassParameters add event, got %T", obj))
		return
	}
	h.fanOut(parameters)
}

func (h *EventHandler) OnUpdate(oldObj, newObj interface{}) {
	oldParameters, oldOK := parametersFromObject(oldObj)
	newParameters, newOK := parametersFromObject(newObj)
	if !newOK {
		utilruntime.HandleError(fmt.Errorf("expected IngressClassParameters update event, got %T", newObj))
		return
	}
	if oldOK && oldParameters.ResourceVersion == newParameters.ResourceVersion {
		return
	}
	h.fanOut(newParameters)
}

func (h *EventHandler) OnDelete(obj interface{}) {
	parameters, ok := parametersFromDeletedObject(obj)
	if !ok {
		utilruntime.HandleError(fmt.Errorf("couldn't get IngressClassParameters from tombstone %#v", obj))
		return
	}
	h.fanOut(parameters)
}

func (h *EventHandler) fanOut(parameters *v1beta1.IngressClassParameters) {
	ingressClasses, err := h.ingressClassLister.List(labels.Everything())
	if err != nil {
		utilruntime.HandleError(fmt.Errorf("unable to list IngressClasses for IngressClassParameters %s/%s: %w",
			parameters.Namespace, parameters.Name, err))
		return
	}

	var ingresses []*networkingv1.Ingress
	ingressesListed := false
	for _, ingressClass := range ingressClasses {
		if ingressClass.Spec.Controller != h.controllerClass || !util.IngressClassReferencesParameters(ingressClass, parameters) {
			continue
		}

		if h.enqueueIngressClass != nil {
			h.enqueueIngressClass(ingressClass)
		}
		if h.enqueueRoutingPolicy != nil {
			h.enqueueRoutingPolicy(ingressClass)
		}
		if h.enqueueIngress == nil {
			continue
		}

		if !ingressesListed {
			ingresses, err = h.ingressLister.List(labels.Everything())
			if err != nil {
				utilruntime.HandleError(fmt.Errorf("unable to list Ingresses for IngressClassParameters %s/%s: %w",
					parameters.Namespace, parameters.Name, err))
				return
			}
			ingressesListed = true
		}

		for _, ingress := range ingresses {
			if util.IngressBelongsToClass(ingress, ingressClass) {
				h.enqueueIngress(ingress)
			}
		}
	}
}

func parametersFromObject(obj interface{}) (*v1beta1.IngressClassParameters, bool) {
	parameters, ok := obj.(*v1beta1.IngressClassParameters)
	return parameters, ok
}

func parametersFromDeletedObject(obj interface{}) (*v1beta1.IngressClassParameters, bool) {
	if parameters, ok := parametersFromObject(obj); ok {
		return parameters, true
	}

	switch tombstone := obj.(type) {
	case cache.DeletedFinalStateUnknown:
		return parametersFromObject(tombstone.Obj)
	case *cache.DeletedFinalStateUnknown:
		return parametersFromObject(tombstone.Obj)
	default:
		return nil, false
	}
}

var _ cache.ResourceEventHandler = (*EventHandler)(nil)
