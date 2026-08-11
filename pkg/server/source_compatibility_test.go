/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/upl/
 *
 */

package server

import (
	"context"

	"github.com/oracle/oci-native-ingress-controller/pkg/types"
	"github.com/prometheus/client_golang/prometheus"
	coreinformers "k8s.io/client-go/informers/core/v1"
	networkinginformers "k8s.io/client-go/informers/networking/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/events"
	ctrcache "sigs.k8s.io/controller-runtime/pkg/cache"
)

var _ func(types.IngressOpts, networkinginformers.IngressClassInformer, networkinginformers.IngressInformer,
	kubernetes.Interface, coreinformers.ServiceInformer, coreinformers.SecretInformer,
	coreinformers.EndpointsInformer, coreinformers.PodInformer, coreinformers.NodeInformer,
	coreinformers.ServiceAccountInformer, ctrcache.Cache, *prometheus.Registry,
	events.EventRecorder) func(context.Context) = SetUpControllers
