/*
 *
 * * OCI Native Ingress Controller
 * *
 * * Copyright (c) 2023 Oracle America, Inc. and its affiliates.
 * * Licensed under the Universal Permissive License v 1.0 as shown at https://oss.oracle.com/licenses/upl/
 *
 */

package v1beta1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ListenerClientAuthenticationConfig defines client-certificate validation
// defaults for a TLS listener. Pointer fields preserve the distinction between
// an omitted value and an explicit false or zero-value override.
type ListenerClientAuthenticationConfig struct {
	Enabled *bool `json:"enabled,omitempty"`

	// +listType=set
	TrustedCertificateAuthorityIds []string `json:"trustedCertificateAuthorityIds,omitempty"`

	// +kubebuilder:validation:Minimum=1
	VerifyDepth *int32 `json:"verifyDepth,omitempty"`
}

// ListenerTLSConfig defines TLS defaults for a listener. Pointer fields
// preserve the distinction between inherited values and explicit overrides.
type ListenerTLSConfig struct {
	// Enabled controls whether listener TLS configuration may be active. An
	// omitted or null value does not override inherited behavior, false disables
	// inherited TLS, and true allows or re-enables TLS when certificate material
	// is configured.
	Enabled *bool `json:"enabled,omitempty"`

	CertificateId *string `json:"certificateId,omitempty"`

	ClientAuthentication *ListenerClientAuthenticationConfig `json:"clientAuthentication,omitempty"`
}

// ListenerConfig contains settings that can be inherited from class-wide or
// port-specific listener defaults.
type ListenerConfig struct {
	// +kubebuilder:validation:Enum=HTTP;HTTP2;TCP
	Protocol string `json:"protocol,omitempty"`

	TLS *ListenerTLSConfig `json:"tls,omitempty"`
}

// ListenerPortDefault overrides class-wide listener defaults when an Ingress
// resolves to Port. It does not cause a listener to be created.
type ListenerPortDefault struct {
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Port int32 `json:"port"`

	ListenerConfig `json:",inline"`
}

// IngressClassParametersSpec defines the desired state of IngressClassParameters
type IngressClassParametersSpec struct {
	// +kubebuilder:validation:MaxLength=255
	// +kubebuilder:validation:MinLength=1
	CompartmentId string `json:"compartmentId,omitempty"`

	// +kubebuilder:validation:MaxLength=255
	// +kubebuilder:validation:MinLength=1
	SubnetId string `json:"subnetId,omitempty"`

	LoadBalancerName string `json:"loadBalancerName,omitempty"`

	IsPrivate bool `json:"isPrivate,omitempty"`

	ReservedPublicAddressId string `json:"reservedPublicAddressId,omitempty"`

	// +kubebuilder:validation:Minimum=10
	// +kubebuilder:validation:Maximum=8000
	// +kubebuilder:validation:ExclusiveMaximum=false
	// +kubebuilder:default:=10
	MinBandwidthMbps int `json:"minBandwidthMbps,omitempty"`

	// +kubebuilder:validation:Minimum=10
	// +kubebuilder:validation:Maximum=8000
	// +kubebuilder:validation:ExclusiveMaximum=false
	// +kubebuilder:default:=100
	MaxBandwidthMbps int `json:"maxBandwidthMbps,omitempty"`

	// ListenerDefaults supplies class-wide fallback values for listeners created
	// from Ingress resources. Existing Ingress configuration takes precedence.
	// This field does not cause a listener to be created.
	ListenerDefaults *ListenerConfig `json:"listenerDefaults,omitempty"`

	// ListenerPortDefaults supplies fallback values for listeners that resolve to
	// a matching port. Entries do not cause listeners to be created.
	// +listType=map
	// +listMapKey=port
	ListenerPortDefaults []ListenerPortDefault `json:"listenerPortDefaults,omitempty"`
}

// IngressClassParametersStatus defines the observed state of IngressClassParameters
type IngressClassParametersStatus struct {
}

// IngressClassParameters is the Schema for the IngressClassParameterss API
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="LoadBalancerName",type=string,JSONPath=`.spec.loadBalancerName`
// +kubebuilder:printcolumn:name="Compartment",type=string,JSONPath=`.spec.compartmentID`
// +kubebuilder:printcolumn:name="Private",type=boolean,JSONPath=`.spec.isPrivate`
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
type IngressClassParameters struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   IngressClassParametersSpec   `json:"spec,omitempty"`
	Status IngressClassParametersStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true

// IngressClassParametersList contains a list of IngressClassParameters
type IngressClassParametersList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []IngressClassParameters `json:"items"`
}

func init() {
	SchemeBuilder.Register(&IngressClassParameters{}, &IngressClassParametersList{})
}
