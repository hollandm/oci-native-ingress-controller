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
	"fmt"
	"strings"

	"github.com/oracle/oci-native-ingress-controller/api/v1beta1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/util/sets"
)

// ResolveListenerDefaults returns the class-wide listener defaults overlaid by
// the defaults for the already-resolved listener port. Defaults never select a
// port or cause a listener to be created.
func ResolveListenerDefaults(parameters *v1beta1.IngressClassParameters, port int32) v1beta1.ListenerConfig {
	resolved := v1beta1.ListenerConfig{}
	if parameters == nil {
		return resolved
	}

	if parameters.Spec.ListenerDefaults != nil {
		resolved = MergeListenerConfig(resolved, *parameters.Spec.ListenerDefaults)
	}
	for _, portDefaults := range parameters.Spec.ListenerPortDefaults {
		if portDefaults.Port == port {
			resolved = MergeListenerConfig(resolved, portDefaults.ListenerConfig)
			break
		}
	}
	return resolved
}

// ValidateListenerDefaults enforces constraints that must also hold for
// programmatically constructed objects that did not pass through CRD schema
// validation.
func ValidateListenerDefaults(parameters *v1beta1.IngressClassParameters) error {
	if parameters == nil {
		return nil
	}

	ports := sets.NewInt32()
	for _, portDefaults := range parameters.Spec.ListenerPortDefaults {
		if portDefaults.Port < 1 || portDefaults.Port > 65535 {
			return fmt.Errorf("listenerPortDefaults contains invalid port %d", portDefaults.Port)
		}
		if ports.Has(portDefaults.Port) {
			return fmt.Errorf("duplicate listenerPortDefaults entry for port %d", portDefaults.Port)
		}
		ports.Insert(portDefaults.Port)
	}
	return nil
}

// MergeListenerConfig overlays explicitly configured fields while preserving
// inherited values. Nil fields inherit; non-nil empty values intentionally
// clear inherited certificates or trusted-CA lists.
func MergeListenerConfig(base, override v1beta1.ListenerConfig) v1beta1.ListenerConfig {
	result := *base.DeepCopy()
	if override.Protocol != "" {
		result.Protocol = strings.ToUpper(strings.TrimSpace(override.Protocol))
	}
	if override.TLS == nil {
		return result
	}

	if result.TLS == nil {
		result.TLS = &v1beta1.ListenerTLSConfig{}
	}
	if override.TLS.Enabled != nil {
		enabled := *override.TLS.Enabled
		result.TLS.Enabled = &enabled
	}
	if override.TLS.CertificateId != nil {
		certificateID := strings.TrimSpace(*override.TLS.CertificateId)
		result.TLS.CertificateId = &certificateID
	}
	if override.TLS.ClientAuthentication == nil {
		return result
	}

	if result.TLS.ClientAuthentication == nil {
		result.TLS.ClientAuthentication = &v1beta1.ListenerClientAuthenticationConfig{}
	}
	baseClientAuthentication := result.TLS.ClientAuthentication
	overrideClientAuthentication := override.TLS.ClientAuthentication
	if overrideClientAuthentication.Enabled != nil {
		enabled := *overrideClientAuthentication.Enabled
		baseClientAuthentication.Enabled = &enabled
	}
	if overrideClientAuthentication.TrustedCertificateAuthorityIds != nil {
		baseClientAuthentication.TrustedCertificateAuthorityIds = canonicalListenerDefaultStrings(
			overrideClientAuthentication.TrustedCertificateAuthorityIds)
	}
	if overrideClientAuthentication.VerifyDepth != nil {
		verifyDepth := *overrideClientAuthentication.VerifyDepth
		baseClientAuthentication.VerifyDepth = &verifyDepth
	}
	return result
}

// DetermineListenerProtocol applies the backwards-compatible precedence for a
// listener protocol: an explicit Ingress annotation, then class defaults, then
// the existing HTTP controller default.
func DetermineListenerProtocol(ingress *networkingv1.Ingress, config v1beta1.ListenerConfig) string {
	if ingress != nil && ingress.Annotations != nil {
		if _, configured := ingress.Annotations[IngressProtocolAnnotation]; configured {
			return GetIngressProtocol(ingress)
		}
	}
	if config.Protocol != "" {
		return strings.ToUpper(strings.TrimSpace(config.Protocol))
	}
	return ProtocolHTTP
}

// GetListenerMtlsDefault normalizes the class-level client-authentication
// defaults. An omitted Enabled value means enabled; false explicitly disables
// an inherited configuration.
func GetListenerMtlsDefault(config v1beta1.ListenerConfig) (*ListenerMtlsConfig, error) {
	if config.TLS == nil || config.TLS.ClientAuthentication == nil {
		return nil, nil
	}

	clientAuthentication := config.TLS.ClientAuthentication
	enabled := true
	if clientAuthentication.Enabled != nil {
		enabled = *clientAuthentication.Enabled
	}
	if !enabled {
		return &ListenerMtlsConfig{Enabled: false}, nil
	}

	trustedCertificateAuthorityIDs := canonicalListenerDefaultStrings(clientAuthentication.TrustedCertificateAuthorityIds)
	if len(trustedCertificateAuthorityIDs) == 0 {
		return nil, fmt.Errorf("enabled listener client authentication must include at least one trusted certificate authority ID")
	}

	verifyDepth := DefaultListenerMtlsVerifyDepth
	if clientAuthentication.VerifyDepth != nil {
		if *clientAuthentication.VerifyDepth < 1 {
			return nil, fmt.Errorf("listener client authentication verify depth must be a positive integer, got %d", *clientAuthentication.VerifyDepth)
		}
		verifyDepth = int(*clientAuthentication.VerifyDepth)
	}
	return &ListenerMtlsConfig{
		Enabled:                        true,
		TrustedCertificateAuthorityIds: trustedCertificateAuthorityIDs,
		VerifyDepth:                    verifyDepth,
	}, nil
}

func canonicalListenerDefaultStrings(values []string) []string {
	canonical := sets.NewString()
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			canonical.Insert(trimmed)
		}
	}
	if canonical.Len() == 0 {
		return nil
	}
	return canonical.List()
}
